-- ============================================================================
-- 0004_payroll.up.sql (mbison_hr_db)
-- Components, Salary Structures, Rules, Fines, Loans, Payroll Runs, Ledger
-- ============================================================================

CREATE TABLE payroll_components (
    component_id      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id        BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    component_code    VARCHAR(40) NOT NULL,
    component_type    VARCHAR(24) NOT NULL CHECK (component_type IN ('earning', 'deduction', 'employer_contribution')),
    description       TEXT NOT NULL,
    is_taxable        BOOLEAN NOT NULL DEFAULT true,
    is_system         BOOLEAN NOT NULL DEFAULT false,
    is_active         BOOLEAN NOT NULL DEFAULT true,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (company_id, component_code)
);

CREATE TABLE employee_salary_structures (
    salary_id      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    employee_id    UUID NOT NULL REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    effective_from DATE NOT NULL,
    effective_to   DATE,
    monthly_gross  NUMERIC(12,2) NOT NULL CHECK (monthly_gross >= 0),
    components     JSONB NOT NULL DEFAULT '[]'::jsonb, -- [{"code":"BASIC","amount":15000},{"code":"HRA","amount":6000}]
    pf_enabled     BOOLEAN NOT NULL DEFAULT false,
    esi_enabled    BOOLEAN NOT NULL DEFAULT false,
    pt_enabled     BOOLEAN NOT NULL DEFAULT false,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_ess_emp ON employee_salary_structures(company_id, employee_id, effective_from DESC);

CREATE TABLE payroll_attendance_rules (
    rule_id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id       BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    rule_type        VARCHAR(20) NOT NULL CHECK (rule_type IN ('overtime', 'late', 'absent')),
    component_code   VARCHAR(40) NOT NULL,
    calculation_type VARCHAR(20) NOT NULL CHECK (calculation_type IN ('multiplier', 'percentage', 'flat')),
    based_on         VARCHAR(20) NOT NULL DEFAULT 'daily' CHECK (based_on IN ('daily', 'hourly')),
    threshold_mins   INT NOT NULL DEFAULT 0,
    value            NUMERIC(10,4) NOT NULL,
    is_active        BOOLEAN NOT NULL DEFAULT true,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE employee_fines (
    fine_id        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    employee_id    UUID NOT NULL REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    fine_date      DATE NOT NULL,
    amount         NUMERIC(12,2) NOT NULL CHECK (amount > 0),
    reason         TEXT,
    component_code VARCHAR(40) NOT NULL DEFAULT 'FINE',
    payroll_run_id UUID,
    is_processed   BOOLEAN NOT NULL DEFAULT false,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE employee_loans (
    loan_id        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    employee_id    UUID NOT NULL REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    principal      NUMERIC(12,2) NOT NULL CHECK (principal > 0),
    emi_amount     NUMERIC(12,2) NOT NULL CHECK (emi_amount > 0),
    total_emis     INT NOT NULL CHECK (total_emis >= 1),
    paid_emis      INT NOT NULL DEFAULT 0,
    component_code VARCHAR(40) NOT NULL DEFAULT 'LOAN_EMI',
    status         VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'closed')),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE loan_emis (
    emi_id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    loan_id        UUID NOT NULL REFERENCES employee_loans(loan_id) ON DELETE CASCADE,
    company_id     BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    employee_id    UUID NOT NULL REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    due_date       DATE NOT NULL,
    amount         NUMERIC(12,2) NOT NULL,
    status         VARCHAR(20) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'paid')),
    payroll_run_id UUID,
    paid_at        TIMESTAMPTZ
);

CREATE TABLE payroll_runs (
    run_id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id      BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    period_start    DATE NOT NULL,
    period_end      DATE NOT NULL,
    status          VARCHAR(20) NOT NULL DEFAULT 'draft'
                    CHECK (status IN ('draft', 'processing', 'executing', 'calculated', 'approved', 'paid', 'cancelled', 'failed')),
    total_employees INT NOT NULL DEFAULT 0,
    processed_count INT NOT NULL DEFAULT 0,
    failed_count    INT NOT NULL DEFAULT 0,
    total_gross     NUMERIC(14,2) NOT NULL DEFAULT 0,
    total_deduction NUMERIC(14,2) NOT NULL DEFAULT 0,
    total_net       NUMERIC(14,2) NOT NULL DEFAULT 0,
    created_by      UUID,
    approved_by     UUID,
    approved_at     TIMESTAMPTZ,
    paid_at         TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (period_end >= period_start)
);

CREATE TABLE payroll_employee_jobs (
    job_id        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    run_id        UUID NOT NULL REFERENCES payroll_runs(run_id) ON DELETE CASCADE,
    company_id    BIGINT NOT NULL,
    employee_id   UUID NOT NULL REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    status        VARCHAR(20) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processing', 'completed', 'failed', 'cancelled')),
    error_message TEXT,
    attempts      INT NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (run_id, employee_id)
);
CREATE INDEX idx_pej_queue ON payroll_employee_jobs(status, created_at ASC) WHERE status = 'pending';

CREATE TABLE payroll_items (
    item_id        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    run_id         UUID NOT NULL REFERENCES payroll_runs(run_id) ON DELETE CASCADE,
    company_id     BIGINT NOT NULL,
    employee_id    UUID NOT NULL REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    total_days     NUMERIC(5,2) NOT NULL,
    payable_days   NUMERIC(5,2) NOT NULL,
    unpaid_days    NUMERIC(5,2) NOT NULL,
    gross_amount   NUMERIC(12,2) NOT NULL,
    deductions     NUMERIC(12,2) NOT NULL,
    net_amount     NUMERIC(12,2) NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (run_id, employee_id)
);

CREATE TABLE payroll_ledger (
    ledger_id      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id        UUID NOT NULL REFERENCES payroll_items(item_id) ON DELETE CASCADE,
    company_id     BIGINT NOT NULL,
    component_code VARCHAR(40) NOT NULL,
    component_type VARCHAR(24) NOT NULL,
    amount         NUMERIC(12,2) NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE payroll_period_locks (
    lock_id      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id   BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    period_start DATE NOT NULL,
    period_end   DATE NOT NULL,
    run_id       UUID REFERENCES payroll_runs(run_id) ON DELETE SET NULL,
    locked_by    UUID,
    locked_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);