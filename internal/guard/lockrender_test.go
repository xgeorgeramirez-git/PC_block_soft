package guard

import (
	"bytes"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"testing"
	"time"
)

// Рисунок экрана блокировки и перерыва в стиле лобби (FB-53, T2): глифы и монета kit.py, фон, панели, кнопки,
// тексты. Ожидания — литералы цветов из «Размеров» плана 0.8.8 и инварианты; свойство «полоса = целиком»
// (Review Focus 7) — на случайных прямоугольниках.

// Ловит: глиф не нарисован (нет случая в lobbyGlyphSDF — +∞) или нарисован залитым полем (угол поля внутри),
// или потеряны вырезы и промежутки (между столбиками графика, дверь домика, под хвостиком сообщения).
func TestLockGlyphs(t *testing.T) {
	cases := []struct {
		name    string
		in, out [][2]float64
	}{
		{GlyphChart, [][2]float64{{12, 12}, {6, 18}, {18, 18}}, [][2]float64{{0.5, 0.5}, {9, 15}, {6, 7}, {18, 10}, {23.5, 23.5}}},
		{GlyphHome, [][2]float64{{12, 6}, {7, 18}, {17, 18}, {3.5, 11}}, [][2]float64{{0.5, 0.5}, {12, 19}, {3, 20}, {23.5, 23.5}}},
		{GlyphMsg, [][2]float64{{12, 11}, {5, 20.5}, {3, 5}}, [][2]float64{{0.5, 0.5}, {12, 20.5}, {23.5, 23.5}, {21.8, 4.2}}},
		{GlyphShield, [][2]float64{{12, 12}, {12, 20}, {5, 6}, {19, 10}}, [][2]float64{{0.5, 0.5}, {3, 3}, {21, 21}, {4.5, 18}}},
		{GlyphMoon, [][2]float64{{6, 12}}, [][2]float64{{0.5, 0.5}, {16, 8}}},
	}
	for _, c := range cases {
		for _, p := range c.in {
			if d := lobbyGlyphSDF(c.name, p[0], p[1]); !(d < 0) {
				t.Errorf("%s: точка %v должна быть внутри глифа, расстояние %.2f", c.name, p, d)
			}
		}
		for _, p := range c.out {
			if d := lobbyGlyphSDF(c.name, p[0], p[1]); !(d > 0) {
				t.Errorf("%s: точка %v должна быть вне глифа, расстояние %.2f", c.name, p, d)
			}
		}
	}
	if d := lobbyGlyphSDF("нет такого", 12, 12); !math.IsInf(d, 1) {
		t.Errorf("неизвестный глиф: %v, ждали +∞", d)
	}
}

// pixRGB — цвет пикселя (x, y) буфера BGRA ширины w как 0xRRGGBB.
func pixRGB(buf []byte, w, x, y int32) uint32 {
	i := (y*w + x) * 4
	return uint32(buf[i+2])<<16 | uint32(buf[i+1])<<8 | uint32(buf[i])
}

// near — цвета a и b отличаются не больше чем на tol по каждой составляющей.
func near(a, b uint32, tol int) bool {
	for s := uint(0); s <= 16; s += 8 {
		d := int(a>>s&0xFF) - int(b>>s&0xFF)
		if d < -tol || d > tol {
			return false
		}
	}
	return true
}

// Ловит: монета без обводки INK, без золотого лица #FFC53A или без кольца #E79A00 (COIN kit.py), или монета
// вылезла за свой квадрат (угол закрашен).
func TestLobbyCoin(t *testing.T) {
	const side = 80 // в 2 раза крупнее поля 40×40 COIN: точки поля × 2
	buf := make([]byte, side*side*4)
	lobbyCoin(buf, side, side, Rect{0, 0, side, side})
	checks := []struct {
		x, y int32
		rgb  uint32
		name string
	}{
		{28, 38, 0xFFC53A, "лицо монеты"},
		{61, 38, 0xE79A00, "кольцо"},
		{40, 6, PlaqueInkRGB, "обводка сверху"},
		{40, 76, PlaqueInkRGB, "обводка нижнего круга"},
		{40, 30, 0xA85E00, "стрелка"},
	}
	for _, c := range checks {
		if got := pixRGB(buf, side, c.x, c.y); !near(got, c.rgb, 3) {
			t.Errorf("%s (%d, %d): #%06X, ждали #%06X", c.name, c.x, c.y, got, c.rgb)
		}
	}
	for _, p := range [][2]int32{{0, 0}, {side - 1, 0}, {0, side - 1}, {side - 1, side - 1}} {
		if a := buf[(p[1]*side+p[0])*4+3]; a != 0 {
			t.Errorf("угол %v закрашен (альфа %d)", p, a)
		}
	}
}

// renderFull — полный рисунок экрана w×h (без текста и кнопок).
func renderFull(w, h int32, l LockLayout, c LockContent, still []byte) []byte {
	buf := make([]byte, w*h*4)
	RenderLockInto(buf, w, h, 0, 0, l, c, still)
	return buf
}

// pixelAt — цвет экрана l, c в точке (x, y) окна: рисунок в прямоугольник 1×1.
func pixelAt(l LockLayout, c LockContent, x, y int32) uint32 {
	buf := make([]byte, 4)
	RenderLockInto(buf, 1, 1, x, y, l, c, nil)
	return pixRGB(buf, 1, 0, 0)
}

// Ловит: радиальный фон не по макету kit.py BG («ellipse 90% 70% at 50% 25%», стопы 0/45/100 %): центр не
// там, радиусы перепутаны, стопы сдвинуты; вне основного монитора — не сплошной #15318C.
func TestLockBackground(t *testing.T) {
	l := LockLayout{Area: Rect{100, 50, 1100, 850}} // 1000×800: центр (600, 250), радиусы 900 и 560
	c := LockContent{}
	checks := []struct {
		x, y int32
		rgb  uint32
		name string
	}{
		{600, 250, 0x4A86FF, "центр эллипса"},
		{600, 502, 0x2A5CE0, "45 % радиуса вниз"},
		{1004, 250, 0x2A5CE0, "45 % радиуса вправо"},
		{600, 810, 0x15318C, "край эллипса внизу"},
		{1099, 849, 0x15318C, "угол области"},
		{50, 10, 0x15318C, "вне области слева сверху"},
		{1150, 400, 0x15318C, "вне области справа"},
	}
	for _, ch := range checks {
		if got := pixelAt(l, c, ch.x, ch.y); !near(got, ch.rgb, 2) {
			t.Errorf("%s (%d, %d): #%06X, ждали #%06X", ch.name, ch.x, ch.y, got, ch.rgb)
		}
	}
	// Буфер непрозрачный, а не той длины — без паники и без записи.
	buf := renderFull(40, 40, l, c, nil)
	for i := 3; i < len(buf); i += 4 {
		if buf[i] != 255 {
			t.Fatalf("альфа %d в байте %d: фон должен быть непрозрачным", buf[i], i)
		}
	}
	short := make([]byte, 10)
	RenderLockInto(short, 40, 40, 0, 0, l, c, nil)
	for _, b := range short {
		if b != 0 {
			t.Fatal("буфер не той длины изменён")
		}
	}
}

// lockScreenCase — вид экрана при dpi на области w×h.
type lockScreenCase struct {
	name string
	dpi  int
	w, h int32
	c    LockContent
	l    LockLayout
}

func lockScreenCases(t *testing.T) []lockScreenCase {
	t.Helper()
	cases := lockLayoutCases(t)
	names := make([]string, 0, len(cases))
	for n := range cases {
		names = append(names, n)
	}
	sort.Strings(names)
	out := []lockScreenCase{}
	for _, cfg := range []struct {
		dpi  int
		w, h int32
	}{{96, 1366, 768}, {144, 1280, 720}} {
		for _, n := range names {
			c := cases[n]
			l := FitLock(cfg.dpi, Rect{0, 0, cfg.w, cfg.h}, c, widePlaqueMeasure(cfg.dpi, 125))
			out = append(out, lockScreenCase{n, cfg.dpi, cfg.w, cfg.h, c, l})
		}
	}
	return out
}

// testStill — неподвижный кадр талисмана стороной px: узор с полупрозрачностью (BGRA с предумноженной
// прозрачностью), чтобы наложение «поверх» было видно в свойстве.
func testStill(px int32) []byte {
	buf := make([]byte, px*px*4)
	for y := int32(0); y < px; y++ {
		for x := int32(0); x < px; x++ {
			i := (y*px + x) * 4
			a := byte((x*7 + y*3) % 256)
			buf[i], buf[i+1], buf[i+2], buf[i+3] = a/3, a/2, a, a
		}
	}
	return buf
}

// Ловит (Review Focus 7): рисунок в полосу или в окно кнопки не совпадает с тем же местом полного рисунка
// — швы на стыках полос WM_PAINT (сглаживание, градиент, глиф, талисман считаются от начала буфера, а не
// от координат окна).
func TestLockRenderStripsMatchFull(t *testing.T) {
	screens := lockScreenCases(t)
	rng := rand.New(rand.NewSource(88))
	full := map[int][]byte{}
	get := func(k int) []byte {
		if b, ok := full[k]; ok {
			return b
		}
		s := screens[k]
		b := renderFull(s.w, s.h, s.l, s.c, testStill(s.l.StickerPx))
		full[k] = b
		return b
	}
	compare := func(k int, r Rect, what string) {
		s := screens[k]
		f := get(k)
		w, h := r.Right-r.Left, r.Bottom-r.Top
		part := make([]byte, w*h*4)
		RenderLockInto(part, w, h, r.Left, r.Top, s.l, s.c, testStill(s.l.StickerPx))
		for y := int32(0); y < h; y++ {
			got := part[y*w*4 : (y+1)*w*4]
			want := f[((r.Top+y)*s.w+r.Left)*4 : ((r.Top+y)*s.w+r.Right)*4]
			if !bytes.Equal(got, want) {
				for x := int32(0); x < w; x++ {
					if !bytes.Equal(got[x*4:x*4+4], want[x*4:x*4+4]) {
						t.Fatalf("%s %s@%d %v: пиксель (%d, %d) %v, в полном рисунке %v", s.name, what, s.dpi, r,
							r.Left+x, r.Top+y, got[x*4:x*4+4], want[x*4:x*4+4])
					}
				}
			}
		}
	}
	// Полный рисунок под -race дорог: 200 прямоугольников ложатся на каждый третий экран (все виды при 96 dpi
	// и при 144 dpi встречаются).
	for n := 0; n < 200; n++ {
		k := rng.Intn((len(screens)+2)/3) * 3
		s := screens[k]
		var r Rect
		switch n % 4 {
		case 0: // полоса WM_PAINT: вся ширина, до 128 строк
			top := rng.Int31n(s.h)
			r = Rect{0, top, s.w, min(s.h, top+1+rng.Int31n(128))}
		case 1: // окно кнопки
			b := s.l.Buttons[rng.Intn(len(s.l.Buttons))].Rect
			r = LockButtonWindow(s.dpi, b)
		default: // случайный прямоугольник
			x, y := rng.Int31n(s.w), rng.Int31n(s.h)
			r = Rect{x, y, min(s.w, x+1+rng.Int31n(400)), min(s.h, y+1+rng.Int31n(300))}
		}
		compare(k, r, fmt.Sprintf("#%d", n))
	}
}

// Ловит: фон под окном кнопки (owner-draw) отличается от экрана вокруг — у кнопки видна «коробка»
// другого цвета (окно рисует свой фон не тем кодом, что WM_PAINT).
func TestLockButtonBackgroundMatchesScreen(t *testing.T) {
	// Фон окна сравнивается с рисунком экрана в тот же прямоугольник: он равен вырезу полного рисунка
	// (TestLockRenderStripsMatchFull), а считается в сотни раз быстрее.
	for _, s := range lockScreenCases(t) {
		for i, b := range s.l.Buttons {
			win := LockButtonWindow(s.dpi, b.Rect)
			w, h := win.Right-win.Left, win.Bottom-win.Top
			ref := make([]byte, w*h*4)
			RenderLockInto(ref, w, h, win.Left, win.Top, s.l, s.c, nil)
			body, shadow := b.Rect, plaqueShift(b.Rect, s.l.BtnShadow)
			outside := []int32{}
			edge := s.l.BtnRadius + 2 // тело и тень покрывают окно целиком, кроме углов скругления у боковых краёв
			for y := int32(0); y < h; y++ {
				for x := int32(0); x < w; x++ {
					if x == edge && w-edge > x {
						x = w - edge
					}
					px, py := float64(win.Left+x)+0.5, float64(win.Top+y)+0.5
					if noteSDF(px, py, body, float64(s.l.BtnRadius)) >= 1.5 && noteSDF(px, py, shadow, float64(s.l.BtnRadius)) >= 1.5 {
						outside = append(outside, (y*w+x)*4)
					}
				}
			}
			if len(outside) == 0 {
				t.Fatalf("%s@%d кнопка %d: у окна нет фона вне тела (углы скругления)", s.name, s.dpi, i)
			}
			buf := make([]byte, w*h*4)
			for _, st := range []LockBtnState{{}, {Pressed: true}, {Focused: true, Disabled: true}} {
				RenderLockButton(buf, win, s.l, s.c, i, 60, st)
				for _, j := range outside {
					if !bytes.Equal(buf[j:j+4], ref[j:j+4]) {
						x, y := int32(j/4)%w, int32(j/4)/w
						t.Fatalf("%s@%d кнопка %d %+v: фон (%d, %d) %v, на экране %v", s.name, s.dpi, i, st,
							win.Left+x, win.Top+y, buf[j:j+4], ref[j:j+4])
					}
				}
			}
		}
	}
}

// toneCase — кнопка одного тона 380×60 в области 600×400 при 96 dpi.
func toneCase(tone LockTone, coin bool) (LockLayout, LockContent) {
	l := LockLayout{Area: Rect{0, 0, 600, 400}, Border: 3, BtnRadius: 18, BtnStrip: 6, BtnHi: 3, BtnShadow: 4,
		Buttons: []LockBtnLayout{{Rect: Rect{100, 100, 480, 160}, Px: 21}}}
	if coin {
		l.Buttons[0].Coin = 28
	}
	c := LockContent{Column: []LockBtn{{View: ButtonView{Label: "Кнопка", Enabled: true}, Tone: tone, Coin: coin, Px: 21}}}
	return l, c
}

// Ловит: цвета тонов не по kit.py BTN (верх, середина с 55 %, нижняя полоса), тень не INK, рамка фокуса не
// белая или белая без фокуса, нажатая кнопка не опущена на тень, недоступная не смешана 0,55 с фоном.
func TestLockButtonTones(t *testing.T) {
	tones := []struct {
		tone          LockTone
		top, mid, low uint32
	}{
		{LockGold, 0xFFE066, 0xFFB800, 0xD98200},
		{LockGreen, 0x7CF29B, 0x2FCB5C, 0x1C9440},
		{LockBlue, 0x7FB6FF, 0x3D86FF, 0x225FD1},
		{LockCoral, 0xFFA48A, 0xFF6A4A, 0xD9442A},
		{LockNavy, 0x3552B8, 0x22388F, 0x152A70},
	}
	draw := func(l LockLayout, c LockContent, st LockBtnState) ([]byte, Rect) {
		win := LockButtonWindow(96, l.Buttons[0].Rect)
		buf := make([]byte, (win.Right-win.Left)*(win.Bottom-win.Top)*4)
		RenderLockButton(buf, win, l, c, 0, 80, st)
		return buf, win
	}
	at := func(buf []byte, win Rect, x, y int32) uint32 {
		return pixRGB(buf, win.Right-win.Left, x-win.Left, y-win.Top)
	}
	between := func(got, a, b uint32) bool {
		for s := uint(0); s <= 16; s += 8 {
			g, x, y := got>>s&0xFF, a>>s&0xFF, b>>s&0xFF
			if g+1 < min(x, y) || g > max(x, y)+1 {
				return false
			}
		}
		return !near(got, b, 4) && !near(got, a, 4)
	}
	for _, tc := range tones {
		l, c := toneCase(tc.tone, false)
		buf, win := draw(l, c, LockBtnState{})
		if got := at(buf, win, 290, 140); !near(got, tc.mid, 1) {
			t.Errorf("тон %d: тело ниже 55 %% #%06X, ждали #%06X", tc.tone, got, tc.mid)
		}
		if got := at(buf, win, 290, 154); !near(got, tc.low, 1) {
			t.Errorf("тон %d: нижняя полоса #%06X, ждали #%06X", tc.tone, got, tc.low)
		}
		if got := at(buf, win, 290, 115); !between(got, tc.top, tc.mid) {
			t.Errorf("тон %d: верхняя половина #%06X — не переход #%06X → #%06X", tc.tone, got, tc.top, tc.mid)
		}
		if got := at(buf, win, 290, 162); got != PlaqueInkRGB {
			t.Errorf("тон %d: тень #%06X, ждали INK", tc.tone, got)
		}
		if got := at(buf, win, 101, 130); got != PlaqueInkRGB {
			t.Errorf("тон %d: рамка без фокуса #%06X, ждали INK", tc.tone, got)
		}
		focus, _ := draw(l, c, LockBtnState{Focused: true})
		for _, p := range [][2]int32{{101, 130}, {478, 130}, {290, 101}, {290, 158}} {
			if got := at(focus, win, p[0], p[1]); got != 0xFFFFFF {
				t.Errorf("тон %d: рамка фокуса в %v #%06X, ждали белую", tc.tone, p, got)
			}
		}
		pressed, _ := draw(l, c, LockBtnState{Pressed: true})
		if got, bg := at(pressed, win, 290, 101), pixelAt(l, c, 290, 101); got != bg {
			t.Errorf("тон %d: нажатая — над телом #%06X, ждали фон #%06X", tc.tone, got, bg)
		}
		if got := at(pressed, win, 290, 144); !near(got, tc.mid, 1) {
			t.Errorf("тон %d: нажатая — тело ниже на тень #%06X, ждали #%06X", tc.tone, got, tc.mid)
		}
		if got := at(pressed, win, 290, 158); !near(got, tc.low, 1) {
			t.Errorf("тон %d: нажатая — полоса ниже на тень #%06X, ждали #%06X", tc.tone, got, tc.low)
		}
		off, _ := draw(l, c, LockBtnState{Disabled: true})
		for _, p := range [][2]int32{{290, 140}, {290, 162}, {101, 130}} {
			bg, on := pixelAt(l, c, p[0], p[1]), at(buf, win, p[0], p[1])
			want := uint32(0)
			for s := uint(0); s <= 16; s += 8 {
				want |= uint32(math.Round(0.45*float64(bg>>s&0xFF)+0.55*float64(on>>s&0xFF))) << s
			}
			if got := at(off, win, p[0], p[1]); !near(got, want, 1) {
				t.Errorf("тон %d: недоступная в %v #%06X, ждали #%06X (0,55 кнопки на фоне #%06X)", tc.tone, p, got, want, bg)
			}
		}
	}
	// Буфер не той длины — без паники и без записи.
	l, c := toneCase(LockGold, false)
	short := make([]byte, 8)
	RenderLockButton(short, LockButtonWindow(96, l.Buttons[0].Rect), l, c, 0, 80, LockBtnState{})
	RenderLockButton(short, Rect{0, 0, 1, 2}, l, c, 5, 80, LockBtnState{})
	for _, b := range short {
		if b != 0 {
			t.Fatal("буфер не той длины изменён")
		}
	}
}

// Ловит: монета не слева от подписи через 10 (группа «монета + подпись» не по центру), подпись нажатой не
// опущена на тень, подпись без монеты не по центру кнопки.
func TestLockLabelRectAndCoin(t *testing.T) {
	l, _ := toneCase(LockGreen, false)
	r := LockLabelRect(l, 0, 100, LockBtnState{})
	if r != (Rect{240, 103, 340, 157}) {
		t.Errorf("подпись без монеты %v, ждали {240 103 340 157}", r)
	}
	if p := LockLabelRect(l, 0, 100, LockBtnState{Pressed: true}); p != (Rect{240, 107, 340, 161}) {
		t.Errorf("подпись нажатой %v, ждали {240 107 340 161}", p)
	}
	l, c := toneCase(LockGreen, true)
	// Группа 28 + 10 + 100 = 138 по центру 290: монета 221…249, подпись 259…359.
	if r := LockLabelRect(l, 0, 100, LockBtnState{}); r != (Rect{259, 103, 359, 157}) {
		t.Errorf("подпись с монетой %v, ждали {259 103 359 157}", r)
	}
	win := LockButtonWindow(96, l.Buttons[0].Rect)
	buf := make([]byte, (win.Right-win.Left)*(win.Bottom-win.Top)*4)
	RenderLockButton(buf, win, l, c, 0, 100, LockBtnState{})
	w := win.Right - win.Left
	// Лицо монеты (поле 14, 19 → 221 + 14·0,7; 116 + 19·0,7) и цвет кнопки там, где монеты нет.
	if got := pixRGB(buf, w, 231-win.Left, 129-win.Top); !near(got, 0xFFC53A, 3) {
		t.Errorf("монета: #%06X, ждали лицо #FFC53A", got)
	}
	if got := pixRGB(buf, w, 300-win.Left, 140-win.Top); !near(got, 0x2FCB5C, 1) {
		t.Errorf("тело под подписью #%06X, ждали #2FCB5C (монета не там)", got)
	}
	// Подпись: белая с обводкой у синих, коралловых и тёмно-синих; INK без обводки у золотых и зелёных.
	for _, tc := range []struct {
		tone   LockTone
		rgb    uint32
		stroke float64
	}{{LockGold, PlaqueInkRGB, 0}, {LockGreen, PlaqueInkRGB, 0}, {LockBlue, 0xFFFFFF, 3}, {LockCoral, 0xFFFFFF, 3}, {LockNavy, 0xFFFFFF, 3}} {
		l, c := toneCase(tc.tone, false)
		lt := LockButtonText(l, c, 0, 100, LockBtnState{})
		if lt.Text != "Кнопка" || lt.RGB != tc.rgb || lt.Stroke != tc.stroke || lt.Px != 21 || lt.Weight != 900 || lt.Rect != (Rect{240, 103, 340, 157}) {
			t.Errorf("тон %d: подпись %+v", tc.tone, lt)
		}
	}
}

// Ловит: чипы, значки, панель, поле (белое, рамка INK, при ошибке #D9442A, блик #C9D6FF), плитки, сообщение
// родителя не тех цветов; двоеточия или кнопки нарисованы фоном экрана (это текст и окна-кнопки).
func TestLockRenderParts(t *testing.T) {
	cases := lockLayoutCases(t)
	fit := func(name string) (LockLayout, LockContent) {
		c, ok := cases[name]
		if !ok {
			t.Fatalf("нет вида %q", name)
		}
		return FitLock(96, Rect{0, 0, 1920, 1080}, c, fakePlaqueMeasure(96)), c
	}
	mid := func(r Rect) (int32, int32) { return (r.Left + r.Right) / 2, (r.Top + r.Bottom) / 2 }
	check := func(name string, l LockLayout, c LockContent, x, y int32, want uint32) {
		t.Helper()
		if got := pixelAt(l, c, x, y); !near(got, want, 2) {
			t.Errorf("%s (%d, %d): #%06X, ждали #%06X", name, x, y, got, want)
		}
	}
	bgOnly := func(l LockLayout) LockLayout { return LockLayout{Area: l.Area} }

	l, c := fit("время вышло с копилкой")
	if len(l.Chips) != 2 {
		t.Fatalf("чипов %d, ждали 2", len(l.Chips))
	}
	for i, want := range []uint32{0xFF6A4A, 0x2FCB5C} {
		ch := l.Chips[i]
		_, y := mid(ch.Badge)
		check(fmt.Sprintf("значок чипа %d", i), l, c, ch.Badge.Left+l.Border+2, y, want)
		x, ty := mid(ch.Text)
		check(fmt.Sprintf("панель чипа %d", i), l, c, x, ty, 0x132C8A)
		check(fmt.Sprintf("блик чипа %d", i), l, c, x, ch.Panel.Top+l.Border+1, 0x3A5DD6)
		check(fmt.Sprintf("рамка чипа %d", i), l, c, x, ch.Panel.Top+1, PlaqueInkRGB)
		check(fmt.Sprintf("тень чипа %d", i), l, c, x, ch.Panel.Bottom+l.Shadow/2, PlaqueInkRGB)
		bx, by := mid(ch.Badge)
		if got := pixelAt(l, c, bx, by); got != 0xFFFFFF {
			t.Errorf("глиф чипа %d в центре значка #%06X, ждали белый", i, got)
		}
	}
	for i, b := range l.Buttons {
		x, y := mid(b.Rect)
		if got, want := pixelAt(l, c, x, y), pixelAt(bgOnly(l), c, x, y); got != want {
			t.Errorf("кнопка %d нарисована экраном: #%06X, фон #%06X", i, got, want)
		}
	}

	for _, tc := range []struct {
		name   string
		border uint32
	}{{"пароль", PlaqueInkRGB}, {"пароль с ошибкой", 0xD9442A}} {
		l, c := fit(tc.name)
		x, y := mid(l.Field)
		check(tc.name+": поле", l, c, x, y, 0xFFFFFF)
		check(tc.name+": рамка поля", l, c, l.Field.Left+1, y, tc.border)
		check(tc.name+": блик поля", l, c, x, l.Field.Top+l.Border+1, 0xC9D6FF)
		_, ly := mid(l.FieldLabel)
		check(tc.name+": панель", l, c, l.Panel.Left+l.Border+4, ly, 0x132C8A)
		check(tc.name+": рамка панели", l, c, l.Panel.Left+1, ly, PlaqueInkRGB)
		px, _ := mid(l.Panel)
		check(tc.name+": тень панели", l, c, px, l.Panel.Bottom+l.Shadow/2, PlaqueInkRGB)
	}

	l, c = fit("перерыв с сообщением в 2 строки")
	if l.Rest == nil || l.Rest.MsgPanel == (Rect{}) {
		t.Fatal("перерыв без сообщения")
	}
	for i, tile := range l.Rest.Tiles {
		x, y := mid(tile)
		check(fmt.Sprintf("плитка %d", i), l, c, x, y, 0x0A1A55)
		check(fmt.Sprintf("блик плитки %d", i), l, c, x, tile.Top+l.Border+1, 0x2D4DC0)
		check(fmt.Sprintf("тень плитки %d", i), l, c, x, tile.Bottom+l.TileShadow/2, PlaqueInkRGB)
	}
	for i, colon := range l.Rest.Colons {
		x, y := mid(colon)
		if got, want := pixelAt(l, c, x, y), pixelAt(bgOnly(l), c, x, y); got != want {
			t.Errorf("двоеточие %d нарисовано: #%06X, фон #%06X", i, got, want)
		}
	}
	_, by := mid(l.Rest.MsgBadge)
	check("значок сообщения", l, c, l.Rest.MsgBadge.Left+l.Border+2, by, 0xFF6A4A)
	mx, my := mid(l.Rest.MsgLines[0])
	check("панель сообщения", l, c, mx, my, 0x132C8A)

	// Талисман: непрозрачный кадр ложится как есть, прозрачный — фон виден.
	l, c = fit("время вышло")
	px := l.StickerPx
	still := make([]byte, px*px*4)
	for i := 0; i < len(still); i += 4 {
		still[i], still[i+1], still[i+2], still[i+3] = 0x30, 0x20, 0x10, 255
	}
	for i := int32(0); i < px*4; i += 4 { // верхняя строка прозрачна
		still[i], still[i+1], still[i+2], still[i+3] = 0, 0, 0, 0
	}
	x, y := mid(l.Sticker)
	buf := make([]byte, 4)
	RenderLockInto(buf, 1, 1, x, y, l, c, still)
	if got := pixRGB(buf, 1, 0, 0); got != 0x102030 {
		t.Errorf("талисман в центре #%06X, ждали #102030", got)
	}
	RenderLockInto(buf, 1, 1, x, l.Sticker.Top, l, c, still)
	if got, want := pixRGB(buf, 1, 0, 0), pixelAt(l, c, x, l.Sticker.Top); got != want {
		t.Errorf("прозрачная строка талисмана #%06X, ждали фон #%06X", got, want)
	}
	RenderLockInto(buf, 1, 1, x, y, l, c, still[:8]) // кадр не той длины — без талисмана
	if got, want := pixRGB(buf, 1, 0, 0), pixelAt(l, c, x, y); got != want {
		t.Errorf("кадр не той длины нарисован: #%06X, ждали фон #%06X", got, want)
	}
}

// Ловит (PL-103): пустая строка или пустое место в текстах экрана, текст потерян или повторён, цвет,
// обводка или шрифт не по «Размерам».
func TestLockTexts(t *testing.T) {
	for _, s := range lockScreenCases(t) {
		l, c := s.l, s.c
		texts := LockTexts(l, c)
		got := map[string]int{}
		for _, tx := range texts {
			if tx.Text == "" || tx.Rect.Right <= tx.Rect.Left || tx.Rect.Bottom <= tx.Rect.Top || tx.Px <= 0 || tx.Weight <= 0 {
				t.Errorf("%s@%d: пустой текст или место %+v", s.name, s.dpi, tx)
			}
			got[tx.Text]++
		}
		want := map[string]int{}
		add := func(str string, r Rect) {
			if str != "" && r != (Rect{}) {
				want[str]++
			}
		}
		add(c.Title, l.Title)
		add(c.Detail, l.Detail)
		add(c.Hint, l.Hint)
		add(c.Notice, l.Notice)
		for i, ch := range l.Chips {
			add(c.Chips[i].Text, ch.Text)
		}
		if rs := l.Rest; rs != nil {
			for g, pair := range c.Rest.Tiles {
				if rr := []rune(pair); len(rr) > 0 {
					add(string(rr[:len(rr)-1]), rs.Tiles[2*g])
					add(string(rr[len(rr)-1:]), rs.Tiles[2*g+1])
				}
				add(boardTileLabels[g], rs.Labels[g])
			}
			add(":", rs.Colons[0])
			add(":", rs.Colons[1])
			add(c.Rest.Until, rs.Until)
			for i, line := range rs.MsgText {
				add(line, rs.MsgLines[i])
			}
		}
		if p := c.Panel; p != nil {
			add(p.Title, l.PanelTitle)
			add(p.Question, l.Question)
			add(p.FieldLabel, l.FieldLabel)
			add(p.Error, l.FieldError)
		}
		if c.Promo != nil {
			add(c.Promo.Text, l.PromoText)
		}
		for i, b := range c.Buttons() {
			add(b.Hint, l.Buttons[i].Hint)
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s@%d: тексты %v, ждали %v", s.name, s.dpi, got, want)
		}
		for _, tx := range texts {
			var rgb uint32
			var stroke float64
			switch {
			case tx.Text == c.Title && tx.Rect == l.Title:
				rgb, stroke = c.TitleRGB, 3
				if l.TitlePx >= 40 {
					stroke = 4
				}
			case tx.Text == c.Hint || tx.Text == c.Detail:
				rgb = 0xDCE4FF
			case tx.Text == c.Notice:
				rgb = 0xFFB199
			case c.Rest != nil && tx.Text == c.Rest.Until:
				rgb, stroke = 0x9FF0C4, 3
			case tx.Text == ":":
				rgb, stroke = 0xC7D4FF, 4
			case tx.Digits:
				rgb, stroke = 0xFFFFFF, 5
			case c.Panel != nil && tx.Text == c.Panel.Error && tx.Rect == l.FieldError:
				rgb = 0xFFB199
			default:
				continue
			}
			if l.Rest != nil && (tx.Digits || tx.Text == ":") {
				stroke = stroke * float64(l.Rest.DigitPx) / 58
				if tx.Text == ":" {
					stroke = 4 * float64(l.Rest.ColonPx) / 50
				}
			}
			if tx.RGB != rgb || math.Abs(tx.Stroke-stroke) > 1e-9 {
				t.Errorf("%s@%d: %q цвет #%06X обводка %.2f, ждали #%06X и %.2f", s.name, s.dpi, tx.Text, tx.RGB, tx.Stroke, rgb, stroke)
			}
		}
	}
}

// Ловит: кадр стикера кладётся не «поверх» заплатки (альфа потеряна или заплатка не скопирована) — на
// однотонной заплатке результат должен совпасть с полосой кадров StickerStripOver того же цвета.
func TestLockStickerOver(t *testing.T) {
	const side = 24
	frame := testStill(side)
	patch := make([]byte, side*side*4)
	for i := 0; i < len(patch); i += 4 {
		patch[i], patch[i+1], patch[i+2], patch[i+3] = 0x8C, 0x31, 0x15, 255
	}
	dst := make([]byte, len(patch))
	if !LockStickerOver(dst, patch, side, frame) {
		t.Fatal("наложение не сделано")
	}
	strip, w, h := StickerStripOver([][]byte{frame}, side, 0x15, 0x31, 0x8C)
	if w != side || h != side || !bytes.Equal(dst, strip) {
		t.Error("кадр на однотонной заплатке не совпал с StickerStripOver")
	}
	if patch[0] != 0x8C || patch[3] != 255 {
		t.Error("заплатка изменена")
	}
	if LockStickerOver(dst, patch, side, frame[:8]) || LockStickerOver(dst[:4], patch, side, frame) {
		t.Error("кадр или буфер не той длины приняты")
	}
	l, c := FitLock(96, Rect{0, 0, 1366, 768}, lockLayoutCases(t)["перерыв"], fakePlaqueMeasure(96)), lockLayoutCases(t)["перерыв"]
	p := LockPatch(l, c, l.Sticker)
	sw := l.Sticker.Right - l.Sticker.Left
	if int32(len(p)) != sw*sw*4 || pixRGB(p, sw, 0, 0) != pixelAt(l, c, l.Sticker.Left, l.Sticker.Top) {
		t.Error("заплатка под стикером не совпала с экраном")
	}
}

// TestLockRenderSpeed — замер полного рисунка 1920×1080 (план: ≤ 150 мс на одном ядре; порог меряет R4,
// здесь — только запись в журнал теста).
func TestLockRenderSpeed(t *testing.T) {
	c := lockLayoutCases(t)["время вышло с копилкой"]
	l := FitLock(96, Rect{0, 0, 1920, 1080}, c, fakePlaqueMeasure(96))
	buf := make([]byte, 1920*1080*4)
	still := testStill(l.StickerPx)
	start := time.Now()
	const n = 3
	for i := 0; i < n; i++ {
		RenderLockInto(buf, 1920, 1080, 0, 0, l, c, still)
	}
	t.Logf("полный рисунок 1920×1080: %v на кадр (среднее из %d)", time.Since(start)/n, n)
}

// Ловит: быстрая заливка строк или полоса только у края расходятся с noteFillRound и plaqueInsetBand (общие
// помощники плашек) — край, скругление, полоса по дуге угла или выход за буфер легли иначе.
func TestLockFillMatchesNote(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	const w, h = 90, 70
	for n := 0; n < 400; n++ {
		base := make([]byte, w*h*4)
		for i := range base {
			base[i] = byte(rng.Intn(256))
		}
		for i := 3; i < len(base); i += 4 {
			base[i] = 255
		}
		x, y := rng.Int31n(w+20)-10, rng.Int31n(h+20)-10
		r := Rect{x, y, x + 1 + rng.Int31n(60), y + 1 + rng.Int31n(50)}
		rad, band := rng.Int31n(25), rng.Int31n(15)-7
		c := rng.Uint32() & 0xFFFFFF
		a := []float64{1, 0.55, 0.4, 0.2}[n%4]
		want, got := append([]byte(nil), base...), append([]byte(nil), base...)
		noteFillRound(want, w, h, r, rad, c)
		plaqueInsetBand(want, w, h, r, rad, band, c^0xFFFFFF, a)
		cv := lockCanvas{buf: got, w: w, h: h}
		cv.fill(r, rad, c)
		cv.band(r, rad, band, c^0xFFFFFF, a)
		if band == 0 { // полосы 0 у экрана не бывает; plaqueInsetBand кладёт тогда кромку — её не сравниваем
			want = append([]byte(nil), base...)
			noteFillRound(want, w, h, r, rad, c)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("#%d %v радиус %d полоса %d: рисунок разошёлся с noteFillRound/plaqueInsetBand", n, r, rad, band)
		}
	}
}

// Ловит (Review Focus 7): кадр стикера, вклеенный в полосу WM_PAINT, сдвинут (координаты окна не
// переведены в координаты полосы), выходит за полосу (паника или чужие строки) или вклеен из буфера не
// той длины.
func TestLockPut(t *testing.T) {
	dst := make([]byte, 4*3*4) // полоса 4×3 с левым верхним углом (10, 20) окна
	px := make([]byte, 3*2*4)  // 3×2 в (9, 19)–(12, 21): видны (10, 20) и (11, 20)
	for i := range px {
		px[i] = byte(i + 1)
	}
	LockPut(dst, 4, 3, 10, 20, Rect{9, 19, 12, 21}, px)
	for y := int32(0); y < 3; y++ {
		for x := int32(0); x < 4; x++ {
			got := dst[(y*4+x)*4]
			want := byte(0)
			if y == 0 && x < 2 { // строка 1 кадра, столбцы 1 и 2
				want = px[((1*3)+(x+1))*4]
			}
			if got != want {
				t.Errorf("(%d, %d): %d, ждали %d", x, y, got, want)
			}
		}
	}
	before := append([]byte(nil), dst...)
	LockPut(dst, 4, 3, 10, 20, Rect{10, 20, 12, 22}, px[:4]) // буфер не той длины
	LockPut(dst, 4, 3, 10, 20, Rect{50, 50, 53, 52}, px)     // мимо полосы
	if string(dst) != string(before) {
		t.Fatal("буфер не той длины или мимо полосы изменил полосу")
	}
}
