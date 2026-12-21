package main

import (
	"fmt"
	"strings"
)

var domainEngines = []string{
	"internal/agent",
	"internal/note",
	"internal/media",
	"internal/connector",
	"internal/setting",
}

// checkDomainEngineIsolation enforces Design-It-Twice V3 horizontal isolation across
// the 5 deep stateful domain engines (internal/agent, internal/note[/engine],
// internal/media, internal/connector, internal/setting):
//   - No domain engine may import internal/server or any internal/server/* package.
//   - No domain engine may import a sibling domain engine, except the pure CAS leaf
//     internal/media/storage (used for attachment/cover/input blob I/O).
//   - Legacy internal/server/svc/* and internal/server/domains packages are forbidden.
func checkDomainEngineIsolation(pkgPath, rp, impRel string, isLocal bool, report *GuardReport) {
	if !isLocal {
		return
	}
	if isPkgOrSub(impRel, "internal/server/domains") || isPkgOrSub(impRel, "internal/server/svc") {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkgPath,
			Message: fmt.Sprintf("package %q must not import retired legacy package %q", rp, impRel),
			Fix:     "Use the 5 deep domain engines (internal/{agent,note/engine,media,connector,setting}) or flat handlers in internal/server.",
		})
		return
	}

	selfDomain := ""
	for _, dom := range domainEngines {
		if isPkgOrSub(rp, dom) {
			selfDomain = dom
			break
		}
	}
	if selfDomain == "" {
		return
	}

	if isPkgOrSub(impRel, "internal/server") {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkgPath,
			Message: fmt.Sprintf("domain engine %q must not import server package %q", rp, impRel),
			Fix:     "Inject narrow callbacks or interfaces into the domain engine Deps struct from internal/server.",
		})
		return
	}

	// Pure CAS leaf internal/media/storage is explicitly shareable across domain engines.
	if impRel == "internal/media/storage" || strings.HasPrefix(impRel, "internal/media/storage/") {
		return
	}

	for _, sibling := range domainEngines {
		if sibling != selfDomain && isPkgOrSub(impRel, sibling) {
			report.Violations = append(report.Violations, Violation{
				Rule:    "layer-dag",
				Package: pkgPath,
				Message: fmt.Sprintf("domain engine %q must not import sibling domain %q", rp, impRel),
				Fix:     "Coordinate multiple domain engines from internal/server (app/coordinator/orchestration/router).",
			})
		}
	}
}
