package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Ловит: поле ждущего сообщения не попало в файл (нет тега, неэкспортировано) и после
// перезапуска сообщение приходит без тела, срока или адресата.
func TestHeldSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	in := []heldMsg{
		{Msg: Msg{ID: "m1", From: "ph1", Kind: "note", Body: json.RawMessage(`{"data":"D1","sig":"S1"}`)}, PCID: "pc1", HoldUntilMs: 1800000000000, AcceptedMs: 1700000000000, givenMs: 5},
		{Msg: Msg{ID: "m2", From: "ph2", Kind: "note", Body: json.RawMessage(`{"data":"<&>","sig":"S2"}`)}, PCID: "pc2", HoldUntilMs: 1800000000001, AcceptedMs: 1700000000001},
	}
	if err := st.saveHeld(in); err != nil {
		t.Fatalf("saveHeld: %v", err)
	}
	st2, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := st2.loadHeld()
	if err != nil {
		t.Fatalf("loadHeld: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("загружено %d, ждали 2", len(got))
	}
	want := []struct {
		id, from, kind, body, pc string
		until, acc               int64
	}{
		{"m1", "ph1", "note", `{"data":"D1","sig":"S1"}`, "pc1", 1800000000000, 1700000000000},
		{"m2", "ph2", "note", `{"data":"<&>","sig":"S2"}`, "pc2", 1800000000001, 1700000000001},
	}
	for i, w := range want {
		g := got[i]
		if g.Msg.ID != w.id || g.Msg.From != w.from || g.Msg.Kind != w.kind || string(g.Msg.Body) != w.body ||
			g.PCID != w.pc || g.HoldUntilMs != w.until || g.AcceptedMs != w.acc {
			t.Fatalf("запись %d: %+v, ждали %+v", i, g, w)
		}
		if g.givenMs != 0 {
			t.Fatalf("запись %d: givenMs %d из файла, ждали 0 (только память)", i, g.givenMs)
		}
	}
}

// Ловит: нет файла held.json (первый запуск после обновления) — ошибка запуска вместо пустого списка.
func TestHeldMissingFileIsEmpty(t *testing.T) {
	st, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.loadHeld()
	if err != nil || len(got) != 0 {
		t.Fatalf("нет файла: %v, %d записей; ждали пусто без ошибки", err, len(got))
	}
}

// Ловит: held.json пишется с правами по умолчанию (0644) или оставляет временные файлы.
func TestHeldFileMode0600(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("права файла — только на Linux")
	}
	dir := t.TempDir()
	st, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.saveHeld([]heldMsg{{Msg: Msg{ID: "m1", From: "ph1", Kind: "note", Body: json.RawMessage(`{}`)}, PCID: "pc1", HoldUntilMs: 2, AcceptedMs: 1}}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, "held.json"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("права held.json %v, ждали 0600", fi.Mode().Perm())
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*.tmp"))
	if len(left) != 0 {
		t.Fatalf("остались временные файлы: %v", left)
	}
}

// Ловит: испорченный held.json тихо обнуляется — ждущие сообщения родителя пропадают без следа
// (PL-93: сбой чтения не маскируется под пустой ответ).
func TestCorruptHeldRefused(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "held.json"), []byte("{oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(Config{DataDir: dir}); err == nil {
		t.Fatal("испорченный held.json должен давать ошибку запуска, а не тихо обнуляться")
	}
}

// Ловит: при запуске из файла поднимаются истёкшие сообщения и сообщения удалённого компьютера
// (или отвязанного телефона), и файл ими так и остаётся засорён.
func TestHeldDroppedOnLoad(t *testing.T) {
	dir := t.TempDir()
	e := newEnv(t, tcfg{Dir: dir})
	p := e.pair()
	now := e.clock.Now().UnixMilli()
	list := []heldMsg{
		{Msg: Msg{ID: "live", From: p.phoneID, Kind: "note", Body: json.RawMessage(`{}`)}, PCID: p.pcID, HoldUntilMs: now + 3600000, AcceptedMs: now - 1000},
		{Msg: Msg{ID: "expired", From: p.phoneID, Kind: "note", Body: json.RawMessage(`{}`)}, PCID: p.pcID, HoldUntilMs: now, AcceptedMs: now - 2000},
		{Msg: Msg{ID: "foreignpc", From: p.phoneID, Kind: "note", Body: json.RawMessage(`{}`)}, PCID: "nosuchpc", HoldUntilMs: now + 3600000, AcceptedMs: now - 3000},
		{Msg: Msg{ID: "nophone", From: "nosuchphone", Kind: "note", Body: json.RawMessage(`{}`)}, PCID: p.pcID, HoldUntilMs: now + 3600000, AcceptedMs: now - 4000},
	}
	if err := e.s.store.saveHeld(list); err != nil {
		t.Fatal(err)
	}
	e2 := newEnv(t, tcfg{Dir: dir, Clock: e.clock})
	if n := e2.s.heldLen(p.pcID); n != 1 {
		t.Fatalf("после запуска ждущих %d, ждали 1", n)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "held.json"))
	if !strings.Contains(string(raw), `"live"`) {
		t.Fatalf("живое сообщение пропало из файла: %s", raw)
	}
	for _, id := range []string{`"expired"`, `"foreignpc"`, `"nophone"`} {
		if strings.Contains(string(raw), id) {
			t.Fatalf("в файле осталось %s: %s", id, raw)
		}
	}
}

// Ловит: takeHeld выдаёт сообщение в миг срока или после него, если до опроса его не убрала
// чистка (сообщение вчерашнего дня у ребёнка).
func TestTakeHeldSkipsExpired(t *testing.T) {
	b := newBox()
	b.held = []heldMsg{
		{Msg: Msg{ID: "old", From: "ph", Kind: "note", Body: json.RawMessage(`{}`)}, PCID: "pc", HoldUntilMs: 1000, AcceptedMs: 1},
		{Msg: Msg{ID: "new", From: "ph", Kind: "note", Body: json.RawMessage(`{}`)}, PCID: "pc", HoldUntilMs: 1001, AcceptedMs: 2},
	}
	out, _, _ := b.takeHeld(time.UnixMilli(1000), pollBudget)
	if len(out) != 1 || out[0].ID != "new" {
		t.Fatalf("выдано %v, ждали только new", out)
	}
}

// Ловит: held.json пишется в порядке id при совпавшем моменте приёма — после перезапуска сервера
// компьютер получит ждущие не в порядке отправки (R-10).
func TestHeldListKeepsAcceptOrder(t *testing.T) {
	s := &Server{boxes: map[string]*pcBox{}}
	b := s.box("pc1")
	for _, id := range []string{"z", "a", "m"} {
		b.held = append(b.held, heldMsg{Msg: Msg{ID: id}, PCID: "pc1", AcceptedMs: 1000})
	}
	s.box("pc0").held = append(s.box("pc0").held, heldMsg{Msg: Msg{ID: "q"}, PCID: "pc0", AcceptedMs: 999})
	var got []string
	for _, h := range s.heldList() {
		got = append(got, h.Msg.ID)
	}
	if strings.Join(got, ",") != "q,z,a,m" {
		t.Fatalf("порядок held.json %v, ждали q,z,a,m (по приёму, внутри компьютера — как в списке)", got)
	}
}

// ---------- повтор ждущего с теми же байтами data (протокол 1.7, раздел 3) ----------

// heldWaiter — ожидатель телефона для ждущего id (nil — никто не ждёт).
func heldWaiter(s *Server, id string) *waiter {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.waiters[id]
}

// Ловит: повтор телефона после обрыва связи (те же байты data, другая подпись) ложится второй
// записью — «Отменить» снимает только вторую, а первая выполнится; или сравнение идёт по всему
// телу (подпись ECDSA случайна) — дубль не узнаётся; или правило вредит сообщениям (note).
func TestHeldRetrySameDataOneRecord(t *testing.T) {
	for _, kind := range []string{"cmd", "note"} {
		t.Run(kind, func(t *testing.T) {
			e := newEnv(t, tcfg{ReplyWait: 5 * time.Millisecond})
			p := e.pair()
			r1 := e.post("/v1/phone/send", p.phoneToken, heldSend(kind, t0Ms+3600*1000, `{"data":"RDE","sig":"S1"}`))
			expectQueued(t, r1)
			r2 := e.post("/v1/phone/send", p.phoneToken, heldSend(kind, t0Ms+3600*1000, `{"data":"RDE","sig":"S2"}`))
			expectQueued(t, r2)
			if r1.str("holdId") != r2.str("holdId") {
				t.Fatalf("повтор получил новый holdId %q, ждали прежний %q", r2.str("holdId"), r1.str("holdId"))
			}
			if n := e.s.heldLen(p.pcID); n != 1 {
				t.Fatalf("после повтора ждущих %d, ждали 1", n)
			}
			if n := heldOnDisk(t, e.dir); n != 1 {
				t.Fatalf("после повтора в held.json %d, ждали 1", n)
			}
			expectCancel(t, e.cancelHeld(p.phoneToken, r1.str("holdId")), true, false)
			if m := msgs(t, e.get("/v1/pc/poll?wait=0", p.pcToken)); len(m) != 0 {
				t.Fatalf("после отмены компьютеру выдано: %v", m)
			}
			if n := heldOnDisk(t, e.dir); n != 0 {
				t.Fatalf("после отмены в held.json %d", n)
			}
		})
	}
}

// Ловит: разные отправки склеиваются в одну (второе «+15» пропало): другие байты data, тот же
// data у другого вида или у другого телефона, тела без data (телефоны до 0.8.7 — раздел 8).
func TestHeldDifferentSendsTwoRecords(t *testing.T) {
	cases := []struct {
		name         string
		kind1, kind2 string
		body1, body2 string
		secondPhone  bool
	}{
		{"другие data", "cmd", "cmd", `{"data":"RDE","sig":"S"}`, `{"data":"RDF","sig":"S"}`, false},
		{"другой вид", "cmd", "note", `{"data":"RDE","sig":"S"}`, `{"data":"RDE","sig":"S"}`, false},
		{"другой телефон", "cmd", "cmd", `{"data":"RDE","sig":"S"}`, `{"data":"RDE","sig":"S"}`, true},
		{"без data", "cmd", "cmd", `{"sig":"S"}`, `{"sig":"S"}`, false},
		{"data null", "cmd", "cmd", `{"data":null}`, `{"data":null}`, false},
		{"не объект", "cmd", "cmd", `"A"`, `"A"`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, tcfg{ReplyWait: 5 * time.Millisecond})
			p := e.pair()
			tok2 := p.phoneToken
			if c.secondPhone {
				_, tok2 = e.pairPhone(p.pcToken)
			}
			r1 := e.post("/v1/phone/send", p.phoneToken, heldSend(c.kind1, t0Ms+3600*1000, c.body1))
			expectQueued(t, r1)
			r2 := e.post("/v1/phone/send", tok2, heldSend(c.kind2, t0Ms+3600*1000, c.body2))
			expectQueued(t, r2)
			if r1.str("holdId") == r2.str("holdId") {
				t.Fatalf("разные отправки получили один holdId %q", r1.str("holdId"))
			}
			if n := e.s.heldLen(p.pcID); n != 2 {
				t.Fatalf("ждущих %d, ждали 2", n)
			}
			if n := heldOnDisk(t, e.dir); n != 2 {
				t.Fatalf("в held.json %d, ждали 2", n)
			}
		})
	}
}

// Ловит: повтор уже выданного компьютеру действия ложится новой записью (компьютер получит его
// снова, а «Отменить» нового ответит «Отменено», хотя первое могло выполниться).
func TestHeldRetryAfterGivenSameHoldID(t *testing.T) {
	e := newEnv(t, tcfg{ReplyWait: 5 * time.Millisecond})
	p := e.pair()
	r1 := e.post("/v1/phone/send", p.phoneToken, heldSend("cmd", t0Ms+3600*1000, `{"data":"RDE","sig":"S1"}`))
	expectQueued(t, r1)
	id := r1.str("holdId")
	if m := msgs(t, e.get("/v1/pc/poll?wait=0", p.pcToken)); len(m) != 1 || m[0]["id"] != id {
		t.Fatalf("опрос: %v", m)
	}
	r2 := e.post("/v1/phone/send", p.phoneToken, heldSend("cmd", t0Ms+3600*1000, `{"data":"RDE","sig":"S2"}`))
	expectQueued(t, r2)
	if r2.str("holdId") != id {
		t.Fatalf("повтор выданного получил holdId %q, ждали %q", r2.str("holdId"), id)
	}
	if n := e.s.heldLen(p.pcID); n != 1 {
		t.Fatalf("ждущих %d, ждали 1", n)
	}
	if m := msgs(t, e.get("/v1/pc/poll?wait=0", p.pcToken)); len(m) != 0 {
		t.Fatalf("повтор выдан компьютеру раньше 60 с: %v", m)
	}
	expectCancel(t, e.cancelHeld(p.phoneToken, id), false, true)
}

// Ловит: после перезапуска сервера (held.json, тело без пробелов) повтор не узнаётся и ложится
// второй записью; или срок прошёл, а повтор всё равно «прилипает» к истёкшей записи.
func TestHeldRetryAfterRestart(t *testing.T) {
	dir := t.TempDir()
	e := newEnv(t, tcfg{Dir: dir, ReplyWait: 5 * time.Millisecond})
	p := e.pair()
	r1 := e.post("/v1/phone/send", p.phoneToken, heldSend("cmd", t0Ms+3600*1000, `{ "data" : "RDE" , "sig" : "S1" }`))
	expectQueued(t, r1)
	e.clock.Add(10 * time.Minute)
	e2 := newEnv(t, tcfg{Dir: dir, Clock: e.clock, ReplyWait: 5 * time.Millisecond})
	r2 := e2.post("/v1/phone/send", p.phoneToken, heldSend("cmd", t0Ms+3600*1000, `{"data":"RDE","sig":"S2"}`))
	expectQueued(t, r2)
	if r2.str("holdId") != r1.str("holdId") {
		t.Fatalf("повтор после перезапуска получил holdId %q, ждали %q", r2.str("holdId"), r1.str("holdId"))
	}
	if n := e2.s.heldLen(p.pcID); n != 1 {
		t.Fatalf("ждущих %d, ждали 1", n)
	}
	if n := heldOnDisk(t, dir); n != 1 {
		t.Fatalf("в held.json %d, ждали 1", n)
	}
	expectCancel(t, e2.cancelHeld(p.phoneToken, r1.str("holdId")), true, false)
	if m := msgs(t, e2.get("/v1/pc/poll?wait=0", p.pcToken)); len(m) != 0 {
		t.Fatalf("после отмены выдано: %v", m)
	}
}

// Ловит: повтор после срока прежней записи не принимается или отдаёт старый holdId истёкшей.
func TestHeldRetryAfterExpiryNewRecord(t *testing.T) {
	e := newEnv(t, tcfg{ReplyWait: 5 * time.Millisecond})
	p := e.pair()
	r1 := e.post("/v1/phone/send", p.phoneToken, heldSend("cmd", t0Ms+30*60*1000, `{"data":"RDE","sig":"S1"}`))
	expectQueued(t, r1)
	e.clock.Add(30 * time.Minute)
	r2 := e.post("/v1/phone/send", p.phoneToken, heldSend("cmd", t0Ms+3600*1000, `{"data":"RDE","sig":"S2"}`))
	expectQueued(t, r2)
	if r2.str("holdId") == r1.str("holdId") {
		t.Fatalf("повтор после срока получил holdId истёкшей записи")
	}
	if m := msgs(t, e.get("/v1/pc/poll?wait=0", p.pcToken)); len(m) != 1 || m[0]["id"] != r2.str("holdId") {
		t.Fatalf("ждали одну новую запись: %v", m)
	}
}

// Ловит: телефон, повторивший отправку, не получает ответ компьютера (ждёт только первый
// запрос, чьё соединение оборвалось); или конец ожидания первого запроса снимает ожидателя
// повтора — ответ компьютера теряется, телефон пишет «Ждёт», хотя действие выполнено.
func TestHeldRetryGetsReply(t *testing.T) {
	e := newEnv(t, tcfg{ReplyWait: 3 * time.Second})
	p := e.pair()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := e.async(req{method: "POST", path: "/v1/phone/send", token: p.phoneToken, ctx: ctx,
		body: heldSend("cmd", t0Ms+3600*1000, `{"data":"RDE","sig":"S1"}`)})
	waitFor(t, 2*time.Second, func() bool { return e.s.heldLen(p.pcID) == 1 })
	id := heldIDs(e.s, p.pcID)[0]
	w1 := heldWaiter(e.s, id)
	second := e.async(req{method: "POST", path: "/v1/phone/send", token: p.phoneToken,
		body: heldSend("cmd", t0Ms+3600*1000, `{"data":"RDE","sig":"S2"}`)})
	waitFor(t, 2*time.Second, func() bool { w := heldWaiter(e.s, id); return w != nil && w != w1 })
	cancel() // соединение первой попытки оборвалось
	wait(t, first, 2*time.Second)
	if n := e.s.heldLen(p.pcID); n != 1 {
		t.Fatalf("ждущих %d, ждали 1", n)
	}
	m := msgs(t, e.get("/v1/pc/poll?wait=0", p.pcToken))
	if len(m) != 1 || m[0]["id"] != id {
		t.Fatalf("опрос: %v", m)
	}
	expect(t, e.post("/v1/pc/reply", p.pcToken, `{"to":"`+p.phoneID+`","replyTo":"`+id+`","kind":"cmdr","body":{"ok":true}}`), 200, "")
	r := wait(t, second, 2*time.Second)
	expect(t, r, 200, "")
	if r.M["reply"] == nil || r.str("holdId") != id {
		t.Fatalf("повтор ждал ответ {\"reply\",\"holdId\":%q}: %s", id, r.Raw)
	}
}
