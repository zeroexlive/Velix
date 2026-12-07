# Velix operations runbooks (Phase 8)

Sandbox/testnet only. `trade_ready=false`; markets/deposits/withdrawals/
strategies disabled by default. Nothing here authorizes real funds,
mainnet signing or public launch — those need the Phase 9 external gates
(independent security review, legal/compliance, written sign-off).

Status: `GET /api/v1/public/status`, `GET /readyz`, `GET /metrics`
(Prometheus text, bounded cardinality, no account labels).

## Market halt / resume

1. Security admin: `POST /staff/v1/admin/markets/{symbol}/halt`
   (step-up, audited). Resting orders stay; no new orders/triggers.
2. Announce via admin content if customer-visible.
3. Resume only to the configured status:
   `POST /staff/v1/admin/markets/{symbol}/resume` (emergency-resume
   approver, step-up). A halt never enables a disabled market.

## Strategy halt / MM kill switch

- Halt new copy/DCA dispatch: `POST /staff/v1/admin/strategies/halt`
  `{scope: global|copy|dca, reason}` (strategy.halt, step-up, audited).
  Existing child orders and allocations are untouched; followers/owners
  can still pause/stop and recover balances.
- Resume: `POST /staff/v1/admin/strategies/resume` (same permission +
  step-up; record the incident reference in the audit trail).
- MM kill switch: MM account `POST /api/v1/market-maker/programme/kill-switch`
  or admin `POST /staff/v1/admin/market-maker/programmes/{id}/kill-switch`
  — cancels all programme orders (durable `cancel_all` command), clears
  the fee tier, marks the programme killed. Re-enrolment is a new
  versioned programme, never an un-kill.

## Incident response

1. Classify (matching, ledger, custody/webhook, auth, strategy).
2. Halt the narrowest scope first (market → strategy → withdrawals via
   config restart). Preserve command log, audit log and metrics.
3. Never edit balances directly (`balance.direct_update` is never
   granted); corrections are maker-checker adjustments/reversals.
4. Communicate honest state: disabled/halted/unknown, never estimated.
5. Post-incident: replay the engine command log in a sandbox clone and
   compare book/trades/balances before resuming.

## Reconciliation break

1. Three-way reconciliation reports `unknown` without custody totals —
   that is fail-closed, not a break to "fix" by adjusting.
2. On a real break: freeze withdrawals (config), snapshot ledger trial
   balance + custody totals, identify the journal/inbox item, resolve
   via reversal/adjustment with maker-checker. No auto-adjustment.
3. Webhook altered-duplicates sit in quarantine; re-fetch canonical
   Custodium state before any credit.

## API-key / credential compromise

1. Customer revokes the key (step-up) or staff revoke sessions
   (`POST /staff/v1/admin/users/{uid}/sessions/revoke`).
2. Keys never had withdrawal/key-management scope; review order history
   and cancel resting orders if the account owner requests it.
3. Rotate Custodium API secret / webhook key via config restart;
   old secret must fail closed. Never log secrets (redacting handler).

## Backup / restore drill

- `scripts/backup-restore-dry-run.sh` prints the exact `pg_dump` /
  `pg_restore` plan and checks tooling/env without touching a database.
- A real drill (restore into a throwaway PostgreSQL, run migrations
  checksum check, replay one market command log, compare trial balance)
  is a Phase 9 gate and has **not** been performed in this phase; do not
  claim restore readiness from the dry run.

## Metrics and alerts (definitions)

Existing `/metrics` exposes request counts/latency buckets and component
states with bounded labels. Alert definitions for the pilot gate:

| Signal | Alert when | Severity |
|---|---|---|
| `/readyz` trade_ready/components | matching or database not in expected state >5m | page |
| Reconciliation | status `break` (not `unknown`) | page |
| Withdrawals | any `unknown` older than 1h | page |
| Engine fencing | writer epoch conflict / append failure | page |
| Webhook quarantine | any new quarantined event | ticket |
| Strategy skips | skip rate >50% of executions over 1h | ticket |
| Strategy/MM halt | halt active >24h without incident ref | ticket |
| Auth | MFA enrolment gate failures spike | ticket |

These are definitions, not a deployed alerting stack; wiring them to a
pager is Phase 9 pilot work.
