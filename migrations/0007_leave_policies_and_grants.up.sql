-- ============================================================================
-- 0007_leave_policies_and_grants.up.sql (mbison_hr_db)
-- Designation/Department/Employee leave rules, policy details & special grants
-- ============================================================================

ALTER TABLE leave_types
    ADD COLUMN IF NOT EXISTS description          TEXT,
    ADD COLUMN IF NOT EXISTS requires_document    BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS max_consecutive_days INT CHECK (max_consecutive_days IS NULL OR max_consecutive_days >= 1),
    ADD COLUMN IF NOT EXISTS is_restricted        BOOLEAN NOT NULL DEFAULT false;

ALTER TABLE leave_requests
    ADD COLUMN IF NOT EXISTS attachment_url TEXT;

CREATE TABLE IF NOT EXISTS leave_policy_rules (
    rule_id        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    leave_type_id  UUID NOT NULL REFERENCES leave_types(leave_type_id) ON DELETE CASCADE,
    scope_type     VARCHAR(20) NOT NULL CHECK (scope_type IN ('company', 'department', 'designation', 'employee')),
    department_id  UUID REFERENCES hr_org_units(org_unit_id) ON DELETE CASCADE,
    designation_id UUID REFERENCES hr_org_units(org_unit_id) ON DELETE CASCADE,
    employee_id    UUID REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    annual_quota   NUMERIC(5,2) NOT NULL CHECK (annual_quota >= 0),
    is_eligible    BOOLEAN NOT NULL DEFAULT true,
    notes          TEXT,
    is_active      BOOLEAN NOT NULL DEFAULT true,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (
        (scope_type = 'company'     AND department_id IS NULL AND designation_id IS NULL AND employee_id IS NULL) OR
        (scope_type = 'department'  AND department_id IS NOT NULL AND designation_id IS NULL AND employee_id IS NULL) OR
        (scope_type = 'designation' AND designation_id IS NOT NULL AND department_id IS NULL AND employee_id IS NULL) OR
        (scope_type = 'employee'    AND employee_id IS NOT NULL AND department_id IS NULL AND designation_id IS NULL)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_lpr_company
    ON leave_policy_rules(company_id, leave_type_id)
    WHERE scope_type = 'company' AND is_active = true;

CREATE UNIQUE INDEX IF NOT EXISTS uq_lpr_dept
    ON leave_policy_rules(company_id, leave_type_id, department_id)
    WHERE scope_type = 'department' AND is_active = true;

CREATE UNIQUE INDEX IF NOT EXISTS uq_lpr_desig
    ON leave_policy_rules(company_id, leave_type_id, designation_id)
    WHERE scope_type = 'designation' AND is_active = true;

CREATE UNIQUE INDEX IF NOT EXISTS uq_lpr_emp
    ON leave_policy_rules(company_id, leave_type_id, employee_id)
    WHERE scope_type = 'employee' AND is_active = true;

CREATE INDEX IF NOT EXISTS idx_lpr_lookup
    ON leave_policy_rules(company_id, leave_type_id)
    WHERE is_active = true;
