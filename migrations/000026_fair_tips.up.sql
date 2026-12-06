-- Fair-price tipping, payees, price guide, tip limits, and audit log.
-- Tip amounts use int8 minor units (UGX exponent 0, USD exponent 2).
-- Wallet balances stay NUMERIC; tip ledger posts convert minor units at the edge.

ALTER TABLE wallet_movements DROP CONSTRAINT IF EXISTS wallet_movements_kind_chk;
ALTER TABLE wallet_movements ADD CONSTRAINT wallet_movements_kind_chk
    CHECK (kind IN ('collection', 'withdraw', 'p2p', 'conversion', 'tip', 'tip_refund'));

ALTER TABLE transactions DROP CONSTRAINT IF EXISTS transactions_kind_chk;
ALTER TABLE transactions ADD CONSTRAINT transactions_kind_chk
    CHECK (kind IN ('collection', 'withdraw', 'p2p', 'conversion', 'tip', 'tip_refund'));

CREATE TABLE IF NOT EXISTS audit_log (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_user_id UUID REFERENCES users (id),
    action TEXT NOT NULL,
    entity_type TEXT NOT NULL,
    entity_id TEXT NOT NULL,
    before_json JSONB,
    after_json JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS audit_log_entity_idx ON audit_log (entity_type, entity_id);
CREATE INDEX IF NOT EXISTS audit_log_actor_user_id_idx ON audit_log (actor_user_id);

CREATE TABLE payees (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    display_name TEXT NOT NULL,
    role TEXT NOT NULL,
    supplier_id UUID,
    region TEXT NOT NULL DEFAULT '',
    network TEXT NOT NULL,
    msisdn_ciphertext BYTEA NOT NULL,
    msisdn_nonce BYTEA NOT NULL,
    msisdn_last4 TEXT NOT NULL,
    photo_url TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending',
    qr_token TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT payees_role_chk CHECK (role IN (
        'guide', 'tracker', 'porter', 'driver', 'cook', 'artisan', 'community_group', 'other'
    )),
    CONSTRAINT payees_network_chk CHECK (network IN ('MTN', 'AIRTEL')),
    CONSTRAINT payees_status_chk CHECK (status IN ('pending', 'verified', 'suspended')),
    CONSTRAINT payees_qr_token_unique UNIQUE (qr_token),
    CONSTRAINT payees_last4_chk CHECK (msisdn_last4 ~ '^[0-9]{4}$')
);

CREATE INDEX payees_status_idx ON payees (status);
CREATE INDEX payees_region_idx ON payees (region);

CREATE TABLE price_guide_entries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    kind TEXT NOT NULL,
    code TEXT NOT NULL,
    label TEXT NOT NULL,
    region TEXT NOT NULL DEFAULT '',
    currency TEXT NOT NULL DEFAULT 'UGX',
    min_minor BIGINT NOT NULL,
    suggested_minor BIGINT NOT NULL,
    max_minor BIGINT NOT NULL,
    unit TEXT NOT NULL,
    notes TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL DEFAULT '',
    reviewed_at TIMESTAMPTZ,
    version INTEGER NOT NULL DEFAULT 1,
    is_current BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT price_guide_kind_chk CHECK (kind IN ('tip', 'service_price')),
    CONSTRAINT price_guide_currency_chk CHECK (currency IN ('UGX', 'USD')),
    CONSTRAINT price_guide_unit_chk CHECK (unit IN ('per_day', 'per_trip', 'per_item', 'per_ride')),
    CONSTRAINT price_guide_minors_chk CHECK (
        min_minor >= 0 AND suggested_minor >= min_minor AND max_minor >= suggested_minor
    )
);

CREATE UNIQUE INDEX price_guide_current_code_region_idx
    ON price_guide_entries (code, region, kind)
    WHERE is_current;

CREATE INDEX price_guide_lookup_idx ON price_guide_entries (region, kind, is_current);

CREATE TABLE tip_groups (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    payer_user_id UUID NOT NULL REFERENCES users (id),
    message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT tip_groups_message_chk CHECK (char_length(message) <= 140)
);

CREATE TABLE tips (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    group_id UUID REFERENCES tip_groups (id),
    payer_user_id UUID NOT NULL REFERENCES users (id),
    payee_id UUID NOT NULL REFERENCES payees (id),
    amount_minor BIGINT NOT NULL,
    currency TEXT NOT NULL,
    fee_minor BIGINT NOT NULL DEFAULT 0,
    message TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending',
    provider_ref TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT NOT NULL,
    ledger_group_id TEXT NOT NULL DEFAULT '',
    refund_group_id TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT tips_amount_chk CHECK (amount_minor > 0),
    CONSTRAINT tips_fee_chk CHECK (fee_minor >= 0),
    CONSTRAINT tips_currency_chk CHECK (currency IN ('UGX', 'USD')),
    CONSTRAINT tips_status_chk CHECK (status IN ('pending', 'sent', 'failed', 'refunded')),
    CONSTRAINT tips_message_chk CHECK (char_length(message) <= 140),
    CONSTRAINT tips_idempotency_key_unique UNIQUE (idempotency_key)
);

CREATE INDEX tips_payer_created_idx ON tips (payer_user_id, created_at DESC);
CREATE INDEX tips_status_idx ON tips (status);
CREATE INDEX tips_provider_ref_idx ON tips (provider_ref) WHERE provider_ref <> '';

CREATE TABLE tip_limits (
    id SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    max_tip_minor BIGINT NOT NULL,
    max_daily_tips_minor BIGINT NOT NULL,
    fee_flat_minor BIGINT NOT NULL,
    fee_bps INTEGER NOT NULL,
    currency TEXT NOT NULL DEFAULT 'UGX',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT tip_limits_positive_chk CHECK (
        max_tip_minor > 0 AND max_daily_tips_minor > 0 AND fee_flat_minor >= 0 AND fee_bps >= 0
    ),
    CONSTRAINT tip_limits_currency_chk CHECK (currency IN ('UGX', 'USD'))
);

-- PLACEHOLDER defaults (Uganda demo): max tip 500_000 UGX, daily 2_000_000 UGX,
-- fee 500 UGX flat + 100 bps (1%). Replace via admin or env before production.
INSERT INTO tip_limits (id, max_tip_minor, max_daily_tips_minor, fee_flat_minor, fee_bps, currency)
VALUES (1, 500000, 2000000, 500, 100, 'UGX');

-- Seed a few fictional Bwindi tip guide rows (placeholder research values).
INSERT INTO price_guide_entries (
    kind, code, label, region, currency, min_minor, suggested_minor, max_minor, unit, notes, source, reviewed_at, version, is_current
) VALUES
(
    'tip', 'guide_day', 'Park guide tip', 'Bwindi', 'UGX',
    20000, 40000, 80000, 'per_day',
    'PLACEHOLDER: fictional Uganda sample; not an official park rate.',
    'internal_placeholder', NOW(), 1, TRUE
),
(
    'tip', 'porter_day', 'Porter tip', 'Bwindi', 'UGX',
    10000, 20000, 40000, 'per_day',
    'PLACEHOLDER: fictional Uganda sample.',
    'internal_placeholder', NOW(), 1, TRUE
),
(
    'service_price', 'boda_short', 'Short boda ride', 'Kampala', 'UGX',
    3000, 5000, 10000, 'per_ride',
    'PLACEHOLDER: fictional Kampala sample.',
    'internal_placeholder', NOW(), 1, TRUE
);
