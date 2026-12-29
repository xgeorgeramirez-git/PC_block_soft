package guard

import (
	"strings"

	"pcblock/internal/ipc"
	"pcblock/internal/systray"
)

// Короткие плашки стража, «Осталась 1 минута» и табло 30/15/5 минут и «ПОРА ОТДОХНУТЬ» в стиле «Игрового
// лобби» (ТЗ 8.0 п. 1, 8.2.2; D-127, D-131; макет — plans/design-0.8.7/plates.py, boards.py): та же панель,
// что у плашек про программы (plaque.go), слева стикер, заголовок крупно с обводкой. Здесь — чистые числа:
// что нарисовать по плашке модели (LobbyOf) и раскладка каждого вида; рисунок — plaquerender.go и
// lobbyrender.go, окно — plaque_windows.go. Сроки показа, звуки, кнопки и место (правый нижний угол)
// прежние.

// LobbyShape — вид окна «Игрового лобби».
type LobbyShape int

const (
	LobbyPlaque LobbyShape = iota // плашка про программы и сайты (8.2.4, 8.2.5)
	LobbyShort                    // короткая плашка: «Добавлено N минут», «Пауза …», «Не получилось»
	LobbyMinute                   // «Осталась 1 минута»: отсчёт и кнопки, без крестика
	LobbyBoard                    // табло 30/15/5 минут и «ПОРА ОТДОХНУТЬ»: плитки до события
)

// Цвета новых плашек и табло, 0xRRGGBB (макет 0.8.7: common.py, boards.py, kit.py).
const (
	LobbyGoodRGB  = 0x9FF0C4 // заголовок «Добавлено», «Запретные часы сегодня не действуют»
	LobbyWaitRGB  = 0xFFE066 // «Пауза …», «Осталась 1 минута», заголовок табло при 15 мин и меньше
	LobbyBadRGB   = 0xFFB199 // «Убрано», «Не получилось», цифры табло при 15 мин и меньше
	LobbyWhiteRGB = 0xFFFFFF // «Пауза закончилась», цифры и заголовок табло больше 15 мин
	LobbyHintRGB  = 0xC7D4FF // подсказка, подписи плиток, двоеточия
	LobbyTileRGB  = 0x0A1A55 // плитка табло
	LobbyTileHi   = 0x2D4DC0 // блик плитки сверху
	LobbyGameRGB  = 0xFF6A4A // значок «Игры»
	LobbyVideoRGB = 0x3D86FF // значок «Видео и соцсети»
	LobbyNightRGB = 0x7B6CFF // значок «Ночь»
)

// Тона кнопок плашки 1 мин (kit.py BTN): золотая «Попросить ещё», зелёная «Взять из копилки».
const (
	lobbyGold = iota
	lobbyGreen
)

// Значки разделов табло (kit.py G): игры, видео, ночь.
const (
	TagGame  = "game"
	TagVideo = "video"
	TagNight = "moon"
)

// lobbyTag — подпись и цвет значка раздела; ok — значок известен.
func lobbyTag(tag string) (label string, rgb uint32, ok bool) {
	switch tag {
	case TagGame:
		return "Игры", LobbyGameRGB, true
	case TagVideo:
		return "Видео и соцсети", LobbyVideoRGB, true
	case TagNight:
		return "Ночь", LobbyNightRGB, true
	}
	return "", 0, false
}

// Стикеры новых плашек и табло (ТЗ 8.0 п. 1).
const (
	stickerAdded       = "017" // «Добавлено N минут»
	stickerRemoved     = "023" // «Убрано N минут», «Доп. время убрано»
	stickerPause       = "050" // «Пауза …»
	stickerPauseEnded  = "093" // «Пауза закончилась»
	stickerNoForbidden = "033" // «Запретные часы сегодня не действуют»
	stickerFailed      = "084" // «Не получилось»
	stickerOneMinute   = "031" // «Осталась 1 минута»
	stickerCalm        = "093" // табло: больше 15 минут
	stickerWorried     = "031" // табло: 15 минут и меньше
	stickerForbidden   = "104" // табло перед запретными часами
	stickerRest        = "112" // «ПОРА ОТДОХНУТЬ»
)

// boardSticker — стикер табло: отдых 112, перед запретными часами 104, иначе по остатку тем же правилом,
// что цвет цифр (systray.TimeCountdown: минуты вверх, граница 15): больше 15 минут 093, иначе 031.
func boardSticker(rest, forbidden bool, st systray.Status) string {
	switch {
	case rest:
		return stickerRest
	case forbidden:
		return stickerForbidden
	case st == systray.StatusLow || st == systray.StatusOut:
		return stickerWorried
	}
	return stickerCalm
}

// LobbyContent — что нарисовать в окне «Игрового лобби» по плашке модели.
type LobbyContent struct {
	Shape       LobbyShape
	Title, Text string // заголовок и строка под ним (у табло — строка под заголовком над плитками)
	Count, Hint string // плашка 1 мин: отсчёт «00:59» и подсказка под кнопками
	Accent      uint32 // цвет заголовка
	Tag         string // значок раздела табло: TagGame, TagVideo, TagNight или ""
	// Табло: цифры плиток (по две) и их цвет.
	Hours, Minutes, Seconds string
	DigitRGB                uint32
	Ask                     ButtonView   // «Попросить сейчас»; Button == ButtonNone — кнопки нет
	Btns                    []ButtonView // кнопки плашки 1 мин рядом; не nil
	Close                   Button       // крестик: ButtonPlateClose или ButtonWarningClose; ButtonNone — нет
}

// LobbyShapeOf — вид окна для плашки w.
func LobbyShapeOf(w *WarningView) LobbyShape {
	switch {
	case w.Board != nil:
		return LobbyBoard
	case w.Kind == ipc.PlateOneMinute || w.Kind == "" && w.Threshold == 1:
		return LobbyMinute
	}
	if _, ok := PlaqueStyleOf(w.Kind, w.Allowed); ok {
		return LobbyPlaque
	}
	return LobbyShort
}

// twoDigitClock — «0:59» модели как «00:59» плашки 1 мин (макет: две цифры минут).
func twoDigitClock(s string) string {
	if i := strings.IndexByte(s, ':'); i == 1 {
		return "0" + s
	}
	return s
}

// LobbyOf собирает содержимое окна для плашки w (не nil): тексты, цвета и кнопки по виду.
func LobbyOf(w *WarningView) LobbyContent {
	c := LobbyContent{Shape: LobbyShapeOf(w), Btns: []ButtonView{}, Accent: w.Accent}
	for _, b := range w.Buttons {
		switch b.Button {
		case ButtonPlateClose, ButtonWarningClose:
			c.Close = b.Button
		case ButtonAskNow:
			c.Ask = b
		default:
			c.Btns = append(c.Btns, b)
		}
	}
	switch c.Shape {
	case LobbyPlaque:
		st, _ := PlaqueStyleOf(w.Kind, w.Allowed)
		c.Title, c.Text, c.Accent = w.Title, w.Text, st.Accent
		c.Btns = []ButtonView{}
	case LobbyShort:
		c.Title, c.Text = w.Title, w.Sub
		if c.Title == "" {
			c.Title = w.Text
		}
	case LobbyMinute:
		c.Title, c.Text, c.Hint, c.Count = w.Title, w.Sub, w.Hint, twoDigitClock(w.Countdown)
		if c.Title == "" {
			c.Title = textWarn1
		}
		if c.Accent == 0 {
			c.Accent = LobbyWaitRGB
		}
		c.Close = ButtonNone // плашку 1 мин не закрыть (FR-9, D-55)
	case LobbyBoard:
		b := w.Board
		c.Title, c.Text, c.Tag = w.Title, w.Text, w.Tag
		if c.Title == "" {
			c.Title = strings.TrimSuffix(b.Title, ":")
		}
		c.Hours, c.Minutes, c.Seconds = b.Hours, b.Minutes, b.Seconds
		c.Accent, c.DigitRGB = LobbyWhiteRGB, LobbyWhiteRGB
		if b.Status == systray.StatusLow || b.Status == systray.StatusOut {
			c.Accent, c.DigitRGB = LobbyWaitRGB, LobbyBadRGB
		}
		c.Btns = onlyButton(c.Btns, ButtonPlatePostpone) // у табло кнопка одна: перенести перерыв (FB-54)
	}
	if c.Accent == 0 {
		c.Accent = LobbyWhiteRGB
	}
	return c
}

// onlyButton — из кнопок list только b (не nil).
func onlyButton(list []ButtonView, b Button) []ButtonView {
	out := []ButtonView{}
	for _, v := range list {
		if v.Button == b {
			out = append(out, v)
		}
	}
	return out
}

// lobbySpeech — заголовок окна плашки для экранного диктора (доступность): «заголовок: строка под ним»,
// пустые части без двоеточия (у плашек про программы и сайты заголовка часто нет — только текст). Цифры
// табло и отсчёт плашки 1 мин меняются каждую секунду — их диктору не повторять.
func lobbySpeech(c LobbyContent) string {
	if c.Title == "" || c.Text == "" {
		return c.Title + c.Text
	}
	return c.Title + ": " + c.Text
}

// Размеры новых видов при 96 dpi (макет 0.8.7). Короткая плашка: поля 16/54/16/14, стикер 96, зазор 14,
// заголовок 22 (900, обводка 3), зазор 6, текст 15. Плашка 1 мин: поля 16, стикер 96, отсчёт 44 (обводка
// 4), кнопки 48 (скругление 14, текст 15, поля 10, зазор 10), зазоры 14, подсказка 14. Табло: поля
// 16/16/18/16, стикер 84, зазор 12, справа от текста 40, значок 30 (скругление 9, глиф 17, зазор 8,
// подпись 14), плитки 52×66 (скругление 14, цифры 40, обводка 4), зазор пары 6, подписи 13 через 6,
// двоеточие 36, зазор 8, плитки под текстом через 12.
const (
	shortPadTopPx    = 16
	shortPadRightPx  = 54
	shortPadBottomPx = 16
	shortPadLeftPx   = 14
	shortStickerPx   = 96
	shortGapPx       = 14
	lobbyTitlePx     = 22
	lobbyTitleGapPx  = 6

	minutePadPx    = 16
	minuteCountPx  = 44
	minuteGapPx    = 14
	minuteBtnHPx   = 48
	minuteBtnRadPx = 14
	minuteBtnPx    = 15
	minuteBtnPadPx = 10
	minuteBtnGapPx = 10
	minuteHintPx   = 14

	boardPadPx       = 16
	boardPadBottomPx = 18
	boardStickerPx   = 84
	boardGapPx       = 12
	boardTextRightPx = 40
	boardTagPx       = 30
	boardTagRadPx    = 9
	boardTagGapPx    = 8
	boardTagTextPx   = 14
	boardTileWPx     = 52
	boardTileHPx     = 66
	boardTileRadPx   = 14
	boardDigitPx     = 40
	boardPairGapPx   = 6
	boardLabelGapPx  = 6
	boardLabelPx     = 13
	boardColonPx     = 36
	boardItemGapPx   = 8
	boardColonMinPx  = 8
)

// Подписи плиток табло (8.2.2 п. 1).
var boardTileLabels = [3]string{"часы", "минуты", "секунды"}

// lobbyBase — общие размеры панели «Лобби» при dpi (ширина 470, рамка, скругления, блик, крестик).
func lobbyBase(dpi int) PlaqueLayout {
	s := func(px int) int32 { return Scaled(px, dpi) }
	return PlaqueLayout{W: s(plaqueWidthPx), TitlePx: lobbyTitlePx, TextPx: PlaqueTextPx, BtnPx: minuteBtnPx,
		Radius: s(plaqueRadiusPx), Border: s(plaqueBorderPx), BtnRadius: s(minuteBtnRadPx), CloseRadius: s(plaqueCloseRadPx),
		Hi: s(plaqueHiPx), BtnStrip: s(plaqueBtnStripPx), BtnShadow: s(plaqueBtnShadowPx),
		CountPx: minuteCountPx, HintPx: minuteHintPx, TagPx: boardTagTextPx, DigitPx: boardDigitPx, ColonPx: boardColonPx,
		LabelPx: boardLabelPx, TileRadius: s(boardTileRadPx), TagRadius: s(boardTagRadPx)}
}

// lobbyFinish замыкает панель высотой panelH: тень, высота окна, крестик (withClose) и место в правом
// нижнем углу области area (поле 16, как у плашек про программы).
func lobbyFinish(dpi int, l *PlaqueLayout, panelH int32, withClose bool, area Rect) Rect {
	s := func(px int) int32 { return Scaled(px, dpi) }
	l.Panel = Rect{Left: 0, Top: 0, Right: l.W, Bottom: panelH}
	l.Shadow = Rect{Left: 0, Top: s(plaqueShadowPx), Right: l.W, Bottom: panelH + s(plaqueShadowPx)}
	l.H = l.Shadow.Bottom
	if withClose {
		cr := l.W - l.Border - s(plaqueCloseInPx)
		ct := l.Border + s(plaqueCloseInPx)
		l.Close = Rect{Left: cr - s(plaqueClosePx), Top: ct, Right: cr, Bottom: ct + s(plaqueClosePx)}
	}
	return Rect{Left: area.Right - s(plaqueMarginPx) - l.W, Top: area.Bottom - s(plaqueMarginPx) - l.H,
		Right: area.Right - s(plaqueMarginPx), Bottom: area.Bottom - s(plaqueMarginPx)}
}

// FitLobby раскладывает окно для содержимого c при dpi в правом нижнем углу области area.
func FitLobby(dpi int, area Rect, c LobbyContent, measure PlaqueMeasure) (PlaqueLayout, Rect) {
	switch c.Shape {
	case LobbyShort:
		return FitShortPlate(dpi, area, c.Title, c.Text, c.Close != ButtonNone, measure)
	case LobbyMinute:
		labels, tones := make([]string, 0, len(c.Btns)), make([]int, 0, len(c.Btns))
		for _, b := range c.Btns {
			labels, tones = append(labels, b.Label), append(tones, lobbyBtnTone(b.Button))
		}
		return FitMinutePlate(dpi, area, c.Title, c.Count, c.Text, c.Hint, labels, tones, measure)
	case LobbyBoard:
		if len(c.Btns) > 0 {
			return fitBoard(dpi, area, c.Tag, c.Title, c.Text, c.Btns[0].Label, lobbyBtnTone(c.Btns[0].Button), measure)
		}
		return FitBoard(dpi, area, c.Tag, c.Title, c.Text, measure)
	}
	label := ""
	if c.Ask.Button != ButtonNone {
		label = c.Ask.Label
	}
	return FitPlaque(dpi, area, c.Title, c.Text, label, measure)
}

// lobbyBtnTone — тон кнопки плашки 1 мин: «Взять из копилки» зелёная, остальные золотые (макет).
func lobbyBtnTone(b Button) int {
	if b == ButtonPlateSpendBonus {
		return lobbyGreen
	}
	return lobbyGold
}

// FitShortPlate раскладывает короткую плашку: стикер 96 слева, справа заголовок и строка под ним (text
// пусто — без строки); стикер и столбец по центру по высоте; withClose — крестик в правом верхнем углу.
// Длинный текст переносится, плашка выше.
func FitShortPlate(dpi int, area Rect, title, text string, withClose bool, measure PlaqueMeasure) (PlaqueLayout, Rect) {
	s := func(px int) int32 { return Scaled(px, dpi) }
	l := lobbyBase(dpi)
	side := min(s(shortStickerPx), StickerFramePx)
	left := l.Border + s(shortPadLeftPx)
	colL := left + side + s(shortGapPx)
	colR := l.W - l.Border - s(shortPadRightPx)
	colW := colR - colL
	_, titleH := measure(l.TitlePx, 900, colW, title)
	var textH int32
	colH := titleH
	if text != "" {
		_, textH = measure(l.TextPx, 600, colW, text)
		colH += s(lobbyTitleGapPx) + textH
	}
	contentH := max(side, colH)
	contentTop := l.Border + s(shortPadTopPx)
	st := contentTop + (contentH-side)/2
	l.Sticker = Rect{Left: left, Top: st, Right: left + side, Bottom: st + side}
	y := contentTop + (contentH-colH)/2
	l.Title = Rect{Left: colL, Top: y, Right: colR, Bottom: y + titleH}
	if text != "" {
		y = l.Title.Bottom + s(lobbyTitleGapPx)
		l.Text = Rect{Left: colL, Top: y, Right: colR, Bottom: y + textH}
	}
	place := lobbyFinish(dpi, &l, contentTop+contentH+s(shortPadBottomPx)+l.Border, withClose, area)
	return l, place
}

// FitMinutePlate раскладывает плашку «Осталась 1 минута»: сверху стикер 96 и столбец (заголовок, крупный
// отсчёт, строка), ниже кнопки рядом во всю ширину (не помещаются рядом — столбиком), ниже подсказка.
// Крестика нет.
func FitMinutePlate(dpi int, area Rect, title, count, text, hint string, labels []string, tones []int, measure PlaqueMeasure) (PlaqueLayout, Rect) {
	s := func(px int) int32 { return Scaled(px, dpi) }
	l := lobbyBase(dpi)
	left := l.Border + s(minutePadPx)
	right := l.W - l.Border - s(minutePadPx)
	rowW := right - left
	side := min(s(shortStickerPx), StickerFramePx)
	colL := left + side + s(shortGapPx)
	colW := right - colL
	_, titleH := measure(l.TitlePx, 900, colW, title)
	_, countH := measure(l.CountPx, 900, colW, count)
	var textH int32
	colH := titleH + s(lobbyTitleGapPx) + countH
	if text != "" {
		_, textH = measure(l.TextPx, 600, colW, text)
		colH += s(lobbyTitleGapPx) + textH
	}
	top := l.Border + s(minutePadPx)
	topH := max(side, colH)
	st := top + (topH-side)/2
	l.Sticker = Rect{Left: left, Top: st, Right: left + side, Bottom: st + side}
	y := top + (topH-colH)/2
	l.Title = Rect{Left: colL, Top: y, Right: right, Bottom: y + titleH}
	y = l.Title.Bottom + s(lobbyTitleGapPx)
	l.Count = Rect{Left: colL, Top: y, Right: right, Bottom: y + countH}
	if text != "" {
		y = l.Count.Bottom + s(lobbyTitleGapPx)
		l.Text = Rect{Left: colL, Top: y, Right: right, Bottom: y + textH}
	}
	bottom := top + topH
	n := min(len(labels), len(l.Btns))
	if n > 0 {
		l.NBtns = n
		bh, gap := s(minuteBtnHPx), s(minuteBtnGapPx)
		widths := make([]int32, n)
		sum := gap * int32(n-1)
		for i := 0; i < n; i++ {
			bw, _ := measure(l.BtnPx, 900, rowW, labels[i])
			widths[i] = bw + 2*s(minuteBtnPadPx) + 2*l.Border
			sum += widths[i]
			if i < len(tones) {
				l.BtnTones[i] = tones[i]
			}
		}
		y = bottom + s(minuteGapPx)
		if sum <= rowW {
			// Рядом: свободное место делится поровну (flex: 1 1 auto), последняя кнопка до края.
			extra := (rowW - sum) / int32(n)
			x := left
			for i := 0; i < n; i++ {
				r := x + widths[i] + extra
				if i == n-1 {
					r = right
				}
				l.Btns[i] = Rect{Left: x, Top: y, Right: r, Bottom: y + bh}
				x = r + gap
			}
			bottom = y + bh
		} else {
			for i := 0; i < n; i++ {
				l.Btns[i] = Rect{Left: left, Top: y, Right: right, Bottom: y + bh}
				y += bh + gap
			}
			bottom = y - gap
		}
		bottom += l.BtnShadow
	}
	if hint != "" {
		_, hintH := measure(l.HintPx, 600, rowW, hint)
		y = bottom + s(minuteGapPx)
		l.Hint = Rect{Left: left, Top: y, Right: right, Bottom: y + hintH}
		bottom = l.Hint.Bottom
	}
	place := lobbyFinish(dpi, &l, bottom+s(minutePadPx)+l.Border, false, area)
	return l, place
}

// FitBoard раскладывает табло: сверху стикер 84 и столбец (значок раздела с подписью, если tag известен,
// заголовок, строка), ниже по центру плитки «часы : минуты : секунды» с подписями; крестик справа вверху.
func FitBoard(dpi int, area Rect, tag, title, text string, measure PlaqueMeasure) (PlaqueLayout, Rect) {
	return fitBoard(dpi, area, tag, title, text, "", lobbyGold, measure)
}

// fitBoard — FitBoard с кнопкой label (тон tone) во всю ширину под плитками; label "" — без кнопки.
func fitBoard(dpi int, area Rect, tag, title, text, label string, tone int, measure PlaqueMeasure) (PlaqueLayout, Rect) {
	s := func(px int) int32 { return Scaled(px, dpi) }
	l := lobbyBase(dpi)
	left := l.Border + s(boardPadPx)
	right := l.W - l.Border - s(boardPadPx)
	side := min(s(boardStickerPx), StickerFramePx)
	colL := left + side + s(boardGapPx)
	colR := right - s(boardTextRightPx)
	colW := colR - colL
	_, _, hasTag := lobbyTag(tag)
	var colH, tagH, textH int32
	if hasTag {
		tagH = s(boardTagPx)
		colH += tagH + s(lobbyTitleGapPx)
	}
	_, titleH := measure(l.TitlePx, 900, colW, title)
	colH += titleH
	if text != "" {
		_, textH = measure(l.TextPx, 600, colW, text)
		colH += s(lobbyTitleGapPx) + textH
	}
	top := l.Border + s(boardPadPx)
	topH := max(side, colH)
	st := top + (topH-side)/2
	l.Sticker = Rect{Left: left, Top: st, Right: left + side, Bottom: st + side}
	y := top + (topH-colH)/2
	if hasTag {
		l.Tag = Rect{Left: colL, Top: y, Right: colL + tagH, Bottom: y + tagH}
		l.TagText = Rect{Left: l.Tag.Right + s(boardTagGapPx), Top: y, Right: colR, Bottom: y + tagH}
		y += tagH + s(lobbyTitleGapPx)
	}
	l.Title = Rect{Left: colL, Top: y, Right: colR, Bottom: y + titleH}
	if text != "" {
		y = l.Title.Bottom + s(lobbyTitleGapPx)
		l.Text = Rect{Left: colL, Top: y, Right: colR, Bottom: y + textH}
	}
	// Плитки: три пары по две, между парами двоеточие; ряд по центру панели.
	tw, th, pg, ig := s(boardTileWPx), s(boardTileHPx), s(boardPairGapPx), s(boardItemGapPx)
	colonW, _ := measure(l.ColonPx, 900, l.W, ":")
	colonW = max(colonW, s(boardColonMinPx))
	pairW := 2*tw + pg
	rowW := 3*pairW + 2*colonW + 4*ig
	tilesTop := top + topH + s(boardGapPx)
	_, labelH := measure(l.LabelPx, 700, pairW, boardTileLabels[2])
	x := (l.W - rowW) / 2
	for g := 0; g < 3; g++ {
		l.Tiles[2*g] = Rect{Left: x, Top: tilesTop, Right: x + tw, Bottom: tilesTop + th}
		l.Tiles[2*g+1] = Rect{Left: x + tw + pg, Top: tilesTop, Right: x + pairW, Bottom: tilesTop + th}
		lt := tilesTop + th + s(boardLabelGapPx)
		l.TileLabels[g] = Rect{Left: x, Top: lt, Right: x + pairW, Bottom: lt + labelH}
		x += pairW
		if g < 2 {
			x += ig
			l.Colons[g] = Rect{Left: x, Top: tilesTop, Right: x + colonW, Bottom: tilesTop + th}
			x += colonW + ig
		}
	}
	low := l.TileLabels[0].Bottom
	if label != "" {
		y := low + s(minuteGapPx)
		l.NBtns, l.BtnTones[0] = 1, tone
		l.Btns[0] = Rect{Left: left, Top: y, Right: right, Bottom: y + s(minuteBtnHPx)}
		low = l.Btns[0].Bottom + l.BtnShadow
	}
	bottom := low + s(boardPadBottomPx) + l.Border
	place := lobbyFinish(dpi, &l, bottom, true, area)
	return l, place
}

// HitBtn — номер кнопки плашки 1 мин под точкой (x, y) окна; -1 — мимо.
func (l PlaqueLayout) HitBtn(x, y int32) int {
	for i := 0; i < l.NBtns; i++ {
		r := l.Btns[i]
		if x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom {
			return i
		}
	}
	return -1
}

// lobbyTextRects — места текста шрифта системы в раскладке l (для PlaqueFixTextAlpha), пустые опущены.
func lobbyTextRects(l PlaqueLayout) []Rect {
	rs := []Rect{l.Title, l.Text, l.Btn, l.Count, l.Hint, l.TagText}
	rs = append(rs, l.Btns[:l.NBtns]...)
	rs = append(rs, l.Tiles[:]...)
	rs = append(rs, l.TileLabels[:]...)
	rs = append(rs, l.Colons[:]...)
	out := rs[:0]
	for _, r := range rs {
		if r != (Rect{}) {
			out = append(out, r)
		}
	}
	return out
}
