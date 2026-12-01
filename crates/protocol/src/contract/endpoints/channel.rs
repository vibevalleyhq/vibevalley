macro_rules! endpoints {
    ($cb:path $(, $($extra:tt)*)?) => {
        $cb! {
            $($($extra)*)?
            default_module: "channel",
            ChannelMessageSend "channel.message.send" (SayRequest) -> () { about: ["id"], can: [User, Remote, Session] },
            ChannelCreate "channel.create" (ChannelRequest) -> (String) { can: [User, Remote, Orchestrator] },
            ChannelUpdate "channel.update" (ChannelUpdateInput) -> () { about: ["id"], can: [User, Remote, Orchestrator] },
            /// What deleteTask would do, refused as it would be; nothing changes.
            ChannelMessageList "channel.message.list" (ChannelMessageListInput) -> (Vec<ChatMessage>) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            ChannelMarkRead "channel.markRead" (ChannelMarkReadInput) -> () { about: ["id"], can: [User, Remote] },
            /// The user's own words, changed; nobody is told again.
            ChannelMessageUpdate "channel.message.update" (MessageEdit) -> (ChatMessage) { about: ["id"], can: [User, Remote] },
            /// Any message: its words go, its number stays, and what it still had to hand is dropped.
            ChannelMessageDelete "channel.message.delete" (ChannelMessageDeleteInput) -> () { about: ["id"], can: [User, Remote], dry_run: "channel.message.previewDelete" },
            /// What channel.message.delete would do, refused as it would be; nothing changes.
            ChannelMessagePreviewDelete "channel.message.previewDelete" (ChannelMessageDeleteInput) -> (Preview) { about: ["id"], can: [User, Remote] },
            ChannelMessageSearch "channel.message.search" (MessageSearch) -> (Vec<MessageHit>) { can: [User, Remote] },
            /// The user's reaction on or off; as it already is, nothing changes.
            ChannelReactionSet "channel.reaction.set" (ReactionSet) -> (ChatMessage) { about: ["id"], can: [User, Remote] },
            /// The message pinned or not; as it already is, nothing changes.
            ChannelPinSet "channel.pin.set" (ChannelPinSetInput) -> (ChatMessage) { about: ["id"], can: [User, Remote] },
            /// A channel's pinned messages, newest pinned first.
            ChannelPinList "channel.pin.list" (ChannelPinListInput) -> (Vec<ChatMessage>) { about: ["id"], can: [User, Remote] },
            /// The thread under a message, made if it has none: its id. requestKey: as IssueRequest's.
            ChannelThreadCreate "channel.thread.create" (ChannelThreadCreateInput) -> (String) { about: ["id"], can: [User, Remote] },
            /// Out of the sidebar and the thread lists (on), or back. its messages and address stay.
            ChannelArchiveSet "channel.archive.set" (OnSet) -> () { about: ["id"], can: [User, Remote] },
            /// A channel nothing points at any more, with its threads and messages.
            ChannelDelete "channel.delete" (ChannelPinListInput) -> () { about: ["id"], can: [User, Remote], dry_run: "channel.previewDelete" },
            /// What channel.delete would do, refused as it would be; nothing changes.
            ChannelPreviewDelete "channel.previewDelete" (ChannelPinListInput) -> (Preview) { about: ["id"], can: [User, Remote] },
            /// The user's direct channel with a helper profile (or another participant), made if there is none: its id.
            ChannelDirectCreate "channel.direct.create" (ChannelDirectCreateInput) -> (String) { about: ["agent"], can: [User, Remote] },
            ChannelNotifySet "channel.notify.set" (NotifyRequest) -> () { about: ["id"], can: [User, Remote] },
            /// The user's read moved back to just before this message.
            ChannelMarkUnread "channel.markUnread" (ChannelMarkUnreadInput) -> () { about: ["id"], can: [User, Remote] },
            /// Every channel and direct channel, the default first.
            ChannelList "channel.list" () -> (Vec<Channel>) { can: [User, Remote, Orchestrator] },
            /// The places the caller has not read all of, the newest first.
            ChannelUnreadList "channel.unread.list" () -> (Vec<ChannelUnread>) { can: [User, Remote, Session] },
        }
    };
}
pub(super) use endpoints;

endpoints!(crate::wire::define_endpoint_module);
