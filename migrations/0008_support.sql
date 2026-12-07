-- Velix Phase 7: support tickets/messages (internal notes never
-- customer-visible), canned responses, announcements/content, and the
-- Phase 7 RBAC catalogue additions. No seeded tickets/macros/content:
-- rows exist only from real customer/CS/admin actions.
BEGIN;

CREATE TABLE support_tickets (
    id              text PRIMARY KEY,
    owner_uid       text NOT NULL,
    subject         text NOT NULL CHECK (char_length(subject) BETWEEN 1 AND 200),
    category        text NOT NULL CHECK (category IN
        ('account','deposit','withdrawal','trading','security','other')),
    status          text NOT NULL CHECK (status IN
        ('open','assigned','waiting_customer','waiting_internal',
         'resolved','closed','reopened')),
    priority        text NOT NULL DEFAULT 'normal' CHECK (priority IN
        ('low','normal','high','urgent')),
    assignee_uid    text NOT NULL DEFAULT '',
    escalated_to    text NOT NULL DEFAULT '' CHECK (escalated_to IN
        ('','admin','finance','security')),
    linked_kind     text NOT NULL DEFAULT '' CHECK (linked_kind IN
        ('','deposit','withdrawal','order')),
    linked_id       text NOT NULL DEFAULT '',
    created_by      text NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    first_reply_at  timestamptz,
    resolved_at     timestamptz,
    closed_at       timestamptz,
    last_message_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((linked_kind = '') = (linked_id = ''))
);
CREATE INDEX support_tickets_owner_idx
    ON support_tickets (owner_uid, last_message_at DESC);
CREATE INDEX support_tickets_queue_idx
    ON support_tickets (status, assignee_uid, last_message_at DESC);
CREATE INDEX support_tickets_escalation_idx
    ON support_tickets (escalated_to) WHERE escalated_to <> '';

CREATE TABLE support_messages (
    id          text PRIMARY KEY,
    ticket_id   text NOT NULL REFERENCES support_tickets(id),
    author_uid  text NOT NULL,
    author_role text NOT NULL CHECK (author_role IN ('customer','cs','admin','system')),
    visibility  text NOT NULL CHECK (visibility IN ('customer','internal')),
    body        text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 8000),
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX support_messages_ticket_idx
    ON support_messages (ticket_id, created_at ASC);

CREATE TABLE support_macros (
    id         text PRIMARY KEY,
    title      text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
    body       text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 8000),
    locale     text NOT NULL DEFAULT 'en',
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE announcements (
    id           text PRIMARY KEY,
    slug         text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9-]{1,80}$'),
    status       text NOT NULL DEFAULT 'draft' CHECK (status IN
        ('draft','published','archived')),
    titles       jsonb NOT NULL DEFAULT '{}'::jsonb,
    bodies       jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by   text NOT NULL,
    published_by text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);
CREATE INDEX announcements_status_idx
    ON announcements (status, created_at DESC);

-- Phase 7 permissions (mirror internal/rbac). CS roles get no financial
-- mutation permission; content.manage is admin-only; macro management is
-- CS-lead only.
INSERT INTO permissions (name) VALUES
    ('content.manage'), ('support.macro.manage'), ('finance.read'),
    ('finance.payout.review'), ('treasury.read')
ON CONFLICT (name) DO NOTHING;

INSERT INTO role_permissions (role, permission) VALUES
    ('platform_owner','content.manage'),
    ('admin_operations','content.manage'),
    ('cs_lead','support.macro.manage'),
    ('finance_operator','finance.read'),
    ('finance_operator','finance.payout.review'),
    ('finance_operator','treasury.read'),
    ('finance_approver','finance.read'),
    ('finance_approver','treasury.read'),
    ('auditor','finance.read'),
    ('auditor','treasury.read')
ON CONFLICT DO NOTHING;

COMMIT;
