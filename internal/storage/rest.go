package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"pcblock/internal/core"
)

// Перерыв на отдых (FB-14, D-62, R27, FR-37): настройки break_rules и счёт break_state,
// миграция 008; перенос ребёнком — миграция 014 (FB-54).

// GetBreakRules читает настройки «Отдых» ребёнка. Строки нет — настройки по умолчанию
// (перерывы выключены, 60 / всё, кроме учёбы / 5 / 15 / 15), без ошибки.
func (s *Store) GetBreakRules(childID int64) (core.BreakRules, error) {
	b := core.DefaultBreakRules()
	var enabled, postpone int
	var counts string
	var msg sql.NullString
	err := s.db.QueryRow(`SELECT enabled, after_min, counts, warn_min, rest_min, self_rest_min, message, postpone_on, postpone_min FROM break_rules WHERE child_id = ?`, childID).
		Scan(&enabled, &b.AfterMin, &counts, &b.WarnMin, &b.RestMin, &b.SelfRestMin, &msg, &postpone, &b.PostponeMin)
	if errors.Is(err, sql.ErrNoRows) {
		return core.DefaultBreakRules(), nil
	}
	if err != nil {
		return core.BreakRules{}, fmt.Errorf("storage: прочитать настройки отдыха: %w", err)
	}
	b.Enabled, b.Counts, b.Message, b.PostponeOn = enabled != 0, core.BreakCountsFromString(counts), msg.String, postpone != 0
	return b, nil
}

// SetBreakRules записывает настройки «Отдых» ребёнка (вставка или замена). Пределы FR-37
// проверяются до записи (ErrInvalid); сообщение без пробелов по краям, пустое — NULL (стандартное).
func (s *Store) SetBreakRules(childID int64, b core.BreakRules) error {
	b.Message = strings.TrimSpace(b.Message)
	if err := b.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if b.PostponeMin == 0 { // минуты не заданы (перенос не разрешён): в базе — значение по умолчанию
		b.PostponeMin = core.DefaultBreakRules().PostponeMin
	}
	var msg any
	if b.Message != "" {
		msg = b.Message
	}
	_, err := s.db.Exec(`INSERT INTO break_rules (child_id, enabled, after_min, counts, warn_min, rest_min, self_rest_min, message, postpone_on, postpone_min)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (child_id) DO UPDATE SET enabled = excluded.enabled, after_min = excluded.after_min, counts = excluded.counts,
			warn_min = excluded.warn_min, rest_min = excluded.rest_min, self_rest_min = excluded.self_rest_min, message = excluded.message,
			postpone_on = excluded.postpone_on, postpone_min = excluded.postpone_min`,
		childID, boolToInt(b.Enabled), b.AfterMin, b.Counts.String(), b.WarnMin, b.RestMin, b.SelfRestMin, msg, boolToInt(b.PostponeOn), b.PostponeMin)
	if err != nil {
		return fmt.Errorf("storage: записать настройки отдыха: %w", err)
	}
	return nil
}

// LoadBreakState читает счёт к перерыву ребёнка. Строки нет — пустой счёт, без ошибки.
// warned без break_at (чужая правка базы) считается «плашки не было».
func (s *Store) LoadBreakState(childID int64) (core.BreakState, error) {
	var b core.BreakState
	var quietSince, breakAt, restUntil sql.NullInt64
	var warned, postponed, warnDue int
	err := s.db.QueryRow(`SELECT counted_s, quiet_s, quiet_since, warned, break_at, rest_until, postponed, warn_due FROM break_state WHERE child_id = ?`, childID).
		Scan(&b.CountedS, &b.QuietS, &quietSince, &warned, &breakAt, &restUntil, &postponed, &warnDue)
	if errors.Is(err, sql.ErrNoRows) {
		return core.BreakState{}, nil
	}
	if err != nil {
		return core.BreakState{}, fmt.Errorf("storage: прочитать счёт к перерыву: %w", err)
	}
	b.QuietSinceMs, b.RestUntilMs = nullMs(quietSince), nullMs(restUntil)
	b.Postponed, b.WarnDue = postponed != 0, warnDue != 0
	if warned != 0 {
		b.BreakAtMs = nullMs(breakAt)
	}
	return b, nil
}

// SaveBreakState записывает счёт к перерыву ребёнка (вставка или замена); nil уходит как NULL.
func (s *Store) SaveBreakState(childID int64, b core.BreakState) error {
	_, err := s.db.Exec(`INSERT INTO break_state (child_id, counted_s, quiet_s, quiet_since, warned, break_at, rest_until, postponed, warn_due)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (child_id) DO UPDATE SET counted_s = excluded.counted_s, quiet_s = excluded.quiet_s, quiet_since = excluded.quiet_since,
			warned = excluded.warned, break_at = excluded.break_at, rest_until = excluded.rest_until,
			postponed = excluded.postponed, warn_due = excluded.warn_due`,
		childID, b.CountedS, b.QuietS, msArg(b.QuietSinceMs), boolToInt(b.Warned()), msArg(b.BreakAtMs), msArg(b.RestUntilMs), boolToInt(b.Postponed), boolToInt(b.WarnDue))
	if err != nil {
		return fmt.Errorf("storage: записать счёт к перерыву: %w", err)
	}
	return nil
}

func nullMs(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	ms := v.Int64
	return &ms
}

func msArg(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}
