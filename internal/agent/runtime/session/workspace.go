package session

import (
	"strings"

	"vibevalley.dev/vibevalley/internal/agent/storetypes"
	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

// ToOarPermission maps protocol.SessionPermissionMode to oarcore.PermissionMode.
// ReadOnly maps strictly to Plan (never Bypass).
func ToOarPermission(mode protocol.SessionPermissionMode) oarcore.PermissionMode {
	switch mode {
	case protocol.SessionPermissionModeAsk:
		return oarcore.PermissionAsk
	case protocol.SessionPermissionModeAcceptEdits:
		return oarcore.PermissionAcceptEdits
	case protocol.SessionPermissionModeBypass:
		return oarcore.PermissionBypass
	default:
		return oarcore.PermissionPlan
	}
}

// FromOarPermission maps oarcore.PermissionMode back to protocol.SessionPermissionMode.
func FromOarPermission(mode oarcore.PermissionMode) protocol.SessionPermissionMode {
	switch mode {
	case oarcore.PermissionAsk:
		return protocol.SessionPermissionModeAsk
	case oarcore.PermissionAcceptEdits:
		return protocol.SessionPermissionModeAcceptEdits
	case oarcore.PermissionBypass:
		return protocol.SessionPermissionModeBypass
	default:
		return protocol.SessionPermissionModePlan
	}
}

// AllowPermissionDecision maps AllowOnce/AllowAlways to OAR PermissionDecision, or (zero, false) for Deny.
func AllowPermissionDecision(dec protocol.SessionPermissionDecision) (oarcore.PermissionDecision, bool) {
	switch dec {
	case protocol.SessionPermissionDecisionAllowOnce:
		return oarcore.AllowOnce(), true
	case protocol.SessionPermissionDecisionAllowAlways:
		return oarcore.AllowAlways(), true
	default:
		return oarcore.PermissionDecision{}, false
	}
}

// WorkspaceMeta holds per-session mutable model/effort/title/permission settings.
type WorkspaceMeta struct {
	Title          *string
	Model          *string
	Effort         *string
	PermissionMode protocol.SessionPermissionMode
}

func DefaultWorkspaceMeta() WorkspaceMeta {
	return WorkspaceMeta{PermissionMode: protocol.SessionPermissionModeBypass}
}

func WorkspaceMetaFromConfig(cfg storetypes.SessionConfig) WorkspaceMeta {
	pm := protocol.SessionPermissionModeBypass
	if cfg.PermissionMode != nil {
		pm = *cfg.PermissionMode
	}
	return WorkspaceMeta{
		Title:          cfg.Title,
		Model:          cfg.Model,
		Effort:         cfg.Effort,
		PermissionMode: pm,
	}
}

func (m WorkspaceMeta) ToSessionConfig() storetypes.SessionConfig {
	pm := m.PermissionMode
	return storetypes.SessionConfig{
		Title:          m.Title,
		Model:          m.Model,
		Effort:         m.Effort,
		PermissionMode: &pm,
	}
}

// ApplyConfig updates model, effort, and permissionMode, clearing effort if model changed without explicit effort.
func (m *WorkspaceMeta) ApplyConfig(model, effort *string, permissionMode *protocol.SessionPermissionMode) {
	modelChanged := false
	if model != nil {
		if m.Model == nil || *m.Model != *model {
			modelChanged = true
		}
		v := *model
		m.Model = &v
	}
	if effort != nil {
		v := *effort
		m.Effort = &v
	} else if modelChanged {
		m.Effort = nil
	}
	if permissionMode != nil {
		m.PermissionMode = *permissionMode
	}
}

// WorkspaceSnapshot is an immutable snapshot of workspace session UI state.
type WorkspaceSnapshot struct {
	Title               *string
	Model               *string
	Effort              *string
	PermissionMode      protocol.SessionPermissionMode
	PendingPermissions  []protocol.SessionPermissionRequest
	PendingInteractions []protocol.SessionInteractionRequest
	Tokens              *protocol.EventTokens
	Commands            []protocol.SessionSlashCommand
}

func (s WorkspaceSnapshot) IntoMeta() WorkspaceMeta {
	return WorkspaceMeta{
		Title:          s.Title,
		Model:          s.Model,
		Effort:         s.Effort,
		PermissionMode: s.PermissionMode,
	}
}

// ApplyWorkspaceInputUpdates merges SessionOpenWorkspaceInput into session and returns the updated WorkspaceMeta.
func ApplyWorkspaceInputUpdates(sess *protocol.Session, snap WorkspaceSnapshot, input *protocol.SessionOpenWorkspaceInput) WorkspaceMeta {
	meta := snap.IntoMeta()
	var modelOpt, effortOpt *string
	if input.Model != nil {
		if m := strings.TrimSpace(*input.Model); m != "" {
			modelOpt = &m
		}
	}
	if input.Effort != nil {
		if e := strings.TrimSpace(*input.Effort); e != "" {
			effortOpt = &e
		}
	}
	meta.ApplyConfig(modelOpt, effortOpt, input.PermissionMode)
	if input.Title != nil {
		if t := strings.TrimSpace(*input.Title); t != "" {
			meta.Title = &t
			sess.Name = t
			if sess.Brief == "" {
				sess.Brief = t
			}
		}
	}
	return meta
}

type workspaceState struct {
	meta                WorkspaceMeta
	pendingPermissions  []protocol.SessionPermissionRequest
	pendingInteractions []protocol.SessionInteractionRequest
	tokens              *protocol.EventTokens
	commands            []protocol.SessionSlashCommand
}

func (w *workspaceState) snapshot() WorkspaceSnapshot {
	if w == nil {
		return WorkspaceSnapshot{PermissionMode: protocol.SessionPermissionModeBypass}
	}
	perms := append([]protocol.SessionPermissionRequest(nil), w.pendingPermissions...)
	inter := append([]protocol.SessionInteractionRequest(nil), w.pendingInteractions...)
	cmds := append([]protocol.SessionSlashCommand(nil), w.commands...)
	return WorkspaceSnapshot{
		Title:               w.meta.Title,
		Model:               w.meta.Model,
		Effort:              w.meta.Effort,
		PermissionMode:      w.meta.PermissionMode,
		PendingPermissions:  perms,
		PendingInteractions: inter,
		Tokens:              w.tokens,
		Commands:            cmds,
	}
}
