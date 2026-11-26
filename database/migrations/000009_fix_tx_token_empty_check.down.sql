CREATE OR REPLACE FUNCTION bob_guard_attachment_write() RETURNS trigger AS $$
BEGIN
    IF current_setting('bob.tx_token', true) IS NULL THEN
        RAISE EXCEPTION 'leave_attachments hanya boleh ditulis lewat service (bob.tx_token tidak diset)';
    END IF;
    RETURN COALESCE(NEW, OLD);
END;
$$ LANGUAGE plpgsql;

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
