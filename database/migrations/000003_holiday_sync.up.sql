CREATE TABLE holidays_sync_log (
    id                  uuid PRIMARY KEY,
    year                integer     NOT NULL,
    status              varchar(20) NOT NULL,
    provider            varchar(40) NOT NULL,
    items_received      integer     NOT NULL DEFAULT 0,
    items_rejected      integer     NOT NULL DEFAULT 0,
    items_upserted      integer     NOT NULL DEFAULT 0,
    error               text,
    needs_recalculation boolean     NOT NULL DEFAULT false,
    created_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT holidays_sync_log_status_check
        CHECK (status IN ('SUCCESS', 'EMPTY', 'FAILED')),
    CONSTRAINT holidays_sync_log_counts_check
        CHECK (items_received >= 0 AND items_rejected >= 0 AND items_upserted >= 0)
);

CREATE INDEX holidays_sync_log_year_idx ON holidays_sync_log (year, created_at DESC);

-- Melacak sumber data tiap baris holidays agar override admin bisa dibedakan
-- dari data hasil sinkronisasi.
ALTER TABLE holidays ADD COLUMN external_id varchar(100);
ALTER TABLE holidays ADD COLUMN last_synced_at timestamptz;
