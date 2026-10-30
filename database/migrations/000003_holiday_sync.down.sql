DROP TABLE IF EXISTS holidays_sync_log;
ALTER TABLE holidays DROP COLUMN IF EXISTS external_id;
ALTER TABLE holidays DROP COLUMN IF EXISTS last_synced_at;
