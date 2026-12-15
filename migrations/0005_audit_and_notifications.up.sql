-- ============================================================================
-- 0005_audit_and_notifications.up.sql (mbison_hr_db)
-- Upgrades audit_log to match mbison standard + adds HR notifications & push tokens
-- ============================================================================

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_name = 'audit_log' AND column_name = 'user_id'
    ) AND NOT EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_name = 'audit_log' AND column_name = 'company_user_id'
    ) THEN
        ALTER TABLE audit_log RENAME COLUMN user_id TO company_user_id;
    END IF;
END $$;

ALTER TABLE audit_log
    ADD COLUMN IF NOT EXISTS platform_admin_id UUID,
    ADD COLUMN IF NOT EXISTS user_agent        TEXT;

CREATE INDEX IF NOT EXISTS idx_hr_audit_action ON audit_log(company_id, action, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_hr_audit_entity ON audit_log(company_id, entity_type, entity_id);

-- ----------------------------------------------------------------------------
-- HR User Push Tokens (decoupled from mbison-auth's company_devices table)
-- ----------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS hr_user_push_tokens (
    company_id  BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    user_id     UUID NOT NULL,
    device_id   VARCHAR(256) NOT NULL,
    push_token  TEXT NOT NULL,
    is_active   BOOLEAN NOT NULL DEFAULT true,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, user_id, device_id)
);

CREATE INDEX IF NOT EXISTS idx_hr_push_tokens_active
    ON hr_user_push_tokens(company_id, user_id)
    WHERE is_active = true AND push_token <> '';

-- ----------------------------------------------------------------------------
-- In-App & Push Notifications + Delivery Outbox
-- ----------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS notifications (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id        BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    recipient_user_id UUID,
    type              VARCHAR(50) NOT NULL,
    title             VARCHAR(255) NOT NULL,
    body              TEXT NOT NULL,
    payload           JSONB NOT NULL DEFAULT '{}'::jsonb,
    is_read           BOOLEAN NOT NULL DEFAULT false,
    read_at           TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_hr_notif_recipient
    ON notifications(company_id, recipient_user_id, is_read, created_at DESC);

CREATE TABLE IF NOT EXISTS notification_deliveries (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    notification_id     UUID NOT NULL REFERENCES notifications(id) ON DELETE CASCADE,
    channel             VARCHAR(20) NOT NULL CHECK (channel IN ('in_app', 'push', 'whatsapp', 'sms')),
    status              VARCHAR(20) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processing', 'sent', 'failed')),
    provider_message_id TEXT,
    error_message       TEXT,
    claimed_at          TIMESTAMPTZ,
    sent_at             TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_hr_notif_deliv_pending
    ON notification_deliveries(channel, status, created_at ASC)
    WHERE status = 'pending';