package main

import (
	"fmt"
	"strings"
)

// checkServerSvcIsolation enforces Design A horizontal isolation:
// L3 single-domain packages under internal/server/svc/<A> must not import
// sibling internal/server/svc/<B> or the legacy internal/server/domains bag.
func checkServerSvcIsolation(pkgPath, rp, impRel string, isLocal bool, report *GuardReport) {
	if !isLocal {
		return
	}
	rest, ok := strings.CutPrefix(rp, "internal/server/svc/")
	if !ok {
		return
	}
	selfSvc, _, _ := strings.Cut(rest, "/")
	if isPkgOrSub(impRel, "internal/server/domains") {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkgPath,
			Message: fmt.Sprintf("L3 service %q must not import legacy %q", rp, impRel),
			Fix:     "Inject narrow store/clock/callback dependencies directly into the service Deps struct.",
		})
		return
	}
	otherRest, ok := strings.CutPrefix(impRel, "internal/server/svc/")
	if !ok {
		return
	}
	otherSvc, _, _ := strings.Cut(otherRest, "/")
	if otherSvc != selfSvc {
		report.Violations = append(report.Violations, Violation{
			Rule:    "layer-dag",
			Package: pkgPath,
			Message: fmt.Sprintf("L3 service %q must not import sibling service %q", rp, impRel),
			Fix:     "Coordinate multiple L3 services from L4 internal/server (projector/orchestration/router).",
		})
	}
}
