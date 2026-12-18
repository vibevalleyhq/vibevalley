package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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
	return ParseWireEnum(s, AllRuntimeCapabilities)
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
	return ParseWireEnum(s, AllSessionOptions)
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
	return ParseWireEnum(s, AllVias)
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
		return MarshalTagged("Installation", "status", i.Status, i.Available)
	case InstallationStatusNotFound, InstallationStatusChecking:
		return MarshalTagOnly("status", i.Status)
	case InstallationStatusUnsupported:
		return MarshalTagged("Installation", "status", i.Status, i.Unsupported)
	default:
		return nil, fmt.Errorf("Installation: unknown status %q", i.Status)
	}
}

func (i *Installation) UnmarshalJSON(data []byte) error {
	status, err := UnmarshalStatusTag[InstallationStatus](data)
	if err != nil {
		return err
	}
	*i = Installation{Status: status}
	switch status {
	case InstallationStatusAvailable:
		return UnmarshalTagged(data, &i.Available)
	case InstallationStatusNotFound:
		i.NotFound = &InstallationNotFound{}
		return nil
	case InstallationStatusChecking:
		i.Checking = &InstallationChecking{}
		return nil
	case InstallationStatusUnsupported:
		return UnmarshalTagged(data, &i.Unsupported)
	default:
		return fmt.Errorf("Installation: unknown status %q", status)
	}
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
	return ParseWireEnum(s, AllEffortLevels)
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
		return MarshalTagged("AccountUsage", "status", u.Status, u.Ok)
	case AccountUsageStatusBalance:
		return MarshalTagged("AccountUsage", "status", u.Status, u.Balance)
	case AccountUsageStatusLoginRequired:
		return MarshalTagOnly("status", u.Status)
	case AccountUsageStatusUnavailable:
		return MarshalTagged("AccountUsage", "status", u.Status, u.Unavailable)
	default:
		return nil, fmt.Errorf("AccountUsage: unknown status %q", u.Status)
	}
}

func (u *AccountUsage) UnmarshalJSON(data []byte) error {
	status, err := UnmarshalStatusTag[AccountUsageStatus](data)
	if err != nil {
		return err
	}
	*u = AccountUsage{Status: status}
	switch status {
	case AccountUsageStatusOk:
		return UnmarshalTagged(data, &u.Ok)
	case AccountUsageStatusBalance:
		return UnmarshalTagged(data, &u.Balance)
	case AccountUsageStatusLoginRequired:
		u.LoginRequired = &AccountUsageLoginRequired{}
		return nil
	case AccountUsageStatusUnavailable:
		return UnmarshalTagged(data, &u.Unavailable)
	default:
		return fmt.Errorf("AccountUsage: unknown status %q", status)
	}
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

type RuntimeLifecycleInput struct {
	Id string `json:"id"`
}

type RuntimeInstallResult struct {
	Kind       string       `json:"kind"` // "installed" | "already_installed" | "failed" | "unsupported"
	Output     string       `json:"output,omitempty"`
	ExitCode   *int         `json:"exitCode,omitempty"`
	FailReason string       `json:"failReason,omitempty"`
	Reason     string       `json:"reason,omitempty"`
	Detail     string       `json:"detail,omitempty"`
	Runtime    *RuntimeInfo `json:"runtime,omitempty"`
}

type RuntimeUpgradeResult struct {
	Kind     string       `json:"kind"` // "upgraded" | "current" | "unchanged" | "failed" | "unsupported"
	From     string       `json:"from,omitempty"`
	To       string       `json:"to,omitempty"`
	Version  string       `json:"version,omitempty"`
	Output   string       `json:"output,omitempty"`
	ExitCode *int         `json:"exitCode,omitempty"`
	Reason   string       `json:"reason,omitempty"`
	Detail   string       `json:"detail,omitempty"`
	Runtime  *RuntimeInfo `json:"runtime,omitempty"`
}

type RuntimeAuthLoginInput struct {
	Id          string `json:"id"`
	Action      string `json:"action,omitempty"` // "" | "start" | "status" | "submit_code" | "cancel"
	Code        string `json:"code,omitempty"`
	OpenBrowser *bool  `json:"openBrowser,omitempty"`
	Region      string `json:"region,omitempty"`
}

type RuntimeAuthLoginResult struct {
	Kind       string       `json:"kind"` // "pending" | "logged_in" | "failed" | "cancelled" | "unsupported" | "idle"
	LoginURL   string       `json:"loginUrl,omitempty"`
	DeviceCode string       `json:"deviceCode,omitempty"`
	NeedsCode  bool         `json:"needsCode,omitempty"`
	Account    string       `json:"account,omitempty"`
	Plan       string       `json:"plan,omitempty"`
	Reason     string       `json:"reason,omitempty"`
	Detail     string       `json:"detail,omitempty"`
	Runtime    *RuntimeInfo `json:"runtime,omitempty"`
}

type RuntimeAuthLogoutResult struct {
	Kind    string       `json:"kind"` // "logged_out" | "failed" | "unsupported"
	Reason  string       `json:"reason,omitempty"`
	Detail  string       `json:"detail,omitempty"`
	Runtime *RuntimeInfo `json:"runtime,omitempty"`
}

type McpTransportKind string

const (
	McpTransportKindStreamableHttp McpTransportKind = "streamableHttp"
)

var AllMcpTransportKinds = []McpTransportKind{
	McpTransportKindStreamableHttp,
}

func ParseMcpTransportKind(s string) (McpTransportKind, bool) {
	return ParseWireEnum(s, AllMcpTransportKinds)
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
	return ParseWireEnum(s, AllMcpServerTransportKinds)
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
		return MarshalTagOnly("kind", s.Kind)
	case McpInstallStatusKindInstalled:
		if s.Transport == nil {
			return nil, errors.New("McpInstallStatus(installed): missing transport")
		}
		return json.Marshal(struct {
			Kind      McpInstallStatusKind   `json:"kind"`
			Transport McpServerTransportKind `json:"transport"`
		}{s.Kind, *s.Transport})
	case McpInstallStatusKindOutdated:
		if s.Current == nil {
			return nil, errors.New("McpInstallStatus(outdated): missing current")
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
	type alias McpInstallStatus
	var raw alias
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Kind {
	case McpInstallStatusKindNotInstalled:
		*s = McpInstallStatus{Kind: raw.Kind}
	case McpInstallStatusKindInstalled:
		if raw.Transport == nil {
			return errors.New("McpInstallStatus(installed): missing transport")
		}
		*s = McpInstallStatus{Kind: raw.Kind, Transport: raw.Transport}
	case McpInstallStatusKindOutdated:
		if raw.Current == nil {
			return errors.New("McpInstallStatus(outdated): missing current")
		}
		*s = McpInstallStatus{Kind: raw.Kind, Current: raw.Current, Reason: raw.Reason}
	case McpInstallStatusKindUnsupported:
		*s = McpInstallStatus{Kind: raw.Kind, Reason: raw.Reason}
	default:
		return fmt.Errorf("McpInstallStatus: unknown kind %q", raw.Kind)
	}
	return nil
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

type McpHostId string

const (
	McpHostIdAntigravity McpHostId = "antigravity"
	McpHostIdClaude      McpHostId = "claude"
	McpHostIdCodex       McpHostId = "codex"
	McpHostIdCursor      McpHostId = "cursor"
	McpHostIdPi          McpHostId = "pi"
)

var AllMcpHostIds = []McpHostId{
	McpHostIdAntigravity,
	McpHostIdClaude,
	McpHostIdCodex,
	McpHostIdCursor,
	McpHostIdPi,
}

func ParseMcpHostId(s string) (McpHostId, bool) {
	return ParseWireEnum(s, AllMcpHostIds)
}

func (h *McpHostId) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "McpHostId", ParseMcpHostId, h)
}

// LocalMachineId is the machine id for the execution host co-located in the control plane process.
const LocalMachineId = "local"

type MachinePlatform string

const (
	MachinePlatformMacos     MachinePlatform = "macos"
	MachinePlatformLinux     MachinePlatform = "linux"
	MachinePlatformContainer MachinePlatform = "container"
	MachinePlatformOther     MachinePlatform = "other"
)

var AllMachinePlatforms = []MachinePlatform{
	MachinePlatformMacos,
	MachinePlatformLinux,
	MachinePlatformContainer,
	MachinePlatformOther,
}

func ParseMachinePlatform(s string) (MachinePlatform, bool) {
	return ParseWireEnum(s, AllMachinePlatforms)
}

func (p *MachinePlatform) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MachinePlatform", ParseMachinePlatform, p)
}

type MachineStatus string

const (
	MachineStatusOnline   MachineStatus = "online"
	MachineStatusOffline  MachineStatus = "offline"
	MachineStatusDraining MachineStatus = "draining"
)

var AllMachineStatuses = []MachineStatus{
	MachineStatusOnline,
	MachineStatusOffline,
	MachineStatusDraining,
}

func ParseMachineStatus(s string) (MachineStatus, bool) {
	return ParseWireEnum(s, AllMachineStatuses)
}

func (s *MachineStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MachineStatus", ParseMachineStatus, s)
}

type RuntimeRefParseErrorKind string

const (
	RuntimeRefParseErrorInvalidFormat  RuntimeRefParseErrorKind = "invalid_format"
	RuntimeRefParseErrorEmptyMachineId RuntimeRefParseErrorKind = "empty_machine_id"
	RuntimeRefParseErrorEmptyRuntimeId RuntimeRefParseErrorKind = "empty_runtime_id"
)

type RuntimeRefParseError struct {
	Kind RuntimeRefParseErrorKind
	Raw  string
}

func (e *RuntimeRefParseError) Error() string {
	switch e.Kind {
	case RuntimeRefParseErrorEmptyMachineId:
		return fmt.Sprintf("runtime ref `%s` has an empty machine_id", e.Raw)
	case RuntimeRefParseErrorEmptyRuntimeId:
		return fmt.Sprintf("runtime ref `%s` has an empty runtime_id", e.Raw)
	default:
		return fmt.Sprintf("runtime ref `%s` must be formatted as `<machine_id>/<runtime_id>`", e.Raw)
	}
}

// RuntimeRef is a composite routing target `<machine_id>/<runtime_id>`.
type RuntimeRef struct {
	MachineId string `json:"machineId"`
	RuntimeId string `json:"runtimeId"`
}

func NewRuntimeRef(machineId, runtimeId string) RuntimeRef {
	return RuntimeRef{MachineId: machineId, RuntimeId: runtimeId}
}

func LocalRuntimeRef(runtimeId string) RuntimeRef {
	return NewRuntimeRef(LocalMachineId, runtimeId)
}

func ParseRuntimeRef(raw string) (RuntimeRef, error) {
	machineId, runtimeId, ok := strings.Cut(raw, "/")
	if !ok || strings.Contains(runtimeId, "/") {
		return RuntimeRef{}, &RuntimeRefParseError{Kind: RuntimeRefParseErrorInvalidFormat, Raw: raw}
	}
	machineId = strings.TrimSpace(machineId)
	runtimeId = strings.TrimSpace(runtimeId)
	if machineId == "" {
		return RuntimeRef{}, &RuntimeRefParseError{Kind: RuntimeRefParseErrorEmptyMachineId, Raw: raw}
	}
	if runtimeId == "" {
		return RuntimeRef{}, &RuntimeRefParseError{Kind: RuntimeRefParseErrorEmptyRuntimeId, Raw: raw}
	}
	return RuntimeRef{MachineId: machineId, RuntimeId: runtimeId}, nil
}

func (r RuntimeRef) IsLocal() bool  { return r.MachineId == LocalMachineId }
func (r RuntimeRef) String() string { return r.MachineId + "/" + r.RuntimeId }

type MachineRuntimeSummary struct {
	Id           string              `json:"id"`
	Label        string              `json:"label"`
	Models       []ModelEntry        `json:"models"`
	Capabilities []RuntimeCapability `json:"capabilities"`
	Available    bool                `json:"available"`
}

func (s MachineRuntimeSummary) MarshalJSON() ([]byte, error) {
	type alias MachineRuntimeSummary
	cp := alias(s)
	cp.Models = NonNilSlice(cp.Models)
	cp.Capabilities = NonNilSlice(cp.Capabilities)
	return json.Marshal(cp)
}

type MachineInfo struct {
	Id         string                  `json:"id"`
	Name       string                  `json:"name"`
	Platform   MachinePlatform         `json:"platform"`
	Status     MachineStatus           `json:"status"`
	Here       bool                    `json:"here"`
	Ephemeral  bool                    `json:"ephemeral"`
	JoinedAt   int64                   `json:"joinedAt"`
	LastSeenAt *int64                  `json:"lastSeenAt,omitempty"`
	Runtimes   []MachineRuntimeSummary `json:"runtimes"`
}

func (m MachineInfo) MarshalJSON() ([]byte, error) {
	type alias MachineInfo
	cp := alias(m)
	cp.Runtimes = NonNilSlice(cp.Runtimes)
	return json.Marshal(cp)
}

type MachineExecInput struct {
	MachineId string  `json:"machineId"`
	Command   string  `json:"command"`
	Cwd       *string `json:"cwd,omitempty"`
	TimeoutMs *int64  `json:"timeoutMs,omitempty"`
	SessionId *string `json:"sessionId,omitempty"`
}

type MachineExecResult struct {
	MachineId  string `json:"machineId"`
	Command    string `json:"command"`
	Cwd        string `json:"cwd"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	ExitCode   int    `json:"exitCode"`
	DurationMs int64  `json:"durationMs"`
	TimedOut   bool   `json:"timedOut,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
}
