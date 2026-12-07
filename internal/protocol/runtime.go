package protocol

import (
	"encoding/json"
	"fmt"
)

type RuntimeQuota struct {
	Left *JsNumber `json:"left,omitempty"`
	Text string    `json:"text"`
}

type RuntimePreset struct {
	Id    string `json:"id"`
	Label string `json:"label"`
	Blurb string `json:"blurb"`
	Look  Look   `json:"look"`
}

type RuntimeCapability string

const (
	RuntimeCapabilityListModels   RuntimeCapability = "listModels"
	RuntimeCapabilityAccountUsage RuntimeCapability = "accountUsage"
	RuntimeCapabilityCheckUpdate  RuntimeCapability = "checkUpdate"
	RuntimeCapabilityUpgrade      RuntimeCapability = "upgrade"
	RuntimeCapabilitySkills       RuntimeCapability = "skills"
	RuntimeCapabilityMcpServers   RuntimeCapability = "mcpServers"
	RuntimeCapabilityTools        RuntimeCapability = "tools"
	RuntimeCapabilityCompact      RuntimeCapability = "compact"
	RuntimeCapabilityCodeMode     RuntimeCapability = "codeMode"
)

var AllRuntimeCapabilities = []RuntimeCapability{
	RuntimeCapabilityListModels,
	RuntimeCapabilityAccountUsage,
	RuntimeCapabilityCheckUpdate,
	RuntimeCapabilityUpgrade,
	RuntimeCapabilitySkills,
	RuntimeCapabilityMcpServers,
	RuntimeCapabilityTools,
	RuntimeCapabilityCompact,
	RuntimeCapabilityCodeMode,
}

func ParseRuntimeCapability(s string) (RuntimeCapability, bool) {
	switch RuntimeCapability(s) {
	case RuntimeCapabilityListModels,
		RuntimeCapabilityAccountUsage,
		RuntimeCapabilityCheckUpdate,
		RuntimeCapabilityUpgrade,
		RuntimeCapabilitySkills,
		RuntimeCapabilityMcpServers,
		RuntimeCapabilityTools,
		RuntimeCapabilityCompact,
		RuntimeCapabilityCodeMode:
		return RuntimeCapability(s), true
	default:
		return "", false
	}
}

func (c *RuntimeCapability) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "RuntimeCapability", ParseRuntimeCapability, c)
}

// SessionOption is a session option an agent's profile sets, which a runtime may refuse to take.
type SessionOption string

const (
	SessionOptionSystemPrompt       SessionOption = "systemPrompt"
	SessionOptionAppendSystemPrompt SessionOption = "appendSystemPrompt"
	SessionOptionEffort             SessionOption = "effort"
	SessionOptionDisallowedTools    SessionOption = "disallowedTools"
	SessionOptionEnv                SessionOption = "env"
	SessionOptionMcpServers         SessionOption = "mcpServers"
)

var AllSessionOptions = []SessionOption{
	SessionOptionSystemPrompt,
	SessionOptionAppendSystemPrompt,
	SessionOptionEffort,
	SessionOptionDisallowedTools,
	SessionOptionEnv,
	SessionOptionMcpServers,
}

func ParseSessionOption(s string) (SessionOption, bool) {
	switch SessionOption(s) {
	case SessionOptionSystemPrompt,
		SessionOptionAppendSystemPrompt,
		SessionOptionEffort,
		SessionOptionDisallowedTools,
		SessionOptionEnv,
		SessionOptionMcpServers:
		return SessionOption(s), true
	default:
		return "", false
	}
}

func (o *SessionOption) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "SessionOption", ParseSessionOption, o)
}

type RuntimeSupport struct {
	Steer           bool                     `json:"steer"`
	Refused         map[SessionOption]string `json:"refused"`
	Capabilities    []RuntimeCapability      `json:"capabilities"`
	InProcess       bool                     `json:"inProcess"`
	InSessionConfig bool                     `json:"inSessionConfig,omitempty"`
}

func (s RuntimeSupport) MarshalJSON() ([]byte, error) {
	type alias RuntimeSupport
	cp := alias(s)
	cp.Refused = NonNilMap(cp.Refused)
	cp.Capabilities = NonNilSlice(cp.Capabilities)
	return json.Marshal(cp)
}

type Via string

const (
	ViaExecutable Via = "executable"
	ViaBundled    Via = "bundled"
)

var AllVias = []Via{
	ViaExecutable,
	ViaBundled,
}

func ParseVia(s string) (Via, bool) {
	switch Via(s) {
	case ViaExecutable, ViaBundled:
		return Via(s), true
	default:
		return "", false
	}
}

func (v *Via) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Via", ParseVia, v)
}

type InstallationAvailable struct {
	Via     Via     `json:"via"`
	Command string  `json:"command"`
	Version *string `json:"version"`
}

type InstallationNotFound struct{}

type InstallationChecking struct{}

type InstallationUnsupported struct {
	Reason        string   `json:"reason"`
	SignInCommand *string  `json:"signInCommand,omitempty"`
	Fix           *Missing `json:"fix,omitempty"`
}

type InstallationStatus string

const (
	InstallationStatusAvailable   InstallationStatus = "available"
	InstallationStatusNotFound    InstallationStatus = "not_found"
	InstallationStatusChecking    InstallationStatus = "checking"
	InstallationStatusUnsupported InstallationStatus = "unsupported"
)

// Installation is internally tagged by "status": available | not_found | checking | unsupported.
type Installation struct {
	Status      InstallationStatus       `json:"status"`
	Available   *InstallationAvailable   `json:"-"`
	NotFound    *InstallationNotFound    `json:"-"`
	Checking    *InstallationChecking    `json:"-"`
	Unsupported *InstallationUnsupported `json:"-"`
}

func NewInstallationAvailable(v InstallationAvailable) Installation {
	return Installation{Status: InstallationStatusAvailable, Available: &v}
}

func NewInstallationNotFound() Installation {
	return Installation{Status: InstallationStatusNotFound, NotFound: &InstallationNotFound{}}
}

func NewInstallationChecking() Installation {
	return Installation{Status: InstallationStatusChecking, Checking: &InstallationChecking{}}
}

func NewInstallationUnsupported(v InstallationUnsupported) Installation {
	return Installation{Status: InstallationStatusUnsupported, Unsupported: &v}
}

func (i Installation) MarshalJSON() ([]byte, error) {
	switch i.Status {
	case InstallationStatusAvailable:
		if i.Available == nil {
			return nil, fmt.Errorf("Installation(available): nil payload")
		}
		return json.Marshal(struct {
			Status InstallationStatus `json:"status"`
			*InstallationAvailable
		}{i.Status, i.Available})
	case InstallationStatusNotFound:
		return json.Marshal(struct {
			Status InstallationStatus `json:"status"`
		}{i.Status})
	case InstallationStatusChecking:
		return json.Marshal(struct {
			Status InstallationStatus `json:"status"`
		}{i.Status})
	case InstallationStatusUnsupported:
		if i.Unsupported == nil {
			return nil, fmt.Errorf("Installation(unsupported): nil payload")
		}
		return json.Marshal(struct {
			Status InstallationStatus `json:"status"`
			*InstallationUnsupported
		}{i.Status, i.Unsupported})
	default:
		return nil, fmt.Errorf("Installation: unknown status %q", i.Status)
	}
}

func (i *Installation) UnmarshalJSON(data []byte) error {
	var tag struct {
		Status InstallationStatus `json:"status"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*i = Installation{Status: tag.Status}
	switch tag.Status {
	case InstallationStatusAvailable:
		var v InstallationAvailable
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		i.Available = &v
	case InstallationStatusNotFound:
		i.NotFound = &InstallationNotFound{}
	case InstallationStatusChecking:
		i.Checking = &InstallationChecking{}
	case InstallationStatusUnsupported:
		var v InstallationUnsupported
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		i.Unsupported = &v
	default:
		return fmt.Errorf("Installation: unknown status %q", tag.Status)
	}
	return nil
}

// EffortLevel describes how hard a model thinks before answering.
type EffortLevel string

const (
	EffortLevelMinimal EffortLevel = "minimal"
	EffortLevelLow     EffortLevel = "low"
	EffortLevelMedium  EffortLevel = "medium"
	EffortLevelHigh    EffortLevel = "high"
	EffortLevelXhigh   EffortLevel = "xhigh"
	EffortLevelMax     EffortLevel = "max"
)

var AllEffortLevels = []EffortLevel{
	EffortLevelMinimal,
	EffortLevelLow,
	EffortLevelMedium,
	EffortLevelHigh,
	EffortLevelXhigh,
	EffortLevelMax,
}

func ParseEffortLevel(s string) (EffortLevel, bool) {
	switch EffortLevel(s) {
	case EffortLevelMinimal,
		EffortLevelLow,
		EffortLevelMedium,
		EffortLevelHigh,
		EffortLevelXhigh,
		EffortLevelMax:
		return EffortLevel(s), true
	default:
		return "", false
	}
}

func (e *EffortLevel) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "EffortLevel", ParseEffortLevel, e)
}

type ModelEntry struct {
	Id            string   `json:"id"`
	Name          string   `json:"name"`
	EffortLevels  []string `json:"effortLevels"`
	DefaultEffort *string  `json:"defaultEffort,omitempty"`
	IsDefault     bool     `json:"isDefault"`
}

func (m ModelEntry) MarshalJSON() ([]byte, error) {
	type alias ModelEntry
	cp := alias(m)
	cp.EffortLevels = NonNilSlice(cp.EffortLevels)
	return json.Marshal(cp)
}

type UsageWindow struct {
	Label       string   `json:"label"`
	UsedPercent JsNumber `json:"usedPercent"`
	ResetsAt    *int64   `json:"resetsAt"`
}

type Balance struct {
	Currency string   `json:"currency"`
	Amount   JsNumber `json:"amount"`
}

type AccountUsageOk struct {
	Subscription *string       `json:"subscription"`
	Windows      []UsageWindow `json:"windows"`
}

func (u AccountUsageOk) MarshalJSON() ([]byte, error) {
	type alias AccountUsageOk
	cp := alias(u)
	cp.Windows = NonNilSlice(cp.Windows)
	return json.Marshal(cp)
}

type AccountUsageBalance struct {
	Provider  string    `json:"provider"`
	Available bool      `json:"available"`
	Balances  []Balance `json:"balances"`
}

func (u AccountUsageBalance) MarshalJSON() ([]byte, error) {
	type alias AccountUsageBalance
	cp := alias(u)
	cp.Balances = NonNilSlice(cp.Balances)
	return json.Marshal(cp)
}

type AccountUsageLoginRequired struct{}

type AccountUsageUnavailable struct {
	Reason string `json:"reason"`
}

type AccountUsageStatus string

const (
	AccountUsageStatusOk            AccountUsageStatus = "ok"
	AccountUsageStatusBalance       AccountUsageStatus = "balance"
	AccountUsageStatusLoginRequired AccountUsageStatus = "login_required"
	AccountUsageStatusUnavailable   AccountUsageStatus = "unavailable"
)

// AccountUsage is internally tagged by "status": ok | balance | login_required | unavailable.
type AccountUsage struct {
	Status        AccountUsageStatus         `json:"status"`
	Ok            *AccountUsageOk            `json:"-"`
	Balance       *AccountUsageBalance       `json:"-"`
	LoginRequired *AccountUsageLoginRequired `json:"-"`
	Unavailable   *AccountUsageUnavailable   `json:"-"`
}

func NewAccountUsageOk(v AccountUsageOk) AccountUsage {
	return AccountUsage{Status: AccountUsageStatusOk, Ok: &v}
}

func NewAccountUsageBalance(v AccountUsageBalance) AccountUsage {
	return AccountUsage{Status: AccountUsageStatusBalance, Balance: &v}
}

func NewAccountUsageLoginRequired() AccountUsage {
	return AccountUsage{Status: AccountUsageStatusLoginRequired, LoginRequired: &AccountUsageLoginRequired{}}
}

func NewAccountUsageUnavailable(v AccountUsageUnavailable) AccountUsage {
	return AccountUsage{Status: AccountUsageStatusUnavailable, Unavailable: &v}
}

func (u AccountUsage) MarshalJSON() ([]byte, error) {
	switch u.Status {
	case AccountUsageStatusOk:
		if u.Ok == nil {
			return nil, fmt.Errorf("AccountUsage(ok): nil payload")
		}
		return json.Marshal(struct {
			Status       AccountUsageStatus `json:"status"`
			Subscription *string            `json:"subscription"`
			Windows      []UsageWindow      `json:"windows"`
		}{u.Status, u.Ok.Subscription, NonNilSlice(u.Ok.Windows)})
	case AccountUsageStatusBalance:
		if u.Balance == nil {
			return nil, fmt.Errorf("AccountUsage(balance): nil payload")
		}
		return json.Marshal(struct {
			Status    AccountUsageStatus `json:"status"`
			Provider  string             `json:"provider"`
			Available bool               `json:"available"`
			Balances  []Balance          `json:"balances"`
		}{u.Status, u.Balance.Provider, u.Balance.Available, NonNilSlice(u.Balance.Balances)})
	case AccountUsageStatusLoginRequired:
		return json.Marshal(struct {
			Status AccountUsageStatus `json:"status"`
		}{u.Status})
	case AccountUsageStatusUnavailable:
		if u.Unavailable == nil {
			return nil, fmt.Errorf("AccountUsage(unavailable): nil payload")
		}
		return json.Marshal(struct {
			Status AccountUsageStatus `json:"status"`
			*AccountUsageUnavailable
		}{u.Status, u.Unavailable})
	default:
		return nil, fmt.Errorf("AccountUsage: unknown status %q", u.Status)
	}
}

func (u *AccountUsage) UnmarshalJSON(data []byte) error {
	var tag struct {
		Status AccountUsageStatus `json:"status"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*u = AccountUsage{Status: tag.Status}
	switch tag.Status {
	case AccountUsageStatusOk:
		var v AccountUsageOk
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		u.Ok = &v
	case AccountUsageStatusBalance:
		var v AccountUsageBalance
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		u.Balance = &v
	case AccountUsageStatusLoginRequired:
		u.LoginRequired = &AccountUsageLoginRequired{}
	case AccountUsageStatusUnavailable:
		var v AccountUsageUnavailable
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		u.Unavailable = &v
	default:
		return fmt.Errorf("AccountUsage: unknown status %q", tag.Status)
	}
	return nil
}

type InventoryEntry struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Source      string `json:"source"`
	Enabled     bool   `json:"enabled"`
}

type RuntimeSettings struct {
	Enabled       bool              `json:"enabled"`
	BinPath       string            `json:"binPath"`
	DefaultModel  string            `json:"defaultModel"`
	DefaultEffort string            `json:"defaultEffort"`
	Env           map[string]string `json:"env"`
	DailyBudget   *JsNumber         `json:"dailyBudget,omitempty"`
	MaxWorking    *int64            `json:"maxWorking,omitempty"`
}

func (s RuntimeSettings) MarshalJSON() ([]byte, error) {
	type alias RuntimeSettings
	cp := alias(s)
	cp.Env = NonNilMap(cp.Env)
	return json.Marshal(cp)
}

type RuntimeInfo struct {
	Id           string            `json:"id"`
	MachineId    *string           `json:"machineId,omitempty"`
	Preset       RuntimePreset     `json:"preset"`
	Support      RuntimeSupport    `json:"support"`
	Installation Installation      `json:"installation"`
	Models       *[]ModelEntry     `json:"models"`
	Usage        *AccountUsage     `json:"usage"`
	Skills       *[]InventoryEntry `json:"skills"`
	McpServers   *[]InventoryEntry `json:"mcpServers"`
	Tools        *[]InventoryEntry `json:"tools"`
	Settings     RuntimeSettings   `json:"settings"`
	SpentToday   *JsNumber         `json:"spentToday,omitempty"`
	Quota        *RuntimeQuota     `json:"quota,omitempty"`
	Stop         string            `json:"stop"`
	CheckedAt    int64             `json:"checkedAt"`
}

func nonNilSlicePtr[T any](p *[]T) *[]T {
	if p == nil {
		return nil
	}
	s := NonNilSlice(*p)
	return &s
}

func (r RuntimeInfo) MarshalJSON() ([]byte, error) {
	type alias RuntimeInfo
	cp := alias(r)
	cp.Models = nonNilSlicePtr(cp.Models)
	cp.Skills = nonNilSlicePtr(cp.Skills)
	cp.McpServers = nonNilSlicePtr(cp.McpServers)
	cp.Tools = nonNilSlicePtr(cp.Tools)
	return json.Marshal(cp)
}

type RuntimeRefreshInput struct {
	Id string `json:"id"`
}

type RuntimeSettingUpdateInput struct {
	Id            string            `json:"id"`
	Enabled       bool              `json:"enabled"`
	BinPath       string            `json:"binPath"`
	DefaultModel  string            `json:"defaultModel"`
	DefaultEffort string            `json:"defaultEffort"`
	Env           map[string]string `json:"env"`
	DailyBudget   *JsNumber         `json:"dailyBudget,omitempty"`
	MaxWorking    *int64            `json:"maxWorking,omitempty"`
}

func (i RuntimeSettingUpdateInput) MarshalJSON() ([]byte, error) {
	type alias RuntimeSettingUpdateInput
	cp := alias(i)
	cp.Env = NonNilMap(cp.Env)
	return json.Marshal(cp)
}

type McpHostId string

const (
	McpHostIdAntigravity McpHostId = "antigravity"
	McpHostIdClaude      McpHostId = "claude"
	McpHostIdCodex       McpHostId = "codex"
	McpHostIdCursor      McpHostId = "cursor"
)

var AllMcpHostIds = []McpHostId{
	McpHostIdAntigravity,
	McpHostIdClaude,
	McpHostIdCodex,
	McpHostIdCursor,
}

func ParseMcpHostId(s string) (McpHostId, bool) {
	switch McpHostId(s) {
	case McpHostIdAntigravity, McpHostIdClaude, McpHostIdCodex, McpHostIdCursor:
		return McpHostId(s), true
	default:
		return "", false
	}
}

func (h *McpHostId) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "McpHostId", ParseMcpHostId, h)
}

type McpTransportKind string

const (
	McpTransportKindStreamableHttp McpTransportKind = "streamableHttp"
)

var AllMcpTransportKinds = []McpTransportKind{
	McpTransportKindStreamableHttp,
}

func ParseMcpTransportKind(s string) (McpTransportKind, bool) {
	switch McpTransportKind(s) {
	case McpTransportKindStreamableHttp:
		return McpTransportKind(s), true
	default:
		return "", false
	}
}

func (k *McpTransportKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "McpTransportKind", ParseMcpTransportKind, k)
}

// McpServerTransportKind is reported for third-party host inventories and legacy install detection.
type McpServerTransportKind string

const (
	McpServerTransportKindStdio          McpServerTransportKind = "stdio"
	McpServerTransportKindStreamableHttp McpServerTransportKind = "streamableHttp"
)

var AllMcpServerTransportKinds = []McpServerTransportKind{
	McpServerTransportKindStdio,
	McpServerTransportKindStreamableHttp,
}

func ParseMcpServerTransportKind(s string) (McpServerTransportKind, bool) {
	switch McpServerTransportKind(s) {
	case McpServerTransportKindStdio, McpServerTransportKindStreamableHttp:
		return McpServerTransportKind(s), true
	default:
		return "", false
	}
}

func (k *McpServerTransportKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "McpServerTransportKind", ParseMcpServerTransportKind, k)
}

type McpInstallStatusKind string

const (
	McpInstallStatusKindNotInstalled McpInstallStatusKind = "notInstalled"
	McpInstallStatusKindInstalled    McpInstallStatusKind = "installed"
	McpInstallStatusKindOutdated     McpInstallStatusKind = "outdated"
	McpInstallStatusKindUnsupported  McpInstallStatusKind = "unsupported"
)

// McpInstallStatus is internally tagged by "kind": notInstalled | installed | outdated | unsupported.
type McpInstallStatus struct {
	Kind      McpInstallStatusKind    `json:"kind"`
	Transport *McpServerTransportKind `json:"transport,omitempty"`
	Current   *McpServerTransportKind `json:"current,omitempty"`
	Reason    string                  `json:"reason,omitempty"`
}

func McpInstallStatusNotInstalled() McpInstallStatus {
	return McpInstallStatus{Kind: McpInstallStatusKindNotInstalled}
}

func McpInstallStatusInstalled(transport McpServerTransportKind) McpInstallStatus {
	return McpInstallStatus{Kind: McpInstallStatusKindInstalled, Transport: &transport}
}

func McpInstallStatusOutdated(current McpServerTransportKind, reason string) McpInstallStatus {
	return McpInstallStatus{Kind: McpInstallStatusKindOutdated, Current: &current, Reason: reason}
}

func McpInstallStatusUnsupported(reason string) McpInstallStatus {
	return McpInstallStatus{Kind: McpInstallStatusKindUnsupported, Reason: reason}
}

func (s McpInstallStatus) MarshalJSON() ([]byte, error) {
	switch s.Kind {
	case McpInstallStatusKindNotInstalled:
		return json.Marshal(struct {
			Kind McpInstallStatusKind `json:"kind"`
		}{s.Kind})
	case McpInstallStatusKindInstalled:
		if s.Transport == nil {
			return nil, fmt.Errorf("McpInstallStatus(installed): missing transport")
		}
		return json.Marshal(struct {
			Kind      McpInstallStatusKind   `json:"kind"`
			Transport McpServerTransportKind `json:"transport"`
		}{s.Kind, *s.Transport})
	case McpInstallStatusKindOutdated:
		if s.Current == nil {
			return nil, fmt.Errorf("McpInstallStatus(outdated): missing current")
		}
		return json.Marshal(struct {
			Kind    McpInstallStatusKind   `json:"kind"`
			Current McpServerTransportKind `json:"current"`
			Reason  string                 `json:"reason"`
		}{s.Kind, *s.Current, s.Reason})
	case McpInstallStatusKindUnsupported:
		return json.Marshal(struct {
			Kind   McpInstallStatusKind `json:"kind"`
			Reason string               `json:"reason"`
		}{s.Kind, s.Reason})
	default:
		return nil, fmt.Errorf("McpInstallStatus: unknown kind %q", s.Kind)
	}
}

func (s *McpInstallStatus) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind McpInstallStatusKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Kind {
	case McpInstallStatusKindNotInstalled:
		*s = McpInstallStatus{Kind: tag.Kind}
		return nil
	case McpInstallStatusKindInstalled:
		var v struct {
			Transport *McpServerTransportKind `json:"transport"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		if v.Transport == nil {
			return fmt.Errorf("McpInstallStatus(installed): missing transport")
		}
		*s = McpInstallStatus{Kind: tag.Kind, Transport: v.Transport}
		return nil
	case McpInstallStatusKindOutdated:
		var v struct {
			Current *McpServerTransportKind `json:"current"`
			Reason  string                  `json:"reason"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		if v.Current == nil {
			return fmt.Errorf("McpInstallStatus(outdated): missing current")
		}
		*s = McpInstallStatus{Kind: tag.Kind, Current: v.Current, Reason: v.Reason}
		return nil
	case McpInstallStatusKindUnsupported:
		var v struct {
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*s = McpInstallStatus{Kind: tag.Kind, Reason: v.Reason}
		return nil
	default:
		return fmt.Errorf("McpInstallStatus: unknown kind %q", tag.Kind)
	}
}

type McpHostInfo struct {
	Id             McpHostId        `json:"id"`
	Label          string           `json:"label"`
	Installed      bool             `json:"installed"`
	ConfigPath     *string          `json:"configPath,omitempty"`
	ProjectRelPath *string          `json:"projectRelPath,omitempty"`
	Status         McpInstallStatus `json:"status"`
	SupportsHttp   bool             `json:"supportsHttp"`
	HttpSnippet    *string          `json:"httpSnippet,omitempty"`
}

type McpListInput struct {
	RepoPath *string `json:"repoPath,omitempty"`
}

type McpListResult struct {
	ServerName        string        `json:"serverName"`
	HttpUrl           *string       `json:"httpUrl,omitempty"`
	RepoPath          *string       `json:"repoPath,omitempty"`
	LegacyGlobalHosts *[]McpHostId  `json:"legacyGlobalHosts,omitempty"`
	Hosts             []McpHostInfo `json:"hosts"`
}

func (r McpListResult) MarshalJSON() ([]byte, error) {
	type alias McpListResult
	cp := alias(r)
	cp.Hosts = NonNilSlice(cp.Hosts)
	return json.Marshal(cp)
}

type McpInstallInput struct {
	Host       McpHostId `json:"host"`
	RepoPath   *string   `json:"repoPath,omitempty"`
	GitExclude *bool     `json:"gitExclude,omitempty"`
}

type McpUninstallInput struct {
	Host                McpHostId `json:"host"`
	RepoPath            *string   `json:"repoPath,omitempty"`
	CleanupLegacyGlobal *bool     `json:"cleanupLegacyGlobal,omitempty"`
}

type McpServerEntry struct {
	Host       McpHostId              `json:"host"`
	Name       string                 `json:"name"`
	Transport  McpServerTransportKind `json:"transport"`
	Command    *string                `json:"command,omitempty"`
	Args       []string               `json:"args"`
	Env        map[string]string      `json:"env"`
	Url        *string                `json:"url,omitempty"`
	Headers    map[string]string      `json:"headers"`
	Enabled    bool                   `json:"enabled"`
	ConfigPath string                 `json:"configPath"`
}

func (e McpServerEntry) MarshalJSON() ([]byte, error) {
	type alias McpServerEntry
	cp := alias(e)
	cp.Args = NonNilSlice(cp.Args)
	cp.Env = NonNilMap(cp.Env)
	cp.Headers = NonNilMap(cp.Headers)
	return json.Marshal(cp)
}

type McpServerListInput struct {
	Host McpHostId `json:"host"`
}

type McpServerListResult struct {
	Host       McpHostId        `json:"host"`
	ConfigPath *string          `json:"configPath,omitempty"`
	Servers    []McpServerEntry `json:"servers"`
}

func (r McpServerListResult) MarshalJSON() ([]byte, error) {
	type alias McpServerListResult
	cp := alias(r)
	cp.Servers = NonNilSlice(cp.Servers)
	return json.Marshal(cp)
}

type McpServerSaveInput struct {
	Host         McpHostId              `json:"host"`
	PreviousName *string                `json:"previousName,omitempty"`
	Name         string                 `json:"name"`
	Transport    McpServerTransportKind `json:"transport"`
	Command      *string                `json:"command,omitempty"`
	Args         []string               `json:"args"`
	Env          map[string]string      `json:"env"`
	Url          *string                `json:"url,omitempty"`
	Headers      map[string]string      `json:"headers"`
	Enabled      bool                   `json:"enabled"`
}

func (i McpServerSaveInput) MarshalJSON() ([]byte, error) {
	type alias McpServerSaveInput
	cp := alias(i)
	cp.Args = NonNilSlice(cp.Args)
	cp.Env = NonNilMap(cp.Env)
	cp.Headers = NonNilMap(cp.Headers)
	return json.Marshal(cp)
}

type McpServerToggleInput struct {
	Host    McpHostId `json:"host"`
	Name    string    `json:"name"`
	Enabled bool      `json:"enabled"`
}

type McpServerRemoveInput struct {
	Host McpHostId `json:"host"`
	Name string    `json:"name"`
}
