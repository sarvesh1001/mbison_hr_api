-- ============================================================================
-- 0003_schedules_and_leave.up.sql (mbison_hr_db)
-- Shifts, Employee Schedules, Holidays & Leave Management
-- ============================================================================

CREATE TABLE hr_shifts (
    shift_id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id               BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    name                     VARCHAR(80) NOT NULL,
    start_time               TIME NOT NULL DEFAULT '09:30:00',
    end_time                 TIME NOT NULL DEFAULT '18:30:00',
    is_overnight             BOOLEAN NOT NULL DEFAULT false,
    break_minutes            INT NOT NULL DEFAULT 60,
    expected_minutes         INT NOT NULL DEFAULT 480,
    grace_late_minutes       INT NOT NULL DEFAULT 15,
    half_day_min_minutes     INT NOT NULL DEFAULT 240,
    full_day_min_minutes     INT NOT NULL DEFAULT 420,
    overtime_threshold_mins  INT NOT NULL DEFAULT 30,
    weekly_off_days          SMALLINT[] NOT NULL DEFAULT '{0}', -- 0=Sunday..6=Saturday
    is_default               BOOLEAN NOT NULL DEFAULT false,
    is_active                BOOLEAN NOT NULL DEFAULT true,
    created_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (company_id, name)
);

CREATE TABLE hr_employee_schedules (
    schedule_id    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    employee_id    UUID NOT NULL REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    shift_id       UUID NOT NULL REFERENCES hr_shifts(shift_id) ON DELETE RESTRICT,
    effective_from DATE NOT NULL,
    effective_to   DATE,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_hr_emp_sched ON hr_employee_schedules(company_id, employee_id, effective_from DESC);

CREATE TABLE hr_holidays (
    holiday_id       UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id       BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    work_location_id BIGINT REFERENCES hr_locations(id) ON DELETE CASCADE, -- NULL = all locations
    holiday_date     DATE NOT NULL,
    name             VARCHAR(120) NOT NULL,
    is_paid          BOOLEAN NOT NULL DEFAULT true,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_hr_holiday ON hr_holidays(company_id, COALESCE(work_location_id, 0), holiday_date);

-- Leave Types, Balances & Requests
CREATE TABLE leave_types (
    leave_type_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id    BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    code          VARCHAR(20) NOT NULL, -- CL, SL, EL, LOP
    name          VARCHAR(80) NOT NULL,
    is_paid       BOOLEAN NOT NULL DEFAULT true,
    annual_quota  NUMERIC(5,2) NOT NULL DEFAULT 12,
    is_active     BOOLEAN NOT NULL DEFAULT true,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (company_id, code)
);

CREATE TABLE leave_balances (
    company_id    BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    employee_id   UUID NOT NULL REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    leave_type_id UUID NOT NULL REFERENCES leave_types(leave_type_id) ON DELETE CASCADE,
    year          INT NOT NULL,
    allocated     NUMERIC(5,2) NOT NULL DEFAULT 0,
    used          NUMERIC(5,2) NOT NULL DEFAULT 0,
    pending       NUMERIC(5,2) NOT NULL DEFAULT 0,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, employee_id, leave_type_id, year)
);

CREATE TABLE leave_requests (
    request_id    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id    BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    employee_id   UUID NOT NULL REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    leave_type_id UUID NOT NULL REFERENCES leave_types(leave_type_id) ON DELETE RESTRICT,
    start_date    DATE NOT NULL,
    end_date      DATE NOT NULL,
    total_days    NUMERIC(5,2) NOT NULL CHECK (total_days > 0),
    reason        TEXT,
    status        VARCHAR(20) NOT NULL DEFAULT 'pending'
                  CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled')),
    reviewed_by   UUID,
    reviewed_at   TIMESTAMPTZ,
    review_note   TEXT,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (end_date >= start_date)
);
CREATE INDEX idx_leave_req_emp ON leave_requests(company_id, employee_id, start_date, end_date);