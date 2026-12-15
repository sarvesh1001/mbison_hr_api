-- ============================================================================
-- 0001_hr_core_and_billing.up.sql (mbison_hr_db)
-- Independent HR, Billing, RBAC, Work Locations, Org Units & Employees
-- ============================================================================

CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE OR REPLACE FUNCTION set_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = now();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- ----------------------------------------------------------------------------
-- HR Plans & Subscriptions (Independent from Store)
-- ----------------------------------------------------------------------------
CREATE TABLE hr_plans (
    code              TEXT PRIMARY KEY,
    name              TEXT NOT NULL,
    description       TEXT,
    pricing_model     TEXT NOT NULL DEFAULT 'per_employee'
                      CHECK (pricing_model IN ('flat', 'per_employee')),
    base_monthly_inr  NUMERIC(10,2) NOT NULL DEFAULT 0,
    per_emp_month_inr NUMERIC(10,2) NOT NULL DEFAULT 30,
    max_employees     INT NOT NULL DEFAULT -1, -- -1 = unlimited
    max_devices       INT NOT NULL DEFAULT -1,
    trial_days        INT NOT NULL DEFAULT 14,
    features          JSONB NOT NULL DEFAULT '{}'::jsonb,
    is_active         BOOLEAN NOT NULL DEFAULT true,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO hr_plans (code, name, description, pricing_model, base_monthly_inr, per_emp_month_inr, max_employees, max_devices, trial_days, features)
VALUES
('hr_starter', 'HR Starter', 'Attendance + Leave + Kiosk (up to 50 employees)', 'per_employee', 299, 20, 50, 3, 14,
 '{"kiosk":true,"usb_fingerprint":true,"csv_import":true,"adms":false,"payroll":false}'::jsonb),
('hr_growth', 'HR Growth + Payroll', 'Full Biometric (ADMS + Sync Agent + Face Kiosk) + Payroll & Payslips', 'per_employee', 499, 35, -1, -1, 14,
 '{"kiosk":true,"usb_fingerprint":true,"csv_import":true,"adms":true,"sync_agent":true,"face_kiosk":true,"payroll":true}'::jsonb)
ON CONFLICT (code) DO NOTHING;

-- ----------------------------------------------------------------------------
-- HR Companies (Mirrors Auth company_id + company_uuid)
-- ----------------------------------------------------------------------------
CREATE TABLE hr_companies (
    company_id           BIGINT PRIMARY KEY, -- from mbison-auth
    company_uuid         UUID NOT NULL UNIQUE,
    name                 TEXT NOT NULL,
    slug                 TEXT NOT NULL,
    status               TEXT NOT NULL DEFAULT 'trial'
                         CHECK (status IN ('trial', 'active', 'past_due', 'suspended', 'expired', 'closed')),
    plan_code            TEXT NOT NULL DEFAULT 'hr_growth' REFERENCES hr_plans(code),
    timezone             TEXT NOT NULL DEFAULT 'Asia/Kolkata',
    currency             TEXT NOT NULL DEFAULT 'INR',
    trial_ends_at        TIMESTAMPTZ,
    current_period_end   TIMESTAMPTZ,
    grace_period_ends_at TIMESTAMPTZ,
    max_employees_override INT,
    max_devices_override   INT,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TRIGGER trg_hr_companies_updated_at
    BEFORE UPDATE ON hr_companies FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE hr_subscriptions (
    subscription_id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id              BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    plan_code               TEXT NOT NULL REFERENCES hr_plans(code),
    status                  TEXT NOT NULL CHECK (status IN ('trialing', 'active', 'past_due', 'canceled', 'expired')),
    billing_cycle           TEXT NOT NULL CHECK (billing_cycle IN ('monthly', 'yearly')),
    period_start            TIMESTAMPTZ NOT NULL,
    period_end              TIMESTAMPTZ NOT NULL,
    employee_seat_count     INT NOT NULL DEFAULT 10,
    amount_inr              NUMERIC(10,2) NOT NULL DEFAULT 0,
    gateway                 TEXT,
    gateway_subscription_id TEXT,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX uq_hr_active_sub ON hr_subscriptions(company_id)
    WHERE status IN ('trialing', 'active', 'past_due');

-- ----------------------------------------------------------------------------
-- Work Locations & Org Units
-- ----------------------------------------------------------------------------
CREATE TABLE hr_locations (
    id                BIGSERIAL PRIMARY KEY,
    company_id        BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    name              TEXT NOT NULL,
    code              VARCHAR(30),
    timezone          TEXT NOT NULL DEFAULT 'Asia/Kolkata',
    address           TEXT,
    latitude          DOUBLE PRECISION,
    longitude         DOUBLE PRECISION,
    geofence_radius_m INT NOT NULL DEFAULT 150,
    is_default        BOOLEAN NOT NULL DEFAULT false,
    is_active         BOOLEAN NOT NULL DEFAULT true,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (company_id, name)
);

CREATE INDEX idx_hr_loc_company ON hr_locations(company_id) WHERE is_active = true;

CREATE TRIGGER trg_hr_locations_updated_at
    BEFORE UPDATE ON hr_locations FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE hr_org_units (
    org_unit_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id  BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    parent_id   UUID REFERENCES hr_org_units(org_unit_id) ON DELETE SET NULL,
    unit_type   VARCHAR(30) NOT NULL CHECK (unit_type IN ('department', 'division', 'team', 'designation')),
    name        VARCHAR(120) NOT NULL,
    code        VARCHAR(40),
    is_active   BOOLEAN NOT NULL DEFAULT true,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (company_id, unit_type, name)
);

-- ----------------------------------------------------------------------------
-- Independent 64-bit HR RBAC (Own 63 bits, zero collision with Store!)
-- ----------------------------------------------------------------------------
CREATE TABLE hr_permissions (
    permission_id   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    permission_name VARCHAR(100) NOT NULL UNIQUE,
    module          VARCHAR(40) NOT NULL,
    bit_index       INTEGER NOT NULL UNIQUE CHECK (bit_index BETWEEN 0 AND 62),
    description     TEXT
);

INSERT INTO hr_permissions (permission_name, module, bit_index, description) VALUES
('hr.onboarding.manage',        'hr',         0,  'Activate and configure HR for company'),
('hr.settings.view',            'hr',         1,  'View HR settings'),
('hr.settings.manage',          'hr',         2,  'Manage HR settings'),
('hr.billing.view',             'billing',    3,  'View HR billing'),
('hr.billing.manage',           'billing',    4,  'Manage HR billing'),
('hr.user.view',                'hr',         5,  'View HR portal users'),
('hr.user.manage',              'hr',         6,  'Manage HR portal users & roles'),
('hr.location.view',            'hr',         7,  'View work locations'),
('hr.location.manage',          'hr',         8,  'Manage work locations'),
('hr.org.manage',               'hr',         9,  'Manage departments and designations'),
('hr.employee.view',            'employee',   10, 'View employees'),
('hr.employee.create',          'employee',   11, 'Create employees'),
('hr.employee.update',          'employee',   12, 'Update employees'),
('hr.employee.exit',            'employee',   13, 'Process employee exit'),
('attendance.self.punch',       'attendance', 14, 'Self check-in / check-out'),
('attendance.team.punch',       'attendance', 15, 'Punch on behalf of team'),
('attendance.view',             'attendance', 16, 'View attendance logs and summaries'),
('attendance.correct',          'attendance', 17, 'Create attendance corrections'),
('attendance.import',           'attendance', 18, 'Import .dat/.csv attendance files'),
('attendance.device.manage',    'attendance', 19, 'Manage biometric devices & tokens'),
('attendance.biometric.manage', 'attendance', 20, 'Enroll/manage face & fingerprint templates'),
('attendance.schedule.manage',  'attendance', 21, 'Manage shifts, holidays & schedules'),
('leave.self.apply',            'leave',      22, 'Apply for own leave'),
('leave.view',                  'leave',      23, 'View team/company leaves'),
('leave.approve',               'leave',      24, 'Approve or reject leave requests'),
('leave.policy.manage',         'leave',      25, 'Configure leave types & policies'),
('payroll.view',                'payroll',    26, 'View payroll & payslips'),
('payroll.run',                 'payroll',    27, 'Create and execute payroll runs'),
('payroll.approve',             'payroll',    28, 'Approve & lock payroll runs'),
('payroll.pay',                 'payroll',    29, 'Mark payroll runs paid & export bank files'),
('payroll.component.manage',    'payroll',    30, 'Manage salary components & attendance rules'),
('payroll.salary.manage',       'payroll',    31, 'Manage employee salary structures'),
('payroll.loan_fine.manage',    'payroll',    32, 'Manage employee fines, loans & arrears'),
('hr.audit.view',               'audit',      33, 'View HR audit logs')
ON CONFLICT (permission_name) DO NOTHING;

CREATE TABLE hr_roles (
    role_id        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    role_name      VARCHAR(80) NOT NULL,
    role_type      INT NOT NULL DEFAULT 1, -- 1=regular, 2=elevated, 4=owner
    is_system_role BOOLEAN NOT NULL DEFAULT false,
    description    TEXT,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (company_id, role_name)
);

CREATE TABLE hr_role_permissions (
    role_id       UUID NOT NULL REFERENCES hr_roles(role_id) ON DELETE CASCADE,
    permission_id UUID NOT NULL REFERENCES hr_permissions(permission_id) ON DELETE CASCADE,
    PRIMARY KEY (role_id, permission_id)
);

-- Portal/App users inside HR (linked to mbison-auth user_id)
CREATE TABLE hr_users (
    company_id            BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    user_id               UUID NOT NULL, -- from mbison-auth
    role_id               UUID NOT NULL REFERENCES hr_roles(role_id),
    primary_location_id   BIGINT REFERENCES hr_locations(id) ON DELETE SET NULL,
    location_access_scope TEXT NOT NULL DEFAULT 'all' CHECK (location_access_scope IN ('all', 'primary', 'selected')),
    is_active             BOOLEAN NOT NULL DEFAULT true,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, user_id)
);

CREATE TABLE hr_user_location_access (
    company_id  BIGINT NOT NULL,
    user_id     UUID NOT NULL,
    location_id BIGINT NOT NULL REFERENCES hr_locations(id) ON DELETE CASCADE,
    PRIMARY KEY (company_id, user_id, location_id),
    FOREIGN KEY (company_id, user_id) REFERENCES hr_users(company_id, user_id) ON DELETE CASCADE
);

-- ----------------------------------------------------------------------------
-- HR Employees (user_id IS OPTIONAL! Workers can punch without app logins)
-- ----------------------------------------------------------------------------
CREATE TABLE hr_employees (
    employee_id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id           BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    user_id              UUID, -- optional link to mbison-auth company_users
    employee_code        VARCHAR(64) NOT NULL,
    biometric_code       VARCHAR(64), -- default Enroll/Punch ID on machines (e.g. '101')
    full_name            VARCHAR(255) NOT NULL,
    phone_hash           VARCHAR(128),
    phone_encrypted      BYTEA,
    phone_encrypted_dek  TEXT,
    phone_key_id         UUID,
    email                VARCHAR(255),
    department_id        UUID REFERENCES hr_org_units(org_unit_id) ON DELETE SET NULL,
    designation_id       UUID REFERENCES hr_org_units(org_unit_id) ON DELETE SET NULL,
    work_location_id     BIGINT REFERENCES hr_locations(id) ON DELETE SET NULL,
    reports_to           UUID REFERENCES hr_employees(employee_id) ON DELETE SET NULL,
    hire_date            DATE NOT NULL DEFAULT CURRENT_DATE,
    exit_date            DATE,
    employment_status    VARCHAR(20) NOT NULL DEFAULT 'active'
                         CHECK (employment_status IN ('active', 'on_notice', 'exited', 'suspended')),
    is_active            BOOLEAN NOT NULL DEFAULT true,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (company_id, employee_code)
);

CREATE UNIQUE INDEX uq_hr_emp_user ON hr_employees(company_id, user_id) WHERE user_id IS NOT NULL;
CREATE UNIQUE INDEX uq_hr_emp_biometric ON hr_employees(company_id, biometric_code) WHERE biometric_code IS NOT NULL;
CREATE INDEX idx_hr_emp_company_active ON hr_employees(company_id, is_active);
CREATE INDEX idx_hr_emp_name_trgm ON hr_employees USING gin (full_name gin_trgm_ops);

CREATE TRIGGER trg_hr_employees_updated_at
    BEFORE UPDATE ON hr_employees FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ----------------------------------------------------------------------------
-- Idempotency & Append-only Audit Log
-- ----------------------------------------------------------------------------
CREATE TABLE idempotency_keys (
    key         VARCHAR(255) PRIMARY KEY,
    status_code INT NOT NULL,
    response    JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at  TIMESTAMPTZ NOT NULL DEFAULT now() + INTERVAL '24 hours'
);

CREATE TABLE audit_log (
    id          BIGSERIAL PRIMARY KEY,
    company_id  BIGINT,
    user_id     UUID,
    device_id   VARCHAR(256),
    action      VARCHAR(100) NOT NULL,
    entity_type VARCHAR(50) NOT NULL,
    entity_id   VARCHAR(100),
    before_json JSONB,
    after_json  JSONB,
    ip_address  INET,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_hr_audit_company ON audit_log(company_id, created_at DESC);