-- Velix Phase 1: identity realms, RBAC catalogue, sessions, audit.
-- PostgreSQL. No sample/business data; role/permission rows are the
-- system catalogue from internal/rbac. Customer and staff identities are
-- separate tables/realms by design. Money tables arrive in Phase 2.
BEGIN;

CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE customer_users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    uid           text NOT NULL UNIQUE CHECK (uid LIKE 'vx\_%' AND uid NOT LIKE '%@%'),
    email         text NOT NULL UNIQUE,
    password_hash text,               -- Argon2id, set by auth flow (later)
    locale        text NOT NULL DEFAULT 'en'
                  CHECK (locale IN ('en','fa','zh-CN','ar','tr','ru','de','vi','ja')),
    status        text NOT NULL DEFAULT 'pending_verification'
                  CHECK (status IN ('pending_verification','active','restricted','closed')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE staff_users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    uid           text NOT NULL UNIQUE CHECK (uid LIKE 'vx\_%' AND uid NOT LIKE '%@%'),
    email         text NOT NULL UNIQUE,
    password_hash text,
    locale        text NOT NULL DEFAULT 'en'
                  CHECK (locale IN ('en','fa','zh-CN','ar','tr','ru','de','vi','ja')),
    mfa_required  boolean NOT NULL DEFAULT true,
    status        text NOT NULL DEFAULT 'provisioned'
                  CHECK (status IN ('provisioned','active','suspended','disabled')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE roles (
    name  text PRIMARY KEY,
    realm text NOT NULL CHECK (realm IN ('customer','staff','service'))
);

CREATE TABLE permissions (
    name text PRIMARY KEY
);

CREATE TABLE role_permissions (
    role       text NOT NULL REFERENCES roles(name),
    permission text NOT NULL REFERENCES permissions(name),
    PRIMARY KEY (role, permission)
);

CREATE TABLE staff_roles (
    staff_id uuid NOT NULL REFERENCES staff_users(id),
    role     text NOT NULL REFERENCES roles(name),
    granted_by uuid REFERENCES staff_users(id),
    granted_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (staff_id, role)
);

-- Sessions store only a hash of the opaque token; cookies are
-- HttpOnly/Secure/SameSite at the HTTP layer (later auth phase).
CREATE TABLE sessions (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    realm        text NOT NULL CHECK (realm IN ('customer','staff')),
    subject_id   uuid NOT NULL,
    token_hash   bytea NOT NULL UNIQUE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    revoked_at   timestamptz,
    CHECK (expires_at > created_at)
);
CREATE INDEX sessions_subject_idx ON sessions (realm, subject_id);

CREATE TABLE audit_events (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_realm text NOT NULL CHECK (actor_realm IN ('customer','staff','service','system')),
    actor_id    text NOT NULL,
    action      text NOT NULL,
    resource    text NOT NULL,
    request_id  text,
    reason      text,
    before_redacted jsonb,
    after_redacted  jsonb,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_events_actor_idx ON audit_events (actor_realm, actor_id, created_at);
CREATE INDEX audit_events_resource_idx ON audit_events (resource, created_at);

-- Audit is append-only.
CREATE FUNCTION audit_events_immutable() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'audit_events is append-only';
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER audit_events_no_update BEFORE UPDATE OR DELETE ON audit_events
    FOR EACH ROW EXECUTE FUNCTION audit_events_immutable();

INSERT INTO roles (name, realm) VALUES
    ('customer','customer'), ('cs_agent','staff'), ('cs_lead','staff'),
    ('cs_supervisor','staff'), ('platform_owner','staff'),
    ('admin_operations','staff'), ('finance_operator','staff'),
    ('finance_approver','staff'), ('security_admin','staff'),
    ('listing_admin','staff'), ('auditor','staff');

INSERT INTO permissions (name) VALUES
    ('customer.trade.own'), ('customer.wallet.own'), ('customer.ticket.own'),
    ('customer.profile.own'), ('support.case.read'), ('support.ticket.reply'),
    ('support.escalate'), ('support.freeze.request'), ('admin.user.read'),
    ('finance.journal.propose'), ('finance.journal.approve'),
    ('finance.payout.approve'), ('policy.propose'), ('policy.approve'),
    ('market.list'), ('market.pause.emergency'), ('staff.provision'),
    ('admin.user.restrict.propose'), ('admin.user.restrict.approve'),
    ('emergency.halt'), ('emergency.resume.approve'), ('audit.read'),
    ('audit.export'), ('balance.direct_update'), ('secrets.reveal'),
    ('custody.sign');

-- Mappings mirror internal/rbac. balance.direct_update, secrets.reveal and
-- custody.sign are intentionally granted to no role.
INSERT INTO role_permissions (role, permission) VALUES
    ('customer','customer.trade.own'), ('customer','customer.wallet.own'),
    ('customer','customer.ticket.own'), ('customer','customer.profile.own'),
    ('cs_agent','support.case.read'), ('cs_agent','support.ticket.reply'),
    ('cs_agent','support.escalate'), ('cs_agent','support.freeze.request'),
    ('cs_lead','support.case.read'), ('cs_lead','support.ticket.reply'),
    ('cs_lead','support.escalate'), ('cs_lead','support.freeze.request'),
    ('cs_supervisor','support.case.read'),
    ('platform_owner','admin.user.read'), ('platform_owner','staff.provision'),
    ('platform_owner','policy.propose'), ('platform_owner','audit.read'),
    ('admin_operations','admin.user.read'), ('admin_operations','support.case.read'),
    ('admin_operations','policy.propose'), ('admin_operations','admin.user.restrict.propose'),
    ('finance_operator','admin.user.read'), ('finance_operator','finance.journal.propose'),
    ('finance_operator','policy.propose'),
    ('finance_approver','admin.user.read'), ('finance_approver','finance.journal.approve'),
    ('finance_approver','finance.payout.approve'), ('finance_approver','audit.read'),
    ('security_admin','admin.user.read'), ('security_admin','policy.approve'),
    ('security_admin','admin.user.restrict.approve'),
    ('security_admin','market.pause.emergency'), ('security_admin','emergency.halt'),
    ('security_admin','emergency.resume.approve'), ('security_admin','audit.read'),
    ('listing_admin','admin.user.read'), ('listing_admin','market.list'),
    ('auditor','admin.user.read'), ('auditor','audit.read'),
    ('auditor','audit.export');

COMMIT;
