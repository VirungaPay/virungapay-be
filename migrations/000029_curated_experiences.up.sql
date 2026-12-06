-- Curated experiences: suppliers, listings, slots, bookings, payables.
-- Money is BIGINT minor units. Booking holds use wallet kinds below.
-- TODO(fx-risk): who carries FX exposure between booking (wallet currency) and
-- paying the operator in USD. Default simulation: supplier payable fixed in USD;
-- exposure recorded on the booking. Gate: EXPERIENCES_FX_RISK_BEARER.

ALTER TABLE wallet_movements DROP CONSTRAINT IF EXISTS wallet_movements_kind_chk;
ALTER TABLE wallet_movements ADD CONSTRAINT wallet_movements_kind_chk
    CHECK (kind IN (
        'collection', 'withdraw', 'p2p', 'conversion',
        'tip', 'tip_refund', 'donation',
        'booking_hold', 'booking_capture', 'booking_refund'
    ));

ALTER TABLE transactions DROP CONSTRAINT IF EXISTS transactions_kind_chk;
ALTER TABLE transactions ADD CONSTRAINT transactions_kind_chk
    CHECK (kind IN (
        'collection', 'withdraw', 'p2p', 'conversion',
        'tip', 'tip_refund', 'donation',
        'booking_hold', 'booking_capture', 'booking_refund'
    ));

CREATE TABLE experience_suppliers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL,
    licence_number TEXT NOT NULL DEFAULT '',
    contact_name TEXT NOT NULL DEFAULT '',
    contact_email TEXT NOT NULL DEFAULT '',
    payout_currency TEXT NOT NULL DEFAULT 'USD',
    status TEXT NOT NULL DEFAULT 'pending',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT experience_suppliers_status_chk CHECK (status IN ('pending', 'active', 'suspended')),
    CONSTRAINT experience_suppliers_currency_chk CHECK (payout_currency IN ('UGX', 'USD')),
    CONSTRAINT experience_suppliers_name_chk CHECK (char_length(trim(name)) > 0)
);

CREATE INDEX experience_suppliers_status_idx ON experience_suppliers (status);

CREATE TABLE experiences (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    supplier_id UUID NOT NULL REFERENCES experience_suppliers (id),
    title TEXT NOT NULL,
    slug TEXT NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    region TEXT NOT NULL DEFAULT '',
    category TEXT NOT NULL DEFAULT '',
    duration_minutes INTEGER NOT NULL DEFAULT 60,
    price_minor BIGINT NOT NULL,
    price_currency TEXT NOT NULL DEFAULT 'USD',
    max_party_size INTEGER NOT NULL DEFAULT 1,
    includes JSONB NOT NULL DEFAULT '[]'::jsonb,
    cancellation_policy TEXT NOT NULL DEFAULT 'moderate',
    status TEXT NOT NULL DEFAULT 'draft',
    commission_bps INTEGER NOT NULL DEFAULT 0,
    media JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT experiences_slug_unique UNIQUE (slug),
    CONSTRAINT experiences_price_chk CHECK (price_minor > 0),
    CONSTRAINT experiences_party_chk CHECK (max_party_size > 0),
    CONSTRAINT experiences_duration_chk CHECK (duration_minutes > 0),
    CONSTRAINT experiences_currency_chk CHECK (price_currency IN ('UGX', 'USD')),
    CONSTRAINT experiences_policy_chk CHECK (cancellation_policy IN ('flexible', 'moderate', 'strict')),
    CONSTRAINT experiences_status_chk CHECK (status IN ('draft', 'pending_review', 'published', 'archived')),
    CONSTRAINT experiences_commission_chk CHECK (commission_bps >= 0 AND commission_bps <= 10000)
);

CREATE INDEX experiences_published_idx ON experiences (status, region, category);
CREATE INDEX experiences_supplier_idx ON experiences (supplier_id);

CREATE TABLE experience_slots (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    experience_id UUID NOT NULL REFERENCES experiences (id) ON DELETE CASCADE,
    starts_at TIMESTAMPTZ NOT NULL,
    capacity INTEGER NOT NULL,
    booked_count INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT experience_slots_capacity_chk CHECK (capacity > 0),
    CONSTRAINT experience_slots_booked_chk CHECK (booked_count >= 0 AND booked_count <= capacity),
    CONSTRAINT experience_slots_unique UNIQUE (experience_id, starts_at)
);

CREATE INDEX experience_slots_lookup_idx ON experience_slots (experience_id, starts_at);

CREATE TABLE experience_bookings (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id),
    experience_id UUID NOT NULL REFERENCES experiences (id),
    slot_id UUID NOT NULL REFERENCES experience_slots (id),
    party_size INTEGER NOT NULL,
    status TEXT NOT NULL DEFAULT 'confirmed',
    reference TEXT NOT NULL,
    price_total_minor BIGINT NOT NULL,
    price_currency TEXT NOT NULL,
    charged_minor BIGINT NOT NULL,
    charged_currency TEXT NOT NULL,
    fx_rate TEXT NOT NULL DEFAULT '',
    fx_rate_source TEXT NOT NULL DEFAULT '',
    fx_locked_at TIMESTAMPTZ,
    commission_minor BIGINT NOT NULL DEFAULT 0,
    supplier_payable_minor BIGINT NOT NULL DEFAULT 0,
    hold_group_id TEXT NOT NULL DEFAULT '',
    capture_group_id TEXT NOT NULL DEFAULT '',
    refund_group_id TEXT NOT NULL DEFAULT '',
    refunded_minor BIGINT NOT NULL DEFAULT 0,
    idempotency_key TEXT NOT NULL,
    -- FX exposure note when payable is fixed in USD while charge was in wallet currency.
    fx_risk_bearer TEXT NOT NULL DEFAULT 'supplier_usd_fixed',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT experience_bookings_party_chk CHECK (party_size > 0),
    CONSTRAINT experience_bookings_status_chk CHECK (status IN ('confirmed', 'cancelled', 'fulfilled')),
    CONSTRAINT experience_bookings_reference_unique UNIQUE (reference),
    CONSTRAINT experience_bookings_idempotency_unique UNIQUE (idempotency_key),
    CONSTRAINT experience_bookings_price_currency_chk CHECK (price_currency IN ('UGX', 'USD')),
    CONSTRAINT experience_bookings_charged_currency_chk CHECK (charged_currency IN ('UGX', 'USD'))
);

CREATE INDEX experience_bookings_user_idx ON experience_bookings (user_id, created_at DESC);
CREATE INDEX experience_bookings_status_idx ON experience_bookings (status);
CREATE INDEX experience_bookings_slot_idx ON experience_bookings (slot_id);

CREATE TABLE supplier_payables (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    booking_id UUID NOT NULL REFERENCES experience_bookings (id),
    supplier_id UUID NOT NULL REFERENCES experience_suppliers (id),
    amount_minor BIGINT NOT NULL,
    currency TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'accrued',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT supplier_payables_amount_chk CHECK (amount_minor > 0),
    CONSTRAINT supplier_payables_currency_chk CHECK (currency IN ('UGX', 'USD')),
    CONSTRAINT supplier_payables_status_chk CHECK (status IN ('accrued', 'ready', 'paid')),
    CONSTRAINT supplier_payables_booking_unique UNIQUE (booking_id)
);

CREATE INDEX supplier_payables_status_idx ON supplier_payables (status, supplier_id);
