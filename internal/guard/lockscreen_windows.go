//go:build windows

package guard

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Экран блокировки и экран перерыва в стиле «Игрового лобби» (FB-53, D-133, D-134; ТЗ 8.0 п. 1, 8.2.3).
// Что показать, решает Model.View; что нарисовать — LockContentOf, где — FitLock, пиксели фона, панелей и
// кнопок — RenderLockInto и RenderLockButton (всё чистый Go с тестами на Linux). Здесь только Windows:
// WM_PAINT рисует невалидный прямоугольник полосами по 128 строк во временный DIB (полноэкранный буфер не
// держится, NFR-5), поверх — тексты шрифтом системы с обводкой (drawOutlined), и выводит полосу BitBlt;
// кнопки — дочерние BUTTON с BS_OWNERDRAW (Tab, Enter, BN_CLICKED, диктор, TestGuard click — как раньше,
// R-2), каждая рисуется в свой DIB размера окна кнопки; поле пароля и промокода — системный EDIT в белой
// рамке (R-7). Стикеры — палитровые спрайты (NoteSprite, П6): талисман — один неподвижный первый кадр
// (R-3), стикер перерыва и ответа на промокод движутся — кадр кладётся на заплатку фона под стикером
// (LockPatch, LockStickerOver) и выводится одним блоком только в прямоугольник стикера.

// Идентификаторы дочерних окон экрана блокировки: кнопка получает idButtonBase плюс номер
// Button, поле пароля idEdit.
const (
	idButtonBase = 1000
	idEdit       = 2000

	wmAppPress = wmApp + 10 // нажатие кнопки обрабатывается не внутри её же сообщения

	lockStripRows = 128 // строк в полосе WM_PAINT: временный DIB не больше ширина × 128 × 4 байт (NFR-5)
	lockEditPadPx = 14  // поле ввода внутри белой рамки: отступ текста слева и справа при 96 dpi
)

// Цвета системных частей экрана (COLORREF): фон окна вне рисунка, поле ввода (R-7).
var (
	lockOuterRef    = noteColorRef(LockBgOuterRGB)
	lockFieldRef    = noteColorRef(LockFieldRGB)
	lockFieldInkRef = noteColorRef(PlaqueInkRGB)
	lockFieldDimRef = noteColorRef(0x8A96B8)
)

var procGetTextFace = gdi32.NewProc("GetTextFaceW")

// Шрифт стража — системный Segoe UI Variable (ТЗ 8.0 п. 2): крупный текст — оптический размер Display,
// мелкий — Text. В системе без него (Windows 10, Windows Server раннера) — Segoe UI.
var (
	lockFacesOnce             sync.Once
	lockFaceBig, lockFaceText string
)

// lockFace — гарнитура текста размера px (при 96 dpi).
func lockFace(px int) string {
	lockFacesOnce.Do(func() {
		lockFaceBig, lockFaceText = pickFace("Segoe UI Variable Display"), pickFace("Segoe UI Variable Text")
	})
	if px >= 20 {
		return lockFaceBig
	}
	return lockFaceText
}

// pickFace — face, если такой шрифт есть в системе (GDI подставил именно его), иначе Segoe UI.
func pickFace(face string) string {
	f := makeFontFace(20, 400, face)
	if f == 0 {
		return "Segoe UI"
	}
	defer procDeleteObject.Call(f)
	hdc, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, hdc)
	old, _, _ := procSelectObject.Call(hdc, f)
	defer procSelectObject.Call(hdc, old)
	var buf [64]uint16
	n, _, _ := procGetTextFace.Call(hdc, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	if n == 0 || !strings.EqualFold(windows.UTF16ToString(buf[:]), face) {
		return "Segoe UI"
	}
	return face
}

// lockFontKey — шрифт экрана: размер при 96 dpi, жирность, цифры таймера (Bahnschrift).
type lockFontKey struct {
	px, weight int
	digits     bool
}

// lockText — текст экрана, готовый для GDI: место в координатах окна (по высоте — по центру своего
// прямоугольника), шрифт, флаги DrawText, обводка и тень в пикселях экрана.
type lockText struct {
	t      LockText
	rc     rect
	font   uintptr
	flags  uintptr
	ring   float64
	dy     int32
	margin int32 // насколько обводка и тень выходят за rc
}

// lockMoving — движущийся стикер экрана (перерыв или ответ на промокод): спрайт, место, заплатка фона под
// ним и текущий кадр на заплатке (его WM_PAINT кладёт в полосу, шаг кадров — прямо в окно).
type lockMoving struct {
	n      string
	promo  bool // ответ на промокод (кадр — StickerFrame), иначе перерыв (RestStickerFrame)
	rc     Rect
	side   int32
	sprite *NoteSprite
	patch  []byte
	out    []byte
	cur    int
}

// lockPainter рисует экран блокировки без окна: раскладка тем шрифтом, которым пишет, полосы и кнопки в
// буферы DIB. Им пользуются окно (lockUI) и тест кадров (TestLockFrames) — путь рисования один.
type lockPainter struct {
	dpi     int
	fonts   map[lockFontKey]uintptr
	content LockContent
	lay     LockLayout
	texts   []lockText
	still   []byte // неподвижный кадр талисмана стороной lay.StickerPx; nil — талисмана нет или он не готов
	mv      lockMoving
}

func newLockPainter(dpi int) lockPainter {
	return lockPainter{dpi: dpi, fonts: map[lockFontKey]uintptr{}, mv: lockMoving{cur: -1}}
}

// font — шрифт Segoe UI Variable размера px (при 96 dpi) и жирности weight; создаётся один раз.
func (p *lockPainter) font(px, weight int) uintptr {
	return p.fontOf(lockFontKey{px: px, weight: weight})
}

func (p *lockPainter) fontOf(k lockFontKey) uintptr {
	if f, ok := p.fonts[k]; ok {
		return f
	}
	var f uintptr
	if k.digits {
		f = makeFontFace(Scaled(k.px, p.dpi), min(k.weight, 700), "Bahnschrift") // цифры таймера (8.0 п. 2)
	} else {
		f = makeFontFace(Scaled(k.px, p.dpi), k.weight, lockFace(k.px))
	}
	p.fonts[k] = f
	return f
}

// free освобождает шрифты.
func (p *lockPainter) free() {
	for k, f := range p.fonts {
		procDeleteObject.Call(f)
		delete(p.fonts, k)
	}
}

// fit раскладывает вид v с сообщением notice в области area тем шрифтом, которым экран пишет.
func (p *lockPainter) fit(hdc uintptr, area Rect, v View, notice string) LockLayout {
	p.content = LockContentOf(v, notice)
	measure := func(px, weight int, w int32, s string) (int32, int32) {
		return measureSize(hdc, p.font(px, weight), s, w)
	}
	return FitLock(p.dpi, area, p.content, measure)
}

// prepareTexts готовит тексты раскладки p.lay для GDI: шрифт, флаги, обводка, место по центру своего
// прямоугольника по высоте (цифры и двоеточия плиток стоят по центру плитки).
func (p *lockPainter) prepareTexts(hdc uintptr) {
	p.texts = p.texts[:0]
	for _, t := range LockTexts(p.lay, p.content) {
		lt := lockText{t: t, font: p.fontOf(lockFontKey{px: t.Px, weight: t.Weight, digits: t.Digits})}
		lt.flags = dtCenter | dtWordBreak | dtEditControl
		if t.Align == LockAlignLeft {
			lt.flags = 0 // drawOutlined: перенос по словам слева
		}
		lt.ring, lt.dy = p.outline(t)
		lt.rc = toRect(t.Rect)
		w := lt.rc.right - lt.rc.left
		if _, h := measureSize(hdc, lt.font, t.Text, w); h > 0 && h < lt.rc.bottom-lt.rc.top {
			lt.rc.top += (lt.rc.bottom - lt.rc.top - h) / 2
			lt.rc.bottom = lt.rc.top + h
		}
		lt.margin = int32(math.Ceil(lt.ring)) + max(lt.dy, -lt.dy) + Scaled(4, p.dpi)
		p.texts = append(p.texts, lt)
	}
}

// outline — обводка и тень текста t в пикселях экрана.
func (p *lockPainter) outline(t LockText) (float64, int32) {
	ring := 0.0
	if t.Stroke > 0 {
		ring = math.Max(1, t.Stroke/2*float64(p.dpi)/96)
	}
	return ring, int32(math.Round(t.Drop * float64(p.dpi) / 96))
}

// stillFrame — кадр талисмана для RenderLockInto: только у неподвижного стикера нужной стороны.
func (p *lockPainter) stillFrame() []byte {
	side := p.lay.StickerPx
	if p.content.Moving || side <= 0 || len(p.still) != int(side)*int(side)*4 {
		return nil
	}
	return p.still
}

// renderStrip рисует в DIB mem (пиксели bits, w×h, левый верхний угол — точка (ox, oy) окна) фон, панели,
// талисман, кадр движущегося стикера и тексты.
func (p *lockPainter) renderStrip(mem uintptr, bits []byte, ox, oy, w, h int32) {
	RenderLockInto(bits, w, h, ox, oy, p.lay, p.content, p.stillFrame())
	if p.mv.out != nil {
		LockPut(bits, w, h, ox, oy, p.mv.rc, p.mv.out)
	}
	procSetBkMode.Call(mem, transparent)
	for _, t := range p.texts {
		rc, m := t.rc, t.margin
		if rc.right+m <= ox || rc.left-m >= ox+w || rc.bottom+m <= oy || rc.top-m >= oy+h {
			continue
		}
		at := rect{rc.left - ox, rc.top - oy, rc.right - ox, rc.bottom - oy}
		drawOutlined(mem, t.font, t.t.Text, at, noteColorRef(t.t.RGB), noteColorRef(t.t.StrokeRGB), t.ring, t.dy, t.flags)
	}
	procGdiFlush.Call() // текст лёг в пиксели до того, как их прочтут (BitBlt, тест кадров)
}

// renderButton рисует кнопку i в DIB mem окна кнопки win (LockButtonWindow): фон экрана под ней, тело
// тона, рамку (с фокусом — белую), монету и подпись с обводкой (kit.py btn).
func (p *lockPainter) renderButton(mem uintptr, bits []byte, i int, win Rect, st LockBtnState) {
	bs := p.content.Buttons()
	if i < 0 || i >= len(bs) || i >= len(p.lay.Buttons) {
		return
	}
	font := p.font(p.lay.Buttons[i].Px, 900)
	labelW := measureWidth(mem, font, bs[i].View.Label)
	RenderLockButton(bits, win, p.lay, p.content, i, labelW, st)
	t := LockButtonText(p.lay, p.content, i, labelW, st)
	ring, dy := p.outline(t)
	at := rect{t.Rect.Left - win.Left, t.Rect.Top - win.Top, t.Rect.Right - win.Left, t.Rect.Bottom - win.Top}
	procSetBkMode.Call(mem, transparent)
	drawOutlined(mem, font, t.Text, at, noteColorRef(t.RGB), noteColorRef(t.StrokeRGB), ring, dy, dtCenter|dtVCenter|dtSingleLine)
	procGdiFlush.Call()
}

// movingFrame — кадр движущегося стикера на момент now по виду v.
func (p *lockPainter) movingFrame(v View, now time.Time) int {
	if p.mv.promo {
		return StickerFrame(v.Promo, now)
	}
	return RestStickerFrame(v.Rest, now)
}

// compose кладёт кадр k движущегося стикера на заплатку фона; false — спрайта или заплатки нет.
func (p *lockPainter) compose(k int) bool {
	mv := &p.mv
	if mv.sprite == nil || mv.side <= 0 || mv.patch == nil {
		return false
	}
	n := int(mv.side) * int(mv.side) * 4
	if len(mv.out) != n {
		mv.out = make([]byte, n)
	}
	if !LockStickerOver(mv.out, mv.patch, mv.side, mv.sprite.FrameBGRA(k, int(mv.side))) {
		mv.out = nil
		return false
	}
	mv.cur = k
	return true
}

// movingWant — какой стикер движется на экране: ответ на промокод над панелью, иначе стикер перерыва.
func (p *lockPainter) movingWant(v View) (n string, promo bool, rc Rect, side int32) {
	l, c := p.lay, p.content
	switch {
	case v.Promo != nil && l.PromoStickerPx > 0:
		return v.Promo.Sticker, true, l.PromoSticker, l.PromoStickerPx
	case c.Moving && c.Sticker != "" && l.StickerPx > 0:
		return c.Sticker, false, l.Sticker, l.StickerPx
	}
	return "", false, Rect{}, 0
}

// setMoving ставит движущийся стикер n в прямоугольник rc: новая заплатка, если сменились номер, сторона
// или место (сдвиг Spread — новая заплатка, PL-88); спрайт того же номера остаётся.
func (p *lockPainter) setMoving(v View, n string, promo bool, rc Rect, side int32, now time.Time) {
	mv := &p.mv
	if n == "" {
		*mv = lockMoving{cur: -1}
		return
	}
	if mv.sprite != nil && mv.sprite.Sticker != n {
		mv.sprite = nil
	}
	if mv.n != n || mv.rc != rc || mv.side != side || mv.patch == nil {
		mv.n, mv.promo, mv.rc, mv.side, mv.cur, mv.out = n, promo, rc, side, -1, nil
		mv.patch = LockPatch(p.lay, p.content, rc)
	}
	if mv.sprite != nil && mv.out == nil {
		p.compose(p.movingFrame(v, now))
	}
}

// drawnSticker — стикер, который экран сейчас рисует: талисман с готовым кадром или стикер перерыва со
// спрайтом (GuardState.LockSticker); ответ на промокод сюда не входит (у него GuardState.PromoSticker).
func (p *lockPainter) drawnSticker() string {
	c := p.content
	switch {
	case c.Moving && p.mv.n == c.Sticker && !p.mv.promo && p.mv.out != nil:
		return c.Sticker
	case !c.Moving && p.stillFrame() != nil:
		return c.Sticker
	}
	return ""
}

// lockDIB — временный DIB 32 бита (строки сверху вниз) в своём DC: полоса WM_PAINT или окно кнопки.
type lockDIB struct {
	mem, dib, old uintptr
	bits          []byte
}

// newLockDIB создаёт DIB w×h; false — не вышло (память GDI кончилась).
func newLockDIB(w, h int32) (lockDIB, bool) {
	if w <= 0 || h <= 0 {
		return lockDIB{}, false
	}
	screen, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, screen)
	mem, _, _ := procCreateCompatibleDC.Call(screen)
	if mem == 0 {
		return lockDIB{}, false
	}
	bi := dibHeader{width: w, height: -h, planes: 1, bitCount: 32}
	bi.size = uint32(unsafe.Sizeof(bi))
	var ptr uintptr
	dib, _, _ := procCreateDIBSection.Call(mem, uintptr(unsafe.Pointer(&bi)), dibRGB, uintptr(unsafe.Pointer(&ptr)), 0, 0)
	if dib == 0 || ptr == 0 {
		procDeleteDC.Call(mem)
		return lockDIB{}, false
	}
	old, _, _ := procSelectObject.Call(mem, dib)
	return lockDIB{mem: mem, dib: dib, old: old, bits: unsafe.Slice(ptrTo[byte](ptr), int(w)*int(h)*4)}, true
}

// free освобождает DIB и его DC.
func (d lockDIB) free() {
	if d.mem != 0 {
		procSelectObject.Call(d.mem, d.old)
		procDeleteObject.Call(d.dib)
		procDeleteDC.Call(d.mem)
	}
}

// lockUI показывает Model.View() в окне экрана блокировки. Логики здесь нет: что показать, решает Model,
// нажатия кнопок уходят обратно через onPress. Работает только в потоке окна.
type lockUI struct {
	lockPainter
	w *LockWindow

	view     View
	notice   string
	sig      string
	btnSig   string
	clearSeq int
	base     LockLayout // раскладка без сдвига под плашку сообщения

	edit       uintptr
	maskChar   uintptr // символ точек поля пароля (EM_GETPASSWORDCHAR при создании)
	masked     bool    // поле сейчас прячет текст точками
	maskSet    bool    // режим поля уже задан
	whiteBrush uintptr // фон поля ввода (R-7)
	buttons    map[Button]uintptr
	labels     map[Button]string
	index      map[Button]int // номер кнопки в LockContent.Buttons (место в раскладке)

	// Стикеры: талисман разбирается в своей горутине ради одного первого кадра, спрайт потом отпускается;
	// движущийся стикер держит спрайт, пока он на экране. failed — разбор не удался (не повторять).
	stillN       string
	stillSide    int32
	stillInbox   noteSpriteInbox
	stillPending string
	mvInbox      noteSpriteInbox
	mvPending    string
	failed       map[string]bool
	drawn        string // о каком стикере сообщено (onSticker)

	// noteLock — заголовок и верх середины экрана в координатах экрана, как стоят без плашки «Сообщение от
	// родителя»: она их не закрывает (FR-41, NFR-10). noteUp, noteDown — экран раздвинут под длинное
	// сообщение (FitNote): шапка вверх, середина вниз, выходы на месте (LockLayout.Spread).
	noteLock         NoteLock
	noteUp, noteDown int32

	onPress   func(Button)
	onEdit    func(string)
	onSticker func(string) // стикер, который экран нарисовал (Controller.SetLockSticker, GuardState)
}

func newLockUI(w *LockWindow, onPress func(Button), onEdit func(string)) *lockUI {
	u := &lockUI{
		lockPainter: newLockPainter(systemDPI()), w: w, onPress: onPress, onEdit: onEdit,
		buttons: map[Button]uintptr{}, labels: map[Button]string{}, index: map[Button]int{}, failed: map[string]bool{},
	}
	u.whiteBrush, _, _ = procCreateSolidBr.Call(lockFieldRef)
	w.onMsg = u.handle
	w.onPaint = u.paint
	return u
}

func metric(index uintptr) int32 {
	r, _, _ := procGetSystemMetrics.Call(index)
	return int32(uint32(r))
}

// area возвращает основной монитор в координатах окна: содержимое стоит по его центру, а не по центру
// всего виртуального экрана, где середина может попасть на стык мониторов (R-5).
func (u *lockUI) area() rect {
	left, top := -metric(smXVirtScreen), -metric(smYVirtScreen)
	return rect{left, top, left + metric(0), top + metric(1)}
}

func toRect(r Rect) rect { return rect{r.Left, r.Top, r.Right, r.Bottom} }

// apply показывает вид v и короткое сообщение notice под заголовком. Вызывается часто: если вид тот же,
// ничего не перестраивается; у экрана перерыва новая секунда таймера перерисовывает только плитки
// (LayoutKey, TimerChanged).
func (u *lockUI) apply(v View, notice string) {
	key := LayoutKey(v, notice)
	if key == u.sig {
		if TimerChanged(u.view, v) && u.content.Rest != nil && u.lay.Rest != nil {
			u.view.Rest = v.Rest
			u.content.Rest.Tiles = v.Rest.Tiles
			hdc, _, _ := procGetDC.Call(u.w.hwnd)
			u.prepareTexts(hdc)
			procReleaseDC.Call(u.w.hwnd, hdc)
			invalidateRect(u.w.hwnd, u.tilesRect())
		}
		// Кадр стикера между видами выводит animate (шаг кадров), вид его не перерисовывает.
		return
	}
	u.sig = key
	u.view, u.notice = v, notice
	u.layout()
}

// tilesRect — плитки таймера перерыва с обводкой цифр: только их перерисовывает новая секунда.
func (u *lockUI) tilesRect() rect {
	rs := u.lay.Rest
	r := rs.Tiles[0]
	for _, t := range rs.Tiles[1:] {
		r = Rect{min(r.Left, t.Left), min(r.Top, t.Top), max(r.Right, t.Right), max(r.Bottom, t.Bottom)}
	}
	m := Scaled(8, u.dpi)
	return rect{r.Left - m, r.Top - m, r.Right + m, r.Bottom + m}
}

// layout раскладывает вид по основному монитору, создаёт и двигает кнопки и поле.
func (u *lockUI) layout() {
	hwnd := u.w.hwnd
	if hwnd == 0 {
		return
	}
	hdc, _, _ := procGetDC.Call(hwnd)
	defer procReleaseDC.Call(hwnd, hdc)
	a := u.area()
	u.base = u.fit(hdc, Rect{Left: a.left, Top: a.top, Right: a.right, Bottom: a.bottom}, u.view, u.notice)
	// Место плашки сообщения — по раскладке без сдвига (иначе сдвиг менял бы сам себя); потом экран
	// раздвигается под неё, не дальше, чем позволяет эта раскладка.
	u.noteLock = u.base.NoteLock(Scaled(noteLockEdgePx, u.dpi), metric(smXVirtScreen), metric(smYVirtScreen))
	u.place(hdc)
}

// place ставит раскладку со сдвигом под плашку сообщения: тексты, стикеры, поле, кнопки; экран целиком
// к перерисовке.
func (u *lockUI) place(hdc uintptr) {
	u.lay = u.base.Spread(min(u.noteUp, u.noteLock.MaxUp), min(u.noteDown, u.noteLock.MaxDown))
	u.prepareTexts(hdc)
	u.syncStickers()
	u.layoutEdit(hdc)
	u.layoutButtons()
	invalidate(u.w.hwnd)
}

// setNoteShift раздвигает экран под плашку сообщения (NoteFit.ShiftUp, ShiftDown); 0, 0 — как без неё.
// Раскладка заново, только если сдвиг сменился.
func (u *lockUI) setNoteShift(up, down int32) {
	if up == u.noteUp && down == u.noteDown {
		return
	}
	u.noteUp, u.noteDown = up, down
	if u.w.hwnd == 0 {
		return
	}
	hdc, _, _ := procGetDC.Call(u.w.hwnd)
	defer procReleaseDC.Call(u.w.hwnd, hdc)
	u.place(hdc)
}

// syncStickers готовит стикеры раскладки: кадр талисмана (R-3) и движущийся стикер (перерыв, ответ на
// промокод). Спрайты разбираются в своей горутине; готовность — сообщением wmAppStickerReady окну.
func (u *lockUI) syncStickers() {
	c, side := u.content, u.lay.StickerPx
	want := ""
	if !c.Moving && c.Sticker != "" && side > 0 {
		want = c.Sticker
	}
	if want == "" || u.stillN != want || u.stillSide != side {
		u.still, u.stillN, u.stillSide = nil, "", 0
	}
	if want != "" && u.still == nil {
		u.load(want, &u.stillInbox, &u.stillPending)
	}
	n, promo, rc, mside := u.movingWant(u.view)
	u.setMoving(u.view, n, promo, rc, mside, time.Now())
	if n != "" && promo {
		// Ответ на промокод разобран заранее (SetStickerWarmer): забрать; уже есть свой — тёплый отпускается.
		if s := takeWarmSprite(n); s != nil && u.mv.sprite == nil {
			u.mv.sprite = s
			u.compose(u.movingFrame(u.view, time.Now()))
		}
	}
	if n != "" && u.mv.sprite == nil {
		u.load(n, &u.mvInbox, &u.mvPending)
	}
	if n == "" || !promo {
		ClearStickerCache() // ответа на промокод нет: тёплый спрайт и кэш кадров не держатся
	}
	u.report()
}

// load разбирает спрайт стикера n в своей горутине (поток окон с перехватом клавиш не ждёт).
func (u *lockUI) load(n string, inbox *noteSpriteInbox, pending *string) {
	if u.failed[n] || *pending == n {
		return
	}
	*pending = n
	hwnd := u.w.hwnd
	go safely(func() {
		s, err := LoadNoteSprite(n)
		if err != nil {
			s = nil
		}
		inbox.put(n, s)
		procPostMessage.Call(hwnd, wmAppStickerReady, 0, 0)
	})
}

// spriteReady забирает разобранные спрайты: талисман — первый кадр (спрайт отпускается), движущийся —
// кадр на заплатку; чужие выбрасываются, неудачные не повторяются (экран без стикера).
func (u *lockUI) spriteReady() {
	c, side := u.content, u.lay.StickerPx
	want := ""
	if !c.Moving && c.Sticker != "" && side > 0 && u.still == nil {
		want = c.Sticker
	}
	sprite, found, pending := u.stillInbox.take(want, u.stillPending)
	u.stillPending = pending
	if found {
		if sprite == nil {
			u.failed[want] = true
		} else {
			u.still = append([]byte(nil), sprite.FrameBGRA(0, int(side))...)
			u.stillN, u.stillSide = want, side
			invalidateRect(u.w.hwnd, toRect(u.lay.Sticker))
		}
	}
	mwant := ""
	if u.mv.n != "" && u.mv.sprite == nil {
		mwant = u.mv.n
	}
	sprite, found, pending = u.mvInbox.take(mwant, u.mvPending)
	u.mvPending = pending
	if found {
		if sprite == nil {
			u.failed[mwant] = true
		} else {
			u.mv.sprite = sprite
			if u.compose(u.movingFrame(u.view, time.Now())) {
				invalidateRect(u.w.hwnd, toRect(u.mv.rc))
			}
		}
	}
	u.report()
}

// report сообщает, какой стикер экран рисует, если это сменилось.
func (u *lockUI) report() {
	n := u.drawnSticker()
	if n == u.drawn {
		return
	}
	u.drawn = n
	if u.onSticker != nil {
		u.onSticker(n)
	}
}

// layoutButtons создаёт кнопки, если набор изменился (порядок обхода Tab совпадает с порядком на экране:
// столбец, ряд, панель, выходы), иначе только двигает, переименовывает и включает или отключает.
func (u *lockUI) layoutButtons() {
	bs := u.content.Buttons()
	ids := make([]string, len(bs))
	for i, b := range bs {
		ids[i] = fmt.Sprint(int(b.View.Button))
	}
	sig := strings.Join(ids, ",")
	changed := sig != u.btnSig
	if changed {
		for b, h := range u.buttons {
			procDestroyWindow.Call(h)
			delete(u.buttons, b)
		}
		clear(u.labels)
		clear(u.index)
		u.btnSig = sig
	}
	for i, b := range bs {
		if i >= len(u.lay.Buttons) {
			break
		}
		id := b.View.Button
		win := toRect(LockButtonWindow(u.dpi, u.lay.Buttons[i].Rect))
		u.index[id] = i
		h := u.buttons[id]
		if h == 0 {
			h = createChild(u.w.hwnd, u.w.hInst, "BUTTON", b.View.Label, wsTabStop|bsOwnerDraw, idButtonBase+int(id), win)
			u.buttons[id], u.labels[id] = h, b.View.Label
		} else {
			moveWindow(h, win)
			if u.labels[id] != b.View.Label {
				setWindowText(h, b.View.Label) // имя для диктора — подпись кнопки
				u.labels[id] = b.View.Label
			}
		}
		enable := uintptr(0)
		if b.View.Enabled {
			enable = 1
		}
		procEnableWindow.Call(h, enable)
		procInvalidateRect.Call(h, 0, 0)
	}
	if changed {
		u.focusFirst()
	}
}

// focusFirst отдаёт фокус полю, если оно доступно, иначе главной кнопке.
func (u *lockUI) focusFirst() {
	if (u.view.Panel == PanelPassword || u.view.Panel == PanelPromo) && u.view.PasswordEnabled && u.edit != 0 {
		procSetFocus.Call(u.edit)
		return
	}
	if b := u.mainButton(); b != ButtonNone && u.buttons[b] != 0 {
		procSetFocus.Call(u.buttons[b])
	}
}

// layoutEdit ставит поле пароля и промокода по центру белой рамки (R-7) или прячет его; очищает по
// команде модели.
func (u *lockUI) layoutEdit(hdc uintptr) {
	v := u.view
	font := u.font(u.lay.FieldPx, 700)
	if u.edit == 0 {
		u.edit = createChild(u.w.hwnd, u.w.hInst, "EDIT", "", wsTabStop|esPassword|esAutoHScroll, idEdit, rect{0, 0, 10, 10})
		procSendMessage.Call(u.edit, emSetLimitTxt, 256, 0)
		// Символ точек поля пароля запоминаем: на панели промокода поле показывает текст
		// (EM_SETPASSWORDCHAR 0), на панели пароля точки возвращаются.
		u.maskChar, _, _ = procSendMessage.Call(u.edit, emGetPasswordChar, 0, 0)
		procShowWindow.Call(u.edit, swHide)
	}
	if font != 0 {
		setFont(u.edit, font)
	}
	u.setMasked(!v.FieldPlain)
	if v.PasswordClearSeq != u.clearSeq {
		u.clearSeq = v.PasswordClearSeq
		setWindowText(u.edit, "")
		if u.onEdit != nil {
			u.onEdit("")
		}
		if (v.Panel == PanelPassword || v.Panel == PanelPromo) && v.PasswordEnabled {
			procSetFocus.Call(u.edit)
		}
	}
	f := u.lay.Field
	if f == (Rect{}) {
		procShowWindow.Call(u.edit, swHide)
		return
	}
	pad := u.lay.Border + Scaled(lockEditPadPx, u.dpi)
	h := measureHeight(hdc, font, "Ag", 1000) + Scaled(2, u.dpi)
	h = min(h, f.Bottom-f.Top-2*u.lay.Border)
	mid := (f.Top + f.Bottom) / 2
	moveWindow(u.edit, rect{f.Left + pad, mid - h/2, f.Right - pad, mid - h/2 + h})
	enable := uintptr(0)
	if v.PasswordEnabled {
		enable = 1
	}
	procEnableWindow.Call(u.edit, enable)
	procShowWindow.Call(u.edit, swShow)
	procInvalidateRect.Call(u.edit, 0, 1)
}

// setMasked прячет набранное точками (пароль) или показывает текст (промокод). Меняет поле только
// при смене режима: EM_SETPASSWORDCHAR перерисовывает поле.
func (u *lockUI) setMasked(masked bool) {
	if u.edit == 0 || u.masked == masked && u.maskSet {
		return
	}
	ch := uintptr(0)
	if masked {
		ch = u.maskChar
		if ch == 0 {
			ch = '●'
		}
	}
	procSendMessage.Call(u.edit, emSetPasswordChar, ch, 0)
	invalidate(u.edit)
	u.masked, u.maskSet = masked, true
}

// paint рисует невалидный прямоугольник rc полосами по lockStripRows строк: полоса — во временный DIB
// (фон, панели, стикеры, тексты), BitBlt в окно, DIB освобождается. Кнопки и поле рисуют себя сами
// (WS_CLIPCHILDREN).
func (u *lockUI) paint(hdc uintptr, rc *rect) {
	r := *rc
	w := r.right - r.left
	for top := r.top; top < r.bottom && w > 0; top += lockStripRows {
		h := min(lockStripRows, r.bottom-top)
		d, ok := newLockDIB(w, h)
		if !ok {
			band := rect{r.left, top, r.right, top + h}
			procFillRect.Call(hdc, uintptr(unsafe.Pointer(&band)), u.w.bgBrush)
			continue
		}
		u.renderStrip(d.mem, d.bits, r.left, top, w, h)
		procBitBlt.Call(hdc, uintptr(r.left), uintptr(top), uintptr(w), uintptr(h), d.mem, 0, 0, srcCopy)
		d.free()
	}
}

// paintButton рисует кнопку i в контекст hdc её окна win: DIB размера окна, BitBlt, DIB освобождается.
func (u *lockUI) paintButton(hdc uintptr, i int, win Rect, st LockBtnState) {
	w, h := win.Right-win.Left, win.Bottom-win.Top
	d, ok := newLockDIB(w, h)
	if !ok {
		return
	}
	defer d.free()
	u.renderButton(d.mem, d.bits, i, win, st)
	procBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), d.mem, 0, 0, srcCopy)
}

// animate выводит кадр движущегося стикера на момент now прямо в окно, если номер кадра сменился: один
// блок прямоугольника стикера, остальной экран не перерисовывается.
func (u *lockUI) animate(now time.Time) {
	if u.mv.sprite == nil || u.mv.patch == nil || u.w.hwnd == 0 {
		return
	}
	k := u.movingFrame(u.view, now)
	if k == u.mv.cur || !u.compose(k) {
		return
	}
	hdc, _, _ := procGetDC.Call(u.w.hwnd)
	if hdc == 0 {
		return
	}
	blitBGRA(hdc, u.mv.rc.Left, u.mv.rc.Top, u.mv.side, u.mv.side, u.mv.out)
	procReleaseDC.Call(u.w.hwnd, hdc)
}

// handle разбирает сообщения окна, которые само окно не разбирает.
func (u *lockUI) handle(msg uint32, wParam, lParam uintptr) (uintptr, bool) {
	switch msg {
	case wmCommand:
		id, code := int(wParam&0xFFFF), int((wParam>>16)&0xFFFF)
		switch {
		case id == idEdit && code == enChange:
			if u.onEdit != nil {
				u.onEdit(windowText(u.edit))
			}
			return 0, true
		case id >= idButtonBase && id < idButtonBase+64 && code == bnClicked:
			// Нажатие обрабатывается следующим сообщением: пока кнопка ещё внутри своего
			// обработчика щелчка, перестраивать окно и удалять её нельзя.
			procPostMessage.Call(u.w.hwnd, wmAppPress, uintptr(id-idButtonBase), 0)
			return 0, true
		}
	case wmAppPress:
		if u.onPress != nil {
			u.onPress(Button(wParam))
		}
		return 0, true
	case wmAppStickerReady:
		u.spriteReady()
		return 0, true
	case wmDrawItem:
		di := ptrTo[drawItemStruct](lParam)
		b := Button(int(di.ctlID) - idButtonBase)
		i, ok := u.index[b]
		if !ok || i >= len(u.lay.Buttons) || i >= len(u.content.Buttons()) {
			return 0, false
		}
		// Рамка фокуса — всегда при ODS_FOCUS, даже с ODS_NOFOCUSRECT (П2, П14): белая рамка кнопки.
		st := LockBtnState{Pressed: di.itemState&odsSelected != 0, Focused: di.itemState&odsFocus != 0,
			Disabled: di.itemState&odsDisabled != 0 || !u.content.Buttons()[i].View.Enabled}
		u.paintButton(di.hdc, i, LockButtonWindow(u.dpi, u.lay.Buttons[i].Rect), st)
		return 1, true
	case wmCtlColorEdit, wmCtlColorStatic:
		if lParam != u.edit || u.edit == 0 {
			return 0, false
		}
		color := lockFieldInkRef
		if !u.view.PasswordEnabled {
			color = lockFieldDimRef
		}
		procSetTextColor.Call(wParam, color)
		procSetBkColor.Call(wParam, lockFieldRef)
		return u.whiteBrush, true
	case wmDisplayChange:
		u.w.FitVirtualScreen()
		return 0, true
	case wmSize:
		u.layout()
		return 0, false
	}
	return 0, false
}

// passwordText возвращает то, что набрано в поле пароля.
func (u *lockUI) passwordText() string {
	if u.edit == 0 {
		return ""
	}
	return windowText(u.edit)
}

// setPasswordText записывает текст в поле (TestGuard type): так же, как ввод с клавиатуры, это
// вызывает EN_CHANGE.
func (u *lockUI) setPasswordText(s string) {
	if u.edit != 0 {
		setWindowText(u.edit, s)
	}
}

// buttonHandle возвращает ручку кнопки, если она сейчас на экране.
func (u *lockUI) buttonHandle(b Button) uintptr { return u.buttons[b] }

// focusedButton возвращает кнопку, у которой сейчас фокус; ButtonNone, если фокус не на кнопке.
func (u *lockUI) focusedButton() Button {
	f, _, _ := procGetFocus.Call()
	if f == 0 {
		return ButtonNone
	}
	for b, h := range u.buttons {
		if h == f {
			return b
		}
	}
	return ButtonNone
}

// mainButton возвращает доступную главную кнопку вида (её нажимает Enter): на панели — кнопку панели, под
// ней выходы (R-9) главными не бывают.
func (u *lockUI) mainButton() Button {
	for _, list := range [][]ButtonView{u.view.Choices, u.view.Buttons} {
		for _, b := range list {
			if b.Main && b.Enabled {
				return b.Button
			}
		}
	}
	return ButtonNone
}

// hideSticker: экран снят — спрайты, кадры и заплатки стикеров не держатся (NFR-5), кэш кадров промокода
// очищается. Следующий показ экрана перестроится заново (подпись вида сброшена).
func (u *lockUI) hideSticker() {
	u.still, u.stillN, u.stillSide = nil, "", 0
	u.mv = lockMoving{cur: -1}
	ClearStickerCache()
	u.sig = ""
	u.report()
}

// close освобождает шрифты, кисть и стикеры.
func (u *lockUI) close() {
	u.free()
	u.still, u.mv = nil, lockMoving{cur: -1}
	if u.whiteBrush != 0 {
		procDeleteObject.Call(u.whiteBrush)
		u.whiteBrush = 0
	}
}
