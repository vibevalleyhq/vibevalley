package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"vibevalley.dev/vibevalley/pkg/agent/tools"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

// StandInTool is a synthesized placeholder tool kept across restarts when a
// dynamic extension has not yet reattached, preserving the prompt/tool prefix cache.
type standInTool struct {
	ToolSpec ai.ToolSpec
}

// NewStandInTool wraps spec in a StandInTool placeholder.
func newStandInTool(spec ai.ToolSpec) *standInTool {
	return &standInTool{ToolSpec: spec}
}

func (s *standInTool) Spec() ai.ToolSpec { return s.ToolSpec }
func (s *standInTool) IsMCP() bool       { return false }
func (s *standInTool) ReplaySafe() bool  { return false }

func (s *standInTool) Execute(_ context.Context, _ json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
	return tools.ToolOutputError(fmt.Sprintf(
		"extension tool `%s` is currently unavailable after restart; reattach its extension before calling it",
		s.ToolSpec.Name,
	))
}

// SaveStandIn persists the active extension prompt sections and tool specs for conv.
func saveStandIn(tx *durable.Tx, conv string, sections []PromptSection, toolSpecs []ai.ToolSpec) error {
	secCopy := make([]PromptSection, len(sections))
	copy(secCopy, sections)
	specCopy := make([]ai.ToolSpec, len(toolSpecs))
	copy(specCopy, toolSpecs)
	state := standInState{
		Sections:  secCopy,
		ToolSpecs: specCopy,
	}
	_, err := writeDoc(tx, standInDoc, conversationScope, conv, &state)
	return err
}

// ReconcileStandIn computes missing sections and placeholder tools compared to the
// last saved stand-in state for conv.
func reconcileStandInImpl(r *durable.Read, conv string, activeSections []PromptSection, activeTools []ai.ToolSpec) (StandInRecovery, error) {
	saved, err := readDoc(r, standInDoc, conversationScope, conv)
	if err != nil {
		return StandInRecovery{}, err
	}
	presentSections := make(map[string]struct{}, len(activeSections))
	for _, s := range activeSections {
		presentSections[s.Key] = struct{}{}
	}
	presentTools := make(map[string]struct{}, len(activeTools))
	for _, t := range activeTools {
		presentTools[t.Name] = struct{}{}
	}

	var missingSections []PromptSection
	for _, s := range saved.Sections {
		if _, ok := presentSections[s.Key]; !ok {
			missingSections = append(missingSections, s)
		}
	}
	var stubTools []tools.Tool
	for _, spec := range saved.ToolSpecs {
		if _, ok := presentTools[spec.Name]; !ok {
			stubTools = append(stubTools, newStandInTool(spec))
		}
	}
	return StandInRecovery{
		MissingSections: missingSections,
		StubTools:       stubTools,
	}, nil
}
