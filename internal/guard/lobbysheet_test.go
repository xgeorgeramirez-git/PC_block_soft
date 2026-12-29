package guard

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"

	"pcblock/internal/core"
	"pcblock/internal/ipc"
)

// sheetText — текст окна для наложения на лист (шрифт системы рисует его только на Windows): место на
// листе, размер и жирность при 96 dpi, цвет, обводка (0 — без) и выравнивание.
type sheetText struct {
	Text   string `json:"text"`
	X      int32  `json:"x"`
	Y      int32  `json:"y"`
	W      int32  `json:"w"`
	H      int32  `json:"h"`
	Px     int    `json:"px"`
	Weight int    `json:"weight"`
	RGB    uint32 `json:"rgb"`
	Stroke int    `json:"stroke"`
	Align  string `json:"align"` // "wrap", "left", "center"
}

// sheetCase — плашка модели для листа.
func sheetCases() []*WarningView {
	views := []*WarningView{}
	notice := func(d core.Decision, text string, failed bool) {
		m := NewModel()
		m.OnDecision(t0, d, false, nil)
		if failed {
			m.OnPlateFailed(t0, text)
		} else {
			m.OnPlateNotice(t0, text)
		}
		views = append(views, m.View(t0).Warning)
	}
	added := NewModel()
	added.OnDecision(t0, runningDecision(5100), false, nil)
	added.OnExtraAdded(t0, 30)
	views = append(views, added.View(t0).Warning)
	paused := runningDecision(3000)
	paused.Status, paused.PauseUntil = core.StatusPaused, "16:30"
	notice(runningDecision(2400), "Убрано 15 минут", false)
	notice(runningDecision(2400), "Доп. время убрано", false)
	notice(paused, "Пауза 1 ч", false)
	notice(runningDecision(4200), "Пауза закончилась", false)
	notice(runningDecision(4200), "Сегодня запретные часы не действуют", false)
	notice(runningDecision(4200), textPlateFailed, true)
	warn := func(event string, thr, secs, bonus int, text string) {
		m := NewModel()
		d := runningDecision(secs)
		d.GamesRemainingS, d.VideoRemainingS, d.BonusBalance = secs, secs, bonus
		if event == ipc.WarnEventPause {
			d.Status = core.StatusPaused
		}
		m.OnWarnings(t0, d, false, []Incoming{{Threshold: thr, Text: text, Event: event, EventS: secs}})
		views = append(views, m.View(t0).Warning)
	}
	warn(ipc.WarnEventLimit, 1, 42, 45, "")
	warn(ipc.WarnEventGames, 1, 42, 0, textGames1)
	warn(ipc.WarnEventForbidden, 1, 42, 45, "Через минуту начнутся запретные часы")
	warn(ipc.WarnEventLimit, 30, 1800, 0, textWarn30)
	warn(ipc.WarnEventLimit, 15, 900, 0, textWarn15)
	warn(ipc.WarnEventLimit, 5, 300, 0, textWarn5)
	warn(ipc.WarnEventGames, 15, 900, 0, textGames15)
	warn(ipc.WarnEventVideo, 30, 1800, 0, textVideo30)
	warn(ipc.WarnEventForbidden, 15, 900, 0, "Через 15 минут начнутся запретные часы")
	warn(ipc.WarnEventPause, 5, 300, 0, "Через 5 минут закончится пауза")
	warn(ipc.WarnEventRest, 5, 300, 0, "Через 5 минут перерыв на 10 минут. Сохрани игру")
	// То же табло с «Перенести на 10 мин» (FB-54).
	m := NewModel()
	d := runningDecision(3000)
	d.PostponeMin = 10
	m.OnWarnings(t0, d, false, []Incoming{{Threshold: 5, Text: "Через 5 минут перерыв на 15 минут. Сохрани игру", Event: ipc.WarnEventRest, EventS: 300}})
	views = append(views, m.View(t0).Warning)
	return views
}

// TestLobbySheet пишет лист всех коротких плашек, плашек 1 мин и табло «Лобби» для визуальной приёмки
// (visual-reviewer): основа, стикер (кадр круга) и места текста при 100 %, а рядом JSON с текстами
// (шрифт системы на Linux не рисует; текст накладывает внешний скрипт). Только по запросу: путь листа
// в переменной T7_PLATES_SHEET (JSON — тот же путь с .json).
func TestLobbySheet(t *testing.T) {
	path := os.Getenv("T7_PLATES_SHEET")
	if path == "" {
		t.Skip("лист плашек пишется, только если задан T7_PLATES_SHEET")
	}
	const pad, cols = 28, 2
	// Мерка шире тестовой: текст на лист кладёт внешний скрипт другим шрифтом, место под него должно
	// хватать с запасом (иначе перенос лишней строки лёг бы на обводку только на листе).
	m := widePlaqueMeasure(96, 125)
	type item struct {
		l     PlaqueLayout
		c     LobbyContent
		buf   []byte
		x, y  int32
		label string
	}
	items := []item{}
	colH := [cols]int32{}
	for i, w := range sheetCases() {
		if w == nil {
			t.Fatalf("случай %d: плашки нет", i)
		}
		c := LobbyOf(w)
		l, _ := FitLobby(96, Rect{0, 0, 1920, 1040}, c, m)
		buf := make([]byte, l.W*l.H*4)
		RenderLobbyInto(buf, l, c.Tag, LobbyHot{Btns: -1})
		if side := int(l.Sticker.Right - l.Sticker.Left); w.Sticker != "" {
			frames, err := StickerFramesBGRA(w.Sticker, side)
			if err != nil || len(frames) == 0 {
				t.Fatalf("стикер %s: %v", w.Sticker, err)
			}
			patch := PlaquePatch(buf, l)
			PlaqueStickerOver(buf, patch, l, frames[len(frames)/3], side)
		}
		col := i % cols
		if i >= 7 && i < 10 {
			col = (i - 7) % cols
		}
		items = append(items, item{l: l, c: c, buf: buf, x: pad + int32(col)*(470+pad), y: pad + 18 + colH[col],
			label: w.Kind + " " + w.Sticker})
		colH[col] += l.H + pad + 18
	}
	width := int(pad + cols*(470+pad))
	height := int(pad + max(colH[0], colH[1]))
	sheet := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			sheet.SetRGBA(x, y, color.RGBA{0x2A, 0x5C, 0xE0, 0xFF})
		}
	}
	texts := []sheetText{}
	for _, it := range items {
		for y := int32(0); y < it.l.H; y++ {
			for x := int32(0); x < it.l.W; x++ {
				i := (y*it.l.W + x) * 4
				b, g, r, a := it.buf[i], it.buf[i+1], it.buf[i+2], it.buf[i+3]
				bg := sheet.RGBAAt(int(it.x+x), int(it.y+y))
				k := 255 - int(a)
				sheet.SetRGBA(int(it.x+x), int(it.y+y), color.RGBA{uint8(int(r) + int(bg.R)*k/255),
					uint8(int(g) + int(bg.G)*k/255), uint8(int(b) + int(bg.B)*k/255), 0xFF})
			}
		}
		add := func(s string, r Rect, px, weight int, rgb uint32, stroke int, align string) {
			if s == "" || r == (Rect{}) {
				return
			}
			texts = append(texts, sheetText{s, it.x + r.Left, it.y + r.Top, r.Right - r.Left, r.Bottom - r.Top, px, weight, rgb, stroke, align})
		}
		l, c := it.l, it.c
		texts = append(texts, sheetText{it.label, it.x, it.y - 18, 470, 16, 12, 600, 0xC7D4FF, 0, "left"})
		add(c.Title, l.Title, l.TitlePx, 900, c.Accent, 3, "wrap")
		add(c.Text, l.Text, l.TextPx, 600, PlaqueTextRGB, 0, "wrap")
		add(c.Count, l.Count, l.CountPx, 900, LobbyWhiteRGB, 4, "left")
		add(c.Hint, l.Hint, l.HintPx, 600, LobbyHintRGB, 0, "wrap")
		for i := 0; i < l.NBtns; i++ {
			r := l.Btns[i]
			r.Bottom -= l.BtnStrip / 2
			add(c.Btns[i].Label, r, l.BtnPx, 900, PlaqueInkRGB, 0, "center")
		}
		if label, _, ok := lobbyTag(c.Tag); ok {
			add(label, l.TagText, l.TagPx, 800, LobbyWhiteRGB, 0, "left")
		}
		if l.Tiles[0] != (Rect{}) {
			d := c.Hours + c.Minutes + c.Seconds
			for i, r := range l.Tiles {
				add(d[i:i+1], r, l.DigitPx, 900, c.DigitRGB, 4, "center")
			}
			for _, r := range l.Colons {
				add(":", r, l.ColonPx, 900, LobbyHintRGB, 3, "center")
			}
			for i, r := range l.TileLabels {
				add(boardTileLabels[i], r, l.LabelPx, 700, LobbyHintRGB, 0, "center")
			}
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, sheet); err != nil {
		t.Fatal(err)
	}
	f.Close()
	raw, _ := json.MarshalIndent(texts, "", " ")
	if err := os.WriteFile(strings.TrimSuffix(path, ".png")+".json", raw, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("лист %s: %d плашек, %d текстов", path, len(items), len(texts))
}
