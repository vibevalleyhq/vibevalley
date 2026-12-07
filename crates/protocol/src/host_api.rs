//! What the native shell answers and pushes to a hosted page, each declared once with its Rust type:
//! - [`HOST_ENDPOINTS`]: the `host.*` ops the shell answers (not the server; not in the server's capability tables),
//!   with a [`host_ops`] marker per op so a reply is checked against its result type ([`crate::Envelope::answer`]);
//! - [`HOST_FRAMES`]: the frames a view reads as `frame:<name>` (each `{ rev, data }`), with [`host_frames`] markers;
//! - [`HOST_EVENTS`]: the events a view hears by name, with [`host_events`] markers.
//!
//! The TypeScript side (`OpTypes`, `api.host.*`, `HostFrameTypes`, `HostEventTypes`) is generated from these tables.

use serde::Serialize;
use serde::de::DeserializeOwned;

#[cfg(test)]
use crate::wire::Op;
use crate::wire::{Caller, Endpoint};

/// A frame the shell pushes to a hosted view as `frame:<NAME>`.
pub trait HostFrame {
    const NAME: &'static str;
    type Data: Serialize;
}

/// An event the shell sends a hosted view under `NAME`.
pub trait HostEvent {
    const NAME: &'static str;
    type Data: Serialize + DeserializeOwned;
}

/// One row of [`HOST_FRAMES`] or [`HOST_EVENTS`]: its name, what it is, and its data's Rust type (`()`: `null`).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct HostPushSpec {
    pub name: &'static str,
    pub doc: &'static str,
    pub data: &'static str,
}

macro_rules! type_name {
    () => {
        None
    };
    ($($t:tt)+) => {
        Some(stringify!($($t)+))
    };
}

macro_rules! type_or_unit {
    () => { () };
    ($($t:tt)+) => { $($t)+ };
}

macro_rules! host_endpoints {
    ($( $(#[doc = $doc:literal])* $marker:ident $op:literal ($($input:tt)*) -> ($($result:tt)*); )*) => {
        /// Every `host.*` op, in the order the shell documents them.
        pub const HOST_ENDPOINTS: &[Endpoint] = &[$(
            Endpoint {
                op: $op,
                doc: concat!("" $(, $doc)*),
                module: "host",
                about: &[],
                can: &[Caller::User],
                dry_run: None,
                input: type_name!($($input)*),
                result: type_name!($($result)*),
            },
        )*];

        /// Each host op as a type: its name, input and result.
        pub mod host_ops {
            $(pub struct $marker;)*
        }

        // Outside the marker module, so a marker never shadows the type of the same name.
        const _: () = {
            use crate::*;
            $(
                impl Op for host_ops::$marker {
                    const NAME: &'static str = $op;
                    type Input = type_or_unit!($($input)*);
                    type Result = type_or_unit!($($result)*);
                }
            )*
        };
    };
}

macro_rules! host_pushes {
    ($table:ident, $module:ident, $trait:ident; $( $(#[doc = $doc:literal])* $marker:ident $name:literal ($($data:tt)+); )*) => {
        pub const $table: &[HostPushSpec] = &[$(
            HostPushSpec { name: $name, doc: concat!("" $(, $doc)*), data: stringify!($($data)+) },
        )*];

        pub mod $module {
            $(pub struct $marker;)*
        }

        const _: () = {
            use crate::*;
            $(
                impl $trait for $module::$marker {
                    const NAME: &'static str = $name;
                    type Data = $($data)+;
                }
            )*
        };
    };
}

host_endpoints! {
    /// What the host is and the settings it keeps.
    Info "host.info" () -> (HostInfo);
    UpdateState "host.updateState" () -> (UpdateState);
    /// Starts a check in the background and answers with the state it moved to.
    UpdateCheck "host.updateCheck" () -> (UpdateState);
    /// Restarts into the downloaded version.
    UpdateInstall "host.updateInstall" () -> ();
    CliState "host.cliState" () -> (HostCommandLineState);
    CliInstall "host.cliInstall" () -> (HostCommandLineState);
    CliRemove "host.cliRemove" () -> (HostCommandLineState);
    CliReplace "host.cliReplace" () -> (HostCommandLineState);
    Font "host.font" (HostFontPayload) -> (HostFontSettings);
    Notify "host.notify" (HostNotifyPayload) -> ();
    Tray "host.tray" (HostTrayPayload) -> ();
    Locale "host.locale" (Locale) -> ();
    /// Shows an absolute path in Finder.
    Reveal "host.reveal" (String) -> ();
    Theme "host.theme" (HostThemeChoice) -> ();
    Motion "host.motion" (HostMotionChoice) -> ();
    Island "host.island" (HostIslandPayload) -> (HostIslandSettings);
    /// A terminal pane at `cwd` (a worktree, repo, session's or issue's directory), optionally running `command`.
    OpenTerminal "host.openTerminal" (HostOpenTerminalPayload) -> (HostOpenedTerminal);
    OpenUrl "host.openUrl" (HostOpenUrlPayload) -> ();
    /// An absolute path in the system's default app, or a file of a worktree in the editor.
    OpenFile "host.openFile" (HostOpenFilePayload) -> ();
    /// The native file picker: the chosen file, or null when canceled.
    PickFile "host.pickFile" () -> (Option<HostLocalFile>);
    /// The native folder picker: the chosen directory, or null when canceled.
    PickFolder "host.pickFolder" () -> (Option<HostLocalFolder>);
    SaveFile "host.saveFile" (HostSaveFilePayload) -> (HostSavedFile);
    SpeechState "host.speechState" (HostIdPayload) -> (HostSpeechAudioState);
    SpeechStart "host.speechStart" (HostIdPayload) -> (HostSpeechAudioState);
    SpeechStop "host.speechStop" (HostIdPayload) -> (HostSpeechAudioState);
    AsrState "host.asrState" (HostIdPayload) -> (HostAsrState);
    AsrStart "host.asrStart" (HostIdPayload) -> (HostAsrState);
    AsrStop "host.asrStop" (HostIdPayload) -> (HostAsrState);
    VoiceState "host.voiceState" (HostIdPayload) -> (HostLiveVoiceState);
    VoiceStart "host.voiceStart" (HostIdPayload) -> (HostLiveVoiceState);
    VoiceStop "host.voiceStop" (HostIdPayload) -> (HostLiveVoiceState);
    VoiceMute "host.voiceMute" (HostVoiceMutePayload) -> (HostLiveVoiceState);
    VoiceSay "host.voiceSay" (HostVoiceSayPayload) -> (HostLiveVoiceState);
    PlayAudio "host.playAudio" (HostPlayAudioPayload) -> ();
    /// A named UI sound synthesized and cached in Rust.
    PlaySound "host.playSound" (HostPlaySoundPayload) -> ();
    StopAudio "host.stopAudio" () -> ();
    /// A dropped or picked file's bytes (an absolute path or a file: URL; at most 50 MB).
    ReadFile "host.readFile" (HostReadFilePayload) -> (HostFileBytes);
    /// VibeValley's bundled Papertrails assets root (`assets/`).
    AssetsDir "host.assetsDir" () -> (HostAssetsDir);
    Sha256 "host.sha256" (HostSha256Payload) -> (HostHex);
    RandomBytes "host.randomBytes" (HostRandomBytesPayload) -> (HostHex);
    Qr "host.qr" (HostQrPayload) -> (QrMatrix);
    AppletList "host.appletList" () -> (Vec<NoteAppletInfo>);
    AppletInstall "host.appletInstall" (HostAppletInstallPayload) -> (NoteAppletInfo);
    AppletUninstall "host.appletUninstall" (HostAppletIdPayload) -> (AppletRemoveResult);
    AppletOpen "host.appletOpen" (HostAppletIdPayload) -> (AppletOpenResult);
    /// The visible web view as an image, or null when there is none to capture.
    CaptureWebView "host.captureWebView" (HostCaptureWebViewPayload) -> (Option<HostCapturedImage>);
    /// The VDP endpoints of the VibeValley processes on this machine.
    VdpDiscover "host.vdpDiscover" (HostVdpDiscoverPayload) -> (Vec<VdpEndpointInfo>);
    /// One VDP command sent to another process: its result as that process answered it.
    VdpCall "host.vdpCall" (HostVdpCallPayload) -> (VdpCallResult);
    ConnectionState "host.connectionState" () -> (DesktopConnectionSnapshot);
    ConnectionSave "host.connectionSave" (ConnectionSaveRequest) -> (DesktopConnectionSnapshot);
    ConnectionReset "host.connectionReset" () -> (DesktopConnectionSnapshot);
    /// Files changed in a specific commit of the active repository.
    CodeCommitFiles "host.codeCommitFiles" (HostCodeCommitFilesPayload) -> (Vec<HostGitFileRow>);
    /// Fuzzy file search over the active repository index for `/code`.
    CodeSearchFiles "host.codeSearchFiles" (HostCodeSearchFilesPayload) -> (Vec<HostPaletteFileMatch>);
    /// Returns the default workspace videos root (`<work_root>/videos`) and any existing projects in it.
    VideoDefaultRoot "host.videoDefaultRoot" () -> (HostVideoDefaultRoot);
    /// Scans a local directory-based Dolly video project for `/video`.
    VideoScan "host.videoScan" (HostVideoScanPayload) -> (HostVideoProject);
    /// Scaffolds a fresh local Dolly video project folder (`dolly.json` + starter scenes) for `/video`.
    VideoInit "host.videoInit" (HostVideoInitPayload) -> (HostVideoProject);
    /// Reads a UTF-8 file confined inside a local Dolly video project directory.
    VideoReadFile "host.videoReadFile" (HostVideoReadFilePayload) -> (HostVideoFileContent);
    /// Writes a UTF-8 file confined inside a local Dolly video project directory.
    VideoWriteFile "host.videoWriteFile" (HostVideoWriteFilePayload) -> (HostVideoWriteResult);
    /// Exports a deterministic SVG frame of a Dolly project scene via `v-dolly`.
    VideoExportFrame "host.videoExportFrame" (HostVideoExportFramePayload) -> (HostVideoExportResult);
    /// Renders and encodes a Dolly video project or scene to a native H.264 `.mp4` via Apple `AVAssetWriter`.
    VideoExportMp4 "host.videoExportMp4" (HostVideoExportMp4Payload) -> (HostVideoExportResult);
}

host_pushes! {
    HOST_FRAMES, host_frames, HostFrame;
    /// The workspace rail: projects, their worktrees and tabs.
    Rail "rail" (HostRailFrame);
    /// The active project's file tree.
    Files "files" (HostFileTreeFrame);
    /// The active project's Git panel.
    Git "git" (HostGitPanelFrame);
    /// The command palette's mode, query and items.
    Palette "palette" (HostPaletteFrame);
    /// The farm phone's calls.
    Calls "calls" (HostFarmCalls);
    /// The farm phone was tapped open: how many taps so far.
    Unfold "unfold" (u32);
    /// Whether the docked devtools overlay is open.
    DevToolsVisible "devtools_visible" (HostDevToolsVisibility);
    /// The devtools element picker.
    Inspector "inspector" (HostInspectorFrame);
}

host_pushes! {
    HOST_EVENTS, host_events, HostEvent;
    Locale "locale" (Locale);
    Motion "motion" (HostMotionChoice);
    /// The workbench should show this route.
    Route "route" (String);
    /// A sound the farm asks the workbench to play.
    FarmSound "farm-sound" (HostSoundName);
    /// The repositories changed: read them again.
    ReposChanged "repos-changed" (());
    UpdateState "update_state" (UpdateState);
    FarmKeyUp "farm-key-up" (HostFarmKey);
    /// A VDP UI request for the page's probe to answer.
    VdpUiRequest "vdp_ui_req" (VdpUiRequest);
    VdpUiConfig "vdp_ui_config" (VdpUiConfig);
}

/// The host op named `op`.
pub fn host_endpoint(op: &str) -> Option<&'static Endpoint> {
    HOST_ENDPOINTS.iter().find(|e| e.op == op)
}

#[cfg(test)]
mod tests {
    use std::collections::HashSet;

    use super::*;

    #[test]
    fn host_tables_name_each_op_frame_and_event_once() {
        for names in [
            HOST_ENDPOINTS.iter().map(|e| e.op).collect::<Vec<_>>(),
            HOST_FRAMES.iter().map(|f| f.name).collect(),
            HOST_EVENTS.iter().map(|e| e.name).collect(),
        ] {
            let mut seen = HashSet::new();
            for n in names {
                assert!(seen.insert(n), "{n} is declared twice");
            }
        }
        assert!(HOST_ENDPOINTS.iter().all(|e| e.op.starts_with("host.")));
        assert_eq!(<host_ops::ReadFile as Op>::NAME, "host.readFile");
    }
}
