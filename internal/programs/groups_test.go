package programs

import "testing"

// Группы программ (FB-52, D-129, FR-50, R-6): название группы у участников и новая версия файла
// участника входит в группу сама.

const (
	grpJavawGamma = `c:\users\миша\appdata\roaming\.minecraft\runtime\java-runtime-gamma\bin\javaw.exe`
	grpJavawDelta = `c:\users\миша\appdata\roaming\.minecraft\runtime\java-runtime-delta\bin\javaw.exe`
	grpLauncher   = `c:\program files\minecraft launcher\minecraftlauncher.exe`
	grpAdoptium   = "Eclipse Adoptium"
)

func groupEntries(hidden bool, cat string) []Entry {
	return []Entry{
		{Path: grpJavawGamma, Name: "javaw", CustomName: "Джава", Category: cat, Publisher: grpAdoptium, Fingerprint: "1:1", Hidden: hidden,
			Parent: true, GroupID: 3, GroupName: "Minecraft"},
		{Path: grpLauncher, Name: "Minecraft Launcher", Category: cat, Hidden: hidden, Parent: true, GroupID: 3, GroupName: "Minecraft"},
	}
}

// Ловит: участник группы называется своим названием, а не группы (FR-50: плашки и журнал
// называют участника названием группы); у известного участника нет номера группы.
func TestClassifyGroupMemberName(t *testing.T) {
	c := NewClassifier(testRoots, Catalog{})
	c.Reload(groupEntries(false, CatGames))
	res := c.Classify(grpLauncher, "", "")
	if res.Verdict != VerdictAllow || res.Name != "Minecraft" || res.GroupID != 3 || !res.Known {
		t.Errorf("лаунчер = %+v, want разрешён «Minecraft», группа 3, известен", res)
	}
	if got := GroupDisplayName("Minecraft", "Джава", "javaw", grpJavawGamma); got != "Minecraft" {
		t.Errorf("GroupDisplayName = %q, want «Minecraft»", got)
	}
	if got := GroupDisplayName("", "Джава", "javaw", grpJavawGamma); got != "Джава" {
		t.Errorf("GroupDisplayName без группы = %q, want своё название", got)
	}
}

// Ловит (R-6, RM3-13): новая версия javaw того же издателя в корне профиля .minecraft не получает
// номер группы и её категорию; номер группы достаётся другому exe корня, чужому издателю или без
// издателя; скрытая группа передаёт решение (RF9-2).
func TestClassifyProfileNewVersionJoinsGroup(t *testing.T) {
	c := NewClassifier(testRoots, Catalog{})
	c.Reload(groupEntries(false, CatGames))
	res := c.Classify(grpJavawDelta, "9:9", grpAdoptium)
	if res.Verdict != VerdictAllow || res.Category != CatGames || res.GroupID != 3 || res.Name != "Minecraft" || res.Known {
		t.Errorf("новая версия javaw = %+v, want «Игры», группа 3, «Minecraft», не известна", res)
	}
	for name, tc := range map[string]struct{ path, pub string }{
		"другой exe корня": {`c:\users\миша\appdata\roaming\.minecraft\runtime\java-runtime-delta\bin\java.exe`, grpAdoptium},
		"чужой издатель":   {grpJavawDelta, "Evil Corp"},
		"без издателя":     {grpJavawDelta, ""},
	} {
		if res := c.Classify(tc.path, "9:9", tc.pub); res.Verdict != VerdictUnknown || res.GroupID != 0 {
			t.Errorf("%s = %+v, want «незнакомая» без группы", name, res)
		}
	}
	c.Reload(groupEntries(true, CatGames))
	if res := c.Classify(grpJavawDelta, "9:9", grpAdoptium); res.Verdict != VerdictUnknown || res.GroupID != 0 {
		t.Errorf("скрытая группа: %+v, want «незнакомая» без группы", res)
	}
	c.Reload(groupEntries(false, CatBlocked))
	if res := c.Classify(grpJavawDelta, "9:9", grpAdoptium); res.Verdict != VerdictForbidden || res.GroupID != 3 {
		t.Errorf("запрещённая группа: %+v, want «запрещена», группа 3", res)
	}
}

// Ловит (R-6, П4): номер группы достаётся решению, которое не выиграло (у того же имени и
// издателя решение не из группы сильнее); при равной категории участник группы не выбирается.
func TestClassifyProfileGroupOnlyForWinningRule(t *testing.T) {
	other := Entry{Path: `c:\users\миша\appdata\roaming\.minecraft\runtime\java-runtime-alpha\bin\javaw.exe`, Name: "javaw",
		Category: CatBlocked, Publisher: grpAdoptium, Parent: true}
	c := NewClassifier(testRoots, Catalog{})
	c.Reload(append(groupEntries(false, CatGames), other))
	if res := c.Classify(grpJavawDelta, "9:9", grpAdoptium); res.Verdict != VerdictForbidden || res.GroupID != 0 {
		t.Errorf("запрет вне группы сильнее: %+v, want «запрещена» без группы", res)
	}
	other.Category = CatGames
	c.Reload(append(groupEntries(false, CatGames), other))
	if res := c.Classify(grpJavawDelta, "9:9", grpAdoptium); res.GroupID != 3 {
		t.Errorf("равная категория: %+v, want группа 3", res)
	}
}

// Ловит (R-6): в Program Files новая версия с тем же именем файла в корне приложения не получает
// номер и категорию группы (категория — группы, а не наследуемая корня); другой exe корня
// получает номер группы.
func TestClassifyAppRootNewVersionJoinsGroup(t *testing.T) {
	blockedSibling := Entry{Path: `c:\program files\minecraft launcher\cheat.exe`, Name: "cheat", Category: CatBlocked, Parent: true}
	c := NewClassifier(testRoots, Catalog{})
	c.Reload(append(groupEntries(false, CatGames), blockedSibling))
	res := c.Classify(`c:\program files\minecraft launcher\v2\minecraftlauncher.exe`, "", "")
	if res.Verdict != VerdictAllow || res.Category != CatGames || res.GroupID != 3 || res.Name != "Minecraft" {
		t.Errorf("новая версия лаунчера = %+v, want «Игры» группы 3", res)
	}
	if res := c.Classify(`c:\program files\minecraft launcher\other.exe`, "", ""); res.GroupID != 0 || res.Verdict != VerdictForbidden {
		t.Errorf("другой exe корня = %+v, want наследуемая категория корня без группы", res)
	}
	c.Reload(append(groupEntries(true, CatGames), blockedSibling))
	if res := c.Classify(`c:\program files\minecraft launcher\v2\minecraftlauncher.exe`, "", ""); res.GroupID != 0 {
		t.Errorf("скрытая группа в Program Files: %+v, want без группы", res)
	}
}
