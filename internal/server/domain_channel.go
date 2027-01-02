package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/media/storage"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

const localUserParticipant = "user:self"

// channelDeps declares the explicit, immutable dependencies of the Channel service.
type channelDeps struct {
	ChannelRepo   *store.ChannelRepo
	UserRepo      *store.UserRepo
	StorageRepo   *store.StorageRepo
	InboxRepo     *store.InboxRepo
	Storage       storage.Backend
	Clock         kitcore.Clock
	ResolveHandle func(ctx context.Context, raw string) (*store.UserRow, error)
}

// channelService owns collaboration channels, threads, messages, reactions, pins,
// and unread tracking backed by store.ChannelRepo.
type channelService struct {
	mu                  sync.Mutex
	chRepo              *store.ChannelRepo
	userRepo            *store.UserRepo
	storageRepo         *store.StorageRepo
	inboxRepo           *store.InboxRepo
	storage             storage.Backend
	clock               kitcore.Clock
	resolveHandle       func(ctx context.Context, raw string) (*store.UserRow, error)
	onNewMessage         func(ctx context.Context, msg protocol.ChatMessage)
	onChannelEnvChanged  func(ctx context.Context, channelID string)
	onChannelPermChanged func(ctx context.Context, channelID string, mode protocol.SessionPermissionMode)
}

// openChannelService ensures the default "general" channel exists in store.ChannelRepo.
func openChannelService(ctx context.Context, deps channelDeps) *channelService {
	clk := deps.Clock
	if clk == nil {
		clk = kitcore.SystemClock{}
	}
	svc := &channelService{
		chRepo:        deps.ChannelRepo,
		userRepo:      deps.UserRepo,
		storageRepo:   deps.StorageRepo,
		inboxRepo:     deps.InboxRepo,
		storage:       deps.Storage,
		clock:         clk,
		resolveHandle: deps.ResolveHandle,
	}
	now := svc.nowMS()
	defID, _ := svc.chRepo.DefaultID(ctx)
	if defID == nil {
		id := "general"
		_ = svc.chRepo.CreateChannel(ctx, store.NewChannel{
			ID:        id,
			IsDefault: true,
			Name:      "general",
			At:        now,
		})
		defID = &id
	}
	if defID != nil && *defID != "" {
		_ = svc.chRepo.SeedRoomParticipantIfAbsent(ctx, *defID, localUserParticipant, protocol.ActorKindUser, "You", nil, protocol.ChannelReplyPolicyMention, now)
	}
	return svc
}

// ChannelMachine returns the explicit machine ID persisted on channel.machine_id, or "".
func (c *channelService) ChannelMachine(ctx context.Context, channelID string) string {
	if c == nil || c.chRepo == nil || strings.TrimSpace(channelID) == "" {
		return ""
	}
	row, err := c.chRepo.GetChannel(ctx, channelID)
	if err != nil || row == nil || row.MachineID == nil {
		return ""
	}
	return strings.TrimSpace(*row.MachineID)
}

// SetChannelMachine persists or clears (when empty or "local") channel.machine_id.
func (c *channelService) SetChannelMachine(ctx context.Context, channelID, machineID string) error {
	if c == nil || c.chRepo == nil || strings.TrimSpace(channelID) == "" {
		return nil
	}
	clean := strings.TrimSpace(machineID)
	var ptr *string
	if clean != "" && clean != protocol.LocalMachineId {
		ptr = &clean
	}
	return c.chRepo.SetMachine(ctx, channelID, ptr, true)
}

func (c *channelService) nowMS() int64 {
	return c.clock.Now().UnixMilli()
}

// SetOnNewMessage registers an orchestration hook fired after a message is persisted.
func (c *channelService) SetOnNewMessage(fn func(ctx context.Context, msg protocol.ChatMessage)) {
	c.mu.Lock()
	c.onNewMessage = fn
	c.mu.Unlock()
}

// SetOnChannelEnvChanged registers an orchestration hook fired when a channel's linked repo or machine changes.
func (c *channelService) SetOnChannelEnvChanged(fn func(ctx context.Context, channelID string)) {
	c.mu.Lock()
	c.onChannelEnvChanged = fn
	c.mu.Unlock()
}

func (c *channelService) fireChannelEnvChanged(ctx context.Context, channelID string) {
	c.mu.Lock()
	fn := c.onChannelEnvChanged
	c.mu.Unlock()
	if fn != nil {
		fn(ctx, channelID)
	}
}

// SetOnChannelPermChanged registers an orchestration hook fired when a channel's permission mode changes.
func (c *channelService) SetOnChannelPermChanged(fn func(ctx context.Context, channelID string, mode protocol.SessionPermissionMode)) {
	c.mu.Lock()
	c.onChannelPermChanged = fn
	c.mu.Unlock()
}

func (c *channelService) fireChannelPermChanged(ctx context.Context, channelID string, mode protocol.SessionPermissionMode) {
	c.mu.Lock()
	fn := c.onChannelPermChanged
	c.mu.Unlock()
	if fn != nil {
		fn(ctx, channelID, mode)
	}
}

func rowToChannelWithRead(r store.ChannelRow, read *int64) protocol.Channel {
	title := r.ID
	if r.Name != nil && *r.Name != "" {
		title = *r.Name
	}
	cat := "channels"
	if r.Category != nil && *r.Category != "" {
		cat = *r.Category
	}
	notify := r.Notify
	if notify == "" {
		notify = protocol.NotifyAll
	}
	var unread *int64
	if r.LastNumber != nil {
		var rVal int64
		if read != nil {
			rVal = *read
		}
		u := max(*r.LastNumber-rVal, 0)
		unread = &u
	}
	vis := r.Visibility
	if vis == "" {
		vis = protocol.ChannelVisibilityPublic
	}
	return protocol.Channel{
		Id:             r.ID,
		Type:           r.Type,
		Visibility:     &vis,
		Default:        r.IsDefault,
		Parent:         r.ParentID,
		Category:       cat,
		Position:       r.Position,
		Archived:       r.ArchivedAt,
		Notify:         notify,
		Root:           r.RootID,
		RootNumber:     r.RootNumber,
		Name:           r.Name,
		Description:    kitcore.DerefString(r.Description),
		Repo:           r.Repo,
		MachineId:      r.MachineID,
		PermissionMode: r.PermissionMode,
		IssueId:        r.IssueID,
		LastNumber:     r.LastNumber,
		Replies:        r.ReplyCount,
		Read:           read,
		Unread:         unread,
		Title:          title,
		At:             r.CreatedAt,
	}
}

type messageMeta struct {
	Attachments []protocol.Attachment     `json:"attachments,omitempty"`
	ViewContext *protocol.NoteViewContext `json:"viewContext,omitempty"`
}

func bareActorID(senderID string) string {
	for _, pfx := range []string{"user:", "agent:", "bot:", "system:"} {
		if rest, ok := strings.CutPrefix(senderID, pfx); ok {
			return rest
		}
	}
	return senderID
}

func msgRowToChatMessage(r store.MsgRow) protocol.ChatMessage {
	name := r.SenderName
	if name == "" {
		name = r.SenderID
	}
	actorID := bareActorID(r.SenderID)
	var actor protocol.Actor
	switch r.SenderKind {
	case protocol.ActorKindBot:
		actor = protocol.ActorAgent(actorID, protocol.AgentRoleWorker, &name, nil)
	case protocol.ActorKindSystem:
		actor = protocol.ActorSystem(actorID, &name)
	default:
		actor = protocol.ActorUser(actorID, &name)
	}
	var reactions []protocol.Reaction
	if r.Reactions != nil && *r.Reactions != "" {
		_ = json.Unmarshal([]byte(*r.Reactions), &reactions)
	}
	var meta messageMeta
	if r.Meta != nil && json.Unmarshal([]byte(*r.Meta), &meta) != nil {
		meta = messageMeta{}
	}
	return protocol.ChatMessage{
		Id:          r.ID,
		Number:      r.Number,
		Channel:     r.ChannelID,
		From:        r.SenderID,
		Actor:       actor,
		Name:        name,
		Agent:       r.SenderAgent,
		Kind:        r.Kind,
		Text:        r.Body,
		SendKey:     r.SendKey,
		At:          r.CreatedAt,
		Revision:    r.Revision,
		ReplyTo:     r.ReplyNumber,
		Edited:      r.EditedAt,
		Deleted:     r.DeletedAt,
		Pinned:      r.PinnedAt,
		Reactions:   reactions,
		Attachments: meta.Attachments,
		ViewContext: meta.ViewContext,
	}
}

func (c *channelService) findChannel(ctx context.Context, id string) (*store.ChannelRow, error) {
	return c.chRepo.GetChannel(ctx, id)
}

// GetChannelRow returns the raw persisted ChannelRow for L4 orchestration routing.
func (c *channelService) GetChannelRow(ctx context.Context, id string) (*store.ChannelRow, error) {
	return c.chRepo.GetChannel(ctx, id)
}

func normalizeOptionalTrimmed(p *string) *string {
	if p == nil {
		return nil
	}
	t := strings.TrimSpace(*p)
	if t == "" {
		return nil
	}
	return &t
}

// ChannelTitle resolves a channel id to its display title via a single PK lookup.
func (c *channelService) ChannelTitle(ctx context.Context, id string) string {
	row, err := c.chRepo.GetChannel(ctx, id)
	if err == nil && row != nil && row.Name != nil && *row.Name != "" {
		return *row.Name
	}
	return id
}

// DefaultChannelID returns the canonical default channel id ("general" fallback).
func (c *channelService) DefaultChannelID(ctx context.Context) string {
	if id, err := c.chRepo.DefaultID(ctx); err == nil && id != nil && *id != "" {
		return *id
	}
	return "general"
}

// Create makes a new collaboration channel in store.ChannelRepo and returns its id.
func (c *channelService) Create(ctx context.Context, req protocol.ChannelRequest) (string, *protocol.ApiError) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "channel name is required")
	}
	caller := ActorFrom(ctx)
	now := c.nowMS()
	id := xid.Prefixed("ch")
	vis := protocol.ChannelVisibilityPublic
	if req.Visibility != nil && *req.Visibility == protocol.ChannelVisibilityPrivate {
		vis = protocol.ChannelVisibilityPrivate
	}
	participants := []store.ParticipantRow{{
		ChannelID: id, ID: caller.ParticipantString(), Kind: protocol.ActorKindUser, Name: caller.DisplayName, ReplyPolicy: protocol.ChannelReplyPolicyMention, JoinedAt: now,
	}}
	autoAssigned := false
	for _, m := range req.Members {
		if pid, kind, mName, apiErr := c.resolveParticipantInput(ctx, m); apiErr == nil {
			var botPtr *string
			policy := protocol.ChannelReplyPolicyMention
			if kind == protocol.ActorKindBot {
				botID := bareActorID(pid)
				if strings.EqualFold(botID, "orchestrator") || botID == "" {
					continue
				}
				botPtr = &botID
				if !autoAssigned {
					policy = protocol.ChannelReplyPolicyAuto
					autoAssigned = true
				}
			}
			participants = append(participants, store.ParticipantRow{
				ChannelID: id, ID: pid, Kind: kind, Name: mName, BotID: botPtr, ReplyPolicy: policy, JoinedAt: now,
			})
		}
	}
	if err := c.chRepo.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *store.Tx) error {
		if err := c.chRepo.CreateChannelInTx(ctx, tx, store.NewChannel{
			ID:          id,
			IsDefault:   false,
			Name:        name,
			Description: req.Description,
			Repo:        normalizeOptionalTrimmed(req.Repo),
			Visibility:  vis,
			At:          now,
		}); err != nil {
			return err
		}
		for _, p := range participants {
			_ = c.chRepo.UpsertParticipantInTx(ctx, tx, p)
		}
		return nil
	}); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return id, nil
}

func (c *channelService) prepareChannelMemberSync(ctx context.Context, channelID string, members []string, existingParts []store.ParticipantRow) (map[string]bool, []store.ParticipantRow) {
	existingPolicy := make(map[string]protocol.ChannelReplyPolicy)
	hasAuto := false
	for _, pt := range existingParts {
		if pt.ChannelID == channelID && pt.LeftAt == nil && pt.Kind == protocol.ActorKindBot {
			existingPolicy[pt.ID] = pt.ReplyPolicy
			if pt.ReplyPolicy == protocol.ChannelReplyPolicyAuto {
				hasAuto = true
			}
		}
	}
	now := c.nowMS()
	desiredMembers := make(map[string]bool, len(members))
	var upserts []store.ParticipantRow
	for _, m := range members {
		pid, kind, mName, apiErr := c.resolveParticipantInput(ctx, m)
		if apiErr != nil {
			continue
		}
		var botPtr *string
		policy := protocol.ChannelReplyPolicyMention
		if kind == protocol.ActorKindBot {
			botID := bareActorID(pid)
			if strings.EqualFold(botID, "orchestrator") || botID == "" {
				continue
			}
			botPtr = &botID
			if prevPol, ok := existingPolicy[pid]; ok {
				policy = prevPol
			} else if !hasAuto {
				policy = protocol.ChannelReplyPolicyAuto
				hasAuto = true
			}
		}
		desiredMembers[pid] = true
		upserts = append(upserts, store.ParticipantRow{
			ChannelID: channelID, ID: pid, Kind: kind, Name: mName, BotID: botPtr, ReplyPolicy: policy, JoinedAt: now,
		})
	}
	return desiredMembers, upserts
}

// Update modifies channel metadata in store.ChannelRepo.
func (c *channelService) Update(ctx context.Context, req protocol.ChannelUpdateInput) *protocol.ApiError {
	existing, apiErr := c.requireChannelAccess(ctx, req.Id)
	if apiErr != nil {
		return apiErr
	}
	repoChanged := false
	machineChanged := false
	var memberSyncUpserts []store.ParticipantRow
	var desiredMembers map[string]bool
	var existingParts []store.ParticipantRow
	syncMembers := req.Members != nil && existing.Type == protocol.ChannelTypeChannel
	if parts, pErr := c.chRepo.Participants(ctx); pErr == nil {
		existingParts = parts
	}
	if syncMembers {
		desiredMembers, memberSyncUpserts = c.prepareChannelMemberSync(ctx, req.Id, *req.Members, existingParts)
	}
	var dirtyMask protocol.SliceMask
	var dirtyStamps []protocol.DomainStampKind
	if syncMembers {
		dirtyMask = protocol.SliceMaskCollab
		dirtyStamps = []protocol.DomainStampKind{protocol.StampChannels}
	}
	if err := c.chRepo.WriteTx(ctx, dirtyMask, dirtyStamps, func(tx *store.Tx) error {
		if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
			n := strings.TrimSpace(*req.Name)
			if err := c.chRepo.RenameChannelInTx(ctx, tx, req.Id, &n); err != nil {
				return err
			}
		}
		if req.Description != nil || req.Repo != nil {
			desc := existing.Description
			if req.Description != nil {
				desc = req.Description
			}
			repo := existing.Repo
			if req.Repo != nil {
				repo = normalizeOptionalTrimmed(req.Repo)
			}
			repoChanged = req.Repo != nil && kitcore.DerefString(repo) != kitcore.DerefString(existing.Repo)
			if err := c.chRepo.UpdateChannelInTx(ctx, tx, req.Id, desc, repo); err != nil {
				return err
			}
		}
		if req.Visibility != nil {
			if err := c.chRepo.SetVisibilityInTx(ctx, tx, req.Id, *req.Visibility); err != nil {
				return err
			}
		}
		if syncMembers {
			now := c.nowMS()
			for _, p := range memberSyncUpserts {
				_ = c.chRepo.UpsertParticipantInTx(ctx, tx, p)
			}
			for _, pt := range existingParts {
				if pt.ChannelID != req.Id || pt.LeftAt != nil || pt.Kind != protocol.ActorKindBot {
					continue
				}
				if !desiredMembers[pt.ID] {
					left := now
					pt.LeftAt = &left
					_ = c.chRepo.UpsertParticipantInTx(ctx, tx, pt)
				}
			}
		}
		if req.MachineId != nil {
			prevMachine := kitcore.DerefString(existing.MachineID)
			nextMachine := strings.TrimSpace(*req.MachineId)
			if nextMachine == protocol.LocalMachineId {
				nextMachine = ""
			}
			machineChanged = prevMachine != nextMachine
			var machPtr *string
			if nextMachine != "" {
				machPtr = &nextMachine
			}
			if err := c.chRepo.SetMachineInTx(ctx, tx, req.Id, machPtr); err != nil {
				return err
			}
		}
		if req.Category != nil {
			if err := c.chRepo.SetCategoryInTx(ctx, tx, req.Id, req.Category); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if req.PermissionMode != nil {
		if err := c.chRepo.SetPermissionMode(ctx, req.Id, req.PermissionMode); err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		if *req.PermissionMode != "" {
			c.fireChannelPermChanged(ctx, req.Id, *req.PermissionMode)
		}
	}
	if repoChanged || machineChanged {
		c.fireChannelEnvChanged(ctx, req.Id)
	}
	return nil
}

// Resolve only uploaded objects, in request order. Keep storage I/O outside
// the SQLite write transaction, including when the backend is remote.
func (c *channelService) messageMeta(ctx context.Context, req protocol.SayRequest) (*string, *protocol.ApiError) {
	meta := messageMeta{ViewContext: req.ViewContext}
	if req.Attachments != nil && len(*req.Attachments) > 0 {
		ids := *req.Attachments
		for _, id := range ids {
			if len(id) != sha256.Size*2 {
				return nil, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid attachment ID")
			}
			if _, err := hex.DecodeString(id); err != nil {
				return nil, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid attachment ID")
			}
		}
		if c.storageRepo == nil || c.storage == nil {
			return nil, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "attachment storage unavailable")
		}
		uploaded, err := c.storageRepo.FindAttachmentsMap(ctx, ids)
		if err != nil {
			return nil, protocol.NewApiError(protocol.BizCodeInternalError, "could not resolve attachments")
		}
		for _, id := range ids {
			a, ok := uploaded[id]
			if !ok {
				return nil, protocol.NewApiError(protocol.BizCodeNotFound, "attachment not found")
			}
			obj, found, err := c.storage.Head(ctx, storage.AttachmentKey(a.Id))
			if err != nil {
				return nil, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "could not check attachment")
			}
			if !found || obj.Size != a.Size {
				return nil, protocol.NewApiError(protocol.BizCodeNotFound, "attachment content unavailable")
			}
			meta.Attachments = append(meta.Attachments, a)
		}
	}
	if len(meta.Attachments) == 0 && meta.ViewContext == nil {
		return nil, nil
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid message metadata")
	}
	return new(string(raw)), nil
}

// Send appends a new message into a channel via store.ChannelRepo.
// Sender identity is derived strictly from ActorFrom(ctx) (ignoring client-supplied From fields).
func (c *channelService) Send(ctx context.Context, req protocol.SayRequest) (protocol.ChatMessage, *protocol.ApiError) {
	caller := ActorFrom(ctx)
	sender := caller.ParticipantString()
	senderKind := protocol.ActorKindUser
	senderName := caller.DisplayName
	var senderAgent *string
	if aid := strings.TrimSpace(caller.AgentID); aid != "" {
		sender = protocol.ParticipantAgent(aid).String()
		senderKind = protocol.ActorKindBot
		senderName = aid
		if req.FromName != nil && strings.TrimSpace(*req.FromName) != "" {
			senderName = strings.TrimSpace(*req.FromName)
		}
		aidCopy := aid
		senderAgent = &aidCopy
	}
	return c.sendAs(ctx, req, sender, senderKind, senderName, senderAgent)
}

func (c *channelService) sendAs(
	ctx context.Context,
	req protocol.SayRequest,
	sender string,
	senderKind protocol.ActorKind,
	senderName string,
	senderAgent *string,
) (protocol.ChatMessage, *protocol.ApiError) {
	if _, apiErr := c.requireChannelAccess(ctx, req.Id); apiErr != nil {
		return protocol.ChatMessage{}, apiErr
	}
	text := strings.TrimSpace(req.Text)
	hasAttachments := req.Attachments != nil && len(*req.Attachments) > 0
	if text == "" && !hasAttachments {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "message text is required")
	}
	meta, apiErr := c.messageMeta(ctx, req)
	if apiErr != nil {
		return protocol.ChatMessage{}, apiErr
	}
	now := c.nowMS()
	if senderName == "" {
		senderName = sender
	}
	msgID := xid.Prefixed("msg")
	targets, apiErr := c.mentionTargets(ctx, text)
	if apiErr != nil {
		return protocol.ChatMessage{}, apiErr
	}
	var dedupMsg *store.MsgRow
	if err := c.chRepo.WriteTx(ctx, 0, nil, func(tx *store.Tx) error {
		var sendKeyPtr *string
		if req.SendKey != nil {
			if sk := strings.TrimSpace(*req.SendKey); sk != "" {
				sendKeyPtr = &sk
				if existingMsg, err := c.chRepo.MessageBySendKeyInTx(ctx, tx, sender, sk); err == nil && existingMsg != nil {
					dedupMsg = existingMsg
					return nil
				}
			}
		}
		rev, err := c.chRepo.BumpRevisionInTx(ctx, tx, req.Id)
		if err != nil {
			return err
		}
		num, err := c.chRepo.InsertMessageInTx(ctx, tx, store.NewMessage{
			ID:          msgID,
			ChannelID:   req.Id,
			Sender:      sender,
			SenderKind:  senderKind,
			SenderName:  senderName,
			SenderAgent: senderAgent,
			Kind:        protocol.MessageKindChat,
			Body:        text,
			Meta:        meta,
			SendKey:     sendKeyPtr,
			At:          now,
			Revision:    rev,
			ReplyNumber: req.ReplyTo,
		})
		if err != nil {
			return err
		}
		if err := c.chRepo.TouchChannelInTx(ctx, tx, req.Id, num); err != nil {
			return err
		}
		if err := c.writeMentions(ctx, tx, msgID, targets); err != nil {
			return err
		}
		if c.inboxRepo != nil {
			for _, target := range targets {
				if target == sender || !strings.HasPrefix(target, "user:") {
					continue
				}
				uid := strings.TrimPrefix(target, "user:")
				midCopy := msgID
				_, _ = c.inboxRepo.EnqueueInTx(ctx, tx, store.NewInboxItem{
					IdempotencyKey: "mention:" + msgID + ":" + uid,
					RecipientKind:  store.InboxRecipientUser,
					RecipientID:    uid,
					Kind:           store.InboxEntryMention,
					SubjectKind:    store.InboxSubjectChannel,
					SubjectID:      req.Id,
					TriggerID:      &midCopy,
					SenderKind:     senderKind,
					SenderID:       bareActorID(sender),
					SenderName:     senderName,
					Title:          senderName,
					Body:           text,
					CreatedAt:      now,
				})
			}
		}
		if senderKind == protocol.ActorKindUser {
			_ = c.chRepo.SetReadCursorInTx(ctx, tx, sender, req.Id, num, now)
		}
		return nil
	}); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if dedupMsg != nil {
		return msgRowToChatMessage(*dedupMsg), nil
	}
	row, _ := c.chRepo.MessageByID(ctx, msgID)
	var msg protocol.ChatMessage
	if row != nil {
		msg = msgRowToChatMessage(*row)
	}
	c.mu.Lock()
	cb := c.onNewMessage
	c.mu.Unlock()
	if cb != nil {
		cb(ctx, msg)
	}
	return msg, nil
}

// MessageList lists messages in a channel in ascending number order.
// When neither Before nor After is set, returns the latest `limit` messages.
func (c *channelService) MessageList(ctx context.Context, req protocol.ChannelMessageListInput) ([]protocol.ChatMessage, *protocol.ApiError) {
	if _, apiErr := c.requireChannelAccess(ctx, req.Id); apiErr != nil {
		return nil, apiErr
	}
	var err error
	limit := 200
	if req.Limit != nil && *req.Limit > 0 {
		limit = int(*req.Limit)
	}
	var rows []store.MsgRow
	switch {
	case req.After != nil:
		rows, err = c.chRepo.MessagesAfter(ctx, req.Id, *req.After, limit)
	case req.Before != nil:
		rows, err = c.chRepo.MessagesBefore(ctx, req.Id, *req.Before, limit)
		slices.Reverse(rows)
	default:
		rows, err = c.chRepo.MessagesBefore(ctx, req.Id, math.MaxInt64, limit)
		slices.Reverse(rows)
	}
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	out := make([]protocol.ChatMessage, 0, len(rows))
	for _, r := range rows {
		out = append(out, msgRowToChatMessage(r))
	}
	return out, nil
}

func (c *channelService) requireMessageAccess(ctx context.Context, id string) (*store.MsgRow, *protocol.ApiError) {
	row, err := c.chRepo.MessageByID(ctx, id)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return nil, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	if _, apiErr := c.requireChannelAccess(ctx, row.ChannelID); apiErr != nil {
		return nil, apiErr
	}
	return row, nil
}

// MessageUpdate edits a message's text in store.ChannelRepo.
func (c *channelService) MessageUpdate(ctx context.Context, req protocol.MessageEdit) (protocol.ChatMessage, *protocol.ApiError) {
	row, apiErr := c.requireMessageAccess(ctx, req.Id)
	if apiErr != nil {
		return protocol.ChatMessage{}, apiErr
	}
	if caller := ActorFrom(ctx); caller.IsTeam && row.SenderID != caller.ParticipantString() {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeForbidden, "cannot edit another sender's message")
	}
	targets, apiErr := c.mentionTargets(ctx, req.Text)
	if apiErr != nil {
		return protocol.ChatMessage{}, apiErr
	}
	if err := c.chRepo.WriteTx(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *store.Tx) error {
		rev, _ := c.chRepo.BumpRevisionInTx(ctx, tx, row.ChannelID)
		if err := c.chRepo.EditMessageInTx(ctx, tx, req.Id, req.Text, c.nowMS(), rev); err != nil {
			return err
		}
		if err := c.chRepo.DeleteMentionsForMessageInTx(ctx, tx, req.Id); err != nil {
			return err
		}
		return c.writeMentions(ctx, tx, req.Id, targets)
	}); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	updated, _ := c.chRepo.MessageByID(ctx, req.Id)
	if updated == nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	return msgRowToChatMessage(*updated), nil
}

// MessageDelete soft-deletes a message preserving its sequence number.
func (c *channelService) MessageDelete(ctx context.Context, id string) *protocol.ApiError {
	row, apiErr := c.requireMessageAccess(ctx, id)
	if apiErr != nil {
		return apiErr
	}
	if caller := ActorFrom(ctx); caller.IsTeam && !caller.Role.IsAdmin() && row.SenderID != caller.ParticipantString() {
		return protocol.NewApiError(protocol.BizCodeForbidden, "cannot delete another sender's message")
	}
	now := c.nowMS()
	if err := c.chRepo.WriteTx(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *store.Tx) error {
		rev, _ := c.chRepo.BumpRevisionInTx(ctx, tx, row.ChannelID)
		if err := c.chRepo.DeleteMessageInTx(ctx, tx, id, now, rev); err != nil {
			return err
		}
		if c.inboxRepo != nil {
			if err := c.inboxRepo.CancelPendingByTriggerInTx(ctx, tx, id, now); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return nil
}

// MessageSearch searches messages via store.ChannelRepo (FTS5/SQL).
func (c *channelService) MessageSearch(ctx context.Context, req protocol.MessageSearch) []protocol.MessageHit {
	q := strings.TrimSpace(req.Text)
	if q == "" {
		return []protocol.MessageHit{}
	}
	rows, err := c.chRepo.SearchMessages(ctx, store.SearchParams{
		Text:    q,
		Channel: kitcore.DerefString(req.Channel),
		Before:  math.MaxInt64,
		N:       50,
	})
	if err != nil {
		return []protocol.MessageHit{}
	}
	visible := make(map[string]struct{})
	for _, ch := range c.List(ctx) {
		visible[ch.Id] = struct{}{}
	}
	out := make([]protocol.MessageHit, 0, len(rows))
	for _, pr := range rows {
		if _, ok := visible[pr.Row.ChannelID]; !ok {
			continue
		}
		msg := msgRowToChatMessage(pr.Row)
		out = append(out, protocol.MessageHit{
			Message: msg,
			Channel: msg.Channel,
			Address: fmt.Sprintf("#%s/%d", msg.Channel, msg.Number),
		})
	}
	return out
}

// Delete removes a non-default channel.
func (c *channelService) Delete(ctx context.Context, id string) *protocol.ApiError {
	existing, apiErr := c.requireChannelAccess(ctx, id)
	if apiErr != nil {
		return apiErr
	}
	if existing.IsDefault {
		return protocol.NewApiError(protocol.BizCodeChannelRefused, "cannot delete default channel")
	}
	if err := c.chRepo.WriteTx(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *store.Tx) error {
		return c.chRepo.DeleteChannelInTx(ctx, tx, id)
	}); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return nil
}

// PreviewDelete previews channel deletion.
func (c *channelService) PreviewDelete(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	existing, apiErr := c.requireChannelAccess(ctx, id)
	if apiErr != nil {
		return protocol.Preview{}, apiErr
	}
	if existing.IsDefault {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeChannelRefused, "cannot delete default channel")
	}
	return protocol.Preview{Does: []string{fmt.Sprintf("Delete channel %q", id)}}, nil
}
