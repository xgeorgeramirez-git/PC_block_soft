package systray

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var (
	white = color.RGBA{0xFF, 0xFF, 0xFF, 0xFF}
	// hourYellow — «ч» у часов (Ruling T8-8), литерал #FFE066.
	hourYellow = color.RGBA{0xFF, 0xE0, 0x66, 0xFF}
	// ink — обводка кнопки, цифр и знак паузы (ТЗ 8.2.1 п. 1), литерал из ТЗ.
	ink       = color.RGBA{0x0B, 0x1D, 0x5C, 0xFF}
	iconSizes = []int{16, 20, 24, 32}
	// borderPx — толщина обводки кнопки: 1 px на 16 и 20, 2 px на 24 и 32 (план T8).
	borderPx = map[int]int{16: 1, 20: 1, 24: 2, 32: 2}
	// padPx — от обводки кнопки до белого надписи: 1 px основы, на 24 и 32 ещё 1 px обводки цифр.
	padPx    = map[int]int{16: 1, 20: 1, 24: 2, 32: 2}
	allTones = []IconTone{ToneGreen, ToneBlue, ToneRed, TonePause, ToneForbidden, ToneNotChild, ToneNoData}
	// digitTones — тоны с цифрами остатка; у остальных вместо цифр знак.
	digitTones = []IconTone{ToneGreen, ToneBlue, ToneRed}
	// wantBase и wantHi — основа и блик тона литералами ТЗ 8.2.1 п. 1 и макета (tray.py), а не из
	// кода. Зелёная основа #12874F вместо #138A4F: белое на #138A4F — 4,40:1 (Ruling T8-1);
	// «не ребёнок» #4066E0 вместо #13287A: тот сливался с тёмной панелью задач (Ruling T8-7).
	wantBase = map[IconTone]color.RGBA{
		ToneGreen:     {0x12, 0x87, 0x4F, 0xFF},
		ToneBlue:      {0x25, 0x52, 0xD9, 0xFF},
		ToneRed:       {0xC8, 0x1E, 0x1E, 0xFF},
		TonePause:     {0xFF, 0xB8, 0x00, 0xFF},
		ToneForbidden: {0x5B, 0x4B, 0xDB, 0xFF},
		ToneNotChild:  {0x40, 0x66, 0xE0, 0xFF},
		ToneNoData:    {0x59, 0x61, 0x6A, 0xFF},
	}
	wantHi = map[IconTone]color.RGBA{
		ToneGreen:     {0x2F, 0xB4, 0x6E, 0xFF},
		ToneBlue:      {0x5B, 0x86, 0xFF, 0xFF},
		ToneRed:       {0xF0, 0x5A, 0x5A, 0xFF},
		TonePause:     {0xFF, 0xE0, 0x66, 0xFF},
		ToneForbidden: {0x8A, 0x7D, 0xFF, 0xFF},
		ToneNotChild:  {0x7D, 0x9B, 0xFF, 0xFF},
		ToneNoData:    {0x7D, 0x86, 0x8F, 0xFF},
	}
	// Надписи, которые значок реально показывает (FR-7) и их крайние случаи.
	sampleLabels = []string{"0", "7", "15", "85", "99", "1ч", "2ч", "10ч", "24ч", "99ч", "∞"}
)

// isLabel — пиксель надписи или знака: белый или жёлтая «ч».
func isLabel(c color.RGBA) bool { return c == white || c == hourYellow }

// inkBox — рамка пикселей надписи (белых и жёлтых); ok=false, если их нет.
func inkBox(img *image.RGBA) (minX, minY, maxX, maxY int, ok bool) {
	minX, minY = img.Bounds().Dx(), img.Bounds().Dy()
	maxX, maxY = -1, -1
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			if isLabel(img.RGBAAt(x, y)) {
				minX, minY = min(minX, x), min(minY, y)
				maxX, maxY = max(maxX, x), max(maxY, y)
				ok = true
			}
		}
	}
	return
}

// inkColumnGroups — сколько отдельных знаков видно: группы столбцов с белыми пикселями,
// между которыми есть хотя бы один столбец без белого.
func inkColumnGroups(img *image.RGBA) int {
	groups, inside := 0, false
	for x := 0; x < img.Bounds().Dx(); x++ {
		has := false
		for y := 0; y < img.Bounds().Dy(); y++ {
			if isLabel(img.RGBAAt(x, y)) {
				has = true
				break
			}
		}
		if has && !inside {
			groups++
		}
		inside = has
	}
	return groups
}

func inkMask(img *image.RGBA) string {
	var b strings.Builder
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			switch img.RGBAAt(x, y) {
			case white:
				b.WriteByte('X')
			case hourYellow:
				b.WriteByte('Y')
			default:
				b.WriteByte('.')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func countColor(img *image.RGBA, c color.RGBA) int {
	n := 0
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			if img.RGBAAt(x, y) == c {
				n++
			}
		}
	}
	return n
}

// Ловит: размер картинки не 16, 20, 24, 32 (масштаб Windows 100, 125, 150, 200 %) или не квадрат.
func TestRenderIconSize(t *testing.T) {
	for _, px := range iconSizes {
		for _, tone := range allTones {
			img := RenderIcon("85", tone, px)
			if img == nil {
				t.Fatalf("RenderIcon(\"85\", %v, %d) = nil", tone, px)
			}
			if b := img.Bounds(); b.Min != (image.Point{}) || b.Dx() != px || b.Dy() != px {
				t.Errorf("RenderIcon(\"85\", %v, %d): границы %v, нужен квадрат %d×%d от нуля", tone, px, b, px, px)
			}
		}
	}
}

// Ловит: кнопка не скруглена (углы закрашены), прозрачные дыры по краям и внутри, кнопка
// кривая (прозрачность углов не зеркальна), полупрозрачность там, где кнопка сплошная.
func TestRenderIconTransparentOutsideButton(t *testing.T) {
	for _, px := range iconSizes {
		r := px * 9 / 32 // радиус внешнего края не больше 9/32 стороны (rx 8 + половина обводки в макете)
		for _, tone := range allTones {
			for _, label := range []string{"", "99ч", "∞"} {
				img := RenderIcon(label, tone, px)
				for _, p := range [][2]int{{0, 0}, {px - 1, 0}, {0, px - 1}, {px - 1, px - 1}} {
					if a := img.RGBAAt(p[0], p[1]).A; a != 0 {
						t.Errorf("%v %d px: угол (%d,%d) не прозрачный, альфа %d", tone, px, p[0], p[1], a)
					}
				}
				for y := 0; y < px; y++ {
					for x := 0; x < px; x++ {
						a := img.RGBAAt(x, y).A
						inCross := (x >= r && x < px-r) || (y >= r && y < px-r)
						if inCross && a != 0xFF {
							t.Errorf("%v %q %d px: пиксель (%d,%d) вне углов с альфой %d, ждали 255", tone, label, px, x, y, a)
						}
						if m := img.RGBAAt(px-1-x, y).A; m != a {
							t.Errorf("%v %d px: прозрачность не зеркальна по горизонтали в (%d,%d): %d и %d", tone, px, x, y, a, m)
						}
						if m := img.RGBAAt(x, px-1-y).A; m != a {
							t.Errorf("%v %d px: прозрачность не зеркальна по вертикали в (%d,%d): %d и %d", tone, px, x, y, a, m)
						}
					}
				}
			}
		}
	}
}

// Ловит: обводка кнопки не тёмная #0B1D5C или не той толщины (1 px на 16 и 20, 2 px на 24 и 32).
func TestRenderIconBorder(t *testing.T) {
	for _, px := range iconSizes {
		b := borderPx[px]
		for _, tone := range allTones {
			img := RenderIcon("", tone, px)
			mid := px / 2
			for i := 0; i < b; i++ {
				for _, p := range [][2]int{{mid, i}, {mid, px - 1 - i}, {i, mid}, {px - 1 - i, mid}} {
					if got := img.RGBAAt(p[0], p[1]); got != ink {
						t.Errorf("%v %d px: обводка в (%d,%d) цвета %v, ждали %v", tone, px, p[0], p[1], got, ink)
					}
				}
			}
			for _, p := range [][2]int{{mid, px - 1 - b}, {b, mid}} {
				if got := img.RGBAAt(p[0], p[1]); got == ink {
					t.Errorf("%v %d px: обводка толще %d px, пиксель (%d,%d) тёмный", tone, px, b, p[0], p[1])
				}
			}
		}
	}
}

// Ловит: основа кнопки не цвета тона (ТЗ 8.2.1 п. 1) или блика сверху нет: нижний ряд внутри
// обводки — ровно основа, верхний ряд светлее основы и ближе к цвету блика.
func TestRenderIconBaseColorByTone(t *testing.T) {
	for _, px := range iconSizes {
		b := borderPx[px]
		for _, tone := range allTones {
			img := RenderIcon("", tone, px)
			if got := img.RGBAAt(px/2, px-1-b); got != wantBase[tone] {
				t.Errorf("%v %d px: основа внизу %v, ждали %v", tone, px, got, wantBase[tone])
			}
			if px <= 20 && (tone == ToneGreen || tone == ToneBlue || tone == ToneRed) {
				if got := img.RGBAAt(px/2, px/2); got != wantBase[tone] {
					t.Errorf("%v %d px: в центре %v, ждали основу %v (цифры стоят на основе)", tone, px, got, wantBase[tone])
				}
			}
			top := img.RGBAAt(px/2, b)
			if wcagLuminance(top) <= wcagLuminance(wantBase[tone]) {
				t.Errorf("%v %d px: верх кнопки %v не светлее основы %v (нет блика)", tone, px, top, wantBase[tone])
			}
		}
		if RenderIcon("", IconTone(99), px).RGBAAt(px/2, px-1-b) != wantBase[ToneNoData] {
			t.Errorf("%d px: неизвестный тон не серый «нет данных»", px)
		}
	}
}

// Ловит (NFR-14): цифры и знаки нечитаемы на основе: белое на основе каждого тона с цифрами или
// белым знаком не меньше 4,5:1, тёмный знак паузы на жёлтом не меньше 4,5:1.
func TestToneBaseContrast(t *testing.T) {
	for _, tone := range []IconTone{ToneGreen, ToneBlue, ToneRed, ToneForbidden, ToneNotChild, ToneNoData} {
		if c := wcagContrast(white, wantBase[tone]); c < 4.5 {
			t.Errorf("%v: белое на %v — %.2f:1, нужно не меньше 4,5", tone, wantBase[tone], c)
		}
	}
	if c := wcagContrast(ink, wantBase[TonePause]); c < 4.5 {
		t.Errorf("пауза: тёмный знак на %v — %.2f:1, нужно не меньше 4,5", wantBase[TonePause], c)
	}
	// Визуальная приёмка T8: тёмно-синий «не ребёнок» сливался с тёмной панелью задач Windows.
	taskbar := color.RGBA{0x1F, 0x1F, 0x1F, 0xFF}
	if c := wcagContrast(wantBase[ToneNotChild], taskbar); c < 3 {
		t.Errorf("не ребёнок: основа %v к тёмной панели #1F1F1F — %.2f:1, нужно не меньше 3", wantBase[ToneNotChild], c)
	}
}

// unpremul — цвет пикселя без умножения на прозрачность (для непрозрачного — он сам).
func unpremul(c color.RGBA) color.RGBA {
	if c.A == 0xFF || c.A == 0 {
		return c
	}
	f := func(v uint8) uint8 { return uint8(min(255, int(v)*255/int(c.A))) }
	return color.RGBA{f(c.R), f(c.G), f(c.B), 0xFF}
}

// nearColor — цвета совпадают с точностью округления (±2 на канал после снятия прозрачности).
func nearColor(a, b color.RGBA) bool {
	d := func(u, v uint8) bool { return int(u)-int(v) <= 2 && int(v)-int(u) <= 2 }
	return d(a.R, b.R) && d(a.G, b.G) && d(a.B, b.B)
}

// nearWhite — сколько пикселей почти белые (каждый канал не меньше 0xD8): знаки сглажены.
func nearWhite(img *image.RGBA) int {
	n := 0
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			c := img.RGBAAt(x, y)
			if c.A == 0xFF && c.R >= 0xD8 && c.G >= 0xD8 && c.B >= 0xD8 {
				n++
			}
		}
	}
	return n
}

// Ловит (NFR-14, ТЗ 8.2.1 п. 1): белая цифра соседствует со светлым бликом или градиентом, где
// контраст меньше 4,5:1; на 24 и 32 px у цифр нет тёмной обводки 1 px.
func TestRenderIconDigitContrast(t *testing.T) {
	labels := []string{"0", "12", "45", "99", "2ч", "99ч", "∞", "88"}
	for _, px := range iconSizes {
		for _, tone := range digitTones {
			for _, label := range labels {
				img := RenderIcon(label, tone, px)
				for y := 0; y < px; y++ {
					for x := 0; x < px; x++ {
						p := img.RGBAAt(x, y)
						if p == hourYellow {
							// Жёлтая «ч» на всех размерах в тёмной обводке (Ruling T8-9).
							for _, d := range [][2]int{{-1, -1}, {0, -1}, {1, -1}, {-1, 0}, {1, 0}, {-1, 1}, {0, 1}, {1, 1}} {
								if n := unpremul(img.RGBAAt(x+d[0], y+d[1])); n != hourYellow && !nearColor(n, ink) {
									t.Fatalf("%v %q %d px: у «ч» в (%d,%d) сосед цвета %v, ждали тёмную обводку", tone, label, px, x, y, n)
								}
							}
							continue
						}
						if p != white {
							continue
						}
						for _, d := range [][2]int{{-1, -1}, {0, -1}, {1, -1}, {-1, 0}, {1, 0}, {-1, 1}, {0, 1}, {1, 1}} {
							n := unpremul(img.RGBAAt(x+d[0], y+d[1]))
							if n == white || nearColor(n, ink) {
								continue
							}
							if px >= 24 {
								t.Fatalf("%v %q %d px: у цифры в (%d,%d) сосед (%d,%d) цвета %v, ждали тёмную обводку", tone, label, px, x, y, x+d[0], y+d[1], n)
							}
							if c := wcagContrast(white, unpremul(n)); c < 4.5 {
								t.Fatalf("%v %q %d px: белое в (%d,%d) рядом с %v — %.2f:1", tone, label, px, x, y, n, c)
							}
						}
					}
				}
			}
		}
	}
}

// Ловит: надпись вылезает на обводку или за кнопку («99», «99ч», «∞» на любом размере), знак
// выпал при нехватке места, белое или его обводка у прозрачного края.
func TestRenderIconLabelInsideButton(t *testing.T) {
	labels := append([]string{"99", "99ч", "∞", "888"}, sampleLabels...)
	for _, px := range iconSizes {
		m := borderPx[px] + padPx[px] // ближе к краю белому нельзя (визуальная приёмка: «99ч» касалась обводки)
		for _, tone := range digitTones {
			for _, label := range labels {
				img := RenderIcon(label, tone, px)
				x0, y0, x1, y1, ok := inkBox(img)
				if !ok {
					t.Errorf("%q %d px: надписи нет", label, px)
					continue
				}
				if x0 < m || y0 < m || x1 > px-1-m || y1 > px-1-m {
					t.Errorf("%q %v %d px: надпись x %d..%d, y %d..%d ближе %d px к краю", label, tone, px, x0, x1, y0, y1, m)
				}
				// Белое — только в непрозрачной кнопке, и между ним и прозрачным краем по обеим осям
				// есть непрозрачный пиксель (обводка кнопки или цифр).
				for y := y0; y <= y1; y++ {
					for x := x0; x <= x1; x++ {
						if !isLabel(img.RGBAAt(x, y)) {
							continue
						}
						for _, d := range [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
							if a := img.RGBAAt(x+d[0], y+d[1]).A; a != 0xFF {
								t.Errorf("%q %d px: у белого (%d,%d) сосед (%d,%d) с альфой %d", label, px, x, y, x+d[0], y+d[1], a)
							}
						}
					}
				}
				if got, want := inkColumnGroups(img), len([]rune(label)); want <= 3 && got != want {
					t.Errorf("%q %d px: видно знаков %d, ждали %d\n%s", label, px, got, want, inkMask(img))
				}
			}
		}
	}
}

// Ловит: надпись мелкая (высота меньше половины значка, NFR-14); «∞» ниже цифр по форме.
func TestRenderIconLabelReadable(t *testing.T) {
	for _, px := range iconSizes {
		for _, label := range sampleLabels {
			img := RenderIcon(label, ToneBlue, px)
			_, y0, _, y1, ok := inkBox(img)
			if !ok {
				t.Errorf("%q %d px: надписи нет", label, px)
				continue
			}
			h := y1 - y0 + 1
			switch {
			case label == "∞":
			case len([]rune(label)) == 3:
				// Три знака («10ч»…«99ч») — набором меньше, как в макете (шрифт 13 вместо 17,
				// Ruling T8-6), но не ниже 3/8 значка.
				if 8*h < 3*px {
					t.Errorf("%q %d px: высота надписи %d меньше 3/8 значка", label, px, h)
				}
			case 2*h < px:
				t.Errorf("%q %d px: высота надписи %d меньше половины значка", label, px, h)
			}
		}
	}
}

// Ловит: знаки надписи слипаются в пятно (нет столбца без белого между ними).
func TestRenderIconGlyphsStaySeparate(t *testing.T) {
	cases := []struct {
		label string
		want  int
	}{
		{"7", 1}, {"∞", 1}, {"ч", 1},
		{"85", 2}, {"99", 2}, {"11", 2}, {"1ч", 2}, {"2ч", 2}, {"15", 2},
		{"10ч", 3}, {"24ч", 3}, {"99ч", 3}, {"888", 3},
	}
	for _, px := range iconSizes {
		for _, tc := range cases {
			img := RenderIcon(tc.label, ToneGreen, px)
			if got := inkColumnGroups(img); got != tc.want {
				t.Errorf("%q %d px: видно знаков %d, ожидалось %d\n%s", tc.label, px, got, tc.want, inkMask(img))
			}
		}
	}
}

// Ловит: разные надписи рисуются одинаково (значок не говорит, сколько осталось).
func TestRenderIconDifferentLabelsDiffer(t *testing.T) {
	labels := append([]string{"", "ч", "8", "88", "4", "14", "1ч"}, sampleLabels...)
	for _, px := range iconSizes {
		seen := map[string]string{}
		for _, label := range labels {
			key := string(RenderIcon(label, ToneBlue, px).Pix)
			if other, dup := seen[key]; dup && other != label {
				t.Errorf("%d px: надписи %q и %q нарисованы одинаково", px, other, label)
			}
			seen[key] = label
		}
	}
}

// Ловит: надпись смещается или меняется при смене цвета; один и тот же текст на зелёном,
// синем и красном стоит в одном месте, а сами значки разного цвета.
func TestRenderIconToneChangesOnlyColors(t *testing.T) {
	for _, px := range iconSizes {
		for _, label := range sampleLabels {
			base := inkMask(RenderIcon(label, ToneGreen, px))
			for _, tone := range []IconTone{ToneBlue, ToneRed} {
				if got := inkMask(RenderIcon(label, tone, px)); got != base {
					t.Errorf("%q %d px: надпись на %v отличается от зелёной", label, px, tone)
				}
			}
		}
	}
}

// Ловит: у паузы, запретных часов, учётки не ребёнка и «нет данных» на значке цифры (таймер,
// которого нет) или знаки неотличимы друг от друга; знак не того цвета (пауза тёмная на жёлтом,
// остальные белые); три точки слиплись; луна симметрична (это круг, а не месяц).
func TestRenderIconSymbols(t *testing.T) {
	symbols := []IconTone{TonePause, ToneForbidden, ToneNotChild, ToneNoData}
	for _, px := range iconSizes {
		b := borderPx[px]
		seen := map[string]IconTone{}
		for _, tone := range symbols {
			img := RenderIcon("", tone, px)
			for _, label := range []string{"85", "∞", "0", "99ч"} {
				if !bytes.Equal(RenderIcon(label, tone, px).Pix, img.Pix) {
					t.Errorf("%v %d px: надпись %q изменила значок со знаком", tone, px, label)
				}
			}
			key := string(img.Pix)
			if other, dup := seen[key]; dup {
				t.Errorf("%d px: %v и %v нарисованы одинаково", px, other, tone)
			}
			seen[key] = tone
			inner := 0 // тёмных пикселей знака внутри обводки
			for y := b + 1; y < px-1-b; y++ {
				for x := b + 1; x < px-1-b; x++ {
					if img.RGBAAt(x, y) == ink {
						inner++
					}
				}
			}
			whites := countColor(img, white)
			switch tone {
			case TonePause:
				if whites != 0 || inner < px*px/16 {
					t.Errorf("пауза %d px: белых %d (ждали 0), тёмных внутри %d (ждали не меньше %d)", px, whites, inner, px*px/16)
				}
				if mid := img.RGBAAt(px/2, px/2); mid == ink || mid == white {
					t.Errorf("пауза %d px: между полосками не просвет, а %v", px, mid)
				}
			case ToneNoData:
				if g := inkColumnGroups(img); g != 3 {
					t.Errorf("нет данных %d px: видно точек %d, ждали 3\n%s", px, g, inkMask(img))
				}
			case ToneForbidden:
				if w := nearWhite(img); w < px*px/20 {
					t.Errorf("луна %d px: почти белых пикселей %d, мало", px, w)
				}
				if m := inkMask(img); m == mirrorMask(m) {
					t.Errorf("луна %d px: рисунок симметричен, это не месяц\n%s", px, m)
				}
			case ToneNotChild:
				if w := nearWhite(img); w < px*px/20 {
					t.Errorf("щит %d px: почти белых пикселей %d, мало", px, w)
				}
			}
		}
	}
}

// mirrorMask отражает маску inkMask слева направо.
func mirrorMask(m string) string {
	lines := strings.Split(strings.TrimSuffix(m, "\n"), "\n")
	for i, l := range lines {
		r := []byte(l)
		for a, z := 0, len(r)-1; a < z; a, z = a+1, z-1 {
			r[a], r[z] = r[z], r[a]
		}
		lines[i] = string(r)
	}
	return strings.Join(lines, "\n") + "\n"
}

// Ловит (визуальная приёмка T8, Ruling T8-8): «ч» у часов не жёлтая или цифры не белые, жёлтое
// там, где часов нет; у «99ч» на 32 px «ч» вплотную к правому краю.
func TestRenderIconHourLetterYellow(t *testing.T) {
	for _, px := range iconSizes {
		for _, label := range []string{"1ч", "2ч", "10ч", "24ч", "99ч"} {
			img := RenderIcon(label, ToneGreen, px)
			last := len([]rune(label)) - 1
			group, inside := -1, false
			for x := 0; x < px; x++ {
				has := false
				for y := 0; y < px; y++ {
					if isLabel(img.RGBAAt(x, y)) {
						has = true
					}
				}
				if has && !inside {
					group++
				}
				inside = has
				for y := 0; y < px; y++ {
					c := img.RGBAAt(x, y)
					if !isLabel(c) {
						continue
					}
					if group == last && c != hourYellow {
						t.Errorf("%q %d px: пиксель «ч» (%d,%d) цвета %v, ждали жёлтый", label, px, x, y, c)
					}
					if group < last && c != white {
						t.Errorf("%q %d px: пиксель цифры (%d,%d) цвета %v, ждали белый", label, px, x, y, c)
					}
				}
			}
			if group != last {
				t.Errorf("%q %d px: видно знаков %d\n%s", label, px, group+1, inkMask(img))
			}
			_, _, x1, _, _ := inkBox(img)
			// Справа от «ч» — её тёмная обводка и не меньше 1 px основы до обводки кнопки.
			if gap := px - 1 - borderPx[px] - x1; gap < 2 {
				t.Errorf("%q %d px: от «ч» до обводки кнопки %d px, нужно не меньше 2\n%s", label, px, gap, inkMask(img))
			}
		}
		for _, label := range []string{"45", "99", "0", "∞"} {
			if n := countColor(RenderIcon(label, ToneGreen, px), hourYellow); n != 0 {
				t.Errorf("%q %d px: жёлтых пикселей %d, «ч» нет", label, px, n)
			}
		}
	}
}

// Ловит: мусор в надписи роняет значок или рисует за краем (L-37): неизвестные знаки
// пропускаются, слишком длинная надпись укорачивается и остаётся внутри обводки.
func TestRenderIconHostileLabels(t *testing.T) {
	onlyUnknown := []string{"x", "abc", "ё", "\x00", " ", "💥", "\xff\xfe", "?!", "-"}
	long := []string{"12345", strings.Repeat("9", 100), "∞∞∞", "1ч1ч1ч", "99ччч"}
	for _, px := range iconSizes {
		b := borderPx[px] + padPx[px]
		blank := string(RenderIcon("", ToneRed, px).Pix)
		for _, label := range onlyUnknown {
			if string(RenderIcon(label, ToneRed, px).Pix) != blank {
				t.Errorf("%d px: неизвестная надпись %q должна давать пустую кнопку", px, label)
			}
		}
		for _, label := range long {
			img := RenderIcon(label, ToneRed, px)
			x0, y0, x1, y1, ok := inkBox(img)
			if !ok {
				t.Errorf("%d px: длинная надпись %q не нарисована", px, label)
				continue
			}
			if x0 < b || y0 < b || x1 > px-1-b || y1 > px-1-b {
				t.Errorf("%d px: длинная надпись %q вышла за кнопку: x %d..%d, y %d..%d", px, label, x0, x1, y0, y1)
			}
			if n := inkColumnGroups(img); n > 3 {
				t.Errorf("%d px: у длинной надписи %q видно %d знаков, предел 3", px, label, n)
			}
		}
		if string(RenderIcon("8x5", ToneRed, px).Pix) != string(RenderIcon("85", ToneRed, px).Pix) {
			t.Errorf("%d px: неизвестный знак внутри надписи должен пропускаться без сдвига остальных", px)
		}
	}
}

// Ловит: размер вне 16, 20, 24, 32 (Windows при 175 % просит 28 px) даёт nil, нулевую картинку
// или панику; берётся ближайший поддерживаемый размер, при равенстве больший.
func TestRenderIconUnsupportedSizeSnaps(t *testing.T) {
	cases := []struct{ ask, want int }{
		{-5, 16}, {0, 16}, {1, 16}, {16, 16}, {17, 16}, {18, 20}, {20, 20}, {21, 20}, {22, 24},
		{24, 24}, {27, 24}, {28, 32}, {32, 32}, {40, 32}, {1000, 32},
	}
	for _, tc := range cases {
		img := RenderIcon("85", ToneGreen, tc.ask)
		if img == nil {
			t.Errorf("RenderIcon(px=%d) = nil", tc.ask)
			continue
		}
		if img.Bounds().Dx() != tc.want || img.Bounds().Dy() != tc.want {
			t.Errorf("RenderIcon(px=%d): размер %v, ожидалось %d×%d", tc.ask, img.Bounds(), tc.want, tc.want)
		}
	}
}

// Ловит: тон вне списка рисуется прозрачным или с цифрами; он должен выглядеть как «нет данных».
func TestRenderIconUnknownToneLooksNoData(t *testing.T) {
	for _, px := range iconSizes {
		for _, tone := range []IconTone{IconTone(77), IconTone(-1)} {
			if !bytes.Equal(RenderIcon("85", tone, px).Pix, RenderIcon("", ToneNoData, px).Pix) {
				t.Errorf("%d px: тон %d нарисован не как «нет данных»", px, int(tone))
			}
		}
	}
}

// Ловит: опечатка в растре шрифта: лишний бит правее ширины знака, цифры разной ширины или
// высоты, пустая строка; в главном наборе размера нет цифры, «ч» или «∞»; «ч» не ниже цифр.
func TestFontTablesAreConsistent(t *testing.T) {
	for _, px := range iconSizes {
		for i, f := range facesFor(px) {
			need := "0123456789ч"
			if i == 0 {
				need += "∞"
			}
			w0 := -1
			for _, r := range need {
				g, ok := f.glyphs[r]
				if !ok {
					t.Errorf("%d px, набор %d: нет знака %q", px, i, r)
					continue
				}
				if len(g.rows) == 0 || len(g.rows) > f.lineH {
					t.Errorf("%d px, набор %d: у знака %q строк %d, строка набора %d", px, i, r, len(g.rows), f.lineH)
				}
				if r >= '0' && r <= '9' {
					if len(g.rows) != f.lineH {
						t.Errorf("%d px, набор %d: цифра %q высотой %d, строка %d", px, i, r, len(g.rows), f.lineH)
					}
					if w0 < 0 {
						w0 = g.w
					} else if g.w != w0 {
						t.Errorf("%d px, набор %d: цифра %q шириной %d, у «0» %d", px, i, r, g.w, w0)
					}
				}
				if r == 'ч' && 3*len(g.rows) > 2*f.lineH+2 {
					t.Errorf("%d px, набор %d: «ч» высотой %d из %d — не ниже цифр, спутается с «4»", px, i, len(g.rows), f.lineH)
				}
				for j, row := range g.rows {
					if row>>uint(g.w) != 0 {
						t.Errorf("%d px, набор %d: у знака %q в строке %d биты правее ширины %d", px, i, r, j, g.w)
					}
					if row == 0 {
						t.Errorf("%d px, набор %d: у знака %q пустая строка %d", px, i, r, j)
					}
				}
			}
		}
	}
}

// holes — сколько замкнутых просветов (не белых областей, не достающих до края рамки надписи)
// у белой надписи: у «0» один, у «∞» два.
func holes(img *image.RGBA) int {
	x0, y0, x1, y1, ok := inkBox(img)
	if !ok {
		return 0
	}
	w, h := x1-x0+1, y1-y0+1
	seen := make([]bool, w*h)
	open := func(x, y int) bool { return !isLabel(img.RGBAAt(x0+x, y0+y)) }
	var fill func(x, y int) bool
	fill = func(x, y int) bool { // true — область дошла до края
		if x < 0 || y < 0 || x >= w || y >= h {
			return true
		}
		if seen[y*w+x] || !open(x, y) {
			return false
		}
		seen[y*w+x] = true
		edge := false
		for _, d := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			if fill(x+d[0], y+d[1]) {
				edge = true
			}
		}
		return edge
	}
	n := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if !seen[y*w+x] && open(x, y) && !fill(x, y) {
				n++
			}
		}
	}
	return n
}

// Ловит (визуальная приёмка T8): «0» на 16 и 20 px похож на «|» (уже 5 px или без просвета),
// «∞» читается как крест (нет двух петель), жирные цифры с тонкими линиями.
func TestRenderIconZeroAndInfinityShapes(t *testing.T) {
	for _, px := range iconSizes {
		img := RenderIcon("0", ToneRed, px)
		x0, _, x1, _, _ := inkBox(img)
		if w := x1 - x0 + 1; w < 5 {
			t.Errorf("«0» %d px: ширина %d, нужно не меньше 5", px, w)
		}
		if n := holes(img); n != 1 {
			t.Errorf("«0» %d px: просветов %d, ждали 1\n%s", px, n, inkMask(img))
		}
		inf := RenderIcon("∞", ToneGreen, px)
		if n := holes(inf); n != 2 {
			t.Errorf("«∞» %d px: петель %d, ждали 2 (восьмёрка на боку)\n%s", px, n, inkMask(inf))
		}
		if n := inkColumnGroups(inf); n != 1 {
			t.Errorf("«∞» %d px: распалось на %d части", px, n)
		}
	}
	// Штрих цифр главного набора не тоньше 2 px: у каждой строки каждой цифры 16 px каждый
	// отрезок по горизонтали не короче 2 px.
	for _, r := range "0235689" {
		img := RenderIcon(string(r), ToneBlue, 16)
		_, y0, _, y1, _ := inkBox(img)
		for y := y0; y <= y1; y++ {
			run := 0
			for x := 0; x <= 16; x++ {
				if x < 16 && img.RGBAAt(x, y) == white {
					run++
					continue
				}
				if run == 1 {
					t.Errorf("цифра %q 16 px: в ряду %d штрих 1 px\n%s", r, y, inkMask(img))
				}
				run = 0
			}
		}
	}
}

// topOfGroup — верхний белый ряд n-й (с нуля) группы столбцов надписи.
func topOfGroup(img *image.RGBA, n int) int {
	group, inside, top := -1, false, img.Bounds().Dy()
	for x := 0; x < img.Bounds().Dx(); x++ {
		has := false
		for y := 0; y < img.Bounds().Dy(); y++ {
			if isLabel(img.RGBAAt(x, y)) {
				has = true
				if group+boolInt(!inside) == n {
					top = min(top, y)
				}
			}
		}
		if has && !inside {
			group++
		}
		inside = has
	}
	return top
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Ловит (визуальная приёмка T8): «2ч» на 16 px читалось как «24», «99ч» как «994»: «ч» должна
// отличаться от «4» по маске и начинаться заметно ниже цифр (строчная буква).
func TestRenderIconHourLetterNotFour(t *testing.T) {
	pairs := [][2]string{{"2ч", "24"}, {"10ч", "104"}, {"99ч", "994"}}
	for _, px := range iconSizes {
		for _, p := range pairs {
			h, f := RenderIcon(p[0], ToneGreen, px), RenderIcon(p[1], ToneGreen, px)
			if inkMask(h) == inkMask(f) {
				t.Errorf("%d px: %q и %q нарисованы одинаково", px, p[0], p[1])
				continue
			}
			last := len([]rune(p[0])) - 1
			digitTop, chTop, fourTop := topOfGroup(h, 0), topOfGroup(h, last), topOfGroup(f, last)
			if chTop-digitTop < 2 || chTop-fourTop < 2 {
				t.Errorf("%d px: в %q «ч» начинается в ряду %d, цифра в %d, «4» в %d — не ниже на 2 px\n%s",
					px, p[0], chTop, digitTop, fourTop, inkMask(h))
			}
		}
	}
}

// Ловит: надпись, которую выдаёт TrayLabel, содержит знак, которого нет в шрифте значка,
// и значок молча рисуется без него; каждый остаток от 0 до суток и «∞» рисуется целиком.
func TestEveryTrayLabelIsDrawnCompletely(t *testing.T) {
	check := func(label string) {
		for _, px := range iconSizes {
			img := RenderIcon(label, ToneGreen, px)
			if got, want := inkColumnGroups(img), len([]rune(label)); got != want {
				t.Fatalf("надпись %q при %d px: нарисовано знаков %d из %d", label, px, got, want)
			}
		}
	}
	for m := -5; m <= 1500; m++ {
		check(TrayLabel(m, false))
	}
	check(TrayLabel(0, true))
	check(TrayLabel(1<<40, false))
}

// sheetRow — строка листа значков: надпись и тон.
type sheetRow struct {
	label string
	tone  IconTone
}

// writeIconSheet рисует лист: в каждой строке значки 32, 24, 20 и 16 px крупно ×zoom (каждый
// пиксель — квадрат без сглаживания, на шахматке, чтобы видна была прозрачность) и 1:1 на
// тёмной (#1F1F1F) и светлой (#EEF0F3) панели задач.
func writeIconSheet(t *testing.T, path string, rows []sheetRow, zoom int) {
	t.Helper()
	const pad = 16
	sizes := []int{32, 24, 20, 16}
	bigW, stripW := 0, 0
	for _, s := range sizes {
		bigW += s*zoom + pad
		stripW += s + 6
	}
	rowH := 32*zoom + pad
	w, h := pad+bigW+2*(stripW+pad), pad+len(rows)*rowH
	sheet := image.NewRGBA(image.Rect(0, 0, w, h))
	fill := func(r image.Rectangle, c color.RGBA) {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				sheet.SetRGBA(x, y, c)
			}
		}
	}
	over := func(dst, src color.RGBA) color.RGBA { // src уже умножен на прозрачность
		k := 255 - int(src.A)
		return color.RGBA{uint8(int(src.R) + int(dst.R)*k/255), uint8(int(src.G) + int(dst.G)*k/255),
			uint8(int(src.B) + int(dst.B)*k/255), 0xFF}
	}
	fill(sheet.Bounds(), color.RGBA{0x30, 0x34, 0x3A, 0xFF})
	for i, row := range rows {
		y0 := pad + i*rowH
		x := pad
		for _, s := range sizes {
			img := RenderIcon(row.label, row.tone, s)
			for y := 0; y < s*zoom; y++ {
				for xx := 0; xx < s*zoom; xx++ {
					bg := color.RGBA{0xC8, 0xC8, 0xC8, 0xFF}
					if (xx/zoom+y/zoom)%2 == 0 {
						bg = color.RGBA{0xF0, 0xF0, 0xF0, 0xFF}
					}
					sheet.SetRGBA(x+xx, y0+y, over(bg, img.RGBAAt(xx/zoom, y/zoom)))
				}
			}
			x += s*zoom + pad
		}
		for _, bg := range []color.RGBA{{0x1F, 0x1F, 0x1F, 0xFF}, {0xEE, 0xF0, 0xF3, 0xFF}} {
			fill(image.Rect(x, y0, x+stripW, y0+40), bg)
			sx := x + 3
			for _, s := range sizes {
				img := RenderIcon(row.label, row.tone, s)
				for y := 0; y < s; y++ {
					for xx := 0; xx < s; xx++ {
						sheet.SetRGBA(sx+xx, y0+4+y, over(bg, img.RGBAAt(xx, y)))
					}
				}
				sx += s + 6
			}
			x += stripW + pad
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, sheet); err != nil {
		t.Fatal(err)
	}
	t.Logf("лист значков: %s", path)
}

// TestTrayIconSheet пишет лист всех тонов и размеров для визуальной приёмки (visual-reviewer):
// крупно ×8 и 1:1. Только по запросу: путь в TRAY_ICON_SHEET (go test -run TestTrayIconSheet).
func TestTrayIconSheet(t *testing.T) {
	path := os.Getenv("TRAY_ICON_SHEET")
	if path == "" {
		t.Skip("лист значков пишется, только если задан TRAY_ICON_SHEET")
	}
	writeIconSheet(t, path, []sheetRow{
		{"2ч", ToneGreen}, {"99ч", ToneGreen}, {"99", ToneGreen}, {"∞", ToneGreen},
		{"45", ToneBlue}, {"12", ToneRed}, {"0", ToneRed},
		{"", TonePause}, {"", ToneForbidden}, {"", ToneNotChild}, {"", ToneNoData},
	}, 8)
}

// TestTrayIconHoursSheet пишет лист вырезов часов против минут («2ч»/«24», «99ч»/«99») крупно ×12
// и 1:1 — для приёмки жёлтой «ч» (Ruling T8-8). Путь в TRAY_ICON_HOURS_SHEET.
func TestTrayIconHoursSheet(t *testing.T) {
	path := os.Getenv("TRAY_ICON_HOURS_SHEET")
	if path == "" {
		t.Skip("лист часов пишется, только если задан TRAY_ICON_HOURS_SHEET")
	}
	writeIconSheet(t, path, []sheetRow{
		{"2ч", ToneGreen}, {"24", ToneBlue}, {"99ч", ToneGreen}, {"99", ToneGreen},
	}, 12)
}

// icoEntry — запись каталога ICO, прочитанная из байтов.
type icoEntry struct {
	w, h, colors, reserved byte
	planes, bpp            uint16
	size, offset           uint32
}

func parseICO(t *testing.T, data []byte) []icoEntry {
	t.Helper()
	if len(data) < 6 {
		t.Fatalf("ICO короче заголовка: %d байт", len(data))
	}
	le := binary.LittleEndian
	if le.Uint16(data[0:2]) != 0 {
		t.Errorf("reserved = %d, ожидался 0", le.Uint16(data[0:2]))
	}
	if le.Uint16(data[2:4]) != 1 {
		t.Errorf("type = %d, ожидалась 1 (значок)", le.Uint16(data[2:4]))
	}
	count := int(le.Uint16(data[4:6]))
	if len(data) < 6+16*count {
		t.Fatalf("каталог на %d записей не помещается в %d байт", count, len(data))
	}
	entries := make([]icoEntry, count)
	for i := range entries {
		d := data[6+16*i : 6+16*(i+1)]
		entries[i] = icoEntry{
			w: d[0], h: d[1], colors: d[2], reserved: d[3],
			planes: le.Uint16(d[4:6]), bpp: le.Uint16(d[6:8]),
			size: le.Uint32(d[8:12]), offset: le.Uint32(d[12:16]),
		}
	}
	return entries
}

var pngSignature = []byte("\x89PNG\r\n\x1a\n")

func sameNRGBA(a, b image.Image) bool {
	if a.Bounds().Dx() != b.Bounds().Dx() || a.Bounds().Dy() != b.Bounds().Dy() {
		return false
	}
	for y := 0; y < a.Bounds().Dy(); y++ {
		for x := 0; x < a.Bounds().Dx(); x++ {
			ca := color.NRGBAModel.Convert(a.At(a.Bounds().Min.X+x, a.Bounds().Min.Y+y))
			cb := color.NRGBAModel.Convert(b.At(b.Bounds().Min.X+x, b.Bounds().Min.Y+y))
			if ca != cb {
				return false
			}
		}
	}
	return true
}

// Ловит: контейнер ICO собран неверно: заголовок, число записей, ширина и высота в
// каталоге, 32 бита на пиксель, размеры и смещения данных (Windows не покажет такой значок),
// внутри не PNG или PNG не тот размер и не те пиксели.
func TestEncodeICOStructure(t *testing.T) {
	var imgs []image.Image
	for _, px := range iconSizes {
		imgs = append(imgs, RenderIcon("85", ToneRed, px))
	}
	data, err := EncodeICO(imgs...)
	if err != nil {
		t.Fatalf("EncodeICO: %v", err)
	}
	entries := parseICO(t, data)
	if len(entries) != len(iconSizes) {
		t.Fatalf("записей %d, ожидалось %d", len(entries), len(iconSizes))
	}
	nextOffset := uint32(6 + 16*len(iconSizes))
	for i, e := range entries {
		px := iconSizes[i]
		if int(e.w) != px || int(e.h) != px {
			t.Errorf("запись %d: размер %d×%d, ожидалось %d×%d", i, e.w, e.h, px, px)
		}
		if e.colors != 0 || e.reserved != 0 || e.planes != 1 || e.bpp != 32 {
			t.Errorf("запись %d: colors=%d reserved=%d planes=%d bpp=%d, ожидалось 0 0 1 32", i, e.colors, e.reserved, e.planes, e.bpp)
		}
		if e.offset != nextOffset {
			t.Errorf("запись %d: смещение %d, ожидалось %d (данные подряд после каталога)", i, e.offset, nextOffset)
		}
		end := uint64(e.offset) + uint64(e.size)
		if e.size == 0 || end > uint64(len(data)) {
			t.Fatalf("запись %d: данные [%d, %d) выходят за %d байт", i, e.offset, end, len(data))
		}
		chunk := data[e.offset:end]
		if !bytes.HasPrefix(chunk, pngSignature) {
			t.Errorf("запись %d: по смещению %d нет сигнатуры PNG", i, e.offset)
			continue
		}
		dec, err := png.Decode(bytes.NewReader(chunk))
		if err != nil {
			t.Errorf("запись %d: png.Decode: %v", i, err)
			continue
		}
		if dec.Bounds().Dx() != px || dec.Bounds().Dy() != px {
			t.Errorf("запись %d: PNG размером %v, ожидалось %d×%d", i, dec.Bounds(), px, px)
		}
		if !sameNRGBA(dec, imgs[i]) {
			t.Errorf("запись %d: пиксели PNG не совпали с исходной картинкой", i)
		}
		nextOffset = uint32(end)
	}
	if int(nextOffset) != len(data) {
		t.Errorf("после последней записи осталось %d лишних байт", len(data)-int(nextOffset))
	}
}

// Ловит: одиночная картинка кладётся не сразу за каталогом (смещение 22) и размер 256
// пишется числом 256 вместо нуля (в ICO ноль означает 256).
func TestEncodeICOSingleAndLarge(t *testing.T) {
	data, err := EncodeICO(RenderIcon("∞", ToneGreen, 16))
	if err != nil {
		t.Fatalf("EncodeICO: %v", err)
	}
	if e := parseICO(t, data); len(e) != 1 || e[0].offset != 22 {
		t.Errorf("одна запись: %+v, смещение должно быть 22", e)
	}

	big := image.NewRGBA(image.Rect(0, 0, 256, 256))
	data, err = EncodeICO(big)
	if err != nil {
		t.Fatalf("EncodeICO 256: %v", err)
	}
	e := parseICO(t, data)
	if e[0].w != 0 || e[0].h != 0 {
		t.Errorf("256 px записано как %d×%d, в ICO это 0×0", e[0].w, e[0].h)
	}
	dec, err := png.Decode(bytes.NewReader(data[e[0].offset : e[0].offset+e[0].size]))
	if err != nil || dec.Bounds().Dx() != 256 || dec.Bounds().Dy() != 256 {
		t.Errorf("PNG записи 256: %v, ошибка %v", dec, err)
	}

	wide := image.NewRGBA(image.Rect(0, 0, 32, 16))
	data, err = EncodeICO(wide)
	if err != nil {
		t.Fatalf("EncodeICO 32×16: %v", err)
	}
	if e := parseICO(t, data); e[0].w != 32 || e[0].h != 16 {
		t.Errorf("запись 32×16 в каталоге %d×%d", e[0].w, e[0].h)
	}
}

// Ловит: пустой список, пустая картинка, картинка больше 256 px или нулевого размера
// молча дают битый файл вместо ошибки.
func TestEncodeICOErrors(t *testing.T) {
	cases := []struct {
		name string
		imgs []image.Image
	}{
		{"нет картинок", nil},
		{"пустой список", []image.Image{}},
		{"nil вместо картинки", []image.Image{nil}},
		{"хорошая и nil", []image.Image{RenderIcon("1", ToneRed, 16), nil}},
		{"шире 256", []image.Image{image.NewRGBA(image.Rect(0, 0, 257, 16))}},
		{"выше 256", []image.Image{image.NewRGBA(image.Rect(0, 0, 16, 257))}},
		{"нулевой размер", []image.Image{image.NewRGBA(image.Rect(0, 0, 0, 0))}},
		{"нулевая высота", []image.Image{image.NewRGBA(image.Rect(0, 0, 16, 0))}},
	}
	for _, tc := range cases {
		data, err := EncodeICO(tc.imgs...)
		if err == nil {
			t.Errorf("%s: ожидалась ошибка, получено %d байт", tc.name, len(data))
		}
		if data != nil {
			t.Errorf("%s: при ошибке должен возвращаться nil, получено %d байт", tc.name, len(data))
		}
	}
}
