# GUI parity inventory — 2026-12-07

Method: every mutation in `api/openapi.yaml` (124 POST/PUT/PATCH/DELETE
operations) plus mutations registered in Go but absent from OpenAPI
(leader-profile pause/resume, CS macro delete, staff step-up) was
checked against the Vue frontend call sites. Already-wired actions
(auth, orders place, demo, tickets reply/note, referral review,
public intake, KB/incident/blacklist/policy propose forms, etc.) were
left as-is. The actions below existed only in the API; each now has a
wired control in `web/shared/ActionPanel.vue`, grouped by workspace,
with a step-up (re-authenticate) control for both realms at the top —
several pre-existing create forms also needed step-up and previously
could only fail with `step_up_required`.

Server enforcement is unchanged: RBAC, maker-checker (maker cannot
approve own), step-up, CS denial of admin/financial mutations, and
disabled-by-default states all still apply; API errors are shown
verbatim, never as fake success. Destructive actions ask for
confirmation first.

## Closed this tranche (69 actions)

Trader (19): MFA disable; order cancel/replace; withdrawal quote;
withdrawal cancel; address-book delete; copy subscribe/pause/resume/
stop; leader-profile pause/resume; DCA preview/create/pause/resume/
stop; own market-maker kill switch; verification case record
(records only, KYC undecided).

Admin (41): staff provision; adjustment propose/approve/reject;
withdrawal review/approve/reject/dispatch/poll; reconciliation
snapshot; sweep create (no destination field); user withdrawal
freeze/clear; network-fee policy propose/approve/reject; customer
freeze/unfreeze/session revoke; market halt/resume; staff role
assignment; announcement create/publish-archive; copy-leader review;
market-maker programme upsert/kill switch; strategy halt/resume/
process; launch-gate evidence submit/review; knowledge status;
incident status; blacklist review/revoke; verification-queue status
(records only); risk-policy propose/review; CMS record
propose/review. Plus report CSV export links (operations,
trial_balance, reconciliation, journals).

Support/CS (9): ticket assign/status/escalate/freeze-request (CS
still cannot freeze directly — security decides); macro
create/delete; knowledge status; SLA policy create; CS profile
locale update. The CS panel contains no admin/financial actions.

## Still missing, with reasons

- Custodium webhook intake (`POST /api/v1/webhooks/custodium`):
  machine-to-machine HMAC protocol endpoint, intentionally non-GUI.
- Webhook retry/quarantine actions: no such API endpoint exists
  (inbox is read-only; altered duplicates are quarantined by the
  receiver). Needs a backend endpoint before a GUI control can exist.
- Adjustment/evidence pickers: there is no list endpoint for
  adjustments, and gate evidence IDs come from the launch-gates
  payload; approve/review controls take the ID from the propose/
  submit result or the gates tab. A list endpoint would improve this.
- Licensed display font: no font file or `@font-face` exists in the
  pack or repo (checked), so nothing freely licensed could be
  bundled; the pack Inter/system stack remains. Deviation stands.
- Populated authenticated panels remain API-tested rather than
  screenshot-verified (screenshot sessions are unauthenticated);
  missing data columns (journals debit/credit, SLA median, gas
  balances, fee version dates, deposit confirmations, session
  device/location, monitoring charts) have no backend source and
  were not faked.

## Home sequence

`web/shared/HomeMarketing.vue` adds the home-full/mobile-home
sequence after the shortcut cards: announcements strip, markets
table, trust cards, community split, access split, FAQ, CTA and a
six-column footer linking to the public sections. Real data only:
announcements/FAQ/events/channels are published-records-only with
honest empty states; market price/change/volume are dashes without
local trades (preview figures never imported); no testimonials or
user counts. The functional panels (auth, public, demo, dashboard,
trader, coverage, referral, actions) follow below.
