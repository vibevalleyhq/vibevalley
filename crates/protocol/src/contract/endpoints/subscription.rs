use crate::wire::{Caller, SubscriptionSpec};

mod t {
    pub use crate::contract::*;
}

macro_rules! define_subscriptions {
    (
        $(
            $(#[doc = $doc:literal])*
            $variant:ident {
                name: $name:literal,
                module: $module:literal,
                can: [$($can:ident),* $(,)?],
                payload: $payload:ident,
                event: $event:ident,
            }
        ),* $(,)?
    ) => {
        /// Every server subscription, naming who may subscribe (`can`) and its wire payload/event types.
        pub const SUBSCRIPTIONS: &[SubscriptionSpec] = &[
            $(
                SubscriptionSpec {
                    name: $name,
                    doc: concat!("" $(, $doc)*),
                    module: $module,
                    can: &[$(Caller::$can),*],
                    payload: stringify!($payload),
                    event: stringify!($event),
                },
            )*
        ];

        /// Compile-time exhaustive identifier for every subscription in [`SUBSCRIPTIONS`].
        #[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord)]
        #[repr(usize)]
        pub enum SubscriptionId {
            $(
                $(#[doc = $doc])*
                $variant,
            )*
        }

        impl SubscriptionId {
            /// Every subscription id in the exact order of [`SUBSCRIPTIONS`].
            pub const ALL: &'static [Self] = &[$(Self::$variant,)*];

            /// Maps a wire subscription name (e.g. `"channel.follow"`) to its id.
            pub fn from_name(name: &str) -> Option<Self> {
                match name {
                    $($name => Some(Self::$variant),)*
                    _ => None,
                }
            }

            /// Returns the wire subscription name for this id.
            pub const fn as_str(self) -> &'static str {
                match self {
                    $(Self::$variant => $name,)*
                }
            }

            /// Returns the static [`SubscriptionSpec`] metadata for this subscription.
            pub const fn spec(self) -> &'static SubscriptionSpec {
                &SUBSCRIPTIONS[self as usize]
            }
        }

        /// Subscriptions as types: each one's name, allowed callers, payload, and event.
        pub mod subscriptions {
            use super::t;
            use crate::wire::{Caller, Subscription};

            $(
                pub struct $variant;
                impl Subscription for $variant {
                    const NAME: &'static str = $name;
                    const CAN: &'static [Caller] = &[$(Caller::$can),*];
                    type Payload = t::$payload;
                    type Event = t::$event;
                }
            )*
        }
    };
}

define_subscriptions! {
    #[doc = "What changed in a channel after the revision after, then each change from now on, each the message as it now is."]
    ChannelFollow {
        name: "channel.follow",
        module: "channel",
        can: [User, Remote],
        payload: ChannelFollowPayload,
        event: ChannelEvent,
    },
    #[doc = "The turn reports in any channel after the one with this id (by message id, which sorts by time), or the newest when absent, then each report from now on."]
    ChannelReports {
        name: "channel.reports",
        module: "channel",
        can: [User, Remote],
        payload: ChannelReportsPayload,
        event: ChannelEvent,
    },
    #[doc = "A note directory's collaborative file changes after this seq, then each commit from now on."]
    NoteFollow {
        name: "note.follow",
        module: "note",
        can: [User, Remote],
        payload: NoteFollowPayload,
        event: NoteEvent,
    },
    #[doc = "A note's suggestions as they now are, then the whole list after each change."]
    NoteSuggestionFollow {
        name: "note.suggestion.follow",
        module: "note",
        can: [User, Remote],
        payload: NoteSuggestionFollowPayload,
        event: SuggestionEvent,
    },
    #[doc = "A note's ephemeral live presence peers as a snapshot, then incremental upserts and removals."]
    NotePresenceFollow {
        name: "note.presence.follow",
        module: "note",
        can: [User, Remote],
        payload: NotePresenceFollowRequest,
        event: NotePresenceEvent,
    },
    #[doc = "One session's state, pending permissions/interactions, and live trajectory events after afterSeq."]
    SessionWatch {
        name: "session.watch",
        module: "session",
        can: [User, Remote],
        payload: SessionWatchPayload,
        event: SessionWatchEvent,
    },
    IssueWatch {
        name: "issue.watch",
        module: "issue",
        can: [User, Remote],
        payload: IssueGetInput,
        event: IssueWatch,
    },
}

#[cfg(test)]
mod tests {
    use std::collections::HashSet;

    use super::*;

    #[test]
    fn subscription_id_matches_subscriptions_table_exhaustively() {
        assert_eq!(SubscriptionId::ALL.len(), SUBSCRIPTIONS.len());

        let mut seen = HashSet::new();
        for (idx, spec) in SUBSCRIPTIONS.iter().enumerate() {
            let id = SubscriptionId::from_name(spec.name).unwrap_or_else(|| panic!("missing SubscriptionId for {}", spec.name));
            assert_eq!(id, SubscriptionId::ALL[idx], "order mismatch at index {idx} ({})", spec.name);
            assert_eq!(id.as_str(), spec.name);
            assert_eq!(id.spec(), spec);
            assert!(seen.insert(id), "duplicate SubscriptionId for {}", spec.name);
        }

        for &id in SubscriptionId::ALL {
            assert_eq!(SubscriptionId::from_name(id.as_str()), Some(id));
            assert_eq!(id.spec().name, id.as_str());
        }

        assert_eq!(SubscriptionId::from_name(""), None);
        assert_eq!(SubscriptionId::from_name("unknown.subscription"), None);
    }
}
