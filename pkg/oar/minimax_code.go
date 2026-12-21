package oar

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/acp"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	miniMaxCodeID       = "minimax-code"
	miniMaxClientID     = "mcode-public"
	miniMaxAudience     = "agent-backend"
	miniMaxReqScope     = "agent.default"
	miniMaxBuildEnv     = "prod"
	miniMaxNotStartedMs = 60_000
)

var (
	miniMaxVersionRE = regexp.MustCompile(`^(\d+\.\d+\.\d+(?:-[\dA-Za-z.+-]+)?)$`)
	miniMaxProfileRE = regexp.MustCompile(`^[A-Za-z0-9][\w.-]{0,63}$`)
	miniMaxDeviceRE  = regexp.MustCompile(`(?i)^(?:con|prn|aux|nul|com[1-9]|lpt[1-9])(?:\..*)?$`)
	miniMaxSensitive = regexp.MustCompile(`(?i)access[_-]?token|refresh[_-]?token|device[_-]?code|code[_-]?verifier`)
	miniMaxPercentRE = regexp.MustCompile(`^\s*(\d+(?:\.\d+)?)\s*%?\s*$`)
)

// MiniMaxRegion identifies the Global ("en") or China ("cn") MiniMax API endpoint.
type MiniMaxRegion string

const (
	MiniMaxRegionGlobal MiniMaxRegion = "en"
	MiniMaxRegionCN     MiniMaxRegion = "cn"
)

// MiniMaxCodeRuntime drives MiniMax Code (`mcode acp`), including installer-path discovery,
// startup prompt files, ACP model/effort catalog projection, and M-Plan account usage queries.
type MiniMaxCodeRuntime struct {
	apiOverride map[MiniMaxRegion]string
}

// NewMiniMaxCodeRuntime creates a MiniMaxCodeRuntime (`mcode acp`).
func NewMiniMaxCodeRuntime() *MiniMaxCodeRuntime {
	return &MiniMaxCodeRuntime{}
}

func (r *MiniMaxCodeRuntime) ID() string          { return miniMaxCodeID }
func (r *MiniMaxCodeRuntime) DisplayName() string { return "MiniMax Code" }
func (r *MiniMaxCodeRuntime) ProbesStartAgent() bool {
	return false
}

func (r *MiniMaxCodeRuntime) Capabilities() core.Capabilities {
	spec, _ := core.LookupRuntimeSpec(miniMaxCodeID)
	return spec.Capabilities
}

func (r *MiniMaxCodeRuntime) RefusedOptions() []core.RefusableOption {
	return core.RuntimeRefusedOptions(miniMaxCodeID)
}

// ReadMiniMaxCodeVersion parses `mcode --version` bare semver stdout (`0.8.8`).
func ReadMiniMaxCodeVersion(stdout string) (string, bool) {
	first := strings.TrimSpace(stdout)
	if idx := strings.IndexAny(first, "\r\n"); idx >= 0 {
		first = strings.TrimSpace(first[:idx])
	}
	m := miniMaxVersionRE.FindStringSubmatch(first)
	if len(m) < 2 {
		return "", false
	}
	return m[1], true
}

func miniMaxInstalledCandidates(goos, home, installDir string) []string {
	var dirs []string
	if trimmed := strings.TrimSpace(installDir); trimmed != "" {
		dirs = append(dirs, trimmed)
	}
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".minimax-code"))
	}
	seen := map[string]bool{}
	var out []string
	for _, d := range dirs {
		var p string
		if goos == "windows" {
			p = filepath.Join(d, "mcode.cmd")
		} else {
			p = filepath.Join(d, "bin", "mcode")
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func resolveMiniMaxBinary(explicit string) (string, bool) {
	if strings.TrimSpace(explicit) != "" {
		return strings.TrimSpace(explicit), true
	}
	if pinned := strings.TrimSpace(os.Getenv("OAR_MINIMAX_CODE_BIN")); pinned != "" {
		return pinned, true
	}
	if found, err := exec.LookPath("mcode"); err == nil && found != "" {
		return found, true
	}
	home, _ := os.UserHomeDir()
	for _, cand := range miniMaxInstalledCandidates(runtime.GOOS, home, os.Getenv("MCODE_INSTALL_DIR")) {
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand, true
		}
	}
	return "", false
}

func (r *MiniMaxCodeRuntime) Installation(ctx context.Context) core.Installation {
	bin, ok := resolveMiniMaxBinary("")
	if !ok {
		return core.Installation{Kind: core.InstallNotInstalled}
	}
	pCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	helpOut, err := exec.CommandContext(pCtx, bin, "acp", "--help").CombinedOutput()
	if err != nil || !strings.Contains(string(helpOut), "Agent Client Protocol") && !strings.Contains(strings.ToLower(string(helpOut)), "acp") {
		return core.Installation{
			Kind:   core.InstallUnusable,
			Path:   bin,
			Reason: "mcode acp subcommand is unavailable",
		}
	}
	verOut, err := exec.CommandContext(pCtx, bin, "--version").Output()
	var verPtr *string
	if err == nil {
		if v, okV := ReadMiniMaxCodeVersion(string(verOut)); okV {
			verPtr = &v
		} else if trimmed := strings.TrimSpace(string(verOut)); trimmed != "" {
			verPtr = &trimmed
		}
	}
	return core.Installation{
		Kind:    core.InstallAvailable,
		Version: verPtr,
		Path:    bin,
	}
}

func (r *MiniMaxCodeRuntime) acpRuntime(extraArgs ...string) *acp.AcpRuntime {
	args := append([]string{"acp"}, extraArgs...)
	return acp.NewAcpRuntime(acp.NewAcpAgentSpec(miniMaxCodeID, "MiniMax Code", "mcode", args...))
}

func (r *MiniMaxCodeRuntime) ListModels(ctx context.Context) ([]core.ModelInfo, error) {
	bin, ok := resolveMiniMaxBinary("")
	if !ok {
		return nil, core.NotAvailableError("mcode was not found on PATH or ~/.minimax-code")
	}
	spec := acp.NewAcpAgentSpec(miniMaxCodeID, "MiniMax Code", bin, "acp")
	return acp.NewAcpRuntime(spec).ListModels(ctx)
}

func (r *MiniMaxCodeRuntime) Open(ctx context.Context, opts core.SessionOptions) (core.Session, error) {
	if err := opts.Prepare(miniMaxCodeID); err != nil {
		return nil, err
	}
	if opts.AppendSystemPrompt != nil && strings.TrimSpace(*opts.AppendSystemPrompt) == "" {
		return nil, core.UnsupportedError("append_system_prompt", "MiniMax Code requires non-empty appended instructions")
	}
	if opts.BinPath == "" {
		if bin, ok := resolveMiniMaxBinary(""); ok {
			opts.BinPath = bin
		}
	}

	var extraArgs []string
	var promptDir string
	if opts.AppendSystemPrompt != nil {
		dir, err := core.PrivateDir("oar-minimax-code-prompts-")
		if err != nil {
			return nil, err
		}
		p, err := core.WriteSecretFile(dir, "append.txt", []byte(*opts.AppendSystemPrompt))
		if err != nil {
			_ = os.RemoveAll(dir)
			return nil, err
		}
		promptDir = dir
		extraArgs = append(extraArgs, "--append-system-prompt-file", p)
		// Clear AppendSystemPrompt so generic ACP handshake doesn't send duplicate systemPrompt metadata.
		opts.AppendSystemPrompt = nil
	}

	sess, err := r.acpRuntime(extraArgs...).Open(ctx, opts)
	if err != nil {
		if promptDir != "" {
			_ = os.RemoveAll(promptDir)
		}
		return nil, err
	}
	if promptDir != "" {
		if cs, ok := sess.(*core.CoreSession); ok {
			cs.OnDispose(func() { _ = os.RemoveAll(promptDir) })
		}
	}
	return sess, nil
}

// MiniMaxDataDirectory resolves mcode's data directory (`MINIMAX_PROFILE` / `MINIMAX_DATA_DIR` / `MAVIS_DATA_DIR` / `~/.minimax`).
func MiniMaxDataDirectory(getenv func(string) string, home string) (string, bool) {
	profile := strings.TrimSpace(getenv("MINIMAX_PROFILE"))
	if profile != "" {
		if !miniMaxProfileRE.MatchString(profile) || strings.Contains(profile, "..") || strings.HasSuffix(profile, ".") || miniMaxDeviceRE.MatchString(profile) {
			return "", false
		}
	}
	for _, key := range []string{"MINIMAX_DATA_DIR", "MAVIS_DATA_DIR"} {
		if dir := strings.TrimSpace(getenv(key)); dir != "" {
			abs, err := filepath.Abs(dir)
			if err != nil {
				return filepath.Clean(dir), true
			}
			return abs, true
		}
	}
	if home == "" {
		return "", false
	}
	if profile == "" || profile == "default" {
		return filepath.Join(home, ".minimax"), true
	}
	return filepath.Join(home, ".minimax-"+profile), true
}

func hasMiniMaxSensitiveKey(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return false
	}
	if trimmed[0] == '{' {
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) == nil {
			for k, v := range m {
				if miniMaxSensitive.MatchString(k) || hasMiniMaxSensitiveKey(v) {
					return true
				}
			}
		}
	} else if trimmed[0] == '[' {
		var arr []json.RawMessage
		if json.Unmarshal(raw, &arr) == nil && slices.ContainsFunc(arr, hasMiniMaxSensitiveKey) {
			return true
		}
	}
	return false
}

type miniMaxAuthState struct {
	SchemaVersion              int             `json:"schemaVersion"`
	Status                     string          `json:"status"`
	StoreKind                  string          `json:"storeKind"`
	ClientID                   string          `json:"clientId"`
	Audience                   string          `json:"audience"`
	BuildEnv                   string          `json:"buildEnv"`
	Region                     string          `json:"region"`
	Scopes                     []string        `json:"scopes"`
	Generation                 *int64          `json:"generation"`
	Refresh                    json.RawMessage `json:"refresh"`
	Authorization              json.RawMessage `json:"authorization"`
	RotationConflictGeneration *int64          `json:"rotationConflictGeneration"`
}

func readMiniMaxCredential(getenv func(string) string, home string, nowMs int64) (MiniMaxRegion, string, *core.AccountUsage) {
	unsupported := func(reason string) (MiniMaxRegion, string, *core.AccountUsage) {
		u := core.AccountUsage{Kind: core.AccountUsageUnsupported, Reason: reason}
		return "", "", &u
	}
	reauth := func(reason string) (MiniMaxRegion, string, *core.AccountUsage) {
		u := core.AccountUsage{Kind: core.AccountUsageReauthRequired, Reason: reason}
		return "", "", &u
	}

	dataDir, ok := MiniMaxDataDirectory(getenv, home)
	if !ok {
		return unsupported("auth_configuration_unavailable")
	}

	region := chooseMiniMaxRegion(dataDir, getenv)
	nsDir := filepath.Join(dataDir, "auth", miniMaxBuildEnv, string(region), miniMaxClientID)
	stateBytes, err := os.ReadFile(filepath.Join(nsDir, "auth-state.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return reauth("not_authenticated")
		}
		return unsupported("auth_configuration_unavailable")
	}
	if hasMiniMaxSensitiveKey(stateBytes) {
		return unsupported("auth_configuration_unavailable")
	}
	var st miniMaxAuthState
	if json.Unmarshal(stateBytes, &st) != nil {
		return unsupported("auth_configuration_unavailable")
	}
	if (st.SchemaVersion != 1 && st.SchemaVersion != 2) ||
		st.ClientID != miniMaxClientID || st.Audience != miniMaxAudience ||
		st.BuildEnv != miniMaxBuildEnv || st.Region != string(region) ||
		st.Generation == nil || *st.Generation < 0 ||
		len(st.Refresh) > 0 || len(st.Authorization) > 0 ||
		(st.RotationConflictGeneration != nil && *st.RotationConflictGeneration < 0) {
		return unsupported("auth_configuration_unavailable")
	}
	if st.StoreKind != "file" {
		return unsupported("unsupported_auth_storage")
	}
	switch st.Status {
	case "refreshing", "scope_upgrade_required", "expired":
		return reauth("access_token_expired")
	case "authenticated":
	default:
		return reauth("not_authenticated")
	}

	authHome := filepath.Join(dataDir, "auth")
	authFile := filepath.Join(nsDir, "auth.json")
	if runtime.GOOS != "windows" {
		// Verify private 0600/0700 ownership and permissions matching mcode's store validator.
		for _, dir := range []string{
			authHome,
			filepath.Join(authHome, miniMaxBuildEnv),
			filepath.Join(authHome, miniMaxBuildEnv, string(region)),
			nsDir,
		} {
			fi, lErr := os.Lstat(dir)
			if lErr != nil {
				if os.IsNotExist(lErr) {
					return reauth("credentials_missing")
				}
				return unsupported("unsupported_auth_storage")
			}
			if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 || fi.Mode().Perm() != 0o700 {
				return unsupported("unsupported_auth_storage")
			}
		}
		fi, lErr := os.Lstat(authFile)
		if lErr != nil {
			if os.IsNotExist(lErr) {
				return reauth("credentials_missing")
			}
			return unsupported("unsupported_auth_storage")
		}
		if !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 || fi.Mode().Perm()&0o400 == 0 {
			return unsupported("unsupported_auth_storage")
		}
	}

	storeBytes, err := os.ReadFile(authFile)
	if err != nil {
		if os.IsNotExist(err) {
			return reauth("credentials_missing")
		}
		return unsupported("auth_configuration_unavailable")
	}
	var store struct {
		SchemaVersion int `json:"schemaVersion"`
		Records       map[string]struct {
			SchemaVersion int      `json:"schemaVersion"`
			AccessToken   string   `json:"accessToken"`
			RefreshToken  string   `json:"refreshToken"`
			TokenType     string   `json:"tokenType"`
			ClientID      string   `json:"clientId"`
			Audience      string   `json:"audience"`
			Scopes        []string `json:"scopes"`
			ExpiresAtMs   *float64 `json:"expiresAtMs"`
			Generation    *int64   `json:"generation"`
		} `json:"records"`
	}
	if json.Unmarshal(storeBytes, &store) != nil || store.SchemaVersion != 1 || store.Records == nil {
		return unsupported("auth_configuration_unavailable")
	}
	for _, rec := range store.Records {
		if rec.SchemaVersion != 1 || rec.AccessToken == "" || rec.RefreshToken == "" || rec.TokenType != "Bearer" ||
			rec.ClientID != miniMaxClientID || rec.Audience != miniMaxAudience ||
			!slices.Contains(rec.Scopes, miniMaxReqScope) || rec.ExpiresAtMs == nil || rec.Generation == nil || *rec.Generation < 0 {
			return unsupported("auth_configuration_unavailable")
		}
	}

	sum := sha256.Sum256([]byte(authHome + "\x00" + miniMaxClientID))
	acctKey := fmt.Sprintf("com.minimax.mcode.oauth.%s.%s\x00%s",
		miniMaxBuildEnv, region, base64.RawURLEncoding.EncodeToString(sum[:]))
	rec, exists := store.Records[acctKey]
	if !exists {
		return reauth("credentials_missing")
	}
	if *rec.Generation != *st.Generation || int64(*rec.ExpiresAtMs) <= nowMs {
		return reauth("access_token_expired")
	}
	return region, rec.AccessToken, nil
}

func chooseMiniMaxRegion(dataDir string, getenv func(string) string) MiniMaxRegion {
	switch strings.TrimSpace(getenv("MAVIS_REGION")) {
	case "cn":
		return MiniMaxRegionCN
	case "en":
		return MiniMaxRegionGlobal
	}
	if prefBytes, err := os.ReadFile(filepath.Join(dataDir, "preferences", "mcode-region.json")); err == nil {
		var pref struct {
			Version int               `json:"version"`
			Regions map[string]string `json:"regions"`
		}
		if json.Unmarshal(prefBytes, &pref) == nil && pref.Version == 1 {
			switch pref.Regions[miniMaxBuildEnv] {
			case "cn":
				return MiniMaxRegionCN
			case "en":
				return MiniMaxRegionGlobal
			}
		}
	}
	signedInStates := map[string]bool{
		"authorizing": true, "authenticated": true, "refreshing": true, "scope_upgrade_required": true, "expired": true,
	}
	var matched []MiniMaxRegion
	for _, reg := range []MiniMaxRegion{MiniMaxRegionCN, MiniMaxRegionGlobal} {
		raw, err := os.ReadFile(filepath.Join(dataDir, "auth", miniMaxBuildEnv, string(reg), miniMaxClientID, "auth-state.json"))
		if err != nil {
			continue
		}
		var st miniMaxAuthState
		if json.Unmarshal(raw, &st) == nil && st.BuildEnv == miniMaxBuildEnv && st.Region == string(reg) && signedInStates[st.Status] {
			matched = append(matched, reg)
		}
	}
	if len(matched) == 1 {
		return matched[0]
	}
	tz := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(getenv("TZ")), ":"))
	switch tz {
	case "asia/shanghai", "asia/chongqing", "asia/harbin", "asia/urumqi", "asia/kashgar", "asia/beijing", "prc":
		return MiniMaxRegionCN
	default:
		return MiniMaxRegionGlobal
	}
}

func parseMiniMaxPercent(raw json.RawMessage) (float64, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0, false
	}
	var num float64
	if json.Unmarshal(raw, &num) == nil && !math.IsNaN(num) && !math.IsInf(num, 0) && num >= 0 {
		return num, true
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		m := miniMaxPercentRE.FindStringSubmatch(str)
		if len(m) >= 2 {
			v, err := strconv.ParseFloat(m[1], 64)
			if err == nil && v >= 0 {
				return v, true
			}
		}
	}
	return 0, false
}

// ProjectMiniMaxCodeUsage projects MiniMax's `/backend/account/token_plan/remains_percent` JSON payload.
func ProjectMiniMaxCodeUsage(payload json.RawMessage) (core.AccountUsage, error) {
	var root struct {
		BaseResp *struct {
			StatusCode *int `json:"status_code"`
		} `json:"base_resp"`
		ModelRemains []map[string]json.RawMessage `json:"model_remains"`
	}
	if err := json.Unmarshal(payload, &root); err != nil {
		return core.AccountUsage{}, core.ProtocolError("MiniMax usage response is not valid JSON")
	}
	if root.BaseResp != nil && root.BaseResp.StatusCode != nil {
		code := *root.BaseResp.StatusCode
		if code == 1004 || code == 1016 {
			return core.AccountUsage{Kind: core.AccountUsageReauthRequired, Reason: "credentials_rejected"}, nil
		}
		if code != 0 {
			return core.AccountUsage{}, core.ProtocolError(fmt.Sprintf("MiniMax usage endpoint answered status %d", code))
		}
	}
	if len(root.ModelRemains) == 0 {
		return core.AccountUsage{Kind: core.AccountUsageUnsupported, Reason: "quota_unavailable"}, nil
	}
	var general map[string]json.RawMessage
	for _, row := range root.ModelRemains {
		var name string
		if json.Unmarshal(row["model_name"], &name) == nil && name == "general" {
			general = row
			break
		}
	}
	if general == nil {
		return core.AccountUsage{Kind: core.AccountUsageUnsupported, Reason: "quota_unavailable"}, nil
	}

	type winSpec struct {
		id         string
		label      string
		durationMs uint64
		prefix     string
		endKey     string
		remainsKey string
	}
	specs := []winSpec{
		{id: "interval", label: "5-hour limit", durationMs: 5 * 3_600_000, prefix: "current_interval", endKey: "end_time", remainsKey: "remains_time"},
		{id: "weekly", label: "Weekly limit", durationMs: 7 * 86_400_000, prefix: "current_weekly", endKey: "weekly_end_time", remainsKey: "weekly_remains_time"},
	}

	var windows []core.UsageWindow
	sawUnlimited := false
	for _, sp := range specs {
		var status int
		if rawStatus, ok := general[sp.prefix+"_status"]; ok && json.Unmarshal(rawStatus, &status) == nil && status == 3 {
			sawUnlimited = true
			continue
		}
		used, okU := parseMiniMaxPercent(general[sp.prefix+"_used_percent"])
		total := 100.0
		okT := true
		if rawTotal, hasTotal := general[sp.prefix+"_total_percent"]; hasTotal && len(rawTotal) > 0 && string(rawTotal) != "null" {
			total, okT = parseMiniMaxPercent(rawTotal)
		}
		if !okU || !okT || total <= 0 {
			continue
		}
		ratio := min(max(used/total, 0), 1)
		if status == 2 {
			ratio = 1
		}
		var remains *float64
		if rawRem, ok := general[sp.remainsKey]; ok {
			var rv float64
			if json.Unmarshal(rawRem, &rv) == nil {
				remains = &rv
			}
		}
		started := ratio > 0 || remains == nil || *remains < float64(sp.durationMs)-miniMaxNotStartedMs
		var resetsAt *string
		if started {
			if rawEnd, ok := general[sp.endKey]; ok {
				var endEpoch float64
				if json.Unmarshal(rawEnd, &endEpoch) == nil && endEpoch > 0 {
					ms := int64(endEpoch)
					if endEpoch < 1e11 {
						ms = int64(endEpoch * 1000)
					}
					iso := time.UnixMilli(ms).UTC().Format(time.RFC3339)
					resetsAt = &iso
				}
			}
		}
		idCopy := sp.id
		durCopy := sp.durationMs
		windows = append(windows, core.UsageWindow{
			ID:         &idCopy,
			Label:      sp.label,
			UsedRatio:  ratio,
			ResetsAt:   resetsAt,
			DurationMs: &durCopy,
		})
	}
	if len(windows) == 0 && !sawUnlimited {
		return core.AccountUsage{}, core.ProtocolError("MiniMax usage response contains no usable windows")
	}
	return core.AccountUsage{
		Kind:        core.AccountUsageAvailable,
		RateLimited: false,
		Windows:     windows,
	}, nil
}

func (r *MiniMaxCodeRuntime) AccountUsage(ctx context.Context) (core.AccountUsage, error) {
	home, _ := os.UserHomeDir()
	region, token, snap := readMiniMaxCredential(os.Getenv, home, time.Now().UnixMilli())
	if snap != nil {
		return *snap, nil
	}
	baseURL := "https://api.minimax.io"
	if region == MiniMaxRegionCN {
		baseURL = "https://api.minimaxi.com"
	}
	if r.apiOverride != nil && r.apiOverride[region] != "" {
		baseURL = r.apiOverride[region]
	}

	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, baseURL+"/backend/account/token_plan/remains_percent", nil)
	if err != nil {
		return core.AccountUsage{}, core.IoError("failed to create MiniMax usage request")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return core.AccountUsage{}, core.IoError("failed to reach the MiniMax usage endpoint")
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return core.AccountUsage{Kind: core.AccountUsageReauthRequired, Reason: "credentials_rejected"}, nil
	case http.StatusNotFound:
		return core.AccountUsage{Kind: core.AccountUsageUnsupported, Reason: "endpoint_unavailable"}, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return core.AccountUsage{}, core.ProtocolError(fmt.Sprintf("MiniMax usage endpoint returned HTTP %d", resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return core.AccountUsage{}, core.IoError("MiniMax usage response body could not be read")
	}
	return ProjectMiniMaxCodeUsage(body)
}
