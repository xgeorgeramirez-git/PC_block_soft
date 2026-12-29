package remote

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"pcblock/internal/core"
)

// Виды сообщений конверта (протокол, разделы 3–5).
const (
	KindPair1  = "pair1"
	KindPair1R = "pair1r"
	KindPair2  = "pair2"
	KindPair2R = "pair2r"
	KindCmd    = "cmd"
	KindCmdR   = "cmdr"
	KindNote   = "note"  // сообщение ребёнку (раздел 5а)
	KindNoteR  = "noter" // ответ на сообщение
)

// Типы подписанных данных (поле "t", протокол, раздел 2).
const (
	TypeCmd    = "cmd"
	TypeCmdR   = "cmdr"
	TypeReport = "report"
	TypeNote   = "note"
	TypeNoteR  = "noter"
)

// Состояния сообщения в отчёте (NoteReport.State, раздел 5а).
const (
	NoteQueued  = "queued"  // ждёт ребёнка на экране
	NoteShown   = "shown"   // плашка на экране ребёнка («Доставлено»)
	NoteRead    = "read"    // нажал «Понял» или вышло время показа
	NoteExpired = "expired" // наступил exp (без exp — 10 минут) без показа, или пришло после exp
)

// Итог ждущего действия в отчёте (ActReport.State, протокол 1.7, разделы 5ж, 6).
const (
	ActDone    = "done"    // выполнено, Message — сообщение компьютера (как в cmdr)
	ActFailed  = "failed"  // не выполнено, Error — код отказа cmdr
	ActUnknown = "unknown" // компьютер выключился посреди выполнения, итог не сохранён
)

// Действия команды (поле "op", разделы 5б–5д). Пустое — доп. время (телефон 0.8.0/0.8.1).
const (
	OpExtra       = "extra"       // доп. время на delta минут
	OpNoForbidden = "noForbidden" // снять запретные часы на сегодня (FR-42), delta нет
	OpBankAdd     = "bankAdd"     // положить delta минут в копилку (раздел 5в), 1…600
	OpBankClear   = "bankClear"   // обнулить копилку, delta нет
	OpPromoList   = "promoList"   // прочитать промокоды (5г), child 0
	OpPromoCreate = "promoCreate" // code, min
	OpPromoGen    = "promoGen"    // count, len, charset, min
	OpPromoDelete = "promoDelete" // code
	OpDecide      = "decide"      // key, cat (5д), child 0
	// Протокол 1.6.
	OpRulesGet = "rulesGet" // прочитать лимиты и запретные часы ребёнка (5е)
	OpRulesSet = "rulesSet" // сохранить limits и/или forbid с их версиями (5е)
	OpEndBreak = "endBreak" // закончить перерыв на отдых (5б, D-123), с 0.8.9 и объявленный; delta нет
	// Протокол 1.8.
	OpBreakSet = "breakSet" // включить или выключить перерывы на отдых ребёнка (5б, FB-55), поле on
)

// Перерыв на отдых ребёнка в отчёте (ChildReport.Rest, раздел 6, D-123).
const (
	RestNone   = "none"   // перерыва нет
	RestActive = "active" // идёт сейчас (RestUntilMs — его конец)
)

// Перерывы на отдых в настройках ребёнка (ChildReport.Breaks, раздел 6, FB-55); нет поля — компьютер до 0.8.9.
const (
	BreaksOn  = "on"
	BreaksOff = "off"
)

// Последний отчёт перед выключением и сном (Report.Power, разделы 6, 7, D-119).
const (
	PowerOff   = "off"   // выключается или перезагружается
	PowerSleep = "sleep" // уходит в сон или гибернацию
)

// Состав придуманных кодов (поле charset, раздел 5г) — те же строки, что ipc.Charset*.
const (
	CharsetDigits  = "digits"
	CharsetLetters = "letters"
	CharsetMixed   = "mixed"
)

// Категории решения о программе (поле cat, раздел 5д) — те же строки, что programs.Cat*.
const (
	CatGames   = "games"
	CatStudy   = "study"
	CatOther   = "other"
	CatBlocked = "blocked"
)

// Пределы разделов 5в, 5г, 5д и отчёта (раздел 6).
const (
	MaxBankAdd         = 600 // одно начисление в копилку, мин (D-113)
	MinPromoMin        = 1
	MaxPromoMin        = 600
	MinPromoCount      = 1
	MaxPromoCount      = 50
	MinPromoLen        = 4
	MaxPromoLen        = 12
	MaxDeleteCodeRunes = 64  // коды до 0.5.0 могли быть любыми (R26 «действуют как были»)
	MaxActivePromos    = 200 // строк active в ответе не больше
	MaxUsedPromos      = 50  // строк used в ответе не больше
	MaxPending         = 10  // строк pending в отчёте не больше
	MaxPathRunes       = 120 // путь в pending не длиннее, знаков
	MaxActs            = 20  // строк acts в отчёте не больше (раздел 6)
	pendingKeyBytes    = 16
	// Раздел 5е: вид частей правил (числа минут и «7 дней» — правила окна, их проверяет служба).
	MaxRulesVerLen  = 64 // версия части — непустая строка не длиннее
	MaxForbidPerDay = 6  // промежутков запретных часов у одного дня не больше
	MaxForbidTotal  = 42 // всего за неделю
	maxRuleInt      = 999999999
)

// Запретные часы ребёнка сегодня в отчёте (ChildReport.Forbid, раздел 6).
const (
	ForbidNone    = "none"    // сегодня запретных часов нет
	ForbidAhead   = "ahead"   // будут сегодня
	ForbidActive  = "active"  // идут сейчас (ForbidUntilMs — конец интервала)
	ForbidCleared = "cleared" // сняты на сегодня
)

// Пределы сообщения (раздел 5а).
const (
	MaxNoteRunes = 300 // знаков Unicode после обрезки пробелов по краям
	MaxNoteLines = 5   // переводов строк
	maxNoteIDLen = 64
	// MaxNoteHold — срок сообщения не дальше ts + 26 ч (протокол 1.6, раздел 5а: конец дня по часам
	// телефона с запасом на смену пояса).
	MaxNoteHold = 26 * time.Hour
)

// Коды отказа команды (поле error ответа cmdr, протокол, раздел 5).
const (
	ErrCodeBadSig    = "bad_sig"
	ErrCodeReplay    = "replay"
	ErrCodeStale     = "stale"
	ErrCodeNoChild   = "no_child"
	ErrCodeRange     = "range"
	ErrCodeNotPaired = "not_paired"
	// Разделы 5г, 5д.
	ErrCodePromoExists = "promo_exists" // такой код уже есть (действующий или использованный)
	ErrCodePromoGen    = "promo_gen"    // не хватило разных кодов
	ErrCodeNotFound    = "not_found"    // кода нет среди действующих / программа уже решена
	// Протокол 1.6.
	ErrCodeExpired = "expired" // сообщение пришло позже своего exp (5а, R-3)
	ErrCodeInvalid = "invalid" // правила не по правилам окна: message и field — как у окна (5е)
	ErrCodeChanged = "changed" // версия части не совпала: правила поменяли на компьютере (5е)
	// Протокол 1.7.
	ErrCodeUnknown = "unknown" // повтор ждущего действия, итог которого не сохранён (5ж)
	// ErrCodeStaleFinal — только между службой и связью, в сеть не уходит: повтор id, прежний итог
	// которого stale по ts (окончательный отказ). Связь отвечает им как stale; обычный stale ждущего —
	// временный, без ответа (сервер выдаст снова).
	ErrCodeStaleFinal = "stale-final"
)

const (
	// ProtoVersion — версия данных команды, ответа и отчёта (поле "v").
	ProtoVersion = 1
	// MaxSkew — допустимое расхождение ts команды с часами компьютера.
	MaxSkew = 5 * time.Minute
	// NonceLen — длина nPc и nPhone.
	NonceLen     = 16
	maxNameRunes = 40
)

// ErrBadMsg — сообщение не разобрано (неизвестный вид, неверное тело).
var ErrBadMsg = errors.New("remote: неверное сообщение")

// Msg — конверт сервера: {"id","from","kind","body"}. Тело сервер не понимает.
type Msg struct {
	ID   string          `json:"id"`
	From string          `json:"from"`
	Kind string          `json:"kind"`
	Body json.RawMessage `json:"body"`
}

// Signed — подписанный блок {"data","sig"}: base64url байтов JSON и base64url подписи DER.
type Signed struct {
	Data string `json:"data"`
	Sig  string `json:"sig"`
}

// Pair1 — первое сообщение телефона при привязке.
type Pair1 struct {
	PhonePub string `json:"phonePub"`
	Name     string `json:"name"`

	key *ecdsa.PublicKey
	der []byte
}

// Pair1R — ответ компьютера: его ключ и обязательство.
type Pair1R struct {
	PCPub  string `json:"pcPub"`
	Commit string `json:"commit"`
}

// Pair2 — случайное число телефона.
type Pair2 struct {
	NPhone string `json:"nPhone"`

	nonce []byte
}

// Pair2R — раскрытие числа компьютера.
type Pair2R struct {
	NPc string `json:"nPc"`
}

// Command — данные команды телефона (data в Signed). Op пусто или OpExtra — доп. время на Delta
// минут (раздел 5); OpNoForbidden — снять запрет на сегодня, Delta нет (раздел 5б); OpBank* —
// копилка (5в), OpPromo* — промокоды (5г), OpDecide — решение о программе (5д). Пустые поля в
// JSON не пишутся: байты команды без op — те же, что у телефона 0.8.0. Порядок полей — порядок
// JSON векторов и сборки Kotlin.
type Command struct {
	V     int    `json:"v"`
	T     string `json:"t"`
	PC    string `json:"pc"`
	Phone string `json:"phone"`
	Seq   int64  `json:"seq"`
	TS    int64  `json:"ts"`
	// ExpRaw, IDRaw — срок и id ждущего действия (протокол 1.7, раздел 5ж) как пришли, сразу после
	// ts (порядок примера 5ж и сборки телефона): сырыми по PL-85, разбирает CheckCommand в Exp и ID.
	// Нет exp — действие без ожидания (правила 1.6).
	ExpRaw json.RawMessage `json:"exp,omitempty"`
	IDRaw  json.RawMessage `json:"id,omitempty"`
	Child  int64           `json:"child"`
	Delta  int             `json:"delta,omitempty"`
	Op     string          `json:"op,omitempty"`
	// Поля разделов 5г, 5д как пришли (PL-85): неверный JSON-тип даёт range без траты seq, а не
	// bad_sig; разбирает и проверяет CheckCommand по op.
	CodeRaw    json.RawMessage `json:"code,omitempty"`
	MinRaw     json.RawMessage `json:"min,omitempty"`
	CountRaw   json.RawMessage `json:"count,omitempty"`
	LenRaw     json.RawMessage `json:"len,omitempty"`
	CharsetRaw json.RawMessage `json:"charset,omitempty"`
	KeyRaw     json.RawMessage `json:"key,omitempty"`
	CatRaw     json.RawMessage `json:"cat,omitempty"`
	// Поля раздела 5е как пришли (PL-85), в порядке протокола и сборки телефона.
	LimitsVerRaw json.RawMessage `json:"limitsVer,omitempty"`
	LimitsRaw    json.RawMessage `json:"limits,omitempty"`
	ForbidVerRaw json.RawMessage `json:"forbidVer,omitempty"`
	ForbidRaw    json.RawMessage `json:"forbid,omitempty"`
	OnRaw        json.RawMessage `json:"on,omitempty"` // breakSet (5б): true или false
	// Разобранные CheckCommand: Code — у promoCreate заглавными (R26), у promoDelete — после
	// обрезки пробелов; Charset — Charset*; Key — id строки pending; Cat — Cat*.
	Code    string `json:"-"`
	Charset string `json:"-"`
	Key     string `json:"-"`
	On      bool   `json:"-"` // breakSet
	Cat     string `json:"-"`
	Min     int    `json:"-"`
	Count   int    `json:"-"`
	Len     int    `json:"-"`
	// Разобранные части rulesSet (5е): HasLimits/HasForbid — часть есть в команде (пустой forbid —
	// «запретных часов нет», не «часть не меняется»); у каждой своя версия.
	Limits    []RuleLimit    `json:"-"`
	LimitsVer string         `json:"-"`
	HasLimits bool           `json:"-"`
	Forbid    []RuleInterval `json:"-"`
	ForbidVer string         `json:"-"`
	HasForbid bool           `json:"-"`
	// Exp, ID — разобранные срок (UTC мс) и id ждущего действия (5ж); 0 и "" — действие без exp.
	// ID заполняется и при отказе range/stale после верной подписи: итог пишется по id.
	Exp int64  `json:"-"`
	ID  string `json:"-"`
}

// ActGate — ворота действия телефона для службы (протокол 1.7, раздел 5ж; Host.Apply*, RecordAct):
// без exp (Held() false) — номер Seq сверяется и записывается до эффекта, как в 1.6; с exp — Seq не
// трогается, повтор отсекается по ID, итог записывается по ID (журнал действий, отчёт acts). Op —
// как в acts: OpExtra и для команды без op. Child — ребёнок действия (0 у общих).
type ActGate struct {
	Seq   int64
	Exp   int64
	ID    string
	Op    string
	Child int64
}

// Held — действие ждало компьютер (пришло с exp и верным id).
func (g ActGate) Held() bool { return g.ID != "" }

// GateOf — ворота разобранной команды: у команды без exp ID и Exp пустые.
func GateOf(c Command) ActGate {
	op := c.Op
	if op == "" {
		op = OpExtra
	}
	g := ActGate{Seq: c.Seq, Op: op, Child: c.Child}
	if c.ExpRaw != nil {
		g.Exp, g.ID = c.Exp, c.ID
	}
	return g
}

// HeldOp — op действия раздела 5ж (может ждать компьютер); чтение (promoList, rulesGet) и
// неизвестные — false.
func HeldOp(op string) bool {
	switch op {
	case "", OpExtra, OpNoForbidden, OpEndBreak, OpBreakSet, OpBankAdd, OpBankClear, OpPromoCreate, OpPromoGen, OpPromoDelete, OpDecide, OpRulesSet:
		return true
	}
	return false
}

// RuleLimit — день недели в правилах телефона (протокол 5е): те же поля и JSON, что ipc.WeekdayLimit.
type RuleLimit struct {
	Weekday        int  `json:"weekday"`
	TotalMin       int  `json:"totalMin"`
	Unlimited      bool `json:"unlimited"`
	GamesMin       int  `json:"gamesMin"`
	GamesUnlimited bool `json:"gamesUnlimited"`
	VideoMin       int  `json:"videoMin"`
	VideoUnlimited bool `json:"videoUnlimited"`
}

// RuleInterval — промежуток запретных часов (протокол 5е): как ipc.Interval (день начала, минуты от
// полуночи, конец меньше начала — через полночь).
type RuleInterval struct {
	Weekday  int `json:"weekday"`
	StartMin int `json:"startMin"`
	EndMin   int `json:"endMin"`
}

// Rules — правила ребёнка в ответе cmdr (протокол 5е): limits — 7 дней по порядку, forbid —
// нормализованные промежутки по дню и началу; пустые — [] (не null).
type Rules struct {
	Child     int64          `json:"child"`
	LimitsVer string         `json:"limitsVer"`
	Limits    []RuleLimit    `json:"limits"`
	ForbidVer string         `json:"forbidVer"`
	Forbid    []RuleInterval `json:"forbid"`
}

// RulesOutcome — итог Host.ApplyRules (протокол 5е).
type RulesOutcome struct {
	Msg, Code string
	LastSeq   int64
	Rules     *Rules // rulesGet, rulesSet ok и changed
	Field     string // invalid: имя поля окна (limits.N, games.N, video.N, start, end)
	ForbidIdx *int   // invalid у промежутка: номер в forbid (с 0)
	// WithReport — rulesSet ok: в ответ — отчёт (раздел 6).
	WithReport bool
}

// CmdResult — данные ответа cmdr. LastSeq — только в отказе.
type CmdResult struct {
	V       int     `json:"v"`
	T       string  `json:"t"`
	PC      string  `json:"pc"`
	Phone   string  `json:"phone"`
	Seq     int64   `json:"seq"`
	Cmd     string  `json:"cmd"`
	TS      int64   `json:"ts"`
	OK      bool    `json:"ok"`
	Message string  `json:"message,omitempty"`
	Error   string  `json:"error,omitempty"`
	LastSeq *int64  `json:"lastSeq,omitempty"`
	Report  *Report `json:"report,omitempty"`
	// Codes — новые коды promoGen («Скопировать все», не урезаются); Promos — список промокодов у
	// promo* при ok и при promo_exists, not_found, вместо report (раздел 5г).
	Codes  []string   `json:"codes,omitempty"`
	Promos *PromoList `json:"promos,omitempty"`
	// Rules — правила у rulesGet, у rulesSet при ok и changed; Field и ForbidIdx — у invalid (5е).
	Rules     *Rules `json:"rules,omitempty"`
	Field     string `json:"field,omitempty"`
	ForbidIdx *int   `json:"forbidIdx,omitempty"`
}

// PromoList — промокоды в ответе (раздел 5г): active по убыванию createdMs, used — usedMs;
// More* — сколько строк не вошло (урезание по размеру). Пустые списки — [].
type PromoList struct {
	Active     []PromoActive `json:"active"`
	Used       []PromoUsed   `json:"used"`
	MoreActive int           `json:"moreActive"`
	MoreUsed   int           `json:"moreUsed"`
}

// PromoActive — действующий код.
type PromoActive struct {
	Code      string `json:"code"`
	Min       int    `json:"min"`
	CreatedMs int64  `json:"createdMs"`
}

// PromoUsed — использованный код; ChildName — имя на момент ответа («» — ребёнок удалён).
type PromoUsed struct {
	Code      string `json:"code"`
	Min       int    `json:"min"`
	UsedMs    int64  `json:"usedMs"`
	Child     int64  `json:"child"`
	ChildName string `json:"childName"`
}

// PendingReport — программа, ждущая решения (раздел 6): ID — PendingKey(путь), Name ≤ 60 знаков,
// Pub «» — без подписи (заглушку пишет телефон), Path — ClipPath, Kids — кто запускал.
type PendingReport struct {
	ID     string       `json:"id"`
	Name   string       `json:"name"`
	Pub    string       `json:"pub"`
	Path   string       `json:"path"`
	Kids   []PendingKid `json:"kids"`
	Tries  int          `json:"tries"`
	LastMs int64        `json:"lastMs"`
}

// PendingKid — ребёнок, запускавший ждущую программу, и сколько раз.
type PendingKid struct {
	ID    int64 `json:"id"`
	Tries int   `json:"tries"`
}

// Report — отчёт компьютера телефону (протокол, раздел 6).
type Report struct {
	V        int           `json:"v"`
	T        string        `json:"t"`
	PC       string        `json:"pc"`
	Phone    string        `json:"phone"`
	TS       int64         `json:"ts"`
	Children []ChildReport `json:"children"`
	// Notes — последние сообщения не старше суток (раздел 5а); пусто — поля нет.
	Notes []NoteReport `json:"notes,omitempty"`
	// Pending — ждущие решения программы (раздел 6, не больше MaxPending, [] — нет); PendingCount —
	// сколько ждёт всего, даже когда Pending урезан.
	Pending      []PendingReport `json:"pending"`
	PendingCount int             `json:"pendingCount"`
	// Held — 1: компьютер выполняет ждущие действия (протокол 1.7, раздел 5ж); 0 — поля нет.
	// Acts — итоги действий с id (не больше MaxActs, новые первыми, [] — нет).
	Held int         `json:"held,omitempty"`
	Acts []ActReport `json:"acts"`
	// Power, PowerMs — только в последнем отчёте перед выключением (PowerOff) или сном (PowerSleep),
	// раздел 7; в обычных отчётах полей нет.
	Power   string `json:"power,omitempty"`
	PowerMs int64  `json:"powerMs,omitempty"`
}

// ChildReport — строка ребёнка в отчёте; LeftSec — то же «осталось», что в окне родителя; -1 — сегодня без лимита.
type ChildReport struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	UsedSec  int64  `json:"usedSec"`
	LeftSec  int64  `json:"leftSec"`
	ExtraMin int    `json:"extraMin"`
	Blocked  bool   `json:"blocked"`
	// Forbid — запретные часы сегодня (Forbid*, раздел 6); пусто — компьютер старой версии.
	Forbid string `json:"forbid,omitempty"`
	// ForbidUntilMs — конец идущего запретного интервала при ForbidActive (часы компьютера).
	ForbidUntilMs int64 `json:"forbidUntilMs,omitempty"`
	// Rest — перерыв на отдых (Rest*, раздел 6, D-123), есть всегда (признак компьютера ≥ 0.8.5);
	// RestUntilMs — конец идущего перерыва при RestActive (часы компьютера).
	Rest        string `json:"rest"`
	RestUntilMs int64  `json:"restUntilMs,omitempty"`
	// Breaks — включены ли перерывы на отдых (Breaks*, протокол 1.8, FB-55); RestAtMs — перерыв объявлен
	// ребёнку и начнётся в этот момент (часы компьютера).
	Breaks   string `json:"breaks,omitempty"`
	RestAtMs int64  `json:"restAtMs,omitempty"`
	// Today — «Статистика за сегодня» (FR-43, раздел 6): только в отчёте pc/report, в отчёте внутри
	// cmdr/noter поля нет; нет и у компьютера старой версии.
	Today *TodayReport `json:"today,omitempty"`
	// BankMin — баланс копилки, мин (всегда есть: признак компьютера ≥ 0.8.4).
	BankMin int `json:"bankMin"`
	// GamesSec, VideoSec — потрачено сегодня на игры и на видео и соцсети, с; GamesLimSec,
	// VideoLimSec — лимит дня с доп. временем и промокодами, с; −1 — отдельного лимита нет.
	// GamesLeftSec, VideoLeftSec — остаток на игры и видео сегодня, с (D-121): то же число, что строка
	// окна родителя; 0 — время вышло; −1 — отдельного лимита нет. Всегда есть (признак ≥ 0.8.5).
	GamesSec     int64 `json:"gamesSec"`
	GamesLimSec  int64 `json:"gamesLimSec"`
	GamesLeftSec int64 `json:"gamesLeftSec"`
	VideoSec     int64 `json:"videoSec"`
	VideoLimSec  int64 `json:"videoLimSec"`
	VideoLeftSec int64 `json:"videoLeftSec"`
}

// TodayReport — «Итоги» за сегодня окна родителя для телефона (FR-43, раздел 6). Моменты — UTC мс
// по часам компьютера; FirstMs 0 — сегодня ребёнок за компьютер не садился. Списки — по убыванию
// времени, пустые — [] (не null); More — сколько строк не вошло в списки (урезание, раздел 6).
type TodayReport struct {
	FirstMs    int64      `json:"firstMs"`
	NowAt      bool       `json:"nowAt"`
	SinceMs    int64      `json:"sinceMs"`
	UsedSec    int64      `json:"usedSec"`
	LeftSec    int64      `json:"leftSec"`
	GamesSec   int64      `json:"gamesSec"`
	StudySec   int64      `json:"studySec"`
	VideoSec   int64      `json:"videoSec"`
	Programs   []TimeItem `json:"programs"`
	Sites      []TimeItem `json:"sites"`
	More       TodayMore  `json:"more"`
	Violations int        `json:"violations"`
	Bypass     int        `json:"bypass"`
}

// TimeItem — строка списка программ или сайтов за сегодня: название (≤ MaxItemNameRunes знаков),
// категория вкладки «Итогов» (Item*: game, study, video, other) и секунды.
type TimeItem struct {
	Name string `json:"name"`
	Cat  string `json:"cat"`
	Sec  int64  `json:"sec"`
}

// TodayMore — сколько программ и сайтов не вошло в списки отчёта.
type TodayMore struct {
	Programs int `json:"programs"`
	Sites    int `json:"sites"`
}

// Note — данные сообщения телефона ребёнку (data в Signed, раздел 5а).
type Note struct {
	V     int    `json:"v"`
	T     string `json:"t"`
	PC    string `json:"pc"`
	Phone string `json:"phone"`
	Seq   int64  `json:"seq"`
	TS    int64  `json:"ts"`
	// ExpRaw — срок сообщения (протокол 1.6, D-120) как пришёл, сразу после ts (порядок сборки
	// телефона): сырым по PL-85, разбирает CheckNote в Exp. Нет поля — сообщение 1.5.
	ExpRaw  json.RawMessage `json:"exp,omitempty"`
	Child   int64           `json:"child"`
	ID      string          `json:"id"`
	Text    string          `json:"text"`
	ShowSec int             `json:"showSec"`
	// StickerRaw и SoundRaw — необязательные поля как пришли (раздел 5а). Сырыми, чтобы неверный
	// JSON-тип не валил разбор подписанных данных в bad_sig: вид проверяет CheckNote (range).
	StickerRaw json.RawMessage `json:"sticker,omitempty"`
	SoundRaw   json.RawMessage `json:"sound,omitempty"`
	// Sticker — номер стикера из трёх цифр ("" — без стикера), Sound — 0 (без звука) или 1…99; нет
	// поля sound — 1. Заполняет CheckNote; неизвестный номер не ошибка (подменяет страж).
	Sticker string `json:"-"`
	Sound   int    `json:"-"`
	// Exp — разобранный срок, UTC мс (0 — сообщения без exp, правила 1.5). Заполняет CheckNote.
	Exp int64 `json:"-"`
}

// ActReport — итог ждущего действия в отчёте (раздел 6): Child 0 у общих (promo*, decide), Op —
// как в команде (OpExtra и для команды без op), State — Act*, Error — код при ActFailed, AtMs —
// когда выполнено (часы компьютера).
type ActReport struct {
	ID      string `json:"id"`
	Child   int64  `json:"child"`
	Op      string `json:"op"`
	State   string `json:"state"`
	Message string `json:"message"`
	Error   string `json:"error,omitempty"`
	AtMs    int64  `json:"atMs"`
}

// NoteReport — строка сообщения в отчёте: состояние и момент последней смены (часы компьютера).
type NoteReport struct {
	ID    string `json:"id"`
	Child int64  `json:"child"`
	State string `json:"state"` // Note*
	AtMs  int64  `json:"atMs"`
}

// State — то, что служба хранит в настройках (запись целиком, PL-55).
type State struct {
	PCID    string `json:"pcId"`
	PCToken string `json:"pcToken"`
	PCKey   string `json:"pcKey"` // PKCS#8 base64url
	Phone   *Phone `json:"phone"`
	LastSeq int64  `json:"lastSeq"`
}

// Phone — привязанный телефон.
type Phone struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Pub        string `json:"pub"`
	PairedAtMs int64  `json:"pairedAtMs"`
}

// ParsePoll разбирает ответ опроса {"messages":[…],"serverNowMs"}.
func ParsePoll(raw []byte) ([]Msg, int64, error) {
	var out struct {
		Messages    []Msg `json:"messages"`
		ServerNowMs int64 `json:"serverNowMs"`
	}
	if !isObject(raw) {
		return nil, 0, ErrBadMsg
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, 0, ErrBadMsg
	}
	return out.Messages, out.ServerNowMs, nil
}

func isObject(raw []byte) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && raw[0] == '{'
}

// ParseMsg разбирает тело по виду: *Pair1, *Pair2 или *Signed (cmd, note). Ключ pair1 проверяется
// (P-256), nPhone — 16 байт. Подпись команды здесь не проверяется — это CheckCommand.
func ParseMsg(m Msg) (any, error) {
	if m.ID == "" || m.From == "" || !isObject(m.Body) {
		return nil, ErrBadMsg
	}
	switch m.Kind {
	case KindPair1:
		var p Pair1
		if json.Unmarshal(m.Body, &p) != nil {
			return nil, ErrBadMsg
		}
		der, err := unb64(p.PhonePub)
		if err != nil {
			return nil, ErrBadMsg
		}
		k, err := parsePubDER(der)
		if err != nil {
			return nil, ErrBadMsg
		}
		p.key, p.der, p.Name = k, der, cleanName(p.Name)
		return &p, nil
	case KindPair2:
		var p Pair2
		if json.Unmarshal(m.Body, &p) != nil {
			return nil, ErrBadMsg
		}
		n, err := unb64(p.NPhone)
		if err != nil || len(n) != NonceLen {
			return nil, ErrBadMsg
		}
		p.nonce = n
		return &p, nil
	case KindCmd, KindNote:
		var s Signed
		if json.Unmarshal(m.Body, &s) != nil || s.Data == "" || s.Sig == "" {
			return nil, ErrBadMsg
		}
		return &s, nil
	}
	return nil, ErrBadMsg
}

// cleanName — имя телефона без управляющих символов, пробелы схлопнуты, не длиннее 40 знаков.
func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == unicode.ReplacementChar {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxNameRunes {
		s = strings.TrimSpace(string(r[:maxNameRunes]))
	}
	return s
}

// header — общие поля подписанных данных телефона (команда и сообщение).
type header struct {
	V     int    `json:"v"`
	T     string `json:"t"`
	PC    string `json:"pc"`
	Phone string `json:"phone"`
	Seq   int64  `json:"seq"`
	TS    int64  `json:"ts"`
}

// checkSigned — общая часть проверки команды и сообщения (разделы 5, 5а): подпись ключом
// привязанного телефона → тип typ и версия → pc/phone/отправитель → ts ±5 мин. Подпись — первой:
// JSON разбирается только из проверенных байтов (раздел 2). into получает данные целиком.
// pastOK (вызывается после разбора into) — окно ts одностороннее: отказ stale только при ts позже
// часов + 5 мин (сообщение с exp могло ждать на сервере часами, протокол 1.6, П1-10).
func checkSigned(st State, s Signed, from string, now time.Time, typ string, into any, pastOK func() bool) (header, []byte, string) {
	var h header
	if st.Phone == nil {
		return h, nil, ErrCodeNotPaired
	}
	pub, err := ParsePub(st.Phone.Pub)
	if err != nil {
		return h, nil, ErrCodeNotPaired
	}
	data, err := Verify(pub, s)
	if err != nil {
		return h, nil, ErrCodeBadSig
	}
	if !isObject(data) || json.Unmarshal(data, &h) != nil || h.T != typ || h.V != ProtoVersion || json.Unmarshal(data, into) != nil {
		return header{}, data, ErrCodeBadSig
	}
	if h.PC != st.PCID || h.Phone != st.Phone.ID || from != st.Phone.ID {
		return h, data, ErrCodeNotPaired
	}
	d := now.UnixMilli() - h.TS
	if d < -MaxSkew.Milliseconds() || d > MaxSkew.Milliseconds() && (pastOK == nil || !pastOK()) {
		return h, data, ErrCodeStale
	}
	return h, data, ""
}

// CheckCommand — проверка команды (протокол, разделы 5, 5б–5д) до применения: подпись ключом
// привязанного телефона → тип и версия → pc/phone/отправитель → ts ±5 мин → op и вид его полей
// (checkOp: неизвестный op, неверный вид или предел — range, номер не тратится) → seq больше
// последнего. Подпись — первой:
// JSON разбирается только из проверенных байтов (раздел 2).
// Пустой код — команду можно отдать Host.ApplyCommand (он проверит seq ещё раз под своей
// блокировкой). data — подписанные байты (их хэш идёт в ответ cmdr).
//
// Действие с exp (протокол 1.7, раздел 5ж): окно ts одностороннее (stale — только ts позже часов
// + 5 мин), exp — целое, ts < exp ≤ ts + 26 ч, id — 1…64 знака base64url, op — действие (HeldOp),
// иначе range; seq с LastSeq не сверяется (повтор служба отсекает по id). Exp и ID разобраны и при
// отказе range/stale (итог после верной подписи пишется по id, Host.RecordAct); ID пустой — id
// неверного вида, записать итог не по чему.
func CheckCommand(st State, s Signed, from string, now time.Time) (Command, []byte, string) {
	var c Command
	h, data, code := checkSigned(st, s, from, now, TypeCmd, &c, func() bool { return c.ExpRaw != nil })
	if code == ErrCodeBadSig {
		return Command{}, data, code
	}
	if code == ErrCodeNotPaired {
		return c, data, code
	}
	held := c.ExpRaw != nil
	okHeld := true
	if held {
		exp, okExp := noteExp(c.ExpRaw, h.TS)
		if okExp {
			c.Exp = exp // неверный срок не уходит в ворота: запись хранится по своему сроку
		}
		if id, isStr := rawString(c.IDRaw); isStr && validNoteID(id) {
			c.ID = id
		}
		okHeld = okExp && c.ID != "" && HeldOp(c.Op)
	}
	if code != "" {
		return c, data, code
	}
	if !okHeld || !checkOp(&c) {
		return c, data, ErrCodeRange
	}
	if !held && h.Seq <= st.LastSeq {
		return c, data, ErrCodeReplay
	}
	return c, data, ""
}

// CheckNote — проверка сообщения (раздел 5а) до показа: как команда (подпись, тип, pc/phone, ts),
// затем текст (1…300 знаков после обрезки, не больше 5 переводов строк), showSec ∈ {0, 10, 30, 60},
// id, вид sticker, sound и exp (ошибка range) и только потом seq — общий с командами. Текст в ответе
// уже очищен (NoteText), Sticker, Sound и Exp разобраны (нет поля sound — 1).
//
// Сообщение с exp (протокол 1.6, D-120): ts < exp ≤ ts + 26 ч (иначе range); окно ts одностороннее —
// stale только при ts позже часов + 5 мин; seq с LastSeq не сверяется (повтор служба отсекает по
// id, R-2); истёкшее (часы позже exp) здесь не отклоняется — состояние expired записывает служба
// (R-3). Без exp — правила 1.5.
func CheckNote(st State, s Signed, from string, now time.Time) (Note, []byte, string) {
	var n Note
	h, data, code := checkSigned(st, s, from, now, TypeNote, &n, func() bool { return n.ExpRaw != nil })
	if code == ErrCodeBadSig {
		return Note{}, data, code
	}
	if code != "" {
		return n, data, code
	}
	text, ok := NoteText(n.Text)
	sticker, okSticker := noteSticker(n.StickerRaw)
	sound, okSound := noteSound(n.SoundRaw)
	exp, okExp := noteExp(n.ExpRaw, h.TS)
	if !ok || !validShowSec(n.ShowSec) || !validNoteID(n.ID) || !okSticker || !okSound || !okExp {
		return n, data, ErrCodeRange
	}
	n.Text, n.Sticker, n.Sound, n.Exp = text, sticker, sound, exp
	if n.ExpRaw == nil && h.Seq <= st.LastSeq {
		return n, data, ErrCodeReplay
	}
	return n, data, ""
}

// noteExp — срок сообщения: нет поля — 0 (сообщение 1.5), иначе JSON-число записью целого без
// знака, дробной части и степени, ts < exp ≤ ts + MaxNoteHold.
func noteExp(raw json.RawMessage, ts int64) (int64, bool) {
	if raw == nil {
		return 0, true
	}
	exp, ok := rawUint(raw)
	return exp, ok && exp > 0 && exp > ts && exp <= ts+MaxNoteHold.Milliseconds()
}

// rawUint — поле как JSON-число записью неотрицательного целого (до 18 цифр, без ведущих нулей,
// дробной части и степени; строка, null — false).
func rawUint(raw json.RawMessage) (int64, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || len(t) > 18 || len(t) > 1 && t[0] == '0' {
		return 0, false
	}
	var n int64
	for _, c := range t {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int64(c-'0')
	}
	return n, true
}

// NoteText очищает текст сообщения: переводы строк \r\n и \r — \n, табуляция — пробел, прочие
// управляющие и неверные символы убраны, пробелы по краям обрезаны. false — пусто, длиннее
// MaxNoteRunes знаков или больше MaxNoteLines переводов строк.
func NoteText(raw string) (string, bool) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r == '\n':
			b.WriteRune(r)
		case r == '\t':
			b.WriteRune(' ')
		case unicode.IsControl(r) || r == unicode.ReplacementChar || unicode.Is(unicode.Cf, r) && r != '\u200d':
		default:
			b.WriteRune(r)
		}
	}
	text := strings.TrimSpace(b.String())
	n := len([]rune(text))
	return text, n >= 1 && n <= MaxNoteRunes && strings.Count(text, "\n") <= MaxNoteLines
}

// noteSticker — номер стикера: нет поля — "" (без стикера), иначе JSON-строка ровно из 3 цифр
// ASCII. Есть ли такой стикер в этой версии, решает страж.
func noteSticker(raw json.RawMessage) (string, bool) {
	if raw == nil {
		return "", true
	}
	var s string
	if t := bytes.TrimSpace(raw); len(t) == 0 || t[0] != '"' || json.Unmarshal(t, &s) != nil || len(s) != 3 {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return "", false
		}
	}
	return s, true
}

// noteSound — номер звука: нет поля — 1, иначе JSON-число записью целого 0…99 без знака, дробной
// части и степени (2.0, 1e0, -0, "2", null — неверный вид). Есть ли такой звук, решает страж.
func noteSound(raw json.RawMessage) (int, bool) {
	if raw == nil {
		return 1, true
	}
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || len(t) > 2 || len(t) == 2 && t[0] == '0' {
		return 0, false
	}
	n := 0
	for _, c := range t {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

// checkOp — вид полей команды по op (разделы 5б–5д), до seq; разобранные поля — в c. false — range.
// promo* и decide общие для всех детей: child 0 и delta нет. Пределы доп. времени (op extra)
// проверяет Host.ApplyCommand (общий путь с окном, R10).
func checkOp(c *Command) bool {
	switch c.Op {
	case "", OpExtra:
		return true
	case OpNoForbidden, OpBankClear, OpEndBreak:
		return c.Delta == 0
	case OpBreakSet:
		on := string(bytes.TrimSpace(c.OnRaw))
		c.On = on == "true"
		return c.Delta == 0 && (on == "true" || on == "false")
	case OpBankAdd:
		return c.Delta >= 1 && c.Delta <= MaxBankAdd
	case OpRulesGet:
		return c.Child > 0 && c.Delta == 0 && c.LimitsRaw == nil && c.LimitsVerRaw == nil && c.ForbidRaw == nil && c.ForbidVerRaw == nil
	case OpRulesSet:
		return c.Child > 0 && c.Delta == 0 && checkRules(c)
	}
	if c.Child != 0 || c.Delta != 0 {
		return false
	}
	var ok bool
	switch c.Op {
	case OpPromoList:
		return true
	case OpPromoCreate:
		raw, isStr := rawString(c.CodeRaw)
		if c.Code, ok = core.CheckNewPromoCode(raw); !isStr || !ok {
			return false
		}
		c.Min, ok = rawInt(c.MinRaw, MinPromoMin, MaxPromoMin)
		return ok
	case OpPromoGen:
		var okCount, okLen, okMin, isStr bool
		c.Count, okCount = rawInt(c.CountRaw, MinPromoCount, MaxPromoCount)
		c.Len, okLen = rawInt(c.LenRaw, MinPromoLen, MaxPromoLen)
		c.Min, okMin = rawInt(c.MinRaw, MinPromoMin, MaxPromoMin)
		c.Charset, isStr = rawString(c.CharsetRaw)
		known := c.Charset == CharsetDigits || c.Charset == CharsetLetters || c.Charset == CharsetMixed
		return okCount && okLen && okMin && isStr && known
	case OpPromoDelete:
		raw, isStr := rawString(c.CodeRaw)
		c.Code = strings.TrimSpace(raw)
		n := utf8.RuneCountInString(c.Code)
		return isStr && n >= 1 && n <= MaxDeleteCodeRunes
	case OpDecide:
		var isKey, isCat bool
		c.Key, isKey = rawString(c.KeyRaw)
		c.Cat, isCat = rawString(c.CatRaw)
		key, err := unb64(c.Key)
		known := c.Cat == CatGames || c.Cat == CatStudy || c.Cat == CatOther || c.Cat == CatBlocked
		return isKey && isCat && err == nil && len(key) == pendingKeyBytes && known
	}
	return false
}

// checkRules — вид частей rulesSet (раздел 5е): хотя бы одна часть; у каждой своя версия (непустая
// строка ≤ MaxRulesVerLen); limits — массив объектов RuleLimit, forbid — RuleInterval (неверный
// JSON-тип, null — false); weekday промежутка 1…7, у дня ≤ MaxForbidPerDay, всего ≤ MaxForbidTotal.
// Версия без своей части не мешает (часть не меняется). Числа минут и «7 дней» — правила окна, их
// проверяет служба (invalid).
func checkRules(c *Command) bool {
	c.HasLimits, c.HasForbid = c.LimitsRaw != nil, c.ForbidRaw != nil
	if !c.HasLimits && !c.HasForbid {
		return false
	}
	version := func(raw json.RawMessage) (string, bool) {
		v, ok := rawString(raw)
		return v, ok && v != "" && utf8.RuneCountInString(v) <= MaxRulesVerLen
	}
	if c.HasLimits {
		var okVer, okRows bool
		c.LimitsVer, okVer = version(c.LimitsVerRaw)
		c.Limits, okRows = parseRuleLimits(c.LimitsRaw)
		if !okVer || !okRows {
			return false
		}
	}
	if c.HasForbid {
		var okVer, okRows bool
		c.ForbidVer, okVer = version(c.ForbidVerRaw)
		c.Forbid, okRows = parseRuleIntervals(c.ForbidRaw)
		if !okVer || !okRows || len(c.Forbid) > MaxForbidTotal {
			return false
		}
		perDay := map[int]int{}
		for _, iv := range c.Forbid {
			perDay[iv.Weekday]++
			if iv.Weekday < 1 || iv.Weekday > 7 || perDay[iv.Weekday] > MaxForbidPerDay {
				return false
			}
		}
	}
	return true
}

// rawObjects — поле как JSON-массив объектов (каждый — поля как есть); не массив, null, элемент не
// объект — false. Пустой массив — [] (не nil).
func rawObjects(raw json.RawMessage) ([]map[string]json.RawMessage, bool) {
	t := bytes.TrimSpace(raw)
	var rows []json.RawMessage
	if len(t) == 0 || t[0] != '[' || json.Unmarshal(t, &rows) != nil {
		return nil, false
	}
	out := make([]map[string]json.RawMessage, 0, len(rows))
	for _, r := range rows {
		var m map[string]json.RawMessage
		if !isObject(r) || json.Unmarshal(r, &m) != nil {
			return nil, false
		}
		out = append(out, m)
	}
	return out, true
}

// ruleFields — разбор полей объекта по именам: целые — rawInt, флаги — rawBool; поля нет — ноль
// (кроме required). false — неверный вид хотя бы одного поля.
func ruleFields(m map[string]json.RawMessage, ints map[string]*int, bools map[string]*bool, required string) bool {
	if _, ok := m[required]; !ok {
		return false
	}
	for name, dst := range ints {
		if raw, ok := m[name]; ok {
			n, okN := rawInt(raw, -maxRuleInt, maxRuleInt)
			if !okN {
				return false
			}
			*dst = n
		}
	}
	for name, dst := range bools {
		if raw, ok := m[name]; ok {
			b, okB := rawBool(raw)
			if !okB {
				return false
			}
			*dst = b
		}
	}
	return true
}

// parseRuleLimits — limits rulesSet (5е): массив объектов RuleLimit с weekday. Нет ключа
// videoUnlimited — видео без отдельного лимита, как ipc.WeekdayLimit окна (S-3); остальные флаги без
// ключа — false, тоже как окно.
func parseRuleLimits(raw json.RawMessage) ([]RuleLimit, bool) {
	rows, ok := rawObjects(raw)
	if !ok {
		return nil, false
	}
	out := make([]RuleLimit, len(rows))
	for i, m := range rows {
		l := &out[i]
		l.VideoUnlimited = true
		if !ruleFields(m, map[string]*int{"weekday": &l.Weekday, "totalMin": &l.TotalMin, "gamesMin": &l.GamesMin, "videoMin": &l.VideoMin},
			map[string]*bool{"unlimited": &l.Unlimited, "gamesUnlimited": &l.GamesUnlimited, "videoUnlimited": &l.VideoUnlimited}, "weekday") {
			return nil, false
		}
	}
	return out, true
}

// parseRuleIntervals — forbid rulesSet (5е): массив объектов RuleInterval с weekday.
func parseRuleIntervals(raw json.RawMessage) ([]RuleInterval, bool) {
	rows, ok := rawObjects(raw)
	if !ok {
		return nil, false
	}
	out := make([]RuleInterval, len(rows))
	for i, m := range rows {
		iv := &out[i]
		if !ruleFields(m, map[string]*int{"weekday": &iv.Weekday, "startMin": &iv.StartMin, "endMin": &iv.EndMin}, nil, "weekday") {
			return nil, false
		}
	}
	return out, true
}

// rawBool — поле как JSON true или false (строка, число, null — false).
func rawBool(raw json.RawMessage) (bool, bool) {
	switch string(bytes.TrimSpace(raw)) {
	case "true":
		return true, true
	case "false":
		return false, true
	}
	return false, false
}

// rawString — поле как JSON-строка (нет поля, null, число, массив — false).
func rawString(raw json.RawMessage) (string, bool) {
	t := bytes.TrimSpace(raw)
	var s string
	if len(t) == 0 || t[0] != '"' || json.Unmarshal(t, &s) != nil {
		return "", false
	}
	return s, true
}

// rawInt — поле как JSON-число записью целого lo…hi без дробной части и степени (30.0, 3e1, "30",
// null, нет поля — false). Знак минус допустим (вне пределов отсеет сравнение).
func rawInt(raw json.RawMessage, lo, hi int) (int, bool) {
	t := bytes.TrimSpace(raw)
	digits := t
	if len(digits) > 0 && digits[0] == '-' {
		digits = digits[1:]
	}
	if len(digits) == 0 || len(digits) > 9 || len(digits) > 1 && digits[0] == '0' {
		return 0, false
	}
	n := 0
	for _, c := range digits {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	if len(t) != len(digits) {
		n = -n
	}
	return n, n >= lo && n <= hi
}

// PendingKey — id строки pending (раздел 5д): base64url без «=» первых 16 байт SHA-256 от UTF-8
// пути (ключа решения службы). Путь в отчёте урезан, решение идёт по ключу.
func PendingKey(path string) string {
	sum := sha256.Sum256([]byte(path))
	return b64(sum[:pendingKeyBytes])
}

// ClipPath — путь для отчёта: не длиннее MaxPathRunes знаков; длиннее — первые 40 знаков, «…» и
// последние 79 (имя файла видно, PL-26). Режется по знакам, не по байтам.
func ClipPath(p string) string {
	r := []rune(p)
	if len(r) <= MaxPathRunes {
		return p
	}
	const head = 40
	tail := MaxPathRunes - head - 1
	return string(r[:head]) + "…" + string(r[len(r)-tail:])
}

func validShowSec(s int) bool { return s == 0 || s == 10 || s == 30 || s == 60 }

// validNoteID — id сообщения: 1…64 знака base64url (телефон шлёт 16 случайных байтов).
func validNoteID(id string) bool {
	if id == "" || len(id) > maxNoteIDLen {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}
