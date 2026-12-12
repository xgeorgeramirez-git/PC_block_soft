package systray

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
)

// Размеры значка в пикселях: масштаб Windows 100, 125, 150 и 200 % (ТЗ 8.2.1 п. 1, NFR-14).
const (
	size100 = 16
	size125 = 20
	size150 = 24
	size200 = 32
)

// glyph — знак растрового шрифта: w столбцов, строки сверху вниз, старший бит слева.
// Строка знака ниже строки набора (lineH) прижимается к низу, как «ч» к цифрам;
// mid=true выравнивает знак по центру строки (для «∞»).
type glyph struct {
	w    int
	mid  bool
	rows []uint32
}

// mustGlyph строит знак из строк растра («X» — пиксель, «.» — пусто); строки одной длины.
func mustGlyph(mid bool, rows ...string) glyph {
	g := glyph{w: len(rows[0]), mid: mid}
	for _, r := range rows {
		if len(r) != g.w {
			panic("systray: строки знака разной длины: " + r)
		}
		var bits uint32
		for _, c := range r {
			bits <<= 1
			if c == 'X' {
				bits |= 1
			}
		}
		g.rows = append(g.rows, bits)
	}
	return g
}

// face — набор знаков одного размера. Растр рисуется целыми пикселями, без сглаживания;
// scale — целое увеличение (32 px — удвоенный набор 9 строк).
type face struct {
	glyphs map[rune]glyph
	lineH  int // высота цифр в пикселях растра
	gap    int // промежуток между знаками в пикселях растра
	scale  int
}

// Шрифты — жирные округлые цифры макета (Rubik 900, вариант А): штрих не тоньше 2 px.
// «ч» — строчная, ниже цифр и без косой «4», чтобы «2ч» не читалось как «24» (Ruling T8-5).

// Жирный набор 9 строк (16 px, удвоенный — 32 px): цифры 5×9, штрих 2 px; «ч» 5×6 строчная, ниже цифр; «∞» 11×6 — две петли с перемычкой.
var glyphsB9 = map[rune]glyph{
	'0': mustGlyph(false, ".XXX.", "XXXXX", "XX.XX", "XX.XX", "XX.XX", "XX.XX", "XX.XX", "XXXXX", ".XXX."),
	'1': mustGlyph(false, "..XX.", ".XXX.", "XXXX.", "..XX.", "..XX.", "..XX.", "..XX.", "..XX.", "..XX."),
	'2': mustGlyph(false, ".XXX.", "XXXXX", "XX.XX", "...XX", "..XXX", ".XXX.", "XXX..", "XXXXX", "XXXXX"),
	'3': mustGlyph(false, ".XXX.", "XXXXX", "...XX", "..XXX", "..XXX", "...XX", "...XX", "XXXXX", ".XXX."),
	'4': mustGlyph(false, "...XX", "..XXX", ".XXXX", "XX.XX", "XXXXX", "XXXXX", "...XX", "...XX", "...XX"),
	'5': mustGlyph(false, "XXXXX", "XXXXX", "XX...", "XXXX.", "XXXXX", "...XX", "...XX", "XXXXX", "XXXX."),
	'6': mustGlyph(false, ".XXX.", "XXXX.", "XX...", "XXXX.", "XXXXX", "XX.XX", "XX.XX", "XXXXX", ".XXX."),
	'7': mustGlyph(false, "XXXXX", "XXXXX", "...XX", "..XXX", "..XX.", ".XXX.", ".XX..", ".XX..", ".XX.."),
	'8': mustGlyph(false, ".XXX.", "XXXXX", "XX.XX", "XXXXX", ".XXX.", "XXXXX", "XX.XX", "XXXXX", ".XXX."),
	'9': mustGlyph(false, ".XXX.", "XXXXX", "XX.XX", "XX.XX", "XXXXX", ".XXXX", "...XX", ".XXXX", ".XXX."),
	'ч': mustGlyph(false, "XX.XX", "XX.XX", "XXXXX", ".XXXX", "...XX", "...XX"),
	'∞': mustGlyph(true, ".XXX...XXX.", "XX.XX.XX.XX", "XX..XXX..XX", "XX..XXX..XX", "XX.XX.XX.XX", ".XXX...XXX."),
}

// Жирный набор 12 строк (20 px; «99ч» на 32 px): цифры 6×12, штрих 2 px, просвет 2; «ч» 6×8; «∞» 14×8.
var glyphsB12 = map[rune]glyph{
	'0': mustGlyph(false, ".XXXX.", "XXXXXX", "XX..XX", "XX..XX", "XX..XX", "XX..XX", "XX..XX", "XX..XX", "XX..XX", "XX..XX", "XXXXXX", ".XXXX."),
	'1': mustGlyph(false, "...XX.", "..XXX.", ".XXXX.", "XX.XX.", "...XX.", "...XX.", "...XX.", "...XX.", "...XX.", "...XX.", "...XX.", "...XX."),
	'2': mustGlyph(false, ".XXXX.", "XXXXXX", "XX..XX", "....XX", "...XXX", "..XXX.", ".XXX..", "XXX...", "XX....", "XX....", "XXXXXX", "XXXXXX"),
	'3': mustGlyph(false, ".XXXX.", "XXXXXX", "XX..XX", "....XX", "...XXX", "..XXX.", "..XXXX", "....XX", "....XX", "XX..XX", "XXXXXX", ".XXXX."),
	'4': mustGlyph(false, "....XX", "...XXX", "..XXXX", ".XX.XX", "XX..XX", "XX..XX", "XXXXXX", "XXXXXX", "....XX", "....XX", "....XX", "....XX"),
	'5': mustGlyph(false, "XXXXXX", "XXXXXX", "XX....", "XX....", "XXXXX.", "XXXXXX", "....XX", "....XX", "....XX", "XX..XX", "XXXXXX", ".XXXX."),
	'6': mustGlyph(false, ".XXXX.", "XXXXX.", "XX....", "XX....", "XXXXX.", "XXXXXX", "XX..XX", "XX..XX", "XX..XX", "XX..XX", "XXXXXX", ".XXXX."),
	'7': mustGlyph(false, "XXXXXX", "XXXXXX", "....XX", "....XX", "...XXX", "...XX.", "..XXX.", "..XX..", "..XX..", "..XX..", "..XX..", "..XX.."),
	'8': mustGlyph(false, ".XXXX.", "XXXXXX", "XX..XX", "XX..XX", "XXXXXX", ".XXXX.", "XXXXXX", "XX..XX", "XX..XX", "XX..XX", "XXXXXX", ".XXXX."),
	'9': mustGlyph(false, ".XXXX.", "XXXXXX", "XX..XX", "XX..XX", "XX..XX", "XXXXXX", ".XXXXX", "....XX", "....XX", "XX..XX", "XXXXXX", ".XXXX."),
	'ч': mustGlyph(false, "XX..XX", "XX..XX", "XX..XX", "XXXXXX", ".XXXXX", "....XX", "....XX", "....XX"),
	'∞': mustGlyph(true, ".XXXX....XXXX.", "XXXXXX..XXXXXX", "XX..XX..XX..XX", "XX...XXXX...XX", "XX...XXXX...XX", "XX..XX..XX..XX", "XXXXXX..XXXXXX", ".XXXX....XXXX."),
}

// Жирный набор 14 строк (24 px): цифры 7×14, штрих 3 px; «ч» 7×10; «∞» берётся из набора 12 строк.
var glyphsB14 = map[rune]glyph{
	'0': mustGlyph(false, ".XXXXX.", "XXXXXXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXXXXXX", ".XXXXX."),
	'1': mustGlyph(false, "..XXX..", ".XXXX..", "XXXXX..", "..XXX..", "..XXX..", "..XXX..", "..XXX..", "..XXX..", "..XXX..", "..XXX..", "..XXX..", "..XXX..", "..XXX..", "..XXX.."),
	'2': mustGlyph(false, ".XXXXX.", "XXXXXXX", "XXX.XXX", "....XXX", "....XXX", "...XXXX", "..XXXX.", ".XXXX..", "XXXX...", "XXX....", "XXX....", "XXX....", "XXXXXXX", "XXXXXXX"),
	'3': mustGlyph(false, ".XXXXX.", "XXXXXXX", "XXX.XXX", "....XXX", "....XXX", "..XXXX.", "..XXXX.", "....XXX", "....XXX", "....XXX", "....XXX", "XXX.XXX", "XXXXXXX", ".XXXXX."),
	'4': mustGlyph(false, "....XXX", "...XXXX", "..XXXXX", ".XXXXXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXXXXXX", "XXXXXXX", "....XXX", "....XXX", "....XXX", "....XXX", "....XXX"),
	'5': mustGlyph(false, "XXXXXXX", "XXXXXXX", "XXX....", "XXX....", "XXX....", "XXXXXX.", "XXXXXXX", "....XXX", "....XXX", "....XXX", "....XXX", "XXX.XXX", "XXXXXXX", ".XXXXX."),
	'6': mustGlyph(false, ".XXXXX.", "XXXXXX.", "XXX....", "XXX....", "XXX....", "XXXXXX.", "XXXXXXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXXXXXX", ".XXXXX."),
	'7': mustGlyph(false, "XXXXXXX", "XXXXXXX", "....XXX", "....XXX", "...XXXX", "...XXX.", "..XXXX.", "..XXX..", "..XXX..", "..XXX..", "..XXX..", "..XXX..", "..XXX..", "..XXX.."),
	'8': mustGlyph(false, ".XXXXX.", "XXXXXXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", ".XXXXX.", "XXXXXXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXXXXXX", ".XXXXX."),
	'9': mustGlyph(false, ".XXXXX.", "XXXXXXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXXXXXX", ".XXXXXX", "....XXX", "....XXX", "XXX.XXX", "XXXXXXX", ".XXXXX."),
	'ч': mustGlyph(false, "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXX.XXX", "XXXXXXX", ".XXXXXX", "....XXX", "....XXX", "....XXX"),
}

// Узкий набор 7 строк — только для трёх знаков на 16 px («10ч»…«99ч», 10 часов и больше; Ruling T8-6): цифры 3×7, «ч» 3×5.
var glyphsN7 = map[rune]glyph{
	'0': mustGlyph(false, "XXX", "X.X", "X.X", "X.X", "X.X", "X.X", "XXX"),
	'1': mustGlyph(false, ".X.", "XX.", ".X.", ".X.", ".X.", ".X.", "XXX"),
	'2': mustGlyph(false, "XXX", "..X", "..X", "XXX", "X..", "X..", "XXX"),
	'3': mustGlyph(false, "XXX", "..X", "..X", "XXX", "..X", "..X", "XXX"),
	'4': mustGlyph(false, "..X", ".XX", "X.X", "XXX", "..X", "..X", "..X"),
	'5': mustGlyph(false, "XXX", "X..", "X..", "XXX", "..X", "..X", "XXX"),
	'6': mustGlyph(false, "XXX", "X..", "X..", "XXX", "X.X", "X.X", "XXX"),
	'7': mustGlyph(false, "XXX", "..X", "..X", ".X.", ".X.", ".X.", ".X."),
	'8': mustGlyph(false, "XXX", "X.X", "X.X", "XXX", "X.X", "X.X", "XXX"),
	'9': mustGlyph(false, "XXX", "X.X", "X.X", "XXX", "..X", "..X", "XXX"),
	'ч': mustGlyph(false, "X.X", "X.X", "XXX", "..X", "..X"),
}

// chThin — «ч» 3×6 набора 9 строк для трёх знаков на 20 px: рядом с ней нужен столбец для
// её тёмной обводки (Ruling T8-9).
var chThin = mustGlyph(false, "X.X", "X.X", "XXX", ".XX", "..X", "..X")

// chNarrow — узкая «ч» 4×6 набора 9 строк для трёх знаков на 20 и 24 px («99ч» в 16 px шириной).
var chNarrow = mustGlyph(false, "X.XX", "X.XX", "XXXX", ".XXX", "..XX", "..XX")

// with — копия набора с заменой одного знака.
func with(gs map[rune]glyph, r rune, g glyph) map[rune]glyph {
	out := make(map[rune]glyph, len(gs))
	for k, v := range gs {
		out[k] = v
	}
	out[r] = g
	return out
}

var (
	faceB9   = face{glyphs: glyphsB9, lineH: 9, gap: 1, scale: 1}
	faceB9N  = face{glyphs: with(glyphsB9, 'ч', chNarrow), lineH: 9, gap: 1, scale: 1}
	faceB9T  = face{glyphs: with(glyphsB9, 'ч', chThin), lineH: 9, gap: 1, scale: 1}
	faceB9x2 = face{glyphs: glyphsB9, lineH: 9, gap: 1, scale: 2}
	faceB12  = face{glyphs: glyphsB12, lineH: 12, gap: 1, scale: 1}
	faceB14  = face{glyphs: with(glyphsB14, '∞', glyphsB12['∞']), lineH: 14, gap: 1, scale: 1}
	faceN7   = face{glyphs: glyphsN7, lineH: 7, gap: 1, scale: 1}
)

// snapSize приводит любой запрошенный размер к ближайшему из 16, 20, 24, 32; при равном
// расстоянии берётся больший (18 даёт 20, 28 даёт 32). Нуль и отрицательное дают 16.
func snapSize(px int) int {
	switch {
	case px < (size100+size125)/2:
		return size100
	case px < (size125+size150)/2:
		return size125
	case px < (size150+size200)/2:
		return size150
	default:
		return size200
	}
}

// facesFor — наборы для размера по порядку: берётся первый, в который надпись влезает
// целиком; следующие — для трёх знаков («10ч»…«99ч»).
func facesFor(px int) []face {
	switch snapSize(px) {
	case size100:
		return []face{faceB9, faceN7}
	case size125:
		return []face{faceB12, faceB9T, faceN7}
	case size150:
		return []face{faceB14, faceB9N, faceN7}
	default:
		return []face{faceB9x2, faceB12, faceB9N}
	}
}

// IconTone — цвет и рисунок значка у часов (ТЗ 8.2.1 п. 1, D-130). Отдельно от Status: Status
// красит табло и полосу мини-панели, их вид прежний (П7). Нулевое значение — «нет данных».
type IconTone int

const (
	// ToneNoData — нет данных от службы: серый с тремя точками.
	ToneNoData IconTone = iota
	// ToneGreen — больше 1 ч или без лимита («∞»).
	ToneGreen
	// ToneBlue — больше 15 мин до 1 ч.
	ToneBlue
	// ToneRed — 15 мин и меньше, «0», блокировка.
	ToneRed
	// TonePause — пауза, безопасный режим, администратор: жёлтый с тёмным знаком паузы.
	TonePause
	// ToneForbidden — идут запретные часы: фиолетовый с луной.
	ToneForbidden
	// ToneNotChild — учётка не ребёнка: синий со щитом.
	ToneNotChild
)

// String — короткое имя тона для журнала и сообщений тестов.
func (t IconTone) String() string {
	switch t {
	case ToneNoData:
		return "no-data"
	case ToneGreen:
		return "green"
	case ToneBlue:
		return "blue"
	case ToneRed:
		return "red"
	case TonePause:
		return "pause"
	case ToneForbidden:
		return "forbidden"
	case ToneNotChild:
		return "not-child"
	default:
		return "unknown"
	}
}

// tonePaint — основа и блик кнопки (градиент сверху вниз «блик → основа»).
type tonePaint struct{ base, hi color.RGBA }

// Палитра значка (ТЗ 8.2.1 п. 1, макет plans/design-0.8.7/tray.py). Зелёная основа #12874F, а не
// #138A4F ТЗ: белое на #138A4F — 4,40:1, меньше 4,5 по NFR-14 (Ruling T8-1); на глаз не отличить.
// «Не ребёнок» — #4066E0, а не #13287A макета: тёмно-синий сливался с тёмной панелью задач
// (#1F1F1F, 1,27:1); #4066E0 — 3,29:1 к панели и 5,01:1 к белому щиту (Ruling T8-7).
var tonePalette = map[IconTone]tonePaint{
	ToneGreen:     {base: hexRGB(0x12874F), hi: hexRGB(0x2FB46E)},
	ToneBlue:      {base: hexRGB(0x2552D9), hi: hexRGB(0x5B86FF)},
	ToneRed:       {base: hexRGB(0xC81E1E), hi: hexRGB(0xF05A5A)},
	TonePause:     {base: hexRGB(0xFFB800), hi: hexRGB(0xFFE066)},
	ToneForbidden: {base: hexRGB(0x5B4BDB), hi: hexRGB(0x8A7DFF)},
	ToneNotChild:  {base: hexRGB(0x4066E0), hi: hexRGB(0x7D9BFF)},
	ToneNoData:    {base: hexRGB(0x59616A), hi: hexRGB(0x7D868F)},
}

// colorInk — тёмная обводка кнопки и цифр, знак паузы (#0B1D5C, «Игровое лобби»).
var colorInk = hexRGB(0x0B1D5C)

// colorHour — жёлтая «ч» у часов (Ruling T8-8): белая строчная «ч» читалась как «4».
var colorHour = hexRGB(0xFFE066)

func hexRGB(v uint32) color.RGBA {
	return color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xFF}
}

func paintFor(t IconTone) (tonePaint, IconTone) {
	if p, ok := tonePalette[t]; ok {
		return p, t
	}
	return tonePalette[ToneNoData], ToneNoData
}

// iconGeom — разметка кнопки одного размера, px.
type iconGeom struct {
	px       int
	s        float64 // масштаб от макета 32×32
	border   int     // обводка кнопки: 1 px на 16 и 20, 2 px на 24 и 32
	radius   float64 // радиус внешнего края: rx 8 и половина обводки 2 в макете = 9/32 стороны
	hiTop    int     // первый ряд блика-полоски
	hiRows   int     // рядов блика
	labelTop int     // верх строки цифр
	gradEnd  float64 // где градиент «блик → основа» доходит до основы
	outline  bool    // тёмная обводка цифр 1 px (на 24 и 32)
	pad      int     // от обводки кнопки до белого: 1 px основы, плюс 1 px обводки цифр
	faces    []face
}

func geomFor(px int) iconGeom {
	px = snapSize(px)
	g := iconGeom{px: px, s: float64(px) / 32, border: 1, pad: 1, faces: facesFor(px)}
	if px >= size150 {
		g.border, g.outline, g.pad = 2, true, 2
	}
	g.radius = 9 * g.s
	// На 16 и 20 px цифры без обводки: радиус макета (4,5 и 5,6) срезал бы углы надписи во всю
	// ширину («99ч») до прозрачного края, поэтому 3,5 и 4 (Ruling T8-3).
	switch px {
	case size100:
		g.radius = 3.5
	case size125:
		g.radius = 4
	}
	// Блик — полоса y 4,5…6,5 макета, привязанная к целым рядам, чтобы не мылилась.
	g.hiTop = int(math.Floor(4.5 * g.s))
	g.hiRows = max(1, int(math.Round(2*g.s)))
	if g.outline {
		g.gradEnd = 19 * g.s                // как в макете: основа с 60 % высоты
		g.labelTop = g.hiTop + g.hiRows + 1 // обводка цифр не наезжает на блик
		return g
	}
	// Без обводки цифры стоят прямо на основе (NFR-14): градиент и блик — над ними, и между бликом
	// и цифрами ряд основы. На 16 px блик — первый ряд внутри обводки, иначе цифрам не хватит места.
	if px == size100 {
		g.hiTop = g.border
	}
	g.gradEnd = float64(g.hiTop + g.hiRows)
	g.labelTop = g.hiTop + g.hiRows + 1
	return g
}

// canvas — картинка в долях 0…1 с умножением на прозрачность, чтобы слои складывались «поверх».
type canvas struct {
	n   int
	pix [][4]float64
}

func newCanvas(n int) *canvas { return &canvas{n: n, pix: make([][4]float64, n*n)} }

// paint кладёт цвет col с покрытием cov (0…1) поверх пикселя кнопки, не меняя прозрачности:
// рисунок поверх кнопки не выходит за её край и не закрашивает прозрачные углы.
func (c *canvas) paint(x, y int, col color.RGBA, cov float64) {
	if x < 0 || y < 0 || x >= c.n || y >= c.n || cov <= 0 {
		return
	}
	cov = math.Min(cov, 1)
	p := &c.pix[y*c.n+x]
	k := 1 - cov
	p[0] = float64(col.R)/255*cov*p[3] + p[0]*k
	p[1] = float64(col.G)/255*cov*p[3] + p[1]*k
	p[2] = float64(col.B)/255*cov*p[3] + p[2]*k
}

// set задаёт пиксель смесью: цвет a с долей wa и цвет b с долей wb (доли — покрытие пикселя).
func (c *canvas) set(x, y int, a color.RGBA, wa float64, b color.RGBA, wb float64) {
	p := &c.pix[y*c.n+x]
	p[0] = float64(a.R)/255*wa + float64(b.R)/255*wb
	p[1] = float64(a.G)/255*wa + float64(b.G)/255*wb
	p[2] = float64(a.B)/255*wa + float64(b.B)/255*wb
	p[3] = wa + wb
}

func (c *canvas) image() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, c.n, c.n))
	to8 := func(v float64) uint8 { return uint8(math.Round(math.Max(0, math.Min(1, v)) * 255)) }
	for i, p := range c.pix {
		img.Pix[4*i], img.Pix[4*i+1], img.Pix[4*i+2], img.Pix[4*i+3] = to8(p[0]), to8(p[1]), to8(p[2]), to8(p[3])
	}
	return img
}

// samples — подвыборка пикселя для сглаживания краёв (4×4).
const samples = 4

// pixCover — доля пикселя (x, y), для которой inside истинно (координаты в пикселях).
func pixCover(x, y int, inside func(fx, fy float64) bool) float64 {
	n := 0
	for j := 0; j < samples; j++ {
		for i := 0; i < samples; i++ {
			if inside(float64(x)+(float64(i)+0.5)/samples, float64(y)+(float64(j)+0.5)/samples) {
				n++
			}
		}
	}
	return float64(n) / samples / samples
}

// inRoundRect — точка внутри квадрата [lo, hi]² со скруглёнными углами радиуса r.
func inRoundRect(fx, fy, lo, hi, r float64) bool {
	if fx < lo || fy < lo || fx > hi || fy > hi {
		return false
	}
	cx := math.Min(math.Max(fx, lo+r), hi-r)
	cy := math.Min(math.Max(fy, lo+r), hi-r)
	dx, dy := fx-cx, fy-cy
	return dx*dx+dy*dy <= r*r
}

// RenderIcon рисует значок у часов (ТЗ 8.2.1 п. 1, D-130, вариант А): объёмная скруглённая кнопка
// с тёмной обводкой, бликом сверху и градиентом «блик → основа»; на зелёном, синем и красном —
// белые цифры остатка (на 24 и 32 px с тёмной обводкой 1 px), у паузы, запретных часов, учётки не
// ребёнка и «нет данных» — свой знак вместо цифр. Размеры 16, 20, 24 и 32; другой размер
// заменяется ближайшим, картинка возвращается уже этого размера. Знаки, которых нет в шрифте
// (цифры, «ч», «∞»), пропускаются; надпись, не помещающаяся внутри обводки, укорачивается справа.
// Неизвестный тон рисуется как «нет данных».
func RenderIcon(label string, tone IconTone, px int) *image.RGBA {
	g := geomFor(px)
	paint, tone := paintFor(tone)
	c := newCanvas(g.px)
	drawButton(c, g, paint)
	switch tone {
	case ToneGreen, ToneBlue, ToneRed:
		drawLabel(c, g, label)
	case TonePause:
		drawPause(c, g)
	case ToneForbidden:
		drawMoon(c, g)
	case ToneNotChild:
		drawShield(c, g, paint.base)
	default:
		drawDots(c, g)
	}
	return c.image()
}

// drawButton — кнопка: обводка, градиент «блик → основа» по рядам, полоса блика.
func drawButton(c *canvas, g iconGeom, p tonePaint) {
	n := float64(g.px)
	b := float64(g.border)
	for y := 0; y < g.px; y++ {
		t := (float64(y) + 0.5 - b) / (g.gradEnd - b)
		fill := mixRGB(p.hi, p.base, math.Max(0, math.Min(1, t)))
		for x := 0; x < g.px; x++ {
			outer := pixCover(x, y, func(fx, fy float64) bool { return inRoundRect(fx, fy, 0, n, g.radius) })
			inner := pixCover(x, y, func(fx, fy float64) bool { return inRoundRect(fx, fy, b, n-b, g.radius-b) })
			col := fill
			if y >= g.hiTop && y < g.hiTop+g.hiRows {
				x0, x1 := 4*g.s, 28*g.s // полоса x 4…28 макета (5…27 и круглые концы)
				hx := math.Max(0, math.Min(float64(x+1), x1)-math.Max(float64(x), x0))
				col = mixRGB(fill, colorText, 0.45*hx)
			}
			c.set(x, y, colorInk, outer-inner, col, inner)
		}
	}
}

func mixRGB(a, b color.RGBA, t float64) color.RGBA {
	f := func(u, v uint8) uint8 { return uint8(math.Round(float64(u) + (float64(v)-float64(u))*t)) }
	return color.RGBA{R: f(a.R, b.R), G: f(a.G, b.G), B: f(a.B, b.B), A: 0xFF}
}

// labelWidth — ширина надписи из знаков gs в пикселях.
func (f face) labelWidth(gs []glyph) int {
	w := 0
	for i, g := range gs {
		if i > 0 {
			w += f.gap * f.scale
		}
		w += g.w * f.scale
	}
	return w
}

// glyphsOf — знаки надписи, которые есть в наборе, и их буквы; остальные пропускаются.
func (f face) glyphsOf(label string) ([]glyph, []rune) {
	var gs []glyph
	var rs []rune
	for _, r := range label {
		if gl, ok := f.glyphs[r]; ok {
			gs, rs = append(gs, gl), append(rs, r)
		}
	}
	return gs, rs
}

// roomFor — ширина места надписи: без обводки цифр (16 и 20 px) рядом с «ч» нужен столбец для
// её собственной тёмной обводки (Ruling T8-9).
func roomFor(room int, rs []rune, outline bool) int {
	if !outline && len(rs) > 0 && rs[len(rs)-1] == 'ч' {
		return room - 1
	}
	return room
}

// pickFace — первый набор, в который надпись влезает целиком; если ни один, — первый набор
// с надписью, укороченной справа.
func pickFace(faces []face, label string, room int, outline bool) (face, []glyph, []rune) {
	for _, f := range faces {
		if gs, rs := f.glyphsOf(label); len(gs) > 0 && f.labelWidth(gs) <= roomFor(room, rs, outline) {
			return f, gs, rs
		}
	}
	f := faces[0]
	gs, rs := f.glyphsOf(label)
	for len(gs) > 1 && f.labelWidth(gs) > roomFor(room, rs, outline) {
		gs, rs = gs[:len(gs)-1], rs[:len(rs)-1]
	}
	if len(gs) == 0 || f.labelWidth(gs) > roomFor(room, rs, outline) {
		return f, nil, nil
	}
	return f, gs, rs
}

// Пиксели надписи в маске.
const (
	markNone uint8 = iota
	markDigit
	markHour
)

// drawLabel рисует надпись по центру места под бликом: цифры белые, «ч» жёлтая (Ruling T8-8).
// От обводки кнопки — не ближе 1 px основы. На 24 и 32 px у всей надписи тёмная обводка 1 px,
// на 16 и 20 — только у «ч» (жёлтое на зелёном 3,5:1, Ruling T8-9).
func drawLabel(c *canvas, g iconGeom, label string) {
	lo, hi := g.border+g.pad, g.px-1-g.border-g.pad // крайние столбцы и нижний ряд белого
	room := hi - lo + 1
	f, gs, rs := pickFace(g.faces, label, room, g.outline)
	if len(gs) == 0 {
		return
	}
	mask := make([]uint8, g.px*g.px)
	lineTop := g.labelTop + (hi-g.labelTop+1-f.lineH*f.scale)/2
	x := lo + (roomFor(room, rs, g.outline)-f.labelWidth(gs))/2
	for i, gl := range gs {
		free := (f.lineH - len(gl.rows)) * f.scale // свободное место в строке набора
		y := lineTop + free
		if gl.mid {
			y = lineTop + free/2
		}
		mark := markDigit
		if rs[i] == 'ч' {
			mark = markHour
		}
		markGlyph(mask, g.px, gl, x, y, f.scale, mark)
		x += (gl.w + f.gap) * f.scale
	}
	for y := 0; y < g.px; y++ {
		for x := 0; x < g.px; x++ {
			if mask[y*g.px+x] != markNone {
				continue
			}
			if (g.outline && nearMask(mask, g.px, x, y, markDigit)) || nearMask(mask, g.px, x, y, markHour) {
				c.paint(x, y, colorInk, 1)
			}
		}
	}
	for i, m := range mask {
		switch m {
		case markDigit:
			c.paint(i%g.px, i/g.px, colorText, 1)
		case markHour:
			c.paint(i%g.px, i/g.px, colorHour, 1)
		}
	}
}

// markGlyph отмечает в маске пиксели знака с левым верхним углом (x0, y0), бит — блок scale×scale.
func markGlyph(mask []uint8, n int, gl glyph, x0, y0, scale int, mark uint8) {
	for row, bits := range gl.rows {
		for col := 0; col < gl.w; col++ {
			if bits>>uint(gl.w-1-col)&1 == 0 {
				continue
			}
			for dy := 0; dy < scale; dy++ {
				for dx := 0; dx < scale; dx++ {
					x, y := x0+col*scale+dx, y0+row*scale+dy
					if x >= 0 && y >= 0 && x < n && y < n {
						mask[y*n+x] = mark
					}
				}
			}
		}
	}
}

// nearMask — есть ли пиксель с отметкой mark среди восьми соседей (x, y).
func nearMask(mask []uint8, n, x, y int, mark uint8) bool {
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			xx, yy := x+dx, y+dy
			if xx >= 0 && yy >= 0 && xx < n && yy < n && mask[yy*n+xx] == mark {
				return true
			}
		}
	}
	return false
}

// fillRect закрашивает целые пиксели [x0, x1)×[y0, y1).
func fillRect(c *canvas, x0, y0, x1, y1 int, col color.RGBA) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c.paint(x, y, col, 1)
		}
	}
}

// drawPause — тёмный знак паузы: две полосы по целым пикселям (макет: 4×14 с просветом 2 на 32).
func drawPause(c *canvas, g iconGeom) {
	barW := max(2, int(math.Round(4*g.s)))
	const gap = 2
	h := int(math.Round(14 * g.s))
	if (g.px-h)%2 != 0 {
		h++
	}
	x0 := (g.px - (2*barW + gap)) / 2
	y0 := (g.px - h) / 2
	fillRect(c, x0, y0, x0+barW, y0+h, colorInk)
	fillRect(c, x0+barW+gap, y0, x0+2*barW+gap, y0+h, colorInk)
}

// drawDots — три белые точки «нет данных»: на 16 и 20 px квадратики 2×2, крупнее — круги.
func drawDots(c *canvas, g iconGeom) {
	d, pitch := 2, 3
	switch g.px {
	case size125:
		pitch = 4
	case size150, size200:
		d, pitch = 4, 5
	}
	x0 := (g.px - (2*pitch + d)) / 2
	y0 := (g.px - d) / 2
	for i := 0; i < 3; i++ {
		x := x0 + i*pitch
		if d <= 2 {
			fillRect(c, x, y0, x+d, y0+d, colorText)
			continue
		}
		cx, cy, r := float64(x)+float64(d)/2, float64(y0)+float64(d)/2, float64(d)/2
		for yy := y0 - 1; yy <= y0+d; yy++ {
			for xx := x - 1; xx <= x+d; xx++ {
				c.paint(xx, yy, colorText, pixCover(xx, yy, func(fx, fy float64) bool {
					return (fx-cx)*(fx-cx)+(fy-cy)*(fy-cy) <= r*r
				}))
			}
		}
	}
}

// drawShape закрашивает сглаженно фигуру, заданную в координатах макета 32×32.
func drawShape(c *canvas, g iconGeom, col color.RGBA, inside func(vx, vy float64) bool) {
	for y := 0; y < g.px; y++ {
		for x := 0; x < g.px; x++ {
			c.paint(x, y, col, pixCover(x, y, func(fx, fy float64) bool { return inside(fx/g.s, fy/g.s) }))
		}
	}
}

// drawMoon — белый месяц запретных часов (макет: дуга r 7,5 и выемка r 6 по хорде 13,4;9,5 — 22,5;18,6).
func drawMoon(c *canvas, g iconGeom) {
	const (
		bx, by, br = 15.23, 16.77, 7.5   // тело месяца
		cx, cy, cr = 17.95, 14.05, 6.435 // выемка: дуга r 6 растянута SVG до половины хорды
	)
	drawShape(c, g, colorText, func(vx, vy float64) bool {
		in := (vx-bx)*(vx-bx)+(vy-by)*(vy-by) <= br*br
		bite := (vx-cx)*(vx-cx)+(vy-cy)*(vy-cy) <= cr*cr
		return in && !bite
	})
}

// shieldPoly — контур щита макета (M16 7.5 9.5 10 v5 c… 16 24 c… 22.5 15 v-5 z), кривые ломаной.
var shieldPoly = func() [][2]float64 {
	pts := [][2]float64{{16, 7.5}, {9.5, 10}, {9.5, 15}}
	pts = append(pts, bezier([2]float64{9.5, 15}, [2]float64{9.5, 19.2}, [2]float64{12.3, 22.8}, [2]float64{16, 24})...)
	pts = append(pts, bezier([2]float64{16, 24}, [2]float64{19.7, 22.8}, [2]float64{22.5, 19.2}, [2]float64{22.5, 15})...)
	return append(pts, [2]float64{22.5, 10})
}()

// bezier — точки кубической кривой без начальной (16 отрезков).
func bezier(p0, p1, p2, p3 [2]float64) [][2]float64 {
	var out [][2]float64
	for i := 1; i <= 16; i++ {
		t := float64(i) / 16
		u := 1 - t
		a, b, c, d := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
		out = append(out, [2]float64{a*p0[0] + b*p1[0] + c*p2[0] + d*p3[0], a*p0[1] + b*p1[1] + c*p2[1] + d*p3[1]})
	}
	return out
}

// inPoly — точка внутри многоугольника (чётность пересечений луча).
func inPoly(poly [][2]float64, x, y float64) bool {
	in := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		a, b := poly[i], poly[j]
		if (a[1] > y) != (b[1] > y) && x < (b[0]-a[0])*(y-a[1])/(b[1]-a[1])+a[0] {
			in = !in
		}
	}
	return in
}

// segDist2 — квадрат расстояния от точки до отрезка.
func segDist2(x, y float64, a, b [2]float64) float64 {
	dx, dy := b[0]-a[0], b[1]-a[1]
	t := ((x-a[0])*dx + (y-a[1])*dy) / (dx*dx + dy*dy)
	t = math.Max(0, math.Min(1, t))
	px, py := a[0]+t*dx-x, a[1]+t*dy-y
	return px*px + py*py
}

// drawShield — белый щит учётки не ребёнка с галочкой цвета основы (макет: штрих 2,2).
func drawShield(c *canvas, g iconGeom, base color.RGBA) {
	drawShape(c, g, colorText, func(vx, vy float64) bool { return inPoly(shieldPoly, vx, vy) })
	tick := [][2]float64{{13, 16}, {15.2, 18.2}, {19.2, 13.8}}
	const half = 1.1
	drawShape(c, g, base, func(vx, vy float64) bool {
		return segDist2(vx, vy, tick[0], tick[1]) <= half*half || segDist2(vx, vy, tick[1], tick[2]) <= half*half
	})
}

// icoMaxSide — наибольшая сторона картинки в каталоге ICO; в байте размера 256 пишется нулём.
const icoMaxSide = 256

// EncodeICO упаковывает картинки в файл ICO с PNG внутри (Windows Vista и новее): заголовок
// (reserved 0, type 1, число записей), каталог по 16 байт на картинку (ширина и высота,
// 0 означает 256; 32 бита на пиксель; размер и смещение данных), затем PNG подряд.
// Ошибка, если картинок нет, картинка пустая (nil) или любая сторона вне 1…256.
func EncodeICO(imgs ...image.Image) ([]byte, error) {
	if len(imgs) == 0 {
		return nil, errors.New("systray: для ICO нужна хотя бы одна картинка")
	}
	if len(imgs) > math.MaxUint16 {
		return nil, fmt.Errorf("systray: в ICO не больше %d картинок, передано %d", math.MaxUint16, len(imgs))
	}
	pngs := make([][]byte, len(imgs))
	for i, img := range imgs {
		if img == nil {
			return nil, fmt.Errorf("systray: картинка %d для ICO пустая", i)
		}
		b := img.Bounds()
		if b.Dx() < 1 || b.Dy() < 1 || b.Dx() > icoMaxSide || b.Dy() > icoMaxSide {
			return nil, fmt.Errorf("systray: картинка %d для ICO размером %d×%d, допустимо от 1×1 до %d×%d",
				i, b.Dx(), b.Dy(), icoMaxSide, icoMaxSide)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return nil, fmt.Errorf("systray: картинка %d для ICO не упаковалась в PNG: %w", i, err)
		}
		pngs[i] = buf.Bytes()
	}

	le := binary.LittleEndian
	head := make([]byte, 6+16*len(imgs))
	le.PutUint16(head[2:], 1) // type: значок
	le.PutUint16(head[4:], uint16(len(imgs)))
	offset := len(head)
	for i, img := range imgs {
		e := head[6+16*i : 6+16*(i+1)]
		e[0] = sideByte(img.Bounds().Dx())
		e[1] = sideByte(img.Bounds().Dy())
		le.PutUint16(e[4:], 1)  // planes
		le.PutUint16(e[6:], 32) // bpp
		le.PutUint32(e[8:], uint32(len(pngs[i])))
		le.PutUint32(e[12:], uint32(offset))
		offset += len(pngs[i])
	}
	out := bytes.NewBuffer(make([]byte, 0, offset))
	out.Write(head)
	for _, p := range pngs {
		out.Write(p)
	}
	return out.Bytes(), nil
}

// sideByte — байт стороны в каталоге ICO: 256 пишется нулём.
func sideByte(side int) byte {
	if side >= icoMaxSide {
		return 0
	}
	return byte(side)
}
