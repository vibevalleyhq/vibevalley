mod actions;
mod applet;
mod files;
mod hosted;
mod system;
mod video;
mod voice;

#[cfg(test)]
pub(in crate::shell) use actions::resolve_project_for_tab;

use gpui::{Context, Window};
use vibevalley_protocol::HostOp;
use vibevalley_server::gateway::bridge::{BizCode, Envelope, refusal};

use crate::hosted::Replier;

use super::Shell;
use system::CliOp;

pub(super) fn reply_result<O, E: std::fmt::Display>(reply: Replier, code: BizCode, result: Result<O::Result, E>)
where
    O: vibevalley_protocol::wire::Op,
    O::Result: 'static,
{
    reply.send(match result {
        Ok(value) => Envelope::answer::<O>(value),
        Err(error) => refusal(code, error.to_string()),
    });
}

impl Shell {
    /// The `host.*` ops of the bridge: VibeValley's host capabilities
    /// (packages/protocol/src/host.ts) and VibeValley's terminal, decoded once into [`HostOp`].
    pub fn host_call(&mut self, op: HostOp, reply: Replier, window: &mut Window, cx: &mut Context<Self>) {
        let _dispatch_guard = crate::platform::perf::HostOpDispatchGuard::start(op.op_name());
        let envelope = match op {
            HostOp::UpdateState => return crate::platform::update::host_call(crate::platform::update::UpdateOp::State, reply, cx),
            HostOp::UpdateCheck => return crate::platform::update::host_call(crate::platform::update::UpdateOp::Check, reply, cx),
            HostOp::UpdateInstall => return crate::platform::update::host_call(crate::platform::update::UpdateOp::Install, reply, cx),
            HostOp::Info => return self.host_info(reply, cx),
            HostOp::CliState => return self.run_cli_op(CliOp::State, reply, cx),
            HostOp::CliInstall => return self.run_cli_op(CliOp::Install, reply, cx),
            HostOp::CliRemove => return self.run_cli_op(CliOp::Remove, reply, cx),
            HostOp::CliReplace => return self.run_cli_op(CliOp::Replace, reply, cx),
            HostOp::Font(req) => self.host_font(req, cx),
            HostOp::Notify(req) => self.host_notify(req, cx),
            HostOp::Tray(tray) => self.host_tray(tray),
            HostOp::Locale(locale) => self.host_locale(locale, cx),
            HostOp::Reveal(path) => self.host_reveal(path, cx),
            HostOp::Theme(theme) => {
                self.set_theme(theme, cx);
                Envelope::void()
            }
            HostOp::Motion(motion) => {
                self.set_motion(motion, cx);
                Envelope::void()
            }
            HostOp::Island(req) => self.host_island(req, cx),
            HostOp::OpenTerminal(req) => return self.host_open_terminal(req, reply, window, cx),
            HostOp::OpenUrl(req) => self.host_open_url(req, cx),
            HostOp::OpenFile(req) => return self.host_open_file(req, reply, window, cx),
            HostOp::PickFile => return self.host_pick_file(reply, cx),
            HostOp::PickFolder => return self.host_pick_folder(reply, cx),
            HostOp::SaveFile(req) => return self.host_save_file(req, reply, cx),
            HostOp::SpeechState(req) => Self::host_speech_state(req),
            HostOp::SpeechStart(req) => return self.host_speech_start(req, reply, cx),
            HostOp::SpeechStop(req) => return self.host_speech_stop(req, reply, cx),
            HostOp::AsrState(req) => Self::host_asr_state(req),
            HostOp::AsrStart(req) => return self.host_asr_start(req, reply, cx),
            HostOp::AsrStop(req) => return self.host_asr_stop(req, reply, cx),
            HostOp::VoiceState(req) => Self::host_voice_state(req),
            HostOp::VoiceStart(req) => return self.host_voice_start(req, reply, cx),
            HostOp::VoiceStop(req) => return self.host_voice_stop(req, reply, cx),
            HostOp::VoiceMute(req) => Self::host_voice_mute(req),
            HostOp::VoiceSay(req) => Self::host_voice_say(req),
            HostOp::PlayAudio(req) => return Self::host_play_audio(req, reply),
            HostOp::PlaySound(req) => return Self::host_play_sound(req, reply),
            HostOp::ReadFile(req) => return self.host_read_file(req, reply, cx),
            HostOp::StopAudio => return Self::host_stop_audio(reply),
            HostOp::AssetsDir => return self.host_assets_dir(reply, cx),
            HostOp::AppletList => return self.host_applet_list(reply, cx),
            HostOp::AppletInstall(req) => return self.host_applet_install(req, reply, cx),
            HostOp::AppletUninstall(req) => return self.host_applet_uninstall(req, reply, cx),
            HostOp::AppletOpen(req) => return self.host_applet_open(req, reply, cx),
            HostOp::CaptureWebView(req) => return crate::platform::capture::capture_webview_for_reply(window, req.width, req.height, reply, cx),
            HostOp::VdpDiscover(req) => return self.host_vdp_discover(req, reply, cx),
            HostOp::VdpCall(req) => return Self::host_vdp_call(req, reply),
            HostOp::CodeCommitFiles(req) => return self.host_code_commit_files(req, reply, cx),
            HostOp::CodeSearchFiles(req) => return self.host_code_search_files(req, reply, cx),
            HostOp::VideoDefaultRoot => return self.host_video_default_root(reply, cx),
            HostOp::VideoScan(req) => return self.host_video_scan(req, reply, cx),
            HostOp::VideoInit(req) => return self.host_video_init(req, reply, cx),
            HostOp::VideoReadFile(req) => return self.host_video_read_file(req, reply, cx),
            HostOp::VideoWriteFile(req) => return self.host_video_write_file(req, reply, cx),
            HostOp::VideoExportFrame(req) => return self.host_video_export_frame(req, reply, cx),
            HostOp::VideoExportMp4(req) => return self.host_video_export_mp4(req, reply, cx),
            stateless @ (HostOp::Sha256(_) | HostOp::RandomBytes(_) | HostOp::Qr(_)) => {
                crate::platform::host::handle_stateless_op(&stateless).expect("stateless HostOp handled")
            }
        };
        reply.send(envelope);
    }
}
