-- Skema dasar Fase 1. btree_gist wajib di migration pertama karena
-- constraint EXCLUDE di leave_requests (fase 2) bergantung padanya.
CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE users (
    id                    uuid PRIMARY KEY,
    name                  varchar(100) NOT NULL,
    email                 varchar(150) NOT NULL,
    password_hash         varchar(255) NOT NULL,
    role                  varchar(20)  NOT NULL,
    position              varchar(100),
    department            varchar(100),
    join_date             date,
    is_active             boolean      NOT NULL DEFAULT true,
    must_change_password  boolean      NOT NULL DEFAULT true,
    created_at            timestamptz  NOT NULL DEFAULT now(),
    updated_at            timestamptz  NOT NULL DEFAULT now(),
    deleted_at            timestamptz,
    CONSTRAINT users_role_check CHECK (role IN ('EMPLOYEE', 'ADMIN')),
    CONSTRAINT users_email_lower_check CHECK (email = lower(email))
);

CREATE UNIQUE INDEX users_email_unique ON users (email) WHERE deleted_at IS NULL;
CREATE INDEX users_role_active_idx ON users (role, is_active) WHERE deleted_at IS NULL;

CREATE TABLE refresh_tokens (
    id             uuid PRIMARY KEY,
    user_id        uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash     varchar(64) NOT NULL UNIQUE,
    expires_at     timestamptz NOT NULL,
    revoked_at     timestamptz,
    replaced_by    uuid,
    revoke_reason  varchar(40),
    user_agent     varchar(255) NOT NULL DEFAULT '',
    ip             varchar(45)  NOT NULL DEFAULT '',
    created_at     timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT refresh_tokens_revoke_reason_check CHECK (
        revoke_reason IS NULL OR revoke_reason IN ('ROTATED', 'LOGOUT', 'REUSE_DETECTED', 'USER_DEACTIVATED')
    ),
    CONSTRAINT refresh_tokens_revoked_pair_check CHECK (
        (revoked_at IS NULL AND revoke_reason IS NULL) OR
        (revoked_at IS NOT NULL AND revoke_reason IS NOT NULL)
    )
);

CREATE INDEX refresh_tokens_user_idx ON refresh_tokens (user_id);

CREATE TABLE leave_types (
    id                    uuid PRIMARY KEY,
    code                  varchar(30)  NOT NULL UNIQUE,
    name                  varchar(100) NOT NULL,
    annual_quota_days     integer,
    max_consec_without    integer      NOT NULL,
    max_consec_with       integer,
    attachment_policy     varchar(20)  NOT NULL,
    deduct_policy         varchar(30)  NOT NULL,
    deduct_from_leave_type uuid REFERENCES leave_types (id),
    certificate_grace_day integer      NOT NULL DEFAULT 0,
    backdate_days         integer      NOT NULL DEFAULT 0,
    max_advance_days      integer,
    min_notice_days       integer      NOT NULL DEFAULT 0,
    is_active             boolean      NOT NULL DEFAULT true,
    created_at            timestamptz  NOT NULL DEFAULT now(),
    updated_at            timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT leave_types_attachment_check CHECK (attachment_policy IN ('NONE', 'OPTIONAL')),
    CONSTRAINT leave_types_deduct_check CHECK (deduct_policy IN ('ALWAYS', 'UNLESS_CERTIFICATE')),
    CONSTRAINT leave_types_quota_positive CHECK (annual_quota_days IS NULL OR annual_quota_days > 0),
    CONSTRAINT leave_types_consec_without_positive CHECK (max_consec_without > 0),
    CONSTRAINT leave_types_consec_with_gte CHECK (
        max_consec_with IS NULL OR max_consec_with >= max_consec_without
    ),
    CONSTRAINT leave_types_always_requires_quota CHECK (
        deduct_policy <> 'ALWAYS' OR annual_quota_days IS NOT NULL
    ),
    CONSTRAINT leave_types_grace_non_negative CHECK (certificate_grace_day >= 0),
    CONSTRAINT leave_types_backdate_non_negative CHECK (backdate_days >= 0),
    CONSTRAINT leave_types_notice_non_negative CHECK (min_notice_days >= 0)
);

CREATE TABLE leave_balances (
    id             uuid PRIMARY KEY,
    user_id        uuid    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    leave_type_id  uuid    NOT NULL REFERENCES leave_types (id),
    year           integer NOT NULL,
    total_quota    integer NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT leave_balances_quota_check CHECK (total_quota >= 0),
    CONSTRAINT leave_balances_unique UNIQUE (user_id, leave_type_id, year)
);

CREATE TABLE holidays (
    id             uuid PRIMARY KEY,
    date           date         NOT NULL UNIQUE,
    name           varchar(200) NOT NULL,
    description    text         NOT NULL DEFAULT '',
    holiday_type   varchar(30)  NOT NULL,
    source         varchar(20)  NOT NULL,
    is_active      boolean      NOT NULL DEFAULT true,
    is_overridden  boolean      NOT NULL DEFAULT false,
    override_note  text,
    created_at     timestamptz  NOT NULL DEFAULT now(),
    updated_at     timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT holidays_type_check CHECK (holiday_type IN ('NATIONAL', 'COLLECTIVE_LEAVE')),
    CONSTRAINT holidays_source_check CHECK (source IN ('API', 'MANUAL')),
    CONSTRAINT holidays_override_note_check CHECK (
        (is_overridden = false AND override_note IS NULL) OR (is_overridden = true AND override_note IS NOT NULL)
    )
);

CREATE TABLE audit_logs (
    id           uuid PRIMARY KEY,
    actor_id     uuid REFERENCES users (id),
    action       varchar(60) NOT NULL,
    entity_type  varchar(40),
    entity_id    uuid,
    metadata     jsonb,
    ip           varchar(45) NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX audit_logs_action_idx ON audit_logs (action, created_at DESC);
CREATE INDEX audit_logs_actor_idx ON audit_logs (actor_id, created_at DESC);
CREATE INDEX audit_logs_created_idx ON audit_logs (created_at);
