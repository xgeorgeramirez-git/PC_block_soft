package service

import (
	"strings"
	"testing"

	"pcblock/internal/ipc"
)

// Новая версия файла участника группы входит в группу сама (FR-50, R-6, П4, S78).

const (
	pathMcJavawDelta = `c:\users\миша\appdata\roaming\.minecraft\runtime\java-runtime-delta\bin\javaw.exe`
	adoptium         = "Eclipse Adoptium"
)

// groupWatchHarness — наблюдатель, группа «Минекрафт» (javaw gamma в профиле и лаунчер) с
// категорией cat, скрытая — hidden; у новой версии javaw тот же издатель.
func groupWatchHarness(t *testing.T, cat string, hidden bool) (*harness, *fakeWatcher) {
	t.Helper()
	w, meta := newWatcher(), newMeta()
	meta.set(pathMcJavaw, adoptium, "Java", "1:1")
	meta.set(pathMcJavawDelta, adoptium, "Java", "9:9")
	h := watchHarness(t, w, withMeta(meta))
	h.store.UpsertProgram(Program{Path: pathMcJavaw, Name: "javaw", Publisher: adoptium, Category: cat, Source: "parent", Fingerprint: "1:1", DecidedAt: 1})
	h.store.SetProgramsCategory([]string{pathMinecraft}, cat, 1)
	if _, _, err := h.store.CreateGroup("Minecraft", []string{pathMinecraft, pathMcJavaw}, 2); err != nil {
		t.Fatal(err)
	}
	if hidden {
		h.store.SetProgramsHidden([]string{pathMinecraft}, true)
	}
	h.svc.mu.Lock()
	h.svc.reloadPrograms()
	h.svc.mu.Unlock()
	return h, w
}

func journalOf(h *harness, kind string) []string {
	h.t.Helper()
	tok := h.login(adminPeer())
	var rep ipc.ListEventsReply
	h.ok(adminPeer(), tok, ipc.CmdListEvents, ipc.ListEventsRequest{}, &rep)
	out := []string{}
	for _, e := range rep.Events {
		if e.Kind == kind {
			out = append(out, e.Text)
		}
	}
	return out
}

// Ловит (S78): новая версия javaw ждёт решения или закрыта; в список не вставлена участником
// группы с категорией группы, отпечатком и издателем; журнал не пишется или пишется на каждом
// проходе наблюдателя.
func TestWatchNewVersionJoinsGroup(t *testing.T) {
	h, w := groupWatchHarness(t, "games", false)
	procs := startAll(w, pathMcJavawDelta)
	for i := 0; i < 3; i++ {
		h.watch()
	}
	if !w.alive(procs[pathMcJavawDelta]) {
		t.Fatal("новая версия javaw закрыта")
	}
	p, ok, _ := h.store.GetProgram(pathMcJavawDelta)
	if !ok || p.GroupID != 1 || p.Category != "games" || p.Source != "parent" || p.Fingerprint != "9:9" || p.Publisher != adoptium {
		t.Errorf("новая версия в списке = %+v, %v; want участник группы 1, «Игры», отпечаток и издатель", p, ok)
	}
	if pend, _ := h.store.ListPending(); len(pend) != 0 {
		t.Errorf("ждут решения: %+v", pend)
	}
	h.svc.mu.Lock()
	res := h.svc.classifier.Classify(pathMcJavawDelta, "9:9", adoptium)
	h.svc.mu.Unlock()
	if !res.Known || res.Name != "Minecraft" {
		t.Errorf("после вставки классификатор: %+v, want известна, «Minecraft»", res)
	}
	if got := journalOf(h, evGroupJoined); len(got) != 1 || !strings.Contains(got[0], "«javaw» добавлена в «Minecraft»") {
		t.Errorf("журнал = %v, want одна запись о javaw", got)
	}
}

// Ловит (S78, FR-50): запрещённая группа не закрывает новую версию участника или не вносит её в
// группу; плашка называет не группу.
func TestWatchNewVersionOfForbiddenGroup(t *testing.T) {
	h, w := groupWatchHarness(t, "blocked", false)
	procs := startManual(w, h.manualReady(w), pathMcJavawDelta) // ребёнок запустил сам: плашка и нарушение
	h.watch()
	if w.alive(procs[pathMcJavawDelta]) {
		t.Error("новая версия участника запрещённой группы не закрыта")
	}
	if p, ok, _ := h.store.GetProgram(pathMcJavawDelta); !ok || p.GroupID != 1 || p.Category != "blocked" {
		t.Errorf("новая версия = %+v, %v; want участник группы, «Запрещено»", p, ok)
	}
	if got := journalOf(h, evProgramForbiddenTry); len(got) != 1 || !strings.Contains(got[0], "«Minecraft»") {
		t.Errorf("нарушение = %v, want про «Minecraft»", got)
	}
}

// Ловит (RF9-2, П4): скрытая группа передаёт решение новой версии; группу разъединили между
// проходом наблюдателя и записью — программа вставлена участником несуществующей группы или без
// решения родителя.
func TestWatchNewVersionHiddenOrGoneGroup(t *testing.T) {
	h, w := groupWatchHarness(t, "games", true)
	procs := startAll(w, pathMcJavawDelta)
	h.watch()
	if w.alive(procs[pathMcJavawDelta]) {
		t.Error("скрытая группа передала решение: новая версия не закрыта как незнакомая")
	}
	if _, ok, _ := h.store.GetProgram(pathMcJavawDelta); ok {
		t.Error("новая версия скрытой группы вставлена в список")
	}

	h2, w2 := groupWatchHarness(t, "games", false)
	h2.store.mu.Lock()
	delete(h2.store.groups, 1) // «Разъединить» в окне после чтения классификатора
	h2.store.mu.Unlock()
	startAll(w2, pathMcJavawDelta)
	h2.watch()
	if _, ok, _ := h2.store.GetProgram(pathMcJavawDelta); ok {
		t.Error("вставлена участником разъединённой группы")
	}
	if got := journalOf(h2, evGroupJoined); len(got) != 0 {
		t.Errorf("журнал = %v, want пусто", got)
	}
}
