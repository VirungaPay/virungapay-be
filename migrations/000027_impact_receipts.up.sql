-- Impact receipts, donations, projects, share links, and outbox.
-- Money stays BIGINT minor units. Receipts are derived from ledger/source data only.
-- TODO(legal): partner registration and tax treatment of donations — MVP labels
-- donation receipts "not a tax receipt".

ALTER TABLE wallet_movements DROP CONSTRAINT IF EXISTS wallet_movements_kind_chk;
ALTER TABLE wallet_movements ADD CONSTRAINT wallet_movements_kind_chk
    CHECK (kind IN ('collection', 'withdraw', 'p2p', 'conversion', 'tip', 'tip_refund', 'donation'));

ALTER TABLE transactions DROP CONSTRAINT IF EXISTS transactions_kind_chk;
ALTER TABLE transactions ADD CONSTRAINT transactions_kind_chk
    CHECK (kind IN ('collection', 'withdraw', 'p2p', 'conversion', 'tip', 'tip_refund', 'donation'));

CREATE TABLE impact_projects (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    partner_org TEXT NOT NULL DEFAULT '',
    region TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'draft',
    image_url TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT impact_projects_status_chk CHECK (status IN ('draft', 'active', 'closed')),
    CONSTRAINT impact_projects_name_chk CHECK (char_length(trim(name)) > 0)
);

CREATE INDEX impact_projects_status_idx ON impact_projects (status);

CREATE TABLE impact_project_updates (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES impact_projects (id) ON DELETE CASCADE,
    title TEXT NOT NULL,
    body TEXT NOT NULL DEFAULT '',
    published_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT impact_project_updates_title_chk CHECK (char_length(trim(title)) > 0)
);

CREATE INDEX impact_project_updates_project_idx ON impact_project_updates (project_id, published_at DESC);

CREATE TABLE donations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id),
    project_id UUID NOT NULL REFERENCES impact_projects (id),
    amount_minor BIGINT NOT NULL,
    currency TEXT NOT NULL,
    is_roundup BOOLEAN NOT NULL DEFAULT FALSE,
    status TEXT NOT NULL DEFAULT 'completed',
    idempotency_key TEXT NOT NULL,
    ledger_group_id TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT donations_amount_chk CHECK (amount_minor > 0),
    CONSTRAINT donations_currency_chk CHECK (currency IN ('UGX', 'USD')),
    CONSTRAINT donations_status_chk CHECK (status IN ('completed', 'failed', 'refunded')),
    CONSTRAINT donations_idempotency_key_unique UNIQUE (idempotency_key)
);

CREATE INDEX donations_user_created_idx ON donations (user_id, created_at DESC);
CREATE INDEX donations_project_created_idx ON donations (project_id, created_at DESC);

CREATE TABLE receipts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id),
    source_type TEXT NOT NULL,
    source_id TEXT NOT NULL,
    reference TEXT NOT NULL,
    currency TEXT NOT NULL,
    total_minor BIGINT NOT NULL,
    issued_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    status TEXT NOT NULL DEFAULT 'issued',
    void_reason TEXT NOT NULL DEFAULT '',
    tax_note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT receipts_source_type_chk CHECK (source_type IN ('tip', 'booking', 'donation')),
    CONSTRAINT receipts_currency_chk CHECK (currency IN ('UGX', 'USD')),
    CONSTRAINT receipts_status_chk CHECK (status IN ('issued', 'void')),
    CONSTRAINT receipts_total_chk CHECK (total_minor > 0),
    CONSTRAINT receipts_reference_unique UNIQUE (reference),
    CONSTRAINT receipts_source_unique UNIQUE (source_type, source_id)
);

CREATE INDEX receipts_user_issued_idx ON receipts (user_id, issued_at DESC);
CREATE INDEX receipts_status_idx ON receipts (status);

CREATE TABLE receipt_lines (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    receipt_id UUID NOT NULL REFERENCES receipts (id) ON DELETE CASCADE,
    recipient_type TEXT NOT NULL,
    recipient_ref TEXT NOT NULL DEFAULT '',
    label TEXT NOT NULL,
    category TEXT NOT NULL,
    amount_minor BIGINT NOT NULL,
    currency TEXT NOT NULL,
    sort_order INTEGER NOT NULL DEFAULT 0,
    CONSTRAINT receipt_lines_recipient_type_chk CHECK (recipient_type IN (
        'individual', 'operator', 'community_project', 'platform_fee', 'partner_fee'
    )),
    CONSTRAINT receipt_lines_category_chk CHECK (category IN (
        'livelihoods', 'conservation', 'community', 'operations'
    )),
    CONSTRAINT receipt_lines_currency_chk CHECK (currency IN ('UGX', 'USD')),
    CONSTRAINT receipt_lines_amount_chk CHECK (amount_minor >= 0),
    CONSTRAINT receipt_lines_label_chk CHECK (char_length(trim(label)) > 0)
);

CREATE INDEX receipt_lines_receipt_idx ON receipt_lines (receipt_id, sort_order);

CREATE TABLE impact_share_links (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id),
    token TEXT NOT NULL,
    scope TEXT NOT NULL DEFAULT 'summary',
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT impact_share_links_token_unique UNIQUE (token),
    CONSTRAINT impact_share_links_scope_chk CHECK (scope IN ('summary'))
);

CREATE INDEX impact_share_links_user_idx ON impact_share_links (user_id, created_at DESC);

-- Transactional outbox for derived receipt generation from domain events.
CREATE TABLE impact_outbox (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    event_type TEXT NOT NULL,
    aggregate_type TEXT NOT NULL,
    aggregate_id TEXT NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    processed_at TIMESTAMPTZ,
    CONSTRAINT impact_outbox_event_aggregate_unique UNIQUE (event_type, aggregate_id)
);

CREATE INDEX impact_outbox_pending_idx ON impact_outbox (created_at)
    WHERE processed_at IS NULL;

-- PLACEHOLDER seed project for local demos.
INSERT INTO impact_projects (name, description, partner_org, region, status, image_url)
VALUES (
    'Bwindi community livelihoods',
    'PLACEHOLDER: fictional community project for local demos.',
    'Demo Partner Org',
    'Bwindi',
    'active',
    ''
);
