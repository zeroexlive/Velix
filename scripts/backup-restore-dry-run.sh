#!/bin/sh
# Velix backup/restore DRY RUN (Phase 8). Prints the plan and checks
# tooling; never connects to or modifies a database. A real restore
# drill is a Phase 9 gate and is NOT claimed by running this script.
set -eu

echo "Velix backup/restore dry run (no database touched)"
for tool in pg_dump pg_restore psql; do
  if command -v "$tool" >/dev/null 2>&1; then
    echo "  tool ok: $tool"
  else
    echo "  tool MISSING: $tool (install postgresql-client before a real drill)"
  fi
done
if [ -n "${VELIX_DATABASE_URL:-}" ]; then
  echo "  VELIX_DATABASE_URL is set (value not printed)"
else
  echo "  VELIX_DATABASE_URL not set (memory dev store; nothing to back up)"
fi
cat <<'PLAN'
Planned real drill (Phase 9, throwaway PostgreSQL only):
  1. pg_dump --format=custom --no-owner "$VELIX_DATABASE_URL" > velix-backup.dump
  2. createdb velix_restore_drill
  3. pg_restore --dbname=velix_restore_drill --no-owner velix-backup.dump
  4. Start api against the drill DB; verify migration checksums (0001-0009)
  5. Replay one market command log; compare book/trades/trial balance
  6. Drop the drill database; record timings and evidence
PLAN
echo "Dry run complete. No backup was taken and no restore was performed."
