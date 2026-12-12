package service

import (
	"strings"
	"testing"

	"pcblock/internal/core"
	"pcblock/internal/ipc"
	"pcblock/internal/remote"
)

// Статистика группы (FR-50, П1, PL-92): группа — одна строка «Итогов» внутри каждой категории,
// прошлые дни тоже, история не переписывается («Разъединить» — снова по отдельности).

// groupStatsRows — строки «Итогов» за период: сегодня из базы, прошлые дни past (как fillTotals).
func groupStatsRows(h *progHarness, day core.DayState, past []UsageRow) []ipc.ProgramTime {
	h.t.Helper()
	h.svc.mu.Lock()
	defer h.svc.mu.Unlock()
	return h.svc.programTimes(h.svc.children[h.misha], day, past)
}

// Ловит (S77, П1): участники группы — отдельными строками; строка группы складывает секунды
// разных категорий в одну вкладку (итоги вкладок разъезжаются); прошлые дни до объединения не
// складываются; «Во что играл» телефона — не одна строка; после «Разъединить» — не по отдельности.
func TestStatsGroupOneRowPerCategory(t *testing.T) {
	h := newGroupHarness(t)
	h.svc.mu.Lock()
	today := core.DayOf(h.svc.cfg.Clock.Now().In(h.svc.cfg.Loc))
	h.svc.mu.Unlock()
	h.store.AddUsage(h.misha, today, "games", "program", pathMinecraft, 600)
	h.store.AddUsage(h.misha, today, "games", "program", pathMcJavaw, 1200)
	h.store.AddUsage(h.misha, today, "other", "program", pathMcJavaw, 300) // засчитано до объединения как «Прочее»
	h.store.AddUsage(h.misha, today, "other", "program", pathBrave, 100)
	past := []UsageRow{
		{Category: "games", Kind: "program", Subject: pathMinecraft, Seconds: 1800},
		{Category: "games", Kind: "program", Subject: pathMcJavaw, Seconds: 2400},
	}
	week := core.DayState{Day: today, GamesS: 6000, TotalS: 6400}
	h.groupCreate("Minecraft", pathMinecraft, pathMcJavaw, pathMcHelper)

	rows := groupStatsRows(h, week, past)
	want := map[string]string{"games": "Minecraft=6000", "other": "Minecraft=300, Brave=100"}
	for cat, w := range want {
		if got := strings.Join(rowsOf(rows, cat), ", "); got != w {
			t.Errorf("неделя, %s: %s, want %s", cat, got, w)
		}
	}
	for cat, total := range map[string]int{"games": 6000, "other": 400} {
		if s := sumOf(rows, cat); s != total {
			t.Errorf("сумма вкладки %s = %d, итог %d (класс A)", cat, s, total)
		}
	}
	for _, r := range rows {
		if r.Name == "Minecraft" && r.Path != ipc.GroupPath(1) {
			t.Errorf("строка группы с путём %q, want %q (одна строка периода во всех вкладках)", r.Path, ipc.GroupPath(1))
		}
	}

	todayRows := groupStatsRows(h, core.DayState{Day: today, GamesS: 1800, TotalS: 2200}, nil)
	if got := strings.Join(rowsOf(todayRows, "games"), ", "); got != "Minecraft=1800" {
		t.Errorf("сегодня, игры: %s, want Minecraft=1800", got)
	}
	progs, _ := todayItems(todayRows)
	played := []string{}
	for _, it := range progs {
		if it.Cat == remote.ItemGame {
			played = append(played, it.Name)
		}
	}
	if strings.Join(played, ",") != "Minecraft" {
		t.Errorf("«Во что играл» = %v, want одна строка Minecraft", played)
	}

	var rep ipc.DecideProgramReply
	h.ok(adminPeer(), h.tok, ipc.CmdGroupUngroup, ipc.GroupUngroupRequest{GroupID: 1}, &rep)
	rows = groupStatsRows(h, week, past)
	if got := strings.Join(rowsOf(rows, "games"), ", "); got != "Джава=3600, Minecraft Launcher=2400" {
		t.Errorf("после «Разъединить», игры: %s", got)
	}
}

// Ловит (D-57, D-64): скрытая или запрещённая группа видна в «Итогах» строкой; её секунды
// пропадают из итога вкладки, а не идут в «Остальное время».
func TestStatsHiddenGroupInOtherTime(t *testing.T) {
	h := newGroupHarness(t)
	h.svc.mu.Lock()
	today := core.DayOf(h.svc.cfg.Clock.Now().In(h.svc.cfg.Loc))
	h.svc.mu.Unlock()
	h.store.AddUsage(h.misha, today, "games", "program", pathMinecraft, 600)
	h.groupCreate("Minecraft", pathMinecraft, pathMcJavaw)
	var rep ipc.DecideProgramReply
	h.ok(adminPeer(), h.tok, ipc.CmdSetProgramsHidden, ipc.SetProgramsHiddenRequest{Paths: []string{ipc.GroupPath(1)}, Hidden: true}, &rep)
	rows := groupStatsRows(h, core.DayState{Day: today, GamesS: 600, TotalS: 600}, nil)
	if got := strings.Join(rowsOf(rows, "games"), ", "); got != "Остальное время=600" {
		t.Errorf("скрытая группа: %s", got)
	}
}
