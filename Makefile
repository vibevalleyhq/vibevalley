# make is retired: every command is a `just` recipe (justfile). This file only points the old names at just,
# and runs nothing, so no command line lives here twice.

define guide
make is retired here; use just instead.

  make check / verify / verify-fast  ->  just check          (scoped by change)
  make pr-check                      ->  just pr
  make gen / protocol-write / i18n   ->  just gen
  make fmt                           ->  just fix
  make rust / ts / mac / mobile      ->  just check --only <lane>
  make vdp SCENE=x                   ->  just vdp x
  make dev-mac / dev-server          ->  just dev-mac / just dev-server
  make package-alpha                 ->  just package-alpha

  just --list        every atom and view, grouped
endef
export guide

.DEFAULT_GOAL := help
.PHONY: help
help:
	@printf '%s\n' "$$guide"

%:
	@printf '%s\n' "$$guide" >&2; exit 2
