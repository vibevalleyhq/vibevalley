package eval

import (
	"context"

	"vibevalley.dev/vibevalley/kit/agent/ai"
	"vibevalley.dev/vibevalley/kit/agent/core"
	"vibevalley.dev/vibevalley/kit/agent/durable"
	"vibevalley.dev/vibevalley/kit/agent/experiments"
	"vibevalley.dev/vibevalley/kit/agent/extensions"
	"vibevalley.dev/vibevalley/kit/agent/harness"
	"vibevalley.dev/vibevalley/kit/agent/tools"
)

// DefaultEvalSystem is the default system prompt used by evaluation profiles.
const DefaultEvalSystem = "You are a careful software engineer working in the user's repository through tools. Read before you change; keep changes small and focused; run tests when they exist; say plainly what you did and what you could not do."

// EvalProfile configures model, system prompt, tools, budget, and experiments for benchmark trials.
type EvalProfile struct {
	Name            string                      `json:"name"`
	Model           string                      `json:"model"`
	Effort          *string                     `json:"effort,omitempty"`
	SystemPrompt    string                      `json:"systemPrompt"`
	ReadOnly        bool                        `json:"readOnly"`
	Experiments     experiments.ExperimentFlags `json:"experiments"`
	MaxCostMicros   *int64                      `json:"maxCostMicros,omitempty"`
	EnableTodo      bool                        `json:"enableTodo"`
	EnableSubagents bool                        `json:"enableSubagents"`
}

// VanillaProfile returns the default baseline evaluation profile.
func VanillaProfile() EvalProfile {
	return EvalProfile{
		Name:            "vanilla",
		Model:           ai.DefaultModel,
		SystemPrompt:    DefaultEvalSystem,
		ReadOnly:        false,
		EnableTodo:      true,
		EnableSubagents: true,
	}
}

// CodeModeProfile returns a profile identical to VanillaProfile with codemode enabled.
func CodeModeProfile() EvalProfile {
	p := VanillaProfile()
	p.Name = "codemode"
	p.Experiments.CodeMode = true
	return p
}

func (p EvalProfile) withDefaults() EvalProfile {
	if p.Model == "" {
		p.Model = ai.DefaultModel
	}
	if p.SystemPrompt == "" {
		p.SystemPrompt = DefaultEvalSystem
	}
	return p
}

// BuildProfileTools constructs the workspace tool list for profile without interactive approval gates.
func BuildProfileTools(profile EvalProfile, workspace string) []core.Tool {
	ws := tools.NewWorkspace(workspace)
	var list []core.Tool
	if profile.ReadOnly {
		list = tools.ReadOnlyTools(ws)
	} else {
		list = tools.CodingTools(ws)
	}
	if profile.EnableTodo {
		list = append(list, extensions.TodoTools(extensions.NewTodoGraph())...)
	}
	if profile.EnableSubagents && !profile.ReadOnly {
		list = append(list, core.AdaptTypedTool(&extensions.SpawnAgent{Parent: "VibeValley"}))
	}
	return list
}

// MountProfileExtensions registers budget, todo, subagent, and experimental extensions for profile.
func MountProfileExtensions(h *harness.Harness, profile EvalProfile) {
	if profile.MaxCostMicros != nil {
		h.RegisterExtension(extensions.NewBudgetExtension())
	}
	if profile.EnableTodo {
		h.RegisterExtension(extensions.DefaultTodoExtension().WithoutGlobalTools())
	}
	if profile.EnableSubagents && !profile.ReadOnly {
		h.RegisterExtension(extensions.NewSubagentExtension("VibeValley").WithoutGlobalTools())
	}
	experiments.MountExperiments(h, profile.Experiments, nil)
}

func configureProfileBudget(ctx context.Context, store *durable.Store, convID string, profile EvalProfile) error {
	if profile.MaxCostMicros == nil {
		return nil
	}
	maxCost := *profile.MaxCostMicros
	model := profile.withDefaults().Model
	return store.Write(ctx, func(tx *durable.Tx) error {
		if _, err := tx.Conversation(convID); err != nil {
			if _, err := tx.CreateConversation(convID, model); err != nil {
				return err
			}
		}
		_, err := core.UpdateDoc(tx, core.GovernanceDoc, core.ConversationScope, convID, func(gov *core.GovernanceState) error {
			gov.Budget = &core.BudgetConfig{MaxCostMicros: maxCost}
			return nil
		})
		return err
	})
}

type evalBrainProvider struct {
	profile   EvalProfile
	workspace string
	client    ai.ModelClient
}

func newEvalBrainProvider(profile EvalProfile, workspace string, client ai.ModelClient) *evalBrainProvider {
	return &evalBrainProvider{
		profile:   profile.withDefaults(),
		workspace: workspace,
		client:    client,
	}
}

func (p *evalBrainProvider) ResolveBrain(_ context.Context, _, provider string) (*core.Brain, error) {
	model := provider
	if model == "" {
		model = p.profile.Model
	}
	brain := core.NewBrain(p.client, model, p.profile.SystemPrompt)
	brain.Effort = p.profile.Effort
	brain.Cwd = p.workspace
	brain.Tools = BuildProfileTools(p.profile, p.workspace)
	return brain, nil
}

func (p *evalBrainProvider) Observe(_, _ string, _ core.AgentEvent) {}
