-- Tours and events: kind + schedule on experiences; businesses (organisations) can own listings.

ALTER TABLE experiences
    ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'tour',
    ADD COLUMN IF NOT EXISTS schedule_type TEXT NOT NULL DEFAULT 'slot_based',
    ADD COLUMN IF NOT EXISTS organisation_id UUID REFERENCES organisations (id),
    ADD COLUMN IF NOT EXISTS annual_month INTEGER,
    ADD COLUMN IF NOT EXISTS annual_day INTEGER;

ALTER TABLE experiences DROP CONSTRAINT IF EXISTS experiences_kind_chk;
ALTER TABLE experiences
    ADD CONSTRAINT experiences_kind_chk CHECK (kind IN ('tour', 'event'));

ALTER TABLE experiences DROP CONSTRAINT IF EXISTS experiences_schedule_chk;
ALTER TABLE experiences
    ADD CONSTRAINT experiences_schedule_chk CHECK (schedule_type IN ('slot_based', 'one_time', 'annual'));

ALTER TABLE experiences DROP CONSTRAINT IF EXISTS experiences_annual_chk;
ALTER TABLE experiences
    ADD CONSTRAINT experiences_annual_chk CHECK (
        (schedule_type <> 'annual')
        OR (
            annual_month IS NOT NULL AND annual_day IS NOT NULL
            AND annual_month BETWEEN 1 AND 12
            AND annual_day BETWEEN 1 AND 31
        )
    );

CREATE INDEX IF NOT EXISTS experiences_kind_idx ON experiences (kind, status);
CREATE INDEX IF NOT EXISTS experiences_organisation_idx ON experiences (organisation_id)
    WHERE organisation_id IS NOT NULL;

ALTER TABLE experiences DROP CONSTRAINT IF EXISTS experiences_owner_chk;
ALTER TABLE experiences
    ADD CONSTRAINT experiences_owner_chk
    CHECK (supplier_id IS NOT NULL OR guide_user_id IS NOT NULL OR organisation_id IS NOT NULL);
