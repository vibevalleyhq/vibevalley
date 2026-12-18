package protocol

import (
	"encoding/json"
	"fmt"
	"slices"
)

type AgentProblemLevel string

const (
	AgentProblemLevelError AgentProblemLevel = "error"
	AgentProblemLevelWarn  AgentProblemLevel = "warn"
)

var AllAgentProblemLevels = []AgentProblemLevel{
	AgentProblemLevelError,
	AgentProblemLevelWarn,
}

func ParseAgentProblemLevel(s string) (AgentProblemLevel, bool) {
	return ParseWireEnum(s, AllAgentProblemLevels)
}

func (l *AgentProblemLevel) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "AgentProblemLevel", ParseAgentProblemLevel, l)
}

type AgentProblem struct {
	Field string            `json:"field"`
	Level AgentProblemLevel `json:"level"`
	Text  string            `json:"text"`
	Fix   *Missing          `json:"fix,omitempty"`
}

type PersonaMode string

const (
	PersonaModeAppend  PersonaMode = "append"
	PersonaModeReplace PersonaMode = "replace"
	PersonaModePrompt  PersonaMode = "prompt"
)

var AllPersonaModes = []PersonaMode{
	PersonaModeAppend,
	PersonaModeReplace,
	PersonaModePrompt,
}

func ParsePersonaMode(s string) (PersonaMode, bool) {
	return ParseWireEnum(s, AllPersonaModes)
}

func (m *PersonaMode) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "PersonaMode", ParsePersonaMode, m)
}

// Toolset identifies capability groups controlling which built-in farm tools an agent profile can call.
type Toolset string

const (
	ToolsetIssue    Toolset = "issue"
	ToolsetSession  Toolset = "session"
	ToolsetChannel  Toolset = "channel"
	ToolsetRepo     Toolset = "repo"
	ToolsetCron     Toolset = "cron"
	ToolsetResource Toolset = "resource"
	ToolsetMemory   Toolset = "memory"
	ToolsetMedia    Toolset = "media"
	ToolsetLibrary  Toolset = "library"
	ToolsetNote     Toolset = "note"
)

var AllToolsets = []Toolset{
	ToolsetIssue,
	ToolsetSession,
	ToolsetChannel,
	ToolsetRepo,
	ToolsetCron,
	ToolsetResource,
	ToolsetMemory,
	ToolsetMedia,
	ToolsetLibrary,
	ToolsetNote,
}

func ParseToolset(s string) (Toolset, bool) {
	return ParseWireEnum(s, AllToolsets)
}

func (t *Toolset) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Toolset", ParseToolset, t)
}

// ToolsetDefaultsFor returns the default enabled toolsets for an agent role.
func ToolsetDefaultsFor(role AgentRole) []Toolset {
	switch role {
	case AgentRoleOrchestrator:
		return slices.Clone(AllToolsets)
	default:
		return []Toolset{
			ToolsetIssue,
			ToolsetSession,
			ToolsetChannel,
			ToolsetResource,
			ToolsetMemory,
			ToolsetLibrary,
			ToolsetNote,
		}
	}
}

type MCPServerStdio struct {
	Name    string            `json:"name"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}

func (s MCPServerStdio) MarshalJSON() ([]byte, error) {
	type alias MCPServerStdio
	cp := alias(s)
	cp.Args = NonNilSlice(cp.Args)
	cp.Env = NonNilMap(cp.Env)
	return json.Marshal(cp)
}

type MCPServerHTTP struct {
	Name    string            `json:"name"`
	Url     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

func (s MCPServerHTTP) MarshalJSON() ([]byte, error) {
	type alias MCPServerHTTP
	cp := alias(s)
	cp.Headers = NonNilMap(cp.Headers)
	return json.Marshal(cp)
}

type MCPServerType string

const (
	MCPServerTypeStdio MCPServerType = "stdio"
	MCPServerTypeHttp  MCPServerType = "http"
)

// MCPServer is internally tagged by "type": stdio | http.
type MCPServer struct {
	Type  MCPServerType   `json:"type"`
	Stdio *MCPServerStdio `json:"-"`
	Http  *MCPServerHTTP  `json:"-"`
}

func NewMCPServerStdio(s MCPServerStdio) MCPServer {
	return MCPServer{Type: MCPServerTypeStdio, Stdio: &s}
}

func NewMCPServerHTTP(h MCPServerHTTP) MCPServer {
	return MCPServer{Type: MCPServerTypeHttp, Http: &h}
}

func (m MCPServer) MarshalJSON() ([]byte, error) {
	switch m.Type {
	case MCPServerTypeStdio:
		return MarshalTagged("MCPServer", "type", m.Type, m.Stdio)
	case MCPServerTypeHttp:
		return MarshalTagged("MCPServer", "type", m.Type, m.Http)
	default:
		return nil, fmt.Errorf("MCPServer: unknown type %q", m.Type)
	}
}

func (m *MCPServer) UnmarshalJSON(data []byte) error {
	t, err := UnmarshalTypeTag[MCPServerType](data)
	if err != nil {
		return err
	}
	*m = MCPServer{Type: t}
	switch t {
	case MCPServerTypeStdio:
		return UnmarshalTagged(data, &m.Stdio)
	case MCPServerTypeHttp:
		return UnmarshalTagged(data, &m.Http)
	default:
		return fmt.Errorf("MCPServer: unknown type %q", t)
	}
}

type Species string

const (
	SpeciesBear     Species = "bear"
	SpeciesRabbit   Species = "rabbit"
	SpeciesFox      Species = "fox"
	SpeciesCat      Species = "cat"
	SpeciesOwl      Species = "owl"
	SpeciesHedgehog Species = "hedgehog"
	SpeciesRaccoon  Species = "raccoon"
)

var AllSpecies = []Species{
	SpeciesBear,
	SpeciesRabbit,
	SpeciesFox,
	SpeciesCat,
	SpeciesOwl,
	SpeciesHedgehog,
	SpeciesRaccoon,
}

func ParseSpecies(s string) (Species, bool) {
	return ParseWireEnum(s, AllSpecies)
}

func (s *Species) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Species", ParseSpecies, s)
}

type Outfit string

const (
	OutfitFarmer   Outfit = "farmer"
	OutfitGardener Outfit = "gardener"
	OutfitRain     Outfit = "rain"
	OutfitWinter   Outfit = "winter"
)

var AllOutfits = []Outfit{
	OutfitFarmer,
	OutfitGardener,
	OutfitRain,
	OutfitWinter,
}

func ParseOutfit(s string) (Outfit, bool) {
	return ParseWireEnum(s, AllOutfits)
}

func (o *Outfit) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Outfit", ParseOutfit, o)
}

type Build string

const (
	BuildBiped  Build = "biped"
	BuildTreads Build = "treads"
	BuildWheel  Build = "wheel"
	BuildHopper Build = "hopper"
	BuildHover  Build = "hover"
)

var AllBuilds = []Build{
	BuildBiped,
	BuildTreads,
	BuildWheel,
	BuildHopper,
	BuildHover,
}

func ParseBuild(s string) (Build, bool) {
	return ParseWireEnum(s, AllBuilds)
}

func (b *Build) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Build", ParseBuild, b)
}

type Head string

const (
	HeadRounded  Head = "rounded"
	HeadTerminal Head = "terminal"
	HeadDome     Head = "dome"
	HeadOrb      Head = "orb"
	HeadSaucer   Head = "saucer"
)

var AllHeads = []Head{
	HeadRounded,
	HeadTerminal,
	HeadDome,
	HeadOrb,
	HeadSaucer,
}

func ParseHead(s string) (Head, bool) {
	return ParseWireEnum(s, AllHeads)
}

func (h *Head) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Head", ParseHead, h)
}

type OrchestratorLook string

const (
	OrchestratorLookFarmer   OrchestratorLook = "farmer"
	OrchestratorLookForeman  OrchestratorLook = "foreman"
	OrchestratorLookAuntie   OrchestratorLook = "auntie"
	OrchestratorLookGrandpa  OrchestratorLook = "grandpa"
	OrchestratorLookGardener OrchestratorLook = "gardener"
	OrchestratorLookRobot    OrchestratorLook = "robot"
)

var AllOrchestratorLooks = []OrchestratorLook{
	OrchestratorLookFarmer,
	OrchestratorLookForeman,
	OrchestratorLookAuntie,
	OrchestratorLookGrandpa,
	OrchestratorLookGardener,
	OrchestratorLookRobot,
}

func ParseOrchestratorLook(s string) (OrchestratorLook, bool) {
	return ParseWireEnum(s, AllOrchestratorLooks)
}

func (l *OrchestratorLook) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "OrchestratorLook", ParseOrchestratorLook, l)
}

type Look struct {
	Species      *Species          `json:"species"`
	Outfit       *Outfit           `json:"outfit"`
	Orchestrator *OrchestratorLook `json:"orchestrator"`
	Build        Build             `json:"build"`
	Head         Head              `json:"head"`
	Body         string            `json:"body"`
	Trim         string            `json:"trim"`
	Hat          string            `json:"hat"`
	Eye          string            `json:"eye"`
	Avatar       *string           `json:"avatar,omitempty"`
}

type TemplateCategory string

const (
	TemplateCategoryEngineering   TemplateCategory = "engineering"
	TemplateCategoryProduct       TemplateCategory = "product"
	TemplateCategoryResearch      TemplateCategory = "research"
	TemplateCategoryOrchestration TemplateCategory = "orchestration"
)

var AllTemplateCategories = []TemplateCategory{
	TemplateCategoryEngineering,
	TemplateCategoryProduct,
	TemplateCategoryResearch,
	TemplateCategoryOrchestration,
}

func ParseTemplateCategory(s string) (TemplateCategory, bool) {
	return ParseWireEnum(s, AllTemplateCategories)
}

func (c *TemplateCategory) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "TemplateCategory", ParseTemplateCategory, c)
}

// AgentFrom records where a profile came from: a template's id and the version it had then.
type AgentFrom struct {
	Template string `json:"template"`
	Version  int64  `json:"version"`
}

// AgentExecutionMode controls how a teammate executes work: managed vs external.
type AgentExecutionMode string

const (
	AgentExecutionModeManaged  AgentExecutionMode = "managed"
	AgentExecutionModeExternal AgentExecutionMode = "external"
)

var AllAgentExecutionModes = []AgentExecutionMode{
	AgentExecutionModeManaged,
	AgentExecutionModeExternal,
}

func ParseAgentExecutionMode(s string) (AgentExecutionMode, bool) {
	return ParseWireEnum(s, AllAgentExecutionModes)
}

func (m *AgentExecutionMode) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "AgentExecutionMode", ParseAgentExecutionMode, m)
}

type Agent struct {
	Id              string             `json:"id"`
	Code            string             `json:"code"`
	Name            string             `json:"name"`
	Role            AgentRole          `json:"role"`
	Mode            AgentExecutionMode `json:"mode"`
	Duty            string             `json:"duty"`
	Enabled         bool               `json:"enabled"`
	Runtime         string             `json:"runtime"`
	MachineId       *string            `json:"machineId,omitempty"`
	Model           string             `json:"model"`
	Effort          string             `json:"effort"`
	Persona         string             `json:"persona"`
	PersonaMode     PersonaMode        `json:"personaMode"`
	Skills          []string           `json:"skills"`
	Toolsets        []Toolset          `json:"toolsets"`
	McpServers      []MCPServer        `json:"mcpServers"`
	DisallowedTools []string           `json:"disallowedTools"`
	Env             map[string]string  `json:"env"`
	Workdir         string             `json:"workdir"`
	Tags            []string           `json:"tags"`
	Look            Look               `json:"look"`
	Voice           *string            `json:"voice,omitempty"`
	From            *AgentFrom         `json:"from,omitempty"`
	DefaultRuntime  *string            `json:"defaultRuntime,omitempty"`
}

func (a Agent) MarshalJSON() ([]byte, error) {
	type alias Agent
	cp := alias(a)
	if cp.Mode == "" {
		cp.Mode = AgentExecutionModeManaged
	}
	cp.Skills = NonNilSlice(cp.Skills)
	cp.Toolsets = NonNilSlice(cp.Toolsets)
	cp.McpServers = NonNilSlice(cp.McpServers)
	cp.DisallowedTools = NonNilSlice(cp.DisallowedTools)
	cp.Env = NonNilMap(cp.Env)
	cp.Tags = NonNilSlice(cp.Tags)
	return json.Marshal(cp)
}

func (a *Agent) UnmarshalJSON(data []byte) error {
	type alias Agent
	var tmp alias
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	if tmp.Mode == "" {
		tmp.Mode = AgentExecutionModeManaged
	}
	*a = Agent(tmp)
	return nil
}

type AgentTemplateSource string

const (
	AgentTemplateSourceBuiltIn AgentTemplateSource = "builtIn"
	AgentTemplateSourceAdded   AgentTemplateSource = "added"
)

var AllAgentTemplateSources = []AgentTemplateSource{
	AgentTemplateSourceBuiltIn,
	AgentTemplateSourceAdded,
}

func ParseAgentTemplateSource(s string) (AgentTemplateSource, bool) {
	return ParseWireEnum(s, AllAgentTemplateSources)
}

func (s *AgentTemplateSource) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "AgentTemplateSource", ParseAgentTemplateSource, s)
}

// AgentTemplate is a recipe for a profile (agent.json and persona.md in a folder).
type AgentTemplate struct {
	Id          string              `json:"id"`
	Version     int64               `json:"version"`
	Role        AgentRole           `json:"role"`
	Name        string              `json:"name"`
	Duty        string              `json:"duty"`
	Tags        []string            `json:"tags"`
	Runtime     string              `json:"runtime"`
	Model       string              `json:"model"`
	Effort      string              `json:"effort"`
	PersonaMode PersonaMode         `json:"personaMode"`
	Look        Look                `json:"look"`
	Persona     string              `json:"persona"`
	Source      AgentTemplateSource `json:"source"`
	Category    *TemplateCategory   `json:"category,omitempty"`
	Style       *string             `json:"style,omitempty"`
	Skills      []string            `json:"skills"`
	Installed   []string            `json:"installed"`
}

func (t AgentTemplate) MarshalJSON() ([]byte, error) {
	type alias AgentTemplate
	cp := alias(t)
	cp.Tags = NonNilSlice(cp.Tags)
	cp.Skills = NonNilSlice(cp.Skills)
	cp.Installed = NonNilSlice(cp.Installed)
	return json.Marshal(cp)
}

type AgentValidateRequest struct {
	Agents []Agent `json:"agents"`
}

func (r AgentValidateRequest) MarshalJSON() ([]byte, error) {
	type alias AgentValidateRequest
	cp := alias(r)
	cp.Agents = NonNilSlice(cp.Agents)
	return json.Marshal(cp)
}

type AgentValidation struct {
	Id       string         `json:"id"`
	Problems []AgentProblem `json:"problems"`
}

func (v AgentValidation) MarshalJSON() ([]byte, error) {
	type alias AgentValidation
	cp := alias(v)
	cp.Problems = NonNilSlice(cp.Problems)
	return json.Marshal(cp)
}

type Skill struct {
	Id          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Body        string `json:"body"`
	BuiltIn     *bool  `json:"builtIn,omitempty"`
}

type AgentDeleteInput struct {
	Id string `json:"id"`
}

type AgentTemplateInstallInput struct {
	Id      string  `json:"id"`
	Runtime *string `json:"runtime,omitempty"`
}

type AgentTemplateUpdateInput struct {
	Agent string `json:"agent"`
}

type AgentTemplateAddInput struct {
	Path string `json:"path"`
}

type SkillDeleteInput struct {
	Id string `json:"id"`
}

type AgentRegisterInput struct {
	Id      *string   `json:"id,omitempty"`
	Name    string    `json:"name"`
	Runtime *string   `json:"runtime,omitempty"`
	Duty    *string   `json:"duty,omitempty"`
	Avatar  *string   `json:"avatar,omitempty"`
	Code    *string   `json:"code,omitempty"`
	Tags    *[]string `json:"tags,omitempty"`
}

type RecallPreview struct {
	Lines []string `json:"lines"`
	Chars int64    `json:"chars"`
	Limit int64    `json:"limit"`
}

func (p RecallPreview) MarshalJSON() ([]byte, error) {
	type alias RecallPreview
	cp := alias(p)
	cp.Lines = NonNilSlice(cp.Lines)
	return json.Marshal(cp)
}

type MemoryKind string

const (
	MemoryKindNote    MemoryKind = "note"
	MemoryKindIssue   MemoryKind = "issue"
	MemoryKindProfile MemoryKind = "profile"
	MemoryKindEpisode MemoryKind = "episode"
)

var AllMemoryKinds = []MemoryKind{
	MemoryKindNote,
	MemoryKindIssue,
	MemoryKindProfile,
	MemoryKindEpisode,
}

func ParseMemoryKind(s string) (MemoryKind, bool) {
	return ParseWireEnum(s, AllMemoryKinds)
}

func (k *MemoryKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MemoryKind", ParseMemoryKind, k)
}

type Memory struct {
	Id         string     `json:"id"`
	Agent      string     `json:"agent"`
	Kind       MemoryKind `json:"kind"`
	Text       string     `json:"text"`
	Author     ActorKind  `json:"author"`
	Repo       *string    `json:"repo,omitempty"`
	Session    *SessionId `json:"session,omitempty"`
	At         int64      `json:"at"`
	Recalled   int64      `json:"recalled"`
	RecalledAt *int64     `json:"recalledAt,omitempty"`
	Fading     bool       `json:"fading"`
	Source     *string    `json:"source,omitempty"`
	Scope      *string    `json:"scope,omitempty"`
	Title      *string    `json:"title,omitempty"`
	Importance *int64     `json:"importance,omitempty"`
	ReplacedBy *string    `json:"replacedBy,omitempty"`
}

type MemoryRequest struct {
	Text       string      `json:"text"`
	Repo       *string     `json:"repo,omitempty"`
	RequestKey *string     `json:"requestKey,omitempty"`
	Kind       *MemoryKind `json:"kind,omitempty"`
	Scope      *string     `json:"scope,omitempty"`
	Title      *string     `json:"title,omitempty"`
	Importance *int64      `json:"importance,omitempty"`
}

type MemoryScopeKind string

const (
	MemoryScopeKindGlobal  MemoryScopeKind = "global"
	MemoryScopeKindRepo    MemoryScopeKind = "repo"
	MemoryScopeKindFarm    MemoryScopeKind = "farm"
	MemoryScopeKindUnknown MemoryScopeKind = "unknown"
)

// MemoryScope is internally tagged by "kind": global | repo | farm | unknown.
type MemoryScope struct {
	Kind MemoryScopeKind `json:"kind"`
	Repo string          `json:"repo,omitempty"`
}

func MemoryScopeGlobal() MemoryScope { return MemoryScope{Kind: MemoryScopeKindGlobal} }
func MemoryScopeRepo(repo string) MemoryScope {
	return MemoryScope{Kind: MemoryScopeKindRepo, Repo: repo}
}
func MemoryScopeFarm() MemoryScope    { return MemoryScope{Kind: MemoryScopeKindFarm} }
func MemoryScopeUnknown() MemoryScope { return MemoryScope{Kind: MemoryScopeKindUnknown} }

func (s MemoryScope) MarshalJSON() ([]byte, error) {
	switch s.Kind {
	case MemoryScopeKindGlobal, MemoryScopeKindFarm, MemoryScopeKindUnknown:
		return json.Marshal(struct {
			Kind MemoryScopeKind `json:"kind"`
		}{Kind: s.Kind})
	case MemoryScopeKindRepo:
		return json.Marshal(struct {
			Kind MemoryScopeKind `json:"kind"`
			Repo string          `json:"repo"`
		}{Kind: s.Kind, Repo: s.Repo})
	default:
		return nil, fmt.Errorf("MemoryScope: unknown kind %q", s.Kind)
	}
}

func (s *MemoryScope) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind MemoryScopeKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Kind {
	case MemoryScopeKindGlobal, MemoryScopeKindFarm, MemoryScopeKindUnknown:
		*s = MemoryScope{Kind: tag.Kind}
		return nil
	case MemoryScopeKindRepo:
		var v struct {
			Repo string `json:"repo"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*s = MemoryScope{Kind: tag.Kind, Repo: v.Repo}
		return nil
	default:
		return fmt.Errorf("MemoryScope: unknown kind %q", tag.Kind)
	}
}

// MemoryFound is a memory a search found, with the source it came from and how well it matched.
type MemoryFound struct {
	Id         string      `json:"id"`
	Agent      string      `json:"agent"`
	Kind       MemoryKind  `json:"kind"`
	Text       string      `json:"text"`
	Author     ActorKind   `json:"author"`
	Repo       *string     `json:"repo,omitempty"`
	Session    *SessionId  `json:"session,omitempty"`
	At         int64       `json:"at"`
	Recalled   int64       `json:"recalled"`
	RecalledAt *int64      `json:"recalledAt,omitempty"`
	Fading     bool        `json:"fading"`
	Source     string      `json:"source"`
	Score      JsNumber    `json:"score"`
	Scope      MemoryScope `json:"scope"`
	Title      *string     `json:"title,omitempty"`
	Importance *int64      `json:"importance,omitempty"`
	ReplacedBy *string     `json:"replacedBy,omitempty"`
}

type MemorySearch struct {
	Found    []MemoryFound `json:"found"`
	Coverage []string      `json:"coverage"`
}

func (s MemorySearch) MarshalJSON() ([]byte, error) {
	type alias MemorySearch
	cp := alias(s)
	cp.Found = NonNilSlice(cp.Found)
	cp.Coverage = NonNilSlice(cp.Coverage)
	return json.Marshal(cp)
}

type MemoryList struct {
	Memories []Memory           `json:"memories"`
	Sources  []MemorySourceInfo `json:"sources"`
}

func (l MemoryList) MarshalJSON() ([]byte, error) {
	type alias MemoryList
	cp := alias(l)
	cp.Memories = NonNilSlice(cp.Memories)
	cp.Sources = NonNilSlice(cp.Sources)
	return json.Marshal(cp)
}

type MemoryListInput struct {
	Agent string `json:"agent"`
}

type MemoryRecallInput struct {
	Agent string  `json:"agent"`
	Repo  *string `json:"repo,omitempty"`
	Text  *string `json:"text,omitempty"`
}

type MemoryCreateInput struct {
	Agent      string      `json:"agent"`
	Text       string      `json:"text"`
	Repo       *string     `json:"repo,omitempty"`
	RequestKey *string     `json:"requestKey,omitempty"`
	Kind       *MemoryKind `json:"kind,omitempty"`
	Scope      *string     `json:"scope,omitempty"`
	Title      *string     `json:"title,omitempty"`
	Importance *int64      `json:"importance,omitempty"`
}

type MemorySearchInput struct {
	Agent *string `json:"agent,omitempty"`
	Repo  *string `json:"repo,omitempty"`
	Text  *string `json:"text,omitempty"`
}

type MemoryDeleteInput struct {
	Agent  string `json:"agent"`
	Memory string `json:"memory"`
}

// OptionalNullableString encodes Rust's `#[serde(default, with = "::serde_with::rust::double_option")] Option<Option<String>>`:
//   - Set == false: field omitted on JSON marshal (keeps existing value)
//   - Set == true, Value == nil: field marshals as JSON `null` (clears existing value)
//   - Set == true, Value != nil: field marshals as JSON string (replaces existing value)
type OptionalNullableString struct {
	Set   bool
	Value *string
}

func KeepString() OptionalNullableString {
	return OptionalNullableString{}
}

func ClearString() OptionalNullableString {
	return OptionalNullableString{Set: true, Value: nil}
}

func SetString(v string) OptionalNullableString {
	return OptionalNullableString{Set: true, Value: &v}
}

func (o OptionalNullableString) IsZero() bool { return !o.Set }

func (o OptionalNullableString) MarshalJSON() ([]byte, error) {
	if !o.Set || o.Value == nil {
		return []byte("null"), nil
	}
	return json.Marshal(*o.Value)
}

func (o *OptionalNullableString) UnmarshalJSON(data []byte) error {
	o.Set = true
	if isNullJSON(data) {
		o.Value = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	o.Value = &s
	return nil
}

type ModelCapability string

const (
	ModelCapabilityChat     ModelCapability = "chat"
	ModelCapabilityAsr      ModelCapability = "asr"
	ModelCapabilityTts      ModelCapability = "tts"
	ModelCapabilityRealtime ModelCapability = "realtime"
	ModelCapabilityVision   ModelCapability = "vision"
	ModelCapabilityImage    ModelCapability = "image"
)

var AllModelCapabilities = []ModelCapability{
	ModelCapabilityChat,
	ModelCapabilityAsr,
	ModelCapabilityTts,
	ModelCapabilityRealtime,
	ModelCapabilityVision,
	ModelCapabilityImage,
}

func ParseModelCapability(s string) (ModelCapability, bool) {
	return ParseWireEnum(s, AllModelCapabilities)
}

func (c *ModelCapability) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ModelCapability", ParseModelCapability, c)
}

type ProviderModel struct {
	Id             string            `json:"id"`
	Owner          string            `json:"owner"`
	Capabilities   []ModelCapability `json:"capabilities"`
	ContextWindow  *int64            `json:"contextWindow,omitempty"`
	InputPriceUsd  *float64          `json:"inputPriceUsd,omitempty"`
	OutputPriceUsd *float64          `json:"outputPriceUsd,omitempty"`
}

func (m ProviderModel) MarshalJSON() ([]byte, error) {
	type alias ProviderModel
	cp := alias(m)
	cp.Capabilities = NonNilSlice(cp.Capabilities)
	return json.Marshal(cp)
}

type ProviderConnectionAdapter string

const (
	ProviderConnectionAdapterDeepSeek     ProviderConnectionAdapter = "deepseek"
	ProviderConnectionAdapterMiniMax      ProviderConnectionAdapter = "minimax"
	ProviderConnectionAdapterMoss         ProviderConnectionAdapter = "moss"
	ProviderConnectionAdapterKimi         ProviderConnectionAdapter = "kimi"
	ProviderConnectionAdapterOpenRouter   ProviderConnectionAdapter = "openrouter"
	ProviderConnectionAdapterQwen         ProviderConnectionAdapter = "qwen"
	ProviderConnectionAdapterZhipu        ProviderConnectionAdapter = "zhipu"
	ProviderConnectionAdapterSiliconFlow  ProviderConnectionAdapter = "siliconflow"
	ProviderConnectionAdapterDoubao       ProviderConnectionAdapter = "doubao"
	ProviderConnectionAdapterOpenAi       ProviderConnectionAdapter = "openai"
	ProviderConnectionAdapterAnthropic    ProviderConnectionAdapter = "anthropic"
	ProviderConnectionAdapterGemini       ProviderConnectionAdapter = "gemini"
	ProviderConnectionAdapterGrok         ProviderConnectionAdapter = "grok"
	ProviderConnectionAdapterCustomOpenAi ProviderConnectionAdapter = "custom"
)

var AllProviderConnectionAdapters = []ProviderConnectionAdapter{
	ProviderConnectionAdapterDeepSeek,
	ProviderConnectionAdapterMiniMax,
	ProviderConnectionAdapterMoss,
	ProviderConnectionAdapterKimi,
	ProviderConnectionAdapterOpenRouter,
	ProviderConnectionAdapterQwen,
	ProviderConnectionAdapterZhipu,
	ProviderConnectionAdapterSiliconFlow,
	ProviderConnectionAdapterDoubao,
	ProviderConnectionAdapterOpenAi,
	ProviderConnectionAdapterAnthropic,
	ProviderConnectionAdapterGemini,
	ProviderConnectionAdapterGrok,
	ProviderConnectionAdapterCustomOpenAi,
}

func ParseProviderConnectionAdapter(s string) (ProviderConnectionAdapter, bool) {
	return ParseWireEnum(s, AllProviderConnectionAdapters)
}

func (a *ProviderConnectionAdapter) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ProviderConnectionAdapter", ParseProviderConnectionAdapter, a)
}

type WebSearchEngine string

const (
	WebSearchEngineAuto    WebSearchEngine = "auto"
	WebSearchEngineTavily  WebSearchEngine = "tavily"
	WebSearchEngineExa     WebSearchEngine = "exa"
	WebSearchEngineBrave   WebSearchEngine = "brave"
	WebSearchEngineBocha   WebSearchEngine = "bocha"
	WebSearchEngineSearxng WebSearchEngine = "searxng"
)

var AllWebSearchEngines = []WebSearchEngine{
	WebSearchEngineAuto,
	WebSearchEngineTavily,
	WebSearchEngineExa,
	WebSearchEngineBrave,
	WebSearchEngineBocha,
	WebSearchEngineSearxng,
}

func ParseWebSearchEngine(s string) (WebSearchEngine, bool) {
	return ParseWireEnum(s, AllWebSearchEngines)
}

func (e *WebSearchEngine) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "WebSearchEngine", ParseWebSearchEngine, e)
}

type WebSearchConfig struct {
	Engine  WebSearchEngine `json:"engine"`
	Key     KeyStatus       `json:"key"`
	BaseUrl *string         `json:"baseUrl,omitempty"`
}

func (c WebSearchConfig) MarshalJSON() ([]byte, error) {
	type alias WebSearchConfig
	cp := alias(c)
	if cp.Engine == "" {
		cp.Engine = WebSearchEngineAuto
	}
	return json.Marshal(cp)
}

func (c *WebSearchConfig) UnmarshalJSON(data []byte) error {
	type alias WebSearchConfig
	var tmp alias
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	if tmp.Engine == "" {
		tmp.Engine = WebSearchEngineAuto
	}
	*c = WebSearchConfig(tmp)
	return nil
}

type WebSearchUpdate struct {
	Engine  WebSearchEngine        `json:"engine"`
	Key     OptionalNullableString `json:"key,omitzero"`
	BaseUrl OptionalNullableString `json:"baseUrl,omitzero"`
}

func (u WebSearchUpdate) MarshalJSON() ([]byte, error) {
	type alias WebSearchUpdate
	cp := alias(u)
	if cp.Engine == "" {
		cp.Engine = WebSearchEngineAuto
	}
	return json.Marshal(cp)
}

func (u *WebSearchUpdate) UnmarshalJSON(data []byte) error {
	type alias WebSearchUpdate
	var tmp alias
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	if tmp.Engine == "" {
		tmp.Engine = WebSearchEngineAuto
	}
	*u = WebSearchUpdate(tmp)
	return nil
}

type ProviderVerificationStatus string

const (
	ProviderVerificationStatusUnverified ProviderVerificationStatus = "unverified"
	ProviderVerificationStatusVerified   ProviderVerificationStatus = "verified"
	ProviderVerificationStatusFailed     ProviderVerificationStatus = "failed"
)

var AllProviderVerificationStatuses = []ProviderVerificationStatus{
	ProviderVerificationStatusUnverified,
	ProviderVerificationStatusVerified,
	ProviderVerificationStatusFailed,
}

func ParseProviderVerificationStatus(s string) (ProviderVerificationStatus, bool) {
	return ParseWireEnum(s, AllProviderVerificationStatuses)
}

func (v *ProviderVerificationStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ProviderVerificationStatus", ParseProviderVerificationStatus, v)
}

type ProviderVerification struct {
	Status    ProviderVerificationStatus `json:"status"`
	CheckedAt *int64                     `json:"checkedAt,omitempty"`
	Error     *string                    `json:"error,omitempty"`
}

func (v ProviderVerification) MarshalJSON() ([]byte, error) {
	type alias ProviderVerification
	cp := alias(v)
	if cp.Status == "" {
		cp.Status = ProviderVerificationStatusUnverified
	}
	return json.Marshal(cp)
}

func (v *ProviderVerification) UnmarshalJSON(data []byte) error {
	type alias ProviderVerification
	var tmp alias
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	if tmp.Status == "" {
		tmp.Status = ProviderVerificationStatusUnverified
	}
	*v = ProviderVerification(tmp)
	return nil
}

type ProviderConnection struct {
	Id           string                    `json:"id"`
	Name         string                    `json:"name"`
	Adapter      ProviderConnectionAdapter `json:"adapter"`
	Enabled      bool                      `json:"enabled"`
	Key          KeyStatus                 `json:"key"`
	BaseUrl      *string                   `json:"baseUrl,omitempty"`
	Models       []ProviderModel           `json:"models"`
	Verification *ProviderVerification     `json:"verification,omitempty"`
}

func (c ProviderConnection) MarshalJSON() ([]byte, error) {
	type alias ProviderConnection
	cp := alias(c)
	cp.Models = NonNilSlice(cp.Models)
	return json.Marshal(cp)
}

type ProviderBinding struct {
	Connection string `json:"connection"`
	Model      string `json:"model"`
}

type ProviderScene string

const (
	ProviderSceneOrchestrator  ProviderScene = "orchestrator"
	ProviderScenePolish        ProviderScene = "polish"
	ProviderSceneTranscription ProviderScene = "transcription"
	ProviderSceneSpeech        ProviderScene = "speech"
	ProviderSceneSpeakers      ProviderScene = "speakers"
	ProviderSceneVoiceDesign   ProviderScene = "voiceDesign"
	ProviderSceneLive          ProviderScene = "live"
	ProviderSceneVision        ProviderScene = "vision"
	ProviderSceneImage         ProviderScene = "image"
	ProviderSceneUnderstanding ProviderScene = "understanding"
)

var AllProviderScenes = []ProviderScene{
	ProviderSceneOrchestrator,
	ProviderScenePolish,
	ProviderSceneTranscription,
	ProviderSceneSpeech,
	ProviderSceneSpeakers,
	ProviderSceneVoiceDesign,
	ProviderSceneLive,
	ProviderSceneVision,
	ProviderSceneImage,
	ProviderSceneUnderstanding,
}

func ParseProviderScene(s string) (ProviderScene, bool) {
	return ParseWireEnum(s, AllProviderScenes)
}

func (s ProviderScene) I18nKey() string {
	return "server.provider.use." + string(s)
}

func (s ProviderScene) RequiredCapability() ModelCapability {
	switch s {
	case ProviderSceneOrchestrator, ProviderScenePolish:
		return ModelCapabilityChat
	case ProviderSceneTranscription:
		return ModelCapabilityAsr
	case ProviderSceneSpeech, ProviderSceneSpeakers, ProviderSceneVoiceDesign:
		return ModelCapabilityTts
	case ProviderSceneLive:
		return ModelCapabilityRealtime
	case ProviderSceneVision, ProviderSceneUnderstanding:
		return ModelCapabilityVision
	case ProviderSceneImage:
		return ModelCapabilityImage
	default:
		return ModelCapabilityChat
	}
}

func (s *ProviderScene) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ProviderScene", ParseProviderScene, s)
}

type ProviderScenePolicy struct {
	Scene     ProviderScene     `json:"scene"`
	Fallbacks []ProviderBinding `json:"fallbacks"`
	WebSearch *bool             `json:"webSearch,omitempty"`
}

func (p ProviderScenePolicy) MarshalJSON() ([]byte, error) {
	type alias ProviderScenePolicy
	cp := alias(p)
	cp.Fallbacks = NonNilSlice(cp.Fallbacks)
	return json.Marshal(cp)
}

type ProviderStatus struct {
	Revision      int64                 `json:"revision"`
	Connections   []ProviderConnection  `json:"connections"`
	Orchestrator  *ProviderBinding      `json:"orchestrator"`
	Polish        *ProviderBinding      `json:"polish"`
	Image         *ProviderBinding      `json:"image"`
	Live          *ProviderBinding      `json:"live"`
	Speakers      *ProviderBinding      `json:"speakers"`
	VoiceDesign   *ProviderBinding      `json:"voiceDesign"`
	Transcription *ProviderBinding      `json:"transcription"`
	Vision        *ProviderBinding      `json:"vision"`
	Understanding *ProviderBinding      `json:"understanding"`
	Speech        *ProviderBinding      `json:"speech"`
	ScenePolicies []ProviderScenePolicy `json:"scenePolicies"`
	WebSearch     *WebSearchConfig      `json:"webSearch,omitempty"`
	Chat          Readiness             `json:"chat"`
}

func (s ProviderStatus) MarshalJSON() ([]byte, error) {
	type alias ProviderStatus
	cp := alias(s)
	cp.Connections = NonNilSlice(cp.Connections)
	cp.ScenePolicies = NonNilSlice(cp.ScenePolicies)
	return json.Marshal(cp)
}

func (s *ProviderStatus) UnmarshalJSON(data []byte) error {
	type alias ProviderStatus
	var raw struct {
		alias
		Chat *Readiness `json:"chat"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*s = ProviderStatus(raw.alias)
	if raw.Chat != nil {
		s.Chat = *raw.Chat
	} else {
		s.Chat = DefaultReadiness()
	}
	return nil
}

type ProviderConnectionUpdate struct {
	Id      string                    `json:"id"`
	Name    string                    `json:"name"`
	Adapter ProviderConnectionAdapter `json:"adapter"`
	Enabled bool                      `json:"enabled"`
	Key     OptionalNullableString    `json:"key,omitzero"`
	BaseUrl OptionalNullableString    `json:"baseUrl,omitzero"`
}

type ProviderUpdate struct {
	Revision      int64                      `json:"revision"`
	Connections   []ProviderConnectionUpdate `json:"connections"`
	Orchestrator  *ProviderBinding           `json:"orchestrator"`
	Polish        *ProviderBinding           `json:"polish"`
	Speech        *ProviderBinding           `json:"speech"`
	Understanding *ProviderBinding           `json:"understanding"`
	Image         *ProviderBinding           `json:"image"`
	Live          *ProviderBinding           `json:"live"`
	Speakers      *ProviderBinding           `json:"speakers"`
	VoiceDesign   *ProviderBinding           `json:"voiceDesign"`
	Transcription *ProviderBinding           `json:"transcription"`
	Vision        *ProviderBinding           `json:"vision"`
	ScenePolicies []ProviderScenePolicy      `json:"scenePolicies"`
	WebSearch     *WebSearchUpdate           `json:"webSearch,omitempty"`
}

func (u ProviderUpdate) MarshalJSON() ([]byte, error) {
	type alias ProviderUpdate
	cp := alias(u)
	cp.Connections = NonNilSlice(cp.Connections)
	cp.ScenePolicies = NonNilSlice(cp.ScenePolicies)
	return json.Marshal(cp)
}

type ProviderVerifyRequest struct {
	Connection string `json:"connection"`
	Revision   int64  `json:"revision"`
}

type ProviderVoiceRequest struct {
	Connection string  `json:"connection"`
	Revision   int64   `json:"revision"`
	Limit      *int64  `json:"limit,omitempty"`
	Offset     *int64  `json:"offset,omitempty"`
	After      *string `json:"after,omitempty"`
	Status     *string `json:"status,omitempty"`
}

type ProviderVoiceListingVoices struct {
	Id               string `json:"id"`
	Name             string `json:"name"`
	CreatedAtSeconds int64  `json:"createdAtSeconds"`
}

type ProviderVoiceListing struct {
	Connection string                       `json:"connection"`
	Revision   int64                        `json:"revision"`
	Voices     []ProviderVoiceListingVoices `json:"voices"`
	HasMore    bool                         `json:"hasMore"`
	NextCursor *string                      `json:"nextCursor"`
}

func (l ProviderVoiceListing) MarshalJSON() ([]byte, error) {
	type alias ProviderVoiceListing
	cp := alias(l)
	cp.Voices = NonNilSlice(cp.Voices)
	return json.Marshal(cp)
}
