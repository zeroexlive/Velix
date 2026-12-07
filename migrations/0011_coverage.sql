-- Coverage tranche 1: KB, incidents, manual blacklist, verification-case
-- records (KYC undecided), closure requests, SLA policies, quarantined
-- ticket attachments (malware scan unavailable), maker-checker risk
-- policies, internal-transfer records. No fixtures are seeded; launch
-- gates remain BLOCKED and production remains refused in code.
BEGIN;

CREATE TABLE IF NOT EXISTS coverage_records (
  kind TEXT NOT NULL CHECK (kind IN
    ('kb_article','incident','blacklist','verification_case',
     'closure_request','sla_policy','ticket_attachment','risk_policy',
     'internal_transfer')),
  id TEXT NOT NULL,
  owner_uid TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  payload JSONB NOT NULL,
  content BYTEA,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (kind, id)
);
CREATE INDEX IF NOT EXISTS coverage_records_kind_status_idx
  ON coverage_records (kind, status);
CREATE INDEX IF NOT EXISTS coverage_records_owner_idx
  ON coverage_records (kind, owner_uid);

-- RBAC mirror (internal/rbac is authoritative). CS gets knowledge/SLA
-- only; every admin/financial permission stays denied for CS roles.
INSERT INTO permissions (name) VALUES
  ('support.knowledge.read'), ('support.knowledge.manage'),
  ('support.sla.manage'), ('admin.incident.manage'),
  ('admin.blacklist.propose'), ('admin.blacklist.approve'),
  ('admin.verification.read'), ('admin.verification.review'),
  ('admin.monitoring.read'), ('admin.webhooks.read'),
  ('admin.custody.read')
ON CONFLICT (name) DO NOTHING;
INSERT INTO role_permissions (role, permission) VALUES
  ('cs_agent','support.knowledge.read'),
  ('cs_lead','support.knowledge.read'),
  ('cs_lead','support.knowledge.manage'),
  ('cs_lead','support.sla.manage'),
  ('cs_supervisor','support.knowledge.read'),
  ('platform_owner','admin.incident.manage'),
  ('platform_owner','admin.monitoring.read'),
  ('platform_owner','admin.custody.read'),
  ('platform_owner','admin.verification.read'),
  ('admin_operations','admin.incident.manage'),
  ('admin_operations','admin.blacklist.propose'),
  ('admin_operations','admin.verification.read'),
  ('admin_operations','admin.verification.review'),
  ('admin_operations','admin.monitoring.read'),
  ('admin_operations','admin.webhooks.read'),
  ('admin_operations','admin.custody.read'),
  ('finance_operator','admin.webhooks.read'),
  ('finance_operator','admin.custody.read'),
  ('finance_approver','admin.webhooks.read'),
  ('finance_approver','admin.custody.read'),
  ('security_admin','admin.incident.manage'),
  ('security_admin','admin.blacklist.propose'),
  ('security_admin','admin.blacklist.approve'),
  ('security_admin','admin.verification.read'),
  ('security_admin','admin.verification.review'),
  ('security_admin','admin.monitoring.read'),
  ('security_admin','admin.webhooks.read'),
  ('security_admin','admin.custody.read'),
  ('auditor','admin.monitoring.read'),
  ('auditor','admin.webhooks.read'),
  ('auditor','admin.custody.read'),
  ('auditor','admin.verification.read')
ON CONFLICT DO NOTHING;

COMMIT;
