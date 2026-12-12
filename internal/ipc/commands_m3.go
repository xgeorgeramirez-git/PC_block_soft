package ipc

// Контракт вехи M3 «Программы и игры» (R5, R8, R12, FR-2, FR-13, FR-20, RM3-4). Зеркалится в
// frontend/src/types.ts и проверяется contract_test.go + contract.test.ts. Обработчики команд
// программ реализует служба (internal/service).

// Команды M3.
const (
	CmdListPrograms        = "ListPrograms"        // «Программы»: ждут решения и все программы (родитель)
	CmdDecideProgram       = "DecideProgram"       // решение по ждущей программе (родитель)
	CmdSetProgramsCategory = "SetProgramsCategory" // смена категории одной или нескольких программ (родитель)
	CmdUndoProgram         = "UndoProgram"         // «Отменить» решения 10 с (родитель)
	CmdSetProgramsHidden   = "SetProgramsHidden"   // скрыть или снова показать программы (родитель, D-57)
	CmdRenameProgram       = "RenameProgram"       // своё название программы (родитель, D-59)
	CmdScanPrograms        = "ScanPrograms"        // мастер до первого входа: программы компьютера (FR-2)
)

// Категории программ в канале (как programs.category). «system» родителю как выбор не
// показывается: такие программы наблюдатель не трогает.
const (
	ProgramCatGames   = "games"
	ProgramCatStudy   = "study"
	ProgramCatOther   = "other"
	ProgramCatBlocked = "blocked"
	ProgramCatSystem  = "system"
)

// Откуда категория программы (как programs.source).
const (
	ProgramSourceCatalog  = "catalog"
	ProgramSourceSnapshot = "snapshot"
	ProgramSourceParent   = "parent"
)

// ScreenPrograms — экран окна родителя для OpenWindowRequest.Screen: «Программы → Ждут решения»
// (кнопка «Попросить сейчас» на плашке, RM3-4).
const ScreenPrograms = "programs"

// MaxForegroundPathLen — наибольшая длина SensorSample.ForegroundPath в символах: длиннее служба
// отбрасывает (путь считается неопределённым).
const MaxForegroundPathLen = 520

// --- страж: плашки закрытых программ (FR-13) ---------------------------------------------

// GuardCmdBlocked — команда стражу показать плашку о закрытой программе (Plate).
const GuardCmdBlocked = "blocked"

// Виды плашек BlockedPlate.Kind.
const (
	BlockedUnknown   = "unknown"   // незнакомая программа ждёт разрешения родителя (R12)
	BlockedForbidden = "forbidden" // программа запрещена родителем
	BlockedGamesOver = "gamesOver" // время на игры закончилось (R5)
	BlockedStudyOnly = "studyOnly" // время вышло, доступна только учёба (R8)
	BlockedDecided   = "decided"   // родитель решил: «Родитель разрешил «X»: это игра. Запусти её снова»
)

// BlockedPlate — плашка о закрытой программе (FR-13): текст ребёнку, сколько показывать, путь
// программы и можно ли «Попросить сейчас» (RM3-4, только для BlockedUnknown).
type BlockedPlate struct {
	Kind string `json:"kind"` // Blocked*
	// Title — заголовок плашки «Игрового лобби» (ТЗ 8.2.4, 8.2.5, D-111): «Ждёт разрешения»; «» —
	// прежняя плашка без заголовка.
	Title  string `json:"title"`
	Text   string `json:"text"`   // «Программа «SuperGame» новая. Родитель должен решить, можно ли её запускать»
	ShowS  int    `json:"showS"`  // секунд показа; 0 — срок стража (8 с, у BlockedDecided 10 с)
	Path   string `json:"path"`   // путь exe; «» — не про одну программу
	CanAsk bool   `json:"canAsk"` // кнопка «Попросить сейчас»
	// Allowed — у BlockedDecided: родитель разрешил (стикер 033 и звук «Уведомление»); иначе запретил.
	Allowed bool `json:"allowed,omitempty"`
}

// --- окно родителя: «Программы» (FR-20) ---------------------------------------------------

// ChildName — ребёнок в списках «Программ» (кто запускал).
type ChildName struct {
	ChildID int64  `json:"childId"`
	Name    string `json:"name"`
}

// PendingChildDTO — попытки одного ребёнка запустить ждущую программу.
type PendingChildDTO struct {
	ChildID  int64  `json:"childId"`
	Name     string `json:"name"`
	Attempts int    `json:"attempts"`
}

// PendingProgramDTO — строка «Ждут решения» (FR-20): «SuperGame — Загрузки — 3 попытки — вчера 18:40».
type PendingProgramDTO struct {
	Path          string            `json:"path"`
	Name          string            `json:"name"`
	Publisher     string            `json:"publisher"`   // «Без подписи издателя», если нет (RM3-3)
	Description   string            `json:"description"` // описание из файла
	Attempts      int               `json:"attempts"`
	LastAttemptAt int64             `json:"lastAttemptAt"` // UTC мс
	WasCategory   string            `json:"wasCategory"`   // «раньше: Игра» (RM3-12); «» — нет
	ByChild       []PendingChildDTO `json:"byChild"`
}

// ProgramDTO — строка списка всех программ (FR-20) с временем за неделю.
type ProgramDTO struct {
	Path      string `json:"path"`
	Name      string `json:"name"`     // как программа называется везде (своё название, иначе из файла, D-59)
	FileName  string `json:"fileName"` // название из файла, если родитель дал своё («из файла: …»); иначе ""
	Publisher string `json:"publisher"`
	Category  string `json:"category"` // ProgramCat*
	Source    string `json:"source"`   // ProgramSource*
	WeekS     int    `json:"weekS"`    // время всех детей за 7 дней, с; у скрытой 0
	Hidden    bool   `json:"hidden"`   // скрыта родителем (D-57): только в фильтре «Скрытые»
	// GroupID — группа программ (FR-50): у строки группы (Path = GroupPath(id), Name — название
	// группы, WeekS — сумма участников) и у её участников в Members; 0 — не группа.
	GroupID int64 `json:"groupId,omitempty"`
	// Members — участники строки группы по названию: своё название или из файла (не группы), путь,
	// время за неделю; у остальных строк нет.
	Members []ProgramDTO `json:"members,omitempty"`
}

// ProgramsReply — ответ ListPrograms и состояние «Программ» после решения.
type ProgramsReply struct {
	Pending  []PendingProgramDTO `json:"pending"`  // новые сверху
	Programs []ProgramDTO        `json:"programs"` // по имени
	Children []ChildName         `json:"children"` // дети для подписей и фильтров
}

// DecideProgramRequest — решение по ждущей программе: games|study|other|blocked.
type DecideProgramRequest struct {
	Path     string `json:"path"`
	Category string `json:"category"`
}

// SetProgramsCategoryRequest — смена категории отмеченных программ (FR-20, массовое изменение).
type SetProgramsCategoryRequest struct {
	Paths    []string `json:"paths"`
	Category string   `json:"category"`
}

// SetProgramsHiddenRequest — скрыть (hidden = true) или снова показать (false) программы списка
// (FR-20, D-57): «Скрыть» в строке и для отмеченных, «Показать» в фильтре «Скрытые». Ответ —
// DecideProgramReply с «Отменить» 10 с.
type SetProgramsHiddenRequest struct {
	Paths  []string `json:"paths"`
	Hidden bool     `json:"hidden"`
}

// RenameProgramRequest — своё название программы списка (FR-20, D-59): 1–60 символов после обрезки
// пробелов, "" — снова название из файла. Ответ — DecideProgramReply «Название изменено» с
// «Отменить» 10 с; длиннее или с управляющими символами — отказ у поля FieldName.
type RenameProgramRequest struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// DecideProgramReply — ответ DecideProgram, SetProgramsCategory, SetProgramsHidden и RenameProgram: сообщение, «Отменить» 10 с и
// «Программы» после изменения.
type DecideProgramReply struct {
	Message     string        `json:"message"`     // «SuperGame: игра»
	UndoID      string        `json:"undoId"`      // для UndoProgram
	UndoUntilMs int64         `json:"undoUntilMs"` // до какого момента работает «Отменить», UTC мс
	Programs    ProgramsReply `json:"programs"`
}

// UndoProgramRequest — отменить последнее решение по программам.
type UndoProgramRequest struct {
	UndoID string `json:"undoId"`
}

// UndoProgramReply — «Программы» после отмены.
type UndoProgramReply struct {
	Message  string        `json:"message"` // «Решение отменено»
	Programs ProgramsReply `json:"programs"`
}

// --- мастер: программы компьютера (FR-2) ----------------------------------------------------

// ScanProgramDTO — программа компьютера для шага мастера «Программы» с предложенной категорией.
type ScanProgramDTO struct {
	Path              string `json:"path"`
	Name              string `json:"name"`
	Publisher         string `json:"publisher"`
	SuggestedCategory string `json:"suggestedCategory"` // ProgramCat*
}

// ScanProgramsReply — ответ ScanPrograms.
type ScanProgramsReply struct {
	Programs []ScanProgramDTO `json:"programs"`
}

// SetupProgram — категория программы, выбранная в мастере (SetupRequest.Programs).
type SetupProgram struct {
	Path     string `json:"path"`
	Category string `json:"category"`
}
