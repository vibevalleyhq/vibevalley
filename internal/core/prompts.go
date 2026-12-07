package core

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// AcceptanceHead heads the acceptance table in a dispatch brief.
//
//go:embed assets/acceptance_head.txt
var AcceptanceHead string

//go:embed assets/prompts.json
var promptsJSON []byte

type promptRowKindCopy struct {
	Standard   string `json:"standard"`
	Supplement string `json:"supplement"`
	Finding    string `json:"finding"`
}

type promptResultCopy struct {
	Pending       string `json:"pending"`
	Pass          string `json:"pass"`
	Fail          string `json:"fail"`
	NotApplicable string `json:"not_applicable"`
}

type promptAcceptanceCopy struct {
	NowPrefix  string `json:"now_prefix"`
	ProofSep   string `json:"proof_sep"`
	CloseParen string `json:"close_paren"`
}

type promptConstraintsCopy struct {
	ScopePrefix         string `json:"scope_prefix"`
	ListSep             string `json:"list_sep"`
	CheckPrefix         string `json:"check_prefix"`
	AcceptanceTestFirst string `json:"acceptance_test_first"`
	FrozenPrefix        string `json:"frozen_prefix"`
	ReportInUserLang    string `json:"report_in_user_lang"`
}

type promptRefinementCopy struct {
	NoRepo            string   `json:"no_repo"`
	RepoPrefix        string   `json:"repo_prefix"`
	RepoSuffix        string   `json:"repo_suffix"`
	UserWantsPrefix   string   `json:"user_wants_prefix"`
	DiscussionHead    string   `json:"discussion_head"`
	PrevDraftHead     string   `json:"prev_draft_head"`
	TitlePrefix       string   `json:"title_prefix"`
	AcceptanceHead    string   `json:"acceptance_head"`
	PrevQuestionsHead string   `json:"prev_questions_head"`
	UserAnswerPrefix  string   `json:"user_answer_prefix"`
	RedraftFromAnswer string   `json:"redraft_from_answer"`
	UserSaidPrefix    string   `json:"user_said_prefix"`
	RedraftFromSaid   string   `json:"redraft_from_said"`
	RedraftPlain      string   `json:"redraft_plain"`
	RulesNoRepo       string   `json:"rules_no_repo"`
	RulesWithRepo     string   `json:"rules_with_repo"`
	RulesLines        []string `json:"rules_lines"`
	JSONIntro         string   `json:"json_intro"`
	AfterJSONNote     string   `json:"after_json_note"`
}

type promptCatalog struct {
	PullRequestDelivery string                `json:"pull_request_delivery"`
	AnswerOpening       string                `json:"answer_opening"`
	AnswerExample       string                `json:"answer_example"`
	AnswerFormatHead    string                `json:"answer_format_head"`
	AnswerFormatTail    string                `json:"answer_format_tail"`
	RefinementOpening   string                `json:"refinement_opening"`
	RefinementExample   string                `json:"refinement_example"`
	RowKind             promptRowKindCopy     `json:"row_kind"`
	Result              promptResultCopy      `json:"result"`
	Acceptance          promptAcceptanceCopy  `json:"acceptance"`
	Constraints         promptConstraintsCopy `json:"constraints"`
	Refinement          promptRefinementCopy  `json:"refinement"`
}

var (
	promptsOnce   sync.Once
	loadedPrompts promptCatalog
)

func getPromptCatalog() *promptCatalog {
	promptsOnce.Do(func() {
		if err := json.Unmarshal(promptsJSON, &loadedPrompts); err != nil {
			panic("invalid core prompts.json: " + err.Error())
		}
	})
	return &loadedPrompts
}

func answerFormat() string {
	p := getPromptCatalog()
	return strings.Join([]string{p.AnswerFormatHead, p.AnswerExample, p.AnswerFormatTail}, "\n")
}

func rowKindWord(kind protocol.AcceptanceRowKind) string {
	rk := &getPromptCatalog().RowKind
	switch kind {
	case protocol.AcceptanceRowKindStandard:
		return rk.Standard
	case protocol.AcceptanceRowKindSupplement:
		return rk.Supplement
	case protocol.AcceptanceRowKindFinding:
		return rk.Finding
	default:
		return string(kind)
	}
}

func resultWord(result protocol.AcceptanceResult) string {
	rc := &getPromptCatalog().Result
	switch result {
	case protocol.AcceptanceResultPending:
		return rc.Pending
	case protocol.AcceptanceResultPass:
		return rc.Pass
	case protocol.AcceptanceResultFail:
		return rc.Fail
	case protocol.AcceptanceResultNotApplicable:
		return rc.NotApplicable
	default:
		return string(result)
	}
}

// AcceptanceLines renders the acceptance table as a brief lists it: one line per row, its id first.
func AcceptanceLines(rows []protocol.AcceptanceRow) string {
	ac := &getPromptCatalog().Acceptance
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		var line strings.Builder
		fmt.Fprintf(&line, "- %s [%s] %s", r.Id, rowKindWord(r.Kind), r.Standard)
		if r.Result != protocol.AcceptanceResultPending {
			line.WriteString(ac.NowPrefix)
			line.WriteString(resultWord(r.Result))
			if r.Proof != "" {
				line.WriteString(ac.ProofSep)
				line.WriteString(r.Proof)
			}
			line.WriteString(ac.CloseParen)
		}
		out = append(out, line.String())
	}
	return strings.Join(out, "\n")
}

// IssueBrief formats an issue dispatch brief. The acceptance table goes last, so whoever works it
// checks each row before handing the work back; an answer issue reports its answer.
func IssueBrief(title, description string, acceptance []protocol.AcceptanceRow, deliver protocol.Deliverable) string {
	p := getPromptCatalog()
	var brief strings.Builder
	brief.WriteString(title)
	if description != "" {
		brief.WriteString("\n\n")
		brief.WriteString(description)
	}
	if len(acceptance) > 0 {
		brief.WriteString("\n\n")
		brief.WriteString(AcceptanceHead)
		brief.WriteByte('\n')
		brief.WriteString(AcceptanceLines(acceptance))
	}
	if deliver == protocol.DeliverablePullRequest {
		brief.WriteString("\n\n")
		brief.WriteString(p.PullRequestDelivery)
	}
	if deliver == protocol.DeliverableAnswer {
		return p.AnswerOpening + "\n\n" + brief.String() + "\n\n" + answerFormat()
	}
	return brief.String()
}

// WorkConstraints formats issue scope, check command, acceptance-test-first, and frozen file constraints.
func WorkConstraints(constraints *protocol.IssueConstraints, frozen []string) string {
	cc := &getPromptCatalog().Constraints
	var lines []string
	if constraints != nil {
		if len(constraints.Scope) > 0 {
			lines = append(lines, cc.ScopePrefix+strings.Join(constraints.Scope, cc.ListSep))
		}
		if constraints.Check != nil && *constraints.Check != "" {
			lines = append(lines, cc.CheckPrefix+*constraints.Check)
		}
		if constraints.Acceptance {
			lines = append(lines, cc.AcceptanceTestFirst)
		}
	}
	if len(frozen) > 0 {
		lines = append(lines, cc.FrozenPrefix+strings.Join(frozen, cc.ListSep))
	}
	if len(lines) > 0 {
		lines = append(lines, cc.ReportInUserLang)
	}
	return strings.Join(lines, "\n")
}

// refinementBrief builds the drafting session's prompt; the draft so far goes in when there is one,
// as the user may have edited it.
func refinementBrief(
	title string,
	description string,
	standards []string,
	questions []protocol.Question,
	word string,
	repo string,
	discussion string,
) string {
	p := getPromptCatalog()
	rc := &p.Refinement
	word = strings.TrimSpace(word)
	answering := word != "" && len(questions) > 0
	redraft := description != "" || len(standards) > 0

	repoLine := rc.NoRepo
	if repo != "" {
		repoLine = rc.RepoPrefix + repo + rc.RepoSuffix
	}
	wantsText := title
	if word != "" && !redraft {
		wantsText = word
	}
	lines := []string{
		p.RefinementOpening,
		"",
		repoLine,
		rc.UserWantsPrefix + wantsText,
	}
	if discussion != "" {
		n := jsLen(discussion)
		start := n - 24_000
		if start < 0 {
			start = 0
		}
		lines = append(lines, "", rc.DiscussionHead, SliceUTF16(discussion, start, nil))
	}
	if redraft {
		lines = append(lines, "", rc.PrevDraftHead, rc.TitlePrefix+title)
		if description != "" {
			lines = append(lines, description)
		}
		if len(standards) > 0 {
			lines = append(lines, rc.AcceptanceHead, "- "+strings.Join(standards, "\n- "))
		}
	}
	if answering {
		asked := make([]string, len(questions))
		for i, q := range questions {
			asked[i] = q.Question
		}
		lines = append(lines,
			"",
			rc.PrevQuestionsHead,
			"- "+strings.Join(asked, "\n- "),
			rc.UserAnswerPrefix+word,
			"",
			rc.RedraftFromAnswer,
		)
	} else if redraft && word != "" {
		lines = append(lines,
			"",
			rc.UserSaidPrefix+word,
			"",
			rc.RedraftFromSaid,
		)
	} else if redraft {
		lines = append(lines, "", rc.RedraftPlain)
	}
	lines = append(lines, "")
	if repo == "" {
		lines = append(lines, rc.RulesNoRepo)
	} else {
		lines = append(lines, rc.RulesWithRepo)
	}
	lines = append(lines, rc.RulesLines...)
	lines = append(lines,
		"",
		rc.JSONIntro,
		"```json",
		p.RefinementExample,
		"```",
		rc.AfterJSONNote,
	)
	return strings.Join(lines, "\n")
}
