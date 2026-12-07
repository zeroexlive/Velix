-- Phase 8: advanced orders, market-maker controls, gated copy/DCA.
-- Strategies are disabled by default (VELIX_STRATEGIES sandbox only);
-- this migration creates no accounts, balances, programmes or plans.
BEGIN;

-- Advanced order statuses and cancel-all (MM kill switch) commands.
ALTER TABLE orders DROP CONSTRAINT IF EXISTS orders_status_check;
ALTER TABLE orders ADD CONSTRAINT orders_status_check CHECK (status IN
  ('open','partially_filled','filled','canceled','rejected','pending_trigger','expired'));
ALTER TABLE engine_commands DROP CONSTRAINT IF EXISTS engine_commands_kind_check;
ALTER TABLE engine_commands ADD CONSTRAINT engine_commands_kind_check CHECK (kind IN
  ('place','cancel','cancel_all'));

ALTER TABLE orders ADD COLUMN IF NOT EXISTS trigger_ticks BIGINT NOT NULL DEFAULT 0;
ALTER TABLE orders ADD COLUMN IF NOT EXISTS trailing_bps BIGINT NOT NULL DEFAULT 0;
ALTER TABLE orders ADD COLUMN IF NOT EXISTS peak_ticks BIGINT NOT NULL DEFAULT 0;
ALTER TABLE orders ADD COLUMN IF NOT EXISTS oco_group TEXT NOT NULL DEFAULT '';
ALTER TABLE orders ADD COLUMN IF NOT EXISTS display_lots BIGINT NOT NULL DEFAULT 0;
ALTER TABLE orders ADD COLUMN IF NOT EXISTS display_remaining BIGINT NOT NULL DEFAULT 0;
ALTER TABLE orders ADD COLUMN IF NOT EXISTS priority_seq BIGINT NOT NULL DEFAULT 0;
ALTER TABLE orders ADD COLUMN IF NOT EXISTS maker_fee_bps BIGINT NOT NULL DEFAULT 0;
ALTER TABLE orders ADD COLUMN IF NOT EXISTS taker_fee_bps BIGINT NOT NULL DEFAULT 0;
ALTER TABLE orders ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ;
ALTER TABLE orders ADD COLUMN IF NOT EXISTS triggered_at TIMESTAMPTZ;

-- Strategy workflow records (MM programmes, copy leaders/subscriptions/
-- executions, DCA plans/runs, halts). Financial evidence remains in the
-- ledger/trading tables; allocations are isolated vx_ subaccounts.
CREATE TABLE IF NOT EXISTS strategy_records (
  kind TEXT NOT NULL CHECK (kind IN
    ('mm_program','copy_leader','copy_subscription','copy_execution',
     'dca_plan','dca_run','strategy_halt')),
  id TEXT NOT NULL,
  owner_uid TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT '',
  payload JSONB NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (kind, id)
);
CREATE INDEX IF NOT EXISTS strategy_records_owner_idx
  ON strategy_records (kind, owner_uid, status);
-- One copy execution per (subscription, signal); one DCA run per (plan, slot).
CREATE UNIQUE INDEX IF NOT EXISTS copy_execution_unique_idx
  ON strategy_records ((payload->>'subscription_id'), (payload->>'signal_id'))
  WHERE kind = 'copy_execution';
CREATE UNIQUE INDEX IF NOT EXISTS dca_run_unique_idx
  ON strategy_records ((payload->>'plan_id'), (payload->>'scheduled_at_utc'))
  WHERE kind = 'dca_run';

-- RBAC mirror (internal/rbac is authoritative).
INSERT INTO permissions (name) VALUES
  ('strategy.manage'), ('strategy.halt'), ('marketmaker.manage')
ON CONFLICT (name) DO NOTHING;
INSERT INTO role_permissions (role, permission) VALUES
  ('admin_operations','strategy.manage'),
  ('security_admin','strategy.halt'),
  ('listing_admin','marketmaker.manage')
ON CONFLICT DO NOTHING;

COMMIT;
