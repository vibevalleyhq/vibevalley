//! Typed `vv://` resource address (`ResourceUri`), centralized visibility policy
//! (`ResourceCaller`), and URI pattern matching (`ResourcePattern`).
//!
//! Every domain object with a stable identity has one canonical `vv://` address.
//! Containment is the only hierarchy; references between resources stay fields.

use std::fmt;
use std::str::FromStr;

use crate::contract::note::EntityKind;

/// Error returned when a `vv://` URI or pattern is malformed or unrecognized.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ResourceUriError {
    pub uri: String,
    pub reason: &'static str,
}

impl fmt::Display for ResourceUriError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "invalid resource URI `{}`: {}", self.uri, self.reason)
    }
}

impl std::error::Error for ResourceUriError {}

/// Sub-resource under `vv://agent/{id}/...`.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub enum AgentChild {
    Profile,
    Memory(String),
    Skill(String),
}

/// Sub-resource under `vv://note/{id}/...`.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub enum NoteChild {
    Block(String),
    Row(String),
    View(String),
    Asset(String),
    Version(u32),
    Suggestion(String),
    Links,
}

/// Sub-resource under `vv://issue/{id}/...`.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub enum IssueChild {
    Comment(String),
    Run(String),
    Check(String),
    Delivery,
}

/// Sub-resource under `vv://session/{id}/...`.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub enum SessionChild {
    Trajectory,
    Event(i64),
    Workspace,
}

/// Sub-resource under `vv://channel/{id}/...`.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub enum ChannelChild {
    Messages,
    Message(i64),
    Thread(String),
}

/// Sub-resource under `vv://machine/{m}/...`.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub enum MachineChild {
    Runtime(String),
    Sessions,
}

crate::wire_enum! {
    /// Pull request snapshot section (`checks`, `reviews`, `comments`).
    pub enum PullSection {
        Checks => "checks",
        Reviews => "reviews",
        Comments => "comments",
    }
}

impl PullSection {
    pub fn parse(s: &str) -> Option<Self> {
        Self::from_wire(s)
    }
}

/// Sub-resource under `vv://repo/{name}/...`.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub enum RepoChild {
    Worktree(String),
    Pull { number: i64, section: Option<PullSection> },
    Memory(String),
}

crate::wire_enum! {
    /// Legacy absent resources (`vv://trigger/{id}`, `vv://envelope/{id}`) that parse
    /// cleanly and resolve as missing rather than invalid URI.
    pub enum AbsentKind {
        Trigger => "trigger",
        Envelope => "envelope",
    }
}

/// Canonical typed `vv://` resource address.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub enum ResourceUri {
    UserMemory {
        id: String,
    },
    Setting {
        key: String,
    },
    Agent {
        id: String,
        child: Option<AgentChild>,
    },
    Note {
        id: String,
        child: Option<NoteChild>,
    },
    /// Collection index of open issues (`vv://issues`).
    Issues,
    Issue {
        id: String,
        child: Option<IssueChild>,
    },
    Session {
        id: String,
        child: Option<SessionChild>,
    },
    Channel {
        id: String,
        child: Option<ChannelChild>,
    },
    Machine {
        id: String,
        child: Option<MachineChild>,
    },
    Runtime {
        id: String,
    },
    Mcp {
        server: String,
    },
    Provider {
        id: String,
    },
    Repo {
        name: String,
        child: Option<RepoChild>,
    },
    /// GitHub PR snapshot (`vv://github/{repo}/pulls/{n}[/{section}]`).
    GithubPull {
        repo: String,
        number: i64,
        section: Option<PullSection>,
    },
    Attachment {
        id: String,
    },
    Cron {
        id: String,
    },
    Connector {
        id: String,
    },
    Absent {
        kind: AbsentKind,
        id: String,
    },
}

/// Caller identity used by [`ResourceUri::can_read`] to enforce visibility in one place.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ResourceCaller {
    /// Local or authenticated human user: reads everything.
    User,
    /// Primary orchestrator: reads shared trees, channels, sessions, and its own memories;
    /// cannot read `user/memories/*` or another agent's private memories.
    Orchestrator { agent_id: Option<String> },
    /// Scoped worker session: reads shared trees (`note`, `issue`, `repo`, `github`,
    /// `machine`, `runtime`, `attachment`), its own `session/{id}/**`, its allowed
    /// `channel/{id}/**`, and its own `agent/{self}/**`.
    Helper {
        session_id: String,
        agent_id: Option<String>,
        allowed_channels: Vec<String>,
    },
    /// Unauthenticated loopback MCP caller restricted to read-only issue URIs.
    LocalReadOnly,
}

impl ResourceUri {
    /// Parses a `vv://` URI string into a typed [`ResourceUri`].
    pub fn parse(uri: &str) -> Result<Self, ResourceUriError> {
        let err = |reason: &'static str| ResourceUriError { uri: uri.to_string(), reason };
        let rest = uri.strip_prefix("vv://").ok_or_else(|| err("missing `vv://` scheme"))?;
        if rest.is_empty() {
            return Err(err("empty resource path"));
        }
        if rest.contains(['?', '@']) {
            return Err(err("query strings and userinfo are not allowed"));
        }
        let raw_segments: Vec<&str> = rest.split('/').collect();
        if raw_segments.iter().any(|s| s.is_empty()) {
            return Err(err("empty path segment"));
        }
        let head = raw_segments[0];
        if head.contains('#') {
            return Err(err("fragment not allowed in resource kind"));
        }
        let tail: Vec<String> = raw_segments[1..]
            .iter()
            .enumerate()
            .map(|(idx, seg)| {
                // Allow `#<digits>` only as an issue number ref (`vv://issue/#312`).
                if seg.contains('#') && !(head == "issue" && idx == 0 && is_issue_number_ref(seg)) {
                    return Err(err("fragment not allowed in path segment"));
                }
                percent_decode(seg).ok_or_else(|| err("invalid percent-encoding"))
            })
            .collect::<Result<Vec<_>, _>>()?;
        let parts: Vec<&str> = tail.iter().map(String::as_str).collect();

        match (head, parts.as_slice()) {
            ("user", ["memories", id]) => Ok(Self::UserMemory { id: (*id).to_string() }),
            ("setting", [key]) => Ok(Self::Setting { key: (*key).to_string() }),
            ("agent", [id]) => Ok(Self::Agent {
                id: (*id).to_string(),
                child: None,
            }),
            ("agent", [id, "profile"]) => Ok(Self::Agent {
                id: (*id).to_string(),
                child: Some(AgentChild::Profile),
            }),
            ("agent", [id, "memories", mid]) => Ok(Self::Agent {
                id: (*id).to_string(),
                child: Some(AgentChild::Memory((*mid).to_string())),
            }),
            ("agent", [id, "skills", name]) => Ok(Self::Agent {
                id: (*id).to_string(),
                child: Some(AgentChild::Skill((*name).to_string())),
            }),
            ("note", [id]) => Ok(Self::Note {
                id: (*id).to_string(),
                child: None,
            }),
            ("note", [id, "blocks", block]) => Ok(Self::Note {
                id: (*id).to_string(),
                child: Some(NoteChild::Block((*block).to_string())),
            }),
            ("note", [id, "rows", row]) => Ok(Self::Note {
                id: (*id).to_string(),
                child: Some(NoteChild::Row((*row).to_string())),
            }),
            ("note", [id, "views", view]) => Ok(Self::Note {
                id: (*id).to_string(),
                child: Some(NoteChild::View((*view).to_string())),
            }),
            ("note", [id, "assets" | "asset", rest @ ..]) if !rest.is_empty() => {
                if rest.iter().any(|seg| matches!(*seg, "." | "..")) {
                    return Err(err("path traversal segment is not allowed in note asset path"));
                }
                Ok(Self::Note {
                    id: (*id).to_string(),
                    child: Some(NoteChild::Asset(rest.join("/"))),
                })
            }
            ("note", [id, "versions", n]) => {
                let ver = n.parse::<u32>().ok().filter(|&v| v > 0).ok_or_else(|| err("invalid note version"))?;
                Ok(Self::Note {
                    id: (*id).to_string(),
                    child: Some(NoteChild::Version(ver)),
                })
            }
            ("note", [id, "suggestions", sid]) => Ok(Self::Note {
                id: (*id).to_string(),
                child: Some(NoteChild::Suggestion((*sid).to_string())),
            }),
            ("note", [id, "links"]) => Ok(Self::Note {
                id: (*id).to_string(),
                child: Some(NoteChild::Links),
            }),
            ("issues", []) => Ok(Self::Issues),
            ("issue", [id]) => Ok(Self::Issue {
                id: (*id).to_string(),
                child: None,
            }),
            ("issue", [id, "comments", cid]) => Ok(Self::Issue {
                id: (*id).to_string(),
                child: Some(IssueChild::Comment((*cid).to_string())),
            }),
            ("issue", [id, "runs", rid]) => Ok(Self::Issue {
                id: (*id).to_string(),
                child: Some(IssueChild::Run((*rid).to_string())),
            }),
            ("issue", [id, "checks", cid]) => Ok(Self::Issue {
                id: (*id).to_string(),
                child: Some(IssueChild::Check((*cid).to_string())),
            }),
            ("issue", [id, "delivery"]) => Ok(Self::Issue {
                id: (*id).to_string(),
                child: Some(IssueChild::Delivery),
            }),
            ("session", [id]) => Ok(Self::Session {
                id: (*id).to_string(),
                child: None,
            }),
            ("session", [id, "trajectory"]) => Ok(Self::Session {
                id: (*id).to_string(),
                child: Some(SessionChild::Trajectory),
            }),
            ("session", [id, "events", seq]) => {
                let seq = seq.parse::<i64>().ok().filter(|&v| v >= 0).ok_or_else(|| err("invalid event seq"))?;
                Ok(Self::Session {
                    id: (*id).to_string(),
                    child: Some(SessionChild::Event(seq)),
                })
            }
            ("session", [id, "workspace"]) => Ok(Self::Session {
                id: (*id).to_string(),
                child: Some(SessionChild::Workspace),
            }),
            ("channel", [id]) => Ok(Self::Channel {
                id: (*id).to_string(),
                child: None,
            }),
            ("channel", [id, "messages"]) => Ok(Self::Channel {
                id: (*id).to_string(),
                child: Some(ChannelChild::Messages),
            }),
            ("channel", [id, "messages", n]) => {
                let number = n.parse::<i64>().ok().filter(|&v| v > 0).ok_or_else(|| err("invalid message number"))?;
                Ok(Self::Channel {
                    id: (*id).to_string(),
                    child: Some(ChannelChild::Message(number)),
                })
            }
            ("channel", [id, "threads", tid]) => Ok(Self::Channel {
                id: (*id).to_string(),
                child: Some(ChannelChild::Thread((*tid).to_string())),
            }),
            ("machine", [id]) => Ok(Self::Machine {
                id: (*id).to_string(),
                child: None,
            }),
            ("machine", [id, "runtimes", r]) => Ok(Self::Machine {
                id: (*id).to_string(),
                child: Some(MachineChild::Runtime((*r).to_string())),
            }),
            ("machine", [id, "sessions"]) => Ok(Self::Machine {
                id: (*id).to_string(),
                child: Some(MachineChild::Sessions),
            }),
            ("runtime", [id]) => Ok(Self::Runtime { id: (*id).to_string() }),
            ("mcp", [server]) => Ok(Self::Mcp { server: (*server).to_string() }),
            ("provider", [id]) => Ok(Self::Provider { id: (*id).to_string() }),
            ("repo", [name]) => Ok(Self::Repo {
                name: (*name).to_string(),
                child: None,
            }),
            ("repo", [name, "worktrees", branch]) => Ok(Self::Repo {
                name: (*name).to_string(),
                child: Some(RepoChild::Worktree((*branch).to_string())),
            }),
            ("repo", [name, "pulls", n]) => {
                let number = n.parse::<i64>().ok().filter(|&v| v > 0).ok_or_else(|| err("invalid pull number"))?;
                Ok(Self::Repo {
                    name: (*name).to_string(),
                    child: Some(RepoChild::Pull { number, section: None }),
                })
            }
            ("repo", [name, "pulls", n, sec]) => {
                let number = n.parse::<i64>().ok().filter(|&v| v > 0).ok_or_else(|| err("invalid pull number"))?;
                let section = PullSection::parse(sec).ok_or_else(|| err("unknown pull section"))?;
                Ok(Self::Repo {
                    name: (*name).to_string(),
                    child: Some(RepoChild::Pull {
                        number,
                        section: Some(section),
                    }),
                })
            }
            ("repo", [name, "memories", mid]) => Ok(Self::Repo {
                name: (*name).to_string(),
                child: Some(RepoChild::Memory((*mid).to_string())),
            }),
            ("github", [repo, "pulls", n]) => {
                let number = n.parse::<i64>().ok().filter(|&v| v > 0).ok_or_else(|| err("invalid pull number"))?;
                Ok(Self::GithubPull {
                    repo: (*repo).to_string(),
                    number,
                    section: None,
                })
            }
            ("github", [repo, "pulls", n, sec]) => {
                let number = n.parse::<i64>().ok().filter(|&v| v > 0).ok_or_else(|| err("invalid pull number"))?;
                let section = PullSection::parse(sec).ok_or_else(|| err("unknown pull section"))?;
                Ok(Self::GithubPull {
                    repo: (*repo).to_string(),
                    number,
                    section: Some(section),
                })
            }
            ("github", [owner, repo, "pulls", n]) => {
                let number = n.parse::<i64>().ok().filter(|&v| v > 0).ok_or_else(|| err("invalid pull number"))?;
                Ok(Self::GithubPull {
                    repo: format!("{owner}/{repo}"),
                    number,
                    section: None,
                })
            }
            ("github", [owner, repo, "pulls", n, sec]) => {
                let number = n.parse::<i64>().ok().filter(|&v| v > 0).ok_or_else(|| err("invalid pull number"))?;
                let section = PullSection::parse(sec).ok_or_else(|| err("unknown pull section"))?;
                Ok(Self::GithubPull {
                    repo: format!("{owner}/{repo}"),
                    number,
                    section: Some(section),
                })
            }
            ("attachment", [id]) => Ok(Self::Attachment { id: (*id).to_string() }),
            ("cron", [id]) => Ok(Self::Cron { id: (*id).to_string() }),
            ("connector", [id]) => Ok(Self::Connector { id: (*id).to_string() }),
            ("trigger", [id]) => Ok(Self::Absent {
                kind: AbsentKind::Trigger,
                id: (*id).to_string(),
            }),
            ("envelope", [id]) => Ok(Self::Absent {
                kind: AbsentKind::Envelope,
                id: (*id).to_string(),
            }),
            _ => Err(err("unrecognized resource address")),
        }
    }

    /// Formats this resource address as a canonical `vv://` URI string.
    pub fn to_uri(&self) -> String {
        self.to_string()
    }

    /// Bridges a legacy `(EntityKind, id)` pair to its canonical `ResourceUri`.
    pub fn from_entity(kind: EntityKind, id: &str) -> Option<Self> {
        if id.is_empty() {
            return None;
        }
        match kind {
            EntityKind::Channel => Some(Self::Channel {
                id: id.to_string(),
                child: None,
            }),
            EntityKind::Message => {
                let (channel, number) = id.split_once(':')?;
                let number = number.parse::<i64>().ok().filter(|&v| v > 0)?;
                Some(Self::Channel {
                    id: channel.to_string(),
                    child: Some(ChannelChild::Message(number)),
                })
            }
            EntityKind::Issue => Some(Self::Issue {
                id: id.to_string(),
                child: None,
            }),
            EntityKind::Project => Some(Self::Repo {
                name: id.to_string(),
                child: None,
            }),
            EntityKind::Note => Some(Self::Note {
                id: id.to_string(),
                child: None,
            }),
            EntityKind::Session => Some(Self::Session {
                id: id.to_string(),
                child: None,
            }),
            EntityKind::Pull => {
                let (repo, number) = id.rsplit_once('#')?;
                let number = number.parse::<i64>().ok().filter(|&v| v > 0)?;
                Some(Self::Repo {
                    name: repo.to_string(),
                    child: Some(RepoChild::Pull { number, section: None }),
                })
            }
        }
    }

    /// Returns the legacy `(EntityKind, id)` pair corresponding to this resource, if any.
    pub fn to_entity(&self) -> Option<(EntityKind, String)> {
        match self {
            Self::Channel {
                id,
                child: Some(ChannelChild::Message(number)),
            } => Some((EntityKind::Message, format!("{id}:{number}"))),
            Self::Channel { id, child: None } => Some((EntityKind::Channel, id.clone())),
            Self::Issue { id, child: None } => Some((EntityKind::Issue, id.clone())),
            Self::Repo {
                name,
                child: Some(RepoChild::Pull { number, section: None }),
            } => Some((EntityKind::Pull, format!("{name}#{number}"))),
            Self::GithubPull { repo, number, section: None } => Some((EntityKind::Pull, format!("{repo}#{number}"))),
            Self::Repo { name, child: None } => Some((EntityKind::Project, name.clone())),
            Self::Note { id, child: None } => Some((EntityKind::Note, id.clone())),
            Self::Session { id, child: None } => Some((EntityKind::Session, id.clone())),
            _ => None,
        }
    }

    /// Returns the legacy [`EntityKind`] corresponding to this resource, if any.
    pub fn entity_kind(&self) -> Option<EntityKind> {
        match self {
            Self::Channel {
                child: Some(ChannelChild::Message(_)),
                ..
            } => Some(EntityKind::Message),
            Self::Channel { .. } => Some(EntityKind::Channel),
            Self::Issue { .. } => Some(EntityKind::Issue),
            Self::Repo {
                child: Some(RepoChild::Pull { .. }),
                ..
            }
            | Self::GithubPull { .. } => Some(EntityKind::Pull),
            Self::Repo { .. } => Some(EntityKind::Project),
            Self::Note { .. } => Some(EntityKind::Note),
            Self::Session { .. } => Some(EntityKind::Session),
            _ => None,
        }
    }

    /// Whether reads of this resource must redact secrets (`setting/*`, `provider/*`).
    pub fn is_redacted(&self) -> bool {
        matches!(self, Self::Setting { .. } | Self::Provider { .. })
    }

    /// Centralized visibility check following containment rules.
    pub fn can_read(&self, caller: &ResourceCaller) -> bool {
        match caller {
            ResourceCaller::User => true,
            ResourceCaller::LocalReadOnly => matches!(self, Self::Issues | Self::Issue { child: None, .. }),
            ResourceCaller::Orchestrator { agent_id } => match self {
                Self::UserMemory { .. } => false,
                Self::Agent {
                    id,
                    child: Some(AgentChild::Memory(_)),
                } => agent_id.as_deref() == Some(id.as_str()),
                _ => true,
            },
            ResourceCaller::Helper {
                session_id,
                agent_id,
                allowed_channels,
            } => match self {
                Self::Issues
                | Self::Issue { .. }
                | Self::Note { .. }
                | Self::Repo { .. }
                | Self::GithubPull { .. }
                | Self::Machine { .. }
                | Self::Runtime { .. }
                | Self::Attachment { .. }
                | Self::Absent { .. } => true,
                Self::Session { id, .. } => id == session_id,
                Self::Channel { id, .. } => allowed_channels.iter().any(|c| c == id),
                Self::Agent { id, child } => match child {
                    Some(AgentChild::Memory(_)) => agent_id.as_deref() == Some(id.as_str()),
                    _ => true,
                },
                Self::UserMemory { .. } | Self::Setting { .. } | Self::Provider { .. } | Self::Mcp { .. } | Self::Cron { .. } | Self::Connector { .. } => false,
            },
        }
    }

    /// Path segments after `vv://` (used by [`ResourcePattern::matches`]).
    fn segments(&self) -> Vec<String> {
        match self {
            Self::UserMemory { id } => vec!["user".into(), "memories".into(), id.clone()],
            Self::Setting { key } => vec!["setting".into(), key.clone()],
            Self::Agent { id, child } => {
                let mut v = vec!["agent".into(), id.clone()];
                match child {
                    None => {}
                    Some(AgentChild::Profile) => v.push("profile".into()),
                    Some(AgentChild::Memory(m)) => v.extend(["memories".into(), m.clone()]),
                    Some(AgentChild::Skill(s)) => v.extend(["skills".into(), s.clone()]),
                }
                v
            }
            Self::Note { id, child } => {
                let mut v = vec!["note".into(), id.clone()];
                match child {
                    None => {}
                    Some(NoteChild::Block(b)) => v.extend(["blocks".into(), b.clone()]),
                    Some(NoteChild::Row(r)) => v.extend(["rows".into(), r.clone()]),
                    Some(NoteChild::View(vw)) => v.extend(["views".into(), vw.clone()]),
                    Some(NoteChild::Asset(p)) => {
                        v.push("assets".into());
                        v.extend(p.split('/').map(str::to_string));
                    }
                    Some(NoteChild::Version(n)) => v.extend(["versions".into(), n.to_string()]),
                    Some(NoteChild::Suggestion(s)) => v.extend(["suggestions".into(), s.clone()]),
                    Some(NoteChild::Links) => v.push("links".into()),
                }
                v
            }
            Self::Issues => vec!["issues".into()],
            Self::Issue { id, child } => {
                let mut v = vec!["issue".into(), id.clone()];
                match child {
                    None => {}
                    Some(IssueChild::Comment(c)) => v.extend(["comments".into(), c.clone()]),
                    Some(IssueChild::Run(r)) => v.extend(["runs".into(), r.clone()]),
                    Some(IssueChild::Check(c)) => v.extend(["checks".into(), c.clone()]),
                    Some(IssueChild::Delivery) => v.push("delivery".into()),
                }
                v
            }
            Self::Session { id, child } => {
                let mut v = vec!["session".into(), id.clone()];
                match child {
                    None => {}
                    Some(SessionChild::Trajectory) => v.push("trajectory".into()),
                    Some(SessionChild::Event(seq)) => v.extend(["events".into(), seq.to_string()]),
                    Some(SessionChild::Workspace) => v.push("workspace".into()),
                }
                v
            }
            Self::Channel { id, child } => {
                let mut v = vec!["channel".into(), id.clone()];
                match child {
                    None => {}
                    Some(ChannelChild::Messages) => v.push("messages".into()),
                    Some(ChannelChild::Message(n)) => v.extend(["messages".into(), n.to_string()]),
                    Some(ChannelChild::Thread(t)) => v.extend(["threads".into(), t.clone()]),
                }
                v
            }
            Self::Machine { id, child } => {
                let mut v = vec!["machine".into(), id.clone()];
                match child {
                    None => {}
                    Some(MachineChild::Runtime(r)) => v.extend(["runtimes".into(), r.clone()]),
                    Some(MachineChild::Sessions) => v.push("sessions".into()),
                }
                v
            }
            Self::Runtime { id } => vec!["runtime".into(), id.clone()],
            Self::Mcp { server } => vec!["mcp".into(), server.clone()],
            Self::Provider { id } => vec!["provider".into(), id.clone()],
            Self::Repo { name, child } => {
                let mut v = vec!["repo".into(), name.clone()];
                match child {
                    None => {}
                    Some(RepoChild::Worktree(b)) => v.extend(["worktrees".into(), b.clone()]),
                    Some(RepoChild::Pull { number, section }) => {
                        v.extend(["pulls".into(), number.to_string()]);
                        if let Some(sec) = section {
                            v.push(sec.as_str().into());
                        }
                    }
                    Some(RepoChild::Memory(m)) => v.extend(["memories".into(), m.clone()]),
                }
                v
            }
            Self::GithubPull { repo, number, section } => {
                let mut v = vec!["github".into()];
                v.extend(repo.split('/').map(str::to_string));
                v.extend(["pulls".into(), number.to_string()]);
                if let Some(sec) = section {
                    v.push(sec.as_str().into());
                }
                v
            }
            Self::Attachment { id } => vec!["attachment".into(), id.clone()],
            Self::Cron { id } => vec!["cron".into(), id.clone()],
            Self::Connector { id } => vec!["connector".into(), id.clone()],
            Self::Absent { kind, id } => vec![kind.as_str().into(), id.clone()],
        }
    }
}

impl fmt::Display for ResourceUri {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("vv://")?;
        for (i, seg) in self.segments().iter().enumerate() {
            if i > 0 {
                f.write_str("/")?;
            }
            if i == 0 || (matches!(self, Self::Issue { .. }) && i == 1 && is_issue_number_ref(seg)) {
                f.write_str(seg)?;
            } else {
                write_percent_encoded(f, seg)?;
            }
        }
        Ok(())
    }
}

impl FromStr for ResourceUri {
    type Err = ResourceUriError;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        Self::parse(s)
    }
}

/// Glob-like pattern over `vv://` resource paths (e.g. `issue/*`, `note/n1/**`).
/// Supports literal segments, `*` (single segment), and trailing `**` (zero or more segments).
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub struct ResourcePattern {
    segments: Vec<PatternSeg>,
}

#[derive(Debug, Clone, PartialEq, Eq, Hash)]
enum PatternSeg {
    Literal(String),
    AnyOne,
    AnyMany,
}

impl ResourcePattern {
    pub fn parse(pattern: &str) -> Result<Self, ResourceUriError> {
        let err = |reason: &'static str| ResourceUriError {
            uri: pattern.to_string(),
            reason,
        };
        let rest = pattern.strip_prefix("vv://").unwrap_or(pattern);
        if rest.is_empty() {
            return Err(err("empty pattern"));
        }
        let raw: Vec<&str> = rest.split('/').collect();
        if raw.iter().any(|s| s.is_empty()) {
            return Err(err("empty pattern segment"));
        }
        let mut segments = Vec::with_capacity(raw.len());
        for (idx, seg) in raw.iter().enumerate() {
            match *seg {
                "*" => segments.push(PatternSeg::AnyOne),
                "**" => {
                    if idx + 1 != raw.len() {
                        return Err(err("`**` wildcard must be the final segment"));
                    }
                    segments.push(PatternSeg::AnyMany);
                }
                lit => segments.push(PatternSeg::Literal(lit.to_string())),
            }
        }
        Ok(Self { segments })
    }

    pub fn matches(&self, uri: &ResourceUri) -> bool {
        let target = uri.segments();
        for (i, pat) in self.segments.iter().enumerate() {
            match pat {
                PatternSeg::AnyMany => return true,
                PatternSeg::AnyOne => {
                    if i >= target.len() {
                        return false;
                    }
                }
                PatternSeg::Literal(lit) => {
                    if target.get(i).map(String::as_str) != Some(lit.as_str()) {
                        return false;
                    }
                }
            }
        }
        self.segments.len() == target.len()
    }
}

fn is_issue_number_ref(s: &str) -> bool {
    s.strip_prefix('#')
        .is_some_and(|digits| !digits.is_empty() && digits.bytes().all(|b| b.is_ascii_digit()))
}

fn percent_decode(input: &str) -> Option<String> {
    let bytes = input.as_bytes();
    let mut out = Vec::with_capacity(bytes.len());
    let mut i = 0;
    while i < bytes.len() {
        if bytes[i] == b'%' {
            if i + 2 >= bytes.len() {
                return None;
            }
            let hi = hex_val(bytes[i + 1])?;
            let lo = hex_val(bytes[i + 2])?;
            out.push((hi << 4) | lo);
            i += 3;
        } else {
            out.push(bytes[i]);
            i += 1;
        }
    }
    String::from_utf8(out).ok()
}

fn hex_val(b: u8) -> Option<u8> {
    match b {
        b'0'..=b'9' => Some(b - b'0'),
        b'a'..=b'f' => Some(b - b'a' + 10),
        b'A'..=b'F' => Some(b - b'A' + 10),
        _ => None,
    }
}

fn write_percent_encoded(f: &mut fmt::Formatter<'_>, seg: &str) -> fmt::Result {
    for b in seg.bytes() {
        if b.is_ascii_alphanumeric() || matches!(b, b'-' | b'_' | b'.' | b'~') {
            write!(f, "{}", b as char)?;
        } else {
            write!(f, "%{b:02X}")?;
        }
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_and_roundtrips_canonical_resource_uris() {
        let cases = [
            "vv://user/memories/m1",
            "vv://setting/model.default",
            "vv://agent/laozhou",
            "vv://agent/laozhou/profile",
            "vv://agent/laozhou/memories/m2",
            "vv://agent/laozhou/skills/review",
            "vv://note/n1",
            "vv://note/n1/blocks/b1",
            "vv://note/n1/rows/r1",
            "vv://note/n1/views/v1",
            "vv://note/n1/assets/img/hero.png",
            "vv://note/n1/asset/img/hero.png",
            "vv://note/n1/versions/3",
            "vv://note/n1/suggestions/s1",
            "vv://note/n1/links",
            "vv://issues",
            "vv://issue/i42",
            "vv://issue/#312",
            "vv://issue/i42/comments/c1",
            "vv://issue/i42/runs/r1",
            "vv://issue/i42/checks/chk1",
            "vv://issue/i42/delivery",
            "vv://session/s1",
            "vv://session/s1/trajectory",
            "vv://session/s1/events/0",
            "vv://session/s1/workspace",
            "vv://channel/general",
            "vv://channel/c%201/messages",
            "vv://channel/general/messages/12",
            "vv://channel/general/threads/t1",
            "vv://machine/studio-mac",
            "vv://machine/studio-mac/runtimes/claude-code",
            "vv://machine/studio-mac/sessions",
            "vv://runtime/claude-code",
            "vv://mcp/filesystem",
            "vv://provider/anthropic",
            "vv://repo/vibevalley",
            "vv://repo/vibevalley/worktrees/feat-x",
            "vv://repo/vibevalley/pulls/7",
            "vv://repo/vibevalley/pulls/7/checks",
            "vv://repo/vibevalley/memories/m3",
            "vv://github/demo/pulls/3/checks",
            "vv://github/acme/demo/pulls/7",
            "vv://attachment/sha256-abc",
            "vv://cron/daily-digest",
            "vv://connector/slack-1",
            "vv://trigger/t1",
            "vv://envelope/e1",
        ];

        for raw in cases {
            let parsed = ResourceUri::parse(raw).unwrap_or_else(|e| panic!("failed to parse `{raw}`: {e}"));
            let encoded = parsed.to_uri();
            let reparsed = ResourceUri::parse(&encoded).unwrap_or_else(|e| panic!("failed to reparse `{encoded}`: {e}"));
            assert_eq!(parsed, reparsed, "roundtrip mismatch for `{raw}` -> `{encoded}`");
        }
    }

    #[test]
    fn rejects_invalid_uris() {
        for bad in [
            "https://issue/a",
            "vv://",
            "vv://issue/a/b",
            "vv://issue/a?x=1",
            "vv://issue/a#frag",
            "vv://issue/#abc",
            "vv://user@host/issue/a",
            "vv://github/demo/pulls/0/checks",
            "vv://github/demo/pulls/3/unknown",
            "vv://note/n1/versions/0",
            "vv://note/n1/assets/../secret.png",
            "vv://note/n1/asset/./hero.png",
            "vv://channel/c1/messages/0",
            "vv://channel/c%ZZ/messages",
            "vv://unknown/foo",
        ] {
            assert!(ResourceUri::parse(bad).is_err(), "expected `{bad}` to fail");
        }
    }

    #[test]
    fn enforces_containment_visibility_policy() {
        let user = ResourceCaller::User;
        let orch = ResourceCaller::Orchestrator {
            agent_id: Some("orchestrator".into()),
        };
        let helper = ResourceCaller::Helper {
            session_id: "w1".into(),
            agent_id: Some("laozhou".into()),
            allowed_channels: vec!["general".into()],
        };
        let local = ResourceCaller::LocalReadOnly;

        let user_mem = ResourceUri::parse("vv://user/memories/m1").unwrap();
        let own_mem = ResourceUri::parse("vv://agent/laozhou/memories/m2").unwrap();
        let other_mem = ResourceUri::parse("vv://agent/other/memories/m3").unwrap();
        let issue = ResourceUri::parse("vv://issue/i1").unwrap();
        let note = ResourceUri::parse("vv://note/n1").unwrap();
        let own_sess = ResourceUri::parse("vv://session/w1/trajectory").unwrap();
        let other_sess = ResourceUri::parse("vv://session/w2/trajectory").unwrap();
        let ok_chan = ResourceUri::parse("vv://channel/general/messages").unwrap();
        let bad_chan = ResourceUri::parse("vv://channel/secret/messages").unwrap();
        let setting = ResourceUri::parse("vv://setting/theme").unwrap();
        let provider = ResourceUri::parse("vv://provider/anthropic").unwrap();

        assert!(user_mem.can_read(&user));
        assert!(!user_mem.can_read(&orch));
        assert!(!user_mem.can_read(&helper));
        assert!(!user_mem.can_read(&local));

        assert!(own_mem.can_read(&helper));
        assert!(!other_mem.can_read(&helper));
        assert!(!other_mem.can_read(&orch));

        assert!(issue.can_read(&local));
        assert!(!note.can_read(&local));
        assert!(note.can_read(&helper));

        assert!(own_sess.can_read(&helper));
        assert!(!other_sess.can_read(&helper));
        assert!(other_sess.can_read(&orch));

        assert!(ok_chan.can_read(&helper));
        assert!(!bad_chan.can_read(&helper));

        assert!(setting.is_redacted());
        assert!(provider.is_redacted());
        assert!(!note.is_redacted());
    }

    #[test]
    fn bridges_entity_kind_and_patterns() {
        let note = ResourceUri::from_entity(EntityKind::Note, "n1").unwrap();
        assert_eq!(note.to_uri(), "vv://note/n1");
        assert_eq!(note.entity_kind(), Some(EntityKind::Note));
        assert_eq!(note.to_entity(), Some((EntityKind::Note, "n1".into())));

        let msg = ResourceUri::from_entity(EntityKind::Message, "general:42").unwrap();
        assert_eq!(msg.to_uri(), "vv://channel/general/messages/42");
        assert_eq!(msg.entity_kind(), Some(EntityKind::Message));
        assert_eq!(msg.to_entity(), Some((EntityKind::Message, "general:42".into())));

        let pull = ResourceUri::from_entity(EntityKind::Pull, "vibevalley#7").unwrap();
        assert_eq!(pull.to_uri(), "vv://repo/vibevalley/pulls/7");
        assert_eq!(pull.to_entity(), Some((EntityKind::Pull, "vibevalley#7".into())));

        let asset_alias = ResourceUri::parse("vv://note/n1/asset/img/hero.png").unwrap();
        assert_eq!(asset_alias.to_uri(), "vv://note/n1/assets/img/hero.png");
        assert_eq!(asset_alias.to_entity(), None);

        let pat_issues = ResourcePattern::parse("vv://issue/*").unwrap();
        assert!(pat_issues.matches(&ResourceUri::parse("vv://issue/i1").unwrap()));
        assert!(!pat_issues.matches(&ResourceUri::parse("vv://issue/i1/delivery").unwrap()));

        let pat_note_tree = ResourcePattern::parse("note/n1/**").unwrap();
        assert!(pat_note_tree.matches(&ResourceUri::parse("vv://note/n1").unwrap()));
        assert!(pat_note_tree.matches(&ResourceUri::parse("vv://note/n1/blocks/b1").unwrap()));
        assert!(!pat_note_tree.matches(&ResourceUri::parse("vv://note/n2").unwrap()));
    }
}
