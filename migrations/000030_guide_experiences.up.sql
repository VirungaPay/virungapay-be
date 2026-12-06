-- Guide-owned experiences: local-currency listings (UGX first; RWF/KES allow-listed).
-- Supplier remains optional for legacy/admin-curated rows.

ALTER TABLE experiences
    ALTER COLUMN supplier_id DROP NOT NULL;

ALTER TABLE experiences
    ADD COLUMN IF NOT EXISTS guide_user_id UUID REFERENCES users (id);

CREATE INDEX IF NOT EXISTS experiences_guide_user_idx ON experiences (guide_user_id)
    WHERE guide_user_id IS NOT NULL;

ALTER TABLE experiences DROP CONSTRAINT IF EXISTS experiences_owner_chk;
ALTER TABLE experiences
    ADD CONSTRAINT experiences_owner_chk
    CHECK (supplier_id IS NOT NULL OR guide_user_id IS NOT NULL);

ALTER TABLE experiences DROP CONSTRAINT IF EXISTS experiences_currency_chk;
ALTER TABLE experiences
    ADD CONSTRAINT experiences_currency_chk
    CHECK (price_currency IN ('UGX', 'USD', 'RWF', 'KES'));

ALTER TABLE experience_bookings DROP CONSTRAINT IF EXISTS experience_bookings_price_currency_chk;
ALTER TABLE experience_bookings
    ADD CONSTRAINT experience_bookings_price_currency_chk
    CHECK (price_currency IN ('UGX', 'USD', 'RWF', 'KES'));

ALTER TABLE experience_bookings DROP CONSTRAINT IF EXISTS experience_bookings_charged_currency_chk;
ALTER TABLE experience_bookings
    ADD CONSTRAINT experience_bookings_charged_currency_chk
    CHECK (charged_currency IN ('UGX', 'USD', 'RWF', 'KES'));

ALTER TABLE supplier_payables
    ALTER COLUMN supplier_id DROP NOT NULL;

ALTER TABLE supplier_payables
    ADD COLUMN IF NOT EXISTS payee_user_id UUID REFERENCES users (id);

CREATE INDEX IF NOT EXISTS supplier_payables_payee_idx ON supplier_payables (payee_user_id)
    WHERE payee_user_id IS NOT NULL;

ALTER TABLE supplier_payables DROP CONSTRAINT IF EXISTS supplier_payables_payee_chk;
ALTER TABLE supplier_payables
    ADD CONSTRAINT supplier_payables_payee_chk
    CHECK (supplier_id IS NOT NULL OR payee_user_id IS NOT NULL);

ALTER TABLE supplier_payables DROP CONSTRAINT IF EXISTS supplier_payables_currency_chk;
ALTER TABLE supplier_payables
    ADD CONSTRAINT supplier_payables_currency_chk
    CHECK (currency IN ('UGX', 'USD', 'RWF', 'KES'));

ALTER TABLE experience_suppliers DROP CONSTRAINT IF EXISTS experience_suppliers_currency_chk;
ALTER TABLE experience_suppliers
    ADD CONSTRAINT experience_suppliers_currency_chk
    CHECK (payout_currency IN ('UGX', 'USD', 'RWF', 'KES'));
