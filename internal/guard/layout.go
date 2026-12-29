package guard

// Раскладка экрана блокировки и плашки в один столбец по центру. Размеры текста измеряет
// Windows, а положение блоков считается здесь: чистые числа, которые проверяются тестами на
// любой системе (блоки не налезают друг на друга и не выходят за область).

// FlowItem — блок столбца: ширина, высота и отступ над ним (у первого блока отступ не учитывается).
type FlowItem struct {
	W, H int32
	Gap  int32
}

// Scaled переводит размер в пикселях при 96 dpi в пиксели при заданном dpi (масштаб Windows
// 100 % это 96, 150 % это 144). Нулевой и отрицательный dpi считаются 96.
func Scaled(px int, dpi int) int32 {
	if dpi <= 0 {
		dpi = 96
	}
	return int32((px*dpi + 48) / 96)
}

// FlowHeight — высота столбца вместе с отступами.
func FlowHeight(items []FlowItem) int32 {
	var h int32
	for i, it := range items {
		h += it.H
		if i > 0 {
			h += it.Gap
		}
	}
	return h
}

// FlowTop выбирает верх столбца высотой total в области area: чуть выше середины (40 %
// свободного места сверху), но не ближе margin к верхнему краю.
func FlowTop(area Rect, total, margin int32) int32 {
	free := area.Bottom - area.Top - total
	top := area.Top + free*2/5
	if top < area.Top+margin {
		top = area.Top + margin
	}
	return top
}

// Flow раскладывает блоки сверху вниз, начиная с y = top; каждый блок стоит по центру области
// по горизонтали, блок шире области сжимается до её ширины.
func Flow(area Rect, top int32, items []FlowItem) []Rect {
	out := make([]Rect, len(items))
	width := area.Right - area.Left
	y := top
	for i, it := range items {
		if i > 0 {
			y += it.Gap
		}
		w := it.W
		if w > width {
			w = width
		}
		left := area.Left + (width-w)/2
		out[i] = Rect{Left: left, Top: y, Right: left + w, Bottom: y + it.H}
		y += it.H
	}
	return out
}

// Ответ на промокод на экране блокировки (R26, 8.2.3 п.3): стикер, под ним надпись.
const (
	StickerGapPx     = 24 // от блока выше до стикера
	StickerTextGapPx = 8  // от стикера до надписи
	stickerMinPx     = 96 // стикер меньше этого (при 100 %) не показывается: остаётся надпись
	stickerSideGapPx = 24 // от места сбоку до столбца поля и кнопок
	stickerMarginPx  = 24 // поле столбца сверху и снизу (как FlowTop экрана блокировки)
)

// PromoStickerSize — сторона стикера в пикселях: StickerPx(dpi), если столбец экрана без стикера
// (columnH, с надписью и кнопками) вместе с ним помещается в высоту areaH с полями; иначе меньше;
// меньше 96 px при 100 % — в столбец не ставится (0): тогда стикер и надпись встают сбоку (PromoSide).
func PromoStickerSize(dpi int, areaH, columnH int32) int32 {
	free := areaH - 2*Scaled(stickerMarginPx, dpi) - columnH - Scaled(StickerGapPx, dpi)
	size := min(StickerPx(dpi), free)
	if size < Scaled(stickerMinPx, dpi) {
		return 0
	}
	return size
}

// PromoSideWidth — ширина места слева от столбца шириной colW (поле и кнопки стоят по центру области),
// с полем у края экрана и отступом до столбца; 0 — места нет.
func PromoSideWidth(dpi int, area Rect, colW int32) int32 {
	colLeft := area.Left + (area.Right-area.Left-colW)/2
	return max(0, colLeft-Scaled(stickerSideGapPx, dpi)-area.Left-Scaled(stickerMarginPx, dpi))
}

// PromoSide ставит ответ на промокод слева от столбца, когда в столбце места нет (низкий экран:
// 1366×768 при 125 %, 1280×720 при 150 %): стикер верхом на уровне anchorTop (поле или первая кнопка),
// под ним надпись высотой textH во всю ширину места. Стикер — сколько помещается по ширине и до низа
// экрана, не больше StickerPx; меньше 96 px при 100 % — без стикера (size 0, sticker пустой), надпись
// стоит на его месте.
func PromoSide(dpi int, area Rect, colW, anchorTop, textH int32) (size int32, sticker, text Rect) {
	w := PromoSideWidth(dpi, area, colW)
	left := area.Left + Scaled(stickerMarginPx, dpi)
	gap := Scaled(StickerTextGapPx, dpi)
	avail := area.Bottom - Scaled(stickerMarginPx, dpi) - anchorTop - gap - textH
	size = min(StickerPx(dpi), w, avail)
	if size < Scaled(stickerMinPx, dpi) {
		size = 0
	}
	top := anchorTop
	if size > 0 {
		sl := left + (w-size)/2
		sticker = Rect{Left: sl, Top: top, Right: sl + size, Bottom: top + size}
		top += size + gap
	}
	return size, sticker, Rect{Left: left, Top: top, Right: left + w, Bottom: top + textH}
}

// PlateLayout — раскладка текстовой плашки справа внизу (плашка 1 мин, «Добавлено N минут»,
// плашки о закрытых программах): размер окна, область текста, крестик в правом верхнем углу и
// кнопки под текстом. Координаты клиентские, в пикселях экрана.
type PlateLayout struct {
	W, H    int32
	Text    Rect
	Close   Rect   // пустой, если крестика нет
	Buttons []Rect // кнопки сверху вниз во всю ширину текста и полосы (подпись «Взять из копилки (30 мин)» не влезла бы в половину); не nil
}

// PlateTextWidth — ширина области текста плашки при dpi: окно знает её до измерения текста.
func PlateTextWidth(dpi int, hasClose bool) int32 {
	s := func(px int) int32 { return Scaled(px, dpi) }
	w := s(400) - s(6) - 2*s(18)
	if hasClose {
		w -= s(28) + s(6)
	}
	return w
}

// NewPlateLayout считает плашку для текста высотой textH и n кнопок столбцом (крестик отдельно).
// Ширина 400 px при 96 dpi, полоса цвета слева, отступы 18 px; крестик 28×28 в 8 px от угла;
// кнопки высотой 40 px через 8 px. Блоки не налезают друг на друга (layout_test.go).
func NewPlateLayout(dpi int, textH int32, n int, hasClose bool) PlateLayout {
	s := func(px int) int32 { return Scaled(px, dpi) }
	width, pad, bar := s(400), s(18), s(6)
	left := bar + pad
	l := PlateLayout{W: width, Buttons: []Rect{}}
	textTop := pad
	if hasClose {
		cs, in := s(28), s(8)
		l.Close = Rect{Left: width - in - cs, Top: in, Right: width - in, Bottom: in + cs}
		if textH < cs {
			textTop += (cs - textH) / 2
		}
	}
	l.Text = Rect{Left: left, Top: textTop, Right: left + PlateTextWidth(dpi, hasClose), Bottom: textTop + textH}
	bottom := l.Text.Bottom
	if l.Close.Bottom > bottom {
		bottom = l.Close.Bottom
	}
	gap, bh := s(8), s(40)
	top := bottom + s(12) - gap
	for i := 0; i < n; i++ {
		top += gap
		l.Buttons = append(l.Buttons, Rect{Left: left, Top: top, Right: width - pad, Bottom: top + bh})
		top += bh
		bottom = top
	}
	l.H = bottom + pad
	return l
}

// Hit возвращает номер кнопки под точкой, -1 — крестик, -2 — мимо.
func (l PlateLayout) Hit(x, y int32) int {
	in := func(r Rect) bool { return x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom }
	if l.Close.Right > l.Close.Left && in(l.Close) {
		return -1
	}
	for i, r := range l.Buttons {
		if in(r) {
			return i
		}
	}
	return -2
}

// NoteLayout - раскладка окна «Сообщение от родителя» (FR-41, вид - ТЗ 8.2): сверху по центру стикер,
// его нижняя часть (Overlap) лежит на карточке; в карточке по центру заголовок, текст родителя и кнопка
// «Понял» во всю ширину внутреннего поля; вокруг карточки мягкая тень. W, H - окно целиком, со стикером
// и тенью: пиксели тени ловят клики, поэтому место окна (NoteFit.Place) считается с ней. Координаты
// клиентские, в пикселях экрана. Без стикера Sticker пустой, StickerPx и Overlap 0.
type NoteLayout struct {
	W, H      int32
	Card      Rect  // карточка: фон, рамка, скругление Radius
	Shadow    Rect  // где рисуется тень: карточка, сдвинутая на ShadowDY и расширенная на ShadowBlur
	Sticker   Rect  // стикер StickerPx×StickerPx
	StickerPx int32 // сторона стикера
	Overlap   int32 // сколько стикера заходит на карточку
	Title     Rect
	Text      Rect
	Button    Rect
	Radius    int32 // скругление карточки
	Border    int32 // рамка карточки
	BtnRadius int32 // скругление кнопки
	ShadowDY  int32 // сдвиг тени вниз
	// ShadowBlur - размытие тени: тень сходит на нет на этом расстоянии от сдвинутой карточки.
	ShadowBlur int32
}

// Размеры окна сообщения при 96 dpi (макет вариант Б): карточка 520, стикер 170 (на низком экране не
// меньше 96), нахлёст 56 из 170, скругление карточки 20, рамка 2, кнопка скругление 6 (ТЗ 8.0 п. 1).
const (
	noteWidthPx      = 520
	noteStickerMaxPx = 170
	noteStickerMinPx = 96
	noteStickerStep  = 10 // шаг уменьшения стикера при 96 dpi
	noteOverlapPx    = 56 // из noteStickerMaxPx: нахлёст пропорционален стороне стикера
	noteRadiusPx     = 20
	noteBorderPx     = 2
	noteBtnRadiusPx  = 6
	noteMaxWPct      = 80 // длинному тексту карточка шире, окно до 80 % ширины области
	noteWidthStep    = 40 // шаг расширения при 96 dpi
	noteMarginPx     = 24 // от верхнего края рабочей области
	noteMinSidePx    = 16 // от боковых краёв на узком экране
	noteLockGapPx    = 12 // от заголовка и столбца кнопок экрана блокировки
	noteLockEdgePx   = 16 // столбец экрана блокировки, раздвинутый ради окна, не ближе к краю экрана
	noteMaxPct       = 55 // окно с тенью и стикером не выше 55 % рабочей области (Ruling FB28-1)

	// NoteFontPx - текст сообщения при 96 dpi: 42 px (D-107, в 1,5 раза крупнее прежних 28); не
	// помещается и в карточку шириной 80 % (над экраном блокировки - и раздвинув его) - мельче по
	// лестнице noteFontSteps. Длинное сообщение на обычном экране не мельче NoteFontLongPx (21), на очень
	// низком - до NoteFontMinPx (14). Текст не обрезается никогда (FR-41: до 300 знаков и 5 переводов
	// строк видны целиком).
	NoteFontPx     = 42
	NoteFontLongPx = 21
	NoteFontMinPx  = 14
)

// noteFontSteps - размеры текста сообщения при 96 dpi по убыванию (R-8): шаг 2 от 42 не попал бы в 21.
var noteFontSteps = []int{NoteFontPx, 38, 34, 30, 27, 24, NoteFontLongPx, 18, 16, NoteFontMinPx}

// NoteDensity - отступы и размеры окна сообщения при 96 dpi.
type NoteDensity struct {
	PadTop, PadSide, PadBottom int // поля карточки (сверху - без стикера)
	StickerGap                 int // от низа стикера до заголовка
	Gap                        int // от заголовка до текста
	BtnGap                     int // от текста до кнопки
	BtnH                       int
	TitlePx                    int // заголовок «Сообщение от родителя», полужирный синий
	BtnPx                      int // подпись кнопки «Понял»
	ShadowDY, ShadowBlur       int
}

var (
	// NoteNormal - обычное окно (макет): поля 64 со стикером (нахлёст 56 и 8), 32 по бокам, 28 снизу.
	NoteNormal = NoteDensity{PadTop: 28, PadSide: 32, PadBottom: 28, StickerGap: 8, Gap: 12, BtnGap: 24, BtnH: 56,
		TitlePx: 18, BtnPx: 22, ShadowDY: 6, ShadowBlur: 16}
	// NoteCompact - тесное окно: место между заголовком и кнопками экрана блокировки на низком экране.
	NoteCompact = NoteDensity{PadTop: 10, PadSide: 16, PadBottom: 10, StickerGap: 4, Gap: 4, BtnGap: 8, BtnH: 44,
		TitlePx: 16, BtnPx: 18, ShadowDY: 2, ShadowBlur: 6}
)

// NoteStickerPx - сторона стикера сообщения при dpi: 170 px при 100 %, не больше кадра StickerFramePx.
func NoteStickerPx(dpi int) int32 { return min(Scaled(noteStickerMaxPx, dpi), StickerFramePx) }

// NoteStickerMinPx - меньше этого стикер сообщения не бывает: 96 px при 100 %, не больше кадра.
func NoteStickerMinPx(dpi int) int32 { return min(Scaled(noteStickerMinPx, dpi), StickerFramePx) }

// NoteOverlap - сколько стикера стороной px заходит на карточку: 56 из 170, с округлением.
func NoteOverlap(px int32) int32 {
	if px <= 0 {
		return 0
	}
	return (px*noteOverlapPx + noteStickerMaxPx/2) / noteStickerMaxPx
}

// noteStickerSizes - стороны стикера по убыванию: от NoteStickerPx шагом noteStickerStep до
// NoteStickerMinPx включительно.
func noteStickerSizes(dpi int) []int32 {
	hi, lo := NoteStickerPx(dpi), NoteStickerMinPx(dpi)
	out := []int32{}
	for px := hi; px > lo; px -= Scaled(noteStickerStep, dpi) {
		out = append(out, px)
	}
	return append(out, lo)
}

// noteShadowSide - тень сбоку от карточки обычного окна (оно шире тесного).
func noteShadowSide(dpi int) int32 { return Scaled(NoteNormal.ShadowBlur, dpi) }

// noteMaxCardWidth - шире карточка не бывает: окно с тенью не шире 80 % области и не ближе
// noteMinSidePx к краям.
func noteMaxCardWidth(dpi int, areaW int32) int32 {
	return min(areaW*noteMaxWPct/100, areaW-2*Scaled(noteMinSidePx, dpi)) - 2*noteShadowSide(dpi)
}

// NoteWidth - ширина карточки сообщения при dpi на экране шириной areaW (узкий экран - уже).
func NoteWidth(dpi int, areaW int32) int32 {
	w := Scaled(noteWidthPx, dpi)
	if limit := noteMaxCardWidth(dpi, areaW); limit > 0 && w > limit {
		w = limit
	}
	return w
}

// noteWidths - ширины карточки по возрастанию: от NoteWidth до noteMaxCardWidth шагом noteWidthStep.
func noteWidths(dpi int, areaW int32) []int32 {
	w0 := NoteWidth(dpi, areaW)
	wMax := max(w0, noteMaxCardWidth(dpi, areaW))
	out := []int32{w0}
	for w := w0 + Scaled(noteWidthStep, dpi); w < wMax; w += Scaled(noteWidthStep, dpi) {
		out = append(out, w)
	}
	if wMax > w0 {
		out = append(out, wMax)
	}
	return out
}

// NoteTextWidth - ширина заголовка, текста и кнопки в карточке шириной cardW: окно знает её до измерения.
func NoteTextWidth(dpi int, cardW int32, d NoteDensity) int32 {
	return cardW - 2*Scaled(d.PadSide, dpi)
}

// NewNoteLayout считает окно с карточкой шириной cardW, стикером стороной sticker (0 - без стикера),
// заголовком высотой titleH и текстом высотой textH.
func NewNoteLayout(dpi int, d NoteDensity, cardW, sticker, titleH, textH int32) NoteLayout {
	s := func(px int) int32 { return Scaled(px, dpi) }
	dy, blur := s(d.ShadowDY), s(d.ShadowBlur)
	l := NoteLayout{Radius: s(noteRadiusPx), Border: s(noteBorderPx), BtnRadius: s(noteBtnRadiusPx), ShadowDY: dy, ShadowBlur: blur}
	padTop := s(d.PadTop)
	cardTop := max(0, blur-dy) // тень над карточкой
	if sticker > 0 {
		l.StickerPx, l.Overlap = sticker, NoteOverlap(sticker)
		cardTop = max(cardTop, sticker-l.Overlap)
		padTop = max(padTop, l.Overlap+s(d.StickerGap))
	}
	l.Card = Rect{Left: blur, Top: cardTop, Right: blur + cardW}
	l.W = l.Card.Right + blur
	if sticker > 0 {
		left := (l.W - sticker) / 2
		l.Sticker = Rect{Left: left, Top: cardTop - (sticker - l.Overlap), Right: left + sticker, Bottom: cardTop + l.Overlap}
	}
	left := l.Card.Left + s(d.PadSide)
	tw := NoteTextWidth(dpi, cardW, d)
	l.Title = Rect{Left: left, Top: cardTop + padTop, Right: left + tw, Bottom: cardTop + padTop + titleH}
	top := l.Title.Bottom + s(d.Gap)
	l.Text = Rect{Left: left, Top: top, Right: left + tw, Bottom: top + textH}
	top = l.Text.Bottom + s(d.BtnGap)
	l.Button = Rect{Left: left, Top: top, Right: left + tw, Bottom: top + s(d.BtnH)}
	l.Card.Bottom = l.Button.Bottom + s(d.PadBottom)
	l.Shadow = Rect{Left: l.Card.Left - blur, Top: l.Card.Top + dy - blur, Right: l.Card.Right + blur, Bottom: l.Card.Bottom + dy + blur}
	l.H = l.Shadow.Bottom
	return l
}

// NoteLock — экран блокировки PC Block под плашкой сообщения, в тех же координатах, что рабочая
// область: заголовок («Время вышло…») и верх столбца поля и кнопок (подпись поля, поле или первая
// кнопка) — как стоят без плашки. Плашка не закрывает ни то, ни другое (NFR-10: «Пароль родителя» и
// аварийный выход видны). Не хватает места между ними — экран блокировки раздвигается: столбец поля и
// кнопок вниз не больше MaxDown (низ последней кнопки остаётся на экране), заголовок вверх не больше MaxUp.
type NoteLock struct {
	Title       Rect
	ControlsTop int32
	MaxUp       int32
	MaxDown     int32
}

// NoteMeasure - высота текста s шрифтом fontPx (размер при 96 dpi) в ширину width; меряет Windows
// тем же переносом, что рисует.
type NoteMeasure func(fontPx int, width int32, s string) int32

// NoteFit - окно сообщения, разложенное под место: плотность, размер шрифта текста (при 96 dpi),
// текст (всегда целиком), раскладка, окно с тенью в координатах области и сдвиг экрана блокировки под
// ним: ShiftDown - столбец поля и кнопок вниз, ShiftUp - заголовок и всё над столбцом вверх.
type NoteFit struct {
	Density            NoteDensity
	FontPx             int
	Text               string
	Layout             NoteLayout
	Place              Rect
	ShiftUp, ShiftDown int32
}

// noteSpot - место для окна высотой h (со стикером и тенью): верх и сдвиг экрана блокировки; ok -
// поместилось. Окно не выше noteMaxPct % рабочей области. На рабочем столе - сверху рабочей области.
// Над экраном блокировки - выше его заголовка, если там помещается, иначе между заголовком и столбцом
// кнопок; spread - можно раздвинуть экран: сначала столбец кнопок вниз, потом заголовок вверх, ровно
// на нехватку.
func noteSpot(dpi int, area Rect, lock *NoteLock, h int32, spread bool) (top, up, down int32, ok bool) {
	s := func(px int) int32 { return Scaled(px, dpi) }
	if h > (area.Bottom-area.Top)*noteMaxPct/100 {
		return 0, 0, 0, false
	}
	top = area.Top + s(noteMarginPx)
	if lock == nil {
		return top, 0, 0, top+h <= area.Bottom-s(noteMarginPx)
	}
	gap := s(noteLockGapPx)
	if top+h <= lock.Title.Top-gap {
		return top, 0, 0, true
	}
	midTop := lock.Title.Bottom + gap
	need := h - (lock.ControlsTop - gap - midTop)
	if need <= 0 {
		return midTop, 0, 0, true
	}
	if !spread {
		return 0, 0, 0, false
	}
	down = min(need, max(0, lock.MaxDown))
	up = need - down
	if up > max(0, lock.MaxUp) {
		return 0, 0, 0, false
	}
	return midTop - up, up, down, true
}

// FitNote раскладывает окно с заголовком title и текстом text в области area (рабочая область
// монитора) над экраном блокировки lock (nil - рабочий стол); sticker - у сообщения есть стикер.
// Порядок ужатия: шрифт текста по лестнице noteFontSteps от 42 вниз до 14; на каждом размере - обычное
// окно со стикером от 170 px до 96 (при 100 %), потом тесное со стикером 96; каждое - с карточкой от
// NoteWidth шире до 80 % области. Не поместилось - над экраном блокировки то же окно с наименьшим
// стикером, раздвинув экран ровно на нехватку; и только потом шрифт мельче (D-107: размер текста
// важнее неподвижного экрана блокировки, короткое сообщение - 42 px, где 42 вообще помещается; длинное
// поэтому не крупнее короткого).
// Над экраном блокировки стикер остаётся, только если текст с ним не мельче, чем без него; иначе (и
// если стикер не помещается совсем: низкий экран при 150 %) - окно без стикера тем же порядком: текст и
// кнопки экрана блокировки важнее картинки. Текст не обрезается. Не поместилось и
// мельчайшим шрифтом (крошечный экран) - тесное широкое окно без стикера с раздвинутым экраном
// прижимается к столбцу кнопок сверху: кнопки и поле пароля важнее заголовка.
func FitNote(dpi int, area Rect, lock *NoteLock, sticker bool, title, text string, measure NoteMeasure) NoteFit {
	type mkey struct {
		font int
		w    int32
		s    string
	}
	memo := map[mkey]int32{}
	meas := func(font int, w int32, s string) int32 {
		k := mkey{font, w, s}
		h, ok := memo[k]
		if !ok {
			h = measure(font, w, s)
			memo[k] = h
		}
		return h
	}
	widths := noteWidths(dpi, area.Right-area.Left)
	wMax := widths[len(widths)-1]
	build := func(d NoteDensity, font int, w, st int32, t string) NoteLayout {
		tw := NoteTextWidth(dpi, w, d)
		return NewNoteLayout(dpi, d, w, st, meas(d.TitlePx, tw, title), meas(font, tw, t))
	}
	place := func(f NoteFit, top int32) NoteFit {
		left := area.Left + (area.Right-area.Left-f.Layout.W)/2
		f.Place = Rect{Left: left, Top: top, Right: left + f.Layout.W, Bottom: top + f.Layout.H}
		return f
	}
	densities := []NoteDensity{NoteNormal, NoteCompact}
	// stickers - стороны стикера для плотности d: обычное окно - от полного до наименьшего, тесное -
	// наименьший (стикер ужимается раньше отступов); без стикера - 0.
	stickers := func(on bool, d NoteDensity) []int32 {
		if !on {
			return []int32{0}
		}
		if d == NoteCompact {
			return []int32{NoteStickerMinPx(dpi)}
		}
		return noteStickerSizes(dpi)
	}
	try := func(on bool) (NoteFit, bool) {
		for _, font := range noteFontSteps {
			for _, d := range densities {
				for _, st := range stickers(on, d) {
					for _, w := range widths {
						l := build(d, font, w, st, text)
						if top, _, _, ok := noteSpot(dpi, area, lock, l.H, false); ok {
							return place(NoteFit{Density: d, FontPx: font, Text: text, Layout: l}, top), true
						}
					}
				}
			}
			if lock == nil {
				continue
			}
			var best NoteFit
			found := false
			for _, d := range densities {
				st := stickers(on, d)
				// Самая узкая карточка с теми же строками, что у самой широкой: раздвижка наименьшая, а
				// короткое сообщение не растягивается на 80 % экрана.
				l := build(d, font, wMax, st[len(st)-1], text)
				for _, w := range widths {
					if n := build(d, font, w, st[len(st)-1], text); n.Text.Bottom-n.Text.Top == l.Text.Bottom-l.Text.Top {
						l = n
						break
					}
				}
				// Из обычного и тесного окна - то, что раздвигает экран меньше: экран блокировки
				// двигается ровно на нехватку.
				if top, up, down, ok := noteSpot(dpi, area, lock, l.H, true); ok && (!found || up+down < best.ShiftUp+best.ShiftDown) {
					best, found = place(NoteFit{Density: d, FontPx: font, Text: text, Layout: l, ShiftUp: up, ShiftDown: down}, top), true
				}
			}
			if found {
				return best, true
			}
		}
		return NoteFit{}, false
	}
	plain, plainOK := try(false)
	if sticker {
		// Над экраном блокировки стикер не делает текст мельче, чем без него: читать важнее картинки.
		if f, ok := try(true); ok && (lock == nil || !plainOK || f.FontPx >= plain.FontPx) {
			return f
		}
	}
	if plainOK {
		return plain
	}
	f := NoteFit{Density: NoteCompact, FontPx: NoteFontMinPx, Text: text, Layout: build(NoteCompact, NoteFontMinPx, wMax, 0, text)}
	h := f.Layout.H
	top := area.Top + Scaled(noteMarginPx, dpi)
	if lock != nil {
		f.ShiftUp, f.ShiftDown = max(0, lock.MaxUp), max(0, lock.MaxDown)
		top = lock.ControlsTop + f.ShiftDown - Scaled(noteLockGapPx, dpi) - h
	}
	top = max(area.Top, min(top, area.Bottom-h))
	return place(f, top)
}

// NoteTextFits - текст сообщения в раскладке f виден целиком: окно есть (шрифт задан), высота текста,
// намеренная measure шрифтом f.FontPx в ширину прямоугольника текста, не больше высоты Layout.Text, и
// прямоугольник текста на месте окна (Place) не выходит за область area. Обычный путь FitNote строит
// прямоугольник из той же меры, поэтому на деле решает край области: запасное тесное широкое окно на
// крошечном экране бывает выше области (GuardState.NoteTextFits, приёмка S57).
func NoteTextFits(f NoteFit, area Rect, measure NoteMeasure) bool {
	t := f.Layout.Text
	w, h := t.Right-t.Left, t.Bottom-t.Top
	if f.FontPx <= 0 || w <= 0 || measure(f.FontPx, w, f.Text) > h {
		return false
	}
	left, top := f.Place.Left+t.Left, f.Place.Top+t.Top
	return left >= area.Left && left+w <= area.Right && top >= area.Top && top+h <= area.Bottom
}

// Экран блокировки и экран перерыва в стиле «Игрового лобби» (FB-53, D-133, D-134; ТЗ 8.0 п. 1, 8.2.3; макет —
// plans/design-0.8.8/lock.py, «Размеры» плана 0.8.8). Один столбец по центру области (основной монитор):
// шапка (талисман, заголовок, пояснение, чипы, подсказка, сообщение действия; у перерыва — плитки, «Можно
// снова», сообщение родителя) и середина (столбец кнопок и ряд под ним или панель с ответом на промокод над
// ней), выходы — рядом у низа. Не входит над выходами — шаги уплотнения (R-6, П3) по одному, пока не
// войдёт: талисман и стикер ответа меньше, промежутки меньше, заголовок мельче, талисман слева от заголовка,
// без талисмана, плитки перерыва мельче, без подсказки, панель плотнее, чипы мельче, кнопки ниже, выходы ниже
// и ближе к краю, на перерыве с панелью — без сообщения родителя. Кнопки, поле, тексты причины, чипы и выходы
// не исчезают никогда. Все размеры здесь при 96 dpi, масштаб — Scaled.

const (
	lockTopPx         = 40 // верх столбца
	lockTopTightPx    = 16
	lockGapPx         = 16 // промежуток шапки
	lockGapTightPx    = 10
	lockMarginPx      = 24 // от боковых краёв области
	lockExitsGapPx    = 16 // от низа середины (с тенью) до выходов
	lockStickerPx     = 150
	lockSticker2Px    = 120
	lockSticker3Px    = 96
	lockBesidePx      = 72 // талисман слева от заголовка
	lockBesideGapPx   = 16
	lockTitleMaxWPx   = 1100
	lockTitle2Px      = 36
	lockTitle3Px      = 30
	lockTitle4Px      = 26 // шаг 15
	lockTopTinyPx     = 8  // шаг 14
	lockGapTinyPx     = 6
	lockExitsGap2Px   = 10  // шаг 14: от середины до выходов
	lockColGap2Px     = 8   // шаг 14: между кнопками столбца и ряда, ряды выходов
	lockExitBottom3Px = 8   // шаг 14
	lockTextMaxWPx    = 700 // пояснение, подсказка, сообщение действия, пояснение кнопки
	lockDetailPx      = 17
	lockHintPx        = 17
	lockNoticePx      = 15
	lockBorderPx      = 3
	lockHiPx          = 3
	lockShadowPx      = 5 // тень панели, чипа, сообщения родителя
	lockChipGapPx     = 12
	lockChipRadiusPx  = 16
	lockBtnRadiusPx   = 18
	lockBtnStripPx    = 6
	lockBtnHiPx       = 3
	lockBtnShadowPx   = 4
	lockColGapPx      = 12 // между кнопками столбца и ряда
	lockColTopPx      = 6  // столбец кнопок ниже шапки ещё на столько (у перерыва 4)
	lockRestColTopPx  = 4
	lockColWPx        = 380
	lockMainWPx       = 300 // «Пароль родителя» главная
	lockBtnHintGapPx  = 8   // от низа кнопки до пояснения (ниже тени)
	lockBtnHintPx     = 15
	lockExitGapPx     = 14
	lockExitRowGapPx  = 12
	lockExitBottomPx  = 26
	lockExitBottom2Px = 12
	lockPanelWPx      = 440
	lockPanelRadiusPx = 24
	lockFieldRadiusPx = 14
	lockFieldLabelPx  = 16
	lockFieldTextPx   = 22
	lockFieldGapPx    = 6 // подпись — поле — ошибка
	lockErrorPx       = 15
	lockPanelBtnGapPx = 10
	lockPanelTitlePx  = 22
	lockQuestionPx    = 18
	lockPromoTextPx   = 28
	lockPromoPx       = 110 // стикер ответа на промокод над панелью
	lockPromo2Px      = 96
	lockPromoOverPx   = 6 // заходит на панель
)

// LockChipLayout — плашка-«чип»: панель (без тени), значок, текст.
type LockChipLayout struct{ Panel, Badge, Text Rect }

// LockRestLayout — экран перерыва: плитки по две на пару, подписи пар, двоеточия, «Можно снова в …»,
// сообщение родителя (панель, значок, строки и их тексты); размеры цифр и двоеточий при 96 dpi после
// уплотнения. Без сообщения MsgPanel пустой.
type LockRestLayout struct {
	Tiles              [6]Rect
	Labels             [3]Rect
	Colons             [2]Rect
	Until              Rect
	MsgPanel, MsgBadge Rect
	MsgLines           []Rect
	MsgText            []string
	DigitPx, ColonPx   int
}

// LockBtnLayout — кнопка экрана: видимая кнопка с рамкой, без тени (окно кнопки — LockButtonWindow);
// пояснение под окном кнопки (пусто — нет); подпись при 96 dpi после уплотнения; сторона монеты (0 — нет);
// Exit — выход внизу экрана.
type LockBtnLayout struct {
	Rect Rect
	Hint Rect
	Px   int
	Coin int32
	Exit bool
}

// LockLayout — раскладка экрана блокировки в координатах области (как area у FitLock). Пустой
// прямоугольник — блока нет. Buttons — в порядке LockContent.Buttons.
type LockLayout struct {
	Area                                         Rect
	Sticker                                      Rect // талисман; StickerBeside — слева от заголовка
	StickerPx                                    int32
	StickerBeside                                bool
	Title, Detail, Hint, Notice                  Rect
	TitlePx                                      int // после уплотнения
	Chips                                        []LockChipLayout
	Rest                                         *LockRestLayout
	Buttons                                      []LockBtnLayout
	Panel                                        Rect // карточка панели (и надписи удачи промокода)
	PanelTitle, Question, FieldLabel, Field      Rect
	FieldError                                   Rect
	PromoSticker, PromoText                      Rect
	PromoStickerPx                               int32
	ControlsTop                                  int32 // верх середины: стикер ответа, панель или первая кнопка
	MiddleBottom                                 int32 // низ середины вместе с тенью
	ExitsTop                                     int32
	ExitsGap                                     int32 // наименьший промежуток от середины до выходов
	Steps                                        int   // сколько шагов уплотнения применено
	Border, Hi, Shadow                           int32 // рамка, блик панелей и чипов, тень
	BtnRadius, BtnStrip, BtnHi, BtnShadow        int32
	ChipRadius, BadgePx, BadgeRadius, BadgeGlyph int32
	PanelRadius, FieldRadius, FieldHi            int32
	TileRadius, TileHi, TileShadow               int32
	MsgRadius, MsgBadgeRadius, MsgGlyph          int32
	TitleStroke, TitleDrop                       int32 // обводка и тень заголовка
	// Размеры текста при 96 dpi.
	ChipPx, DetailPx, HintPx, NoticePx, BtnHintPx                     int
	PanelTitlePx, QuestionPx, FieldLabelPx, FieldPx, ErrorPx, PromoPx int
	UntilPx, LabelPx, MsgPx                                           int
}

// LockButtonWindow — окно кнопки (R-2, П2): видимая кнопка и тень под ней; рамка фокуса рисуется вместо
// рамки кнопки, полей по бокам нет. Клик в тень нажимает эту кнопку, поэтому окна соседей не пересекаются.
func LockButtonWindow(dpi int, b Rect) Rect {
	return Rect{Left: b.Left, Top: b.Top, Right: b.Right, Bottom: b.Bottom + Scaled(lockBtnShadowPx, dpi)}
}

// lockDensity — плотность раскладки: что уже уплотнено.
type lockDensity struct {
	sticker, promo int  // талисман и стикер ответа на промокод при 96 dpi; 0 — без
	beside         bool // талисман слева от заголовка
	promoSide      bool // стикер ответа слева от панели (PromoSide)
	gap, top       int
	titlePx        int // 0 — как в содержимом
	tilesPct       int
	noHint         bool
	densePanel     bool
	smallChips     bool
	smallBtns      bool
	smallExits     bool
	noRestMsg      bool
	// Шаги сверх плана (Ruling T1-2): панель ещё плотнее без заголовка «Что сделать?», все промежутки теснее,
	// чипы, заголовок и кнопки столбца ещё мельче.
	tightPanel bool
	tight      bool
	tiny       bool
}

// lockDensities — плотности по шагам уплотнения: первая — макет, каждая следующая — ещё один шаг.
func lockDensities(c LockContent) []lockDensity {
	d := lockDensity{sticker: lockStickerPx, promo: lockPromoPx, gap: lockGapPx, top: lockTopPx, tilesPct: 100}
	steps := []func(*lockDensity){
		func(d *lockDensity) { d.sticker, d.promo = lockSticker2Px, lockPromo2Px },              // (1)
		func(d *lockDensity) { d.sticker, d.promoSide = lockSticker3Px, true },                  // (1)
		func(d *lockDensity) { d.gap, d.top = lockGapTightPx, lockTopTightPx },                  // (2)
		func(d *lockDensity) { d.titlePx = lockTitle2Px },                                       // (3)
		func(d *lockDensity) { d.titlePx = lockTitle3Px },                                       // (3)
		func(d *lockDensity) { d.sticker, d.beside = lockBesidePx, true },                       // (4)
		func(d *lockDensity) { d.sticker, d.beside, d.promo, d.promoSide = 0, false, 0, false }, // (5)
		func(d *lockDensity) { d.tilesPct = 75 },                                                // (6)
		func(d *lockDensity) { d.noHint = true },                                                // (7)
		func(d *lockDensity) { d.densePanel = true },                                            // (8)
		func(d *lockDensity) { d.smallChips = true },                                            // (9)
		func(d *lockDensity) { d.smallBtns = true },                                             // (10)
		func(d *lockDensity) { d.smallExits = true },                                            // (11)
		func(d *lockDensity) { // (12)
			if c.Rest != nil && c.Panel != nil {
				d.noRestMsg, d.tilesPct = true, 60
			}
		},
		func(d *lockDensity) { d.tightPanel = true },                                        // (13)
		func(d *lockDensity) { d.tight, d.top, d.gap = true, lockTopTinyPx, lockGapTinyPx }, // (14)
		func(d *lockDensity) { d.tiny, d.titlePx = true, lockTitle4Px },                     // (15)
	}
	out := []lockDensity{d}
	for _, f := range steps {
		f(&d)
		out = append(out, d)
	}
	return out
}

// FitLock раскладывает содержимое c при dpi в области area (основной монитор): макет, а если середина с
// промежутком не входит над выходами — с шагами уплотнения (Steps), пока не войдёт.
func FitLock(dpi int, area Rect, c LockContent, measure PlaqueMeasure) LockLayout {
	type mkey struct {
		px, weight int
		w          int32
		s          string
	}
	memo := map[mkey][2]int32{}
	meas := func(px, weight int, w int32, s string) (int32, int32) {
		k := mkey{px, weight, w, s}
		r, ok := memo[k]
		if !ok {
			r[0], r[1] = measure(px, weight, w, s)
			memo[k] = r
		}
		return r[0], r[1]
	}
	var l LockLayout
	for i, d := range lockDensities(c) {
		l = layoutLock(dpi, area, c, meas, d)
		l.Steps = i
		if l.MiddleBottom+l.ExitsGap <= l.ExitsTop {
			break
		}
	}
	return l
}

// lockColumnSize — высота, ширина и подпись кнопки столбца при 96 dpi; small — уплотнённая (шаг 10), tiny —
// ещё ниже (шаг 15).
func lockColumnSize(b LockBtn, small, tiny bool) (h, w, px int) {
	defer func() {
		if tiny {
			h, px = 40, min(px, 16)
		}
	}()
	switch {
	case b.View.Button == ButtonAskMore:
		h, w, px = 60, lockColWPx, b.Px
		if small {
			h, px = 48, 18
		}
	case b.View.Button == ButtonSpendBonus || b.View.Button == ButtonPostpone:
		h, w, px = 56, lockColWPx, b.Px
		if small {
			h, px = 46, 17
		}
	case b.View.Main:
		h, w, px = 54, lockMainWPx, b.Px
		if small {
			h, px = 46, 17
		}
	default:
		h, w, px = 52, lockColWPx, b.Px
		if small {
			h, px = 44, 15
		}
	}
	return h, w, px
}

// layoutLock — раскладка при плотности d.
func layoutLock(dpi int, area Rect, c LockContent, meas PlaqueMeasure, d lockDensity) LockLayout {
	s := func(px int) int32 { return Scaled(px, dpi) }
	colGap, exitsGap := s(lockColGapPx), s(lockExitsGapPx)
	if d.tight {
		colGap, exitsGap = s(lockColGap2Px), s(lockExitsGap2Px)
	}
	l := LockLayout{Area: area, Chips: []LockChipLayout{}, Buttons: []LockBtnLayout{},
		ExitsGap: exitsGap, Border: s(lockBorderPx), Hi: s(lockHiPx), Shadow: s(lockShadowPx),
		BtnRadius: s(lockBtnRadiusPx), BtnStrip: s(lockBtnStripPx), BtnHi: s(lockBtnHiPx), BtnShadow: s(lockBtnShadowPx),
		ChipRadius: s(lockChipRadiusPx), PanelRadius: s(lockPanelRadiusPx), FieldRadius: s(lockFieldRadiusPx), FieldHi: s(lockHiPx),
		TileRadius: s(restTileRadiusPx), TileHi: s(restTileHiPx), TileShadow: s(restTileShadowPx),
		MsgRadius: s(restNoteRadiusPx), MsgBadgeRadius: s((restNoteBadgePx*3 + 5) / 10), MsgGlyph: s(restNoteGlyphPx),
		DetailPx: lockDetailPx, HintPx: lockHintPx, NoticePx: lockNoticePx, BtnHintPx: lockBtnHintPx,
		PanelTitlePx: lockPanelTitlePx, QuestionPx: lockQuestionPx, FieldLabelPx: lockFieldLabelPx, FieldPx: lockFieldTextPx,
		ErrorPx: lockErrorPx, PromoPx: lockPromoTextPx, UntilPx: restAgainPx, LabelPx: restTileLabelPx, MsgPx: restNoteTextPx}
	maxW := max(s(100), area.Right-area.Left-2*s(lockMarginPx))
	textW := min(s(lockTextMaxWPx), maxW)
	cx := area.Left + (area.Right-area.Left)/2
	center := func(w, top, h int32) Rect {
		left := cx - w/2
		return Rect{Left: left, Top: top, Right: left + w, Bottom: top + h}
	}
	gap := s(d.gap)
	y := area.Top + s(d.top)
	started := false
	next := func() {
		if started {
			y += gap
		}
		started = true
	}
	text := func(px, weight int, w int32, str string) Rect {
		if str == "" {
			return Rect{}
		}
		next()
		tw, th := meas(px, weight, w, str)
		r := center(min(tw, w), y, th)
		y += th
		return r
	}

	// Шапка: талисман и заголовок.
	l.TitlePx = c.TitlePx
	if d.titlePx > 0 && d.titlePx < l.TitlePx {
		l.TitlePx = d.titlePx
	}
	l.TitleStroke, l.TitleDrop = s(3), s(max(2, (l.TitlePx+8)/16))
	if l.TitlePx >= 40 {
		l.TitleStroke = s(4)
	}
	hasSticker := c.Sticker != "" && d.sticker > 0
	if hasSticker && !d.beside {
		px := min(s(d.sticker), StickerFramePx)
		next()
		l.Sticker, l.StickerPx = center(px, y, px), px
		y += px
	}
	titleW := min(s(lockTitleMaxWPx), maxW)
	if hasSticker && d.beside && c.Title != "" {
		px, bg := min(s(d.sticker), StickerFramePx), s(lockBesideGapPx)
		tw, th := meas(l.TitlePx, 900, titleW-px-bg, c.Title)
		next()
		rowH := max(px, th)
		left := cx - (px+bg+tw)/2
		st, tt := y+(rowH-px)/2, y+(rowH-th)/2
		l.Sticker, l.StickerPx, l.StickerBeside = Rect{left, st, left + px, st + px}, px, true
		l.Title = Rect{left + px + bg, tt, left + px + bg + tw, tt + th}
		y += rowH
	} else {
		l.Title = text(l.TitlePx, 900, titleW, c.Title)
	}
	l.Detail = text(lockDetailPx, 600, textW, c.Detail)

	// Перерыв: плитки, «Можно снова в …», сообщение родителя.
	if c.Rest != nil {
		l.Rest = layoutRest(dpi, c.Rest, meas, d, maxW, cx, &y, next, &l)
	}

	// Чипы в ряд через 12; не входят — следующим рядом.
	if len(c.Chips) > 0 {
		l.layoutChips(dpi, c.Chips, meas, d, maxW, cx, &y, next)
	}
	if !d.noHint {
		l.Hint = text(lockHintPx, 600, textW, c.Hint)
	}
	l.Notice = text(lockNoticePx, 700, textW, c.Notice)

	// Выходы у низа: ряд по центру через 14, не входят — ещё ряд.
	exits := l.layoutExits(dpi, c.Exits, meas, d, maxW, cx)

	// Середина: стикер ответа, панель, столбец и ряд.
	if started {
		y += gap
	}
	l.ControlsTop = y
	low := y
	card := c.Panel != nil || c.Promo != nil
	if c.Promo != nil && card && d.promo > 0 && !d.promoSide {
		px := min(s(d.promo), StickerFramePx)
		l.PromoSticker, l.PromoStickerPx = center(px, y, px), px
		y += px - s(lockPromoOverPx)
	}
	if card {
		y = l.layoutPanel(dpi, c, meas, d, maxW, cx, y)
		low = l.Panel.Bottom + l.Shadow
	}
	if len(c.Column) > 0 || len(c.Row) > 0 {
		switch {
		case card:
			y += colGap
		case c.Rest != nil:
			y += s(lockRestColTopPx)
		default:
			y += s(lockColTopPx)
		}
	}
	hint := func(b LockBtn, lb *LockBtnLayout) {
		if b.Hint == "" {
			return
		}
		y += s(lockBtnHintGapPx)
		hw, hh := meas(lockBtnHintPx, 600, textW, b.Hint)
		lb.Hint = center(min(hw, textW), y, hh)
		y += hh
		low = max(low, y)
	}
	for i, b := range c.Column {
		if i > 0 {
			y += colGap
		}
		h, w, px := lockColumnSize(b, d.smallBtns, d.tiny)
		lb := LockBtnLayout{Rect: center(min(s(w), maxW), y, s(h)), Px: px}
		if b.Coin {
			lb.Coin = s(28)
			if d.smallBtns {
				lb.Coin = s(24)
			}
			if d.tiny {
				lb.Coin = s(22)
			}
		}
		y += s(h)
		low = max(low, y+l.BtnShadow)
		hint(b, &lb)
		l.Buttons = append(l.Buttons, lb)
	}
	if len(c.Row) > 0 {
		if len(c.Column) > 0 {
			y += colGap
		}
		h96, pad96 := 52, 22 // поля по бокам — round(h·0,42)
		if d.smallBtns {
			h96, pad96 = 44, 18
		}
		if d.tiny {
			h96, pad96 = 40, 17
		}
		h := s(h96)
		widths := make([]int32, len(c.Row))
		total, hints := colGap*int32(len(c.Row)-1), false
		pxs := make([]int, len(c.Row))
		for i, b := range c.Row {
			pxs[i] = b.Px
			if d.smallBtns {
				pxs[i] = 15
			}
			if d.tiny {
				pxs[i] = 14
			}
			tw, _ := meas(pxs[i], 900, maxW, b.View.Label)
			widths[i] = min(tw+2*s(pad96)+2*l.Border, maxW)
			total += widths[i]
			hints = hints || b.Hint != ""
		}
		if total <= maxW && !hints {
			x := cx - total/2
			for i := range c.Row {
				l.Buttons = append(l.Buttons, LockBtnLayout{Rect: Rect{x, y, x + widths[i], y + h}, Px: pxs[i]})
				x += widths[i] + colGap
			}
			y += h
			low = max(low, y+l.BtnShadow)
		} else {
			for i, b := range c.Row {
				if i > 0 {
					y += colGap
				}
				lb := LockBtnLayout{Rect: center(widths[i], y, h), Px: pxs[i]}
				y += h
				low = max(low, y+l.BtnShadow)
				hint(b, &lb)
				l.Buttons = append(l.Buttons, lb)
			}
		}
	}
	// Стикер ответа сбоку от панели (низкий экран): верхом на уровне панели, не ниже выходов.
	if c.Promo != nil && card && d.promo > 0 && d.promoSide {
		w := l.Panel.Right - l.Panel.Left
		size, st, _ := PromoSide(dpi, Rect{area.Left, area.Top, area.Right, l.ExitsTop - l.ExitsGap}, w, l.Panel.Top, 0)
		if cp := min(s(d.promo), StickerFramePx); size > cp {
			st = Rect{st.Left + (size-cp)/2, st.Top, st.Left + (size-cp)/2 + cp, st.Top + cp}
			size = cp
		}
		if size > 0 {
			l.PromoSticker, l.PromoStickerPx = st, size
			low = max(low, st.Bottom)
		}
	}
	l.MiddleBottom = low
	// Верх середины: стикер ответа над панелью, панель или первая кнопка (П8).
	for _, r := range []Rect{l.PromoSticker, l.Panel} {
		if r != (Rect{}) {
			l.ControlsTop = min(l.ControlsTop, r.Top)
		}
	}
	if len(l.Buttons) > 0 && c.Panel == nil && c.Promo == nil {
		l.ControlsTop = l.Buttons[0].Rect.Top
	}
	l.Buttons = append(l.Buttons, exits...)
	return l
}

// layoutRest — плитки перерыва, «Можно снова в …» и сообщение родителя в шапке с y; next — промежуток перед
// блоком.
func layoutRest(dpi int, r *LockRestContent, meas PlaqueMeasure, d lockDensity, maxW, cx int32, y *int32, next func(), l *LockLayout) *LockRestLayout {
	s := func(px int) int32 { return Scaled(px, dpi) }
	k := func(px int) int32 { return Scaled(px*d.tilesPct/100, dpi) }
	rs := &LockRestLayout{DigitPx: restDigitPx * d.tilesPct / 100, ColonPx: restColonPx * d.tilesPct / 100, MsgLines: []Rect{}, MsgText: []string{}}
	tw, th, pg, ig := k(restTileWPx), k(restTileHPx), k(restPairGapPx), k(restItemGapPx)
	colonW, _ := meas(rs.ColonPx, 900, maxW, ":")
	colonW = max(colonW, s(restColonMinPx))
	pairW := 2*tw + pg
	rowW := 3*pairW + 2*colonW + 4*ig
	_, labelH := meas(restTileLabelPx, 700, pairW, boardTileLabels[2])
	next()
	x := cx - rowW/2
	for g := 0; g < 3; g++ {
		rs.Tiles[2*g] = Rect{x, *y, x + tw, *y + th}
		rs.Tiles[2*g+1] = Rect{x + tw + pg, *y, x + pairW, *y + th}
		lt := *y + th + s(restTileLabelGapPx)
		rs.Labels[g] = Rect{x, lt, x + pairW, lt + labelH}
		x += pairW
		if g < 2 {
			x += ig
			rs.Colons[g] = Rect{x, *y, x + colonW, *y + th}
			x += colonW + ig
		}
	}
	*y += th + s(restTileLabelGapPx) + labelH
	if r.Until != "" {
		next()
		uw, uh := meas(restAgainPx, 900, maxW, r.Until)
		uw = min(uw, maxW)
		rs.Until = Rect{cx - uw/2, *y, cx - uw/2 + uw, *y + uh}
		*y += uh
	}
	if r.Message == "" || d.noRestMsg {
		return rs
	}
	pw := min(s(restNoteMaxWPx), maxW)
	badge, bgap, padH, padV := s(restNoteBadgePx), s(restNoteGapPx), s(restNotePadHPx), s(restNotePadVPx)
	lineW := max(s(40), pw-2*l.Border-2*padH-badge-bgap)
	fits := func(line string) bool {
		w, _ := meas(restNoteTextPx, 700, 1<<20, line)
		return w <= lineW
	}
	lines := WrapMessage(r.Message, restMessageLines, fits)
	if len(lines) == 0 {
		return rs
	}
	hs := make([]int32, len(lines))
	var linesH, widest int32
	for i, line := range lines {
		w, h := meas(restNoteTextPx, 700, lineW, line)
		hs[i], linesH, widest = h, linesH+h, max(widest, min(w, lineW))
	}
	contentH := max(badge, linesH)
	w := 2*l.Border + 2*padH + badge + bgap + widest
	h := 2*l.Border + 2*padV + contentH
	next()
	left := cx - w/2
	rs.MsgPanel = Rect{left, *y, left + w, *y + h}
	bl, bt := left+l.Border+padH, *y+l.Border+padV+(contentH-badge)/2
	rs.MsgBadge = Rect{bl, bt, bl + badge, bt + badge}
	ty := *y + l.Border + padV + (contentH-linesH)/2
	for i, line := range lines {
		rs.MsgLines = append(rs.MsgLines, Rect{bl + badge + bgap, ty, bl + badge + bgap + widest, ty + hs[i]})
		rs.MsgText = append(rs.MsgText, line)
		ty += hs[i]
	}
	*y += h
	return rs
}

// layoutChips кладёт чипы рядами через 12 по центру с y.
func (l *LockLayout) layoutChips(dpi int, chips []LockChip, meas PlaqueMeasure, d lockDensity, maxW, cx int32, y *int32, next func()) {
	s := func(px int) int32 { return Scaled(px, dpi) }
	px, badge, glyph, padL, padV, padR, bgap := 18, 36, 20, 8, 8, 16, 10
	if d.smallChips {
		px, badge, glyph, padL, padV, padR, bgap = 15, 28, 16, 6, 6, 12, 8
	}
	if d.tiny {
		px, badge, glyph, padL, padV, padR, bgap = 13, 24, 14, 4, 4, 8, 6
	}
	l.ChipPx, l.BadgePx, l.BadgeGlyph, l.BadgeRadius = px, s(badge), s(glyph), s((badge*3+5)/10)
	fixed := 2*l.Border + s(padL) + s(badge) + s(bgap) + s(padR)
	avail := max(s(40), maxW-fixed)
	type chipM struct{ w, h, tw, th int32 }
	ms := make([]chipM, len(chips))
	for i, ch := range chips {
		tw, th := meas(px, 800, avail, ch.Text)
		tw = min(tw, avail)
		ms[i] = chipM{fixed + tw, 2*l.Border + 2*s(padV) + max(s(badge), th), tw, th}
	}
	next()
	cg, rg := s(lockChipGapPx), s(lockChipGapPx)
	if d.tight {
		rg = s(lockGapTinyPx)
	}
	for i := 0; i < len(ms); {
		j, rowW, rowH := i, int32(0), int32(0)
		for j < len(ms) && (j == i || rowW+cg+ms[j].w <= maxW) {
			if j > i {
				rowW += cg
			}
			rowW += ms[j].w
			rowH = max(rowH, ms[j].h)
			j++
		}
		if i > 0 {
			*y += rg
		}
		x := cx - rowW/2
		for k := i; k < j; k++ {
			m := ms[k]
			top := *y + (rowH-m.h)/2
			bl, bt, tt := x+l.Border+s(padL), top+(m.h-s(badge))/2, top+(m.h-m.th)/2
			tl := bl + s(badge) + s(bgap)
			l.Chips = append(l.Chips, LockChipLayout{Panel: Rect{x, top, x + m.w, top + m.h},
				Badge: Rect{bl, bt, bl + s(badge), bt + s(badge)}, Text: Rect{tl, tt, tl + m.tw, tt + m.th}})
			x += m.w + cg
		}
		*y += rowH
		i = j
	}
}

// layoutExits — выходы рядами по центру у низа области; ExitsTop — верх верхнего ряда.
func (l *LockLayout) layoutExits(dpi int, exits []LockBtn, meas PlaqueMeasure, d lockDensity, maxW, cx int32) []LockBtnLayout {
	s := func(px int) int32 { return Scaled(px, dpi) }
	h96, pad96, bottom, rowGap := 44, 18, lockExitBottomPx, lockExitRowGapPx // поля по бокам — round(h·0,42)
	if d.smallExits {
		// Ruling T1-1: выходы 40, а не 38 (П3): кнопки не ниже 40 px при 96 dpi (Review Focus 6); подпись 14.
		h96, pad96, bottom = 40, 17, lockExitBottom2Px
	}
	if d.tight {
		bottom, rowGap = lockExitBottom3Px, lockColGap2Px
	}
	h := s(h96)
	out := make([]LockBtnLayout, len(exits))
	widths := make([]int32, len(exits))
	pxs := make([]int, len(exits))
	for i, b := range exits {
		pxs[i] = b.Px
		if d.smallExits {
			pxs[i] = min(b.Px, 14)
		}
		tw, _ := meas(pxs[i], 900, maxW, b.View.Label)
		widths[i] = min(tw+2*s(pad96)+2*l.Border, maxW)
	}
	var rows [][2]int // [начало, конец)
	for i := 0; i < len(exits); {
		j, w := i, int32(0)
		for j < len(exits) && (j == i || w+s(lockExitGapPx)+widths[j] <= maxW) {
			if j > i {
				w += s(lockExitGapPx)
			}
			w += widths[j]
			j++
		}
		rows = append(rows, [2]int{i, j})
		i = j
	}
	n := int32(len(rows))
	top := l.Area.Bottom - s(bottom) - n*h - max(0, n-1)*s(rowGap)
	l.ExitsTop = l.Area.Bottom - s(bottom)
	if n > 0 {
		l.ExitsTop = top
	}
	for _, r := range rows {
		var w int32
		for k := r[0]; k < r[1]; k++ {
			if k > r[0] {
				w += s(lockExitGapPx)
			}
			w += widths[k]
		}
		x := cx - w/2
		for k := r[0]; k < r[1]; k++ {
			out[k] = LockBtnLayout{Rect: Rect{x, top, x + widths[k], top + h}, Px: pxs[k], Exit: true}
			x += widths[k] + s(lockExitGapPx)
		}
		top += h + s(rowGap)
	}
	return out
}

// layoutPanel — карточка панели с верхом y: надпись ответа на промокод, заголовок, вопрос, подпись поля,
// поле и ошибка, ряды кнопок; возвращает низ карточки. Кнопки панели — в l.Buttons.
func (l *LockLayout) layoutPanel(dpi int, c LockContent, meas PlaqueMeasure, d lockDensity, maxW, cx, y int32) int32 {
	s := func(px int) int32 { return Scaled(px, dpi) }
	pad, pg, fieldH, btnH := s(20), s(14), s(54), s(52)
	if d.densePanel {
		pad, pg, fieldH, btnH = s(14), s(10), s(48), s(46)
	}
	if d.tightPanel {
		pad, pg, fieldH, btnH = s(10), s(8), s(44), s(40)
		l.PromoPx = 20
	}
	pw := min(s(lockPanelWPx), maxW)
	left := cx - pw/2
	il, iw := left+l.Border+pad, pw-2*(l.Border+pad)
	icx := il + iw/2
	cy := y + l.Border + pad
	first := true
	nextIn := func() {
		if !first {
			cy += pg
		}
		first = false
	}
	ctext := func(px, weight int, str string) Rect {
		if str == "" {
			return Rect{}
		}
		nextIn()
		tw, th := meas(px, weight, iw, str)
		tw = min(tw, iw)
		r := Rect{icx - tw/2, cy, icx - tw/2 + tw, cy + th}
		cy += th
		return r
	}
	if c.Promo != nil {
		l.PromoText = ctext(l.PromoPx, 900, c.Promo.Text)
	}
	if p := c.Panel; p != nil {
		if !d.tightPanel {
			l.PanelTitle = ctext(lockPanelTitlePx, 900, p.Title) // шаг 13: заголовок «Что сделать?» — первым в жертву
		}
		l.Question = ctext(lockQuestionPx, 700, p.Question)
		if p.FieldLabel != "" {
			nextIn()
			_, lh := meas(lockFieldLabelPx, 800, iw, p.FieldLabel)
			l.FieldLabel = Rect{il, cy, il + iw, cy + lh}
			cy += lh + s(lockFieldGapPx)
			l.Field = Rect{il, cy, il + iw, cy + fieldH}
			cy += fieldH
			if p.Error != "" {
				cy += s(lockFieldGapPx)
				_, eh := meas(lockErrorPx, 700, iw, p.Error)
				l.FieldError = Rect{il, cy, il + iw, cy + eh}
				cy += eh
			}
		}
		for _, row := range p.Rows {
			if len(row) == 0 {
				continue
			}
			nextIn()
			n, bg := int32(len(row)), s(lockPanelBtnGapPx)
			bw := (iw - bg*(n-1)) / n
			x := il
			var hintH int32
			lbs := make([]LockBtnLayout, len(row))
			for k, b := range row {
				r := x + bw
				if k == len(row)-1 {
					r = il + iw
				}
				lbs[k] = LockBtnLayout{Rect: Rect{x, cy, r, cy + btnH}, Px: b.Px}
				if b.Hint != "" {
					_, hh := meas(lockBtnHintPx, 600, r-x, b.Hint)
					ht := cy + btnH + s(lockBtnHintGapPx)
					lbs[k].Hint = Rect{x, ht, r, ht + hh}
					hintH = max(hintH, s(lockBtnHintGapPx)+hh)
				}
				x = r + bg
			}
			l.Buttons = append(l.Buttons, lbs...)
			cy += btnH + hintH
		}
	}
	bottom := cy + pad + l.Border
	l.Panel = Rect{left, y, left + pw, bottom}
	return bottom
}

// NoteLock — экран под плашкой сообщения родителя (П8): заголовок и верх середины в координатах экрана
// (сдвиг виртуального экрана dx, dy), насколько шапку можно поднять (не ближе edge к верху области) и
// середину опустить (не ближе ExitsGap к выходам).
func (l LockLayout) NoteLock(edge, dx, dy int32) NoteLock {
	g := NoteLock{ControlsTop: l.ControlsTop + dy}
	if l.Title != (Rect{}) {
		g.Title = Rect{Left: l.Title.Left + dx, Top: l.Title.Top + dy, Right: l.Title.Right + dx, Bottom: l.Title.Bottom + dy}
	}
	top := l.ControlsTop
	for _, r := range []Rect{l.Sticker, l.Title} {
		if r.Bottom > r.Top {
			top = min(top, r.Top)
		}
	}
	g.MaxUp = max(0, top-(l.Area.Top+edge))
	g.MaxDown = max(0, l.ExitsTop-l.ExitsGap-l.MiddleBottom)
	return g
}

// Spread раздвигает экран под плашку сообщения: шапка вверх на up, середина вниз на down, выходы на месте.
// Срезы копируются: исходная раскладка не меняется.
func (l LockLayout) Spread(up, down int32) LockLayout {
	up, down = max(0, up), max(0, down)
	mv := func(r Rect, d int32) Rect {
		if r == (Rect{}) {
			return r
		}
		r.Top += d
		r.Bottom += d
		return r
	}
	n := l
	n.Sticker, n.Title, n.Detail = mv(l.Sticker, -up), mv(l.Title, -up), mv(l.Detail, -up)
	n.Hint, n.Notice = mv(l.Hint, -up), mv(l.Notice, -up)
	n.Chips = make([]LockChipLayout, len(l.Chips))
	for i, ch := range l.Chips {
		n.Chips[i] = LockChipLayout{Panel: mv(ch.Panel, -up), Badge: mv(ch.Badge, -up), Text: mv(ch.Text, -up)}
	}
	if l.Rest != nil {
		rs := *l.Rest
		for i := range rs.Tiles {
			rs.Tiles[i] = mv(rs.Tiles[i], -up)
		}
		for i := range rs.Labels {
			rs.Labels[i] = mv(rs.Labels[i], -up)
		}
		for i := range rs.Colons {
			rs.Colons[i] = mv(rs.Colons[i], -up)
		}
		rs.Until, rs.MsgPanel, rs.MsgBadge = mv(rs.Until, -up), mv(rs.MsgPanel, -up), mv(rs.MsgBadge, -up)
		rs.MsgLines = make([]Rect, len(l.Rest.MsgLines))
		for i, r := range l.Rest.MsgLines {
			rs.MsgLines[i] = mv(r, -up)
		}
		rs.MsgText = append([]string{}, l.Rest.MsgText...)
		n.Rest = &rs
	}
	n.Panel, n.PanelTitle, n.Question = mv(l.Panel, down), mv(l.PanelTitle, down), mv(l.Question, down)
	n.FieldLabel, n.Field, n.FieldError = mv(l.FieldLabel, down), mv(l.Field, down), mv(l.FieldError, down)
	n.PromoSticker, n.PromoText = mv(l.PromoSticker, down), mv(l.PromoText, down)
	n.Buttons = make([]LockBtnLayout, len(l.Buttons))
	for i, b := range l.Buttons {
		if !b.Exit {
			b.Rect, b.Hint = mv(b.Rect, down), mv(b.Hint, down)
		}
		n.Buttons[i] = b
	}
	n.ControlsTop += down
	n.MiddleBottom += down
	return n
}
