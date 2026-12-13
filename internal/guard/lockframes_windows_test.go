//go:build windows

package guard

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// Кадры экрана блокировки и перерыва тем же путём, что окно (FB-53, Review Focus 6, 7): раскладка шрифтом
// системы (lockPainter.fit), полосы WM_PAINT (renderStrip: фон, панели, стикеры, тексты GDI с обводкой) и
// кнопки owner-draw (renderButton), только без окна — в память. Поле ввода — системный EDIT, в кадре его
// нет (белая рамка поля есть).

// renderLockFrame рисует кадр вида view с сообщением действия notice при dpi на экране w×h полосами по
// lockStripRows строк, как WM_PAINT; первая кнопка с фокусом, недоступные — по виду.
func renderLockFrame(view View, notice string, dpi int, w, h int32) *image.RGBA {
	return renderLockFrameRows(view, notice, dpi, w, h, lockStripRows)
}

// renderLockFrameRows — renderLockFrame с полосами по rows строк (rows = h — кадр целиком одной полосой).
// Стикеры разбираются сразу (окно ждёт их в своей горутине): талисман — первый кадр, движущийся — кадр
// трети круга.
func renderLockFrameRows(view View, notice string, dpi int, w, h, rows int32) *image.RGBA {
	p := newLockPainter(dpi)
	defer p.free()
	screen, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, screen)
	p.lay = p.fit(screen, Rect{0, 0, w, h}, view, notice)
	p.prepareTexts(screen)
	c := p.content
	if side := p.lay.StickerPx; !c.Moving && c.Sticker != "" && side > 0 {
		if sp, err := LoadNoteSprite(c.Sticker); err == nil {
			p.still = append([]byte(nil), sp.FrameBGRA(0, int(side))...)
		}
	}
	if n, promo, rc, side := p.movingWant(view); n != "" {
		p.setMoving(view, n, promo, rc, side, time.Now())
		if sp, err := LoadNoteSprite(n); err == nil {
			p.mv.sprite = sp
			p.compose(sp.Frames / 3)
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	put := func(x0, y0, dw, dh int32, bits []byte) {
		for y := int32(0); y < dh; y++ {
			for x := int32(0); x < dw; x++ {
				X, Y := x0+x, y0+y
				if X < 0 || Y < 0 || X >= w || Y >= h {
					continue
				}
				s, d := (y*dw+x)*4, img.PixOffset(int(X), int(Y))
				img.Pix[d], img.Pix[d+1], img.Pix[d+2], img.Pix[d+3] = bits[s+2], bits[s+1], bits[s], 255
			}
		}
	}
	for top := int32(0); top < h; top += rows {
		sh := min(rows, h-top)
		d, ok := newLockDIB(w, sh)
		if !ok {
			continue
		}
		p.renderStrip(d.mem, d.bits, 0, top, w, sh)
		put(0, top, w, sh, d.bits)
		d.free()
	}
	for i, b := range c.Buttons() {
		if i >= len(p.lay.Buttons) {
			break
		}
		win := LockButtonWindow(dpi, p.lay.Buttons[i].Rect)
		d, ok := newLockDIB(win.Right-win.Left, win.Bottom-win.Top)
		if !ok {
			continue
		}
		p.renderButton(d.mem, d.bits, i, win, LockBtnState{Focused: i == 0, Disabled: !b.View.Enabled})
		put(win.Left, win.Top, win.Right-win.Left, win.Bottom-win.Top, d.bits)
		d.free()
	}
	return img
}

// lockTranslit — название вида латиницей для имени файла кадра.
func lockTranslit(s string) string {
	tr := map[rune]string{'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh", 'з': "z",
		'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t",
		'у': "u", 'ф': "f", 'х': "h", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "sch", 'ъ': "", 'ы': "y", 'ь': "",
		'э': "e", 'ю': "yu", 'я': "ya"}
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		lat, ru := tr[r]
		switch {
		case ru:
			b.WriteString(lat)
			dash = false
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

// lockFrameNames — виды таблицы T1 по алфавиту: номер кадра — место в этом списке.
func lockFrameNames(views map[string]lockLayoutView) []string {
	names := make([]string, 0, len(views))
	for n := range views {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// TestLockFrames пишет кадры всех видов экрана блокировки и перерыва при 125 % на 1366×768, 150 % на
// 1280×720, 100 % и 150 % на 1920×1080 для визуальной приёмки (visual-reviewer): шрифт системы, обводка,
// кнопки owner-draw — как на экране. Файл lock-<NN>-<вид>-<w>x<h>-<dpi>.png в папке PCB_LOCK_FRAMES (CI:
// win-screens, ветка screenshots). Только по запросу.
func TestLockFrames(t *testing.T) {
	dir := os.Getenv("PCB_LOCK_FRAMES")
	if dir == "" {
		t.Skip("кадры экрана блокировки пишутся, только если задан PCB_LOCK_FRAMES")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	views := lockLayoutViews(t)
	names := lockFrameNames(views)
	n := 0
	for _, sc := range []struct {
		dpi  int
		w, h int32
	}{{120, 1366, 768}, {144, 1280, 720}, {96, 1920, 1080}, {144, 1920, 1080}} {
		for k, name := range names {
			c := views[name]
			img := renderLockFrame(c.v, c.notice, sc.dpi, sc.w, sc.h)
			file := fmt.Sprintf("lock-%02d-%s-%dx%d-%d.png", k, lockTranslit(name), sc.w, sc.h, sc.dpi)
			writePNG(t, filepath.Join(dir, file), img)
			n++
		}
	}
	t.Logf("кадров экрана блокировки: %d в %s", n, dir)
}

// Ловит (Review Focus 7): экран, нарисованный полосами WM_PAINT по 128 строк, отличается от того же экрана
// целиком (тексты с обводкой, стикер или фон на стыке полос: шов, обрезанная обводка, сдвиг).
func TestLockStripsMatchWhole(t *testing.T) {
	views := lockLayoutViews(t)
	for _, name := range []string{"время вышло с копилкой", "перерыв с сообщением в 2 строки", "промокод неудача", "выбор"} {
		c, ok := views[name]
		if !ok {
			t.Fatalf("вида %q нет в таблице", name)
		}
		const w, h, dpi = 1366, 768, 120
		strips := renderLockFrameRows(c.v, c.notice, dpi, w, h, lockStripRows)
		whole := renderLockFrameRows(c.v, c.notice, dpi, w, h, h)
		bad, first := 0, image.Point{}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				i := strips.PixOffset(x, y)
				if strips.Pix[i] != whole.Pix[i] || strips.Pix[i+1] != whole.Pix[i+1] || strips.Pix[i+2] != whole.Pix[i+2] {
					if bad == 0 {
						first = image.Pt(x, y)
					}
					bad++
				}
			}
		}
		if bad > 0 {
			t.Errorf("%s: полосами и целиком различаются %d пикселей, первый %v", name, bad, first)
		}
	}
}
