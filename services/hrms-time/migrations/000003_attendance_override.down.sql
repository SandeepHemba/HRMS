DROP TABLE IF EXISTS att_daily_history;
DROP FUNCTION IF EXISTS att_daily_history_immutable();
DROP INDEX IF EXISTS att_daily_manual_idx;
ALTER TABLE att_daily
    DROP CONSTRAINT IF EXISTS att_daily_manual_verified_ck,
    DROP COLUMN IF EXISTS client_reference,
    DROP COLUMN IF EXISTS verification_note,
    DROP COLUMN IF EXISTS verified_at,
    DROP COLUMN IF EXISTS verified_by,
    DROP COLUMN IF EXISTS source;
DROP TYPE IF EXISTS att_source;
-- NOTE: the 'WEEK_OFF' value added to att_day_status cannot be dropped in PostgreSQL; it is harmless when unused.
