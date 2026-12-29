package storage

import (
	"errors"
	"reflect"
	"testing"

	"pcblock/internal/core"
)

// Перенос перерыва ребёнком (FB-54, D-135), миграция 014.

// Ловит: миграция 014 теряет настройки отдыха и счёт, включает перенос сама или меняет что-то при повторе.
func TestMigration014OnFilled013Base(t *testing.T) {
	all, err := loadMigrations(migrationsFS, "migrations")
	if err != nil {
		t.Fatalf("loadMigrations: %v", err)
	}
	all = migrationsBefore(all, 15) // свой срез истории (PL-57)
	db := rawDB(t)
	if err := applyMigrations(db, migrationsBefore(all, 14), 100); err != nil {
		t.Fatalf("миграции 001-013: %v", err)
	}
	for _, q := range []string{
		`INSERT INTO children (id, windows_sid, display_name, created_at) VALUES (1, 'S-1', 'Миша', 1)`,
		`INSERT INTO break_rules (child_id, enabled, after_min, rest_min, self_rest_min, message) VALUES (1, 1, 45, 20, 30, 'м')`,
		`INSERT INTO break_state (child_id, counted_s, warned, break_at) VALUES (1, 2700, 1, 1792418700000)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for _, at := range []int64{200, 300} {
		if err := applyMigrations(db, all, at); err != nil {
			t.Fatalf("миграция 014: %v", err)
		}
		if got := rowStrings(t, db, `SELECT enabled, after_min, rest_min, self_rest_min, message, postpone_on, postpone_min FROM break_rules`); !reflect.DeepEqual(got, [][]string{{"1", "45", "20", "30", "м", "0", "10"}}) {
			t.Fatalf("настройки %v", got)
		}
		if got := rowStrings(t, db, `SELECT counted_s, warned, break_at, postponed, warn_due FROM break_state`); !reflect.DeepEqual(got, [][]string{{"2700", "1", "1792418700000", "0", "0"}}) {
			t.Fatalf("счёт %v", got)
		}
	}
	if _, err := db.Exec(`UPDATE break_rules SET postpone_min = 61`); err == nil {
		t.Fatal("CHECK 5-60 минут переноса не сработал")
	}
}

// Ловит: разрешение, минуты или отметки переноса не сохраняются (после перезапуска ребёнок перенесёт второй
// раз), минуты вне пределов попадают в базу.
func TestPostponeSaveLoad(t *testing.T) {
	s := openTemp(t)
	id := mustChild(t, s, "S-1-5-21-1", "Миша")
	b := core.BreakRules{Enabled: true, AfterMin: 60, WarnMin: 5, RestMin: 15, SelfRestMin: 15, PostponeOn: true, PostponeMin: 20}
	if err := s.SetBreakRules(id, b); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetBreakRules(id); err != nil || got != b {
		t.Fatalf("%+v, %v; want %+v", got, err, b)
	}
	b.PostponeMin = 61
	if err := s.SetBreakRules(id, b); !errors.Is(err, ErrInvalid) {
		t.Fatalf("61 мин: %v", err)
	}
	at := int64(1792418700000)
	want := core.BreakState{CountedS: 3600, BreakAtMs: &at, Postponed: true, WarnDue: true}
	if err := s.SaveBreakState(id, want); err != nil {
		t.Fatal(err)
	}
	if got, err := s.LoadBreakState(id); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v, %v; want %+v", got, err, want)
	}
}
