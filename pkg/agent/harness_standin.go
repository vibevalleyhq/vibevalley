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
type StandInTool struct {
	ToolSpec ai.ToolSpec
}

// NewStandInTool wraps spec in a StandInTool placeholder.
func NewStandInTool(spec ai.ToolSpec) *StandInTool {
	return &StandInTool{ToolSpec: spec}
}

func (s *StandInTool) Spec() ai.ToolSpec { return s.ToolSpec }
func (s *StandInTool) IsMCP() bool       { return false }
func (s *StandInTool) ReplaySafe() bool  { return false }

func (s *StandInTool) Execute(_ context.Context, _ json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
	return tools.ToolOutputError(fmt.Sprintf(
		"extension tool `%s` is currently unavailable after restart; reattach its extension before calling it",
		s.ToolSpec.Name,
	))
}

// StandInRecovery reports prompt sections and tool stubs that were persisted
// before a restart but are missing from the currently registered extensions.
type StandInRecovery struct {
	MissingSections []PromptSection
	StubTools       []tools.Tool
}

// SaveStandIn persists the active extension prompt sections and tool specs for conv.
func SaveStandIn(tx *durable.Tx, conv string, sections []PromptSection, toolSpecs []ai.ToolSpec) error {
	secCopy := make([]PromptSection, len(sections))
	copy(secCopy, sections)
	specCopy := make([]ai.ToolSpec, len(toolSpecs))
	copy(specCopy, toolSpecs)
	state := StandInState{
		Sections:  secCopy,
		ToolSpecs: specCopy,
	}
	_, err := WriteDoc(tx, StandInDoc, ConversationScope, conv, &state)
	return err
}

// ReconcileStandIn computes missing sections and placeholder tools compared to the
// last saved stand-in state for conv.
func ReconcileStandIn(r *durable.Read, conv string, activeSections []PromptSection, activeTools []ai.ToolSpec) (StandInRecovery, error) {
	saved, err := ReadDoc(r, StandInDoc, ConversationScope, conv)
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
			stubTools = append(stubTools, NewStandInTool(spec))
		}
	}
	return StandInRecovery{
		MissingSections: missingSections,
		StubTools:       stubTools,
	}, nil
}
