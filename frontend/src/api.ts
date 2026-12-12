// Единая точка обращения интерфейса к программе. Экраны не вызывают window.go напрямую:
// так их проще тестировать с подменой (__mocks__/backend.ts) и так сбои моста превращаются
// в простые слова в одном месте (lib/errors.ts, урок L-112).
//
// Мост даёт методы Call(команда, JSON запроса) -> JSON ответа, Mode(), StartScreen(), Version()
// и Finish(код).
// Типы запросов и ответов - types.ts (зеркало internal/ipc/commands.go). Массивы в ответах
// приводятся к пустым спискам: Go отдаёт nil-срез как null (урок L-22).
import { CallError, linkError, replyError } from "./lib/errors";
import { DEFAULT_BREAK } from "./lib/rest";
import type {
  Account,
  AddExtraReply,
  BreakRules,
  CardReply,
  ChildInfo,
  ChildRules,
  DiagReply,
  GetTodayReply,
  HelloReply,
  JournalEntry,
  ListEventsReply,
  ListEventsRequest,
  LoginDenied,
  LoginReply,
  MyTodayReply,
  StatsPeriod,
  Reply,
  SaveLimitsReply,
  SessionStateReply,
  SetChildrenRequest,
  SetupChild,
  UninstallCheckReply,
  WeekdayLimit,
  WindowMode,
  EndMode,
  AskMoreReply,
  CopyRulesReply,
  GetBonusReply,
  GetScheduleReply,
  GrantBonusReply,
  Interval,
  EndPauseReply,
  PausePreset,
  PauseReply,
  SaveScheduleReply,
  SpendBonusReply,
  UndoBonusReply,
  SetNoForbiddenReply,
  BonusChangeReply,
  ClearReply,
  CreatePromoReply,
  GeneratePromosRequest,
  GeneratePromosReply,
  ClearPromoHistoryReply,
  ListPromosReply,
  RedeemPromoReply,
  OpenLogsReply,
  OpenWindowReply,
  WindowKind,
  BonusRateReply,
  DecideProgramReply,
  ProgramCategory,
  ProgramsReply,
  ScanProgramsReply,
  SetupProgram,
  UndoProgramReply,
  WindowScreen,
  AddSiteReply,
  AddSitesReply,
  RestoreSitesReply,
  SiteDTO,
  ListSitesReply,
  RemoveSiteReply,
  RemoveSitesReply,
  SetAdultFilterReply,
  SetupSites,
  ListStartupReply,
  SetStartupReply,
  SiteKind,
  RemoteView,
} from "./types";

function bridge(): PCBlockApp {
  const app = window.go?.ui?.App;
  if (!app) {
    throw linkError();
  }
  return app;
}

/** Вызывает команду программы. Отказ и сбой связи приходят как CallError с текстом для человека. */
export async function call<Req extends object, Resp>(command: string, req?: Req): Promise<Resp> {
  let raw: string;
  try {
    raw = await bridge().Call(command, JSON.stringify(req ?? {}));
  } catch {
    throw linkError();
  }
  let reply: Reply;
  try {
    reply = JSON.parse(raw) as Reply;
  } catch {
    throw linkError();
  }
  if (!reply || typeof reply !== "object" || typeof reply.ok !== "boolean") {
    throw linkError();
  }
  if (!reply.ok) {
    throw replyError(reply);
  }
  return (reply.payload ?? {}) as Resp;
}

/** Разбирает отказ входа: сколько попыток осталось и сколько секунд ввод закрыт. */
export function loginDenied(e: unknown): LoginDenied | null {
  if (!(e instanceof CallError)) {
    return null;
  }
  const p = e.payload as Partial<LoginDenied> | undefined;
  if (p && typeof p.attemptsLeft === "number" && typeof p.pauseS === "number") {
    return { attemptsLeft: p.attemptsLeft, pauseS: p.pauseS };
  }
  return null;
}

async function viaBridge(method: "Mode" | "Version"): Promise<string> {
  try {
    return String(await bridge()[method]());
  } catch {
    throw linkError();
  }
}

/** Режим окна по ключу запуска (internal/launch). */
export async function mode(): Promise<WindowMode> {
  return (await viaBridge("Mode")) as WindowMode;
}

/**
 * Экран, на котором открыто окно родителя (ключ --screen, RM3-4): «programs» после «Попросить
 * сейчас» на плашке; «stats», «promos» — снимки окна в приёмке (B-63); "" — главный экран. Старый мост без метода и неизвестное значение дают "".
 */
export async function startScreen(): Promise<WindowScreen | ""> {
  const app = window.go?.ui?.App;
  if (!app?.StartScreen) {
    return "";
  }
  let raw: string;
  try {
    raw = String(await app.StartScreen());
  } catch {
    return "";
  }
  return raw === "programs" || raw === "stats" || raw === "promos" ? raw : "";
}

/** Версия программы для показа в окне. */
export function version(): Promise<string> {
  return viaBridge("Version");
}

// --- Общие -----------------------------------------------------------------

export function hello(): Promise<HelloReply> {
  return call("Hello");
}

// --- Мастер и администратор ---------------------------------------------------

export async function listAccounts(): Promise<Account[]> {
  const r = await call<object, { accounts?: Account[] | null }>("ListAccounts");
  return r.accounts ?? [];
}

/**
 * Лимиты для программы: у дня без полей игр - «игры без отдельного лимита» (R5). Иначе служба
 * прочитала бы отсутствие поля как «игры нельзя» (gamesMin 0). Поля видео (R6) дописываются тем же
 * способом, чтобы день всегда уходил целиком.
 */
export function withGames(limits: WeekdayLimit[]): WeekdayLimit[] {
  return limits.map((l) => ({ gamesMin: 0, gamesUnlimited: true, videoMin: 0, videoUnlimited: true, ...l }));
}

export async function setup(password: string, children: SetupChild[], programs?: SetupProgram[], sites?: SetupSites): Promise<void> {
  await call("Setup", {
    password,
    children: children.map((c) => ({ ...c, limits: withGames(c.limits) })),
    ...(programs?.length ? { programs } : {}),
    ...(sites ? { sites } : {}),
  });
}

export async function resetPassword(newPassword: string): Promise<void> {
  await call("ResetPassword", { newPassword });
}

export function uninstallCheck(password: string, forgot: boolean): Promise<UninstallCheckReply> {
  return call("UninstallCheck", { password, forgot });
}

// --- Родительская сессия -------------------------------------------------------

export function login(password: string): Promise<LoginReply> {
  return call("Login", { password });
}

export function sessionState(): Promise<SessionStateReply> {
  return call("SessionState");
}

export function extendSession(): Promise<SessionStateReply> {
  return call("ExtendSession");
}

export async function logout(): Promise<void> {
  await call("Logout");
}

export async function getToday(): Promise<GetTodayReply> {
  const r = await call<object, Partial<GetTodayReply>>("GetToday");
  // Старая служба без полей 0.8.4: запретных часов «нет», присутствие неизвестно, ждущих нет.
  const children = (r.children ?? []).map((c) => ({
    ...c,
    presenceNow: c.presenceNow ?? false,
    presenceText: c.presenceText ?? "",
    status: { ...c.status, forbidState: c.status?.forbidState ?? "none", forbidFrom: c.status?.forbidFrom ?? "", forbidTo: c.status?.forbidTo ?? "" },
  }));
  return { children, notices: r.notices ?? [], pendingNames: r.pendingNames ?? [], pendingTotal: r.pendingTotal ?? 0 };
}

export async function getChildRules(childId: number): Promise<ChildRules> {
  const r = await call<object, Omit<ChildRules, "limits"> & { limits?: WeekdayLimit[] | null }>("GetChildRules", {
    childId,
  });
  return { ...r, limits: r.limits ?? [], break: r.break ?? DEFAULT_BREAK };
}

/**
 * Сохранить лимиты (общий и игр) и, если заданы, режим «Когда время вышло» и «Отдых» (FR-16,
 * FR-18, FR-37). Пустые limits вместе с endMode или brk меняют только их.
 */
export async function saveLimits(childId: number, limits: WeekdayLimit[], endMode?: EndMode, brk?: BreakRules): Promise<SaveLimitsReply> {
  const r = await call<object, SaveLimitsReply & { rules: { limits?: WeekdayLimit[] | null } }>("SaveLimits", {
    childId,
    limits: withGames(limits),
    ...(endMode ? { endMode } : {}),
    ...(brk ? { break: brk } : {}),
  });
  return { ...r, rules: { ...r.rules, limits: r.rules.limits ?? [], break: r.rules.break ?? DEFAULT_BREAK } };
}

export function addExtra(childId: number, minutes: number): Promise<AddExtraReply> {
  return call("AddExtra", { childId, minutes });
}

/** Убавить доп. время ребёнку (R10, D-43). */
export function reduceExtra(childId: number, minutes: number): Promise<AddExtraReply> {
  return call("ReduceExtra", { childId, minutes });
}

/** Обнулить доп. время ребёнку (R10, D-43, «Убрать доп. время»). */
export function clearExtra(childId: number): Promise<AddExtraReply> {
  return call("ClearExtra", { childId });
}

export function undoExtra(childId: number, extraId: string): Promise<CardReply> {
  return call("UndoExtra", { childId, extraId });
}

export function clearBlock(childId: number): Promise<CardReply> {
  return call("ClearBlock", { childId });
}

/** Статистика выбранного ребёнка для родителя: «Итоги» за период (FR-23, D-44, D-61). */
export async function parentStats(childId: number, period: StatsPeriod = "today"): Promise<MyTodayReply> {
  const r = await call<object, Partial<MyTodayReply>>("ParentStats", { childId, period });
  return myTodayOf(r);
}

/** Прочитать состояние переключателя подробных логов (FR-25, D-42). */
export function getDiag(): Promise<DiagReply> {
  return call("GetDiag");
}

/** Включить или выключить подробные логи для диагностики (FR-25, D-42). */
export function setDiag(verbose: boolean): Promise<DiagReply> {
  return call("SetDiag", { verbose });
}

/** Страница журнала (FR-24, RM5-5): ребёнок, период, группа «Что», курсор «Показать ещё»; more -
 *  есть записи старше последней. */
export async function listEventsPage(req: Partial<ListEventsRequest> = {}): Promise<ListEventsReply> {
  const body: ListEventsRequest = {
    childId: req.childId ?? 0,
    fromMs: req.fromMs ?? 0,
    toMs: req.toMs ?? 0,
    group: req.group ?? "",
    beforeAtMs: req.beforeAtMs ?? 0,
    beforeId: req.beforeId ?? 0,
    limit: req.limit ?? 0,
  };
  const r = await call<object, { events?: JournalEntry[] | null; more?: boolean }>("ListEvents", body);
  return { events: r.events ?? [], more: r.more ?? false };
}

/** Записи журнала с фильтром - как listEventsPage, без признака «Показать ещё». */
export async function listEvents(req: Partial<ListEventsRequest> = {}): Promise<JournalEntry[]> {
  return (await listEventsPage(req)).events;
}

export async function changePassword(oldPassword: string, newPassword: string): Promise<void> {
  await call("ChangePassword", { oldPassword, newPassword });
}

export async function setChildren(req: Partial<SetChildrenRequest>): Promise<ChildInfo[]> {
  const body: SetChildrenRequest = { add: req.add ?? [], remove: req.remove ?? [], rename: req.rename ?? [] };
  const r = await call<object, { children?: ChildInfo[] | null }>("SetChildren", body);
  return r.children ?? [];
}

// --- Ребёнок о себе (только свой сеанс, только чтение) ------------------------------

/** «Сегодня», «Мои правила» и «Итоги» за период ребёнка. Пустые списки приходят как null: приводим к []. */
export async function myToday(period: StatsPeriod = "today"): Promise<MyTodayReply> {
  const r = await call<object, Partial<MyTodayReply>>("MyToday", { period });
  return myTodayOf(r);
}

/**
 * Пустые списки приходят как null, у старой службы нет итогов, периода, времени программ, столбиков,
 * нарушений и копилки за период: приводим к [], 0 и "".
 * Служба без периодов отвечает за сегодня: «Использовано» тогда берётся из статуса.
 */
function myTodayOf(r: Partial<MyTodayReply>): MyTodayReply {
  const status = r.status as MyTodayReply["status"];
  return {
    status,
    today: r.today ?? [],
    rules: r.rules ?? [],
    period: r.period ?? "today",
    usedS: r.usedS ?? status?.usedS ?? 0,
    gamesS: r.gamesS ?? 0,
    studyS: r.studyS ?? 0,
    videoS: r.videoS ?? 0,
    otherS: r.otherS ?? 0,
    allS: r.allS ?? 0,
    extraMin: r.extraMin ?? 0,
    bonusSpentMin: r.bonusSpentMin ?? 0,
    programs: r.programs ?? [],
    bars: r.bars ?? [],
    barsBy: r.barsBy ?? "day",
    violations: r.violations ?? [],
    bonus: r.bonus ?? [],
    statsSinceDay: r.statsSinceDay ?? "",
    statsSinceText: r.statsSinceText ?? "",
    violationsToday: r.violationsToday ?? 0,
  };
}

/** Ребёнок прочитал окно первого входа: больше его не показывать. */
export async function firstRunSeen(): Promise<void> {
  await call("FirstRunSeen");
}

/**
 * Закрывает окно с кодом выхода (мост Finish, Ruling 14). Вне окна программы, например в
 * браузерных снимках, метода нет, и тогда ничего не происходит.
 */
export async function finish(code: number): Promise<void> {
  const app = window.go?.ui?.App;
  if (!app?.Finish) {
    return;
  }
  try {
    await app.Finish(code);
  } catch {
    // Окно уже закрывается или моста нет: сказать ребёнку нечего.
  }
}

// --- M2: расписание, пауза, копилка ---------------------------------------

/** Запретные интервалы ребёнка (R7, FR-17). Пустой список приходит как null: приводим к []. */
export async function getSchedule(childId: number): Promise<GetScheduleReply> {
  const r = await call<object, Partial<GetScheduleReply>>("GetSchedule", { childId });
  return { childId: r.childId ?? childId, intervals: r.intervals ?? [] };
}

/** Сохранить интервалы ребёнка (R7). Служба нормализует и возвращает итог (FR-19). */
export async function saveSchedule(childId: number, intervals: Interval[]): Promise<SaveScheduleReply> {
  const r = await call<object, SaveScheduleReply & { intervals?: Interval[] | null }>("SaveSchedule", { childId, intervals });
  return { ...r, intervals: r.intervals ?? [] };
}

/** Пауза одному ребёнку (R11). */
export function pause(childId: number, preset: PausePreset): Promise<PauseReply> {
  return call("Pause", { childId, preset });
}

/** Закончить паузу ребёнка раньше срока (R11, D-96); паузы нет - ошибка «Паузы сейчас нет». */
export function endPause(childId: number): Promise<EndPauseReply> {
  return call("EndPause", { childId });
}

/** Начислить в копилку (FR-22). */
export function grantBonus(childId: number, minutes: number, reason: string): Promise<GrantBonusReply> {
  return call("GrantBonus", { childId, minutes, reason });
}

/** Отменить только что начисленное (10 с, FR-22). */
export function undoBonus(childId: number, bonusId: string): Promise<UndoBonusReply> {
  return call("UndoBonus", { childId, bonusId });
}

/** Баланс и история копилки (FR-22). Пустая история приходит как null: приводим к []. */
export async function getBonus(childId: number): Promise<GetBonusReply> {
  const r = await call<object, Partial<GetBonusReply>>("GetBonus", { childId });
  return { childId: r.childId ?? childId, balance: r.balance ?? 0, entries: r.entries ?? [] };
}

/** Скопировать правила с другого ребёнка (FR-33): результат кладётся в черновик приёмника. */
export async function copyRules(fromChildId: number, toChildId: number): Promise<CopyRulesReply> {
  const r = await call<object, CopyRulesReply & { limits?: WeekdayLimit[] | null; intervals?: Interval[] | null }>("CopyRules", {
    fromChildId,
    toChildId,
  });
  return { ...r, limits: r.limits ?? [], intervals: r.intervals ?? [], break: r.break ?? DEFAULT_BREAK };
}

/** «Попросить ещё» ребёнком с паролем родителя (FR-10). */
export function askMore(childId: number, minutes: number, password: string): Promise<AskMoreReply> {
  return call("AskMore", { childId, minutes, password });
}

/** «Взять из копилки» ребёнком без пароля (FR-11). */
export function spendBonus(childId: number, minutes: number): Promise<SpendBonusReply> {
  return call("SpendBonus", { childId, minutes });
}

// Фидбек-раунд 0.2.2.

/** Снять или вернуть запретные часы на сегодня (R24, D-51). */
export function setNoForbidden(childId: number, on: boolean): Promise<SetNoForbiddenReply> {
  return call("SetNoForbidden", { childId, on });
}

/** Обнулить копилку ребёнка (FR-22, D-46). */
export function clearBonus(childId: number): Promise<BonusChangeReply> {
  return call("ClearBonus", { childId });
}

/** «Очистить статистику» ребёнка (FR-38): учёт лимита на сегодня не меняется. */
export function clearStats(childId: number): Promise<ClearReply> {
  return call("ClearStats", { childId });
}

/** «Очистить журнал» ребёнка (FR-38): события без ребёнка остаются. */
export function clearJournal(childId: number): Promise<ClearReply> {
  return call("ClearJournal", { childId });
}

/** Убавить копилку на minutes минут, не ниже нуля (FR-22, D-46). */
export function reduceBonus(childId: number, minutes: number): Promise<BonusChangeReply> {
  return call("ReduceBonus", { childId, minutes });
}

/** Родитель создаёт промокод на время (R26, D-50). */
export function createPromo(code: string, minutes: number): Promise<CreatePromoReply> {
  return call("CreatePromo", { code, minutes });
}

/** Списки действующих и использованных промокодов (R26, D-50). */
export function listPromos(): Promise<ListPromosReply> {
  return call("ListPromos", {});
}

/** «Придумать коды» (FR-35, RM5-12): пачка разных кодов на одно число минут, вся или ничего. */
export function generatePromos(req: GeneratePromosRequest): Promise<GeneratePromosReply> {
  return call("GeneratePromos", { count: req.count, length: req.length, charset: req.charset, minutes: req.minutes });
}

/** «Очистить историю» промокодов (RM5-14): использованные удаляются, действующие остаются. */
export function clearPromoHistory(): Promise<ClearPromoHistoryReply> {
  return call("ClearPromoHistory", {});
}

/** Ребёнок вводит промокод — экран блокировки и раздел «Бонусы» (R26, D-50). */
export function redeemPromo(childId: number, code: string): Promise<RedeemPromoReply> {
  return call("RedeemPromo", { childId, code });
}

/** Просит службу открыть окно (Ruling 19): из окна ребёнка - «Настройки для родителя» (D-53). */
export function openWindow(kind: WindowKind, screen?: WindowScreen): Promise<OpenWindowReply> {
  return call("OpenWindow", screen ? { kind, screen } : { kind });
}

/** Открыть папку с логами в проводнике (FR-25, D-48). */
export function openLogs(): Promise<OpenLogsReply> {
  return call("OpenLogs", {});
}

/** Прочитать настройку автобонуса N (R25, D-49). */
export function getBonusRate(): Promise<BonusRateReply> {
  return call("GetBonusRate", {});
}

/** Задать настройку автобонуса N (R25, D-49). */
export function setBonusRate(minutes: number): Promise<BonusRateReply> {
  return call("SetBonusRate", { minutes });
}

// --- M3: программы (FR-20, FR-2) -------------------------------------------

/** Пустые списки «Программ» приходят как null: приводим к []. */
function programsOf(r: Partial<ProgramsReply> | undefined | null): ProgramsReply {
  return {
    pending: (r?.pending ?? []).map((p) => ({ ...p, byChild: p.byChild ?? [] })),
    programs: r?.programs ?? [],
    children: r?.children ?? [],
  };
}

/** «Программы»: ждут решения и все программы со временем за неделю. */
export async function listPrograms(): Promise<ProgramsReply> {
  return programsOf(await call<object, Partial<ProgramsReply>>("ListPrograms"));
}

/** Решение по ждущей программе: «Игра», «Учёба», «Прочее» или «Запретить». */
export async function decideProgram(path: string, category: ProgramCategory): Promise<DecideProgramReply> {
  const r = await call<object, DecideProgramReply>("DecideProgram", { path, category });
  return { ...r, programs: programsOf(r.programs) };
}

/** Смена категории отмеченных программ (массовое изменение). */
export async function setProgramsCategory(paths: string[], category: ProgramCategory): Promise<DecideProgramReply> {
  const r = await call<object, DecideProgramReply>("SetProgramsCategory", { paths, category });
  return { ...r, programs: programsOf(r.programs) };
}

/** «Скрыть» или «Показать» программы списка (D-57); ответ с «Отменить» 10 с. */
export async function setProgramsHidden(paths: string[], hidden: boolean): Promise<DecideProgramReply> {
  const r = await call<object, DecideProgramReply>("SetProgramsHidden", { paths, hidden });
  return { ...r, programs: programsOf(r.programs) };
}

/** «Переименовать» программу (D-59): своё название, "" - снова из файла; ответ с «Отменить» 10 с. */
export async function renameProgram(path: string, name: string): Promise<DecideProgramReply> {
  const r = await call<object, DecideProgramReply>("RenameProgram", { path, name });
  return { ...r, programs: programsOf(r.programs) };
}

/** «Отменить» решения по программам (10 с). */
export async function undoProgram(undoId: string): Promise<UndoProgramReply> {
  const r = await call<object, UndoProgramReply>("UndoProgram", { undoId });
  return { ...r, programs: programsOf(r.programs) };
}

// --- Группы программ (FR-50, D-129) ------------------------------------------

/** «Объединить» (8.3.4 п. 6): отмеченные программы в новую группу; отказ названия — у поля name. */
export async function groupCreate(name: string, paths: string[]): Promise<DecideProgramReply> {
  const r = await call<object, DecideProgramReply>("GroupCreate", { name, paths });
  return { ...r, programs: programsOf(r.programs) };
}

/** «Добавить в группу» (FR-50): отмеченные программы получают решение группы. */
export async function groupAdd(groupId: number, paths: string[]): Promise<DecideProgramReply> {
  const r = await call<object, DecideProgramReply>("GroupAdd", { groupId, paths });
  return { ...r, programs: programsOf(r.programs) };
}

/** «Разъединить» (8.3.4 п. 9): участники снова отдельными строками с категорией группы. */
export async function groupUngroup(groupId: number): Promise<DecideProgramReply> {
  const r = await call<object, DecideProgramReply>("GroupUngroup", { groupId });
  return { ...r, programs: programsOf(r.programs) };
}

/** «Отменить» объединения, добавления или разъединения (10 с; слот отмены общий с решениями). */
export async function groupUndo(undoId: string): Promise<UndoProgramReply> {
  const r = await call<object, UndoProgramReply>("GroupUndo", { undoId });
  return { ...r, programs: programsOf(r.programs) };
}

/** Шаг мастера «Программы»: программы компьютера с предложенной категорией. */
export async function scanPrograms(): Promise<ScanProgramsReply> {
  const r = await call<object, Partial<ScanProgramsReply>>("ScanPrograms");
  return { programs: r.programs ?? [] };
}

// --- M4: сайты (FR-21) ------------------------------------------------------

/** Пустые списки «Сайтов» приходят как null: приводим к []. */
function sitesOf(r: Partial<ListSitesReply> | undefined | null): ListSitesReply {
  return {
    sites: r?.sites ?? [],
    children: r?.children ?? [],
    blockedMax: r?.blockedMax ?? 0,
    adultSource: r?.adultSource ?? "",
  };
}

/** «Сайты»: три списка и переключатели «18+» детей. */
export async function listSites(): Promise<ListSitesReply> {
  return sitesOf(await call<object, Partial<ListSitesReply>>("ListSites"));
}

/** Добавить домен (или вставленный адрес) в список; домен из другого списка переносится. */
export async function addSite(domain: string, kind: SiteKind): Promise<AddSiteReply> {
  const r = await call<object, AddSiteReply>("AddSite", { domain, kind });
  return { ...r, sites: sitesOf(r.sites) };
}

/** Удалить домен; «Отменить» - addSite(domain, kind) из ответа. */
export async function removeSite(domain: string): Promise<RemoveSiteReply> {
  const r = await call<object, RemoveSiteReply>("RemoveSite", { domain });
  return { ...r, sites: sitesOf(r.sites) };
}

/** Вставить несколько адресов (по одному в строке) в список (8.3.5 п.2, B-49). */
export async function addSites(text: string, kind: SiteKind): Promise<AddSitesReply> {
  const r = await call<object, AddSitesReply>("AddSites", { text, kind });
  return { ...r, added: r.added ?? [], rejected: r.rejected ?? [], fieldError: r.fieldError ?? "", sites: sitesOf(r.sites) };
}

/** Удалить отмеченные домены; «Отменить» - restoreSites доменов removed. */
export async function removeSites(domains: string[]): Promise<RemoveSitesReply> {
  const r = await call<object, RemoveSitesReply>("RemoveSites", { domains });
  return { ...r, removed: r.removed ?? [], sites: sitesOf(r.sites) };
}

/** «Отменить» удаление (B-65): каждый сайт в свой прежний список одним запросом. */
export async function restoreSites(sites: SiteDTO[]): Promise<RestoreSitesReply> {
  const r = await call<object, RestoreSitesReply>("RestoreSites", { sites });
  return { ...r, sites: sitesOf(r.sites) };
}

/** «Блокировать сайты 18+» ребёнку. */
export async function setAdultFilter(childId: number, on: boolean): Promise<SetAdultFilterReply> {
  const r = await call<object, SetAdultFilterReply>("SetAdultFilter", { childId, on });
  return { ...r, sites: sitesOf(r.sites) };
}

/**
 * Вкладка «Автозагрузка» ребёнка (FR-39, 8.3.11); refresh - служба запускает проверку Windows и
 * отвечает, не дожидаясь её (checking = true). Блоки всегда списки, не null (L-22).
 */
export async function listStartup(childId: number, refresh = false): Promise<ListStartupReply> {
  const r = await call<object, ListStartupReply>("ListStartup", refresh ? { childId, refresh: true } : { childId });
  return {
    pending: r.pending ?? [],
    own: r.own ?? [],
    shared: r.shared ?? [],
    checkedAt: r.checkedAt ?? 0,
    checking: r.checking === true,
  };
}

/** Включить или выключить запись автозагрузки ребёнку; ответ - строка с решением службы и сообщение. */
export function setStartup(childId: number, id: number, on: boolean): Promise<SetStartupReply> {
  return call("SetStartup", { childId, id, on });
}

// --- M7: блок «Телефон» (FR-40, commands_m7.go) -------------------------------

/** Ответ блока «Телефон»: этап привязки всегда объект, телефона нет - поле отсутствует (не null, L-22). */
function remoteOf(r: Partial<RemoteView> | null | undefined): RemoteView {
  const pair = r?.pair;
  const view: RemoteView = {
    enabled: r?.enabled === true,
    url: r?.url ?? "",
    state: r?.state ?? "off",
    lastOkMs: r?.lastOkMs ?? 0,
    error: r?.error ?? "",
    pair: {
      stage: pair?.stage ?? "idle",
      code: pair?.code ?? "",
      expiresMs: pair?.expiresMs ?? 0,
      sas: pair?.sas ?? "",
      phoneName: pair?.phoneName ?? "",
      error: pair?.error ?? "",
    },
  };
  if (r?.phone) view.phone = { name: r.phone.name ?? "", pairedAtMs: r.phone.pairedAtMs ?? 0 };
  return view;
}

/** Состояние связи с телефоном. */
export async function getRemote(): Promise<RemoteView> {
  return remoteOf(await call<object, RemoteView>("GetRemote", {}));
}

/** Включить или выключить связь и задать адрес сервера; неверный адрес - отказ с полем "url". */
export async function setRemote(enabled: boolean, url: string): Promise<RemoteView> {
  return remoteOf(await call<object, RemoteView>("SetRemote", { enabled, url }));
}

/** «Подключить телефон»: служба запрашивает код у сервера (этап starting, затем code). */
export async function remotePairStart(): Promise<RemoteView> {
  return remoteOf(await call<object, RemoteView>("RemotePairStart", {}));
}

/** «Отмена» привязки. */
export async function remotePairCancel(): Promise<RemoteView> {
  return remoteOf(await call<object, RemoteView>("RemotePairCancel", {}));
}

/** «Совпадает» (match = true) или «Не совпадает» на этапе сверки числа. */
export async function remotePairConfirm(match: boolean): Promise<RemoteView> {
  return remoteOf(await call<object, RemoteView>("RemotePairConfirm", { match }));
}

/** «Отвязать» телефон. */
export async function remoteUnpair(): Promise<RemoteView> {
  return remoteOf(await call<object, RemoteView>("RemoteUnpair", {}));
}
