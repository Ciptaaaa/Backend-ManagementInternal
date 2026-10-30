-- Menandai tahun hari libur yang sudah dinyatakan siap oleh admin.
-- Diperlukan untuk instalasi tanpa provider (HOLIDAY_PROVIDER=none) atau saat
-- admin memilih mengisi hari libur sepenuhnya manual.
CREATE TABLE holiday_year_readiness (
    year          integer PRIMARY KEY,
    marked_ready  boolean     NOT NULL DEFAULT true,
    note          text,
    marked_by     uuid REFERENCES users (id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
