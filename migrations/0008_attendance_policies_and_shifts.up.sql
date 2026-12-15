-- ============================================================================
-- 0008_attendance_policies_and_shifts.up.sql (mbison_hr_db)
-- Shift OT/early-exit controls, 'exempt' status, & hierarchical attendance policies
-- ============================================================================

ALTER TABLE hr_shifts
    ADD COLUMN IF NOT EXISTS early_exit_grace_mins    INT NOT NULL DEFAULT 10,
    ADD COLUMN IF NOT EXISTS allow_overtime           BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN IF NOT EXISTS max_overtime_mins_per_day INT CHECK (max_overtime_mins_per_day IS NULL OR max_overtime_mins_per_day >= 0),
    ADD COLUMN IF NOT EXISTS updated_at               TIMESTAMPTZ NOT NULL DEFAULT now();

-- Allow 'exempt' status in attendance_daily_summaries
DO $$
DECLARE
    cname TEXT;
BEGIN
    SELECT conname INTO cname
    FROM pg_constraint
    WHERE conrelid = 'attendance_daily_summaries'::regclass
      AND contype = 'c'
      AND pg_get_constraintdef(oid) ILIKE '%status%';
    IF cname IS NOT NULL THEN
        EXECUTE format('ALTER TABLE attendance_daily_summaries DROP CONSTRAINT %I', cname);
    END IF;
END $$;

ALTER TABLE attendance_daily_summaries
    ADD CONSTRAINT chk_ads_status CHECK (
        status IN ('present', 'absent', 'late', 'half_day', 'on_leave', 'holiday', 'weekly_off', 'incomplete', 'exempt')
    );

-- ----------------------------------------------------------------------------
-- Hierarchical Attendance & Shift Policies
-- Precedence: employee > designation > department > company
-- ----------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS hr_attendance_policies (
    policy_id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id                BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    scope_type                VARCHAR(20) NOT NULL CHECK (scope_type IN ('company', 'department', 'designation', 'employee')),
    department_id             UUID REFERENCES hr_org_units(org_unit_id) ON DELETE CASCADE,
    designation_id            UUID REFERENCES hr_org_units(org_unit_id) ON DELETE CASCADE,
    employee_id               UUID REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    shift_id                  UUID REFERENCES hr_shifts(shift_id) ON DELETE SET NULL,
    attendance_required       BOOLEAN NOT NULL DEFAULT true,
    allowed_late_minutes      INT CHECK (allowed_late_minutes IS NULL OR allowed_late_minutes >= 0),
    early_exit_grace_mins     INT CHECK (early_exit_grace_mins IS NULL OR early_exit_grace_mins >= 0),
    allow_overtime            BOOLEAN,
    overtime_threshold_mins   INT CHECK (overtime_threshold_mins IS NULL OR overtime_threshold_mins >= 0),
    max_overtime_mins_per_day INT CHECK (max_overtime_mins_per_day IS NULL OR max_overtime_mins_per_day >= 0),
    min_half_day_minutes      INT CHECK (min_half_day_minutes IS NULL OR min_half_day_minutes >= 0),
    min_full_day_minutes      INT CHECK (min_full_day_minutes IS NULL OR min_full_day_minutes >= 0),
    single_late_max_mins      INT CHECK (single_late_max_mins IS NULL OR single_late_max_mins >= 0),
    weekly_off_days           SMALLINT[],
    notes                     TEXT,
    is_active                 BOOLEAN NOT NULL DEFAULT true,
    created_at                TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at                TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (
        (scope_type = 'company'     AND department_id IS NULL AND designation_id IS NULL AND employee_id IS NULL) OR
        (scope_type = 'department'  AND department_id IS NOT NULL AND designation_id IS NULL AND employee_id IS NULL) OR
        (scope_type = 'designation' AND designation_id IS NOT NULL AND department_id IS NULL AND employee_id IS NULL) OR
        (scope_type = 'employee'    AND employee_id IS NOT NULL AND department_id IS NULL AND designation_id IS NULL)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_hap_company
    ON hr_attendance_policies(company_id)
    WHERE scope_type = 'company' AND is_active = true;

CREATE UNIQUE INDEX IF NOT EXISTS uq_hap_dept
    ON hr_attendance_policies(company_id, department_id)
    WHERE scope_type = 'department' AND is_active = true;

CREATE UNIQUE INDEX IF NOT EXISTS uq_hap_desig
    ON hr_attendance_policies(company_id, designation_id)
    WHERE scope_type = 'designation' AND is_active = true;

CREATE UNIQUE INDEX IF NOT EXISTS uq_hap_emp
    ON hr_attendance_policies(company_id, employee_id)
    WHERE scope_type = 'employee' AND is_active = true;