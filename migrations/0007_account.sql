-- Velix Phase 6: customer API keys (hashed secrets, scoped read/trade),
-- in-app notifications (dedup-keyed, from real events only), notification
-- preferences, own-account login history. Sandbox only; email delivery
-- remains unavailable without a real provider (preference is intent only).
BEGIN;

CREATE TABLE api_keys (
    id           text PRIMARY KEY,
    owner_uid    text NOT NULL,
    name         text NOT NULL,
    prefix       text NOT NULL,
    secret_hash  bytea NOT NULL UNIQUE,
    scopes       text[] NOT NULL DEFAULT '{}',
    ip_allowlist text[] NOT NULL DEFAULT '{}',
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    revoked_at   timestamptz,
    CHECK (scopes <@ ARRAY['read','trade']::text[]),
    CHECK (cardinality(scopes) >= 1)
);
CREATE INDEX api_keys_owner_idx ON api_keys (owner_uid, created_at DESC);

CREATE TABLE notifications (
    id          text PRIMARY KEY,
    owner_uid   text NOT NULL,
    kind        text NOT NULL CHECK (kind IN
        ('order_filled','deposit_credited','withdrawal_state','security',
         'balance_changed')),
    resource_id text NOT NULL DEFAULT '',
    detail      text NOT NULL DEFAULT '',
    dedup_key   text NOT NULL UNIQUE,
    created_at  timestamptz NOT NULL DEFAULT now(),
    read_at     timestamptz
);
CREATE INDEX notifications_owner_idx
    ON notifications (owner_uid, created_at DESC);
CREATE INDEX notifications_unread_idx
    ON notifications (owner_uid) WHERE read_at IS NULL;

CREATE TABLE notification_preferences (
    owner_uid   text PRIMARY KEY,
    trades      boolean NOT NULL DEFAULT true,
    deposits    boolean NOT NULL DEFAULT true,
    withdrawals boolean NOT NULL DEFAULT true,
    security    boolean NOT NULL DEFAULT true,
    email       boolean NOT NULL DEFAULT false,
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE login_events (
    id         text PRIMARY KEY,
    owner_uid  text NOT NULL,
    realm      text NOT NULL CHECK (realm IN ('customer','staff')),
    success    boolean NOT NULL,
    reason     text NOT NULL DEFAULT '',
    ip         text NOT NULL DEFAULT '',
    user_agent text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX login_events_owner_idx
    ON login_events (owner_uid, created_at DESC);

COMMIT;
