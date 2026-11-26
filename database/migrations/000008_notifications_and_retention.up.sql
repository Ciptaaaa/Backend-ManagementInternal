CREATE TABLE notifications (
    id                uuid PRIMARY KEY,
    kind              varchar(40)  NOT NULL,
    recipient_user_id uuid         NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    entity_type       varchar(40)  NOT NULL,
    entity_id         uuid         NOT NULL,
    payload           jsonb        NOT NULL DEFAULT '{}'::jsonb,
    status            varchar(20)  NOT NULL DEFAULT 'PENDING',
    attempts          integer      NOT NULL DEFAULT 0,
    next_attempt_at   timestamptz  NOT NULL DEFAULT now(),
    last_error        text,
    sent_at           timestamptz,
    created_at        timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT notifications_status_check
        CHECK (status IN ('PENDING', 'SENT', 'FAILED'))
);

CREATE INDEX notifications_pending_due_idx ON notifications (status, next_attempt_at);
CREATE INDEX notifications_recipient_idx ON notifications (recipient_user_id, created_at DESC);

ALTER TABLE leave_attachments
    ADD COLUMN purged_at    timestamptz,
    ADD COLUMN purge_reason varchar(40);
