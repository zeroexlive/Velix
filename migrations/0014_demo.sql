-- Isolated demo trading: demo ledger + demo matching engine live in a
-- separate `demo` schema with the same table shapes as the public
-- ledger/trading tables. The API reaches them only through a pool whose
-- search_path is demo,public, so demo journals/orders/trades can never
-- appear in real trial balances, volume, referral commission or copy
-- stats. Demo balances are synthetic, never withdrawable/transferable/
-- convertible. Launch gates remain BLOCKED; production refused in code.
BEGIN;

CREATE TABLE demo_accounts (
    id               text PRIMARY KEY,
    owner_uid        text NOT NULL DEFAULT '',
    guest_token_hash text NOT NULL DEFAULT '',
    generation       bigint NOT NULL DEFAULT 1 CHECK (generation >= 1),
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL
);
CREATE UNIQUE INDEX demo_accounts_owner_idx
    ON demo_accounts (owner_uid) WHERE owner_uid <> '';
CREATE UNIQUE INDEX demo_accounts_guest_idx
    ON demo_accounts (guest_token_hash) WHERE guest_token_hash <> '';

CREATE SCHEMA demo;

-- Same shapes as public (indexes/checks/defaults copied; foreign keys
-- intentionally not copied so demo rows can never reference real rows).
CREATE TABLE demo.ledger_accounts    (LIKE public.ledger_accounts    INCLUDING ALL);
CREATE TABLE demo.ledger_balances    (LIKE public.ledger_balances    INCLUDING ALL);
CREATE TABLE demo.journals           (LIKE public.journals           INCLUDING ALL);
CREATE TABLE demo.journal_lines      (LIKE public.journal_lines      INCLUDING ALL);
CREATE TABLE demo.idempotency_records(LIKE public.idempotency_records INCLUDING ALL);
CREATE TABLE demo.holds              (LIKE public.holds              INCLUDING ALL);
CREATE TABLE demo.adjustments        (LIKE public.adjustments        INCLUDING ALL);
CREATE TABLE demo.outbox_events      (LIKE public.outbox_events      INCLUDING ALL);
CREATE TABLE demo.inbox_events       (LIKE public.inbox_events       INCLUDING ALL);
CREATE TABLE demo.inbox_quarantine   (LIKE public.inbox_quarantine   INCLUDING ALL);
CREATE TABLE demo.markets            (LIKE public.markets            INCLUDING ALL);
CREATE TABLE demo.engine_writers     (LIKE public.engine_writers     INCLUDING ALL);
CREATE TABLE demo.engine_commands    (LIKE public.engine_commands    INCLUDING ALL);
CREATE TABLE demo.orders             (LIKE public.orders             INCLUDING ALL);
CREATE TABLE demo.trades             (LIKE public.trades             INCLUDING ALL);
CREATE TABLE demo.engine_snapshots   (LIKE public.engine_snapshots   INCLUDING ALL);
CREATE TABLE demo.market_data_events (LIKE public.market_data_events INCLUDING ALL);

-- Demo market definitions mirror the real registry; enabling is a
-- demo-namespace service configuration, never a real-market enable.
INSERT INTO demo.markets SELECT * FROM public.markets
ON CONFLICT (symbol) DO NOTHING;

-- Balanced/append-only journal enforcement inside the demo schema too
-- (functions resolve journal_lines via the demo pool search_path).
CREATE CONSTRAINT TRIGGER journal_lines_balanced
    AFTER INSERT ON demo.journal_lines
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION public.journal_balanced_check();
CREATE TRIGGER journals_no_update BEFORE UPDATE OR DELETE ON demo.journals
    FOR EACH ROW EXECUTE FUNCTION public.ledger_immutable();
CREATE TRIGGER journal_lines_no_update BEFORE UPDATE OR DELETE ON demo.journal_lines
    FOR EACH ROW EXECUTE FUNCTION public.ledger_immutable();

COMMIT;
