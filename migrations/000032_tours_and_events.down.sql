ALTER TABLE experiences DROP CONSTRAINT IF EXISTS experiences_owner_chk;
ALTER TABLE experiences
    ADD CONSTRAINT experiences_owner_chk
    CHECK (supplier_id IS NOT NULL OR guide_user_id IS NOT NULL);

DROP INDEX IF EXISTS experiences_organisation_idx;
DROP INDEX IF EXISTS experiences_kind_idx;

ALTER TABLE experiences DROP CONSTRAINT IF EXISTS experiences_annual_chk;
ALTER TABLE experiences DROP CONSTRAINT IF EXISTS experiences_schedule_chk;
ALTER TABLE experiences DROP CONSTRAINT IF EXISTS experiences_kind_chk;

ALTER TABLE experiences
    DROP COLUMN IF EXISTS annual_day,
    DROP COLUMN IF EXISTS annual_month,
    DROP COLUMN IF EXISTS organisation_id,
    DROP COLUMN IF EXISTS schedule_type,
    DROP COLUMN IF EXISTS kind;
