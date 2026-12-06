DELETE FROM fx_rates WHERE set_by IS NULL;
ALTER TABLE fx_rates DROP CONSTRAINT fx_rates_source_chk;
ALTER TABLE fx_rates DROP COLUMN source;
ALTER TABLE fx_rates ALTER COLUMN set_by SET NOT NULL;
