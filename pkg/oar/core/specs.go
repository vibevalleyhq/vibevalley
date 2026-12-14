package core

import (
	"os"
	"strings"
)

// RuntimeSpec is static single-source capability metadata for a built-in OAR runtime.
type RuntimeSpec struct {
	ID               string
	DisplayName      string
	Binary           string
	HasBinary        bool
	InProcess        bool
	ManualCompaction bool
	Capabilities     Capabilities
	RefusedOptions   []RefusableOption
}

var genericACPRefused = []RefusableOption{
	OptDisallowedTools,
	OptAllowedTools,
	OptAdditionalDirectories,
	OptOutputSchema,
	OptName,
	OptServiceTier,
	OptLaunchArgs,
}

var kimiCodebuddyRefused = []RefusableOption{
	OptSystemPrompt,
	OptAppendSystemPrompt,
	OptDisallowedTools,
	OptAllowedTools,
	OptAdditionalDirectories,
	OptOutputSchema,
	OptName,
	OptServiceTier,
	OptLaunchArgs,
}

// BuiltinRuntimeSpecs lists every built-in runtime's capabilities and refused options.
var BuiltinRuntimeSpecs = []RuntimeSpec{
	{
		ID:               "claude",
		DisplayName:      "Claude Code",
		Binary:           "claude",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: true,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              true,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: []RefusableOption{OptName, OptServiceTier, OptLaunchArgs},
	},
	{
		ID:               "codex",
		DisplayName:      "Codex",
		Binary:           "codex",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: true,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              true,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: []RefusableOption{
			OptAllowedTools,
			OptAdditionalDirectories,
			OptName,
			OptServiceTier,
			OptLaunchArgs,
		},
	},
	{
		ID:               "dsh",
		DisplayName:      "DeepSeek Harness",
		Binary:           "dsh",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: false,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              false,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          false,
			Usage:              true,
			ConfigOptions:      true,
		},
		RefusedOptions: kimiCodebuddyRefused,
	},
	{
		ID:               "opencode",
		DisplayName:      "OpenCode (ACP)",
		Binary:           "opencode",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: false,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              true,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          false,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: genericACPRefused,
	},
	{
		ID:               "qwen",
		DisplayName:      "Qwen Code",
		Binary:           "qwen",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: false,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              false,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: []RefusableOption{
			OptEffort,
			OptName,
			OptServiceTier,
			OptOutputSchema,
			OptLaunchArgs,
		},
	},
	{
		ID:               "qoder",
		DisplayName:      "Qoder CLI",
		Binary:           "qoder",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: true,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              false,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: []RefusableOption{
			OptEffort,
			OptName,
			OptServiceTier,
			OptAdditionalDirectories,
			OptOutputSchema,
			OptLaunchArgs,
		},
	},
	{
		ID:               "codebuddy",
		DisplayName:      "CodeBuddy CLI",
		Binary:           "codebuddy",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: false,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              false,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          false,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: kimiCodebuddyRefused,
	},
	{
		ID:               "vivian",
		DisplayName:      "Vivian",
		Binary:           "",
		HasBinary:        false,
		InProcess:        true,
		ManualCompaction: true,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              true,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: nil,
	},
	{
		ID:               "grok",
		DisplayName:      "Grok CLI",
		Binary:           "grok",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: false,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              true,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          false,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: genericACPRefused,
	},
	{
		ID:               "kimi",
		DisplayName:      "Kimi CLI",
		Binary:           "kimi",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: false,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              false,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          false,
			Usage:              true,
			ConfigOptions:      false,
		},
		RefusedOptions: kimiCodebuddyRefused,
	},
	{
		ID:               "antigravity",
		DisplayName:      "Antigravity CLI",
		Binary:           "agy",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: false,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              true,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          true,
			Usage:              true,
			ConfigOptions:      true,
		},
		RefusedOptions: []RefusableOption{
			OptSystemPrompt,
			OptDisallowedTools,
			OptAllowedTools,
			OptOutputSchema,
			OptName,
			OptServiceTier,
			OptLaunchArgs,
		},
	},
	{
		ID:               "pi",
		DisplayName:      "Pi",
		Binary:           "pi",
		HasBinary:        true,
		InProcess:        false,
		ManualCompaction: true,
		Capabilities: Capabilities{
			Resume:             true,
			Steer:              true,
			Queue:              true,
			PermissionRequests: true,
			ModelSelection:     true,
			Subagents:          false,
			Usage:              true,
			ConfigOptions:      true,
		},
		RefusedOptions: []RefusableOption{
			OptOutputSchema,
			OptServiceTier,
		},
	},
}

// RuntimeTakesManualCompaction reports whether id (exact, without "acp:") takes manual compaction.
func RuntimeTakesManualCompaction(id string) bool {
	for i := range BuiltinRuntimeSpecs {
		if BuiltinRuntimeSpecs[i].ID == id && BuiltinRuntimeSpecs[i].ManualCompaction {
			return true
		}
	}
	return false
}

// LookupRuntimeSpec returns the built-in spec for id (stripping an optional "acp:" prefix).
func LookupRuntimeSpec(id string) (*RuntimeSpec, bool) {
	bare := strings.TrimPrefix(id, "acp:")
	for i := range BuiltinRuntimeSpecs {
		if BuiltinRuntimeSpecs[i].ID == bare {
			return &BuiltinRuntimeSpecs[i], true
		}
	}
	return nil, false
}

// RuntimeRefusedOptions returns the options refused by runtime.
func RuntimeRefusedOptions(runtime string) []RefusableOption {
	if spec, ok := LookupRuntimeSpec(runtime); ok {
		return spec.RefusedOptions
	}
	if strings.HasPrefix(runtime, "acp:") {
		return genericACPRefused
	}
	return nil
}

// ValidateFor refuses any option not supported by runtime.
func (o *SessionOptions) ValidateFor(runtime string) error {
	for _, opt := range RuntimeRefusedOptions(runtime) {
		if opt.Supplied(o) {
			name := opt.SnakeName()
			return UnsupportedError(name, runtime+" does not support "+name)
		}
	}
	return nil
}

// Prepare validates options for runtime and ensures Cwd is a valid directory.
func (o *SessionOptions) Prepare(runtime string) error {
	if err := o.ValidateFor(runtime); err != nil {
		return err
	}
	if o.Cwd == "" {
		wd, err := os.Getwd()
		if err != nil {
			return IoError(err.Error())
		}
		o.Cwd = wd
	}
	return CheckCwd(o.Cwd)
}

// RefuseByCapabilities enforces Resume and ModelSelection capabilities.
func RefuseByCapabilities(runtime string, caps Capabilities, opts *SessionOptions) error {
	if opts.Resume != nil && !caps.Resume {
		return UnsupportedError("resume", runtime+" cannot resume a session")
	}
	if opts.Model != nil && !caps.ModelSelection {
		return UnsupportedError("model", runtime+" cannot select a model")
	}
	return nil
}
