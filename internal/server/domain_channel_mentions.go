package server

import (
	"context"
	"regexp"
	"strings"

	"vibevalley.dev/vibevalley/internal/agent"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
)

// Match @handles in prose, excluding email addresses and sender namespaces such
// as @agent:reviewer. Resolve handles before taking the database write lock.
var userMention = regexp.MustCompile(`(?:^|[\s(（\[【，,：:、。！？])@([a-zA-Z0-9][a-zA-Z0-9._-]+)(:[^\s]+)?`)

func (c *channelService) mentionTargets(ctx context.Context, text string) ([]string, *protocol.ApiError) {
	cleaned := agent.StripMarkdownCodeForMentions(text)
	if c.resolveHandle == nil || !strings.Contains(cleaned, "@") {
		return nil, nil
	}
	seen := make(map[string]bool)
	var targets []string
	for _, m := range userMention.FindAllStringSubmatch(cleaned, -1) {
		handle := strings.ToLower(strings.TrimRight(m[1], "."))
		if m[2] != "" || seen[handle] {
			continue
		}
		seen[handle] = true
		user, err := c.resolveHandle(ctx, handle)
		if err != nil {
			return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		if user != nil {
			targets = append(targets, protocol.ParticipantUser(user.ID).String())
		}
	}
	return targets, nil
}

func (c *channelService) writeMentions(ctx context.Context, tx *store.Tx, id string, targets []string) error {
	for _, target := range targets {
		if err := c.chRepo.InsertMentionInTx(ctx, tx, id, target); err != nil {
			return err
		}
	}
	return nil
}
