package session

import (
	"encoding/json"
	"fmt"
	"os"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// AnswerOnly is the prompt clause prepended to read-only answer issues.
const AnswerOnly = "这项任务只要结论，不改代码：只读调研（读代码、跑只读命令），严禁修改或提交文件；任何改动交回来都会被丢弃。"

// ReportStatus describes the agent's reported outcome for a round.
type ReportStatus string

const (
	ReportStatusDone    ReportStatus = "done"
	ReportStatusBlocked ReportStatus = "blocked"
	ReportStatusFailed  ReportStatus = "failed"
)

// ReportQuestion accepts either a bare string or `{question, options}` in JSON.
type ReportQuestion struct {
	Question string   `json:"question"`
	Options  []string `json:"options,omitempty"`
}

func (q *ReportQuestion) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		q.Question = text
		q.Options = nil
		return nil
	}
	var full struct {
		Question string   `json:"question"`
		Options  []string `json:"options,omitempty"`
	}
	if err := json.Unmarshal(data, &full); err != nil {
		return err
	}
	q.Question = full.Question
	q.Options = full.Options
	return nil
}

// ToQuestion converts ReportQuestion to protocol.Question.
func (q ReportQuestion) ToQuestion() protocol.Question {
	opts := q.Options
	if opts == nil {
		opts = []string{}
	}
	return protocol.Question{
		Question: q.Question,
		Options:  opts,
	}
}

// Report is the structured report handed back via the issue_report MCP tool.
type Report struct {
	Status          ReportStatus                 `json:"status"`
	Summary         string                       `json:"summary"`
	Questions       []ReportQuestion             `json:"questions,omitempty"`
	Answer          *protocol.IssueAnswer        `json:"answer,omitempty"`
	Remember        []protocol.IssueReportMemory `json:"remember,omitempty"`
	DeliveryReceipt *protocol.DeliveryReceipt    `json:"deliveryReceipt,omitempty"`
}

func (r *Report) UnmarshalJSON(data []byte) error {
	type rawReport struct {
		Status             ReportStatus                 `json:"status"`
		Summary            string                       `json:"summary"`
		Questions          []ReportQuestion             `json:"questions"`
		Answer             *lenientAnswer               `json:"answer"`
		Remember           []protocol.IssueReportMemory `json:"remember"`
		DeliveryReceipt    *protocol.DeliveryReceipt    `json:"deliveryReceipt"`
		DeliveryReceiptSnk *protocol.DeliveryReceipt    `json:"delivery_receipt"`
	}
	var raw rawReport
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Status == "" {
		raw.Status = ReportStatusDone
	}
	receipt := raw.DeliveryReceipt
	if receipt == nil {
		receipt = raw.DeliveryReceiptSnk
	}
	var ans *protocol.IssueAnswer
	if raw.Answer != nil {
		ans = &protocol.IssueAnswer{
			Conclusion: raw.Answer.Conclusion,
			Evidence:   nonNilStrings(raw.Answer.Evidence),
			Unsure:     nonNilStrings(raw.Answer.Unsure),
			Next:       nonNilStrings(raw.Answer.Next),
		}
	}
	*r = Report{
		Status:          raw.Status,
		Summary:         raw.Summary,
		Questions:       raw.Questions,
		Answer:          ans,
		Remember:        raw.Remember,
		DeliveryReceipt: receipt,
	}
	return nil
}

type lenientAnswer struct {
	Conclusion string   `json:"conclusion"`
	Evidence   []string `json:"evidence"`
	Unsure     []string `json:"unsure"`
	Next       []string `json:"next"`
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// ReadReport reads a JSON Report from disk, returning (nil, false) if missing or invalid.
func ReadReport(path string) (*Report, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var rep Report
	if err := json.Unmarshal(raw, &rep); err != nil {
		return nil, false
	}
	return &rep, true
}

// Instructions returns the default system prompt instructions for a deliverable type.
func Instructions(deliver protocol.Deliverable) string {
	work := AnswerOnly
	if deliver != protocol.DeliverableAnswer {
		work = "你自主管理分支、本地 `git worktree add`（如需要隔离并发改动）、测试验证与提交/PR。完成交付后在 `issue_report` 的 `deliveryReceipt` 中附带结构化交付凭据（`pull_request` / `commit` / `note` / `answer`）。"
	}
	return fmt.Sprintf(
		"你正在处理 VibeValley 工单板上的任务。%s\n\n完成本轮后，调用 vibevalley MCP 服务的 issue_report 工具交回一两句结果摘要、交付凭据（deliveryReceipt）或待用户回答的问题，并在只读问答任务中填写 answer。",
		work,
	)
}
