package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"vibevalley.dev/vibevalley/pkg/agent"
	"vibevalley.dev/vibevalley/pkg/agent/tools"

	"github.com/MoeForge/moejs"
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/js"
)

const (
	defaultPluginTimeout   = 5 * time.Second
	defaultPluginMemoryMB  = 32
	defaultPluginSourceCap = 512 << 10
	defaultPluginOutputCap = 256 << 10
)

type actorJob struct {
	ctx  context.Context
	fn   func(rt *moejs.Runtime) error
	done chan error
}

type jsToolRecord struct {
	spec        ai.ToolSpec
	replaySafe  bool
	readOnly    bool
	destructive bool
	fn          moejs.Value
}

type jsCommandRecord struct {
	name        string
	description string
	usage       string
	fn          moejs.Value
}

// Plugin is a live, capability-sandboxed Vivian JS/TS plugin implementing agent.Extension.
// All moejs VM calls execute serially on a dedicated single-goroutine actor.
type Plugin struct {
	agent.BaseExtension

	manifest Manifest
	rootDir  string
	caps     map[Capability]bool

	sb       *js.Sandbox
	tasks    *kitcore.TaskGroup
	jobs     chan actorJob
	stopOnce sync.Once
	stopped  chan struct{}
	done     chan struct{}

	tools    []jsToolRecord
	sections []agent.PromptSection
	commands []jsCommandRecord
	hooks    map[string][]moejs.Value
}

// LoadDir loads a Vivian plugin from dir (reading optional plugin.json and index.ts/index.js).
func LoadDir(ctx context.Context, dir string, host HostConfig) (*Plugin, error) {
	manifest, absDir, err := LoadManifest(dir)
	if err != nil {
		return nil, err
	}
	entryPath := filepath.Join(absDir, filepath.FromSlash(manifest.Entry))
	raw, err := os.ReadFile(entryPath)
	if err != nil {
		return nil, fmt.Errorf("vivianplugin %q: read %s: %w", manifest.Name, manifest.Entry, err)
	}
	return loadPlugin(ctx, manifest, absDir, string(raw), host)
}

// LoadSource loads an in-memory Vivian JS/TS plugin source (useful for tests or embedded plugins).
func LoadSource(ctx context.Context, manifest Manifest, source string, host HostConfig) (*Plugin, error) {
	if strings.TrimSpace(manifest.Name) == "" {
		return nil, fmt.Errorf("vivianplugin: manifest name is required")
	}
	if strings.TrimSpace(manifest.Entry) == "" {
		manifest.Entry = "index.ts"
	}
	if len(manifest.Capabilities) == 0 {
		manifest.Capabilities = append([]Capability(nil), DefaultSafeCapabilities...)
	}
	return loadPlugin(ctx, manifest, "", source, host)
}

func loadPlugin(ctx context.Context, manifest Manifest, absDir, entrySource string, host HostConfig) (*Plugin, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	limits := normalizePluginLimits(manifest, host.Limits)
	sb, err := js.New(js.Options{Limits: limits})
	if err != nil {
		return nil, fmt.Errorf("vivianplugin %q: create sandbox: %w", manifest.Name, err)
	}

	kv := host.KV
	if kv == nil {
		kv = NewMemoryKVStore()
	}

	p := &Plugin{
		manifest: manifest,
		rootDir:  absDir,
		caps:     host.effectiveCaps(manifest.Capabilities),
		sb:       sb,
		tasks:    kitcore.NewTaskGroup(context.Background()),
		jobs:     make(chan actorJob, 16),
		stopped:  make(chan struct{}),
		done:     make(chan struct{}),
		hooks:    make(map[string][]moejs.Value),
	}

	p.tasks.Go("vivian-plugin-actor:"+manifest.Name, func(_ context.Context) {
		p.actorLoop()
	})

	initErr := p.runOnActor(ctx, func(rt *moejs.Runtime) error {
		vivianVal, err := p.buildVivianAPI(host, kv)
		if err != nil {
			return err
		}
		if err := p.sb.SetGlobal("vivian", vivianVal); err != nil {
			return err
		}
		entryMod, err := compilePluginModule(ctx, manifest.Entry, entrySource)
		if err != nil {
			return err
		}
		linked, err := linkPluginGraph(ctx, absDir, entryMod)
		if err != nil {
			return err
		}
		if err := rt.Load(linked); err != nil {
			return formatMoEJSErr(rt, err)
		}
		if defVal, ok := rt.Export("default"); ok && !defVal.IsUndefined() && !defVal.IsNull() {
			if _, err := rt.CallFunction(defVal, moejs.Undefined(), vivianVal); err != nil {
				if !errors.Is(err, moejs.ErrNotCallable) {
					return formatMoEJSErr(rt, err)
				}
			}
		}
		return nil
	})
	if initErr != nil {
		p.Close()
		return nil, fmt.Errorf("vivianplugin %q: init: %w", manifest.Name, initErr)
	}
	return p, nil
}

func normalizePluginLimits(m Manifest, base js.Limits) js.Limits {
	lim := base
	if lim.Timeout <= 0 {
		if m.TimeoutMS > 0 {
			lim.Timeout = time.Duration(m.TimeoutMS) * time.Millisecond
		} else {
			lim.Timeout = defaultPluginTimeout
		}
	}
	if lim.MaxMemoryBytes <= 0 {
		if m.MaxMemoryMB > 0 {
			lim.MaxMemoryBytes = m.MaxMemoryMB << 20
		} else {
			lim.MaxMemoryBytes = defaultPluginMemoryMB << 20
		}
	}
	if lim.MaxSourceBytes <= 0 {
		lim.MaxSourceBytes = defaultPluginSourceCap
	}
	if lim.MaxOutputBytes <= 0 {
		lim.MaxOutputBytes = defaultPluginOutputCap
	}
	return lim.Normalize()
}

func (p *Plugin) actorLoop() {
	defer close(p.done)
	for {
		select {
		case <-p.stopped:
			return
		case job := <-p.jobs:
			if job.ctx.Err() != nil {
				job.done <- job.ctx.Err()
				continue
			}
			_, err := p.sb.Run(job.ctx, func(rt *moejs.Runtime) (moejs.Value, error) {
				return moejs.Undefined(), job.fn(rt)
			})
			job.done <- err
		}
	}
}

func (p *Plugin) runOnActor(ctx context.Context, fn func(rt *moejs.Runtime) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	job := actorJob{
		ctx:  ctx,
		fn:   fn,
		done: make(chan error, 1),
	}
	select {
	case <-p.stopped:
		return fmt.Errorf("vivianplugin %q: plugin is closed", p.manifest.Name)
	case <-ctx.Done():
		return ctx.Err()
	case p.jobs <- job:
	}
	select {
	case err := <-job.done:
		return err
	case <-p.stopped:
		return fmt.Errorf("vivianplugin %q: plugin closed while executing", p.manifest.Name)
	case <-ctx.Done():
		p.sb.Interrupt(js.ErrCancelled, "plugin execution cancelled")
		select {
		case <-job.done:
		case <-time.After(200 * time.Millisecond):
		}
		return ctx.Err()
	}
}

// Close shuts down the plugin's dedicated actor goroutine.
func (p *Plugin) Close() {
	if p == nil {
		return
	}
	p.stopOnce.Do(func() {
		p.sb.Interrupt(js.ErrCancelled, "plugin closed")
		close(p.stopped)
		if p.tasks != nil {
			_ = p.tasks.Shutdown(time.Second)
		}
	})
	<-p.done
}

// Manifest returns the plugin's parsed manifest.
func (p *Plugin) Manifest() Manifest { return p.manifest }

// GrantedCapabilities returns a sorted copy of capabilities granted by the host.
func (p *Plugin) GrantedCapabilities() []Capability {
	out := make([]Capability, 0, len(p.caps))
	for _, c := range AllCapabilities {
		if p.caps[c] {
			out = append(out, c)
		}
	}
	return out
}

// Name implements agent.Extension.
func (p *Plugin) Name() string {
	return "vivian.plugin." + p.manifest.Name
}

// Tools implements agent.Extension.
func (p *Plugin) Tools() []tools.Tool {
	if len(p.tools) == 0 {
		return nil
	}
	out := make([]tools.Tool, len(p.tools))
	for i := range p.tools {
		out[i] = &jsPluginTool{plugin: p, rec: p.tools[i]}
	}
	return out
}

// Sections implements agent.Extension.
func (p *Plugin) Sections() []agent.PromptSection {
	if len(p.sections) == 0 {
		return nil
	}
	out := make([]agent.PromptSection, len(p.sections))
	copy(out, p.sections)
	return out
}

// Commands implements agent.Extension.
func (p *Plugin) Commands() []agent.SlashCommand {
	if len(p.commands) == 0 {
		return nil
	}
	out := make([]agent.SlashCommand, len(p.commands))
	for i := range p.commands {
		rec := p.commands[i]
		out[i] = agent.SlashCommand{
			Name:        rec.name,
			Description: rec.description,
			Usage:       rec.usage,
			Run: func(ctx context.Context, args string, cctx *agent.CommandContext) (agent.CommandResult, error) {
				return p.invokeCommand(ctx, rec, args, cctx)
			},
		}
	}
	return out
}

func (p *Plugin) buildVivianAPI(host HostConfig, kv KVStore) (moejs.Value, error) {
	b := p.sb.NewObject()
	b.SetString("name", p.manifest.Name)
	b.SetString("version", p.manifest.Version)
	b.SetObject("fs", buildFSObject(p.sb, host.WorkspaceRoot, p.caps[CapFSRead], p.caps[CapFSWrite]))
	b.SetObject("kv", buildKVObject(p.sb, p.manifest.Name, kv, p.caps[CapKV]))
	b.SetObject("ui", buildUIObject(p.sb, host.UI, p.caps[CapUI]))
	b.SetObject("log", buildLogObject(p.sb, p.manifest.Name, host.Logger))
	b.SetObject("browser", buildBrowserObject(p.sb, host.Browser, p.caps[CapBrowserRead], p.caps[CapBrowserAct]))
	b.SetObject("computer", buildComputerObject(p.sb, host.Computer, p.caps[CapComputerObserve], p.caps[CapComputerAct]))

	b.SetFunc("registerTool", func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if !p.caps[CapTools] {
			return moejs.Undefined(), fmt.Errorf("capability %q not granted", CapTools)
		}
		if len(args) == 0 || !args[0].IsObject() {
			return moejs.Undefined(), fmt.Errorf("vivian.registerTool expects an object")
		}
		rt := p.sb.Runtime()
		obj := args[0]
		nameVal, _ := rt.Get(obj, "name")
		descVal, _ := rt.Get(obj, "description")
		paramsVal, _ := rt.Get(obj, "parameters")
		replayVal, _ := rt.Get(obj, "replaySafe")
		readOnlyVal, _ := rt.Get(obj, "readOnly")
		destructiveVal, _ := rt.Get(obj, "destructive")
		execVal, _ := rt.Get(obj, "execute")

		name := strings.TrimSpace(nameVal.String())
		if name == "" || nameVal.IsUndefined() {
			return moejs.Undefined(), fmt.Errorf("vivian.registerTool: tool name is required")
		}
		if execVal.IsUndefined() || execVal.IsNull() {
			return moejs.Undefined(), fmt.Errorf("vivian.registerTool(%q): execute function is required", name)
		}
		schema := json.RawMessage(`{"type":"object","properties":{}}`)
		if !paramsVal.IsUndefined() && !paramsVal.IsNull() {
			enc, err := rt.AppendJSON(nil, paramsVal)
			if err != nil {
				return moejs.Undefined(), fmt.Errorf("vivian.registerTool(%q): parameters must be JSON-serializable: %w", name, err)
			}
			schema = json.RawMessage(enc)
		}
		desc := ""
		if !descVal.IsUndefined() && !descVal.IsNull() {
			desc = descVal.String()
		}
		p.tools = append(p.tools, jsToolRecord{
			spec: ai.ToolSpec{
				Name:        name,
				Description: desc,
				Parameters:  schema,
			},
			replaySafe:  replayVal.AsBool(),
			readOnly:    readOnlyVal.AsBool(),
			destructive: destructiveVal.AsBool(),
			fn:          execVal,
		})
		return moejs.Undefined(), nil
	})

	b.SetFunc("addSection", func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if !p.caps[CapSections] {
			return moejs.Undefined(), fmt.Errorf("capability %q not granted", CapSections)
		}
		if len(args) == 0 || !args[0].IsObject() {
			return moejs.Undefined(), fmt.Errorf("vivian.addSection expects an object")
		}
		rt := p.sb.Runtime()
		obj := args[0]
		keyVal, _ := rt.Get(obj, "key")
		if keyVal.IsUndefined() || keyVal.IsNull() {
			keyVal, _ = rt.Get(obj, "title")
		}
		contentVal, _ := rt.Get(obj, "content")
		if contentVal.IsUndefined() || contentVal.IsNull() {
			contentVal, _ = rt.Get(obj, "body")
		}
		key := strings.TrimSpace(keyVal.String())
		if key == "" || keyVal.IsUndefined() {
			key = fmt.Sprintf("plugin:%s:%d", p.manifest.Name, len(p.sections)+1)
		}
		content := ""
		if !contentVal.IsUndefined() && !contentVal.IsNull() {
			content = contentVal.String()
		}
		p.sections = append(p.sections, agent.NewPromptSection(key, content))
		return moejs.Undefined(), nil
	})

	b.SetFunc("registerCommand", func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if !p.caps[CapCommands] {
			return moejs.Undefined(), fmt.Errorf("capability %q not granted", CapCommands)
		}
		if len(args) == 0 || !args[0].IsObject() {
			return moejs.Undefined(), fmt.Errorf("vivian.registerCommand expects an object")
		}
		rt := p.sb.Runtime()
		obj := args[0]
		nameVal, _ := rt.Get(obj, "name")
		descVal, _ := rt.Get(obj, "description")
		usageVal, _ := rt.Get(obj, "usage")
		runVal, _ := rt.Get(obj, "run")
		if runVal.IsUndefined() || runVal.IsNull() {
			runVal, _ = rt.Get(obj, "execute")
		}
		name := strings.TrimPrefix(strings.TrimSpace(nameVal.String()), "/")
		if name == "" || nameVal.IsUndefined() {
			return moejs.Undefined(), fmt.Errorf("vivian.registerCommand: name is required")
		}
		if runVal.IsUndefined() || runVal.IsNull() {
			return moejs.Undefined(), fmt.Errorf("vivian.registerCommand(%q): run function is required", name)
		}
		desc := ""
		if !descVal.IsUndefined() && !descVal.IsNull() {
			desc = descVal.String()
		}
		usage := ""
		if !usageVal.IsUndefined() && !usageVal.IsNull() {
			usage = usageVal.String()
		}
		p.commands = append(p.commands, jsCommandRecord{
			name:        name,
			description: desc,
			usage:       usage,
			fn:          runVal,
		})
		return moejs.Undefined(), nil
	})

	b.SetFunc("on", func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if !p.caps[CapHooks] {
			return moejs.Undefined(), fmt.Errorf("capability %q not granted", CapHooks)
		}
		if len(args) < 2 {
			return moejs.Undefined(), fmt.Errorf("vivian.on(event, handler) requires 2 arguments")
		}
		event := strings.TrimSpace(args[0].String())
		switch event {
		case "before_turn", "context", "before_tool", "after_tool", "before_compact", "after_run":
		default:
			return moejs.Undefined(), fmt.Errorf("vivian.on: unknown lifecycle event %q", event)
		}
		p.hooks[event] = append(p.hooks[event], args[1])
		return moejs.Undefined(), nil
	})

	return b.Freeze().Value()
}

// ── Tool Execution ───────────────────────────────────────────────────────────

type jsPluginTool struct {
	plugin *Plugin
	rec    jsToolRecord
}

func (t *jsPluginTool) Spec() ai.ToolSpec { return t.rec.spec }
func (t *jsPluginTool) IsMCP() bool       { return false }
func (t *jsPluginTool) ReplaySafe() bool  { return t.rec.replaySafe }
func (t *jsPluginTool) ReadOnly() bool    { return t.rec.readOnly }
func (t *jsPluginTool) Destructive() bool { return t.rec.destructive }

func (t *jsPluginTool) Execute(ctx context.Context, rawArgs json.RawMessage, tctx *tools.ToolContext) tools.ToolOutput {
	if ctx == nil && tctx != nil {
		ctx = tctx.Context()
	}
	if len(rawArgs) == 0 {
		rawArgs = json.RawMessage("{}")
	}
	type toolCtxDTO struct {
		ConversationID string `json:"conversationId,omitempty"`
		TaskID         string `json:"taskId,omitempty"`
	}
	var ctxDTO toolCtxDTO
	if tctx != nil {
		ctxDTO.ConversationID = tctx.ConversationID
		ctxDTO.TaskID = tctx.TaskID
	}
	ctxBytes, _ := json.Marshal(ctxDTO)

	var outBytes []byte
	err := t.plugin.runOnActor(ctx, func(rt *moejs.Runtime) error {
		jsArgs, err := rt.ParseJSON(rawArgs)
		if err != nil {
			return err
		}
		jsCtx, err := rt.ParseJSON(ctxBytes)
		if err != nil {
			return err
		}
		res, err := rt.CallFunction(t.rec.fn, moejs.Undefined(), jsArgs, jsCtx)
		if err != nil {
			return formatMoEJSErr(rt, err)
		}
		if res.IsUndefined() || res.IsNull() {
			return nil
		}
		if res.IsString() {
			outBytes, _ = json.Marshal(struct {
				Text string `json:"text"`
			}{Text: res.String()})
			return nil
		}
		enc, err := rt.AppendJSON(nil, res)
		if err != nil {
			return err
		}
		outBytes = enc
		return nil
	})
	if err != nil {
		return tools.ToolOutputError(err.Error())
	}
	if len(outBytes) == 0 {
		return tools.ToolOutputOK("")
	}
	var dto struct {
		Text    string `json:"text"`
		IsError bool   `json:"isError"`
	}
	if err := json.Unmarshal(outBytes, &dto); err == nil && (dto.Text != "" || dto.IsError) {
		return tools.ToolOutput{Text: dto.Text, IsError: dto.IsError}
	}
	return tools.ToolOutputOK(string(outBytes))
}

// ── Command Execution ────────────────────────────────────────────────────────

func (p *Plugin) invokeCommand(ctx context.Context, rec jsCommandRecord, args string, cctx *agent.CommandContext) (agent.CommandResult, error) {
	type cmdCtxDTO struct {
		ConversationID string `json:"conversationId,omitempty"`
	}
	var dto cmdCtxDTO
	if cctx != nil {
		dto.ConversationID = cctx.ConversationID
	}
	ctxBytes, _ := json.Marshal(dto)

	var outBytes []byte
	err := p.runOnActor(ctx, func(rt *moejs.Runtime) error {
		jsCtx, err := rt.ParseJSON(ctxBytes)
		if err != nil {
			return err
		}
		res, err := rt.CallFunction(rec.fn, moejs.Undefined(), moejs.String(args), jsCtx)
		if err != nil {
			return formatMoEJSErr(rt, err)
		}
		if res.IsUndefined() || res.IsNull() {
			return nil
		}
		if res.IsString() {
			outBytes, _ = json.Marshal(agent.CommandResult{Text: res.String()})
			return nil
		}
		enc, err := rt.AppendJSON(nil, res)
		if err != nil {
			return err
		}
		outBytes = enc
		return nil
	})
	if err != nil {
		return agent.CommandResult{}, err
	}
	if len(outBytes) == 0 {
		return agent.CommandResult{}, nil
	}
	var res agent.CommandResult
	if err := json.Unmarshal(outBytes, &res); err != nil {
		return agent.CommandResult{Text: string(outBytes)}, nil
	}
	return res, nil
}
