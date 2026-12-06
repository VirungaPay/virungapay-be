DROP TABLE IF EXISTS impact_outbox;
DROP TABLE IF EXISTS impact_share_links;
DROP TABLE IF EXISTS receipt_lines;
DROP TABLE IF EXISTS receipts;
DROP TABLE IF EXISTS donations;
DROP TABLE IF EXISTS impact_project_updates;
DROP TABLE IF EXISTS impact_projects;

ALTER TABLE wallet_movements DROP CONSTRAINT IF EXISTS wallet_movements_kind_chk;
ALTER TABLE wallet_movements ADD CONSTRAINT wallet_movements_kind_chk
    CHECK (kind IN ('collection', 'withdraw', 'p2p', 'conversion', 'tip', 'tip_refund'));

ALTER TABLE transactions DROP CONSTRAINT IF EXISTS transactions_kind_chk;
ALTER TABLE transactions ADD CONSTRAINT transactions_kind_chk
    CHECK (kind IN ('collection', 'withdraw', 'p2p', 'conversion', 'tip', 'tip_refund'));
