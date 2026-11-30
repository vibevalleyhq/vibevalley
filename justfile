# The only place a command line lives. Each recipe is one atom: one command that does one job, with no
# dependencies on other recipes. Composing atoms (order, parallel lanes, scoping, resume) is the flow's job
# (`cargo xtask flow`), never a recipe's. Any atom runs by hand: `just rust-clippy`, `just mac-tests`.
#
# Groups: rust, audit, gen, ts, mac, mobile, docs, site are gate atoms (each one maps to one flow step);
# fix, tool and release are atoms people run by hand.

set shell := ["bash", "-euo", "pipefail", "-c"]

# huacnlee/cargo updates itself daily unless told not to; a gate runs on one pinned cargo.
export CARGO_FORK_AUTO_UPDATE := "0"

nsh := justfile_directory() / ".tools/bin/nsh"

default:
    @just --list --unsorted

# ── rust ─────────────────────────────────────────────────────────────────────

[group('rust')]
rust-fmt:
    cargo fmt --all --check

[group('rust')]
rust-clippy:
    cargo clippy --workspace --all-targets -- -D warnings

# `profile` is a .config/nextest.toml profile; `filter` a nextest filterset.
[group('rust')]
rust-nextest profile="default" filter="all()":
    cargo nextest run --workspace --no-fail-fast --profile {{ profile }} -E '{{ filter }}'

[group('rust')]
rust-doctest:
    cargo test --workspace --doc

[group('rust')]
rust-loom package="":
    cargo xtask loom {{ if package == "" { "" } else { "--package " + package } }}

# ── audit ────────────────────────────────────────────────────────────────────

[group('audit')]
audit-boundaries:
    cargo xtask boundaries

[group('audit')]
audit-ratchets:
    cargo xtask ratchets

[group('audit')]
audit-arch:
    cargo xtask arch-audit

[group('audit')]
audit-uml:
    cargo xtask uml arch --strict --no-git

[group('audit')]
audit-deps-ui:
    cargo xtask deps ui --strict

# Rust <-> TS structural drift, from the Rust side.
[group('audit')]
audit-rust-ssot:
    cargo xtask ssot --strict

# The generated contract, bridge trust and Zod only at the edge, from the TS side.
[group('audit')]
audit-contract:
    vpx scripts/audit/ssot.ts --full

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

[group('gen')]
gen-goldens-check:
    cargo xtask goldens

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
    vpx scripts/gen/rich.ts

[group('gen')]
gen-rich-check:
    vpx scripts/gen/rich.ts --check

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
    vp test run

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

[group('docs')]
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

# The analysis tools: diagnose, trace, map, deps, ssot, crap, dry, mutate, uml, arch-audit, changed.
[group('tool')]
xtask *args:
    cargo xtask {{ args }}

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

[group('release')]
package-alpha:
    vpx scripts/release/package.ts --profile alpha --fast --no-dmg --no-zip

[group('release')]
package-alpha-dmg:
    vpx scripts/release/package.ts --profile alpha --fast --no-zip

[group('release')]
branding-dmg:
    vpx scripts/gen/mac-branding.ts --dmg-only

[group('release')]
update-check:
    vpx scripts/release/update-check.ts

[group('release')]
site-deploy:
    vp run --filter @vibevalley/site deploy
