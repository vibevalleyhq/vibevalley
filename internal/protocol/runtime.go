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
