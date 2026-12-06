-- Admin impact tooling: donation partner payout status, update images.

ALTER TABLE donations
    ADD COLUMN IF NOT EXISTS payout_status TEXT NOT NULL DEFAULT 'pending';

ALTER TABLE donations DROP CONSTRAINT IF EXISTS donations_payout_status_chk;
ALTER TABLE donations ADD CONSTRAINT donations_payout_status_chk
    CHECK (payout_status IN ('pending', 'sent', 'failed'));

ALTER TABLE impact_project_updates
    ADD COLUMN IF NOT EXISTS image_url TEXT NOT NULL DEFAULT '';
