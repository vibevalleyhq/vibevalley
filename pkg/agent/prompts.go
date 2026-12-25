package agent

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
)

//go:embed prompts.json
var rawPromptsJSON []byte

type todoStatePrompts struct {
	Waiting string `json:"waiting"`
	Working string `json:"working"`
	Done    string `json:"done"`
	Failed  string `json:"failed"`
	Skipped string `json:"skipped"`
}

type graderPrompts struct {
	EvalSystem      string `json:"eval_system"`
	ExtensionSystem string `json:"extension_system"`
}

type memoryPrompts struct {
	RememberDescription string `json:"remember_description"`
	EmptyNote           string `json:"empty_note"`
	Remembered          string `json:"remembered"`
	RewriteDescription  string `json:"rewrite_description"`
	Rewritten           string `json:"rewritten"`
	SectionHeading      string `json:"section_heading"`
}

type subagentPrompts struct {
	SpawnDescription string `json:"spawn_description"`
	HelperSystem     string `json:"helper_system"`
	EmptyBrief       string `json:"empty_brief"`
	EmptyOutput      string `json:"empty_output"`
	Failed           string `json:"failed"`
}

type todoPrompts struct {
	DupID             string `json:"dup_id"`
	SelfWait          string `json:"self_wait"`
	MissingDep        string `json:"missing_dep"`
	Cycle             string `json:"cycle"`
	ListSep           string `json:"list_sep"`
	Empty             string `json:"empty"`
	SummaryHead       string `json:"summary_head"`
	Ready             string `json:"ready"`
	Waiting           string `json:"waiting"`
	AfterSuffix       string `json:"after_suffix"`
	NoneGiven         string `json:"none_given"`
	BadID             string `json:"bad_id"`
	EmptyBriefFor     string `json:"empty_brief_for"`
	TooMany           string `json:"too_many"`
	MissingTask       string `json:"missing_task"`
	CannotEditClosed  string `json:"cannot_edit_closed"`
	EmptyBrief        string `json:"empty_brief"`
	BadTransition     string `json:"bad_transition"`
	AddDescription    string `json:"add_description"`
	Rejected          string `json:"rejected"`
	UpdateDescription string `json:"update_description"`
	AllDoneSuffix     string `json:"all_done_suffix"`
	ListDescription   string `json:"list_description"`
}

type mcpPrompts struct {
	InvalidConfig       string `json:"invalid_config"`
	ResourcePlaceholder string `json:"resource_placeholder"`
	ConnectFailed       string `json:"connect_failed"`
	CallFailed          string `json:"call_failed"`
	EmptyContent        string `json:"empty_content"`
}

type skillsPrompts struct {
	None            string `json:"none"`
	ListSep         string `json:"list_sep"`
	NotFound        string `json:"not_found"`
	Unreadable      string `json:"unreadable"`
	Loaded          string `json:"loaded"`
	LoadDescription string `json:"load_description"`
	SectionHeading  string `json:"section_heading"`
}

type agentPrompts struct {
	TodoState todoStatePrompts `json:"todo_state"`
	Grader    graderPrompts    `json:"grader"`
	Memory    memoryPrompts    `json:"memory"`
	Subagent  subagentPrompts  `json:"subagent"`
	Todo      todoPrompts      `json:"todo"`
	Mcp       mcpPrompts       `json:"mcp"`
	Skills    skillsPrompts    `json:"skills"`
}

var (
	promptsOnce   sync.Once
	cachedPrompts agentPrompts
)

// Prompts returns the embedded agent prompt templates.
func prompts() *agentPrompts {
	promptsOnce.Do(func() {
		if err := json.Unmarshal(rawPromptsJSON, &cachedPrompts); err != nil {
			panic("invalid embedded agent prompts.json: " + err.Error())
		}
	})
	return &cachedPrompts
}

// PromptVar is a key-value substitution pair for RenderPrompt.
type promptVar struct {
	Key   string
	Value string
}

// RenderPrompt replaces `{key}` placeholders in template with their values.
func renderPrompt(template string, vars ...promptVar) string {
	out := template
	for _, v := range vars {
		out = strings.ReplaceAll(out, "{"+v.Key+"}", v.Value)
	}
	return out
}
