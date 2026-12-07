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
	switch AgentProblemLevel(s) {
	case AgentProblemLevelError, AgentProblemLevelWarn:
		return AgentProblemLevel(s), true
	default:
		return "", false
	}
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
	switch PersonaMode(s) {
	case PersonaModeAppend, PersonaModeReplace, PersonaModePrompt:
		return PersonaMode(s), true
	default:
		return "", false
	}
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
	switch Toolset(s) {
	case ToolsetIssue,
		ToolsetSession,
		ToolsetChannel,
		ToolsetRepo,
		ToolsetCron,
		ToolsetResource,
		ToolsetMemory,
		ToolsetMedia,
		ToolsetLibrary,
		ToolsetNote:
		return Toolset(s), true
	default:
		return "", false
	}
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
		if m.Stdio == nil {
			return nil, fmt.Errorf("MCPServer(stdio): nil payload")
		}
		return json.Marshal(struct {
			Type    MCPServerType     `json:"type"`
			Name    string            `json:"name"`
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		}{
			Type:    m.Type,
			Name:    m.Stdio.Name,
			Command: m.Stdio.Command,
			Args:    NonNilSlice(m.Stdio.Args),
			Env:     NonNilMap(m.Stdio.Env),
		})
	case MCPServerTypeHttp:
		if m.Http == nil {
			return nil, fmt.Errorf("MCPServer(http): nil payload")
		}
		return json.Marshal(struct {
			Type    MCPServerType     `json:"type"`
			Name    string            `json:"name"`
			Url     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		}{
			Type:    m.Type,
			Name:    m.Http.Name,
			Url:     m.Http.Url,
			Headers: NonNilMap(m.Http.Headers),
		})
	default:
		return nil, fmt.Errorf("MCPServer: unknown type %q", m.Type)
	}
}

func (m *MCPServer) UnmarshalJSON(data []byte) error {
	var tag struct {
		Type MCPServerType `json:"type"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*m = MCPServer{Type: tag.Type}
	switch tag.Type {
	case MCPServerTypeStdio:
		var v MCPServerStdio
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		m.Stdio = &v
	case MCPServerTypeHttp:
		var v MCPServerHTTP
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		m.Http = &v
	default:
		return fmt.Errorf("MCPServer: unknown type %q", tag.Type)
	}
	return nil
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
	switch Species(s) {
	case SpeciesBear, SpeciesRabbit, SpeciesFox, SpeciesCat, SpeciesOwl, SpeciesHedgehog, SpeciesRaccoon:
		return Species(s), true
	default:
		return "", false
	}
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
	switch Outfit(s) {
	case OutfitFarmer, OutfitGardener, OutfitRain, OutfitWinter:
		return Outfit(s), true
	default:
		return "", false
	}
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
	switch Build(s) {
	case BuildBiped, BuildTreads, BuildWheel, BuildHopper, BuildHover:
		return Build(s), true
	default:
		return "", false
	}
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
	switch Head(s) {
	case HeadRounded, HeadTerminal, HeadDome, HeadOrb, HeadSaucer:
		return Head(s), true
	default:
		return "", false
	}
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
	switch OrchestratorLook(s) {
	case OrchestratorLookFarmer,
		OrchestratorLookForeman,
		OrchestratorLookAuntie,
		OrchestratorLookGrandpa,
		OrchestratorLookGardener,
		OrchestratorLookRobot:
		return OrchestratorLook(s), true
	default:
		return "", false
	}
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
	switch TemplateCategory(s) {
	case TemplateCategoryEngineering,
		TemplateCategoryProduct,
		TemplateCategoryResearch,
		TemplateCategoryOrchestration:
		return TemplateCategory(s), true
	default:
		return "", false
	}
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
	switch AgentExecutionMode(s) {
	case AgentExecutionModeManaged, AgentExecutionModeExternal:
		return AgentExecutionMode(s), true
	default:
		return "", false
	}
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
	switch AgentTemplateSource(s) {
	case AgentTemplateSourceBuiltIn, AgentTemplateSourceAdded:
		return AgentTemplateSource(s), true
	default:
		return "", false
	}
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
