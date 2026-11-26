CREATE TABLE reimbursement_categories (
    id          uuid PRIMARY KEY,
    code        varchar(30)  NOT NULL UNIQUE,
    name        varchar(100) NOT NULL,
    max_amount  bigint,
    is_active   boolean      NOT NULL DEFAULT true,
    created_at  timestamptz  NOT NULL DEFAULT now(),
    updated_at  timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT reimbursement_categories_max_amount_check
        CHECK (max_amount IS NULL OR max_amount > 0)
);

CREATE TABLE reimbursements (
    id                  uuid PRIMARY KEY,
    user_id             uuid        NOT NULL REFERENCES users (id),
    category_id         uuid        NOT NULL REFERENCES reimbursement_categories (id),
    title               varchar(150) NOT NULL,
    description         text,
    amount              bigint      NOT NULL,
    approved_amount     bigint,
    expense_date        date        NOT NULL,
    status              varchar(20) NOT NULL,
    duplicate_suspected boolean     NOT NULL DEFAULT false,
    reviewed_by         uuid REFERENCES users (id),
    reviewed_at         timestamptz,
    review_note         text,
    paid_by             uuid REFERENCES users (id),
    paid_at             timestamptz,
    payment_note        text,
    cancelled_at        timestamptz,
    cancel_reason       varchar(40),
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT reimbursements_amount_check
        CHECK (amount > 0),
    CONSTRAINT reimbursements_approved_amount_check
        CHECK (approved_amount IS NULL OR (approved_amount >= 1 AND approved_amount <= amount)),
    CONSTRAINT reimbursements_status_check
        CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED', 'CANCELLED', 'PAID')),
    CONSTRAINT reimbursements_approved_required_check
        CHECK (status NOT IN ('APPROVED', 'PAID') OR approved_amount IS NOT NULL),
    CONSTRAINT reimbursements_paid_fields_check
        CHECK (status <> 'PAID' OR (paid_at IS NOT NULL AND paid_by IS NOT NULL)),
    CONSTRAINT reimbursements_paid_after_review_check
        CHECK (status <> 'PAID' OR paid_at >= reviewed_at),
    CONSTRAINT reimbursements_cancel_reason_check
        CHECK (cancel_reason IS NULL OR cancel_reason IN
               ('EMPLOYEE_CANCELLED', 'ADMIN_CANCELLED', 'USER_DEACTIVATED', 'EMPLOYEE_INACTIVE')),
    CONSTRAINT reimbursements_cancel_pair_check
        CHECK ((status = 'CANCELLED' AND cancelled_at IS NOT NULL) OR (status <> 'CANCELLED'))
);

CREATE INDEX reimbursements_user_status_idx ON reimbursements (user_id, status);
CREATE INDEX reimbursements_status_expense_idx ON reimbursements (status, expense_date);
CREATE INDEX reimbursements_category_idx ON reimbursements (category_id);
CREATE INDEX reimbursements_expense_date_idx ON reimbursements (expense_date);

CREATE TABLE reimbursement_attachments (
    id                  uuid PRIMARY KEY,
    reimbursement_id    uuid         NOT NULL REFERENCES reimbursements (id) ON DELETE CASCADE,
    uploaded_by         uuid         NOT NULL REFERENCES users (id),
    storage_public_id   varchar(255) NOT NULL,
    resource_type       varchar(20)  NOT NULL,
    original_name       varchar(120) NOT NULL,
    mime_type           varchar(100) NOT NULL,
    size_bytes          bigint       NOT NULL,
    width               integer      NOT NULL,
    height              integer      NOT NULL,
    sha256              varchar(64)  NOT NULL,
    created_at          timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT reimbursement_attachments_size_check CHECK (size_bytes > 0),
    CONSTRAINT reimbursement_attachments_dimension_check CHECK (width > 0 AND height > 0)
);

CREATE INDEX reimbursement_attachments_req_idx ON reimbursement_attachments (reimbursement_id);
CREATE INDEX reimbursement_attachments_sha256_idx ON reimbursement_attachments (sha256);
