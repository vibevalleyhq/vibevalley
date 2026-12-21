package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
	"vibevalley.dev/vibevalley/pkg/nativeabi"
)

func runSchema(client *Client, cmd SchemaCmd) *Failure {
	raw, err := protocol.ExportSchemaJSON(cmd.Format)
	if err != nil {
		return UsageFailure("InvalidSchemaFormat", err.Error())
	}
	client.Output.Show(raw, func() string { return string(raw) })
	return nil
}

// ── State command ────────────────────────────────────────────────────────────

type sliceSeqHeader struct {
	Seq int64 `json:"seq"`
}

func runState(ctx context.Context, client *Client, cmd StateCmd) *Failure {
	if cmd.Watch {
		if cmd.Slice == "" {
			return UsageFailure("MissingOption", "--watch requires --slice <board|sessions|collab|inbox|ops|farm>")
		}
		var timeout time.Duration
		if cmd.Timeout > 0 {
			timeout = time.Duration(cmd.Timeout) * time.Second
		}
		return client.SSE(ctx, "/api/v1/slice/"+cmd.Slice, timeout, func(data string) (bool, *Failure) {
			return true, showSliceJSON(client, cmd.Slice, data)
		})
	}

	if cmd.Slice != "" {
		text, fail := client.GetText(ctx, "/api/v1/slice/"+cmd.Slice+"?once=1")
		if fail != nil {
			return fail
		}
		return showSliceJSON(client, cmd.Slice, text)
	}

	// Assemble full SliceBundle across all 6 slices.
	slicesList := []string{"board", "sessions", "collab", "inbox", "ops", "farm"}
	rawSlices := make(map[string]json.RawMessage, len(slicesList))
	var maxSeq int64
	for _, kind := range slicesList {
		text, fail := client.GetText(ctx, "/api/v1/slice/"+kind+"?once=1")
		if fail != nil {
			return fail
		}
		raw := json.RawMessage(strings.TrimSpace(text))
		var hdr sliceSeqHeader
		if err := json.Unmarshal(raw, &hdr); err == nil && hdr.Seq > maxSeq {
			maxSeq = hdr.Seq
		}
		rawSlices[kind] = raw
	}
	bundle := struct {
		Seq      int64           `json:"seq"`
		Board    json.RawMessage `json:"board"`
		Sessions json.RawMessage `json:"sessions"`
		Collab   json.RawMessage `json:"collab"`
		Inbox    json.RawMessage `json:"inbox"`
		Ops      json.RawMessage `json:"ops"`
		Farm     json.RawMessage `json:"farm"`
	}{
		Seq:      maxSeq,
		Board:    rawSlices["board"],
		Sessions: rawSlices["sessions"],
		Collab:   rawSlices["collab"],
		Inbox:    rawSlices["inbox"],
		Ops:      rawSlices["ops"],
		Farm:     rawSlices["farm"],
	}
	client.Output.Show(bundle, func() string {
		return Line(fmt.Sprintf("seq %d", maxSeq), "slices 6")
	})
	return nil
}

func showSliceJSON(client *Client, kind, data string) *Failure {
	raw := json.RawMessage(strings.TrimSpace(data))
	var hdr sliceSeqHeader
	if err := json.Unmarshal(raw, &hdr); err != nil {
		return NewFailure(ExitOther, "Server", fmt.Sprintf("invalid %s slice JSON: %v", kind, err))
	}
	client.Output.Show(raw, func() string {
		return Line(kind, fmt.Sprintf("seq %d", hdr.Seq))
	})
	return nil
}

// ── Doctor command ───────────────────────────────────────────────────────────

type doctorCheck struct {
	Check     string          `json:"check"`
	OK        bool            `json:"ok"`
	Channel   string          `json:"channel,omitempty"`
	Home      string          `json:"home,omitempty"`
	Server    string          `json:"server,omitempty"`
	From      string          `json:"from,omitempty"`
	Path      string          `json:"path,omitempty"`
	Count     *int            `json:"count,omitempty"`
	Latest    string          `json:"latest,omitempty"`
	Version   string          `json:"version,omitempty"`
	Seq       *int64          `json:"seq,omitempty"`
	Installed []string        `json:"installed,omitempty"`
	Metrics   json.RawMessage `json:"metrics,omitempty"`
	Why       string          `json:"why,omitempty"`
	Next      []NextHint      `json:"next,omitempty"`
}

func (d doctorCheck) textLine() string {
	status := "ok"
	if !d.OK {
		status = "fail"
	}
	switch d.Check {
	case "home":
		return Line("home", status, d.Channel, d.Server, d.From, d.Home)
	case "logs":
		return Line("logs", status, d.Path, d.Why)
	case "crashes":
		if d.Latest != "" {
			return Line("crashes", status, fmt.Sprintf("%d report(s), latest: %s", *d.Count, d.Latest))
		}
		return Line("crashes", status, "none")
	case "server":
		return Line("server", status, d.Version, d.Why)
	case "state":
		if d.Seq != nil {
			return Line("state", status, fmt.Sprintf("seq %d", *d.Seq))
		}
		return Line("state", status, d.Why)
	case "runtimes":
		if len(d.Installed) > 0 {
			return Line("runtimes", status, strings.Join(d.Installed, ", "))
		}
		return Line("runtimes", status, d.Why)
	case "metrics":
		if d.OK {
			return Line("metrics", status, "snapshot collected")
		}
		return Line("metrics", status, d.Why)
	case "native_abi":
		if d.Count != nil && d.Why == "" {
			return Line("native_abi", status, fmt.Sprintf("%d symbols bound", *d.Count))
		}
		return Line("native_abi", status, d.Why)
	default:
		return Line(d.Check, status, d.Why)
	}
}

func runDoctor(ctx context.Context, client *Client, cmd DoctorCmd) *Failure {
	from := string(client.ServerSource)
	if client.ServerSource == ServerSourceFlag || client.ServerSource == ServerSourceEnv {
		from = "override"
	}
	checks := []doctorCheck{
		{
			Check:   "home",
			OK:      true,
			Channel: CurrentChannel(),
			Home:    client.Home,
			Server:  client.Server,
			From:    from,
		},
		doctorLogsCheck(client.Home),
		doctorCrashesCheck(client.Home),
		doctorNativeABICheck(),
	}

	health, fail := client.ProbeHealth(ctx)
	if fail != nil {
		checks = append(checks, doctorCheck{
			Check: "server",
			OK:    false,
			Why:   fail.Message,
		})
		renderDoctor(client, checks)
		return NewFailure(ExitUnreachable, "Doctor", fmt.Sprintf("server unreachable at %s", client.Server))
	}
	checks = append(checks, doctorCheck{
		Check:   "server",
		OK:      health.Ok,
		Version: health.Version,
	})

	timeoutSecs := cmd.Timeout
	if timeoutSecs < 1 {
		timeoutSecs = 5
	}
	var seq int64
	if sseFail := client.SSE(ctx, "/api/v1/slice/board", time.Duration(timeoutSecs)*time.Second, func(data string) (bool, *Failure) {
		var hdr sliceSeqHeader
		if err := json.Unmarshal([]byte(data), &hdr); err != nil {
			return false, NewFailure(ExitOther, "Server", err.Error())
		}
		seq = hdr.Seq
		return false, nil
	}); sseFail != nil {
		checks = append(checks, doctorCheck{Check: "state", OK: false, Why: sseFail.Message})
	} else {
		s := seq
		checks = append(checks, doctorCheck{Check: "state", OK: true, Seq: &s})
	}

	var runtimes []struct {
		ID           string          `json:"id"`
		Installation json.RawMessage `json:"installation"`
	}
	if rtFail := client.Ask(ctx, protocol.OpRuntimeList.Op(), nil, &runtimes); rtFail == nil {
		var installed []string
		for _, rt := range runtimes {
			if isRuntimeInstallationAvailable(rt.Installation) {
				installed = append(installed, rt.ID)
			}
		}
		if len(installed) == 0 {
			checks = append(checks, doctorCheck{Check: "runtimes", OK: false, Why: "no coding runtimes available"})
		} else {
			checks = append(checks, doctorCheck{Check: "runtimes", OK: true, Installed: installed})
		}
	}

	if cmd.Metrics {
		raw, mFail := client.AskRaw(ctx, protocol.OpDebugSnapshot.Op(), nil)
		if mFail != nil {
			checks = append(checks, doctorCheck{Check: "metrics", OK: false, Why: mFail.Message})
		} else {
			checks = append(checks, doctorCheck{Check: "metrics", OK: true, Metrics: raw})
		}
	}

	renderDoctor(client, checks)
	var failedNames []string
	for _, c := range checks {
		if !c.OK {
			failedNames = append(failedNames, c.Check)
		}
	}
	if len(failedNames) > 0 {
		return NewFailure(ExitOther, "Doctor", "checks failed: "+strings.Join(failedNames, ", "))
	}
	return nil
}

func renderDoctor(client *Client, checks []doctorCheck) {
	client.Output.Show(checks, func() string {
		return FormatList(checks, "", func(c doctorCheck) string { return c.textLine() })
	})
}

func isRuntimeInstallationAvailable(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var inst protocol.Installation
	if err := json.Unmarshal(raw, &inst); err == nil {
		return inst.Status == protocol.InstallationStatusAvailable
	}
	var statusObj struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &statusObj); err == nil && statusObj.Status != "" {
		return statusObj.Status == string(protocol.InstallationStatusAvailable)
	}
	var statusStr string
	if err := json.Unmarshal(raw, &statusStr); err == nil {
		return statusStr == string(protocol.InstallationStatusAvailable)
	}
	return false
}

func doctorLogsCheck(home string) doctorCheck {
	dir := filepath.Join(home, "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return doctorCheck{Check: "logs", OK: false, Why: fmt.Sprintf("cannot create %s: %v", dir, err)}
	}
	probe := filepath.Join(dir, ".doctor-write-probe")
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		return doctorCheck{Check: "logs", OK: false, Why: fmt.Sprintf("%s is not writable: %v", dir, err)}
	}
	_ = os.Remove(probe)
	return doctorCheck{Check: "logs", OK: true, Path: dir}
}

func doctorCrashesCheck(home string) doctorCheck {
	dir := filepath.Join(home, "crash")
	entries, _ := os.ReadDir(dir)
	var reports []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".txt") {
			reports = append(reports, filepath.Join(dir, e.Name()))
		}
	}
	slices.Sort(reports)
	n := len(reports)
	latest := ""
	if n > 0 {
		latest = reports[n-1]
	}
	return doctorCheck{Check: "crashes", OK: true, Count: &n, Latest: latest}
}

func doctorNativeABICheck() doctorCheck {
	return evaluateNativeABIReports(nativeabi.RunProbes())
}

func evaluateNativeABIReports(reports []nativeabi.ProbeReport) doctorCheck {
	ok := true
	totalBound := 0
	var coreFailures []string
	var degradedNotes []string

	for _, rep := range reports {
		totalBound += rep.Bound
		if rep.Subsystem == "os.core" {
			if !rep.Available || len(rep.Missing) > 0 {
				ok = false
				switch {
				case len(rep.Missing) > 0:
					coreFailures = append(coreFailures, fmt.Sprintf("%s missing %s", rep.Subsystem, strings.Join(rep.Missing, ", ")))
				case rep.Detail != "":
					coreFailures = append(coreFailures, fmt.Sprintf("%s: %s", rep.Subsystem, rep.Detail))
				default:
					coreFailures = append(coreFailures, rep.Subsystem+" unavailable")
				}
			} else if rep.Degraded && rep.Detail != "" {
				degradedNotes = append(degradedNotes, fmt.Sprintf("%s (%s)", rep.Subsystem, rep.Detail))
			}
			continue
		}

		if !rep.Available || rep.Degraded || len(rep.Missing) > 0 {
			switch {
			case len(rep.Missing) > 0:
				degradedNotes = append(degradedNotes, fmt.Sprintf("%s degraded (missing: %s)", rep.Subsystem, strings.Join(rep.Missing, ", ")))
			case rep.Detail != "":
				degradedNotes = append(degradedNotes, fmt.Sprintf("%s degraded (%s)", rep.Subsystem, rep.Detail))
			default:
				degradedNotes = append(degradedNotes, rep.Subsystem+" degraded")
			}
		}
	}

	whyParts := make([]string, 0, len(coreFailures)+len(degradedNotes))
	whyParts = append(whyParts, coreFailures...)
	whyParts = append(whyParts, degradedNotes...)

	return doctorCheck{
		Check: "native_abi",
		OK:    ok,
		Count: &totalBound,
		Why:   strings.Join(whyParts, "; "),
	}
}

// ── Setting & VDP Debug commands ─────────────────────────────────────────────

type settingUpdateReq struct {
	Locale         *string `json:"locale,omitempty"`
	DeepseekAPIKey *string `json:"deepseekApiKey,omitempty"`
	GithubToken    *string `json:"githubToken,omitempty"`
}

func runSetting(ctx context.Context, client *Client, action string, fields SettingFields) *Failure {
	switch action {
	case "setting get":
		return callRawPrint(ctx, client, protocol.OpSettingGet.Op(), nil)
	case "setting update":
		req := settingUpdateReq{Locale: fields.Locale, DeepseekAPIKey: fields.DeepSeekKey, GithubToken: fields.GitHubToken}
		return client.Mutate(ctx, "setting update", protocol.OpSettingUpdate.Op(), "", req, nil, nil)
	case "setting validate":
		req := settingUpdateReq{Locale: fields.Locale, DeepseekAPIKey: fields.DeepSeekKey, GithubToken: fields.GitHubToken}
		return callRawPrint(ctx, client, protocol.OpSettingValidate.Op(), req)
	default:
		return UsageFailure("UnknownSubcommand", action)
	}
}

var discoverLocalVDPEndpoints = env.DiscoverLocalDebugEndpoints

func discoverVDPList(client *Client) []vdpproto.VdpEndpointInfo {
	var extra []string
	if client != nil && strings.TrimSpace(client.Home) != "" {
		extra = []string{client.Home}
	}
	return discoverLocalVDPEndpoints(extra)
}

func resolveLiveVDPEndpoint(client *Client) (vdpproto.VdpEndpointInfo, *Failure) {
	eps := discoverVDPList(client)
	if len(eps) == 0 {
		return vdpproto.VdpEndpointInfo{}, NewFailure(ExitUnreachable, "VDP", "no live VibeValley VDP debug endpoint discovered")
	}
	return eps[0], nil
}

type vdpCommandRequest struct {
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type vdpCommandResponse struct {
	ID     string          `json:"id"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func vdpHTTPDo(ctx context.Context, method, endpointURL, token string, body []byte) ([]byte, *Failure) {
	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpointURL, bodyReader)
	if err != nil {
		return nil, NewFailure(ExitOther, "VDP", fmt.Sprintf("build VDP request: %v", err))
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	httpClient := &http.Client{Timeout: 10 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, NewFailure(ExitUnreachable, "VDP", fmt.Sprintf("VDP endpoint unreachable at %s: %v", endpointURL, err))
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONResponseBytes))
	if err != nil {
		return nil, NewFailure(ExitOther, "VDP", fmt.Sprintf("read VDP response: %v", err))
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, NewFailure(ExitRefused, "VDP", fmt.Sprintf("VDP unauthorized (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw))))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, NewFailure(ExitOther, "VDP", fmt.Sprintf("VDP HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw))))
	}
	return raw, nil
}

func showPrettyJSON(client *Client, raw json.RawMessage) {
	trimmed := json.RawMessage(bytes.TrimSpace(raw))
	if len(trimmed) == 0 {
		trimmed = json.RawMessage("null")
	}
	client.Output.Show(trimmed, func() string {
		var buf bytes.Buffer
		if json.Indent(&buf, trimmed, "", "  ") == nil {
			return buf.String()
		}
		return string(trimmed)
	})
}

func runDebugDiscover(client *Client) *Failure {
	eps := discoverVDPList(client)
	if len(eps) == 0 {
		return NewFailure(ExitUnreachable, "VDP", "no live VibeValley VDP debug endpoint discovered")
	}
	versions := make([]vdpproto.VdpVersionInfo, 0, len(eps))
	for _, ep := range eps {
		versions = append(versions, ep.VersionInfo())
	}
	client.Output.Show(versions, func() string {
		return FormatList(versions, "", func(v vdpproto.VdpVersionInfo) string {
			return Line(v.Channel, fmt.Sprintf("pid %d", v.Pid), v.HttpUrl, v.AutomationSocket, v.AppVersion)
		})
	})
	return nil
}

func runDebugHTTPGet(ctx context.Context, client *Client, path string) *Failure {
	ep, fail := resolveLiveVDPEndpoint(client)
	if fail != nil {
		return fail
	}
	raw, fail := vdpHTTPDo(ctx, http.MethodGet, strings.TrimRight(ep.HttpUrl, "/")+path, ep.Token, nil)
	if fail != nil {
		return fail
	}
	showPrettyJSON(client, json.RawMessage(raw))
	return nil
}

func runDebugVDPCall(ctx context.Context, client *Client, method, params string) *Failure {
	method = strings.TrimSpace(method)
	if method == "" {
		return UsageFailure("MissingArgument", "VDP method name is required")
	}
	var rawParams json.RawMessage
	if trimmed := strings.TrimSpace(params); trimmed != "" {
		if !json.Valid([]byte(trimmed)) {
			return UsageFailure("InvalidJSON", "VDP params must be valid JSON")
		}
		rawParams = json.RawMessage(trimmed)
	}
	ep, fail := resolveLiveVDPEndpoint(client)
	if fail != nil {
		return fail
	}
	payload, err := json.Marshal(vdpCommandRequest{
		ID:     "cli-1",
		Method: method,
		Params: rawParams,
	})
	if err != nil {
		return NewFailure(ExitOther, "VDP", fmt.Sprintf("encode VDP request: %v", err))
	}
	raw, fail := vdpHTTPDo(ctx, http.MethodPost, strings.TrimRight(ep.HttpUrl, "/")+"/vdp", ep.Token, payload)
	if fail != nil {
		return fail
	}
	var resp vdpCommandResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return NewFailure(ExitOther, "VDP", fmt.Sprintf("decode VDP response: %v", err))
	}
	if !resp.OK {
		msg := strings.TrimSpace(resp.Error)
		if msg == "" {
			msg = fmt.Sprintf("VDP method %s failed", method)
		}
		return NewFailure(ExitOther, "VDP", msg)
	}
	showPrettyJSON(client, resp.Result)
	return nil
}
