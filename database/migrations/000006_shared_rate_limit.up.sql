-- Rate limiter bersama untuk beberapa instance aplikasi.
--
-- Limiter lama hanya hidup di memori proses: dengan 2 instance, batas efektif
-- menjadi 2x limit, dan restart menghapus seluruh hitungan. Tabel ini menjadi
-- store bersama agar hitungan tetap satu meski instance bertambah.
--
-- Satu baris per (scope, key) per menit: counter naik atomik lewat
-- INSERT ... ON CONFLICT DO UPDATE, sehingga tidak ada read-then-write race.
CREATE TABLE rate_limit_hits (
    scope       varchar(20) NOT NULL,
    key         varchar(255) NOT NULL,
    window_start timestamptz NOT NULL,
    hits        integer     NOT NULL DEFAULT 0,
    PRIMARY KEY (scope, key, window_start)
);

-- Sweep periodik membuang jendela yang sudah lewat.
CREATE INDEX rate_limit_hits_window_idx ON rate_limit_hits (window_start);
