package guard

import (
	"strings"

	"pcblock/internal/core"
)

// Экран блокировки и экран перерыва в стиле «Игрового лобби» (FB-53, D-133, D-134; ТЗ 8.0 п. 1, 8.2.3;
// макет — plans/design-0.8.8/lock.py, токены — plans/design-0.8.4/kit.py): что нарисовать по виду модели.
// Решает, как и раньше, Model.View (какие кнопки, тексты, панели); здесь — только вид: стикер, цвета,
// «чипы» со значками, тоны и размеры кнопок, ряды панели. Раскладка — FitLock (layout.go), рисунок —
// lockrender.go, окно Windows — lockscreen_windows.go.

// LockKind — вид экрана блокировки.
type LockKind int

const (
	LockKindTime      LockKind = iota // время на сегодня закончилось
	LockKindForbidden                 // запретные часы
	LockKindBypass                    // блокировка за обход
	LockKindRest                      // перерыв на отдых (8.2.3 п. 12)
)

// LockTone — тон кнопки (kit.py BTN): золотая, зелёная, синяя, коралловая, тёмно-синяя.
type LockTone int

const (
	LockGold LockTone = iota
	LockGreen
	LockBlue
	LockCoral
	LockNavy
)

// Значки чипов и сообщения родителя (kit.py G).
const (
	GlyphChart  = "chart"
	GlyphHome   = "home"
	GlyphMoon   = "moon"
	GlyphShield = "shield"
	GlyphMsg    = "msg"
)

// Цвета экрана, 0xRRGGBB («Размеры» плана 0.8.8).
const (
	LockTitleTimeRGB      = 0xFFFFFF // заголовок: время вышло, перерыв
	LockTitleForbiddenRGB = 0xC9C2FF // запретные часы
	LockTitleBypassRGB    = 0xFFB199 // обход
	LockChartTimeRGB      = 0xFF6A4A // значок «Сегодня» (время вышло, обход)
	LockChartForbiddenRGB = 0x3D86FF // значок «Использовано сегодня» (запретные часы)
	LockHomeRGB           = 0x2FCB5C // «Можно снова» (время вышло)
	LockMoonRGB           = 0x7B6CFF // «Можно снова» (запретные часы)
	LockShieldRGB         = 0xFF6A4A // «Можно снова» (обход)
	LockMsgRGB            = 0xFF6A4A // значок сообщения родителя на экране перерыва
)

// Стикеры-талисманы экрана блокировки (D-134); у перерыва — номер службы из ipc.RestStickers.
const (
	lockStickerTime      = "048"
	lockStickerForbidden = "104"
	lockStickerBypass    = "084"
)

// Размеры при 96 dpi: заголовок экрана и перерыва; подписи кнопок по роли.
const (
	lockTitlePx    = 44
	lockAskPx      = 21 // «Попросить ещё», золотая 380×60
	lockBonusPx    = 19 // «Взять из копилки», зелёная 380×56 с монетой
	lockRowPx      = 17 // ряд «Ввести промокод», «Пароль родителя»; кнопки панели
	lockMainNavyPx = 18 // «Пароль родителя» главная в столбце (обход, перерыв, удача промокода), 300×54
	lockExitPx     = 15 // выходы внизу, 44
)

// LockChip — плашка-«чип» под заголовком: значок Glyph на цвете GlyphRGB и текст в одну строку.
type LockChip struct {
	Glyph    string
	GlyphRGB uint32
	Text     string
}

// LockBtn — кнопка экрана: вид модели, тон, монета слева от подписи, размер подписи при 96 dpi и пояснение
// под ней (недоступная кнопка, L-17; "" — без пояснения).
type LockBtn struct {
	View ButtonView
	Tone LockTone
	Coin bool
	Px   int
	Hint string
}

// LockRestContent — экран перерыва: плитки «часы, минуты, секунды», «Можно снова в …», сообщение родителя.
type LockRestContent struct {
	Tiles          [3]string
	Until, Message string
}

// LockPanelContent — панель на месте кнопок середины (пароль, выбор после пароля, промокод,
// подтверждения).
type LockPanelContent struct {
	Kind       Panel
	Title      string // «Что сделать?» у выбора после пароля, иначе ""
	Question   string // вопрос подтверждения
	FieldLabel string // «Пароль родителя» / «Промокод»; "" — поля нет
	FieldPlain bool   // поле показывает набранное (промокод)
	FieldOn    bool   // поле доступно
	Error      string // ошибка у поля
	Rows       [][]LockBtn
}

// LockContent — что нарисовать на экране блокировки.
type LockContent struct {
	Kind     LockKind
	Sticker  string // талисман или стикер перерыва; "" — без стикера
	Moving   bool   // стикер движется (только перерыв, R-3)
	Title    string
	TitleRGB uint32
	TitlePx  int // 44, у перерыва 46 (до уплотнения)
	Detail   string
	Chips    []LockChip
	Hint     string
	Notice   string
	Rest     *LockRestContent  // nil — не перерыв
	Column   []LockBtn         // столбец середины (без панели)
	Row      []LockBtn         // ряд под столбцом: «Ввести промокод», «Пароль родителя»
	Exits    []LockBtn         // выходы внизу
	Panel    *LockPanelContent // nil — панели нет
	Promo    *PromoStickerView // ответ на промокод: стикер над панелью (неудача) или над надписью (удача)
}

// Buttons — все кнопки экрана в порядке экрана и вида: столбец, ряд, панель по рядам, выходы.
func (c LockContent) Buttons() []LockBtn {
	out := append([]LockBtn{}, c.Column...)
	out = append(out, c.Row...)
	if c.Panel != nil {
		for _, r := range c.Panel.Rows {
			out = append(out, r...)
		}
	}
	return append(out, c.Exits...)
}

// lockKindOf — вид экрана по виду блокировки модели (перерыв — и по таймеру перерыва).
func lockKindOf(v View) LockKind {
	switch {
	case v.LockKind == core.LockRest || v.Rest != nil:
		return LockKindRest
	case v.LockKind == core.LockForbidden:
		return LockKindForbidden
	case v.LockKind == core.LockBypass:
		return LockKindBypass
	}
	return LockKindTime
}

// lockTone — тон кнопки по её смыслу (макет 0.8.8): действие с временем — золотая, доп. время и копилка —
// зелёные, промокод и настройки — синие, необратимый выход — коралловый, остальное — тёмно-синие.
func lockTone(b Button) LockTone {
	switch b {
	case ButtonAskMore, ButtonSubmitPassword, ButtonSubmitPromo, ButtonClearBlock, ButtonEndBreak, ButtonPostpone:
		return LockGold
	case ButtonSpendBonus, ButtonAdd15, ButtonAdd30, ButtonAdd60:
		return LockGreen
	case ButtonPromo, ButtonOpenSettings:
		return LockBlue
	case ButtonConfirmLogoff, ButtonConfirmShutdown:
		return LockCoral
	}
	return LockNavy
}

// LockContentOf собирает содержимое экрана по виду v; notice — сообщение о сбое действия (окно знает его
// от службы).
func LockContentOf(v View, notice string) LockContent {
	c := LockContent{Kind: lockKindOf(v), Title: v.Lock.Reason, Detail: v.Lock.Detail, Hint: v.Lock.Hint,
		Notice: notice, TitleRGB: LockTitleTimeRGB, TitlePx: lockTitlePx, Promo: v.Promo,
		Column: []LockBtn{}, Row: []LockBtn{}, Exits: []LockBtn{}, Chips: []LockChip{}}
	chart, until := uint32(LockChartTimeRGB), LockChip{Glyph: GlyphHome, GlyphRGB: LockHomeRGB}
	switch c.Kind {
	case LockKindTime:
		c.Sticker = lockStickerTime
	case LockKindForbidden:
		c.Sticker, c.TitleRGB = lockStickerForbidden, LockTitleForbiddenRGB
		chart, until = LockChartForbiddenRGB, LockChip{Glyph: GlyphMoon, GlyphRGB: LockMoonRGB}
	case LockKindBypass:
		c.Sticker, c.TitleRGB = lockStickerBypass, LockTitleBypassRGB
		until = LockChip{Glyph: GlyphShield, GlyphRGB: LockShieldRGB}
	case LockKindRest:
		// Перерыв (8.2.3 п. 12): стикер набора движется, заголовок «ПОРА ОТДОХНУТЬ», плитки, «Можно снова»
		// зелёной строкой, сообщение родителя; чипов и подсказки нет.
		c.Sticker, c.Moving, c.Title, c.TitlePx = restStickerOf(""), true, textRestBoardTitle, restTitlePx
		c.Rest = &LockRestContent{Until: v.Lock.Until}
		if v.Rest != nil {
			c.Sticker = restStickerOf(v.Rest.Sticker)
			c.Rest.Tiles, c.Rest.Message = v.Rest.Tiles, v.Rest.Message
		}
		c.Hint = ""
	}
	if c.Kind != LockKindRest {
		if v.Lock.Used != "" {
			c.Chips = append(c.Chips, LockChip{Glyph: GlyphChart, GlyphRGB: chart, Text: v.Lock.Used})
		}
		if v.Lock.Until != "" {
			until.Text = v.Lock.Until
			c.Chips = append(c.Chips, until)
		}
	}
	btn := func(b ButtonView, px int) LockBtn {
		out := LockBtn{View: b, Tone: lockTone(b.Button), Px: px, Coin: b.Button == ButtonSpendBonus}
		// Пояснение недоступной кнопки — под ней (L-17), если оно уже не стоит у поля (пауза пароля).
		if !b.Enabled && b.Hint != "" && !strings.Contains(v.PasswordError, b.Hint) {
			out.Hint = b.Hint
		}
		return out
	}
	for _, b := range v.Buttons {
		switch {
		case isExitButton(b.Button):
			c.Exits = append(c.Exits, btn(b, lockExitPx))
		case b.Button == ButtonAskMore:
			c.Column = append(c.Column, btn(b, lockAskPx))
		case b.Button == ButtonSpendBonus || b.Button == ButtonPostpone:
			c.Column = append(c.Column, btn(b, lockBonusPx))
		case b.Main:
			c.Column = append(c.Column, btn(b, lockMainNavyPx))
		default:
			c.Row = append(c.Row, btn(b, lockRowPx))
		}
	}
	if v.Panel == PanelNone {
		return c
	}
	p := &LockPanelContent{Kind: v.Panel, Title: v.PanelTitle, Question: v.PanelText, Error: v.PasswordError}
	if v.Panel == PanelPassword || v.Panel == PanelPromo {
		p.FieldLabel, p.FieldPlain, p.FieldOn = v.FieldLabel, v.FieldPlain, v.PasswordEnabled
	}
	// Ряды панели: «+15 +30 +60» — одним рядом; на панелях поля и подтверждениях все кнопки в ряд
	// («Продолжить» и «Отмена», «Отмена» и «Выйти»); остальное — по одной во всю ширину.
	for _, b := range v.Choices {
		lb := btn(b, lockRowPx)
		last := len(p.Rows) - 1
		joinAdd := isAddButton(b.Button) && last >= 0 && isAddButton(p.Rows[last][0].View.Button)
		if last >= 0 && (v.Panel != PanelParentChoices || joinAdd) {
			p.Rows[last] = append(p.Rows[last], lb)
			continue
		}
		p.Rows = append(p.Rows, []LockBtn{lb})
	}
	c.Panel = p
	return c
}

// isAddButton — «+15», «+30», «+60» после пароля.
func isAddButton(b Button) bool { return b == ButtonAdd15 || b == ButtonAdd30 || b == ButtonAdd60 }
