ALTER TABLE leave_attachments
    DROP COLUMN IF EXISTS purge_reason,
    DROP COLUMN IF EXISTS purged_at;

DROP TABLE IF EXISTS notifications;
