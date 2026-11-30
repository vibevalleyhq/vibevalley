BASE ?= origin/main
PKG ?=
SCENE ?= all
VDP_OUT ?= /tmp/vv-vdp

.PHONY: help fmt i18n gen ssot rust rust-clippy rust-test rust-changed rust-fast rust-audit rust-loom protocol protocol-write goldens ts mac mobile site docs check verify verify-fast pr-check vdp vdp-ui vdp-fast vdp-leaks dev-server dev-mac package-alpha package-alpha-dmg deadcode patrol comment-review bump build-alpha build-beta build-release

help:
	@printf '%s\n' \
		'  fmt              cargo fmt --all && vp check --fix --deny-warnings' \
		'  i18n             vp run i18n:gen && vpx scripts/gen/i18n.ts check' \
		'  gen              protocol-write + capabilities + primitives + icons:gen + i18n' \
		'  rust             cargo xtask check' \
		'  rust-clippy      cargo clippy --workspace --all-targets -- -D warnings' \
		'  rust-test        cargo nextest run --profile fast [PKG=<crate>]' \
		'  rust-changed     cargo xtask changed --base $(BASE)' \
		'  rust-fast        fmt --check + audit + changed --fast --skip-fmt [BASE=<ref>]' \
		'  rust-audit       cargo xtask audit (boundaries, ratchets, arch, UML strict, deps ui --strict)' \
		'  rust-loom        cargo xtask loom' \
		'  protocol         cargo xtask protocol' \
		'  protocol-write   cargo xtask protocol --write' \
		'  goldens          cargo xtask goldens --check' \
		'  ts               packages:build + vp check --deny-warnings + packages:test + vp test run' \
		'  mac              vp run mac:check' \
		'  mobile           vp run mobile:check' \
		'  site             vp run site:check && vp run site:build' \
		'  docs             vp run docs:verify' \
		'  check            rust + rust-audit + ts + docs' \
		'  verify           rust + rust-audit + protocol(--skip-goldens) + packages:build + mac:build-test + vp check + tests + docs' \
		'  verify-fast      rust-fast + protocol(--skip-goldens) + packages:build + mac:build-test + mobile:build-test + vp check + tests + docs [BASE=<ref>]' \
		'  pr-check         rust + rust-audit + protocol(--skip-goldens) + packages:build + mac:build-test + mobile:build-test + vp check + tests + docs + deadcode' \
		'  vdp              vp run vdp $(SCENE) --out $(VDP_OUT)' \
		'  vdp-ui           vp run vdp $(SCENE) --ui-only --out $(VDP_OUT)' \
		'  vdp-fast         vp run vdp $(SCENE) --skip-build --out $(VDP_OUT)' \
		'  vdp-leaks        vp run vdp leaks --skip-build --out $(VDP_OUT)' \
		'  dev-server       cargo run -p vibevalley-server' \
		'  dev-mac          cargo run -p vibevalley-mac' \
		'  package-alpha    vp run package:mac:alpha' \
		'  package-alpha-dmg vp run package:mac:alpha:dmg' \
		'  deadcode         vp run deadcode' \
		'  patrol           vp run patrol -- scan' \
		'  comment-review   vpx scripts/audit/comment-review.ts' \
		'  bump             vp run bump' \
		'  build-alpha      vp run build:alpha' \
		'  build-beta       vp run build:beta' \
		'  build-release    vp run build:release'

fmt:
	cargo fmt --all && vp check --fix --deny-warnings
i18n:
	vp run i18n:gen && vpx scripts/gen/i18n.ts check
gen:
	$(MAKE) protocol-write && vp run capabilities && vpx scripts/gen/primitives.ts && vp run icons:gen && $(MAKE) i18n
rust:
	cargo xtask check
rust-clippy:
	cargo clippy --workspace --all-targets -- -D warnings
rust-test:
	cargo nextest run --profile fast $(if $(PKG),-p $(PKG),--workspace)
rust-changed:
	cargo xtask changed --base $(BASE)
rust-fast:
	cargo fmt --all --check && cargo xtask audit && cargo xtask changed --base $(BASE) --fast --skip-fmt
rust-audit:
	cargo xtask audit
rust-loom:
	cargo xtask loom
protocol:
	cargo xtask protocol
protocol-write:
	cargo xtask protocol --write
goldens:
	cargo xtask goldens --check
ts:
	vp run packages:build && vp check --deny-warnings && vp run packages:test && vp test run
mac:
	vp run mac:check
mobile:
	vp run mobile:check
site:
	vp run site:check && vp run site:build
docs:
	vp run docs:verify
check:
	$(MAKE) rust && $(MAKE) rust-audit && $(MAKE) ts && $(MAKE) docs
ssot:
	vp run ssot
verify:
	$(MAKE) rust && $(MAKE) rust-audit && cargo xtask protocol --skip-goldens && vp run packages:build && vp run mac:build-test && vp check --deny-warnings && vp run packages:test && vp test run && vp run ssot && $(MAKE) docs
verify-fast:
	$(MAKE) rust-fast BASE=$(BASE) && cargo xtask protocol --skip-goldens && vp run packages:build && vp run mac:build-test && vp run mobile:build-test && vp check --deny-warnings && vp run packages:test && vp test run && vp run ssot && $(MAKE) docs
pr-check:
	$(MAKE) rust && $(MAKE) rust-audit && cargo xtask protocol --skip-goldens && vp run packages:build && vp run mac:build-test && vp run mobile:build-test && vp check --deny-warnings && vp run packages:test && vp test run && vp run ssot && $(MAKE) docs && $(MAKE) deadcode
vdp:
	vp run vdp $(SCENE) --out $(VDP_OUT)
vdp-ui:
	vp run vdp $(SCENE) --ui-only --out $(VDP_OUT)
vdp-fast:
	vp run vdp $(SCENE) --skip-build --out $(VDP_OUT)
vdp-leaks:
	vp run vdp leaks --skip-build --out $(VDP_OUT)
dev-server:
	cargo run -p vibevalley-server
dev-mac:
	cargo run -p vibevalley-mac
package-alpha:
	vp run package:mac:alpha
package-alpha-dmg:
	vp run package:mac:alpha:dmg
deadcode:
	vp run deadcode
patrol:
	vp run patrol -- scan
comment-review:
	vpx scripts/audit/comment-review.ts
bump:
	vp run bump
build-alpha:
	vp run build:alpha
build-beta:
	vp run build:beta
build-release:
	vp run build:release
