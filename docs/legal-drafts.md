# Legal drafts — DRAFT, NOT LEGAL ADVICE, NOT APPROVED, NOT PUBLISHED

These drafts exist so counsel has a starting point. They have not been
reviewed by any lawyer, must not be published or relied on, and do not
satisfy the `legal_compliance_approval` launch gate.

## 1. Terms of service (draft outline)

- Service description: spot crypto-to-crypto exchange; no leverage,
  margin, derivatives, fiat, staking or yield products.
- Eligibility, account verification tiers, prohibited jurisdictions
  (to be completed by counsel per §4).
- Custody disclosure: assets held via Custodium MPC WaaS; Velix never
  holds private keys; pooled vs segregated treatment to be confirmed
  with custody counsel.
- Trading rules: price-time priority, fees schedule reference, market
  halt/cancellation policy, error-trade policy (to be drafted).
- Copy trading/DCA risk allocation, no performance guarantee.
- Liability limits, governing law, dispute resolution — all TBD by
  counsel.

## 2. Risk disclosure (draft outline)

Crypto volatility and total-loss risk; custody/provider risk;
liquidity risk on an internal order book; copy-trading and DCA risks;
regulatory change risk; no deposit insurance. Final wording requires
legal review and native-language review for all 9 locales.

## 3. Privacy notice (draft outline)

Data categories (identity, contact, trading, device, support),
purposes, retention (financial/audit records retained for
reconciliation even after erasure of profile PII), subprocessors
(Custodium; email provider TBD — delivery currently unavailable),
data-subject rights process. TBD by counsel per jurisdiction.

## 4. Jurisdiction checklist (undecided)

- [ ] Operating entity and jurisdiction chosen
- [ ] Licensing/registration analysis per target market
- [ ] Sanctions/geo-blocking policy
- [ ] Tax reporting obligations
- [ ] Consumer-protection and advertising rules (incl. copy trading)
- [ ] Data-protection regime(s) and transfer basis

## 5. KYC/AML decision record

Decision: **UNDECIDED** (2026-12-07). No KYC/AML vendor, policy or
jurisdiction has been approved by the owner/legal. Until this is
decided and implemented, `legal_compliance_approval` stays BLOCKED
and no real-money pilot may start. Optional AML/KYT vendor selection
requires explicit owner + legal approval.

## 6. Pilot decision memo (template, NO-GO default)

- Decision: **NO-GO** (default while any mandatory gate is BLOCKED)
- Date / decision makers: ____
- Gate table reference: `GET /staff/v1/admin/launch-gates`
- Scope if ever GO: jurisdictions, assets/markets, user caps, limits,
  kill-switch owners, rollback criteria — all TBD
- Signatures: ____ (written sign-off is itself a launch gate)
