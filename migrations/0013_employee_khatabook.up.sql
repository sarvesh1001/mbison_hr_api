CREATE TABLE IF NOT EXISTS hr_employee_khatabook_accounts (
    account_id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id            BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    employee_id           UUID NOT NULL REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    interest_enabled      BOOLEAN NOT NULL DEFAULT false,
    interest_rate_pct     NUMERIC(6,3) NOT NULL DEFAULT 0 CHECK (interest_rate_pct >= 0),
    interest_period       VARCHAR(16) NOT NULL DEFAULT 'monthly' CHECK (interest_period IN ('monthly', 'yearly')),
    interest_last_calc_at DATE,
    notes                 TEXT,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (company_id, employee_id)
);

CREATE TRIGGER trg_hr_khatabook_accounts_updated_at
    BEFORE UPDATE ON hr_employee_khatabook_accounts FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE IF NOT EXISTS hr_employee_khatabook_entries (
    entry_id      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id    BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    employee_id   UUID NOT NULL REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    entry_type    VARCHAR(16) NOT NULL CHECK (entry_type IN ('you_gave', 'you_got')),
    category      VARCHAR(24) NOT NULL DEFAULT 'advance'
                  CHECK (category IN ('advance', 'repayment', 'salary', 'interest', 'bonus', 'other')),
    amount        NUMERIC(12,2) NOT NULL CHECK (amount > 0),
    entry_date    DATE NOT NULL DEFAULT CURRENT_DATE,
    payment_mode  VARCHAR(24) NOT NULL DEFAULT 'cash',
    reference_no  VARCHAR(80),
    notes         TEXT,
    created_by    UUID,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_hr_khatabook_entries_emp
    ON hr_employee_khatabook_entries (company_id, employee_id, entry_date DESC, created_at DESC);

CREATE TRIGGER trg_hr_khatabook_entries_updated_at
    BEFORE UPDATE ON hr_employee_khatabook_entries FOR EACH ROW EXECUTE FUNCTION set_updated_at();