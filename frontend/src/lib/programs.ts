// Экран «Программы» (FR-20, ТЗ 8.3.4): подписи категорий, путь, «Запускали: …», время за неделю,
// поиск, фильтр и сортировка списка. Только показ: категорию и решение считает служба.
import { formatDuration, formatEventTime, formatHour } from "./format";
import type { PendingChildDTO, ProgramCategory, ProgramDTO } from "../types";

/** Категория, которую родитель может выбрать; «system» не показывается и не выбирается. */
export type ParentCategory = Exclude<ProgramCategory, "system">;

/** Кнопки решения у ждущей программы (8.3.4 п.1). */
export const DECISIONS: { category: ParentCategory; label: string }[] = [
  { category: "games", label: "Игра" },
  { category: "study", label: "Учёба" },
  { category: "other", label: "Прочее" },
  { category: "blocked", label: "Запретить" },
];

/**
 * Легенда кнопок решения под «Решение действует для всех детей» (B-39): что значит каждая кнопка.
 * Тексты повторяют правила ядра: учёба не тратит лимит (R3), игры идут и в лимит игр, и в общее
 * время (R5), запрещённая закрывается (R13). Строка легенды: подпись кнопки из DECISIONS, двоеточие
 * и этот смысл.
 */
export const DECISION_HINTS: Record<ParentCategory, string> = {
  games: "время идёт в лимит игр и в общее время",
  study: "время не тратит лимит",
  other: "время идёт в общее время",
  blocked: "программа будет закрываться сразу после запуска",
};

/** Выбор категории в строке списка и в панели «Выбрано: N». */
export const CATEGORY_OPTIONS: { category: ParentCategory; label: string }[] = [
  { category: "games", label: "Игры" },
  { category: "study", label: "Учёба" },
  { category: "other", label: "Прочее" },
  { category: "blocked", label: "Запрещено" },
];

/** Фильтр списка: «Все», категория или «Скрытые» (D-57: скрытые видны только там). */
export type ProgramFilter = "all" | ParentCategory | "hidden";

/** Кнопки фильтра; у «Скрытые» число скрытых, когда они есть: «Скрытые (3)» (B-43 п.2). */
export function filtersFor(hiddenCount: number): { id: ProgramFilter; label: string }[] {
  return [
    { id: "all", label: "Все" },
    ...CATEGORY_OPTIONS.map((o) => ({ id: o.category, label: o.label })),
    { id: "hidden", label: hiddenCount > 0 ? `Скрытые (${hiddenCount})` : "Скрытые" },
  ];
}

/**
 * Пояснение под «Все программы» (B-43 п.3): что делает «Скрыть» (FR-20, D-57, D-63) и почему у
 * запрещённой её нет (RF9-5: запрет сильнее скрытия).
 */
export const HIDE_LEAD =
  "Скрытая программа пропадает из списка и статистики, не закрывается и не тратит время. Вернуть её можно в фильтре «Скрытые». Запрещённую скрыть нельзя";

/** Ячейка действия запрещённой программы вместо кнопки «Скрыть» (RF9-5). */
export const NO_HIDE = "Скрыть нельзя";

/** Почему «Применить» недоступна, пока категория не выбрана (ТЗ 8.0 п.5). */
export const APPLY_HINT = "Сначала выберите категорию";

/** Слово категории в сообщении «SuperGame: игра» и в пометке «… Было: игра». */
const CATEGORY_WORD: Record<ParentCategory, string> = {
  games: "игра",
  study: "учёба",
  other: "прочее",
  blocked: "запрещена",
};

function isParentCategory(c: string): c is ParentCategory {
  return Object.prototype.hasOwnProperty.call(CATEGORY_WORD, c);
}

/** «Игры», «Учёба», «Прочее», «Запрещено»; у системной категории подписи нет. */
export function categoryTitle(category: ProgramCategory): string {
  return CATEGORY_OPTIONS.find((o) => o.category === category)?.label ?? "";
}

/**
 * «Файл изменился, проверьте решение. Было: игра», если файл программы сменился после решения
 * родителя (RM3-12): программа снова ждёт решения, прежнее показано для сравнения.
 */
export function wasCategoryText(was: string): string {
  const w = was.trim();
  if (w === "" || w === "system") return "";
  const word = isParentCategory(w) ? CATEGORY_WORD[w] : w.toLowerCase();
  return `Файл изменился, проверьте решение. Было: ${word}`;
}

/** Заглушка издателя (FR-20): та же строка, что присылает служба (programs.go textNoPublisher). */
export const NO_PUBLISHER = "Без подписи издателя";

/** Подсказка под заглушкой в «Ждут решения» (B-39, P1-R2): там родитель решает по файлу. */
export const NO_PUBLISHER_HINT = "Издатель неизвестен: проверьте, откуда этот файл";

/** Издатель из свойств файла или «Без подписи издателя» (RM3-3). */
export function publisherText(publisher: string): string {
  const p = publisher.trim();
  return p === "" ? NO_PUBLISHER : p;
}

/** «Stalker2 скрыта» / «Stalker2 снова в списке» (8.3.4 п.4); служба присылает такое же, это запасной текст. */
export function hiddenMessage(name: string, hidden: boolean): string {
  return hidden ? `${name} скрыта` : `${name} снова в списке`;
}

/** Наибольшая длина своего названия в символах (D-59). */
export const MAX_NAME_CHARS = 60;
export const NAME_TOO_LONG = "Название до 60 символов";

/**
 * Ошибка своего названия, как её проверит служба (D-59): после обрезки пробелов не длиннее 60
 * символов и без переводов строки; пустое - сброс к названию из файла (не ошибка). "" - годится.
 */
export function nameError(draft: string): string {
  const t = draft.trim();
  if (/[\u0000-\u001f\u007f-\u009f]/.test(t) || Array.from(t).length > MAX_NAME_CHARS) return NAME_TOO_LONG;
  return "";
}

/** «SuperGame: игра» (8.3.4 п.2); служба присылает такое же, это запасной текст. */
export function decisionMessage(name: string, category: ParentCategory): string {
  return `${name}: ${CATEGORY_WORD[category]}`;
}

/**
 * Длинный путь обрезан по центру: начало, «…», конец с именем файла (и папкой над ним, если
 * помещается). Имя файла всегда целиком (FB-9/FB-11: по нему родитель отличает запускалку от игры):
 * начало сокращается вплоть до диска. Итог не длиннее max знаков, если имя файла туда помещается;
 * иначе «диск…\имя файла» целиком.
 */
export function shortenPath(path: string, max: number): string {
  if (path.length <= max) return path;
  const room = max - 1;
  const parts = path.split("\\");
  if (parts.length < 2) return `${path.slice(0, room - Math.floor(room / 2)).trimEnd()}…${path.slice(path.length - Math.floor(room / 2)).trimStart()}`;
  const file = `\\${parts[parts.length - 1]}`;
  const withParent = parts.length > 2 ? `\\${parts[parts.length - 2]}${file}` : "";
  const tail = withParent && withParent.length <= room * 0.6 ? withParent : file;
  const head = path.slice(0, Math.max(room - tail.length, parts[0].length));
  const shown = `${head.trimEnd()}…${tail.trimStart()}`;
  // Пробел из середины имени вплотную к «…» читается как «очень …\»: его убираем. Сокращение,
  // которое не короче самого пути, не нужно.
  return shown.length < path.length ? shown : path;
}

/** Короче этого путь не обрезается: остаются диск, «…» и имя файла. */
const MIN_PATH_CHARS = 12;

/**
 * Путь под ширину строки: самый длинный вид shortenPath (не длиннее max), для которого fits
 * отвечает «помещается». Единственный способ обрезки пути на экране: CSS-многоточие поверх уже
 * обрезанного пути дало бы второе «…» и пробел перед ним. Не помещается ничего — самый короткий
 * вид («диск…\имя файла»): имя файла не режется, при нехватке места его переносит вёрстка.
 */
export function fitPath(path: string, max: number, fits: (shown: string) => boolean): string {
  let last = "";
  for (let n = Math.min(max, path.length); n >= MIN_PATH_CHARS; n--) {
    const shown = shortenPath(path, n);
    if (shown === last) continue;
    last = shown;
    if (fits(shown)) return shown;
  }
  return shortenPath(path, MIN_PATH_CHARS);
}

/** Короче этого название не обрезается: несколько букв и «…». */
const MIN_NAME_CHARS = 4;

/** Название не длиннее n знаков: длинное обрезано с конца, «…» одно, пробел перед ним убран. */
export function clipName(name: string, n: number): string {
  const chars = Array.from(name);
  if (chars.length <= n) return name;
  return `${chars.slice(0, Math.max(n - 1, 1)).join("").trimEnd()}…`;
}

/**
 * Название под ширину строки (одна строка): целиком, если помещается, иначе самый длинный вид
 * clipName, для которого fits отвечает «помещается». Единственный способ обрезки названий на экране
 * (PL-22): CSS-многоточие поверх дало бы второе «…». Не помещается ничего — самый короткий.
 */
export function fitName(name: string, fits: (shown: string) => boolean): string {
  if (fits(name)) return name;
  for (let n = Array.from(name).length - 1; n >= MIN_NAME_CHARS; n--) {
    const shown = clipName(name, n);
    if (fits(shown)) return shown;
  }
  return clipName(name, MIN_NAME_CHARS);
}

/** «1 раз», «2 раза», «5 раз». */
export function timesWord(n: number): string {
  const mod100 = n % 100;
  const mod10 = n % 10;
  if (mod100 >= 11 && mod100 <= 14) return "раз";
  if (mod10 >= 2 && mod10 <= 4) return "раза";
  return "раз";
}

const DAY_MS = 86_400_000;

/** Номер местных суток момента: для «сегодня» и «вчера». */
function dayNumber(ms: number, tzOffsetMin: number): number {
  return Math.floor((ms + tzOffsetMin * 60_000) / DAY_MS);
}

/** «сегодня 09:05», «вчера 18:40», иначе «28 окт, 23:30». */
export function whenText(ms: number, nowMs: number, tzOffsetMin: number): string {
  const diff = dayNumber(nowMs, tzOffsetMin) - dayNumber(ms, tzOffsetMin);
  const clock = formatHour(Math.floor((((ms + tzOffsetMin * 60_000) % DAY_MS) + DAY_MS) % DAY_MS / 60_000));
  if (diff === 0) return `сегодня ${clock}`;
  if (diff === 1) return `вчера ${clock}`;
  return formatEventTime(ms, tzOffsetMin);
}

/** «Запускали: Миша 3 раза, Аня 1 раз; последняя попытка вчера 18:40». */
export function attemptsText(
  byChild: PendingChildDTO[],
  attempts: number,
  lastAttemptAt: number,
  nowMs: number,
  tzOffsetMin: number,
): string {
  let who = "";
  if (byChild.length > 0) {
    who = `Запускали: ${byChild.map((c) => `${c.name} ${c.attempts} ${timesWord(c.attempts)}`).join(", ")}`;
  } else if (attempts > 0) {
    who = `Запускали ${attempts} ${timesWord(attempts)}`;
  }
  if (who === "") return "";
  if (lastAttemptAt <= 0) return who;
  return `${who}; последняя попытка ${whenText(lastAttemptAt, nowMs, tzOffsetMin)}`;
}

/** Время всех детей за 7 дней: «2 ч 05 мин»; не запускали за неделю: «нет». */
export function weekText(seconds: number): string {
  if (seconds <= 0) return "нет";
  if (seconds < 60) return "меньше минуты";
  return formatDuration(seconds);
}

/** Ячейка «За неделю»: время скрытой не считается совсем (R2, D-63), пустая ячейка выглядела бы сбоем. */
export function weekCell(p: ProgramDTO): string {
  return p.hidden === true ? "не считается" : weekText(p.weekS);
}

export interface ProgramSort {
  key: "name" | "week";
  dir: "asc" | "desc";
}

export interface ProgramView {
  query: string;
  filter: ProgramFilter;
  sort: ProgramSort;
}

/** Порядок названий как у службы: без учёта регистра, латиница раньше кириллицы. */
function byName(a: ProgramDTO, b: ProgramDTO): number {
  return a.name.localeCompare(b.name, "en", { sensitivity: "base" }) || a.path.localeCompare(b.path, "en");
}

/** Строка подходит фильтру: скрытые только в «Скрытых», в остальных фильтрах их нет (D-57). */
function matchesFilter(p: ProgramDTO, filter: ProgramFilter): boolean {
  if (filter === "hidden") return p.hidden === true;
  if (p.hidden === true) return false;
  return filter === "all" || p.category === filter;
}

/** Поиск по названию, имени файла и пути; путь строки группы («group:3») родитель не видит и не ищет. */
function matchesQuery(p: ProgramDTO, q: string): boolean {
  if (p.name.toLowerCase().includes(q) || (p.fileName ?? "").toLowerCase().includes(q)) return true;
  if (isGroupRow(p)) return (p.members ?? []).some((m) => matchesQuery(m, q));
  return p.path.toLowerCase().includes(q);
}

/** Строки списка «Все программы»: без системных, с поиском (группа — и по участникам), фильтром и сортировкой. */
export function visiblePrograms(list: ProgramDTO[], view: ProgramView): ProgramDTO[] {
  const q = view.query.trim().toLowerCase();
  const shown = list.filter((p) => p.category !== "system" && matchesFilter(p, view.filter) && (q === "" || matchesQuery(p, q)));
  const sign = view.sort.dir === "asc" ? 1 : -1;
  return shown.sort((a, b) => {
    if (view.sort.key === "week" && a.weekS !== b.weekS) {
      return sign * (a.weekS - b.weekS);
    }
    return view.sort.key === "name" ? sign * byName(a, b) : byName(a, b);
  });
}

// --- Группы программ (FR-50, D-129, ТЗ 8.3.4 п. 6–9) -----------------------------------------

/** Начало пути строки группы, как ipc.GroupPathPrefix: «group:3». */
export const GROUP_PATH_PREFIX = "group:";

/** Наибольшая длина названия группы в символах, как ipc.MaxGroupName. */
export const MAX_GROUP_NAME = 60;

/** Номер группы по пути строки группы, как ipc.GroupOfPath; не строка группы — 0. */
export function groupIdOf(path: string): number {
  if (!path.startsWith(GROUP_PATH_PREFIX)) return 0;
  const rest = path.slice(GROUP_PATH_PREFIX.length);
  return /^[1-9][0-9]*$/.test(rest) ? Number(rest) : 0;
}

/** Строка группы в списке (путь «group:N»); участник группы несёт groupId, но строкой группы не является. */
export function isGroupRow(p: ProgramDTO): boolean {
  return groupIdOf(p.path) > 0;
}

/** «1 программа», «3 программы», «5 программ»: под названием группы мелко. */
export function membersText(n: number): string {
  const mod100 = n % 100;
  const mod10 = n % 10;
  if (mod100 >= 11 && mod100 <= 14) return `${n} программ`;
  if (mod10 === 1) return `${n} программа`;
  if (mod10 >= 2 && mod10 <= 4) return `${n} программы`;
  return `${n} программ`;
}

// Причины недоступности «Объединить» и «Добавить в группу» (ТЗ 8.0 п. 5): те же тексты, что отказы
// службы (internal/service/groups.go), окно говорит их заранее, рядом с кнопкой.
export const MERGE_NEED_TWO = "Отметьте две программы или больше";
export const MERGE_PENDING = "Сначала решите, что это за программа";
export const MERGE_HIDDEN = "Сначала покажите скрытую программу";
export const GROUP_NESTED = "Группу нельзя добавить в другую группу";
export const ADD_NO_GROUPS = "Групп пока нет: сначала объедините программы";
export const ADD_PICK = "Отметьте программы, которые нужно добавить";

/** Строка группы среди отмеченных для «Объединить» (FR-50, П8). */
export function mergeUseAdd(groupName: string): string {
  return `Чтобы добавить программы в «${groupName}», нажмите «Добавить в группу»`;
}

/** Причина, по которой программа не может стать участником: ждёт решения или скрыта; "" — может. */
function memberReason(p: ProgramDTO, pending: ReadonlySet<string>): string {
  if (pending.has(p.path)) return MERGE_PENDING;
  if (p.hidden === true) return MERGE_HIDDEN;
  return "";
}

/**
 * Почему «Объединить» недоступна для отмеченных (в порядке отметки, как проверяет служба): строка
 * группы, ждущая решения, скрытая; меньше двух — «две или больше». "" — доступна.
 */
export function mergeBlockReason(selected: ProgramDTO[], pending: ReadonlySet<string>): string {
  for (const p of selected) {
    if (isGroupRow(p)) return mergeUseAdd(p.name);
    const why = memberReason(p, pending);
    if (why) return why;
  }
  return selected.length < 2 ? MERGE_NEED_TWO : "";
}

/**
 * Почему «Добавить в группу» недоступна: групп нет; отмечены две группы; ждущая или скрытая; отмечена
 * только группа (добавлять нечего). Одна отмеченная группа рядом с программами — та группа, куда их
 * добавляют. "" — доступна.
 */
export function addBlockReason(selected: ProgramDTO[], pending: ReadonlySet<string>, groups: ProgramDTO[]): string {
  if (groups.length === 0) return ADD_NO_GROUPS;
  if (selected.filter(isGroupRow).length > 1) return GROUP_NESTED;
  let plain = 0;
  for (const p of selected) {
    if (isGroupRow(p)) continue;
    const why = memberReason(p, pending);
    if (why) return why;
    plain += 1;
  }
  return plain === 0 ? ADD_PICK : "";
}

/** Группы для «Добавить в группу»: видимые строки групп по названию (скрытые родитель в списке не видит). */
export function groupChoices(list: ProgramDTO[]): ProgramDTO[] {
  return list
    .filter((p) => isGroupRow(p) && p.hidden !== true && p.category !== "system")
    .sort((a, b) => a.name.localeCompare(b.name, "ru", { sensitivity: "base" }) || a.path.localeCompare(b.path, "en"));
}

/**
 * Вопрос перед «Объединить», если категории отмеченных разные (8.3.4 п. 6): группе — категория первой
 * отмеченной. Категории одинаковые — "" (без вопроса).
 */
export function mergeCategoryNote(selected: ProgramDTO[]): string {
  if (selected.length === 0) return "";
  const first = selected[0].category;
  if (selected.every((p) => p.category === first)) return "";
  return `У программ разные категории. Группе будет «${categoryTitle(first)}»`;
}

/** Ошибка названия группы у поля, как проверит служба (groupName): 1–60 символов после обрезки пробелов. */
export function groupNameError(draft: string): string {
  const t = draft.trim();
  if (t === "") return "Введите название";
  if (Array.from(t).length > MAX_GROUP_NAME) return "Не длиннее 60 символов";
  return "";
}

/** Подтверждение «Разъединить» (8.3.4 п. 9). */
export function ungroupQuestion(groupName: string): string {
  return `Разъединить «${groupName}»? Программы снова будут отдельными строками`;
}

/**
 * Отмеченные строки в порядке отметки (Set хранит порядок добавления): первая отмеченная даёт группе
 * категорию и предложенное название (8.3.4 п. 6). Отмеченные вне показанного списка не входят.
 */
export function orderedSelection(selected: Iterable<string>, shown: ProgramDTO[]): ProgramDTO[] {
  const byPath = new Map(shown.map((p) => [p.path, p]));
  const out: ProgramDTO[] = [];
  for (const path of selected) {
    const p = byPath.get(path);
    if (p) out.push(p);
  }
  return out;
}
