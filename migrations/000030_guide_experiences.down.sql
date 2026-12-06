ALTER TABLE experience_suppliers DROP CONSTRAINT IF EXISTS experience_suppliers_currency_chk;
ALTER TABLE experience_suppliers
    ADD CONSTRAINT experience_suppliers_currency_chk
    CHECK (payout_currency IN ('UGX', 'USD'));

ALTER TABLE supplier_payables DROP CONSTRAINT IF EXISTS supplier_payables_currency_chk;
ALTER TABLE supplier_payables
    ADD CONSTRAINT supplier_payables_currency_chk
    CHECK (currency IN ('UGX', 'USD'));

ALTER TABLE supplier_payables DROP CONSTRAINT IF EXISTS supplier_payables_payee_chk;
DROP INDEX IF EXISTS supplier_payables_payee_idx;
ALTER TABLE supplier_payables DROP COLUMN IF EXISTS payee_user_id;

-- Restore NOT NULL only when no nulls remain (dev/test). Production down is best-effort.
UPDATE supplier_payables SET supplier_id = (
    SELECT e.supplier_id FROM experience_bookings b
    JOIN experiences e ON e.id = b.experience_id
    WHERE b.id = supplier_payables.booking_id
    LIMIT 1
) WHERE supplier_id IS NULL;

ALTER TABLE supplier_payables ALTER COLUMN supplier_id SET NOT NULL;

ALTER TABLE experience_bookings DROP CONSTRAINT IF EXISTS experience_bookings_charged_currency_chk;
ALTER TABLE experience_bookings
    ADD CONSTRAINT experience_bookings_charged_currency_chk
    CHECK (charged_currency IN ('UGX', 'USD'));

ALTER TABLE experience_bookings DROP CONSTRAINT IF EXISTS experience_bookings_price_currency_chk;
ALTER TABLE experience_bookings
    ADD CONSTRAINT experience_bookings_price_currency_chk
    CHECK (price_currency IN ('UGX', 'USD'));

ALTER TABLE experiences DROP CONSTRAINT IF EXISTS experiences_currency_chk;
ALTER TABLE experiences
    ADD CONSTRAINT experiences_currency_chk
    CHECK (price_currency IN ('UGX', 'USD'));

ALTER TABLE experiences DROP CONSTRAINT IF EXISTS experiences_owner_chk;
DROP INDEX IF EXISTS experiences_guide_user_idx;
ALTER TABLE experiences DROP COLUMN IF EXISTS guide_user_id;

UPDATE experiences SET supplier_id = (
    SELECT id FROM experience_suppliers LIMIT 1
) WHERE supplier_id IS NULL;

ALTER TABLE experiences ALTER COLUMN supplier_id SET NOT NULL;
