package agent

import (
	"context"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
)

func (e *Engine) visitOrderedTools(
	ctx context.Context,
	conv string,
	brain *Brain,
	extTools []tools.Tool,
	visit func(spec ai.ToolSpec, tool tools.Tool) (stop bool),
) error {
	if brain != nil {
		for _, t := range brain.Tools {
			if visit(t.Spec(), t) {
				return nil
			}
		}
	}
	for _, t := range extTools {
		if visit(t.Spec(), t) {
			return nil
		}
	}
	var standin StandInState
	if err := e.store.Read(ctx, func(r *durable.Read) error {
		var err error
		standin, err = ReadDoc(r, StandInDoc, ConversationScope, conv)
		return err
	}); err != nil {
		return err
	}
	for _, spec := range standin.ToolSpecs {
		if visit(spec, standInStubTool{spec: spec}) {
			return nil
		}
	}
	return nil
}

func (e *Engine) collectToolSpecs(ctx context.Context, conv string, brain *Brain, runner *ExtensionRunner) ([]ai.ToolSpec, error) {
	var specs []ai.ToolSpec
	seen := make(map[string]struct{})
	if err := e.visitOrderedTools(ctx, conv, brain, runner.Tools(), func(spec ai.ToolSpec, _ tools.Tool) bool {
		if _, dup := seen[spec.Name]; !dup {
			seen[spec.Name] = struct{}{}
			specs = append(specs, spec)
		}
		return false
	}); err != nil {
		return nil, err
	}
	return specs, nil
}

func (e *Engine) resolveTool(ctx context.Context, conv string, brain *Brain, extTools []tools.Tool, name string) (tools.Tool, error) {
	var found tools.Tool
	if err := e.visitOrderedTools(ctx, conv, brain, extTools, func(spec ai.ToolSpec, tool tools.Tool) bool {
		if spec.Name == name {
			found = tool
			return true
		}
		return false
	}); err != nil {
		return nil, err
	}
	return found, nil
}
