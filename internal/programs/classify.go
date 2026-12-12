package programs

import (
	"strings"
	"sync"
)

// Verdict — что делать с программой (RM3-1). Нулевое значение — «система»: не трогать.
type Verdict int

const (
	VerdictSystem    Verdict = iota // не трогать: система, PC Block, непригодный путь
	VerdictAllow                    // разрешена, категория в Result.Category
	VerdictForbidden                // запрещена родителем (R13)
	VerdictUnknown                  // незнакомая: ждёт решения родителя (R12)
	VerdictHidden                   // скрыта родителем (D-57, RF9-2): не закрывать, секунда не засчитывается (D-63)
)

// String — вердикт для журнала работы.
func (v Verdict) String() string {
	switch v {
	case VerdictSystem:
		return "система"
	case VerdictAllow:
		return "разрешена"
	case VerdictForbidden:
		return "запрещена"
	case VerdictUnknown:
		return "незнакомая"
	case VerdictHidden:
		return "скрыта"
	}
	return "?"
}

// Entry — программа из списка (таблица programs) для классификатора.
type Entry struct {
	Path        string // путь exe (нормализуется при Reload)
	Name        string // название из файла
	CustomName  string // своё название родителя (D-59); пусто — название из файла
	Category    string // Cat*
	Fingerprint string // «размер:время изменения» (RM3-12); пусто — сверять не нужно
	Publisher   string // издатель (CompanyName) решения в профиле: по нему решение переходит на новые версии (RM3-13)
	Hidden      bool   // скрыта родителем (D-57): не закрывается и ничего не передаёт корню и профилю (RF9-2)
	// Parent — категорию поставил родитель (source parent). Запрет браузера из каталога (не от
	// родителя) корню приложения не передаётся: иначе «Запрещено» у chrome.exe досталось бы всем
	// программам папки издателя (Google Диск, WebView2 рядом с Edge).
	Parent bool
	// GroupID, GroupName — группа программ (FR-50): участник называется названием группы; его
	// решение по имени файла переходит на новые версии вместе с группой (R-6). 0 — не в группе.
	GroupID   int64
	GroupName string
}

// Result — итог классификации.
type Result struct {
	Verdict     Verdict
	Category    string // категория для VerdictAllow и VerdictForbidden («blocked»), «system» по списку, «other» у VerdictHidden
	Known       bool   // путь есть в списке программ (точное совпадение, отпечаток не разошёлся)
	Name        string // название для людей (DisplayName: своё, из списка или из пути; не длиннее MaxNameLen)
	WasCategory string // VerdictUnknown после подмены файла: прежняя категория («раньше: Игра», RM3-12)
	// GroupID — группа программ (FR-50): у участника и у новой версии файла участника (R-6: то же
	// имя файла в той же папке приложения, в профиле — ещё и тот же издатель), когда решение взято
	// у участника группы; у новой версии Known = false — служба вставит её в группу. 0 — нет.
	GroupID int64
}

// Classifier — классификация пути exe по списку программ, корням приложений и каталогу (RM3-1).
// Безопасен для одновременного использования: Reload меняет список целиком под блокировкой,
// Classify видит либо старый, либо новый список.
type Classifier struct {
	roots Roots
	cat   Catalog

	mu      sync.RWMutex
	exact   map[string]Entry  // по ключу программы (Roots.StableKey)
	rootCat map[string]string // корень приложения → наследуемая категория
	// profile — решения в профилях (RM3-13): «корень без имени профиля|имя файла» → издатели и
	// категории. Корень без имени профиля: решение действует для всех детей (R12).
	profile map[string][]profileRule
	// rootName — решения участников групп в корнях приложений Program Files (R-6): «корень|имя
	// файла» → категория и номер группы. Скрытые участники здесь не бывают (RF9-2).
	rootName map[string]groupRule
}

// groupRule — решение участника группы для новых версий его файла в корне приложения (R-6).
type groupRule struct {
	category string
	group    int64
	name     string
}

// profileRule — решение родителя в профиле: exe с тем же именем файла и тем же издателем внутри
// того же корня приложения профиля или той же папки временных файлов приложения (FB-19) получает
// категорию решения.
type profileRule struct {
	publisher string // нормализованный издатель (publisherKey)
	category  string
	group     int64  // группа участника (FR-50, R-6); 0 — не в группе
	groupName string // название группы
}

// publisherKey — издатель для сравнения: без пробелов по краям, без учёта регистра.
func publisherKey(p string) string { return strings.ToLower(strings.TrimSpace(p)) }

// profileRank — какая категория побеждает, если у одного имени и издателя несколько решений:
// запрет, затем игры, прочее, учёба (учёба даёт больше всего прав).
var profileRank = map[string]int{CatStudy: 1, CatOther: 2, CatGames: 3, CatBlocked: 4}

// bestProfileRule — решение в профиле для exe издателя publisher (пустая категория — нет): самая
// сильная категория; при равной — правило участника группы (R-6), из групп — с меньшим номером.
func bestProfileRule(rules []profileRule, publisher string) profileRule {
	var best profileRule
	pub := publisherKey(publisher)
	if pub == "" {
		return best
	}
	for _, r := range rules {
		if r.publisher != pub {
			continue
		}
		rk, bk := profileRank[r.category], profileRank[best.category]
		switch {
		case rk > bk:
			best = r
		case rk == bk && rk > 0 && r.group != 0 && (best.group == 0 || r.group < best.group):
			best = r
		}
	}
	return best
}

// profileKey — ключ решений в профиле для нормализованного пути: корень без имени профиля и имя
// файла; ok = false — путь не в корне приложения профиля и не в папке временных файлов
// приложения (AppData\Local\Temp\<папка>, FB-19: установщик перезаписывается при каждом запуске).
func (c *Classifier) profileKey(p string) (string, bool) {
	rel := c.roots.profileRel(p)
	if rel == "" {
		rel = c.roots.tempRel(p)
	}
	if rel == "" {
		return "", false
	}
	rel = rel[strings.Index(rel, `\`)+1:] // без имени профиля
	return rel + "|" + p[strings.LastIndex(p, `\`)+1:], true
}

// NewClassifier создаёт классификатор с пустым списком программ.
func NewClassifier(roots Roots, cat Catalog) *Classifier {
	return &Classifier{roots: roots, cat: cat, exact: map[string]Entry{}, rootCat: map[string]string{}, profile: map[string][]profileRule{},
		rootName: map[string]groupRule{}}
}

// Roots возвращает корни классификатора.
func (c *Classifier) Roots() Roots { return c.roots }

// Catalog возвращает каталог классификатора.
func (c *Classifier) Catalog() Catalog { return c.cat }

// inheritRank — сила категории при наследовании корнем приложения: запрет сильнее игр, игры
// сильнее прочего (вспомогательные exe и новые версии игры — тоже игра, новая версия
// запрещённой программы — тоже запрещена); учёба не наследуется и даёт «Прочее».
var inheritRank = map[string]int{CatOther: 1, CatStudy: 1, CatGames: 2, CatBlocked: 3}

// hidden — скрытие действует (D-57): запрет сильнее скрытия (RF9-5), поэтому скрытая запрещённая
// из старых данных закрывается и передаёт запрет корню, как видимая.
func (e Entry) hidden() bool { return e.Hidden && e.Category != CatBlocked }

// Reload заменяет список программ (после снимка и решений родителя). Пустой и непригодный путь
// пропускается. Корень приложения считается по корням классификатора, а не берётся из базы:
// наследование возможно только внутри Program Files. Браузер из каталога (R15) без решения
// родителя корню ничего не передаёт: chrome.exe «Запрещено» не делает запрещённым Google Диск.
// Скрытая программа (D-57) известна по
// точному пути, но не передаёт категорию корню приложения и профилю (RF9-2): иначе скрытие
// запускалки решало бы судьбу соседних exe, в том числе самой игры.
func (c *Classifier) Reload(entries []Entry) {
	exact := make(map[string]Entry, len(entries))
	rank := map[string]int{}
	profile := map[string][]profileRule{}
	rootName := map[string]groupRule{}
	for _, e := range entries {
		p := c.roots.StableKey(e.Path) // все версии пакета магазина — одна программа (RM4-11)
		if p == "" {
			continue
		}
		e.Path = p
		exact[p] = e
		if e.hidden() {
			continue
		}
		if key, ok := c.profileKey(p); ok {
			// В профиле решение наследуется только по имени файла и издателю (RM3-13).
			if pub := publisherKey(e.Publisher); pub != "" && profileRank[e.Category] > 0 {
				profile[key] = append(profile[key], profileRule{publisher: pub, category: e.Category, group: e.GroupID, groupName: e.GroupName})
			}
			continue
		}
		if _, browser := c.cat.ForbiddenBrowser(p); browser && !e.Parent {
			continue // запрет браузера из каталога — только самому браузеру, не папке издателя
		}
		root := c.roots.AppRoot(p)
		if r := inheritRank[e.Category]; root != "" && r > rank[root] {
			rank[root] = r
		}
		if root != "" && e.GroupID != 0 && profileRank[e.Category] > 0 {
			// Новая версия файла участника в том же корне — в группу (R-6); у одного имени в разных
			// группах — группа с меньшим номером.
			key := root + "|" + p[strings.LastIndex(p, `\`)+1:]
			if old, ok := rootName[key]; !ok || e.GroupID < old.group {
				rootName[key] = groupRule{category: e.Category, group: e.GroupID, name: e.GroupName}
			}
		}
	}
	rootCat := make(map[string]string, len(rank))
	for root, r := range rank {
		switch r {
		case 3:
			rootCat[root] = CatBlocked
		case 2:
			rootCat[root] = CatGames
		default:
			rootCat[root] = CatOther
		}
	}
	c.mu.Lock()
	c.exact, c.rootCat, c.profile, c.rootName = exact, rootCat, profile, rootName
	c.mu.Unlock()
}

// NeedsPublisher сообщает, что для пути нужно прочитать издателя exe и передать его в Classify:
// путь в корне приложения профиля или в папке временных файлов приложения (FB-19), его нет в списке (или есть с отпечатком: обновление на
// месте), а в этом корне есть решение с тем же именем файла и издателем (RM3-13), или путь в
// папке Brave профиля (RM4-8). Остальным путям издатель не нужен: опрос не замедляется.
func (c *Classifier) NeedsPublisher(path string) bool {
	p := c.roots.StableKey(path)
	key, ok := c.profileKey(p)
	if !ok {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if e, known := c.exact[p]; known && e.Fingerprint == "" {
		return false // точный путь без отпечатка: решение действует и без издателя
	}
	return len(c.profile[key]) > 0 || c.roots.braveProfileRel(p) != "" // Brave в профиле — по издателю (RM4-8)
}

// SavedFingerprint — отпечаток, сохранённый в списке программ для пути (пусто — сверять не нужно);
// known = false — пути в списке нет. Для журнала работы о первом решении (B-67).
func (c *Classifier) SavedFingerprint(path string) (fp string, known bool) {
	p := c.roots.StableKey(path)
	c.mu.RLock()
	defer c.mu.RUnlock()
	e, known := c.exact[p]
	return e.Fingerprint, known
}

// NeedsFingerprint сообщает, что для пути в списке сохранён отпечаток файла: наблюдателю нужно
// прочитать отпечаток и передать его в Classify (RM3-12).
func (c *Classifier) NeedsFingerprint(path string) bool {
	p := c.roots.StableKey(path)
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.exact[p].Fingerprint != ""
}

// Classify определяет вердикт для пути exe (путь версии пакета магазина или его ключ StableKey —
// одно и то же) строго в порядке RM3-1 и RM4-8:
//  1. пустой или непригодный путь — «система» (PL-9: «не знаю» = «не трогать»);
//  2. класс «система» (папка Windows, PC Block, WebView2, пакеты компонентов Windows, обновлятор
//     Brave в Program Files);
//  3. точный путь в списке: категория программы (скрытая родителем — «скрыта», D-57); для записи с отпечатком при другом или
//     непрочитанном отпечатке (fingerprint "") — «незнакомая» с прежней категорией, кроме корня
//     профиля, где файл обновился на месте с тем же издателем (RM3-13) (RM3-12, Д-1:
//     иначе ребёнок закроет системе доступ к свойствам своего файла и подменит exe; подмена
//     важнее скрытия: скрытая тоже снова «ждёт решения»). Это закрытие
//     одной программы, а не блокировка компьютера (R18 не нарушается). Решение родителя
//     сильнее каталога браузеров (RM4-8);
//  4. папка Brave в профиле (RM4-8, PL-20) с издателем «Brave Software»: сам Brave
//     («brave-browser\application\brave.exe») — «Прочее», известные служебные exe папки
//     (braveProfileService: обновлятор, обработчик сбоев, уведомления) — «система»; прочие exe
//     папки, пустой или чужой издатель — дальше по порядку;
//  5. браузер из каталога, кроме Brave, в любом каталоге — «запрещена» (R15, D-68);
//  6. корень приложения в профиле пользователя или папка временных файлов приложения
//     «AppData\Local\Temp\<папка>» (RM3-13, FB-19): категория решения с тем же именем файла
//     и тем же издателем (publisher; пустой — не наследуется), иначе «незнакомая»;
//  7. корень приложения в Program Files: наследуемая категория корня;
//  8. каталог по имени файла (в WindowsApps и по имени пакета) — только в доверенных каталогах;
//  9. иначе «незнакомая».
func (c *Classifier) Classify(path, fingerprint, publisher string) Result {
	p := c.roots.StableKey(path) // путь версии пакета магазина и ключ — одна программа (RM4-11)
	if p == "" {
		return Result{Verdict: VerdictSystem}
	}
	name := NameFromPath(path)
	if c.roots.IsSystem(p) {
		return Result{Verdict: VerdictSystem, Name: name}
	}
	pkey, inProfile := c.profileKey(p)
	root := c.roots.AppRoot(p)
	c.mu.RLock()
	e, known := c.exact[p]
	rootCat, inRoot := c.rootCat[root]
	member, inGroupRoot := c.rootName[root+"|"+p[strings.LastIndex(p, `\`)+1:]]
	rules := c.profile[pkey]
	c.mu.RUnlock()
	if known {
		name = GroupDisplayName(e.GroupName, e.CustomName, e.Name, path)
		if e.Fingerprint != "" && fingerprint != e.Fingerprint {
			// В корне профиля файл мог обновиться на месте: решение действует, если совпали имя
			// файла и непустой издатель (сам этот путь — тоже кандидат). Вне профиля — подмена.
			if best := bestProfileRule(rules, publisher); inProfile && best.category != "" {
				return verdictOf(best.category, false, name)
			}
			return Result{Verdict: VerdictUnknown, Name: name, WasCategory: e.Category}
		}
		if e.hidden() {
			return Result{Verdict: VerdictHidden, Category: CatOther, Known: true, Name: name, GroupID: e.GroupID}
		}
		r := verdictOf(e.Category, true, name)
		r.GroupID = e.GroupID
		return r
	}
	if rel := c.roots.braveProfileRel(p); rel != "" && isBravePublisher(publisher) {
		if rel == braveProfileMain {
			return Result{Verdict: VerdictAllow, Category: CatOther, Name: name}
		}
		if braveProfileService(rel) {
			return Result{Verdict: VerdictSystem, Name: name}
		}
	}
	if _, ok := c.cat.ForbiddenBrowser(p); ok {
		return Result{Verdict: VerdictForbidden, Category: CatBlocked, Name: name}
	}
	if inProfile {
		best := bestProfileRule(rules, publisher)
		if best.category == "" {
			return Result{Verdict: VerdictUnknown, Name: name}
		}
		if best.group != 0 {
			// Новая версия файла участника группы (R-6): решение и название группы.
			r := verdictOf(best.category, false, GroupDisplayName(best.groupName, "", "", path))
			r.GroupID = best.group
			return r
		}
		return verdictOf(best.category, false, name)
	}
	if inGroupRoot {
		// То же имя файла, что у участника группы в этом корне Program Files (R-6): решение группы,
		// а не наследуемая категория корня.
		r := verdictOf(member.category, false, GroupDisplayName(member.name, "", "", path))
		r.GroupID = member.group
		return r
	}
	if inRoot {
		return verdictOf(rootCat, false, name)
	}
	if cat, ok := c.CatalogCategory(p); ok {
		return Result{Verdict: VerdictAllow, Category: cat, Name: name}
	}
	return Result{Verdict: VerdictUnknown, Name: name}
}

// braveProfileMain — сам Brave внутри папки Brave профиля.
const braveProfileMain = `brave-browser\application\brave.exe`

// isBravePublisher — издатель exe — Brave Software (CompanyName «Brave Software, Inc.», PL-20).
func isBravePublisher(publisher string) bool {
	return strings.HasPrefix(publisherKey(publisher), "brave software")
}

// CatalogCategory — категория по встроенному каталогу (RM3-1 п.4): только для путей в доверенных
// каталогах; по имени файла, а в WindowsApps ещё и по имени пакета Store (Д-3). Снимок и
// классификатор узнают каталог одинаково.
func (c *Classifier) CatalogCategory(path string) (string, bool) {
	p := Normalize(path)
	if !c.roots.IsTrusted(p) {
		return "", false
	}
	if cat, ok := c.cat.Lookup(p); ok {
		return cat, true
	}
	if pkg, ok := c.roots.storePackage(p); ok {
		return c.cat.LookupFamily(pkg.name)
	}
	return "", false
}

// verdictOf превращает категорию в вердикт. Непонятная категория — «система»: не трогать.
func verdictOf(cat string, known bool, name string) Result {
	switch cat {
	case CatGames, CatStudy, CatOther:
		return Result{Verdict: VerdictAllow, Category: cat, Known: known, Name: name}
	case CatBlocked:
		return Result{Verdict: VerdictForbidden, Category: cat, Known: known, Name: name}
	case CatSystem:
		return Result{Verdict: VerdictSystem, Category: cat, Known: known, Name: name}
	}
	return Result{Verdict: VerdictSystem, Known: known, Name: name}
}
