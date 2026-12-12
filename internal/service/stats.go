package service

import (
	"sort"
	"strings"

	"pcblock/internal/core"
	"pcblock/internal/ipc"
	"pcblock/internal/programs"
)

// Вкладки «Итогов» (FB-10, D-58): время каждой программы за сегодня по категориям учёта.

// textOtherTime — строка вкладки для времени без программы: рабочий стол, системные программы,
// минуты скрытых и запрещённых до скрытия или запрета (D-63, D-64), дотяжка последней минуты (R2,
// D-60). Без неё сумма строк не сходилась бы с итогом категории (класс A).
const textOtherTime = "Остальное время"

// usageCatVideo — категория учёта «Видео и соцсети» (сайты, M4): программ в ней нет.
const usageCatVideo = "video_social"

// statsCatOrder — порядок категорий в ответе: как строки «Итогов».
var statsCatOrder = map[string]int{programs.CatGames: 0, usageCatVideo: 1, programs.CatStudy: 2, programs.CatOther: 3}

// programTimes собирает строки вкладок (программы и сайты, RM4-7) за период с итогами day (day.Day — сегодня): учёт прошлых дней
// периода past (PeriodUsage), сохранённый учёт сегодня (DayUsage) и ещё не сохранённый накопитель
// службы за сегодня (cs.usage, сброс раз в 30 с). Название —
// то же, что в списке программ и журнале (displayName, D-59); скрытая (D-57) и запрещённая (D-64,
// RF16-1) строки не получают: их секунды, набранные до скрытия или запрета, идут в «Остальное время»
// своей категории (RF15-2). «Остальное время» — итог категории минус названные строки:
// сумма строк категории равна итогу категории. Внутри категории самые долгие сверху, «Остальное время»
// последней. Ошибка чтения учёта или списка программ — всё время категории в «Остальное время»
// (время не пропадает, скрытые и запрещённые не видны именами файлов).
// Строка сайта — домен (или запись списка) в той категории, где секунды засчитаны (перенос из
// «Видео» в «Учёбу» прошлое не переносит); сайт, который сейчас запрещён или в «18+» ребёнка, строки
// не получает (PL-38, S-8); списки не прочитаны — все сайты в «Остальное время» (безопасный вид).
// Участники группы программ (FR-50) — одной строкой группы в каждой категории (путь group:N);
// группировка при показе, поэтому после «Разъединить» прошлое снова по отдельности.
func (s *Service) programTimes(cs *childState, day core.DayState, past []UsageRow) []ipc.ProgramTime {
	type key struct{ cat, kind, path string }
	kindOf := func(k string) string {
		if k == usageKindSite {
			return usageKindSite
		}
		return usageKindProgram
	}
	secs := map[key]int{}
	for _, u := range past {
		secs[key{u.Category, kindOf(u.Kind), u.Subject}] += u.Seconds
	}
	rows, err := s.cfg.Store.DayUsage(cs.child.ID, day.Day)
	if err != nil {
		s.logRate("dayusage", "не удалось прочитать время по программам за %s у %s: %v", day.Day, cs.child.Name, err)
		rows = nil
	}
	for _, u := range rows {
		secs[key{u.Category, kindOf(u.Kind), u.Subject}] += u.Seconds
	}
	for k, n := range cs.usage {
		if k.day == day.Day {
			secs[key{k.cat, kindOf(k.kind), k.subject}] += n
		}
	}
	known := map[string]Program{}
	if list, err := s.cfg.Store.ListPrograms(); err == nil {
		for _, p := range list {
			known[p.Path] = p
		}
	} else {
		// Без списка не узнать скрытые и запрещённые: ни одной строки по программе, всё время
		// категорий идёт в «Остальное время» (D-57, D-64; итоги не меняются).
		s.logRate("programs", "не удалось прочитать список программ: %v", err)
		secs = map[key]int{}
	}
	pending := map[string]string{}
	if list, err := s.cfg.Store.ListPending(); err == nil {
		for _, p := range list {
			pending[p.Path] = programName(p.Name, p.Path)
		}
	}
	totals := map[string]int{
		programs.CatGames: day.GamesS,
		usageCatVideo:     day.VideoS,
		programs.CatStudy: day.StudyS,
		programs.CatOther: max(0, day.TotalS-day.GamesS-day.VideoS),
	}
	named := map[string]int{}
	out := []ipc.ProgramTime{}
	// Группа программ (FR-50, П1) — одна строка внутри каждой категории: секунды участников этой
	// категории (засчитанные до объединения как «Прочее» — во вкладке «Прочее»), путь group:N
	// одинаковый во всех вкладках (список периода и «Неделя» складывают их в одно число).
	groupRow := map[key]int{} // (категория, «программа», путь группы) → индекс строки в out
	for k, n := range secs {
		if _, ok := totals[k.cat]; !ok || n <= 0 {
			continue
		}
		if k.kind == usageKindSite {
			if !s.siteListsOK {
				continue // списки не прочитаны: не узнать, что сейчас запрещено
			}
			if cls, _ := s.classifySite(k.path, cs.child.AdultFilter); cls == siteBlocked || cls == siteAdult {
				continue
			}
			out = append(out, ipc.ProgramTime{Path: k.path, Name: k.path, Category: k.cat, Seconds: n, Kind: usageKindSite})
			named[k.cat] += n
			continue
		}
		var name string
		if p, ok := known[k.path]; ok {
			if p.Hidden || p.Category == programs.CatBlocked {
				continue // секунды скрытой и запрещённой остаются в «Остальное время» категории
			}
			if p.GroupID != 0 && p.GroupName != "" {
				gk := key{k.cat, usageKindProgram, ipc.GroupPath(p.GroupID)}
				if i, ok := groupRow[gk]; ok {
					out[i].Seconds += n
				} else {
					groupRow[gk] = len(out)
					out = append(out, ipc.ProgramTime{Path: gk.path, Name: displayName(p), Category: k.cat, Seconds: n, Kind: usageKindProgram})
				}
				named[k.cat] += n
				continue
			}
			name = displayName(p)
		} else if pn, ok := pending[k.path]; ok {
			name = pn
		} else {
			name = programs.NameFromPath(k.path)
		}
		out = append(out, ipc.ProgramTime{Path: k.path, Name: name, Category: k.cat, Seconds: n, Kind: usageKindProgram})
		named[k.cat] += n
	}
	for cat, total := range totals {
		if rest := total - named[cat]; rest > 0 {
			out = append(out, ipc.ProgramTime{Name: textOtherTime, Category: cat, Seconds: rest})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Category != b.Category {
			return statsCatOrder[a.Category] < statsCatOrder[b.Category]
		}
		if (a.Path == "") != (b.Path == "") {
			return b.Path == "" // «Остальное время» последней
		}
		if a.Seconds != b.Seconds {
			return a.Seconds > b.Seconds
		}
		if la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name); la != lb {
			return la < lb
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.Kind < b.Kind
	})
	return out
}
