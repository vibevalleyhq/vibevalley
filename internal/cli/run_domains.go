package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
)

func callRawPrint(ctx context.Context, client *Client, op string, input any) *Failure {
	raw, fail := client.AskRaw(ctx, op, input)
	if fail != nil {
		return fail
	}
	client.Output.Show(raw, func() string {
		var pretty json.RawMessage
		if json.Unmarshal(raw, &pretty) == nil {
			if formatted, err := json.MarshalIndent(pretty, "", "  "); err == nil {
				return string(formatted)
			}
		}
		return string(raw)
	})
	return nil
}

func dispatchCommand(ctx context.Context, client *Client, cmdPath string, root *RootCLI) *Failure {
	switch cmdPath {
	// ── Infra ───────────────────────────────────────────────────────
	case "state":
		return runState(ctx, client, root.State)
	case "doctor":
		return runDoctor(ctx, client, root.Doctor)
	case "schema":
		return runSchema(client, root.Schema)
	case "setting get":
		return runSetting(ctx, client, cmdPath, SettingFields{})
	case "setting update":
		return runSetting(ctx, client, cmdPath, root.Setting.Update.SettingFields)
	case "setting validate":
		return runSetting(ctx, client, cmdPath, root.Setting.Validate.SettingFields)

	// ── Work: Issue ─────────────────────────────────────────────────
	case "issue list":
		return callRawPrint(ctx, client, "issue.list", struct {
			Status   string `json:"status,omitempty"`
			Assignee string `json:"assignee,omitempty"`
			RepoID   string `json:"repoId,omitempty"`
		}{Status: root.Issue.List.Status, Assignee: root.Issue.List.Assignee, RepoID: root.Issue.List.Repo})
	case "issue show":
		return callRawPrint(ctx, client, "issue.get", struct {
			ID string `json:"id"`
		}{ID: IssueRef(root.Issue.Show.ID)})
	case "issue watch":
		var timeout time.Duration
		if root.Issue.Watch.Timeout > 0 {
			timeout = time.Duration(root.Issue.Watch.Timeout) * time.Second
		}
		target := IssueRef(root.Issue.Watch.ID)
		return client.SSE(ctx, "/api/v1/slice/board", timeout, func(data string) (bool, *Failure) {
			if target != "" {
				return true, showFilteredBoardIssue(client, target, data)
			}
			return true, showSliceJSON(client, "board", data)
		})
	case "issue create":
		desc := root.Issue.Create.Description
		if desc != "" {
			var fail *Failure
			desc, fail = ReadTextInput(desc, client.Stdin)
			if fail != nil {
				return fail
			}
		}
		return mutateRawPrint(ctx, client, "issue create", "issue.create", "issue.create.preview", struct {
			Title       string `json:"title"`
			Description string `json:"description,omitempty"`
			Priority    string `json:"priority,omitempty"`
			RepoID      string `json:"repoId,omitempty"`
			Assignee    string `json:"assignee,omitempty"`
		}{
			Title:       root.Issue.Create.Title,
			Description: desc,
			Priority:    root.Issue.Create.Priority,
			RepoID:      root.Issue.Create.Repo,
			Assignee:    root.Issue.Create.Assignee,
		})
	case "issue edit":
		return mutateRawPrint(ctx, client, "issue edit", "issue.update", "", struct {
			ID          string  `json:"id"`
			Title       *string `json:"title,omitempty"`
			Description *string `json:"description,omitempty"`
			Priority    *string `json:"priority,omitempty"`
		}{
			ID:          IssueRef(root.Issue.Edit.ID),
			Title:       root.Issue.Edit.Title,
			Description: root.Issue.Edit.Description,
			Priority:    root.Issue.Edit.Priority,
		})
	case "issue status":
		return mutateRawPrint(ctx, client, "issue status", "issue.status.update", "", struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}{ID: IssueRef(root.Issue.Status.ID), Status: root.Issue.Status.Status})
	case "issue comment list":
		return callRawPrint(ctx, client, "issue.comment.list", struct {
			IssueID string `json:"issueId"`
		}{IssueID: IssueRef(root.Issue.Comment.List.ID)})
	case "issue comment add":
		body, fail := ReadTextInput(root.Issue.Comment.Add.Body, client.Stdin)
		if fail != nil {
			return fail
		}
		return mutateRawPrint(ctx, client, "issue comment add", "issue.comment.create", "", struct {
			IssueID string `json:"issueId"`
			Body    string `json:"body"`
		}{IssueID: IssueRef(root.Issue.Comment.Add.ID), Body: body})
	case "issue comment delete":
		return mutateRawPrint(ctx, client, "issue comment delete", "issue.comment.delete", "", struct {
			ID string `json:"id"`
		}{ID: root.Issue.Comment.Delete.CommentID})
	case "issue review":
		return mutateRawPrint(ctx, client, "issue review", "issue.review", "", struct {
			ID       string `json:"id"`
			Decision string `json:"decision"`
			Summary  string `json:"summary,omitempty"`
		}{ID: IssueRef(root.Issue.Review.ID), Decision: root.Issue.Review.Decision, Summary: root.Issue.Review.Summary})
	case "issue diff":
		return callRawPrint(ctx, client, "issue.diff.get", struct {
			ID string `json:"id"`
		}{ID: IssueRef(root.Issue.Diff.ID)})
	case "issue timeline":
		return callRawPrint(ctx, client, "issue.timeline.get", struct {
			ID string `json:"id"`
		}{ID: IssueRef(root.Issue.Timeline.ID)})
	case "issue evidence":
		body, fail := ReadTextInput(root.Issue.Evidence.Content, client.Stdin)
		if fail != nil {
			return fail
		}
		return mutateRawPrint(ctx, client, "issue evidence", "issue.evidence.attach", "", struct {
			IssueID string `json:"issueId"`
			Label   string `json:"label,omitempty"`
			Content string `json:"content"`
		}{IssueID: IssueRef(root.Issue.Evidence.ID), Label: root.Issue.Evidence.Label, Content: body})
	case "issue delete":
		return mutateRawPrint(ctx, client, "issue delete", "issue.delete", "issue.delete.preview", struct {
			ID string `json:"id"`
		}{ID: IssueRef(root.Issue.Delete.ID)})
	case "issue digest":
		return callRawPrint(ctx, client, "issue.digest.get", nil)
	case "issue triage list":
		return callRawPrint(ctx, client, "issue.triage.list", nil)
	case "issue triage confirm":
		return mutateRawPrint(ctx, client, "issue triage confirm", "issue.triage.confirm", "", struct {
			ID string `json:"id"`
		}{ID: root.Issue.Triage.Confirm.ID})
	case "issue triage dismiss":
		return mutateRawPrint(ctx, client, "issue triage dismiss", "issue.triage.dismiss", "", struct {
			ID string `json:"id"`
		}{ID: root.Issue.Triage.Dismiss.ID})

	// ── Work: Session / Repo / Cron ─────────────────────────────────
	case "session list":
		return callRawPrint(ctx, client, "session.list", nil)
	case "session show":
		return callRawPrint(ctx, client, "session.get", struct {
			ID string `json:"id"`
		}{ID: root.Session.Show.ID})
	case "session events":
		return callRawPrint(ctx, client, "session.event.list", struct {
			SessionID string `json:"sessionId"`
			Limit     int    `json:"limit,omitempty"`
		}{SessionID: root.Session.Events.ID, Limit: root.Session.Events.Limit})
	case "session stop":
		return mutateRawPrint(ctx, client, "session stop", "session.stop", "", struct {
			ID string `json:"id"`
		}{ID: root.Session.Stop.ID})
	case "session compact":
		return mutateRawPrint(ctx, client, "session compact", "session.compact", "", struct {
			ID string `json:"id"`
		}{ID: root.Session.Compact.ID})
	case "session run-code":
		code, fail := ReadTextInput(root.Session.RunCode.Code, client.Stdin)
		if fail != nil {
			return fail
		}
		return mutateRawPrint(ctx, client, "session run-code", "session.run_code", "", struct {
			ID   string `json:"id"`
			Code string `json:"code"`
		}{ID: root.Session.RunCode.ID, Code: code})
	case "session approval list":
		return callRawPrint(ctx, client, "session.approval.list", struct {
			SessionID string `json:"sessionId,omitempty"`
		}{SessionID: root.Session.Approval.List.SessionID})
	case "session approval resolve":
		return mutateRawPrint(ctx, client, "session approval resolve", "session.approval.resolve", "", struct {
			ID       string `json:"id"`
			Decision string `json:"decision"`
		}{ID: root.Session.Approval.Resolve.ID, Decision: root.Session.Approval.Resolve.Decision})

	case "repo list":
		return callRawPrint(ctx, client, "repo.list", nil)
	case "repo create":
		return mutateRawPrint(ctx, client, "repo create", "repo.create", "", struct {
			Name string `json:"name"`
			Path string `json:"path,omitempty"`
		}{Name: root.Repo.Create.Name, Path: root.Repo.Create.Path})
	case "repo mount":
		return mutateRawPrint(ctx, client, "repo mount", "repo.mount", "", struct {
			Path string `json:"path"`
			Name string `json:"name,omitempty"`
		}{Path: root.Repo.Mount.Path, Name: root.Repo.Mount.Name})
	case "repo unmount":
		return mutateRawPrint(ctx, client, "repo unmount", "repo.unmount", "", struct {
			ID string `json:"id"`
		}{ID: root.Repo.Unmount.ID})
	case "repo pr submit":
		return mutateRawPrint(ctx, client, "repo pr submit", "repo.pr.submit", "", struct {
			IssueID string `json:"issueId"`
			Title   string `json:"title,omitempty"`
		}{IssueID: IssueRef(root.Repo.Pr.Submit.IssueID), Title: root.Repo.Pr.Submit.Title})

	case "cron list":
		return callRawPrint(ctx, client, "cron.list", nil)
	case "cron create":
		return mutateRawPrint(ctx, client, "cron create", "cron.create", "", struct {
			Name     string `json:"name"`
			Schedule string `json:"schedule"`
			Prompt   string `json:"prompt"`
		}{Name: root.Cron.Create.Name, Schedule: root.Cron.Create.Schedule, Prompt: root.Cron.Create.Prompt})
	case "cron edit":
		return mutateRawPrint(ctx, client, "cron edit", "cron.update", "", struct {
			ID       string  `json:"id"`
			Name     *string `json:"name,omitempty"`
			Schedule *string `json:"schedule,omitempty"`
			Enabled  *bool   `json:"enabled,omitempty"`
		}{ID: root.Cron.Edit.ID, Name: root.Cron.Edit.Name, Schedule: root.Cron.Edit.Schedule, Enabled: root.Cron.Edit.Enabled})
	case "cron delete":
		return mutateRawPrint(ctx, client, "cron delete", "cron.delete", "", struct {
			ID string `json:"id"`
		}{ID: root.Cron.Delete.ID})

	// ── Team ────────────────────────────────────────────────────────
	case "agent list":
		return callRawPrint(ctx, client, "agent.list", nil)
	case "agent create":
		return mutateRawPrint(ctx, client, "agent create", "agent.create", "", struct {
			Name    string `json:"name"`
			Role    string `json:"role,omitempty"`
			Runtime string `json:"runtime,omitempty"`
		}{Name: root.Agent.Create.Name, Role: root.Agent.Create.Role, Runtime: root.Agent.Create.Runtime})
	case "agent update":
		return mutateRawPrint(ctx, client, "agent update", "agent.update", "", struct {
			ID      string  `json:"id"`
			Name    *string `json:"name,omitempty"`
			Runtime *string `json:"runtime,omitempty"`
		}{ID: root.Agent.Update.ID, Name: root.Agent.Update.Name, Runtime: root.Agent.Update.Runtime})
	case "agent delete":
		return mutateRawPrint(ctx, client, "agent delete", "agent.delete", "", struct {
			ID string `json:"id"`
		}{ID: root.Agent.Delete.ID})

	case "runtime list":
		return callRawPrint(ctx, client, "runtime.list", nil)
	case "runtime refresh":
		return mutateRawPrint(ctx, client, "runtime refresh", "runtime.refresh", "", nil)
	case "runtime mcp":
		return runRuntimeMcp(ctx, client, root.Runtime.Mcp)

	case "memory list":
		return callRawPrint(ctx, client, "memory.list", nil)
	case "memory search":
		return callRawPrint(ctx, client, "memory.search", struct {
			Query string `json:"query"`
		}{Query: root.Memory.Search.Query})
	case "memory create":
		return mutateRawPrint(ctx, client, "memory create", "memory.create", "", struct {
			Title   string `json:"title"`
			Content string `json:"content"`
		}{Title: root.Memory.Create.Title, Content: root.Memory.Create.Content})
	case "memory delete":
		return mutateRawPrint(ctx, client, "memory delete", "memory.delete", "", struct {
			ID string `json:"id"`
		}{ID: root.Memory.Delete.ID})

	// ── Debug ───────────────────────────────────────────────────────
	case "debug server-slice":
		text, fail := client.GetText(ctx, "/api/v1/slice/"+root.Debug.ServerSlice.Slice+"?once=1")
		if fail != nil {
			return fail
		}
		return showSliceJSON(client, root.Debug.ServerSlice.Slice, text)
	case "debug server-rpc":
		body, fail := validateRawJSON(root.Debug.ServerRPC.Body, "RPC body")
		if fail != nil {
			return fail
		}
		return callRawPrint(ctx, client, root.Debug.ServerRPC.Op, body)
	case "debug discover":
		return runDebugDiscover(client)
	case "debug version":
		return runDebugHTTPGet(ctx, client, "/json/version")
	case "debug state":
		return runDebugVDPCall(ctx, client, string(vdpproto.VdpCommandShellGetState), "")
	case "debug call":
		return runDebugVDPCall(ctx, client, root.Debug.Call.Method, root.Debug.Call.Params)

	default:
		if f, ok := dispatchRemoteCommand(ctx, client, cmdPath, root); ok {
			return f
		}
		if f, ok := dispatchCollabCommand(ctx, client, cmdPath, root); ok {
			return f
		}
		if f, ok := dispatchUserCommand(ctx, client, cmdPath, root); ok {
			return f
		}
		return UsageFailure("UnknownSubcommand", "unhandled command: "+cmdPath)
	}
}

type boardWatchFrame struct {
	Seq    int64             `json:"seq"`
	Issues []json.RawMessage `json:"issues"`
}

type boardWatchIssue struct {
	ID     string `json:"id"`
	Number int64  `json:"number"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

func showFilteredBoardIssue(client *Client, target, data string) *Failure {
	var frame boardWatchFrame
	if err := json.Unmarshal([]byte(strings.TrimSpace(data)), &frame); err != nil {
		return NewFailure(ExitOther, "Server", fmt.Sprintf("invalid board slice JSON: %v", err))
	}
	for _, rawIssue := range frame.Issues {
		var iss boardWatchIssue
		if err := json.Unmarshal(rawIssue, &iss); err != nil {
			continue
		}
		if iss.ID == target || (iss.Number > 0 && strconv.FormatInt(iss.Number, 10) == target) {
			filtered := struct {
				Seq   int64           `json:"seq"`
				Issue json.RawMessage `json:"issue"`
			}{
				Seq:   frame.Seq,
				Issue: rawIssue,
			}
			client.Output.Show(filtered, func() string {
				ref := iss.ID
				if iss.Number > 0 {
					ref = fmt.Sprintf("#%d", iss.Number)
				}
				return Line("issue", ref, iss.Status, fmt.Sprintf("seq %d", frame.Seq), iss.Title)
			})
			return nil
		}
	}
	return nil
}
