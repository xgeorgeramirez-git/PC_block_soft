-- Назначение: раунд 0.8.9 (FB-54, D-135, FR-51): ребёнок сам один раз за цикл переносит перерыв на отдых.
-- Правки схемы идут новой миграцией, 001–013 не переписываются (L-131).

-- break_rules: разрешён ли перенос и на сколько минут. По умолчанию не разрешён: у ребёнка ничего не
-- меняется, пока родитель не включит.
ALTER TABLE break_rules ADD COLUMN postpone_on INTEGER NOT NULL DEFAULT 0;
ALTER TABLE break_rules ADD COLUMN postpone_min INTEGER NOT NULL DEFAULT 10 CHECK (postpone_min BETWEEN 5 AND 60);

-- break_state: postponed — в этом цикле перерыв уже перенесён (до конца перерыва второй раз нельзя);
-- warn_due — плашку «ПОРА ОТДОХНУТЬ» показать ещё раз перед новым началом.
ALTER TABLE break_state ADD COLUMN postponed INTEGER NOT NULL DEFAULT 0;
ALTER TABLE break_state ADD COLUMN warn_due INTEGER NOT NULL DEFAULT 0;

-- Баланс копилки читается раз в секунду для стража, значка и окон каждого ребёнка: без индекса у ребёнка
-- без записей просматривалась вся таблица.
CREATE INDEX bonus_ledger_by_child ON bonus_ledger(child_id, id);
