package service

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"pcblock/internal/ipc"
	"pcblock/internal/programs"
)

// Группы программ (раунд 0.8.7, FB-52, D-129, FR-50; сценарий 8.3.4 п. 6–9): «Объединить»,
// «Добавить в группу», «Разъединить», название группы. Решение группы хранится в строках
// участников (R-5): классификатор и наблюдатель работают как без групп, а название группы
// показывается вместо названия участника (displayName). Статистика складывает участников в строку
// группы при показе (programTimes, programsView): история не переписывается.

// Тексты окна родителя (на «вы»).
const (
	textGroupCreated   = "Программы объединены в «%s»"
	textGroupAddedOne  = "Программа добавлена в «%s»"
	textGroupAddedMany = "Программы добавлены в «%s»"
	textGroupAlready   = "Эти программы уже в «%s»"
	textGroupUngrouped = "Группа «%s» разъединена"
	textGroupNameEmpty = "Введите название"
	textGroupNameLong  = "Не длиннее 60 символов"
	textGroupTwo       = "Отметьте две программы или больше"
	textGroupPending   = "Сначала решите, что это за программа"
	textGroupHidden    = "Сначала покажите скрытую программу"
	textGroupUseAdd    = "Чтобы добавить программы в «%s», нажмите «Добавить в группу»"
	textGroupInOther   = "«%s» уже в группе «%s». Сначала разъедините её"
	textGroupNested    = "Группу нельзя добавить в другую группу"
	textGroupGone      = "Такой группы уже нет. Обновите список"
)

// groupName проверяет название группы (1–60 символов после обрезки пробелов, FR-50): отказ — текст
// у поля «Название».
func groupName(raw string) (string, string) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", textGroupNameEmpty
	}
	if utf8.RuneCountInString(name) > ipc.MaxGroupName {
		return "", textGroupNameLong
	}
	if n, ok := programs.CustomName(name); !ok || n != name {
		return "", ipc.TextBadRequest // управляющие символы
	}
	return name, ""
}

// ownName — название участника без группы: своё, из файла или из пути (D-59). Список участников
// в строке группы и «Итоги» после «Разъединить».
func ownName(p Program) string { return programs.DisplayName(p.CustomName, p.Name, p.Path) }

// groupView — список программ и «Ждут решения» для проверок групповых команд.
type groupView struct {
	byPath  map[string]Program
	members map[int64][]Program // участники групп по номеру
	names   map[int64]string    // названия групп по номеру
	pending map[string]bool
}

// loadGroupView читает список программ и «Ждут решения»; сбой — ok = false (PL-93: не отвечать
// «можно» вслепую).
func (s *Service) loadGroupView() (groupView, bool) {
	v := groupView{byPath: map[string]Program{}, members: map[int64][]Program{}, names: map[int64]string{}, pending: map[string]bool{}}
	list, err := s.cfg.Store.ListPrograms()
	if err != nil {
		s.logRate("groups", "список программ не прочитан: %v", err)
		return v, false
	}
	pend, err := s.cfg.Store.ListPending()
	if err != nil {
		s.logRate("groups", "«Ждут решения» не прочитаны: %v", err)
		return v, false
	}
	for _, p := range list {
		v.byPath[p.Path] = p
		if p.GroupID != 0 {
			v.members[p.GroupID] = append(v.members[p.GroupID], p)
			v.names[p.GroupID] = p.GroupName
		}
	}
	for _, p := range pend {
		v.pending[p.Path] = true
	}
	return v, true
}

// expandGroupPaths заменяет пути строк групп (ipc.GroupPath) путями их участников: смена
// категории и «Скрыть» строки группы — у всех участников (R-5). Остальные пути — как есть.
// Сбой чтения списка — ok = false.
func (s *Service) expandGroupPaths(raw []string) ([]string, bool) {
	has := false
	for _, p := range raw {
		if _, ok := ipc.GroupOfPath(p); ok {
			has = true
			break
		}
	}
	if !has {
		return raw, true
	}
	v, ok := s.loadGroupView()
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		id, isGroup := ipc.GroupOfPath(p)
		if !isGroup {
			out = append(out, p)
			continue
		}
		for _, m := range v.members[id] {
			out = append(out, m.Path)
		}
	}
	return out, true
}

// memberCheck — отказ для программы path как будущего участника группы (FR-50): строка группы,
// участник другой группы, ждёт решения, скрыта, нет в списке. into — группа, куда добавляют (0 —
// «Объединить»); участник этой группы — skip.
func (v groupView) memberCheck(raw, path string, into int64) (fail string, skip bool) {
	if id, ok := ipc.GroupOfPath(raw); ok {
		name, exists := v.names[id]
		switch {
		case !exists:
			return textGroupGone, false
		case into == 0:
			return fmt.Sprintf(textGroupUseAdd, name), false
		case id == into:
			return "", true
		}
		return textGroupNested, false
	}
	p, known := v.byPath[path]
	switch {
	case v.pending[path]:
		return textGroupPending, false
	case !known || p.Category == programs.CatSystem:
		return textNoProgram, false
	case p.Hidden:
		return textGroupHidden, false
	case p.GroupID != 0 && p.GroupID == into:
		return "", true
	case p.GroupID != 0 && into == 0:
		return fmt.Sprintf(textGroupUseAdd, p.GroupName), false
	case p.GroupID != 0:
		return fmt.Sprintf(textGroupInOther, ownName(p), p.GroupName), false
	}
	return "", false
}

// groupPaths проверяет отмеченные пути для «Объединить» и «Добавить в группу»: ключи программ без
// повторов или текст отказа; intoName — название группы into из того же прочитанного вида (для
// сообщения после записи: второе чтение может не удаться, PL-93).
func (s *Service) groupPaths(raw []string, into int64) (paths []string, intoName, fail string) {
	if len(raw) > maxProgramsPerChange {
		return nil, "", textTooManyPrograms
	}
	v, ok := s.loadGroupView()
	if !ok {
		return nil, "", textRetry
	}
	if into != 0 {
		var exists bool
		if intoName, exists = v.names[into]; !exists {
			return nil, "", textGroupGone
		}
	}
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, r := range raw {
		path := r
		if _, isGroup := ipc.GroupOfPath(r); !isGroup {
			path = s.programKey(r)
			if path == "" {
				return nil, "", textNoProgram
			}
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		bad, skip := v.memberCheck(r, path, into)
		if bad != "" {
			return nil, "", bad
		}
		if !skip {
			out = append(out, path)
		}
	}
	return out, intoName, ""
}

// groupStoreFail — ответ на сбой групповой записи: группы уже нет, программа перестала годиться
// (решили или скрыли в другом окне) — «попробуйте ещё раз», иначе «не удалось сохранить».
func (s *Service) groupStoreFail(what string, err error) ipc.Reply {
	switch {
	case errors.Is(err, ErrGroupGone):
		return ipc.Fail(textGroupGone)
	case errors.Is(err, ErrGroupBadMember):
		return ipc.Fail(textRetry)
	}
	s.logRate("groups", "%s не записано: %v", what, err)
	return ipc.Fail(textSaveFailed)
}

// groupReply — ответ групповой команды: сообщение, «Отменить» 10 с, «Программы» после изменения.
func (s *Service) groupReply(c *callCtx, msg string, rec *progUndoRec) ipc.Reply {
	out := ipc.DecideProgramReply{Message: msg}
	if rec != nil {
		s.rememberProgramsUndo(rec, c)
		out.UndoID, out.UndoUntilMs = rec.id, rec.until.UnixMilli()
	}
	out.Programs, _ = s.programsView()
	return ipc.OK(out)
}

// hGroupCreate — «Объединить» (8.3.4 п. 6): название, две программы или больше, решение первой
// отмеченной у всех; журнал, «Отменить» 10 с, классификатор перечитывается сразу.
func (s *Service) hGroupCreate(c *callCtx) ipc.Reply {
	var req ipc.GroupCreateRequest
	if c.msg.Into(&req) != nil {
		return bad()
	}
	name, fail := groupName(req.Name)
	if fail != "" {
		return ipc.FailField(fail, ipc.FieldName)
	}
	paths, _, fail := s.groupPaths(req.Paths, 0)
	if fail != "" {
		return ipc.Fail(fail)
	}
	if len(paths) < 2 {
		return ipc.Fail(textGroupTwo)
	}
	id, prev, err := s.cfg.Store.CreateGroup(name, paths, c.real.UnixMilli())
	if err != nil {
		return s.groupStoreFail("объединение программ", err)
	}
	s.reloadPrograms()
	s.journal.Write(0, evGroupCreated, map[string]any{"group": name, "count": len(prev)})
	s.remoteChanged() // «Во что играл» и решения телефона называют участников группой
	return s.groupReply(c, fmt.Sprintf(textGroupCreated, name), &progUndoRec{programs: prev, groupsAdded: []int64{id}})
}

// hGroupAdd — «Добавить в группу» (FR-50): отмеченные программы получают решение группы.
func (s *Service) hGroupAdd(c *callCtx) ipc.Reply {
	var req ipc.GroupAddRequest
	if c.msg.Into(&req) != nil {
		return bad()
	}
	if req.GroupID <= 0 {
		return ipc.Fail(textGroupGone)
	}
	paths, name, fail := s.groupPaths(req.Paths, req.GroupID)
	if fail != "" {
		return ipc.Fail(fail)
	}
	prev, err := s.cfg.Store.AddToGroup(req.GroupID, paths, c.real.UnixMilli())
	if err != nil {
		return s.groupStoreFail("добавление в группу", err)
	}
	if len(prev) == 0 {
		return s.groupReply(c, fmt.Sprintf(textGroupAlready, name), nil)
	}
	s.reloadPrograms()
	d := map[string]any{"group": name, "count": len(prev)}
	if len(prev) == 1 {
		d["name"], d["path"] = ownName(prev[0]), prev[0].Path
	}
	s.journal.Write(0, evGroupAdded, d)
	s.remoteChanged()
	msg := fmt.Sprintf(textGroupAddedMany, name)
	if len(prev) == 1 {
		msg = fmt.Sprintf(textGroupAddedOne, name)
	}
	return s.groupReply(c, msg, &progUndoRec{programs: prev})
}

// groupNameOf — название группы по номеру из списка групп; не прочиталось — пусто. Только для
// сравнения (renameGroup), не для текста родителю: пустое название дало бы «в «»» (PL-93).
func (s *Service) groupNameOf(id int64) string {
	list, err := s.cfg.Store.ListGroups()
	if err != nil {
		s.logRate("groups", "список групп не прочитан: %v", err)
		return ""
	}
	for _, g := range list {
		if g.ID == id {
			return g.Name
		}
	}
	return ""
}

// hGroupUngroup — «Разъединить» (8.3.4 п. 9): участники снова отдельно с категорией группы и своим
// прежним названием; «Отменить» возвращает группу с тем же номером.
func (s *Service) hGroupUngroup(c *callCtx) ipc.Reply {
	var req ipc.GroupUngroupRequest
	if c.msg.Into(&req) != nil {
		return bad()
	}
	if req.GroupID <= 0 {
		return ipc.Fail(textGroupGone)
	}
	g, prev, err := s.cfg.Store.Ungroup(req.GroupID)
	if err != nil {
		return s.groupStoreFail("разъединение группы", err)
	}
	s.reloadPrograms()
	s.journal.Write(0, evGroupUngrouped, map[string]any{"group": g.Name, "count": len(prev)})
	s.remoteChanged()
	return s.groupReply(c, fmt.Sprintf(textGroupUngrouped, g.Name), &progUndoRec{programs: prev, groups: []ProgramGroup{g}})
}

// renameGroup — «Переименовать» строки группы (или её участника: видно только название группы):
// 1–60 символов, пустое — отказ (у группы нет «названия из файла»). Журнал — как переименование
// программы, «Отменить» 10 с.
func (s *Service) renameGroup(c *callCtx, id int64, raw string) ipc.Reply {
	name, fail := groupName(raw)
	if fail != "" {
		return ipc.FailField(fail, ipc.FieldName)
	}
	if cur := s.groupNameOf(id); cur == name {
		view, _ := s.programsView()
		return ipc.OK(ipc.DecideProgramReply{Message: textNameUnchanged, Programs: view})
	}
	prev, err := s.cfg.Store.RenameGroup(id, name)
	if err != nil {
		return s.groupStoreFail("название группы", err)
	}
	s.reloadPrograms()
	s.journal.Write(0, evProgramRenamed, map[string]any{"from": prev.Name, "to": name, "path": ipc.GroupPath(id)})
	s.remoteChanged()
	return s.groupReply(c, textProgramRenamed, &progUndoRec{groups: []ProgramGroup{prev}})
}

// sameGroup — название группы, если все программы list — участники одной группы (сообщения и
// журнал называют группу, а не «3 программы»); иначе ok = false.
func sameGroup(list []Program) (string, bool) {
	if len(list) == 0 || list[0].GroupID == 0 {
		return "", false
	}
	for _, p := range list[1:] {
		if p.GroupID != list[0].GroupID {
			return "", false
		}
	}
	return list[0].GroupName, list[0].GroupName != ""
}

// groupRows складывает участников групп в строки групп «Программ» (FR-50): название группы,
// категория и скрытие группы (одинаковые у участников, R-5), время за неделю — сумма, участники
// со своими названиями по алфавиту. Остальные строки — как есть.
func groupRows(list []Program, secs map[string]int) (rows []ipc.ProgramDTO, groups map[int64]*ipc.ProgramDTO) {
	groups = map[int64]*ipc.ProgramDTO{}
	order := []int64{}
	for _, p := range list {
		if p.GroupID == 0 || p.Category == programs.CatSystem {
			continue
		}
		g := groups[p.GroupID]
		if g == nil {
			g = &ipc.ProgramDTO{Path: ipc.GroupPath(p.GroupID), Name: displayName(p), Publisher: publisherOrStub(p.Publisher),
				Category: p.Category, Source: ProgramSourceParent, Hidden: p.Hidden, GroupID: p.GroupID, Members: []ipc.ProgramDTO{}}
			groups[p.GroupID] = g
			order = append(order, p.GroupID)
		}
		m := ipc.ProgramDTO{Path: p.Path, Name: ownName(p), Publisher: publisherOrStub(p.Publisher), Category: p.Category,
			Source: p.Source, WeekS: secs[p.Path], Hidden: p.Hidden, GroupID: p.GroupID}
		if file := programName(p.Name, p.Path); m.Name != file {
			m.FileName = file
		}
		g.Members = append(g.Members, m)
		g.WeekS += m.WeekS
	}
	for _, id := range order {
		g := groups[id]
		sort.SliceStable(g.Members, func(i, j int) bool {
			a, b := strings.ToLower(g.Members[i].Name), strings.ToLower(g.Members[j].Name)
			if a != b {
				return a < b
			}
			return g.Members[i].Path < g.Members[j].Path
		})
		rows = append(rows, *g)
	}
	return rows, groups
}

// groupFollows — решение по ждущему участнику группы path (файл подменили, RM3-12) становится
// решением группы (R-5): категория category и «показана» у остальных участников. Возвращает
// прежние значения изменённых (для «Отменить»); сбой — в журнал работы, решение участника уже
// записано.
func (s *Service) groupFollows(path, category string, at int64) []Program {
	out := []Program{}
	changed, err := s.cfg.Store.SetProgramsCategory([]string{path}, category, at)
	if err != nil {
		s.logRate("decide", "решение группы не записано остальным участникам: %v", err)
		return out
	}
	out = append(out, changed...)
	shown, err := s.cfg.Store.SetProgramsHidden([]string{path}, false)
	if err != nil {
		s.logRate("decide", "скрытие группы не снято у остальных участников: %v", err)
		return out
	}
	seen := map[string]bool{}
	for _, p := range out {
		seen[p.Path] = true
	}
	for _, p := range shown {
		if !seen[p.Path] { // прежнее значение — до первой правки
			out = append(out, p)
		}
	}
	return out
}

// joinGroups вставляет новые версии файлов участников групп (R-6, П4, FR-50) под s.mu: строка
// программы с решением группы (категория группы, источник «родитель», отпечаток и издатель —
// как решение родителя, decidedProgram). Хранилище одной транзакцией проверяет, что группа есть
// (её могли разъединить после прохода), не скрыта (RF9-2) и пути нет в списке. Вставлено — журнал
// «Новая версия «javaw» добавлена в «Minecraft»» и перечитанный список; сбой записи — в журнал
// работы, повтор следующим проходом.
func (s *Service) joinGroups(joins []*watchEntry, real time.Time) {
	seen := map[string]bool{}
	reload := false
	for _, e := range joins {
		if seen[e.key] {
			continue
		}
		seen[e.key] = true
		meta := fileMeta{publisher: e.pub, fingerprint: e.fp}
		p := s.decidedProgram(e.key, "", e.pub, programs.CatOther, real.UnixMilli(), meta)
		joined, group, err := s.cfg.Store.JoinGroup(p, e.joinGroup)
		if err != nil {
			s.logRate("groupjoin|"+e.key, "новая версия %s не добавлена в группу: %v", e.key, err)
			continue
		}
		e.joinDone = true
		if !joined {
			continue
		}
		reload = true
		s.journal.Write(0, evGroupJoined, map[string]any{"name": p.Name, "path": p.Path, "group": group})
		s.cfg.Logf("Новая версия %s добавлена в группу «%s»", p.Path, group)
	}
	if reload {
		s.reloadPrograms()
	}
}
