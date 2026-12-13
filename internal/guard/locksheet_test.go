package guard

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// lockSheetText — текст кадра для наложения внешним скриптом (шрифт системы рисует его только на Windows):
// место в кадре, размер и жирность при 96 dpi, цвет, обводка и тень INK при 96 dpi, выравнивание, шрифт.
type lockSheetText struct {
	Text   string  `json:"text"`
	X      int32   `json:"x"`
	Y      int32   `json:"y"`
	W      int32   `json:"w"`
	H      int32   `json:"h"`
	Px     int     `json:"px"`
	Weight int     `json:"weight"`
	RGB    uint32  `json:"rgb"`
	Stroke float64 `json:"stroke"`
	Drop   float64 `json:"drop"`
	Ink    uint32  `json:"ink"`
	Align  string  `json:"align"` // "center", "left"
	Font   string  `json:"font"`  // "Segoe UI Variable" или "Bahnschrift" (цифры таймера)
	Button bool    `json:"button"`
}

// lockSheetFrame — кадр листа: файл, вид, dpi, размер, тексты.
type lockSheetFrame struct {
	File  string          `json:"file"`
	Name  string          `json:"name"`
	Dpi   int             `json:"dpi"`
	W     int32           `json:"w"`
	H     int32           `json:"h"`
	Texts []lockSheetText `json:"texts"`
}

// lockFrame рисует кадр экрана s без текста: фон и панели, талисман (первый кадр спрайта, R-3), стикер
// перерыва и ответа на промокод (кадр трети круга поверх заплатки фона), кнопки owner-draw (первая с
// фокусом, недоступные — по виду). Возвращает кадр BGRA и тексты кадра.
func lockFrame(t *testing.T, s lockScreenCase, measure PlaqueMeasure) ([]byte, []LockText) {
	t.Helper()
	l, c := s.l, s.c
	sprite := func(n string) *NoteSprite {
		sp, err := LoadNoteSprite(n)
		if err != nil {
			t.Fatalf("%s: стикер %s: %v", s.name, n, err)
		}
		return sp
	}
	var still []byte
	if c.Sticker != "" && !c.Moving && l.StickerPx > 0 {
		still = append([]byte(nil), sprite(c.Sticker).FrameBGRA(0, int(l.StickerPx))...)
	}
	buf := renderFull(s.w, s.h, l, c, still)
	put := func(r Rect, px []byte) {
		w := r.Right - r.Left
		for y := r.Top; y < r.Bottom; y++ {
			if y < 0 || y >= s.h {
				continue
			}
			for x := r.Left; x < r.Right; x++ {
				if x >= 0 && x < s.w {
					i, j := ((y-r.Top)*w+(x-r.Left))*4, (y*s.w+x)*4
					copy(buf[j:j+4], px[i:i+4])
				}
			}
		}
	}
	moving := func(n string, r Rect, side int32) {
		if n == "" || side <= 0 {
			return
		}
		sp := sprite(n)
		out := make([]byte, side*side*4)
		if !LockStickerOver(out, LockPatch(l, c, r), side, sp.FrameBGRA(sp.Frames/3, int(side))) {
			t.Fatalf("%s: стикер %s не лёг на заплатку", s.name, n)
		}
		put(r, out)
	}
	if c.Moving {
		moving(c.Sticker, l.Sticker, l.StickerPx)
	}
	if c.Promo != nil {
		moving(c.Promo.Sticker, l.PromoSticker, l.PromoStickerPx)
	}
	texts := LockTexts(l, c)
	maxW := s.w
	for i, b := range c.Buttons() {
		lw, _ := measure(l.Buttons[i].Px, 900, maxW, b.View.Label)
		st := LockBtnState{Focused: i == 0, Disabled: !b.View.Enabled}
		win := LockButtonWindow(s.dpi, l.Buttons[i].Rect)
		px := make([]byte, (win.Right-win.Left)*(win.Bottom-win.Top)*4)
		RenderLockButton(px, win, l, c, i, lw, st)
		put(win, px)
		texts = append(texts, LockButtonText(l, c, i, lw, st))
	}
	return buf, texts
}

// TestLockSheet пишет кадры всех видов экрана блокировки и перерыва для визуальной приёмки (visual-scout,
// visual-reviewer): при 96 dpi на 1366×768 и при 144 dpi на 1280×720, кадры в натуральную величину без текста
// (lock-NN-<dpi>.png рядом с листом), JSON текстов кадров (тот же путь с .json) и обзор всех кадров в половину
// величины (сам лист). Только по запросу: путь листа в переменной LOCK_SHEET.
func TestLockSheet(t *testing.T) {
	path := os.Getenv("LOCK_SHEET")
	if path == "" {
		t.Skip("лист экрана блокировки пишется, только если задан LOCK_SHEET")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	screens := lockScreenCases(t)
	sort.SliceStable(screens, func(i, j int) bool { return screens[i].dpi < screens[j].dpi })
	const cols, pad, label = 4, 16, 20
	frames := []lockSheetFrame{}
	type thumb struct {
		img  *image.RGBA
		name string
	}
	thumbs := []thumb{}
	for k, s := range screens {
		buf, texts := lockFrame(t, s, widePlaqueMeasure(s.dpi, 125))
		img := image.NewRGBA(image.Rect(0, 0, int(s.w), int(s.h)))
		for i := 0; i+3 < len(buf); i += 4 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = buf[i+2], buf[i+1], buf[i], 255
		}
		file := fmt.Sprintf("lock-%02d-%d.png", k, s.dpi)
		writePNG(t, filepath.Join(dir, file), img)
		fr := lockSheetFrame{File: file, Name: s.name, Dpi: s.dpi, W: s.w, H: s.h, Texts: []lockSheetText{}}
		for _, tx := range texts {
			if tx.Text == "" {
				t.Errorf("%s@%d: пустой текст %+v", s.name, s.dpi, tx)
				continue
			}
			align, font := "center", "Segoe UI Variable"
			if tx.Align == LockAlignLeft {
				align = "left"
			}
			if tx.Digits {
				font = "Bahnschrift"
			}
			r := tx.Rect
			fr.Texts = append(fr.Texts, lockSheetText{tx.Text, r.Left, r.Top, r.Right - r.Left, r.Bottom - r.Top, tx.Px, tx.Weight,
				tx.RGB, tx.Stroke, tx.Drop, tx.StrokeRGB, align, font, false})
		}
		for i := len(fr.Texts) - len(s.c.Buttons()); i < len(fr.Texts); i++ {
			fr.Texts[i].Button = true
		}
		frames = append(frames, fr)
		half := image.NewRGBA(image.Rect(0, 0, int(s.w)/2, int(s.h)/2))
		for y := 0; y < int(s.h)/2; y++ {
			for x := 0; x < int(s.w)/2; x++ {
				var sum [3]int
				for _, d := range [][2]int{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
					p := img.RGBAAt(2*x+d[0], 2*y+d[1])
					sum[0], sum[1], sum[2] = sum[0]+int(p.R), sum[1]+int(p.G), sum[2]+int(p.B)
				}
				half.SetRGBA(x, y, color.RGBA{uint8(sum[0] / 4), uint8(sum[1] / 4), uint8(sum[2] / 4), 255})
			}
		}
		thumbs = append(thumbs, thumb{half, fmt.Sprintf("%02d %s @%d", k, s.name, s.dpi)})
	}
	cellW, cellH := 0, 0
	for _, th := range thumbs {
		cellW, cellH = max(cellW, th.img.Rect.Dx()), max(cellH, th.img.Rect.Dy())
	}
	rows := (len(thumbs) + cols - 1) / cols
	sheet := image.NewRGBA(image.Rect(0, 0, pad+cols*(cellW+pad), pad+rows*(cellH+label+pad)))
	for i := range sheet.Pix {
		sheet.Pix[i] = 0x20
	}
	for i, th := range thumbs {
		x0, y0 := pad+(i%cols)*(cellW+pad), pad+(i/cols)*(cellH+label+pad)+label
		for y := 0; y < th.img.Rect.Dy(); y++ {
			copy(sheet.Pix[(y0+y)*sheet.Stride+x0*4:], th.img.Pix[y*th.img.Stride:(y+1)*th.img.Stride])
		}
	}
	writePNG(t, path, sheet)
	labels := make([]string, len(thumbs))
	for i, th := range thumbs {
		labels[i] = th.name
	}
	raw, _ := json.MarshalIndent(struct {
		Note   string           `json:"note"`
		Cols   int              `json:"cols"`
		Labels []string         `json:"labels"`
		Frames []lockSheetFrame `json:"frames"`
	}{"Лист — обзор в половину величины (подписи — labels, по строкам слева направо); кадры 1:1 — files, координаты текстов — в кадре.",
		cols, labels, frames}, "", " ")
	if err := os.WriteFile(strings.TrimSuffix(path, ".png")+".json", raw, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("лист %s: %d кадров", path, len(frames))
}

// writePNG пишет картинку в файл.
func writePNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}
