#!/bin/sh
# Writes fixtures/workbench/{state,responses}.json from workbench.ts (see fixtures.test.ts): the app runs on them
# with VIBEVALLEY_FAKE_SERVER=ui/fixtures/workbench. With --check it writes them aside and fails when the committed
# files differ. The justfile runs it as gen-workbench and gen-workbench-check (gen-fixtures-fmt then lays it out);
# it needs nsh (just nsh-install).
set -eu
cd "$(dirname "$0")/.."
PATH="$(cd ../../.. && pwd)/.tools/bin:$PATH"
committed=fixtures/workbench
check=false
[ "${1:-}" = "--check" ] && check=true
if "$check"; then
    out=$(mktemp -d)
    trap 'rm -rf "$out"' EXIT
else
    out=$committed
    mkdir -p "$out"
fi
nsh test fixtures/fixtures.test.ts 2>&1 | sed -n 's/^.*@@\([a-z]*\.json\) \(.*\)$/\1 \2/p' | while read -r name json; do
    printf '%s\n' "$json" | python3 -m json.tool --no-ensure-ascii > "$out/$name"
done
for name in state.json responses.json; do
    [ -s "$out/$name" ] || { echo "write.sh: fixtures.test.ts printed no $name" >&2; exit 1; }
done
if "$check"; then
    # Compared as JSON values: the committed files carry the repo formatter's layout.
    for name in state.json responses.json; do
        python3 -c 'import json, sys; sys.exit(json.load(open(sys.argv[1])) != json.load(open(sys.argv[2])))' "$out/$name" "$committed/$name" || {
            echo "apps/mac/ui/fixtures/workbench/$name is stale against workbench.ts: run \`just gen-workbench\`" >&2
            exit 1
        }
    done
else
    ls "$out"
fi
