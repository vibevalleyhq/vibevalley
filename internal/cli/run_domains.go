package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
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
		req := protocol.SessionEventListInput{Id: root.Session.Events.ID}
		if root.Session.Events.Limit > 0 {
			limit := int64(root.Session.Events.Limit)
			req.Limit = &limit
		}
		return callRawPrint(ctx, client, "session.event.list", req)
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
		var req protocol.SessionApprovalListInput
		if sid := strings.TrimSpace(root.Session.Approval.List.SessionID); sid != "" {
			req.Id = &sid
		}
		return callRawPrint(ctx, client, "session.approval.list", req)
	case "session approval resolve":
		req := protocol.SessionApprovalResolveInput{
			Id:         root.Session.Approval.Resolve.ID,
			TaskId:     root.Session.Approval.Resolve.TaskID,
			ToolCallId: root.Session.Approval.Resolve.ToolCallID,
			Approved:   root.Session.Approval.Resolve.Decision == "allow",
		}
		if r := strings.TrimSpace(root.Session.Approval.Resolve.Reason); r != "" {
			req.Reason = &r
		}
		return mutateRawPrint(ctx, client, "session approval resolve", "session.approval.resolve", "", req)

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
		if f, ok := dispatchCronCommand(ctx, client, cmdPath, root); ok {
			return f
		}
		if f, ok := dispatchTeamCommand(ctx, client, cmdPath, root); ok {
			return f
		}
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

func dispatchCronCommand(ctx context.Context, client *Client, cmdPath string, root *RootCLI) (*Failure, bool) {
	switch cmdPath {
	case "cron list":
		return callRawPrint(ctx, client, "cron.list", nil), true
	case "cron create":
		when, fail := parseCLICronWhen(root.Cron.Create.Schedule)
		if fail != nil {
			return fail, true
		}
		req := protocol.CronRequest{
			Name: root.Cron.Create.Name,
			Text: root.Cron.Create.Prompt,
			When: when,
		}
		if ch := strings.TrimSpace(root.Cron.Create.Channel); ch != "" {
			req.Channel = &ch
		}
		if ag := strings.TrimSpace(root.Cron.Create.Agent); ag != "" {
			req.Agent = &ag
		}
		if rp := strings.TrimSpace(root.Cron.Create.Repo); rp != "" {
			req.Repo = &rp
		}
		if tz := strings.TrimSpace(root.Cron.Create.Tz); tz != "" {
			req.Tz = &tz
		}
		return mutateRawPrint(ctx, client, "cron create", "cron.create", "", req), true
	case "cron edit":
		return mutateRawPrint(ctx, client, "cron edit", "cron.update", "", protocol.CronUpdateInput{
			Id:      root.Cron.Edit.ID,
			Enabled: root.Cron.Edit.Enabled,
		}), true
	case "cron delete":
		return mutateRawPrint(ctx, client, "cron delete", "cron.delete", "", protocol.CronDeleteInput{
			Id: root.Cron.Delete.ID,
		}), true
	default:
		return nil, false
	}
}

func dispatchTeamCommand(ctx context.Context, client *Client, cmdPath string, root *RootCLI) (*Failure, bool) {
	switch cmdPath {
	case "bot list", "agent list":
		return callRawPrint(ctx, client, "agent.list", nil), true
	case "bot create", "agent create":
		return runBotCreate(ctx, client, root.Bot, root.Agent, cmdPath), true
	case "bot update", "agent update":
		return runBotUpdate(ctx, client, root.Bot, root.Agent, cmdPath), true
	case "bot delete", "agent delete":
		id := root.Agent.Delete.ID
		if strings.HasPrefix(cmdPath, "bot ") {
			id = root.Bot.Delete.ID
		}
		return mutateRawPrint(ctx, client, "bot delete", "agent.delete", "", protocol.AgentDeleteInput{Id: id}), true
	case "runtime list":
		return callRawPrint(ctx, client, "runtime.list", nil), true
	case "runtime refresh":
		return runRuntimeRefresh(ctx, client, root.Runtime.Refresh.ID), true
	case "runtime mcp":
		return runRuntimeMcp(ctx, client, root.Runtime.Mcp), true
	case "memory list":
		return callRawPrint(ctx, client, "memory.list", protocol.MemoryListInput{Agent: strings.TrimSpace(root.Memory.List.Agent)}), true
	case "memory search":
		q := root.Memory.Search.Query
		req := protocol.MemorySearchInput{Text: &q}
		if ag := strings.TrimSpace(root.Memory.Search.Agent); ag != "" {
			req.Agent = &ag
		}
		if rp := strings.TrimSpace(root.Memory.Search.Repo); rp != "" {
			req.Repo = &rp
		}
		return callRawPrint(ctx, client, "memory.search", req), true
	case "memory create":
		req := protocol.MemoryCreateInput{
			Agent: strings.TrimSpace(root.Memory.Create.Agent),
			Text:  root.Memory.Create.Content,
		}
		if t := strings.TrimSpace(root.Memory.Create.Title); t != "" {
			req.Title = &t
		}
		if rp := strings.TrimSpace(root.Memory.Create.Repo); rp != "" {
			req.Repo = &rp
		}
		if sc := strings.TrimSpace(root.Memory.Create.Scope); sc != "" {
			req.Scope = &sc
		}
		return mutateRawPrint(ctx, client, "memory create", "memory.create", "", req), true
	case "memory delete":
		return mutateRawPrint(ctx, client, "memory delete", "memory.delete", "memory.previewDelete", protocol.MemoryDeleteInput{
			Agent:  strings.TrimSpace(root.Memory.Delete.Agent),
			Memory: root.Memory.Delete.ID,
		}), true
	default:
		return nil, false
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

func parseCLICronWhen(raw string) (protocol.CronWhen, *Failure) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return protocol.CronWhen{}, UsageFailure("InvalidSchedule", "schedule is required")
	}
	if rest, ok := strings.CutPrefix(s, "every:"); ok {
		minsStr := strings.TrimSuffix(strings.TrimSpace(rest), "m")
		mins, err := strconv.ParseInt(minsStr, 10, 64)
		if err != nil || mins <= 0 {
			return protocol.CronWhen{}, UsageFailure("InvalidSchedule", "every:<N>m requires a positive integer number of minutes")
		}
		return protocol.CronWhen{Kind: protocol.CronWhenKindEvery, Every: &protocol.CronWhenEvery{Minutes: mins}}, nil
	}
	if rest, ok := strings.CutPrefix(s, "daily:"); ok {
		return protocol.CronWhen{Kind: protocol.CronWhenKindDaily, Daily: &protocol.CronWhenDaily{Time: strings.TrimSpace(rest)}}, nil
	}
	return protocol.CronWhen{Kind: protocol.CronWhenKindCron, Cron: &protocol.CronWhenExpr{Expr: s}}, nil
}

func runBotCreate(ctx context.Context, client *Client, botCmd, agentCmd AgentCmd, cmdPath string) *Failure {
	c := agentCmd.Create
	if strings.HasPrefix(cmdPath, "bot ") {
		c = botCmd.Create
	}
	enabled := true
	if c.Enabled != nil {
		enabled = *c.Enabled
	}
	role := protocol.AgentRoleWorker
	if strings.EqualFold(strings.TrimSpace(c.Role), string(protocol.AgentRoleOrchestrator)) {
		role = protocol.AgentRoleOrchestrator
	}
	req := protocol.Agent{
		Name:        strings.TrimSpace(c.Name),
		Avatar:      strings.TrimSpace(c.Avatar),
		Role:        role,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Runtime:     strings.TrimSpace(c.Runtime),
		Model:       strings.TrimSpace(c.Model),
		Effort:      strings.TrimSpace(c.Effort),
		Persona:     c.Prompt,
		Skills:      normalizeSkillList(c.Skills),
		Enabled:     enabled,
	}
	return mutateRawPrint(ctx, client, "bot create", "agent.create", "", req)
}

func normalizeSkillList(raw []string) []string {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		for part := range strings.SplitSeq(item, ",") {
			id := strings.TrimSpace(part)
			if id == "" || seen[strings.ToLower(id)] {
				continue
			}
			seen[strings.ToLower(id)] = true
			out = append(out, id)
		}
	}
	return out
}

func runBotUpdate(ctx context.Context, client *Client, botCmd, agentCmd AgentCmd, cmdPath string) *Failure {
	u := agentCmd.Update
	if strings.HasPrefix(cmdPath, "bot ") {
		u = botCmd.Update
	}
	raw, fail := client.AskRaw(ctx, "agent.list", nil)
	if fail != nil {
		return fail
	}
	var bots []protocol.Agent
	if err := json.Unmarshal(raw, &bots); err != nil {
		return NewFailure(ExitOther, "Decode", fmt.Sprintf("invalid agent.list payload: %v", err))
	}
	target := strings.TrimSpace(u.ID)
	idx := -1
	for i := range bots {
		if strings.EqualFold(bots[i].Id, target) || (bots[i].Code != "" && strings.EqualFold(bots[i].Code, target)) {
			idx = i
			break
		}
	}
	if idx < 0 {
		return NewFailure(ExitOther, "NotFound", fmt.Sprintf("bot %q not found", target))
	}
	merged := bots[idx]
	if u.Name != nil {
		merged.Name = strings.TrimSpace(*u.Name)
	}
	if u.Runtime != nil {
		merged.Runtime = strings.TrimSpace(*u.Runtime)
	}
	if u.Model != nil {
		merged.Model = strings.TrimSpace(*u.Model)
	}
	if u.Effort != nil {
		merged.Effort = strings.TrimSpace(*u.Effort)
	}
	if u.Prompt != nil {
		merged.Persona = *u.Prompt
	}
	if u.Skills != nil {
		merged.Skills = normalizeSkillList([]string{*u.Skills})
	}
	if u.Avatar != nil {
		merged.Avatar = strings.TrimSpace(*u.Avatar)
	}
	if u.Enabled != nil {
		merged.Enabled = *u.Enabled
	}
	return mutateRawPrint(ctx, client, "bot update", "agent.update", "", merged)
}

func runRuntimeRefresh(ctx context.Context, client *Client, rawID string) *Failure {
	id := strings.TrimSpace(rawID)
	if id != "" {
		return mutateRawPrint(ctx, client, "runtime refresh", "runtime.refresh", "", protocol.RuntimeRefreshInput{Id: id})
	}
	if client.DryRun {
		return NoDryRun("runtime refresh")
	}
	raw, fail := client.AskRaw(ctx, "runtime.list", nil)
	if fail != nil {
		return fail
	}
	var runtimes []protocol.RuntimeInfo
	if err := json.Unmarshal(raw, &runtimes); err != nil {
		return NewFailure(ExitOther, "Decode", fmt.Sprintf("invalid runtime.list payload: %v", err))
	}
	results := make([]json.RawMessage, 0, len(runtimes))
	for _, rt := range runtimes {
		if strings.TrimSpace(rt.Id) == "" {
			continue
		}
		res, rFail := client.AskRaw(ctx, "runtime.refresh", protocol.RuntimeRefreshInput{Id: rt.Id})
		if rFail != nil {
			return rFail
		}
		results = append(results, res)
	}
	client.Output.Show(results, func() string {
		lines := make([]string, len(results))
		for i, r := range results {
			lines[i] = string(r)
		}
		return strings.Join(lines, "\n")
	})
	return nil
}
