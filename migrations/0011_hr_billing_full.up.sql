-- ============================================================================
-- 0011_hr_billing_full.up.sql (mbison_hr_db)
-- Single ₹600/mo Unlimited Users plan (hr_pro) + full Invoices, Payments,
-- Refunds, Coupons, Events & Razorpay Webhooks
-- ============================================================================

ALTER TABLE hr_plans
    ADD COLUMN IF NOT EXISTS price_yearly_inr         NUMERIC(10,2) NOT NULL DEFAULT 6000,
    ADD COLUMN IF NOT EXISTS is_public                BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN IF NOT EXISTS display_order            INT NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS razorpay_plan_id_monthly TEXT,
    ADD COLUMN IF NOT EXISTS razorpay_plan_id_yearly  TEXT;

-- Hide legacy starter/growth from new public signups while keeping existing trials valid
UPDATE hr_plans SET is_public = false WHERE code IN ('hr_starter', 'hr_growth');

INSERT INTO hr_plans (
    code, name, description, pricing_model,
    base_monthly_inr, per_emp_month_inr, price_yearly_inr,
    max_employees, max_devices, trial_days,
    features, is_public, display_order, is_active
) VALUES (
    'hr_pro',
    'Mbison HR Pro',
    'Complete HR, All 5 Biometric Modes, Leave, Payroll & MIS Reports — Unlimited Employees',
    'flat',
    600.00,
    0.00,
    6000.00,
    -1,
    -1,
    14,
    '{"kiosk":true,"usb_fingerprint":true,"csv_import":true,"adms":true,"sync_agent":true,"face_kiosk":true,"payroll":true,"mis_reports":true}'::jsonb,
    true,
    1,
    true
)
ON CONFLICT (code) DO UPDATE SET
    name              = EXCLUDED.name,
    description       = EXCLUDED.description,
    pricing_model     = 'flat',
    base_monthly_inr  = 600.00,
    per_emp_month_inr = 0.00,
    price_yearly_inr  = 6000.00,
    max_employees     = -1,
    max_devices       = -1,
    features          = EXCLUDED.features,
    is_public         = true,
    is_active         = true,
    updated_at        = now();

ALTER TABLE hr_companies
    ALTER COLUMN plan_code SET DEFAULT 'hr_pro',
    ADD COLUMN IF NOT EXISTS current_subscription_id UUID,
    ADD COLUMN IF NOT EXISTS subscription_status     TEXT NOT NULL DEFAULT 'trial',
    ADD COLUMN IF NOT EXISTS current_period_start    TIMESTAMPTZ;

ALTER TABLE hr_subscriptions
    ADD COLUMN IF NOT EXISTS duration_days        INT NOT NULL DEFAULT 30,
    ADD COLUMN IF NOT EXISTS price_locked_in      NUMERIC(10,2) NOT NULL DEFAULT 600,
    ADD COLUMN IF NOT EXISTS currency             VARCHAR(3) NOT NULL DEFAULT 'INR',
    ADD COLUMN IF NOT EXISTS auto_renew           BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS cancel_at_period_end BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS canceled_at          TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS cancel_reason        TEXT,
    ADD COLUMN IF NOT EXISTS gateway_customer_id  TEXT,
    ADD COLUMN IF NOT EXISTS payment_link         TEXT;

CREATE TABLE IF NOT EXISTS hr_subscription_events (
    event_id       UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    subscription_id UUID NOT NULL REFERENCES hr_subscriptions(subscription_id) ON DELETE CASCADE,
    company_id     BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    event_type     VARCHAR(40) NOT NULL,
    from_status    VARCHAR(30),
    to_status      VARCHAR(30),
    from_plan_code VARCHAR(40),
    to_plan_code   VARCHAR(40),
    metadata       JSONB NOT NULL DEFAULT '{}'::jsonb,
    actor_type     VARCHAR(20) NOT NULL CHECK (actor_type IN ('customer', 'admin', 'system', 'webhook')),
    actor_id       UUID,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_hr_sub_events_company ON hr_subscription_events(company_id, created_at DESC);

CREATE TABLE IF NOT EXISTS hr_subscription_invoices (
    invoice_id      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id      BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    subscription_id UUID REFERENCES hr_subscriptions(subscription_id) ON DELETE SET NULL,
    invoice_number  VARCHAR(64) NOT NULL,
    invoice_date    TIMESTAMPTZ NOT NULL DEFAULT now(),
    period_start    TIMESTAMPTZ,
    period_end      TIMESTAMPTZ,
    currency        VARCHAR(3) NOT NULL DEFAULT 'INR',
    subtotal        NUMERIC(10,2) NOT NULL DEFAULT 0,
    discount_amount NUMERIC(10,2) NOT NULL DEFAULT 0,
    tax_amount      NUMERIC(10,2) NOT NULL DEFAULT 0,
    total           NUMERIC(10,2) NOT NULL DEFAULT 0,
    status          VARCHAR(24) NOT NULL DEFAULT 'draft'
                    CHECK (status IN ('draft', 'open', 'paid', 'void', 'uncollectible')),
    issued_at       TIMESTAMPTZ,
    due_at          TIMESTAMPTZ,
    paid_at         TIMESTAMPTZ,
    voided_at       TIMESTAMPTZ,
    customer_gstin  VARCHAR(20),
    place_of_supply VARCHAR(64),
    tax_type        VARCHAR(20),
    pdf_url         TEXT,
    notes           TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (company_id, invoice_number)
);
CREATE INDEX IF NOT EXISTS idx_hr_invoices_company ON hr_subscription_invoices(company_id, invoice_date DESC);

CREATE TABLE IF NOT EXISTS hr_subscription_invoice_items (
    item_id      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    invoice_id   UUID NOT NULL REFERENCES hr_subscription_invoices(invoice_id) ON DELETE CASCADE,
    description  TEXT NOT NULL,
    plan_code    VARCHAR(40),
    quantity     NUMERIC(10,2) NOT NULL DEFAULT 1,
    unit_price   NUMERIC(10,2) NOT NULL DEFAULT 0,
    amount       NUMERIC(10,2) NOT NULL DEFAULT 0,
    tax_rate     NUMERIC(5,2) NOT NULL DEFAULT 0,
    tax_amount   NUMERIC(10,2) NOT NULL DEFAULT 0,
    period_start TIMESTAMPTZ,
    period_end   TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS hr_payments (
    payment_id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id         BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    invoice_id         UUID REFERENCES hr_subscription_invoices(invoice_id) ON DELETE SET NULL,
    amount             NUMERIC(10,2) NOT NULL,
    currency           VARCHAR(3) NOT NULL DEFAULT 'INR',
    status             VARCHAR(24) NOT NULL DEFAULT 'created'
                       CHECK (status IN ('created', 'pending', 'succeeded', 'failed', 'refunded', 'partially_refunded')),
    method             VARCHAR(30),
    gateway            VARCHAR(20),
    gateway_order_id   VARCHAR(128),
    gateway_payment_id VARCHAR(128),
    gateway_signature  TEXT,
    gateway_response   JSONB,
    reference_number   VARCHAR(128),
    notes              TEXT,
    initiated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    paid_at            TIMESTAMPTZ,
    refunded_at        TIMESTAMPTZ,
    refund_reason      TEXT,
    recorded_by        UUID,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_hr_pay_gw_payment
    ON hr_payments(gateway, gateway_payment_id) WHERE gateway_payment_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_hr_payments_company ON hr_payments(company_id, created_at DESC);

CREATE TABLE IF NOT EXISTS hr_refunds (
    refund_id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_id        UUID NOT NULL REFERENCES hr_payments(payment_id) ON DELETE CASCADE,
    company_id        BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    amount            NUMERIC(10,2) NOT NULL,
    reason            TEXT NOT NULL,
    status            VARCHAR(20) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'succeeded', 'failed')),
    gateway_refund_id VARCHAR(128),
    gateway_response  JSONB,
    initiated_by      UUID,
    processed_at      TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS hr_coupons (
    coupon_id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code                  VARCHAR(50) NOT NULL UNIQUE,
    description           TEXT,
    discount_type         VARCHAR(20) NOT NULL CHECK (discount_type IN ('percent', 'fixed_amount')),
    discount_value        NUMERIC(10,2) NOT NULL CHECK (discount_value > 0),
    max_redemptions       INT,
    current_redemptions   INT NOT NULL DEFAULT 0,
    valid_from            TIMESTAMPTZ NOT NULL DEFAULT now(),
    valid_until           TIMESTAMPTZ,
    applicable_plan_codes TEXT[],
    min_billing_cycle     VARCHAR(20),
    is_active             BOOLEAN NOT NULL DEFAULT true,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS hr_coupon_redemptions (
    redemption_id    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    coupon_id        UUID NOT NULL REFERENCES hr_coupons(coupon_id) ON DELETE CASCADE,
    company_id       BIGINT NOT NULL REFERENCES hr_companies(company_id) ON DELETE CASCADE,
    subscription_id  UUID REFERENCES hr_subscriptions(subscription_id) ON DELETE SET NULL,
    invoice_id       UUID REFERENCES hr_subscription_invoices(invoice_id) ON DELETE SET NULL,
    discount_applied NUMERIC(10,2) NOT NULL DEFAULT 0,
    redeemed_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (coupon_id, company_id)
);

CREATE TABLE IF NOT EXISTS hr_webhook_events (
    event_id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    gateway          VARCHAR(20) NOT NULL,
    gateway_event_id VARCHAR(200) NOT NULL,
    event_type       VARCHAR(80) NOT NULL,
    payload          JSONB NOT NULL,
    status           VARCHAR(20) NOT NULL DEFAULT 'pending'
                     CHECK (status IN ('pending', 'processed', 'failed', 'ignored')),
    error            TEXT,
    retry_count      INT NOT NULL DEFAULT 0,
    received_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    processed_at     TIMESTAMPTZ,
    UNIQUE (gateway, gateway_event_id)
);