package core

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func isHumanParticipant(raw string) bool {
	p, ok := protocol.ParseParticipantId(raw)
	return ok && p.IsHuman()
}

func participantRawID(raw string) string {
	if _, id, ok := strings.Cut(raw, ":"); ok {
		return id
	}
	return raw
}

// ReactionReceipt is a lightweight reaction entry needed for receipt deduplication.
type ReactionReceipt struct {
	Emoji string
	By    []string
}

// MessageReceipts is a lightweight message receipt slice needed by LatestHandedByMessage.
type MessageReceipts struct {
	Id        string
	Reactions []ReactionReceipt
}

// StopSession is a lightweight session slice needed by ActiveChannelStopTarget.
type StopSession struct {
	Id       string
	Role     *string
	Profile  *string
	Channel  *string
	FreeUser bool
	Working  bool
}

// StopChannel is a lightweight channel slice needed by ActiveChannelStopTarget.
type StopChannel struct {
	Id   string
	Kind string
	Peer *string
}

// PickedMention maps a picked display mention back to its canonical wire token (`@名字` -> `@agent:id`).
type PickedMention struct {
	Shown string
	Token string
}

// ComposerTrigger represents an active `@name` or `#ref` trigger before a UTF-16 caret offset.
type ComposerTrigger struct {
	Start uint32
	Query string
}

// LinkedChatMessage is one extracted internal `/chat/...?m=N` message link.
type LinkedChatMessage struct {
	Channel string
	Number  uint32
}

// HandedReceiptGroup pairs a message ID with automated participants whose latest 👀 receipt landed on it.
type HandedReceiptGroup struct {
	MessageId    string
	Participants []string
}

func runeUTF16Len(r rune) int {
	n := utf16.RuneLen(r)
	if n < 0 {
		return 1
	}
	return n
}

func strUTF16Len(s string) int {
	total := 0
	for _, r := range s {
		total += runeUTF16Len(r)
	}
	return total
}

func utf16ToByte(s string, utf16Offset int) int {
	acc := 0
	for byteIdx, r := range s {
		if acc >= utf16Offset {
			return byteIdx
		}
		acc += runeUTF16Len(r)
	}
	return len(s)
}

func byteToUTF16(s string, byteIdx int) int {
	if byteIdx > len(s) {
		byteIdx = len(s)
	}
	return strUTF16Len(s[:byteIdx])
}

func isASCIIPunct(r rune) bool {
	return (r >= '!' && r <= '/') ||
		(r >= ':' && r <= '@') ||
		(r >= '[' && r <= '`') ||
		(r >= '{' && r <= '~')
}

func isUnicodeMentionPunct(r rune) bool {
	switch r {
	case '，', '。', '、', '；', '：', '！', '？', '（', '）', '【', '】', '「', '」', '『', '』', '《', '》', '—', '…', '·':
		return true
	default:
		return r >= '\u2018' && r <= '\u201F'
	}
}

func isMentionBoundary(r rune) bool {
	return unicode.IsSpace(r) || isASCIIPunct(r) || isUnicodeMentionPunct(r)
}

// SpelledOut replaces each picked `@名字` in text (when followed by whitespace, punctuation,
// or end) with its canonical token.
func SpelledOut(text string, picked []PickedMention) string {
	out := text
	for _, p := range picked {
		if p.Shown == "" {
			continue
		}
		from := 0
		for from <= len(out)-len(p.Shown) {
			rel := strings.Index(out[from:], p.Shown)
			if rel < 0 {
				break
			}
			at := from + rel
			afterIdx := at + len(p.Shown)
			afterOK := true
			if afterIdx < len(out) {
				nextRune, _ := utf8.DecodeRuneInString(out[afterIdx:])
				afterOK = isMentionBoundary(nextRune)
			}
			if afterOK {
				out = out[:at] + p.Token + out[afterIdx:]
				break
			}
			_, step := utf8.DecodeRuneInString(out[at:])
			if step <= 0 {
				step = 1
			}
			from = at + step
		}
	}
	return out
}

func isLatinLetter(r rune) bool {
	if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
		return true
	}
	return (r >= 0x00C0 && r <= 0x00D6) ||
		(r >= 0x00D8 && r <= 0x00F6) ||
		(r >= 0x00F8 && r <= 0x024F) ||
		(r >= 0x1E00 && r <= 0x1EFF)
}

// TypedMentionTrigger detects an active `@query` mention before UTF-16 caret
// (not preceded by a Latin letter, digit, `_`, or `@`).
func TypedMentionTrigger(text string, caretUTF16 int32) *ComposerTrigger {
	total := strUTF16Len(text)
	if caretUTF16 < 0 || int(caretUTF16) > total {
		return nil
	}
	head := text[:utf16ToByte(text, int(caretUTF16))]
	atByte := strings.LastIndexByte(head, '@')
	if atByte < 0 {
		return nil
	}
	query := head[atByte+1:]
	for _, r := range query {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_' {
			return nil
		}
	}
	if atByte > 0 {
		prev, _ := utf8.DecodeLastRuneInString(head[:atByte])
		if isLatinLetter(prev) || unicode.IsNumber(prev) || prev == '_' || prev == '@' {
			return nil
		}
	}
	return &ComposerTrigger{
		Start: uint32(byteToUTF16(text, atByte)),
		Query: query,
	}
}

// TypedHashRefTrigger detects an active `#query` reference before UTF-16 caret
// (not preceded by a letter, digit, `_`, `#`, or `&`).
func TypedHashRefTrigger(text string, caretUTF16 int32) *ComposerTrigger {
	total := strUTF16Len(text)
	if caretUTF16 < 0 || int(caretUTF16) > total {
		return nil
	}
	head := text[:utf16ToByte(text, int(caretUTF16))]
	hashByte := strings.LastIndexByte(head, '#')
	if hashByte < 0 {
		return nil
	}
	query := head[hashByte+1:]
	for _, r := range query {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_' && r != '-' {
			return nil
		}
	}
	if hashByte > 0 {
		prev, _ := utf8.DecodeLastRuneInString(head[:hashByte])
		if unicode.IsLetter(prev) || unicode.IsNumber(prev) || prev == '_' || prev == '#' || prev == '&' {
			return nil
		}
	}
	return &ComposerTrigger{
		Start: uint32(byteToUTF16(text, hashByte)),
		Query: query,
	}
}

func isUUID36(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		if !((b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || b == '-') {
			return false
		}
	}
	return true
}

func isChatLinkPrefixRune(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case '(', '[', '「', '『', '"', '\'', '`':
		return true
	default:
		return false
	}
}

func hasValidRelativePrefix(prefix string) bool {
	if prefix == "" {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(prefix)
	return isChatLinkPrefixRune(r)
}

// ExtractLinkedMessages extracts up to 3 distinct internal `/chat[/<uuid>]?m=<N>` message links from text.
func ExtractLinkedMessages(text string, validChannelIds []string, defaultChannelId *string, host string) []LinkedChatMessage {
	valid := make(map[string]struct{}, len(validChannelIds))
	for _, id := range validChannelIds {
		valid[id] = struct{}{}
	}
	out := make([]LinkedChatMessage, 0)
	searchFrom := 0
	for searchFrom < len(text) && len(out) < 3 {
		rel := strings.Index(text[searchFrom:], "/chat")
		if rel < 0 {
			break
		}
		chatPos := searchFrom + rel
		searchFrom = chatPos + 5

		var linkHost *string
		prefix := text[:chatPos]
		httpPos := strings.LastIndex(prefix, "http://")
		httpsPos := strings.LastIndex(prefix, "https://")
		schemePos := max(httpPos, httpsPos)
		validPrefix := false
		if schemePos >= 0 {
			afterScheme := prefix[schemePos+7:]
			if strings.HasPrefix(prefix[schemePos:], "https://") {
				afterScheme = prefix[schemePos+8:]
			}
			hasWS := strings.IndexFunc(afterScheme, unicode.IsSpace) >= 0
			if afterScheme != "" && !strings.Contains(afterScheme, "/") && !hasWS {
				h := afterScheme
				linkHost = &h
				validPrefix = true
			} else {
				validPrefix = hasValidRelativePrefix(prefix)
			}
		} else {
			validPrefix = hasValidRelativePrefix(prefix)
		}
		if !validPrefix {
			continue
		}

		tail := text[chatPos+5:]
		var chanIDOpt *string
		afterChan := tail
		if rest, ok := strings.CutPrefix(tail, "/"); ok {
			if len(rest) >= 36 && isUUID36(rest[:36]) {
				cid := rest[:36]
				chanIDOpt = &cid
				afterChan = rest[36:]
			} else {
				continue
			}
		}
		afterQ, ok := strings.CutPrefix(afterChan, "?m=")
		if !ok {
			continue
		}
		digitsLen := 0
		for digitsLen < len(afterQ) && afterQ[digitsLen] >= '0' && afterQ[digitsLen] <= '9' {
			digitsLen++
		}
		if digitsLen == 0 {
			continue
		}
		parsedNum, err := strconv.ParseUint(afterQ[:digitsLen], 10, 32)
		if err != nil {
			continue
		}
		number := uint32(parsedNum)

		var resolvedChannel *string
		if chanIDOpt != nil {
			if _, ok := valid[*chanIDOpt]; ok {
				resolvedChannel = chanIDOpt
			}
		} else if linkHost == nil || *linkHost == host {
			resolvedChannel = defaultChannelId
		}
		if resolvedChannel == nil {
			continue
		}
		dup := false
		for _, existing := range out {
			if existing.Channel == *resolvedChannel && existing.Number == number {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, LinkedChatMessage{
				Channel: *resolvedChannel,
				Number:  number,
			})
		}
	}
	return out
}

// LatestHandedByMessage maps each message ID to automated non-human participants
// whose latest 👀 receipt landed on that message.
func LatestHandedByMessage(messages []MessageReceipts) []HandedReceiptGroup {
	latestByParticipant := make(map[string]string)
	var participantOrder []string
	for _, m := range messages {
		for _, r := range m.Reactions {
			if r.Emoji != "👀" {
				continue
			}
			for _, participant := range r.By {
				if !isHumanParticipant(participant) {
					if _, exists := latestByParticipant[participant]; !exists {
						participantOrder = append(participantOrder, participant)
					}
					latestByParticipant[participant] = m.Id
				}
			}
		}
	}
	byMsg := make(map[string][]string)
	var msgOrder []string
	for _, participant := range participantOrder {
		msgID, ok := latestByParticipant[participant]
		if !ok {
			continue
		}
		if _, exists := byMsg[msgID]; !exists {
			msgOrder = append(msgOrder, msgID)
		}
		byMsg[msgID] = append(byMsg[msgID], participant)
	}
	out := make([]HandedReceiptGroup, 0, len(msgOrder))
	for _, msgID := range msgOrder {
		out = append(out, HandedReceiptGroup{
			MessageId:    msgID,
			Participants: byMsg[msgID],
		})
	}
	return out
}

func strPtrEq(p *string, want string) bool {
	return p != nil && *p == want
}

// ActiveChannelStopTarget resolves the active running session ID inside channel
// (worker or channel-scoped orchestrator), never crossing channels.
func ActiveChannelStopTarget(sessions []StopSession, channel *StopChannel, orchestrator string) *string {
	if len(sessions) == 0 {
		return nil
	}
	activeOrch := func(agentID string) *string {
		for i := range sessions {
			s := &sessions[i]
			if !strPtrEq(s.Role, "orchestrator") || !s.Working {
				continue
			}
			if !strPtrEq(s.Profile, agentID) && s.Id != agentID {
				continue
			}
			if channel == nil || s.Channel == nil || *s.Channel == channel.Id {
				id := s.Id
				return &id
			}
		}
		return nil
	}

	if channel != nil && channel.Kind == "direct" && channel.Peer != nil {
		peer := participantRawID(*channel.Peer)
		for i := range sessions {
			s := &sessions[i]
			if strPtrEq(s.Role, "worker") && !s.FreeUser && s.Working &&
				(s.Id == peer || strPtrEq(s.Profile, peer) || strPtrEq(s.Channel, channel.Id)) {
				id := s.Id
				return &id
			}
		}
		return activeOrch(peer)
	}
	if channel != nil {
		for i := range sessions {
			s := &sessions[i]
			if strPtrEq(s.Role, "worker") && !s.FreeUser && s.Working && strPtrEq(s.Channel, channel.Id) {
				id := s.Id
				return &id
			}
		}
	}
	return activeOrch(orchestrator)
}
