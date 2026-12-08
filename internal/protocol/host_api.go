package protocol

// HostPushSpec is one row of HostFrames or HostEvents: its name, doc, and its data's type name ("()" for null).
type HostPushSpec struct {
	Name string
	Doc  string
	Data string
}

// HostEndpoints lists every host.* op answered by the native shell, in canonical declaration order.
var HostEndpoints = []Endpoint{
	{Op: "host.info", Doc: "What the host is and the settings it keeps.", Module: "host", Can: []Caller{CallerUser}, Result: "HostInfo"},
	{Op: "host.updateState", Module: "host", Can: []Caller{CallerUser}, Result: "UpdateState"},
	{Op: "host.updateCheck", Doc: "Starts a check in the background and answers with the state it moved to.", Module: "host", Can: []Caller{CallerUser}, Result: "UpdateState"},
	{Op: "host.updateInstall", Doc: "Restarts into the downloaded version.", Module: "host", Can: []Caller{CallerUser}},
	{Op: "host.cliState", Module: "host", Can: []Caller{CallerUser}, Result: "HostCommandLineState"},
	{Op: "host.cliInstall", Module: "host", Can: []Caller{CallerUser}, Result: "HostCommandLineState"},
	{Op: "host.cliRemove", Module: "host", Can: []Caller{CallerUser}, Result: "HostCommandLineState"},
	{Op: "host.cliReplace", Module: "host", Can: []Caller{CallerUser}, Result: "HostCommandLineState"},
	{Op: "host.font", Module: "host", Can: []Caller{CallerUser}, Input: "HostFontPayload", Result: "HostFontSettings"},
	{Op: "host.notify", Module: "host", Can: []Caller{CallerUser}, Input: "HostNotifyPayload"},
	{Op: "host.tray", Module: "host", Can: []Caller{CallerUser}, Input: "HostTrayPayload"},
	{Op: "host.locale", Module: "host", Can: []Caller{CallerUser}, Input: "Locale"},
	{Op: "host.reveal", Doc: "Shows an absolute path in Finder.", Module: "host", Can: []Caller{CallerUser}, Input: "String"},
	{Op: "host.theme", Module: "host", Can: []Caller{CallerUser}, Input: "HostThemeChoice"},
	{Op: "host.motion", Module: "host", Can: []Caller{CallerUser}, Input: "HostMotionChoice"},
	{Op: "host.island", Module: "host", Can: []Caller{CallerUser}, Input: "HostIslandPayload", Result: "HostIslandSettings"},
	{Op: "host.openTerminal", Doc: "A terminal pane at `cwd` (a worktree, repo, session's or issue's directory), optionally running `command`.", Module: "host", Can: []Caller{CallerUser}, Input: "HostOpenTerminalPayload", Result: "HostOpenedTerminal"},
	{Op: "host.openUrl", Module: "host", Can: []Caller{CallerUser}, Input: "HostOpenUrlPayload"},
	{Op: "host.openFile", Doc: "An absolute path in the system's default app, or a file of a worktree in the editor.", Module: "host", Can: []Caller{CallerUser}, Input: "HostOpenFilePayload"},
	{Op: "host.pickFile", Doc: "The native file picker: the chosen file, or null when canceled.", Module: "host", Can: []Caller{CallerUser}, Result: "Option<HostLocalFile>"},
	{Op: "host.pickFolder", Doc: "The native folder picker: the chosen directory, or null when canceled.", Module: "host", Can: []Caller{CallerUser}, Result: "Option<HostLocalFolder>"},
	{Op: "host.saveFile", Module: "host", Can: []Caller{CallerUser}, Input: "HostSaveFilePayload", Result: "HostSavedFile"},
	{Op: "host.speechState", Module: "host", Can: []Caller{CallerUser}, Input: "HostIdPayload", Result: "HostSpeechAudioState"},
	{Op: "host.speechStart", Module: "host", Can: []Caller{CallerUser}, Input: "HostIdPayload", Result: "HostSpeechAudioState"},
	{Op: "host.speechStop", Module: "host", Can: []Caller{CallerUser}, Input: "HostIdPayload", Result: "HostSpeechAudioState"},
	{Op: "host.asrState", Module: "host", Can: []Caller{CallerUser}, Input: "HostIdPayload", Result: "HostAsrState"},
	{Op: "host.asrStart", Module: "host", Can: []Caller{CallerUser}, Input: "HostIdPayload", Result: "HostAsrState"},
	{Op: "host.asrStop", Module: "host", Can: []Caller{CallerUser}, Input: "HostIdPayload", Result: "HostAsrState"},
	{Op: "host.voiceState", Module: "host", Can: []Caller{CallerUser}, Input: "HostIdPayload", Result: "HostLiveVoiceState"},
	{Op: "host.voiceStart", Module: "host", Can: []Caller{CallerUser}, Input: "HostIdPayload", Result: "HostLiveVoiceState"},
	{Op: "host.voiceStop", Module: "host", Can: []Caller{CallerUser}, Input: "HostIdPayload", Result: "HostLiveVoiceState"},
	{Op: "host.voiceMute", Module: "host", Can: []Caller{CallerUser}, Input: "HostVoiceMutePayload", Result: "HostLiveVoiceState"},
	{Op: "host.voiceSay", Module: "host", Can: []Caller{CallerUser}, Input: "HostVoiceSayPayload", Result: "HostLiveVoiceState"},
	{Op: "host.playAudio", Module: "host", Can: []Caller{CallerUser}, Input: "HostPlayAudioPayload"},
	{Op: "host.playSound", Doc: "A named UI sound synthesized and cached in Rust.", Module: "host", Can: []Caller{CallerUser}, Input: "HostPlaySoundPayload"},
	{Op: "host.stopAudio", Module: "host", Can: []Caller{CallerUser}},
	{Op: "host.readFile", Doc: "A dropped or picked file's bytes (an absolute path or a file: URL; at most 50 MB).", Module: "host", Can: []Caller{CallerUser}, Input: "HostReadFilePayload", Result: "HostFileBytes"},
	{Op: "host.assetsDir", Doc: "VibeValley's bundled Papertrails assets root (`assets/`).", Module: "host", Can: []Caller{CallerUser}, Result: "HostAssetsDir"},
	{Op: "host.sha256", Module: "host", Can: []Caller{CallerUser}, Input: "HostSha256Payload", Result: "HostHex"},
	{Op: "host.randomBytes", Module: "host", Can: []Caller{CallerUser}, Input: "HostRandomBytesPayload", Result: "HostHex"},
	{Op: "host.qr", Module: "host", Can: []Caller{CallerUser}, Input: "HostQrPayload", Result: "QrMatrix"},
	{Op: "host.appletList", Module: "host", Can: []Caller{CallerUser}, Result: "Vec<NoteAppletInfo>"},
	{Op: "host.appletInstall", Module: "host", Can: []Caller{CallerUser}, Input: "HostAppletInstallPayload", Result: "NoteAppletInfo"},
	{Op: "host.appletUninstall", Module: "host", Can: []Caller{CallerUser}, Input: "HostAppletIdPayload", Result: "AppletRemoveResult"},
	{Op: "host.appletOpen", Module: "host", Can: []Caller{CallerUser}, Input: "HostAppletIdPayload", Result: "AppletOpenResult"},
	{Op: "host.captureWebView", Doc: "The visible web view as an image, or null when there is none to capture.", Module: "host", Can: []Caller{CallerUser}, Input: "HostCaptureWebViewPayload", Result: "Option<HostCapturedImage>"},
	{Op: "host.vdpDiscover", Doc: "The VDP endpoints of the VibeValley processes on this machine.", Module: "host", Can: []Caller{CallerUser}, Input: "HostVdpDiscoverPayload", Result: "Vec<VdpEndpointInfo>"},
	{Op: "host.vdpCall", Doc: "One VDP command sent to another process: its result as that process answered it.", Module: "host", Can: []Caller{CallerUser}, Input: "HostVdpCallPayload", Result: "VdpCallResult"},
	{Op: "host.connectionState", Module: "host", Can: []Caller{CallerUser}, Result: "DesktopConnectionSnapshot"},
	{Op: "host.connectionSave", Module: "host", Can: []Caller{CallerUser}, Input: "ConnectionSaveRequest", Result: "DesktopConnectionSnapshot"},
	{Op: "host.connectionReset", Module: "host", Can: []Caller{CallerUser}, Result: "DesktopConnectionSnapshot"},
	{Op: "host.codeCommitFiles", Doc: "Files changed in a specific commit of the active repository.", Module: "host", Can: []Caller{CallerUser}, Input: "HostCodeCommitFilesPayload", Result: "Vec<HostGitFileRow>"},
	{Op: "host.codeSearchFiles", Doc: "Fuzzy file search over the active repository index for `/code`.", Module: "host", Can: []Caller{CallerUser}, Input: "HostCodeSearchFilesPayload", Result: "Vec<HostPaletteFileMatch>"},
	{Op: "host.videoDefaultRoot", Doc: "Returns the default workspace videos root (`<work_root>/videos`) and any existing projects in it.", Module: "host", Can: []Caller{CallerUser}, Result: "HostVideoDefaultRoot"},
	{Op: "host.videoScan", Doc: "Scans a local directory-based Dolly video project for `/video`.", Module: "host", Can: []Caller{CallerUser}, Input: "HostVideoScanPayload", Result: "HostVideoProject"},
	{Op: "host.videoInit", Doc: "Scaffolds a fresh local Dolly video project folder (`dolly.json` + starter scenes) for `/video`.", Module: "host", Can: []Caller{CallerUser}, Input: "HostVideoInitPayload", Result: "HostVideoProject"},
	{Op: "host.videoReadFile", Doc: "Reads a UTF-8 file confined inside a local Dolly video project directory.", Module: "host", Can: []Caller{CallerUser}, Input: "HostVideoReadFilePayload", Result: "HostVideoFileContent"},
	{Op: "host.videoWriteFile", Doc: "Writes a UTF-8 file confined inside a local Dolly video project directory.", Module: "host", Can: []Caller{CallerUser}, Input: "HostVideoWriteFilePayload", Result: "HostVideoWriteResult"},
	{Op: "host.videoExportFrame", Doc: "Exports a deterministic SVG frame of a Dolly project scene via `v-dolly`.", Module: "host", Can: []Caller{CallerUser}, Input: "HostVideoExportFramePayload", Result: "HostVideoExportResult"},
	{Op: "host.videoExportMp4", Doc: "Renders and encodes a Dolly video project or scene to a native H.264 `.mp4` via Apple `AVAssetWriter`.", Module: "host", Can: []Caller{CallerUser}, Input: "HostVideoExportMp4Payload", Result: "HostVideoExportResult"},
}

// HostFrames lists the frames a view reads as frame:<name> (each { rev, data }).
var HostFrames = []HostPushSpec{
	{Name: "rail", Doc: "The workspace rail: projects, their worktrees and tabs.", Data: "HostRailFrame"},
	{Name: "files", Doc: "The active project's file tree.", Data: "HostFileTreeFrame"},
	{Name: "git", Doc: "The active project's Git panel.", Data: "HostGitPanelFrame"},
	{Name: "palette", Doc: "The command palette's mode, query and items.", Data: "HostPaletteFrame"},
	{Name: "calls", Doc: "The farm phone's calls.", Data: "HostFarmCalls"},
	{Name: "unfold", Doc: "The farm phone was tapped open: how many taps so far.", Data: "u32"},
	{Name: "devtools_visible", Doc: "Whether the docked devtools overlay is open.", Data: "HostDevToolsVisibility"},
	{Name: "inspector", Doc: "The devtools element picker.", Data: "HostInspectorFrame"},
}

// HostEvents lists the events a view hears by name.
var HostEvents = []HostPushSpec{
	{Name: "locale", Data: "Locale"},
	{Name: "motion", Data: "HostMotionChoice"},
	{Name: "route", Doc: "The workbench should show this route.", Data: "String"},
	{Name: "farm-sound", Doc: "A sound the farm asks the workbench to play.", Data: "HostSoundName"},
	{Name: "repos-changed", Doc: "The repositories changed: read them again.", Data: "()"},
	{Name: "update_state", Data: "UpdateState"},
	{Name: "farm-key-up", Data: "HostFarmKey"},
	{Name: "vdp_ui_req", Doc: "A VDP UI request for the page's probe to answer.", Data: "VdpUiRequest"},
	{Name: "vdp_ui_config", Data: "VdpUiConfig"},
}

// HostEndpoint returns the host endpoint metadata named op.
func HostEndpoint(op string) (Endpoint, bool) {
	for _, e := range HostEndpoints {
		if e.Op == op {
			return e, true
		}
	}
	return Endpoint{}, false
}

// HostFrameSpec returns the host frame metadata named name.
func HostFrameSpec(name string) (HostPushSpec, bool) {
	for _, f := range HostFrames {
		if f.Name == name {
			return f, true
		}
	}
	return HostPushSpec{}, false
}

// HostEventSpec returns the host event metadata named name.
func HostEventSpec(name string) (HostPushSpec, bool) {
	for _, e := range HostEvents {
		if e.Name == name {
			return e, true
		}
	}
	return HostPushSpec{}, false
}
