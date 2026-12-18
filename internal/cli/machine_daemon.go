package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/agent/machine/pool"
	"vibevalley.dev/vibevalley/internal/protocol"
	machineproto "vibevalley.dev/vibevalley/internal/protocol/machine"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

// MachineDaemonOptions configures the outbound WebSocket remote machine daemon.
type MachineDaemonOptions struct {
	ServerURL string
	Token     string
	MachineID string
	Name      string
	Workdir   string
	Ephemeral bool
	Registry  *oar.Registry
}

type daemonSession struct {
	id   string
	sess oarcore.Session
	seq  atomic.Uint64
}

func runMachineExec(ctx context.Context, client *Client, cmd MachineExecCmd) *Failure {
	if client.DryRun {
		return NoDryRun("machine exec")
	}
	command := strings.TrimSpace(strings.Join(cmd.Command, " "))
	if command == "" {
		return UsageFailure("MissingArgument", "command is required")
	}
	machineID := strings.TrimSpace(cmd.Machine)
	if machineID == "" {
		machineID = protocol.LocalMachineId
	}
	req := protocol.MachineExecInput{
		MachineId: machineID,
		Command:   command,
		Cwd:       cmd.Cwd,
		TimeoutMs: cmd.TimeoutMs,
	}
	var res protocol.MachineExecResult
	if fail := client.Ask(ctx, protocol.EndpointMachineExec.Op(), req, &res); fail != nil {
		return fail
	}
	client.Output.Show(res, func() string {
		var b strings.Builder
		if res.Stdout != "" {
			b.WriteString(res.Stdout)
			if !strings.HasSuffix(res.Stdout, "\n") {
				b.WriteString("\n")
			}
		}
		if res.Stderr != "" {
			b.WriteString(res.Stderr)
			if !strings.HasSuffix(res.Stderr, "\n") {
				b.WriteString("\n")
			}
		}
		if res.TimedOut {
			b.WriteString("[timed out]\n")
		}
		if res.Truncated {
			b.WriteString("[output truncated]\n")
		}
		if b.Len() == 0 {
			fmt.Fprintf(&b, "(exit %d, %dms)", res.ExitCode, res.DurationMs)
		}
		return strings.TrimRight(b.String(), "\n")
	})
	if res.ExitCode != 0 {
		return NewFailure(ExitOther, "ExecFailed", fmt.Sprintf("command exited with code %d", res.ExitCode))
	}
	return nil
}

func runMachineUp(ctx context.Context, client *Client, cmd MachineUpCmd) *Failure {
	if client.DryRun {
		return NoDryRun("machine up")
	}
	if cmd.PairURL != nil && cmd.Code != nil {
		return UsageFailure("ConflictingOption", "use either --pair-url or --code, not both")
	}

	reqName := ""
	if cmd.Name != nil {
		reqName = strings.TrimSpace(*cmd.Name)
	}
	if reqName == "" {
		reqName = DefaultDeviceName()
	}

	var serverURL, token string
	switch {
	case cmd.PairURL != nil:
		raw, _, fail := NonEmptyOpt(cmd.PairURL, "--pair-url")
		if fail != nil {
			return fail
		}
		parsed, fail := ParsePairURL(raw)
		if fail != nil {
			return fail
		}
		cfg, fail := exchangePairCode(ctx, client, parsed.Server, parsed.Code, reqName, protocol.ScopeRemoteMachine)
		if fail != nil {
			return fail
		}
		if _, saveFail := SaveAuth(client.Home, cfg); saveFail != nil {
			return saveFail
		}
		serverURL = cfg.Server
		token = cfg.Token.Expose()

	case cmd.Code != nil:
		code, _, fail := NonEmptyOpt(cmd.Code, "--code")
		if fail != nil {
			return fail
		}
		srv, fail := resolveTargetServerForLogin(client, "", "provide --server <URL> when pairing a machine with --code")
		if fail != nil {
			return fail
		}
		cfg, fail := exchangePairCode(ctx, client, srv, code, reqName, protocol.ScopeRemoteMachine)
		if fail != nil {
			return fail
		}
		if _, saveFail := SaveAuth(client.Home, cfg); saveFail != nil {
			return saveFail
		}
		serverURL = cfg.Server
		token = cfg.Token.Expose()

	default:
		if client.HasToken() {
			token = client.Token().Expose()
		}
		serverURL = strings.TrimSpace(client.ExplicitServer())
		if serverURL == "" {
			if stored := client.StoredAuth(); stored != nil && strings.TrimSpace(stored.Server) != "" {
				serverURL = strings.TrimSpace(stored.Server)
				if token == "" {
					token = stored.Token.Expose()
				}
			}
		}
		if strings.TrimSpace(serverURL) == "" || strings.TrimSpace(token) == "" {
			return UsageFailure("MissingAuth", "provide --server and --code/--token, or run `vibevalley-cli machine up --pair-url <url>` first")
		}
	}

	machineID := ""
	if cmd.MachineID != nil {
		machineID = strings.TrimSpace(*cmd.MachineID)
	}
	workdir := ""
	if cmd.Workdir != nil {
		workdir = strings.TrimSpace(*cmd.Workdir)
	}
	err := RunMachineDaemon(ctx, MachineDaemonOptions{
		ServerURL: serverURL,
		Token:     token,
		MachineID: machineID,
		Name:      reqName,
		Workdir:   workdir,
		Ephemeral: cmd.Ephemeral,
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		return NewFailure(ExitUnreachable, "MachineDaemon", err.Error())
	}
	return nil
}

// RunMachineDaemon connects to <ServerURL>/api/v1/machine/ws and serves remote OAR
// prompt sessions and bash executions until ctx is cancelled.
func RunMachineDaemon(ctx context.Context, opts MachineDaemonOptions) error {
	wsURL, err := buildMachineWSURL(opts.ServerURL)
	if err != nil {
		return err
	}
	machineID := sanitizeMachineID(opts.MachineID)
	if machineID == "" {
		host, _ := os.Hostname()
		machineID = sanitizeMachineID(host)
	}
	if machineID == "" {
		machineID = "remote-machine"
	}
	name := strings.TrimSpace(opts.Name)
	if name == "" {
		name = machineID
	}
	workdir := strings.TrimSpace(opts.Workdir)
	if workdir == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			workdir = home
		} else {
			workdir = os.TempDir()
		}
	}
	reg := opts.Registry
	if reg == nil {
		reg = oar.DefaultRuntimes()
	}

	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		connected, err := serveMachineWSOnce(ctx, wsURL, opts.Token, machineID, name, workdir, opts.Ephemeral, reg)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if connected {
			backoff = time.Second
		} else if err != nil && backoff < 30*time.Second {
			backoff = min(backoff*2, 30*time.Second)
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

type machineWSConn struct {
	conn      *kitnet.WSConn
	writeMu   sync.Mutex
	tasks     *kitcore.TaskGroup
	sessMu    sync.Mutex
	sessions  map[string]*daemonSession
	machineID string
	workdir   string
	reg       *oar.Registry
}

func sendMachineWSFrame(mc *machineWSConn, ctx context.Context, frame machineproto.MachineWireFrame) error {
	raw, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	mc.writeMu.Lock()
	defer mc.writeMu.Unlock()
	return mc.conn.WriteText(ctx, string(raw))
}

func shutdownMachineWSConn(mc *machineWSConn) {
	mc.tasks.Shutdown(3 * time.Second)
	mc.sessMu.Lock()
	all := make([]*daemonSession, 0, len(mc.sessions))
	for _, ds := range mc.sessions {
		all = append(all, ds)
	}
	clear(mc.sessions)
	mc.sessMu.Unlock()
	for _, ds := range all {
		dCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		ds.sess.Dispose(dCtx)
		cancel()
	}
}

func serveMachineWSOnce(
	ctx context.Context,
	wsURL, token, machineID, name, workdir string,
	ephemeral bool,
	reg *oar.Registry,
) (bool, error) {
	headers := http.Header{}
	if trimmed := strings.TrimSpace(token); trimmed != "" {
		headers.Set("Authorization", "Bearer "+trimmed)
	}
	conn, _, err := kitnet.DialWS(ctx, wsURL, &kitnet.WSDialOptions{Headers: headers})
	if err != nil {
		return false, err
	}
	defer func() { _ = conn.Close(1000, "daemon closing") }()
	conn.SetReadLimit(16 << 20)

	mc := &machineWSConn{
		conn:      conn,
		tasks:     kitcore.NewTaskGroup(ctx),
		sessions:  make(map[string]*daemonSession),
		machineID: machineID,
		workdir:   workdir,
		reg:       reg,
	}

	hello := machineproto.MachineWireFrame{
		Type: machineproto.MachineWireFrameTypeMachineHello,
		MachineHello: &machineproto.MachineHello{
			MachineId: machineID,
			Name:      name,
			Platform:  pool.CurrentPlatform(),
			Ephemeral: ephemeral,
			Runtimes:  probeDaemonRuntimes(ctx, reg),
		},
	}
	if err := sendMachineWSFrame(mc, ctx, hello); err != nil {
		return false, err
	}
	defer shutdownMachineWSConn(mc)

	connected := false
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return connected, err
		}
		var frame machineproto.MachineWireFrame
		if err := json.Unmarshal(data, &frame); err != nil {
			continue
		}
		dispatchMachineWSFrame(ctx, mc, frame, &connected)
	}
}

func dispatchMachineWSFrame(ctx context.Context, mc *machineWSConn, frame machineproto.MachineWireFrame, connected *bool) {
	switch frame.Type {
	case machineproto.MachineWireFrameTypeMachineHelloAck:
		*connected = true

	case machineproto.MachineWireFrameTypeMachinePing:
		if frame.MachinePing != nil {
			_ = sendMachineWSFrame(mc, ctx, machineproto.MachineWireFrame{
				Type:        machineproto.MachineWireFrameTypeMachinePong,
				MachinePong: &machineproto.MachinePong{Ts: frame.MachinePing.Ts},
			})
		}

	case machineproto.MachineWireFrameTypeMachineExec:
		if frame.MachineExec != nil {
			req := *frame.MachineExec
			mc.tasks.Go("machine.exec."+req.RequestId, func(execCtx context.Context) {
				handleMachineExecRequest(execCtx, mc, req)
			})
		}

	case machineproto.MachineWireFrameTypeMachineSessionOpen:
		if frame.MachineSessionOpen != nil {
			req := *frame.MachineSessionOpen
			mc.tasks.Go("machine.sess.open."+req.SessionId, func(openCtx context.Context) {
				handleMachineSessionOpen(openCtx, mc, req)
			})
		}

	case machineproto.MachineWireFrameTypeMachineSessionInput:
		if frame.MachineSessionInput != nil {
			req := *frame.MachineSessionInput
			mc.tasks.Go("machine.sess.input."+req.InputId, func(inCtx context.Context) {
				handleMachineSessionInput(inCtx, mc, req)
			})
		}
	}
}

func handleMachineExecRequest(ctx context.Context, mc *machineWSConn, req machineproto.MachineExec) {
	targetCwd := mc.workdir
	if req.Cwd != nil && strings.TrimSpace(*req.Cwd) != "" {
		targetCwd = strings.TrimSpace(*req.Cwd)
	}
	var timeout time.Duration
	if req.TimeoutMs != nil && *req.TimeoutMs > 0 {
		timeout = time.Duration(*req.TimeoutMs) * time.Millisecond
	}
	res, runErr := pool.RunLocalBash(ctx, pool.ExecRequest{
		Command: req.Command,
		Cwd:     targetCwd,
		Timeout: timeout,
	})
	var reply machineproto.MachineExecResult
	if runErr != nil {
		msg := runErr.Error()
		reply = machineproto.MachineExecResult{
			RequestId: req.RequestId,
			Ok:        false,
			Error:     &msg,
		}
	} else {
		reply = machineproto.MachineExecResult{
			RequestId:  req.RequestId,
			Ok:         true,
			Cwd:        res.Cwd,
			Stdout:     res.Stdout,
			Stderr:     res.Stderr,
			ExitCode:   res.ExitCode,
			DurationMs: res.DurationMs,
			TimedOut:   res.TimedOut,
			Truncated:  res.Truncated,
		}
	}
	_ = sendMachineWSFrame(mc, ctx, machineproto.MachineWireFrame{
		Type:              machineproto.MachineWireFrameTypeMachineExecResult,
		MachineExecResult: &reply,
	})
}

func sendMachineSessionOpenError(ctx context.Context, mc *machineWSConn, req machineproto.MachineSessionOpen, msg string) {
	_ = sendMachineWSFrame(mc, ctx, machineproto.MachineWireFrame{
		Type: machineproto.MachineWireFrameTypeMachineSessionOpened,
		MachineSessionOpened: &machineproto.MachineSessionOpened{
			RequestId: req.RequestId,
			SessionId: req.SessionId,
			Ok:        false,
			Error:     &msg,
		},
	})
}

func buildDaemonSessionOptions(rt oarcore.Runtime, req machineproto.MachineSessionOpen, defaultWorkdir string) (oarcore.SessionOptions, string) {
	cwd := defaultWorkdir
	if req.Workdir != nil && strings.TrimSpace(*req.Workdir) != "" {
		cwd = strings.TrimSpace(*req.Workdir)
	}
	var envVars []oarcore.EnvVar
	if len(req.Env) > 0 {
		envVars = make([]oarcore.EnvVar, 0, len(req.Env))
		for k, v := range req.Env {
			envVars = append(envVars, oarcore.EnvVar{Key: k, Value: v})
		}
	}
	opts := oarcore.SessionOptions{
		Cwd:            cwd,
		Model:          req.Model,
		Effort:         req.Effort,
		Env:            envVars,
		PermissionMode: oarcore.PermissionBypass,
	}
	if req.SystemPrompt != nil && strings.TrimSpace(*req.SystemPrompt) != "" {
		refused := rt.RefusedOptions()
		switch {
		case !slices.Contains(refused, oarcore.OptSystemPrompt):
			opts.SystemPrompt = req.SystemPrompt
		case !slices.Contains(refused, oarcore.OptAppendSystemPrompt):
			opts.AppendSystemPrompt = req.SystemPrompt
		}
	}
	return opts, cwd
}

func handleMachineSessionOpen(ctx context.Context, mc *machineWSConn, req machineproto.MachineSessionOpen) {
	rt := mc.reg.Get(req.RuntimeId)
	if rt == nil {
		sendMachineSessionOpenError(ctx, mc, req, fmt.Sprintf("runtime %q not found on machine %q", req.RuntimeId, mc.machineID))
		return
	}
	sessOpts, cwd := buildDaemonSessionOptions(rt, req, mc.workdir)
	sess, oErr := rt.Open(ctx, sessOpts)
	if oErr != nil {
		sendMachineSessionOpenError(ctx, mc, req, oErr.Error())
		return
	}
	ds := &daemonSession{id: req.SessionId, sess: sess}
	mc.sessMu.Lock()
	mc.sessions[req.SessionId] = ds
	mc.sessMu.Unlock()

	_ = sendMachineWSFrame(mc, ctx, machineproto.MachineWireFrame{
		Type: machineproto.MachineWireFrameTypeMachineSessionOpened,
		MachineSessionOpened: &machineproto.MachineSessionOpened{
			RequestId: req.RequestId,
			SessionId: req.SessionId,
			Ok:        true,
			Workdir:   &cwd,
		},
	})
	mc.tasks.Go("machine.sess.events."+req.SessionId, func(evCtx context.Context) {
		pumpDaemonSessionEvents(evCtx, mc, ds)
	})
}

func pumpDaemonSessionEvents(ctx context.Context, mc *machineWSConn, ds *daemonSession) {
	rx := ds.sess.Events()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-rx:
			if !ok {
				seq := ds.seq.Add(1)
				_ = sendMachineWSFrame(mc, ctx, machineproto.MachineWireFrame{
					Type: machineproto.MachineWireFrameTypeMachineSessionEvent,
					MachineSessionEvent: &machineproto.MachineSessionEvent{
						SessionId: ds.id,
						Seq:       seq,
						At:        time.Now().UnixMilli(),
						Terminal:  true,
					},
				})
				return
			}
			seq := ds.seq.Add(1)
			ev.Seq = seq
			rawEv, _ := json.Marshal(ev)
			terminal := ev.Kind.Type == oarcore.EventSessionEnded
			_ = sendMachineWSFrame(mc, ctx, machineproto.MachineWireFrame{
				Type: machineproto.MachineWireFrameTypeMachineSessionEvent,
				MachineSessionEvent: &machineproto.MachineSessionEvent{
					SessionId: ds.id,
					Seq:       seq,
					At:        time.Now().UnixMilli(),
					EventJson: string(rawEv),
					Terminal:  terminal,
				},
			})
			if terminal {
				return
			}
		}
	}
}

func handleMachineSessionInput(ctx context.Context, mc *machineWSConn, req machineproto.MachineSessionInput) {
	mc.sessMu.Lock()
	ds := mc.sessions[req.SessionId]
	mc.sessMu.Unlock()
	if ds == nil {
		msg := fmt.Sprintf("session %q not found", req.SessionId)
		_ = sendMachineWSFrame(mc, ctx, machineproto.MachineWireFrame{
			Type: machineproto.MachineWireFrameTypeMachineSessionAck,
			MachineSessionAck: &machineproto.MachineSessionAck{
				RequestId: req.RequestId,
				SessionId: req.SessionId,
				InputId:   req.InputId,
				Ok:        false,
				Error:     &msg,
			},
		})
		return
	}
	opErr := applyDaemonSessionInput(ctx, mc, ds, req)
	ack := machineproto.MachineSessionAck{
		RequestId: req.RequestId,
		SessionId: req.SessionId,
		InputId:   req.InputId,
		Ok:        opErr == nil,
	}
	if opErr != nil {
		msg := opErr.Error()
		ack.Error = &msg
	}
	_ = sendMachineWSFrame(mc, ctx, machineproto.MachineWireFrame{
		Type:              machineproto.MachineWireFrameTypeMachineSessionAck,
		MachineSessionAck: &ack,
	})
}

func applyDaemonSessionInput(ctx context.Context, mc *machineWSConn, ds *daemonSession, req machineproto.MachineSessionInput) error {
	text := ""
	if req.Text != nil {
		text = *req.Text
	}
	switch req.Kind {
	case machineproto.MachineInputKindPrompt:
		return ds.sess.Prompt(ctx, []oarcore.ContentBlock{oarcore.TextBlock(text)})
	case machineproto.MachineInputKindSteer:
		return ds.sess.Steer(ctx, []oarcore.ContentBlock{oarcore.TextBlock(text)})
	case machineproto.MachineInputKindQueue:
		if insp, ok := oarcore.InspectSession(ds.sess); ok {
			return insp.Queue(ctx, []oarcore.ContentBlock{oarcore.TextBlock(text)})
		}
		return oarcore.UnsupportedError(ds.sess.RuntimeID(), "queue")
	case machineproto.MachineInputKindAbort:
		return ds.sess.Abort(ctx)
	case machineproto.MachineInputKindSetConfig:
		return ds.sess.SetConfig(ctx, req.Model, req.Effort, nil)
	case machineproto.MachineInputKindDispose:
		ds.sess.Dispose(ctx)
		mc.sessMu.Lock()
		delete(mc.sessions, req.SessionId)
		mc.sessMu.Unlock()
		return nil
	default:
		return nil
	}
}

func probeDaemonRuntimes(ctx context.Context, reg *oar.Registry) []protocol.MachineRuntimeSummary {
	if reg == nil {
		return nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rts := reg.List()
	out := make([]protocol.MachineRuntimeSummary, 0, len(rts))
	for _, rt := range rts {
		inst := rt.Installation(probeCtx)
		available := inst.Kind == oarcore.InstallAvailable
		wireID := strings.TrimPrefix(rt.ID(), "acp:")
		caps := rt.Capabilities()
		var list []protocol.RuntimeCapability
		if caps.ModelSelection {
			list = append(list, protocol.RuntimeCapabilityListModels)
		}
		if caps.Usage {
			list = append(list, protocol.RuntimeCapabilityAccountUsage)
		}
		out = append(out, protocol.MachineRuntimeSummary{
			Id:           wireID,
			Label:        rt.DisplayName(),
			Models:       []protocol.ModelEntry{},
			Capabilities: list,
			Available:    available,
		})
	}
	return out
}

func buildMachineWSURL(rawServer string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawServer))
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("invalid server URL %q", rawServer)
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	case "ws", "wss":
	default:
		return "", fmt.Errorf("unsupported server URL scheme %q", u.Scheme)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/api/v1/machine/ws"
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

func sanitizeMachineID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	for i := 0; i < len(trimmed) && b.Len() < 120; i++ {
		ch := trimmed[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') ||
			ch == '-' || ch == '_' || ch == '.' || ch == ':' {
			b.WriteByte(ch)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" || out == protocol.LocalMachineId {
		return ""
	}
	return out
}
