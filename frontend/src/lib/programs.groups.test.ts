// Группы программ на экране «Программы» (FR-50, D-129, ТЗ 8.3.4 п. 6–9): что можно объединить и
// куда добавить, тексты окон и подсказок. Тексты отказов совпадают с текстами службы
// (internal/service/groups.go): окно объясняет недоступную кнопку заранее (ТЗ 8.0 п. 5).
import { describe, expect, it } from "vitest";
import {
  ADD_NO_GROUPS,
  ADD_PICK,
  GROUP_NESTED,
  MERGE_HIDDEN,
  MERGE_NEED_TWO,
  MERGE_PENDING,
  addBlockReason,
  groupChoices,
  groupIdOf,
  groupNameError,
  isGroupRow,
  membersText,
  mergeBlockReason,
  mergeCategoryNote,
  mergeUseAdd,
  orderedSelection,
  ungroupQuestion,
  visiblePrograms,
} from "./programs";
import type { ProgramDTO } from "../types";

const prog = (path: string, name: string, extra: Partial<ProgramDTO> = {}): ProgramDTO => ({
  path,
  name,
  publisher: "",
  category: "games",
  source: "parent",
  weekS: 0,
  ...extra,
});

const LAUNCHER = prog("c:\\program files\\minecraft launcher\\minecraftlauncher.exe", "Minecraft Launcher");
const JAVAW = prog("c:\\users\\миша\\appdata\\roaming\\.minecraft\\runtime\\java-runtime-gamma\\bin\\javaw.exe", "javaw");
const HELPER = prog("c:\\program files\\minecraft launcher\\mc-helper.exe", "mc-helper", { category: "other" });
const UCHI = prog("c:\\program files\\uchi\\uchi.exe", "Учи.ру", { category: "study" });
const group = (id: number, name: string, members: ProgramDTO[], extra: Partial<ProgramDTO> = {}): ProgramDTO =>
  prog(`group:${id}`, name, {
    groupId: id,
    weekS: members.reduce((n, m) => n + m.weekS, 0),
    members: members.map((m) => ({ ...m, groupId: id })),
    ...extra,
  });
const MINECRAFT = group(3, "Minecraft", [JAVAW, HELPER]);
const NONE = new Set<string>();

describe("строка группы", () => {
  it("строка группы — путь «group:N»; участник и обычная программа — нет", () => {
    expect(isGroupRow(MINECRAFT)).toBe(true);
    expect(groupIdOf(MINECRAFT.path)).toBe(3);
    // Участник несёт groupId, но строкой группы не является: путь — путь файла.
    expect(isGroupRow({ ...JAVAW, groupId: 3 })).toBe(false);
    expect(groupIdOf(JAVAW.path)).toBe(0);
    expect(isGroupRow(LAUNCHER)).toBe(false);
    // Как ipc.GroupOfPath: мусор после «group:» — не группа.
    expect(groupIdOf("group:")).toBe(0);
    expect(groupIdOf("group:0")).toBe(0);
    expect(groupIdOf("group:07")).toBe(0);
    expect(groupIdOf("group:3x")).toBe(0);
  });

  it("под названием мелко число участников с правильным окончанием", () => {
    expect(membersText(1)).toBe("1 программа");
    expect(membersText(2)).toBe("2 программы");
    expect(membersText(3)).toBe("3 программы");
    expect(membersText(5)).toBe("5 программ");
    expect(membersText(11)).toBe("11 программ");
    expect(membersText(21)).toBe("21 программа");
    expect(membersText(22)).toBe("22 программы");
  });

  it("вопрос «Разъединить» называет группу (8.3.4 п. 9)", () => {
    expect(ungroupQuestion("Minecraft")).toBe("Разъединить «Minecraft»? Программы снова будут отдельными строками");
  });
});

describe("«Объединить»: когда недоступна и почему", () => {
  it("две обычные программы — можно", () => {
    expect(mergeBlockReason([LAUNCHER, JAVAW], NONE)).toBe("");
  });

  it("одна отмеченная — нужно две или больше", () => {
    expect(mergeBlockReason([LAUNCHER], NONE)).toBe(MERGE_NEED_TWO);
    expect(MERGE_NEED_TWO).toBe("Отметьте две программы или больше");
  });

  it("строка группы среди отмеченных — подсказка про «Добавить в группу» с названием группы (П8)", () => {
    expect(mergeBlockReason([LAUNCHER, MINECRAFT], NONE)).toBe("Чтобы добавить программы в «Minecraft», нажмите «Добавить в группу»");
    expect(mergeUseAdd("Minecraft")).toBe("Чтобы добавить программы в «Minecraft», нажмите «Добавить в группу»");
    // Одна отмеченная группа: причина — та же подсказка, а не «две или больше».
    expect(mergeBlockReason([MINECRAFT], NONE)).toBe(mergeUseAdd("Minecraft"));
  });

  it("ждущая решения — сначала решить", () => {
    expect(mergeBlockReason([LAUNCHER, JAVAW], new Set([JAVAW.path]))).toBe(MERGE_PENDING);
    expect(MERGE_PENDING).toBe("Сначала решите, что это за программа");
  });

  it("скрытая — сначала показать", () => {
    expect(mergeBlockReason([LAUNCHER, { ...JAVAW, hidden: true }], NONE)).toBe(MERGE_HIDDEN);
    expect(MERGE_HIDDEN).toBe("Сначала покажите скрытую программу");
  });

  it("причина — по первой неподходящей в порядке отметки, как у службы", () => {
    const hiddenJava = { ...JAVAW, hidden: true };
    expect(mergeBlockReason([hiddenJava, MINECRAFT], NONE)).toBe(MERGE_HIDDEN);
    expect(mergeBlockReason([MINECRAFT, hiddenJava], NONE)).toBe(mergeUseAdd("Minecraft"));
  });
});

describe("«Добавить в группу»: когда недоступна и куда", () => {
  const groups = [MINECRAFT];

  it("групп нет — сначала объединить", () => {
    expect(addBlockReason([LAUNCHER], NONE, [])).toBe(ADD_NO_GROUPS);
    expect(ADD_NO_GROUPS).toBe("Групп пока нет: сначала объедините программы");
  });

  it("одна программа или несколько — можно", () => {
    expect(addBlockReason([LAUNCHER], NONE, groups)).toBe("");
    expect(addBlockReason([LAUNCHER, UCHI], NONE, groups)).toBe("");
  });

  it("отмечена группа и программы — можно: туда и добавляют", () => {
    expect(addBlockReason([MINECRAFT, LAUNCHER], NONE, groups)).toBe("");
  });

  it("отмечена только группа — нечего добавлять", () => {
    expect(addBlockReason([MINECRAFT], NONE, groups)).toBe(ADD_PICK);
    expect(ADD_PICK).toBe("Отметьте программы, которые нужно добавить");
  });

  it("две группы — группу нельзя добавить в другую", () => {
    const other = group(4, "Roblox", [UCHI]);
    expect(addBlockReason([MINECRAFT, other, LAUNCHER], NONE, [MINECRAFT, other])).toBe(GROUP_NESTED);
    expect(GROUP_NESTED).toBe("Группу нельзя добавить в другую группу");
  });

  it("ждущая и скрытая — те же причины, что у «Объединить»", () => {
    expect(addBlockReason([LAUNCHER], new Set([LAUNCHER.path]), groups)).toBe(MERGE_PENDING);
    expect(addBlockReason([{ ...LAUNCHER, hidden: true }], NONE, groups)).toBe(MERGE_HIDDEN);
  });

  it("выбор группы: только видимые группы, по названию", () => {
    const roblox = group(4, "roblox", [UCHI]);
    const hiddenGroup = group(5, "Аниме", [], { hidden: true });
    const list = [LAUNCHER, MINECRAFT, hiddenGroup, roblox, { ...JAVAW, groupId: 3 }];
    expect(groupChoices(list).map((g) => g.path)).toEqual(["group:3", "group:4"]);
  });
});

describe("разные категории и название группы", () => {
  it("одна категория — без вопроса", () => {
    expect(mergeCategoryNote([LAUNCHER, JAVAW])).toBe("");
  });

  it("разные категории — группе категория первой отмеченной (8.3.4 п. 6)", () => {
    expect(mergeCategoryNote([LAUNCHER, HELPER])).toBe("У программ разные категории. Группе будет «Игры»");
    expect(mergeCategoryNote([HELPER, LAUNCHER])).toBe("У программ разные категории. Группе будет «Прочее»");
    expect(mergeCategoryNote([UCHI, { ...LAUNCHER, category: "blocked" }])).toBe("У программ разные категории. Группе будет «Учёба»");
  });

  it("название группы: 1–60 символов после обрезки пробелов, ошибки — тексты службы", () => {
    expect(groupNameError("Minecraft")).toBe("");
    expect(groupNameError("   ")).toBe("Введите название");
    expect(groupNameError("")).toBe("Введите название");
    expect(groupNameError("я".repeat(60))).toBe("");
    expect(groupNameError(` ${"я".repeat(60)} `)).toBe("");
    expect(groupNameError("я".repeat(61))).toBe("Не длиннее 60 символов");
    // Символы вне основной плоскости считаются по одному, как utf8.RuneCountInString службы.
    expect(groupNameError("🎮".repeat(60))).toBe("");
  });

  it("порядок отметки сохраняется: первая отмеченная — первая (категория и название группы)", () => {
    const shown = [JAVAW, LAUNCHER, HELPER];
    const picked = orderedSelection([HELPER.path, "c:\\нет в списке.exe", LAUNCHER.path], shown);
    expect(picked.map((p) => p.name)).toEqual(["mc-helper", "Minecraft Launcher"]);
  });
});

describe("поиск находит группу по участнику", () => {
  const view = { query: "", filter: "all" as const, sort: { key: "name" as const, dir: "asc" as const } };

  it("по названию, имени файла и пути участника — строка группы в списке", () => {
    const list = [LAUNCHER, UCHI, MINECRAFT];
    expect(visiblePrograms(list, { ...view, query: "javaw" }).map((p) => p.path)).toEqual(["group:3"]);
    expect(visiblePrograms(list, { ...view, query: "java-runtime" }).map((p) => p.path)).toEqual(["group:3"]);
    const renamed = group(6, "Игра", [{ ...JAVAW, name: "Джава", fileName: "javaw" }]);
    expect(visiblePrograms([renamed], { ...view, query: "javaw" }).map((p) => p.path)).toEqual(["group:6"]);
    // Путь строки группы «group:3» не ищется: родитель его не видит.
    expect(visiblePrograms(list, { ...view, query: "group" })).toEqual([]);
  });

  it("фильтр категории и сортировка по времени — по строке группы", () => {
    const big = group(7, "Big", [{ ...JAVAW, weekS: 3600 }, { ...HELPER, weekS: 600 }]);
    const list = [{ ...LAUNCHER, weekS: 4000 }, big, UCHI];
    expect(visiblePrograms(list, { ...view, sort: { key: "week", dir: "desc" } }).map((p) => p.name)).toEqual(["Big", "Minecraft Launcher", "Учи.ру"]);
    expect(visiblePrograms(list, { ...view, filter: "games" }).map((p) => p.name)).toEqual(["Big", "Minecraft Launcher"]);
  });
});
