DROP TABLE IF EXISTS tips;
DROP TABLE IF EXISTS tip_groups;
DROP TABLE IF EXISTS tip_limits;
DROP TABLE IF EXISTS price_guide_entries;
DROP TABLE IF EXISTS payees;
DROP TABLE IF EXISTS audit_log;

ALTER TABLE wallet_movements DROP CONSTRAINT IF EXISTS wallet_movements_kind_chk;
ALTER TABLE wallet_movements ADD CONSTRAINT wallet_movements_kind_chk
    CHECK (kind IN ('collection', 'withdraw', 'p2p', 'conversion'));

ALTER TABLE transactions DROP CONSTRAINT IF EXISTS transactions_kind_chk;
ALTER TABLE transactions ADD CONSTRAINT transactions_kind_chk
    CHECK (kind IN ('collection', 'withdraw', 'p2p', 'conversion'));
