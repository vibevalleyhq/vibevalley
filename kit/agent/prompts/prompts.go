// Package prompts embeds the localized prompt templates shared by kit/agent
// extensions, resources, and eval packages.
package prompts

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
)

//go:embed prompts.json
var rawPromptsJSON []byte

type TodoStatePrompts struct {
	Waiting string `json:"waiting"`
	Working string `json:"working"`
	Done    string `json:"done"`
	Failed  string `json:"failed"`
	Skipped string `json:"skipped"`
}

type GraderPrompts struct {
	EvalSystem      string `json:"eval_system"`
	ExtensionSystem string `json:"extension_system"`
}

type MemoryPrompts struct {
	RememberDescription string `json:"remember_description"`
	EmptyNote           string `json:"empty_note"`
	Remembered          string `json:"remembered"`
	RewriteDescription  string `json:"rewrite_description"`
	Rewritten           string `json:"rewritten"`
	SectionHeading      string `json:"section_heading"`
}

type SubagentPrompts struct {
	SpawnDescription string `json:"spawn_description"`
	HelperSystem     string `json:"helper_system"`
	EmptyBrief       string `json:"empty_brief"`
	EmptyOutput      string `json:"empty_output"`
	Failed           string `json:"failed"`
}

type TodoPrompts struct {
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

type McpPrompts struct {
	InvalidConfig       string `json:"invalid_config"`
	ResourcePlaceholder string `json:"resource_placeholder"`
	ConnectFailed       string `json:"connect_failed"`
	CallFailed          string `json:"call_failed"`
	EmptyContent        string `json:"empty_content"`
}

type SkillsPrompts struct {
	None            string `json:"none"`
	ListSep         string `json:"list_sep"`
	NotFound        string `json:"not_found"`
	Unreadable      string `json:"unreadable"`
	Loaded          string `json:"loaded"`
	LoadDescription string `json:"load_description"`
	SectionHeading  string `json:"section_heading"`
}

type AgentPrompts struct {
	TodoState TodoStatePrompts `json:"todo_state"`
	Grader    GraderPrompts    `json:"grader"`
	Memory    MemoryPrompts    `json:"memory"`
	Subagent  SubagentPrompts  `json:"subagent"`
	Todo      TodoPrompts      `json:"todo"`
	Mcp       McpPrompts       `json:"mcp"`
	Skills    SkillsPrompts    `json:"skills"`
}

var (
	once   sync.Once
	cached AgentPrompts
)

// Get returns the embedded agent prompt templates.
func Get() *AgentPrompts {
	once.Do(func() {
		if err := json.Unmarshal(rawPromptsJSON, &cached); err != nil {
			panic("invalid embedded agent prompts.json: " + err.Error())
		}
	})
	return &cached
}

// Var is a key-value substitution pair for Render.
type Var struct {
	Key   string
	Value string
}

// Render replaces `{key}` placeholders in template with their values.
func Render(template string, vars ...Var) string {
	out := template
	for _, v := range vars {
		out = strings.ReplaceAll(out, "{"+v.Key+"}", v.Value)
	}
	return out
}
