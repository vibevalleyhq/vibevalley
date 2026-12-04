# The only place a command line lives. Each recipe is one atom: one command that does one job, with no
# dependencies on other recipes. Composing atoms (order, parallel lanes, scoping, resume) is the flow's job
# (`cargo xtask flow`), never a recipe's. Any atom runs by hand: `just rust-clippy`, `just mac-tests`.
#
# Groups: rust, audit, gen, ts, mac, mobile, docs, site and fix are atoms the flow composes (each one is one flow
# step); tool, release and hook are atoms run by hand or by git; flow holds the views.

set shell := ["bash", "-euo", "pipefail", "-c"]

# huacnlee/cargo updates itself daily unless told not to; a gate runs on one pinned cargo.
export CARGO_FORK_AUTO_UPDATE := "0"
# huacnlee/cargo shares this repo's own compiled units across every worktree and deletes the ones an edit replaces,
# so another worktree's edit can pull rlibs out from under a running gate step (#258). Third-party deps stay shared.
export CARGO_SHARE_WORKSPACE_UNITS := "0"

nsh := justfile_directory() / ".tools/bin/nsh"
# The flow sets VV_XTASK to the binary its build-xtask step made, so audits never wait on another step's Cargo
# lock; by hand an audit falls back to `cargo xtask`.
xtask := env("VV_XTASK", "cargo xtask")

default:
    @just --list --unsorted

# ── flow: views over the atoms (cargo xtask flow) ────────────────────────────

# Flags: --all, --fresh, --base <ref>, --only/--skip <lane|atom>, --keep-going, --jobs N, --json.
# The everyday gate: only the steps the change since --base reaches, each reused if it passed with the same inputs.
[group('flow')]
check *args:
    cargo xtask flow run check {{ args }}

# Fast scoped PR gate: `check` plus `deadcode` when touched.
[group('flow')]
pr *args:
    cargo xtask flow run pr {{ args }}

# Full release gate: every gate step unscoped, full cargo test, all audits and doc checks.
[group('flow')]
release-check *args:
    cargo xtask flow run release-check {{ args }}

# What CI runs on Linux.
[group('flow')]
ci *args:
    cargo xtask flow run ci {{ args }}

# Every generator writes its files.
[group('flow')]
gen *args:
    cargo xtask flow run gen {{ args }}

# Every generator checks that its files are current.
[group('flow')]
gen-check *args:
    cargo xtask flow run gen-check {{ args }}

# Apply formatting and lint fixes.
[group('flow')]
fix *args:
    cargo xtask flow run fix {{ args }}

# What a view would run, where, and how long it usually takes; runs nothing.
[group('flow')]
plan view="pr" *args:
    cargo xtask flow plan {{ view }} {{ args }}

# The last run's view again, after a fix: steps whose inputs did not change are reused, the rest run.
[group('flow')]
resume:
    cargo xtask flow resume

# The last run, slowest step first.
[group('flow')]
status:
    cargo xtask flow status

# What the last run rebuilt, step by step, and why each step ran.
[group('flow')]
explain:
    cargo xtask flow explain

# One step's log from the last run.
[group('flow')]
log atom:
    cargo xtask flow log {{ atom }}

# ── rust ─────────────────────────────────────────────────────────────────────

[group('rust')]
rust-fmt:
    cargo fmt --all --check

[group('rust')]
rust-clippy packages="" targets="--all-targets":
    #!/usr/bin/env bash
    set -euo pipefail
    read -r -a target_flags <<< "{{ targets }}"
    if [[ -z "{{ packages }}" ]]; then
        cargo clippy --workspace "${target_flags[@]}" -- -D warnings
    else
        pkgs=()
        for p in {{ packages }}; do
            pkgs+=(-p "$p")
        done
        cargo clippy "${pkgs[@]}" "${target_flags[@]}" -- -D warnings
    fi

[group('tool')]
rust-test pkg *args:
    cargo test -p {{ pkg }} {{ args }}

[group('rust')]
rust-tests packages="":
    #!/usr/bin/env bash
    set -euo pipefail
    if [ -z "{{ packages }}" ]; then
        cargo test --workspace --no-fail-fast
    else
        pkgs=()
        for p in {{ packages }}; do pkgs+=(-p "$p"); done
        cargo test "${pkgs[@]}" --no-fail-fast
    fi

[group('rust')]
rust-doctest:
    cargo test --workspace --doc

[group('rust')]
build-xtask:
    cargo build -q -p xtask

# The server with its `fake` feature, for the verify-server sandbox. Alone on purpose: with a second `-p`,
# `--features vibevalley-server/fake` is silently dropped, and the cli's own `fake` is only a dev-dependency.
[group('rust')]
build-server-fake:
    cargo build -q -p vibevalley-server --features fake

[group('rust')]
build-cli:
    cargo build -q -p vibevalley-cli

[group('rust')]
rust-loom package="":
    cargo xtask loom {{ if package == "" { "" } else { "--package " + package } }}

# ── audit ────────────────────────────────────────────────────────────────────

[group('audit')]
audit-ast:
    ast-grep test --skip-snapshot-tests
    ast-grep scan --error

[group('audit')]
audit-boundaries:
    {{ xtask }} boundaries

[group('audit')]
audit-ratchets:
    {{ xtask }} ratchets

[group('audit')]
audit-arch:
    {{ xtask }} arch-audit

[group('audit')]
audit-uml:
    {{ xtask }} uml arch --strict --no-git

[group('audit')]
audit-deps-ui:
    {{ xtask }} deps ui --strict

# Third-party crates and duplicate versions in the macOS build, against shrink-only ceilings.
[group('audit')]
audit-deps-budget:
    {{ xtask }} deps-budget

# Rust <-> TS structural drift, from the Rust side.
[group('audit')]
audit-rust-ssot:
    {{ xtask }} ssot --strict

# The generated contract, bridge trust and Zod only at the edge, from the TS side.
[group('audit')]
audit-contract:
    vpx scripts/audit/ssot.ts

# Advisory scan for state-explosion suspects, cognitive hotspots, blast radius and git co-change.
[group('tool')]
audit-hotspots *ARGS:
    vpx scripts/audit/hotspots.ts {{ ARGS }}

# Rust AST system health checkup (locked state machines, LCOM4, risky async fns, single-impl traits, swallowed errors).
[group('tool')]
rust-health *ARGS:
    {{ xtask }} health {{ ARGS }}

# Numerical management LOC & token ledger with -25% battlefield quotas and reclaimable fat breakdown.
[group('tool')]
loc-ledger *ARGS:
    vpx scripts/audit/loc-ledger.ts {{ ARGS }}

[group('audit')]
deadcode:
    vpx scripts/audit/deadcode.ts

# ── gen: `gen-*` writes, `gen-*-check` fails when the written file is stale ──

[group('gen')]
gen-protocol:
    cargo xtask protocol --write

[group('gen')]
gen-protocol-check:
    cargo xtask protocol

# Their checks run with the core tests in rust-tests.
# The vibevalley-core and vibevalley-note goldens (slice projection, chat watch, channel, note edit rules), rewritten from Rust after a deliberate change.
[group('gen')]
gen-goldens:
    VIBEVALLEY_WRITE_GOLDENS=1 cargo test -q -p vibevalley-core -p vibevalley-note

# The multi-density scenario fixtures and trajectories the pages run on; checked by the core tests.
[group('gen')]
gen-scenarios:
    cargo run -q -p vibevalley-core --features scenarios --example export_scenarios -- apps/mac/ui/fixtures

# The workbench fixtures the app serves with VIBEVALLEY_FAKE_SERVER, from apps/mac/ui/fixtures/workbench.ts.
[group('gen')]
gen-workbench:
    sh apps/mac/ui/fixtures/write.sh

# Lays the written fixtures out as the repo formatter does (vp check), so a gen leaves no diff of its own.
[group('gen')]
gen-fixtures-fmt:
    vp fmt apps/mac/ui/fixtures

[group('gen')]
gen-workbench-check:
    sh apps/mac/ui/fixtures/write.sh --check

[group('gen')]
gen-capabilities:
    vpx scripts/gen/capabilities.ts

[group('gen')]
gen-capabilities-check:
    vpx scripts/gen/capabilities.ts --check

[group('gen')]
gen-primitives:
    vpx scripts/gen/primitives.ts

[group('gen')]
gen-primitives-check:
    vpx scripts/gen/primitives.ts --check

[group('gen')]
gen-icons:
    vpx scripts/gen/icons.ts

[group('gen')]
gen-icons-check:
    vpx scripts/gen/icons.ts --check

[group('gen')]
gen-rich:
    cargo xtask rich --write

[group('gen')]
gen-rich-check:
    cargo xtask rich

[group('gen')]
gen-tokens:
    vpx scripts/gen/tokens.ts

[group('gen')]
gen-tokens-check:
    vpx scripts/gen/tokens.ts --check

[group('gen')]
gen-i18n:
    vpx scripts/gen/i18n.ts gen

[group('gen')]
gen-i18n-check:
    vpx scripts/gen/i18n.ts check

# ── ts ───────────────────────────────────────────────────────────────────────

# The declarations each package gives the others (dist/); vp check reads workspace packages through them.
[group('ts')]
packages-build:
    vp run --filter './packages/*' build

[group('ts')]
packages-built-types:
    vpx scripts/audit/built-types.ts

[group('ts')]
packages-test:
    vp run --filter @vibevalley/protocol --filter @vibevalley/i18n --filter @vibevalley/vdp test

[group('ts')]
ts-check:
    vp check --deny-warnings

[group('ts')]
scripts-test:
    vp test run --exclude scripts/release/verify-server.test.ts

# The release sandbox against the real server; needs build-server-fake and build-cli.
[group('ts')]
verify-server-test:
    vp test run scripts/release/verify-server.test.ts

# ── mac (apps/mac/ui) ────────────────────────────────────────────────────────

[group('mac')]
[working-directory('apps/mac/ui')]
mac-nsh-check:
    {{ nsh }} check

[group('mac')]
mac-build-app:
    vpx scripts/audit/nsh-build.ts apps/mac/ui App.tsx build

[group('mac')]
mac-build-shell:
    vpx scripts/audit/nsh-build.ts apps/mac/ui ShellApp.tsx build-shell

[group('mac')]
mac-tests:
    vpx scripts/audit/mac-tests.ts

[group('mac')]
mac-ui-tokens:
    vpx scripts/audit/ui-tokens.ts

[group('mac')]
mac-lint:
    vp lint --deny-warnings apps/mac/ui

# ── mobile (apps/mobile) ─────────────────────────────────────────────────────

[group('mobile')]
[working-directory('apps/mobile')]
mobile-nsh-check:
    {{ nsh }} check

[group('mobile')]
mobile-build:
    vpx scripts/audit/nsh-build.ts apps/mobile App.tsx build

[group('mobile')]
[working-directory('apps/mobile')]
mobile-tests:
    {{ nsh }} test

[group('mobile')]
mobile-lint:
    vp lint --deny-warnings apps/mobile

# ── docs ─────────────────────────────────────────────────────────────────────

[group('docs')]
docs-skills:
    vpx scripts/docs/skills.ts

[group('docs')]
docs-links:
    vpx scripts/docs/doc-links.ts

[group('docs')]
docs-stale-names:
    vpx scripts/docs/stale-names.ts

[group('docs')]
docs-glossary:
    vpx scripts/docs/glossary.ts

[group('hook')]
commit-msg file:
    vpx scripts/docs/commit-msg.ts "{{ file }}"

# ── site (apps/site) ─────────────────────────────────────────────────────────

[group('site')]
site-check:
    vp run --filter @vibevalley/site check

[group('site')]
site-build:
    vp run --filter @vibevalley/site build

# ── fix ──────────────────────────────────────────────────────────────────────

[group('fix')]
fix-rust:
    cargo fmt --all

[group('fix')]
fix-ts:
    vp check --fix --deny-warnings

# ── tool ─────────────────────────────────────────────────────────────────────

[group('tool')]
dev-mac:
    cargo run -p vibevalley-mac

[group('tool')]
dev-server:
    cargo run -p vibevalley-server

# Back up and remove local dev server.db (+ -wal/-shm) so next boot recreates from baseline.
# Defaults to ~/.vibevalley-dev (or $VIBEVALLEY_HOME); pass channel (dev|alpha|beta|release) explicitly to target another channel.
[group('tool')]
db-reset channel="":
    #!/usr/bin/env bash
    set -euo pipefail
    if [[ -n "{{ channel }}" ]]; then
        case "{{ channel }}" in
            dev) home_dir="$HOME/.vibevalley-dev" ;;
            alpha) home_dir="$HOME/.vibevalley-alpha" ;;
            beta) home_dir="$HOME/.vibevalley-beta" ;;
            release|final|stable) home_dir="$HOME/.vibevalley" ;;
            *) echo "unknown channel '{{ channel }}' (expected dev|alpha|beta|release)" >&2; exit 1 ;;
        esac
    elif [[ -n "${VIBEVALLEY_HOME:-}" ]]; then
        home_dir="$VIBEVALLEY_HOME"
    else
        home_dir="$HOME/.vibevalley-dev"
    fi
    db="$home_dir/server.db"
    if [[ ! -f "$db" && ! -f "$db-wal" && ! -f "$db-shm" ]]; then
        echo "No database found at $db"
        exit 0
    fi
    if [[ -f "$db" ]]; then
        ts="$(date +%Y%m%d-%H%M%S)"
        bak="$home_dir/server.db.bak-$ts"
        cp -p "$db" "$bak"
        echo "Backed up $db -> $bak"
    fi
    rm -f "$db" "$db-wal" "$db-shm"
    echo "Removed $db (+ -wal/-shm). Next boot will recreate cleanly from baseline."

[group('tool')]
shim-test:
    swift test --package-path apps/shim

# The analysis tools: diagnose, trace, map, deps, ssot, crap, dry, mutate, uml, arch-audit, changed.
[group('tool')]
xtask *args:
    cargo xtask {{ args }}

[group('tool')]
clean-cache *args:
    cargo xtask clean-cache {{ args }}

[group('tool')]
vdp *args:
    vpx scripts/vdp/run.ts {{ args }}

[group('tool')]
patrol *args:
    vpx scripts/audit/patrol.ts {{ args }}

[group('tool')]
comment-review:
    vpx scripts/audit/comment-review.ts

[group('tool')]
ui-gallery *args:
    vpx scripts/audit/ui-gallery.ts {{ args }}

[group('tool')]
nsh-install:
    sh scripts/release/install-nsh.sh 0.7.1

# ── release ──────────────────────────────────────────────────────────────────

[group('release')]
bump *args:
    vpx scripts/release/bump.ts {{ args }}

[group('release')]
build channel:
    vpx scripts/release/build.ts {{ channel }}

[group('release')]
release channel:
    vpx scripts/release/release.ts {{ channel }}

[group('release')]
package-mac *args:
    vpx scripts/release/package.ts {{ args }}

# Next local alpha: picks its own version, builds into ~/.vibevalley-alpha/updates, and the installed app updates from there
[group('release')]
alpha *args:
    vpx scripts/release/alpha.ts {{ args }}

[group('release')]
package-alpha:
    vpx scripts/release/alpha.ts

[group('release')]
package-alpha-dmg:
    vpx scripts/release/package.ts --profile alpha --fast --no-zip

[group('release')]
update-check:
    vpx scripts/release/update-check.ts

[group('release')]
site-deploy:
    vp run --filter @vibevalley/site deploy
