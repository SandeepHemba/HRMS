ALTER TABLE employees DROP CONSTRAINT IF EXISTS employees_project_fk;
DROP INDEX IF EXISTS employees_project_idx;
ALTER TABLE employees DROP COLUMN IF EXISTS project_id;
DROP TABLE IF EXISTS projects;
