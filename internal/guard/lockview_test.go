package guard

import (
	"reflect"
	"testing"
	"time"

	"pcblock/internal/core"
)

// Содержимое экрана блокировки в стиле «Игрового лобби» (FB-53, макет 0.8.8, «Размеры» плана): что
// нарисовать по виду модели. Ожидания — литералы из макета (lock.py, kit.py), не из кода под тестом.

// lockViewCases — виды экрана блокировки из модели: время вышло (с копилкой и без), запретные часы,
// обход, перерыв, панели, промокод, подтверждения.
func lockViewCases(t *testing.T) map[string]View {
	t.Helper()
	timeBonus := timeUpDecision()
	timeBonus.BonusBalance = 45
	out := map[string]View{
		"время вышло":            locked(timeUpDecision()).View(t0),
		"время вышло с копилкой": locked(timeBonus).View(t0),
		"запретные часы":         locked(forbiddenDecision()).View(t0),
		"обход":                  locked(bypassDecision()).View(t0),
		"перерыв":                locked(restDecision(582)).View(t0),
		"пароль":                 withPasswordPanel(t, timeBonus).View(t0),
		"выбор":                  withChoices(t, timeUpDecision()).View(t0),
		"выбор при обходе":       withChoices(t, bypassDecision()).View(t0),
		"выбор на перерыве":      withChoices(t, restDecision(582)).View(t0),
		"перерыв с паролем":      withPasswordPanel(t, restDecision(582)).View(t0),
	}
	m := withPasswordPanel(t, timeUpDecision())
	m.OnPasswordResult(t0, PasswordResult{AttemptsLeft: 3})
	out["пароль с ошибкой"] = m.View(t0)
	m.OnPasswordResult(t0, PasswordResult{BlockedUntil: at(time.Minute)})
	out["пароль в паузе"] = m.View(t0)
	m = locked(timeUpDecision())
	m.Press(t0, ButtonPromo, "")
	out["промокод"] = m.View(t0)
	m.OnPromoResult(t0, PromoResult{BadCode: true, Error: "Код не подходит"})
	out["промокод неудача"] = m.View(t0)
	m = locked(timeUpDecision())
	m.Press(t0, ButtonPromo, "")
	m.OnPromoResult(t0, PromoResult{OK: true, Minutes: 30})
	out["промокод удача"] = m.View(t0)
	m = locked(timeUpDecision())
	m.Press(t0, ButtonLogoff, "")
	out["выход"] = m.View(t0)
	m = locked(timeUpDecision())
	m.Press(t0, ButtonShutdown, "")
	out["выключение"] = m.View(t0)
	return out
}

func lockBtnsOf(bs []LockBtn) []Button {
	out := []Button{}
	for _, b := range bs {
		out = append(out, b.View.Button)
	}
	return out
}

func toneSizes(bs []LockBtn) [][3]int {
	out := [][3]int{}
	for _, b := range bs {
		coin := 0
		if b.Coin {
			coin = 1
		}
		out = append(out, [3]int{int(b.Tone), b.Px, coin})
	}
	return out
}

var wantExits = [][3]int{{int(LockNavy), 15, 0}, {int(LockNavy), 15, 0}, {int(LockNavy), 15, 0}}

// Ловит: не тот стикер, цвет или размер заголовка по виду; чип с пустым текстом или не тем значком и
// цветом; подсказка «Попроси родителя…» на обходе; кнопки не в своей группе (столбец, ряд, выходы) или не
// того тона и размера (макет: золотая 21, зелёная 19 с монетой, синяя и тёмно-синяя 17 в ряд, выходы 15).
func TestLockContentScreens(t *testing.T) {
	vs := lockViewCases(t)

	c := LockContentOf(vs["время вышло с копилкой"], "")
	if c.Kind != LockKindTime || c.Sticker != "048" || c.Moving || c.Title != "Время на сегодня закончилось" ||
		c.TitleRGB != 0xFFFFFF || c.TitlePx != 44 || c.Hint != "Попроси родителя, если нужно больше времени" ||
		c.Detail != "" || c.Rest != nil || c.Panel != nil || c.Promo != nil {
		t.Fatalf("время вышло: %+v", c)
	}
	wantChips := []LockChip{{Glyph: "chart", GlyphRGB: 0xFF6A4A, Text: "Сегодня: 2 ч 00 мин из 2 ч"}, {Glyph: "home", GlyphRGB: 0x2FCB5C, Text: "Можно снова: завтра"}}
	if !reflect.DeepEqual(c.Chips, wantChips) {
		t.Fatalf("чипы времени %+v", c.Chips)
	}
	if got := lockBtnsOf(c.Column); !reflect.DeepEqual(got, []Button{ButtonAskMore, ButtonSpendBonus}) {
		t.Fatalf("столбец %v", got)
	}
	if got := toneSizes(c.Column); !reflect.DeepEqual(got, [][3]int{{int(LockGold), 21, 0}, {int(LockGreen), 19, 1}}) {
		t.Fatalf("тоны столбца %v", got)
	}
	if got := lockBtnsOf(c.Row); !reflect.DeepEqual(got, []Button{ButtonPromo, ButtonParentPassword}) {
		t.Fatalf("ряд %v", got)
	}
	if got := toneSizes(c.Row); !reflect.DeepEqual(got, [][3]int{{int(LockBlue), 17, 0}, {int(LockNavy), 17, 0}}) {
		t.Fatalf("тоны ряда %v", got)
	}
	if got := lockBtnsOf(c.Exits); !reflect.DeepEqual(got, []Button{ButtonShutdown, ButtonLogoff, ButtonSwitchUser}) {
		t.Fatalf("выходы %v", got)
	}
	if got := toneSizes(c.Exits); !reflect.DeepEqual(got, wantExits) {
		t.Fatalf("тоны выходов %v", got)
	}

	if c := LockContentOf(vs["время вышло"], ""); !reflect.DeepEqual(lockBtnsOf(c.Column), []Button{ButtonAskMore}) {
		t.Fatalf("без копилки столбец %v", lockBtnsOf(c.Column))
	}

	c = LockContentOf(vs["запретные часы"], "")
	if c.Kind != LockKindForbidden || c.Sticker != "104" || c.TitleRGB != 0xC9C2FF || c.TitlePx != 44 || c.Title != "Запретные часы" {
		t.Fatalf("запретные часы: %+v", c)
	}
	wantChips = []LockChip{{Glyph: "chart", GlyphRGB: 0x3D86FF, Text: "Использовано сегодня: 57 мин из 10 ч"}, {Glyph: "moon", GlyphRGB: 0x7B6CFF, Text: "Можно снова: завтра в 07:00"}}
	if !reflect.DeepEqual(c.Chips, wantChips) {
		t.Fatalf("чипы запретных часов %+v", c.Chips)
	}
	if len(c.Column) != 2 || c.Column[1].View.Enabled || c.Column[1].Hint != "Из копилки можно взять с 07:00" || !c.Column[1].Coin {
		t.Fatalf("недоступная копилка без пояснения: %+v", c.Column)
	}
	if c.Column[0].Hint != "" {
		t.Fatalf("у доступной кнопки пояснение %q", c.Column[0].Hint)
	}

	c = LockContentOf(vs["обход"], "")
	if c.Kind != LockKindBypass || c.Sticker != "084" || c.TitleRGB != 0xFFB199 || c.Detail != "Изменено системное время" || c.Hint != "" {
		t.Fatalf("обход: %+v", c)
	}
	wantChips = []LockChip{{Glyph: "chart", GlyphRGB: 0xFF6A4A, Text: "Сегодня: 40 мин"}, {Glyph: "shield", GlyphRGB: 0xFF6A4A, Text: "Можно снова: когда родитель снимет блокировку"}}
	if !reflect.DeepEqual(c.Chips, wantChips) {
		t.Fatalf("чипы обхода %+v", c.Chips)
	}
	if got := toneSizes(c.Column); !reflect.DeepEqual(got, [][3]int{{int(LockNavy), 18, 0}}) || len(c.Row) != 0 || !c.Column[0].View.Main {
		t.Fatalf("обход: главная «Пароль родителя» тёмно-синяя 18 в столбце: столбец %v ряд %v", got, lockBtnsOf(c.Row))
	}

	c = LockContentOf(vs["перерыв"], "")
	if c.Kind != LockKindRest || c.Sticker != "112" || !c.Moving || c.Title != "ПОРА ОТДОХНУТЬ" || c.TitlePx != 46 ||
		c.TitleRGB != 0xFFFFFF || len(c.Chips) != 0 || c.Hint != "" {
		t.Fatalf("перерыв: %+v", c)
	}
	if c.Rest == nil || c.Rest.Tiles != [3]string{"00", "09", "42"} || c.Rest.Until != "Можно снова в 16:20" || c.Rest.Message != "Пойди погуляй с собакой" {
		t.Fatalf("перерыв: таймер %+v", c.Rest)
	}
	if got := toneSizes(c.Column); !reflect.DeepEqual(got, [][3]int{{int(LockNavy), 18, 0}}) || c.Column[0].View.Button != ButtonParentPassword {
		t.Fatalf("перерыв: столбец %v", got)
	}
	m := locked(restDecision(582))
	m.SetRestSticker("041")
	if c := LockContentOf(m.View(t0), ""); c.Sticker != "041" {
		t.Fatalf("стикер перерыва от службы: %q", c.Sticker)
	}
	v := vs["перерыв"]
	v.Rest = &RestView{Tiles: v.Rest.Tiles}
	if c := LockContentOf(v, ""); c.Sticker != "112" {
		t.Fatalf("пустой стикер перерыва: %q", c.Sticker)
	}

	if c := LockContentOf(vs["время вышло"], "Не получилось. Попробуй ещё раз"); c.Notice != "Не получилось. Попробуй ещё раз" {
		t.Fatalf("сообщение действия: %q", c.Notice)
	}
}

// Ловит: панель без подписи поля, с чужим заголовком; кнопки панели не в тех рядах или не того тона
// (П11: «Отмена» слева тёмно-синяя, «Выйти» справа коралловая); пояснение паузы повторено под кнопкой;
// выходы пропали под панелью (R-9).
func TestLockContentPanels(t *testing.T) {
	vs := lockViewCases(t)
	rows := func(p *LockPanelContent) ([][]Button, [][][3]int) {
		bs, ts := [][]Button{}, [][][3]int{}
		for _, r := range p.Rows {
			bs, ts = append(bs, lockBtnsOf(r)), append(ts, toneSizes(r))
		}
		return bs, ts
	}
	gold, green, blue, coral, navy := [3]int{int(LockGold), 17, 0}, [3]int{int(LockGreen), 17, 0}, [3]int{int(LockBlue), 17, 0}, [3]int{int(LockCoral), 17, 0}, [3]int{int(LockNavy), 17, 0}
	cases := []struct {
		name            string
		title, question string
		label           string
		plain, on       bool
		err             string
		btns            [][]Button
		tones           [][][3]int
	}{
		{"пароль", "", "", "Пароль родителя", false, true, "", [][]Button{{ButtonSubmitPassword, ButtonCancel}}, [][][3]int{{gold, navy}}},
		{"пароль с ошибкой", "", "", "Пароль родителя", false, true, "Неверный пароль. Осталось попыток: 3", [][]Button{{ButtonSubmitPassword, ButtonCancel}}, [][][3]int{{gold, navy}}},
		{"выбор", "Что сделать?", "", "", false, false, "", [][]Button{{ButtonAdd15, ButtonAdd30, ButtonAdd60}, {ButtonOpenSettings}, {ButtonCancel}},
			[][][3]int{{green, green, green}, {blue}, {navy}}},
		{"выбор при обходе", "Что сделать?", "", "", false, false, "", [][]Button{{ButtonClearBlock}, {ButtonOpenSettings}, {ButtonCancel}},
			[][][3]int{{gold}, {blue}, {navy}}},
		{"выбор на перерыве", "Что сделать?", "", "", false, false, "", [][]Button{{ButtonEndBreak}, {ButtonOpenSettings}, {ButtonCancel}},
			[][][3]int{{gold}, {blue}, {navy}}},
		{"промокод", "", "", "Промокод", true, true, "", [][]Button{{ButtonSubmitPromo, ButtonCancel}}, [][][3]int{{gold, navy}}},
		{"выход", "", "Несохранённые документы закроются. Выйти?", "", false, false, "", [][]Button{{ButtonCancel, ButtonConfirmLogoff}}, [][][3]int{{navy, coral}}},
		{"выключение", "", "Несохранённые документы закроются. Выключить компьютер?", "", false, false, "", [][]Button{{ButtonCancel, ButtonConfirmShutdown}}, [][][3]int{{navy, coral}}},
	}
	for _, k := range cases {
		c := LockContentOf(vs[k.name], "")
		p := c.Panel
		if p == nil {
			t.Fatalf("%s: панели нет", k.name)
		}
		if p.Title != k.title || p.Question != k.question || p.FieldLabel != k.label || p.FieldPlain != k.plain || p.FieldOn != k.on || p.Error != k.err {
			t.Errorf("%s: панель %+v", k.name, *p)
		}
		bs, ts := rows(p)
		if !reflect.DeepEqual(bs, k.btns) || !reflect.DeepEqual(ts, k.tones) {
			t.Errorf("%s: ряды %v тоны %v", k.name, bs, ts)
		}
		if len(c.Column) != 0 || len(c.Row) != 0 || !reflect.DeepEqual(toneSizes(c.Exits), wantExits) {
			t.Errorf("%s: под панелью столбец %v ряд %v выходы %v", k.name, lockBtnsOf(c.Column), lockBtnsOf(c.Row), lockBtnsOf(c.Exits))
		}
	}

	c := LockContentOf(vs["пароль в паузе"], "")
	if c.Panel.FieldOn || c.Panel.Error == "" || c.Panel.Rows[0][0].View.Enabled || c.Panel.Rows[0][0].Hint != "" {
		t.Fatalf("пауза: поле недоступно, ошибка у поля, пояснение кнопки не повторяется: %+v", *c.Panel)
	}

	c = LockContentOf(vs["промокод неудача"], "")
	if c.Promo == nil || c.Promo.OK || c.Panel == nil || c.Panel.Kind != PanelPromo {
		t.Fatalf("неудача промокода: promo %+v panel %+v", c.Promo, c.Panel)
	}
	c = LockContentOf(vs["промокод удача"], "")
	if c.Promo == nil || !c.Promo.OK || c.Panel != nil || !reflect.DeepEqual(lockBtnsOf(c.Column), []Button{ButtonParentPassword}) ||
		!reflect.DeepEqual(toneSizes(c.Column), [][3]int{{int(LockNavy), 18, 0}}) {
		t.Fatalf("удача промокода: promo %+v panel %+v столбец %v", c.Promo, c.Panel, lockBtnsOf(c.Column))
	}
}

// Ловит: порядок кнопок экрана (столбец → ряд → панель → выходы) разошёлся с порядком вида — Tab,
// Enter и GuardState.buttons идут по виду, а глаз — по экрану; кнопка потерялась или задвоилась.
func TestLockContentOrderMatchesView(t *testing.T) {
	for name, v := range lockViewCases(t) {
		want := []Button{}
		if v.Panel != PanelNone {
			want = append(want, lockBtnsOf(lockBtnsFromViews(v.Choices))...)
		}
		want = append(want, lockBtnsOf(lockBtnsFromViews(v.Buttons))...)
		c := LockContentOf(v, "")
		if got := lockBtnsOf(c.Buttons()); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: порядок экрана %v, вида %v", name, got, want)
		}
		for _, b := range c.Buttons() {
			if b.View.Label == "" || b.Px <= 0 {
				t.Errorf("%s: кнопка %+v без подписи или размера", name, b)
			}
		}
	}
}

func lockBtnsFromViews(vs []ButtonView) []LockBtn {
	out := []LockBtn{}
	for _, v := range vs {
		out = append(out, LockBtn{View: v})
	}
	return out
}

// Ловит: вид блокировки берётся не из View.LockKind (перерыв без стикера набора, запретные часы как время).
func TestLockKindOf(t *testing.T) {
	for k, want := range map[core.LockKind]LockKind{core.LockTimeUp: LockKindTime, core.LockForbidden: LockKindForbidden,
		core.LockBypass: LockKindBypass, core.LockRest: LockKindRest} {
		v := View{LockShown: true, LockKind: k}
		if k == core.LockRest {
			v.Rest = &RestView{}
		}
		if got := LockContentOf(v, "").Kind; got != want {
			t.Errorf("%v: %v, ждали %v", k, got, want)
		}
	}
}
