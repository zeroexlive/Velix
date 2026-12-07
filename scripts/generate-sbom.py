#!/usr/bin/env python3
"""Generate a CycloneDX SBOM (docs/sbom.cdx.json) from go.mod/go.sum
module list and web/package-lock.json. Offline: reads only repo files
plus `go list -m all` output if Go is available. No network calls."""
import json
import pathlib
import subprocess
import sys

root = pathlib.Path(__file__).resolve().parent.parent
components = []

# Go modules.
try:
    out = subprocess.run(
        ["go", "list", "-m", "all"], cwd=root, capture_output=True,
        text=True, timeout=120, check=True).stdout
    for line in out.splitlines()[1:]:  # skip main module
        parts = line.split()
        if len(parts) >= 2:
            components.append({
                "type": "library", "name": parts[0], "version": parts[1],
                "purl": f"pkg:golang/{parts[0]}@{parts[1]}",
                "properties": [{"name": "velix:ecosystem", "value": "go"}],
            })
except Exception as exc:  # honest: SBOM without Go section is flagged
    print(f"warning: go list failed ({exc}); Go components omitted", file=sys.stderr)

# npm packages from the lockfile (exact resolved versions).
lock = json.loads((root / "web" / "package-lock.json").read_text())
for path, meta in sorted(lock.get("packages", {}).items()):
    if not path or "version" not in meta:
        continue
    name = path.split("node_modules/")[-1]
    components.append({
        "type": "library", "name": name, "version": meta["version"],
        "purl": f"pkg:npm/{name}@{meta['version']}",
        "properties": [{"name": "velix:ecosystem", "value": "npm"}],
    })

sbom = {
    "bomFormat": "CycloneDX",
    "specVersion": "1.5",
    "version": 1,
    "metadata": {
        "component": {"type": "application", "name": "Velix",
                      "version": "phase-9-sandbox"},
        "tools": [{"vendor": "Velix", "name": "generate-sbom.py"}],
    },
    "components": components,
}
dest = root / "docs" / "sbom.cdx.json"
dest.write_text(json.dumps(sbom, indent=2) + "\n")
print(f"wrote {dest} with {len(components)} components")
