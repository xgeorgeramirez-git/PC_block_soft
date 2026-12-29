package guard

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Раскладка экрана блокировки и перерыва в стиле лобби (FB-53, R-6, П3): все виды × dpi × экраны, широкая
// и узкая мерка. Ничего не выходит за область и не перекрывается, кнопки не ниже 40 px при 96 dpi, выходы
// ниже всего, порядок кнопок на экране = порядку содержимого, раздвижка под сообщение родителя не выводит
// за область и не заводит середину на выходы. Ожидания — литералы и инварианты, не числа из кода под тестом.

const longNotice = "Не получилось связаться с программой PC Block на этом компьютере. Попробуй ещё раз через минуту, а если не выйдет, позови родителя"

// lockLayoutCases — все виды T1 и случаи из ревью плана: содержимое экрана.
func lockLayoutCases(t *testing.T) map[string]LockContent {
	t.Helper()
	out := map[string]LockContent{}
	for name, c := range lockLayoutViews(t) {
		out[name] = LockContentOf(c.v, c.notice)
	}
	return out
}

// lockLayoutView — вид модели и сообщение действия: из них окно собирает экран (LockContentOf).
type lockLayoutView struct {
	v      View
	notice string
}

// lockLayoutViews — виды таблицы T1 (lockViewCases и случаи ревью плана) как их получает окно: вид модели и
// сообщение действия. Тест кадров Windows рисует их тем же путём, что окно.
func lockLayoutViews(t *testing.T) map[string]lockLayoutView {
	t.Helper()
	out := map[string]lockLayoutView{}
	for name, v := range lockViewCases(t) {
		out[name] = lockLayoutView{v: v}
	}
	out["длинное сообщение действия"] = lockLayoutView{lockViewCases(t)["время вышло с копилкой"], longNotice}

	// Запретные часы: недоступная копилка с пояснением, длинный чип «9 ч 59 мин» (чипы в два ряда при широкой
	// мерке), подсказка; и с длинным сообщением действия.
	d := forbiddenDecision()
	d.Used = "Использовано сегодня: 9 ч 59 мин из 10 ч"
	v := locked(d).View(t0)
	out["запретные часы 9 ч 59 мин"] = lockLayoutView{v: v}
	out["запретные часы 9 ч 59 мин с сообщением"] = lockLayoutView{v, longNotice}

	// Перерыв: сообщение родителя в две строки; с панелью выбора; с панелью пароля и ошибкой.
	r := restDecision(582)
	r.RestMessage = "Встань, попей воды, посмотри в окно на деревья и птиц, сделай зарядку и потом садись обратно за компьютер, хорошо?"
	out["перерыв с сообщением в 2 строки"] = lockLayoutView{v: locked(r).View(t0)}
	r2 := r
	r2.PostponeMin = 10
	out["перерыв с переносом и сообщением в 2 строки"] = lockLayoutView{v: locked(r2).View(t0)}
	out["перерыв с выбором и сообщением"] = lockLayoutView{v: withChoices(t, r).View(t0)}
	m := withPasswordPanel(t, r)
	m.OnPasswordResult(t0, PasswordResult{AttemptsLeft: 2})
	out["перерыв с ошибкой пароля"] = lockLayoutView{v: m.View(t0)}

	// Пароль в паузе с длинным сообщением действия; промокод с неудачей и ошибкой поля.
	m = withPasswordPanel(t, d)
	m.OnPasswordResult(t0, PasswordResult{BlockedUntil: at(time.Minute)})
	out["запретные часы пауза"] = lockLayoutView{m.View(t0), longNotice}
	m = locked(d)
	m.Press(t0, ButtonPromo, "")
	m.OnPromoResult(t0, PromoResult{BadCode: true, Error: "Код не подходит"})
	out["запретные часы промокод неудача"] = lockLayoutView{v: m.View(t0)}
	m = locked(d)
	m.Press(t0, ButtonPromo, "")
	m.OnPromoResult(t0, PromoResult{OK: true, Minutes: 30})
	out["запретные часы промокод удача"] = lockLayoutView{v: m.View(t0)}
	return out
}

var lockScreens = [][2]int32{{1920, 1080}, {1366, 768}, {1280, 720}, {1024, 768}}

// lockMeasures — узкая (буква 0,55 размера) и широкая (на 25 % шире) мерки.
func lockMeasures(dpi int) map[string]PlaqueMeasure {
	return map[string]PlaqueMeasure{"узкая": fakePlaqueMeasure(dpi), "широкая": widePlaqueMeasure(dpi, 125)}
}

func nonEmpty(r Rect) bool { return r.Right > r.Left && r.Bottom > r.Top }

func inside(r, a Rect) bool {
	return r.Left >= a.Left && r.Top >= a.Top && r.Right <= a.Right && r.Bottom <= a.Bottom
}

func overlaps(a, b Rect) bool {
	return nonEmpty(a) && nonEmpty(b) && a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom
}

func below(r Rect, dy int32) Rect { return Rect{r.Left, r.Top, r.Right, r.Bottom + dy} }

type namedRect struct {
	name string
	r    Rect
}

// lockBlocks — блоки экрана верхнего уровня с тенями (PL-86: окно с тенью мерить вместе с ней): шапка,
// панель, окна кнопок вне панели, пояснения; кнопки панели — внутри панели (lockPanelParts).
func lockBlocks(dpi int, l LockLayout) []namedRect {
	out := []namedRect{{"стикер", l.Sticker}, {"заголовок", l.Title}, {"пояснение", l.Detail}, {"подсказка", l.Hint}, {"сообщение", l.Notice}}
	for i, ch := range l.Chips {
		out = append(out, namedRect{fmt.Sprintf("чип %d", i), below(ch.Panel, l.Shadow)})
	}
	if rs := l.Rest; rs != nil {
		for i, r := range rs.Tiles {
			out = append(out, namedRect{fmt.Sprintf("плитка %d", i), below(r, l.TileShadow)})
		}
		for i, r := range rs.Labels {
			out = append(out, namedRect{fmt.Sprintf("подпись плиток %d", i), r})
		}
		for i, r := range rs.Colons {
			out = append(out, namedRect{fmt.Sprintf("двоеточие %d", i), r})
		}
		out = append(out, namedRect{"можно снова", rs.Until}, namedRect{"сообщение родителя", below(rs.MsgPanel, l.Shadow)})
	}
	if nonEmpty(l.Panel) {
		out = append(out, namedRect{"панель", below(l.Panel, l.Shadow)})
	}
	if nonEmpty(l.PromoSticker) && !overlaps(l.PromoSticker, l.Panel) {
		out = append(out, namedRect{"стикер промокода", l.PromoSticker})
	}
	for i, b := range l.Buttons {
		if nonEmpty(l.Panel) && inside(b.Rect, l.Panel) {
			continue
		}
		out = append(out, namedRect{fmt.Sprintf("кнопка %d", i), LockButtonWindow(dpi, b.Rect)}, namedRect{fmt.Sprintf("пояснение кнопки %d", i), b.Hint})
	}
	return out
}

// lockPanelParts — содержимое панели: подписи, поле, кнопки панели с тенью.
func lockPanelParts(dpi int, l LockLayout) []namedRect {
	out := []namedRect{{"надпись промокода", l.PromoText}, {"заголовок панели", l.PanelTitle}, {"вопрос", l.Question},
		{"подпись поля", l.FieldLabel}, {"поле", l.Field}, {"ошибка поля", l.FieldError}}
	for i, b := range l.Buttons {
		if nonEmpty(l.Panel) && inside(b.Rect, l.Panel) {
			out = append(out, namedRect{fmt.Sprintf("кнопка панели %d", i), LockButtonWindow(dpi, b.Rect)})
		}
	}
	return out
}

// checkLockLayout — инварианты (а)–(д) раскладки l содержимого c.
func checkLockLayout(t *testing.T, name string, dpi int, c LockContent, l LockLayout) {
	t.Helper()
	s := func(px int) int32 { return Scaled(px, dpi) }
	area := l.Area
	blocks := lockBlocks(dpi, l)
	parts := lockPanelParts(dpi, l)
	// (а) внутри области.
	for _, b := range append(append([]namedRect{}, blocks...), parts...) {
		if nonEmpty(b.r) && !inside(b.r, area) {
			t.Fatalf("%s: %s %+v вне области %+v", name, b.name, b.r, area)
		}
	}
	if nonEmpty(l.PromoSticker) && !inside(l.PromoSticker, area) {
		t.Fatalf("%s: стикер промокода %+v вне области", name, l.PromoSticker)
	}
	// (б) блоки и окна кнопок не пересекаются; содержимое панели внутри неё и не пересекается.
	for i := range blocks {
		for j := i + 1; j < len(blocks); j++ {
			if overlaps(blocks[i].r, blocks[j].r) {
				t.Fatalf("%s: %s %+v пересекает %s %+v", name, blocks[i].name, blocks[i].r, blocks[j].name, blocks[j].r)
			}
		}
	}
	if nonEmpty(l.Panel) {
		inner := Rect{l.Panel.Left + l.Border, l.Panel.Top + l.Border, l.Panel.Right - l.Border, l.Panel.Bottom - l.Border}
		for i := range parts {
			if nonEmpty(parts[i].r) && !inside(parts[i].r, inner) {
				t.Fatalf("%s: %s %+v не внутри панели %+v", name, parts[i].name, parts[i].r, inner)
			}
			for j := i + 1; j < len(parts); j++ {
				if overlaps(parts[i].r, parts[j].r) {
					t.Fatalf("%s: %s %+v пересекает %s %+v", name, parts[i].name, parts[i].r, parts[j].name, parts[j].r)
				}
			}
		}
		if nonEmpty(l.PromoSticker) && overlaps(l.PromoSticker, l.Panel) && l.PromoSticker.Bottom-l.Panel.Top > s(6) {
			t.Fatalf("%s: стикер промокода заходит на панель на %d px", name, l.PromoSticker.Bottom-l.Panel.Top)
		}
	}
	// Значок и текст чипа — внутри чипа; строки сообщения родителя и значок — внутри его панели, без наложений.
	for i, ch := range l.Chips {
		if !inside(ch.Badge, ch.Panel) || !inside(ch.Text, ch.Panel) || overlaps(ch.Badge, ch.Text) {
			t.Fatalf("%s: чип %d: панель %+v значок %+v текст %+v", name, i, ch.Panel, ch.Badge, ch.Text)
		}
	}
	if rs := l.Rest; rs != nil && nonEmpty(rs.MsgPanel) {
		if len(rs.MsgLines) != len(rs.MsgText) || len(rs.MsgLines) == 0 || len(rs.MsgLines) > 2 || !inside(rs.MsgBadge, rs.MsgPanel) {
			t.Fatalf("%s: сообщение родителя %+v", name, rs)
		}
		for i, r := range rs.MsgLines {
			if !inside(r, rs.MsgPanel) || overlaps(r, rs.MsgBadge) || i > 0 && r.Top < rs.MsgLines[i-1].Bottom {
				t.Fatalf("%s: строка %d сообщения %+v", name, i, r)
			}
		}
	}
	// (в) кнопки не ниже 40 px при 96 dpi, поле не ниже 44.
	all := c.Buttons()
	if len(l.Buttons) != len(all) {
		t.Fatalf("%s: кнопок в раскладке %d, в содержимом %d", name, len(l.Buttons), len(all))
	}
	for i, b := range l.Buttons {
		if h := b.Rect.Bottom - b.Rect.Top; h < s(40) {
			t.Fatalf("%s: кнопка %q высотой %d < %d", name, all[i].View.Label, h, s(40))
		}
		if b.Exit != isExitButton(all[i].View.Button) {
			t.Fatalf("%s: кнопка %q: признак выхода %v", name, all[i].View.Label, b.Exit)
		}
		if all[i].Hint != "" && !nonEmpty(b.Hint) {
			t.Fatalf("%s: у кнопки %q нет места для пояснения", name, all[i].View.Label)
		}
	}
	if c.Panel != nil && c.Panel.FieldLabel != "" {
		if h := l.Field.Bottom - l.Field.Top; h < s(44) {
			t.Fatalf("%s: поле высотой %d < %d", name, h, s(44))
		}
		if !nonEmpty(l.FieldLabel) || (c.Panel.Error != "") != nonEmpty(l.FieldError) {
			t.Fatalf("%s: подпись поля %+v, ошибка %+v", name, l.FieldLabel, l.FieldError)
		}
	}
	// (г) выходы ниже всего остального (вместе с тенями), промежуток не меньше ExitsGap (16, на последних
	// шагах уплотнения 10).
	low := int32(0)
	for _, b := range append(append([]namedRect{}, blocks...), parts...) {
		if nonEmpty(b.r) && !isExitIndex(l, b.name) {
			low = max(low, b.r.Bottom)
		}
	}
	if nonEmpty(l.PromoSticker) {
		low = max(low, l.PromoSticker.Bottom)
	}
	for i, b := range l.Buttons {
		if b.Exit && b.Rect.Top < low+l.ExitsGap {
			t.Fatalf("%s: выход %q сверху %d, а над ним блок до %d", name, all[i].View.Label, b.Rect.Top, low)
		}
	}
	if l.ExitsGap < s(10) || l.ExitsTop < low+l.ExitsGap || l.MiddleBottom > l.ExitsTop-l.ExitsGap {
		t.Fatalf("%s: выходы с %d, середина до %d, всё до %d", name, l.ExitsTop, l.MiddleBottom, low)
	}
	// (д) порядок кнопок на экране: сверху вниз, в ряду слева направо.
	for i := 1; i < len(l.Buttons); i++ {
		a, b := l.Buttons[i-1].Rect, l.Buttons[i].Rect
		if !(b.Top >= a.Bottom || b.Top == a.Top && b.Left >= a.Right) {
			t.Fatalf("%s: кнопка %q %+v не после %q %+v", name, all[i].View.Label, b, all[i-1].View.Label, a)
		}
	}
	// Обязательные тексты есть всегда (R-6): заголовок, чипы, сообщение действия, «Можно снова» перерыва.
	if c.Title != "" && !nonEmpty(l.Title) || len(l.Chips) != len(c.Chips) || c.Notice != "" && !nonEmpty(l.Notice) ||
		c.Detail != "" && !nonEmpty(l.Detail) || c.Rest != nil && (l.Rest == nil || !nonEmpty(l.Rest.Until)) {
		t.Fatalf("%s: пропал обязательный текст: %+v", name, l)
	}
	if c.Promo != nil && !nonEmpty(l.PromoText) {
		t.Fatalf("%s: нет надписи ответа на промокод", name)
	}
}

// isExitIndex — блок с именем «кнопка N» — выход.
func isExitIndex(l LockLayout, name string) bool {
	var i int
	if _, err := fmt.Sscanf(name, "кнопка %d", &i); err != nil || i >= len(l.Buttons) {
		return false
	}
	return l.Buttons[i].Exit
}

// Ловит (R-6, П3, Review Focus 6): на низком экране или крупном масштабе блок вылез за экран, налез на
// соседа или на выходы; кнопка ниже 40 px; кнопка пропала; порядок Tab разошёлся с экраном.
func TestFitLockTable(t *testing.T) {
	cases := lockLayoutCases(t)
	for _, dpi := range []int{96, 120, 144} {
		for mname, m := range lockMeasures(dpi) {
			for _, sc := range lockScreens {
				area := Rect{0, 0, sc[0], sc[1]}
				for name, c := range cases {
					label := fmt.Sprintf("%s, %dx%d@%d, мерка %s", name, sc[0], sc[1], dpi, mname)
					l := FitLock(dpi, area, c, m)
					checkLockLayout(t, label, dpi, c, l)
					// (ж) раздвижка под сообщение родителя на всю допустимую величину.
					g := l.NoteLock(Scaled(16, dpi), 0, 0)
					sp := l.Spread(g.MaxUp, g.MaxDown)
					checkLockLayout(t, label+", раздвинут", dpi, c, sp)
					if top := lockHeaderTop(sp); top < min(lockHeaderTop(l), area.Top+Scaled(16, dpi)) {
						t.Fatalf("%s: раздвинутая шапка с %d ближе края (была с %d)", label, top, lockHeaderTop(l))
					}
				}
			}
		}
	}
}

func lockHeaderTop(l LockLayout) int32 {
	top := l.Title.Top
	if nonEmpty(l.Sticker) {
		top = min(top, l.Sticker.Top)
	}
	return top
}

// Ловит (е): на обычном экране 1920×1080 при 100 % экран уплотнён или размеры не по макету.
func TestFitLockFullSize(t *testing.T) {
	cases := lockLayoutCases(t)
	area := Rect{0, 0, 1920, 1080}
	m := fakePlaqueMeasure(96)
	for name, c := range cases {
		l := FitLock(96, area, c, m)
		if l.Steps != 0 {
			t.Errorf("%s: на 1920×1080 при 100 %% шагов уплотнения %d", name, l.Steps)
		}
	}
	c := cases["время вышло с копилкой"]
	l := FitLock(96, area, c, m)
	if l.StickerPx != 150 || l.Sticker.Top != 40 || l.Sticker.Bottom-l.Sticker.Top != 150 || l.TitlePx != 44 {
		t.Fatalf("талисман %d %+v, заголовок %d", l.StickerPx, l.Sticker, l.TitlePx)
	}
	if l.Title.Top != 40+150+16 {
		t.Fatalf("заголовок с %d, ждали 206", l.Title.Top)
	}
	wh := func(r Rect) [2]int32 { return [2]int32{r.Right - r.Left, r.Bottom - r.Top} }
	if got := wh(l.Buttons[0].Rect); got != [2]int32{380, 60} {
		t.Fatalf("«Попросить ещё» %v, ждали 380×60", got)
	}
	if got := wh(l.Buttons[1].Rect); got != [2]int32{380, 56} || l.Buttons[1].Coin != 28 {
		t.Fatalf("«Взять из копилки» %v, монета %d", got, l.Buttons[1].Coin)
	}
	if l.Buttons[1].Rect.Top-l.Buttons[0].Rect.Bottom != 12 {
		t.Fatalf("промежуток столбца %d", l.Buttons[1].Rect.Top-l.Buttons[0].Rect.Bottom)
	}
	if got := wh(l.Buttons[2].Rect); got[1] != 52 || l.Buttons[2].Rect.Top != l.Buttons[3].Rect.Top {
		t.Fatalf("ряд «Ввести промокод» %v, «Пароль родителя» сверху %d", got, l.Buttons[3].Rect.Top)
	}
	if l.Buttons[3].Rect.Left-l.Buttons[2].Rect.Right != 12 {
		t.Fatalf("промежуток ряда %d", l.Buttons[3].Rect.Left-l.Buttons[2].Rect.Right)
	}
	ex := l.Buttons[4:]
	for _, b := range ex {
		if wh(b.Rect)[1] != 44 || b.Rect.Bottom != 1080-26 || b.Px != 15 {
			t.Fatalf("выход %+v: ждали 44 высотой в 26 от низа", b)
		}
	}
	if ex[1].Rect.Left-ex[0].Rect.Right != 14 {
		t.Fatalf("промежуток выходов %d", ex[1].Rect.Left-ex[0].Rect.Right)
	}
	if mid := (ex[0].Rect.Left + ex[2].Rect.Right) / 2; mid < 959 || mid > 961 {
		t.Fatalf("выходы не по центру: середина %d", mid)
	}
	if len(l.Chips) != 2 || wh(l.Chips[0].Panel)[1] != 58 || wh(l.Chips[0].Badge) != [2]int32{36, 36} || l.Chips[1].Panel.Left-l.Chips[0].Panel.Right != 12 {
		t.Fatalf("чипы %+v", l.Chips)
	}

	l = FitLock(96, area, cases["пароль"], m)
	if wh(l.Panel)[0] != 440 || wh(l.Field)[1] != 54 || wh(l.Buttons[0].Rect)[1] != 52 || l.Buttons[0].Rect.Top != l.Buttons[1].Rect.Top {
		t.Fatalf("панель пароля %+v поле %+v кнопки %+v", l.Panel, l.Field, l.Buttons[:2])
	}
	if l.Field.Left-l.Panel.Left != 23 {
		t.Fatalf("поле панели с отступом %d, ждали 3+20", l.Field.Left-l.Panel.Left)
	}

	l = FitLock(96, area, cases["обход"], m)
	if got := wh(l.Buttons[0].Rect); got != [2]int32{300, 54} || l.Buttons[0].Px != 18 {
		t.Fatalf("«Пароль родителя» главная %v px %d", got, l.Buttons[0].Px)
	}

	l = FitLock(96, area, cases["перерыв"], m)
	if l.Rest == nil || wh(l.Rest.Tiles[0]) != [2]int32{74, 94} || l.Rest.Tiles[1].Left-l.Rest.Tiles[0].Right != 8 || l.TitlePx != 46 || l.Rest.DigitPx != 58 {
		t.Fatalf("плитки перерыва %+v, заголовок %d", l.Rest, l.TitlePx)
	}
	if len(l.Rest.MsgText) != 1 || l.Rest.MsgText[0] != "Пойди погуляй с собакой" || wh(l.Rest.MsgBadge) != [2]int32{38, 38} {
		t.Fatalf("сообщение родителя %+v", l.Rest)
	}
}

// Ловит (R-6): на низком экране кнопки, поле, «Пароль родителя» и выходы на месте ценой картинки и
// отступов, а не наоборот; на 1280×720 при 150 % уплотнение действительно включилось.
func TestFitLockCompactsLowScreens(t *testing.T) {
	cases := lockLayoutCases(t)
	m := widePlaqueMeasure(144, 125)
	l := FitLock(144, Rect{0, 0, 1280, 720}, cases["запретные часы 9 ч 59 мин"], m)
	if l.Steps == 0 {
		t.Fatalf("1280×720@144: шагов уплотнения нет")
	}
	l = FitLock(144, Rect{0, 0, 1280, 720}, cases["перерыв с выбором и сообщением"], m)
	if l.Steps == 0 || l.Rest == nil {
		t.Fatalf("перерыв с выбором на 1280×720@144: шагов %d", l.Steps)
	}
	l = FitLock(96, Rect{0, 0, 1024, 768}, cases["время вышло с копилкой"], fakePlaqueMeasure(96))
	if l.StickerPx == 0 {
		t.Fatalf("1024×768@96: талисман пропал без нужды (шагов %d)", l.Steps)
	}
}

// Ловит (П2, R-2): окно кнопки без тени (клик в тень соседней не туда) или с полями по бокам.
func TestLockButtonWindow(t *testing.T) {
	b := Rect{100, 200, 480, 260}
	if got := LockButtonWindow(96, b); got != (Rect{100, 200, 480, 264}) {
		t.Fatalf("96 dpi: %+v", got)
	}
	if got := LockButtonWindow(144, b); got != (Rect{100, 200, 480, 266}) {
		t.Fatalf("144 dpi: %+v", got)
	}
}

// Ловит (П8): NoteLock в координатах экрана без сдвига виртуального экрана; верх столбца не по первой
// кнопке или панели; MaxDown до низа области, а не до выходов; Spread двигает выходы.
func TestLockNoteLockAndSpread(t *testing.T) {
	cases := lockLayoutCases(t)
	area := Rect{0, 0, 1366, 768}
	l := FitLock(96, area, cases["время вышло с копилкой"], fakePlaqueMeasure(96))
	g := l.NoteLock(16, -1920, 10)
	if g.Title != (Rect{l.Title.Left - 1920, l.Title.Top + 10, l.Title.Right - 1920, l.Title.Bottom + 10}) {
		t.Fatalf("заголовок %+v, раскладка %+v", g.Title, l.Title)
	}
	if g.ControlsTop != l.Buttons[0].Rect.Top+10 {
		t.Fatalf("верх столбца %d, первая кнопка %d", g.ControlsTop, l.Buttons[0].Rect.Top)
	}
	if g.MaxUp != l.Sticker.Top-16 {
		t.Fatalf("MaxUp %d, талисман с %d", g.MaxUp, l.Sticker.Top)
	}
	if g.MaxDown != l.ExitsTop-16-l.MiddleBottom || g.MaxDown < 0 {
		t.Fatalf("MaxDown %d: выходы с %d, середина до %d", g.MaxDown, l.ExitsTop, l.MiddleBottom)
	}
	sp := l.Spread(20, 30)
	if sp.Title.Top != l.Title.Top-20 || sp.Buttons[0].Rect.Top != l.Buttons[0].Rect.Top+30 || sp.ControlsTop != l.ControlsTop+30 {
		t.Fatalf("раздвижка: заголовок %d→%d, кнопка %d→%d", l.Title.Top, sp.Title.Top, l.Buttons[0].Rect.Top, sp.Buttons[0].Rect.Top)
	}
	last := len(l.Buttons) - 1
	if sp.Buttons[last].Rect != l.Buttons[last].Rect || sp.ExitsTop != l.ExitsTop {
		t.Fatalf("раздвижка сдвинула выходы")
	}
	if l.Chips[0].Panel.Top == sp.Chips[0].Panel.Top {
		t.Fatalf("раздвижка не сдвинула чипы")
	}
	sp.Chips[0].Panel.Top++
	if l.Chips[0].Panel.Top == sp.Chips[0].Panel.Top {
		t.Fatalf("раздвижка делит срез чипов с исходной раскладкой")
	}

	l = FitLock(96, area, cases["пароль"], fakePlaqueMeasure(96))
	if g := l.NoteLock(16, 0, 0); g.ControlsTop != l.Panel.Top {
		t.Fatalf("с панелью верх середины %d, панель с %d", g.ControlsTop, l.Panel.Top)
	}
}

// Ловит (приёмка 0.8.8, кадры 19/22): сообщение перерыва в пределе FR-37 (120 знаков) обрезалось
// многоточием во второй строке — панель сообщения 560 вмещала около 105 знаков. По ТЗ 8.2.3 п. 12
// сообщение — не больше двух строк, значит 120 знаков обычного текста помещаются в две строки целиком.
func TestRestMessage120FitsTwoLines(t *testing.T) {
	msg := "Встань, попей воды, посмотри в окно на деревья и птиц, сделай зарядку, потом садись обратно за компьютер, договорились?!"
	if n := len([]rune(msg)); n != 120 {
		t.Fatalf("образец %d знаков, ждали 120", n)
	}
	for _, sc := range []struct {
		dpi  int
		area Rect
	}{{96, Rect{0, 0, 1920, 1080}}, {120, Rect{0, 0, 1366, 768}}, {96, Rect{0, 0, 1024, 768}}, {144, Rect{0, 0, 1280, 720}}} {
		v := lockLayoutCases(t)["перерыв"]
		rest := *v.Rest
		rest.Message = msg
		v.Rest = &rest
		l := FitLock(sc.dpi, sc.area, v, fakePlaqueMeasure(sc.dpi))
		if l.Rest == nil || len(l.Rest.MsgText) == 0 {
			t.Fatalf("%d dpi %v: сообщения нет в раскладке", sc.dpi, sc.area)
		}
		if got := strings.Join(l.Rest.MsgText, " "); got != msg || len(l.Rest.MsgText) > 2 {
			t.Errorf("%d dpi %v: сообщение %d строк %q, ждали целиком в двух", sc.dpi, sc.area, len(l.Rest.MsgText), l.Rest.MsgText)
		}
	}
}
