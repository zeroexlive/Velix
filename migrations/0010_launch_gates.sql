-- Phase 9: launch-gate evidence records. Gates start BLOCKED: this
-- migration seeds no evidence, so every external gate evaluates blocked
-- until approved external evidence is recorded through the maker-checker
-- API. Synthetic/tabletop/internal kinds are labelled and can never
-- satisfy an external gate (enforced in internal/launchgate).
BEGIN;

CREATE TABLE IF NOT EXISTS launch_gate_evidence (
  id TEXT PRIMARY KEY,
  gate_id TEXT NOT NULL CHECK (gate_id IN
    ('independent_security_review','penetration_test',
     'custody_reconciliation_evidence','legal_compliance_approval',
     'funded_testnet_qualification','dr_drill_real_infra',
     'key_ceremony_ops_readiness','written_launch_signoff')),
  registry_version TEXT NOT NULL DEFAULT 'v1',
  kind TEXT NOT NULL CHECK (kind IN ('external','synthetic','tabletop','internal')),
  status TEXT NOT NULL DEFAULT 'pending'
    CHECK (status IN ('pending','approved','rejected')),
  submitted_by TEXT NOT NULL,
  payload JSONB NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS launch_gate_evidence_gate_idx
  ON launch_gate_evidence (gate_id, status);

-- RBAC mirror (internal/rbac is authoritative). CS gets nothing.
INSERT INTO permissions (name) VALUES
  ('launchgate.read'), ('launchgate.evidence.propose'),
  ('launchgate.evidence.approve')
ON CONFLICT (name) DO NOTHING;
INSERT INTO role_permissions (role, permission) VALUES
  ('platform_owner','launchgate.read'),
  ('platform_owner','launchgate.evidence.approve'),
  ('admin_operations','launchgate.read'),
  ('admin_operations','launchgate.evidence.propose'),
  ('security_admin','launchgate.read'),
  ('security_admin','launchgate.evidence.propose'),
  ('security_admin','launchgate.evidence.approve'),
  ('auditor','launchgate.read')
ON CONFLICT DO NOTHING;

COMMIT;
