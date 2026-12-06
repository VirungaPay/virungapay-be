ALTER TABLE fx_rates ADD COLUMN source TEXT NOT NULL DEFAULT 'staff';
ALTER TABLE fx_rates ADD CONSTRAINT fx_rates_source_chk CHECK (source IN ('staff', 'schedule'));
ALTER TABLE fx_rates ALTER COLUMN set_by DROP NOT NULL;
