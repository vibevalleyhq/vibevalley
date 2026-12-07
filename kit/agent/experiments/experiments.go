// Package experiments mounts controlled experimental capabilities strictly via
// the Layer 2/4 Extension mechanism.
package experiments

import (
	"vibevalley.dev/vibevalley/kit/agent/extensions"
	"vibevalley.dev/vibevalley/kit/agent/harness"
	"vibevalley.dev/vibevalley/kit/oar"
)

// ExperimentFlags enables optional experimental extensions on a Harness.
type ExperimentFlags struct {
	CodeMode    bool `json:"codemode"`
	OarDelegate bool `json:"oarDelegate"`
}

// OarMountConfig supplies the OAR registry and policy required when OarDelegate is enabled.
type OarMountConfig struct {
	Registry *oar.Registry
	Policy   extensions.OarPolicy
}

// MountExperiments registers the extensions selected by flags onto h.
func MountExperiments(h *harness.Harness, flags ExperimentFlags, oarCfg *OarMountConfig) {
	if h == nil {
		return
	}
	if flags.CodeMode {
		h.RegisterExtension(extensions.NewCodeModeExtension())
	}
	if flags.OarDelegate && oarCfg != nil && oarCfg.Registry != nil {
		h.RegisterExtension(extensions.NewOarExtension(oarCfg.Registry, oarCfg.Policy))
	}
}
