use std::collections::BTreeSet;

use vibevalley_protocol::resource::{AbsentKind, PullSection};
use vibevalley_protocol::vdp::{VdpLogLevel, VdpMouseButton, VdpMouseEventKind, VdpScreenshotTarget, VdpTargetKind};
use vibevalley_protocol::wire::{Caller, WireEnum};
use vibevalley_protocol::{
    AcceptancePreset, AcceptanceResult, AcceptanceRowKind, AchievementCategory, ActWords, ActorKind, AgentExecutionMode, AgentProblemLevel, AgentRole,
    AgentTemplateSource, BadgeTone, BaseColumnKind, BaseFilterConjunction, BaseFilterOp, BaseGalleryAspectRatio, BaseGalleryCardSize, BaseGalleryFit,
    BaseMutateOp, BaseRowDensity, BaseSummaryOp, BaseTemplateKind, BaseViewKind, BoardTextTokenKind, BranchCheck, BranchPublicationState, Build, CallState,
    CalloutTone, ChannelType, ChartKind, ColumnAlign, CompareAnnotationSide, CompareAnnotationTone, ConnectorID, ConnectorState, Crop, DailyTaskKind,
    DebugTimelineLane, DebugTrajectoryKind, Deliverable, EntityKind, EvidenceSide, Feature, GitHubAuthMode, Head, HumanPauseSource, InboxKind, IssueAct,
    IssueCanceled, IssueCardKind, IssueLane, IssuePromptKind, IssueReportMemoryScope, IssueScope, IssueStageKind, IssueStatus, IssueStatusTone, JobKind,
    KeySource, KpiTone, Landing, LedgerEntryMomentKind, LibraryFileKind, LibraryOriginKind, LibrarySort, LinkOrigin, Locale, MachineInputKind, MachinePlatform,
    MachineStatus, MandateStrength, McpHostId, McpServerTransportKind, McpTransportKind, MediaAnnotationKind, MediaAnnotationSeverity, MediaAnnotationSide,
    MediaAnnotationStatus, MediaAudioFormat, MediaAudioMetadataSource, MediaCleanup, MediaImageFormat, MediaImageJobKind, MediaInputKind, MediaInputPhase,
    MediaKind, MediaPhase, MediaSpeechJobKind, MediaUnderstandingJobKind, MediaUnderstandingPhase, MediaUnderstandingResultIncompleteReason,
    MediaUnderstandingStatus, MemoryKind, MemorySourceKind, MessageKind, MilestoneKind, Missing, ModelCapability, NoteExportPreset, NoteFileEncoding,
    NotePresenceKind, NoteType, NoticeLevel, Notify, OrchestratorLook, Outcome, Outfit, PersonaMode, PhaseKind, PhaseTone, Priority, ProviderConnectionAdapter,
    ProviderScene, ProviderVerificationStatus, PublishPlatform, PullRequestState, RelationKind, RemotePlatform, ResumeCondition, RetroWindow,
    ReviewSyncDirection, RunTriggerKind, RuntimeCapability, SessionAction, SessionClose, SessionController, SessionEventType, SessionOption,
    SessionPermissionDecision, SessionPermissionMode, SessionSwarmMemberState, SessionSwarmRole, ShopItemKind, SliceKind, Species, StuckReason, SubjectKind,
    SuggestionEventKind, SuggestionStatus, TemplateCategory, TodoStepStatus, ToolAction, ToolConnectionStatus, Toolset, TrajectoryWaterfallLane, VerifyMethod,
    Via, WebSearchEngine, all_issue_status_specs, all_phase_specs,
};
#[cfg(feature = "host")]
use vibevalley_protocol::{
    DesktopConnectionMode, DesktopConnectionSource, HostCapability, HostIslandAgentVisibility, HostIslandCompactStyle, HostIslandTriggerMode, HostMotionChoice,
    HostOpeningPhase, HostPaletteMode, HostPanel, HostRailRunningState, HostSoundName, HostThemeChoice,
};

fn assert_wire_enum_roundtrip<E: WireEnum>() {
    assert!(!E::ALL_SLICE.is_empty(), "WireEnum ALL_SLICE must not be empty");
    let mut seen = BTreeSet::new();
    for &variant in E::ALL_SLICE {
        let wire = variant.wire_str();
        assert!(seen.insert(wire), "duplicate wire string {wire:?}");
        let json = serde_json::to_value(variant).expect("serialize wire enum");
        assert_eq!(json, serde_json::Value::String(wire.to_owned()), "serde != as_str for {variant:?}");
        let back: E = serde_json::from_value(json).expect("deserialize wire enum");
        assert_eq!(back, variant, "serde roundtrip failed for {variant:?}");
        assert_eq!(E::from_wire_str(wire), Some(variant), "from_wire_str failed for {wire:?}");
        assert_eq!(wire.parse::<E>(), Ok(variant), "FromStr failed for {wire:?}");
    }
    assert!(E::from_wire_str("__never_a_valid_wire_variant__").is_none());
    assert!("__never_a_valid_wire_variant__".parse::<E>().is_err());
}

#[test]
fn every_wire_enum_roundtrips_with_serde_and_from_str() {
    assert_wire_enum_roundtrip::<SessionAction>();
    assert_wire_enum_roundtrip::<SessionEventType>();
    assert_wire_enum_roundtrip::<ToolAction>();
    assert_wire_enum_roundtrip::<PhaseKind>();
    assert_wire_enum_roundtrip::<PhaseTone>();
    assert_wire_enum_roundtrip::<IssueStatus>();
    assert_wire_enum_roundtrip::<IssueStatusTone>();
    assert_wire_enum_roundtrip::<MachinePlatform>();
    assert_wire_enum_roundtrip::<MachineStatus>();
    assert_wire_enum_roundtrip::<ProviderScene>();
    assert_wire_enum_roundtrip::<AgentProblemLevel>();
    assert_wire_enum_roundtrip::<PersonaMode>();
    assert_wire_enum_roundtrip::<Toolset>();
    assert_wire_enum_roundtrip::<Species>();
    assert_wire_enum_roundtrip::<Outfit>();
    assert_wire_enum_roundtrip::<Build>();
    assert_wire_enum_roundtrip::<Head>();
    assert_wire_enum_roundtrip::<OrchestratorLook>();
    assert_wire_enum_roundtrip::<TemplateCategory>();
    assert_wire_enum_roundtrip::<AgentExecutionMode>();
    assert_wire_enum_roundtrip::<AgentTemplateSource>();
    assert_wire_enum_roundtrip::<MessageKind>();
    assert_wire_enum_roundtrip::<Notify>();
    assert_wire_enum_roundtrip::<ChannelType>();
    assert_wire_enum_roundtrip::<SubjectKind>();
    assert_wire_enum_roundtrip::<ActorKind>();
    assert_wire_enum_roundtrip::<AgentRole>();
    assert_wire_enum_roundtrip::<Outcome>();
    assert_wire_enum_roundtrip::<KeySource>();
    assert_wire_enum_roundtrip::<Locale>();
    assert_wire_enum_roundtrip::<CompareAnnotationSide>();
    assert_wire_enum_roundtrip::<CompareAnnotationTone>();
    assert_wire_enum_roundtrip::<ConnectorID>();
    assert_wire_enum_roundtrip::<ConnectorState>();
    assert_wire_enum_roundtrip::<SliceKind>();
    assert_wire_enum_roundtrip::<NoticeLevel>();
    assert_wire_enum_roundtrip::<RetroWindow>();
    assert_wire_enum_roundtrip::<DebugTimelineLane>();
    assert_wire_enum_roundtrip::<DebugTrajectoryKind>();
    assert_wire_enum_roundtrip::<AchievementCategory>();
    assert_wire_enum_roundtrip::<ShopItemKind>();
    assert_wire_enum_roundtrip::<DailyTaskKind>();
    assert_wire_enum_roundtrip::<Crop>();
    assert_wire_enum_roundtrip::<BadgeTone>();
    assert_wire_enum_roundtrip::<LedgerEntryMomentKind>();
    #[cfg(feature = "host")]
    {
        assert_wire_enum_roundtrip::<HostPanel>();
        assert_wire_enum_roundtrip::<HostRailRunningState>();
        assert_wire_enum_roundtrip::<HostPaletteMode>();
        assert_wire_enum_roundtrip::<HostThemeChoice>();
        assert_wire_enum_roundtrip::<HostMotionChoice>();
        assert_wire_enum_roundtrip::<HostOpeningPhase>();
        assert_wire_enum_roundtrip::<DesktopConnectionMode>();
        assert_wire_enum_roundtrip::<DesktopConnectionSource>();
        assert_wire_enum_roundtrip::<HostSoundName>();
        assert_wire_enum_roundtrip::<HostIslandTriggerMode>();
        assert_wire_enum_roundtrip::<HostIslandCompactStyle>();
        assert_wire_enum_roundtrip::<HostIslandAgentVisibility>();
        assert_wire_enum_roundtrip::<HostCapability>();
    }
    assert_wire_enum_roundtrip::<Caller>();
    assert_wire_enum_roundtrip::<AcceptanceRowKind>();
    assert_wire_enum_roundtrip::<VerifyMethod>();
    assert_wire_enum_roundtrip::<PullSection>();
    assert_wire_enum_roundtrip::<AbsentKind>();
    assert_wire_enum_roundtrip::<VdpTargetKind>();
    assert_wire_enum_roundtrip::<VdpScreenshotTarget>();
    assert_wire_enum_roundtrip::<VdpMouseEventKind>();
    assert_wire_enum_roundtrip::<VdpMouseButton>();
    assert_wire_enum_roundtrip::<VdpLogLevel>();
    assert_wire_enum_roundtrip::<AcceptancePreset>();
    assert_wire_enum_roundtrip::<EvidenceSide>();
    assert_wire_enum_roundtrip::<SessionOption>();
    assert_wire_enum_roundtrip::<CalloutTone>();
    assert_wire_enum_roundtrip::<KpiTone>();
    assert_wire_enum_roundtrip::<ChartKind>();
    assert_wire_enum_roundtrip::<ColumnAlign>();
    assert_wire_enum_roundtrip::<MediaKind>();
    assert_wire_enum_roundtrip::<BaseColumnKind>();
    assert_wire_enum_roundtrip::<BaseViewKind>();
    assert_wire_enum_roundtrip::<BaseRowDensity>();
    assert_wire_enum_roundtrip::<BaseSummaryOp>();
    assert_wire_enum_roundtrip::<BaseFilterOp>();
    assert_wire_enum_roundtrip::<BaseFilterConjunction>();
    assert_wire_enum_roundtrip::<BaseGalleryAspectRatio>();
    assert_wire_enum_roundtrip::<BaseGalleryFit>();
    assert_wire_enum_roundtrip::<BaseGalleryCardSize>();
    assert_wire_enum_roundtrip::<BaseTemplateKind>();
    assert_wire_enum_roundtrip::<BaseMutateOp>();
    assert_wire_enum_roundtrip::<InboxKind>();
    assert_wire_enum_roundtrip::<Landing>();
    assert_wire_enum_roundtrip::<IssueCanceled>();
    assert_wire_enum_roundtrip::<Priority>();
    assert_wire_enum_roundtrip::<IssueScope>();
    assert_wire_enum_roundtrip::<PullRequestState>();
    assert_wire_enum_roundtrip::<AcceptanceResult>();
    assert_wire_enum_roundtrip::<IssueStageKind>();
    assert_wire_enum_roundtrip::<StuckReason>();
    assert_wire_enum_roundtrip::<IssueAct>();
    assert_wire_enum_roundtrip::<ActWords>();
    assert_wire_enum_roundtrip::<MilestoneKind>();
    assert_wire_enum_roundtrip::<Deliverable>();
    assert_wire_enum_roundtrip::<MandateStrength>();
    assert_wire_enum_roundtrip::<HumanPauseSource>();
    assert_wire_enum_roundtrip::<ResumeCondition>();
    assert_wire_enum_roundtrip::<IssueReportMemoryScope>();
    assert_wire_enum_roundtrip::<IssueLane>();
    assert_wire_enum_roundtrip::<IssueCardKind>();
    assert_wire_enum_roundtrip::<IssuePromptKind>();
    assert_wire_enum_roundtrip::<MachineInputKind>();
    assert_wire_enum_roundtrip::<MediaAudioFormat>();
    assert_wire_enum_roundtrip::<MediaPhase>();
    assert_wire_enum_roundtrip::<MediaAudioMetadataSource>();
    assert_wire_enum_roundtrip::<MediaInputKind>();
    assert_wire_enum_roundtrip::<MediaInputPhase>();
    assert_wire_enum_roundtrip::<MediaImageFormat>();
    assert_wire_enum_roundtrip::<MediaImageJobKind>();
    assert_wire_enum_roundtrip::<MediaUnderstandingStatus>();
    assert_wire_enum_roundtrip::<MediaUnderstandingResultIncompleteReason>();
    assert_wire_enum_roundtrip::<MediaUnderstandingJobKind>();
    assert_wire_enum_roundtrip::<MediaUnderstandingPhase>();
    assert_wire_enum_roundtrip::<MediaCleanup>();
    assert_wire_enum_roundtrip::<MediaSpeechJobKind>();
    assert_wire_enum_roundtrip::<JobKind>();
    assert_wire_enum_roundtrip::<LibraryOriginKind>();
    assert_wire_enum_roundtrip::<LibraryFileKind>();
    assert_wire_enum_roundtrip::<LibrarySort>();
    assert_wire_enum_roundtrip::<MemoryKind>();
    assert_wire_enum_roundtrip::<NoteType>();
    assert_wire_enum_roundtrip::<NoteFileEncoding>();
    assert_wire_enum_roundtrip::<NoteExportPreset>();
    assert_wire_enum_roundtrip::<SuggestionStatus>();
    assert_wire_enum_roundtrip::<SuggestionEventKind>();
    assert_wire_enum_roundtrip::<NotePresenceKind>();
    assert_wire_enum_roundtrip::<EntityKind>();
    assert_wire_enum_roundtrip::<RelationKind>();
    assert_wire_enum_roundtrip::<LinkOrigin>();
    assert_wire_enum_roundtrip::<MediaAnnotationKind>();
    assert_wire_enum_roundtrip::<MediaAnnotationSeverity>();
    assert_wire_enum_roundtrip::<MediaAnnotationStatus>();
    assert_wire_enum_roundtrip::<MediaAnnotationSide>();
    assert_wire_enum_roundtrip::<ReviewSyncDirection>();
    assert_wire_enum_roundtrip::<ModelCapability>();
    assert_wire_enum_roundtrip::<ProviderConnectionAdapter>();
    assert_wire_enum_roundtrip::<WebSearchEngine>();
    assert_wire_enum_roundtrip::<ProviderVerificationStatus>();
    assert_wire_enum_roundtrip::<RemotePlatform>();
    assert_wire_enum_roundtrip::<GitHubAuthMode>();
    assert_wire_enum_roundtrip::<PublishPlatform>();
    assert_wire_enum_roundtrip::<BranchCheck>();
    assert_wire_enum_roundtrip::<BranchPublicationState>();
    assert_wire_enum_roundtrip::<RuntimeCapability>();
    assert_wire_enum_roundtrip::<Via>();
    assert_wire_enum_roundtrip::<McpHostId>();
    assert_wire_enum_roundtrip::<McpTransportKind>();
    assert_wire_enum_roundtrip::<McpServerTransportKind>();
    assert_wire_enum_roundtrip::<SessionClose>();
    assert_wire_enum_roundtrip::<ToolConnectionStatus>();
    assert_wire_enum_roundtrip::<SessionController>();
    assert_wire_enum_roundtrip::<SessionPermissionMode>();
    assert_wire_enum_roundtrip::<SessionPermissionDecision>();
    assert_wire_enum_roundtrip::<RunTriggerKind>();
    assert_wire_enum_roundtrip::<TrajectoryWaterfallLane>();
    assert_wire_enum_roundtrip::<TodoStepStatus>();
    assert_wire_enum_roundtrip::<BoardTextTokenKind>();
    assert_wire_enum_roundtrip::<SessionSwarmRole>();
    assert_wire_enum_roundtrip::<SessionSwarmMemberState>();
    assert_wire_enum_roundtrip::<MemorySourceKind>();
    assert_wire_enum_roundtrip::<Missing>();
    assert_wire_enum_roundtrip::<Feature>();
    assert_wire_enum_roundtrip::<CallState>();
}

#[test]
fn wire_mirror_from_preserves_wire_tags() {
    for action in ToolAction::ALL {
        assert_eq!(SessionAction::from(action).as_str(), action.as_str());
    }
    for status in IssueStatus::ALL {
        assert_eq!(IssueLane::from(status).as_str(), status.as_str());
    }
}

#[test]
fn phase_and_issue_specs_cover_all_variants_in_order() {
    let phase_kinds: Vec<PhaseKind> = all_phase_specs().iter().map(|s| s.kind).collect();
    assert_eq!(phase_kinds, PhaseKind::ALL);
    for kind in PhaseKind::ALL {
        assert_eq!(kind.spec().kind, kind);
        assert_eq!(kind.spec().i18n_key, kind.i18n_key());
    }

    let issue_statuses: Vec<IssueStatus> = all_issue_status_specs().iter().map(|s| s.status).collect();
    assert_eq!(issue_statuses, IssueStatus::ALL);
    for status in IssueStatus::ALL {
        assert_eq!(status.spec().status, status);
    }
}
