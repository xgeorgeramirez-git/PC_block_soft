package remote

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Последний отчёт перед выключением и сном, выход из сна (протокол 1.6, раздел 7, D-119, П1-6, П1-9).

// finalRig — компьютер привязан к ph1, первый обычный отчёт уже на сервере.
func finalRig(t *testing.T, prep func(*rig)) (*rig, *ecdsa.PrivateKey) {
	t.Helper()
	phone := mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) {
		g.h.st, pcKey = pairedState(t, g.r, phone, 0)
		g.h.children[0].Today = &TodayReport{FirstMs: 1, UsedSec: 60, Programs: []TimeItem{}, Sites: []TimeItem{}}
		if prep != nil {
			prep(g)
		}
	})
	return g, pcKey
}

func reportCount(g *rig) int {
	_, _, _, reps := g.r.snapshot()
	return len(reps)
}

// lastReport — последний отчёт на сервере, проверенный ключом компьютера.
func lastReport(t *testing.T, g *rig, pcKey *ecdsa.PrivateKey) Report {
	t.Helper()
	_, _, _, reps := g.r.snapshot()
	if len(reps) == 0 {
		t.Fatal("на сервере нет отчёта")
	}
	data, err := Verify(&pcKey.PublicKey, reps[len(reps)-1])
	if err != nil {
		t.Fatal("отчёт без подписи компьютера")
	}
	var rep Report
	if err := json.Unmarshal(data, &rep); err != nil {
		t.Fatal(err)
	}
	return rep
}

// Ловит: последний отчёт уходит без power/powerMs, без «Статистики за сегодня» (телефон показал бы
// данные на момент выключения неполными), не тем ключом или вовсе через очередь отправки.
func TestFinalReportDelivered(t *testing.T) {
	g, pcKey := finalRig(t, nil)
	g.start()
	waitFor(t, "первый отчёт", func() bool { return reportCount(g) == 1 })
	at := time.UnixMilli(1763492700000)
	if !g.l.FinalReport(PowerOff, at, 5*time.Second) {
		t.Fatal("последний отчёт не ушёл")
	}
	if n := reportCount(g); n != 2 {
		t.Fatalf("отчётов на сервере %d, нужно 2", n)
	}
	rep := lastReport(t, g, pcKey)
	if rep.Power != PowerOff || rep.PowerMs != 1763492700000 || rep.Phone != "ph1" || rep.PC != "pc-x" ||
		len(rep.Children) != 1 || rep.Children[0].Today == nil || rep.Pending == nil {
		t.Fatalf("последний отчёт: %+v", rep)
	}
}

// Ловит: FinalReport ждёт сервер дольше срока (выключение Windows затянулось бы) или повторяет
// отправку после тайм-аута.
func TestFinalReportTimeout(t *testing.T) {
	g, _ := finalRig(t, nil)
	g.start()
	waitFor(t, "первый отчёт", func() bool { return reportCount(g) == 1 })
	g.r.mu.Lock()
	g.r.reportHang = 10 * time.Second
	g.r.mu.Unlock()
	t0 := time.Now()
	if g.l.FinalReport(PowerOff, time.UnixMilli(1763492700000), 300*time.Millisecond) {
		t.Fatal("сервер не ответил, а FinalReport вернул true")
	}
	if d := time.Since(t0); d > 500*time.Millisecond {
		t.Fatalf("FinalReport ждал %v при сроке 300 мс", d)
	}
	if g.h.logsWith("последний отчёт не отправлен") != 1 {
		t.Fatal("сбой последнего отчёта не записан в журнал работы")
	}
}

// Ловит: последний отчёт уходит при выключенной связи (NFR-1: ни одного запроса), без
// привязанного телефона или посреди привязки (телефон ещё не подтвердил ключ компьютера).
func TestFinalReportNotSent(t *testing.T) {
	g, _ := finalRig(t, nil)
	t0 := time.Now()
	if g.l.FinalReport(PowerOff, time.Now(), 5*time.Second) {
		t.Fatal("связь выключена, а FinalReport вернул true")
	}
	if time.Since(t0) > 100*time.Millisecond {
		t.Fatal("связь выключена, а FinalReport ждал")
	}
	g.r.mu.Lock()
	reqs := len(g.r.reqHeader)
	g.r.mu.Unlock()
	if reqs != 0 {
		t.Fatalf("связь выключена, а запросов %d", reqs)
	}

	g.start()
	waitFor(t, "первый отчёт", func() bool { return reportCount(g) == 1 })
	g.startPairing()
	if g.l.FinalReport(PowerOff, time.Now(), time.Second) || reportCount(g) != 1 {
		t.Fatal("последний отчёт посреди привязки")
	}
	g.l.CancelPairing()
	g.waitStage(StageIdle)

	g.h.mu.Lock()
	g.h.st.Phone = nil
	g.h.mu.Unlock()
	if g.l.FinalReport(PowerOff, time.Now(), time.Second) || reportCount(g) != 1 {
		t.Fatal("последний отчёт без привязанного телефона")
	}
}

// Ловит (П1-6, R-10): после последнего отчёта обычный отчёт (по расписанию или после изменения)
// стирает на сервере power — телефон пишет «На связи» про спящий компьютер; Resume не возвращает
// обычные отчёты ни после «спит», ни после «выключен» (сон без вошедших пользователей — быстрый
// запуск Windows 11: связь не выключается, и без Resume телефон весь день видел бы «выключен»).
func TestFinalReportSilencesWorker(t *testing.T) {
	for _, power := range []string{PowerSleep, PowerOff} {
		t.Run(power, func(t *testing.T) {
			g, pcKey := finalRig(t, nil)
			g.start()
			waitFor(t, "первый отчёт", func() bool { return reportCount(g) == 1 })
			if !g.l.FinalReport(power, g.clock.Now(), 5*time.Second) {
				t.Fatal("последний отчёт не ушёл")
			}
			g.l.Changed()
			g.clock.Add(40 * time.Second) // дольше, чем уход в сон; через finalKeep — уже «не уснул» (FB-57)
			time.Sleep(20 * g.tick)
			if n := reportCount(g); n != 2 {
				t.Fatalf("после последнего отчёта ушло ещё %d", n-2)
			}
			if rep := lastReport(t, g, pcKey); rep.Power != power {
				t.Fatalf("на сервере отчёт без power: %+v", rep)
			}
			g.l.Resume()
			waitFor(t, "отчёт после выхода из сна", func() bool { return reportCount(g) == 3 })
			if rep := lastReport(t, g, pcKey); rep.Power != "" || rep.PowerMs != 0 {
				t.Fatalf("отчёт после сна с power: %+v", rep)
			}
		})
	}
}

// Ловит: после сна опрос ждёт до 30 с паузы (сеть не было — пауза выросла), телефон видит «Не на
// связи» до полуминуты после пробуждения; Resume не шлёт отчёт сразу.
func TestResumeCutsPollPause(t *testing.T) {
	var failing atomic.Bool
	failing.Store(true)
	var pauses atomic.Int32
	g, pcKey := finalRig(t, func(g *rig) {
		g.sleep = func(ctx context.Context, d time.Duration) bool {
			pauses.Add(1)
			t := time.NewTimer(30 * time.Second)
			defer t.Stop()
			select {
			case <-t.C:
				return true
			case <-ctx.Done():
				return false
			}
		}
		g.r.pollHook = func(int) (int, []byte, bool) {
			if failing.Load() {
				return 503, []byte(`{"error":"busy"}`), true
			}
			return 0, nil, false
		}
	})
	g.l.Start()
	waitFor(t, "первый отчёт и пауза опроса", func() bool { return reportCount(g) == 1 && pauses.Load() == 1 })
	if g.l.Status().Online {
		t.Fatal("опрос не падал")
	}
	if !g.l.FinalReport(PowerSleep, g.clock.Now(), 5*time.Second) {
		t.Fatal("последний отчёт не ушёл")
	}
	failing.Store(false)
	t0 := time.Now()
	g.l.Resume()
	waitFor(t, "опрос и отчёт после Resume", func() bool { return g.l.Status().Online && reportCount(g) == 3 })
	if d := time.Since(t0); d > time.Second {
		t.Fatalf("после Resume опрос через %v", d)
	}
	if rep := lastReport(t, g, pcKey); rep.Power != "" {
		t.Fatalf("отчёт после сна с power: %+v", rep)
	}
}

// Ловит (FB-48, R-7, раздел 6): в последнем отчёте с power сидевший ребёнок остаётся «за
// компьютером» (телефон писал бы «За компьютером с …» у выключенного компьютера) или получает не
// powerMs; не сидевшему подменяется sinceMs (он встал раньше выключения); ребёнок без today ломает
// отчёт; обычный отчёт тоже меняется.
func TestFinalReportNotAtComputer(t *testing.T) {
	g, pcKey := finalRig(t, func(g *rig) {
		g.h.children[0].Today = &TodayReport{FirstMs: 1763460000000, NowAt: true, SinceMs: 1763460000000, Programs: []TimeItem{}, Sites: []TimeItem{}}
		g.h.children = append(g.h.children,
			ChildReport{ID: 4, Name: "Коля", Today: &TodayReport{FirstMs: 1763470000000, NowAt: false, SinceMs: 1763480000000, Programs: []TimeItem{}, Sites: []TimeItem{}}},
			ChildReport{ID: 5, Name: "Даша"})
	})
	g.start()
	waitFor(t, "первый отчёт", func() bool { return reportCount(g) == 1 })
	if rep := lastReport(t, g, pcKey); !rep.Children[0].Today.NowAt || rep.Children[0].Today.SinceMs != 1763460000000 {
		t.Fatalf("обычный отчёт: %+v", rep.Children[0].Today)
	}
	at := time.UnixMilli(1763492700000)
	if !g.l.FinalReport(PowerSleep, at, 5*time.Second) {
		t.Fatal("последний отчёт не ушёл")
	}
	rep := lastReport(t, g, pcKey)
	misha, kolya := rep.Children[0].Today, rep.Children[1].Today
	if misha.NowAt || misha.SinceMs != at.UnixMilli() || misha.FirstMs != 1763460000000 {
		t.Fatalf("сидевший: %+v", misha)
	}
	if kolya.NowAt || kolya.SinceMs != 1763480000000 {
		t.Fatalf("не сидевший: %+v", kolya)
	}
	if rep.Children[2].Today != nil {
		t.Fatalf("без today: %+v", rep.Children[2])
	}
	// Данные службы не тронуты (отчёт — копия).
	g.h.mu.Lock()
	still := g.h.children[0].Today.NowAt
	g.h.mu.Unlock()
	if !still {
		t.Fatal("последний отчёт поменял данные службы")
	}
}

// Ловит (FB-57): компьютер не уснул (сон отменён, современный режим ожидания без события «выход из сна»),
// опрос идёт, а обычных отчётов нет до перезапуска: телефон пишет «Компьютер спит», ждущие действия навсегда
// «ждут», хотя выполнены.
func TestAwakeWithoutResumeReportsAgain(t *testing.T) {
	for _, power := range []string{PowerSleep, PowerOff} {
		t.Run(power, func(t *testing.T) {
			g, pcKey := finalRig(t, nil)
			g.start()
			waitFor(t, "первый отчёт", func() bool { return reportCount(g) == 1 })
			if !g.l.FinalReport(power, g.clock.Now(), 5*time.Second) {
				t.Fatal("последний отчёт не ушёл")
			}
			g.clock.Add(46 * time.Second)
			waitFor(t, "обычный отчёт без события выхода из сна", func() bool { return reportCount(g) == 3 })
			if rep := lastReport(t, g, pcKey); rep.Power != "" {
				t.Fatalf("отчёт с power: %+v", rep)
			}
		})
	}
}

// Ловит (FB-57): соединение оборвалось на ответе телефону — ответ теряется, время уже добавлено, а телефон
// пишет «ждёт: компьютер не в сети».
func TestReplyRetriedOnBrokenConnection(t *testing.T) {
	phone := mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) {
		g.h.st, pcKey = pairedState(t, g.r, phone, 0)
		g.r.replyBreak = 1
	})
	g.start()
	res, data := g.cmdReply(phone, pcKey, cmdData(1, g.clock.Ms(), 3, `"delta":15`))
	if !res.OK {
		t.Fatalf("ответ: %s", data)
	}
	if _, applied, _, _ := g.h.get(); len(applied) != 1 {
		t.Fatalf("применено %v, ждали один раз", applied)
	}
}

// Ловит (FB-55, протокол 1.8): breakSet без on, с on не true/false или с delta доходит до службы; значение
// теряется по дороге; отчёт не несёт breaks.
func TestLinkBreakSet(t *testing.T) {
	phone := mustKey(t)
	var pcKey *ecdsa.PrivateKey
	g := newRig(t, func(g *rig) { g.h.st, pcKey = pairedState(t, g.r, phone, 0) })
	g.start()
	for i, st := range []struct {
		seq    int64
		fields string
		code   string
		breaks string
	}{
		{1, `"op":"breakSet","on":false`, "", BreaksOff},
		{2, `"op":"breakSet","on":true`, "", BreaksOn},
		{3, `"op":"breakSet"`, ErrCodeRange, ""},
		{3, `"op":"breakSet","on":"true"`, ErrCodeRange, ""},
		{3, `"op":"breakSet","on":null`, ErrCodeRange, ""},
		{3, `"op":"breakSet","delta":5,"on":true`, ErrCodeRange, ""},
	} {
		res, data := g.cmdReply(phone, pcKey, cmdData(st.seq, g.clock.Ms(), 3, st.fields))
		if res.Error != st.code {
			t.Fatalf("шаг %d: %s", i, data)
		}
		if st.code == "" && (res.Report == nil || res.Report.Children[0].Breaks != st.breaks) {
			t.Fatalf("шаг %d, отчёт: %s", i, data)
		}
	}
	if _, applied, _, _ := g.h.get(); strings.Join(applied, " ") != "1:breakSet=false 2:breakSet=true" {
		t.Fatalf("применены %v", applied)
	}
}
