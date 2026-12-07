// Package agent is the top-level facade for VibeValley's pure-Go durable agent
// kernel, re-exporting key types and constructors from kit/agent/{ai,core,harness,tools}.
package agent

import (
	"vibevalley.dev/vibevalley/kit/agent/ai"
	"vibevalley.dev/vibevalley/kit/agent/core"
	"vibevalley.dev/vibevalley/kit/agent/harness"
	"vibevalley.dev/vibevalley/kit/agent/tools"
)

// Layer 0 (ai) re-exports.
type (
	BrainError         = ai.BrainError
	BrainErrorKind     = ai.BrainErrorKind
	ChatRequest        = ai.ChatRequest
	Completion         = ai.Completion
	Delta              = ai.Delta
	DeltaKind          = ai.DeltaKind
	FinishReason       = ai.FinishReason
	FinishReasonKind   = ai.FinishReasonKind
	Message            = ai.Message
	ModelClient        = ai.ModelClient
	Role               = ai.Role
	ToolCall           = ai.ToolCall
	ToolSpec           = ai.ToolSpec
	Usage              = ai.Usage
	ResponseFormat     = ai.ResponseFormat
	AnthropicClient    = ai.AnthropicClient
	GeminiClient       = ai.GeminiClient
	OpenAiClient       = ai.OpenAiClient
	OpenAiCompatClient = ai.OpenAiCompatClient
	OpenAiDialect      = ai.OpenAiDialect
	Price              = ai.Price
	ModelInfo          = ai.ModelInfo
	ProviderEndpoint   = ai.ProviderEndpoint
	ResolvedTarget     = ai.ResolvedTarget
	RoutedModelClient  = ai.RoutedModelClient
	RoutedPlan         = ai.RoutedPlan
	CancelToken        = ai.CancelToken
	CancelHandle       = ai.CancelHandle
)

// Layer 2 (core) & Layer 4 (harness) re-exports.
type (
	DocSpec[S any]             = core.DocSpec[S]
	AgentEvent                 = core.AgentEvent
	AgentEventKind             = core.AgentEventKind
	Brain                      = core.Brain
	TurnOutcome                = core.TurnOutcome
	Extension                  = core.Extension
	BaseExtension              = core.BaseExtension
	Harness                    = harness.Harness
	SharedExecution            = harness.SharedExecution
	DeepSearchTool             = tools.DeepSearchTool
	ReplayPolicy               = tools.ReplayPolicy
	SearchProviderKind         = tools.SearchProviderKind
	SearchResolver             = tools.SearchResolver
	SearchSettings             = tools.SearchSettings
	Tool                       = tools.Tool
	ToolContext                = tools.ToolContext
	ToolError                  = tools.ToolError
	ToolOutput                 = tools.ToolOutput
	ToolUpdate                 = tools.ToolUpdate
	TypedTool[A any, D any]    = tools.TypedTool[A, D]
	TypedToolAdapter[A, D any] = tools.TypedToolAdapter[A, D]
	TypedToolOutput[D any]     = tools.TypedToolOutput[D]
	WebFetchTool               = tools.WebFetchTool
	WebSearchTool              = tools.WebSearchTool
	Workspace                  = tools.Workspace
)

// Re-exported constants.
const (
	DefaultModel = ai.DefaultModel

	RoleSystem    = ai.RoleSystem
	RoleUser      = ai.RoleUser
	RoleAssistant = ai.RoleAssistant
	RoleTool      = ai.RoleTool

	FinishStop      = ai.FinishStop
	FinishToolCalls = ai.FinishToolCalls
	FinishLength    = ai.FinishLength

	ReplayUnsafe = tools.ReplayUnsafe
	ReplaySafe   = tools.ReplaySafe
)

// Re-exported constructors and functions.
var (
	ModelPrice                      = ai.ModelPrice
	DeepSeekPrice                   = ai.DeepSeekPrice
	ChargeUSD                       = ai.ChargeUSD
	RegisterDynamicPrice            = ai.RegisterDynamicPrice
	RegisterDynamicPriceWithContext = ai.RegisterDynamicPriceWithContext
	SyncOpenRouterPricing           = ai.SyncOpenRouterPricing
	NewDeepSeekClient               = ai.NewDeepSeekClient
	NewOpenAiClient                 = ai.NewOpenAiClient
	NewOpenAiCompatClient           = ai.NewOpenAiCompatClient
	NewAnthropicClient              = ai.NewAnthropicClient
	NewGeminiClient                 = ai.NewGeminiClient
	NewRoutedModelClient            = ai.NewRoutedModelClient
	NewBrain                        = core.NewBrain
	NewWorkspace                    = tools.NewWorkspace
	CodingTools                     = tools.CodingTools
	ReadOnlyTools                   = tools.ReadOnlyTools
	WebTools                        = tools.WebTools
	SearchSettingsFromEnv           = tools.SearchSettingsFromEnv
	ToolOutputOK                    = tools.ToolOutputOK
	ToolOutputError                 = tools.ToolOutputError
)
