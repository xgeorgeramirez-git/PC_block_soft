-- Назначение: раунд 0.8.7 (FB-52, D-129, FR-50): группы программ — несколько exe одной игры или
-- приложения родитель объединяет в одну программу для решений и статистики.
-- Правки схемы идут новой миграцией, 001–012 не переписываются (L-131).

-- program_groups: название группы (1–60 символов) показывается вместо названий участников.
CREATE TABLE program_groups (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
  created_at INTEGER NOT NULL                        -- UTC мс
);

-- programs.group_id: участник группы. Решение группы (категория, скрытие) хранится в строках
-- участников одинаковым (R-5), своё название участника сохраняется и снова видно после
-- «Разъединить». Группа удалена — участники отдельно (ON DELETE SET NULL).
ALTER TABLE programs ADD COLUMN group_id INTEGER REFERENCES program_groups(id) ON DELETE SET NULL;
CREATE INDEX programs_group_id ON programs(group_id);
