-- ============================================================================
-- 0006_employee_import_jobs.up.sql (mbison_hr_db)
-- Durable async worker queue for per-company bulk employee imports
-- ============================================================================

CREATE TABLE IF NOT EXISTS hr_employee_import_jobs (
    job_id        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id    BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    requested_by  UUID NOT NULL,
    device_id     VARCHAR(256),
    status        VARCHAR(20) NOT NULL DEFAULT 'queued'
                  CHECK (status IN ('queued', 'processing', 'completed', 'partial', 'failed')),
    total_rows    INT NOT NULL CHECK (total_rows >= 1),
    created_count INT NOT NULL DEFAULT 0,
    failed_count  INT NOT NULL DEFAULT 0,
    rows_payload  JSONB NOT NULL,
    errors_json   JSONB NOT NULL DEFAULT '[]'::jsonb,
    ip_address    INET,
    user_agent    TEXT,
    started_at    TIMESTAMPTZ,
    completed_at  TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_hr_emp_import_queue
    ON hr_employee_import_jobs(status, created_at ASC)
    WHERE status = 'queued';

CREATE INDEX IF NOT EXISTS idx_hr_emp_import_company
    ON hr_employee_import_jobs(company_id, created_at DESC);