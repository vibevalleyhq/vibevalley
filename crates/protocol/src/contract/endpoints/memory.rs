macro_rules! endpoints {
    ($cb:path $(, $($extra:tt)*)?) => {
        $cb! {
            $($($extra)*)?
            default_module: "memory",
            /// An agent's memories from the database and its configured sources.
            MemoryList "memory.list" (MemoryListInput) -> (MemoryList) { about: ["agent"], can: [User, Remote] },
            /// What the agent would recall for this repo and input.
            MemoryRecall "memory.recall" (MemoryRecallInput) -> (RecallPreview) { about: ["agent"], can: [User, Remote] },
            MemoryCreate "memory.create" (MemoryCreateInput) -> (Memory) { about: ["agent"], can: [User, Remote, Orchestrator, Session] },
            /// Memories whose words match, from every source the agent has; none named is every profile's.
            MemorySearch "memory.search" (MemorySearchInput) -> (MemorySearch) { can: [User, Remote, Orchestrator, Session] },
            MemoryDelete "memory.delete" (MemoryDeleteInput) -> () { about: ["agent", "memory"], can: [User, Remote], dry_run: "memory.previewDelete" },
            /// What delete would do, refused as it would be; nothing changes.
            MemoryPreviewDelete "memory.previewDelete" (MemoryDeleteInput) -> (Preview) { about: ["agent", "memory"], can: [User, Remote] },
        }
    };
}
pub(super) use endpoints;

endpoints!(crate::wire::define_endpoint_module);
