package oar

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const defaultOrientTimeout = 15 * time.Second

// OrientDepth selects the cost depth of an Orient probe sweep.
type OrientDepth string

const (
	// OrientLocal probes local binary installation and suggested versions only (no network or model startups).
	OrientLocal OrientDepth = "local"
	// OrientAccount adds account usage / quota snapshots on available runtimes.
	OrientAccount OrientDepth = "account"
	// OrientModels adds live model list discovery on available runtimes.
	OrientModels OrientDepth = "models"
)

// OrientOptions configures a bounded Orient sweep across a Registry.
type OrientOptions struct {
	Depth                OrientDepth
	Runtimes             []string
	Cwd                  string
	HomeDir              string
	Timeout              time.Duration
	IncludeCustomization bool
}

// CustomizationSummary holds optional counts of discovered native skills, commands, and MCP servers.
type CustomizationSummary struct {
	Skills     *int          `json:"skills,omitempty"`
	Commands   *int          `json:"commands,omitempty"`
	McpServers *int          `json:"mcpServers,omitempty"`
	Tools      *int          `json:"tools,omitempty"`
	ToolsView  InventoryView `json:"toolsView,omitempty"`
	Partial    bool          `json:"partial,omitempty"`
}

// RuntimeOrientation captures timestamped probe evidence for one runtime without imposing host readiness policy.
type RuntimeOrientation struct {
	RuntimeID        string                      `json:"runtimeId"`
	DisplayName      string                      `json:"displayName"`
	Capabilities     core.Capabilities           `json:"capabilities"`
	ObservedAt       uint64                      `json:"observedAt"`
	Installation     core.Installation           `json:"installation"`
	SuggestedVersion core.SuggestedVersionReport `json:"suggestedVersion"`
	InstallTimedOut  bool                        `json:"installTimedOut,omitempty"`
	AccountUsage     *core.AccountUsage          `json:"accountUsage,omitempty"`
	AccountError     string                      `json:"accountError,omitempty"`
	AccountTimedOut  bool                        `json:"accountTimedOut,omitempty"`
	Models           []core.ModelInfo            `json:"models,omitempty"`
	ModelsError      string                      `json:"modelsError,omitempty"`
	ModelsTimedOut   bool                        `json:"modelsTimedOut,omitempty"`
	ModelsSkipped    bool                        `json:"modelsSkipped,omitempty"`
	Customization    *CustomizationSummary       `json:"customization,omitempty"`
}

// OrientationSnapshot aggregates bounded probes across all selected runtimes.
type OrientationSnapshot struct {
	Depth      OrientDepth          `json:"depth"`
	ObservedAt uint64               `json:"observedAt"`
	Runtimes   []RuntimeOrientation `json:"runtimes"`
}

// Orient probes every selected runtime concurrently within one shared time budget,
// preserving partial, unsupported, and timed-out evidence.
func Orient(ctx context.Context, reg *Registry, opts OrientOptions) OrientationSnapshot {
	if reg == nil {
		reg = DefaultRuntimes()
	}
	depth := opts.Depth
	if depth == "" {
		depth = OrientLocal
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultOrientTimeout
	}
	bCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var targets []core.Runtime
	if len(opts.Runtimes) == 0 {
		targets = slices.Clone(reg.List())
	} else {
		for _, id := range opts.Runtimes {
			if rt := reg.Get(strings.TrimSpace(id)); rt != nil {
				targets = append(targets, rt)
			}
		}
	}

	results := make([]RuntimeOrientation, len(targets))
	var wg sync.WaitGroup
	invOpts := InventoryOptions{Cwd: opts.Cwd, HomeDir: opts.HomeDir}

	for i, rt := range targets {
		idx, runtime := i, rt
		wg.Go(func() {
			results[idx] = orientOneRuntime(bCtx, runtime, depth, opts.IncludeCustomization, invOpts)
		})
	}
	wg.Wait()

	return OrientationSnapshot{
		Depth:      depth,
		ObservedAt: core.NowMs(),
		Runtimes:   results,
	}
}

func orientOneRuntime(
	ctx context.Context,
	rt core.Runtime,
	depth OrientDepth,
	includeCustom bool,
	invOpts InventoryOptions,
) RuntimeOrientation {
	snap := RuntimeOrientation{
		RuntimeID:    rt.ID(),
		DisplayName:  rt.DisplayName(),
		Capabilities: rt.Capabilities(),
		ObservedAt:   core.NowMs(),
	}

	inst := rt.Installation(ctx)
	if ctx.Err() != nil && inst.Kind != core.InstallAvailable {
		snap.InstallTimedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
	}
	snap.Installation = inst
	snap.SuggestedVersion = core.CheckSuggestedVersion(rt.ID(), inst)

	if includeCustom {
		var cust CustomizationSummary
		skills := DiscoverSkills(ctx, rt.ID(), invOpts)
		if skills.Kind == InventoryOK {
			n := len(skills.Items)
			cust.Skills = &n
			cust.Partial = cust.Partial || skills.Partial
		}
		cmds := DiscoverCommands(ctx, rt.ID(), invOpts)
		if cmds.Kind == InventoryOK {
			n := len(cmds.Items)
			cust.Commands = &n
			cust.Partial = cust.Partial || cmds.Partial
		}
		mcps := DiscoverMcpServers(ctx, rt.ID(), invOpts)
		if mcps.Kind == InventoryOK {
			n := len(mcps.Items)
			cust.McpServers = &n
			cust.Partial = cust.Partial || mcps.Partial
		}
		if depth != OrientLocal && inst.Kind == core.InstallAvailable {
			tools := DiscoverTools(ctx, rt.ID(), invOpts)
			if tools.Kind == InventoryOK {
				n := len(tools.Items)
				cust.Tools = &n
				cust.ToolsView = tools.View
				cust.Partial = cust.Partial || tools.Partial
			}
		}
		snap.Customization = &cust
	}

	if inst.Kind != core.InstallAvailable || depth == OrientLocal {
		return snap
	}

	// Probe account usage at `account` and `models` depths.
	usage, uErr := rt.AccountUsage(ctx)
	if uErr != nil {
		var ae *core.AgentError
		if errors.As(uErr, &ae) && ae.Kind == core.ErrUnsupported {
			u := core.AccountUsage{Kind: core.AccountUsageUnsupported, Reason: ae.Reason}
			snap.AccountUsage = &u
		} else {
			snap.AccountError = uErr.Error()
			snap.AccountTimedOut = errors.Is(uErr, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded)
		}
	} else {
		snap.AccountUsage = &usage
	}

	if depth != OrientModels {
		return snap
	}
	if ctx.Err() != nil {
		snap.ModelsSkipped = true
		snap.ModelsTimedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
		return snap
	}

	models, mErr := rt.ListModels(ctx)
	if mErr != nil {
		snap.ModelsError = mErr.Error()
		snap.ModelsTimedOut = errors.Is(mErr, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded)
	} else {
		snap.Models = models
	}
	return snap
}
