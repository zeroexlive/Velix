-- Referral/affiliate: codes, immutable signup attribution, affiliate
-- applications, versioned commission policy (default disabled, rate 0;
-- no policy row is seeded), commission accrual from actual fee ledger
-- entries, maker-checker payouts from fee income, abuse-event log.
-- Launch gates remain BLOCKED; no economics are seeded.
BEGIN;

CREATE TABLE IF NOT EXISTS referral_records (
  kind TEXT NOT NULL CHECK (kind IN
    ('code','attribution','affiliate_application','commission_policy',
     'commission','payout','abuse_event')),
  id TEXT NOT NULL,
  owner_uid TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  payload JSONB NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (kind, id)
);
CREATE INDEX IF NOT EXISTS referral_records_kind_status_idx
  ON referral_records (kind, status);
CREATE INDEX IF NOT EXISTS referral_records_owner_idx
  ON referral_records (kind, owner_uid);
-- One code per customer, one attribution per referee (id = owner uid
-- for both kinds in the service layer; these indexes backstop it).
CREATE UNIQUE INDEX IF NOT EXISTS referral_code_owner_uidx
  ON referral_records (owner_uid) WHERE kind = 'code';
CREATE UNIQUE INDEX IF NOT EXISTS referral_attribution_owner_uidx
  ON referral_records (owner_uid) WHERE kind = 'attribution';
-- Referral codes are globally unique.
CREATE UNIQUE INDEX IF NOT EXISTS referral_code_value_uidx
  ON referral_records ((payload->>'code')) WHERE kind = 'code';

-- RBAC mirror (internal/rbac is authoritative). CS gets redacted
-- referral counts only; growth/policy/payout stay denied for CS roles.
INSERT INTO permissions (name) VALUES
  ('support.referral.read'), ('admin.growth.read'),
  ('admin.growth.policy.propose'), ('admin.growth.policy.approve'),
  ('admin.growth.affiliate.review')
ON CONFLICT (name) DO NOTHING;
INSERT INTO role_permissions (role, permission) VALUES
  ('cs_agent','support.referral.read'),
  ('cs_lead','support.referral.read'),
  ('cs_supervisor','support.referral.read'),
  ('platform_owner','admin.growth.read'),
  ('platform_owner','admin.growth.policy.propose'),
  ('platform_owner','admin.growth.policy.approve'),
  ('platform_owner','admin.growth.affiliate.review'),
  ('admin_operations','admin.growth.read'),
  ('admin_operations','admin.growth.policy.propose'),
  ('admin_operations','admin.growth.affiliate.review'),
  ('finance_operator','admin.growth.read'),
  ('finance_operator','admin.growth.policy.propose'),
  ('finance_approver','admin.growth.read'),
  ('finance_approver','admin.growth.policy.approve'),
  ('security_admin','admin.growth.read'),
  ('security_admin','admin.growth.policy.approve'),
  ('auditor','admin.growth.read')
ON CONFLICT DO NOTHING;

COMMIT;
