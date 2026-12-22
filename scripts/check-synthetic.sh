#!/bin/sh
set -eu
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
MENGER_SYNTHETIC_OUTPUT="$out" go test -count=1 ./internal/benchmark -run '^(TestHistoricalRegressions|TestPublicComparison|TestRequiredComparison)$'
for scenario in correct missing fault; do
    python3 -I scripts/check-comparison.py "$out/$scenario.json" "$out/$scenario.manifest"
done
if MENGER_SEED_DEFECT=1 go test -count=1 ./internal/benchmark -run '^TestRequiredComparison$' >"$out/check" 2>&1; then
    echo 'seeded defect escaped the required check' >&2
    exit 1
fi
grep -q 'synthetic regression detected' "$out/check"
echo 'seeded regression rejected'
python3 -I - "$out" <<'PY'
import json
from pathlib import Path
import sys
root = Path(sys.argv[1])
doc = json.loads((root / "correct.json").read_bytes())
facts = doc["Facts"]
for mode in ("altered", "reordered", "missing-row"):
    if mode == "altered":
        facts[0]["Attempts"][0]["ExecutionNS"] += 1
    elif mode == "reordered":
        facts.reverse()
    else:
        facts.pop()
    (root / (mode + ".json")).write_text(json.dumps(doc, separators=(",", ":"), ensure_ascii=False)+"\n")
    doc = json.loads((root / "correct.json").read_bytes())
    facts = doc["Facts"]
PY
for scenario in altered reordered missing-row; do
    if python3 -I scripts/check-comparison.py "$out/$scenario.json" "$out/correct.manifest" 2>/dev/null; then
        echo 'altered evidence accepted' >&2
        exit 1
    fi
done
echo 'altered, reordered and incomplete exports rejected'
