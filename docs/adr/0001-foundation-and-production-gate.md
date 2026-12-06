# ADR-0001: Foundation stack and production gate

Status: accepted (Phase 0/1, 2026-12-07)

- Backend Go (pinned toolchain in `go.mod`), stdlib `net/http` first;
  chi/pgx/sqlc etc. from the pack are adopted only when a phase needs them,
  to keep the foundation auditable and dependency-light.
- Frontend Vue 3 + TypeScript strict + Vite + Tailwind CSS v4, three entry
  builds (trader/admin/support) sharing tokens/components/i18n. Admin and
  support must be served from separate hostnames behind an access gateway
  in deployment; entry separation alone is not authorization.
- PostgreSQL is the financial authority in later phases; money is exact
  integer `numeric(78,0)`, never float.
- Production gate is enforced in code: `internal/config` refuses
  production environment, live funds, mainnet and Custodium production
  signing. No flag enables them in Phase 0/1. Lifting the gate requires
  independent security/legal review, reconciliation evidence, drills and
  explicit written sign-off (pack MASTER-PROMPT §1).
