-- ============================================================================
-- 0009_salary_templates.up.sql (mbison_hr_db)
-- Scoped Salary Templates: Company / Department / Designation
-- Precedence: employee_salary_structures > designation > department > company
-- ============================================================================

CREATE TABLE IF NOT EXISTS hr_salary_templates (
    template_id    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    scope_type     VARCHAR(20) NOT NULL CHECK (scope_type IN ('company', 'department', 'designation')),
    department_id  UUID REFERENCES hr_org_units(org_unit_id) ON DELETE CASCADE,
    designation_id UUID REFERENCES hr_org_units(org_unit_id) ON DELETE CASCADE,
    name           VARCHAR(120) NOT NULL,
    monthly_gross  NUMERIC(12,2) NOT NULL CHECK (monthly_gross >= 0),
    components     JSONB NOT NULL DEFAULT '[]'::jsonb,
    pf_enabled     BOOLEAN NOT NULL DEFAULT false,
    esi_enabled    BOOLEAN NOT NULL DEFAULT false,
    pt_enabled     BOOLEAN NOT NULL DEFAULT false,
    is_active      BOOLEAN NOT NULL DEFAULT true,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (
        (scope_type = 'company'     AND department_id IS NULL AND designation_id IS NULL) OR
        (scope_type = 'department'  AND department_id IS NOT NULL AND designation_id IS NULL) OR
        (scope_type = 'designation' AND designation_id IS NOT NULL AND department_id IS NULL)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_hst_company
    ON hr_salary_templates(company_id)
    WHERE scope_type = 'company' AND is_active = true;

CREATE UNIQUE INDEX IF NOT EXISTS uq_hst_dept
    ON hr_salary_templates(company_id, department_id)
    WHERE scope_type = 'department' AND is_active = true;

CREATE UNIQUE INDEX IF NOT EXISTS uq_hst_desig
    ON hr_salary_templates(company_id, designation_id)
    WHERE scope_type = 'designation' AND is_active = true;