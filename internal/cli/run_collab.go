package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func buildChannelCreateRequest(c ChannelCreateCmd) protocol.ChannelRequest {
	req := protocol.ChannelRequest{Name: c.Name}
	if d := strings.TrimSpace(c.Desc); d != "" {
		req.Description = &d
	}
	if r := strings.TrimSpace(c.Repo); r != "" {
		req.Repo = &r
	}
	for _, m := range c.Members {
		if t := strings.TrimSpace(m); t != "" {
			req.Members = append(req.Members, t)
		}
	}
	return req
}

func buildChannelUpdateInput(u ChannelUpdateCmd) protocol.ChannelUpdateInput {
	req := protocol.ChannelUpdateInput{Id: u.ID}
	if n := strings.TrimSpace(u.Name); n != "" {
		req.Name = &n
	}
	if d := strings.TrimSpace(u.Desc); d != "" {
		req.Description = &d
	}
	if u.ClearRepo {
		empty := ""
		req.Repo = &empty
	} else if r := strings.TrimSpace(u.Repo); r != "" {
		req.Repo = &r
	}
	if u.ClearMachine {
		empty := ""
		req.MachineId = &empty
	} else if m := strings.TrimSpace(u.Machine); m != "" {
		req.MachineId = &m
	}
	if len(u.Members) > 0 {
		mems := make([]string, 0, len(u.Members))
		for _, m := range u.Members {
			if t := strings.TrimSpace(m); t != "" {
				mems = append(mems, t)
			}
		}
		req.Members = &mems
	}
	return req
}

func dispatchChannelCommand(ctx context.Context, client *Client, cmdPath string, root *RootCLI) (*Failure, bool) {
	switch cmdPath {
	case "channel list":
		return callRawPrint(ctx, client, "channel.list", nil), true
	case "channel create":
		return mutateRawPrint(ctx, client, "channel create", "channel.create", "", buildChannelCreateRequest(root.Channel.Create)), true
	case "channel update":
		return mutateRawPrint(ctx, client, "channel update", "channel.update", "", buildChannelUpdateInput(root.Channel.Update)), true
	case "channel direct":
		target := strings.TrimSpace(root.Channel.Direct.Target)
		req := protocol.ChannelDirectCreateInput{Agent: target}
		if strings.Contains(target, ":") {
			req = protocol.ChannelDirectCreateInput{Peer: &target}
		}
		return mutateRawPrint(ctx, client, "channel direct", "channel.direct.create", "", req), true
	case "channel thread":
		return mutateRawPrint(ctx, client, "channel thread", "channel.thread.create", "", protocol.ChannelThreadCreateInput{
			Id: protocol.MessageId(root.Channel.Thread.MessageID),
		}), true
	case "channel archive":
		return mutateRawPrint(ctx, client, "channel archive", "channel.archive.set", "", protocol.OnSet{
			Id: root.Channel.Archive.ID,
			On: !root.Channel.Archive.Off,
		}), true
	case "channel reaction":
		return mutateRawPrint(ctx, client, "channel reaction", "channel.reaction.set", "", protocol.ReactionSet{
			Id:    protocol.MessageId(root.Channel.Reaction.MessageID),
			Emoji: root.Channel.Reaction.Emoji,
			On:    !root.Channel.Reaction.Off,
		}), true
	case "channel member add":
		return mutateRawPrint(ctx, client, "channel member add", "channel.member.add", "", protocol.ChannelMemberRequest{
			Id:          root.Channel.Member.Add.ChannelID,
			Participant: root.Channel.Member.Add.Participant,
		}), true
	case "channel member remove":
		return mutateRawPrint(ctx, client, "channel member remove", "channel.member.remove", "", protocol.ChannelMemberRequest{
			Id:          root.Channel.Member.Remove.ChannelID,
			Participant: root.Channel.Member.Remove.Participant,
		}), true
	case "channel delete":
		return mutateRawPrint(ctx, client, "channel delete", "channel.delete", "channel.previewDelete", protocol.ChannelDeleteInput{
			Id: root.Channel.Delete.ID,
		}), true
	case "channel pin list":
		return callRawPrint(ctx, client, "channel.pin.list", protocol.ChannelPinListInput{
			Id: root.Channel.Pin.List.ChannelID,
		}), true
	case "channel pin set":
		return mutateRawPrint(ctx, client, "channel pin set", "channel.pin.set", "", protocol.ChannelPinSetInput{
			Id: protocol.MessageId(root.Channel.Pin.Set.MessageID),
			On: root.Channel.Pin.Set.Pinned,
		}), true
	case "channel message list":
		req := protocol.ChannelMessageListInput{Id: root.Channel.Message.List.ChannelID}
		if root.Channel.Message.List.Limit > 0 {
			limit := int64(root.Channel.Message.List.Limit)
			req.Limit = &limit
		}
		return callRawPrint(ctx, client, "channel.message.list", req), true
	case "channel message send":
		content, fail := ReadTextInput(root.Channel.Message.Send.Content, client.Stdin)
		if fail != nil {
			return fail, true
		}
		return mutateRawPrint(ctx, client, "channel message send", "channel.message.send", "", protocol.SayRequest{
			Id:   root.Channel.Message.Send.ChannelID,
			Text: content,
		}), true
	case "channel message search":
		req := protocol.MessageSearch{Text: root.Channel.Message.Search.Query}
		if ch := strings.TrimSpace(root.Channel.Message.Search.Channel); ch != "" {
			req.Channel = &ch
		}
		return callRawPrint(ctx, client, "channel.message.search", req), true
	case "channel message delete":
		return mutateRawPrint(ctx, client, "channel message delete", "channel.message.delete", "", protocol.ChannelMessageDeleteInput{
			Id: protocol.MessageId(root.Channel.Message.Delete.MessageID),
		}), true
	case "chat":
		chID := strings.TrimSpace(root.Chat.ChannelID)
		if chID == "" {
			chID = "general"
		}
		if strings.TrimSpace(root.Chat.Message) == "" {
			return callRawPrint(ctx, client, "channel.message.list", protocol.ChannelMessageListInput{Id: chID}), true
		}
		return mutateRawPrint(ctx, client, "chat", "channel.message.send", "", protocol.SayRequest{
			Id:   chID,
			Text: root.Chat.Message,
		}), true
	default:
		return nil, false
	}
}

func dispatchCollabCommand(ctx context.Context, client *Client, cmdPath string, root *RootCLI) (*Failure, bool) {
	if f, ok := dispatchChannelCommand(ctx, client, cmdPath, root); ok {
		return f, true
	}
	switch cmdPath {
	// ── Content: Note / Library / Media / Attachment / Motion ────────
	case "note list":
		return callRawPrint(ctx, client, "note.list", nil), true
	case "note show":
		return callRawPrint(ctx, client, "note.get", struct {
			ID string `json:"id"`
		}{ID: root.Note.Show.ID}), true
	case "note read":
		return callRawPrint(ctx, client, "note.content.get", struct {
			ID string `json:"id"`
		}{ID: root.Note.Read.ID}), true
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
				return fail, true
			}
			data := extractExportBytes(raw)
			if fail := WriteFileBytes(root.Note.Export.Output, data); fail != nil {
				return fail, true
			}
			client.Output.Show(struct {
				ID    string `json:"id"`
				Path  string `json:"path"`
				Bytes int    `json:"bytes"`
			}{ID: root.Note.Export.ID, Path: root.Note.Export.Output, Bytes: len(data)}, func() string {
				return fmt.Sprintf("saved %d bytes to %s", len(data), root.Note.Export.Output)
			})
			return nil, true
		}
		return callRawPrint(ctx, client, op, payload), true
	case "note create":
		content := root.Note.Create.Content
		if content != "" {
			var fail *Failure
			content, fail = ReadTextInput(content, client.Stdin)
			if fail != nil {
				return fail, true
			}
		}
		return mutateRawPrint(ctx, client, "note create", "note.create", "", struct {
			Title    string `json:"title"`
			NoteType string `json:"noteType"`
			ParentID string `json:"parentId,omitempty"`
			Content  string `json:"content,omitempty"`
		}{Title: root.Note.Create.Title, NoteType: root.Note.Create.Type, ParentID: root.Note.Create.Parent, Content: content}), true
	case "note version":
		return mutateRawPrint(ctx, client, "note version", "note.version.create", "", struct {
			ID      string `json:"id"`
			Content string `json:"content,omitempty"`
			Note    string `json:"note,omitempty"`
		}{ID: root.Note.Version.ID, Content: root.Note.Version.Content, Note: root.Note.Version.Note}), true
	case "note update":
		return mutateRawPrint(ctx, client, "note update", "note.update", "", struct {
			ID    string  `json:"id"`
			Title *string `json:"title,omitempty"`
		}{ID: root.Note.Update.ID, Title: root.Note.Update.Title}), true
	case "note delete":
		return mutateRawPrint(ctx, client, "note delete", "note.delete", "", struct {
			ID string `json:"id"`
		}{ID: root.Note.Delete.ID}), true
	case "note move":
		return mutateRawPrint(ctx, client, "note move", "note.move", "", struct {
			ID       string  `json:"id"`
			ParentID *string `json:"parentId,omitempty"`
			Order    int     `json:"order"`
		}{ID: root.Note.Move.ID, ParentID: root.Note.Move.Parent, Order: root.Note.Move.Order}), true
	case "note links":
		return callRawPrint(ctx, client, "note.links.list", struct {
			Kind string `json:"kind"`
			ID   string `json:"id"`
		}{Kind: root.Note.Links.Kind, ID: root.Note.Links.ID}), true
	case "note doc-view":
		return callRawPrint(ctx, client, "note.doc.view", struct {
			ID string `json:"id"`
		}{ID: root.Note.DocView.ID}), true
	case "note doc-append":
		return mutateRawPrint(ctx, client, "note doc-append", "note.doc.append_block", "", struct {
			ID      string `json:"id"`
			Content string `json:"content"`
		}{ID: root.Note.DocAppend.ID, Content: root.Note.DocAppend.Content}), true
	case "note base-view":
		return callRawPrint(ctx, client, "note.base.view", struct {
			ID string `json:"id"`
		}{ID: root.Note.BaseView.ID}), true
	case "note base-upsert":
		payload, fail := prepareNoteJSONPayload(root.Note.BaseUpsert.ID, root.Note.BaseUpsert.JSON, "row JSON")
		if fail != nil {
			return fail, true
		}
		return mutateRawPrint(ctx, client, "note base-upsert", "note.base.upsert_row", "", payload), true
	case "note base-run":
		return mutateRawPrint(ctx, client, "note base-run", "note.base.run_agent_column", "", struct {
			ID       string `json:"id"`
			ColumnID string `json:"columnId"`
		}{ID: root.Note.BaseRun.ID, ColumnID: root.Note.BaseRun.Column}), true
	case "note cover":
		return mutateRawPrint(ctx, client, "note cover", "note.cover.set", "", struct {
			ID   string `json:"id"`
			Path string `json:"path"`
		}{ID: root.Note.Cover.ID, Path: root.Note.Cover.Path}), true
	case "note type list":
		return callRawPrint(ctx, client, "note.type.list", nil), true
	case "note type read":
		return callRawPrint(ctx, client, "note.type.get", struct {
			Type string `json:"type"`
		}{Type: root.Note.Type.Read.Type}), true
	case "note file list":
		return callRawPrint(ctx, client, "note.file.list", struct {
			ID string `json:"id"`
		}{ID: root.Note.File.List.ID}), true
	case "note file get":
		return callRawPrint(ctx, client, "note.file.get", struct {
			ID   string `json:"id"`
			Path string `json:"path"`
		}{ID: root.Note.File.Get.ID, Path: root.Note.File.Get.Path}), true
	case "note file write":
		content, fail := ReadTextInput(root.Note.File.Write.Content, client.Stdin)
		if fail != nil {
			return fail, true
		}
		return mutateRawPrint(ctx, client, "note file write", "note.file.write", "", struct {
			ID      string `json:"id"`
			Path    string `json:"path"`
			Content string `json:"content"`
		}{ID: root.Note.File.Write.ID, Path: root.Note.File.Write.Path, Content: content}), true
	case "note file batch":
		payload, fail := prepareNoteJSONPayload(root.Note.File.Batch.ID, root.Note.File.Batch.JSON, "batch JSON")
		if fail != nil {
			return fail, true
		}
		return mutateRawPrint(ctx, client, "note file batch", "note.file.batch", "", payload), true
	case "note file delete":
		return mutateRawPrint(ctx, client, "note file delete", "note.file.delete", "", struct {
			ID   string `json:"id"`
			Path string `json:"path"`
		}{ID: root.Note.File.Delete.ID, Path: root.Note.File.Delete.Path}), true
	case "note suggestion list":
		return callRawPrint(ctx, client, "note.suggestion.list", struct {
			ID string `json:"id"`
		}{ID: root.Note.Suggestion.List.ID}), true
	case "note suggestion create":
		payload, fail := prepareNoteJSONPayload(root.Note.Suggestion.Create.ID, root.Note.Suggestion.Create.JSON, "suggestion JSON")
		if fail != nil {
			return fail, true
		}
		return mutateRawPrint(ctx, client, "note suggestion create", "note.suggestion.create", "", payload), true
	case "note suggestion accept":
		return mutateRawPrint(ctx, client, "note suggestion accept", "note.suggestion.accept", "", struct {
			ID           string `json:"id"`
			SuggestionID string `json:"suggestionId"`
		}{ID: root.Note.Suggestion.Accept.ID, SuggestionID: root.Note.Suggestion.Accept.SuggestionID}), true
	case "note suggestion reject":
		return mutateRawPrint(ctx, client, "note suggestion reject", "note.suggestion.reject", "", struct {
			ID           string `json:"id"`
			SuggestionID string `json:"suggestionId"`
		}{ID: root.Note.Suggestion.Reject.ID, SuggestionID: root.Note.Suggestion.Reject.SuggestionID}), true
	case "note history list":
		return callRawPrint(ctx, client, "note.history.list", struct {
			ID string `json:"id"`
		}{ID: root.Note.History.List.ID}), true
	case "note history preview":
		return callRawPrint(ctx, client, "note.history.preview", struct {
			ID      string `json:"id"`
			Version string `json:"version"`
		}{ID: root.Note.History.Preview.ID, Version: root.Note.History.Preview.Version}), true
	case "note history restore":
		return mutateRawPrint(ctx, client, "note history restore", "note.history.restore", "", struct {
			ID      string `json:"id"`
			Version string `json:"version"`
		}{ID: root.Note.History.Restore.ID, Version: root.Note.History.Restore.Version}), true
	case "note history fork":
		return mutateRawPrint(ctx, client, "note history fork", "note.history.fork", "", struct {
			ID      string `json:"id"`
			Version string `json:"version"`
		}{ID: root.Note.History.Fork.ID, Version: root.Note.History.Fork.Version}), true
	case "note history undo-origin":
		return mutateRawPrint(ctx, client, "note history undo-origin", "note.history.undo_origin", "", struct {
			ID     string `json:"id"`
			Origin string `json:"origin"`
		}{ID: root.Note.History.UndoOrigin.ID, Origin: root.Note.History.UndoOrigin.Origin}), true
	case "note history compact":
		return mutateRawPrint(ctx, client, "note history compact", "note.history.compact", "", struct {
			ID string `json:"id"`
		}{ID: root.Note.History.Compact.ID}), true

	case "library list":
		return callRawPrint(ctx, client, "library.item.list", nil), true
	case "library add":
		return mutateRawPrint(ctx, client, "library add", "library.item.add", "", struct {
			Title string `json:"title"`
			URL   string `json:"url,omitempty"`
		}{Title: root.Library.Add.Title, URL: root.Library.Add.URL}), true
	case "library delete":
		return mutateRawPrint(ctx, client, "library delete", "library.item.delete", "", struct {
			ID string `json:"id"`
		}{ID: root.Library.Delete.ID}), true

	case "media job list":
		return callRawPrint(ctx, client, "media.job.list", nil), true
	case "media job show":
		return callRawPrint(ctx, client, "media.job.get", struct {
			ID string `json:"id"`
		}{ID: root.Media.Job.Show.ID}), true
	case "media job cancel":
		return mutateRawPrint(ctx, client, "media job cancel", "media.job.cancel", "", struct {
			ID string `json:"id"`
		}{ID: root.Media.Job.Cancel.ID}), true
	case "media input list":
		return callRawPrint(ctx, client, "media.input.list", nil), true
	case "media input upload":
		if client.DryRun {
			return NoDryRun("media input upload"), true
		}
		data, err := os.ReadFile(root.Media.Input.Upload.Path)
		if err != nil {
			return NewFailure(ExitOther, "File", fmt.Sprintf("failed to read %s: %v", root.Media.Input.Upload.Path, err)), true
		}
		var resp json.RawMessage
		if fail := client.PutBytes(ctx, "/api/v1/media/input/"+URLSegment(filepath.Base(root.Media.Input.Upload.Path)), "application/octet-stream", data, &resp); fail != nil {
			return fail, true
		}
		client.Output.Show(resp, nil)
		return nil, true
	case "media input delete":
		return mutateRawPrint(ctx, client, "media input delete", "media.input.delete", "", struct {
			ID string `json:"id"`
		}{ID: root.Media.Input.Delete.ID}), true

	case "attachment upload":
		upload := root.Attachment.Upload
		return uploadAttachment(ctx, client, upload.Path, upload.ContentType), true
	case "attachment get":
		if client.Output.JSON && root.Attachment.Get.Output == "" {
			return UsageFailure("BinaryOutputRequiresFile", "attachment get with --json requires -o <path>"), true
		}
		data, _, fail := client.GetBytes(ctx, "/api/v1/attachment/"+URLSegment(root.Attachment.Get.ID))
		if fail != nil {
			return fail, true
		}
		if root.Attachment.Get.Output != "" {
			if fail := WriteFileBytes(root.Attachment.Get.Output, data); fail != nil {
				return fail, true
			}
			client.Output.Show(struct {
				ID    string `json:"id"`
				Path  string `json:"path"`
				Bytes int    `json:"bytes"`
			}{ID: root.Attachment.Get.ID, Path: root.Attachment.Get.Output, Bytes: len(data)}, func() string {
				return fmt.Sprintf("saved %d bytes to %s", len(data), root.Attachment.Get.Output)
			})
			return nil, true
		}
		_, _ = client.Output.Out.Write(data)
		return nil, true

	case "motion init", "motion inspect", "motion render":
		return NewFailure(ExitOther, "Motion", "local motion rendering is provided via pkg/motion integration"), true

	default:
		return nil, false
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
