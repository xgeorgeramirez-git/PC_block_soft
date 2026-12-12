// Package programs — классификация программ по пути exe (веха M3: R12, R13, RM3-1, RM3-12):
// нормализация пути, доверенные каталоги и корни приложений, класс «система», встроенный каталог
// игр и браузеров и Classifier. Только стандартная библиотека: файловую систему и Windows пакет
// не трогает (8.3-имена и junction разворачивает адаптер Windows до вызова).
package programs

import (
	"strings"
	"unicode"
)

// MaxNameLen — наибольшая длина имени программы в символах для плашек и журнала (R22).
const MaxNameLen = 120

// Normalize приводит путь exe к виду ключа таблицы programs (RM3-1): нижний регистр, «/» → «\»,
// без префикса «\\?\» («\\?\UNC\» → «\\»), без «.», «..», двойных и хвостового разделителей.
// «..» не поднимается выше диска или сетевой папки. Путь должен быть абсолютным: «c:\…» или
// «\\сервер\папка\…»; относительный, пустой, «c:файл» или с нулевым символом — «» (непригоден).
// Пробелы и точки в именах папок не срезаются: «program files.» — другая папка, не Program Files.
func Normalize(path string) string {
	if path == "" || strings.ContainsRune(path, 0) {
		return ""
	}
	p := strings.ToLower(strings.ReplaceAll(path, "/", `\`))
	switch {
	case strings.HasPrefix(p, `\\?\unc\`):
		p = `\\` + p[len(`\\?\unc\`):]
	case strings.HasPrefix(p, `\\?\`), strings.HasPrefix(p, `\\.\`), strings.HasPrefix(p, `\??\`):
		p = p[4:]
	}
	var head, rest string
	switch {
	case len(p) >= 3 && p[0] >= 'a' && p[0] <= 'z' && p[1] == ':' && p[2] == '\\':
		head, rest = p[:2], p[3:]
	case strings.HasPrefix(p, `\\`):
		parts := strings.SplitN(p[2:], `\`, 3)
		if len(parts) < 2 || !plainSegment(parts[0]) || !plainSegment(parts[1]) {
			return ""
		}
		head = `\\` + parts[0] + `\` + parts[1]
		if len(parts) == 3 {
			rest = parts[2]
		}
	default:
		return ""
	}
	segs := make([]string, 0, 8)
	for _, s := range strings.Split(rest, `\`) {
		switch s {
		case "", ".":
			continue
		case "..":
			if len(segs) > 0 {
				segs = segs[:len(segs)-1]
			}
			continue
		}
		segs = append(segs, s)
	}
	if len(segs) == 0 {
		if strings.HasPrefix(head, `\\`) {
			return head
		}
		return head + `\`
	}
	return head + `\` + strings.Join(segs, `\`)
}

// plainSegment: имя сервера или сетевой папки — непустое, не «.» и не «..».
func plainSegment(s string) bool { return s != "" && s != "." && s != ".." }

// Roots — корни, от которых зависит класс программы (RM3-1). Значения уже нормализованы
// (Normalize); пустые не участвуют. В службе их даёт адаптер Windows (KnownFolders и каталог
// установки из os.Executable).
type Roots struct {
	SystemRoot      string // %SystemRoot%: «c:\windows»
	ProgramFiles    string // %ProgramFiles%: «c:\program files»
	ProgramFilesX86 string // %ProgramFiles(x86)%: «c:\program files (x86)»
	InstallDir      string // каталог установки PC Block: служба, страж, значок, окна
	ProgramData     string // %ProgramData%: «c:\programdata» (компоненты Защитника Windows, RM3-13)
	UserProfiles    string // папка профилей (KnownFolder UserProfiles): «c:\users» (RM3-13)
	// Store — папка пакетов Microsoft Store; «» — «<ProgramFiles>\windowsapps». В тестовом режиме —
	// TestMode\StoreRoot (RM4-11): настоящая WindowsApps защищена TrustedInstaller.
	Store string
}

// under сообщает, что нормализованный путь p лежит внутри root (строго глубже, по границе
// разделителя): «c:\program files games\x.exe» не внутри «c:\program files».
func under(p, root string) bool {
	if root == "" || p == "" {
		return false
	}
	pre := root
	if !strings.HasSuffix(pre, `\`) {
		pre += `\`
	}
	return len(p) > len(pre) && strings.HasPrefix(p, pre)
}

// IsTrusted сообщает, что путь лежит в доверенном каталоге (RM3-1): Program Files, Program Files
// (x86) или папка Windows. Ребёнок туда писать не может, поэтому каталог по имени файла и
// снимок без отпечатка действуют только здесь.
func (r Roots) IsTrusted(path string) bool {
	p := Normalize(path)
	return under(p, r.SystemRoot) || under(p, r.ProgramFiles) || under(p, r.ProgramFilesX86)
}

// IsSystem сообщает, что программа из класса «система» (RM3-1 п.1): папка Windows (в том числе
// SystemApps оболочки), каталог установки PC Block, WebView2 (и msedgewebview2.exe в папке Edge),
// обновлятор Brave («bravesoftware\update») внутри Program Files и пакеты компонентов Windows в
// WindowsApps (издатель windowsPackagePublisher). Остальные приложения Microsoft Store — не система
// (Д-3): ребёнок ставит их сам. Такие процессы наблюдатель не трогает никогда, их секунды идут как
// «Прочее».
func (r Roots) IsSystem(path string) bool {
	p := Normalize(path)
	if under(p, r.SystemRoot) || under(p, r.InstallDir) {
		return true
	}
	for _, pf := range []string{r.ProgramFiles, r.ProgramFilesX86} {
		if pf == "" {
			continue
		}
		// Служебные части Brave в Program Files (T6-4): обновлятор и обработчик сбоев системного
		// Brave; ребёнок туда писать не может.
		if under(p, pf+`\microsoft\edgewebview`) || under(p, pf+`\`+braveDir+`\update`) {
			return true
		}
		// WebView2 в папке версии Edge (PL-18): им пользуются чужие программы, он не браузер.
		if under(p, pf+`\microsoft\edge\application`) && strings.HasSuffix(p, `\`+webView2Exe) {
			return true
		}
	}
	if pkg, ok := r.storePackage(p); ok && pkg.publisher == windowsPackagePublisher {
		return true
	}
	if r.ProgramData != "" {
		pd := strings.TrimSuffix(r.ProgramData, `\`)
		for _, d := range defenderDirs {
			if under(p, pd+`\`+d) {
				return true
			}
		}
	}
	return false
}

// webView2Exe — имя файла WebView2: никогда не браузер и не запрещается (PL-18).
const webView2Exe = "msedgewebview2.exe"

// defenderDirs — папки Защитника Windows внутри %ProgramData% (RM3-13): его платформа обновляется
// в папки версий, ребёнок туда писать не может.
var defenderDirs = []string{`microsoft\windows defender`, `microsoft\windows defender advanced threat protection`}

// windowsPackagePublisher — код издателя пакетов компонентов Windows (MicrosoftWindows.*): их
// ставит и обновляет сама Windows, ребёнок такой пакет поставить не может.
const windowsPackagePublisher = "cw5n1h2txyewy"

// storeDir — папка пакетов Microsoft Store внутри %ProgramFiles%.
const storeDir = `windowsapps`

// StoreDir — нормализованная папка пакетов Microsoft Store: Store, иначе
// «<ProgramFiles>\windowsapps»; «» — ни той, ни другой нет.
func (r Roots) StoreDir() string {
	if r.Store != "" {
		return strings.TrimSuffix(r.Store, `\`)
	}
	if r.ProgramFiles == "" {
		return ""
	}
	return strings.TrimSuffix(r.ProgramFiles, `\`) + `\` + storeDir
}

// storePkg — пакет Microsoft Store по имени папки «имя_версия_архитектура_ресурс_издатель» или
// по папке ключа «имя__издатель» (StableKey).
type storePkg struct {
	dir       string // имя папки пакета как есть
	name      string // имя пакета без версии («microsoft.minecraftuwp»); «» — папка не по образцу
	publisher string // код издателя («8wekyb3d8bbwe»)
	versioned bool   // папка версии (5 частей), а не папка ключа
	rest      string // путь внутри папки пакета («msedge_proxy.exe»)
}

// family — семейство пакета «имя__издатель»: не зависит от версии и архитектуры (Д-3). Папка
// не по образцу — её имя как есть.
func (k storePkg) family() string {
	if k.name == "" {
		return k.dir
	}
	return k.name + "__" + k.publisher
}

// storePackage разбирает нормализованный путь внутри <StoreDir>\<пакет>\…; ok = false — путь не
// в пакете Store (или прямо в папке пакетов).
func (r Roots) storePackage(p string) (storePkg, bool) {
	base := r.StoreDir()
	if base == "" || !under(p, base) {
		return storePkg{}, false
	}
	dir, rest, ok := strings.Cut(p[len(base)+1:], `\`)
	if !ok || rest == "" {
		return storePkg{}, false
	}
	k := storePkg{dir: dir, rest: rest}
	switch f := strings.Split(dir, "_"); {
	case len(f) == 5 && f[0] != "" && f[4] != "":
		k.name, k.publisher, k.versioned = f[0], f[4], true
	case len(f) == 3 && f[0] != "" && f[1] == "" && f[2] != "":
		k.name, k.publisher = f[0], f[2] // папка ключа «имя__издатель»
	}
	return k, true
}

// StableKey — ключ программы (RM4-11, D-66): Normalize, а путь в папке версии пакета магазина
// «<StoreDir>\<имя>_<версия>_<арх>_<ресурс>_<издатель>\<путь exe>» — «<StoreDir>\<имя>__<издатель>\
// <путь exe>»: одна строка программы на все версии пакета. Папка не по образцу и путь вне папки
// пакетов — Normalize как есть. Идемпотентна: ключ — сам себе ключ.
func (r Roots) StableKey(path string) string {
	p := Normalize(path)
	if k, ok := r.storePackage(p); ok && k.versioned {
		return r.StoreDir() + `\` + k.family() + `\` + k.rest
	}
	return p
}

// containerDirs — папки Program Files, в которых лежат разные приложения одного издателя или
// общие компоненты: корнем приложения у них считается следующая папка («…\microsoft\edge»),
// иначе решение по одной программе Microsoft распространилось бы на все.
var containerDirs = map[string]bool{"microsoft": true, "common files": true}

// AppRoot возвращает корень приложения (RM3-1 п.3): первую папку внутри Program Files или Program
// Files (x86) («c:\program files\brave software»; в общих папках Microsoft и Common Files —
// вторую; в WindowsApps — семейство пакета без версии «…\windowsapps\имя__издатель», Д-3). Файл
// прямо в Program Files, сама папка и путь вне них — «».
func (r Roots) AppRoot(path string) string {
	p := Normalize(path)
	if store := r.StoreDir(); store != "" {
		if pkg, ok := r.storePackage(p); ok {
			return store + `\` + pkg.family()
		}
		if under(p, store) {
			return "" // файл прямо в папке пакетов: не приложение
		}
	}
	for _, pf := range []string{r.ProgramFiles, r.ProgramFilesX86} {
		if !under(p, pf) {
			continue
		}
		base := strings.TrimSuffix(pf, `\`)
		parts := strings.Split(p[len(base)+1:], `\`)
		if containerDirs[parts[0]] {
			if len(parts) < 3 {
				return ""
			}
			return base + `\` + parts[0] + `\` + parts[1]
		}
		if len(parts) < 2 {
			return ""
		}
		return base + `\` + parts[0]
	}
	return r.ProfileRoot(p)
}

// ProfileRoot возвращает корень приложения в профиле пользователя (RM3-13) по форме пути
// «<UserProfiles>\<имя>\appdata\local|roaming\…»: первая папка под Local и Roaming, вторая под
// Local\Programs и под Microsoft («…\local\microsoft\onedrive»). Local\Packages (данные Store),
// Local\Temp, LocalLow, файл прямо в этих папках и путь вне AppData — «».
func (r Roots) ProfileRoot(path string) string {
	rel := r.profileRel(Normalize(path))
	if rel == "" {
		return ""
	}
	return strings.TrimSuffix(r.UserProfiles, `\`) + `\` + rel
}

// profileRel — корень приложения в профиле относительно папки профилей, с именем профиля
// («миша\appdata\local\discord»); «» — не в корне приложения профиля. p нормализован.
func (r Roots) profileRel(p string) string {
	if !under(p, r.UserProfiles) {
		return ""
	}
	base := strings.TrimSuffix(r.UserProfiles, `\`)
	parts := strings.Split(p[len(base)+1:], `\`) // имя, appdata, local|roaming, папка, …, файл
	if len(parts) < 5 || parts[1] != "appdata" || (parts[2] != "local" && parts[2] != "roaming") {
		return ""
	}
	n := 4 // частей пути в корне
	switch first := parts[3]; {
	case parts[2] == "local" && (first == "packages" || first == "temp"):
		return ""
	case (parts[2] == "local" && first == "programs") || first == "microsoft":
		n = 5
	}
	if len(parts) <= n {
		return ""
	}
	return strings.Join(parts[:n], `\`)
}

// tempRel — папка временных файлов приложения в профиле относительно папки профилей, с именем
// профиля («danila\appdata\local\temp\roblox»): первая папка под AppData\Local\Temp, если файл
// лежит в ней или глубже; «» — путь не там (файл прямо в Temp: имена там случайные). Корнем
// приложения такая папка не считается (наследования категорий и app_root нет): по ней действует
// только правило «то же имя файла и тот же издатель» (FB-19, RM3-13). p нормализован.
func (r Roots) tempRel(p string) string {
	if !under(p, r.UserProfiles) {
		return ""
	}
	base := strings.TrimSuffix(r.UserProfiles, `\`)
	parts := strings.Split(p[len(base)+1:], `\`) // имя, appdata, local, temp, папка, …, файл
	if len(parts) < 6 || parts[1] != "appdata" || parts[2] != "local" || parts[3] != "temp" {
		return ""
	}
	return strings.Join(parts[:5], `\`)
}

// braveDir — папка Brave Software в Program Files и в AppData\Local профиля.
const braveDir = "bravesoftware"

// braveProfileRel — путь внутри папки Brave в профиле «<UserProfiles>\<имя>\appdata\local\
// bravesoftware\…» без неё («brave-browser\application\brave.exe»); «» — путь не там. p нормализован.
func (r Roots) braveProfileRel(p string) string {
	if !under(p, r.UserProfiles) {
		return ""
	}
	base := strings.TrimSuffix(r.UserProfiles, `\`)
	parts := strings.SplitN(p[len(base)+1:], `\`, 5) // имя, appdata, local, bravesoftware, остальное
	if len(parts) < 5 || parts[1] != "appdata" || parts[2] != "local" || parts[3] != braveDir {
		return ""
	}
	return parts[4]
}

// braveUpdatePrefixes — начала имён файлов обновлятора Brave в «bravesoftware\update\…»
// (braveupdate.exe, braveupdatebroker.exe, braveupdatecore.exe, bravecrashhandler64.exe…).
var braveUpdatePrefixes = []string{"braveupdate", "bravecrashhandler"}

// braveAppHelpers — служебные exe Brave рядом с brave.exe и в папке версии
// «brave-browser\application\<версия>\» (сборка Chromium и Brave VPN).
var braveAppHelpers = map[string]bool{
	"notification_helper.exe": true, "chrome_proxy.exe": true, "chrome_pwa_launcher.exe": true,
	"elevation_service.exe": true, "brave_vpn_helper.exe": true, "brave_vpn_wireguard_service.exe": true,
}

// braveProfileService сообщает, что путь внутри папки Brave профиля (braveProfileRel) — известная
// служебная часть Brave (ревью M4 F1-2): обновлятор и обработчик сбоев в «update\» (в том числе в
// папке версии), служебные exe в «brave-browser\application\» и его папке версии, установщик
// «brave-browser\application\<версия>\installer\setup.exe». Любой другой exe этой папки — не
// служебный: ребёнок может положить туда свою программу с подделанным издателем. Установщик
// обновления в «update\install\{GUID}\» — только по именам braveUpdateInstaller (возврат F1 №1).
func braveProfileService(rel string) bool {
	parts := strings.Split(rel, `\`)
	base := parts[len(parts)-1]
	switch {
	case parts[0] == "update" && (len(parts) == 2 || (len(parts) == 3 && isVersionDir(parts[1]))):
		for _, pre := range braveUpdatePrefixes {
			if strings.HasPrefix(base, pre) && strings.HasSuffix(base, ".exe") {
				return true
			}
		}
	case len(parts) == 4 && parts[0] == "update" && parts[1] == "install" && isGUIDDir(parts[2]):
		return braveUpdateInstaller(base)
	case len(parts) >= 3 && parts[0] == "brave-browser" && parts[1] == "application":
		switch dirs := parts[2 : len(parts)-1]; {
		case len(dirs) == 0:
			return braveAppHelpers[base]
		case len(dirs) == 1 && isVersionDir(dirs[0]):
			return braveAppHelpers[base]
		case len(dirs) == 2 && isVersionDir(dirs[0]) && dirs[1] == "installer":
			return base == "setup.exe"
		}
	}
	return false
}

// braveInstallerArch — окончания имени полного установщика Brave («brave_installer-x64.exe» в
// выпусках brave/brave-browser), которые обновлятор запускает из «update\install\{GUID}\».
var braveInstallerArch = []string{"brave_installer-x64.exe", "brave_installer-ia32.exe", "brave_installer-arm64.exe"}

// braveUpdateInstaller — имя файла, которое обновлятор Brave (Omaha) кладёт и запускает в
// «update\install\{GUID}\»: полный установщик Brave (по образцу Google Update — с номером версии
// впереди через «_»), BraveBrowserStandaloneSetup.exe и BraveBrowserSetup.exe, установщик самого
// обновлятора (braveupdate*), setup.exe. Любое другое имя — не служебное.
func braveUpdateInstaller(base string) bool {
	switch base {
	case "setup.exe", "bravebrowserstandalonesetup.exe", "bravebrowsersetup.exe":
		return true
	}
	if strings.HasPrefix(base, "braveupdate") && strings.HasSuffix(base, ".exe") {
		return true
	}
	for _, tail := range braveInstallerArch {
		if base == tail {
			return true
		}
		if ver, ok := strings.CutSuffix(base, "_"+tail); ok && isVersionDir(ver) {
			return true
		}
	}
	return false
}

// isGUIDDir — имя папки «{xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx}» (шестнадцатеричные цифры в нижнем
// регистре: путь уже нормализован), как у папок установки Omaha.
func isGUIDDir(s string) bool {
	if len(s) != 38 || s[0] != '{' || s[37] != '}' {
		return false
	}
	for i := 1; i < 37; i++ {
		switch c := s[i]; {
		case i == 9 || i == 14 || i == 19 || i == 24:
			if c != '-' {
				return false
			}
		case (c < '0' || c > '9') && (c < 'a' || c > 'f'):
			return false
		}
	}
	return true
}

// isVersionDir — имя папки версии: цифры через точку («157.1.99.1»).
func isVersionDir(s string) bool {
	if s == "" || s[0] == '.' || s[len(s)-1] == '.' {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return strings.Contains(s, ".")
}

// NameFromPath — имя программы для плашки и журнала из пути: имя файла без «.exe», обрезанное до
// MaxNameLen символов (регистр как в пути). Имя берётся из пути, не из слов стража.
func NameFromPath(path string) string {
	p := strings.ReplaceAll(path, "/", `\`)
	base := p[strings.LastIndex(p, `\`)+1:]
	if len(base) > 4 && strings.EqualFold(base[len(base)-4:], ".exe") {
		base = base[:len(base)-4]
	}
	return ClipName(base)
}

// ClipName готовит имя программы к показу: управляющие символы — пробелы, края без пробелов,
// не длиннее MaxNameLen символов.
func ClipName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > MaxNameLen {
		s = strings.TrimSpace(string(r[:MaxNameLen]))
	}
	return s
}

// MaxCustomNameLen — наибольшая длина своего названия программы в символах (D-59, FR-20).
const MaxCustomNameLen = 60

// DisplayName — единственное место, которое решает, как программа называется для людей (D-59):
// своё название родителя, иначе название из файла, иначе имя файла из пути. Его используют все
// показы: список программ, журнал, плашки ребёнку, статистика, классификатор. Не длиннее MaxNameLen.
func DisplayName(custom, file, path string) string {
	if n := ClipName(custom); n != "" {
		return n
	}
	if n := ClipName(file); n != "" {
		return n
	}
	return NameFromPath(path)
}

// GroupDisplayName — как называется программа с учётом группы (FR-50): участник группы — названием
// группы group, иначе DisplayName. Не длиннее MaxNameLen.
func GroupDisplayName(group, custom, file, path string) string {
	if n := ClipName(group); n != "" {
		return n
	}
	return DisplayName(custom, file, path)
}

// CustomName проверяет своё название, которое ввёл родитель (D-59): пробелы по краям обрезаются,
// пустое — сброс к названию из файла (ok = true, ""); длиннее MaxCustomNameLen символов или с
// управляющими символами — ok = false.
func CustomName(s string) (string, bool) {
	s = strings.TrimSpace(s)
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	if len([]rune(s)) > MaxCustomNameLen {
		return "", false
	}
	return s, true
}

// InTempApp — путь p (нормализован) в папке временных файлов приложения профиля (tempRel): первая
// папка под AppData\Local\Temp или глубже. Наблюдатель перечитывает там пустого издателя (B-67).
func (r Roots) InTempApp(p string) bool { return r.tempRel(p) != "" }
