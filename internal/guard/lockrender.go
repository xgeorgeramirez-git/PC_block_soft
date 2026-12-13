package guard

import "math"

// Рисунок экрана блокировки и экрана перерыва в стиле «Игрового лобби» (FB-53, D-133; макет — plans/design-0.8.8/
// lock.py, токены — plans/design-0.8.4/kit.py, «Размеры» плана 0.8.8) без текста и без кнопок: радиальный фон,
// талисман, чипы со значками, панель с полем, плитки перерыва, сообщение родителя. Кнопки — дочерние окна
// BUTTON (R-2): их рисует RenderLockButton в окно кнопки поверх того же фона. Тексты пишет окно шрифтом системы
// по LockTexts и LockButtonText.
//
// Рисунок идёт в любой прямоугольник окна (полоса WM_PAINT ≤ 128 строк, окно кнопки, заплатка под стикером):
// каждый пиксель считается от координат окна, поэтому прямоугольник совпадает с тем же местом полного рисунка
// байт в байт (Review Focus 7, TestLockRenderStripsMatchFull) — на стыках полос швов нет. Формы — те же
// помощники, что у плашек (noteFillRound, plaqueInsetBand): прямоугольники сдвигаются на целые пиксели, а
// расстояния до контура считаются от центров пикселей разностью целых и половин — точно при любом сдвиге.
// Память — только буфер вызывающего (NFR-5).

// Цвета экрана, 0xRRGGBB («Размеры» плана 0.8.8).
const (
	LockBgInnerRGB  = 0x4A86FF // фон: центр эллипса
	LockBgMidRGB    = 0x2A5CE0 // 45 %
	LockBgOuterRGB  = 0x15318C // край эллипса и всё вне основного монитора
	LockPanelRGB    = 0x132C8A // чип, панель, сообщение родителя
	LockPanelHiRGB  = 0x3A5DD6 // их блик сверху
	LockFieldRGB    = 0xFFFFFF // поле ввода
	LockFieldErrRGB = 0xD9442A // рамка поля при ошибке
	LockFieldHiRGB  = 0xC9D6FF // блик поля сверху внутрь
	LockGoodRGB     = 0x9FF0C4 // «Можно снова в …», удача промокода
	LockBadRGB      = 0xFFB199 // ошибка, сообщение действия, неудача промокода
	LockSoftRGB     = 0xC7D4FF // подписи плиток, двоеточия, пояснение кнопки
	LockTextRGB     = 0xDCE4FF // пояснение причины, подсказка
	LockWhiteRGB    = 0xFFFFFF
)

// lockBgStop — где средний стоп радиального фона (45 %).
const lockBgStop = 0.45

// lockToneColors — цвета кнопки тона (kit.py BTN): верх градиента, с 55 % высоты, нижняя полоса, подпись.
type lockToneColors struct{ top, mid, low, text uint32 }

var lockTones = [...]lockToneColors{
	LockGold:  {0xFFE066, 0xFFB800, 0xD98200, PlaqueInkRGB},
	LockGreen: {0x7CF29B, 0x2FCB5C, 0x1C9440, PlaqueInkRGB},
	LockBlue:  {0x7FB6FF, 0x3D86FF, 0x225FD1, LockWhiteRGB},
	LockCoral: {0xFFA48A, 0xFF6A4A, 0xD9442A, LockWhiteRGB},
	LockNavy:  {0x3552B8, 0x22388F, 0x152A70, LockWhiteRGB},
}

// lockToneOf — цвета тона; неизвестный — тёмно-синий.
func lockToneOf(t LockTone) lockToneColors {
	if t >= 0 && int(t) < len(lockTones) {
		return lockTones[t]
	}
	return lockTones[LockNavy]
}

// lockCanvas — буфер w×h, левый верхний угол которого — точка (ox, oy) окна.
type lockCanvas struct {
	buf          []byte
	w, h, ox, oy int32
}

// loc — прямоугольник окна r в координатах буфера.
func (cv lockCanvas) loc(r Rect) Rect {
	return Rect{Left: r.Left - cv.ox, Top: r.Top - cv.oy, Right: r.Right - cv.ox, Bottom: r.Bottom - cv.oy}
}

// misses — прямоугольник r (с запасом pad) не задевает буфер.
func (cv lockCanvas) misses(r Rect, pad int32) bool {
	return r.Right+pad <= cv.ox || r.Left-pad >= cv.ox+cv.w || r.Bottom+pad <= cv.oy || r.Top-pad >= cv.oy+cv.h
}

// fill — noteFillRound байт в байт, но быстрее: в строке расстояние до контура считается только у краёв, до
// первого пикселя целиком внутри (форма выпуклая — дальше до такого же пикселя справа все внутри), середина
// строки кладётся цветом сразу (noteBlend с покрытием 1 даёт ровно цвет).
func (cv lockCanvas) fill(r Rect, rad int32, c uint32) {
	if r.Right > r.Left && r.Bottom > r.Top && !cv.misses(r, 2) {
		lr := cv.loc(r)
		cv.rows(lr, rad, lr.Top-1, lr.Bottom+1, func(int32) uint32 { return c })
	}
}

// rows кладёт строки y0…y1-1 скруглённого lr (координаты буфера) цветом color(y) с покрытием по контуру.
func (cv lockCanvas) rows(lr Rect, rad, y0, y1 int32, color func(y int32) uint32) {
	x0, x1 := max(lr.Left-1, 0), min(lr.Right+1, cv.w)
	y0, y1 = max(y0, 0), min(y1, cv.h)
	frad := float64(rad)
	for y := y0; y < y1; y++ {
		c := color(y)
		py := float64(y) + 0.5
		row := y * cv.w * 4
		in := int32(-1)
		for x := x0; x < x1; x++ {
			cov := noteCover(noteSDF(float64(x)+0.5, py, lr, frad))
			if cov >= 1 {
				in = x
				break
			}
			if cov > 0 {
				noteBlend(cv.buf, int(row+x*4), c, cov)
			}
		}
		if in < 0 {
			continue
		}
		last := in
		for x := x1 - 1; x > in; x-- {
			cov := noteCover(noteSDF(float64(x)+0.5, py, lr, frad))
			if cov >= 1 {
				last = x
				break
			}
			if cov > 0 {
				noteBlend(cv.buf, int(row+x*4), c, cov)
			}
		}
		b0, b1, b2 := byte(c), byte(c>>8), byte(c>>16)
		for x := in; x <= last; x++ {
			i := row + x*4
			cv.buf[i], cv.buf[i+1], cv.buf[i+2], cv.buf[i+3] = b0, b1, b2, 255
		}
	}
}

// band — полоса внутри скруглённого r (plaqueInsetBand байт в байт): сверху (band > 0) или снизу (band < 0).
// Обходятся только строки, где полоса не ноль: у краёв на толщину полосы и скругление (сглаженные дуги дают
// след и у противоположных углов); на прямых боках края целые, покрытие там ровно 0 или 1.
func (cv lockCanvas) band(r Rect, rad, band int32, c uint32, a float64) {
	if band == 0 || r.Right <= r.Left || r.Bottom <= r.Top || cv.misses(r, 2) {
		return
	}
	lr := cv.loc(r)
	moved := plaqueShift(lr, band)
	fr := float64(rad)
	cover := func(x, y float64) float64 {
		return noteCover(noteSDF(x, y, lr, fr)) * (1 - noteCover(noteSDF(x, y, moved, fr)))
	}
	reach := rad + max(band, -band) + 2
	top := Rect{Left: lr.Left, Right: lr.Right, Top: lr.Top, Bottom: min(lr.Top+reach, lr.Bottom)}
	bottom := Rect{Left: lr.Left, Right: lr.Right, Top: max(lr.Bottom-reach, top.Bottom), Bottom: lr.Bottom}
	notePaint(cv.buf, cv.w, cv.h, top, c, a, cover)
	notePaint(cv.buf, cv.w, cv.h, bottom, c, a, cover)
}

// card — плашка kit.py panel: тень вниз shadow (0 — без), рамка border INK (или ring), фон bg, блик сверху hi.
func (cv lockCanvas) card(r Rect, rad, border, hi, shadow int32, bg, hiRGB, ring uint32) {
	if r.Right <= r.Left || r.Bottom <= r.Top || cv.misses(r, shadow+2) {
		return
	}
	if shadow > 0 {
		cv.fill(plaqueShift(r, shadow), rad, PlaqueInkRGB)
	}
	cv.fill(r, rad, ring)
	in := plaqueInset(r, border)
	irad := max(0, rad-border)
	cv.fill(in, irad, bg)
	cv.band(in, irad, hi, hiRGB, 1)
}

// badge — значок kit.py badge: рамка INK, цвет rgb, тень снизу (4/36 стороны, чёрный 20 %) и блик сверху
// (белый 40 %), белый глиф стороной glyph по центру.
func (cv lockCanvas) badge(r Rect, rad, border, hi, glyph int32, rgb uint32, name string) {
	if r.Right <= r.Left || cv.misses(r, 2) {
		return
	}
	cv.fill(r, rad, PlaqueInkRGB)
	in := plaqueInset(r, border)
	irad := max(0, rad-border)
	cv.fill(in, irad, rgb)
	side := float64(r.Right - r.Left)
	cv.band(in, irad, -int32(math.Round(side*4/36)), 0x000000, 0.2)
	cv.band(in, irad, hi, 0xFFFFFF, 0.4)
	if glyph <= 0 {
		return
	}
	lr := cv.loc(r)
	lcx, lcy := float64(lr.Left+lr.Right)/2, float64(lr.Top+lr.Bottom)/2
	sc := float64(glyph) / 24
	notePaint(cv.buf, cv.w, cv.h, lr, 0xFFFFFF, 1, func(x, y float64) float64 {
		return noteCover(lobbyGlyphSDF(name, (x-lcx)/sc+12, (y-lcy)/sc+12) * sc)
	})
}

// lockBgColor — цвет радиального фона в доле t радиуса эллипса (kit.py BG).
func lockBgColor(t float64) uint32 {
	switch {
	case t <= 0:
		return LockBgInnerRGB
	case t < lockBgStop:
		return plaqueLerp(LockBgInnerRGB, LockBgMidRGB, t/lockBgStop)
	case t < 1:
		return plaqueLerp(LockBgMidRGB, LockBgOuterRGB, (t-lockBgStop)/(1-lockBgStop))
	}
	return LockBgOuterRGB
}

// background кладёт фон: в области a — радиальный эллипс 90 % × 70 % с центром (50 %, 25 %), вне — #15318C.
func (cv lockCanvas) background(a Rect) {
	aw, ah := float64(a.Right-a.Left), float64(a.Bottom-a.Top)
	cx, cy := float64(a.Left)+aw/2, float64(a.Top)+ah/4
	rx, ry := 0.9*aw, 0.7*ah
	put := func(i int32, c uint32) {
		cv.buf[i], cv.buf[i+1], cv.buf[i+2], cv.buf[i+3] = byte(c), byte(c>>8), byte(c>>16), 255
	}
	for y := int32(0); y < cv.h; y++ {
		wy := cv.oy + y
		row := y * cv.w * 4
		inRow := wy >= a.Top && wy < a.Bottom && rx > 0 && ry > 0
		dy := (float64(wy) + 0.5 - cy) / ry
		for x := int32(0); x < cv.w; x++ {
			wx := cv.ox + x
			if !inRow || wx < a.Left || wx >= a.Right {
				put(row+x*4, LockBgOuterRGB)
				continue
			}
			dx := (float64(wx) + 0.5 - cx) / rx
			put(row+x*4, lockBgColor(math.Sqrt(dx*dx+dy*dy)))
		}
	}
}

// over кладёт кадр frame (BGRA с предумноженной прозрачностью, сторона side) поверх буфера в квадрат r окна
// (та же формула, что StickerStripOver).
func (cv lockCanvas) over(r Rect, side int32, frame []byte) {
	if side <= 0 || len(frame) != int(side)*int(side)*4 || r.Right-r.Left != side || cv.misses(r, 0) {
		return
	}
	lr := cv.loc(r)
	x0, y0, x1, y1 := max(lr.Left, 0), max(lr.Top, 0), min(lr.Right, cv.w), min(lr.Bottom, cv.h)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			f := ((y-lr.Top)*side + (x - lr.Left)) * 4
			rest := 255 - uint32(frame[f+3])
			d := (y*cv.w + x) * 4
			for k := int32(0); k < 3; k++ {
				cv.buf[d+k] = byte(uint32(frame[f+k]) + uint32(cv.buf[d+k])*rest/255)
			}
		}
	}
}

// RenderLockInto рисует фон и всё нарисованное экрана l, c (без текста и без кнопок) в буфер dst ширины dw и
// высоты dh, левый верхний угол которого — точка (ox, oy) окна: полоса, окно кнопки или заплатка. BGRA,
// непрозрачный, строки сверху вниз. still — неподвижный кадр талисмана стороной l.StickerPx (BGRA с
// предумноженной прозрачностью; nil или не той длины — без него). Буфер не той длины не трогается.
func RenderLockInto(dst []byte, dw, dh, ox, oy int32, l LockLayout, c LockContent, still []byte) {
	if dw <= 0 || dh <= 0 || len(dst) != int(dw)*int(dh)*4 {
		return
	}
	cv := lockCanvas{buf: dst, w: dw, h: dh, ox: ox, oy: oy}
	cv.background(l.Area)
	if l.StickerPx > 0 && still != nil {
		cv.over(l.Sticker, l.StickerPx, still)
	}
	for i, ch := range l.Chips {
		cv.card(ch.Panel, l.ChipRadius, l.Border, l.Hi, l.Shadow, LockPanelRGB, LockPanelHiRGB, PlaqueInkRGB)
		if i < len(c.Chips) {
			cv.badge(ch.Badge, l.BadgeRadius, l.Border, l.Hi, l.BadgeGlyph, c.Chips[i].GlyphRGB, c.Chips[i].Glyph)
		}
	}
	if rs := l.Rest; rs != nil {
		for _, t := range rs.Tiles {
			cv.card(t, l.TileRadius, l.Border, l.TileHi, l.TileShadow, LobbyTileRGB, LobbyTileHi, PlaqueInkRGB)
		}
		if rs.MsgPanel != (Rect{}) {
			cv.card(rs.MsgPanel, l.MsgRadius, l.Border, l.Hi, l.Shadow, LockPanelRGB, LockPanelHiRGB, PlaqueInkRGB)
			cv.badge(rs.MsgBadge, l.MsgBadgeRadius, l.Border, l.Hi, l.MsgGlyph, LockMsgRGB, GlyphMsg)
		}
	}
	if l.Panel != (Rect{}) {
		cv.card(l.Panel, l.PanelRadius, l.Border, l.Hi, l.Shadow, LockPanelRGB, LockPanelHiRGB, PlaqueInkRGB)
	}
	if l.Field != (Rect{}) {
		ring := uint32(PlaqueInkRGB)
		if l.FieldError != (Rect{}) {
			ring = LockFieldErrRGB
		}
		cv.card(l.Field, l.FieldRadius, l.Border, l.FieldHi, 0, LockFieldRGB, LockFieldHiRGB, ring)
	}
}

// LockPatch — рисунок экрана под прямоугольником r окна (заплатка под стикером ответа на промокод или стикером
// перерыва): новый буфер BGRA r.W×r.H. Пустой r — пустой срез.
func LockPatch(l LockLayout, c LockContent, r Rect) []byte {
	w, h := r.Right-r.Left, r.Bottom-r.Top
	if w <= 0 || h <= 0 {
		return []byte{}
	}
	buf := make([]byte, int(w)*int(h)*4)
	RenderLockInto(buf, w, h, r.Left, r.Top, l, c, nil)
	return buf
}

// LockStickerOver кладёт в dst (квадрат side×side) заплатку фона patch (LockPatch под стикером) и поверх неё
// кадр frame той же стороны (BGRA с предумноженной прозрачностью, NoteSprite.FrameBGRA). Заплатка не
// меняется: её хватает на все кадры. false — длины не те.
func LockStickerOver(dst, patch []byte, side int32, frame []byte) bool {
	n := int(side) * int(side) * 4
	if side <= 0 || len(dst) != n || len(patch) != n || len(frame) != n {
		return false
	}
	copy(dst, patch)
	lockCanvas{buf: dst, w: side, h: side}.over(Rect{0, 0, side, side}, side, frame)
	return true
}

// LockPut кладёт непрозрачные пиксели px (BGRA r.W×r.H, прямоугольник r окна) в буфер dst ширины dw и высоты
// dh с левым верхним углом в точке (ox, oy) окна — та часть r, что попадает в буфер (кадр стикера в полосу
// WM_PAINT). px не той длины — буфер не трогается.
func LockPut(dst []byte, dw, dh, ox, oy int32, r Rect, px []byte) {
	w, h := r.Right-r.Left, r.Bottom-r.Top
	if w <= 0 || h <= 0 || len(px) != int(w)*int(h)*4 || len(dst) != int(dw)*int(dh)*4 {
		return
	}
	x0, x1 := max(r.Left, ox), min(r.Right, ox+dw)
	y0, y1 := max(r.Top, oy), min(r.Bottom, oy+dh)
	if x0 >= x1 {
		return
	}
	for y := y0; y < y1; y++ {
		s := ((y-r.Top)*w + (x0 - r.Left)) * 4
		d := ((y-oy)*dw + (x0 - ox)) * 4
		copy(dst[d:d+(x1-x0)*4], px[s:s+(x1-x0)*4])
	}
}

// LockBtnState — состояние кнопки для owner-draw: нажата (ODS_SELECTED), фокус (ODS_FOCUS), недоступна
// (ODS_DISABLED).
type LockBtnState struct{ Pressed, Focused, Disabled bool }

// lockCoinGap — от монеты до подписи: 10 при стороне 28 (96 dpi), в том же масштабе.
func lockCoinGap(coin int32) int32 { return (coin*10 + 14) / 28 }

// lockLabelAndCoin — где подпись ширины labelW и монета кнопки i: группа «монета, 10, подпись» по центру тела
// (внутри рамки); нажатая — ниже на тень. Без монеты coin пустой.
func lockLabelAndCoin(l LockLayout, i int, labelW int32, st LockBtnState) (label, coin Rect) {
	if i < 0 || i >= len(l.Buttons) {
		return Rect{}, Rect{}
	}
	b := l.Buttons[i]
	body := b.Rect
	if st.Pressed {
		body = plaqueShift(body, l.BtnShadow)
	}
	in := plaqueInset(body, l.Border)
	labelW = max(0, labelW)
	lead := int32(0)
	if b.Coin > 0 {
		lead = b.Coin + lockCoinGap(b.Coin)
	}
	left := in.Left + (in.Right-in.Left-lead-labelW)/2
	left = max(left, in.Left)
	if lead > 0 {
		ct := in.Top + (in.Bottom-in.Top-b.Coin)/2
		coin = Rect{left, ct, left + b.Coin, ct + b.Coin}
	}
	label = Rect{left + lead, in.Top, min(left+lead+labelW, in.Right), in.Bottom}
	return label, coin
}

// LockLabelRect — где писать подпись кнопки i ширины labelW (с монетой — правее неё через 10): высота тела
// внутри рамки, выравнивание по центру строки.
func LockLabelRect(l LockLayout, i int, labelW int32, st LockBtnState) Rect {
	r, _ := lockLabelAndCoin(l, i, labelW, st)
	return r
}

// RenderLockButton рисует в dst окно кнопки i (win — LockButtonWindow её прямоугольника) поверх фона экрана
// под ним (тот же RenderLockInto): тень INK вниз, рамку INK (с фокусом — белую, П2), градиент тона до 55 %
// высоты, нижнюю полосу, белый блик 55 %, монету слева от подписи ширины labelW. Нажатая — тело на месте
// тени, тени не видно; недоступная — смесь 0,55 кнопки с фоном. Буфер не размера окна не трогается.
func RenderLockButton(dst []byte, win Rect, l LockLayout, c LockContent, i int, labelW int32, st LockBtnState) {
	w, h := win.Right-win.Left, win.Bottom-win.Top
	if w <= 0 || h <= 0 || len(dst) != int(w)*int(h)*4 || i < 0 || i >= len(l.Buttons) {
		return
	}
	RenderLockInto(dst, w, h, win.Left, win.Top, l, c, nil)
	var bg []byte
	if st.Disabled {
		bg = append([]byte(nil), dst...)
	}
	cv := lockCanvas{buf: dst, w: w, h: h, ox: win.Left, oy: win.Top}
	tone := lockTones[LockNavy]
	if bs := c.Buttons(); i < len(bs) {
		tone = lockToneOf(bs[i].Tone)
	}
	body := l.Buttons[i].Rect
	if st.Pressed {
		body = plaqueShift(body, l.BtnShadow)
	} else {
		cv.fill(plaqueShift(body, l.BtnShadow), l.BtnRadius, PlaqueInkRGB)
	}
	ring := uint32(PlaqueInkRGB)
	if st.Focused {
		ring = LockWhiteRGB
	}
	cv.fill(body, l.BtnRadius, ring)
	in := plaqueInset(body, l.Border)
	rad := max(0, l.BtnRadius-l.Border)
	li := cv.loc(in)
	span := math.Max(1, 0.55*float64(in.Bottom-in.Top))
	cv.rows(li, rad, li.Top-1, li.Bottom+1, func(y int32) uint32 {
		return plaqueLerp(tone.top, tone.mid, (float64(y-li.Top)+0.5)/span)
	})
	cv.band(in, rad, -l.BtnStrip, tone.low, 1)
	cv.band(in, rad, l.BtnHi, 0xFFFFFF, 0.55)
	if _, coin := lockLabelAndCoin(l, i, labelW, st); coin != (Rect{}) {
		lobbyCoin(dst, w, h, cv.loc(coin))
	}
	if bg != nil {
		for k := range dst {
			dst[k] = byte((uint32(bg[k])*45 + uint32(dst[k])*55 + 50) / 100)
		}
	}
}

// LockAlign — выравнивание текста в его прямоугольнике (переносы — по словам, как DrawText DT_WORDBREAK).
type LockAlign int

const (
	LockAlignCenter LockAlign = iota
	LockAlignLeft
)

// LockText — текст экрана для шрифта системы: что, где (координаты окна), размер и жирность при 96 dpi,
// цвет, обводка INK и тень вниз INK при 96 dpi (0 — без), выравнивание; Digits — цифры таймера (Bahnschrift,
// моноширинные), иначе Segoe UI Variable (ТЗ 8.0 п. 2). StrokeRGB — цвет обводки и тени (INK; у недоступной
// кнопки — смешанный с фоном).
type LockText struct {
	Text         string
	Rect         Rect
	Px, Weight   int
	RGB          uint32
	Stroke, Drop float64
	StrokeRGB    uint32
	Align        LockAlign
	Digits       bool
}

// lockDrop — тень текста с обводкой в стиле kit.py outl: max(2, round(px/16)).
func lockDrop(px float64) float64 { return math.Max(2, math.Round(px/16)) }

// LockTexts — все тексты экрана l, c, кроме подписей кнопок (их пишет owner-draw по LockButtonText): заголовок,
// пояснение, чипы, подсказка, сообщение действия, плитки перерыва и их подписи, двоеточия, «Можно снова в …»,
// строки сообщения родителя, ответ на промокод, заголовок и вопрос панели, подпись поля и ошибка, пояснения
// недоступных кнопок. Пустых строк и мест нет (PL-103); порядок — сверху вниз по экрану.
func LockTexts(l LockLayout, c LockContent) []LockText {
	out := []LockText{}
	add := func(s string, r Rect, px, weight int, rgb uint32, stroke float64, drop bool, align LockAlign) *LockText {
		if s == "" || r.Right <= r.Left || r.Bottom <= r.Top || px <= 0 {
			return nil
		}
		t := LockText{Text: s, Rect: r, Px: px, Weight: weight, RGB: rgb, Stroke: stroke, StrokeRGB: PlaqueInkRGB, Align: align}
		if drop {
			t.Drop = lockDrop(float64(px))
		}
		out = append(out, t)
		return &out[len(out)-1]
	}
	titleStroke := 3.0
	if l.TitlePx >= 40 {
		titleStroke = 4
	}
	add(c.Title, l.Title, l.TitlePx, 900, c.TitleRGB, titleStroke, true, LockAlignCenter)
	add(c.Detail, l.Detail, l.DetailPx, 600, LockTextRGB, 0, false, LockAlignCenter)
	if rs := l.Rest; rs != nil && c.Rest != nil {
		digitStroke := 5 * float64(rs.DigitPx) / restDigitPx
		for g, pair := range c.Rest.Tiles {
			if rr := []rune(pair); len(rr) > 0 {
				for k, s := range []string{string(rr[:len(rr)-1]), string(rr[len(rr)-1:])} {
					if t := add(s, rs.Tiles[2*g+k], rs.DigitPx, 900, LockWhiteRGB, digitStroke, true, LockAlignCenter); t != nil {
						t.Digits = true
					}
				}
			}
			add(boardTileLabels[g], rs.Labels[g], l.LabelPx, 700, LockSoftRGB, 0, false, LockAlignCenter)
			if g < 2 {
				add(":", rs.Colons[g], rs.ColonPx, 900, LockSoftRGB, 4*float64(rs.ColonPx)/restColonPx, true, LockAlignCenter)
			}
		}
		add(c.Rest.Until, rs.Until, l.UntilPx, 900, LockGoodRGB, 3, true, LockAlignCenter)
		for i, line := range rs.MsgText {
			if i < len(rs.MsgLines) {
				add(line, rs.MsgLines[i], l.MsgPx, 700, LockWhiteRGB, 0, false, LockAlignLeft)
			}
		}
	}
	for i, ch := range l.Chips {
		if i < len(c.Chips) {
			add(c.Chips[i].Text, ch.Text, l.ChipPx, 800, LockWhiteRGB, 0, false, LockAlignLeft)
		}
	}
	add(c.Hint, l.Hint, l.HintPx, 600, LockTextRGB, 0, false, LockAlignCenter)
	add(c.Notice, l.Notice, l.NoticePx, 700, LockBadRGB, 0, false, LockAlignCenter)
	if p := c.Promo; p != nil {
		rgb := uint32(LockBadRGB)
		if p.OK {
			rgb = LockGoodRGB
		}
		add(p.Text, l.PromoText, l.PromoPx, 900, rgb, 3, true, LockAlignCenter)
	}
	if p := c.Panel; p != nil {
		add(p.Title, l.PanelTitle, l.PanelTitlePx, 900, LockWhiteRGB, 3, true, LockAlignCenter)
		add(p.Question, l.Question, l.QuestionPx, 700, LockWhiteRGB, 0, false, LockAlignCenter)
		add(p.FieldLabel, l.FieldLabel, l.FieldLabelPx, 800, LockWhiteRGB, 0, false, LockAlignLeft)
		add(p.Error, l.FieldError, l.ErrorPx, 700, LockBadRGB, 0, false, LockAlignLeft)
	}
	for i, b := range c.Buttons() {
		if i < len(l.Buttons) {
			add(b.Hint, l.Buttons[i].Hint, l.BtnHintPx, 600, LockSoftRGB, 0, false, LockAlignCenter)
		}
	}
	return out
}

// LockButtonText — подпись кнопки i ширины labelW для owner-draw: место (LockLabelRect), размер, жирность 900,
// цвет тона (kit.py btn: у золотой и зелёной — INK без обводки, у остальных — белая с обводкой 3 и тенью 2).
// Недоступная — цвета смешаны 0,55 с фоном экрана под серединой подписи, как вся кнопка.
func LockButtonText(l LockLayout, c LockContent, i int, labelW int32, st LockBtnState) LockText {
	bs := c.Buttons()
	if i < 0 || i >= len(bs) || i >= len(l.Buttons) {
		return LockText{}
	}
	tone := lockToneOf(bs[i].Tone)
	t := LockText{Text: bs[i].View.Label, Rect: LockLabelRect(l, i, labelW, st), Px: l.Buttons[i].Px, Weight: 900,
		RGB: tone.text, StrokeRGB: PlaqueInkRGB, Align: LockAlignCenter}
	if tone.text != PlaqueInkRGB {
		t.Stroke, t.Drop = 3, 2
	}
	if st.Disabled {
		px := make([]byte, 4)
		RenderLockInto(px, 1, 1, (t.Rect.Left+t.Rect.Right)/2, (t.Rect.Top+t.Rect.Bottom)/2, l, c, nil)
		bg := pixRGBA(px)
		t.RGB, t.StrokeRGB = lockMix(bg, t.RGB), lockMix(bg, t.StrokeRGB)
	}
	return t
}

// pixRGBA — первый пиксель BGRA как 0xRRGGBB.
func pixRGBA(px []byte) uint32 { return uint32(px[2])<<16 | uint32(px[1])<<8 | uint32(px[0]) }

// lockMix — цвет c с непрозрачностью 0,55 на фоне bg (как недоступная кнопка).
func lockMix(bg, c uint32) uint32 {
	var out uint32
	for s := uint(0); s <= 16; s += 8 {
		out |= ((bg>>s&0xFF)*45 + (c>>s&0xFF)*55 + 50) / 100 << s
	}
	return out
}
