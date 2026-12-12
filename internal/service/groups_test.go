package service

import (
	"strings"
	"testing"

	"pcblock/internal/ipc"
	"pcblock/internal/programs"
)

// Группы программ (FB-52, D-129, FR-50, 8.3.4 п. 6–9): «Объединить», «Добавить в группу»,
// «Разъединить», решения и название группы, «Отменить».

const (
	pathMcJavaw  = `c:\users\миша\appdata\roaming\.minecraft\runtime\java-runtime-gamma\bin\javaw.exe`
	pathMcHelper = `c:\program files (x86)\minecraft launcher\mc-helper.exe`
)

// newGroupHarness — progHarness с тремя программами S77: лаунчер (каталог, «Игры»), javaw в
// профиле («Игры», своё название «Джава») и помощник («Прочее»).
func newGroupHarness(t *testing.T) *progHarness {
	t.Helper()
	h := newProgHarness(t)
	h.store.UpsertProgram(Program{Path: pathMcJavaw, Name: "javaw", Publisher: "Eclipse Adoptium", Category: "games", Source: "parent",
		Fingerprint: "1:1", CustomName: "Джава", DecidedAt: 1})
	h.store.UpsertProgram(Program{Path: pathMcHelper, Name: "mc-helper", Category: "other", Source: "snapshot"})
	h.svc.mu.Lock()
	h.svc.reloadPrograms()
	h.svc.mu.Unlock()
	return h
}

func (h *progHarness) groupCreate(name string, paths ...string) ipc.DecideProgramReply {
	h.t.Helper()
	var rep ipc.DecideProgramReply
	h.ok(adminPeer(), h.tok, ipc.CmdGroupCreate, ipc.GroupCreateRequest{Name: name, Paths: paths}, &rep)
	return rep
}

// row — строка «Программ» по пути; нет — ok = false.
func row(r ipc.ProgramsReply, path string) (ipc.ProgramDTO, bool) {
	for _, p := range r.Programs {
		if p.Path == path {
			return p, true
		}
	}
	return ipc.ProgramDTO{}, false
}

// Ловит: «Объединить» не делает одну строку группы (название, категория первой отмеченной,
// время за неделю — сумма, участники со своими названиями и путями); участники остаются
// отдельными строками; классификатор не называет участника группой (плашки, журнал); нет
// журнала; «Отменить» не возвращает прежние категории и не убирает группу.
func TestGroupCreateAndUndo(t *testing.T) {
	h := newGroupHarness(t)
	h.store.AddUsage(h.misha, "2026-10-19", "games", "program", pathMinecraft, 600)
	h.store.AddUsage(h.misha, "2026-10-19", "games", "program", pathMcJavaw, 1200)
	rep := h.groupCreate("  Minecraft ", pathMinecraft, pathMcJavaw, pathMcHelper)
	if rep.Message != "Программы объединены в «Minecraft»" || rep.UndoID == "" {
		t.Errorf("ответ = %q, отмена %q", rep.Message, rep.UndoID)
	}
	g, ok := row(rep.Programs, ipc.GroupPath(1))
	if !ok {
		t.Fatalf("нет строки группы: %+v", rep.Programs)
	}
	if g.Name != "Minecraft" || g.Category != "games" || g.WeekS != 1800 || g.GroupID != 1 || len(g.Members) != 3 || g.Hidden {
		t.Errorf("строка группы = %+v", g)
	}
	names := []string{}
	for _, m := range g.Members {
		names = append(names, m.Name)
		if m.GroupID != 1 || m.Category != "games" || len(m.Members) != 0 {
			t.Errorf("участник %+v", m)
		}
	}
	if strings.Join(names, ",") != "mc-helper,Minecraft Launcher,Джава" {
		t.Errorf("участники = %v, want свои названия по алфавиту", names)
	}
	for _, p := range []string{pathMinecraft, pathMcJavaw, pathMcHelper} {
		if _, ok := row(rep.Programs, p); ok {
			t.Errorf("участник %s отдельной строкой", p)
		}
	}
	if res := h.classify(pathMinecraft, ""); res.Name != "Minecraft" || res.GroupID != 1 {
		t.Errorf("классификатор: %+v, want «Minecraft» группы 1", res)
	}
	if got := h.journal(evGroupCreated); len(got) != 1 || !strings.Contains(got[0], "«Minecraft»") {
		t.Errorf("журнал = %v", got)
	}
	var undo ipc.UndoProgramReply
	h.ok(adminPeer(), h.tok, ipc.CmdGroupUndo, ipc.UndoProgramRequest{UndoID: rep.UndoID}, &undo)
	if _, ok := row(undo.Programs, ipc.GroupPath(1)); ok {
		t.Error("после «Отменить» строка группы осталась")
	}
	helper, ok := row(undo.Programs, pathMcHelper)
	if !ok || helper.Category != "other" || helper.GroupID != 0 {
		t.Errorf("помощник после «Отменить» = %+v, want «Прочее» без группы", helper)
	}
	if gs, _ := h.store.ListGroups(); len(gs) != 0 {
		t.Errorf("групп после «Отменить» %d", len(gs))
	}
	if res := h.classify(pathMinecraft, ""); res.Name != "Minecraft Launcher" || res.GroupID != 0 {
		t.Errorf("классификатор после «Отменить»: %+v", res)
	}
}

// Ловит: «Объединить» пропускает пустое или длинное название, одну программу, ждущую решения,
// скрытую, строку группы и участника группы (FR-50) или отвечает непонятным текстом; сбой базы
// уходит не «не удалось сохранить».
func TestGroupCreateRefusals(t *testing.T) {
	h := newGroupHarness(t)
	h.store.UpsertProgram(Program{Path: pathHomework, Name: "Homework", Category: "other", Source: "parent", Hidden: true})
	for _, tc := range []struct {
		name  string
		req   ipc.GroupCreateRequest
		text  string
		field string
	}{
		{"пустое название", ipc.GroupCreateRequest{Name: "  ", Paths: []string{pathMinecraft, pathMcJavaw}}, "Введите название", ipc.FieldName},
		{"длинное название", ipc.GroupCreateRequest{Name: strings.Repeat("я", 61), Paths: []string{pathMinecraft, pathMcJavaw}}, "Не длиннее 60 символов", ipc.FieldName},
		{"одна программа", ipc.GroupCreateRequest{Name: "M", Paths: []string{pathMinecraft, pathMinecraft}}, "Отметьте две программы или больше", ""},
		{"ждёт решения", ipc.GroupCreateRequest{Name: "M", Paths: []string{pathMinecraft, pathSuperGame}}, "Сначала решите, что это за программа", ""},
		{"скрытая", ipc.GroupCreateRequest{Name: "M", Paths: []string{pathMinecraft, pathHomework}}, "Сначала покажите скрытую программу", ""},
		{"нет в списке", ipc.GroupCreateRequest{Name: "M", Paths: []string{pathMinecraft, `c:\nowhere\x.exe`}}, textNoProgram, ""},
	} {
		rep := h.fail(adminPeer(), h.tok, ipc.CmdGroupCreate, tc.req)
		if rep.Error != tc.text || rep.Field != tc.field {
			t.Errorf("%s: %q (поле %q), want %q (%q)", tc.name, rep.Error, rep.Field, tc.text, tc.field)
		}
	}
	h.groupCreate("Minecraft", pathMinecraft, pathMcJavaw)
	for _, paths := range [][]string{{ipc.GroupPath(1), pathMcHelper}, {pathMcJavaw, pathMcHelper}} {
		rep := h.fail(adminPeer(), h.tok, ipc.CmdGroupCreate, ipc.GroupCreateRequest{Name: "X", Paths: paths})
		if rep.Error != "Чтобы добавить программы в «Minecraft», нажмите «Добавить в группу»" {
			t.Errorf("строка группы среди отмеченных %v: %q", paths, rep.Error)
		}
	}
	h.store.failGroups = true
	if rep := h.fail(adminPeer(), h.tok, ipc.CmdGroupCreate, ipc.GroupCreateRequest{Name: "Y", Paths: []string{pathMcHelper, pathGeoGebra}}); rep.Error != textSaveFailed {
		t.Errorf("сбой базы: %q, want %q", rep.Error, textSaveFailed)
	}
	if gs := h.store.groups; len(gs) != 1 {
		t.Errorf("групп %d, want 1", len(gs))
	}
}

// Ловит (R-5): категория, «Скрыть» и «Переименовать» строки группы (путь group:N) не доходят до
// всех участников; переименование меняет своё название участника, а не группы; «Отменить»
// возвращает не всех.
func TestGroupDecisionsByGroupPath(t *testing.T) {
	h := newGroupHarness(t)
	h.groupCreate("Minecraft", pathMinecraft, pathMcJavaw, pathMcHelper)
	gp := ipc.GroupPath(1)
	var rep ipc.DecideProgramReply
	h.ok(adminPeer(), h.tok, ipc.CmdSetProgramsCategory, ipc.SetProgramsCategoryRequest{Paths: []string{gp}, Category: "blocked"}, &rep)
	for _, p := range []string{pathMinecraft, pathMcJavaw, pathMcHelper} {
		if res := h.classify(p, "1:1"); res.Verdict != programs.VerdictForbidden || res.Name != "Minecraft" {
			t.Errorf("%s после «Запретить» группы: %+v", p, res)
		}
	}
	if g, _ := row(rep.Programs, gp); g.Category != "blocked" {
		t.Errorf("строка группы = %+v", g)
	}
	var undo ipc.UndoProgramReply
	h.ok(adminPeer(), h.tok, ipc.CmdUndoProgram, ipc.UndoProgramRequest{UndoID: rep.UndoID}, &undo)
	if g, _ := row(undo.Programs, gp); g.Category != "games" || len(g.Members) != 3 {
		t.Errorf("после «Отменить» строка группы = %+v", g)
	}
	h.ok(adminPeer(), h.tok, ipc.CmdSetProgramsHidden, ipc.SetProgramsHiddenRequest{Paths: []string{gp}, Hidden: true}, &rep)
	if g, _ := row(rep.Programs, gp); !g.Hidden || g.WeekS != 0 {
		t.Errorf("скрытая группа = %+v", g)
	}
	for _, p := range []string{pathMinecraft, pathMcHelper} {
		if res := h.classify(p, ""); res.Verdict != programs.VerdictHidden {
			t.Errorf("%s в скрытой группе: %+v", p, res)
		}
	}
	h.ok(adminPeer(), h.tok, ipc.CmdSetProgramsHidden, ipc.SetProgramsHiddenRequest{Paths: []string{gp}, Hidden: false}, &rep)
	h.ok(adminPeer(), h.tok, ipc.CmdRenameProgram, ipc.RenameProgramRequest{Path: gp, Name: "Майнкрафт"}, &rep)
	if g, _ := row(rep.Programs, gp); g.Name != "Майнкрафт" {
		t.Errorf("после переименования строка группы = %+v", g)
	}
	if p, _, _ := h.store.GetProgram(pathMcJavaw); p.CustomName != "Джава" {
		t.Errorf("своё название участника = %q, want «Джава»", p.CustomName)
	}
	if got := h.journal(evProgramRenamed); len(got) != 1 || !strings.Contains(got[0], "«Minecraft» в «Майнкрафт»") {
		t.Errorf("журнал переименования = %v", got)
	}
	// Путь участника тоже переименовывает группу: в строке видно только название группы.
	h.ok(adminPeer(), h.tok, ipc.CmdRenameProgram, ipc.RenameProgramRequest{Path: pathMcHelper, Name: "Minecraft"}, &rep)
	if g, _ := row(rep.Programs, gp); g.Name != "Minecraft" {
		t.Errorf("переименование по пути участника: %+v", g)
	}
	if rep := h.fail(adminPeer(), h.tok, ipc.CmdRenameProgram, ipc.RenameProgramRequest{Path: gp, Name: " "}); rep.Error != "Введите название" || rep.Field != ipc.FieldName {
		t.Errorf("пустое название группы: %q (%q)", rep.Error, rep.Field)
	}
	h.ok(adminPeer(), h.tok, ipc.CmdUndoProgram, ipc.UndoProgramRequest{UndoID: rep.UndoID}, &undo)
	if g, _ := row(undo.Programs, gp); g.Name != "Майнкрафт" {
		t.Errorf("«Отменить» переименования: %+v", g)
	}
}

// Ловит: «Разъединить» оставляет строку группы, меняет категорию участников (D-129: категория
// группы остаётся), не возвращает своё название; отмена не возвращает группу; разъединённая
// группа отвечает непонятно.
func TestGroupUngroupAndUndo(t *testing.T) {
	h := newGroupHarness(t)
	h.groupCreate("Minecraft", pathMinecraft, pathMcJavaw, pathMcHelper)
	var rep ipc.DecideProgramReply
	h.ok(adminPeer(), h.tok, ipc.CmdGroupUngroup, ipc.GroupUngroupRequest{GroupID: 1}, &rep)
	if rep.Message != "Группа «Minecraft» разъединена" || rep.UndoID == "" {
		t.Errorf("ответ = %+v", rep)
	}
	if _, ok := row(rep.Programs, ipc.GroupPath(1)); ok {
		t.Error("строка группы осталась")
	}
	for path, name := range map[string]string{pathMinecraft: "Minecraft Launcher", pathMcJavaw: "Джава", pathMcHelper: "mc-helper"} {
		p, ok := row(rep.Programs, path)
		if !ok || p.Name != name || p.Category != "games" || p.GroupID != 0 {
			t.Errorf("%s после «Разъединить» = %+v, want %q, «Игры»", path, p, name)
		}
	}
	if got := h.journal(evGroupUngrouped); len(got) != 1 || !strings.Contains(got[0], "«Minecraft» разъединена") {
		t.Errorf("журнал = %v", got)
	}
	var undo ipc.UndoProgramReply
	h.ok(adminPeer(), h.tok, ipc.CmdGroupUndo, ipc.UndoProgramRequest{UndoID: rep.UndoID}, &undo)
	if g, ok := row(undo.Programs, ipc.GroupPath(1)); !ok || len(g.Members) != 3 || g.Name != "Minecraft" {
		t.Errorf("после «Отменить» группа = %+v, %v", g, ok)
	}
	if rep := h.fail(adminPeer(), h.tok, ipc.CmdGroupUngroup, ipc.GroupUngroupRequest{GroupID: 7}); rep.Error != textGroupGone {
		t.Errorf("нет группы: %q", rep.Error)
	}
}

// Ловит: «Добавить в группу» не даёт решение группы, отвечает не тем текстом; несуществующая
// группа и ждущая программа без понятного отказа.
func TestGroupAdd(t *testing.T) {
	h := newGroupHarness(t)
	h.groupCreate("Minecraft", pathMinecraft, pathMcJavaw)
	var rep ipc.DecideProgramReply
	h.ok(adminPeer(), h.tok, ipc.CmdGroupAdd, ipc.GroupAddRequest{GroupID: 1, Paths: []string{pathMcHelper}}, &rep)
	if rep.Message != "Программа добавлена в «Minecraft»" || rep.UndoID == "" {
		t.Errorf("ответ = %+v", rep)
	}
	if g, _ := row(rep.Programs, ipc.GroupPath(1)); len(g.Members) != 3 {
		t.Errorf("участников %d, want 3", len(g.Members))
	}
	if res := h.classify(pathMcHelper, ""); res.Category != "games" || res.Name != "Minecraft" {
		t.Errorf("помощник = %+v, want «Игры» «Minecraft»", res)
	}
	h.ok(adminPeer(), h.tok, ipc.CmdGroupAdd, ipc.GroupAddRequest{GroupID: 1, Paths: []string{pathBrave, pathGeoGebra}}, &rep)
	if rep.Message != "Программы добавлены в «Minecraft»" {
		t.Errorf("две программы: %q", rep.Message)
	}
	if r := h.fail(adminPeer(), h.tok, ipc.CmdGroupAdd, ipc.GroupAddRequest{GroupID: 9, Paths: []string{pathChrome}}); r.Error != textGroupGone {
		t.Errorf("нет группы: %q", r.Error)
	}
	if r := h.fail(adminPeer(), h.tok, ipc.CmdGroupAdd, ipc.GroupAddRequest{GroupID: 1, Paths: []string{pathSuperGame}}); r.Error != "Сначала решите, что это за программа" {
		t.Errorf("ждёт решения: %q", r.Error)
	}
	var undo ipc.UndoProgramReply
	h.ok(adminPeer(), h.tok, ipc.CmdGroupUndo, ipc.UndoProgramRequest{UndoID: rep.UndoID}, &undo)
	if g, _ := row(undo.Programs, ipc.GroupPath(1)); len(g.Members) != 3 {
		t.Errorf("после «Отменить» участников %d, want 3", len(g.Members))
	}
}

// Ловит (PL-93): список групп не прочитался после записи «Добавить в группу» — родитель видит
// «Программы добавлены в «»» и «Эти программы уже в «»»; настоящий сбой чтения до записи — текст с
// пустыми кавычками вместо «попробуйте ещё раз».
func TestGroupAddNameWhenGroupsUnreadable(t *testing.T) {
	h := newGroupHarness(t)
	h.groupCreate("Minecraft", pathMinecraft, pathMcJavaw)
	h.store.mu.Lock()
	h.store.failListGr = true
	h.store.mu.Unlock()
	var rep ipc.DecideProgramReply
	h.ok(adminPeer(), h.tok, ipc.CmdGroupAdd, ipc.GroupAddRequest{GroupID: 1, Paths: []string{pathMcHelper}}, &rep)
	if rep.Message != "Программа добавлена в «Minecraft»" {
		t.Errorf("добавлена: %q", rep.Message)
	}
	h.ok(adminPeer(), h.tok, ipc.CmdGroupAdd, ipc.GroupAddRequest{GroupID: 1, Paths: []string{pathMcHelper}}, &rep)
	if rep.Message != "Эти программы уже в «Minecraft»" {
		t.Errorf("уже в группе: %q", rep.Message)
	}
	h.store.mu.Lock()
	h.store.failPrograms = true
	h.store.mu.Unlock()
	if r := h.fail(adminPeer(), h.tok, ipc.CmdGroupAdd, ipc.GroupAddRequest{GroupID: 1, Paths: []string{pathBrave}}); r.Error != textRetry {
		t.Errorf("список программ не прочитан: %q, ждали %q", r.Error, textRetry)
	}
}

// Ловит (R-5): решение по ждущему участнику группы (файл подменили, RM3-12) выводит его из
// группы или меняет категорию только ему; «Отменить» не возвращает остальных участников.
func TestDecidePendingMemberKeepsGroup(t *testing.T) {
	h := newGroupHarness(t)
	h.groupCreate("Minecraft", pathMinecraft, pathMcJavaw)
	h.store.AddPendingAttempt(PendingProgram{Path: pathMcJavaw, Name: "javaw", WasCategory: "games"}, h.misha, h.real.Now().UnixMilli())
	rep := h.decide(pathMcJavaw, "blocked")
	if p, _, _ := h.store.GetProgram(pathMcJavaw); p.GroupID != 1 || p.Category != "blocked" || p.CustomName != "Джава" {
		t.Errorf("javaw после решения = %+v, want в группе 1, «Запрещено»", p)
	}
	if p, _, _ := h.store.GetProgram(pathMinecraft); p.Category != "blocked" {
		t.Errorf("лаунчер после решения участника = %q, want «Запрещено» (решение группы одно)", p.Category)
	}
	if g, _ := row(rep.Programs, ipc.GroupPath(1)); g.Category != "blocked" || len(g.Members) != 2 {
		t.Errorf("строка группы = %+v", g)
	}
	var undo ipc.UndoProgramReply
	h.ok(adminPeer(), h.tok, ipc.CmdUndoProgram, ipc.UndoProgramRequest{UndoID: rep.UndoID}, &undo)
	for _, path := range []string{pathMinecraft, pathMcJavaw} {
		if p, _, _ := h.store.GetProgram(path); p.Category != "games" || p.GroupID != 1 {
			t.Errorf("%s после «Отменить» = %+v", path, p)
		}
	}
}
