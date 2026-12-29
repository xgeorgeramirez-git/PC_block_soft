package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"pcblock/internal/remote"
)

// fakePC — сервер связи и компьютер в одном: отвечает телефону так, как ответил бы компьютер
// через сервер (протокол, разделы 3…6), проверяя команды remote.CheckCommand.
type fakePC struct {
	t   *testing.T
	key *ecdsa.PrivateKey

	mu         sync.Mutex
	phonePub   string
	phoneDER   []byte
	nPc        []byte
	sas        string
	lastSeq    int64
	extra      int
	badCommit  bool // подменить обязательство (взломанный сервер)
	wrongHash  bool // ответ cmdr не на эту команду
	srv        *httptest.Server
	cmdApplied int
	notes      []remote.NoteReport
	noteData   string      // data последнего сообщения (FB-28: есть ли поля sticker и sound)
	note       remote.Note // последнее принятое сообщение после CheckNote
	forbid     string      // запретные часы в отчёте (раздел 6)
	forbidEnd  int64
	today      *remote.TodayReport    // статистика за сегодня в отчёте (FR-43)
	bank       int                    // копилка Миши (раздел 5в)
	promos     []remote.PromoActive   // действующие промокоды (раздел 5г)
	pending    []remote.PendingReport // ждущие решения (раздел 5д)
	ops        []string               // применённые команды 1.5: op и разобранные поля
	// Протокол 1.6.
	offline   bool             // компьютер не на связи: сообщение с holdUntilMs — queued, иначе 504
	holdUntil *int64           // holdUntilMs последнего phone/send
	power     string           // последний отчёт перед выключением или сном
	powerMs   int64            //
	rest      string           // перерыв Миши (none/active)
	restUntil int64            //
	breaks    string           // перерывы на отдых в отчёте (1.8)
	gamesLeft int64            // остаток игр и видео в отчёте
	videoLeft int64            //
	rules     remote.Rules     // правила Миши (5е)
	rulesCmds []remote.Command // принятые rulesSet
	// Протокол 1.7.
	cmdData  string             // data последней команды
	acts     []remote.ActReport // итоги ждущих действий в отчёте
	cancels  []string           // holdId запросов phone/cancel
	cancelTo map[string]string  // holdId → "canceled" | "handed" (нет — не найдено)
}

func newFakePC(t *testing.T) *fakePC {
	k, err := remote.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	f := &fakePC{t: t, key: k, nPc: make([]byte, remote.NonceLen)}
	rand.Read(f.nPc)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/phone/pair", f.hPair)
	mux.HandleFunc("POST /v1/phone/send", f.hSend)
	mux.HandleFunc("GET /v1/phone/status", f.hStatus)
	mux.HandleFunc("POST /v1/phone/cancel", f.hCancel)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakePC) reply(w http.ResponseWriter, code int, v map[string]any) {
	v["serverNowMs"] = time.Now().UnixMilli()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func (f *fakePC) pcPubDER() []byte {
	der, _ := unb64(remote.MarshalPub(&f.key.PublicKey))
	return der
}

func (f *fakePC) hPair(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string       `json:"code"`
		Kind string       `json:"kind"`
		Body remote.Pair1 `json:"body"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	if in.Code != "123456" || in.Kind != remote.KindPair1 {
		f.reply(w, 403, map[string]any{"error": "bad_code"})
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.phonePub = in.Body.PhonePub
	f.phoneDER, _ = unb64(in.Body.PhonePub)
	commit := remote.Commit(f.pcPubDER(), f.phoneDER, f.nPc)
	if f.badCommit {
		commit = remote.Commit(f.pcPubDER(), f.phoneDER, make([]byte, remote.NonceLen))
	}
	body, _ := json.Marshal(remote.Pair1R{PCPub: remote.MarshalPub(&f.key.PublicKey), Commit: b64(commit)})
	f.reply(w, 200, map[string]any{"pcId": "pc1", "phoneId": "ph1", "phoneToken": "tok",
		"reply": remote.Msg{ID: "m1", From: "ph1", Kind: remote.KindPair1R, Body: body}})
}

func (f *fakePC) signed(v any) json.RawMessage {
	raw, _ := json.Marshal(v)
	s, err := remote.Sign(f.key, raw)
	if err != nil {
		f.t.Fatal(err)
	}
	out, _ := json.Marshal(s)
	return out
}

func (f *fakePC) report() remote.Report {
	return remote.Report{V: 1, T: remote.TypeReport, PC: "pc1", Phone: "ph1", TS: time.Now().UnixMilli(),
		Children: []remote.ChildReport{{ID: 3, Name: "Миша", UsedSec: 60, LeftSec: int64(1800 + f.extra*60), ExtraMin: f.extra, Forbid: f.forbid, ForbidUntilMs: f.forbidEnd,
			Rest: f.rest, RestUntilMs: f.restUntil, Today: f.today, BankMin: f.bank, GamesLeftSec: f.gamesLeft, VideoLeftSec: f.videoLeft, Breaks: f.breaks}},
		Notes:   append([]remote.NoteReport(nil), f.notes...),
		Pending: append([]remote.PendingReport{}, f.pending...), PendingCount: len(f.pending), Power: f.power, PowerMs: f.powerMs,
		Held: 1, Acts: append([]remote.ActReport{}, f.acts...)}
}

// hCancel — phone/cancel сервера 1.7 (без подписи, R-2): ответ по cancelTo.
func (f *fakePC) hCancel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		HoldID string `json:"holdId"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	if r.Header.Get("Authorization") != "Bearer tok" || in.HoldID == "" {
		f.reply(w, 400, map[string]any{"error": "bad_request"})
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancels = append(f.cancels, in.HoldID)
	switch f.cancelTo[in.HoldID] {
	case "canceled":
		f.reply(w, 200, map[string]any{"canceled": true})
	case "handed":
		f.reply(w, 200, map[string]any{"canceled": false, "handed": true})
	default:
		f.reply(w, 200, map[string]any{"canceled": false})
	}
}

func (f *fakePC) hSend(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer tok" {
		f.reply(w, 401, map[string]any{"error": "unauthorized"})
		return
	}
	var in struct {
		Kind        string          `json:"kind"`
		Body        json.RawMessage `json:"body"`
		HoldUntilMs *int64          `json:"holdUntilMs"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.holdUntil = in.HoldUntilMs
	if in.Kind == remote.KindCmd {
		var s remote.Signed
		json.Unmarshal(in.Body, &s)
		data, _ := unb64(s.Data)
		f.cmdData = string(data)
		if f.offline && in.HoldUntilMs != nil { // сервер 1.7 держит ждущее действие (holdCmd)
			f.reply(w, 200, map[string]any{"queued": true, "holdId": "h-cmd"})
			return
		}
	}
	if f.offline && in.Kind == remote.KindNote {
		var s remote.Signed
		json.Unmarshal(in.Body, &s)
		data, _ := unb64(s.Data)
		f.noteData = string(data)
		if in.HoldUntilMs != nil {
			f.reply(w, 200, map[string]any{"queued": true})
		} else {
			f.reply(w, 504, map[string]any{"error": "pc_offline"})
		}
		return
	}
	switch in.Kind {
	case remote.KindPair2:
		var p remote.Pair2
		json.Unmarshal(in.Body, &p)
		nPhone, _ := unb64(p.NPhone)
		f.sas = remote.SAS(f.pcPubDER(), f.phoneDER, f.nPc, nPhone)
		body, _ := json.Marshal(remote.Pair2R{NPc: b64(f.nPc)})
		f.reply(w, 200, map[string]any{"reply": remote.Msg{ID: "m2", From: "ph1", Kind: remote.KindPair2R, Body: body}})
	case remote.KindCmd:
		var s remote.Signed
		json.Unmarshal(in.Body, &s)
		st := remote.State{PCID: "pc1", Phone: &remote.Phone{ID: "ph1", Pub: f.phonePub}, LastSeq: f.lastSeq}
		c, _, code := remote.CheckCommand(st, s, "ph1", time.Now())
		data, _ := unb64(s.Data) // как служба: хэш присланных байтов, даже при неверной подписи
		res := remote.CmdResult{V: 1, T: remote.TypeCmdR, PC: "pc1", Phone: "ph1", Seq: c.Seq, Cmd: remote.HashData(data), TS: time.Now().UnixMilli()}
		if f.wrongHash {
			res.Cmd = remote.HashData([]byte("другая"))
		}
		if code == "" {
			if c.ExpRaw == nil { // ждущее действие номер не трогает (5ж)
				f.lastSeq = c.Seq
			}
			f.cmdApplied++
			msg := "Добавлено"
			switch c.Op {
			case "", remote.OpExtra:
				f.extra += c.Delta
			case remote.OpNoForbidden:
				f.forbid, f.forbidEnd, msg = remote.ForbidCleared, 0, "Запрет на сегодня снят"
			case remote.OpEndBreak:
				msg = "Перерыва сейчас нет"
				if f.rest == remote.RestActive {
					f.rest, f.restUntil, msg = remote.RestNone, 0, "Перерыв закончен"
				}
			case remote.OpBreakSet:
				f.breaks, msg = remote.BreaksOff, "Перерывы на отдых выключены"
				if c.On {
					f.breaks, msg = remote.BreaksOn, "Перерывы на отдых включены"
				}
			case remote.OpRulesGet, remote.OpRulesSet:
				msg = f.applyRules(c, &res)
			default:
				msg = f.applyOp(c, &res)
			}
			if res.Error == "" && res.Promos == nil && c.Op != remote.OpRulesGet {
				rep := f.report()
				res.Report = &rep
			}
			res.OK, res.Message = res.Error == "", msg
		} else {
			last := f.lastSeq
			res.Error, res.LastSeq = code, &last
		}
		out := map[string]any{"reply": remote.Msg{ID: "m3", From: "ph1", Kind: remote.KindCmdR, Body: f.signed(res)}}
		if in.HoldUntilMs != nil {
			out["holdId"] = "h-cmd"
		}
		f.reply(w, 200, out)
	case remote.KindNote:
		var s remote.Signed
		json.Unmarshal(in.Body, &s)
		st := remote.State{PCID: "pc1", Phone: &remote.Phone{ID: "ph1", Pub: f.phonePub}, LastSeq: f.lastSeq}
		n, _, code := remote.CheckNote(st, s, "ph1", time.Now())
		data, _ := unb64(s.Data)
		f.noteData = string(data)
		res := remote.CmdResult{V: 1, T: remote.TypeNoteR, PC: "pc1", Phone: "ph1", Seq: n.Seq, Cmd: remote.HashData(data), TS: time.Now().UnixMilli()}
		if code == "" {
			if n.Exp == 0 { // сообщение 1.6 номер команд не трогает (R-2)
				f.lastSeq = n.Seq
			}
			f.note = n
			f.notes = append(f.notes, remote.NoteReport{ID: n.ID, Child: n.Child, State: remote.NoteQueued, AtMs: 1})
			rep := f.report()
			res.OK, res.Report = true, &rep
		} else {
			last := f.lastSeq
			res.Error, res.LastSeq = code, &last
		}
		f.reply(w, 200, map[string]any{"reply": remote.Msg{ID: "m4", From: "ph1", Kind: remote.KindNoteR, Body: f.signed(res)}})
	default:
		f.reply(w, 400, map[string]any{"error": "bad_request"})
	}
}

// applyRules — rulesGet/rulesSet фейка компьютера (под f.mu): как служба — invalid с полем окна,
// changed при чужой версии, иначе запись и новые версии.
func (f *fakePC) applyRules(c remote.Command, res *remote.CmdResult) string {
	if c.Op == remote.OpRulesGet {
		r := f.rules
		res.Rules = &r
		return ""
	}
	f.rulesCmds = append(f.rulesCmds, c)
	for i, l := range c.Limits {
		if l.TotalMin > 1440 {
			res.Error, res.Field = remote.ErrCodeInvalid, fmt.Sprintf("limits.%d", i)
			return "Не больше 24 ч"
		}
	}
	for i, iv := range c.Forbid {
		if iv.StartMin == iv.EndMin {
			idx := i
			res.Error, res.Field, res.ForbidIdx = remote.ErrCodeInvalid, "end", &idx
			return "Начало и конец совпадают"
		}
	}
	if c.HasLimits && c.LimitsVer != f.rules.LimitsVer || c.HasForbid && c.ForbidVer != f.rules.ForbidVer {
		r := f.rules
		res.Error, res.Rules = remote.ErrCodeChanged, &r
		return ""
	}
	if c.HasLimits {
		f.rules.Limits, f.rules.LimitsVer = c.Limits, f.rules.LimitsVer+"+"
	}
	if c.HasForbid {
		f.rules.Forbid, f.rules.ForbidVer = c.Forbid, f.rules.ForbidVer+"+"
	}
	r := f.rules
	res.Rules = &r
	return "Сохранено. Новые правила уже действуют"
}

// applyOp — команды 1.5 фейка компьютера (под f.mu): копилка, промокоды (ответ со списком), решение.
func (f *fakePC) applyOp(c remote.Command, res *remote.CmdResult) string {
	f.ops = append(f.ops, fmt.Sprintf("%s:%d:%s:%d:%d:%d:%s:%s:%s", c.Op, c.Delta, c.Code, c.Min, c.Count, c.Len, c.Charset, c.Key, c.Cat))
	list := func() *remote.PromoList {
		return &remote.PromoList{Active: append([]remote.PromoActive{}, f.promos...), Used: []remote.PromoUsed{}}
	}
	switch c.Op {
	case remote.OpBankAdd:
		f.bank += c.Delta
		return fmt.Sprintf("Положено %d минут. В копилке %d мин", c.Delta, f.bank)
	case remote.OpBankClear:
		f.bank = 0
		return "Копилка обнулена"
	case remote.OpPromoList:
		res.Promos = list()
		return ""
	case remote.OpPromoCreate:
		f.promos = append(f.promos, remote.PromoActive{Code: c.Code, Min: c.Min, CreatedMs: 1})
		res.Promos = list()
		return "Промокод " + c.Code + " готов"
	case remote.OpPromoGen:
		res.Codes = []string{"K7PX", "M3QA"}
		res.Promos = list()
		return "Готово"
	case remote.OpPromoDelete:
		res.Promos = list()
		res.Error = remote.ErrCodeNotFound
		return ""
	case remote.OpDecide:
		for i, p := range f.pending {
			if p.ID == c.Key {
				f.pending = append(f.pending[:i], f.pending[i+1:]...)
				return p.Name + ": игра"
			}
		}
		res.Error = remote.ErrCodeNotFound
	}
	return ""
}

func (f *fakePC) hStatus(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reply(w, 200, map[string]any{"pcLastSeenMs": time.Now().UnixMilli() - 1000, "report": f.signed(f.report())})
}

// runJSON — запуск подкоманды: код выхода и разобранная строка вывода.
func runJSON(t *testing.T, args ...string) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	a := &app{out: &buf, http: &http.Client{Timeout: 10 * time.Second}, now: time.Now}
	code := a.run(args)
	var out map[string]any
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatalf("%v: вывод не JSON: %q", args, buf.String())
	}
	return code, out
}

// Ловит: тестовый телефон неверно ведёт привязку, принимает чужие ответы или не умеет
// подделку и повтор, на которых S55 проверяет отказ службы.
func TestPhoneFlow(t *testing.T) {
	f := newFakePC(t)
	state := filepath.Join(t.TempDir(), "phone.json")

	if code, out := runJSON(t, "pair", "-state", state, "-url", f.srv.URL, "-code", "000000"); code == 0 || out["error"] != "bad_code" {
		t.Fatalf("неверный код: код выхода %d, вывод %v", code, out)
	}
	code, out := runJSON(t, "pair", "-state", state, "-url", f.srv.URL+"/", "-code", "123456", "-name", "Pixel")
	if code != 0 {
		t.Fatalf("pair: %d %v", code, out)
	}
	if out["sas"] != f.sas || len(f.sas) != 6 || out["pcId"] != "pc1" || out["phoneId"] != "ph1" {
		t.Fatalf("pair: вывод %v, у компьютера число %q", out, f.sas)
	}
	if code, out := runJSON(t, "cmd", "-state", state, "-child", "3", "-delta", "15"); code != 1 || out["error"] != errNotConfirmed {
		t.Fatalf("команда до confirm: %d %v", code, out)
	}
	if code, _ := runJSON(t, "confirm", "-state", state); code != 0 {
		t.Fatal("confirm")
	}

	code, out = runJSON(t, "cmd", "-state", state, "-child", "3", "-delta", "15")
	if code != 0 || out["ok"] != true || out["leftSec"] != float64(2700) || out["seq"] != float64(1) {
		t.Fatalf("cmd +15: %d %v", code, out)
	}
	if _, ok := out["ms"].(float64); !ok {
		t.Fatalf("cmd: нет ms: %v", out)
	}
	code, out = runJSON(t, "cmd", "-state", state, "-child", "3", "-delta", "-15")
	if code != 0 || out["ok"] != true || out["leftSec"] != float64(1800) || out["seq"] != float64(2) {
		t.Fatalf("cmd -15: %d %v", code, out)
	}

	code, out = runJSON(t, "forge-cmd", "-state", state, "-child", "3", "-delta", "15")
	if code != 2 || out["ok"] != false || out["error"] != remote.ErrCodeBadSig {
		t.Fatalf("forge-cmd: %d %v", code, out)
	}
	code, out = runJSON(t, "replay", "-state", state)
	if code != 2 || out["error"] != remote.ErrCodeReplay || out["seq"] != float64(2) || out["lastSeq"] != float64(2) {
		t.Fatalf("replay: %d %v", code, out)
	}
	if f.cmdApplied != 2 || f.extra != 0 {
		t.Fatalf("применено %d команд, доп. время %d; ждали 2 и 0", f.cmdApplied, f.extra)
	}
	// forge-cmd не тратит seq: следующая настоящая команда — 3.
	if code, out := runJSON(t, "cmd", "-state", state, "-child", "3", "-delta", "1"); code != 0 || out["seq"] != float64(3) {
		t.Fatalf("cmd после forge: %d %v", code, out)
	}

	code, out = runJSON(t, "status", "-state", state)
	if code != 0 || out["online"] != true || out["report"] != true {
		t.Fatalf("status: %d %v", code, out)
	}
	ch, _ := out["children"].([]any)
	if len(ch) != 1 || ch[0].(map[string]any)["leftSec"] != float64(1860) {
		t.Fatalf("status: дети %v", out["children"])
	}

	f.mu.Lock()
	f.wrongHash = true
	f.mu.Unlock()
	if code, out := runJSON(t, "cmd", "-state", state, "-child", "3", "-delta", "1"); code != 1 || out["error"] != errBadSig {
		t.Fatalf("ответ не на нашу команду принят: %d %v", code, out)
	}
}

// Ловит: телефон принимает обязательство, не совпавшее с раскрытым nPc (сервер подставил ключ).
func TestPhoneBadCommit(t *testing.T) {
	f := newFakePC(t)
	f.badCommit = true
	state := filepath.Join(t.TempDir(), "phone.json")
	code, out := runJSON(t, "pair", "-state", state, "-url", f.srv.URL, "-code", "123456")
	if code != 1 || out["error"] != errCommit {
		t.Fatalf("неверное обязательство: %d %v", code, out)
	}
}

// Ловит: неизвестная подкоманда или нет файла состояния — не JSON или код 0.
func TestPhoneUsage(t *testing.T) {
	if code, out := runJSON(t, "nope"); code != 1 || out["error"] != errUsage {
		t.Fatalf("%d %v", code, out)
	}
	missing := filepath.Join(t.TempDir(), "нет.json")
	if code, out := runJSON(t, "status", "-state", missing); code != 1 || !strings.Contains(out["error"].(string), "no_state") {
		t.Fatalf("%d %v", code, out)
	}
}

// Ловит: тестовый телефон шлёт сообщение не в общей нумерации с командами, тратит номер на подделку,
// не видит состояния сообщений в проверенном отчёте (S57).
func TestPhoneNotes(t *testing.T) {
	f := newFakePC(t)
	state := filepath.Join(t.TempDir(), "phone.json")
	if code, out := runJSON(t, "pair", "-state", state, "-url", f.srv.URL, "-code", "123456"); code != 0 {
		t.Fatalf("pair: %v", out)
	}
	runJSON(t, "confirm", "-state", state)
	runJSON(t, "cmd", "-state", state, "-child", "3", "-delta", "1")
	code, out := runJSON(t, "note", "-state", state, "-child", "3", "-text", "Иди ужинать", "-show", "0")
	id, _ := out["id"].(string)
	if code != 0 || out["ok"] != true || out["seq"] != float64(2) || len(id) != 22 {
		t.Fatalf("note: %d %v", code, out)
	}
	if _, ok := out["ms"].(float64); !ok {
		t.Fatalf("note: нет ms: %v", out)
	}
	if code, out := runJSON(t, "forge-note", "-state", state, "-child", "3", "-text", "Чужое", "-show", "0"); code != 2 || out["error"] != remote.ErrCodeBadSig {
		t.Fatalf("forge-note: %d %v", code, out)
	}
	if code, out := runJSON(t, "note", "-state", state, "-child", "3", "-text", "x", "-show", "15"); code != 2 || out["error"] != remote.ErrCodeRange || out["seq"] != float64(3) {
		t.Fatalf("show 15: %d %v", code, out)
	}
	if code, out := runJSON(t, "cmd", "-state", state, "-child", "3", "-delta", "1"); code != 0 || out["seq"] != float64(4) {
		t.Fatalf("команда после сообщений: %d %v", code, out)
	}
	code, out = runJSON(t, "notes", "-state", state)
	notes, _ := out["notes"].([]any)
	if code != 0 || len(notes) != 1 || notes[0].(map[string]any)["id"] != id || notes[0].(map[string]any)["state"] != remote.NoteQueued {
		t.Fatalf("notes: %d %v", code, out)
	}
	if code, out := runJSON(t, "note", "-state", state, "-child", "3"); code != 1 || out["error"] != errUsage {
		t.Fatalf("без текста: %d %v", code, out)
	}
}

// Ловит (FB-28): без -sticker и -sound поля всё же уходят (телефон 0.8.2 их не шлёт); звук 0
// пропадает (omitempty), стикер или звук уходят не тем JSON-типом; неверный -sound (не целое)
// уходит на компьютер вместо ошибки вызова.
func TestPhoneNoteStickerSound(t *testing.T) {
	f := newFakePC(t)
	state := filepath.Join(t.TempDir(), "phone.json")
	if code, out := runJSON(t, "pair", "-state", state, "-url", f.srv.URL, "-code", "123456"); code != 0 {
		t.Fatalf("pair: %v", out)
	}
	runJSON(t, "confirm", "-state", state)
	last := func() (string, remote.Note) {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.noteData, f.note
	}
	if code, out := runJSON(t, "note", "-state", state, "-child", "3", "-text", "Иди ужинать"); code != 0 {
		t.Fatalf("без стикера: %d %v", code, out)
	}
	if data, n := last(); strings.Contains(data, "sticker") || strings.Contains(data, "sound") || n.Sticker != "" || n.Sound != 1 {
		t.Fatalf("без стикера и звука: %s %+v", data, n)
	}
	if code, out := runJSON(t, "note", "-state", state, "-child", "3", "-text", "Иди", "-sticker", "033", "-sound", "2"); code != 0 {
		t.Fatalf("стикер и звук: %d %v", code, out)
	}
	if data, n := last(); !strings.HasSuffix(data, `"showSec":0,"sticker":"033","sound":2}`) || n.Sticker != "033" || n.Sound != 2 {
		t.Fatalf("стикер и звук: %s %+v", data, n)
	}
	if code, out := runJSON(t, "note", "-state", state, "-child", "3", "-text", "Иди", "-sound", "0"); code != 0 {
		t.Fatalf("звук 0: %d %v", code, out)
	}
	if data, n := last(); !strings.HasSuffix(data, `"showSec":0,"sound":0}`) || n.Sound != 0 {
		t.Fatalf("звук 0: %s %+v", data, n)
	}
	// Неверные значения уходят как есть: компьютер отвечает range.
	for _, bad := range [][]string{{"-sticker", "33"}, {"-sticker", "abc"}, {"-sound", "100"}, {"-sound", "-1"}} {
		args := append([]string{"note", "-state", state, "-child", "3", "-text", "Иди"}, bad...)
		if code, out := runJSON(t, args...); code != 2 || out["error"] != remote.ErrCodeRange {
			t.Fatalf("%v: %d %v", bad, code, out)
		}
		if data, _ := last(); !strings.Contains(data, `"`+strings.TrimPrefix(bad[0], "-")+`":`) {
			t.Fatalf("%v: поле не ушло: %s", bad, data)
		}
	}
	if code, out := runJSON(t, "note", "-state", state, "-child", "3", "-text", "Иди", "-sound", "два"); code != 1 || out["error"] != errUsage {
		t.Fatalf("-sound не число: %d %v", code, out)
	}
}

// Ловит: «снять запрет» (протокол 5б) уходит без op или с delta, не в общей нумерации seq, подделка
// тратит номер; статус запретных часов из отчёта не печатается (S58).
func TestPhoneForbidOff(t *testing.T) {
	f := newFakePC(t)
	f.forbid, f.forbidEnd = remote.ForbidActive, 1763496000000
	state := filepath.Join(t.TempDir(), "phone.json")
	if code, out := runJSON(t, "pair", "-state", state, "-url", f.srv.URL, "-code", "123456"); code != 0 {
		t.Fatalf("pair: %v", out)
	}
	runJSON(t, "confirm", "-state", state)
	code, out := runJSON(t, "status", "-state", state)
	ch, _ := out["children"].([]any)
	if code != 0 || len(ch) != 1 || ch[0].(map[string]any)["forbid"] != remote.ForbidActive || ch[0].(map[string]any)["forbidUntilMs"] != float64(1763496000000) {
		t.Fatalf("status до снятия: %d %v", code, out)
	}
	runJSON(t, "cmd", "-state", state, "-child", "3", "-delta", "30")
	if code, out := runJSON(t, "forge-forbid-off", "-state", state, "-child", "3"); code != 2 || out["error"] != remote.ErrCodeBadSig {
		t.Fatalf("forge-forbid-off: %d %v", code, out)
	}
	if code, out := runJSON(t, "forbid-off", "-state", state); code != 1 || out["error"] != errUsage {
		t.Fatalf("forbid-off без -child: %d %v", code, out)
	}
	code, out = runJSON(t, "forbid-off", "-state", state, "-child", "3")
	if code != 0 || out["ok"] != true || out["seq"] != float64(2) || out["message"] != "Запрет на сегодня снят" || out["forbid"] != remote.ForbidCleared {
		t.Fatalf("forbid-off: %d %v", code, out)
	}
	if _, ok := out["forbidUntilMs"]; ok {
		t.Fatalf("forbid-off: конец интервала у снятого запрета: %v", out)
	}
	if code, out := runJSON(t, "replay", "-state", state); code != 2 || out["error"] != remote.ErrCodeReplay || out["seq"] != float64(2) {
		t.Fatalf("replay «снять запрет»: %d %v", code, out)
	}
	f.mu.Lock()
	applied, extra := f.cmdApplied, f.extra
	f.mu.Unlock()
	if applied != 2 || extra != 30 {
		t.Fatalf("применено %d, доп. время %d; ждали 2 и 30", applied, extra)
	}
	code, out = runJSON(t, "status", "-state", state)
	ch, _ = out["children"].([]any)
	if code != 0 || ch[0].(map[string]any)["forbid"] != remote.ForbidCleared {
		t.Fatalf("status после снятия: %d %v", code, out)
	}
}

// Ловит: тестовый телефон не печатает «Статистику за сегодня» (S59 сверяет её с окном), today
// без -child, неизвестный ребёнок; вывод для человека теряет игры и «за компьютером».
func TestPhoneToday(t *testing.T) {
	f := newFakePC(t)
	f.today = &remote.TodayReport{FirstMs: 1763460000000, NowAt: true, SinceMs: 1763461000000, UsedSec: 3900, LeftSec: 1800,
		GamesSec: 1200, StudySec: 600, Programs: []remote.TimeItem{{Name: "Minecraft", Cat: remote.ItemGame, Sec: 1200}},
		Sites: []remote.TimeItem{}, More: remote.TodayMore{Sites: 2}, Violations: 2, Bypass: 1}
	state := filepath.Join(t.TempDir(), "phone.json")
	if code, out := runJSON(t, "pair", "-state", state, "-url", f.srv.URL, "-code", "123456"); code != 0 {
		t.Fatalf("pair: %v", out)
	}
	runJSON(t, "confirm", "-state", state)
	code, out := runJSON(t, "today", "-state", state, "-child", "3")
	td, _ := out["today"].(map[string]any)
	progs, _ := td["programs"].([]any)
	if code != 0 || out["child"] != float64(3) || td["firstMs"] != float64(1763460000000) || td["gamesSec"] != float64(1200) || len(progs) != 1 ||
		progs[0].(map[string]any)["cat"] != remote.ItemGame || td["nowAt"] != true || out["reportTs"] == nil {
		t.Fatalf("today: %d %v", code, out)
	}
	if code, out := runJSON(t, "status", "-state", state); code != 0 || out["children"].([]any)[0].(map[string]any)["today"] == nil {
		t.Fatalf("status без today: %v", out)
	}
	if code, out := runJSON(t, "today", "-state", state); code != 1 || out["error"] != errUsage {
		t.Fatalf("без -child: %d %v", code, out)
	}
	if code, out := runJSON(t, "today", "-state", state, "-child", "9"); code != 1 || out["error"] != errNoChild {
		t.Fatalf("нет ребёнка: %d %v", code, out)
	}
	var buf bytes.Buffer
	a := &app{out: &buf, http: &http.Client{Timeout: 10 * time.Second}, now: time.Now}
	if a.run([]string{"status", "-state", state, "-human"}) != 0 {
		t.Fatalf("status -human: %s", buf.String())
	}
	text := buf.String()
	for _, want := range []string{"На связи", "Миша (id 3)", "За компьютером с ", "первый вход ", "игры 20 мин", "учёба 10 мин", "Minecraft (game) 20 мин", "сайты: и ещё 2", "из них попыток обхода 1"} {
		if !strings.Contains(text, want) {
			t.Errorf("status -human без %q:\n%s", want, text)
		}
	}
}

// Ловит: тестовый телефон собирает команды 1.5 не теми байтами, что векторы Go↔Kotlin (порядок
// полей, числа строкой, лишние поля), и приёмка проверяет не то, что пошлёт Android.
func TestOpCommandVectors(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "remote", "vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	key, _ := v["pendingKey"].(string)
	cases := []struct {
		sub, vec string
		seq, ts  int64
		op       opArgs
	}{
		{"bank", "cmdBankAddJson", 20, 1763490005000, opArgs{child: 3, min: 30}},
		{"bank-clear", "cmdBankClearJson", 21, 1763490006000, opArgs{child: 3}},
		{"promos", "cmdPromoListJson", 22, 1763490007000, opArgs{}},
		{"promo-create", "cmdPromoCreateJson", 23, 1763490008000, opArgs{code: "SUMMER", min: 30}},
		{"promo-gen", "cmdPromoGenJson", 24, 1763490009000, opArgs{count: 5, length: 6, charset: "mixed", min: 15}},
		{"promo-delete", "cmdPromoDeleteJson", 25, 1763490010000, opArgs{code: "SUMMER"}},
		{"decide", "cmdDecideJson", 26, 1763490011000, opArgs{key: key, cat: "games"}},
		{"forbid-off", "cmdNoForbiddenJson", 19, 1763490004000, opArgs{child: 3}},
		{"cmd", "cmdJson", 17, 1763490000000, opArgs{child: 3, delta: 15}},
		// Протокол 1.6 (5б, 5е): правила вектора — 7 дней (будни 2 ч, игры 1 ч, видео без лимита;
		// выходные без общего, игры 3 ч, видео 1 ч 30 мин) и два промежутка.
		{"rules-get", "cmdRulesGetJson", 28, 1763490014000, opArgs{child: 3}},
		{"rules-set", "cmdRulesSetJson", 29, 1763490015000, vectorRulesSet()},
		{"end-break", "cmdEndBreakJson", 30, 1763490017000, opArgs{child: 3}},
	}
	for _, c := range cases {
		cmd, err := opCommand(c.sub, "pc-vector", "phone-vector", c.seq, c.ts, c.op)
		if err != nil {
			t.Fatalf("%s: %v", c.sub, err)
		}
		got, _ := json.Marshal(cmd)
		if want, _ := v[c.vec].(string); want == "" || string(got) != want {
			t.Errorf("%s:\n got %s\nwant %s", c.sub, got, want)
		}
	}
	// -raw-min уходит как есть; -min 601 у bank — числом (предел не проверяется, S61).
	cmd, _ := opCommand("promo-create", "pc", "ph", 1, 1, opArgs{code: "X1Y", min: 30, rawMin: `"30"`})
	if got, _ := json.Marshal(cmd); !strings.HasSuffix(string(got), `"op":"promoCreate","code":"X1Y","min":"30"}`) {
		t.Fatalf("raw-min: %s", got)
	}
	cmd, _ = opCommand("bank", "pc", "ph", 1, 1, opArgs{child: 3, min: 601})
	if got, _ := json.Marshal(cmd); !strings.HasSuffix(string(got), `"child":3,"delta":601,"op":"bankAdd"}`) {
		t.Fatalf("bank 601: %s", got)
	}
	for _, sub := range []string{"bank", "bank-clear", "forge-bank"} {
		if _, err := opCommand(sub, "pc", "ph", 1, 1, opArgs{min: 5}); err == nil {
			t.Errorf("%s без -child принят", sub)
		}
	}
	if _, err := opCommand("decide", "pc", "ph", 1, 1, opArgs{cat: "games"}); err == nil {
		t.Error("decide без -key принят")
	}
}

// vectorRulesSet — части rulesSet вектора cmdRulesSetJson (testdata/remote/vectors.json).
func vectorRulesSet() opArgs {
	op := opArgs{child: 3, hasLimits: true, hasForbid: true, limitsVer: "Lw8mZK2c0yJ4m1vX9aQd1g", forbidVer: "Fq2Hc7Yb0Rk5Xn3Ws8Ue4A",
		forbid: []remote.RuleInterval{{Weekday: 5, StartMin: 1260, EndMin: 420}, {Weekday: 6, StartMin: 780, EndMin: 900}}}
	for d := 1; d <= 7; d++ {
		l := remote.RuleLimit{Weekday: d, TotalMin: 120, GamesMin: 60, VideoUnlimited: true}
		if d >= 6 {
			l = remote.RuleLimit{Weekday: d, Unlimited: true, GamesMin: 180, VideoMin: 90}
		}
		op.limits = append(op.limits, l)
	}
	return op
}

// Ловит: подкоманды 1.5 не доходят до компьютера, вывод без promos, codes, bankMin и отчёта;
// отказ range тратит номер телефона так, что следующая команда — replay; status без pending.
func TestPhoneBankPromoDecide(t *testing.T) {
	f := newFakePC(t)
	f.bank = 45
	f.pending = []remote.PendingReport{{ID: remote.PendingKey(`C:\g.exe`), Name: "SuperGame", Path: `C:\g.exe`, Kids: []remote.PendingKid{{ID: 3, Tries: 3}}, Tries: 3, LastMs: 5}}
	state := filepath.Join(t.TempDir(), "phone.json")
	if code, out := runJSON(t, "pair", "-state", state, "-url", f.srv.URL, "-code", "123456"); code != 0 {
		t.Fatalf("pair: %v", out)
	}
	runJSON(t, "confirm", "-state", state)

	code, out := runJSON(t, "status", "-state", state)
	pend, _ := out["pending"].([]any)
	ch, _ := out["children"].([]any)
	if code != 0 || len(pend) != 1 || out["pendingCount"] != float64(1) || ch[0].(map[string]any)["bankMin"] != float64(45) {
		t.Fatalf("status: %d %v", code, out)
	}
	key := pend[0].(map[string]any)["id"].(string)

	code, out = runJSON(t, "bank", "-state", state, "-child", "3", "-min", "30")
	if code != 0 || out["message"] != "Положено 30 минут. В копилке 75 мин" || out["bankMin"] != float64(75) || out["report"] == nil {
		t.Fatalf("bank: %d %v", code, out)
	}
	if code, out := runJSON(t, "bank", "-state", state, "-child", "3", "-min", "601"); code != 2 || out["error"] != remote.ErrCodeRange {
		t.Fatalf("bank 601: %d %v", code, out)
	}
	if code, out := runJSON(t, "forge-bank", "-state", state, "-child", "3", "-min", "30"); code != 2 || out["error"] != remote.ErrCodeBadSig {
		t.Fatalf("forge-bank: %d %v", code, out)
	}
	if code, out := runJSON(t, "bank-clear", "-state", state, "-child", "3"); code != 0 || out["message"] != "Копилка обнулена" {
		t.Fatalf("bank-clear: %d %v", code, out)
	}
	if code, out := runJSON(t, "promo-create", "-state", state, "-code", "SUMMER", "-raw-min", `"30"`); code != 2 || out["error"] != remote.ErrCodeRange {
		t.Fatalf("promo-create raw-min: %d %v", code, out)
	}
	code, out = runJSON(t, "promo-create", "-state", state, "-code", " summer ", "-min", "30")
	if p, _ := out["promos"].(map[string]any); code != 0 || p == nil || out["report"] != nil || len(p["active"].([]any)) != 1 {
		t.Fatalf("promo-create: %d %v", code, out)
	}
	code, out = runJSON(t, "promo-gen", "-state", state, "-count", "5", "-len", "6", "-charset", "mixed", "-min", "15")
	if c, _ := out["codes"].([]any); code != 0 || len(c) != 2 {
		t.Fatalf("promo-gen: %d %v", code, out)
	}
	if code, out := runJSON(t, "promos", "-state", state); code != 0 || out["promos"] == nil {
		t.Fatalf("promos: %d %v", code, out)
	}
	if code, out := runJSON(t, "promo-delete", "-state", state, "-code", "NOSUCH"); code != 2 || out["error"] != remote.ErrCodeNotFound || out["promos"] == nil {
		t.Fatalf("promo-delete: %d %v", code, out)
	}
	if code, out := runJSON(t, "decide", "-state", state, "-key", key, "-cat", "games"); code != 0 || out["message"] != "SuperGame: игра" {
		t.Fatalf("decide: %d %v", code, out)
	}
	if code, out := runJSON(t, "decide", "-state", state, "-key", key, "-cat", "games"); code != 2 || out["error"] != remote.ErrCodeNotFound {
		t.Fatalf("decide второй раз: %d %v", code, out)
	}
	f.mu.Lock()
	ops := strings.Join(f.ops, " ")
	f.mu.Unlock()
	want := "bankAdd:30::0:0:0::: bankClear:0::0:0:0::: promoCreate:0:SUMMER:30:0:0::: promoGen:0::15:5:6:mixed:: promoList:0::0:0:0::: " +
		"promoDelete:0:NOSUCH:0:0:0::: decide:0::0:0:0::" + key + ":games decide:0::0:0:0::" + key + ":games"
	if ops != want {
		t.Fatalf("применены:\n%s\nждали\n%s", ops, want)
	}
}

// runLines — запуск подкоманды с выводом в несколько строк: код выхода, строки, последняя — JSON.
func runLines(t *testing.T, args ...string) (int, []string, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	a := &app{out: &buf, http: &http.Client{Timeout: 10 * time.Second}, now: time.Now}
	code := a.run(args)
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	var out map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &out); err != nil {
		t.Fatalf("%v: последняя строка не JSON: %q", args, buf.String())
	}
	return code, lines[:len(lines)-1], out
}

// pairedPhone — тестовый телефон привязан к фейку компьютера.
func pairedPhone(t *testing.T, f *fakePC) string {
	t.Helper()
	state := filepath.Join(t.TempDir(), "phone.json")
	if code, out := runJSON(t, "pair", "-state", state, "-url", f.srv.URL, "-code", "123456"); code != 0 {
		t.Fatalf("pair: %v", out)
	}
	runJSON(t, "confirm", "-state", state)
	return state
}

// Ловит (D-120, П1-3): exp — полночь по UTC или по часам компьютера вместо местной; полночь в
// 00:00 ровно — та же секунда (сообщение истекло бы сразу); holdUntilMs не равен exp; -exp в
// прошлом без -ts даёт ts позже exp (компьютер ответил бы range вместо expired); -no-exp шлёт exp.
func TestNoteTimes(t *testing.T) {
	msk := time.FixedZone("MSK", 3*3600)
	ny := time.FixedZone("EST", -5*3600)
	at := func(loc *time.Location, y int, mo time.Month, d, h, m int) int64 {
		return time.Date(y, mo, d, h, m, 0, 0, loc).UnixMilli()
	}
	now := time.UnixMilli(at(msk, 2026, 11, 28, 18, 0))
	cases := []struct {
		name          string
		f             noteFlags
		loc           *time.Location
		ts, exp, hold int64
	}{
		{"по умолчанию: до местной полуночи", noteFlags{hold: true}, msk, now.UnixMilli(), at(msk, 2026, 11, 29, 0, 0), at(msk, 2026, 11, 29, 0, 0)},
		{"другой пояс — своя полночь", noteFlags{hold: true}, ny, now.UnixMilli(), at(ny, 2026, 11, 28, 0, 0) + 24*3600000, at(ny, 2026, 11, 29, 0, 0)},
		{"ts ровно в полночь — следующая", noteFlags{hold: true, ts: at(msk, 2026, 11, 29, 0, 0)}, msk, at(msk, 2026, 11, 29, 0, 0), at(msk, 2026, 11, 30, 0, 0), at(msk, 2026, 11, 30, 0, 0)},
		{"без -hold", noteFlags{}, msk, now.UnixMilli(), at(msk, 2026, 11, 29, 0, 0), 0},
		{"-exp вчера, -hold-until завтра", noteFlags{hold: true, exp: at(msk, 2026, 11, 28, 0, 0), holdUntil: at(msk, 2026, 11, 29, 12, 0)}, msk,
			at(msk, 2026, 11, 27, 23, 0), at(msk, 2026, 11, 28, 0, 0), at(msk, 2026, 11, 29, 12, 0)},
		{"-exp вчера и свой -ts", noteFlags{hold: true, exp: at(msk, 2026, 11, 28, 0, 0), ts: at(msk, 2026, 11, 27, 10, 0)}, msk,
			at(msk, 2026, 11, 27, 10, 0), at(msk, 2026, 11, 28, 0, 0), at(msk, 2026, 11, 28, 0, 0)},
		{"-exp впереди — ts сейчас", noteFlags{hold: true, exp: at(msk, 2026, 11, 28, 22, 0)}, msk, now.UnixMilli(), at(msk, 2026, 11, 28, 22, 0), at(msk, 2026, 11, 28, 22, 0)},
		{"-no-exp", noteFlags{hold: true, noExp: true}, msk, now.UnixMilli(), 0, 0},
		{"-no-exp и -hold-until", noteFlags{hold: true, noExp: true, holdUntil: 5}, msk, now.UnixMilli(), 0, 5},
	}
	for _, c := range cases {
		ts, exp, hold := noteTimes(c.f, now, c.loc)
		if ts != c.ts || exp != c.exp || hold != c.hold {
			t.Errorf("%s: ts=%d exp=%d hold=%d, нужно %d %d %d", c.name, ts, exp, hold, c.ts, c.exp, c.hold)
		}
	}
}

// Ловит (D-120, R-2, П1-4): сообщение уходит без exp или exp не сразу после ts (байты не как у
// телефона); holdUntilMs не уходит; ответ сервера «ждёт» — ошибка вместо queued с кодом 0; -no-exp
// у старого сервера не даёт pc_offline; -seq меняет счётчик телефона; сообщение 1.6 тратит номер.
func TestPhoneNoteHold(t *testing.T) {
	f := newFakePC(t)
	state := pairedPhone(t, f)
	last := func() (string, *int64) {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.noteData, f.holdUntil
	}
	runJSON(t, "cmd", "-state", state, "-child", "3", "-delta", "1") // seq 1
	code, out := runJSON(t, "note", "-state", state, "-child", "3", "-text", "Иди ужинать")
	exp, _ := out["exp"].(float64)
	ts, _ := out["ts"].(float64)
	if code != 0 || out["ok"] != true || out["seq"] != float64(2) || exp <= ts || exp > ts+26*3600000 {
		t.Fatalf("note: %d %v", code, out)
	}
	data, hold := last()
	if want := fmt.Sprintf(`"ts":%d,"exp":%d,"child":3,`, int64(ts), int64(exp)); !strings.Contains(data, want) || hold == nil || *hold != int64(exp) {
		t.Fatalf("note: %s, holdUntilMs %v, нужно %s", data, hold, want)
	}
	// Компьютер не на связи: сервер держит сообщение.
	f.mu.Lock()
	f.offline = true
	f.mu.Unlock()
	code, out = runJSON(t, "note", "-state", state, "-child", "3", "-text", "Иди ужинать")
	if code != 0 || out["queued"] != true || out["ok"] != false || out["id"] == "" {
		t.Fatalf("note без связи: %d %v", code, out)
	}
	code, out = runJSON(t, "note", "-state", state, "-child", "3", "-text", "Иди", "-no-exp")
	if data, hold := last(); code != 1 || out["error"] != "pc_offline" || strings.Contains(data, `"exp"`) || hold != nil {
		t.Fatalf("note 1.5 без связи: %d %v %s %v", code, out, data, hold)
	}
	f.mu.Lock()
	f.offline = false
	f.mu.Unlock()
	// -seq: свой номер, счётчик телефона не меняется (шаг R-2 приёмки S68).
	code, out = runJSON(t, "note", "-state", state, "-child", "3", "-text", "Иди", "-seq", "1")
	if data, _ := last(); code != 0 || out["ok"] != true || out["seq"] != float64(1) || !strings.Contains(data, `"seq":1,`) {
		t.Fatalf("note -seq 1: %d %v", code, out)
	}
	// Счётчик: 1 cmd + 4 note без -seq (последнее 1.5 не ушло, но номер записан до отправки) = 5.
	if code, out := runJSON(t, "cmd", "-state", state, "-child", "3", "-delta", "1"); code != 0 || out["seq"] != float64(5) {
		t.Fatalf("команда после сообщений: %d %v", code, out)
	}
	// -exp в прошлом без -ts: ts за час до exp, компьютер принимает (истечение решает служба, R-3).
	past := time.Now().Add(-3 * time.Hour).UnixMilli()
	code, out = runJSON(t, "note", "-state", state, "-child", "3", "-text", "Вчера", "-exp", strconv.FormatInt(past, 10), "-hold-until", strconv.FormatInt(time.Now().Add(time.Hour).UnixMilli(), 10))
	if data, _ := last(); code != 0 || out["ts"] != float64(past-3600000) || !strings.Contains(data, fmt.Sprintf(`"exp":%d,`, past)) {
		t.Fatalf("note -exp в прошлом: %d %v %s", code, out, data)
	}
}

// Ловит: правки -limit и промежутков разбираются не в те поля, «unlimited» не ставит флаг, число
// не снимает его, неверный вид уходит на компьютер вместо ошибки вызова.
func TestRulesFlags(t *testing.T) {
	base := func() []remote.RuleLimit {
		return []remote.RuleLimit{{Weekday: 1, TotalMin: 60, GamesUnlimited: true}, {Weekday: 2, TotalMin: 60}}
	}
	ls := base()
	for _, spec := range []string{"1:total=90", "1:games=45,video=unlimited", "2:total=unlimited"} {
		if err := applyLimit(ls, spec); err != nil {
			t.Fatalf("%s: %v", spec, err)
		}
	}
	want := []remote.RuleLimit{{Weekday: 1, TotalMin: 90, GamesMin: 45, VideoUnlimited: true}, {Weekday: 2, TotalMin: 60, Unlimited: true}}
	if fmt.Sprint(ls) != fmt.Sprint(want) {
		t.Fatalf("лимиты %+v, нужно %+v", ls, want)
	}
	for _, bad := range []string{"1", "8:total=1", "1:total", "1:sum=5", "1:total=час", "x:total=1"} {
		if err := applyLimit(base(), bad); err == nil {
			t.Errorf("-limit %q принят", bad)
		}
	}
	ivs := map[string]remote.RuleInterval{
		"5:21:00-07:00": {Weekday: 5, StartMin: 1260, EndMin: 420},
		"1:10:00-10:00": {Weekday: 1, StartMin: 600, EndMin: 600},
		"7:00:00-23:59": {Weekday: 7, StartMin: 0, EndMin: 1439},
	}
	for spec, w := range ivs {
		if iv, err := parseInterval(spec); err != nil || iv != w {
			t.Errorf("%s: %+v %v", spec, iv, err)
		}
	}
	for _, bad := range []string{"5:21:00", "5-21:00-07:00", "5:21:0-07:00", "5:21:60-07:00", "x:21:00-07:00"} {
		if _, err := parseInterval(bad); err == nil {
			t.Errorf("промежуток %q принят", bad)
		}
	}
	if got := rulesText(remote.Rules{LimitsVer: "L", ForbidVer: "F",
		Limits: []remote.RuleLimit{{Weekday: 1, TotalMin: 90, GamesUnlimited: true, VideoMin: 30}},
		Forbid: []remote.RuleInterval{{Weekday: 5, StartMin: 1260, EndMin: 420}}}); strings.Join(got, "|") != "limitsVer=L forbidVer=F|пн общее=1:30 игры=без лимита видео=0:30|пт 21:00-07:00" {
		t.Fatalf("правила для человека: %q", got)
	}
}

// Ловит (FR-48, 5е): rules-set шлёт не изменённую часть или без версии, теряет правки при чтении
// сохранённых правил, rules-get не сохраняет ответ; invalid печатается без поля и номера; отказ
// компьютера даёт код выхода 2 (план: 0 при любом ответе); rules-set без rules-get уходит на компьютер.
func TestPhoneRules(t *testing.T) {
	f := newFakePC(t)
	f.rules = remote.Rules{Child: 3, LimitsVer: "L1", ForbidVer: "F1", Forbid: []remote.RuleInterval{{Weekday: 5, StartMin: 1260, EndMin: 420}}}
	for d := 1; d <= 7; d++ {
		f.rules.Limits = append(f.rules.Limits, remote.RuleLimit{Weekday: d, TotalMin: 120, GamesUnlimited: true, VideoMin: 30})
	}
	state := pairedPhone(t, f)
	if code, _, out := runLines(t, "rules-set", "-state", state, "-child", "3", "-limit", "1:total=90"); code != 1 || out["error"] != errNoState {
		t.Fatalf("rules-set до rules-get: %d %v", code, out)
	}
	code, lines, out := runLines(t, "rules-get", "-state", state, "-child", "3")
	text := strings.Join(lines, "\n")
	if code != 0 || out["ok"] != true || !strings.Contains(text, "limitsVer=L1 forbidVer=F1") || !strings.Contains(text, "пн общее=2:00 игры=без лимита видео=0:30") ||
		!strings.Contains(text, "пт 21:00-07:00") || out["report"] != nil {
		t.Fatalf("rules-get: %d\n%s\n%v", code, text, out)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(state), "rules.3.json")); err != nil {
		t.Fatalf("ответ rules-get не сохранён: %v", err)
	}
	sets := func() []remote.Command {
		f.mu.Lock()
		defer f.mu.Unlock()
		return append([]remote.Command(nil), f.rulesCmds...)
	}
	code, lines, out = runLines(t, "rules-set", "-state", state, "-child", "3", "-limit", "1:total=90")
	if c := sets(); code != 0 || out["ok"] != true || lines[0] != "ok: Сохранено. Новые правила уже действуют" || out["report"] == nil ||
		len(c) != 1 || !c[0].HasLimits || c[0].HasForbid || c[0].LimitsVer != "L1" || c[0].Limits[0].TotalMin != 90 || c[0].Limits[1].TotalMin != 120 {
		t.Fatalf("rules-set лимиты: %d %q %v", code, lines, out)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "пн общее=1:30") {
		t.Fatalf("новые правила не напечатаны: %q", lines)
	}
	// Ответ ok сохранён: следующая правка — с новой версией и с прежней правкой пн.
	code, lines, _ = runLines(t, "rules-set", "-state", state, "-child", "3", "-forbid-add", "6:22:00-08:00", "-forbid-del", "5:21:00-07:00")
	if c := sets(); code != 0 || lines[0] != "ok: Сохранено. Новые правила уже действуют" || len(c) != 2 || c[1].HasLimits || !c[1].HasForbid || c[1].ForbidVer != "F1" ||
		len(c[1].Forbid) != 1 || c[1].Forbid[0] != (remote.RuleInterval{Weekday: 6, StartMin: 1320, EndMin: 480}) {
		t.Fatalf("rules-set промежутки: %d %q %+v", code, lines, c)
	}
	code, lines, out = runLines(t, "rules-set", "-state", state, "-child", "3", "-limit", "2:total=1500")
	if code != 0 || out["ok"] != false || lines[0] != "error: invalid limits.1 Не больше 24 ч" {
		t.Fatalf("rules-set 25 ч: %d %q %v", code, lines, out)
	}
	code, lines, _ = runLines(t, "rules-set", "-state", state, "-child", "3", "-forbid-add", "1:10:00-10:00")
	if code != 0 || lines[0] != "error: invalid end forbidIdx=1 Начало и конец совпадают" {
		t.Fatalf("rules-set 10:00-10:00: %d %q", code, lines)
	}
	// Правила поменяли на компьютере: changed со свежими правилами.
	f.mu.Lock()
	f.rules.LimitsVer = "L9"
	f.mu.Unlock()
	code, lines, out = runLines(t, "rules-set", "-state", state, "-child", "3", "-only", "limits")
	if c := sets(); code != 0 || lines[0] != "error: changed" || out["rules"] == nil || !c[len(c)-1].HasLimits || c[len(c)-1].HasForbid {
		t.Fatalf("rules-set changed: %d %q %v", code, lines, out)
	}
	if code, _, out := runLines(t, "rules-set", "-state", state, "-child", "3", "-only", "limits"); code != 0 || out["ok"] != true {
		t.Fatalf("после changed свежие правила не сохранены: %v", out)
	}
	// Без правок и без -only — обе части.
	if code, _, _ := runLines(t, "rules-set", "-state", state, "-child", "3"); code != 0 {
		t.Fatal("rules-set без правок")
	}
	if c := sets(); !c[len(c)-1].HasLimits || !c[len(c)-1].HasForbid {
		t.Fatalf("rules-set без правок: %+v", c[len(c)-1])
	}
	for _, bad := range [][]string{{"-limit", "9:total=1"}, {"-forbid-del", "1:01:00-02:00"}, {"-only", "all"}} {
		args := append([]string{"rules-set", "-state", state, "-child", "3"}, bad...)
		if code, out := runJSON(t, args...); code != 1 || out["error"] != errUsage {
			t.Errorf("%v: %d %v", bad, code, out)
		}
	}
}

// Ловит (D-119, D-121, D-123): status теряет power и время по местным часам, не показывает остаток
// игр и видео и перерыв; end-break уходит без op или не печатает ответ; подделка тратит номер.
func TestPhoneStatusPowerAndEndBreak(t *testing.T) {
	f := newFakePC(t)
	restEnd := time.Date(2026, 11, 28, 16, 20, 0, 0, time.Local).UnixMilli()
	pwr := time.Date(2026, 11, 28, 21, 5, 0, 0, time.Local).UnixMilli()
	f.power, f.powerMs, f.rest, f.restUntil, f.gamesLeft, f.videoLeft = remote.PowerOff, pwr, remote.RestActive, restEnd, 1200, -1
	state := pairedPhone(t, f)
	code, out := runJSON(t, "status", "-state", state)
	ch, _ := out["children"].([]any)
	if code != 0 || out["power"] != "off" || out["powerAt"] != "21:05" || len(ch) != 1 || ch[0].(map[string]any)["gamesLeftSec"] != float64(1200) ||
		ch[0].(map[string]any)["rest"] != "active" {
		t.Fatalf("status: %d %v", code, out)
	}
	var buf bytes.Buffer
	a := &app{out: &buf, http: &http.Client{Timeout: 10 * time.Second}, now: time.Now}
	if a.run([]string{"status", "-state", state, "-human"}) != 0 {
		t.Fatalf("status -human: %s", buf.String())
	}
	for _, want := range []string{"power: off 21:05", "games-left=1200 video-left=-1 rest=active rest-until=16:20"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("status -human без %q:\n%s", want, buf.String())
		}
	}
	f.mu.Lock()
	f.power, f.powerMs = "", 0
	f.mu.Unlock()
	if _, out := runJSON(t, "status", "-state", state); out["power"] != nil || out["powerAt"] != nil {
		t.Fatalf("обычный отчёт с power: %v", out)
	}

	code, lines, out := runLines(t, "forge-end-break", "-state", state, "-child", "3")
	if code != 2 || len(lines) != 1 || lines[0] != "error: bad_sig" {
		t.Fatalf("forge-end-break: %d %q %v", code, lines, out)
	}
	code, lines, out = runLines(t, "end-break", "-state", state, "-child", "3")
	if code != 0 || lines[0] != "ok: Перерыв закончен" || out["rest"] != remote.RestNone || out["seq"] != float64(1) {
		t.Fatalf("end-break: %d %q %v", code, lines, out)
	}
	if code, lines, _ := runLines(t, "end-break", "-state", state, "-child", "3"); code != 0 || lines[0] != "ok: Перерыва сейчас нет" {
		t.Fatalf("end-break второй раз: %d %q", code, lines)
	}
	if code, out := runJSON(t, "end-break", "-state", state); code != 1 || out["error"] != errUsage {
		t.Fatalf("end-break без -child: %d %v", code, out)
	}
}

// Ловит (FB-55, протокол 1.8): break-set уходит без op или с on строкой, не печатает ответ; без -on уходит
// команда; неверное on телефон не посылает как есть (приёмка проверяет range).
func TestPhoneBreakSet(t *testing.T) {
	f := newFakePC(t)
	state := pairedPhone(t, f)
	for on, want := range map[string]string{"false": "ok: Перерывы на отдых выключены", "true": "ok: Перерывы на отдых включены"} {
		if code, lines, out := runLines(t, "break-set", "-state", state, "-child", "3", "-on", on); code != 0 || lines[0] != want {
			t.Fatalf("break-set %s: %d %q %v", on, code, lines, out)
		}
		_, out := runJSON(t, "status", "-state", state)
		got := out["children"].([]any)[0].(map[string]any)["breaks"]
		if w := map[string]string{"false": "off", "true": "on"}[on]; got != w {
			t.Fatalf("отчёт breaks=%v, want %s", got, w)
		}
	}
	if code, out := runJSON(t, "break-set", "-state", state, "-child", "3"); code != 1 || out["error"] != errUsage {
		t.Fatalf("break-set без -on: %d %v", code, out)
	}
	if code, lines, _ := runLines(t, "break-set", "-state", state, "-child", "3", "-on", `"да"`); code != 2 || lines[0] != "error: range" {
		t.Fatalf("on строкой: %d %q", code, lines)
	}
}

// Ловит (протокол 1.7, раздел 5ж): -hold не шлёт exp и id сразу после ts (байты не как у телефона)
// или holdUntilMs не равен exp; exp — не местная полночь; без -hold действие уходит ждущим (старые
// сценарии сломались бы); ответ сервера «ждёт» — ошибка вместо queued с кодом 0; holdId теряется;
// -id и -exp-raw не уходят как есть (повтор и отказ range не проверить); replay шлёт ждущее без
// holdUntilMs; status не показывает held и acts.
func TestPhoneCmdHold(t *testing.T) {
	f := newFakePC(t)
	state := pairedPhone(t, f)
	last := func() (string, *int64) {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.cmdData, f.holdUntil
	}
	// Без -hold — как раньше.
	if code, out := runJSON(t, "cmd", "-state", state, "-child", "3", "-delta", "15"); code != 0 || out["ok"] != true || out["holdId"] != nil {
		t.Fatalf("cmd: %d %v", code, out)
	}
	if data, hold := last(); strings.Contains(data, `"exp"`) || strings.Contains(data, `"id"`) || hold != nil {
		t.Fatalf("cmd без -hold: %s %v", data, hold)
	}
	// -hold на связи: ответ компьютера и holdId; exp — местная полночь после ts.
	code, out := runJSON(t, "cmd", "-state", state, "-child", "3", "-delta", "15", "-hold")
	exp, _ := out["exp"].(float64)
	id, _ := out["id"].(string)
	if code != 0 || out["ok"] != true || out["holdId"] != "h-cmd" || out["seq"] != float64(2) || len(id) != 22 {
		t.Fatalf("cmd -hold: %d %v", code, out)
	}
	data, hold := last()
	var sent struct {
		TS int64 `json:"ts"`
	}
	json.Unmarshal([]byte(data), &sent)
	if want := fmt.Sprintf(`"ts":%d,"exp":%d,"id":"%s","child":3,"delta":15}`, sent.TS, int64(exp), id); !strings.HasSuffix(data, want) ||
		hold == nil || *hold != int64(exp) || int64(exp) != nextMidnight(sent.TS, time.Local) {
		t.Fatalf("cmd -hold: %s holdUntilMs %v, нужно …%s", data, hold, want)
	}
	// Компьютер не на связи: сервер держит действие — queued, код 0.
	f.mu.Lock()
	f.offline = true
	f.mu.Unlock()
	code, out = runJSON(t, "bank", "-state", state, "-child", "3", "-min", "30", "-hold", "-id", "AAECAwQFBgcICQoLDA0ODw")
	if code != 0 || out["queued"] != true || out["ok"] != false || out["holdId"] != "h-cmd" || out["id"] != "AAECAwQFBgcICQoLDA0ODw" {
		t.Fatalf("bank -hold без связи: %d %v", code, out)
	}
	if data, _ := last(); !strings.Contains(data, `"id":"AAECAwQFBgcICQoLDA0ODw","child":3,"delta":30,"op":"bankAdd"}`) {
		t.Fatalf("bank -hold -id: %s", data)
	}
	// replay ждущего — те же байты и тот же holdUntilMs.
	before, holdBefore := last()
	if code, out := runJSON(t, "replay", "-state", state); code != 0 || out["queued"] != true {
		t.Fatalf("replay ждущего: %d %v", code, out)
	}
	if data, hold := last(); data != before || hold == nil || *hold != *holdBefore {
		t.Fatalf("replay: %s %v", data, hold)
	}
	f.mu.Lock()
	f.offline = false
	f.mu.Unlock()
	// -exp-raw уходит как есть (строкой) — компьютер отвечает range; -hold-until отдельно от exp.
	code, out = runJSON(t, "forbid-off", "-state", state, "-child", "3", "-exp-raw", `"5"`, "-hold-until", "1763500000000")
	if data, hold := last(); code != 2 || out["error"] != remote.ErrCodeRange || !strings.Contains(data, `,"exp":"5","id":"`) || hold == nil || *hold != 1763500000000 {
		t.Fatalf("forbid-off -exp-raw: %d %v %s %v", code, out, data, hold)
	}
	// -hold=false — не ждущее, даже вместе с -id.
	if code, _ := runJSON(t, "cmd", "-state", state, "-child", "3", "-delta", "5", "-hold=false"); code != 0 {
		t.Fatal("cmd -hold=false")
	}
	if data, hold := last(); strings.Contains(data, `"exp"`) || hold != nil {
		t.Fatalf("cmd -hold=false: %s", data)
	}
	// status: held и acts.
	f.mu.Lock()
	f.acts = []remote.ActReport{{ID: id, Child: 3, Op: remote.OpExtra, State: remote.ActDone, Message: "Добавлено 15 минут", AtMs: 5}}
	f.mu.Unlock()
	code, out = runJSON(t, "status", "-state", state)
	acts, _ := out["acts"].([]any)
	if code != 0 || out["held"] != float64(1) || len(acts) != 1 || acts[0].(map[string]any)["id"] != id {
		t.Fatalf("status: %d %v", code, out)
	}
	f.mu.Lock()
	f.acts = nil
	f.mu.Unlock()
	if _, out := runJSON(t, "status", "-state", state); out["acts"] == nil {
		t.Fatalf("status без итогов: acts null (%v)", out)
	}
}

// Ловит (протокол 1.7, раздел 3): cancel шлёт не тот holdId или без токена; ответы canceled и
// handed теряются; отмена без -hold-id уходит на сервер.
func TestPhoneCancel(t *testing.T) {
	f := newFakePC(t)
	state := pairedPhone(t, f)
	f.mu.Lock()
	f.cancelTo = map[string]string{"h1": "canceled", "h2": "handed"}
	f.mu.Unlock()
	cases := []struct {
		id               string
		canceled, handed any
	}{
		{"h1", true, nil},
		{"h2", false, true},
		{"h3", false, nil},
	}
	for _, c := range cases {
		code, out := runJSON(t, "cancel", "-state", state, "-hold-id", c.id)
		if code != 0 || out["canceled"] != c.canceled || out["handed"] != c.handed || out["holdId"] != c.id {
			t.Fatalf("cancel %s: %d %v", c.id, code, out)
		}
	}
	if code, out := runJSON(t, "cancel", "-state", state); code != 1 || out["error"] != errUsage {
		t.Fatalf("cancel без -hold-id: %d %v", code, out)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.Join(f.cancels, " ") != "h1 h2 h3" {
		t.Fatalf("на сервер ушли %v", f.cancels)
	}
}

// Ловит: тестовый телефон собирает ждущее действие не теми байтами, что вектор cmdHeld Go↔Kotlin
// (exp и id не сразу после ts, id не строкой), и приёмка проверяет не то, что пошлёт Android.
func TestHeldCommandVector(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "remote", "vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		CmdHeldJSON string `json:"cmdHeldJson"`
	}
	if err := json.Unmarshal(raw, &v); err != nil || v.CmdHeldJSON == "" {
		t.Fatalf("нет вектора cmdHeld: %v", err)
	}
	a := &app{loc: time.FixedZone("EET", 2*3600)} // пояс примера 5ж: полночь — 22:00 UTC
	c, err := opCommand("cmd", "pc-vector", "phone-vector", 31, 1763490000000, opArgs{child: 3, delta: 15})
	if err != nil {
		t.Fatal(err)
	}
	hold, err := a.holdCommand(&c, heldArgs{on: true, id: "MDEyMzQ1Njc4OTo7PD0-Pw"})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(c)
	if string(got) != v.CmdHeldJSON || hold != 1763503200000 {
		t.Fatalf("ждущее «+15»:\n%s\n%s\nholdUntilMs %d", got, v.CmdHeldJSON, hold)
	}
}
