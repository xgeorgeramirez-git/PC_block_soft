package main

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// FB-57 (0.8.9): «время добавилось, а телефон пишет "компьютер не в сети"». Соединение опроса оборвалось
// без ответа (Wi-Fi, сон, роутер), компьютер открыл новое, а сервер отдал команду в старое: она доходила
// только через 60 с, телефон к этому времени уже показал «не в сети».

// Ловит: ждущее отдаётся старому опросу того же компьютера, хотя уже идёт новый.
func TestOldPollDoesNotStealHeld(t *testing.T) {
	e := newEnv(t, tcfg{PollMax: 3 * time.Second, ReplyWait: 3 * time.Second})
	p := e.pair()
	old := e.async(req{method: "GET", path: "/v1/pc/poll?wait=25", token: p.pcToken})
	time.Sleep(30 * time.Millisecond)
	fresh := e.async(req{method: "GET", path: "/v1/pc/poll?wait=25", token: p.pcToken})
	time.Sleep(30 * time.Millisecond)
	for i := 0; i < 5; i++ {
		send := e.async(req{method: "POST", path: "/v1/phone/send", token: p.phoneToken, body: holdBody(t, "cmd", i, e.clock.Now().Add(time.Hour))})
		got := msgs(t, wait(t, fresh, time.Second))
		if len(got) != 1 {
			t.Fatalf("круг %d: новый опрос получил %d сообщений: команда ушла в старое соединение", i, len(got))
		}
		expect(t, e.post("/v1/pc/reply", p.pcToken, `{"to":"`+p.phoneID+`","replyTo":"`+got[0]["id"].(string)+`","kind":"cmdr","body":{}}`), 200, "")
		if r := wait(t, send, time.Second); r.M["reply"] == nil {
			t.Fatalf("круг %d: телефон не получил ответ: %s", i, r.Raw)
		}
		fresh = e.async(req{method: "GET", path: "/v1/pc/poll?wait=25", token: p.pcToken})
		time.Sleep(20 * time.Millisecond)
	}
	if n := len(msgs(t, wait(t, old, 5*time.Second))); n != 0 {
		t.Fatalf("старый опрос получил %d сообщений", n)
	}
}

// Ловит: опрос, который компьютер сам отменил (выход из сна), забирает ждущее в закрытое соединение или
// продлевает «на связи».
func TestCanceledPollTakesNothing(t *testing.T) {
	e := newEnv(t, tcfg{PollMax: 3 * time.Second, ReplyWait: 50 * time.Millisecond})
	p := e.pair()
	r := e.post("/v1/phone/send", p.phoneToken, holdBody(t, "cmd", 1, e.clock.Now().Add(time.Hour)))
	if r.M["queued"] != true {
		t.Fatalf("ждущее: %s", r.Raw)
	}
	if n := len(msgs(t, e.get("/v1/pc/poll?wait=0", p.pcToken))); n != 1 {
		t.Fatalf("первая выдача: %d", n)
	}
	ctx, cancel := context.WithCancel(context.Background())
	poll := e.async(req{method: "GET", path: "/v1/pc/poll?wait=25", token: p.pcToken, ctx: ctx})
	time.Sleep(30 * time.Millisecond)
	e.clock.Add(heldRegive) // пора выдать снова, но опрос уже отменён
	cancel()
	wait(t, poll, time.Second)
	if st := e.get("/v1/phone/status", p.phoneToken); st.num("serverNowMs")-st.num("pcLastSeenMs") != heldRegive.Milliseconds() {
		t.Fatalf("отменённый опрос продлил «на связи»: %s", st.Raw)
	}
	if n := len(msgs(t, e.get("/v1/pc/poll?wait=0", p.pcToken))); n != 1 {
		t.Fatalf("после отменённого опроса выдано %d: ждущее ушло в закрытое соединение", n)
	}
}

func holdBody(t *testing.T, kind string, n int, until time.Time) string {
	t.Helper()
	return fmt.Sprintf(`{"kind":%q,"holdUntilMs":%d,"body":{"data":"C%d","sig":"S"}}`, kind, until.UnixMilli(), n)
}

// Ловит (FB-57): ответ «ждёт» не говорит, на связи ли компьютер и забрал ли он команду, — телефон пишет
// «компьютер не в сети» про компьютер, который просто ещё не ответил.
func TestQueuedTellsPcState(t *testing.T) {
	e := newEnv(t, tcfg{ReplyWait: 60 * time.Millisecond})
	p := e.pair()
	state := func(n int) (any, any) {
		t.Helper()
		r := e.post("/v1/phone/send", p.phoneToken, holdBody(t, "cmd", n, e.clock.Now().Add(time.Hour)))
		expectQueued(t, r)
		return r.M["online"], r.M["handed"]
	}
	if on, h := state(1); on != true || h != false {
		t.Fatalf("на связи, не забирал: online %v, handed %v", on, h)
	}
	e.clock.Add(61 * time.Second)
	if on, h := state(2); on != false || h != false {
		t.Fatalf("не на связи: online %v, handed %v", on, h)
	}
	send := e.async(req{method: "POST", path: "/v1/phone/send", token: p.phoneToken, body: holdBody(t, "cmd", 3, e.clock.Now().Add(time.Hour))})
	waitFor(t, time.Second, func() bool { return e.s.heldLen(p.pcID) == 3 })
	if n := len(msgs(t, e.get("/v1/pc/poll?wait=0", p.pcToken))); n != 3 {
		t.Fatalf("выдано %d", n)
	}
	if r := wait(t, send, time.Second); r.M["online"] != true || r.M["handed"] != true {
		t.Fatalf("забрал, но не ответил: %s", r.Raw)
	}
}
