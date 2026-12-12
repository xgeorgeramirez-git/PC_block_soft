package guard

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"pcblock/internal/core"
	"pcblock/internal/ipc"
	"pcblock/internal/systray"
)

// Короткие плашки, плашка 1 мин и табло в стиле «Игрового лобби» (ТЗ 8.0 п. 1, 8.2.2; D-127, D-131).
// Ожидания — литералы из ТЗ и макета 0.8.7 (plans/design-0.8.7/plates.py, boards.py).

// noticeModel — модель с идущим временем (остаток remS) и показанным сообщением службы text.
func noticeModel(d core.Decision, text string) *WarningView {
	m := NewModel()
	m.OnDecision(t0, d, false, nil)
	m.OnPlateNotice(t0, text)
	return m.View(t0).Warning
}

// Ловит (8.2.2 п. 5, D-131): у короткой плашки не тот стикер, заголовок, цвет или строка под заголовком;
// «Осталось …» не из остатка службы (не тот источник или округление вниз), есть без лимита или при паузе;
// после «Пауза 1 ч» нет «Ограничения не действуют до 16:30»; текст службы (GuardState.Plate) подменён
// заголовком; сбой кнопки без стикера 084 или без причины словами службы.
func TestLobbyShortPlates(t *testing.T) {
	paused := runningDecision(3000)
	paused.Status, paused.PauseUntil = core.StatusPaused, "16:30"
	unlimited := runningDecision(0)
	unlimited.Unlimited, unlimited.Status = true, core.StatusUnlimited
	for _, c := range []struct {
		name                string
		d                   core.Decision
		text                string
		title, sub, sticker string
		accent              uint32
	}{
		{"убрано", runningDecision(2400), "Убрано 15 минут", "Убрано 15 минут", "Осталось 40 мин", "023", 0xFFB199},
		{"убрано, остаток вверх", runningDecision(5041), "Убрано 15 минут", "Убрано 15 минут", "Осталось 1 ч 25 мин", "023", 0xFFB199},
		{"доп. время убрано", runningDecision(2400), "Доп. время убрано", "Доп. время убрано", "Осталось 40 мин", "023", 0xFFB199},
		{"пауза закончилась", runningDecision(4200), "Пауза закончилась", "Пауза закончилась", "Осталось 1 ч 10 мин", "093", 0xFFFFFF},
		{"пауза", paused, "Пауза 1 ч", "Пауза 1 ч", "Ограничения не действуют до 16:30", "050", 0xFFE066},
		{"пауза без срока", runningDecision(3000), "Пауза 15 мин", "Пауза 15 мин", "", "050", 0xFFE066},
		{"запрет снят", runningDecision(3000), "Сегодня запретные часы не действуют", "Запретные часы сегодня не действуют",
			"Родитель снял запрет на сегодня", "033", 0x9FF0C4},
		{"убрано без лимита", unlimited, "Убрано 15 минут", "Убрано 15 минут", "", "023", 0xFFB199},
		{"незнакомое сообщение", runningDecision(3000), "Что-то новое", "Что-то новое", "", "093", 0xFFFFFF},
	} {
		w := noticeModel(c.d, c.text)
		if w == nil || w.Kind != ipc.PlateNotice || w.Text != c.text || w.Title != c.title || w.Sub != c.sub ||
			w.Sticker != c.sticker || w.Accent != c.accent || w.Frames <= 0 || w.Sound {
			t.Errorf("%s: %+v", c.name, w)
			continue
		}
		lc := LobbyOf(w)
		if lc.Shape != LobbyShort || lc.Title != c.title || lc.Text != c.sub || lc.Close != ButtonPlateClose || lc.Accent != c.accent {
			t.Errorf("%s: содержимое окна %+v", c.name, lc)
		}
	}
	// Сбой кнопки: заголовок «Не получилось», строка — стандартная или словами службы.
	for _, c := range []struct{ text, sub string }{
		{"Не получилось. Попробуй ещё раз", "Попробуй ещё раз."},
		{"Копилка пуста", "Копилка пуста"},
	} {
		m := NewModel()
		m.OnDecision(t0, runningDecision(3000), false, nil)
		m.OnPlateFailed(t0, c.text)
		w := m.View(t0).Warning
		if w == nil || w.Kind != ipc.PlateNotice || w.Text != c.text || w.Title != "Не получилось" || w.Sub != c.sub ||
			w.Sticker != "084" || w.Accent != 0xFFB199 {
			t.Errorf("сбой %q: %+v", c.text, w)
		}
	}
}

// Ловит (PL-81, 8.2.2 п. 5): страж выбирает стикер короткой плашки по словам текста службы, а не по
// виду из команды (ipc.GuardCommand.Notice): другая формулировка у отправителя даёт чужой стикер;
// незнакомый вид угадывается по тексту; незнакомый текст без вида показан как «Пауза закончилась»
// (со строкой «Осталось …»), а не нейтрально. Пустой вид (старая служба) — разбор текста, как прежде.
func TestNoticeKindPicksView(t *testing.T) {
	for _, c := range []struct {
		name, kind, text    string
		title, sub, sticker string
		accent              uint32
	}{
		{"добавлено", ipc.NoticeAdded, "Добавлено 30 минут", "Добавлено 30 минут", "Осталось 1 ч 00 мин", "017", 0x9FF0C4},
		{"добавлено без числа", ipc.NoticeAdded, "Время добавлено", "Время добавлено", "Осталось 1 ч 00 мин", "017", 0x9FF0C4},
		{"убрано другими словами", ipc.NoticeRemoved, "Минус 15 минут", "Минус 15 минут", "Осталось 1 ч 00 мин", "023", 0xFFB199},
		{"пауза другими словами", ipc.NoticePause, "Перерыв в ограничениях", "Перерыв в ограничениях", "", "050", 0xFFE066},
		{"пауза закончилась другими словами", ipc.NoticePauseEnded, "Пауза окончена", "Пауза окончена", "Осталось 1 ч 00 мин", "093", 0xFFFFFF},
		{"запрет снят другими словами", ipc.NoticeNoForbidden, "Запрет снят", "Запретные часы сегодня не действуют",
			"Родитель снял запрет на сегодня", "033", 0x9FF0C4},
		{"незнакомый вид не угадывается", "fromTheFuture", "Пауза закончилась", "Пауза закончилась", "", "093", 0xFFFFFF},
		{"старая служба: вид по тексту", "", "Пауза закончилась", "Пауза закончилась", "Осталось 1 ч 00 мин", "093", 0xFFFFFF},
		{"старая служба: убрано по тексту", "", "Убрано 15 минут", "Убрано 15 минут", "Осталось 1 ч 00 мин", "023", 0xFFB199},
		{"старая служба: незнакомый текст", "", "Что-то новое", "Что-то новое", "", "093", 0xFFFFFF},
	} {
		r := newCtRig()
		r.svc.status = ctRunningStatus(3600)
		r.svc.cmds = []ipc.GuardCommand{{Kind: ipc.GuardCmdNotice, Notice: c.kind, Text: c.text}}
		w := r.poll().Warning
		if w == nil || w.Title != c.title || w.Sub != c.sub || w.Sticker != c.sticker || w.Accent != c.accent || w.Sound {
			t.Errorf("%s: %+v", c.name, w)
		}
	}
}

// Ловит (8.2.2 п. 5, D-131): у «Добавлено N минут» нет стикера 017, зелёного заголовка или строки
// «Осталось …» с остатком сразу после добавления; строка не обновляется со статусом службы; в окне нет
// крестика или он не закрывает плашку.
func TestLobbyAddedPlate(t *testing.T) {
	m := NewModel()
	m.OnDecision(t0, runningDecision(300), false, nil)
	m.OnDecision(at(time.Second), runningDecision(5100), false, nil) // служба уже прибавила 80 минут
	m.OnExtraAdded(at(time.Second), 80)
	w := m.View(at(time.Second)).Warning
	if w == nil || w.Kind != ipc.PlateAdded || w.Text != "Добавлено 80 минут" || w.Title != "Добавлено 80 минут" ||
		w.Sub != "Осталось 1 ч 25 мин" || w.Sticker != "017" || w.Accent != 0x9FF0C4 || w.Sound {
		t.Fatalf("плашка %+v", w)
	}
	if lc := LobbyOf(w); lc.Shape != LobbyShort || lc.Close != ButtonWarningClose {
		t.Fatalf("содержимое окна %+v", lc)
	}
	m.OnDecision(at(2*time.Second), runningDecision(5040), false, nil)
	if w := m.View(at(2 * time.Second)).Warning; w == nil || w.Sub != "Осталось 1 ч 24 мин" {
		t.Fatalf("строка не идёт со статусом службы: %+v", w)
	}
	m.Press(at(3*time.Second), ButtonWarningClose, "")
	if w := m.View(at(3 * time.Second)).Warning; w != nil {
		t.Fatalf("крестик не закрыл «Добавлено»: %+v", w)
	}
}

// Ловит (8.2.2 п. 4): плашка 1 мин без стикера 031, без крупного отсчёта «00:59», с крестиком; заголовок
// не по событию; кнопки не тех тонов; нет подсказки, почему копилка недоступна перед запретными часами;
// текст для GuardState изменился.
func TestLobbyOneMinute(t *testing.T) {
	for _, c := range []struct {
		event, title string
		bonus        int
		hint         string
		tones        []int
	}{
		{ipc.WarnEventLimit, "Осталась 1 минута", 45, "", []int{lobbyGreen, lobbyGold}},
		{ipc.WarnEventGames, "Осталась 1 минута на игры", 0, "", []int{lobbyGold}},
		{ipc.WarnEventVideo, "Осталась 1 минута на видео и соцсети", 0, "", []int{lobbyGold}},
		{ipc.WarnEventForbidden, "Через минуту запретные часы", 45, "Из копилки можно взять, когда закончатся запретные часы", []int{lobbyGold}},
		{ipc.WarnEventForbidden, "Через минуту запретные часы", 0, "", []int{lobbyGold}},
		{ipc.WarnEventPause, "Через минуту закончится пауза", 0, "", []int{lobbyGold}},
	} {
		name := fmt.Sprintf("%s копилка %d", c.event, c.bonus)
		m := NewModel()
		d := runningDecision(59)
		d.GamesRemainingS, d.VideoRemainingS, d.BonusBalance = 59, 59, c.bonus
		if c.event == ipc.WarnEventPause {
			d.Status = core.StatusPaused // предупреждение о конце паузы живёт только в паузе
		}
		m.OnWarnings(t0, d, false, []Incoming{{Threshold: 1, Text: "Текст службы", Event: c.event, EventS: 59}})
		w := m.View(t0).Warning
		if w == nil || w.Kind != ipc.PlateOneMinute || w.Title != c.title || w.Sub != "Сохрани игру." || w.Hint != c.hint ||
			w.Sticker != "031" || w.Accent != 0xFFE066 || !strings.HasSuffix(w.Text, ": 0:59") {
			t.Errorf("%s: %+v", name, w)
			continue
		}
		lc := LobbyOf(w)
		if lc.Shape != LobbyMinute || lc.Count != "00:59" || lc.Close != ButtonNone || len(lc.Btns) != len(c.tones) {
			t.Errorf("%s: содержимое окна %+v", name, lc)
			continue
		}
		for i, b := range lc.Btns {
			if lobbyBtnTone(b.Button) != c.tones[i] {
				t.Errorf("%s: кнопка %q тона %d, ждали %d", name, b.Label, lobbyBtnTone(b.Button), c.tones[i])
			}
		}
	}
	if got := twoDigitClock("10:05"); got != "10:05" {
		t.Fatalf("двузначные минуты: %q", got)
	}
}

// Ловит (8.0 п. 1, 8.2.2 п. 1, 6, 7): стикер табло не по остатку (больше 15 минут 093, 15 и меньше 031),
// перед запретными часами не 104, отдых не 112; заголовок табло с двоеточием или не по событию; нет
// значка раздела у игр, видео и ночи; цифры и заголовок при 15 минутах не светло-красные и золотые;
// отдых окрашен тревогой.
func TestLobbyBoards(t *testing.T) {
	dec := func(rem int, event string) core.Decision {
		d := runningDecision(rem)
		d.GamesRemainingS, d.VideoRemainingS = rem, rem
		if event == ipc.WarnEventPause {
			d.Status = core.StatusPaused // предупреждение о конце паузы живёт только в паузе
		}
		return d
	}
	for _, c := range []struct {
		name, event       string
		secs              int
		title, tag, stick string
		digits, accent    uint32
	}{
		{"30 минут", ipc.WarnEventLimit, 1800, "ОСТАЛОСЬ ВРЕМЕНИ", "", "093", 0xFFFFFF, 0xFFFFFF},
		{"15 минут 1 с", ipc.WarnEventLimit, 901, "ОСТАЛОСЬ ВРЕМЕНИ", "", "093", 0xFFFFFF, 0xFFFFFF}, // минуты вверх: 16
		{"15 минут", ipc.WarnEventLimit, 900, "ОСТАЛОСЬ ВРЕМЕНИ", "", "031", 0xFFB199, 0xFFE066},
		{"5 минут", ipc.WarnEventLimit, 300, "ОСТАЛОСЬ ВРЕМЕНИ", "", "031", 0xFFB199, 0xFFE066},
		{"игры", ipc.WarnEventGames, 900, "ОСТАЛОСЬ НА ИГРЫ", TagGame, "031", 0xFFB199, 0xFFE066},
		{"видео", ipc.WarnEventVideo, 1800, "ОСТАЛОСЬ НА ВИДЕО", TagVideo, "093", 0xFFFFFF, 0xFFFFFF},
		{"запретные часы", ipc.WarnEventForbidden, 900, "ДО ЗАПРЕТНЫХ ЧАСОВ", TagNight, "104", 0xFFB199, 0xFFE066},
		{"конец паузы", ipc.WarnEventPause, 1800, "ДО КОНЦА ПАУЗЫ", "", "093", 0xFFFFFF, 0xFFFFFF},
		{"конец паузы 5", ipc.WarnEventPause, 300, "ДО КОНЦА ПАУЗЫ", "", "031", 0xFFB199, 0xFFE066},
		{"отдых", ipc.WarnEventRest, 300, "ПОРА ОТДОХНУТЬ", "", "112", 0xFFFFFF, 0xFFFFFF},
	} {
		m := NewModel()
		thr := map[int]int{1800: 30, 901: 30, 900: 15, 300: 5}[c.secs]
		m.OnWarnings(t0, dec(c.secs, c.event), false, []Incoming{{Threshold: thr, Text: "Строка службы", Event: c.event, EventS: c.secs}})
		w := m.View(t0).Warning
		if w == nil || w.Board == nil || w.Title != c.title || w.Tag != c.tag || w.Sticker != c.stick || w.Frames <= 0 || !w.Sound {
			t.Errorf("%s: %+v", c.name, w)
			continue
		}
		lc := LobbyOf(w)
		if lc.Shape != LobbyBoard || lc.Title != c.title || lc.Text != "Строка службы" || lc.DigitRGB != c.digits ||
			lc.Accent != c.accent || lc.Close != ButtonWarningClose || strings.Contains(lc.Title, ":") {
			t.Errorf("%s: содержимое окна %+v", c.name, lc)
		}
	}
	// Время вышло на табло (0 секунд): «ВРЕМЯ ВЫШЛО», тревожный стикер.
	if got := boardTitle(ipc.WarnEventLimit, systray.StatusOut); got != "ВРЕМЯ ВЫШЛО" {
		t.Fatalf("заголовок при нуле %q", got)
	}
	if got := boardSticker(false, false, systray.StatusOut); got != "031" {
		t.Fatalf("стикер при нуле %q", got)
	}
}

// Ловит (доступность, заголовок окна для экранного диктора): у плашки про программу или сайт без
// заголовка в заголовке окна ведущее «: » (склейка «<заголовок>: <текст>» с пустым заголовком);
// у плашки без строки под заголовком хвостовое «: »; заголовок или строка потеряны; в заголовок окна
// попали цифры табло или отсчёт плашки 1 мин (меняются каждую секунду — диктору не повторять).
func TestLobbySpeech(t *testing.T) {
	blocked := func(pl ipc.BlockedPlate) *WarningView {
		m := NewModel()
		m.OnDecision(t0, runningDecision(3600), false, nil)
		m.OnBlocked(t0, pl)
		return m.View(t0).Warning
	}
	minute := func() *WarningView {
		m := NewModel()
		m.OnWarnings(t0, runningDecision(59), false, []Incoming{{Threshold: 1, Text: "Текст службы", Event: ipc.WarnEventLimit, EventS: 59}})
		return m.View(t0).Warning
	}
	board := func() *WarningView {
		m := NewModel()
		m.OnWarnings(t0, runningDecision(1800), false, []Incoming{{Threshold: 30, Text: "Строка службы", Event: ipc.WarnEventLimit, EventS: 1800}})
		return m.View(t0).Warning
	}
	for _, c := range []struct {
		name string
		w    *WarningView
		want string
	}{
		{"программа без заголовка", blocked(ipc.BlockedPlate{Kind: ipc.BlockedUnknown, Text: "Программа «SuperGame» новая. Родитель должен решить, можно ли её запускать",
			ShowS: 15, Path: `c:\x.exe`, CanAsk: true}),
			"Программа «SuperGame» новая. Родитель должен решить, можно ли её запускать"},
		{"сайт без заголовка", blocked(ipc.BlockedPlate{Kind: ipc.BlockedSite, Text: "Сайт games.example запрещён", ShowS: 15}),
			"Сайт games.example запрещён"},
		{"решение с заголовком", blocked(ipc.BlockedPlate{Kind: ipc.BlockedDecided, Title: "Можно", Text: "Родитель разрешил SuperGame", Allowed: true, ShowS: 15}),
			"Можно: Родитель разрешил SuperGame"},
		{"короткая с «Осталось»", noticeModel(runningDecision(2400), "Убрано 15 минут"), "Убрано 15 минут: Осталось 40 мин"},
		{"короткая без строки", noticeModel(runningDecision(3000), "Пауза 15 мин"), "Пауза 15 мин"},
		{"плашка 1 мин", minute(), "Осталась 1 минута: Сохрани игру."},
		{"табло", board(), "ОСТАЛОСЬ ВРЕМЕНИ: Строка службы"},
	} {
		if c.w == nil {
			t.Errorf("%s: плашки нет", c.name)
			continue
		}
		if got := lobbySpeech(LobbyOf(c.w)); got != c.want {
			t.Errorf("%s: заголовок окна %q, ждали %q", c.name, got, c.want)
		}
	}
	for _, c := range []struct {
		lc   LobbyContent
		want string
	}{
		{LobbyContent{Text: "Только текст"}, "Только текст"},
		{LobbyContent{Title: "Только заголовок"}, "Только заголовок"},
		{LobbyContent{}, ""},
	} {
		if got := lobbySpeech(c.lc); got != c.want {
			t.Errorf("%+v: заголовок окна %q, ждали %q", c.lc, got, c.want)
		}
	}
}

// Ловит: стикеры новых плашек и табло не встроены в страж (кадров нет — плашка без стикера) или длиннее
// 90 кадров (бюджет памяти плашки, PlaqueMemoryBudget).
func TestLobbyStickersEmbedded(t *testing.T) {
	for _, n := range []string{stickerAdded, stickerRemoved, stickerPause, stickerPauseEnded, stickerNoForbidden,
		stickerFailed, stickerOneMinute, stickerCalm, stickerWorried, stickerForbidden, stickerRest} {
		if f := stickerFrames(n); f <= 0 || f > 3*StickerFPS {
			t.Errorf("стикер %s: %d кадров", n, f)
		}
	}
}

// Ловит: окна плашек делятся не так — короткая плашка или плашка 1 мин уходят в окно плашек про программы
// (их звук «Восклицание»), табло — не в окно табло.
func TestSplitPlaqueLobbyKinds(t *testing.T) {
	short := noticeModel(runningDecision(3000), "Пауза закончилась")
	if b, x, p := SplitPlaque(short); b != nil || x != short || p != nil {
		t.Fatalf("короткая плашка: %v %v %v", b, x, p)
	}
	m := NewModel()
	m.OnWarnings(t0, runningDecision(1800), false, []Incoming{{Threshold: 30, Text: "x", Event: ipc.WarnEventLimit, EventS: 1800}})
	board := m.View(t0).Warning
	if b, x, p := SplitPlaque(board); b != board || x != nil || p != nil {
		t.Fatalf("табло: %v %v %v", b, x, p)
	}
	blocked := &WarningView{Kind: ipc.BlockedSite, Sticker: "110", Buttons: []ButtonView{}}
	if b, x, p := SplitPlaque(blocked); b != nil || x != nil || p != blocked {
		t.Fatalf("плашка про сайт: %v %v %v", b, x, p)
	}
}
