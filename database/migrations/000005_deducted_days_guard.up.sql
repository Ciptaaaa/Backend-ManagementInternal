-- Memperketat proteksi cache deducted_days.
--
-- Dua celah yang ditutup:
--   1. Trigger lama hanya memeriksa UPDATE. INSERT bisa mengisi deducted_days
--      sembarang (mis. 0 pada cuti 2 hari) sehingga saldo menjadi terlalu besar.
--   2. bob.tx_token adalah GUC yang bisa di-set sendiri oleh siapa pun yang
--      boleh membuka koneksi, sehingga "token" bukan bukti bahwa penulisan
--      berasal dari service.
--
-- Token tetap dipertahankan sebagai pengaman anti-basi (migrasi manual tidak
-- menulis nilai cache yang salah), bukan sebagai kontrol akses.
CREATE OR REPLACE FUNCTION bob_guard_deducted_days() RETURNS trigger AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.deducted_days <> 0
           AND current_setting('bob.tx_token', true) IS NULL THEN
            RAISE EXCEPTION 'deducted_days awal hanya boleh diisi lewat service';
        END IF;
        RETURN NEW;
    END IF;

    IF NEW.deducted_days IS DISTINCT FROM OLD.deducted_days
       AND current_setting('bob.tx_token', true) IS NULL THEN
        RAISE EXCEPTION 'deducted_days hanya boleh diubah lewat service';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS leave_requests_guard_deducted ON leave_requests;

CREATE TRIGGER leave_requests_guard_deducted
    BEFORE INSERT OR UPDATE ON leave_requests
    FOR EACH ROW EXECUTE FUNCTION bob_guard_deducted_days();

-- Aplikasi hanya boleh mengubah bob.tx_token bila role aplikasi diberi izin
-- eksplisit. Tanpa role aplikasi terpisah (role DB saat ini adalah superuser),
-- REVOKE ini tidak berpengaruh, jadi revisi ini tidak mengklaim lebih.
REVOKE SET ON PARAMETER bob.tx_token FROM PUBLIC;
