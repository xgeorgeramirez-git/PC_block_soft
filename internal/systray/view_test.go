package systray

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"pcblock/internal/core"
	"pcblock/internal/ipc"
)

func okStatus(remainingS, limitS int) ipc.ChildStatus {
	d := core.Decision{Status: core.StatusOK, RemainingS: remainingS, LimitS: limitS}
	if remainingS <= core.LowRemainingS {
		d.Status = core.StatusLow
	}
	return ipc.ChildStatusFrom("Миша", d)
}

// Ловит: значок показывает не то, что сказала служба: цвет не по остатку (ТЗ 8.2.1 п. 1, D-130),
// надпись не по FR-7 (минуты до 99, от 100 целые часы), подсказка без остатка; пауза и запретные
// часы рисуются серым «нет данных» (R-8). Status — цвет полосы мини-панели, он прежний (П7).
func TestDisplayFor(t *testing.T) {
	timeUp := ipc.ChildStatusFrom("Миша", core.Decision{
		Status: core.StatusTimeUp, Lock: core.LockTimeUp, Reason: core.ReasonTimeUp, LimitS: 7200,
	})
	bypass := ipc.ChildStatusFrom("Миша", core.Decision{
		Status: core.StatusBypass, Lock: core.LockBypass, Reason: core.ReasonBypass, RemainingS: 3000, LimitS: 7200,
	})
	paused := ipc.ChildStatusFrom("Миша", core.Decision{
		Status: core.StatusPaused, RemainingS: 3000, LimitS: 7200, PauseUntil: "18:00",
	})
	forbidden := ipc.ChildStatusFrom("Миша", core.Decision{
		Status: core.StatusForbidden, Lock: core.LockForbidden, Reason: core.ReasonForbidden, RemainingS: 3000, LimitS: 7200,
	})
	cases := []struct {
		name    string
		st      ipc.ChildStatus
		label   string
		tone    IconTone
		status  Status
		tooltip string
	}{
		{"много времени", okStatus(85*60, 7200), "85", ToneGreen, StatusNormal, "Осталось 1 ч 25 мин из 2 ч"},
		{"больше ста минут", okStatus(125*60, 10800), "2ч", ToneGreen, StatusNormal, "Осталось 2 ч 05 мин из 3 ч"},
		{"чуть больше часа", okStatus(60*60+1, 7200), "61", ToneGreen, StatusNormal, "Осталось 1 ч 01 мин из 2 ч"},
		{"ровно час", okStatus(60*60, 7200), "60", ToneBlue, StatusNormal, "Осталось 1 ч 00 мин из 2 ч"},
		{"меньше часа", okStatus(45*60, 7200), "45", ToneBlue, StatusNormal, "Осталось 45 мин из 2 ч"},
		{"ровно порог", okStatus(15*60, 7200), "15", ToneRed, StatusLow, "Осталось 15 мин из 2 ч"},
		{"чуть меньше порога", okStatus(14*60+59, 7200), "15", ToneRed, StatusLow, "Осталось 15 мин из 2 ч"},
		{"чуть больше порога", okStatus(15*60+1, 7200), "16", ToneBlue, StatusNormal, "Осталось 16 мин из 2 ч"},
		{"остались секунды", okStatus(5, 7200), "1", ToneRed, StatusLow, "Осталось 1 мин из 2 ч"},
		{"время вышло", timeUp, "0", ToneRed, StatusOut, core.ReasonTimeUp},
		{"блокировка за обход", bypass, "0", ToneRed, StatusOut, core.ReasonBypass},
		{"без лимита", ipc.ChildStatusFrom("Миша", core.Decision{Status: core.StatusUnlimited, Unlimited: true}), "∞", ToneGreen, StatusNormal, "Сегодня без ограничений по времени"},
		{"пауза", paused, "", TonePause, StatusNormal, "Пауза. Ограничения не действуют"},
		{"запретные часы", forbidden, "", ToneForbidden, StatusNormal, core.ReasonForbidden},
		{"правила не прочитаны", ipc.ChildStatusFrom("Миша", core.Decision{Status: core.StatusSafe, Unlimited: true}), "", TonePause, StatusPaused, "Ограничения сейчас не действуют"},
		{"учётка стала администратором", ipc.ChildStatusAdmin("Миша"), "", TonePause, StatusPaused, "Администратор: ограничения не действуют"},
		{"не детская учётка", ipc.ChildStatusNotChild(), "", ToneNotChild, StatusNotChild, "PC Block: настройки для родителя"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := DisplayFor(c.st)
			if d.Label != c.label || d.Tone != c.tone || d.Status != c.status || d.Tooltip != c.tooltip {
				t.Fatalf("получили {%q %v %v %q}, ждали {%q %v %v %q}", d.Label, d.Tone, d.Status, d.Tooltip, c.label, c.tone, c.status, c.tooltip)
			}
		})
	}
}

// Ловит (R-8): новый статус службы (ipc.Status*) значок не знает и рисует серым «нет данных».
// Список статусов читается из исходника ipc, а не переписывается руками: добавленный там
// статус без строки здесь роняет тест.
func TestDisplayForCoversEveryIPCStatus(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "ipc", "commands.go"))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?m)^\s*Status[A-Za-z]+\s*=\s*"([^"]+)"`)
	found := re.FindAllStringSubmatch(string(src), -1)
	if len(found) < 10 {
		t.Fatalf("в ipc/commands.go найдено статусов %d, ждали не меньше 10", len(found))
	}
	want := map[string]IconTone{
		ipc.StatusOK:        ToneGreen,
		ipc.StatusLow:       ToneRed,
		ipc.StatusTimeUp:    ToneRed,
		ipc.StatusForbidden: ToneForbidden,
		ipc.StatusBypass:    ToneRed,
		ipc.StatusUnlimited: ToneGreen,
		ipc.StatusPaused:    TonePause,
		ipc.StatusSafe:      TonePause,
		ipc.StatusAdmin:     TonePause,
		ipc.StatusNotChild:  ToneNotChild,
	}
	for _, m := range found {
		name := m[1]
		tone, ok := want[name]
		if !ok {
			t.Errorf("статус службы %q: значок не знает, какого он цвета (добавьте строку в тест и в DisplayFor)", name)
			continue
		}
		st := ipc.ChildStatus{Name: "Миша", Status: name, RemainingS: 85 * 60, LimitS: 7200, Tooltip: "из службы"}
		switch name {
		case ipc.StatusLow:
			st.RemainingS = 10 * 60
		case ipc.StatusTimeUp:
			st.RemainingS, st.Lock = 0, ipc.LockTimeUp
		case ipc.StatusBypass:
			st.Lock = ipc.LockBypass
		case ipc.StatusUnlimited, ipc.StatusSafe, ipc.StatusAdmin:
			st.Unlimited = true
		}
		if got := DisplayFor(st).Tone; got != tone {
			t.Errorf("статус службы %q: тон значка %v, ждали %v", name, got, tone)
		}
	}
}

// Ловит: значок и служба расходятся в границах (15 мин, ноль) или в цифрах, потому что
// считают остаток по-разному: на каждой секунде остатка цвет значка должен совпасть со
// статусом службы, а подсказка начинаться с её подсказки.
func TestDisplayForAgreesWithServiceEverySecond(t *testing.T) {
	const limit = 3 * 3600
	for rem := 0; rem <= limit; rem++ {
		d := core.Decision{Status: core.StatusOK, RemainingS: rem, LimitS: limit}
		switch {
		case rem == 0:
			d.Status, d.Lock, d.Reason = core.StatusTimeUp, core.LockTimeUp, core.ReasonTimeUp
		case rem <= core.LowRemainingS:
			d.Status = core.StatusLow
		}
		st := ipc.ChildStatusFrom("Миша", d)
		got := DisplayFor(st)
		want := map[string]Status{ipc.StatusOK: StatusNormal, ipc.StatusLow: StatusLow, ipc.StatusTimeUp: StatusOut}[st.Status]
		if got.Status != want {
			t.Fatalf("остаток %d с: служба %q, значок %v, ждали %v", rem, st.Status, got.Status, want)
		}
		// Тон — независимым литеральным правилом: минуты вверх до целой, > 60 зелёный, > 15 синий.
		mins := (rem + 59) / 60
		wantTone := ToneRed
		if mins > 60 {
			wantTone = ToneGreen
		} else if mins > 15 {
			wantTone = ToneBlue
		}
		if got.Tone != wantTone {
			t.Fatalf("остаток %d с: тон значка %v, ждали %v", rem, got.Tone, wantTone)
		}
		if !strings.HasPrefix(got.Tooltip, st.Tooltip) {
			t.Fatalf("остаток %d с: подсказка значка %q не начинается с подсказки службы %q", rem, got.Tooltip, st.Tooltip)
		}
		if ceilMin(rem) < 100 && got.Label != st.Label {
			t.Fatalf("остаток %d с: надпись значка %q, службы %q", rem, got.Label, st.Label)
		}
	}
}

// Ловит: пустое или неизвестное состояние службы роняет значок или рисует цифры из воздуха.
func TestDisplayForUnknownStatusDoesNotLie(t *testing.T) {
	for _, st := range []ipc.ChildStatus{{}, {Status: "futureStatus", RemainingS: 600}} {
		d := DisplayFor(st)
		if d.Label != "" || d.Status != StatusNormal || d.Tone != ToneNoData || d.Tooltip != tooltipWaiting {
			t.Fatalf("незнакомое состояние %q: %+v", st.Status, d)
		}
	}
}

// Ловит: значок до первого ответа службы показывает чужие цифры; после обрыва связи
// вечно держит старый остаток; после возвращения связи не обновляется.
func TestTrackerDisplay(t *testing.T) {
	var tr Tracker
	t0 := time.Date(2026, 10, 19, 15, 0, 0, 0, time.UTC)

	if d := tr.Display(t0); d.Label != "" || d.Tone != ToneNoData || d.Tooltip != tooltipWaiting {
		t.Fatalf("до ответа службы: %+v", d)
	}
	tr.OnError()
	if d := tr.Display(t0); d.Label != "" || d.Tooltip != tooltipNoData {
		t.Fatalf("первый опрос не удался: %+v", d)
	}

	tr.OnStatus(t0, okStatus(85*60, 7200))
	if d := tr.Display(t0); d.Label != "85" {
		t.Fatalf("после ответа: %+v", d)
	}
	tr.OnError()
	if d := tr.Display(t0.Add(StaleAfter)); d.Label != "85" {
		t.Fatalf("один неудачный опрос не должен стирать цифры: %+v", d)
	}
	if d := tr.Display(t0.Add(StaleAfter + time.Second)); d.Label != "" || d.Tone != ToneNoData || d.Tooltip != tooltipNoData {
		t.Fatalf("через %v без ответа цифры устарели: %+v", StaleAfter, d)
	}
	tr.OnStatus(t0.Add(time.Minute), okStatus(80*60, 7200))
	if d := tr.Display(t0.Add(time.Minute)); d.Label != "80" {
		t.Fatalf("связь вернулась: %+v", d)
	}
}

func TestSnapshotFreshness(t *testing.T) {
	var tr Tracker
	t0 := time.Date(2026, 10, 19, 15, 0, 0, 0, time.UTC)
	if s := tr.Snapshot(t0); s.Has || s.Fresh || s.Failed {
		t.Fatalf("пустой: %+v", s)
	}
	tr.OnStatus(t0, ipc.ChildStatusNotChild())
	if s := tr.Snapshot(t0.Add(StaleAfter)); !s.Has || !s.Fresh || s.Failed {
		t.Fatalf("свежий: %+v", s)
	}
	if s := tr.Snapshot(t0.Add(StaleAfter + time.Nanosecond)); s.Fresh {
		t.Fatalf("устаревший: %+v", s)
	}
}

func TestPollIntervalWithinFirstIconDeadline(t *testing.T) {
	// ТЗ 8.2.1 п.1: значок появляется не позже 10 с; цифры не должны ждать дольше двух опросов.
	if 2*PollEvery > 10*time.Second || StaleAfter < 2*PollEvery {
		t.Fatalf("PollEvery=%v StaleAfter=%v", PollEvery, StaleAfter)
	}
}

// Ловит (ТЗ 8.2.1 п. 2, R6, T7-11): подсказка значка не показывает остаток игр и видео (служба
// строки дописывает, а значок строит подсказку сам), показывает их без лимита или при блокировке.
// Ожидания — литералы.
func TestDisplayForLimitLines(t *testing.T) {
	base := core.Decision{Status: core.StatusOK, RemainingS: 85 * 60, LimitS: 7200,
		GamesRemainingS: 1200, GamesLimitS: 3600, VideoRemainingS: 600, VideoLimitS: 1200}
	onlyVideo := base
	onlyVideo.GamesUnlimited, onlyVideo.GamesRemainingS, onlyVideo.GamesLimitS = true, 0, 0
	videoOver := onlyVideo
	videoOver.VideoRemainingS, videoOver.CloseVideo = 0, true
	videoZero := onlyVideo
	videoZero.VideoRemainingS, videoZero.VideoLimitS, videoZero.CloseVideo = 0, 0, true
	gamesOver := base
	gamesOver.GamesRemainingS, gamesOver.GamesLimitS, gamesOver.CloseGames = 0, 0, true
	gamesOver.VideoUnlimited, gamesOver.VideoRemainingS, gamesOver.VideoLimitS = true, 0, 0
	noLimits := base
	noLimits.GamesUnlimited, noLimits.VideoUnlimited = true, true
	low := base
	low.Status, low.RemainingS = core.StatusLow, 14*60+1
	timeUp := base
	timeUp.Status, timeUp.Lock, timeUp.Reason, timeUp.RemainingS = core.StatusTimeUp, core.LockTimeUp, core.ReasonTimeUp, 0
	unlimited := base
	unlimited.Status, unlimited.Unlimited = core.StatusUnlimited, true
	cases := []struct {
		name string
		d    core.Decision
		want string
	}{
		{"игры и видео", base, "Осталось 1 ч 25 мин из 2 ч\nИгры: 20 мин\nВидео: 10 мин"},
		{"только видео", onlyVideo, "Осталось 1 ч 25 мин из 2 ч\nВидео: 10 мин"},
		{"видео исчерпано", videoOver, "Осталось 1 ч 25 мин из 2 ч\nВидео: 0 мин"},
		{"видео запрещено совсем", videoZero, "Осталось 1 ч 25 мин из 2 ч\nВидео: 0 мин"},
		{"игры исчерпаны", gamesOver, "Осталось 1 ч 25 мин из 2 ч\nИгры: 0 мин"},
		{"без лимитов игр и видео", noLimits, "Осталось 1 ч 25 мин из 2 ч"},
		{"мало времени", low, "Осталось 15 мин из 2 ч\nИгры: 20 мин\nВидео: 10 мин"},
		{"время вышло", timeUp, core.ReasonTimeUp},
		{"без ограничений", unlimited, "Сегодня без ограничений по времени"},
	}
	for _, c := range cases {
		got := DisplayFor(ipc.ChildStatusFrom("Миша", c.d)).Tooltip
		if got != c.want {
			t.Errorf("%s: подсказка %q, ждали %q", c.name, got, c.want)
		}
		if n := len(utf16.Encode([]rune(got))); n > 127 {
			t.Errorf("%s: подсказка занимает %d знаков UTF-16, поле вмещает 127", c.name, n)
		}
	}
	// Пауза (подсказку объясняет служба) и перерыв на отдых (экран при идущем времени): строк
	// лимитов нет.
	paused := base
	paused.Status, paused.Unlimited = core.StatusSafe, true
	rest := base
	rest.Lock, rest.Reason = core.LockRest, "Перерыв на отдых"
	for name, d := range map[string]core.Decision{"пауза": paused, "перерыв": rest} {
		if got := DisplayFor(ipc.ChildStatusFrom("Миша", d)).Tooltip; strings.Contains(got, "Видео") || strings.Contains(got, "Игры") {
			t.Errorf("%s: подсказка %q со строками лимитов", name, got)
		}
	}
}
