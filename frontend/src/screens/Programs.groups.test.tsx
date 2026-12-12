import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import Programs from "./Programs";
import { installBackend, uninstallBackend, type MockBackend, type MockOptions } from "../__mocks__/backend";
import type { ProgramDTO } from "../types";

// Группы программ (FR-50, D-129, ТЗ 8.3.4 п. 6–9; UX-сценарии 3–4 плана 0.8.7): «Объединить» с
// вопросом про разные категории и окном «Название группы», строка группы с участниками,
// «Добавить в группу», «Разъединить» с подтверждением, «Отменить» 10 с, недоступность с пояснением.

let mock: MockBackend;

const NOW = new Date(2026, 11, 12, 12, 0, 0);
const LAUNCHER = "c:\\program files\\minecraft launcher\\minecraftlauncher.exe";
const JAVAW = "c:\\users\\миша\\appdata\\roaming\\.minecraft\\runtime\\java-runtime-gamma\\bin\\javaw.exe";
const HELPER = "c:\\program files\\minecraft launcher\\mc-helper.exe";
const BRAVE = "c:\\program files\\bravesoftware\\brave-browser\\application\\brave.exe";
const UCHI = "c:\\program files\\uchi\\uchi.exe";
const ROBLOX = "c:\\users\\миша\\appdata\\local\\roblox\\robloxplayerbeta.exe";

const plain = (): ProgramDTO[] => [
  { path: LAUNCHER, name: "Minecraft Launcher", publisher: "Mojang", category: "games", source: "catalog", weekS: 600 },
  { path: JAVAW, name: "javaw", publisher: "Eclipse Adoptium", category: "games", source: "parent", weekS: 2 * 3600 },
  { path: HELPER, name: "mc-helper", publisher: "", category: "other", source: "parent", weekS: 0 },
  { path: BRAVE, name: "Brave", publisher: "Brave Software, Inc.", category: "other", source: "snapshot", weekS: 5400 },
  { path: UCHI, name: "Учи.ру", publisher: "Учи.ру", category: "study", source: "parent", weekS: 1800 },
];

/** Группа «Minecraft» (№ 3) из javaw и лаунчера, как её присылает служба. */
const withGroup = (): ProgramDTO[] => [
  {
    path: "group:3",
    name: "Minecraft",
    publisher: "Mojang",
    category: "games",
    source: "parent",
    weekS: 0,
    groupId: 3,
    members: [
      { path: JAVAW, name: "javaw", publisher: "Eclipse Adoptium", category: "games", source: "parent", weekS: 2 * 3600, groupId: 3 },
      { path: LAUNCHER, name: "Minecraft Launcher", publisher: "Mojang", category: "games", source: "catalog", weekS: 600, groupId: 3 },
    ],
  },
  { path: HELPER, name: "mc-helper", publisher: "", category: "other", source: "parent", weekS: 0 },
  { path: BRAVE, name: "Brave", publisher: "Brave Software, Inc.", category: "other", source: "snapshot", weekS: 5400 },
  { path: ROBLOX, name: "Roblox", publisher: "Roblox Corporation", category: "games", source: "parent", weekS: 0, hidden: true },
];

function setup(opts: MockOptions = {}) {
  mock = installBackend({ sessionActive: true, pending: [], programs: plain(), ...opts });
  const user = userEvent.setup({ advanceTimers: (ms) => vi.advanceTimersByTime(ms) });
  render(<Programs />);
  return user;
}

const allBlock = () => screen.getByRole("region", { name: "Все программы" });
const rowOf = (name: string) => within(allBlock()).getByRole("row", { name });
const tick = (user: ReturnType<typeof userEvent.setup>, name: string) => user.click(within(rowOf(name)).getByRole("checkbox", { name: `Отметить «${name}»` }));
const payloads = (command: string) => mock.calls.filter((c) => c.command === command).map((c) => c.payload);
const bulk = () => allBlock().querySelector<HTMLElement>(".bulk-actions")!;
const describedText = (el: HTMLElement) => document.getElementById(el.getAttribute("aria-describedby") ?? "")?.textContent;

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true, now: NOW });
});

afterEach(() => {
  vi.useRealTimers();
  uninstallBackend();
});

describe("Группы: «Объединить» (сценарий 3)", () => {
  // Ловит: категория и название берутся не у первой отмеченной (порядок списка вместо порядка
  // отметки); вопрос про разные категории пропущен; участники остаются отдельными строками.
  it("разные категории: вопрос, «Название группы» с названием первой отмеченной, строка группы и «Отменить»", async () => {
    const user = setup();
    await screen.findByRole("region", { name: "Все программы" });
    await tick(user, "Minecraft Launcher");
    await tick(user, "mc-helper");
    await tick(user, "javaw");
    expect(within(bulk()).getByText("Выбрано: 3")).toBeTruthy();
    await user.click(within(bulk()).getByRole("button", { name: "Объединить" }));

    const ask = screen.getByRole("dialog", { name: "Объединить программы" });
    expect(within(ask).getByText("У программ разные категории. Группе будет «Игры»")).toBeTruthy();
    await user.click(within(ask).getByRole("button", { name: "Объединить" }));

    const named = screen.getByRole("dialog", { name: "Название группы" });
    const field = within(named).getByRole("textbox", { name: "Название" }) as HTMLInputElement;
    expect(field.value).toBe("Minecraft Launcher");
    expect(document.activeElement).toBe(field);
    expect([field.selectionStart, field.selectionEnd]).toEqual([0, "Minecraft Launcher".length]);
    expect(within(named).getByText("Войдут: Minecraft Launcher, mc-helper, javaw")).toBeTruthy();
    await user.clear(field);
    await user.type(field, "Minecraft");
    await user.click(within(named).getByRole("button", { name: "Объединить" }));

    expect(await screen.findByText("Программы объединены в «Minecraft»")).toBeTruthy();
    expect(payloads("GroupCreate")).toEqual([{ name: "Minecraft", paths: [LAUNCHER, HELPER, JAVAW] }]);
    expect(screen.queryByRole("dialog")).toBeNull();
    const row = rowOf("Minecraft");
    expect(within(row).getByRole("button", { name: /3 программы$/ }).getAttribute("aria-expanded")).toBe("false");
    expect((within(row).getByRole("combobox", { name: "Категория для «Minecraft»" }) as HTMLSelectElement).value).toBe("games");
    expect(within(row).getByText("2 ч 10 мин")).toBeTruthy();
    expect(within(allBlock()).queryByRole("row", { name: "javaw" })).toBeNull();
    expect(screen.queryByText(/^Выбрано:/)).toBeNull();

    await user.click(screen.getByRole("button", { name: "Отменить" }));
    expect(await screen.findByText("Решение отменено")).toBeTruthy();
    expect(mock.count("GroupUndo")).toBe(1);
    expect(rowOf("javaw")).toBeTruthy();
    expect(within(allBlock()).queryByRole("row", { name: "Minecraft" })).toBeNull();
  });

  it("одна категория: без вопроса, сразу «Название группы»; Enter в поле объединяет", async () => {
    const user = setup();
    await screen.findByRole("region", { name: "Все программы" });
    await tick(user, "javaw");
    await tick(user, "Minecraft Launcher");
    await user.click(within(bulk()).getByRole("button", { name: "Объединить" }));
    const named = screen.getByRole("dialog", { name: "Название группы" });
    const field = within(named).getByRole("textbox", { name: "Название" }) as HTMLInputElement;
    expect(field.value).toBe("javaw");
    await user.clear(field);
    await user.type(field, "Minecraft{Enter}");
    expect(await screen.findByText("Программы объединены в «Minecraft»")).toBeTruthy();
    expect(payloads("GroupCreate")).toEqual([{ name: "Minecraft", paths: [JAVAW, LAUNCHER] }]);
  });

  // Ловит: пустое название уходит службе или ошибка видна не у поля; Esc и «Отмена» шлют запрос.
  it("ошибка названия у поля; «Отмена» и Esc закрывают окно без запроса", async () => {
    const user = setup();
    await screen.findByRole("region", { name: "Все программы" });
    await tick(user, "javaw");
    await tick(user, "Minecraft Launcher");
    await user.click(within(bulk()).getByRole("button", { name: "Объединить" }));
    let named = screen.getByRole("dialog", { name: "Название группы" });
    const field = within(named).getByRole("textbox", { name: "Название" });
    await user.clear(field);
    await user.type(field, "   ");
    await user.click(within(named).getByRole("button", { name: "Объединить" }));
    expect(field.getAttribute("aria-invalid")).toBe("true");
    expect(describedText(field)).toBe("Введите название");
    expect(document.activeElement).toBe(field);
    await user.type(field, "я".repeat(61));
    expect(field.getAttribute("aria-invalid")).toBeNull(); // правка снимает ошибку
    await user.click(within(named).getByRole("button", { name: "Объединить" }));
    expect(describedText(field)).toBe("Не длиннее 60 символов");
    expect(mock.count("GroupCreate")).toBe(0);
    await user.click(within(named).getByRole("button", { name: "Отмена" }));
    expect(screen.queryByRole("dialog")).toBeNull();

    await user.click(within(bulk()).getByRole("button", { name: "Объединить" }));
    named = screen.getByRole("dialog", { name: "Название группы" });
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(mock.count("GroupCreate")).toBe(0);
    expect(within(bulk()).getByText("Выбрано: 2")).toBeTruthy(); // отметки на месте
  });

  // Ловит: отказ службы у поля «name» закрывает окно и теряет введённое; общий отказ остаётся в окне.
  it("отказ службы у поля — в окне у поля; другой отказ — сообщением на экране", async () => {
    const user = setup();
    await screen.findByRole("region", { name: "Все программы" });
    await tick(user, "javaw");
    await tick(user, "Minecraft Launcher");
    mock.override("GroupCreate", { ok: false, error: "Не длиннее 60 символов", field: "name" }, 1);
    await user.click(within(bulk()).getByRole("button", { name: "Объединить" }));
    const named = screen.getByRole("dialog", { name: "Название группы" });
    const field = within(named).getByRole("textbox", { name: "Название" }) as HTMLInputElement;
    await user.click(within(named).getByRole("button", { name: "Объединить" }));
    expect(await within(named).findByText("Не длиннее 60 символов")).toBeTruthy();
    expect(field.value).toBe("javaw");
    expect(field.getAttribute("aria-invalid")).toBe("true");

    mock.override("GroupCreate", { ok: false, error: "Сначала решите, что это за программа" }, 1);
    await user.click(within(named).getByRole("button", { name: "Объединить" }));
    expect(await screen.findByRole("alert")).toHaveProperty("textContent", "Сначала решите, что это за программа");
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("пока объединение в пути: «Сохраняю…», второе нажатие ничего не шлёт", async () => {
    const user = setup();
    await screen.findByRole("region", { name: "Все программы" });
    await tick(user, "javaw");
    await tick(user, "Minecraft Launcher");
    await user.click(within(bulk()).getByRole("button", { name: "Объединить" }));
    const named = screen.getByRole("dialog", { name: "Название группы" });
    let open!: () => void;
    const until = new Promise<void>((resolve) => (open = resolve));
    mock.override("GroupCreate", async (req) => {
      await until;
      return { ok: false, error: `не дошло: ${req.name}` };
    }, 1);
    await user.click(within(named).getByRole("button", { name: "Объединить" }));
    const busy = within(named).getByRole("button", { name: "Сохраняю…" });
    await user.click(busy);
    await act(async () => open());
    expect(mock.count("GroupCreate")).toBe(1);
  });
});

describe("Группы: «Объединить» недоступна с пояснением (ТЗ 8.0 п. 5, FR-50)", () => {
  it("одна отмеченная: недоступна, причина рядом, нажатие ничего не открывает", async () => {
    const user = setup();
    await screen.findByRole("region", { name: "Все программы" });
    await tick(user, "javaw");
    const merge = within(bulk()).getByRole("button", { name: "Объединить" });
    expect(merge.getAttribute("aria-disabled")).toBe("true");
    expect(describedText(merge)).toBe("Отметьте две программы или больше");
    await user.click(merge);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  // П8: строка группы среди отмеченных.
  it("строка группы среди отмеченных: «Чтобы добавить программы в «Minecraft», нажмите «Добавить в группу»»", async () => {
    const user = setup({ programs: withGroup() });
    await screen.findByRole("region", { name: "Все программы" });
    await tick(user, "Minecraft");
    await tick(user, "Brave");
    const merge = within(bulk()).getByRole("button", { name: "Объединить" });
    expect(merge.getAttribute("aria-disabled")).toBe("true");
    expect(describedText(merge)).toBe("Чтобы добавить программы в «Minecraft», нажмите «Добавить в группу»");
  });

  it("скрытые (фильтр «Скрытые»): «Сначала покажите скрытую программу»", async () => {
    const user = setup({ programs: withGroup() });
    await screen.findByRole("region", { name: "Все программы" });
    await user.click(within(allBlock()).getByRole("button", { name: /^Скрытые/ }));
    await tick(user, "Roblox");
    const merge = within(bulk()).getByRole("button", { name: "Объединить" });
    expect(merge.getAttribute("aria-disabled")).toBe("true");
    expect(describedText(merge)).toBe("Сначала покажите скрытую программу");
  });

  it("групп нет: «Добавить в группу» недоступна — «Групп пока нет: сначала объедините программы»", async () => {
    const user = setup();
    await screen.findByRole("region", { name: "Все программы" });
    await tick(user, "Brave");
    const add = within(bulk()).getByRole("button", { name: "Добавить в группу" });
    expect(add.getAttribute("aria-disabled")).toBe("true");
    expect(describedText(add)).toBe("Групп пока нет: сначала объедините программы");
    await user.click(add);
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});

describe("Группы: строка группы (8.3.4 п. 7)", () => {
  // Ловит: участники видны отдельными строками или не раскрываются; время группы не сумма.
  it("строка «Minecraft · 2 программы», сумма за неделю; раскрытие показывает участников с путями и временем", async () => {
    const user = setup({ programs: withGroup() });
    await screen.findByRole("region", { name: "Все программы" });
    const row = rowOf("Minecraft");
    expect(within(row).getByText("2 ч 10 мин")).toBeTruthy();
    expect(within(allBlock()).queryByRole("row", { name: "javaw" })).toBeNull();
    const toggle = within(row).getByRole("button", { name: /2 программы$/ });
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    await user.click(toggle);
    expect(toggle.getAttribute("aria-expanded")).toBe("true");
    const javaw = rowOf("javaw");
    expect(within(javaw).getByText("2 ч 00 мин")).toBeTruthy();
    expect(javaw.textContent).toContain("javaw.exe");
    expect(within(javaw).queryByRole("checkbox")).toBeNull(); // участника отдельно не отмечают
    expect(within(rowOf("Minecraft Launcher")).getByText("10 мин")).toBeTruthy();
    for (const id of (toggle.getAttribute("aria-controls") ?? "").split(" ")) expect(document.getElementById(id)).not.toBeNull();
    await user.click(toggle);
    expect(within(allBlock()).queryByRole("row", { name: "javaw" })).toBeNull();
  });

  // Ловит (доступность, T6): у свёрнутой группы aria-controls ссылается на строки участников, которых
  // нет в DOM; имя кнопки «2 программы» не называет группу — диктор читает одинаковые кнопки у всех групп.
  it("кнопка раскрытия называет группу, aria-controls — только у раскрытой", async () => {
    const user = setup({ programs: withGroup() });
    await screen.findByRole("region", { name: "Все программы" });
    const toggle = within(rowOf("Minecraft")).getByRole("button", { name: "Участники «Minecraft»: 2 программы" });
    expect(toggle.textContent).toBe("2 программы");
    expect(toggle.hasAttribute("aria-controls")).toBe(false);
    await user.click(toggle);
    const ids = (toggle.getAttribute("aria-controls") ?? "").split(" ").filter(Boolean);
    expect(ids).toHaveLength(2);
    for (const id of ids) expect(document.getElementById(id)).not.toBeNull();
    await user.click(toggle);
    expect(toggle.hasAttribute("aria-controls")).toBe(false);
  });

  it("поиск по участнику находит группу", async () => {
    const user = setup({ programs: withGroup() });
    await screen.findByRole("region", { name: "Все программы" });
    await user.type(screen.getByRole("searchbox", { name: "Поиск по названию или папке" }), "javaw");
    expect(rowOf("Minecraft")).toBeTruthy();
    expect(within(allBlock()).queryByRole("row", { name: "Brave" })).toBeNull();
  });

  // Ловит (R-5): категория строки группы уходит как решение по ждущей (DecideProgram «group:3»
  // служба не знает), а не сменой категории всех участников.
  it("категория в строке группы — у всех участников: SetProgramsCategory «group:3»", async () => {
    const user = setup({ programs: withGroup() });
    await screen.findByRole("region", { name: "Все программы" });
    await user.selectOptions(within(rowOf("Minecraft")).getByRole("combobox", { name: "Категория для «Minecraft»" }), "blocked");
    expect(await screen.findByText("Minecraft: запрещена")).toBeTruthy();
    expect(payloads("SetProgramsCategory")).toEqual([{ paths: ["group:3"], category: "blocked" }]);
    expect(mock.count("DecideProgram")).toBe(0);
  });

  it("«Переименовать» группу: пустое — «Введите название» у поля, без запроса; новое — RenameProgram «group:3»", async () => {
    const user = setup({ programs: withGroup() });
    await screen.findByRole("region", { name: "Все программы" });
    await user.click(within(rowOf("Minecraft")).getByRole("button", { name: "Переименовать «Minecraft»" }));
    const field = screen.getByRole("textbox", { name: "Новое название для «Minecraft»" });
    expect(describedText(field)).toBe("До 60 символов");
    await user.clear(field);
    await user.click(screen.getByRole("button", { name: "Сохранить" }));
    expect(describedText(field)).toBe("Введите название");
    expect(mock.count("RenameProgram")).toBe(0);
    await user.type(field, "Майнкрафт{Enter}");
    expect(await screen.findByText("Название изменено")).toBeTruthy();
    expect(payloads("RenameProgram")).toEqual([{ path: "group:3", name: "Майнкрафт" }]);
    expect(rowOf("Майнкрафт")).toBeTruthy();
  });
});

describe("Группы: «Разъединить» (сценарий 4)", () => {
  it("подтверждение с названием, затем участники снова отдельными строками с категорией группы; «Отменить»", async () => {
    const user = setup({ programs: withGroup() });
    await screen.findByRole("region", { name: "Все программы" });
    await user.click(within(rowOf("Minecraft")).getByRole("button", { name: "Разъединить «Minecraft»" }));
    const ask = screen.getByRole("dialog", { name: "Разъединить группу" });
    expect(within(ask).getByText("Разъединить «Minecraft»? Программы снова будут отдельными строками")).toBeTruthy();
    await user.click(within(ask).getByRole("button", { name: "Отмена" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(mock.count("GroupUngroup")).toBe(0);

    await user.click(within(rowOf("Minecraft")).getByRole("button", { name: "Разъединить «Minecraft»" }));
    await user.click(within(screen.getByRole("dialog", { name: "Разъединить группу" })).getByRole("button", { name: "Разъединить" }));
    expect(await screen.findByText("Группа «Minecraft» разъединена")).toBeTruthy();
    expect(payloads("GroupUngroup")).toEqual([{ groupId: 3 }]);
    expect((within(rowOf("javaw")).getByRole("combobox") as HTMLSelectElement).value).toBe("games");
    expect((within(rowOf("Minecraft Launcher")).getByRole("combobox") as HTMLSelectElement).value).toBe("games");

    await user.click(screen.getByRole("button", { name: "Отменить" }));
    expect(await screen.findByText("Решение отменено")).toBeTruthy();
    expect(mock.count("GroupUndo")).toBe(1);
    expect(rowOf("Minecraft")).toBeTruthy();
  });
});

describe("Группы: «Добавить в группу» (FR-50)", () => {
  // Ловит: выбранная группа не та, что отмечена рядом с программами; уходит путь строки группы как
  // участник; решение группы не передаётся.
  it("выбор группы в окне, отмеченная группа выбрана сразу; программа получает категорию группы", async () => {
    const user = setup({ programs: withGroup() });
    await screen.findByRole("region", { name: "Все программы" });
    await tick(user, "Brave");
    await user.click(within(bulk()).getByRole("button", { name: "Добавить в группу" }));
    const dlg = screen.getByRole("dialog", { name: "Добавить в группу" });
    const choice = within(dlg).getByRole("radio", { name: /^Minecraft/ }) as HTMLInputElement;
    expect(choice.checked).toBe(true);
    expect(within(dlg).getByText("Программа получит категорию группы")).toBeTruthy();
    await user.click(within(dlg).getByRole("button", { name: "Добавить" }));
    expect(await screen.findByText("Программа добавлена в «Minecraft»")).toBeTruthy();
    expect(payloads("GroupAdd")).toEqual([{ groupId: 3, paths: [BRAVE] }]);
    expect(within(rowOf("Minecraft")).getByRole("button", { name: /3 программы$/ })).toBeTruthy();
    expect(within(allBlock()).queryByRole("row", { name: "Brave" })).toBeNull();
    expect(screen.getByRole("button", { name: "Отменить" })).toBeTruthy();
  });

  it("отмечены группа и программа: «Добавить в группу» доступна, в группу уходит только программа", async () => {
    const user = setup({ programs: withGroup() });
    await screen.findByRole("region", { name: "Все программы" });
    await tick(user, "mc-helper");
    await tick(user, "Minecraft");
    await user.click(within(bulk()).getByRole("button", { name: "Добавить в группу" }));
    await user.click(within(screen.getByRole("dialog", { name: "Добавить в группу" })).getByRole("button", { name: "Добавить" }));
    expect(await screen.findByText("Программа добавлена в «Minecraft»")).toBeTruthy();
    expect(payloads("GroupAdd")).toEqual([{ groupId: 3, paths: [HELPER] }]);
  });
});
