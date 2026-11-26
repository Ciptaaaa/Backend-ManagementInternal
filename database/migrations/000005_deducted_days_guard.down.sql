DROP TRIGGER IF EXISTS leave_requests_guard_deducted ON leave_requests;

CREATE OR REPLACE FUNCTION bob_guard_deducted_days() RETURNS trigger AS $$
BEGIN
    IF NEW.deducted_days <> OLD.deducted_days
       AND current_setting('bob.tx_token', true) IS NULL THEN
        RAISE EXCEPTION 'deducted_days hanya boleh diubah lewat service';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER leave_requests_guard_deducted
    BEFORE UPDATE ON leave_requests
    FOR EACH ROW EXECUTE FUNCTION bob_guard_deducted_days();
