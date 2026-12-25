package updater

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
)

// ChannelBundleNames lists the known VibeValley macOS .app bundle directory names.
var channelBundleNames = []string{
	"VibeValley.app",
	"VibeValley-Alpha.app",
	"VibeValley-Beta.app",
	"VibeValley-Dev.app",
}

// ChannelBundleIDs lists the known VibeValley macOS CFBundleIdentifier values.
var channelBundleIDs = []string{
	"dev.vibevalley.app",
	"dev.vibevalley.app.alpha",
	"dev.vibevalley.app.beta",
	"dev.vibevalley.app.dev",
}

// BundleRootOf returns the enclosing .app bundle directory if exePath lives inside one.
func bundleRootOf(exePath string) (string, bool) {
	const marker = ".app/Contents/MacOS/"
	norm := filepath.ToSlash(exePath)
	idx := strings.LastIndex(norm, marker)
	if idx < 0 {
		return "", false
	}
	return filepath.FromSlash(norm[:idx+len(".app")]), true
}

// ResolveFeedURL determines the active update feed URL from env override and Info.plist.
// GitHub Release auto-discovery is intentionally omitted; feeds must be explicitly configured
// via VIBEVALLEY_UPDATE_FEED or Info.plist VibeValleyUpdateFeed.
func resolveFeedURL(envFeed, plistFeed string, packaged bool, version string) string {
	asked := strings.TrimSpace(envFeed)
	if strings.EqualFold(asked, "off") {
		return ""
	}
	if asked != "" {
		return asked
	}
	if !packaged || version == "" || version == "0.0.0" {
		return ""
	}
	pf := strings.TrimSpace(plistFeed)
	if pf == "" {
		return ""
	}
	stage := releaseStageOf(version)
	if stage == "alpha" && strings.HasPrefix(pf, "file://") {
		return pf
	}
	if isValidHTTPSURL(pf) || isLoopbackHTTPURL(pf) {
		return pf
	}
	return ""
}

type parsedSemver struct {
	major int
	minor int
	patch int
	stage string // "" (stable), "beta", "alpha"
	pre   int
}

func parseReleaseSemver(raw string) (parsedSemver, bool) {
	v := strings.TrimSpace(raw)
	if v == "" || strings.Contains(v, "+") {
		return parsedSemver{}, false
	}
	core, pre, hasPre := strings.Cut(v, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return parsedSemver{}, false
	}
	major, err1 := parseStrictUint(parts[0])
	minor, err2 := parseStrictUint(parts[1])
	patch, err3 := parseStrictUint(parts[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return parsedSemver{}, false
	}
	out := parsedSemver{major: major, minor: minor, patch: patch}
	if hasPre {
		tag, numStr, ok := strings.Cut(pre, ".")
		if !ok || (tag != "alpha" && tag != "beta") {
			return parsedSemver{}, false
		}
		num, err := parseStrictUint(numStr)
		if err != nil {
			return parsedSemver{}, false
		}
		out.stage = tag
		out.pre = num
	}
	return out, true
}

func parseStrictUint(s string) (int, error) {
	if s == "" {
		return 0, errors.New("empty")
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return 0, errors.New("non-digit")
		}
	}
	return strconv.Atoi(s)
}

func stageRank(stage string) int {
	switch stage {
	case "alpha":
		return 1
	case "beta":
		return 2
	case "":
		return 3
	default:
		return 0
	}
}

// IsValidReleaseVersion reports whether v matches major.minor.patch[-alpha.N|-beta.N].
func isValidReleaseVersion(v string) bool {
	_, ok := parseReleaseSemver(v)
	return ok
}

// ReleaseStageOf returns "stable", "beta", "alpha", or "" if v is not a valid release version.
func releaseStageOf(v string) string {
	p, ok := parseReleaseSemver(v)
	if !ok {
		return ""
	}
	if p.stage == "" {
		return "stable"
	}
	return p.stage
}

// IsNewerVersion reports whether candidate is strictly newer than current using SemVer order.
func isNewerVersion(candidate, current string) bool {
	a, okA := parseReleaseSemver(candidate)
	b, okB := parseReleaseSemver(current)
	if !okA || !okB {
		return false
	}
	if a.major != b.major {
		return a.major > b.major
	}
	if a.minor != b.minor {
		return a.minor > b.minor
	}
	if a.patch != b.patch {
		return a.patch > b.patch
	}
	ra, rb := stageRank(a.stage), stageRank(b.stage)
	if ra != rb {
		return ra > rb
	}
	return a.pre > b.pre
}

// CurrentUpdateArch returns the normalized architecture tag used in release manifests.
func currentUpdateArchImpl() string {
	switch runtime.GOARCH {
	case "arm64":
		return "arm64"
	case "amd64":
		return "x64"
	default:
		return runtime.GOARCH
	}
}

func normalizeArch(arch string) string {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "arm64", "aarch64":
		return "arm64"
	case "x64", "amd64", "x86_64":
		return "x64"
	default:
		return strings.ToLower(strings.TrimSpace(arch))
	}
}

// FindBuildForArch selects the build entry matching arch (normalizing x64/amd64/x86_64).
func findBuildForArch(builds []ReleaseBuild, arch string) (*ReleaseBuild, bool) {
	want := normalizeArch(arch)
	for i := range builds {
		if normalizeArch(builds[i].Arch) == want {
			b := builds[i]
			return &b, true
		}
	}
	return nil, false
}

// CheckBundlePlacement validates whether bundlePath can be updated in place.
func checkBundlePlacement(bundlePath string, writable bool) (hostproto.UpdateManual, bool) {
	norm := filepath.ToSlash(bundlePath)
	if strings.Contains(norm, "/AppTranslocation/") {
		return hostproto.UpdateManualTranslocated, true
	}
	if strings.HasPrefix(norm, "/Volumes/") {
		return hostproto.UpdateManualDiskImage, true
	}
	if !writable {
		return hostproto.UpdateManualReadOnly, true
	}
	return "", false
}

// IsChannelBundleID reports whether id is one of the 4 known VibeValley channel bundle IDs.
func isChannelBundleID(id string) bool {
	return slices.Contains(channelBundleIDs, id)
}

// ValidUpdateBundleID checks that nextID is a known VibeValley channel ID and matches runningID.
func validUpdateBundleID(runningID, nextID string) bool {
	if !isChannelBundleID(nextID) {
		return false
	}
	if runningID != "" && runningID != nextID {
		return false
	}
	return true
}

// TeamIDFromCodesign parses TeamIdentifier from `codesign -dv --verbose=2` output.
// Returns "" for ad-hoc ("not set") or unsigned bundles.
func teamIDFromCodesign(output string) string {
	for line := range strings.SplitSeq(output, "\n") {
		if team, ok := strings.CutPrefix(line, "TeamIdentifier="); ok {
			team = strings.TrimSpace(team)
			if team != "" && team != "not set" {
				return team
			}
		}
	}
	return ""
}

// SameSigner enforces signing continuity between running and next bundles.
func sameSigner(runningTeam, nextTeam string, allowAdhoc bool) bool {
	if runningTeam != "" && nextTeam != "" {
		return runningTeam == nextTeam
	}
	if runningTeam == "" {
		return allowAdhoc
	}
	return false
}

// ResolveSiblingURL resolves a plain archive filename beside manifestURL without allowing
// path traversal, subdirectories, or cross-origin redirects.
func resolveSiblingURL(manifestURL, file string) (string, error) {
	if file == "" || file == "." || file == ".." ||
		strings.ContainsAny(file, "/\\?#@\x00") ||
		strings.Contains(file, "://") {
		return "", fmt.Errorf("%q: not a plain filename beside release.json", file)
	}
	if strings.HasPrefix(manifestURL, "file://") {
		manifestPath, err := localFilePathFromURL(manifestURL)
		if err != nil {
			return "", err
		}
		sibPath := filepath.Join(filepath.Dir(manifestPath), file)
		return (&url.URL{Scheme: "file", Path: filepath.ToSlash(sibPath)}).String(), nil
	}
	parsed, err := url.Parse(manifestURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return "", fmt.Errorf("invalid manifest URL %q", manifestURL)
	}
	dir := path.Dir(parsed.Path)
	if dir == "." || dir == "" {
		dir = "/"
	}
	parsed.Path = path.Join(dir, file)
	parsed.RawPath = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

// ExtractLoginPath extracts the shell PATH wrapped between __VV_PATH__ and __VV_END__.
func extractLoginPathImpl(output string) (string, bool) {
	_, rest, ok := strings.Cut(output, "__VV_PATH__")
	if !ok {
		return "", false
	}
	p, _, ok := strings.Cut(rest, "__VV_END__")
	if !ok || p == "" {
		return "", false
	}
	return p, true
}

// MergePathEntries merges existing PATH entries with login-shell PATH entries without duplicates,
// keeping unique existing entries first, then login entries.
func mergePathEntriesImpl(existing, login string) string {
	sep := string(os.PathListSeparator)
	splitClean := func(raw string) []string {
		var out []string
		for part := range strings.SplitSeq(raw, sep) {
			if part != "" {
				out = append(out, part)
			}
		}
		return out
	}
	existingParts := splitClean(existing)
	loginParts := splitClean(login)
	loginSet := make(map[string]bool, len(loginParts))
	for _, p := range loginParts {
		loginSet[p] = true
	}

	seen := make(map[string]bool, len(existingParts)+len(loginParts))
	merged := make([]string, 0, len(existingParts)+len(loginParts))
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			merged = append(merged, p)
		}
	}
	for _, p := range existingParts {
		if !loginSet[p] {
			add(p)
		}
	}
	for _, p := range loginParts {
		add(p)
	}
	for _, p := range existingParts {
		add(p)
	}
	return strings.Join(merged, sep)
}
