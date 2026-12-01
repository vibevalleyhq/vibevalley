macro_rules! endpoints {
    ($cb:path $(, $($extra:tt)*)?) => {
        $cb! {
            $($($extra)*)?
            default_module: "session",
            /// Stops a session's turn; it stays, and a comment starts the next.
            SessionStop "session.stop" (SessionStopInput) -> () { about: ["id"], can: [User, Remote, Orchestrator] },
            SessionList "session.list" (SessionListInput) -> (Vec<Session>) { can: [User, Remote, Orchestrator, Session] },
            SessionGet "session.get" (SessionGetInput) -> (Session) { about: ["id"], can: [User, Remote] },
            /// Its log, oldest first. `run` narrows to one run; cursor fields page history.
            SessionEventList "session.event.list" (SessionEventListInput) -> (SessionEventPage) { about: ["id"], can: [User, Remote] },
            SessionOpenWorkspace "session.openWorkspace" (SessionOpenWorkspaceInput) -> (SessionWorkspace) { can: [User, Remote] },
            /// Closes a direct workspace chat session, aborting any running turn without touching the project directory.
            SessionCloseWorkspace "session.closeWorkspace" (SessionCloseWorkspaceInput) -> () { about: ["id"], can: [User, Remote] },
            /// Starts a turn when idle; steers the current turn when working.
            SessionSend "session.send" (SessionSendInput) -> (Session) { about: ["id"], can: [User, Remote] },
            SessionRespondPermission "session.respondPermission" (SessionRespondPermissionInput) -> () { about: ["id"], can: [User, Remote] },
            SessionRespondInteraction "session.respondInteraction" (SessionRespondInteractionInput) -> () { about: ["id"], can: [User, Remote] },
            SessionSetConfig "session.setConfig" (SessionSetConfigInput) -> (SessionWorkspace) { about: ["id"], can: [User, Remote] },
            SessionChildTranscript "session.childTranscript" (SessionChildTranscriptInput) -> (SessionChildTranscript) { about: ["id"], can: [User, Remote] },
            /// Manually triggers context compaction for a durable or runtime session.
            SessionCompact "session.compact" (SessionCompactInput) -> (SessionCompactResult) { about: ["id"], can: [User, Remote] },
            /// Executes a durable CodeMode JavaScript script in the session's tool context.
            SessionRunCode "session.runCode" (SessionRunCodeInput) -> (SessionRunCodeResult) { about: ["id"], can: [User, Remote] },
            /// Saves the turn begun at a step of a session's log as an eval case with expected behavior.
            SessionEvalCreate "session.eval.create" (SessionEvalRequest) -> (SessionEval) { can: [User, Remote] },
            /// Lists pending durable tool approvals for a session.
            SessionApprovalList "session.approval.list" (SessionApprovalListInput) -> (Vec<SessionApproval>) { about: ["id"], can: [User] },
            /// Approves or rejects a pending durable tool approval for a session.
            SessionApprovalResolve "session.approval.resolve" (SessionApprovalResolveInput) -> () { about: ["id", "taskId", "toolCallId"], can: [User] },
        }
    };
}
pub(super) use endpoints;

endpoints!(crate::wire::define_endpoint_module);
