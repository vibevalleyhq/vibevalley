package core

import (
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type LinkInvariantErrorKind int

const (
	LinkErrEmptyId LinkInvariantErrorKind = iota
	LinkErrSelfLink
	LinkErrInvalidDirection
	LinkErrAgentRequiresReason
	LinkErrAgentCannotBindSystemSlot
	LinkErrHardBlockerForbidden
)

type LinkInvariantError struct {
	Kind     LinkInvariantErrorKind
	Side     string
	Entity   protocol.EntityKind
	Id       string
	Source   protocol.EntityKind
	Relation protocol.RelationKind
	Target   protocol.EntityKind
	RawKind  string
}

func (e *LinkInvariantError) Error() string {
	switch e.Kind {
	case LinkErrEmptyId:
		return fmt.Sprintf("%s %s id must not be empty", e.Side, e.Entity)
	case LinkErrSelfLink:
		return fmt.Sprintf("entity cannot link to itself (%s:%s)", e.Entity, e.Id)
	case LinkErrInvalidDirection:
		return fmt.Sprintf("invalid relation direction %s --[%s]--> %s", e.Source, e.Relation, e.Target)
	case LinkErrAgentRequiresReason:
		return fmt.Sprintf("agent-discovered %s link requires a non-empty reason", e.Relation)
	case LinkErrAgentCannotBindSystemSlot:
		return fmt.Sprintf("agent discovery cannot bind internal slot relation %s", e.Relation)
	case LinkErrHardBlockerForbidden:
		return fmt.Sprintf("agent discovery cannot infer hard blocker relation `%s`", e.RawKind)
	default:
		return "link invariant error"
	}
}

type CanonicalLink struct {
	Source    protocol.EntityRef
	Kind      protocol.RelationKind
	Target    protocol.EntityRef
	Origin    protocol.LinkOrigin
	Reason    *string
	CreatedBy string
	CreatedAt int64
}

func NormalizeEntityPair(a, b protocol.EntityRef) (protocol.EntityRef, protocol.EntityRef) {
	ka, ia := string(a.Kind), a.ID
	kb, ib := string(b.Kind), b.ID
	if ka < kb || (ka == kb && ia <= ib) {
		return a, b
	}
	return b, a
}

func RejectHardBlockerRelationName(rawKind string) error {
	norm := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(rawKind)), "-", "_")
	switch norm {
	case "blocked_by", "blockedby", "blocks", "blocker", "parent", "child":
		return &LinkInvariantError{Kind: LinkErrHardBlockerForbidden, RawKind: strings.TrimSpace(rawKind)}
	}
	return nil
}

func cleanEntityRef(r protocol.EntityRef, side string) (protocol.EntityRef, error) {
	trimmed := strings.TrimSpace(r.ID)
	if trimmed == "" {
		return protocol.EntityRef{}, &LinkInvariantError{Kind: LinkErrEmptyId, Side: side, Entity: r.Kind}
	}
	return protocol.EntityRef{Kind: r.Kind, ID: trimmed}, nil
}

func validateLinkDirection(source protocol.EntityKind, kind protocol.RelationKind, target protocol.EntityKind) error {
	ok := false
	switch kind {
	case protocol.RelationKindPrimaryThread:
		ok = source == protocol.EntityKindIssue && target == protocol.EntityKindChannel
	case protocol.RelationKindDiscusses:
		ok = source == protocol.EntityKindChannel && target == protocol.EntityKindIssue
	case protocol.RelationKindMentions:
		ok = source == protocol.EntityKindMessage
	case protocol.RelationKindPrimaryProject, protocol.RelationKindInProject:
		ok = (source == protocol.EntityKindIssue || source == protocol.EntityKindChannel || source == protocol.EntityKindNote) && target == protocol.EntityKindProject
	case protocol.RelationKindDuplicate:
		ok = source == protocol.EntityKindIssue && target == protocol.EntityKindIssue
	case protocol.RelationKindRelated:
		ok = true
	case protocol.RelationKindLink, protocol.RelationKindEmbed:
		ok = source == protocol.EntityKindNote || source == protocol.EntityKindIssue || source == protocol.EntityKindChannel || source == protocol.EntityKindMessage
	}
	if !ok {
		return &LinkInvariantError{Kind: LinkErrInvalidDirection, Source: source, Relation: kind, Target: target}
	}
	return nil
}

func CanonicalLinkFromWire(source protocol.EntityRef, kind protocol.RelationKind, target protocol.EntityRef, origin protocol.LinkOrigin, reason *string, createdBy string, createdAt int64) (CanonicalLink, error) {
	src, err := cleanEntityRef(source, "source")
	if err != nil {
		return CanonicalLink{}, err
	}
	dst, err := cleanEntityRef(target, "target")
	if err != nil {
		return CanonicalLink{}, err
	}
	if src.Kind == dst.Kind && src.ID == dst.ID {
		return CanonicalLink{}, &LinkInvariantError{Kind: LinkErrSelfLink, Entity: src.Kind, Id: src.ID}
	}
	if err := validateLinkDirection(src.Kind, kind, dst.Kind); err != nil {
		return CanonicalLink{}, err
	}
	if kind.IsSymmetric() {
		src, dst = NormalizeEntityPair(src, dst)
	}
	var cleanedReason *string
	if reason != nil {
		if t := strings.TrimSpace(*reason); t != "" {
			cleanedReason = &t
		}
	}
	if origin == protocol.LinkOriginAgent {
		if kind.IsSystemSlot() {
			return CanonicalLink{}, &LinkInvariantError{Kind: LinkErrAgentCannotBindSystemSlot, Relation: kind}
		}
		if cleanedReason == nil {
			return CanonicalLink{}, &LinkInvariantError{Kind: LinkErrAgentRequiresReason, Relation: kind}
		}
	}
	return CanonicalLink{
		Source:    src,
		Kind:      kind,
		Target:    dst,
		Origin:    origin,
		Reason:    cleanedReason,
		CreatedBy: createdBy,
		CreatedAt: createdAt,
	}, nil
}

func CanonicalLinkPrimaryThread(issueId, channelId, createdBy string, createdAt int64) (CanonicalLink, error) {
	return CanonicalLinkFromWire(
		protocol.EntityRef{Kind: protocol.EntityKindIssue, ID: issueId},
		protocol.RelationKindPrimaryThread,
		protocol.EntityRef{Kind: protocol.EntityKindChannel, ID: channelId},
		protocol.LinkOriginExplicit, nil, createdBy, createdAt,
	)
}

func CanonicalLinkDiscusses(channelId, issueId string, origin protocol.LinkOrigin, reason *string, createdBy string, createdAt int64) (CanonicalLink, error) {
	return CanonicalLinkFromWire(
		protocol.EntityRef{Kind: protocol.EntityKindChannel, ID: channelId},
		protocol.RelationKindDiscusses,
		protocol.EntityRef{Kind: protocol.EntityKindIssue, ID: issueId},
		origin, reason, createdBy, createdAt,
	)
}

func CanonicalLinkMentions(messageId string, target protocol.EntityRef, createdBy string, createdAt int64) (CanonicalLink, error) {
	return CanonicalLinkFromWire(
		protocol.EntityRef{Kind: protocol.EntityKindMessage, ID: messageId},
		protocol.RelationKindMentions,
		target,
		protocol.LinkOriginParsed, nil, createdBy, createdAt,
	)
}

func CanonicalLinkMessageEmbedNote(messageId, noteId, createdBy string, createdAt int64) (CanonicalLink, error) {
	return CanonicalLinkFromWire(
		protocol.EntityRef{Kind: protocol.EntityKindMessage, ID: messageId},
		protocol.RelationKindEmbed,
		protocol.EntityRef{Kind: protocol.EntityKindNote, ID: noteId},
		protocol.LinkOriginParsed, nil, createdBy, createdAt,
	)
}

func CanonicalLinkPrimaryProject(subject protocol.EntityRef, projectId, createdBy string, createdAt int64) (CanonicalLink, error) {
	return CanonicalLinkFromWire(
		subject,
		protocol.RelationKindPrimaryProject,
		protocol.EntityRef{Kind: protocol.EntityKindProject, ID: projectId},
		protocol.LinkOriginExplicit, nil, createdBy, createdAt,
	)
}

func CanonicalLinkInProject(subject protocol.EntityRef, projectId string, origin protocol.LinkOrigin, reason *string, createdBy string, createdAt int64) (CanonicalLink, error) {
	return CanonicalLinkFromWire(
		subject,
		protocol.RelationKindInProject,
		protocol.EntityRef{Kind: protocol.EntityKindProject, ID: projectId},
		origin, reason, createdBy, createdAt,
	)
}

func CanonicalLinkDuplicateOf(dupIssueId, canonicalIssueId string, origin protocol.LinkOrigin, reason *string, createdBy string, createdAt int64) (CanonicalLink, error) {
	return CanonicalLinkFromWire(
		protocol.EntityRef{Kind: protocol.EntityKindIssue, ID: dupIssueId},
		protocol.RelationKindDuplicate,
		protocol.EntityRef{Kind: protocol.EntityKindIssue, ID: canonicalIssueId},
		origin, reason, createdBy, createdAt,
	)
}

func CanonicalLinkRelated(a, b protocol.EntityRef, origin protocol.LinkOrigin, reason *string, createdBy string, createdAt int64) (CanonicalLink, error) {
	return CanonicalLinkFromWire(a, protocol.RelationKindRelated, b, origin, reason, createdBy, createdAt)
}
