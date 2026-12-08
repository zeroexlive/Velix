-- Velix V21: market.create permission (admin market creation).
--
-- POST /staff/v1/admin/markets creates a market in DISABLED status
-- only; enabling stays operator sandbox config (VELIX_SANDBOX_MARKETS),
-- never an admin click. The permission is granted to listing_admin
-- only, mirroring internal/rbac (which is authoritative). No rows are
-- seeded or moved here; no market is created by this migration.
BEGIN;

-- RBAC mirror (internal/rbac is authoritative).
INSERT INTO permissions (name) VALUES
  ('market.create')
ON CONFLICT (name) DO NOTHING;
INSERT INTO role_permissions (role, permission) VALUES
  ('listing_admin','market.create')
ON CONFLICT DO NOTHING;

COMMIT;
