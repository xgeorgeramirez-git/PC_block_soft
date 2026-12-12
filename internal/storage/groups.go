package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"unicode/utf8"
)

// Группы программ (FB-52, D-129, FR-50): несколько exe одной игры или приложения — одна программа
// для решений и статистики. Решение группы (категория, скрытие) хранится в строках участников
// одинаковым (R-5): классификатор и наблюдатель работают по строкам, как без групп. Название
// группы — program_groups.name; своё название участника (custom_name) не трогается.

// ErrGroupBadMember — программу нельзя сделать участником группы: её нет в списке, она ждёт
// решения, скрыта, «системная» или уже в другой группе (FR-50). В базу ничего не попало.
var ErrGroupBadMember = errors.New("программу нельзя добавить в группу")

// ProgramGroup — группа программ (таблица program_groups).
type ProgramGroup struct {
	ID        int64
	Name      string // 1–60 символов
	CreatedAt int64  // UTC мс
}

// maxGroupName — наибольшая длина названия группы в символах (CHECK program_groups.name).
const maxGroupName = 60

func checkGroupName(name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > maxGroupName {
		return fmt.Errorf("%w: название группы %d символов, нужно от 1 до %d", ErrInvalid, n, maxGroupName)
	}
	return nil
}

// readPrograms читает программы запросом programSelect с условием where до конца (соединение одно).
func readPrograms(tx *sql.Tx, where string, args ...any) ([]Program, error) {
	rows, err := tx.Query(programSelect+` `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Program{}
	for rows.Next() {
		p, err := scanProgram(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// withGroupMembers — программы по путям, а у участника группы — все участники его группы (R-5:
// решение группы одно), без повторов, по порядку путей; участники группы — по пути. Путей, которых
// нет в списке, нет и в ответе.
func withGroupMembers(tx *sql.Tx, paths []string) ([]Program, error) {
	out := []Program{}
	seen := map[string]bool{}
	groups := map[int64]bool{}
	for _, path := range paths {
		list, err := readPrograms(tx, `WHERE p.exe_path = ?`, path)
		if err != nil {
			return nil, err
		}
		if len(list) == 0 {
			continue
		}
		p := list[0]
		if p.GroupID != 0 && !groups[p.GroupID] {
			groups[p.GroupID] = true
			members, err := readPrograms(tx, `WHERE p.group_id = ? ORDER BY p.exe_path`, p.GroupID)
			if err != nil {
				return nil, err
			}
			for _, m := range members {
				if !seen[m.Path] {
					seen[m.Path] = true
					out = append(out, m)
				}
			}
			continue
		}
		if !seen[p.Path] {
			seen[p.Path] = true
			out = append(out, p)
		}
	}
	return out, nil
}

// readGroup читает группу по номеру; нет — ok = false.
func readGroup(q interface {
	QueryRow(string, ...any) *sql.Row
}, id int64) (ProgramGroup, bool, error) {
	g := ProgramGroup{ID: id}
	err := q.QueryRow(`SELECT name, created_at FROM program_groups WHERE id = ?`, id).Scan(&g.Name, &g.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ProgramGroup{}, false, nil
	}
	if err != nil {
		return ProgramGroup{}, false, err
	}
	return g, true, nil
}

// candidates читает будущих участников группы по путям без повторов и проверяет каждого (FR-50):
// есть в списке, не ждёт решения, не скрыт, не «системная», не в другой группе (в группе group —
// можно: такой путь пропускается). Ошибка проверки — ErrGroupBadMember.
func candidates(tx *sql.Tx, paths []string, group int64) ([]Program, error) {
	out := []Program{}
	seen := map[string]bool{}
	for _, path := range paths {
		if seen[path] {
			continue
		}
		seen[path] = true
		list, err := readPrograms(tx, `WHERE p.exe_path = ?`, path)
		if err != nil {
			return nil, err
		}
		if len(list) == 0 {
			return nil, fmt.Errorf("%w: %q нет в списке программ", ErrGroupBadMember, path)
		}
		p := list[0]
		var pending int
		if err := tx.QueryRow(`SELECT count(*) FROM pending_programs WHERE exe_path = ?`, path).Scan(&pending); err != nil {
			return nil, err
		}
		switch {
		case pending > 0:
			return nil, fmt.Errorf("%w: %q ждёт решения", ErrGroupBadMember, path)
		case p.Hidden:
			return nil, fmt.Errorf("%w: %q скрыта", ErrGroupBadMember, path)
		case p.Category == ProgramSystem:
			return nil, fmt.Errorf("%w: %q системная", ErrGroupBadMember, path)
		case p.GroupID == group && group != 0:
			continue // уже в этой группе
		case p.GroupID != 0:
			return nil, fmt.Errorf("%w: %q уже в группе «%s»", ErrGroupBadMember, path, p.GroupName)
		}
		out = append(out, p)
	}
	return out, nil
}

// joinMembers делает программы list участниками группы id с категорией category и скрытием hidden
// (решение группы): у кого категория меняется — источник «родитель» и момент at.
func joinMembers(tx *sql.Tx, list []Program, id int64, category string, hidden bool, at int64) error {
	for _, p := range list {
		if p.Category != category {
			if _, err := tx.Exec(`UPDATE programs SET group_id = ?, category = ?, source = ?, decided_at = ?, hidden = ? WHERE id = ?`,
				id, category, SourceParent, nullableMs(at), hidden, p.ID); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.Exec(`UPDATE programs SET group_id = ?, hidden = ? WHERE id = ?`, id, hidden, p.ID); err != nil {
			return err
		}
	}
	return nil
}

// CreateGroup объединяет программы paths в новую группу name (FR-50, «Объединить») в момент at
// (UTC мс) одной транзакцией: группа, участие всех и решение первой отмеченной (категория и
// скрытие) у всех. Нужно две разные программы или больше (ErrInvalid); название 1–60 символов
// (ErrInvalid); участник не годится — ErrGroupBadMember, ничего не изменилось. Возвращает номер
// группы и прежние значения участников (для «Отменить»: RestoreProgram каждой, затем DeleteGroup).
func (s *Store) CreateGroup(name string, paths []string, at int64) (int64, []Program, error) {
	if err := checkGroupName(name); err != nil {
		return 0, nil, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, nil, fmt.Errorf("storage: объединить программы: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	list, err := candidates(tx, paths, 0)
	if err != nil {
		if errors.Is(err, ErrGroupBadMember) {
			return 0, nil, err
		}
		return 0, nil, fmt.Errorf("storage: объединить программы: %w", err)
	}
	if len(list) < 2 {
		return 0, nil, fmt.Errorf("%w: в группе нужно две программы или больше", ErrInvalid)
	}
	res, err := tx.Exec(`INSERT INTO program_groups (name, created_at) VALUES (?, ?)`, name, at)
	if err != nil {
		return 0, nil, fmt.Errorf("storage: объединить программы: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, nil, fmt.Errorf("storage: объединить программы: %w", err)
	}
	if err := joinMembers(tx, list, id, list[0].Category, list[0].Hidden, at); err != nil {
		return 0, nil, fmt.Errorf("storage: объединить программы: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, fmt.Errorf("storage: объединить программы: %w", err)
	}
	return id, list, nil
}

// AddToGroup добавляет программы paths в группу groupID («Добавить в группу», FR-50) в момент at
// одной транзакцией: новые участники получают решение группы (категория и скрытие участников;
// у группы без участников — первой добавленной). Нет группы — ErrNotFound; участник не годится —
// ErrGroupBadMember; уже участники этой группы пропускаются. Возвращает прежние значения
// добавленных (для «Отменить»), ничего не добавлено — []Program{}.
func (s *Store) AddToGroup(groupID int64, paths []string, at int64) ([]Program, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("storage: добавить в группу: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, ok, err := readGroup(tx, groupID); err != nil {
		return nil, fmt.Errorf("storage: добавить в группу: %w", err)
	} else if !ok {
		return nil, fmt.Errorf("%w: группа %d", ErrNotFound, groupID)
	}
	list, err := candidates(tx, paths, groupID)
	if err != nil {
		if errors.Is(err, ErrGroupBadMember) {
			return nil, err
		}
		return nil, fmt.Errorf("storage: добавить в группу: %w", err)
	}
	if len(list) == 0 {
		return []Program{}, nil
	}
	members, err := readPrograms(tx, `WHERE p.group_id = ? ORDER BY p.exe_path LIMIT 1`, groupID)
	if err != nil {
		return nil, fmt.Errorf("storage: добавить в группу: %w", err)
	}
	category, hidden := list[0].Category, false
	if len(members) > 0 {
		category, hidden = members[0].Category, members[0].Hidden
	}
	if err := joinMembers(tx, list, groupID, category, hidden, at); err != nil {
		return nil, fmt.Errorf("storage: добавить в группу: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("storage: добавить в группу: %w", err)
	}
	return list, nil
}

// Ungroup разъединяет группу groupID («Разъединить», FR-50) одной транзакцией: участники снова
// отдельно с решением группы (категория и скрытие остаются), группа удалена. Нет группы —
// ErrNotFound. Возвращает группу и прежние значения участников (для «Отменить»: RestoreGroup,
// затем RestoreProgram каждого).
func (s *Store) Ungroup(groupID int64) (ProgramGroup, []Program, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return ProgramGroup{}, nil, fmt.Errorf("storage: разъединить группу: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	g, ok, err := readGroup(tx, groupID)
	if err != nil {
		return ProgramGroup{}, nil, fmt.Errorf("storage: разъединить группу: %w", err)
	}
	if !ok {
		return ProgramGroup{}, nil, fmt.Errorf("%w: группа %d", ErrNotFound, groupID)
	}
	members, err := readPrograms(tx, `WHERE p.group_id = ? ORDER BY p.exe_path`, groupID)
	if err != nil {
		return ProgramGroup{}, nil, fmt.Errorf("storage: разъединить группу: %w", err)
	}
	if _, err := tx.Exec(`UPDATE programs SET group_id = NULL WHERE group_id = ?`, groupID); err != nil {
		return ProgramGroup{}, nil, fmt.Errorf("storage: разъединить группу: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM program_groups WHERE id = ?`, groupID); err != nil {
		return ProgramGroup{}, nil, fmt.Errorf("storage: разъединить группу: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ProgramGroup{}, nil, fmt.Errorf("storage: разъединить группу: %w", err)
	}
	return g, members, nil
}

// RenameGroup даёт группе название name (1–60 символов, ErrInvalid). Нет группы — ErrNotFound.
// Возвращает группу до переименования (для «Отменить»: RestoreGroup).
func (s *Store) RenameGroup(groupID int64, name string) (ProgramGroup, error) {
	if err := checkGroupName(name); err != nil {
		return ProgramGroup{}, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return ProgramGroup{}, fmt.Errorf("storage: переименовать группу: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	prev, ok, err := readGroup(tx, groupID)
	if err != nil {
		return ProgramGroup{}, fmt.Errorf("storage: переименовать группу: %w", err)
	}
	if !ok {
		return ProgramGroup{}, fmt.Errorf("%w: группа %d", ErrNotFound, groupID)
	}
	if _, err := tx.Exec(`UPDATE program_groups SET name = ? WHERE id = ?`, name, groupID); err != nil {
		return ProgramGroup{}, fmt.Errorf("storage: переименовать группу: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ProgramGroup{}, fmt.Errorf("storage: переименовать группу: %w", err)
	}
	return prev, nil
}

// RestoreGroup возвращает группу как была («Отменить» разъединения и переименования): вставка с
// тем же номером или замена названия и момента создания. Название 1–60 символов (ErrInvalid).
func (s *Store) RestoreGroup(g ProgramGroup) error {
	if err := checkGroupName(g.Name); err != nil {
		return err
	}
	if g.ID <= 0 {
		return fmt.Errorf("%w: номер группы %d", ErrInvalid, g.ID)
	}
	if _, err := s.db.Exec(`INSERT INTO program_groups (id, name, created_at) VALUES (?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, created_at = excluded.created_at`, g.ID, g.Name, g.CreatedAt); err != nil {
		return fmt.Errorf("storage: вернуть группу: %w", err)
	}
	return nil
}

// DeleteGroup удаляет группу («Отменить» объединения); оставшиеся участники снова отдельно
// (ON DELETE SET NULL). Нет группы — ErrNotFound.
func (s *Store) DeleteGroup(groupID int64) error {
	res, err := s.db.Exec(`DELETE FROM program_groups WHERE id = ?`, groupID)
	return affectedOne(res, err, "удалить группу")
}

// ListGroups возвращает группы по названию (при равных — по номеру). Нет групп: []ProgramGroup{}.
func (s *Store) ListGroups() ([]ProgramGroup, error) {
	rows, err := s.db.Query(`SELECT id, name, created_at FROM program_groups ORDER BY name, id`)
	if err != nil {
		return nil, fmt.Errorf("storage: список групп: %w", err)
	}
	defer rows.Close()
	out := []ProgramGroup{}
	for rows.Next() {
		var g ProgramGroup
		if err := rows.Scan(&g.ID, &g.Name, &g.CreatedAt); err != nil {
			return nil, fmt.Errorf("storage: список групп: %w", err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: список групп: %w", err)
	}
	return out, nil
}

// JoinGroup вставляет новую программу p участником группы groupID (R-6, FR-50: новая версия
// файла участника) одной транзакцией: группа есть (её могли разъединить после прохода
// наблюдателя), у неё есть участник, группа не скрыта (скрытая своё решение не передаёт, RF9-2),
// пути ещё нет в списке. Категория — группы (не p.Category), источник «родитель», остальные поля —
// из p. Возвращает, вставлена ли программа, и название группы. Путь и имя обязательны (ErrInvalid).
func (s *Store) JoinGroup(p Program, groupID int64) (bool, string, error) {
	p.Source, p.Hidden, p.GroupID = SourceParent, false, groupID
	if p.Category == "" {
		p.Category = ProgramOther
	}
	if err := checkProgram(p); err != nil {
		return false, "", err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return false, "", fmt.Errorf("storage: добавить новую версию в группу: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	g, ok, err := readGroup(tx, groupID)
	if err != nil {
		return false, "", fmt.Errorf("storage: добавить новую версию в группу: %w", err)
	}
	if !ok {
		return false, "", nil
	}
	members, err := readPrograms(tx, `WHERE p.group_id = ? ORDER BY p.exe_path LIMIT 1`, groupID)
	if err != nil {
		return false, "", fmt.Errorf("storage: добавить новую версию в группу: %w", err)
	}
	if len(members) == 0 || members[0].Hidden {
		return false, g.Name, nil
	}
	p.Category = members[0].Category
	res, err := tx.Exec(`INSERT INTO programs (exe_path, display_name, publisher, category, source, fingerprint, app_root, decided_at, hidden, custom_name, group_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?) ON CONFLICT (exe_path) DO NOTHING`,
		p.Path, p.Name, p.Publisher, p.Category, p.Source, p.Fingerprint, p.AppRoot, nullableMs(p.DecidedAt), p.CustomName, groupID)
	if err != nil {
		return false, "", fmt.Errorf("storage: добавить новую версию в группу: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, "", fmt.Errorf("storage: добавить новую версию в группу: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, "", fmt.Errorf("storage: добавить новую версию в группу: %w", err)
	}
	return n == 1, g.Name, nil
}
