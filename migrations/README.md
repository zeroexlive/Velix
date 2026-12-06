# Migrations

PostgreSQL migrations, applied in filename order. Phase 1 ships
`0001_identity_rbac_audit.sql` only. No migration runner is wired yet and
no live PostgreSQL verification was run in Phase 1 (no `psql`/server on the
build cell); CI must apply migrations to a real PostgreSQL before Phase 2.
Never edit an applied migration; add a new numbered file.
