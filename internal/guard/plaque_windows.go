//go:build windows

package guard

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Окна «Игрового лобби» стража (ТЗ 8.0 п. 1): плашки про программы и сайты (8.2.4, 8.2.5, D-111; макет
// plaques.py), короткие плашки и «Осталась 1 минута» и табло 30/15/5 минут и «ПОРА ОТДОХНУТЬ» (8.2.2,
// D-127, D-131; макет 0.8.7 plates.py, boards.py). Три окна одного устройства, у каждого свой класс
// (их ищут сценарии приёмки): PCBlockGuardPlaque, PCBlockGuardPlate, PCBlockGuardBoard. В правом нижнем
// углу рабочей области поверх всех окон, без фокуса (WS_EX_NOACTIVATE, MA_NOACTIVATE: игра остаётся в
// фокусе и на весь экран). Окно со слоем прозрачности, как «Сообщение от родителя» (note_windows.go):
// основу (тень, панель, кнопки, плитки, значок раздела, крестик) рисует чистый Go прямо в DIB окна
// (RenderLobbyInto), текст — шрифт системы в тот же DIB (заголовки, отсчёт и цифры жирностью 900 с
// обводкой #0B1D5C и тенью вниз: шрифт со сглаживанием, выведенный кольцом сдвигов, — путь GDI не
// сглаживается), непрозрачность пикселям текста возвращает PlaqueFixTextAlpha; кадр уходит на экран
// UpdateLayeredWindow. Вне панели и тени пиксели прозрачны: щелчки проходят к окнам под плашкой.
// Кадр стикера (30 в секунду по кругу, пока окно видно и анимации Windows включены; выключены —
// первый кадр, тикер не запускается, PL-89) кладётся поверх заплатки основы только в прямоугольник
// стикера и выводится UpdateLayeredWindowIndirect с prcDirty. Спрайт — номерами палитры (NoteSprite),
// разбирается в своей горутине; при скрытии окна спрайт, кадр и буферы освобождаются (NFR-5). Что
// показать и когда убрать, решает Model (LobbyOf — что нарисовать); окно рисует и сообщает нажатия.

const (
	wmMouseMove    = 0x0200
	wmLButtonDown  = 0x0201
	wmLButtonUp    = 0x0202
	wmMouseLeave   = 0x02A3
	tmeLeave       = 0x00000002
	wmPlaquePress  = wmApp + 33 // нажатие кнопки плашки разбирается не внутри сообщения мыши
	wmPlaqueSprite = wmApp + 34 // спрайт стикера плашки разобран в своей горутине

	dtLeft        = 0x0000
	dtEndEllipsis = 0x8000

	classPlaque = "PCBlockGuardPlaque" // плашки про программы и сайты
	classPlate  = "PCBlockGuardPlate"  // короткие плашки и «Осталась 1 минута»
	classBoard  = "PCBlockGuardBoard"  // табло 30/15/5 минут и «ПОРА ОТДОХНУТЬ»
)

var (
	// lobbyWins — окна «Лобби» по hwnd (только поток окон).
	lobbyWins     = map[uintptr]*plaqueWindow{}
	plaqueProcPtr uintptr

	procTrackMouseEvent = user32.NewProc("TrackMouseEvent")
	procSetCapture      = user32.NewProc("SetCapture")
	procReleaseCapture  = user32.NewProc("ReleaseCapture")
)

func init() { plaqueProcPtr = windows.NewCallback(plaqueProc) }

type trackMouseEvent struct {
	size, flags uint32
	hwnd        uintptr
	hover       uint32
}

type plaqueWindow struct {
	hwnd, hInst uintptr
	dpi         int
	fonts       map[[2]int]uintptr // шрифт по размеру при 96 dpi и жирности
	onPress     func(Button)
	// onShown — что окно вывело: стикер ("" — без) и кадр (Controller.SetPlaqueShown, тестовый режим).
	onShown func(sticker string, frame int)

	key     string
	view    WarningView
	content LobbyContent
	sticker string // стикер, который окно рисует ("" — спрайт не разобрался)
	visible bool
	geom    rect
	lay     PlaqueLayout

	hover, down Button // под мышью и нажатая: кнопка содержимого или ButtonNone
	tracking    bool

	memDC, dib, oldBmp uintptr
	bits               []byte
	dibW, dibH         int32
	patch              []byte // основа под стикером (PlaquePatch)

	sprite  *NoteSprite
	pending string
	failed  string
	cur     int
	anim    *stickerAnim
	inbox   noteSpriteInbox
}

// newPlaqueWindow — окно плашек про программы и сайты.
func newPlaqueWindow(onPress func(Button)) (*plaqueWindow, error) {
	return newLobbyWindow(classPlaque, onPress)
}

// newPlateWindow — окно коротких плашек и плашки «Осталась 1 минута».
func newPlateWindow(onPress func(Button)) (*plaqueWindow, error) {
	return newLobbyWindow(classPlate, onPress)
}

// newBoardWindow — окно табло 30/15/5 минут и «ПОРА ОТДОХНУТЬ».
func newBoardWindow(onPress func(Button)) (*plaqueWindow, error) {
	return newLobbyWindow(classBoard, onPress)
}

func newLobbyWindow(class string, onPress func(Button)) (*plaqueWindow, error) {
	hInst, _, _ := procGetModuleHandle.Call(0)
	if onPress == nil {
		onPress = func(Button) {}
	}
	p := &plaqueWindow{hInst: hInst, dpi: systemDPI(), onPress: onPress, fonts: map[[2]int]uintptr{}, cur: -1,
		hover: ButtonNone, down: ButtonNone, onShown: func(string, int) {}}
	cls, err := registerPlainClass(class, plaqueProcPtr, hInst, 0)
	if err != nil {
		return nil, fmt.Errorf("RegisterClassEx(%s): %w", class, err)
	}
	hwnd, _, err := procCreateWindowEx.Call(
		wsExTopmost|wsExToolWin|wsExNoActivate|wsExLayered,
		uintptr(unsafe.Pointer(cls)),
		uintptr(unsafe.Pointer(utf16("PC Block"))),
		wsPopup,
		0, 0, 10, 10,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return nil, fmt.Errorf("CreateWindowEx(%s): %w", class, err)
	}
	p.hwnd = hwnd
	lobbyWins[hwnd] = p
	return p, nil
}

// font — шрифт размера px (при 96 dpi) и жирности weight, сглаженный без ClearType (на слое с
// прозрачностью ClearType даёт цветную кайму); создаётся один раз.
func (p *plaqueWindow) font(px, weight int) uintptr {
	k := [2]int{px, weight}
	if f, ok := p.fonts[k]; ok {
		return f
	}
	f, _, _ := procCreateFont.Call(
		uintptr(-Scaled(px, p.dpi)), 0, 0, 0, uintptr(weight), 0, 0, 0,
		defaultCharset, 0, 0, antialiasedQuality, 0,
		uintptr(unsafe.Pointer(utf16("Segoe UI"))),
	)
	p.fonts[k] = f
	return f
}

// lobbyKey — подпись содержимого для сравнения кадров: номер, тексты, цифры, стикер и кнопки.
func lobbyKey(id int, c LobbyContent, sticker string) string {
	k := fmt.Sprintf("%d\x00%d\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s:%s:%s\x00%x\x00%x\x00%s\x00%d",
		id, c.Shape, c.Title, c.Text, c.Count, c.Hint, c.Tag, c.Hours, c.Minutes, c.Seconds, c.Accent, c.DigitRGB, sticker, c.Close)
	for _, b := range append([]ButtonView{c.Ask}, c.Btns...) {
		k += fmt.Sprintf("\x00%d:%s:%t", b.Button, b.Label, b.Enabled)
	}
	return k
}

// apply показывает плашку w или прячет окно (nil).
func (p *plaqueWindow) apply(w *WarningView) {
	if w == nil {
		p.hide()
		return
	}
	p.view = *w
	c := LobbyOf(w)
	sticker := w.Sticker
	if sticker == p.failed {
		sticker = ""
	}
	p.wantSprite(sticker)
	key := lobbyKey(w.ID, c, sticker)
	if key == p.key && p.visible {
		p.step() // анимации Windows могли выключиться: стикер встаёт на первый кадр
		p.syncAnim()
		p.raise()
		return
	}
	textChanged := c.Title != p.content.Title || c.Text != p.content.Text || !p.visible
	p.key, p.content, p.sticker = key, c, sticker
	if textChanged {
		// Заголовок окна — заголовок и текст плашки: его читает экранный диктор (доступность). Цифры табло
		// и отсчёт меняются каждую секунду — их диктору не повторять.
		setWindowText(p.hwnd, strings.TrimSuffix(c.Title+": "+c.Text, ": "))
	}
	if !p.visible || !p.has(p.hover) {
		p.hover, p.down = ButtonNone, ButtonNone
	}
	p.layout()
	if !p.paintAll(true) {
		p.key = "" // буфер рисунка не создан: следующий кадр стража попробует снова
		return
	}
	procSetWindowPos.Call(p.hwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpShowWindow)
	p.syncAnim()
}

// Visible: окно показано.
func (p *plaqueWindow) Visible() bool { return p.visible }

// has: кнопка b есть в содержимом и доступна (ButtonNone — нет).
func (p *plaqueWindow) has(b Button) bool {
	c := p.content
	switch {
	case b == ButtonNone:
		return false
	case b == c.Close:
		return true
	case b == c.Ask.Button:
		return c.Ask.Enabled
	}
	for _, v := range c.Btns {
		if v.Button == b {
			return v.Enabled
		}
	}
	return false
}

// raise держит плашку над полноэкранной игрой без активации.
func (p *plaqueWindow) raise() {
	if p.visible {
		procSetWindowPos.Call(p.hwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpShowWindow)
	}
}

// hide прячет плашку и освобождает спрайт, кадр и буферы (NFR-5).
func (p *plaqueWindow) hide() {
	if !p.visible {
		return
	}
	p.visible, p.key = false, ""
	p.hover, p.down = ButtonNone, ButtonNone
	p.stopAnim()
	procShowWindow.Call(p.hwnd, swHide)
	p.freeSurface()
	p.sprite, p.cur = nil, -1
	p.onShown("", 0)
}

// layout раскладывает окно (FitLobby) тем шрифтом, которым оно рисуется, в правом нижнем углу.
func (p *plaqueWindow) layout() {
	wa := workArea()
	hdc, _, _ := procGetDC.Call(p.hwnd)
	measure := func(px, weight int, w int32, s string) (int32, int32) {
		return measureSize(hdc, p.font(px, weight), s, w)
	}
	l, place := FitLobby(p.dpi, Rect{Left: wa.left, Top: wa.top, Right: wa.right, Bottom: wa.bottom}, p.content, measure)
	procReleaseDC.Call(p.hwnd, hdc)
	p.lay, p.geom, p.visible = l, toRect(place), true
}

// ensureSurface держит DIB секцию 32 бита размера окна (строки сверху вниз) в своём DC.
func (p *plaqueWindow) ensureSurface(w, h int32) bool {
	if p.dib != 0 && p.dibW == w && p.dibH == h {
		return true
	}
	p.freeSurface()
	if w <= 0 || h <= 0 {
		return false
	}
	screen, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, screen)
	mem, _, _ := procCreateCompatibleDC.Call(screen)
	if mem == 0 {
		return false
	}
	bi := dibHeader{width: w, height: -h, planes: 1, bitCount: 32}
	bi.size = uint32(unsafe.Sizeof(bi))
	var ptr uintptr
	dib, _, _ := procCreateDIBSection.Call(mem, uintptr(unsafe.Pointer(&bi)), dibRGB, uintptr(unsafe.Pointer(&ptr)), 0, 0)
	if dib == 0 || ptr == 0 {
		procDeleteDC.Call(mem)
		return false
	}
	old, _, _ := procSelectObject.Call(mem, dib)
	p.memDC, p.dib, p.oldBmp, p.dibW, p.dibH = mem, dib, old, w, h
	p.bits = unsafe.Slice(ptrTo[byte](ptr), int(w)*int(h)*4)
	return true
}

// freeSurface освобождает DIB секцию, её DC и заплатку основы.
func (p *plaqueWindow) freeSurface() {
	if p.memDC != 0 {
		procSelectObject.Call(p.memDC, p.oldBmp)
		procDeleteObject.Call(p.dib)
		procDeleteDC.Call(p.memDC)
	}
	p.memDC, p.dib, p.oldBmp, p.bits, p.dibW, p.dibH = 0, 0, 0, nil, 0, 0
	p.patch = nil
}

// buildBase рисует основу прямо в DIB, поверх — текст шрифтом системы, возвращает непрозрачность
// пикселям текста и запоминает основу под стикером.
func (p *plaqueWindow) buildBase() bool {
	l := p.lay
	if !p.ensureSurface(l.W, l.H) {
		return false
	}
	if !RenderLobbyInto(p.bits, l, p.content.Tag, p.hot()) {
		return false
	}
	p.drawTexts()
	procGdiFlush.Call() // текст лёг в пиксели до чтения их из Go
	PlaqueFixTextAlpha(p.bits, l, p.dpi)
	p.patch = PlaquePatch(p.bits, l)
	return p.patch != nil
}

// hot — что подсветить: кнопка под мышью или нажатая.
func (p *plaqueWindow) hot() LobbyHot {
	on := func(b Button) bool { return b != ButtonNone && (p.hover == b || p.down == b) }
	h := LobbyHot{Btn: on(p.content.Ask.Button), Close: on(p.content.Close), Btns: -1}
	for i, b := range p.content.Btns {
		if on(b.Button) {
			h.Btns = i
		}
	}
	return h
}

// outlined пишет s шрифтом px жирности 900 цветом fill с обводкой #0B1D5C толщиной stroke (видна снаружи
// половина, как -webkit-text-stroke с paint-order) и тенью drop вниз — кольцом сдвигов того же
// сглаженного текста; flags — выравнивание DrawText (0 — с переносом по словам, слева).
func (p *plaqueWindow) outlined(s string, r Rect, px int, fill uint32, stroke, drop float64, flags uintptr) {
	hdc := p.memDC
	f := p.font(px, 900)
	ring := math.Max(1, stroke/2*float64(p.dpi)/96)
	dy := int32(math.Round(drop * float64(p.dpi) / 96))
	ink := noteColorRef(PlaqueInkRGB)
	draw := func(rc rect, color uintptr) {
		if flags == 0 {
			drawWrapped(hdc, f, color, s, rc, 0)
			return
		}
		old, _, _ := procSelectObject.Call(hdc, f)
		procSetTextColor.Call(hdc, color)
		procDrawText.Call(hdc, uintptr(unsafe.Pointer(utf16(s))), ^uintptr(0), uintptr(unsafe.Pointer(&rc)), flags|dtNoPrefix)
		procSelectObject.Call(hdc, old)
	}
	for _, d := range []int32{dy, 0} {
		for i := 0; i < 12; i++ {
			a := float64(i) * math.Pi / 6
			dx, ddy := int32(math.Round(ring*math.Cos(a))), int32(math.Round(ring*math.Sin(a)))
			rc := toRect(r)
			rc.left, rc.right, rc.top, rc.bottom = rc.left+dx, rc.right+dx, rc.top+ddy+d, rc.bottom+ddy+d
			draw(rc, ink)
		}
	}
	draw(toRect(r), noteColorRef(fill))
}

// centered пишет s одной строкой по центру r шрифтом px жирности weight цветом c.
func (p *plaqueWindow) centered(s string, r Rect, px, weight int, c uint32) {
	hdc := p.memDC
	old, _, _ := procSelectObject.Call(hdc, p.font(px, weight))
	procSetTextColor.Call(hdc, noteColorRef(c))
	rc := toRect(r)
	procDrawText.Call(hdc, uintptr(unsafe.Pointer(utf16(s))), ^uintptr(0), uintptr(unsafe.Pointer(&rc)),
		dtCenter|dtVCenter|dtSingleLine|dtNoPrefix)
	procSelectObject.Call(hdc, old)
}

// drawTexts пишет тексты содержимого (макеты plaques.py, plates.py, boards.py): заголовок цветом вида с
// обводкой 3 и тенью 2, строку #DCE4FF, отсчёт плашки 1 мин белым с обводкой 4, подсказку #C7D4FF,
// подписи кнопок #0B1D5C по центру над нижней полосой, подпись значка раздела белым, цифры плиток цветом
// остатка с обводкой 4, двоеточия и подписи плиток #C7D4FF.
func (p *plaqueWindow) drawTexts() {
	l, c, hdc := p.lay, p.content, p.memDC
	procSetBkMode.Call(hdc, transparent)
	if c.Title != "" {
		p.outlined(c.Title, l.Title, l.TitlePx, c.Accent, 3, 2, 0)
	}
	if c.Text != "" && l.Text != (Rect{}) {
		drawWrapped(hdc, p.font(l.TextPx, 600), noteColorRef(PlaqueTextRGB), c.Text, toRect(l.Text), 0)
	}
	if c.Count != "" && l.Count != (Rect{}) {
		p.outlined(c.Count, l.Count, l.CountPx, LobbyWhiteRGB, 4, 3, dtLeft|dtSingleLine)
	}
	if c.Hint != "" && l.Hint != (Rect{}) {
		drawWrapped(hdc, p.font(l.HintPx, 600), noteColorRef(LobbyHintRGB), c.Hint, toRect(l.Hint), 0)
	}
	btn := func(label string, r Rect) {
		r.Bottom -= l.BtnStrip / 2 // подпись над нижней полосой, как на макете
		p.centered(label, r, l.BtnPx, 900, PlaqueInkRGB)
	}
	if c.Ask.Button != ButtonNone && l.Btn != (Rect{}) {
		btn(c.Ask.Label, l.Btn)
	}
	for i := 0; i < l.NBtns && i < len(c.Btns); i++ {
		btn(c.Btns[i].Label, l.Btns[i])
	}
	if label, _, ok := lobbyTag(c.Tag); ok && l.TagText != (Rect{}) {
		old, _, _ := procSelectObject.Call(hdc, p.font(l.TagPx, 800))
		procSetTextColor.Call(hdc, noteColorRef(LobbyWhiteRGB))
		rc := toRect(l.TagText)
		procDrawText.Call(hdc, uintptr(unsafe.Pointer(utf16(label))), ^uintptr(0), uintptr(unsafe.Pointer(&rc)),
			dtLeft|dtVCenter|dtSingleLine|dtNoPrefix|dtEndEllipsis)
		procSelectObject.Call(hdc, old)
	}
	if l.Tiles[0] != (Rect{}) {
		digits := c.Hours + c.Minutes + c.Seconds
		for i, r := range l.Tiles {
			if i < len(digits) {
				p.outlined(digits[i:i+1], r, l.DigitPx, c.DigitRGB, 4, 2, dtCenter|dtVCenter|dtSingleLine)
			}
		}
		for _, r := range l.Colons {
			p.outlined(":", r, l.ColonPx, LobbyHintRGB, 3, 2, dtCenter|dtVCenter|dtSingleLine)
		}
		for i, r := range l.TileLabels {
			p.centered(boardTileLabels[i], r, l.LabelPx, 700, LobbyHintRGB)
		}
	}
}

// putFrame кладёт кадр k стикера поверх заплатки основы; false — стикера нет (спрайт не разобран).
func (p *plaqueWindow) putFrame(k int) bool {
	s, l := p.sprite, p.lay
	side := int(l.Sticker.Right - l.Sticker.Left)
	if s == nil || p.sticker == "" || s.Sticker != p.sticker || side <= 0 || p.patch == nil {
		return false
	}
	if !PlaqueStickerOver(p.bits, p.patch, l, s.FrameBGRA(k, side), side) {
		return false
	}
	p.cur = k
	p.onShown(p.sticker, k)
	return true
}

// paintAll собирает плашку целиком и выводит её; move — окно встаёт на место раскладки.
func (p *plaqueWindow) paintAll(move bool) bool {
	if !p.buildBase() {
		return false
	}
	p.cur = -1
	if !p.putFrame(PlaqueStickerFrame(&p.view, time.Now())) {
		p.onShown("", 0)
	}
	var at *layerPoint
	if move {
		at = &layerPoint{p.geom.left, p.geom.top}
	}
	p.update(at)
	return true
}

// update выводит DIB окна целиком (at != nil — и ставит окно в эту точку экрана).
func (p *plaqueWindow) update(at *layerPoint) {
	size := layerSize{p.dibW, p.dibH}
	src := layerPoint{}
	blend := layerBlend{op: acSrcOver, alpha: 255, format: acSrcAlpha}
	screen, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, screen)
	procUpdateLayeredWindow.Call(p.hwnd, screen, uintptr(unsafe.Pointer(at)), uintptr(unsafe.Pointer(&size)),
		p.memDC, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha)
}

// updateSticker выводит только прямоугольник стикера (prcDirty); не вышло — окно целиком.
func (p *plaqueWindow) updateSticker() {
	s := p.lay.Sticker
	dirty := rect{max(s.Left, 0), max(s.Top, 0), min(s.Right, p.dibW), min(s.Bottom, p.dibH)}
	size := layerSize{p.dibW, p.dibH}
	src := layerPoint{}
	blend := layerBlend{op: acSrcOver, alpha: 255, format: acSrcAlpha}
	info := layerInfo{hdcSrc: p.memDC, psize: &size, pptSrc: &src, pblend: &blend, flags: ulwAlpha, dirty: &dirty}
	info.size = uint32(unsafe.Sizeof(info))
	if r, _, _ := procUpdateLayeredWindowIndirect.Call(p.hwnd, uintptr(unsafe.Pointer(&info))); r == 0 {
		p.update(nil)
	}
}

// step выводит кадр стикера на сейчас, если он сменился.
func (p *plaqueWindow) step() {
	if !p.visible || p.sprite == nil || p.memDC == 0 {
		return
	}
	k := PlaqueStickerFrame(&p.view, time.Now())
	if k == p.cur {
		return
	}
	if p.putFrame(k) {
		p.updateSticker()
	}
}

// repaint пересобирает основу (подсветка кнопки или крестика сменилась) и выводит окно на месте.
func (p *plaqueWindow) repaint() {
	if p.visible {
		p.paintAll(false)
	}
}

// syncAnim держит шаг кадров, только пока плашка видна, спрайт есть и анимации Windows включены.
func (p *plaqueWindow) syncAnim() {
	want := p.visible && p.sticker != "" && p.sprite != nil && !p.view.Still && p.view.Frames > 1
	if want == (p.anim != nil) {
		return
	}
	if want {
		p.anim = startStickerAnim(p.hwnd)
	} else {
		p.stopAnim()
	}
}

func (p *plaqueWindow) stopAnim() {
	if p.anim != nil {
		p.anim.close()
		p.anim = nil
	}
}

// wantSprite готовит спрайт стикера в своей горутине (поток окон с перехватом клавиш не ждёт);
// готовность приходит окну сообщением wmPlaqueSprite. "" — спрайт не нужен и отпускается.
func (p *plaqueWindow) wantSprite(sticker string) {
	if sticker == "" {
		p.sprite = nil
		return
	}
	if (p.sprite != nil && p.sprite.Sticker == sticker) || p.pending == sticker {
		return
	}
	p.pending = sticker
	hwnd := p.hwnd
	go safely(func() {
		s, err := LoadNoteSprite(sticker)
		if err != nil {
			s = nil
		}
		p.inbox.put(sticker, s)
		procPostMessage.Call(hwnd, wmPlaqueSprite, 0, 0)
	})
}

// spriteReady забирает разобранные спрайты: свой — кадр на экран и шаг кадров; чужие выбрасываются;
// разбор не удался — плашка без стикера (место под ним остаётся панелью).
func (p *plaqueWindow) spriteReady() {
	want := ""
	if p.visible {
		want = p.sticker
	}
	sprite, found, pending := p.inbox.take(want, p.pending)
	p.pending = pending
	if !found {
		return
	}
	if sprite == nil {
		p.failed = want
		p.key = ""
		v := p.view
		p.apply(&v)
		return
	}
	p.sprite = sprite
	p.cur = -1
	if p.putFrame(PlaqueStickerFrame(&p.view, time.Now())) {
		p.updateSticker()
	}
	p.syncAnim()
}

// hit — кнопка под точкой lParam (клиентские координаты): крестик, «Попросить сейчас», кнопка плашки
// 1 мин или ButtonNone (прозрачные места, панель, недоступная кнопка).
func (p *plaqueWindow) hit(lParam uintptr) Button {
	x, y := int32(int16(lParam&0xFFFF)), int32(int16(lParam>>16&0xFFFF))
	c := p.content
	var b Button = ButtonNone
	switch h := p.lay.Hit(x, y); {
	case h == ButtonPlateClose && c.Close != ButtonNone:
		b = c.Close
	case h == ButtonAskNow:
		b = c.Ask.Button
	default:
		if i := p.lay.HitBtn(x, y); i >= 0 && i < len(c.Btns) {
			b = c.Btns[i].Button
		}
	}
	if !p.has(b) {
		return ButtonNone
	}
	return b
}

// rectOf — место кнопки b в раскладке; false — кнопки нет.
func (p *plaqueWindow) rectOf(b Button) (Rect, bool) {
	c, l := p.content, p.lay
	switch {
	case b == ButtonNone || !p.has(b):
		return Rect{}, false
	case b == c.Close && l.Close != (Rect{}):
		return l.Close, true
	case b == c.Ask.Button && l.Btn != (Rect{}):
		return l.Btn, true
	}
	for i, v := range c.Btns {
		if v.Button == b && i < l.NBtns {
			return l.Btns[i], true
		}
	}
	return Rect{}, false
}

// click нажимает кнопку b мышью тем же путём, что человек (тестовый режим, TestGuard click):
// WM_LBUTTONDOWN и WM_LBUTTONUP в её центре. Кнопки нет на плашке — false.
func (p *plaqueWindow) click(b Button) bool {
	if !p.visible {
		return false
	}
	r, ok := p.rectOf(b)
	if !ok {
		return false
	}
	x, y := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	lp := uintptr(uint32(y)<<16 | uint32(x)&0xFFFF)
	procSendMessage.Call(p.hwnd, wmLButtonDown, 1, lp)
	procSendMessage.Call(p.hwnd, wmLButtonUp, 0, lp)
	return true
}

func (p *plaqueWindow) close() {
	p.stopAnim()
	if p.hwnd != 0 {
		delete(lobbyWins, p.hwnd)
		procDestroyWindow.Call(p.hwnd)
		p.hwnd = 0
	}
	p.visible = false
	p.freeSurface()
	p.sprite = nil
	for _, f := range p.fonts {
		procDeleteObject.Call(f)
	}
	p.fonts = map[[2]int]uintptr{}
}

func plaqueProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	if p := lobbyWins[hwnd]; p != nil {
		switch uint32(msg) {
		case wmMouseActivate:
			return maNoActivate // щелчок не забирает фокус у игры
		case wmMouseMove:
			if !p.tracking {
				tme := trackMouseEvent{flags: tmeLeave, hwnd: hwnd}
				tme.size = uint32(unsafe.Sizeof(tme))
				procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
				p.tracking = true
			}
			if h := p.hit(lParam); h != p.hover {
				p.hover = h
				p.repaint()
			}
			return 0
		case wmMouseLeave:
			p.tracking = false
			if p.hover != ButtonNone {
				p.hover = ButtonNone
				p.repaint()
			}
			return 0
		case wmLButtonDown:
			if h := p.hit(lParam); h != ButtonNone {
				procSetCapture.Call(hwnd)
				p.down = h
				p.repaint()
			}
			return 0
		case wmLButtonUp:
			procReleaseCapture.Call()
			was := p.down
			p.down = ButtonNone
			if was != ButtonNone {
				p.repaint()
			}
			if was != ButtonNone && p.hit(lParam) == was {
				procPostMessage.Call(hwnd, wmPlaquePress, uintptr(was), 0)
			}
			return 0
		case wmPlaquePress:
			p.onPress(Button(wParam))
			return 0
		case wmAppStickerFrame:
			if p.anim != nil {
				p.anim.handled()
				safely(p.step)
			}
			return 0
		case wmPlaqueSprite:
			safely(p.spriteReady)
			return 0
		}
	}
	r, _, _ := procDefWindowProc.Call(hwnd, msg, wParam, lParam)
	return r
}
