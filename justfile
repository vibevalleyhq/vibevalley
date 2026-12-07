# Thin entrypoint delegating governance & task orchestration to `v/ward` (`ward.toml` + `ward.lock`).

set shell := ["bash", "-euo", "pipefail", "-c"]

export CARGO_FORK_AUTO_UPDATE := "0"
export CARGO_SHARE_WORKSPACE_UNITS := "0"

nsh := justfile_directory() / ".tools/bin/nsh"
ward := env("VV_WARD", justfile_directory() / "scripts/ward.sh")

default:
    @just --list --unsorted

# ── ward: 4-role governance & views (guard · doctor · clean · tend) ──────────

[group('ward')]
ward *args:
    {{ ward }} {{ args }}

[group('ward')]
index:
    {{ ward }} index

# 保安: deterministic boundary, DAG, forbidden-pattern, security, SSOT, and ratchet gate.
[group('ward')]
guard *args:
    {{ ward }} guard {{ args }}

# 收敛审计: deterministic 18-metric Producer <-> Consumer data convergence ratchet gate.
[group('ward')]
convergence *args:
    vpx scripts/audit/data-convergence.ts --check {{ args }}

# 医生: numerical LOC/token battlefield ledger, file budgets, complexity/LCOM4, and hotspots.
[group('ward')]
doctor *args:
    {{ ward }} doctor {{ args }}

# 保洁: cross-file AST clone radar, retired relic sweep, and cache GC (`--gc`).
[group('ward')]
clean *args:
    {{ ward }} clean {{ args }}

# 保姆: tighten shrink-only watermarks in `ward.lock`.
[group('ward')]
tighten *args:
    {{ ward }} tend tighten {{ args }}

[group('flow')]
check *args:
    {{ ward }} tend run check {{ args }}

[group('flow')]
pr *args:
    {{ ward }} tend run pr {{ args }}

[group('flow')]
release-check *args:
    {{ ward }} tend run release-check {{ args }}

[group('flow')]
ci *args:
    {{ ward }} tend run ci {{ args }}

[group('flow')]
gen *args:
    {{ ward }} tend run gen {{ args }}

[group('flow')]
gen-check *args:
    {{ ward }} tend run gen-check {{ args }}

[group('flow')]
fix *args:
    {{ ward }} tend run fix {{ args }}

[group('flow')]
plan view="pr" *args:
    {{ ward }} tend plan {{ view }} {{ args }}

[group('flow')]
resume:
    {{ ward }} tend resume

[group('flow')]
status:
    {{ ward }} tend status

[group('flow')]
explain:
    {{ ward }} tend explain

[group('flow')]
log task:
    {{ ward }} tend log {{ task }}

# ── standalone dev / gen / release shortcuts ─────────────────────────────────

[group('rust')]
rust-clippy *args:
    cargo clippy --workspace --all-targets {{ args }} -- -D warnings

[group('rust')]
rust-test pkg *args:
    cargo test -p {{ pkg }} {{ args }}

[group('rust')]
rust-loom package="":
    {{ ward }} loom {{ if package == "" { "" } else { "--package " + package } }}

[group('audit')]
deadcode:
    vpx scripts/audit/deadcode.ts

[group('gen')]
gen-protocol:
    VIBEVALLEY_WRITE_TS=1 cargo test -q -p vibevalley-protocol --features ts-gen --test typescript

[group('gen')]
gen-goldens:
    VIBEVALLEY_WRITE_GOLDENS=1 cargo test -q -p vibevalley-core -p vibevalley-note

[group('gen')]
gen-scenarios:
    cargo run -q -p vibevalley-core --example export_scenarios -- apps/mac/ui/fixtures

[group('gen')]
gen-rich:
    cargo run -q -p vibevalley-rich --features ts-gen --example export_rich_meta | vpx scripts/gen/rich.ts --stdin

[group('gen')]
gen-i18n:
    vpx scripts/gen/i18n.ts gen

[group('gen')]
gen-tokens:
    vpx scripts/gen/tokens.ts

[group('gen')]
gen-icons:
    vpx scripts/gen/icons.ts

[group('gen')]
gen-capabilities:
    vpx scripts/gen/capabilities.ts

[group('mac')]
mac-build-app:
    vpx scripts/audit/nsh-build.ts apps/mac/ui App.tsx build

[group('mac')]
mac-build-shell:
    vpx scripts/audit/nsh-build.ts apps/mac/ui ShellApp.tsx build-shell

[group('mac')]
mac-tests:
    cargo build -q -p vibevalley-rich --features test-runner --bin vv-nsh-test
    vpx scripts/audit/mac-tests.ts

[group('site')]
site-check:
    vp run --filter @vibevalley/site check

[group('site')]
site-build:
    vp run --filter @vibevalley/site build

[group('hook')]
commit-msg file:
    vpx scripts/docs/commit-msg.ts "{{ file }}"

[group('tool')]
dev-mac:
    cargo run -p vibevalley-mac

[group('tool')]
dev-server:
    cargo run -p vibevalley-server

[group('tool')]
vdp *args:
    vpx scripts/vdp/run.ts {{ args }}

[group('tool')]
perf-baseline *args:
    vpx scripts/vdp/run.ts perf-baseline --themes light {{ args }}

[group('tool')]
ui-gallery *args:
    vpx scripts/audit/ui-gallery.ts {{ args }}

[group('tool')]
nsh-install:
    sh scripts/release/install-nsh.sh 0.8.1

[group('tool')]
shim-test:
    swift test --package-path apps/shim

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
alpha *args:
    vpx scripts/release/alpha.ts {{ args }}

[group('release')]
package-mac *args:
    vpx scripts/release/package.ts {{ args }}

[group('release')]
site-deploy:
    vp run --filter @vibevalley/site deploy
