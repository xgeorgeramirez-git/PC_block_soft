package guard

import (
	"fmt"
	"testing"
)

// Раскладка и рисунок коротких плашек, плашки 1 мин и табло «Игрового лобби» (lobby.go, lobbyrender.go;
// макет 0.8.7 plates.py, boards.py). Текст меряет fakePlaqueMeasure (plaque_test.go).

// lobbyCases — содержимое окон с самыми длинными строками каждого вида.
func lobbyCases() []LobbyContent {
	ask := ButtonView{Button: ButtonPlateAskMore, Label: textAskMore, Enabled: true}
	bonus := ButtonView{Button: ButtonPlateSpendBonus, Label: spendBonusLabel(plateBonusMin), Enabled: true}
	board := func(tag, title, text string) LobbyContent {
		return LobbyContent{Shape: LobbyBoard, Tag: tag, Title: title, Text: text, Hours: "00", Minutes: "15", Seconds: "00",
			Close: ButtonWarningClose, Btns: []ButtonView{}}
	}
	return []LobbyContent{
		{Shape: LobbyShort, Title: "Добавлено 30 минут", Text: "Осталось 1 ч 25 мин", Close: ButtonWarningClose, Btns: []ButtonView{}},
		{Shape: LobbyShort, Title: textNoForbiddenTitle, Text: textNoForbiddenSub, Close: ButtonPlateClose, Btns: []ButtonView{}},
		{Shape: LobbyShort, Title: textFailedTitle, Text: "Служба не ответила. Попробуй ещё раз через минуту, а если не выйдет, позови родителя",
			Close: ButtonPlateClose, Btns: []ButtonView{}},
		{Shape: LobbyShort, Title: "Пауза 5 ч 30 мин", Close: ButtonPlateClose, Btns: []ButtonView{}},
		{Shape: LobbyMinute, Title: textVideo1, Count: "00:59", Text: textSaveGame, Btns: []ButtonView{bonus, ask}},
		{Shape: LobbyMinute, Title: textForbidden1, Count: "00:59", Text: textSaveGame,
			Hint: "Из копилки можно взять, когда закончатся запретные часы", Btns: []ButtonView{ask}},
		board(TagVideo, textBoardVideo, "Через 30 минут время на видео и соцсети закончится"),
		board(TagNight, textBoardForbidden, "Через 15 минут начнутся запретные часы"),
		board(TagGame, textBoardGames, "Сохрани игру: через 5 минут время на игры закончится"),
		board("", textRestBoardTitle, "Через 5 минут перерыв на 15 минут. Сохрани игру"),
	}
}

func rectIn(r, box Rect) bool {
	return r.Left >= box.Left && r.Top >= box.Top && r.Right <= box.Right && r.Bottom <= box.Bottom
}

func rectsCross(a, b Rect) bool {
	return a != (Rect{}) && b != (Rect{}) && a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom
}

// widePlaqueMeasure — мерка с буквами шире в k/100 раз, чем fakePlaqueMeasure: те же строки переносятся
// на 2–3 строки (другой шрифт, крупный масштаб текста Windows).
func widePlaqueMeasure(dpi, k int) PlaqueMeasure {
	m := fakePlaqueMeasure(dpi)
	return func(font, weight int, width int32, s string) (int32, int32) {
		w, h := m(font, weight, width*100/int32(k), s)
		return w * int32(k) / 100, h
	}
}

// Ловит (возврат T7 №1, макет): переносимый текст (подсказка, строка, заголовок) лёг вплотную к нижней
// обводке — панель не выросла по числу строк; нижний отступ меньше 16 px у любого вида при любой мерке.
func TestLobbyBottomGap(t *testing.T) {
	for _, dpi := range []int{96, 120, 144} {
		s := func(px int) int32 { return Scaled(px, dpi) }
		for _, k := range []int{100, 135, 170} {
			m := widePlaqueMeasure(dpi, k)
			for i, c := range lobbyCases() {
				l, _ := FitLobby(dpi, Rect{0, 0, 1366, 768 - s(40)}, c, m)
				inner := plaqueInset(l.Panel, l.Border)
				low := l.Sticker.Bottom
				for _, r := range []Rect{l.Title, l.Text, l.Count, l.Hint, l.TileLabels[0]} {
					low = max(low, r.Bottom)
				}
				for j := 0; j < l.NBtns; j++ {
					low = max(low, l.Btns[j].Bottom+l.BtnShadow)
				}
				if gap := inner.Bottom - low; gap < s(16) {
					t.Fatalf("dpi %d, мерка %d%%, случай %d (%q): нижний отступ %d px, ждали ≥ %d", dpi, k, i, c.Title, gap, s(16))
				}
				if _, h := m(l.HintPx, 600, l.Hint.Right-l.Hint.Left, c.Hint); c.Hint != "" && h != l.Hint.Bottom-l.Hint.Top {
					t.Fatalf("dpi %d, мерка %d%%: подсказка %d px, место %+v", dpi, k, h, l.Hint)
				}
			}
		}
	}
}

// Ловит (8.2.2, макет 0.8.7, PL-86, PL-96): окно не в правом нижнем углу или выходит за рабочую область
// низкого экрана 768 px; ширина не 470 при 100 %; заголовок, строка, отсчёт или подсказка обрезаны (место
// меньше, чем мерит Windows) или вылезли за панель; блоки налезают друг на друга или на крестик; кнопки
// плашки 1 мин уже подписи или вне панели вместе с тенью; у плашки 1 мин есть крестик; плитки табло не
// 52×66, не по центру или вне панели; стикер не 96 (у табло 84).
func TestFitLobbyCorner(t *testing.T) {
	for _, sz := range [][2]int32{{1024, 768}, {1366, 768}, {1920, 1080}} {
		for _, dpi := range []int{96, 120, 144} {
			s := func(px int) int32 { return Scaled(px, dpi) }
			area := Rect{0, 0, sz[0], sz[1] - s(40)}
			m := fakePlaqueMeasure(dpi)
			for i, c := range lobbyCases() {
				name := fmt.Sprintf("%dx%d dpi %d, случай %d (%q)", sz[0], sz[1], dpi, i, c.Title)
				l, place := FitLobby(dpi, area, c, m)
				if place.Right != area.Right-s(16) || place.Bottom != area.Bottom-s(16) || place.Right-place.Left != l.W ||
					place.Bottom-place.Top != l.H || place.Top < area.Top || place.Left < area.Left {
					t.Fatalf("%s: место %+v в области %+v (окно %dx%d)", name, place, area, l.W, l.H)
				}
				if l.W != s(470) || l.Shadow.Bottom != l.H || l.Shadow.Top-l.Panel.Top != s(5) || l.Panel != (Rect{0, 0, l.W, l.H - s(5)}) {
					t.Fatalf("%s: панель %+v, тень %+v, окно %dx%d", name, l.Panel, l.Shadow, l.W, l.H)
				}
				inner := plaqueInset(l.Panel, l.Border)
				blocks := []Rect{l.Sticker, l.Title, l.Text, l.Count, l.Hint, l.Tag, l.TagText, l.Close}
				blocks = append(blocks, l.Tiles[:]...)
				blocks = append(blocks, l.TileLabels[:]...)
				blocks = append(blocks, l.Colons[:]...)
				for _, r := range blocks {
					if r != (Rect{}) && !rectIn(r, inner) {
						t.Fatalf("%s: блок %+v вне панели %+v", name, r, inner)
					}
				}
				side := s(96)
				if c.Shape == LobbyBoard {
					side = s(84)
				}
				if l.Sticker.Right-l.Sticker.Left != side || l.Sticker.Bottom-l.Sticker.Top != side {
					t.Fatalf("%s: стикер %+v, ждали %d", name, l.Sticker, side)
				}
				full := func(r Rect, px, weight int, text string) {
					if text == "" {
						if r != (Rect{}) {
							t.Fatalf("%s: место %+v под пустой текст", name, r)
						}
						return
					}
					if _, h := m(px, weight, r.Right-r.Left, text); h != r.Bottom-r.Top {
						t.Fatalf("%s: текст %q %d px, место %+v: не целиком", name, text, h, r)
					}
				}
				full(l.Title, l.TitlePx, 900, c.Title)
				full(l.Text, l.TextPx, 600, c.Text)
				full(l.Count, l.CountPx, 900, c.Count)
				full(l.Hint, l.HintPx, 600, c.Hint)
				col := []Rect{l.Tag, l.Title, l.Text, l.Count}
				for _, r := range col {
					if rectsCross(r, l.Sticker) || rectsCross(r, l.Close) {
						t.Fatalf("%s: блок %+v налезает на стикер %+v или крестик %+v", name, r, l.Sticker, l.Close)
					}
				}
				for a := 0; a < len(col); a++ {
					for b := a + 1; b < len(col); b++ {
						if rectsCross(col[a], col[b]) {
							t.Fatalf("%s: блоки %+v и %+v налезают", name, col[a], col[b])
						}
					}
				}
				top := max(l.Sticker.Bottom, l.Text.Bottom, l.Title.Bottom, l.Count.Bottom)
				switch c.Shape {
				case LobbyShort:
					if (l.Close != (Rect{})) != (c.Close != ButtonNone) || l.NBtns != 0 || l.Tiles[0] != (Rect{}) {
						t.Fatalf("%s: крестик %+v, кнопок %d, плитки %+v", name, l.Close, l.NBtns, l.Tiles[0])
					}
				case LobbyMinute:
					if l.Close != (Rect{}) || l.NBtns != len(c.Btns) {
						t.Fatalf("%s: крестик %+v, кнопок %d из %d", name, l.Close, l.NBtns, len(c.Btns))
					}
					for i := 0; i < l.NBtns; i++ {
						b := l.Btns[i]
						bw, _ := m(l.BtnPx, 900, inner.Right-inner.Left, c.Btns[i].Label)
						if b.Top < top || !rectIn(plaqueShift(b, l.BtnShadow), inner) || b.Bottom-b.Top != s(48) || b.Right-b.Left < bw+2*s(10) ||
							l.BtnTones[i] != lobbyBtnTone(c.Btns[i].Button) || rectsCross(b, l.Hint) {
							t.Fatalf("%s: кнопка %d %+v (подпись %d, тон %d), верх %d", name, i, b, bw, l.BtnTones[i], top)
						}
						if i > 0 && rectsCross(b, l.Btns[i-1]) {
							t.Fatalf("%s: кнопки налезают %+v %+v", name, l.Btns[i-1], b)
						}
					}
					if l.Hint != (Rect{}) && l.NBtns > 0 && l.Hint.Top < l.Btns[l.NBtns-1].Bottom+l.BtnShadow {
						t.Fatalf("%s: подсказка %+v под кнопками %+v", name, l.Hint, l.Btns)
					}
				case LobbyBoard:
					if l.Close == (Rect{}) || (l.Tag != (Rect{})) != (c.Tag != "") {
						t.Fatalf("%s: крестик %+v, значок %+v", name, l.Close, l.Tag)
					}
					if l.Tag != (Rect{}) && (l.Tag.Right-l.Tag.Left != s(30) || l.Tag.Bottom-l.Tag.Top != s(30) || l.TagText.Left <= l.Tag.Right) {
						t.Fatalf("%s: значок %+v, подпись %+v", name, l.Tag, l.TagText)
					}
					for i, tile := range l.Tiles {
						if tile.Right-tile.Left != s(52) || tile.Bottom-tile.Top != s(66) || tile.Top < top {
							t.Fatalf("%s: плитка %d %+v, верх %d", name, i, tile, top)
						}
						if i > 0 && tile.Left < l.Tiles[i-1].Right {
							t.Fatalf("%s: плитки налезают", name)
						}
					}
					for g, c := range l.Colons {
						if c.Left < l.Tiles[2*g+1].Right || c.Right > l.Tiles[2*g+2].Left {
							t.Fatalf("%s: двоеточие %+v не между парами", name, c)
						}
					}
					lm, rm := l.Tiles[0].Left-l.Panel.Left, l.Panel.Right-l.Tiles[5].Right
					if d := lm - rm; d < -1 || d > 1 {
						t.Fatalf("%s: плитки не по центру: слева %d, справа %d", name, lm, rm)
					}
				}
			}
		}
	}
	// 100 %: размеры макета.
	m := fakePlaqueMeasure(96)
	area := Rect{0, 0, 1920, 1040}
	l, _ := FitShortPlate(96, area, "Добавлено 30 минут", "Осталось 1 ч 25 мин", true, m)
	if l.Sticker != (Rect{17, l.Sticker.Top, 113, l.Sticker.Top + 96}) || l.Title.Left != 127 || l.Title.Right != 413 ||
		l.Close != (Rect{421, 15, 455, 49}) || l.Panel.Bottom != 3+16+96+16+3 {
		t.Fatalf("короткая плашка 100 %%: %+v", l)
	}
	l, _ = FitBoard(96, area, TagGame, textBoardGames, "Через 15 минут время на игры закончится", m)
	if l.Sticker.Left != 19 || l.Sticker.Right != 103 || l.Title.Left != 115 || l.Title.Right != 411 || l.TileRadius != 14 {
		t.Fatalf("табло 100 %%: %+v", l)
	}
}

// Ловит (8.0 п. 1, макет): угол окна не прозрачен; у плашки 1 мин нарисован крестик; кнопка «Взять из
// копилки» не зелёная, «Попросить ещё» не золотая; кнопка под мышью не светлее; плитка не #0A1A55 с
// рамкой #0B1D5C; значок раздела не своего цвета или без белого глифа; текст шрифта системы оставил дыры
// после PlaqueFixTextAlpha.
func TestRenderLobbyPixels(t *testing.T) {
	m := fakePlaqueMeasure(96)
	area := Rect{0, 0, 1920, 1040}
	cs := lobbyCases()
	l, _ := FitLobby(96, area, cs[4], m) // плашка 1 мин с двумя кнопками
	buf := make([]byte, l.W*l.H*4)
	if !RenderLobbyInto(buf, l, "", LobbyHot{Btns: -1}) {
		t.Fatal("не нарисовано")
	}
	if a := px(buf, l.W, 0, 0)[3]; a != 0 {
		t.Fatalf("угол: альфа %d", a)
	}
	if got := px(buf, l.W, l.W-l.Border-30, l.Border+30); got != bgra(PlaqueBgRGB) {
		t.Fatalf("на месте крестика плашки 1 мин %v, ждали панель", got)
	}
	g, o := l.Btns[0], l.Btns[1]
	if got := px(buf, l.W, (g.Left+g.Right)/2, g.Bottom-l.Border-2); got != bgra(0x1C9440) {
		t.Fatalf("низ зелёной кнопки %v", got)
	}
	if got := px(buf, l.W, (g.Left+g.Right)/2, g.Top+l.Border+l.Hi+1); !near4(got, bgra(0x7CF29B), 24) {
		t.Fatalf("верх зелёной кнопки %v", got)
	}
	if got := px(buf, l.W, (o.Left+o.Right)/2, o.Bottom-l.Border-2); got != bgra(0xD98200) {
		t.Fatalf("низ золотой кнопки %v", got)
	}
	if got := px(buf, l.W, (g.Left+g.Right)/2, g.Bottom+1); got != bgra(PlaqueInkRGB) {
		t.Fatalf("тень кнопки %v", got)
	}
	hot := make([]byte, len(buf))
	RenderLobbyInto(hot, l, "", LobbyHot{Btns: 0})
	mid := (g.Top + g.Bottom) / 2
	if px(hot, l.W, (g.Left+g.Right)/2, mid) == px(buf, l.W, (g.Left+g.Right)/2, mid) ||
		px(hot, l.W, (o.Left+o.Right)/2, mid) != px(buf, l.W, (o.Left+o.Right)/2, mid) {
		t.Fatal("подсветка не той кнопки")
	}

	for _, c := range []struct {
		tag       string
		rgb       uint32
		u, v      float64 // точка глифа в поле 24×24, где он белый
		hole      [2]float64
		holeIsRGB bool
	}{
		{TagGame, LobbyGameRGB, 12, 12, [2]float64{16, 11.6}, true},
		{TagVideo, LobbyVideoRGB, 4, 12, [2]float64{11.5, 12}, true},
		{TagNight, LobbyNightRGB, 6, 14, [2]float64{16, 8}, true},
	} {
		bc := cs[6]
		bc.Tag = c.tag
		l, _ := FitLobby(96, area, bc, m)
		buf := make([]byte, l.W*l.H*4)
		RenderLobbyInto(buf, l, c.tag, LobbyHot{Btns: -1})
		tile := l.Tiles[0]
		if got := px(buf, l.W, (tile.Left+tile.Right)/2, (tile.Top+tile.Bottom)/2); got != bgra(LobbyTileRGB) {
			t.Fatalf("%s: плитка %v", c.tag, got)
		}
		if got := px(buf, l.W, tile.Left+1, (tile.Top+tile.Bottom)/2); got != bgra(PlaqueInkRGB) {
			t.Fatalf("%s: рамка плитки %v", c.tag, got)
		}
		if got := px(buf, l.W, (tile.Left+tile.Right)/2, tile.Top+l.Border+1); !near4(got, bgra(LobbyTileHi), 2) {
			t.Fatalf("%s: блик плитки %v", c.tag, got)
		}
		r := l.Tag
		if got := px(buf, l.W, r.Left+l.Border+1, (r.Top+r.Bottom)/2); got != bgra(c.rgb) {
			t.Fatalf("%s: значок %v, ждали %v", c.tag, got, bgra(c.rgb))
		}
		side := float64(r.Right - r.Left)
		gs := side * 17 / 30
		ox, oy := float64(r.Left+r.Right)/2-gs/2, float64(r.Top+r.Bottom)/2-gs/2
		at := func(u, v float64) [4]byte { return px(buf, l.W, int32(ox+u*gs/24), int32(oy+v*gs/24)) }
		if got := at(c.u, c.v); !near4(got, bgra(0xFFFFFF), 40) {
			t.Fatalf("%s: глиф в (%v, %v) %v, ждали белый", c.tag, c.u, c.v, got)
		}
		if got := at(c.hole[0], c.hole[1]); !near4(got, bgra(c.rgb), 40) {
			t.Fatalf("%s: вырез глифа %v, ждали цвет значка", c.tag, got)
		}
		// Текст поверх плиток и подписей: дыры альфы закрываются, угол окна остаётся прозрачным.
		for _, p := range []Rect{l.Tiles[3], l.TileLabels[1], l.Colons[0], l.TagText} {
			buf[((p.Top+1)*l.W+p.Left+1)*4+3] = 0
		}
		PlaqueFixTextAlpha(buf, l, 96)
		for _, p := range []Rect{l.Tiles[3], l.TileLabels[1], l.Colons[0], l.TagText} {
			if a := buf[((p.Top+1)*l.W+p.Left+1)*4+3]; a != 255 {
				t.Fatalf("%s: дыра альфы в %+v", c.tag, p)
			}
		}
		if a := px(buf, l.W, 0, 0)[3]; a != 0 {
			t.Fatalf("%s: угол окна открыт", c.tag)
		}
	}
	// Без значка — на его месте панель; неизвестный значок не рисуется.
	l, _ = FitLobby(96, area, cs[9], m)
	if l.Tag != (Rect{}) {
		t.Fatalf("значок у табло отдыха: %+v", l.Tag)
	}
}

// Ловит (NFR-5): табло или плашка 1 мин со стикером в 90 кадров при 150 % держат больше бюджета плашки.
func TestLobbyMemoryBudget(t *testing.T) {
	const dpi = 144
	area := Rect{0, 0, 1920, 1080 - Scaled(40, dpi)}
	for _, c := range lobbyCases() {
		l, _ := FitLobby(dpi, area, c, fakePlaqueMeasure(dpi))
		if m := PlaqueMemory(3*StickerFPS, l); m > PlaqueMemoryBudget {
			t.Fatalf("%q: %d байт, бюджет %d", c.Title, m, PlaqueMemoryBudget)
		}
	}
}
