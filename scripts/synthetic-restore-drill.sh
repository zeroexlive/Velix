#!/bin/sh
# Velix SYNTHETIC restore drill (Phase 9). Exercises checksum-verified
# snapshot/restore of synthetic local state only. This is labelled
# synthetic evidence: it does NOT satisfy the dr_drill_real_infra
# launch gate, which requires a drill on production-like infrastructure
# with full restore reconciliation. No database is touched.
set -eu

echo "SYNTHETIC drill — not real-infra DR evidence; gate stays BLOCKED"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

# Synthetic state snapshot (fixture data, never production data).
cat > "$tmp/state.json" <<'JSON'
{"synthetic":true,"accounts":2,"journals":3,"note":"fixture only"}
JSON
sha256sum "$tmp/state.json" > "$tmp/state.json.sha256"

# Simulated loss + restore from the snapshot copy.
cp "$tmp/state.json" "$tmp/backup.json"
rm "$tmp/state.json"
cp "$tmp/backup.json" "$tmp/state.json"

# Verify integrity after restore.
cd "$tmp" && sha256sum -c state.json.sha256
grep -q '"synthetic":true' "$tmp/state.json"
echo "Synthetic restore verified (checksum + fixture marker)."
echo "Record as kind=synthetic evidence only; dr_drill_real_infra remains BLOCKED."
