-- Velix Phase 1 remainder: auth tokens, TOTP, recovery codes, email
-- outbox, session CSRF/step-up metadata. Secrets are hashes or AES-GCM
-- ciphertext only; raw tokens/passwords never reach the database.
BEGIN;

ALTER TABLE customer_users
    ADD COLUMN email_verified_at timestamptz,
    ADD COLUMN totp_secret_enc bytea,
    ADD COLUMN totp_pending_enc bytea,
    ADD COLUMN totp_enabled boolean NOT NULL DEFAULT false;
ALTER TABLE staff_users
    ADD COLUMN email_verified_at timestamptz,
    ADD COLUMN totp_secret_enc bytea,
    ADD COLUMN totp_pending_enc bytea,
    ADD COLUMN totp_enabled boolean NOT NULL DEFAULT false;

ALTER TABLE sessions
    ADD COLUMN subject_uid text NOT NULL DEFAULT '',
    ADD COLUMN csrf_hash bytea,
    ADD COLUMN step_up_until timestamptz,
    ADD COLUMN last_seen_at timestamptz;
CREATE INDEX sessions_token_hash_idx ON sessions (token_hash);

CREATE TABLE auth_tokens (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    realm      text NOT NULL CHECK (realm IN ('customer','staff')),
    subject_uid text NOT NULL,
    purpose    text NOT NULL CHECK (purpose IN ('verify_email','password_reset','staff_invite')),
    token_hash bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX auth_tokens_subject_idx ON auth_tokens (realm, subject_uid, purpose);

CREATE TABLE recovery_codes (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    realm      text NOT NULL CHECK (realm IN ('customer','staff')),
    subject_uid text NOT NULL,
    code_hash  bytea NOT NULL,
    used_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (realm, subject_uid, code_hash)
);

-- Outbox records delivery intent only. Raw tokens are never stored here;
-- a configured mailer receives the token in-process at issue time.
CREATE TABLE email_outbox (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    realm       text NOT NULL CHECK (realm IN ('customer','staff')),
    subject_uid text NOT NULL,
    purpose     text NOT NULL,
    status      text NOT NULL DEFAULT 'unavailable'
                CHECK (status IN ('unavailable','queued','sent','failed')),
    created_at  timestamptz NOT NULL DEFAULT now()
);

COMMIT;
