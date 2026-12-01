macro_rules! endpoints {
    ($cb:path $(, $($extra:tt)*)?) => {
        $cb! {
            $($($extra)*)?
            default_module: "media",
            MediaDialogueCreate "media.dialogue.create" (MediaSpeakersRequest) -> (MediaAudioJob) { can: [User, Orchestrator] },
            MediaVoiceDesignCreate "media.voiceDesign.create" (MediaVoiceDesignRequest) -> (MediaAudioJob) { can: [User, Orchestrator] },
            MediaCloneCreate "media.clone.create" (MediaCloneRequest) -> (MediaAudioJob) { can: [User] },
            MediaTranscriptionCreate "media.transcription.create" (MediaTranscriptionRequest) -> (MediaAudioJob) { can: [User] },
            MediaAudioResume "media.audio.resume" (MediaJobRequest) -> (MediaAudioJob) { about: ["id"], can: [User] },
            MediaAudioPreviewCleanup "media.audio.previewCleanup" (MediaJobRequest) -> (Preview) { about: ["id"], can: [User] },
            MediaAudioCleanup "media.audio.cleanup" (MediaJobRequest) -> (MediaAudioJob) { about: ["id"], can: [User], dry_run: "media.audio.previewCleanup" },
            MediaInputCreate "media.input.create" (MediaInputRequest) -> (MediaInput) { can: [User] },
            /// A kept attachment (a library item) taken as an input, checked as an upload is.
            MediaInputAdopt "media.input.adopt" (MediaInputAdoptInput) -> (MediaInput) { can: [User] },
            MediaInputList "media.input.list" () -> (Vec<MediaInput>) { can: [User] },
            MediaInputDelete "media.input.delete" (MediaJobRequest) -> () { about: ["id"], can: [User], dry_run: "media.input.previewDelete" },
            MediaInputPreviewDelete "media.input.previewDelete" (MediaJobRequest) -> (Preview) { about: ["id"], can: [User] },
            MediaImageCreate "media.image.create" (MediaImageRequest) -> (MediaImageJob) { can: [User, Orchestrator, Session] },
            MediaUnderstandingCreate "media.understanding.create" (MediaUnderstandingRequest) -> (MediaUnderstandingJob) { can: [User] },
            MediaUnderstandingAuthorize "media.understanding.authorize" (MediaUnderstandingAuthorizationRequest) -> (MediaUnderstandingJob) { about: ["id"], can: [User] },
            MediaUnderstandingStart "media.understanding.start" (MediaJobRequest) -> (MediaUnderstandingJob) { about: ["id"], can: [Orchestrator] },
            MediaSpeechCreate "media.speech.create" (MediaSpeechRequest) -> (MediaSpeechJob) { can: [User, Orchestrator] },
            MediaSpeechResume "media.speech.resume" (MediaJobRequest) -> (MediaSpeechJob) { about: ["id"], can: [User] },
            MediaUnderstandingCleanup "media.understanding.cleanup" (MediaJobRequest) -> (MediaUnderstandingJob) { about: ["id"], can: [User] },
            MediaJobGet "media.job.get" (MediaJobRequest) -> (MediaJob) { about: ["id"], can: [User, Orchestrator, Session] },
            MediaJobCancel "media.job.cancel" (MediaJobRequest) -> (MediaJob) { about: ["id"], can: [User, Orchestrator, Session] },
            MediaJobPreviewRelease "media.job.previewRelease" (MediaJobRequest) -> (Preview) { about: ["id"], can: [User] },
            MediaJobRelease "media.job.release" (MediaJobRequest) -> (MediaJob) { about: ["id"], can: [User], dry_run: "media.job.previewRelease" },
            MediaJobDownload "media.job.download" (MediaJobRequest) -> (MediaJob) { about: ["id"], can: [User, Orchestrator, Session] },
            MediaJobList "media.job.list" () -> (Vec<MediaJob>) { can: [User, Orchestrator, Session] },
            /// Newest first.
            LibraryItemList "library.item.list" (LibraryListRequest) -> (LibraryItems) { can: [User, Remote, Orchestrator, Session] },
            LibraryItemAdd "library.item.add" (LibraryAddRequest) -> (LibraryItem) { can: [User, Remote, Orchestrator, Session] },
            /// Only the item goes: a message that has the file still opens it.
            LibraryItemDelete "library.item.delete" (LibraryItemDeleteInput) -> () { about: ["id"], can: [User, Remote], dry_run: "library.item.previewDelete" },
            LibraryItemPreviewDelete "library.item.previewDelete" (LibraryItemDeleteInput) -> (Preview) { about: ["id"], can: [User, Remote] },
        }
    };
}
pub(super) use endpoints;

endpoints!(crate::wire::define_endpoint_module);
