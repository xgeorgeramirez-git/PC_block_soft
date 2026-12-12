package storage

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// Группы программ (FB-52, D-129, FR-50): таблица program_groups и programs.group_id, миграция 013.

const (
	pathLauncher = `c:\program files\minecraft launcher\minecraftlauncher.exe`
	pathJavaw    = `c:\users\миша\appdata\roaming\.minecraft\runtime\java-runtime-gamma\bin\javaw.exe`
	pathHelper   = `c:\program files\minecraft launcher\mc-helper.exe`
	pathJavawNew = `c:\users\миша\appdata\roaming\.minecraft\runtime\java-runtime-delta\bin\javaw.exe`
)

// minecraftPrograms — три программы S77: лаунчер и javaw — «Игры», помощник — «Прочее» из снимка.
func minecraftPrograms(t *testing.T, s *Store) {
	t.Helper()
	for _, p := range []Program{
		{Path: pathLauncher, Name: "Minecraft Launcher", Publisher: "Mojang", Category: ProgramGames, Source: SourceParent, DecidedAt: 100,
			AppRoot: `c:\program files\minecraft launcher`},
		{Path: pathJavaw, Name: "javaw", Publisher: "Eclipse Adoptium", Category: ProgramGames, Source: SourceParent, DecidedAt: 200,
			Fingerprint: "10:20", CustomName: "Джава"},
		{Path: pathHelper, Name: "mc-helper", Category: ProgramOther, Source: SourceSnapshot, AppRoot: `c:\program files\minecraft launcher`},
	} {
		if err := s.UpsertProgram(p); err != nil {
			t.Fatalf("UpsertProgram %s: %v", p.Path, err)
		}
	}
}

func mustProgram(t *testing.T, s *Store, path string) Program {
	t.Helper()
	p, ok, err := s.GetProgram(path)
	if err != nil || !ok {
		t.Fatalf("GetProgram %s = %v, %v", path, ok, err)
	}
	return p
}

// Ловит: миграция 013 теряет программы или их поля, group_id у старых строк не NULL, название
// группы без CHECK 1–60, удаление группы не освобождает участников (нет ON DELETE SET NULL),
// повторное применение что-то меняет.
func TestMigration013OnFilled012Base(t *testing.T) {
	all, err := loadMigrations(migrationsFS, "migrations")
	if err != nil {
		t.Fatalf("loadMigrations: %v", err)
	}
	all = migrationsBefore(all, 14) // свой срез истории (PL-57)
	db := rawDB(t)
	if err := applyMigrations(db, migrationsBefore(all, 13), 100); err != nil {
		t.Fatalf("миграции 001–012: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO programs (exe_path, display_name, publisher, category, source, fingerprint, app_root, decided_at, hidden, custom_name) VALUES
		('c:\program files\minecraft launcher\minecraftlauncher.exe', 'Minecraft Launcher', 'Mojang', 'games', 'parent', '', 'c:\program files\minecraft launcher', 500, 0, 'Лаунчер'),
		('c:\program files\bravesoftware\brave.exe', 'Brave', '', 'other', 'snapshot', '', '', NULL, 1, '')`); err != nil {
		t.Fatalf("данные 012: %v", err)
	}
	const progQ = `SELECT id, exe_path, display_name, publisher, category, source, fingerprint, app_root, ifnull(decided_at, 'NULL'), hidden, custom_name FROM programs ORDER BY id`
	before := rowStrings(t, db, progQ)
	if err := applyMigrations(db, all, 200); err != nil {
		t.Fatalf("миграция 013: %v", err)
	}
	if got := rowStrings(t, db, progQ); !reflect.DeepEqual(got, before) {
		t.Errorf("programs после миграции = %v, want %v", got, before)
	}
	if got := rowStrings(t, db, `SELECT ifnull(group_id, 'NULL') FROM programs ORDER BY id`); !reflect.DeepEqual(got, [][]string{{"NULL"}, {"NULL"}}) {
		t.Errorf("group_id старых строк = %v, want NULL", got)
	}
	for _, name := range []string{"", strings.Repeat("я", 61)} {
		if _, err := db.Exec(`INSERT INTO program_groups (name, created_at) VALUES (?, 1)`, name); err == nil {
			t.Errorf("название группы %d символов записалось, want отказ CHECK 1–60", len([]rune(name)))
		}
	}
	if _, err := db.Exec(`INSERT INTO program_groups (id, name, created_at) VALUES (7, ?, 1)`, strings.Repeat("я", 60)); err != nil {
		t.Fatalf("название 60 символов: %v", err)
	}
	if _, err := db.Exec(`UPDATE programs SET group_id = 7`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE programs SET group_id = 8 WHERE id = 1`); err == nil {
		t.Error("group_id несуществующей группы записался, want отказ внешнего ключа")
	}
	if _, err := db.Exec(`DELETE FROM program_groups WHERE id = 7`); err != nil {
		t.Fatal(err)
	}
	if got := rowStrings(t, db, `SELECT ifnull(group_id, 'NULL') FROM programs ORDER BY id`); !reflect.DeepEqual(got, [][]string{{"NULL"}, {"NULL"}}) {
		t.Errorf("group_id после удаления группы = %v, want NULL (ON DELETE SET NULL)", got)
	}
	if err := applyMigrations(db, all, 300); err != nil {
		t.Fatalf("повторное применение: %v", err)
	}
	if got := versions(t, db); len(got) != 13 || got[12] != [2]int64{13, 200} || got[11] != [2]int64{12, 100} {
		t.Errorf("schema_migrations = %v, want 1–12 в 100 и 13 в 200", got)
	}
}

// Ловит: «Объединить» не пишет group_id всем отмеченным; категория группы не первой отмеченной;
// участнику с другой категорией не ставится источник «родитель» и момент решения; своё название
// участника теряется (R-5: снова видно после «Разъединить»); ListPrograms и GetProgram не отдают
// название группы; прежние значения для «Отменить» неполные; ListGroups пустой как nil.
func TestCreateGroup(t *testing.T) {
	s := openTemp(t)
	if got, err := s.ListGroups(); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("ListGroups пустой базы = %#v, %v; want []ProgramGroup{}", got, err)
	}
	minecraftPrograms(t, s)
	before := map[string]Program{}
	for _, p := range []string{pathLauncher, pathJavaw, pathHelper} {
		before[p] = mustProgram(t, s, p)
	}
	id, prev, err := s.CreateGroup("Minecraft", []string{pathLauncher, pathJavaw, pathHelper}, 5000)
	if err != nil || id == 0 {
		t.Fatalf("CreateGroup = %d, %v", id, err)
	}
	if len(prev) != 3 {
		t.Fatalf("прежних значений %d, want 3", len(prev))
	}
	for _, p := range prev {
		if p != before[p.Path] {
			t.Errorf("прежнее значение %s = %+v, want %+v", p.Path, p, before[p.Path])
		}
	}
	for _, path := range []string{pathLauncher, pathJavaw, pathHelper} {
		p := mustProgram(t, s, path)
		if p.GroupID != id || p.GroupName != "Minecraft" || p.Category != ProgramGames || p.Hidden {
			t.Errorf("%s = %+v, want группа %d «Minecraft», «Игры», не скрыта", path, p, id)
		}
	}
	if h := mustProgram(t, s, pathHelper); h.Source != SourceParent || h.DecidedAt != 5000 {
		t.Errorf("помощник: источник %q, решение %d; want parent, 5000 (категория сменилась)", h.Source, h.DecidedAt)
	}
	if l := mustProgram(t, s, pathLauncher); l.DecidedAt != 100 {
		t.Errorf("лаунчер: решение %d, want 100 (категория не менялась)", l.DecidedAt)
	}
	if j := mustProgram(t, s, pathJavaw); j.CustomName != "Джава" {
		t.Errorf("своё название участника = %q, want «Джава»", j.CustomName)
	}
	list, err := s.ListPrograms()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.GroupID != id || p.GroupName != "Minecraft" {
			t.Errorf("ListPrograms %s: группа %d %q", p.Path, p.GroupID, p.GroupName)
		}
	}
	groups, err := s.ListGroups()
	if err != nil || len(groups) != 1 || groups[0] != (ProgramGroup{ID: id, Name: "Minecraft", CreatedAt: 5000}) {
		t.Errorf("ListGroups = %+v, %v", groups, err)
	}
}

// Ловит: в группу попадают ждущие решения, скрытые, системные, неизвестные и уже участники
// другой группы (FR-50); пустое или длинное название; сбой оставляет полгруппы.
func TestCreateGroupRefusesBadMembers(t *testing.T) {
	s := openTemp(t)
	minecraftPrograms(t, s)
	id := mustChild(t, s, "S-1", "Миша")
	if _, err := s.AddPendingAttempt(PendingProgram{Path: pathGame, Name: "SuperGame"}, id, 1); err != nil {
		t.Fatal(err)
	}
	// Программа и в списке, и снова ждёт решения (файл подменили, RM3-12).
	if err := s.UpsertProgram(Program{Path: pathWord, Name: "Word", Category: ProgramStudy, Source: SourceParent}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddPendingAttempt(PendingProgram{Path: pathWord, Name: "Word"}, id, 1); err != nil {
		t.Fatal(err)
	}
	hidden := braveSnapshot()
	hidden.Hidden = true
	sys := Program{Path: `c:\program files\windows defender\msmpeng.exe`, Name: "Defender", Category: ProgramSystem, Source: SourceSnapshot}
	for _, p := range []Program{hidden, sys} {
		if err := s.UpsertProgram(p); err != nil {
			t.Fatal(err)
		}
	}
	for name, paths := range map[string][]string{
		"ждёт решения":    {pathLauncher, pathGame},
		"в списке и ждёт": {pathLauncher, pathWord},
		"скрытая":         {pathLauncher, pathBrave},
		"системная":       {pathLauncher, sys.Path},
		"нет в списке":    {pathLauncher, `c:\nowhere.exe`},
	} {
		if _, _, err := s.CreateGroup("Minecraft", paths, 1); !errors.Is(err, ErrGroupBadMember) {
			t.Errorf("%s: CreateGroup = %v, want ErrGroupBadMember", name, err)
		}
	}
	// Группа — две программы или больше: пустой набор и одна программа дважды — ErrInvalid.
	for name, paths := range map[string][]string{"пустой набор": {}, "одна дважды": {pathLauncher, pathLauncher}} {
		if _, _, err := s.CreateGroup("Minecraft", paths, 1); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: CreateGroup = %v, want ErrInvalid", name, err)
		}
	}
	for _, name := range []string{"", strings.Repeat("я", 61)} {
		if _, _, err := s.CreateGroup(name, []string{pathLauncher, pathJavaw}, 1); !errors.Is(err, ErrInvalid) {
			t.Errorf("название %d символов: %v, want ErrInvalid", len([]rune(name)), err)
		}
	}
	if g, _ := s.ListGroups(); len(g) != 0 {
		t.Fatalf("после отказов групп %d, want 0", len(g))
	}
	if p := mustProgram(t, s, pathLauncher); p.GroupID != 0 {
		t.Errorf("после отказа лаунчер в группе %d", p.GroupID)
	}
	gid, _, err := s.CreateGroup("Minecraft", []string{pathLauncher, pathJavaw}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateGroup("Другая", []string{pathHelper, pathJavaw}, 2); !errors.Is(err, ErrGroupBadMember) {
		t.Errorf("участник другой группы: %v, want ErrGroupBadMember", err)
	}
	if p := mustProgram(t, s, pathHelper); p.GroupID != 0 || p.Category != ProgramOther {
		t.Errorf("после отказа помощник = %+v, want без группы, «Прочее»", p)
	}
	if p := mustProgram(t, s, pathJavaw); p.GroupID != gid {
		t.Errorf("javaw в группе %d, want %d", p.GroupID, gid)
	}
}

// Ловит: смена категории или скрытие участника не доходит до остальных (R-5: решение группы
// одно); «Отменить» не получает прежние значения всех участников; программа вне группы задета.
func TestGroupDecisionAppliesToAllMembers(t *testing.T) {
	s := openTemp(t)
	minecraftPrograms(t, s)
	if err := s.UpsertProgram(braveSnapshot()); err != nil {
		t.Fatal(err)
	}
	gid, _, err := s.CreateGroup("Minecraft", []string{pathLauncher, pathJavaw, pathHelper}, 10)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := s.SetProgramsCategory([]string{pathJavaw}, ProgramBlocked, 20)
	if err != nil || len(changed) != 3 {
		t.Fatalf("SetProgramsCategory участника = %d изменённых, %v; want 3", len(changed), err)
	}
	for _, path := range []string{pathLauncher, pathJavaw, pathHelper} {
		if p := mustProgram(t, s, path); p.Category != ProgramBlocked || p.DecidedAt != 20 || p.GroupID != gid {
			t.Errorf("%s = %+v, want «Запрещено» в 20, группа %d", path, p, gid)
		}
	}
	if b := mustProgram(t, s, pathBrave); b.Category != ProgramOther {
		t.Errorf("Brave задет: %+v", b)
	}
	for _, p := range changed {
		if err := s.RestoreProgram(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{pathLauncher, pathJavaw, pathHelper} {
		if p := mustProgram(t, s, path); p.Category != ProgramGames || p.GroupID != gid {
			t.Errorf("после «Отменить» %s = %+v, want «Игры» в группе", path, p)
		}
	}
	changed, err = s.SetProgramsHidden([]string{pathLauncher}, true)
	if err != nil || len(changed) != 3 {
		t.Fatalf("SetProgramsHidden участника = %d, %v; want 3", len(changed), err)
	}
	for _, path := range []string{pathLauncher, pathJavaw, pathHelper} {
		if p := mustProgram(t, s, path); !p.Hidden {
			t.Errorf("%s не скрыта", path)
		}
	}
	if b := mustProgram(t, s, pathBrave); b.Hidden {
		t.Error("Brave скрыт")
	}
}

// Ловит: «Разъединить» оставляет group_id или группу; меняет категорию группы у участников (D-129:
// остаётся); своё название не возвращается; отмена разъединения не восстанавливает группу с тем же
// номером; отмена объединения (RestoreProgram + DeleteGroup) не возвращает прежние категории.
func TestUngroupAndUndo(t *testing.T) {
	s := openTemp(t)
	minecraftPrograms(t, s)
	before := map[string]Program{}
	for _, p := range []string{pathLauncher, pathJavaw, pathHelper} {
		before[p] = mustProgram(t, s, p)
	}
	gid, created, err := s.CreateGroup("Minecraft", []string{pathLauncher, pathJavaw, pathHelper}, 10)
	if err != nil {
		t.Fatal(err)
	}
	g, prev, err := s.Ungroup(gid)
	if err != nil || g != (ProgramGroup{ID: gid, Name: "Minecraft", CreatedAt: 10}) || len(prev) != 3 {
		t.Fatalf("Ungroup = %+v, %d, %v", g, len(prev), err)
	}
	for _, path := range []string{pathLauncher, pathJavaw, pathHelper} {
		p := mustProgram(t, s, path)
		if p.GroupID != 0 || p.GroupName != "" || p.Category != ProgramGames {
			t.Errorf("после «Разъединить» %s = %+v, want без группы, «Игры»", path, p)
		}
	}
	if j := mustProgram(t, s, pathJavaw); j.CustomName != "Джава" {
		t.Errorf("своё название после «Разъединить» = %q", j.CustomName)
	}
	if gs, _ := s.ListGroups(); len(gs) != 0 {
		t.Errorf("групп после «Разъединить» %d", len(gs))
	}
	if _, _, err := s.Ungroup(gid); !errors.Is(err, ErrNotFound) {
		t.Errorf("повторное «Разъединить» = %v, want ErrNotFound", err)
	}
	// «Отменить» разъединение.
	if err := s.RestoreGroup(g); err != nil {
		t.Fatal(err)
	}
	for _, p := range prev {
		if err := s.RestoreProgram(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{pathLauncher, pathJavaw, pathHelper} {
		if p := mustProgram(t, s, path); p.GroupID != gid || p.GroupName != "Minecraft" {
			t.Errorf("после отмены разъединения %s = %+v", path, p)
		}
	}
	// «Отменить» объединение: прежние значения и удаление группы.
	for _, p := range created {
		if err := s.RestoreProgram(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteGroup(gid); err != nil {
		t.Fatal(err)
	}
	for path, want := range before {
		if got := mustProgram(t, s, path); got != want {
			t.Errorf("после отмены объединения %s = %+v, want %+v", path, got, want)
		}
	}
	if err := s.DeleteGroup(gid); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteGroup второй раз = %v, want ErrNotFound", err)
	}
}

// Ловит: «Добавить в группу» не даёт новому участнику решение группы (категория, скрытие);
// принимает ждущие, скрытые и участников другой группы; несуществующая группа не ErrNotFound;
// участник этой же группы считается изменённым.
func TestAddToGroup(t *testing.T) {
	s := openTemp(t)
	minecraftPrograms(t, s)
	if err := s.UpsertProgram(braveSnapshot()); err != nil {
		t.Fatal(err)
	}
	gid, _, err := s.CreateGroup("Minecraft", []string{pathLauncher, pathJavaw}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddToGroup(gid+1, []string{pathHelper}, 20); !errors.Is(err, ErrNotFound) {
		t.Errorf("AddToGroup несуществующей группы = %v, want ErrNotFound", err)
	}
	prev, err := s.AddToGroup(gid, []string{pathHelper, pathJavaw}, 20)
	if err != nil || len(prev) != 1 || prev[0].Path != pathHelper || prev[0].Category != ProgramOther {
		t.Fatalf("AddToGroup = %+v, %v; want прежний помощник", prev, err)
	}
	if h := mustProgram(t, s, pathHelper); h.GroupID != gid || h.Category != ProgramGames || h.Source != SourceParent || h.DecidedAt != 20 {
		t.Errorf("помощник после добавления = %+v", h)
	}
	if err := s.UpsertProgram(Program{Path: pathWord, Name: "Word", Category: ProgramStudy, Source: SourceParent}); err != nil {
		t.Fatal(err)
	}
	other, _, err := s.CreateGroup("Офис", []string{pathBrave, pathWord}, 30)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddToGroup(gid, []string{pathBrave}, 40); !errors.Is(err, ErrGroupBadMember) {
		t.Errorf("участник другой группы: %v, want ErrGroupBadMember", err)
	}
	if b := mustProgram(t, s, pathBrave); b.GroupID != other {
		t.Errorf("Brave перешёл в группу %d", b.GroupID)
	}
	// Скрытая группа передаёт скрытие новому участнику.
	if _, err := s.SetProgramsHidden([]string{pathLauncher}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertProgram(Program{Path: pathGame, Name: "SuperGame", Category: ProgramOther, Source: SourceParent}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddToGroup(gid, []string{pathGame}, 50); err != nil {
		t.Fatal(err)
	}
	if w := mustProgram(t, s, pathGame); !w.Hidden || w.Category != ProgramGames {
		t.Errorf("SuperGame в скрытой группе = %+v, want скрыта, «Игры»", w)
	}
}

// Ловит: переименование группы без проверки 1–60, без прежнего значения для «Отменить»; задевает
// своё название участников; несуществующая группа не ErrNotFound.
func TestRenameGroup(t *testing.T) {
	s := openTemp(t)
	minecraftPrograms(t, s)
	gid, _, err := s.CreateGroup("Minecraft", []string{pathLauncher, pathJavaw}, 10)
	if err != nil {
		t.Fatal(err)
	}
	prev, err := s.RenameGroup(gid, "Майнкрафт")
	if err != nil || prev != (ProgramGroup{ID: gid, Name: "Minecraft", CreatedAt: 10}) {
		t.Fatalf("RenameGroup = %+v, %v", prev, err)
	}
	if p := mustProgram(t, s, pathJavaw); p.GroupName != "Майнкрафт" || p.CustomName != "Джава" {
		t.Errorf("javaw = %+v", p)
	}
	for _, name := range []string{"", strings.Repeat("я", 61)} {
		if _, err := s.RenameGroup(gid, name); !errors.Is(err, ErrInvalid) {
			t.Errorf("название %d символов: %v", len([]rune(name)), err)
		}
	}
	if _, err := s.RenameGroup(gid+5, "X"); !errors.Is(err, ErrNotFound) {
		t.Errorf("RenameGroup несуществующей = %v, want ErrNotFound", err)
	}
	if err := s.RestoreGroup(prev); err != nil {
		t.Fatal(err)
	}
	if p := mustProgram(t, s, pathLauncher); p.GroupName != "Minecraft" {
		t.Errorf("после отмены название группы %q", p.GroupName)
	}
}

// Ловит (R-6, П4): новая версия участника не вставляется с категорией и номером группы; вставка
// затирает уже известную программу; скрытая группа передаёт решение (RF9-2); удалённая группа
// («Разъединить» между проходом наблюдателя и записью) даёт участника несуществующей группы.
func TestJoinGroup(t *testing.T) {
	s := openTemp(t)
	minecraftPrograms(t, s)
	gid, _, err := s.CreateGroup("Minecraft", []string{pathLauncher, pathJavaw}, 10)
	if err != nil {
		t.Fatal(err)
	}
	np := Program{Path: pathJavawNew, Name: "javaw", Publisher: "Eclipse Adoptium", Category: ProgramOther, Source: SourceParent,
		Fingerprint: "11:22", DecidedAt: 60}
	joined, name, err := s.JoinGroup(np, gid)
	if err != nil || !joined || name != "Minecraft" {
		t.Fatalf("JoinGroup = %v, %q, %v", joined, name, err)
	}
	got := mustProgram(t, s, pathJavawNew)
	if got.GroupID != gid || got.Category != ProgramGames || got.Fingerprint != "11:22" || got.Publisher != "Eclipse Adoptium" || got.Hidden {
		t.Errorf("новая версия = %+v, want «Игры» группы %d с отпечатком и издателем", got, gid)
	}
	if joined, _, err := s.JoinGroup(np, gid); err != nil || joined {
		t.Errorf("повторная вставка = %v, %v; want false (уже в списке)", joined, err)
	}
	other := np
	other.Path = `c:\users\миша\appdata\roaming\.minecraft\runtime\java-runtime-epsilon\bin\javaw.exe`
	if _, err := s.SetProgramsHidden([]string{pathLauncher}, true); err != nil {
		t.Fatal(err)
	}
	if joined, _, err := s.JoinGroup(other, gid); err != nil || joined {
		t.Errorf("скрытая группа: %v, %v; want false", joined, err)
	}
	if _, _, err := s.Ungroup(gid); err != nil {
		t.Fatal(err)
	}
	if joined, _, err := s.JoinGroup(other, gid); err != nil || joined {
		t.Errorf("удалённая группа: %v, %v; want false", joined, err)
	}
	if _, ok, _ := s.GetProgram(other.Path); ok {
		t.Error("программа вставлена без группы")
	}
}

// Ловит (П8): слияние повторов магазина теряет участие в группе.
func TestMergeProgramsKeepsGroup(t *testing.T) {
	s := openTemp(t)
	minecraftPrograms(t, s)
	gid, _, err := s.CreateGroup("Minecraft", []string{pathLauncher, pathJavaw}, 10)
	if err != nil {
		t.Fatal(err)
	}
	into := mustProgram(t, s, pathLauncher)
	into.Name = "Minecraft Launcher 2"
	if err := s.MergePrograms([]ProgramMerge{{Key: pathLauncher, Into: &into, From: []string{pathLauncher}}}); err != nil {
		t.Fatal(err)
	}
	if p := mustProgram(t, s, pathLauncher); p.GroupID != gid || p.Name != "Minecraft Launcher 2" {
		t.Errorf("после слияния = %+v, want группа %d", p, gid)
	}
}

func TestGroupMethodsReturnErrorsWhenStoreClosed(t *testing.T) {
	s := openTemp(t)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	calls := map[string]func() error{
		"CreateGroup":  func() error { _, _, err := s.CreateGroup("X", []string{pathLauncher}, 1); return err },
		"AddToGroup":   func() error { _, err := s.AddToGroup(1, []string{pathLauncher}, 1); return err },
		"Ungroup":      func() error { _, _, err := s.Ungroup(1); return err },
		"RenameGroup":  func() error { _, err := s.RenameGroup(1, "X"); return err },
		"RestoreGroup": func() error { return s.RestoreGroup(ProgramGroup{ID: 1, Name: "X", CreatedAt: 1}) },
		"DeleteGroup":  func() error { return s.DeleteGroup(1) },
		"ListGroups":   func() error { _, err := s.ListGroups(); return err },
		"JoinGroup":    func() error { _, _, err := s.JoinGroup(braveSnapshot(), 1); return err },
	}
	for name, call := range calls {
		if err := call(); err == nil {
			t.Errorf("%s на закрытом хранилище вернул nil, want ошибку", name)
		}
	}
}
