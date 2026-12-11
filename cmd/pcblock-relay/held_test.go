package main

import (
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
