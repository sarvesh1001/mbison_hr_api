-- ============================================================================
-- 0010_location_scope_bank_kyc_and_jobs.up.sql (mbison_hr_db)
-- 1. Separate encrypted Bank & Statutory KYC table (FK -> hr_employees)
-- 2. Durable queue for ResolvePeriod & large .dat/.csv imports
-- 3. TDS fields & location-scoped payroll runs
-- ============================================================================

CREATE TABLE IF NOT EXISTS hr_employee_bank_kyc (
    employee_id              UUID PRIMARY KEY REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    company_id               BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,

    -- Encrypted PAN
    pan_hash                 VARCHAR(128),
    pan_encrypted            BYTEA,
    pan_encrypted_dek        TEXT,
    pan_key_id               UUID,
    pan_last4                VARCHAR(4),

    -- PF / ESIC statutory numbers
    uan                      VARCHAR(20),
    esic_no                  VARCHAR(30),

    -- Encrypted Bank Account
    bank_account_hash        VARCHAR(128),
    bank_account_encrypted   BYTEA,
    bank_account_encrypted_dek TEXT,
    bank_account_key_id      UUID,
    bank_account_last4       VARCHAR(4),
    ifsc_code                VARCHAR(20),
    bank_name                VARCHAR(120),
    account_holder_name      VARCHAR(255),

    tds_regime               VARCHAR(16) NOT NULL DEFAULT 'new' CHECK (tds_regime IN ('new', 'old')),
    created_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_hr_emp_kyc_company ON hr_employee_bank_kyc(company_id);

CREATE TRIGGER trg_hr_emp_bank_kyc_updated_at
    BEFORE UPDATE ON hr_employee_bank_kyc FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE IF NOT EXISTS hr_attendance_jobs (
    job_id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id      BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    requested_by    UUID NOT NULL,
    job_type        VARCHAR(30) NOT NULL CHECK (job_type IN ('resolve_period', 'file_import')),
    status          VARCHAR(20) NOT NULL DEFAULT 'queued'
                    CHECK (status IN ('queued', 'processing', 'completed', 'partial', 'failed')),
    total_units     INT NOT NULL DEFAULT 0,
    processed_units INT NOT NULL DEFAULT 0,
    failed_units    INT NOT NULL DEFAULT 0,
    payload         JSONB NOT NULL,
    result_summary  JSONB NOT NULL DEFAULT '{}'::jsonb,
    error_message   TEXT,
    started_at      TIMESTAMPTZ,
    completed_at    TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_hr_att_jobs_queue
    ON hr_attendance_jobs(status, created_at ASC)
    WHERE status = 'queued';

CREATE INDEX IF NOT EXISTS idx_hr_att_jobs_company
    ON hr_attendance_jobs(company_id, created_at DESC);

ALTER TABLE employee_salary_structures
    ADD COLUMN IF NOT EXISTS tds_enabled BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS monthly_tds NUMERIC(12,2) NOT NULL DEFAULT 0;

ALTER TABLE payroll_runs
    ADD COLUMN IF NOT EXISTS work_location_id BIGINT REFERENCES hr_locations(id) ON DELETE SET NULL;