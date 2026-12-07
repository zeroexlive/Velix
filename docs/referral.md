# Referral / affiliate

Sandbox only. Launch gates remain BLOCKED, pilot NO-GO, `trade_ready=false`.
No economics are seeded: the commission policy defaults **disabled with
rate 0**, and nothing accrues until Lucas approves a policy through
maker-checker.

## Codes and attribution

- Every customer lazily gets a unique referral code (`VX` + 8 chars) and
  a relative link path `/register?ref=CODE`. The register form accepts
  `referral_code` (prefilled from `?ref=`).
- Attribution is recorded once at signup and is immutable: one referee,
  one referrer. Self-referral, cycles, duplicate attribution, invalid
  codes, and frozen/blacklisted referrers are refused and logged as
  abuse events for the admin growth panel. A blacklisted referee email
  gets no attribution (login stays blacklist-blocked as before).
- The attribution window (days) is snapshotted from the effective
  policy at signup; 0 means no expiry configured. Commission after the
  window does not accrue.

## Affiliate tier

Customers apply (`POST /api/v1/referral/affiliate/apply`) with an
optional custom code (validated, reserved words refused). Staff review
is maker-checker in effect (reviewer is staff, never the applicant).
Approval sets the affiliate tier and the custom code; the old code
stops working.

## Dashboard

`GET /api/v1/referral/dashboard` (session or read-scoped API key):
code/link with copy buttons in the trader GUI, referred count, active
count (account status `active` **and** at least one settled local
trade), referred list with masked UID + join date + status (no
emails/PII), and commission accrued/paid from real records only.

## Verify by UID

`GET /api/v1/referral/verify?uid=...` where uid is the customer
10-digit public UID (session or read-scoped API key;
trade scope implies read). Returns only `is_referral`, masked UID,
status, and join date for own referrals. Non-referrals and nonexistent
UIDs get a uniform response, so it is not an enumeration oracle.
Rate-limited (30/min per account+IP) and audit-logged. Admins can
verify any pair at `GET /staff/v1/admin/growth/verify`; CS sees
redacted counts only (`GET /staff/v1/cs/referral/counts`) and is denied
every growth mutation. Go/TypeScript SDKs expose `VerifyReferral` /
`verifyReferral` and the dashboard.

## Commission and payout

- Policy is versioned and maker-checker (`admin.growth.policy.propose`
  / `.approve`, step-up): enabled flag, rate bps of actual trading
  fees, optional affiliate rate, per-referee and daily caps (atomic
  units per asset, 0 = no cap), attribution window days.
- Accrual (`POST /staff/v1/admin/growth/accrue`, finance payout review
  + step-up) scans settled local trades; each fee side is verified
  against the settlement journal's fee-income credit line before
  accruing `floor(fee * bps / 10000)`. Idempotent per
  (journal, asset, payer). Self-trades and referrer-as-counterparty
  (wash) fees never accrue. Reversed settlement journals reverse
  accrued commissions; already-paid ones become `reversal_due`
  (recorded, no silent clawback).
- Payout is maker-checker (finance payout review proposes, finance
  payout approve approves, step-up): approval posts a balanced ledger
  journal Dr fee income / Cr referrer available, so payouts can never
  exceed fees actually collected, and consumes accrued commissions
  oldest-first (splitting the last one on partial payout).

## Coverage

Trader 38/40 implemented (referral-dashboard + rewards via commission
payout; verification partial records-only, reserve-inclusion pending
external evidence). Admin 33/35 (admin-growth implemented;
verification-queue + gas partial). CS 16/16.
