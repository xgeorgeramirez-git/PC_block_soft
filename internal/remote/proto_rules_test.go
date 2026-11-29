package remote

import (
	"encoding/json"
	"strings"
	"testing"
)

// Лимиты и запретные часы с телефона (протокол 1.6, раздел 5е, FR-48).

// ruleWeek — 7 дней лимитов JSON-ом телефона; day(i) — строка дня i (1…7).
func ruleWeek(day func(i int) string) string {
	parts := make([]string, 0, 7)
	for i := 1; i <= 7; i++ {
		parts = append(parts, day(i))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func ruleDay(i int) string {
	return `{"weekday":` + itoa(int64(i)) + `,"totalMin":90,"unlimited":false,"gamesMin":60,"gamesUnlimited":false,"videoMin":0,"videoUnlimited":true}`
}

// ruleIntervals — n промежутков у дня wd JSON-ом телефона (по часу с 00:00).
func ruleIntervals(wd, n int) []string {
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, `{"weekday":`+itoa(int64(wd))+`,"startMin":`+itoa(int64(i*120))+`,"endMin":`+itoa(int64(i*120+60))+`}`)
	}
	return out
}

// Ловит: верные rulesGet/rulesSet отклонены; части и версии не разобраны или перепутаны;
// HasLimits/HasForbid не отличают «части нет» от «пустой части»; числа минут и «7 дней» отклоняются
// здесь (это правила окна: служба отвечает invalid с полем и текстом окна, а не range).
func TestCheckCommandRulesValid(t *testing.T) {
	f := newOpsFixture(t)
	week := ruleWeek(ruleDay)
	fri := `[{"weekday":5,"startMin":1260,"endMin":420}]`
	cases := []struct {
		name       string
		fields     string
		hasLimits  bool
		hasForbid  bool
		limitsVer  string
		forbidVer  string
		limits     int
		forbid     int
		firstLimit RuleLimit
	}{
		{"rulesGet", `"op":"rulesGet"`, false, false, "", "", 0, 0, RuleLimit{}},
		{"rulesSet лимиты", `"op":"rulesSet","limitsVer":"L1","limits":` + week, true, false, "L1", "", 7, 0,
			RuleLimit{Weekday: 1, TotalMin: 90, GamesMin: 60, VideoUnlimited: true}},
		{"rulesSet запретные часы", `"op":"rulesSet","forbidVer":"F1","forbid":` + fri, false, true, "", "F1", 0, 1, RuleLimit{}},
		{"rulesSet обе части", `"op":"rulesSet","limitsVer":"L1","limits":` + week + `,"forbidVer":"F1","forbid":` + fri, true, true, "L1", "F1", 7, 1,
			RuleLimit{Weekday: 1, TotalMin: 90, GamesMin: 60, VideoUnlimited: true}},
		{"пустой список запретных часов", `"op":"rulesSet","forbidVer":"F1","forbid":[]`, false, true, "", "F1", 0, 0, RuleLimit{}},
		{"6 промежутков у дня", `"op":"rulesSet","forbidVer":"F1","forbid":[` + strings.Join(ruleIntervals(2, 6), ",") + `]`, false, true, "", "F1", 0, 6, RuleLimit{}},
		{"42 промежутка за неделю", `"op":"rulesSet","forbidVer":"F1","forbid":[` + strings.Join(append(append(append(append(append(append(
			ruleIntervals(1, 6), ruleIntervals(2, 6)...), ruleIntervals(3, 6)...), ruleIntervals(4, 6)...), ruleIntervals(5, 6)...), ruleIntervals(6, 6)...), ruleIntervals(7, 6)...), ",") + `]`,
			false, true, "", "F1", 0, 42, RuleLimit{}},
		// Правила окна — у службы (invalid), здесь проходят.
		{"25 ч у понедельника", `"op":"rulesSet","limitsVer":"L1","limits":` + ruleWeek(func(i int) string {
			if i == 1 {
				return `{"weekday":1,"totalMin":1500,"unlimited":false,"gamesMin":0,"gamesUnlimited":true,"videoMin":0,"videoUnlimited":true}`
			}
			return ruleDay(i)
		}), true, false, "L1", "", 7, 0, RuleLimit{Weekday: 1, TotalMin: 1500, GamesUnlimited: true, VideoUnlimited: true}},
		{"3 дня вместо 7", `"op":"rulesSet","limitsVer":"L1","limits":[` + ruleDay(1) + `,` + ruleDay(2) + `,` + ruleDay(3) + `]`, true, false, "L1", "", 3, 0,
			RuleLimit{Weekday: 1, TotalMin: 90, GamesMin: 60, VideoUnlimited: true}},
		{"начало равно концу и минуты вне суток", `"op":"rulesSet","forbidVer":"F1","forbid":[{"weekday":1,"startMin":600,"endMin":600},{"weekday":2,"startMin":-5,"endMin":2000}]`,
			false, true, "", "F1", 0, 2, RuleLimit{}},
		// Без ключа videoUnlimited — видео без отдельного лимита, как WeekdayLimit окна (S-3); без
		// unlimited и gamesUnlimited — false, тоже как окно.
		{"день без флагов «Без лимита»", `"op":"rulesSet","limitsVer":"L1","limits":` + ruleWeek(func(i int) string {
			return `{"weekday":` + itoa(int64(i)) + `,"totalMin":90,"gamesMin":60}`
		}), true, false, "L1", "", 7, 0, RuleLimit{Weekday: 1, TotalMin: 90, GamesMin: 60, VideoUnlimited: true}},
		{"версия 64 знака", `"op":"rulesSet","limitsVer":"` + strings.Repeat("v", 64) + `","limits":` + week, true, false, strings.Repeat("v", 64), "", 7, 0,
			RuleLimit{Weekday: 1, TotalMin: 90, GamesMin: 60, VideoUnlimited: true}},
	}
	for _, c := range cases {
		cmd, code := f.check(17, 3, c.fields)
		if code != "" {
			t.Errorf("%s: код %q", c.name, code)
			continue
		}
		if cmd.HasLimits != c.hasLimits || cmd.HasForbid != c.hasForbid || cmd.LimitsVer != c.limitsVer || cmd.ForbidVer != c.forbidVer ||
			len(cmd.Limits) != c.limits || len(cmd.Forbid) != c.forbid {
			t.Errorf("%s: разобрано limits %v/%q/%d forbid %v/%q/%d", c.name, cmd.HasLimits, cmd.LimitsVer, len(cmd.Limits), cmd.HasForbid, cmd.ForbidVer, len(cmd.Forbid))
			continue
		}
		if c.limits > 0 && cmd.Limits[0] != c.firstLimit {
			t.Errorf("%s: первый день %+v, нужно %+v", c.name, cmd.Limits[0], c.firstLimit)
		}
	}
	cmd, _ := f.check(17, 3, `"op":"rulesSet","forbidVer":"F1","forbid":`+fri)
	if cmd.Forbid[0] != (RuleInterval{Weekday: 5, StartMin: 1260, EndMin: 420}) {
		t.Fatalf("промежуток: %+v", cmd.Forbid[0])
	}
	if cmd.Forbid == nil || cmd.Limits != nil {
		t.Fatalf("пустая часть: limits %v forbid %v", cmd.Limits, cmd.Forbid)
	}
	if cmd, _ := f.check(17, 3, `"op":"rulesSet","forbidVer":"F1","forbid":[]`); cmd.Forbid == nil {
		t.Fatal("пустой список запретных часов разобран как nil (ушёл бы службе как «части нет»)")
	}
}

// Ловит (PL-85, протокол 5е): неверный JSON-тип частей правил валит разбор подписанных данных в
// bad_sig или доходит до службы; отказ по виду тратит seq (старый номер — replay вместо range);
// часть без версии, пустая версия, rulesGet с частями или без ребёнка проходят; больше 6
// промежутков у дня и weekday вне 1…7 не отсекаются до службы.
func TestCheckCommandRulesRangeKeepsSeq(t *testing.T) {
	f := newOpsFixture(t)
	week := ruleWeek(ruleDay)
	fri := `[{"weekday":5,"startMin":1260,"endMin":420}]`
	bad := []struct {
		name   string
		child  int64
		fields string
	}{
		{"rulesGet без ребёнка", 0, `"op":"rulesGet"`},
		{"rulesGet с delta", 3, `"op":"rulesGet","delta":15`},
		{"rulesGet с лимитами", 3, `"op":"rulesGet","limitsVer":"L1","limits":` + week},
		{"rulesGet с запретными часами", 3, `"op":"rulesGet","forbid":[]`},
		{"rulesGet с версией", 3, `"op":"rulesGet","forbidVer":"F1"`},
		{"rulesSet без частей", 3, `"op":"rulesSet"`},
		{"rulesSet только версии", 3, `"op":"rulesSet","limitsVer":"L1","forbidVer":"F1"`},
		{"rulesSet без ребёнка", 0, `"op":"rulesSet","limitsVer":"L1","limits":` + week},
		{"rulesSet с delta", 3, `"op":"rulesSet","delta":1,"limitsVer":"L1","limits":` + week},
		{"лимиты без версии", 3, `"op":"rulesSet","limits":` + week},
		{"запретные часы без версии", 3, `"op":"rulesSet","forbid":` + fri},
		{"запретные часы с чужой версией", 3, `"op":"rulesSet","limitsVer":"L1","forbid":` + fri},
		{"пустая версия", 3, `"op":"rulesSet","limitsVer":"","limits":` + week},
		{"версия 65 знаков", 3, `"op":"rulesSet","limitsVer":"` + strings.Repeat("v", 65) + `","limits":` + week},
		{"версия числом", 3, `"op":"rulesSet","limitsVer":1,"limits":` + week},
		{"версия null", 3, `"op":"rulesSet","forbidVer":null,"forbid":` + fri},
		{"лимиты объектом", 3, `"op":"rulesSet","limitsVer":"L1","limits":` + ruleDay(1)},
		{"лимиты строкой", 3, `"op":"rulesSet","limitsVer":"L1","limits":"7"`},
		{"лимиты null", 3, `"op":"rulesSet","limitsVer":"L1","limits":null`},
		{"день null", 3, `"op":"rulesSet","limitsVer":"L1","limits":[null]`},
		{"день числом", 3, `"op":"rulesSet","limitsVer":"L1","limits":[1,2]`},
		{"минуты строкой", 3, `"op":"rulesSet","limitsVer":"L1","limits":[{"weekday":1,"totalMin":"90"}]`},
		{"минуты дробью", 3, `"op":"rulesSet","limitsVer":"L1","limits":[{"weekday":1,"totalMin":90.5}]`},
		{"минуты 90.0", 3, `"op":"rulesSet","limitsVer":"L1","limits":[{"weekday":1,"gamesMin":90.0}]`},
		{"минуты степенью", 3, `"op":"rulesSet","limitsVer":"L1","limits":[{"weekday":1,"videoMin":9e1}]`},
		{"минуты null", 3, `"op":"rulesSet","limitsVer":"L1","limits":[{"weekday":1,"totalMin":null}]`},
		{"флаг строкой", 3, `"op":"rulesSet","limitsVer":"L1","limits":[{"weekday":1,"unlimited":"true"}]`},
		{"флаг числом", 3, `"op":"rulesSet","limitsVer":"L1","limits":[{"weekday":1,"gamesUnlimited":1}]`},
		{"флаг null", 3, `"op":"rulesSet","limitsVer":"L1","limits":[{"weekday":1,"videoUnlimited":null}]`},
		{"день лимитов без weekday", 3, `"op":"rulesSet","limitsVer":"L1","limits":[{"totalMin":90}]`},
		{"день недели строкой", 3, `"op":"rulesSet","limitsVer":"L1","limits":[{"weekday":"1"}]`},
		{"запретные часы объектом", 3, `"op":"rulesSet","forbidVer":"F1","forbid":{"weekday":5}`},
		{"промежуток строкой", 3, `"op":"rulesSet","forbidVer":"F1","forbid":["21:00-07:00"]`},
		{"промежуток null", 3, `"op":"rulesSet","forbidVer":"F1","forbid":[null]`},
		{"начало строкой", 3, `"op":"rulesSet","forbidVer":"F1","forbid":[{"weekday":5,"startMin":"1260","endMin":420}]`},
		{"конец дробью", 3, `"op":"rulesSet","forbidVer":"F1","forbid":[{"weekday":5,"startMin":1260,"endMin":420.5}]`},
		{"день промежутка 0", 3, `"op":"rulesSet","forbidVer":"F1","forbid":[{"weekday":0,"startMin":1260,"endMin":420}]`},
		{"день промежутка 8", 3, `"op":"rulesSet","forbidVer":"F1","forbid":[{"weekday":8,"startMin":1260,"endMin":420}]`},
		{"день промежутка нет", 3, `"op":"rulesSet","forbidVer":"F1","forbid":[{"startMin":1260,"endMin":420}]`},
		{"7 промежутков у дня", 3, `"op":"rulesSet","forbidVer":"F1","forbid":[` + strings.Join(ruleIntervals(3, 7), ",") + `]`},
		{"лимиты верные, запретные часы неверные", 3, `"op":"rulesSet","limitsVer":"L1","limits":` + week + `,"forbidVer":"F1","forbid":[{"weekday":9,"startMin":0,"endMin":60}]`},
	}
	for _, c := range bad {
		if _, code := f.check(17, c.child, c.fields); code != ErrCodeRange {
			t.Errorf("%s: %q, нужно range", c.name, code)
		}
		// Номер не тратится: тот же отказ со старым seq — range, а не replay.
		if _, code := f.check(3, c.child, c.fields); code != ErrCodeRange {
			t.Errorf("%s со старым seq: %q, нужно range", c.name, code)
		}
	}
	// Верные со старым seq — replay (проверка вида идёт раньше, но номер всё равно сверяется).
	if _, code := f.check(16, 3, `"op":"rulesGet"`); code != ErrCodeReplay {
		t.Fatalf("rulesGet со старым seq: %q", code)
	}
}

// Ловит: поля правил попадают в data других команд или стоят не в порядке протокола и сборки
// Kotlin (op, limitsVer, limits, forbidVer, forbid); разобранные поля уходят в JSON.
func TestCommandRulesJSON(t *testing.T) {
	c := Command{V: 1, T: TypeCmd, PC: "pc", Phone: "ph", Seq: 24, TS: 5, Child: 3, Op: OpRulesSet,
		LimitsVerRaw: json.RawMessage(`"L"`), LimitsRaw: json.RawMessage(`[]`), ForbidVerRaw: json.RawMessage(`"F"`), ForbidRaw: json.RawMessage(`[]`),
		LimitsVer: "x", ForbidVer: "y", Limits: []RuleLimit{{Weekday: 1}}, Forbid: []RuleInterval{{Weekday: 1}}, HasLimits: true, HasForbid: true}
	raw, _ := json.Marshal(c)
	if string(raw) != `{"v":1,"t":"cmd","pc":"pc","phone":"ph","seq":24,"ts":5,"child":3,"op":"rulesSet","limitsVer":"L","limits":[],"forbidVer":"F","forbid":[]}` {
		t.Fatalf("data rulesSet: %s", raw)
	}
	g, _ := json.Marshal(Command{V: 1, T: TypeCmd, PC: "pc", Phone: "ph", Seq: 23, TS: 5, Child: 3, Op: OpRulesGet})
	if string(g) != `{"v":1,"t":"cmd","pc":"pc","phone":"ph","seq":23,"ts":5,"child":3,"op":"rulesGet"}` {
		t.Fatalf("data rulesGet: %s", g)
	}
	r, _ := json.Marshal(CmdResult{V: 1, T: TypeCmdR, OK: false, Error: ErrCodeInvalid, Message: "Не больше 24 ч", Field: "limits.1", ForbidIdx: new(int)})
	if !strings.HasSuffix(string(r), `"ok":false,"message":"Не больше 24 ч","error":"invalid","field":"limits.1","forbidIdx":0}`) {
		t.Fatalf("cmdr invalid: %s", r)
	}
	if strings.Contains(string(r), `"rules"`) {
		t.Fatalf("cmdr без правил несёт rules: %s", r)
	}
}

// bigRules — правила худшего случая: 7 дней с наибольшими числами и 42 промежутка, версии 64 знака.
func bigRules() *Rules {
	r := &Rules{Child: 999999, LimitsVer: strings.Repeat("v", 64), ForbidVer: strings.Repeat("f", 64), Limits: []RuleLimit{}, Forbid: []RuleInterval{}}
	for d := 1; d <= 7; d++ {
		r.Limits = append(r.Limits, RuleLimit{Weekday: d, TotalMin: 1440, Unlimited: true, GamesMin: 1440, GamesUnlimited: true, VideoMin: 1440, VideoUnlimited: true})
		for i := 0; i < MaxForbidPerDay; i++ {
			r.Forbid = append(r.Forbid, RuleInterval{Weekday: d, StartMin: 1000 + i, EndMin: 1439})
		}
	}
	return r
}

// Ловит (PL-84, протокол 5е): rules с 42 промежутками больше 3 КБ; ответ rulesSet с правилами и
// отчётом 6 детей с 10 длинными ждущими больше 14 КБ; урезание ответа теряет rules (телефон не
// увидит итог объединения) или режет pending раньше, чем нужно; pendingCount потерян.
func TestFitReplyRulesWithReport(t *testing.T) {
	rules := bigRules()
	if raw, _ := json.Marshal(rules); len(raw) > 3<<10 {
		t.Fatalf("rules %d байт, предел 3 КБ", len(raw))
	}
	rep := bigReport(6, 50, 50)
	for i := range rep.Children {
		rep.Children[i].Today = nil
		rep.Children[i].Name = strings.Repeat("Ж", 40)
	}
	rep.Pending, rep.PendingCount = bigPending(10, 6), 10
	res := CmdResult{V: 1, T: TypeCmdR, PC: "pc-x", Phone: "ph-x", Seq: 1, Cmd: strings.Repeat("h", 43), TS: 1, OK: true,
		Message: "Сохранено. Новые правила уже действуют", Report: &rep, Rules: rules}
	raw, err := fitReply(res, KindCmdR, "m1", "ph1", MaxReportBody)
	if err != nil {
		t.Fatal(err)
	}
	if n := replyBodyLen(t, raw, KindCmdR, "m1", "ph1"); n > MaxReportBody {
		t.Fatalf("тело %d байт, предел %d", n, MaxReportBody)
	}
	var got CmdResult
	if err := json.Unmarshal(raw, &got); err != nil || got.Report == nil || got.Rules == nil {
		t.Fatalf("ответ: %v %.200s", err, raw)
	}
	if len(got.Rules.Forbid) != 42 || len(got.Rules.Limits) != 7 || got.Report.PendingCount != 10 {
		t.Fatalf("урезаны правила или pendingCount: forbid %d limits %d pendingCount %d", len(got.Rules.Forbid), len(got.Rules.Limits), got.Report.PendingCount)
	}
}
