CREATE TABLE leave_requests (
    id                      uuid PRIMARY KEY,
    user_id                 uuid        NOT NULL REFERENCES users (id),
    leave_type_id           uuid        NOT NULL REFERENCES leave_types (id),
    charged_leave_type_id   uuid        NOT NULL REFERENCES leave_types (id),
    leave_year              integer     NOT NULL,
    start_date              date        NOT NULL,
    end_date                date        NOT NULL,
    total_days              integer     NOT NULL,
    deducted_days           integer     NOT NULL,
    certificate_due_at      timestamptz,
    duplicate_suspected     boolean     NOT NULL DEFAULT false,
    reason                  text        NOT NULL,
    status                  varchar(20) NOT NULL,
    reviewed_by             uuid REFERENCES users (id),
    reviewed_at             timestamptz,
    review_note             text,
    cancelled_at            timestamptz,
    cancel_reason           varchar(40),
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT leave_requests_status_check
        CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED', 'CANCELLED')),
    CONSTRAINT leave_requests_cancel_reason_check
        CHECK (cancel_reason IS NULL OR cancel_reason IN
               ('EMPLOYEE_CANCELLED', 'ADMIN_CANCELLED', 'USER_DEACTIVATED', 'EMPLOYEE_INACTIVE')),
    CONSTRAINT leave_requests_cancel_pair_check
        CHECK ((status = 'CANCELLED' AND cancelled_at IS NOT NULL)
            OR (status <> 'CANCELLED')),
    CONSTRAINT leave_requests_days_check
        CHECK (deducted_days >= 0 AND deducted_days <= total_days AND total_days >= 1),
    CONSTRAINT leave_requests_date_order_check
        CHECK (end_date >= start_date)
);

CREATE INDEX leave_requests_user_status_idx ON leave_requests (user_id, status);
CREATE INDEX leave_requests_balance_idx
    ON leave_requests (user_id, charged_leave_type_id, leave_year, status);
CREATE INDEX leave_requests_range_idx ON leave_requests (start_date, end_date);
CREATE INDEX leave_requests_certificate_idx ON leave_requests (status, certificate_due_at);

-- Pengaman tingkat database: dua pengajuan aktif milik user yang sama tidak
-- boleh beririsan. Service tetap memeriksa agar pesan error jelas.
ALTER TABLE leave_requests ADD CONSTRAINT leave_requests_no_overlap
    EXCLUDE USING gist (
        user_id WITH =,
        daterange(start_date, end_date, '[]') WITH &&
    )
    WHERE (status IN ('PENDING', 'APPROVED'));

CREATE TABLE leave_attachments (
    id                          uuid PRIMARY KEY,
    leave_request_id            uuid         NOT NULL REFERENCES leave_requests (id) ON DELETE CASCADE,
    uploaded_by                 uuid         NOT NULL REFERENCES users (id),
    storage_public_id           varchar(255) NOT NULL,
    resource_type               varchar(20)  NOT NULL,
    original_name               varchar(120) NOT NULL,
    mime_type                   varchar(100) NOT NULL,
    size_bytes                  bigint       NOT NULL,
    width                       integer      NOT NULL,
    height                      integer      NOT NULL,
    sha256                      varchar(64)  NOT NULL,
    review_status               varchar(20)  NOT NULL DEFAULT 'PENDING_REVIEW',
    review_note                 text,
    reviewed_by                 uuid REFERENCES users (id),
    reviewed_at                 timestamptz,
    deleted_at                  timestamptz,
    deleted_by                  uuid REFERENCES users (id),
    replaced_by_attachment_id   uuid,
    created_at                  timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT leave_attachments_review_status_check
        CHECK (review_status IN ('PENDING_REVIEW', 'VALID', 'INVALID')),
    CONSTRAINT leave_attachments_invalid_note_check
        CHECK (review_status <> 'INVALID' OR review_note IS NOT NULL),
    CONSTRAINT leave_attachments_size_check CHECK (size_bytes > 0),
    CONSTRAINT leave_attachments_dimension_check CHECK (width > 0 AND height > 0)
);

-- Satu surat aktif per pengajuan. Mengunggah ulang berarti replace.
CREATE UNIQUE INDEX leave_attachments_one_active
    ON leave_attachments (leave_request_id)
    WHERE deleted_at IS NULL;

CREATE INDEX leave_attachments_sha256_idx ON leave_attachments (sha256);
CREATE INDEX leave_attachments_request_idx ON leave_attachments (leave_request_id);

-- Mencegah nilai cache deducted_days ditulis dari luar service (mis. migrasi
-- data atau SQL manual) sehingga saldo tidak pernah basi.
CREATE OR REPLACE FUNCTION bob_guard_attachment_write() RETURNS trigger AS $$
BEGIN
    IF current_setting('bob.tx_token', true) IS NULL THEN
        RAISE EXCEPTION 'leave_attachments hanya boleh ditulis lewat service (bob.tx_token tidak diset)';
    END IF;
    RETURN COALESCE(NEW, OLD);
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER leave_attachments_guard
    BEFORE INSERT OR UPDATE OR DELETE ON leave_attachments
    FOR EACH ROW EXECUTE FUNCTION bob_guard_attachment_write();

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
