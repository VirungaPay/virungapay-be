DROP TABLE IF EXISTS supplier_payables;
DROP TABLE IF EXISTS experience_bookings;
DROP TABLE IF EXISTS experience_slots;
DROP TABLE IF EXISTS experiences;
DROP TABLE IF EXISTS experience_suppliers;

ALTER TABLE wallet_movements DROP CONSTRAINT IF EXISTS wallet_movements_kind_chk;
ALTER TABLE wallet_movements ADD CONSTRAINT wallet_movements_kind_chk
    CHECK (kind IN ('collection', 'withdraw', 'p2p', 'conversion', 'tip', 'tip_refund', 'donation'));

ALTER TABLE transactions DROP CONSTRAINT IF EXISTS transactions_kind_chk;
ALTER TABLE transactions ADD CONSTRAINT transactions_kind_chk
    CHECK (kind IN ('collection', 'withdraw', 'p2p', 'conversion', 'tip', 'tip_refund', 'donation'));
