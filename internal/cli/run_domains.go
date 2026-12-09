package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
)

func runSchema(client *Client, cmd SchemaCmd) *Failure {
	raw, err := protocol.ExportSchemaJSON(cmd.Format)
	if err != nil {
		return UsageFailure("InvalidSchemaFormat", err.Error())
	}
	client.Output.Show(raw, func() string { return string(raw) })
	return nil
}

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

func mutateRawPrint(ctx context.Context, client *Client, command, op, dryRunOp string, input any) *Failure {
	return client.Mutate(ctx, command, op, dryRunOp, input, nil, nil)
}

func dispatchCommand(ctx context.Context, client *Client, cmdPath string, root *RootCLI) *Failure {
	switch cmdPath {
	// ── Infra ───────────────────────────────────────────────────────
	case "auth login":
		return runAuthLogin(ctx, client, root.Auth.Login)
	case "auth whoami":
		return runAuthStatus(ctx, client, true)
	case "auth status":
		return runAuthStatus(ctx, client, false)
	case "auth logout":
		return runAuthLogout(ctx, client, root.Auth.Logout)
	case "remote status":
		return runRemoteStatus(ctx, client)
	case "remote enable":
		return runRemoteEnable(ctx, client, root.Remote.Enable)
	case "remote disable":
		return runRemoteDisable(ctx, client)
	case "remote code":
		return runRemoteCode(ctx, client, root.Remote.Code)
	case "remote revoke":
		return runRemoteRevoke(ctx, client, root.Remote.Revoke)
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
	case "machine list":
		return callRawPrint(ctx, client, "machine.list", nil)
	case "machine up":
		return NewFailure(ExitOther, "NotImplemented", "machine up daemon requires runtime host registration")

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

	// ── Collab ──────────────────────────────────────────────────────
	case "channel list":
		return callRawPrint(ctx, client, "channel.list", nil)
	case "channel create":
		return mutateRawPrint(ctx, client, "channel create", "channel.create", "", struct {
			Name string `json:"name"`
		}{Name: root.Channel.Create.Name})
	case "channel delete":
		return mutateRawPrint(ctx, client, "channel delete", "channel.delete", "", struct {
			ID string `json:"id"`
		}{ID: root.Channel.Delete.ID})
	case "channel pin list":
		return callRawPrint(ctx, client, "channel.pin.list", struct {
			ChannelID string `json:"channelId"`
		}{ChannelID: root.Channel.Pin.List.ChannelID})
	case "channel pin set":
		return mutateRawPrint(ctx, client, "channel pin set", "channel.pin.set", "", struct {
			ChannelID string `json:"channelId"`
			MessageID string `json:"messageId"`
			Pinned    bool   `json:"pinned"`
		}{ChannelID: root.Channel.Pin.Set.ChannelID, MessageID: root.Channel.Pin.Set.MessageID, Pinned: root.Channel.Pin.Set.Pinned})
	case "channel message list":
		return callRawPrint(ctx, client, "channel.message.list", struct {
			ChannelID string `json:"channelId"`
			Limit     int    `json:"limit,omitempty"`
		}{ChannelID: root.Channel.Message.List.ChannelID, Limit: root.Channel.Message.List.Limit})
	case "channel message send":
		content, fail := ReadTextInput(root.Channel.Message.Send.Content, client.Stdin)
		if fail != nil {
			return fail
		}
		return mutateRawPrint(ctx, client, "channel message send", "channel.message.send", "", struct {
			ChannelID string `json:"channelId"`
			Content   string `json:"content"`
		}{ChannelID: root.Channel.Message.Send.ChannelID, Content: content})
	case "channel message search":
		return callRawPrint(ctx, client, "channel.message.search", struct {
			Query string `json:"query"`
		}{Query: root.Channel.Message.Search.Query})
	case "channel message delete":
		return mutateRawPrint(ctx, client, "channel message delete", "channel.message.delete", "", struct {
			ID string `json:"id"`
		}{ID: root.Channel.Message.Delete.MessageID})
	case "chat":
		if strings.TrimSpace(root.Chat.Message) == "" {
			return callRawPrint(ctx, client, "channel.message.list", struct {
				ChannelID string `json:"channelId,omitempty"`
			}{ChannelID: root.Chat.ChannelID})
		}
		return mutateRawPrint(ctx, client, "chat", "channel.message.send", "", struct {
			ChannelID string `json:"channelId,omitempty"`
			Content   string `json:"content"`
		}{ChannelID: root.Chat.ChannelID, Content: root.Chat.Message})

	// ── Content: Note / Library / Media / Attachment / Dolly ────────
	case "note list":
		return callRawPrint(ctx, client, "note.list", nil)
	case "note show":
		return callRawPrint(ctx, client, "note.get", struct {
			ID string `json:"id"`
		}{ID: root.Note.Show.ID})
	case "note read":
		return callRawPrint(ctx, client, "note.content.get", struct {
			ID string `json:"id"`
		}{ID: root.Note.Read.ID})
	case "note export":
		op := "note.export.html"
		if root.Note.Export.Format == "md" {
			op = "note.content.get"
		}
		payload := struct {
			ID     string `json:"id"`
			Preset string `json:"preset,omitempty"`
		}{ID: root.Note.Export.ID, Preset: root.Note.Export.Preset}
		if root.Note.Export.Output != "" {
			raw, fail := client.AskRaw(ctx, op, payload)
			if fail != nil {
				return fail
			}
			data := extractExportBytes(raw)
			if fail := WriteFileBytes(root.Note.Export.Output, data); fail != nil {
				return fail
			}
			client.Output.Show(struct {
				ID    string `json:"id"`
				Path  string `json:"path"`
				Bytes int    `json:"bytes"`
			}{ID: root.Note.Export.ID, Path: root.Note.Export.Output, Bytes: len(data)}, func() string {
				return fmt.Sprintf("saved %d bytes to %s", len(data), root.Note.Export.Output)
			})
			return nil
		}
		return callRawPrint(ctx, client, op, payload)
	case "note create":
		content := root.Note.Create.Content
		if content != "" {
			var fail *Failure
			content, fail = ReadTextInput(content, client.Stdin)
			if fail != nil {
				return fail
			}
		}
		return mutateRawPrint(ctx, client, "note create", "note.create", "", struct {
			Title    string `json:"title"`
			NoteType string `json:"noteType"`
			ParentID string `json:"parentId,omitempty"`
			Content  string `json:"content,omitempty"`
		}{Title: root.Note.Create.Title, NoteType: root.Note.Create.Type, ParentID: root.Note.Create.Parent, Content: content})
	case "note version":
		return mutateRawPrint(ctx, client, "note version", "note.version.create", "", struct {
			ID      string `json:"id"`
			Content string `json:"content,omitempty"`
			Note    string `json:"note,omitempty"`
		}{ID: root.Note.Version.ID, Content: root.Note.Version.Content, Note: root.Note.Version.Note})
	case "note update":
		return mutateRawPrint(ctx, client, "note update", "note.update", "", struct {
			ID    string  `json:"id"`
			Title *string `json:"title,omitempty"`
		}{ID: root.Note.Update.ID, Title: root.Note.Update.Title})
	case "note delete":
		return mutateRawPrint(ctx, client, "note delete", "note.delete", "", struct {
			ID string `json:"id"`
		}{ID: root.Note.Delete.ID})
	case "note move":
		return mutateRawPrint(ctx, client, "note move", "note.move", "", struct {
			ID       string  `json:"id"`
			ParentID *string `json:"parentId,omitempty"`
			Order    int     `json:"order"`
		}{ID: root.Note.Move.ID, ParentID: root.Note.Move.Parent, Order: root.Note.Move.Order})
	case "note links":
		return callRawPrint(ctx, client, "note.links.list", struct {
			Kind string `json:"kind"`
			ID   string `json:"id"`
		}{Kind: root.Note.Links.Kind, ID: root.Note.Links.ID})
	case "note doc-view":
		return callRawPrint(ctx, client, "note.doc.view", struct {
			ID string `json:"id"`
		}{ID: root.Note.DocView.ID})
	case "note doc-append":
		return mutateRawPrint(ctx, client, "note doc-append", "note.doc.append_block", "", struct {
			ID      string `json:"id"`
			Content string `json:"content"`
		}{ID: root.Note.DocAppend.ID, Content: root.Note.DocAppend.Content})
	case "note base-view":
		return callRawPrint(ctx, client, "note.base.view", struct {
			ID string `json:"id"`
		}{ID: root.Note.BaseView.ID})
	case "note base-upsert":
		payload, fail := prepareNoteJSONPayload(root.Note.BaseUpsert.ID, root.Note.BaseUpsert.JSON, "row JSON")
		if fail != nil {
			return fail
		}
		return mutateRawPrint(ctx, client, "note base-upsert", "note.base.upsert_row", "", payload)
	case "note base-run":
		return mutateRawPrint(ctx, client, "note base-run", "note.base.run_agent_column", "", struct {
			ID       string `json:"id"`
			ColumnID string `json:"columnId"`
		}{ID: root.Note.BaseRun.ID, ColumnID: root.Note.BaseRun.Column})
	case "note cover":
		return mutateRawPrint(ctx, client, "note cover", "note.cover.set", "", struct {
			ID   string `json:"id"`
			Path string `json:"path"`
		}{ID: root.Note.Cover.ID, Path: root.Note.Cover.Path})
	case "note type list":
		return callRawPrint(ctx, client, "note.type.list", nil)
	case "note type read":
		return callRawPrint(ctx, client, "note.type.get", struct {
			Type string `json:"type"`
		}{Type: root.Note.Type.Read.Type})
	case "note file list":
		return callRawPrint(ctx, client, "note.file.list", struct {
			ID string `json:"id"`
		}{ID: root.Note.File.List.ID})
	case "note file get":
		return callRawPrint(ctx, client, "note.file.get", struct {
			ID   string `json:"id"`
			Path string `json:"path"`
		}{ID: root.Note.File.Get.ID, Path: root.Note.File.Get.Path})
	case "note file write":
		content, fail := ReadTextInput(root.Note.File.Write.Content, client.Stdin)
		if fail != nil {
			return fail
		}
		return mutateRawPrint(ctx, client, "note file write", "note.file.write", "", struct {
			ID      string `json:"id"`
			Path    string `json:"path"`
			Content string `json:"content"`
		}{ID: root.Note.File.Write.ID, Path: root.Note.File.Write.Path, Content: content})
	case "note file batch":
		payload, fail := prepareNoteJSONPayload(root.Note.File.Batch.ID, root.Note.File.Batch.JSON, "batch JSON")
		if fail != nil {
			return fail
		}
		return mutateRawPrint(ctx, client, "note file batch", "note.file.batch", "", payload)
	case "note file delete":
		return mutateRawPrint(ctx, client, "note file delete", "note.file.delete", "", struct {
			ID   string `json:"id"`
			Path string `json:"path"`
		}{ID: root.Note.File.Delete.ID, Path: root.Note.File.Delete.Path})
	case "note suggestion list":
		return callRawPrint(ctx, client, "note.suggestion.list", struct {
			ID string `json:"id"`
		}{ID: root.Note.Suggestion.List.ID})
	case "note suggestion create":
		payload, fail := prepareNoteJSONPayload(root.Note.Suggestion.Create.ID, root.Note.Suggestion.Create.JSON, "suggestion JSON")
		if fail != nil {
			return fail
		}
		return mutateRawPrint(ctx, client, "note suggestion create", "note.suggestion.create", "", payload)
	case "note suggestion accept":
		return mutateRawPrint(ctx, client, "note suggestion accept", "note.suggestion.accept", "", struct {
			ID           string `json:"id"`
			SuggestionID string `json:"suggestionId"`
		}{ID: root.Note.Suggestion.Accept.ID, SuggestionID: root.Note.Suggestion.Accept.SuggestionID})
	case "note suggestion reject":
		return mutateRawPrint(ctx, client, "note suggestion reject", "note.suggestion.reject", "", struct {
			ID           string `json:"id"`
			SuggestionID string `json:"suggestionId"`
		}{ID: root.Note.Suggestion.Reject.ID, SuggestionID: root.Note.Suggestion.Reject.SuggestionID})
	case "note history list":
		return callRawPrint(ctx, client, "note.history.list", struct {
			ID string `json:"id"`
		}{ID: root.Note.History.List.ID})
	case "note history preview":
		return callRawPrint(ctx, client, "note.history.preview", struct {
			ID      string `json:"id"`
			Version string `json:"version"`
		}{ID: root.Note.History.Preview.ID, Version: root.Note.History.Preview.Version})
	case "note history restore":
		return mutateRawPrint(ctx, client, "note history restore", "note.history.restore", "", struct {
			ID      string `json:"id"`
			Version string `json:"version"`
		}{ID: root.Note.History.Restore.ID, Version: root.Note.History.Restore.Version})
	case "note history fork":
		return mutateRawPrint(ctx, client, "note history fork", "note.history.fork", "", struct {
			ID      string `json:"id"`
			Version string `json:"version"`
		}{ID: root.Note.History.Fork.ID, Version: root.Note.History.Fork.Version})
	case "note history undo-origin":
		return mutateRawPrint(ctx, client, "note history undo-origin", "note.history.undo_origin", "", struct {
			ID     string `json:"id"`
			Origin string `json:"origin"`
		}{ID: root.Note.History.UndoOrigin.ID, Origin: root.Note.History.UndoOrigin.Origin})
	case "note history compact":
		return mutateRawPrint(ctx, client, "note history compact", "note.history.compact", "", struct {
			ID string `json:"id"`
		}{ID: root.Note.History.Compact.ID})

	case "library list":
		return callRawPrint(ctx, client, "library.item.list", nil)
	case "library add":
		return mutateRawPrint(ctx, client, "library add", "library.item.add", "", struct {
			Title string `json:"title"`
			URL   string `json:"url,omitempty"`
		}{Title: root.Library.Add.Title, URL: root.Library.Add.URL})
	case "library delete":
		return mutateRawPrint(ctx, client, "library delete", "library.item.delete", "", struct {
			ID string `json:"id"`
		}{ID: root.Library.Delete.ID})

	case "media job list":
		return callRawPrint(ctx, client, "media.job.list", nil)
	case "media job show":
		return callRawPrint(ctx, client, "media.job.get", struct {
			ID string `json:"id"`
		}{ID: root.Media.Job.Show.ID})
	case "media job cancel":
		return mutateRawPrint(ctx, client, "media job cancel", "media.job.cancel", "", struct {
			ID string `json:"id"`
		}{ID: root.Media.Job.Cancel.ID})
	case "media input list":
		return callRawPrint(ctx, client, "media.input.list", nil)
	case "media input upload":
		if client.DryRun {
			return NoDryRun("media input upload")
		}
		data, err := os.ReadFile(root.Media.Input.Upload.Path)
		if err != nil {
			return NewFailure(ExitOther, "File", fmt.Sprintf("failed to read %s: %v", root.Media.Input.Upload.Path, err))
		}
		var resp json.RawMessage
		if fail := client.PutBytes(ctx, "/api/v1/media/input/"+URLSegment(filepath.Base(root.Media.Input.Upload.Path)), "application/octet-stream", data, &resp); fail != nil {
			return fail
		}
		client.Output.Show(resp, nil)
		return nil
	case "media input delete":
		return mutateRawPrint(ctx, client, "media input delete", "media.input.delete", "", struct {
			ID string `json:"id"`
		}{ID: root.Media.Input.Delete.ID})

	case "attachment upload":
		if client.DryRun {
			return NoDryRun("attachment upload")
		}
		data, err := os.ReadFile(root.Attachment.Upload.Path)
		if err != nil {
			return NewFailure(ExitOther, "File", fmt.Sprintf("failed to read %s: %v", root.Attachment.Upload.Path, err))
		}
		ct := root.Attachment.Upload.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		var resp json.RawMessage
		if fail := client.PutBytes(ctx, "/api/v1/attachment/"+URLSegment(filepath.Base(root.Attachment.Upload.Path)), ct, data, &resp); fail != nil {
			return fail
		}
		client.Output.Show(resp, nil)
		return nil
	case "attachment get":
		if client.Output.JSON && root.Attachment.Get.Output == "" {
			return UsageFailure("BinaryOutputRequiresFile", "attachment get with --json requires -o <path>")
		}
		data, _, fail := client.GetBytes(ctx, "/api/v1/attachment/"+URLSegment(root.Attachment.Get.ID))
		if fail != nil {
			return fail
		}
		if root.Attachment.Get.Output != "" {
			if fail := WriteFileBytes(root.Attachment.Get.Output, data); fail != nil {
				return fail
			}
			client.Output.Show(struct {
				ID    string `json:"id"`
				Path  string `json:"path"`
				Bytes int    `json:"bytes"`
			}{ID: root.Attachment.Get.ID, Path: root.Attachment.Get.Output, Bytes: len(data)}, func() string {
				return fmt.Sprintf("saved %d bytes to %s", len(data), root.Attachment.Get.Output)
			})
			return nil
		}
		_, _ = client.Output.Out.Write(data)
		return nil

	case "dolly init", "dolly inspect", "dolly render":
		return NewFailure(ExitOther, "Dolly", "local dolly rendering is provided via kit/dolly integration")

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
	case "debug targets":
		return runDebugHTTPGet(ctx, client, "/json/list")
	case "debug state":
		return runDebugVDPCall(ctx, client, string(vdpproto.VdpCommandShellGetState), "")
	case "debug call":
		return runDebugVDPCall(ctx, client, root.Debug.Call.Method, root.Debug.Call.Params)

	default:
		return UsageFailure("UnknownSubcommand", "unhandled command: "+cmdPath)
	}
}

func extractExportBytes(raw json.RawMessage) []byte {
	var payload struct {
		HTML    *string `json:"html"`
		Content *string `json:"content"`
	}
	if json.Unmarshal(raw, &payload) == nil {
		if payload.HTML != nil {
			return []byte(*payload.HTML)
		}
		if payload.Content != nil {
			return []byte(*payload.Content)
		}
	}
	return raw
}

func validateRawJSON(raw, label string) (json.RawMessage, *Failure) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !json.Valid([]byte(trimmed)) {
		return nil, UsageFailure("InvalidJSON", fmt.Sprintf("%s must be valid JSON", label))
	}
	return json.RawMessage(trimmed), nil
}

func prepareNoteJSONPayload(noteID, rawJSON, label string) (json.RawMessage, *Failure) {
	valid, fail := validateRawJSON(rawJSON, label)
	if fail != nil {
		return nil, fail
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(valid, &obj); err == nil && obj != nil {
		_, hasID := obj["id"]
		_, hasNoteID := obj["noteId"]
		if !hasID && !hasNoteID {
			encodedID, err := json.Marshal(noteID)
			if err != nil {
				return nil, NewFailure(ExitOther, "Encode", err.Error())
			}
			obj["id"] = encodedID
			merged, err := json.Marshal(obj)
			if err != nil {
				return nil, NewFailure(ExitOther, "Encode", err.Error())
			}
			return json.RawMessage(merged), nil
		}
	}
	return valid, nil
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

var discoverLocalVDPEndpoints = env.DiscoverLocalDebugEndpoints

func discoverVDPList(client *Client) []vdpproto.VdpEndpointInfo {
	var extra []string
	if client != nil && strings.TrimSpace(client.Home) != "" {
		extra = []string{client.Home}
	}
	return discoverLocalVDPEndpoints(extra)
}

func resolveLiveVDPEndpoint(client *Client) (vdpproto.VdpEndpointInfo, *Failure) {
	eps := discoverVDPList(client)
	if len(eps) == 0 {
		return vdpproto.VdpEndpointInfo{}, NewFailure(ExitUnreachable, "VDP", "no live VibeValley VDP debug endpoint discovered")
	}
	return eps[0], nil
}

type vdpCommandRequest struct {
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type vdpCommandResponse struct {
	ID     string          `json:"id"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func vdpHTTPDo(ctx context.Context, method, endpointURL, token string, body []byte) ([]byte, *Failure) {
	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpointURL, bodyReader)
	if err != nil {
		return nil, NewFailure(ExitOther, "VDP", fmt.Sprintf("build VDP request: %v", err))
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	httpClient := &http.Client{Timeout: 10 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, NewFailure(ExitUnreachable, "VDP", fmt.Sprintf("VDP endpoint unreachable at %s: %v", endpointURL, err))
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONResponseBytes))
	if err != nil {
		return nil, NewFailure(ExitOther, "VDP", fmt.Sprintf("read VDP response: %v", err))
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, NewFailure(ExitRefused, "VDP", fmt.Sprintf("VDP unauthorized (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw))))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, NewFailure(ExitOther, "VDP", fmt.Sprintf("VDP HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw))))
	}
	return raw, nil
}

func showPrettyJSON(client *Client, raw json.RawMessage) {
	trimmed := json.RawMessage(bytes.TrimSpace(raw))
	if len(trimmed) == 0 {
		trimmed = json.RawMessage("null")
	}
	client.Output.Show(trimmed, func() string {
		var buf bytes.Buffer
		if json.Indent(&buf, trimmed, "", "  ") == nil {
			return buf.String()
		}
		return string(trimmed)
	})
}

func runDebugDiscover(client *Client) *Failure {
	eps := discoverVDPList(client)
	if len(eps) == 0 {
		return NewFailure(ExitUnreachable, "VDP", "no live VibeValley VDP debug endpoint discovered")
	}
	versions := make([]vdpproto.VdpVersionInfo, 0, len(eps))
	for _, ep := range eps {
		versions = append(versions, ep.VersionInfo())
	}
	client.Output.Show(versions, func() string {
		return FormatList(versions, "", func(v vdpproto.VdpVersionInfo) string {
			return Line(v.Channel, fmt.Sprintf("pid %d", v.Pid), v.HttpUrl, v.AppVersion)
		})
	})
	return nil
}

func runDebugHTTPGet(ctx context.Context, client *Client, path string) *Failure {
	ep, fail := resolveLiveVDPEndpoint(client)
	if fail != nil {
		return fail
	}
	raw, fail := vdpHTTPDo(ctx, http.MethodGet, strings.TrimRight(ep.HttpUrl, "/")+path, ep.Token, nil)
	if fail != nil {
		return fail
	}
	showPrettyJSON(client, json.RawMessage(raw))
	return nil
}

func runDebugVDPCall(ctx context.Context, client *Client, method, params string) *Failure {
	method = strings.TrimSpace(method)
	if method == "" {
		return UsageFailure("MissingArgument", "VDP method name is required")
	}
	var rawParams json.RawMessage
	if trimmed := strings.TrimSpace(params); trimmed != "" {
		if !json.Valid([]byte(trimmed)) {
			return UsageFailure("InvalidJSON", "VDP params must be valid JSON")
		}
		rawParams = json.RawMessage(trimmed)
	}
	ep, fail := resolveLiveVDPEndpoint(client)
	if fail != nil {
		return fail
	}
	payload, err := json.Marshal(vdpCommandRequest{
		ID:     "cli-1",
		Method: method,
		Params: rawParams,
	})
	if err != nil {
		return NewFailure(ExitOther, "VDP", fmt.Sprintf("encode VDP request: %v", err))
	}
	raw, fail := vdpHTTPDo(ctx, http.MethodPost, strings.TrimRight(ep.HttpUrl, "/")+"/vdp", ep.Token, payload)
	if fail != nil {
		return fail
	}
	var resp vdpCommandResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return NewFailure(ExitOther, "VDP", fmt.Sprintf("decode VDP response: %v", err))
	}
	if !resp.OK {
		msg := strings.TrimSpace(resp.Error)
		if msg == "" {
			msg = fmt.Sprintf("VDP method %s failed", method)
		}
		return NewFailure(ExitOther, "VDP", msg)
	}
	showPrettyJSON(client, resp.Result)
	return nil
}
