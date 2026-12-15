ALTER TABLE employee_salary_structures DROP CONSTRAINT IF EXISTS salary_structures_template_fk;
ALTER TABLE employee_salary_structures DROP COLUMN IF EXISTS template_id;
DROP TABLE IF EXISTS salary_template_applications;
DROP TABLE IF EXISTS salary_template_components;
DROP TABLE IF EXISTS salary_structure_templates;
