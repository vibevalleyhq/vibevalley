use std::path::PathBuf;

use gpui::Context;
use vibevalley_protocol::{HostIdPayload, HostPlayAudioPayload, HostPlaySoundPayload, HostVoiceMutePayload, HostVoiceSayPayload, host_ops};
use vibevalley_server::gateway::bridge::{BizCode, Envelope, ServerExt as _};

use crate::hosted::{BridgeHub, Replier};

use super::super::Shell;
use super::reply_result;

impl Shell {
    fn bg_server_op<O, F>(&self, req: HostIdPayload, reply: Replier, cx: &mut Context<Self>, run: F)
    where
        O: vibevalley_protocol::wire::Op,
        O::Result: Send + 'static,
        F: FnOnce(Option<std::sync::Arc<dyn vibevalley_server::gateway::bridge::Server>>, String) -> Result<O::Result, String> + Send + 'static,
    {
        let id = req.id.unwrap_or_default();
        let server = cx.try_global::<BridgeHub>().map(|b| b.0.server().clone());
        Self::bg(
            cx,
            move || run(server, id),
            move |_, result, _| reply_result::<O>(reply, BizCode::Refused, result),
        );
    }

    pub(super) fn host_speech_state(req: HostIdPayload) -> Envelope {
        Envelope::answer::<host_ops::SpeechState>(crate::speech_audio::state(req.id.as_deref().unwrap_or_default()))
    }

    pub(super) fn host_speech_start(&self, req: HostIdPayload, reply: Replier, cx: &mut Context<Self>) {
        self.bg_server_op::<host_ops::SpeechStart, _>(req, reply, cx, |server, id| {
            let speech = server.and_then(|s| s.speech_streams()).ok_or("the speech service is not ready")?;
            crate::speech_audio::start(speech, &id)
        });
    }

    pub(super) fn host_speech_stop(req: HostIdPayload) -> Envelope {
        Envelope::answer::<host_ops::SpeechStop>(crate::speech_audio::stop(Some(req.id.as_deref().unwrap_or_default())))
    }

    pub(super) fn host_asr_state(req: HostIdPayload) -> Envelope {
        Envelope::answer::<host_ops::AsrState>(crate::voice_asr::state(req.id.as_deref().unwrap_or_default()))
    }

    pub(super) fn host_asr_start(&self, req: HostIdPayload, reply: Replier, cx: &mut Context<Self>) {
        self.bg_server_op::<host_ops::AsrStart, _>(req, reply, cx, |server, id| {
            let voice = server.and_then(|s| s.voice()).ok_or("the voice service is not ready")?;
            crate::voice_asr::start(voice, id)
        });
    }

    pub(super) fn host_asr_stop(req: HostIdPayload) -> Envelope {
        Envelope::answer::<host_ops::AsrStop>(crate::voice_asr::stop(Some(req.id.as_deref().unwrap_or_default())))
    }

    pub(super) fn host_voice_state(req: HostIdPayload) -> Envelope {
        Envelope::answer::<host_ops::VoiceState>(crate::live_voice::state(req.id.as_deref().unwrap_or_default()))
    }

    pub(super) fn host_voice_start(&self, req: HostIdPayload, reply: Replier, cx: &mut Context<Self>) {
        self.bg_server_op::<host_ops::VoiceStart, _>(req, reply, cx, |server, id| {
            let voice = server.and_then(|s| s.voice()).ok_or("the voice service is not ready")?;
            crate::live_voice::start(voice, id)
        });
    }

    pub(super) fn host_voice_stop(req: HostIdPayload) -> Envelope {
        Envelope::answer::<host_ops::VoiceStop>(crate::live_voice::stop(req.id.as_deref().filter(|s| !s.is_empty())))
    }

    pub(super) fn host_voice_mute(req: HostVoiceMutePayload) -> Envelope {
        Envelope::answer::<host_ops::VoiceMute>(crate::live_voice::mute(req.id.as_deref().unwrap_or_default(), req.muted))
    }

    pub(super) fn host_voice_say(req: HostVoiceSayPayload) -> Envelope {
        match crate::live_voice::say(req.id.as_deref().unwrap_or_default(), &req.text) {
            Ok(state) => Envelope::answer::<host_ops::VoiceSay>(state),
            Err(err) => vibevalley_server::gateway::bridge::refusal(BizCode::Refused, err),
        }
    }

    pub(super) fn host_play_audio(req: HostPlayAudioPayload, reply: Replier) {
        let seconds = req.position.unwrap_or(0.0);
        let path = PathBuf::from(req.path);
        crate::audio::dispatch::<host_ops::PlayAudio>(reply, move || crate::audio::play(&path, seconds));
    }

    pub(super) fn host_play_sound(req: HostPlaySoundPayload, reply: Replier) {
        let name = req.name;
        crate::audio::dispatch::<host_ops::PlaySound>(reply, move || crate::audio::play_sound(name));
    }

    pub(super) fn host_stop_audio(reply: Replier) {
        crate::audio::dispatch::<host_ops::StopAudio>(reply, || {
            crate::audio::stop();
            Ok(())
        });
    }
}
