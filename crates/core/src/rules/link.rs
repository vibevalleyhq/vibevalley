//! Canonical single-direction constructors and invariants for the `entity_link` graph.

use std::fmt;

use vibevalley_protocol::{EntityKind, EntityRef, LinkOrigin, RelationKind};

/// Validation failure returned when constructing a [`CanonicalLink`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum LinkInvariantError {
    EmptyId {
        side: &'static str,
        kind: EntityKind,
    },
    SelfLink {
        kind: EntityKind,
        id: String,
    },
    InvalidDirection {
        source: EntityKind,
        kind: RelationKind,
        target: EntityKind,
    },
    AgentRequiresReason {
        kind: RelationKind,
    },
    AgentCannotBindSystemSlot {
        kind: RelationKind,
    },
    HardBlockerForbidden {
        raw_kind: String,
    },
}

impl fmt::Display for LinkInvariantError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::EmptyId { side, kind } => write!(f, "{side} {kind:?} id must not be empty"),
            Self::SelfLink { kind, id } => write!(f, "entity cannot link to itself ({kind:?}:{id})"),
            Self::InvalidDirection { source, kind, target } => {
                write!(f, "invalid relation direction {source:?} --[{kind:?}]--> {target:?}")
            }
            Self::AgentRequiresReason { kind } => {
                write!(f, "agent-discovered {kind:?} link requires a non-empty reason")
            }
            Self::AgentCannotBindSystemSlot { kind } => {
                write!(f, "agent discovery cannot bind internal slot relation {kind:?}")
            }
            Self::HardBlockerForbidden { raw_kind } => {
                write!(f, "agent discovery cannot infer hard blocker relation `{raw_kind}`")
            }
        }
    }
}

impl std::error::Error for LinkInvariantError {}

/// Single-direction canonical link row enforcing subject-object locks and symmetric ordering.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CanonicalLink {
    pub source: EntityRef,
    pub kind: RelationKind,
    pub target: EntityRef,
    pub origin: LinkOrigin,
    pub reason: Option<String>,
    pub created_by: String,
    pub created_at: i64,
}

pub fn normalize_entity_pair(a: EntityRef, b: EntityRef) -> (EntityRef, EntityRef) {
    let key_a = (a.entity_kind().as_str(), a.id());
    let key_b = (b.entity_kind().as_str(), b.id());
    if key_a <= key_b { (a, b) } else { (b, a) }
}

pub fn reject_hard_blocker_relation_name(raw_kind: &str) -> Result<(), LinkInvariantError> {
    let norm = raw_kind.trim().to_ascii_lowercase().replace('-', "_");
    if matches!(norm.as_str(), "blocked_by" | "blockedby" | "blocks" | "blocker" | "parent" | "child") {
        return Err(LinkInvariantError::HardBlockerForbidden {
            raw_kind: raw_kind.trim().to_owned(),
        });
    }
    Ok(())
}

fn clean_ref(r: EntityRef, side: &'static str) -> Result<EntityRef, LinkInvariantError> {
    let kind = r.entity_kind();
    let trimmed = r.id().trim();
    if trimmed.is_empty() {
        return Err(LinkInvariantError::EmptyId { side, kind });
    }
    Ok(if trimmed.len() == r.id().len() {
        r
    } else {
        EntityRef::from_parts(kind, trimmed)
    })
}

fn validate_direction(source: EntityKind, kind: RelationKind, target: EntityKind) -> Result<(), LinkInvariantError> {
    let ok = match kind {
        RelationKind::PrimaryThread => source == EntityKind::Issue && target == EntityKind::Channel,
        RelationKind::Discusses => source == EntityKind::Channel && target == EntityKind::Issue,
        RelationKind::Mentions => source == EntityKind::Message,
        RelationKind::PrimaryProject | RelationKind::InProject => {
            matches!(source, EntityKind::Issue | EntityKind::Channel | EntityKind::Note) && target == EntityKind::Project
        }
        RelationKind::HelperSession => source == EntityKind::Issue && target == EntityKind::Session,
        RelationKind::Duplicate => source == EntityKind::Issue && target == EntityKind::Issue,
        RelationKind::Related => true,
        RelationKind::Link | RelationKind::Embed => matches!(source, EntityKind::Note | EntityKind::Issue | EntityKind::Channel | EntityKind::Message),
    };
    if ok {
        Ok(())
    } else {
        Err(LinkInvariantError::InvalidDirection { source, kind, target })
    }
}

impl CanonicalLink {
    /// Validates direction, self-links, agent governance, and symmetric canonicalization (`min(A, B) -> max(A, B)`).
    pub fn from_wire(
        source: EntityRef,
        kind: RelationKind,
        target: EntityRef,
        origin: LinkOrigin,
        reason: Option<String>,
        created_by: impl Into<String>,
        created_at: i64,
    ) -> Result<Self, LinkInvariantError> {
        let mut src = clean_ref(source, "source")?;
        let mut dst = clean_ref(target, "target")?;
        if src.entity_kind() == dst.entity_kind() && src.id() == dst.id() {
            return Err(LinkInvariantError::SelfLink {
                kind: src.entity_kind(),
                id: src.id().to_owned(),
            });
        }
        validate_direction(src.entity_kind(), kind, dst.entity_kind())?;

        if kind.is_symmetric() {
            (src, dst) = normalize_entity_pair(src, dst);
        }

        let cleaned_reason = reason.map(|r| r.trim().to_owned()).filter(|r| !r.is_empty());
        if origin == LinkOrigin::Agent {
            if kind.is_system_slot() {
                return Err(LinkInvariantError::AgentCannotBindSystemSlot { kind });
            }
            if cleaned_reason.is_none() {
                return Err(LinkInvariantError::AgentRequiresReason { kind });
            }
        }

        Ok(Self {
            source: src,
            kind,
            target: dst,
            origin,
            reason: cleaned_reason,
            created_by: created_by.into(),
            created_at,
        })
    }

    pub fn primary_thread(
        issue_id: impl Into<String>,
        channel_id: impl Into<String>,
        created_by: impl Into<String>,
        created_at: i64,
    ) -> Result<Self, LinkInvariantError> {
        Self::from_wire(
            EntityRef::Issue { id: issue_id.into() },
            RelationKind::PrimaryThread,
            EntityRef::Channel { id: channel_id.into() },
            LinkOrigin::Explicit,
            None,
            created_by,
            created_at,
        )
    }

    pub fn discusses(
        channel_id: impl Into<String>,
        issue_id: impl Into<String>,
        origin: LinkOrigin,
        reason: Option<String>,
        created_by: impl Into<String>,
        created_at: i64,
    ) -> Result<Self, LinkInvariantError> {
        Self::from_wire(
            EntityRef::Channel { id: channel_id.into() },
            RelationKind::Discusses,
            EntityRef::Issue { id: issue_id.into() },
            origin,
            reason,
            created_by,
            created_at,
        )
    }

    pub fn mentions(message_id: impl Into<String>, target: EntityRef, created_by: impl Into<String>, created_at: i64) -> Result<Self, LinkInvariantError> {
        Self::from_wire(
            EntityRef::Message { id: message_id.into() },
            RelationKind::Mentions,
            target,
            LinkOrigin::Parsed,
            None,
            created_by,
            created_at,
        )
    }

    pub fn message_embed_note(
        message_id: impl Into<String>,
        note_id: impl Into<String>,
        created_by: impl Into<String>,
        created_at: i64,
    ) -> Result<Self, LinkInvariantError> {
        Self::from_wire(
            EntityRef::Message { id: message_id.into() },
            RelationKind::Embed,
            EntityRef::Note { id: note_id.into() },
            LinkOrigin::Parsed,
            None,
            created_by,
            created_at,
        )
    }

    pub fn primary_project(
        subject: EntityRef,
        project_id: impl Into<String>,
        created_by: impl Into<String>,
        created_at: i64,
    ) -> Result<Self, LinkInvariantError> {
        Self::from_wire(
            subject,
            RelationKind::PrimaryProject,
            EntityRef::Project { id: project_id.into() },
            LinkOrigin::Explicit,
            None,
            created_by,
            created_at,
        )
    }

    pub fn in_project(
        subject: EntityRef,
        project_id: impl Into<String>,
        origin: LinkOrigin,
        reason: Option<String>,
        created_by: impl Into<String>,
        created_at: i64,
    ) -> Result<Self, LinkInvariantError> {
        Self::from_wire(
            subject,
            RelationKind::InProject,
            EntityRef::Project { id: project_id.into() },
            origin,
            reason,
            created_by,
            created_at,
        )
    }

    pub fn helper_session(
        issue_id: impl Into<String>,
        session_id: impl Into<String>,
        created_by: impl Into<String>,
        created_at: i64,
    ) -> Result<Self, LinkInvariantError> {
        Self::from_wire(
            EntityRef::Issue { id: issue_id.into() },
            RelationKind::HelperSession,
            EntityRef::Session { id: session_id.into() },
            LinkOrigin::Explicit,
            None,
            created_by,
            created_at,
        )
    }

    pub fn duplicate_of(
        dup_issue_id: impl Into<String>,
        canonical_issue_id: impl Into<String>,
        origin: LinkOrigin,
        reason: Option<String>,
        created_by: impl Into<String>,
        created_at: i64,
    ) -> Result<Self, LinkInvariantError> {
        Self::from_wire(
            EntityRef::Issue { id: dup_issue_id.into() },
            RelationKind::Duplicate,
            EntityRef::Issue { id: canonical_issue_id.into() },
            origin,
            reason,
            created_by,
            created_at,
        )
    }

    pub fn related(
        a: EntityRef,
        b: EntityRef,
        origin: LinkOrigin,
        reason: Option<String>,
        created_by: impl Into<String>,
        created_at: i64,
    ) -> Result<Self, LinkInvariantError> {
        Self::from_wire(a, RelationKind::Related, b, origin, reason, created_by, created_at)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn symmetric_related_canonicalizes_to_single_lexicographical_direction() {
        let a = CanonicalLink::related(
            EntityRef::Issue { id: "i20".into() },
            EntityRef::Issue { id: "i5".into() },
            LinkOrigin::Explicit,
            None,
            "user:self",
            100,
        )
        .unwrap();
        let b = CanonicalLink::related(
            EntityRef::Issue { id: "i5".into() },
            EntityRef::Issue { id: "i20".into() },
            LinkOrigin::Explicit,
            None,
            "user:self",
            100,
        )
        .unwrap();
        assert_eq!(a.source, EntityRef::Issue { id: "i20".into() });
        assert_eq!(a.target, EntityRef::Issue { id: "i5".into() });
        assert_eq!(a, b);
    }

    #[test]
    fn locks_asymmetric_directions_and_self_links() {
        assert_eq!(
            CanonicalLink::from_wire(
                EntityRef::Channel { id: "c1".into() },
                RelationKind::PrimaryThread,
                EntityRef::Issue { id: "i1".into() },
                LinkOrigin::Explicit,
                None,
                "user:self",
                100,
            )
            .unwrap_err(),
            LinkInvariantError::InvalidDirection {
                source: EntityKind::Channel,
                kind: RelationKind::PrimaryThread,
                target: EntityKind::Issue,
            }
        );

        assert_eq!(
            CanonicalLink::related(
                EntityRef::Issue { id: "i1".into() },
                EntityRef::Issue { id: "i1".into() },
                LinkOrigin::Explicit,
                None,
                "user:self",
                100,
            )
            .unwrap_err(),
            LinkInvariantError::SelfLink {
                kind: EntityKind::Issue,
                id: "i1".into(),
            }
        );
    }

    #[test]
    fn agent_discovery_requires_reason_and_blocks_slots_and_hard_blockers() {
        assert_eq!(
            CanonicalLink::discusses("c1", "i1", LinkOrigin::Agent, Some("   ".into()), "agent:orch", 100).unwrap_err(),
            LinkInvariantError::AgentRequiresReason { kind: RelationKind::Discusses }
        );
        assert_eq!(
            CanonicalLink::from_wire(
                EntityRef::Issue { id: "i1".into() },
                RelationKind::PrimaryThread,
                EntityRef::Channel { id: "c1".into() },
                LinkOrigin::Agent,
                Some("detected thread".into()),
                "agent:orch",
                100,
            )
            .unwrap_err(),
            LinkInvariantError::AgentCannotBindSystemSlot {
                kind: RelationKind::PrimaryThread
            }
        );
        assert!(reject_hard_blocker_relation_name("blocked_by").is_err());
        assert!(reject_hard_blocker_relation_name("blocks").is_err());
        assert!(reject_hard_blocker_relation_name("related").is_ok());

        let valid = CanonicalLink::discusses("c1", "i1", LinkOrigin::Agent, Some("discussed migration".into()), "agent:orch", 100).unwrap();
        assert_eq!(valid.origin, LinkOrigin::Agent);
        assert_eq!(valid.reason.as_deref(), Some("discussed migration"));
    }
}
