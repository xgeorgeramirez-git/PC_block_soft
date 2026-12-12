package ipc

import (
	"strconv"
	"strings"
)

// Группы программ (раунд 0.8.7, FB-52, D-129, FR-50; сценарий 8.3.4 п. 6–9). Зеркалится в
// frontend/src/types.ts. Строка группы в «Программах» — ProgramDTO с GroupID и Members; её путь —
// GroupPath(id): с ним работают SetProgramsCategory, SetProgramsHidden и RenameProgram (название
// группы). Ответ команд групп — DecideProgramReply с «Отменить» 10 с (GroupUndo или UndoProgram:
// слот отмены один).

// Команды групп (родитель).
const (
	CmdGroupCreate  = "GroupCreate"  // «Объединить»: отмеченные программы → новая группа
	CmdGroupAdd     = "GroupAdd"     // «Добавить в группу»: отмеченные программы → участники группы
	CmdGroupUngroup = "GroupUngroup" // «Разъединить»: участники снова отдельно с категорией группы
	CmdGroupUndo    = "GroupUndo"    // «Отменить» 10 с: UndoProgramRequest → UndoProgramReply
)

// GroupPathPrefix — начало пути строки группы в списках «Программ» и «Итогов»: «group:7».
const GroupPathPrefix = "group:"

// MaxGroupName — наибольшая длина названия группы в символах (FR-50).
const MaxGroupName = 60

// GroupPath — путь строки группы id (ProgramDTO.Path, ProgramTime.Path).
func GroupPath(id int64) string { return GroupPathPrefix + strconv.FormatInt(id, 10) }

// GroupOfPath — номер группы по пути строки группы; не строка группы — 0, false.
func GroupOfPath(path string) (int64, bool) {
	rest, ok := strings.CutPrefix(path, GroupPathPrefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || id <= 0 || GroupPath(id) != path {
		return 0, false
	}
	return id, true
}

// GroupCreateRequest — «Объединить» (8.3.4 п. 6): название 1–60 символов после обрезки пробелов
// (отказ у поля FieldName: «Введите название», «Не длиннее 60 символов»), пути отмеченных
// программ (две или больше). Группе — категория и скрытие первой отмеченной. Ждущие решения,
// скрытые и строки групп — отказ с пояснением.
type GroupCreateRequest struct {
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
}

// GroupAddRequest — «Добавить в группу» (FR-50): номер группы и пути отмеченных программ; новые
// участники получают решение группы.
type GroupAddRequest struct {
	GroupID int64    `json:"groupId"`
	Paths   []string `json:"paths"`
}

// GroupUngroupRequest — «Разъединить» (8.3.4 п. 9): участники снова отдельно, каждый с категорией
// группы и своим прежним названием.
type GroupUngroupRequest struct {
	GroupID int64 `json:"groupId"`
}
