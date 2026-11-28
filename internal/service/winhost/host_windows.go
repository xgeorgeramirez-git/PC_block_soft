//go:build windows

package winhost

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"pcblock/internal/ipc"
	"pcblock/internal/service"
	"pcblock/internal/version"
)

// host — запущенная служба: логика на портах, цикл учёта, сервер канала связи и журнал работы.
type host struct {
	svc    *service.Service
	store  service.Store
	rlog   *service.RotatingLog
	logf   func(string, ...any)
	cancel context.CancelFunc
	wg     sync.WaitGroup
	sessq  *sessionQueue           // события сеанса в службу по порядку (B-22)
	powerq chan service.PowerEvent // события питания в службу по порядку, своей горутиной (D-119)
}

// powerQueueLen — сколько событий питания ждут службу; больше не бывает (сон и выход из сна).
const powerQueueLen = 8

// openHost собирает службу: читает тестовый режим, открывает базу и журнал работы, строит
// порты, запускает цикл и сервер канала. Ошибка здесь значит, что служба не стартует; текст
// пишется в журнал запуска (boot.log), пока журнал работы может быть ещё недоступен.
func openHost() (*host, error) {
	tm, tmErr := readTestMode()
	dataDir := defaultDataDir()
	if tmErr == nil && tm.DataDir != "" {
		dataDir = tm.DataDir
	}
	if err := ensureDataDir(dataDir); err != nil {
		appendBootLog(defaultDataDir(), err.Error())
		return nil, err
	}
	rl, err := service.OpenRotatingLog(logDir(dataDir), logBaseName, logMaxBytes, logFiles)
	if err != nil {
		appendBootLog(dataDir, fmt.Sprintf("журнал работы не открыт: %v", err))
		return nil, err
	}
	lg := log.New(rl, "", log.LstdFlags)
	logf := func(format string, args ...any) { lg.Printf(format, args...) }
	fail := func(err error) (*host, error) {
		logf("Служба не запустилась: %v", err)
		appendBootLog(dataDir, fmt.Sprintf("служба не запустилась: %v", err))
		_ = rl.Close()
		return nil, err
	}
	if tmErr != nil {
		return fail(tmErr)
	}

	exe, err := exePath()
	if err != nil {
		return fail(err)
	}
	clock := tm.NewClock(time.Now)
	res, err := service.OpenStore(storeOpener{}, dbPath(dataDir), time.Now, logf)
	if err != nil {
		return fail(fmt.Errorf("база данных не открыта: %w", err))
	}
	admins := adminChecker{}
	// Программы (M3): корни компьютера, снимок Program Files, свойства файлов и наблюдатель
	// процессов. В тестовом режиме наблюдатель трогает только папку WatchDir (RM3-8).
	folders := readMachineFolders()
	roots := folders.roots()
	if tm.StoreRoot != "" {
		roots.Store = tm.StoreRoot // тестовый режим: поддельные пакеты магазина внутри WatchDir (RM4-11)
	}
	meta := winMeta(roots.StoreDir(), roots.UserProfiles) // снимок и служба видят одну папку пакетов (RM4-11)
	sc := newWinScanner(folders, roots.StoreDir(), meta)
	sc.logf = logf // обрезка снимка по пределу — в журнал работы (B-36)
	s, err := service.New(service.Config{
		Store:      res.Store,
		Hasher:     hasher{},
		Launcher:   launcher{exe: exe},
		OpenFolder: openFolder,
		Admins:     admins,
		Accounts:   accountDir{admins: admins},
		Policy:     &policy{logf: logf},
		Clock:      clock,
		Loc:        time.Local,
		Version:    version.Version,
		DataDir:    dataDir,
		Test:       tm,
		Recovered:  res.Recovered,
		BrokenCopy: res.BrokenCopy,
		Logf:       logf,
		Scanner:    sc,
		FileMeta:   meta,
		Roots:      roots,
		Watcher:    newProcessWatcher(),
		Startup:    newStartupSource(folders, meta),
		TimeZone:   readTimeZone,
		SafeMode:   safeModeOn,
	})
	if err != nil {
		_ = res.Store.Close()
		return fail(err)
	}
	logf("Служба PC Block %s запускается, папка данных %s, программа %s", version.Version, dataDir, exe)
	logf("Корни программ: Windows %q, Program Files %q и %q, PC Block %q, ProgramData %q, профили %q, пакеты магазина %q; папка тестовых программ %q",
		roots.SystemRoot, roots.ProgramFiles, roots.ProgramFilesX86, roots.InstallDir, roots.ProgramData, roots.UserProfiles, roots.StoreDir(), tm.WatchDir)
	if safeModeOn() {
		logf("Windows запущена в безопасном режиме: вход ребёнка будет записан в журнал (R17е)")
	}
	if err := s.Start(time.Now()); err != nil {
		_ = res.Store.Close()
		return fail(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	h := &host{svc: s, store: res.Store, rlog: rl, logf: logf, cancel: cancel, sessq: newSessionQueue(),
		powerq: make(chan service.PowerEvent, powerQueueLen)}
	h.wg.Add(4)
	go func() {
		defer h.wg.Done()
		s.RunLoop(ctx)
	}()
	go func() {
		defer h.wg.Done()
		// Момент — в доставке, а не в событии: иначе поздняя доставка откатила бы часы службы (P2-R6).
		h.sessq.run(ctx, func(ev service.SessionEvent, id uint32) { s.OnSession(ev, id, time.Now()) })
	}()
	go func() {
		defer h.wg.Done()
		h.serve(ctx)
	}()
	go func() {
		defer h.wg.Done()
		// Последний отчёт перед сном ждёт до 5 с: не в цикле Execute и не под блокировкой хозяина.
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-h.powerq:
				s.OnPower(ev, time.Now())
			}
		}
	}()
	return h, nil
}

// serve держит сервер канала связи; если он остановился не по просьбе, поднимает заново
// (пока канала нет, страж и значок живут без связи со службой, Ruling 15).
func (h *host) serve(ctx context.Context) {
	handler := func(p ipc.Peer, m ipc.Msg) ipc.Reply { return h.svc.Handle(p, m, time.Now()) }
	var lastMsg string
	var lastAt time.Time
	for ctx.Err() == nil {
		err := ipc.Serve(ctx, ipc.PipeName, handler)
		if err == nil || ctx.Err() != nil {
			return
		}
		if msg := err.Error(); msg != lastMsg || time.Since(lastAt) > time.Minute {
			h.logf("Канал связи остановился: %v. Попробую открыть заново", err)
			lastMsg, lastAt = msg, time.Now()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// onSession сообщает службе о событии сеанса (вход, выход, подключение) и номере сеанса через
// очередь (B-22): цикл Execute не ждёт службу, а служба получает события по порядку.
func (h *host) onSession(ev service.SessionEvent, id uint32) {
	h.sessq.push(ev, id)
}

// onPower передаёт службе событие питания (сон, выход из сна) через свою очередь: цикл Execute не
// ждёт последний отчёт. Ruling R-5: диспетчеру служб x/sys/windows/svc уже ответил сам, Windows
// может уснуть раньше, чем отчёт уйдёт.
func (h *host) onPower(ev service.PowerEvent) {
	select {
	case h.powerq <- ev:
	default:
		h.logf("Событие питания %v пропущено: очередь занята", ev)
	}
}

// stop сначала сохраняет учёт и шлёт телефону последний отчёт «выключен», пока сеть ещё есть
// (PrepareShutdown, П1-14), затем останавливает цикл и канал, завершает значки, стражей и окна во
// всех сеансах (Ruling 15) и закрывает базу.
func (h *host) stop() {
	h.svc.PrepareShutdown(time.Now())
	h.cancel()
	done := make(chan struct{})
	go func() {
		h.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		h.logf("Цикл или канал не остановились за 5 с, продолжаю остановку")
	}
	h.svc.Shutdown(time.Now())
	if err := h.store.Close(); err != nil {
		h.logf("База не закрыта: %v", err)
	}
	h.logf("Служба остановлена")
	_ = h.rlog.Close()
}
