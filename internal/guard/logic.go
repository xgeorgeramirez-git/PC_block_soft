package guard

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"pcblock/internal/core"
	"pcblock/internal/ipc"
	"pcblock/internal/systray"
)

// Сроки стража. Все моменты, которые получает Model, это реальные часы (Ruling 4):
// ускорение учёта в тестовом режиме их не касается.
const (
	offlineAfter = 10 * time.Second // нет ответа службы дольше этого срока: экран снят (Ruling 15, NFR-10)
	boardLife    = 5 * time.Second  // плашка-табло за 30, 15 и 5 мин закрывается сама (FR-9, D-55)
	addedLife    = 5 * time.Second  // плашка «Добавлено N минут» (ТЗ 8.2.2 п.4)
	// blockedLife, decidedLife — срок плашки о закрытой программе, если служба его не задала
	// (BlockedPlate.ShowS = 0): 8 с, у плашки о решении родителя 10 с (FR-13, 8.2.4).
	blockedLife = 8 * time.Second
	decidedLife = 10 * time.Second
	// plateBonusMin — сколько минут берёт «Взять из копилки» на плашке 1 мин: 30 или весь
	// остаток, если его меньше (как на панели значка, RM3-5).
	plateBonusMin = 30
	// staleGrace — сколько после момента события (запретные часы, конец паузы) ждать экрана
	// блокировки: не пришёл, значит событие отменено или отодвинулось, плашка 1 мин снимается.
	staleGrace = 10 * time.Second

	// autoSwitchAfter — через сколько после появления экрана блокировки без родительского
	// пароля сама выполняется «Смена пользователя» (ТЗ 8.2.3 п.10, D-40).
	autoSwitchAfter = 15 * time.Minute
)

// EvGuardOffline — событие журнала «страж был без связи со службой»; пишется после
// восстановления связи, Details["seconds"] — длительность в секундах (Ruling 15).
const EvGuardOffline = "guard_offline"

// Event — событие журнала, формат ядра (ТЗ 4, R22): момент добавляет служба.
type Event = core.Event

// Button — кнопка, которую рисует окно стража и которую можно нажать (Press).
// Нулевое значение не кнопка: нажатие ButtonNone ничего не делает.
type Button int

// Кнопки экрана блокировки, его панелей и плашки.
const (
	ButtonNone            Button = iota
	ButtonParentPassword         // «Пароль родителя» на экране
	ButtonLogoff                 // «Выйти из учётной записи» на экране
	ButtonSubmitPassword         // «Продолжить» на панели пароля (Enter)
	ButtonCancel                 // «Отмена» на любой панели
	ButtonAdd15                  // «+15»
	ButtonAdd30                  // «+30»
	ButtonAdd60                  // «+60»
	ButtonOpenSettings           // «Открыть настройки»
	ButtonClearBlock             // «Снять блокировку» (блокировка за обход)
	ButtonConfirmLogoff          // «Выйти» в подтверждении выхода
	ButtonShutdown               // «Выключить компьютер» на экране
	ButtonConfirmShutdown        // «Выключить» в подтверждении выключения
	ButtonSwitchUser             // «Смена пользователя» на экране
	ButtonWarningClose           // крестик «Закрыть» на плашке-табло предупреждения (FR-9)
	ButtonAskMore                // «Попросить ещё» на экране (FR-10): открывает панель пароля
	ButtonSpendBonus             // «Взять из копилки» на экране (FR-11): без пароля
	ButtonPromo                  // «Ввести промокод» на экране (FR-35, R26): открывает поле кода
	ButtonSubmitPromo            // «Применить» на панели промокода (Enter)
	ButtonAskNow                 // «Попросить сейчас» на плашке «ждёт разрешения» (RM3-4)
	ButtonPlateClose             // крестик «Закрыть» на плашке о закрытой программе (FR-13)
	ButtonPlateSpendBonus        // «Взять из копилки» на плашке 1 мин (RM3-5, FR-11): без пароля
	ButtonPlateAskMore           // «Попросить ещё» на плашке 1 мин (RM3-5): открывает «Мою статистику»
	ButtonEndBreak               // «Закончить перерыв» после пароля на экране перерыва (R27)
	ButtonNoteOK                 // «Понял» на плашке «Сообщение от родителя» (FR-41)
	ButtonPostpone               // «Перенести на N мин» на экране перерыва (FB-54): без пароля
	ButtonPlatePostpone          // «Перенести на N мин» на плашке «ПОРА ОТДОХНУТЬ» (FB-54): без пароля
)

// Panel — панель поверх экрана блокировки; одновременно открыта одна.
type Panel int

// Панели.
const (
	PanelNone            Panel = iota // видны только кнопки экрана
	PanelPassword                     // поле пароля родителя
	PanelParentChoices                // выбор действия после верного пароля
	PanelConfirmLogoff                // «Несохранённые документы закроются. Выйти?»
	PanelConfirmShutdown              // «Несохранённые документы закроются. Выключить компьютер?»
	PanelPromo                        // поле промокода (FR-35, R26): текст виден, без пароля
)

// ActionKind — что окну стража делать после нажатия: исполняет окно (T10b) через службу.
type ActionKind int

// Действия.
const (
	ActNone          ActionKind = iota // ничего, модель сама обновила вид
	ActCheckPassword                   // отправить Password службе на проверку, ответ вернуть в OnPasswordResult
	ActAddExtra                        // попросить службу добавить Minutes минут, подтверждение вернуть в OnExtraAdded
	ActClearBlock                      // попросить службу снять блокировку за обход
	ActOpenSettings                    // попросить службу открыть окно родителя с родительской сессией
	ActLogoff                          // попросить службу выйти из учётной записи (WTSLogoffSession)
	ActShutdown                        // попросить службу выключить компьютер
	ActSwitchUser                      // попросить службу отключить сеанс без завершения: экран выбора пользователя Windows
	ActSpendBonus                      // попросить службу взять Minutes минут из копилки (FR-11, без пароля)
	ActRedeemPromo                     // отправить службе промокод Code, ответ вернуть в OnPromoResult (R26)
	ActOpenPrograms                    // попросить службу открыть окно родителя на «Программах» (RM3-4)
	ActOpenMyStats                     // попросить службу открыть «Мою статистику» (RM3-5, как значок)
	ActEndBreak                        // попросить службу закончить перерыв на отдых (R27, после пароля)
	ActPostpone                        // попросить службу перенести перерыв (FB-54, без пароля)
)

// Action — результат нажатия. Пароль есть только у ActCheckPassword и только в этом
// значении: модель его не хранит.
type Action struct {
	Kind     ActionKind
	Password string
	Minutes  int
	Code     string // промокод как набран (ActRedeemPromo); нормализует служба (R26)
	// Plate: нажата кнопка плашки, а не экрана блокировки; отказ службы показывается плашкой
	// (под экраном блокировки ответ стоит под заголовком экрана).
	Plate bool
	// Path — путь программы плашки «Попросить сейчас» (ActOpenPrograms): служба помнит его, и решение
	// родителя в окне этого сеанса идёт без плашки решения (8.2.4 п. 2, D-114).
	Path string
}

// PromoResult — ответ службы на промокод (R26): принят с Minutes минутами или отказ с текстом
// («Код не подходит»). BadCode: служба отказала по полю кода (ipc.FieldCode) — код неверный,
// несуществующий или использованный: ребёнку стикер и надпись неудачи (RM5b-10), а не текст службы.
type PromoResult struct {
	OK      bool
	Minutes int
	Error   string
	BadCode bool
}

// PromoStickerView — ответ ребёнку на промокод (R26, D-83…D-85): стикер Sticker с надписью Text.
// OK — удача: стикер стоит вместо панели поля; неудача — над полем. Frame — кадр в момент вида:
// кадры идут StickerFPS в секунду от Started по кругу (Frames в круге). Still — анимации Windows
// выключены: стикер стоит на последнем кадре. Окно между видами считает кадр само (StickerFrame) и
// перерисовывает только стикер.
type PromoStickerView struct {
	Sticker, Text string
	OK            bool
	Started       time.Time
	Frame         int
	Frames        int
	Still         bool
}

// promoIdleClose — сколько панель промокода ждёт без нажатий (ввод в поле, кнопки панели), прежде чем
// закрыться самой (R26, D-85). Столько же без нажатий стоит ответ удачи на экране, который остался
// после верного кода (запретный интервал).
const promoIdleClose = 60 * time.Second

// StickerFrame — кадр стикера p в момент now (для окна: кадр меняется чаще, чем приходит вид).
func StickerFrame(p *PromoStickerView, now time.Time) int {
	if p == nil {
		return 0
	}
	return stickerFrameAt(p.Started, now, p.Frames, p.Still)
}

// StickerRoundEnded: стикер удачи прошёл свой круг — экран пора сверить с моделью, не дожидаясь
// обычного тика (иначе стикер успевает начать второй круг перед тем, как экран исчезнет).
func StickerRoundEnded(p *PromoStickerView, now time.Time) bool {
	return p != nil && p.OK && !now.Before(p.Started.Add(stickerDuration(p.Frames)))
}

// ButtonView — кнопка для рисования.
type ButtonView struct {
	Button  Button
	Label   string
	Main    bool   // главная: Enter нажимает её (ТЗ 8.0 п.8); вид — по кнопке (lockview.go)
	Enabled bool   // недоступная кнопка рисуется серой и всегда с Hint
	Hint    string // почему кнопка недоступна и когда станет доступна (ТЗ 8.0 п.5, L-17)
}

// WarningView — плашка справа внизу без перехвата фокуса.
type WarningView struct {
	// ID растёт с каждой новой плашкой и не меняется, пока плашка та же (обновляются только
	// цифры): окно играет звук, когда ID сменился и Sound = true (SoundDue).
	ID int
	// Kind — вид плашки: ipc.PlateBoard, PlateOneMinute, PlateAdded, PlateNotice или
	// ipc.Blocked* у плашки о закрытой программе (FR-13); то же уходит в GuardState.PlateKind.
	Kind      string
	Threshold int // порог в минутах; 0 у «Добавлено N минут» и плашек о программах
	// Text — что закончится: строка под плитками табло («Через 5 минут время закончится.
	// Сохрани игру») или полный текст плашки 1 мин с отсчётом («Осталась 1 минута: 0:59»).
	Text string
	// Countdown — отсчёт плашки 1 мин отдельно, м:сс; пусто у других плашек.
	Countdown string
	// Board — табло за 30, 15 и 5 мин тем же кодом, что у значка (D-55, R-2): плитки до события,
	// цвет статуса, строка Text под плитками (Board.Line); nil у плашки 1 мин и «Добавлено».
	Board *systray.CountdownView
	Sound bool // в момент показа играет звук заказчика: на всех порогах (D-55)
	// Buttons — кнопки плашки; не nil. Табло: крестик «Закрыть». Плашка 1 мин: «Взять из копилки»
	// (если есть баланс и копилка поможет) и «Попросить ещё», крестика нет (D-55). Плашка о
	// программе: «Попросить сейчас» (только «ждёт разрешения» с CanAsk) и крестик. «Добавлено»: крестик.
	Buttons []ButtonView
	// Плашка «Игрового лобби» про программы и сайты (ТЗ 8.2.4, 8.2.5, D-111): Title — заголовок,
	// Allowed — родитель разрешил, Sticker — стикер (PlaqueStyleOf; "" — прежняя плашка). Кадры стикера
	// идут StickerFPS в секунду от Started по кругу (Frames в круге); Still — анимации Windows выключены,
	// стоит первый кадр (PL-89).
	Title   string
	Allowed bool
	Sticker string
	Frames  int
	Started time.Time
	Still   bool
	// Короткие плашки, плашка 1 мин и табло тоже «Игровое лобби» (ТЗ 8.0 п. 1, 8.2.2, D-127, D-131; lobby.go):
	// Title — заголовок («Добавлено 30 минут», «Осталась 1 минута», «ОСТАЛОСЬ НА ИГРЫ»), Sub — строка под
	// ним («Осталось 1 ч 25 мин»; «» — без строки), Hint — подсказка под кнопками плашки 1 мин, Tag —
	// значок раздела табло (TagGame, TagVideo, TagNight), Accent — цвет заголовка (0 — по виду). Text
	// остаётся прежним: его видит GuardState.Plate.
	Sub    string
	Hint   string
	Tag    string
	Accent uint32
}

// SoundDue: окну пора сыграть звук для плашки w, если до этого звук играл для плашки lastID.
// Звук один раз на каждую новую плашку предупреждения: не при обновлении цифр, не на
// «Добавлено N минут» (D-55, класс A).
func SoundDue(lastID int, w *WarningView) bool {
	return w != nil && w.Sound && w.ID != lastID
}

// Incoming — предупреждение службы для модели (ipc.GuardWarning): порог, текст, вид события
// и секунды до него в момент срабатывания.
type Incoming struct {
	Threshold int
	Text      string
	Event     string // ipc.WarnEvent*; пусто — лимит
	EventS    int
}

// IncomingOf переводит предупреждения службы для модели.
func IncomingOf(ws []ipc.GuardWarning) []Incoming {
	out := make([]Incoming, 0, len(ws))
	for _, w := range ws {
		out = append(out, Incoming{Threshold: w.Threshold, Text: w.Text, Event: w.Event, EventS: w.EventS})
	}
	return out
}

// View — что показать сейчас. Окно стража только рисует его и сообщает нажатия.
// Срезы никогда не nil (в JSON не уходит null).
type View struct {
	LockShown bool          // экран блокировки показан
	LockKind  core.LockKind // вид экрана: время вышло, запретные часы, обход, перерыв (вид экрана, lockview.go)
	Lock      LockView      // тексты экрана
	// Buttons — кнопки экрана; пока открыта панель — только три выхода (R-9, ТЗ 8.2.3 п. 3: выходы доступны
	// всегда). Tab: поле, кнопки панели (Choices), потом выходы.
	Buttons []ButtonView

	Panel     Panel
	PanelText string // вопрос подтверждения выхода или выключения; в остальных панелях пусто
	// PanelTitle — заголовок панели: «Что сделать?» у выбора после пароля; в остальных панелях пусто.
	PanelTitle string
	// Choices — кнопки открытой панели сверху вниз (для PanelNone пусто): на панели пароля
	// «Продолжить» и «Отмена», после пароля выбор действия, в подтверждении «Выйти» или «Выключить» и «Отмена».
	Choices []ButtonView

	PasswordEnabled bool // поле ввода (пароль или промокод) доступно
	// FieldPlain: поле показывает набранное как есть (промокод); иначе точками (пароль).
	FieldPlain bool
	// FieldLabel — подпись над полем: «Пароль родителя» или «Промокод» (без подписи неясно,
	// что вводить, B-12).
	FieldLabel        string
	PasswordError     string // ошибка у поля («Введите пароль», «Неверный пароль…», пауза)
	PasswordCountdown string // м:сс до конца паузы, пока поле недоступно
	// PasswordClearSeq растёт каждый раз, когда поле пароля надо очистить (панель
	// открыта, ответ службы, «Отмена»): окно очищает поле при смене значения.
	PasswordClearSeq int

	Warning *WarningView // плашка предупреждения; nil, если плашки нет

	// Rest — экран перерыва на отдых (8.2.3 п.12): таймер и сообщение родителя; nil у других экранов.
	Rest *RestView

	// Promo — стикер и надпись ответа на промокод (R26); nil — ответа нет.
	Promo *PromoStickerView

	// Note — плашка «Сообщение от родителя» (FR-41): и без экрана блокировки, и поверх него; nil — нет.
	Note *NoteView

	// SuppressKeys: глушить Win, Alt+Tab, Alt+Esc, Esc, Alt+F4, Ctrl+Esc, Ctrl+Shift+Esc;
	// истина только пока показан экран блокировки. Нажатия не записываются (R23).
	SuppressKeys bool
}

// PasswordResult — ответ службы на проверку пароля родителя (R19).
type PasswordResult struct {
	OK           bool
	AttemptsLeft int       // сколько неверных попыток осталось до паузы
	BlockedUntil time.Time // конец паузы после серии неверных попыток; нулевое значение: паузы нет
}

// Тексты кнопок и сообщений (ТЗ 8.2.2, 8.2.3; ребёнку на «ты», родителю на «вы», без тире).
const (
	textParentPassword   = "Пароль родителя"
	textLogoff           = "Выйти из учётной записи"
	textShutdown         = "Выключить компьютер"
	textSwitchUser       = "Смена пользователя"
	textSubmit           = "Продолжить"
	textCancel           = "Отмена"
	textOpenSettings     = "Открыть настройки"
	textClearBlock       = "Снять блокировку"
	textAskMore          = "Попросить ещё"
	textConfirmLogoff    = "Выйти"
	textConfirmShutdown  = "Выключить"
	textWarningClose     = "Закрыть"
	textLogoffQuestion   = "Несохранённые документы закроются. Выйти?"
	textShutdownQuestion = "Несохранённые документы закроются. Выключить компьютер?"
	textEnterPassword    = "Введите пароль"
	textWarn30           = "Через 30 минут время на сегодня закончится"
	textWarn15           = "Через 15 минут время на сегодня закончится"
	textWarn5            = "Через 5 минут время закончится. Сохрани игру"
	textWarn1            = "Осталась 1 минута"
	textChildAskParent   = "Попроси родителя, если нужно больше времени"
	textPromo            = "Ввести промокод"
	textSubmitPromo      = "Применить"
	textPromoLabel       = "Промокод"
	textEnterCode        = "Введи код"
	textAskNow           = "Попросить сейчас"
	textGamesBoardTitle  = "ОСТАЛОСЬ НА ИГРЫ:"
	textGames30          = "Через 30 минут время на игры закончится"
	textGames15          = "Через 15 минут время на игры закончится"
	textGames5           = "Сохрани игру: через 5 минут время на игры закончится"
	textGames1           = "Осталась 1 минута на игры"
	textVideoBoardTitle  = "ОСТАЛОСЬ НА ВИДЕО:"
	textVideo30          = "Через 30 минут время на видео и соцсети закончится"
	textVideo15          = "Через 15 минут время на видео и соцсети закончится"
	textVideo5           = "Через 5 минут время на видео и соцсети закончится"
	textVideo1           = "Осталась 1 минута на видео и соцсети"
	textPlateFailed      = "Не получилось. Попробуй ещё раз"

	// Заголовки и строки плашек и табло «Игрового лобби» (8.0 п. 1, 8.2.2 п. 1, 4, 5, 7).
	textBoardTime        = "ОСТАЛОСЬ ВРЕМЕНИ"
	textBoardTimeUp      = "ВРЕМЯ ВЫШЛО"
	textBoardGames       = "ОСТАЛОСЬ НА ИГРЫ"
	textBoardVideo       = "ОСТАЛОСЬ НА ВИДЕО"
	textBoardForbidden   = "ДО ЗАПРЕТНЫХ ЧАСОВ"
	textBoardPause       = "ДО КОНЦА ПАУЗЫ"
	textForbidden1       = "Через минуту запретные часы"
	textPause1           = "Через минуту закончится пауза"
	textSaveGame         = "Сохрани игру."
	textFailedTitle      = "Не получилось"
	textTryAgain         = "Попробуй ещё раз."
	textNoForbiddenTitle = "Запретные часы сегодня не действуют"
	textNoForbiddenSub   = "Родитель снял запрет на сегодня"
	textExtraCleared     = "Доп. время убрано"
	textPauseEnded       = "Пауза закончилась"
	textPausedUntil      = "Ограничения не действуют до "
	textLeftPrefix       = "Осталось "
	textChoicesTitle     = "Что сделать?" // заголовок панели выбора после пароля (макет 0.8.8)
)

// isExitButton — кнопка выхода экрана блокировки (не даёт доступа ко времени): выход из
// учётной записи, выключение, смена пользователя. Отделяется отступом от кнопок доступа (B-10).
func isExitButton(b Button) bool {
	return b == ButtonLogoff || b == ButtonShutdown || b == ButtonSwitchUser
}

// spendBonusLabel — «Взять из копилки (45 мин)» (ТЗ 8.2.3 п.3).
func spendBonusLabel(balance int) string {
	return "Взять из копилки (" + core.FormatLimit(balance) + ")"
}

// bonusForbiddenHint — пояснение, почему «Взять из копилки» недоступна в запретный интервал
// (L-17): «Из копилки можно взять с 07:00». until — строка «Можно снова: завтра в 07:00».
func bonusForbiddenHint(until string) string {
	if i := indexClock(until); i >= 0 {
		return "Из копилки можно взять с " + until[i:]
	}
	return "Из копилки можно взять, когда закончатся запретные часы"
}

// indexClock возвращает позицию первого «ЧЧ:ММ» в строке или -1.
func indexClock(s string) int {
	for i := 0; i+5 <= len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' && s[i+1] >= '0' && s[i+1] <= '9' && s[i+2] == ':' &&
			s[i+3] >= '0' && s[i+3] <= '9' && s[i+4] >= '0' && s[i+4] <= '9' {
			return i
		}
	}
	return -1
}

// warnThresholds — пороги R9, по которым бывают плашки, в минутах: те же, что у ядра (D-54).
var warnThresholds = core.WarnThresholds

type plateKind int

const (
	plateThreshold plateKind = iota // предупреждение за 30/15/5/1 минут
	plateAdded                      // «Добавлено N минут»
	plateBlocked                    // о закрытой программе (FR-13) или короткое сообщение стража
	plateRest                       // «ПОРА ОТДОХНУТЬ» (R27): табло до начала перерыва, 5 с и крестик
)

// plate — плашка в состоянии модели.
type plate struct {
	id        int
	kind      plateKind
	threshold int    // минуты порога (plateThreshold)
	text      string // текст службы: что закончится
	event     string // ipc.WarnEvent*
	deadline  time.Time
	minutes   int // добавленные минуты (plateAdded)
	shownAt   time.Time

	// plateBlocked: вид (ipc.Blocked* или ipc.PlateNotice), путь программы, кнопка «Попросить
	// сейчас» и срок показа.
	blockedKind string
	title       string // заголовок плашки «Игрового лобби» (ТЗ 8.2.4); «» — без заголовка
	allowed     bool   // у решения родителя: разрешил
	path        string
	canAsk      bool
	showFor     time.Duration
	notice      string // вид короткого сообщения (ipc.PlateNotice): ipc.Notice*, noticeFailed; «» — нейтральный
}

// life — срок плашки; 0 — без срока: плашка 1 мин держится, пока её не сменит экран блокировки
// или «Добавлено N минут» (FR-9).
func (p *plate) life() time.Duration {
	switch {
	case p.kind == plateBlocked:
		return p.showFor
	case p.kind == plateAdded:
		return addedLife
	case p.kind == plateRest:
		if p.showFor > 0 {
			return p.showFor // есть «Перенести»: ребёнку нужно время нажать
		}
		return boardLife
	case p.threshold == 1:
		return 0
	}
	return boardLife
}

func (p *plate) expired(now time.Time) bool {
	l := p.life()
	return l > 0 && !now.Before(p.shownAt.Add(l))
}

// byClock: секунды до события идут по настоящим часам (запретные часы, конец паузы); для
// лимита и игр они берутся из остатка службы, который стоит, когда время не считается (R2).
func byClock(event string) bool {
	return event == ipc.WarnEventForbidden || event == ipc.WarnEventPause || event == ipc.WarnEventRest
}

// lastWarn — последний показанный порог: служба могла прислать его повторно (класс A).
type lastWarn struct {
	thr      int
	event    string
	deadline time.Time
}

// Model — состояние стража без Windows: что показать по решениям службы, нажатиям и
// реальному времени. Безопасна для вызова из нескольких горутин (опрос службы и окно).
type Model struct {
	mu sync.Mutex

	hasDec bool          // хотя бы одно решение получено
	lastOK time.Time     // момент последнего успешного ответа службы
	dec    core.Decision // последнее решение
	hidden bool          // идёт родительская сессия (Ruling 19)

	wasShown  bool          // экран был показан после прошлого решения
	shownKind core.LockKind // вид блокировки, которая показана

	// autoDue — когда выполнить автоматическую смену пользователя. Имеет смысл, пока экран
	// показан (wasShown): с новым появлением экрана срок ставится заново. Двигают его только
	// появление экрана, верный пароль родителя и сама смена (на switchAfter вперёд); действия
	// ребёнка не двигают.
	autoDue   time.Time
	autoAfter time.Duration // срок автосмены, заданный тестовым режимом; 0: autoSwitchAfter

	panel        Panel
	pwdErr       string    // ошибка у поля, кроме паузы
	promoErr     string    // ошибка у поля промокода («Код не подходит», «Введи код»)
	blockedUntil time.Time // конец паузы пароля; нулевое значение: паузы нет
	clearSeq     int

	warn     *plate
	blocked  *plate // плашка о закрытой программе или сообщение стража; видна та из двух, что новее
	plateSeq int
	last     lastWarn // последний показанный порог; пусто, когда событие отодвинулось
	speed    int      // ускорение часов ядра в тестовом режиме (секунды до события по часам), иначе 1

	lastRest     time.Time // начало перерыва по последней плашке «ПОРА ОТДОХНУТЬ» (повтор — та же плашка)
	restDeadline time.Time // конец перерыва по настоящим часам для таймера экрана перерыва
	restStarted  time.Time // начало показа перерыва: от него идут кадры стикера (RestView.Started)
	restWait     *restWait // плашка отдыха ждёт, пока закроется более важная (Ruling FB14-9)
	restSticker  string    // номер стикера перерыва из статуса службы (SetRestSticker, D-134)

	// Ответ на промокод (R26, D-83…D-85): стикер и надпись. Удача держит экран один круг стикера,
	// даже если служба уже сняла блокировку (lockDec — тексты последнего показанного экрана).
	promo  *promoShow
	picker *stickerPicker
	// promoTouch — последнее нажатие на панели промокода (открытие, ввод в поле, кнопки) или ответ удачи:
	// от него идёт срок promoIdleClose. Нулевое значение — отсчёта нет.
	promoTouch time.Time
	still      bool          // анимации Windows выключены: стикер стоит на последнем кадре
	lockDec    core.Decision // последнее решение с экраном блокировки

	// Сообщения с телефона (FR-41, note.go): очередь, показанное, помнящиеся id и события службе.
	noteQ      []*noteItem
	note       *noteItem
	noteSeen   []string
	noteSeq    int
	noteEvents []ipc.GuardEvent

	events []Event
}

// promoShow — показанный ответ на промокод.
type promoShow struct {
	pick    StickerPick
	started time.Time
	frames  int
	ready   bool // кадры разобраны, показ начат заново с первого кадра (PromoReady)
}

// end — конец первого круга стикера.
func (p *promoShow) end() time.Time { return p.started.Add(stickerDuration(p.frames)) }

// NewModel создаёт модель без решений: пока служба не ответила, ничего не показывается.
func NewModel() *Model {
	return &Model{events: []Event{}, speed: 1, picker: newStickerPicker(nil)}
}

// SetAnimations: анимации Windows включены (SPI_GETCLIENTAREAANIMATION). Выключены — стикер
// промокода показывается без движения, сразу последним кадром (R26).
func (m *Model) SetAnimations(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.still = !on
}

// SetClockSpeed задаёт ускорение часов ядра (только тестовый режим): секунды до запретных часов
// и конца паузы на табло идут в том же темпе, что учёт. Меньше 1 — обычный темп.
func (m *Model) SetClockSpeed(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if n < 1 {
		n = 1
	}
	m.speed = n
}

// offlineAt: успешного ответа службы нет дольше offlineAfter. Ровно offlineAfter ещё
// не обрыв. Чистая функция времени, без состояния: обрыв виден и без Tick.
func (m *Model) offlineAt(now time.Time) bool {
	return m.hasDec && now.Sub(m.lastOK) > offlineAfter
}

// lockActive: по последнему решению экран блокировки положен (связь не учитывается).
func (m *Model) lockActive() bool {
	return m.hasDec && !m.hidden && m.dec.Lock != core.LockNone
}

// promoHeld: идёт показ удачи промокода — экран держится один круг стикера, даже если решение
// службы уже без блокировки (8.2.3 п.3).
func (m *Model) promoHeld(now time.Time) bool {
	return m.promo != nil && m.promo.pick.OK && now.Before(m.promo.end())
}

// promoIdle: срок без нажатий вышел (R26, D-85) — панель промокода закрывается сама, ответ убирается.
// Чистая функция времени: вид показывает закрытие и до advance.
func (m *Model) promoIdle(now time.Time) bool {
	if m.promoTouch.IsZero() || now.Sub(m.promoTouch) < promoIdleClose {
		return false
	}
	return m.panel == PanelPromo || m.promo != nil
}

// closePromo закрывает панель промокода: обычный экран с кнопками, без ответа; поле очищается.
func (m *Model) closePromo() {
	if m.panel == PanelPromo {
		m.panel = PanelNone
		m.clearSeq++
	}
	m.promoErr = ""
	m.promo = nil
	m.promoTouch = time.Time{}
}

// screenShown: экран блокировки виден сейчас.
func (m *Model) screenShown(now time.Time) bool {
	return (m.lockActive() || m.promoHeld(now)) && !m.offlineAt(now)
}

// paused: пароль в паузе (R19).
func (m *Model) paused(now time.Time) bool {
	return now.Before(m.blockedUntil)
}

// resetPanels закрывает панели и убирает ошибку поля. Паузу пароля не трогает:
// её назначила служба, она действует, пока не истечёт.
func (m *Model) resetPanels() {
	m.panel = PanelNone
	m.pwdErr = ""
	m.promoErr = ""
	m.promo = nil
	m.promoTouch = time.Time{}
}

// resetUI сбрасывает всё, что относится к показанному: панели, паузу, плашку. Вызывается,
// когда экран и плашки скрыты (обрыв связи, родительская сессия): вернуться они должны
// по свежему решению, а не по старому состоянию.
func (m *Model) resetUI() {
	m.resetPanels()
	m.blockedUntil = time.Time{}
	m.warn = nil
	m.blocked = nil
	m.restWait = nil
	m.wasShown = false
}

// switchAfter возвращает срок автосмены: заданный тестовым режимом или 15 минут.
func (m *Model) switchAfter() time.Duration {
	if m.autoAfter > 0 {
		return m.autoAfter
	}
	return autoSwitchAfter
}

// SetAutoSwitchAfter сокращает срок автосмены пользователя (только тестовый режим: приёмка не
// ждёт 15 минут настоящих часов). Ноль, отрицательное значение и срок длиннее 15 минут не
// принимаются: срок остаётся обычным.
func (m *Model) SetAutoSwitchAfter(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d <= 0 || d > autoSwitchAfter {
		d = 0
	}
	m.autoAfter = d
}

// advance приводит состояние к моменту now: обрыв связи, срок плашки, конец паузы.
// Вызывается каждым изменяющим методом; View его не вызывает и состояния не меняет.
func (m *Model) advance(now time.Time) {
	m.noteClock(now) // до обрыва: время на экране считается по связи на этом отрезке
	if m.offlineAt(now) {
		m.resetUI()
		return
	}
	if m.warn != nil && m.warn.expired(now) {
		m.warn = nil
	}
	if m.hasDec && !m.hidden && m.dec.Lock == core.LockNone {
		m.flushRest(now) // более важная плашка закрылась сама: показать ждущую плашку отдыха
	}
	if m.blocked != nil && m.blocked.expired(now) {
		m.blocked = nil
	}
	if !m.blockedUntil.IsZero() && !now.Before(m.blockedUntil) {
		m.blockedUntil = time.Time{}
		m.pwdErr = ""
	}
	if m.promoIdle(now) {
		m.closePromo()
	}
	m.advanceNotes(now)
}

// OnDecision принимает успешный ответ службы: решение, признак родительской сессии
// (hideForParent, Ruling 19) и пороги, о которых служба сообщила впервые; все про лимит
// (короткая запись для тестов, служба присылает OnWarnings).
func (m *Model) OnDecision(now time.Time, d core.Decision, hideForParent bool, newWarnings []int) {
	in := make([]Incoming, 0, len(newWarnings))
	for _, t := range newWarnings {
		in = append(in, Incoming{Threshold: t, Event: ipc.WarnEventLimit, EventS: t * 60})
	}
	m.OnWarnings(now, d, hideForParent, in)
}

// OnWarnings — OnDecision с полными предупреждениями службы (вид события и секунды до него).
func (m *Model) OnWarnings(now time.Time, d core.Decision, hideForParent bool, newWarnings []Incoming) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.advance(now)
	defer m.advanceNotes(now) // по свежему решению: плашка 1 мин или родительская сессия задержат сообщение
	if m.hasDec && now.Sub(m.lastOK) > offlineAfter {
		secs := int((now.Sub(m.lastOK) + time.Second/2) / time.Second)
		m.events = append(m.events, Event{Kind: EvGuardOffline, Details: map[string]any{
			"seconds": secs,
			"text":    fmt.Sprintf("Страж был без связи со службой %d с", secs),
		}})
	}
	wasRest := m.hasDec && isRest(m.dec)
	if m.hasDec && m.dec.RestAtMs != 0 && d.RestAtMs == 0 && d.Lock == core.LockNone {
		m.dropRest() // объявленный перерыв убрал родитель или он больше не нужен: плашка о нём неверна
	}
	m.hasDec, m.lastOK, m.dec, m.hidden = true, now, d, hideForParent
	if isRest(d) {
		m.restDeadline = now.Add(time.Duration(d.RestLeftS) * time.Second / time.Duration(m.speed))
		if !wasRest {
			m.restStarted = now // новый перерыв — свой круг стикера; ответы посреди перерыва его не сдвигают
		}
	}

	shown := d.Lock != core.LockNone && !hideForParent
	if shown {
		m.lockDec = d
	}
	switch {
	case hideForParent:
		m.resetUI()
	case !shown && m.promoHeld(now):
		// Показ удачи промокода держит экран до конца стикера: панели и ответ не сбрасываются.
	case !shown:
		m.resetPanels()
	case !m.wasShown || m.shownKind != d.Lock:
		// Экран появился или сменился его вид: панели начинаются заново, плашек поверх нет.
		m.resetPanels()
		m.warn = nil
		m.blocked = nil
	}
	if shown {
		m.restWait = nil // экран сильнее плашки отдыха: после него она не всплывает
	}
	if shown && !m.wasShown || isRest(d) {
		// Экран появился: отсчёт автосмены идёт, пока он показан. На экране перерыва автосмены нет
		// (8.2.3 п.12): срок держится впереди, и после перерыва экран «время вышло» начнёт свой.
		m.autoDue = now.Add(m.switchAfter())
	}
	m.wasShown, m.shownKind = shown, d.Lock
	if shown || hideForParent {
		return
	}

	if m.warn != nil && m.stale(now) {
		m.warn = nil
	}
	if m.last.thr != 0 && !byClock(m.last.event) && m.moved(m.last.event, m.last.thr) {
		m.last = lastWarn{} // остаток снова больше порога: событие отодвинулось, порог можно показать снова
	}
	rest, newWarnings := splitRest(newWarnings)
	defer m.flushRest(now)
	w, ok := mostUrgent(newWarnings)
	if !ok {
		if rest != nil {
			m.restPlate(now, *rest)
		}
		return
	}
	if rest != nil {
		// Предупреждение о лимите в том же опросе важнее: плашка отдыха ждёт, пока оно закроется.
		m.restWait = &restWait{text: rest.Text, threshold: rest.Threshold,
			deadline: now.Add(time.Duration(rest.EventS) * time.Second / time.Duration(m.speed))}
	}
	deadline := now.Add(time.Duration(w.EventS) * time.Second / time.Duration(m.speed))
	if m.duplicate(w, deadline) {
		return // служба прислала тот же порог того же события ещё раз: одна плашка, один звук
	}
	m.last = lastWarn{thr: w.Threshold, event: w.Event, deadline: deadline}
	m.newPlate(now, plateThreshold, w.Threshold, 0)
	m.warn.text, m.warn.event, m.warn.deadline = w.Text, w.Event, deadline
}

// duplicate: тот же порог того же события, что показан последним, и событие не сдвинулось.
func (m *Model) duplicate(w Incoming, deadline time.Time) bool {
	if w.Threshold != m.last.thr || w.Event != m.last.event {
		return false
	}
	if !byClock(w.Event) {
		return true // для лимита сдвиг виден по остатку: тогда last уже очищен
	}
	d := deadline.Sub(m.last.deadline)
	return d > -3*time.Second && d < 3*time.Second
}

// moved: остаток до события вида event снова больше порога thr минут (лимит, игры, видео) или
// лимита нет: событие отодвинулось (доп. время, копилка, промокод).
func (m *Model) moved(event string, thr int) bool {
	switch event {
	case ipc.WarnEventGames:
		return m.dec.GamesUnlimited || m.dec.GamesRemainingS > thr*60
	case ipc.WarnEventVideo:
		return m.dec.VideoUnlimited || m.dec.VideoRemainingS > thr*60
	}
	return m.dec.Unlimited || m.dec.RemainingS > thr*60
}

// mostUrgent возвращает одно предупреждение из пришедших в одном опросе (одна причина: одно
// уведомление, L-118): меньший из известных порогов, при равных — меньше секунд до события, при
// равных секундах — общее (и запретные часы, пауза), потом игры, потом видео (eventRank; Review
// Focus 1 плана M3); false, если известных нет.
func mostUrgent(newWarnings []Incoming) (Incoming, bool) {
	var best Incoming
	better := func(w Incoming) bool {
		switch {
		case best.Threshold == 0 || w.Threshold < best.Threshold:
			return true
		case w.Threshold > best.Threshold:
			return false
		case w.EventS != best.EventS:
			return w.EventS < best.EventS
		}
		return eventRank(w.Event) < eventRank(best.Event)
	}
	for _, w := range newWarnings {
		for _, known := range warnThresholds {
			if w.Threshold == known && better(w) {
				best = w
			}
		}
	}
	if best.Event == "" {
		best.Event = ipc.WarnEventLimit
	}
	return best, best.Threshold != 0
}

// eventRank — старшинство вида события при равных порогах и секундах (mostUrgent): общее время,
// запретные часы и пауза важнее игр, игры — видео.
func eventRank(event string) int {
	switch event {
	case ipc.WarnEventGames:
		return 1
	case ipc.WarnEventVideo:
		return 2
	}
	return 0
}

// stale: событие, о котором предупреждала плашка, отодвинулось, отменено или наступило без
// экрана блокировки, плашка устарела (R9: пороги взводятся заново). Лимит и игры: остаток
// больше порога или лимита нет; событие наступило, а экрана не будет: игры закрыты, остальное
// работает (CloseGames, R5) или действует «Оставить только учёбу» (StudyOnly, R8) — плашка 1 мин
// не висит с «0:00» (о закрытом скажет плашка службы). Остаток 0 без экрана в обычном режиме
// плашку не снимает: её сменит экран блокировки (D-55). Запретные часы:
// включена пауза или момент начала прошёл без экрана блокировки. Конец паузы: пауза снята или
// её момент прошёл без экрана.
func (m *Model) stale(now time.Time) bool {
	p := m.warn
	if p.kind == plateRest {
		// Пауза снимает и предупреждение о перерыве (R27); момент начала прошёл — его сменит экран.
		return m.dec.Status == core.StatusPaused || now.After(p.deadline.Add(staleGrace))
	}
	if p.kind != plateThreshold {
		return false
	}
	switch p.event {
	case ipc.WarnEventForbidden:
		return m.dec.Status == core.StatusPaused || now.After(p.deadline.Add(staleGrace))
	case ipc.WarnEventPause:
		return m.dec.Status != core.StatusPaused || now.After(p.deadline.Add(staleGrace))
	case ipc.WarnEventGames:
		return m.moved(p.event, p.threshold) || m.dec.CloseGames
	case ipc.WarnEventVideo:
		// Видео закрыто, остальное работает (CloseVideo, R6): плашка 1 мин не висит с «0:00».
		return m.moved(p.event, p.threshold) || m.dec.CloseVideo || m.dec.StudyOnly
	}
	return m.moved(p.event, p.threshold) || m.dec.StudyOnly
}

// eventSecs — секунды до события плашки сейчас (Review Focus 4): лимит по остатку службы,
// запретные часы и конец паузы по настоящим часам (с ускорением тестового режима).
func (m *Model) eventSecs(now time.Time) int {
	p := m.warn
	switch {
	case p.event == ipc.WarnEventGames:
		return m.dec.GamesRemainingS
	case p.event == ipc.WarnEventVideo:
		return m.dec.VideoRemainingS
	case !byClock(p.event):
		return m.dec.RemainingS
	}
	return secondsCeil(p.deadline.Sub(now) * time.Duration(m.speed))
}

func (m *Model) newPlate(now time.Time, kind plateKind, threshold, minutes int) {
	m.plateSeq++
	m.warn = &plate{id: m.plateSeq, kind: kind, threshold: threshold, minutes: minutes, shownAt: now, event: ipc.WarnEventLimit}
}

// OnServiceUnreachable сообщает, что службы нет: сам по себе вид не меняет, но подводит
// состояние к моменту now. Отсчёт 10 с идёт от последнего успешного ответа.
func (m *Model) OnServiceUnreachable(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.advance(now)
}

// Tick подводит состояние к реальному моменту now: автозакрытие плашек, конец паузы
// пароля, обрыв связи.
func (m *Model) Tick(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.advance(now)
}

// OnPasswordResult принимает ответ службы на проверку пароля. Верный ответ открывает выбор
// действий, неверный показывает счётчик попыток, пауза закрывает поле с отсчётом. Если
// панель пароля уже закрыта («Отмена»), верный и неверный ответы игнорируются; пауза
// запоминается всегда.
func (m *Model) OnPasswordResult(now time.Time, r PasswordResult) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.advance(now)
	if !m.screenShown(now) {
		return
	}
	if !r.OK && r.BlockedUntil.After(now) {
		m.blockedUntil = r.BlockedUntil
		m.pwdErr = ""
		m.clearSeq++
		return
	}
	if m.panel != PanelPassword {
		return
	}
	m.clearSeq++
	if r.OK {
		m.panel = PanelParentChoices
		m.pwdErr = ""
		m.blockedUntil = time.Time{}
		m.autoDue = now.Add(m.switchAfter()) // родитель у экрана: ему даётся ещё срок на выбор
		return
	}
	left := r.AttemptsLeft
	if left < 0 {
		left = 0
	}
	m.pwdErr = fmt.Sprintf("Неверный пароль. Осталось попыток: %d", left)
}

// OnExtraAdded: служба подтвердила доп. время. Показывается плашка «Добавлено N минут»
// на 5 с; она заменяет видимую плашку предупреждения, а после доп. времени с экрана
// блокировки появляется, когда экран снят. В родительской сессии и без связи плашки нет.
func (m *Model) OnExtraAdded(now time.Time, minutes int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.advance(now)
	if !m.hasDec || m.hidden || m.offlineAt(now) || minutes <= 0 {
		return
	}
	m.resetPanels()
	m.newPlate(now, plateAdded, 0, minutes)
}

// OnBlocked принимает плашку службы о закрытой программе (GuardCmdBlocked, FR-13, 8.2.4): текст
// готов у службы, страж его не меняет. Плашка без звука, со своим сроком (ShowS, иначе 8 с, у
// решения родителя 10 с) и крестиком; у «ждёт разрешения» с CanAsk кнопка «Попросить сейчас».
// Видна одна плашка о программе: новая заменяет прежнюю; та же самая (вид, путь, текст), пока
// видна, второй раз не показывается и срок не продлевает (класс A). Под экраном блокировки, в
// родительской сессии, без связи и без текста плашки нет: программы под экраном закрыты и так.
func (m *Model) OnBlocked(now time.Time, pl ipc.BlockedPlate) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.advance(now)
	if !m.hasDec || m.hidden || m.offlineAt(now) || m.dec.Lock != core.LockNone || strings.TrimSpace(pl.Text) == "" {
		return
	}
	if b := m.blocked; b != nil && b.blockedKind == pl.Kind && b.path == pl.Path && b.text == pl.Text {
		return
	}
	life := time.Duration(pl.ShowS) * time.Second
	if life <= 0 {
		life = blockedLife
		if pl.Kind == ipc.BlockedDecided {
			life = decidedLife
		}
	}
	m.plateSeq++
	m.blocked = &plate{id: m.plateSeq, kind: plateBlocked, text: pl.Text, shownAt: now, title: pl.Title, allowed: pl.Allowed,
		blockedKind: pl.Kind, path: pl.Path, canAsk: pl.CanAsk && pl.Kind == ipc.BlockedUnknown, showFor: life}
}

// OnPlateNotice показывает короткое сообщение плашкой: 8 с, крестик, без звука. Под экраном блокировки
// ответ показывает экран, не плашка. Вида нет (старая служба) — вид по тексту (legacyNoticeKind).
func (m *Model) OnPlateNotice(now time.Time, text string) {
	m.OnServiceNotice(now, "", text)
}

// OnServiceNotice — сообщение службы text вида kind (ipc.GuardCommand.Notice, PL-81): стикер и строку
// под заголовком выбирает вид, текст не разбирается; пустой вид — старая служба, вид по тексту;
// незнакомый вид — нейтральная плашка.
func (m *Model) OnServiceNotice(now time.Time, kind, text string) {
	if kind == "" {
		kind = legacyNoticeKind(text)
	}
	m.onNotice(now, text, kind)
}

// OnPlateFailed — то же для отказа команды кнопки плашки (Controller.fail): плашка «Не получилось» со
// стикером 084, текст службы — строкой под заголовком (8.2.2 п. 5).
func (m *Model) OnPlateFailed(now time.Time, text string) {
	m.onNotice(now, text, noticeFailed)
}

func (m *Model) onNotice(now time.Time, text, kind string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.advance(now)
	if !m.hasDec || m.hidden || m.offlineAt(now) || m.dec.Lock != core.LockNone || text == "" {
		return
	}
	m.plateSeq++
	m.blocked = &plate{id: m.plateSeq, kind: plateBlocked, text: text, shownAt: now, blockedKind: ipc.PlateNotice, showFor: blockedLife, notice: kind}
}

// OnPromoResult принимает ответ службы на промокод (R26, D-83…D-85). Принят: панель закрывается, вместо
// неё стикер и надпись удачи; экран держится один круг стикера и снимается, плашки «Добавлено N минут»
// нет (надпись уже сказала). Если экран к ответу уже снят (опрос службы успел раньше), ответ его не
// возвращает. Неверный код (BadCode) — стикер и надпись неудачи над полем: стикер идёт по кругу и вместе с
// надписью стоит, пока не введён верный код, не пришёл ответ на следующий код или панель не закрылась;
// новый неверный код — новый стикер и надпись. Другой отказ — текст службы у поля. Панель остаётся,
// набранный код не стирается (можно поправить опечатку). Если панель промокода уже закрыта («Отмена»,
// срок без нажатий), отказ игнорируется. Ответ службы — не нажатие: срок без нажатий он не двигает.
func (m *Model) OnPromoResult(now time.Time, r PromoResult) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.advance(now)
	if r.OK {
		if !m.hasDec || m.hidden || m.offlineAt(now) || r.Minutes <= 0 {
			return
		}
		m.resetPanels()
		m.clearSeq++
		if !m.lockActive() {
			// Экран уже снят (решение без блокировки пришло раньше ответа) или его не было: не
			// возвращать его ради стикера, иначе экран мигнёт со старым текстом и перехватом клавиш.
			return
		}
		// Стикер и надпись удачи вместо панели; плашки «Добавлено N минут» нет: надпись уже сказала.
		pick := m.picker.success(r.Minutes)
		m.promo = &promoShow{pick: pick, started: now, frames: stickerFrames(pick.Sticker)}
		// Экран, оставшийся после круга удачи (запретный интервал), держит ответ не дольше срока без
		// нажатий: стикер не крутится часами.
		m.promoTouch = now
		return
	}
	if m.panel != PanelPromo || !m.screenShown(now) {
		return
	}
	if r.BadCode {
		// Неверный код: стикер и надпись неудачи над полем, код в поле остаётся (R26).
		pick := m.picker.fail()
		m.promo = &promoShow{pick: pick, started: now, frames: stickerFrames(pick.Sticker)}
		m.promoErr = ""
		return
	}
	m.promo = nil
	m.promoErr = r.Error
	if m.promoErr == "" {
		m.promoErr = "Код не подходит"
	}
}

// OnFieldEdit: ребёнок изменил текст в поле. На панели промокода это нажатие: срок без нажатий идёт
// заново. Ответ на прошлый неверный код остаётся (R26, D-85).
func (m *Model) OnFieldEdit(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.advance(now)
	m.promoTouch = now
}

// PromoReady: кадры показанного стикера разобраны (доля секунды после ответа службы) — показ
// начинается заново с первого кадра, круг удачи идёт целиком. Один раз на ответ.
func (m *Model) PromoReady(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.advance(now)
	if p := m.promo; p != nil && !p.ready {
		p.started, p.ready = now, true
	}
}

// TakeEvents возвращает накопленные события журнала и очищает очередь; пустой результат
// это [], не nil.
func (m *Model) TakeEvents() []Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.events
	m.events = []Event{}
	return out
}

// AutoSwitch проверяет срок автоматической смены пользователя в момент now (ТЗ 8.2.3 п.10).
// Экран показан, пароль родителя за срок не введён: возвращает ActSwitchUser, закрывает панели
// (в оставленном сеансе не должно висеть набранного пароля) и переносит срок на autoAfter
// вперёд: ровно одно действие за срок, а если ребёнок вернулся к тому же экрану, через
// 15 минут будет следующая смена. Нет экрана (нет связи, родительская сессия, блокировка снята):
// ничего. Состояние меняется только здесь и в OnDecision, нажатия ребёнка срок не двигают.
func (m *Model) AutoSwitch(now time.Time) Action {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.advance(now)
	if !m.screenShown(now) || m.autoDue.IsZero() || now.Before(m.autoDue) {
		return Action{}
	}
	if isRest(m.dec) {
		return Action{} // на экране перерыва автосмены нет (8.2.3 п.12)
	}
	m.autoDue = now.Add(m.switchAfter())
	if m.panel != PanelNone {
		m.resetPanels()
		m.clearSeq++
	}
	return Action{Kind: ActSwitchUser}
}

// Press принимает нажатие кнопки b в момент now; password нужен только для
// ButtonSubmitPassword. Кнопка, которой сейчас нет на экране, ничего не делает.
func (m *Model) Press(now time.Time, b Button, password string) Action {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.advance(now)
	if b == ButtonNoteOK {
		m.pressNote(now) // плашка сообщения своя: не трогает панели экрана блокировки и другие плашки
		return Action{}
	}
	if b == ButtonWarningClose {
		// Крестик есть у табло 30/15/5, «ПОРА ОТДОХНУТЬ» и «Добавлено N минут» (8.2.2 п. 5, D-131); плашку
		// 1 мин кнопкой не закрыть (FR-9).
		if p := m.shownPlate(now); p != nil && p == m.warn && (p.kind == plateRest || p.kind == plateAdded || p.kind == plateThreshold && p.threshold != 1) {
			m.warn = nil
		}
		return Action{}
	}
	if !m.screenShown(now) {
		return m.pressPlate(now, b)
	}
	if m.panel != PanelNone && isExitButton(b) {
		return m.pressExitUnderPanel(now, b)
	}
	switch m.panel {
	case PanelPassword:
		return m.pressPassword(now, b, password)
	case PanelParentChoices:
		return m.pressChoices(b)
	case PanelConfirmLogoff:
		return m.pressConfirmLogoff(b)
	case PanelConfirmShutdown:
		return m.pressConfirmShutdown(b)
	case PanelPromo:
		return m.pressPromo(now, b, password)
	default:
		return m.pressScreen(now, b)
	}
}

// pressExitUnderPanel: выход нажат из-под открытой панели (R-9) — как с экрана: панель закрывается (поле
// очищается, набранный пароль не остаётся), выход и выключение открывают свою панель подтверждения вместо
// текущей, смена пользователя — сразу.
func (m *Model) pressExitUnderPanel(now time.Time, b Button) Action {
	if m.panel == PanelPromo {
		m.closePromo()
	} else {
		m.panel = PanelNone
		m.pwdErr = ""
		m.clearSeq++
	}
	return m.pressScreen(now, b)
}

// pressPromo: панель промокода. «Применить» отправляет код службе (без пароля родителя,
// R26); пустой код — подсказка у поля. code — то, что набрано в поле.
func (m *Model) pressPromo(now time.Time, b Button, code string) Action {
	m.promoTouch = now // любое нажатие на панели: срок без нажатий идёт заново
	switch b {
	case ButtonCancel:
		m.closePromo()
	case ButtonSubmitPromo:
		if strings.TrimSpace(code) == "" {
			m.promoErr = textEnterCode
			m.promo = nil // пустой код — подсказка у поля, без стикера (уточнение 9 плана M5b)
			return Action{}
		}
		m.promoErr = ""
		return Action{Kind: ActRedeemPromo, Code: code}
	}
	return Action{}
}

func (m *Model) pressScreen(now time.Time, b Button) Action {
	if isRest(m.dec) && (b == ButtonAskMore || b == ButtonSpendBonus || b == ButtonPromo) {
		return Action{} // на экране перерыва этих кнопок нет: время не кончилось (8.2.3 п.12)
	}
	if m.promoHeld(now) {
		if b != ButtonParentPassword && !isExitButton(b) {
			return Action{} // во время показа удачи только пароль родителя и выходы (holdButtons)
		}
	} else {
		m.promo = nil // новое нажатие: ответ на прошлый код больше не нужен
	}
	switch b {
	case ButtonParentPassword, ButtonAskMore:
		// «Попросить ещё» и «Пароль родителя» открывают ввод пароля: после верного пароля
		// родитель выбирает доп. время (FR-10). «Попросить ещё» на экране блокировки по
		// ТЗ 8.2.3 п.4 ведёт к той же панели пароля с выбором времени.
		m.panel = PanelPassword
		m.pwdErr = ""
		m.clearSeq++
	case ButtonSpendBonus:
		// В запретный интервал кнопка недоступна (view её гасит); трата без пароля (FR-11).
		if m.dec.Lock == core.LockForbidden || m.dec.BonusBalance <= 0 {
			return Action{}
		}
		return Action{Kind: ActSpendBonus, Minutes: m.dec.BonusBalance}
	case ButtonPromo:
		// Промокод доступен и в запретный интервал: время добавится, но экран останется до
		// конца интервала (ТЗ 8.2.3 п.3, R26). При обходе кнопки нет.
		if m.dec.Lock == core.LockBypass {
			return Action{}
		}
		m.panel = PanelPromo
		m.promoErr = ""
		m.promoTouch = now
		m.clearSeq++
	case ButtonPostpone:
		if !isRest(m.dec) || m.dec.PostponeMin <= 0 {
			return Action{}
		}
		return Action{Kind: ActPostpone, Minutes: m.dec.PostponeMin}
	case ButtonLogoff:
		m.panel = PanelConfirmLogoff
	case ButtonShutdown:
		m.panel = PanelConfirmShutdown
	case ButtonSwitchUser:
		// Без подтверждения: сеанс не завершается, данные сохраняются (ТЗ 8.2.3 п.9).
		return Action{Kind: ActSwitchUser}
	}
	return Action{}
}

func (m *Model) pressPassword(now time.Time, b Button, password string) Action {
	switch b {
	case ButtonCancel:
		m.panel = PanelNone
		m.pwdErr = ""
		m.clearSeq++
	case ButtonSubmitPassword:
		if m.paused(now) {
			return Action{}
		}
		if password == "" {
			m.pwdErr = textEnterPassword
			return Action{}
		}
		m.pwdErr = ""
		return Action{Kind: ActCheckPassword, Password: password}
	}
	return Action{}
}

// pressChoices: после верного пароля. Выбор доп. времени и снятие блокировки закрывают
// панель: повторное нажатие не добавит время дважды, а при ошибке службы родитель
// снова на экране с кнопками.
func (m *Model) pressChoices(b Button) Action {
	bypass := m.dec.Lock == core.LockBypass
	switch b {
	case ButtonCancel:
		m.panel = PanelNone
	case ButtonEndBreak:
		if !isRest(m.dec) {
			return Action{}
		}
		m.panel = PanelNone
		return Action{Kind: ActEndBreak}
	case ButtonAdd15, ButtonAdd30, ButtonAdd60:
		if bypass || isRest(m.dec) {
			return Action{}
		}
		m.panel = PanelNone
		return Action{Kind: ActAddExtra, Minutes: map[Button]int{ButtonAdd15: 15, ButtonAdd30: 30, ButtonAdd60: 60}[b]}
	case ButtonClearBlock:
		if !bypass {
			return Action{}
		}
		m.panel = PanelNone
		return Action{Kind: ActClearBlock}
	case ButtonOpenSettings:
		return Action{Kind: ActOpenSettings}
	}
	return Action{}
}

func (m *Model) pressConfirmLogoff(b Button) Action {
	switch b {
	case ButtonCancel:
		m.panel = PanelNone
	case ButtonConfirmLogoff:
		return Action{Kind: ActLogoff}
	}
	return Action{}
}

func (m *Model) pressConfirmShutdown(b Button) Action {
	switch b {
	case ButtonCancel:
		m.panel = PanelNone
	case ButtonConfirmShutdown:
		return Action{Kind: ActShutdown}
	}
	return Action{}
}

// pressPlate: нажатие кнопки плашки, пока экрана блокировки нет. Кнопка должна быть на видимой
// плашке (как у человека: нет кнопки — нет действия).
func (m *Model) pressPlate(now time.Time, b Button) Action {
	p := m.shownPlate(now)
	if p == nil || !hasButton(m.plateButtons(p), b) {
		return Action{}
	}
	switch b {
	case ButtonPlateClose:
		m.blocked = nil
	case ButtonAskNow:
		// Пароль родителя и решение — в окне родителя (RM3-4); плашка своё сделала.
		m.blocked = nil
		return Action{Kind: ActOpenPrograms, Path: p.path, Plate: true}
	case ButtonPlateSpendBonus:
		minutes := min(plateBonusMin, m.dec.BonusBalance)
		return Action{Kind: ActSpendBonus, Minutes: minutes, Plate: true}
	case ButtonPlatePostpone:
		// Плашка своё сделала: новое начало перерыва скажет ответ службы, перед ним плашка придёт снова.
		m.dropRest()
		return Action{Kind: ActPostpone, Minutes: m.dec.PostponeMin, Plate: true}
	case ButtonPlateAskMore:
		// Как на значке: «Моя статистика», где ребёнок зовёт родителя (пароль там, не на плашке).
		return Action{Kind: ActOpenMyStats, Plate: true}
	}
	return Action{}
}

func hasButton(list []ButtonView, b Button) bool {
	for _, v := range list {
		if v.Button == b && v.Enabled {
			return true
		}
	}
	return false
}

// shownPlate — плашка, видимая сейчас: из предупреждения и плашки о программе — та, что новее
// (плашка о программе — ответ на только что сделанное, а плашка 1 мин потом возвращается сама).
func (m *Model) shownPlate(now time.Time) *plate {
	if !m.hasDec || m.hidden || m.dec.Lock != core.LockNone || m.offlineAt(now) {
		return nil
	}
	var w *plate
	if m.plateVisible(now) {
		w = m.warn
	}
	if b := m.blocked; b != nil && !b.expired(now) && (w == nil || b.id > w.id) {
		if w != nil && isSitePlate(b.blockedKind) && w.kind == plateThreshold && w.threshold == 1 {
			// Плашка сайта не ложится поверх плашки 1 мин (RM4-9, PL-34): служба повторяет её раз
			// в 5 с и спрятала бы «Попросить ещё»; срок плашки сайта идёт, она видна потом.
			return w
		}
		return b
	}
	return w
}

// sitePlateShown: видна плашка сайта (RM4-9) — плашка отдыха ждёт её (PL-34).
func (m *Model) sitePlateShown(now time.Time) bool {
	return m.blocked != nil && isSitePlate(m.blocked.blockedKind) && !m.blocked.expired(now)
}

// plateVisible: плашка есть, не вышел её срок, не устарела и сейчас нет ни экрана
// блокировки, ни родительской сессии, ни обрыва связи.
func (m *Model) plateVisible(now time.Time) bool {
	if m.warn == nil || !m.hasDec || m.hidden || m.dec.Lock != core.LockNone || m.offlineAt(now) {
		return false
	}
	if m.warn.expired(now) {
		return false
	}
	return !m.stale(now)
}

// View возвращает, что показать в момент now. Состояния не меняет.
func (m *Model) View(now time.Time) View {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := View{Buttons: []ButtonView{}, Choices: []ButtonView{}}
	if !m.hasDec || m.hidden || m.offlineAt(now) {
		return v
	}
	v.Note = m.noteView(now)
	held := m.promoHeld(now)
	if m.dec.Lock == core.LockNone && !held {
		if p := m.shownPlate(now); p != nil {
			v.Warning = m.plateView(now, p)
		}
		return v
	}
	d := m.dec
	if d.Lock == core.LockNone {
		d = m.lockDec // служба уже сняла блокировку, а показ удачи держит прежний экран
	}
	reason := d.Reason
	if reason == "" {
		reason = core.ReasonTimeUp
		if d.Lock == core.LockBypass {
			reason = core.ReasonBypass
		}
	}
	v.LockShown, v.SuppressKeys, v.LockKind = true, true, d.Lock
	v.Lock = LockView{Reason: reason, Detail: d.Detail, Until: d.Until, Used: d.Used}
	switch d.Lock {
	case core.LockRest:
		// Экран перерыва: время не кончилось, «Сегодня…» и «Попроси родителя…» не нужны (8.2.3 п.12).
		v.Lock.Used = ""
		sticker := restStickerOf(m.restSticker)
		v.Rest = &RestView{Tiles: restTiles(m.restSecs(now)), Message: d.RestMessage, Sticker: sticker,
			Started: m.restStarted, Frames: stickerFrames(sticker), Still: m.still}
	case core.LockBypass:
	default:
		v.Lock.Hint = textChildAskParent
	}
	// Срок без нажатий вышел, а advance ещё не было: вид уже без панели промокода и без ответа.
	panel, promo, promoErr := m.panel, m.promo, m.promoErr
	if m.promoIdle(now) {
		promo, promoErr = nil, ""
		if panel == PanelPromo {
			panel = PanelNone
		}
	}
	v.Panel = panel
	v.PasswordClearSeq = m.clearSeq
	if p := promo; p != nil && (p.pick.OK && panel == PanelNone || !p.pick.OK && panel == PanelPromo) {
		v.Promo = &PromoStickerView{Sticker: p.pick.Sticker, Text: p.pick.Text, OK: p.pick.OK, Started: p.started,
			Frame: stickerFrameAt(p.started, now, p.frames, m.still), Frames: p.frames, Still: m.still}
	}
	switch panel {
	case PanelNone:
		v.Buttons = m.lockButtons(d)
		if held {
			v.Buttons = holdButtons()
		}
	case PanelPassword:
		m.passwordView(now, &v)
	case PanelPromo:
		v.PasswordEnabled, v.FieldPlain, v.FieldLabel = true, true, textPromoLabel
		v.PasswordError = promoErr
		v.Choices = []ButtonView{
			{Button: ButtonSubmitPromo, Label: textSubmitPromo, Main: true, Enabled: true},
			{Button: ButtonCancel, Label: textCancel, Enabled: true},
		}
	case PanelParentChoices:
		v.PanelTitle = textChoicesTitle
		v.Choices = m.choicesView()
	case PanelConfirmLogoff:
		// Главная (графитовая, по Enter) — безопасная «Отмена»: необратимый выход не должен
		// срабатывать случайным Enter (B-15). «Выйти» остаётся обычной кнопкой.
		v.PanelText = textLogoffQuestion
		v.Choices = []ButtonView{
			{Button: ButtonCancel, Label: textCancel, Main: true, Enabled: true},
			{Button: ButtonConfirmLogoff, Label: textConfirmLogoff, Enabled: true},
		}
	case PanelConfirmShutdown:
		// То же, что и для выхода: Enter отменяет, а не выключает компьютер (B-15).
		v.PanelText = textShutdownQuestion
		v.Choices = []ButtonView{
			{Button: ButtonCancel, Label: textCancel, Main: true, Enabled: true},
			{Button: ButtonConfirmShutdown, Label: textConfirmShutdown, Enabled: true},
		}
	}
	if panel != PanelNone {
		v.Buttons = exitButtons() // R-9: выходы остаются под любой панелью
	}
	return v
}

// lockButtons — кнопки главного экрана блокировки (ТЗ 8.2.3 п.3). При обходе доступны
// только «Пароль родителя» (главная) и выходы. Иначе главная «Попросить ещё», ниже
// «Взять из копилки (N мин)» (недоступна в запретный интервал с пояснением, FR-11),
// «Пароль родителя» и выходы. Выходы доступны всегда (доступа ко времени не дают).
func (m *Model) lockButtons(d core.Decision) []ButtonView {
	exits := exitButtons()
	if d.Lock == core.LockBypass || isRest(d) {
		// При обходе и на экране перерыва (8.2.3 п.12): «Пароль родителя» и выходы. На перерыве, пока его
		// можно перенести (FB-54), — ещё «Перенести на N мин».
		out := []ButtonView{}
		if isRest(d) && d.PostponeMin > 0 {
			out = append(out, ButtonView{Button: ButtonPostpone, Label: core.PostponeLabel(d.PostponeMin), Enabled: true})
		}
		out = append(out, ButtonView{Button: ButtonParentPassword, Label: textParentPassword, Main: true, Enabled: true})
		return append(out, exits...)
	}
	out := []ButtonView{
		{Button: ButtonAskMore, Label: textAskMore, Main: true, Enabled: true},
	}
	if d.BonusBalance > 0 {
		bonus := ButtonView{Button: ButtonSpendBonus, Label: spendBonusLabel(d.BonusBalance), Enabled: true}
		if d.Lock == core.LockForbidden {
			bonus.Enabled = false
			bonus.Hint = bonusForbiddenHint(d.Until)
		}
		out = append(out, bonus)
	}
	out = append(out, ButtonView{Button: ButtonPromo, Label: textPromo, Enabled: true})
	out = append(out, ButtonView{Button: ButtonParentPassword, Label: textParentPassword, Enabled: true})
	return append(out, exits...)
}

// exitButtons — выходы экрана блокировки в порядке экрана: выключение, выход, смена пользователя. Доступны
// всегда, и под открытой панелью (R-9).
func exitButtons() []ButtonView {
	return []ButtonView{
		{Button: ButtonShutdown, Label: textShutdown, Enabled: true},
		{Button: ButtonLogoff, Label: textLogoff, Enabled: true},
		{Button: ButtonSwitchUser, Label: textSwitchUser, Enabled: true},
	}
}

// holdButtons — кнопки во время показа удачи промокода: время уже добавлено, поэтому только
// «Пароль родителя» (аварийный выход, NFR-10) и выходы.
func holdButtons() []ButtonView {
	return append([]ButtonView{
		{Button: ButtonParentPassword, Label: textParentPassword, Main: true, Enabled: true},
	}, exitButtons()...)
}

func (m *Model) passwordView(now time.Time, v *View) {
	v.FieldLabel = textParentPassword
	submit := ButtonView{Button: ButtonSubmitPassword, Label: textSubmit, Main: true, Enabled: true}
	if m.paused(now) {
		secs := secondsCeil(m.blockedUntil.Sub(now))
		// Структурный отсчёт м:сс оставляем как есть; в словах для ребёнка пишем единицы,
		// чтобы «0:59» не читалось как минуты (B-12, H9).
		v.PasswordCountdown = clock(secs)
		msg := "Повторить можно через " + clockWords(secs)
		v.PasswordError = "Слишком много попыток. " + msg
		submit.Enabled = false
		submit.Hint = msg
	} else {
		v.PasswordEnabled = true
		v.PasswordError = m.pwdErr
	}
	v.Choices = []ButtonView{submit, {Button: ButtonCancel, Label: textCancel, Enabled: true}}
}

func (m *Model) choicesView() []ButtonView {
	settings := ButtonView{Button: ButtonOpenSettings, Label: textOpenSettings, Enabled: true}
	cancel := ButtonView{Button: ButtonCancel, Label: textCancel, Enabled: true}
	if m.dec.Lock == core.LockBypass {
		return []ButtonView{{Button: ButtonClearBlock, Label: textClearBlock, Main: true, Enabled: true}, settings, cancel}
	}
	if isRest(m.dec) {
		return []ButtonView{{Button: ButtonEndBreak, Label: textEndBreak, Main: true, Enabled: true}, settings, cancel}
	}
	return []ButtonView{
		{Button: ButtonAdd15, Label: "+15", Enabled: true},
		{Button: ButtonAdd30, Label: "+30", Enabled: true},
		{Button: ButtonAdd60, Label: "+60", Enabled: true},
		settings, cancel,
	}
}

func (m *Model) plateView(now time.Time, p *plate) *WarningView {
	w := &WarningView{ID: p.id, Buttons: m.plateButtons(p)}
	lobby := func(sticker string) {
		w.Sticker, w.Frames, w.Started, w.Still = sticker, stickerFrames(sticker), p.shownAt, m.still
	}
	switch p.kind {
	case plateAdded:
		w.Kind, w.Text = ipc.PlateAdded, addedText(p.minutes)
		w.Title, w.Sub, w.Accent = w.Text, m.leftLine(), LobbyGoodRGB
		lobby(stickerAdded)
		return w
	case plateBlocked:
		w.Kind, w.Text, w.Title, w.Allowed = p.blockedKind, p.text, p.title, p.allowed
		if st, ok := PlaqueStyleOf(p.blockedKind, p.allowed); ok {
			lobby(st.Sticker)
		} else if p.blockedKind == ipc.PlateNotice {
			sticker := m.noticeView(w, p)
			lobby(sticker)
		}
		return w
	case plateRest:
		w.Kind, w.Text, w.Threshold, w.Sound = ipc.PlateRest, p.text, p.threshold, true
		w.Board = restBoard(m.eventSecs(now), p.text)
		w.Title = textRestBoardTitle
		lobby(boardSticker(true, false, w.Board.Status))
		return w
	}
	w.Threshold, w.Sound = p.threshold, true
	secs := m.eventSecs(now)
	text := p.text
	if text == "" {
		text = fallbackWarnText(p.threshold, p.event)
	}
	if p.threshold == 1 {
		// Плашка 1 мин: обратный отсчёт, без срока и без крестика (FR-9, D-55).
		w.Kind = ipc.PlateOneMinute
		w.Countdown = clock(secs)
		if p.event == ipc.WarnEventLimit {
			text = textWarn1
		}
		w.Text = text + ": " + w.Countdown
		w.Title, w.Sub, w.Accent = minuteTitle(p.event, text), textSaveGame, LobbyWaitRGB
		if m.dec.BonusBalance > 0 && m.plateForbidden(p) {
			// Копилка есть, но кнопки нет: почему и когда можно (8.0 п. 5, L-17).
			w.Hint = bonusForbiddenHint(m.dec.Until)
		}
		lobby(stickerOneMinute)
		return w
	}
	board := systray.TimeCountdown(secs)
	if board.Status != systray.StatusOut {
		switch p.event {
		case ipc.WarnEventGames:
			board.Title = textGamesBoardTitle
		case ipc.WarnEventVideo:
			board.Title = textVideoBoardTitle
		}
	}
	board.Line = text
	w.Kind, w.Text, w.Board = ipc.PlateBoard, text, &board
	w.Title, w.Tag = boardTitle(p.event, board.Status), boardTag(p.event)
	lobby(boardSticker(false, p.event == ipc.WarnEventForbidden, board.Status))
	return w
}

// leftLine — строка «Осталось 1 ч 25 мин» короткой плашки (D-131): остаток общего времени из последнего
// статуса службы (тот же, что у значка и табло, PL-92), минуты вверх (core.RemainingMinutes). Без лимита,
// без данных и при нуле строки нет.
func (m *Model) leftLine() string {
	if !m.hasDec || m.dec.Unlimited || m.dec.Status == core.StatusPaused || m.dec.RemainingS <= 0 {
		return ""
	}
	return textLeftPrefix + core.FormatDuration(core.RemainingMinutes(m.dec.RemainingS)*60)
}

// noticeFailed — вид сообщения стража об отказе кнопки плашки (OnPlateFailed): «Не получилось».
const noticeFailed = "failed"

// legacyNoticeKind — вид сообщения старой службы без поля Notice, по тексту (как до 0.8.7); незнакомый
// текст — «» (нейтральная плашка). Только запасной путь: новая служба шлёт вид явно (PL-81).
func legacyNoticeKind(t string) string {
	switch {
	case strings.HasPrefix(t, textFailedTitle):
		return noticeFailed
	case strings.HasPrefix(t, "Добавлен"):
		return ipc.NoticeAdded
	case strings.HasPrefix(t, "Убрано") || t == textExtraCleared:
		return ipc.NoticeRemoved
	case t == textPauseEnded:
		return ipc.NoticePauseEnded
	case strings.HasPrefix(t, "Пауза "):
		return ipc.NoticePause
	case strings.Contains(t, "запретные часы не действуют"):
		return ipc.NoticeNoForbidden
	}
	return ""
}

// noticeView заполняет короткую плашку сообщения службы или стража по её виду (8.2.2 п. 5): заголовок,
// строку под ним и цвет; возвращает стикер. Текст службы (Text, GuardState.Plate) не меняется и не
// разбирается. Незнакомый вид — нейтральная плашка: текст заголовком, без строки, спокойный стикер 093
// (как табло при большом остатке, Ruling R-12).
func (m *Model) noticeView(w *WarningView, p *plate) string {
	t := p.text
	w.Title = t
	switch p.notice {
	case noticeFailed:
		w.Title, w.Accent = textFailedTitle, LobbyBadRGB
		w.Sub = textTryAgain
		if t != textPlateFailed && !strings.HasPrefix(t, textFailedTitle) {
			w.Sub = t // причина отказа словами службы
		}
		return stickerFailed
	case ipc.NoticeAdded:
		w.Sub, w.Accent = m.leftLine(), LobbyGoodRGB
		return stickerAdded
	case ipc.NoticeRemoved:
		w.Sub, w.Accent = m.leftLine(), LobbyBadRGB
		return stickerRemoved
	case ipc.NoticePauseEnded:
		w.Sub, w.Accent = m.leftLine(), LobbyWhiteRGB
		return stickerPauseEnded
	case ipc.NoticePause:
		if m.dec.PauseUntil != "" {
			w.Sub = textPausedUntil + m.dec.PauseUntil
		}
		w.Accent = LobbyWaitRGB
		return stickerPause
	case ipc.NoticeRestMoved:
		if m.dec.RestAtMs > 0 {
			w.Sub = textRestMovedTo + core.FormatClock(time.UnixMilli(m.dec.RestAtMs))
		}
		w.Accent = LobbyWaitRGB
		return stickerPause
	case ipc.NoticeRestCanceled:
		w.Sub, w.Accent = m.leftLine(), LobbyGoodRGB
		return stickerPauseEnded
	case ipc.NoticeNoForbidden:
		w.Title, w.Sub, w.Accent = textNoForbiddenTitle, textNoForbiddenSub, LobbyGoodRGB
		return stickerNoForbidden
	}
	w.Accent = LobbyWhiteRGB
	return stickerCalm
}

// minuteTitle — заголовок плашки 1 мин по событию (8.2.2 п. 4): «Осталась 1 минута», «… на игры», «… на
// видео и соцсети», «Через минуту запретные часы», «Через минуту закончится пауза».
func minuteTitle(event, text string) string {
	switch event {
	case ipc.WarnEventLimit:
		return textWarn1
	case ipc.WarnEventGames:
		return textGames1
	case ipc.WarnEventVideo:
		return textVideo1
	case ipc.WarnEventForbidden:
		return textForbidden1
	case ipc.WarnEventPause:
		return textPause1
	}
	return text
}

// boardTitle — заголовок табло по событию (8.2.2 п. 1, 6); время вышло — «ВРЕМЯ ВЫШЛО».
func boardTitle(event string, st systray.Status) string {
	switch event {
	case ipc.WarnEventForbidden:
		return textBoardForbidden
	case ipc.WarnEventPause:
		return textBoardPause
	}
	if st == systray.StatusOut {
		return textBoardTimeUp
	}
	switch event {
	case ipc.WarnEventGames:
		return textBoardGames
	case ipc.WarnEventVideo:
		return textBoardVideo
	}
	return textBoardTime
}

// boardTag — значок раздела табло: игры, видео, ночь перед запретными часами; у остальных нет.
func boardTag(event string) string {
	switch event {
	case ipc.WarnEventGames:
		return TagGame
	case ipc.WarnEventVideo:
		return TagVideo
	case ipc.WarnEventForbidden:
		return TagNight
	}
	return ""
}

// plateButtons — кнопки плашки p (не nil). Табло: крестик. Плашка 1 мин (RM3-5, ТЗ 8.2.2 п.4):
// «Взять из копилки», если в копилке есть минуты и копилка поможет (сейчас не запретный
// интервал и плашка не о его начале, FR-11), и «Попросить ещё». Плашка о программе: «Попросить
// сейчас» у «ждёт разрешения» (CanAsk) и крестик.
func (m *Model) plateButtons(p *plate) []ButtonView {
	switch {
	case p.kind == plateBlocked:
		out := []ButtonView{}
		if p.canAsk {
			out = append(out, ButtonView{Button: ButtonAskNow, Label: textAskNow, Main: true, Enabled: true})
		}
		return append(out, ButtonView{Button: ButtonPlateClose, Label: textWarningClose, Enabled: true})
	case p.kind == plateRest:
		out := []ButtonView{}
		if m.dec.PostponeMin > 0 {
			out = append(out, ButtonView{Button: ButtonPlatePostpone, Label: core.PostponeLabel(m.dec.PostponeMin), Enabled: true})
		}
		return append(out, ButtonView{Button: ButtonWarningClose, Label: textWarningClose, Enabled: true})
	case p.kind == plateAdded:
		// Короткая плашка закрывается сама через 5 с и крестиком (8.2.2 п. 5, D-131).
		return []ButtonView{{Button: ButtonWarningClose, Label: textWarningClose, Enabled: true}}
	case p.kind != plateThreshold:
		return []ButtonView{}
	case p.threshold != 1:
		return []ButtonView{{Button: ButtonWarningClose, Label: textWarningClose, Enabled: true}}
	}
	out := []ButtonView{}
	if m.dec.BonusBalance > 0 && !m.plateForbidden(p) {
		out = append(out, ButtonView{Button: ButtonPlateSpendBonus, Label: spendBonusLabel(min(plateBonusMin, m.dec.BonusBalance)), Enabled: true})
	}
	return append(out, ButtonView{Button: ButtonPlateAskMore, Label: textAskMore, Enabled: true})
}

// plateForbidden: копилка не поможет — идут запретные часы или плашка о их начале (FR-11).
func (m *Model) plateForbidden(p *plate) bool {
	return m.dec.Lock == core.LockForbidden || m.dec.Status == core.StatusForbidden || p.event == ipc.WarnEventForbidden
}

// fallbackWarnText — текст порога о лимите, играх или видео, если служба текста не прислала.
func fallbackWarnText(thr int, event string) string {
	games := event == ipc.WarnEventGames
	if event == ipc.WarnEventVideo {
		switch thr {
		case 30:
			return textVideo30
		case 15:
			return textVideo15
		case 5:
			return textVideo5
		}
		return textVideo1
	}
	switch {
	case thr == 30 && games:
		return textGames30
	case thr == 30:
		return textWarn30
	case thr == 15 && games:
		return textGames15
	case thr == 15:
		return textWarn15
	case thr == 5 && games:
		return textGames5
	case thr == 5:
		return textWarn5
	case games:
		return textGames1
	}
	return textWarn1
}

// clock форматирует секунды как м:сс; отрицательные считаются нулём.
func clock(secs int) string {
	if secs < 0 {
		secs = 0
	}
	return fmt.Sprintf("%d:%02d", secs/60, secs%60)
}

// clockWords — тот же отсчёт словами с единицами: «59 сек», «1 мин», «2 мин 05 сек». Нужен там,
// где м:сс без единиц читается неоднозначно (пауза пароля, B-12). Отрицательное — ноль.
func clockWords(secs int) string {
	if secs < 0 {
		secs = 0
	}
	m, s := secs/60, secs%60
	switch {
	case m == 0:
		return fmt.Sprintf("%d сек", s)
	case s == 0:
		return fmt.Sprintf("%d мин", m)
	default:
		return fmt.Sprintf("%d мин %02d сек", m, s)
	}
}

// secondsCeil округляет длительность вверх до целых секунд: пауза в 59,9 с показывает
// «1:00», а не «0:59».
func secondsCeil(d time.Duration) int {
	return int((d + time.Second - 1) / time.Second)
}

// minutesWord склоняет «минута» по числу n: 1 минута, 2 минуты, 5 минут, 11 минут,
// 21 минута (L-36).
func minutesWord(n int) string {
	if n%100 >= 11 && n%100 <= 14 {
		return "минут"
	}
	switch n % 10 {
	case 1:
		return "минута"
	case 2, 3, 4:
		return "минуты"
	}
	return "минут"
}

// addedText — «Добавлено 30 минут»; со словом «минута» глагол согласуется: «Добавлена
// 1 минута», «Добавлена 21 минута».
func addedText(n int) string {
	verb := "Добавлено"
	if n%10 == 1 && n%100 != 11 {
		verb = "Добавлена"
	}
	return fmt.Sprintf("%s %d %s", verb, n, minutesWord(n))
}

// SplitPlate решает, каким окном показать плашку: окном табло (30/15/5 мин, «ПОРА ОТДОХНУТЬ») или окном
// плашки (плашка 1 мин, короткие плашки, плашки про программы — их делит SplitPlaque). Ровно одно из двух
// не nil, если w не nil.
func SplitPlate(w *WarningView) (board, text *WarningView) {
	if w == nil {
		return nil, nil
	}
	if w.Board != nil {
		return w, nil
	}
	return nil, w
}
