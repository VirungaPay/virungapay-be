ALTER TABLE impact_project_updates DROP COLUMN IF EXISTS image_url;
ALTER TABLE donations DROP CONSTRAINT IF EXISTS donations_payout_status_chk;
ALTER TABLE donations DROP COLUMN IF EXISTS payout_status;