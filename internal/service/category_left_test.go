package service

import (
	"testing"

	"pcblock/internal/core"
	"pcblock/internal/ipc"
)

// leftOf — остаток игр и видео карточки «Сегодня» и отчёта телефону для одного ребёнка.
func leftOf(t *testing.T, h *harness, tok string) (card ipc.TodayCard, gamesRep, videoRep int64) {
	t.Helper()
	var today ipc.GetTodayReply
	h.ok(adminPeer(), tok, ipc.CmdGetToday, nil, &today)
	card = today.Children[0]
	rep := remoteHost{h.svc}.Children(false)[0]
	return card, rep.GamesLeftSec, rep.VideoLeftSec
}

// Ловит (D-121, П1-2, REVIEW.md п. 1): остаток игр и видео считается не ядром, а своим расчётом
// «лимит − потрачено» (ушёл бы в минус или разошёлся с экраном ребёнка), карточка окна и отчёт
// телефону дают разные числа, «без лимита» уходит нулём («время вышло»), а не −1.
func TestCategoryLeftFromCore(t *testing.T) {
	cases := []struct {
		name               string
		games, video       int // лимит, мин; 0 — нет отдельного лимита (opts не ставятся)
		gamesS, videoS     int // сыграно и видео за день, с
		wantGames, wantVid int64
	}{
		{"сыграно ровно лимит — время вышло", 60, 30, 3600, 600, 0, 1200},
		{"сыграно больше лимита — 0, не минус", 60, 30, 4200, 1800, 0, 0},
		{"нет отдельных лимитов — −1", 0, 0, 2400, 600, -1, -1},
		{"осталось 20 мин игр", 60, 0, 2400, 0, 1200, -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := []hopt{func(h *harness) {
				id := h.childID(childSID)
				h.store.days[dayKey(id, "2026-10-19")] = core.DayState{Day: "2026-10-19", TotalS: tc.gamesS + tc.videoS, GamesS: tc.gamesS, VideoS: tc.videoS}
			}}
			if tc.games > 0 {
				opts = append([]hopt{withGames(childSID, tc.games)}, opts...)
			}
			if tc.video > 0 {
				opts = append([]hopt{withVideo(childSID, tc.video)}, opts...)
			}
			h, tok := remoteHarness(t, append([]hopt{withChild(childSID, "Миша", 240)}, opts...)...)
			card, g, v := leftOf(t, h, tok)
			if card.GamesLeftS != tc.wantGames || card.VideoLeftS != tc.wantVid {
				t.Fatalf("карточка: игры %d, видео %d; ждали %d и %d", card.GamesLeftS, card.VideoLeftS, tc.wantGames, tc.wantVid)
			}
			if g != card.GamesLeftS || v != card.VideoLeftS {
				t.Fatalf("отчёт: игры %d, видео %d; карточка %d и %d — одно число из одной функции", g, v, card.GamesLeftS, card.VideoLeftS)
			}
			// И то же, что у ядра (экран и плашки ребёнка): остаток решения, без своего расчёта.
			if tc.wantGames >= 0 && int64(card.Status.GamesRemainingS) != card.GamesLeftS {
				t.Fatalf("ядро: остаток игр %d, карточка %d", card.Status.GamesRemainingS, card.GamesLeftS)
			}
		})
	}
}

// Ловит (R-8): остаток игр не учитывает доп. время — после «+15» лимит игр и остаток не растут, и
// телефон пишет «время вышло», хотя ребёнок снова может играть.
func TestCategoryLeftWithExtra(t *testing.T) {
	h, tok := remoteHarness(t, withChild(childSID, "Миша", 240), withGames(childSID, 60), func(h *harness) {
		id := h.childID(childSID)
		h.store.days[dayKey(id, "2026-10-19")] = core.DayState{Day: "2026-10-19", TotalS: 3600, GamesS: 3600}
	})
	card, g, _ := leftOf(t, h, tok)
	if card.GamesLeftS != 0 || g != 0 {
		t.Fatalf("до доп. времени: карточка %d, отчёт %d; ждали 0", card.GamesLeftS, g)
	}
	h.ok(adminPeer(), tok, ipc.CmdAddExtra, ipc.AddExtraRequest{ChildID: h.childID(childSID), Minutes: 15}, nil)
	card, g, _ = leftOf(t, h, tok)
	if card.GamesLeftS != 900 || g != 900 {
		t.Fatalf("после +15: карточка %d, отчёт %d; ждали 900", card.GamesLeftS, g)
	}
	if card.Status.GamesLimitS != 4500 {
		t.Fatalf("лимит игр %d, ждали 4500 (60 мин + 15)", card.Status.GamesLimitS)
	}
}
