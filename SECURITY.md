# Security policy

## Status: sandbox / testnet only — not production-ready

Velix is an independent crypto-to-crypto spot exchange prototype in
development. It is **sandbox/testnet only**: no real funds, no
mainnet signing, and no public launch before independent security
and legal review with written sign-off. All eight launch gates in
`docs/phase9-launch-gates.md` are currently BLOCKED with zero
external evidence, readiness reports `trade_ready: false`, and the
pilot decision is NO-GO.

Do not deposit real funds into any deployment of this code, and do
not treat any balance, price, or custody state it shows as real.
Custody is provided by Custodium as the sole MPC provider (contract
double / sandbox adapter in this repo; the exchange never sees
private keys or MPC shares). Ourbit data is used for reference
prices and candles only, never for execution, depth, or liquidity.

## Reporting a vulnerability

There is no dedicated security contact address yet. Until one is
published here:

- Prefer GitHub's private vulnerability reporting for this
  repository (Security tab → "Report a vulnerability") if it is
  enabled.
- Otherwise, contact the repository owner through GitHub and ask
  for a private channel before sharing exploit details.
- Please do not open a public issue with exploit details, and never
  include real credentials, seed phrases, private keys, or MFA
  codes in any report — this project will never ask for them.

Reports that help most: affected commit, endpoint or component,
minimal reproduction against a local sandbox deployment, and the
observed vs expected behaviour. Because this is a pre-launch
sandbox prototype with no real funds at stake, there is no bug
bounty and no guaranteed response time; reports are still welcome
and will be recorded honestly in the verification docs.

## Supported versions

Only the current `main` branch is supported. There are no releases
or tags yet, and no version is approved for production use.
