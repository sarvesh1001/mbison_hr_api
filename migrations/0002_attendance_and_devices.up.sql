-- ============================================================================
-- 0002_attendance_and_devices.up.sql (mbison_hr_db)
-- Devices, Device Tokens, Enrollments, Face Sync, Partitioned Events & Summaries
-- ============================================================================

-- 1. Registered Attendance Devices (Kiosks, USB Scanners, Wall ADMS Machines, PC Agents)
CREATE TABLE attendance_devices (
    device_id        VARCHAR(128) PRIMARY KEY,
    company_id       BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    work_location_id BIGINT REFERENCES hr_locations(id) ON DELETE SET NULL,
    source_type      VARCHAR(32) NOT NULL CHECK (source_type IN (
                         'android_kiosk', 'usb_fingerprint', 'adms_push', 'local_agent'
                     )),
    device_name      VARCHAR(120) NOT NULL,
    serial_number    VARCHAR(128), -- e.g. ZKTeco/eSSL SN for /iclock/cdata
    manufacturer     VARCHAR(64),
    model            VARCHAR(64),
    ip_address       VARCHAR(64),
    is_active        BOOLEAN NOT NULL DEFAULT true,
    is_trusted       BOOLEAN NOT NULL DEFAULT true,
    last_seen_at     TIMESTAMPTZ,
    metadata         JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX uq_att_device_serial ON attendance_devices(serial_number) WHERE serial_number IS NOT NULL;
CREATE INDEX idx_att_device_company ON attendance_devices(company_id) WHERE is_active = true;

CREATE TRIGGER trg_att_devices_updated_at
    BEFORE UPDATE ON attendance_devices FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 2. Device Auth Tokens (for Android Kiosk, USB OTG App, Local PC Sync Agent)
CREATE TABLE device_tokens (
    token_id   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    device_id  VARCHAR(128) NOT NULL REFERENCES attendance_devices(device_id) ON DELETE CASCADE,
    token_hash VARCHAR(128) NOT NULL UNIQUE,
    is_active  BOOLEAN NOT NULL DEFAULT true,
    expires_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_device_tokens_device ON device_tokens(device_id) WHERE is_active = true;

-- 3. Optional per-device mapping (fallback is hr_employees.biometric_code)
CREATE TABLE device_enrollments (
    company_id       BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    device_id        VARCHAR(128) NOT NULL REFERENCES attendance_devices(device_id) ON DELETE CASCADE,
    device_user_code VARCHAR(64) NOT NULL,
    employee_id      UUID NOT NULL REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    is_active        BOOLEAN NOT NULL DEFAULT true,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, device_id, device_user_code)
);

-- 4. Biometric Consent & Face Embeddings (for Android Face Kiosk local sync)
CREATE TABLE biometric_consents (
    consent_id     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id     BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    employee_id    UUID NOT NULL REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    consent_given  BOOLEAN NOT NULL,
    consent_text   TEXT NOT NULL,
    captured_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    withdrawn_at   TIMESTAMPTZ
);
CREATE INDEX idx_bio_consent_emp ON biometric_consents(company_id, employee_id, captured_at DESC);

CREATE TABLE face_embeddings (
    embedding_id     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id       BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    employee_id      UUID NOT NULL REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    model_version    VARCHAR(64) NOT NULL, -- e.g. 'sface_v1'
    embedding_dim    INT NOT NULL,
    embedding_vector DOUBLE PRECISION[] NOT NULL,
    is_active        BOOLEAN NOT NULL DEFAULT true,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (company_id, employee_id, model_version)
);

CREATE TRIGGER trg_face_embeddings_updated_at
    BEFORE UPDATE ON face_embeddings FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE device_embedding_syncs (
    company_id     BIGINT NOT NULL,
    device_id      VARCHAR(128) NOT NULL REFERENCES attendance_devices(device_id) ON DELETE CASCADE,
    model_version  VARCHAR(64) NOT NULL,
    last_synced_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (device_id, model_version)
);

-- 5. Partitioned Attendance Events (Timezone-safe & Idempotent)
CREATE TABLE attendance_events (
    attendance_event_id  UUID NOT NULL DEFAULT gen_random_uuid(),
    company_id           BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    employee_id          UUID NOT NULL REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    work_location_id     BIGINT REFERENCES hr_locations(id) ON DELETE SET NULL,
    event_type           VARCHAR(24) NOT NULL CHECK (event_type IN ('punch', 'check_in', 'check_out', 'break_start', 'break_end')),
    event_time           TIMESTAMPTZ NOT NULL,
    event_tz             TEXT NOT NULL,
    event_offset_minutes SMALLINT NOT NULL,
    event_date_local     DATE NOT NULL,
    source_type          VARCHAR(32) NOT NULL CHECK (source_type IN (
                             'android_kiosk', 'usb_fingerprint', 'adms_push',
                             'local_agent', 'file_import', 'mobile_self', 'manual_correction'
                         )),
    verification_mode    VARCHAR(32) NOT NULL DEFAULT 'unknown', -- face, fingerprint, pin, qr, card, gps_selfie, import
    device_id            VARCHAR(128),
    device_user_code     VARCHAR(64),
    liveness_score       DOUBLE PRECISION,
    latitude             DOUBLE PRECISION,
    longitude            DOUBLE PRECISION,
    snapshot_url         TEXT,
    ip_address           VARCHAR(64),
    dedup_key            VARCHAR(200) NOT NULL,
    raw_payload          JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by           UUID,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, attendance_event_id),
    UNIQUE (company_id, dedup_key)
) PARTITION BY HASH (company_id);

CREATE TABLE attendance_events_p0  PARTITION OF attendance_events FOR VALUES WITH (MODULUS 16, REMAINDER 0);
CREATE TABLE attendance_events_p1  PARTITION OF attendance_events FOR VALUES WITH (MODULUS 16, REMAINDER 1);
CREATE TABLE attendance_events_p2  PARTITION OF attendance_events FOR VALUES WITH (MODULUS 16, REMAINDER 2);
CREATE TABLE attendance_events_p3  PARTITION OF attendance_events FOR VALUES WITH (MODULUS 16, REMAINDER 3);
CREATE TABLE attendance_events_p4  PARTITION OF attendance_events FOR VALUES WITH (MODULUS 16, REMAINDER 4);
CREATE TABLE attendance_events_p5  PARTITION OF attendance_events FOR VALUES WITH (MODULUS 16, REMAINDER 5);
CREATE TABLE attendance_events_p6  PARTITION OF attendance_events FOR VALUES WITH (MODULUS 16, REMAINDER 6);
CREATE TABLE attendance_events_p7  PARTITION OF attendance_events FOR VALUES WITH (MODULUS 16, REMAINDER 7);
CREATE TABLE attendance_events_p8  PARTITION OF attendance_events FOR VALUES WITH (MODULUS 16, REMAINDER 8);
CREATE TABLE attendance_events_p9  PARTITION OF attendance_events FOR VALUES WITH (MODULUS 16, REMAINDER 9);
CREATE TABLE attendance_events_p10 PARTITION OF attendance_events FOR VALUES WITH (MODULUS 16, REMAINDER 10);
CREATE TABLE attendance_events_p11 PARTITION OF attendance_events FOR VALUES WITH (MODULUS 16, REMAINDER 11);
CREATE TABLE attendance_events_p12 PARTITION OF attendance_events FOR VALUES WITH (MODULUS 16, REMAINDER 12);
CREATE TABLE attendance_events_p13 PARTITION OF attendance_events FOR VALUES WITH (MODULUS 16, REMAINDER 13);
CREATE TABLE attendance_events_p14 PARTITION OF attendance_events FOR VALUES WITH (MODULUS 16, REMAINDER 14);
CREATE TABLE attendance_events_p15 PARTITION OF attendance_events FOR VALUES WITH (MODULUS 16, REMAINDER 15);

CREATE INDEX idx_ae_emp_date ON attendance_events(company_id, employee_id, event_date_local, event_time);
CREATE INDEX idx_ae_company_date ON attendance_events(company_id, event_date_local DESC);

-- 6. Daily Resolved Attendance Summary (Timezone-snapshotted, Payroll-lockable)
CREATE TABLE attendance_daily_summaries (
    summary_id        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id        BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    employee_id       UUID NOT NULL REFERENCES hr_employees(employee_id) ON DELETE CASCADE,
    work_location_id  BIGINT REFERENCES hr_locations(id) ON DELETE SET NULL,
    attendance_date   DATE NOT NULL, -- local calendar day in timezone
    timezone          TEXT NOT NULL,
    offset_minutes    SMALLINT NOT NULL,
    status            VARCHAR(24) NOT NULL CHECK (status IN (
                          'present', 'absent', 'late', 'half_day', 'on_leave', 'holiday', 'weekly_off', 'incomplete'
                      )),
    worked_minutes    INT NOT NULL DEFAULT 0,
    expected_minutes  INT NOT NULL DEFAULT 480,
    overtime_minutes  INT NOT NULL DEFAULT 0,
    late_minutes      INT NOT NULL DEFAULT 0,
    early_exit_mins   INT NOT NULL DEFAULT 0,
    is_payable        BOOLEAN NOT NULL DEFAULT false,
    payable_fraction  NUMERIC(4,2) NOT NULL DEFAULT 0, -- 1.00 full, 0.50 half day, 0.00 unpaid
    is_finalized      BOOLEAN NOT NULL DEFAULT false,
    is_payroll_locked BOOLEAN NOT NULL DEFAULT false,
    metadata          JSONB NOT NULL DEFAULT '{}'::jsonb,
    generated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (company_id, employee_id, attendance_date)
);

CREATE INDEX idx_ads_payroll ON attendance_daily_summaries(company_id, employee_id, attendance_date);