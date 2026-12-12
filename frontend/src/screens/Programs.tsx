import { Fragment, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import {
  decideProgram,
  groupAdd,
  groupCreate,
  groupUndo,
  groupUngroup,
  listPrograms,
  renameProgram,
  setProgramsCategory,
  setProgramsHidden,
  undoProgram,
} from "../api";
import Dialog from "../components/Dialog";
import { LineText, useFitted } from "../components/FitText";
import Notice from "../components/Notice";
import UndoLine from "../components/UndoLine";
import { errorField, errorText } from "../lib/errors";
import { localOffsetMin } from "../lib/format";
import {
  APPLY_HINT,
  CATEGORY_OPTIONS,
  MERGE_HIDDEN,
  DECISIONS,
  DECISION_HINTS,
  HIDE_LEAD,
  NO_HIDE,
  NO_PUBLISHER,
  NO_PUBLISHER_HINT,
  attemptsText,
  categoryTitle,
  decisionMessage,
  filtersFor,
  hiddenMessage,
  fitPath,
  addBlockReason,
  groupChoices,
  groupIdOf,
  groupNameError,
  isGroupRow,
  membersText,
  mergeBlockReason,
  mergeCategoryNote,
  nameError,
  orderedSelection,
  publisherText,
  shortenPath,
  ungroupQuestion,
  visiblePrograms,
  wasCategoryText,
  weekCell,
  type ParentCategory,
  type ProgramFilter,
  type ProgramSort,
} from "../lib/programs";
import type { PendingProgramDTO, ProgramDTO, ProgramsReply } from "../types";

interface Props {
  /** С какого фильтра открыть список (ссылка «Учебных программ пока нет…» ведёт на «Учёба»). */
  initialFilter?: ProgramFilter;
}

/** Предел длины пути в знаках: у ждущей программы строка шире, чем в таблице. */
const PENDING_PATH_MAX = 80;
const ROW_PATH_MAX = 40;
const UNDO_MS = 10_000;
// Тексты те же, что у службы (handlers_m3.go): запрещённую скрыть нельзя (RF9-5), то же название.
const HIDE_BLOCKED_ONE = "Запрещённую программу нельзя скрыть: сначала разрешите её";
const HIDE_BLOCKED_MANY = "Запрещённые программы нельзя скрыть: сначала разрешите их";
const NAME_UNCHANGED = "Название не изменилось";

interface Feedback {
  seq: number;
  text: string;
  error: boolean;
  /** group — отмена объединения, добавления или разъединения (GroupUndo). */
  undo?: { undoId: string; ms: number; group?: boolean };
}

/** Что сейчас в пути к службе: пока запрос идёт, остальные действия недоступны. */
type Busy =
  | { kind: "decide"; path: string; category: ParentCategory }
  | { kind: "row"; path: string }
  | { kind: "bulk"; hide?: boolean }
  | { kind: "group" }
  | { kind: "undo" };

/**
 * Окно групп (FR-50, 8.3.4 п. 6–9): вопрос про разные категории, «Название группы», выбор группы
 * для «Добавить в группу», подтверждение «Разъединить». picked — отмеченные в порядке отметки.
 */
type GroupDialog =
  | { kind: "mergeAsk"; picked: ProgramDTO[]; note: string }
  | { kind: "mergeName"; picked: ProgramDTO[]; error: string; errorSeq: number }
  | { kind: "add"; picked: ProgramDTO[]; groupId: number }
  | { kind: "ungroup"; group: ProgramDTO };

/** Куда поставить фокус после ответа: элемент, на котором он был, мог исчезнуть. */
type FocusTo =
  | { to: "pending"; index: number }
  | { to: "path"; path: string; category?: ParentCategory; index?: number }
  | { to: "selectAll" }
  | { to: "rename"; path: string };

/** Последняя отменяемая операция: куда вернуть фокус после «Отменить». */
type LastOp = { kind: "one"; path: string } | { kind: "bulk" } | { kind: "group"; path: string };

/** Экран «Программы» (FR-20, сценарий 8.3.4): ждут решения и все программы. */
export default function Programs({ initialFilter = "all" }: Props) {
  const [data, setData] = useState<ProgramsReply | null>(null);
  const [loadError, setLoadError] = useState("");
  const [busy, setBusyState] = useState<Busy | null>(null);
  const [feedback, setFeedback] = useState<Feedback | null>(null);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<ProgramFilter>(initialFilter);
  const [sort, setSort] = useState<ProgramSort>({ key: "name", dir: "asc" });
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const [bulkCategory, setBulkCategory] = useState<ParentCategory | "">("");
  /** Строка, где сейчас поле названия (D-59): одна за раз; ошибка — у поля. */
  const [editing, setEditing] = useState<{ path: string; error: string } | null>(null);
  const [dialog, setDialog] = useState<GroupDialog | null>(null);
  /** Раскрытые строки групп (8.3.4 п. 7): путь «group:N». */
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set());
  const alive = useRef(true);
  const seq = useRef(0);
  const busyRef = useRef(false);
  const root = useRef<HTMLElement>(null);
  const focusTo = useRef<FocusTo | null>(null);
  const lastOp = useRef<LastOp | null>(null);

  const load = useCallback(async () => {
    setLoadError("");
    try {
      const reply = await listPrograms();
      if (alive.current) setData(reply);
    } catch (e) {
      if (alive.current) setLoadError(errorText(e));
    }
  }, []);

  useEffect(() => {
    alive.current = true;
    void load();
    return () => {
      alive.current = false;
    };
  }, [load]);

  // Фокус после ответа службы: на следующую ждущую, на ту же строку или на заголовок списка.
  useLayoutEffect(() => {
    const req = focusTo.current;
    if (!req || busy || !root.current) return;
    focusTo.current = null;
    placeFocus(root.current, req);
  });

  const say = (text: string, error = false, undo?: Feedback["undo"]) => {
    seq.current += 1;
    setFeedback({ seq: seq.current, text, error, undo });
  };

  /** Один запрос за раз: пока ответа нет, повторное нажатие ничего не отправляет. */
  const run = async (what: Busy, action: () => Promise<FocusTo | null>, onError: FocusTo | null) => {
    if (busyRef.current) return;
    busyRef.current = true;
    setBusyState(what);
    try {
      const next = await action();
      focusTo.current = next;
    } catch (e) {
      if (alive.current) {
        say(errorText(e), true);
        focusTo.current = onError;
      }
    } finally {
      busyRef.current = false;
      if (alive.current) setBusyState(null);
    }
  };

  const applyReply = (programs: ProgramsReply) => {
    setData(programs);
    setSelected((prev) => {
      const known = new Set(programs.programs.map((p) => p.path));
      return new Set([...prev].filter((p) => known.has(p)));
    });
  };

  const sayDecided = (
    reply: { message: string; undoId: string; undoUntilMs: number },
    fallback: string,
    group = false,
  ) => {
    const left = Math.min(reply.undoUntilMs - Date.now(), UNDO_MS);
    say(reply.message || fallback, false, reply.undoId && left > 0 ? { undoId: reply.undoId, ms: left, group } : undefined);
  };

  const decide = (p: PendingProgramDTO, category: ParentCategory, index: number) =>
    void run(
      { kind: "decide", path: p.path, category },
      async () => {
        const reply = await decideProgram(p.path, category);
        if (!alive.current) return null;
        applyReply(reply.programs);
        lastOp.current = { kind: "one", path: p.path };
        sayDecided(reply, decisionMessage(p.name, category));
        return { to: "pending", index };
      },
      { to: "path", path: p.path, category },
    );

  const changeRow = (p: ProgramDTO, category: ParentCategory, index: number) =>
    void run(
      { kind: "row", path: p.path },
      async () => {
        // Строка группы — смена категории всех участников (R-5): решение по ждущей служба для неё не принимает.
        const reply = isGroupRow(p) ? await setProgramsCategory([p.path], category) : await decideProgram(p.path, category);
        if (!alive.current) return null;
        applyReply(reply.programs);
        lastOp.current = { kind: "one", path: p.path };
        sayDecided(reply, decisionMessage(p.name, category));
        return { to: "path", path: p.path, index };
      },
      { to: "path", path: p.path, index },
    );

  /** «Скрыть» / «Показать» в строке (D-57): строка уходит из текущего фильтра, фокус на соседнюю. */
  const hideRow = (p: ProgramDTO, hidden: boolean, index: number) =>
    void run(
      { kind: "row", path: p.path },
      async () => {
        const reply = await setProgramsHidden([p.path], hidden);
        if (!alive.current) return null;
        applyReply(reply.programs);
        setSelected((prev) => {
          const next = new Set(prev);
          next.delete(p.path);
          return next;
        });
        lastOp.current = { kind: "one", path: p.path };
        sayDecided(reply, hiddenMessage(p.name, hidden));
        return { to: "path", path: p.path, index };
      },
      { to: "path", path: p.path, index },
    );

  /** «Сохранить» в поле названия (D-59, 8.3.4 п.5): ошибка — у поля, поле остаётся открытым. */
  const saveName = (p: ProgramDTO, draft: string) => {
    // У группы нет «названия из файла»: пустое — ошибка (FR-50), как проверит служба.
    const err = isGroupRow(p) ? groupNameError(draft) : nameError(draft);
    if (err) {
      setEditing({ path: p.path, error: err });
      return;
    }
    if (draft.trim() === p.name) {
      // Ничего не изменилось: без запроса и без «Отменить» (как служба).
      setEditing(null);
      say(NAME_UNCHANGED);
      focusTo.current = { to: "rename", path: p.path };
      return;
    }
    void run(
      { kind: "row", path: p.path },
      async () => {
        try {
          const reply = await renameProgram(p.path, draft.trim());
          if (!alive.current) return null;
          applyReply(reply.programs);
          setEditing(null);
          lastOp.current = { kind: "one", path: p.path };
          sayDecided(reply, "Название изменено");
          return { to: "rename", path: p.path };
        } catch (e) {
          if (!alive.current) return null;
          setEditing({ path: p.path, error: errorText(e) });
          return { to: "rename", path: p.path }; // поле открыто: фокус снова в нём
        }
      },
      null,
    );
  };

  /** «Отмена» и Escape: поле закрыто, фокус на «Переименовать». */
  const cancelName = (p: ProgramDTO) => {
    setEditing(null);
    focusTo.current = { to: "rename", path: p.path };
  };

  /** «Скрыть» / «Показать» для отмеченных строк. */
  const hideBulk = (paths: string[], hidden: boolean) =>
    void run(
      { kind: "bulk", hide: true },
      async () => {
        const reply = await setProgramsHidden(paths, hidden);
        if (!alive.current) return null;
        applyReply(reply.programs);
        setSelected(new Set());
        setBulkCategory("");
        lastOp.current = { kind: "bulk" };
        sayDecided(reply, "");
        return { to: "selectAll" };
      },
      { to: "selectAll" },
    );

  /** «Применить» для отмеченных: без выбранной категории кнопка недоступна и не вызывается (B-43 п.4). */
  const applyBulk = (paths: string[], category: ParentCategory) =>
    void run(
      { kind: "bulk" },
      async () => {
        const reply = await setProgramsCategory(paths, category);
        if (!alive.current) return null;
        applyReply(reply.programs);
        setSelected(new Set());
        setBulkCategory("");
        lastOp.current = { kind: "bulk" };
        sayDecided(reply, "");
        return { to: "selectAll" };
      },
      { to: "selectAll" },
    );

  // --- Группы (FR-50, 8.3.4 п. 6–9) ---------------------------------------------------------

  /** После группового действия: новый список, отметки сняты, окно закрыто, сообщение с «Отменить». */
  const groupDone = (reply: { message: string; undoId: string; undoUntilMs: number; programs: ProgramsReply }, path: string) => {
    applyReply(reply.programs);
    setSelected(new Set());
    setBulkCategory("");
    setDialog(null);
    lastOp.current = { kind: "group", path };
    sayDecided(reply, "", true);
  };

  /** Отказ службы: у поля названия — в окне у поля, остальное — сообщением на экране (окно закрыто). */
  const groupFailed = (e: unknown) => {
    if (!alive.current) return;
    setDialog(null);
    say(errorText(e), true);
  };

  /** Строка группы, в которую вошла программа path (после ответа службы). */
  const groupRowOf = (reply: ProgramsReply, path: string) =>
    reply.programs.find((p) => isGroupRow(p) && (p.members ?? []).some((m) => m.path === path))?.path ?? "";

  const openMerge = (picked: ProgramDTO[]) => {
    const note = mergeCategoryNote(picked);
    setDialog(note ? { kind: "mergeAsk", picked, note } : { kind: "mergeName", picked, error: "", errorSeq: 0 });
  };

  const submitMerge = (picked: ProgramDTO[], draft: string) => {
    const bad = groupNameError(draft);
    if (bad) {
      setDialog((d) => (d?.kind === "mergeName" ? { ...d, error: bad, errorSeq: d.errorSeq + 1 } : d));
      return;
    }
    void run(
      { kind: "group" },
      async () => {
        try {
          const reply = await groupCreate(draft.trim(), picked.map((p) => p.path));
          if (!alive.current) return null;
          const row = groupRowOf(reply.programs, picked[0].path);
          groupDone(reply, row);
          return row ? { to: "path", path: row } : { to: "selectAll" };
        } catch (e) {
          if (alive.current && errorField(e) === "name") {
            const text = errorText(e);
            setDialog((d) => (d?.kind === "mergeName" ? { ...d, error: text, errorSeq: d.errorSeq + 1 } : d));
            return null;
          }
          groupFailed(e);
          return null;
        }
      },
      null,
    );
  };

  const openAdd = (picked: ProgramDTO[], groups: ProgramDTO[]) => {
    // Отмеченная рядом с программами группа — туда и добавляют; иначе первая по названию.
    const target = picked.find(isGroupRow) ?? groups[0];
    if (target) setDialog({ kind: "add", picked, groupId: groupIdOf(target.path) });
  };

  const submitAdd = (picked: ProgramDTO[], groupId: number) =>
    void run(
      { kind: "group" },
      async () => {
        try {
          const reply = await groupAdd(groupId, picked.filter((p) => !isGroupRow(p)).map((p) => p.path));
          if (!alive.current) return null;
          const row = `group:${groupId}`;
          groupDone(reply, row);
          return { to: "path", path: row };
        } catch (e) {
          groupFailed(e);
          return null;
        }
      },
      null,
    );

  const submitUngroup = (group: ProgramDTO) =>
    void run(
      { kind: "group" },
      async () => {
        try {
          const reply = await groupUngroup(groupIdOf(group.path));
          if (!alive.current) return null;
          const first = group.members?.[0]?.path ?? "";
          groupDone(reply, first);
          setExpanded((prev) => {
            const next = new Set(prev);
            next.delete(group.path);
            return next;
          });
          return first ? { to: "path", path: first } : { to: "selectAll" };
        } catch (e) {
          groupFailed(e);
          return null;
        }
      },
      null,
    );

  const toggleGroup = (path: string) =>
    setExpanded((prev) => {
      const next = new Set(prev);
      if (next.has(path)) next.delete(path);
      else next.add(path);
      return next;
    });

  const undo = (undoId: string, group = false) =>
    void run(
      { kind: "undo" },
      async () => {
        const reply = group ? await groupUndo(undoId) : await undoProgram(undoId);
        if (!alive.current) return null;
        applyReply(reply.programs);
        say(reply.message);
        const op = lastOp.current;
        lastOp.current = null;
        return op?.kind === "one" ? { to: "path", path: op.path } : { to: "selectAll" };
      },
      null,
    );

  const resetSearch = () => {
    setQuery("");
    setFilter("all");
  };

  const hiddenView = filter === "hidden";
  // Запрещённую скрыть нельзя (RF9-5): отмечены только запрещённые — «Скрыть» недоступна с пояснением.
  const onlyBlockedSelected = (sel: ProgramDTO[]) => !hiddenView && sel.length > 0 && sel.every((p) => p.category === "blocked");
  // «Программ пока нет» только когда нет ни видимых, ни скрытых: иначе пропал бы фильтр «Скрытые».
  const list = data ? data.programs.filter((p) => p.category !== "system") : [];
  // Число у фильтра «Скрытые» (B-43 п.2): только те, что родитель видит в этом фильтре.
  const hiddenCount = list.filter((p) => p.hidden === true).length;
  const shown = data ? visiblePrograms(data.programs, { query, filter, sort }) : [];
  const pending = data?.pending ?? [];
  const selectedShown = shown.filter((p) => selected.has(p.path));
  const allShownSelected = shown.length > 0 && selectedShown.length === shown.length;
  // Группы (FR-50): отмеченные в порядке отметки — первая даёт группе категорию и название.
  const picked = orderedSelection(selected, shown);
  const pendingPaths = new Set(pending.map((p) => p.path));
  const groups = data ? groupChoices(data.programs) : [];
  // В «Скрытых» отмечены только скрытые: их сначала показывают (строка группы тоже скрыта).
  const mergeWhy = hiddenView ? MERGE_HIDDEN : mergeBlockReason(picked, pendingPaths);
  const addWhy = addBlockReason(picked, pendingPaths, groups);
  const someShownSelected = selectedShown.length > 0 && !allShownSelected;

  const toggleAll = () =>
    setSelected((prev) => {
      const next = new Set(prev);
      for (const p of shown) {
        if (allShownSelected) next.delete(p.path);
        else next.add(p.path);
      }
      return next;
    });

  const toggleOne = (path: string) =>
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(path)) next.delete(path);
      else next.add(path);
      return next;
    });

  const sortBy = (key: ProgramSort["key"]) =>
    setSort((s) =>
      s.key === key ? { key, dir: s.dir === "asc" ? "desc" : "asc" } : { key, dir: key === "week" ? "desc" : "asc" },
    );

  const ariaSort = (key: ProgramSort["key"]) =>
    sort.key === key ? (sort.dir === "asc" ? "ascending" : "descending") : "none";

  /**
   * Одно сообщение на экране и одно место для него (B-43): под заголовком, над прокручиваемой
   * областью списков, поэтому «Отменить» с отсчётом видно, где бы ни было действие.
   * Живая область есть всегда (PL-44): диктор читает сообщение, как только оно появилось.
   */
  const message = (
    <>
      <div className="programs-message" role="status">
        {feedback && !feedback.error ? (
          <UndoLine
            key={feedback.seq}
            live={false}
            className="programs-feedback"
            text={feedback.text}
            undoMs={feedback.undo?.ms}
            disabled={busy !== null}
            onUndo={feedback.undo ? () => undo(feedback.undo!.undoId, feedback.undo!.group) : undefined}
          />
        ) : null}
      </div>
      {/* Ошибка (role="alert") - вне области «статус»: вложенные живые области диктор читает непредсказуемо (B-65);
          role="alert" при появлении читается сразу - для того он и сделан. */}
      {feedback?.error ? <UndoLine key={feedback.seq} className="programs-feedback" text={feedback.text} error /> : null}
    </>
  );

  const now = Date.now();
  const tz = localOffsetMin();

  return (
    <section ref={root} aria-labelledby="programs-title" className="programs-page">
      <div className="page-head">
        <h2 id="programs-title" className="panel-title">
          Программы
        </h2>
      </div>

      {message}

      {/* Прокручивается только эта область: сообщение над ней всегда на виду (B-43, без sticky, PL-25). */}
      <div className="programs-scroll">
        {loadError ? (
          <div className="panel">
            <Notice tone="warn" urgent>
              {loadError}
            </Notice>
            <button type="button" className="btn" onClick={() => void load()}>
              Повторить
            </button>
          </div>
        ) : data === null ? (
          <p className="panel-text">Загружаю данные…</p>
        ) : (
          <>
            {pending.length > 0 ? (
              <section className="programs-block" aria-labelledby="programs-pending-title">
                <h3 id="programs-pending-title" className="section-title">
                  {`Ждут решения: ${pending.length}`}
                </h3>
                <p className="programs-lead">Решение действует для всех детей</p>
                <DecisionLegend />
                <ul className="pending-list">
                  {pending.map((p, i) => (
                    <PendingItem
                      key={p.path}
                      program={p}
                      now={now}
                      tz={tz}
                      busy={busy}
                      onDecide={(c) => decide(p, c, i)}
                    />
                  ))}
                </ul>
              </section>
            ) : null}

            <section className="programs-block" aria-labelledby="programs-all-title">
              <h3 id="programs-all-title" className="section-title" tabIndex={-1}>
                Все программы
              </h3>
              {list.length === 0 ? (
                <p className="panel-text">Программ пока нет: они появятся, когда ребёнок запустит что-то новое</p>
              ) : (
                <>
                  <p className="programs-lead">{HIDE_LEAD}</p>
                  <div className="programs-tools">
                    <div className="field programs-search">
                      <label className="field-label" htmlFor="programs-search">
                        Поиск по названию или папке
                      </label>
                      <input
                        id="programs-search"
                        type="search"
                        className="field-input"
                        autoComplete="off"
                        spellCheck={false}
                        value={query}
                        onChange={(e) => setQuery(e.target.value)}
                      />
                    </div>
                    <div className="programs-filter" role="group" aria-label="Показать">
                      {filtersFor(hiddenCount).map((f) => (
                        <button
                          key={f.id}
                          type="button"
                          className="tab"
                          aria-pressed={filter === f.id}
                          onClick={() => setFilter(f.id)}
                        >
                          {f.label}
                        </button>
                      ))}
                    </div>
                  </div>
                  {shown.length === 0 && hiddenView && query.trim() === "" ? (
                    <div className="programs-empty">
                      <p className="panel-text">Скрытых программ нет</p>
                    </div>
                  ) : shown.length === 0 ? (
                    <div className="programs-empty">
                      <p className="panel-text">Ничего не найдено</p>
                      <button type="button" className="btn" onClick={resetSearch}>
                        Сбросить поиск
                      </button>
                    </div>
                  ) : (
                    <>
                      <div className="bulk-bar">
                        <label className="switch">
                          <input
                            type="checkbox"
                            data-focus="select-all"
                            checked={allShownSelected}
                            ref={(el) => {
                              if (el) el.indeterminate = someShownSelected;
                            }}
                            disabled={busy !== null}
                            onChange={toggleAll}
                          />
                          Выбрать всё в списке
                        </label>
                        {selectedShown.length > 0 ? (
                          // Рядом с каждой недоступной кнопкой — почему (ТЗ 8.0 п.5): причина справа от своей кнопки.
                          <div className="bulk-actions">
                            <span className="bulk-count">{`Выбрано: ${selectedShown.length}`}</span>
                            <BulkAction
                              label="Объединить"
                              hint={mergeWhy}
                              hintId="bulk-merge-hint"
                              busy={busy !== null}
                              onClick={() => openMerge(picked)}
                            />
                            {hiddenView ? null : (
                              <BulkAction
                                label="Добавить в группу"
                                hint={addWhy}
                                hintId="bulk-add-hint"
                                busy={busy !== null}
                                onClick={() => openAdd(picked, groups)}
                              />
                            )}
                            <BulkAction
                              label={busy?.kind === "bulk" && busy.hide ? "Сохраняю…" : hiddenView ? "Показать" : "Скрыть"}
                              ariaLabel={hiddenView ? "Показать отмеченные" : "Скрыть отмеченные"}
                              hint={onlyBlockedSelected(selectedShown) ? (selectedShown.length === 1 ? HIDE_BLOCKED_ONE : HIDE_BLOCKED_MANY) : ""}
                              hintId="bulk-hide-hint"
                              busy={busy !== null}
                              onClick={() => hideBulk(selectedShown.map((p) => p.path), !hiddenView)}
                            />
                            {hiddenView ? null : (
                              <div className="bulk-action">
                                <div className="bulk-pair">
                                  <select
                                    className="field-input bulk-select"
                                    aria-label="Новая категория для отмеченных"
                                    value={bulkCategory}
                                    disabled={busy !== null}
                                    onChange={(e) => setBulkCategory(e.target.value as ParentCategory | "")}
                                  >
                                    <option value="">Категория…</option>
                                    {CATEGORY_OPTIONS.map((o) => (
                                      <option key={o.category} value={o.category}>
                                        {o.label}
                                      </option>
                                    ))}
                                  </select>
                                  {/* Без категории «Применить» недоступна, причина рядом (ТЗ 8.0 п.5, B-43 п.4). */}
                                  <button
                                    type="button"
                                    className="btn btn-primary"
                                    aria-disabled={busy !== null || bulkCategory === "" || undefined}
                                    aria-describedby={bulkCategory === "" ? "bulk-apply-hint" : undefined}
                                    onClick={() =>
                                      busy || bulkCategory === "" ? undefined : applyBulk(selectedShown.map((p) => p.path), bulkCategory)
                                    }
                                  >
                                    {busy?.kind === "bulk" && !busy.hide ? "Сохраняю…" : "Применить"}
                                  </button>
                                </div>
                                {bulkCategory === "" ? (
                                  <span id="bulk-apply-hint" className="field-hint bulk-hint">
                                    {APPLY_HINT}
                                  </span>
                                ) : null}
                              </div>
                            )}
                          </div>
                        ) : null}
                      </div>

                      <table className="programs-table">
                        <thead>
                          <tr>
                            <th scope="col" className="col-check">
                              <span className="visually-hidden">Отметка</span>
                            </th>
                            <th scope="col" aria-sort={ariaSort("name")}>
                              <SortButton label="Программа" dir={sort.key === "name" ? sort.dir : null} onClick={() => sortBy("name")} />
                            </th>
                            <th scope="col" className="col-category">
                              Категория
                            </th>
                            <th scope="col" className="col-week" aria-sort={ariaSort("week")}>
                              <SortButton label="За неделю" dir={sort.key === "week" ? sort.dir : null} onClick={() => sortBy("week")} />
                            </th>
                            <th scope="col" className="col-action">
                              <span className="visually-hidden">Действие</span>
                            </th>
                          </tr>
                        </thead>
                        <tbody>
                          {shown.map((p, i) => (
                            <Fragment key={p.path}>
                            <ProgramRow
                              program={p}
                              checked={selected.has(p.path)}
                              busy={busy}
                              onToggle={() => toggleOne(p.path)}
                              onCategory={(c) => changeRow(p, c, i)}
                              onHide={(hidden) => hideRow(p, hidden, i)}
                              editing={editing?.path === p.path}
                              nameErr={editing && editing.path === p.path ? editing.error : ""}
                              onRename={() => {
                                setEditing({ path: p.path, error: "" });
                              }}
                              onSaveName={(draft) => saveName(p, draft)}
                              onCancelName={() => cancelName(p)}
                              onDraft={() => setEditing((e) => (e && e.path === p.path && e.error ? { ...e, error: "" } : e))}
                              group={
                                isGroupRow(p)
                                  ? {
                                      expanded: expanded.has(p.path),
                                      onToggle: () => toggleGroup(p.path),
                                      onUngroup: () => setDialog({ kind: "ungroup", group: p }),
                                    }
                                  : undefined
                              }
                            />
                            {isGroupRow(p) && expanded.has(p.path)
                              ? (p.members ?? []).map((m, k) => <MemberRow key={m.path} member={m} id={memberRowId(p, k)} />)
                              : null}
                            </Fragment>
                          ))}
                        </tbody>
                      </table>
                    </>
                  )}
                </>
              )}
            </section>
          </>
        )}
      </div>

      {dialog?.kind === "mergeAsk" ? (
        <Dialog
          title="Объединить программы"
          onClose={() => setDialog(null)}
          actions={
            <>
              <button type="button" className="btn btn-primary" onClick={() => setDialog({ kind: "mergeName", picked: dialog.picked, error: "", errorSeq: 0 })}>
                Объединить
              </button>
              <button type="button" className="btn" onClick={() => setDialog(null)}>
                Отмена
              </button>
            </>
          }
        >
          <p className="dialog-text">{dialog.note}</p>
        </Dialog>
      ) : null}
      {dialog?.kind === "mergeName" ? (
        <GroupNameDialog
          picked={dialog.picked}
          error={dialog.error}
          errorSeq={dialog.errorSeq}
          busy={busy?.kind === "group"}
          onDraft={() => setDialog((d) => (d?.kind === "mergeName" && d.error ? { ...d, error: "" } : d))}
          onSave={(draft) => submitMerge(dialog.picked, draft)}
          onClose={() => (busy ? undefined : setDialog(null))}
        />
      ) : null}
      {dialog?.kind === "add" ? (
        <GroupAddDialog
          picked={dialog.picked}
          groups={groups}
          groupId={dialog.groupId}
          busy={busy?.kind === "group"}
          onPick={(id) => setDialog((d) => (d?.kind === "add" ? { ...d, groupId: id } : d))}
          onSave={() => submitAdd(dialog.picked, dialog.groupId)}
          onClose={() => (busy ? undefined : setDialog(null))}
        />
      ) : null}
      {dialog?.kind === "ungroup" ? (
        <Dialog
          title="Разъединить группу"
          onClose={() => (busy ? undefined : setDialog(null))}
          actions={
            <>
              <button type="button" className="btn btn-primary" disabled={busy !== null} onClick={() => submitUngroup(dialog.group)}>
                {busy?.kind === "group" ? "Сохраняю…" : "Разъединить"}
              </button>
              <button type="button" className="btn" disabled={busy !== null} onClick={() => setDialog(null)}>
                Отмена
              </button>
            </>
          }
        >
          <p className="dialog-text">{ungroupQuestion(dialog.group.name)}</p>
        </Dialog>
      ) : null}
    </section>
  );
}

/** id строки участника: на неё ссылается aria-controls кнопки раскрытия группы. */
function memberRowId(group: ProgramDTO, index: number): string {
  return `group-member-${groupIdOf(group.path)}-${index}`;
}

interface BulkActionProps {
  label: string;
  ariaLabel?: string;
  /** Почему недоступна; "" — доступна. */
  hint: string;
  hintId: string;
  busy: boolean;
  onClick: () => void;
}

/** Кнопка панели «Выбрано: N»: недоступная объясняет почему справа от себя (ТЗ 8.0 п.5). */
function BulkAction({ label, ariaLabel, hint, hintId, busy, onClick }: BulkActionProps) {
  const off = busy || hint !== "";
  return (
    <div className="bulk-action">
      <button
        type="button"
        className="btn"
        aria-label={ariaLabel}
        aria-disabled={off || undefined}
        aria-describedby={hint ? hintId : undefined}
        onClick={() => (off ? undefined : onClick())}
      >
        {label}
      </button>
      {hint ? (
        <span id={hintId} className="field-hint bulk-hint">
          {hint}
        </span>
      ) : null}
    </div>
  );
}

interface GroupNameProps {
  picked: ProgramDTO[];
  error: string;
  /** Номер ошибки: та же ошибка второй раз снова ставит фокус в поле. */
  errorSeq: number;
  busy: boolean;
  onDraft: () => void;
  onSave: (draft: string) => void;
  onClose: () => void;
}

/**
 * «Название группы» (8.3.4 п. 6): предложено название первой отмеченной, выделено (ввод заменяет),
 * Enter — «Объединить», Esc — закрыть. Ошибка — у поля, фокус снова в поле.
 */
function GroupNameDialog({ picked, error, errorSeq, busy, onDraft, onSave, onClose }: GroupNameProps) {
  const [draft, setDraft] = useState(picked[0]?.name ?? "");
  const input = useRef<HTMLInputElement>(null);
  // Эффект родителя идёт после эффекта Dialog (тот ставит фокус на первую кнопку): фокус — в поле.
  useEffect(() => {
    const el = input.current;
    if (!el) return;
    el.focus();
    el.setSelectionRange(0, el.value.length);
  }, []);
  useEffect(() => {
    if (errorSeq > 0) input.current?.focus();
  }, [errorSeq]);
  return (
    <Dialog
      title="Название группы"
      onClose={onClose}
      actions={
        <>
          <button type="button" className="btn btn-primary" disabled={busy} onClick={() => onSave(draft)}>
            {busy ? "Сохраняю…" : "Объединить"}
          </button>
          <button type="button" className="btn" disabled={busy} onClick={onClose}>
            Отмена
          </button>
        </>
      }
    >
      <div className={error ? "field field-invalid" : "field"}>
        <label className="field-label" htmlFor="group-name">
          Название
        </label>
        <input
          ref={input}
          id="group-name"
          type="text"
          name="groupName"
          autoComplete="off"
          spellCheck={false}
          className="field-input"
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? "group-name-error" : "group-name-hint"}
          value={draft}
          disabled={busy}
          onChange={(e) => {
            setDraft(e.target.value);
            onDraft();
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              if (!busy) onSave(draft);
            }
          }}
        />
        {error ? (
          <p id="group-name-error" className="field-error">
            {error}
          </p>
        ) : (
          <p id="group-name-hint" className="field-hint">
            До 60 символов
          </p>
        )}
      </div>
      <p className="dialog-text group-dialog-members">{`Войдут: ${picked.map((p) => p.name).join(", ")}`}</p>
    </Dialog>
  );
}

interface GroupAddProps {
  picked: ProgramDTO[];
  groups: ProgramDTO[];
  groupId: number;
  busy: boolean;
  onPick: (groupId: number) => void;
  onSave: () => void;
  onClose: () => void;
}

/** «Добавить в группу» (FR-50): выбор группы; новые участники получают её решение. */
function GroupAddDialog({ picked, groups, groupId, busy, onPick, onSave, onClose }: GroupAddProps) {
  const adding = picked.filter((p) => !isGroupRow(p)).length;
  return (
    <Dialog
      title="Добавить в группу"
      onClose={onClose}
      actions={
        <>
          <button type="button" className="btn btn-primary" disabled={busy} onClick={onSave}>
            {busy ? "Сохраняю…" : "Добавить"}
          </button>
          <button type="button" className="btn" disabled={busy} onClick={onClose}>
            Отмена
          </button>
        </>
      }
    >
      <fieldset className="group-choices">
        <legend className="field-label">Группа</legend>
        {groups.map((g) => (
          <label key={g.path} className="group-choice">
            <input
              type="radio"
              name="group-target"
              checked={groupIdOf(g.path) === groupId}
              disabled={busy}
              onChange={() => onPick(groupIdOf(g.path))}
            />
            <span className="group-choice-name">{g.name}</span>
            <span className="group-choice-meta">{`${membersText((g.members ?? []).length)} · ${categoryTitle(g.category)}`}</span>
          </label>
        ))}
      </fieldset>
      <p className="dialog-text">{adding === 1 ? "Программа получит категорию группы" : "Программы получат категорию группы"}</p>
    </Dialog>
  );
}

/** Строка участника раскрытой группы (8.3.4 п. 7): название, путь, время за неделю; решения — в строке группы. */
function MemberRow({ member: m, id }: { member: ProgramDTO; id: string }) {
  const fileName = (m.fileName ?? "").trim();
  return (
    <tr id={id} className="group-member" aria-label={m.name} data-path={m.path}>
      <td className="col-check" />
      <td>
        <div className="group-member-body">
          <LineText className="program-name group-member-name" text={m.name} />
          {fileName && fileName !== m.name ? <LineText className="program-meta program-filename" text={`из файла: ${fileName}`} /> : null}
          <p className="program-meta">
            <PathText path={m.path} max={ROW_PATH_MAX - 4} />
          </p>
        </div>
      </td>
      <td className="col-category" />
      <td className="col-week">{weekCell(m)}</td>
      <td className="col-action" />
    </tr>
  );
}

function placeFocus(root: HTMLElement, req: FocusTo) {
  const heading = () => root.querySelector<HTMLElement>("#programs-all-title");
  const items = Array.from(root.querySelectorAll<HTMLElement>(".pending-item"));
  const rows = Array.from(root.querySelectorAll<HTMLElement>(".programs-table tbody tr"));
  let target: HTMLElement | null = null;
  if (req.to === "pending") {
    const item = items[Math.min(req.index, items.length - 1)];
    target = item?.querySelector<HTMLElement>("button") ?? heading();
  } else if (req.to === "path") {
    const item = items.find((el) => el.dataset.path === req.path);
    const row = rows.find((el) => el.dataset.path === req.path);
    if (item) {
      target =
        (req.category && item.querySelector<HTMLElement>(`button[data-category="${req.category}"]`)) ||
        item.querySelector<HTMLElement>("button");
    } else if (row) {
      target = rowControl(row);
    } else if (req.index !== undefined && rows.length > 0) {
      target = rowControl(rows[Math.min(req.index, rows.length - 1)]);
    }
    target = target ?? heading();
  } else if (req.to === "rename") {
    const row = rows.find((el) => el.dataset.path === req.path);
    target = row?.querySelector<HTMLElement>("input.name-input") ?? row?.querySelector<HTMLElement>('[data-focus="rename"]') ?? heading();
  } else {
    target = root.querySelector<HTMLElement>('[data-focus="select-all"]') ?? heading();
  }
  target?.focus();
}

/** Куда фокус в строке: выбор категории, а у скрытой (выбора нет) кнопка «Показать». */
function rowControl(row: HTMLElement): HTMLElement | null {
  return row.querySelector<HTMLElement>("select") ?? row.querySelector<HTMLElement>(".col-action button");
}

/** Общий значок программы (RM3-3): окно приложения, без цвета статуса. */
function AppIcon() {
  return (
    <svg className="program-icon" width="32" height="32" viewBox="0 0 32 32" aria-hidden="true" focusable="false">
      <rect x="3" y="5" width="26" height="22" rx="3" fill="none" stroke="currentColor" strokeWidth="2" />
      <path d="M3 11h26" stroke="currentColor" strokeWidth="2" />
      <circle cx="7.5" cy="8" r="1.2" fill="currentColor" />
      <circle cx="11.5" cy="8" r="1.2" fill="currentColor" />
    </svg>
  );
}

/** Значок «Переименовать»: карандаш. */
function PencilIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true" focusable="false">
      <path d="M11.2 2.3l2.5 2.5-8.4 8.4-3.1.6.6-3.1 8.4-8.4z" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinejoin="round" />
      <path d="M9.7 3.8l2.5 2.5" stroke="currentColor" strokeWidth="1.5" />
    </svg>
  );
}

/** Делит показанный путь на начало и «\имя файла» (имя файла не разрывается). */
function splitPath(shown: string): [string, string] {
  const at = shown.lastIndexOf("\\");
  return at > 0 ? [shown.slice(0, at), shown.slice(at)] : [shown, ""];
}

/**
 * Путь одной строкой: длинный обрезан по центру одним помощником (fitPath): не длиннее max знаков
 * и не шире строки, многоточие одно, имя файла целиком. Ширина меряется временным зондом после
 * отрисовки и при смене размера окна; без раскладки (тесты) — вид на max знаков. Полный путь в
 * подсказке, у диктора и по фокусу клавиатурой.
 */
function PathText({ path, max }: { path: string; max: number }) {
  // Запас −1 px: две части пути (начало и имя файла) рисуются отдельными блоками, и вид, который
  // впритык помещается в замере одной строкой, на экране может перенести имя файла.
  const [box, shown] = useFitted<HTMLSpanElement>(path, shortenPath(path, max), (fits) => fitPath(path, max, fits), 1, -1);
  const cut = shown !== path;
  const [head, tail] = splitPath(shown);
  return (
    <span className="program-path" title={path} tabIndex={cut ? 0 : undefined}>
      <span className="path-short" aria-hidden="true" ref={box}>
        <span className="path-head">{head}</span>
        <span className="path-tail">{tail}</span>
      </span>
      <span className="path-full">{path}</span>
    </span>
  );
}

/** id строки легенды для кнопки решения: одна легенда на блок, кнопки всех ждущих ссылаются на неё. */
const decisionHintId = (category: ParentCategory) => `decision-hint-${category}`;

const LEGEND_TITLE_ID = "pending-legend-title";

/** Легенда кнопок решения (B-39): видимый заголовок; подпись кнопки выделена, за ней что она значит. */
function DecisionLegend() {
  return (
    <>
      <h4 id={LEGEND_TITLE_ID} className="pending-legend-title">
        Что значат кнопки
      </h4>
      <ul className="pending-legend" aria-labelledby={LEGEND_TITLE_ID}>
        {DECISIONS.map((d) => (
          <li key={d.category} id={decisionHintId(d.category)}>
            <span className="pending-legend-label">{d.label}</span>
            {`: ${DECISION_HINTS[d.category]}`}
          </li>
        ))}
      </ul>
    </>
  );
}

interface PendingProps {
  program: PendingProgramDTO;
  now: number;
  tz: number;
  busy: Busy | null;
  onDecide: (category: ParentCategory) => void;
}

function PendingItem({ program: p, now, tz, busy, onDecide }: PendingProps) {
  const was = wasCategoryText(p.wasCategory);
  const attempts = attemptsText(p.byChild, p.attempts, p.lastAttemptAt, now, tz);
  const description = p.description.trim();
  const publisher = publisherText(p.publisher);
  return (
    <li className="pending-item" aria-label={p.name} data-path={p.path}>
      <AppIcon />
      <div className="pending-body">
        <p className="program-name">{p.name}</p>
        <p className="program-meta">{publisher}</p>
        {publisher === NO_PUBLISHER ? <p className="program-meta pending-publisher-hint">{NO_PUBLISHER_HINT}</p> : null}
        {description && description !== p.name ? <p className="program-meta">{description}</p> : null}
        <p className="program-meta">
          <PathText path={p.path} max={PENDING_PATH_MAX} />
        </p>
        {attempts ? <p className="program-meta">{attempts}</p> : null}
        {was ? <p className="pending-was">{was}</p> : null}
        <div className="pending-actions" role="group" aria-label={`Решение для «${p.name}»`}>
          {DECISIONS.map((d) => {
            const pressed = busy?.kind === "decide" && busy.path === p.path && busy.category === d.category;
            return (
              <button
                key={d.category}
                type="button"
                data-category={d.category}
                className="btn"
                aria-describedby={decisionHintId(d.category)}
                // Нажатая кнопка остаётся в фокусе и говорит «Сохраняю…», остальные недоступны.
                aria-disabled={pressed || undefined}
                disabled={busy !== null && !pressed}
                onClick={() => (busy ? undefined : onDecide(d.category))}
              >
                {pressed ? "Сохраняю…" : d.label}
              </button>
            );
          })}
        </div>
      </div>
    </li>
  );
}

function SortButton({ label, dir, onClick }: { label: string; dir: "asc" | "desc" | null; onClick: () => void }) {
  return (
    <button type="button" className="sort-button" onClick={onClick}>
      {label}
      <span className="sort-mark" aria-hidden="true">
        {dir === "asc" ? "↑" : dir === "desc" ? "↓" : ""}
      </span>
    </button>
  );
}

interface RowProps {
  program: ProgramDTO;
  checked: boolean;
  busy: Busy | null;
  onToggle: () => void;
  onCategory: (category: ParentCategory) => void;
  /** «Скрыть» (true) или «Показать» (false), D-57. */
  onHide: (hidden: boolean) => void;
  /** Поле названия открыто в этой строке (D-59). */
  editing: boolean;
  nameErr: string;
  onRename: () => void;
  onSaveName: (draft: string) => void;
  onCancelName: () => void;
  onDraft: () => void;
  /** Строка группы (FR-50): раскрытие участников и «Разъединить». */
  group?: { expanded: boolean; onToggle: () => void; onUngroup: () => void };
}

function ProgramRow(props: RowProps) {
  const { program: p, checked, busy, onToggle, onCategory, onHide } = props;
  const saving = busy?.kind === "row" && busy.path === p.path;
  // Пока в строке открыто поле названия, остальные действия строки недоступны (B-43 п.6):
  // сначала «Сохранить» или «Отмена», подсказка поля — рядом.
  const locked = busy !== null || props.editing;
  const hidden = p.hidden === true;
  const fileName = (p.fileName ?? "").trim();
  return (
    <tr aria-label={p.name} data-path={p.path} className={props.group ? "group-row" : undefined}>
      <td className="col-check">
        <input type="checkbox" aria-label={`Отметить «${p.name}»`} checked={checked} disabled={locked} onChange={onToggle} />
      </td>
      <td>
        {props.editing ? (
          <NameEditor
            program={p}
            error={props.nameErr}
            busy={busy !== null}
            onSave={props.onSaveName}
            onCancel={props.onCancelName}
            onDraft={props.onDraft}
          />
        ) : (
          // «Переименовать» — кнопка-значок рядом с названием: ссылка словом отнимала у названия больше
          // половины ширины. Название — до двух строк, режется только третья (FB-9/FB-11). Имя для
          // диктора и подсказка — «Переименовать «X»».
          <div className="program-title">
            <LineText className="program-name" text={p.name} lines={2} />
            <button
              type="button"
              className="program-rename"
              data-focus="rename"
              aria-label={`Переименовать «${p.name}»`}
              title="Переименовать"
              disabled={busy !== null}
              onClick={props.onRename}
            >
              <PencilIcon />
            </button>
          </div>
        )}
        {props.group ? (
          // Под названием группы мелко число участников — оно же раскрывает их список; рядом «Разъединить».
          // Имя для диктора называет группу («Участники «Minecraft»: 3 программы»), видимый текст — его
          // конец; aria-controls — только у раскрытой: строк свёрнутой группы в DOM нет.
          <div className="group-meta">
            <button
              type="button"
              className="group-toggle"
              aria-label={`Участники «${p.name}»: ${membersText((p.members ?? []).length)}`}
              aria-expanded={props.group.expanded}
              aria-controls={(props.group.expanded && (p.members ?? []).map((_, k) => memberRowId(p, k)).join(" ")) || undefined}
              onClick={props.group.onToggle}
            >
              <svg className="group-chevron" width="12" height="12" viewBox="0 0 12 12" aria-hidden="true" focusable="false">
                <path d="M4 2.5L7.5 6 4 9.5" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
              </svg>
              {membersText((p.members ?? []).length)}
            </button>
            <button
              type="button"
              className="group-ungroup"
              aria-label={`Разъединить «${p.name}»`}
              disabled={locked}
              onClick={props.group.onUngroup}
            >
              Разъединить
            </button>
          </div>
        ) : (
          <>
            {/* Имя из файла — то, по чему родитель узнаёт программу после переименования: тоже до двух строк. */}
            {fileName && fileName !== p.name ? <LineText className="program-meta program-filename" text={`из файла: ${fileName}`} lines={2} /> : null}
            <LineText className="program-meta" text={publisherText(p.publisher)} />
            <p className="program-meta">
              <PathText path={p.path} max={ROW_PATH_MAX} />
            </p>
          </>
        )}
      </td>
      <td className="col-category">
        {hidden ? (
          <p className="program-category">{categoryTitle(p.category)}</p>
        ) : (
          <select
            className="field-input"
            aria-label={`Категория для «${p.name}»`}
            value={p.category}
            disabled={locked}
            onChange={(e) => onCategory(e.target.value as ParentCategory)}
          >
            {CATEGORY_OPTIONS.map((o) => (
              <option key={o.category} value={o.category}>
                {o.label}
              </option>
            ))}
          </select>
        )}
        {saving ? <span className="program-saving">Сохраняю…</span> : null}
      </td>
      {/* У скрытой время не считается (R2, D-63): вторичным текстом, чтобы не спорить с настоящим временем. */}
      <td className="col-week">{hidden ? <span className="program-week-off">{weekCell(p)}</span> : weekCell(p)}</td>
      <td className="col-action">
        {/* Запрещённую скрыть нельзя (RF9-5): запрет сильнее скрытия, вместо кнопки сказано почему.
            «Показать» у скрытой — всегда. */}
        {!hidden && p.category === "blocked" ? (
          <span className="program-nohide">{NO_HIDE}</span>
        ) : (
          <button
            type="button"
            className="btn btn-small"
            aria-label={hidden ? `Показать «${p.name}»` : `Скрыть «${p.name}»`}
            disabled={locked}
            onClick={() => onHide(!hidden)}
          >
            {hidden ? "Показать" : "Скрыть"}
          </button>
        )}
      </td>
    </tr>
  );
}

interface NameEditorProps {
  program: ProgramDTO;
  error: string;
  busy: boolean;
  onSave: (draft: string) => void;
  onCancel: () => void;
  onDraft: () => void;
}

/**
 * Поле названия на месте названия (D-59, 8.3.4 п.5): текущее название выделено, фокус в поле,
 * Enter — «Сохранить», Escape — «Отмена». Пустое поле вернёт название из файла.
 */
function NameEditor({ program: p, error, busy, onSave, onCancel, onDraft }: NameEditorProps) {
  const [draft, setDraft] = useState(p.name);
  const input = useRef<HTMLInputElement>(null);
  const errId = `rename-error-${p.path.replace(/[^a-z0-9]/gi, "_")}`;
  const hintId = `${errId}-hint`;
  useLayoutEffect(() => {
    const el = input.current;
    if (!el) return;
    el.focus();
    el.setSelectionRange(0, el.value.length); // текущее название выделено: ввод заменяет его
  }, []);
  return (
    <div className="name-editor">
      <input
        ref={input}
        type="text"
        name="programName"
        autoComplete="off"
        spellCheck={false}
        className="field-input name-input"
        aria-label={`Новое название для «${p.name}»`}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? errId : hintId}
        value={draft}
        disabled={busy}
        onChange={(e) => {
          setDraft(e.target.value);
          onDraft();
        }}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            if (!busy) onSave(draft);
          } else if (e.key === "Escape") {
            e.preventDefault();
            e.stopPropagation();
            onCancel();
          }
        }}
      />
      {error ? (
        <p id={errId} className="field-error name-error">
          {error}
        </p>
      ) : (
        <p id={hintId} className="field-hint name-hint">
          {isGroupRow(p) ? "До 60 символов" : "До 60 символов. Пустое поле вернёт название из файла"}
        </p>
      )}
      <div className="name-actions">
        <button type="button" className="btn btn-small btn-primary" disabled={busy} onClick={() => onSave(draft)}>
          {busy ? "Сохраняю…" : "Сохранить"}
        </button>
        <button type="button" className="btn btn-small" disabled={busy} onClick={onCancel}>
          Отмена
        </button>
      </div>
    </div>
  );
}
