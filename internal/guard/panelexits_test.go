package guard

import (
	"reflect"
	"testing"

	"pcblock/internal/core"
)

// Вид экрана блокировки 0.8.8 (FB-53): View знает вид блокировки (LockKind), заголовок панели выбора
// после пароля, а выходы остаются под открытой панелью и работают как с экрана (R-9). Ожидания — литералы.

func forbiddenDecision() core.Decision {
	d := timeUpDecision()
	d.Lock, d.Status, d.Reason = core.LockForbidden, core.StatusForbidden, "Запретные часы"
	d.Until, d.Used, d.BonusBalance = "Можно снова: завтра в 07:00", "Использовано сегодня: 57 мин из 10 ч", 45
	return d
}

// Ловит: View не говорит вид блокировки (экран не выберет стикер 048/104/084 и цвет заголовка) или говорит
// вид прошлого решения.
func TestViewLockKind(t *testing.T) {
	cases := []struct {
		name string
		d    core.Decision
		want core.LockKind
	}{
		{"время вышло", timeUpDecision(), core.LockTimeUp},
		{"запретные часы", forbiddenDecision(), core.LockForbidden},
		{"обход", bypassDecision(), core.LockBypass},
		{"перерыв", restDecision(600), core.LockRest},
		{"без блокировки", runningDecision(3600), core.LockNone},
	}
	for _, c := range cases {
		if got := locked(c.d).View(t0).LockKind; got != c.want {
			t.Errorf("%s: LockKind %v, ждали %v", c.name, got, c.want)
		}
	}
}

// Ловит: у панели выбора после пароля нет заголовка «Что сделать?» (макет 0.8.8) или заголовок висит на
// других панелях.
func TestPanelTitleOnlyOnChoices(t *testing.T) {
	if v := withChoices(t, timeUpDecision()).View(t0); v.PanelTitle != "Что сделать?" {
		t.Fatalf("выбор после пароля: заголовок %q", v.PanelTitle)
	}
	if v := withChoices(t, restDecision(600)).View(t0); v.PanelTitle != "Что сделать?" {
		t.Fatalf("выбор на перерыве: заголовок %q", v.PanelTitle)
	}
	if v := withPasswordPanel(t, timeUpDecision()).View(t0); v.PanelTitle != "" {
		t.Fatalf("панель пароля: заголовок %q", v.PanelTitle)
	}
	m := locked(timeUpDecision())
	m.Press(t0, ButtonLogoff, "")
	if v := m.View(t0); v.PanelTitle != "" {
		t.Fatalf("подтверждение выхода: заголовок %q", v.PanelTitle)
	}
	if v := locked(timeUpDecision()).View(t0); v.PanelTitle != "" {
		t.Fatalf("без панели: заголовок %q", v.PanelTitle)
	}
}

// Ловит (R-9): выход из-под панели ничего не делает, оставляет панель пароля открытой с набранным паролем
// (поле не очищается) или выходит без подтверждения; выход из-под панели промокода оставляет ответ на код.
func TestExitUnderPanel(t *testing.T) {
	// Выход из-под панели пароля с ошибкой: подтверждение выхода вместо панели, ошибка убрана, поле очищено.
	m := withPasswordPanel(t, timeUpDecision())
	m.Press(t0, ButtonSubmitPassword, "")
	before := m.View(t0)
	if before.PasswordError == "" {
		t.Fatalf("пустой пароль не дал ошибки: %+v", before)
	}
	if a := m.Press(t0, ButtonLogoff, ""); a.Kind != ActNone {
		t.Fatalf("«Выйти из учётной записи» из-под панели вышла без вопроса: %+v", a)
	}
	v := m.View(t0)
	if v.Panel != PanelConfirmLogoff || v.PasswordError != "" || v.PasswordClearSeq <= before.PasswordClearSeq ||
		!reflect.DeepEqual(v.Buttons, panelExits()) {
		t.Fatalf("после выхода из-под панели пароля: Panel=%v Error=%q Seq=%d (было %d) Buttons=%+v",
			v.Panel, v.PasswordError, v.PasswordClearSeq, before.PasswordClearSeq, v.Buttons)
	}
	if a := m.Press(t0, ButtonConfirmLogoff, ""); a != (Action{Kind: ActLogoff}) {
		t.Fatalf("«Выйти» в подтверждении: %+v", a)
	}

	// Из подтверждения выхода — «Выключить компьютер»: подтверждение выключения.
	m = locked(timeUpDecision())
	m.Press(t0, ButtonLogoff, "")
	m.Press(t0, ButtonShutdown, "")
	if v := m.View(t0); v.Panel != PanelConfirmShutdown {
		t.Fatalf("выключение из-под подтверждения выхода: Panel=%v", v.Panel)
	}

	// Из выбора после пароля — «Выключить компьютер»: подтверждение выключения, выбор закрыт.
	m = withChoices(t, timeUpDecision())
	m.Press(t0, ButtonShutdown, "")
	if v := m.View(t0); v.Panel != PanelConfirmShutdown || len(v.Choices) != 2 {
		t.Fatalf("выключение из-под выбора: Panel=%v Choices=%+v", v.Panel, v.Choices)
	}

	// Смена пользователя из-под панели пароля: сразу, панель закрыта и поле очищено (в оставленном сеансе
	// не висит набранного пароля).
	m = withPasswordPanel(t, timeUpDecision())
	seq := m.View(t0).PasswordClearSeq
	if a := m.Press(t0, ButtonSwitchUser, ""); a != (Action{Kind: ActSwitchUser}) {
		t.Fatalf("смена пользователя из-под панели: %+v", a)
	}
	if v := m.View(t0); v.Panel != PanelNone || v.PasswordClearSeq <= seq || len(v.Buttons) != testScreenButtons {
		t.Fatalf("после смены пользователя из-под панели: Panel=%v Seq=%d (было %d) Buttons=%d", v.Panel, v.PasswordClearSeq, seq, len(v.Buttons))
	}

	// Из-под панели промокода с ответом неудачи: подтверждение выхода, ответ убран.
	m = locked(timeUpDecision())
	m.Press(t0, ButtonPromo, "")
	m.OnPromoResult(t0, PromoResult{BadCode: true, Error: "Код не подходит"})
	if v := m.View(t0); v.Panel != PanelPromo || v.Promo == nil {
		t.Fatalf("неудача промокода не показана: Panel=%v Promo=%+v", v.Panel, v.Promo)
	}
	m.Press(t0, ButtonLogoff, "")
	if v := m.View(t0); v.Panel != PanelConfirmLogoff || v.Promo != nil || v.PasswordError != "" {
		t.Fatalf("выход из-под промокода: Panel=%v Promo=%+v Error=%q", v.Panel, v.Promo, v.PasswordError)
	}
}
