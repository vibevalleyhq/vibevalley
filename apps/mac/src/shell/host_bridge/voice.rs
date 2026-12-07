use std::fmt;
use std::path::PathBuf;

use gpui::Context;
use vibevalley_media::voice::VoiceSessionError;
use vibevalley_protocol::{HostIdPayload, HostPlayAudioPayload, HostPlaySoundPayload, HostVoiceMutePayload, HostVoiceSayPayload, host_ops};
use vibevalley_server::gateway::bridge::{BizCode, Envelope, ServerExt as _};

use crate::hosted::{BridgeHub, Replier};

use super::super::Shell;
use super::reply_result;

#[derive(Debug)]
enum VoiceBridgeError {
    SpeechServiceNotReady,
    VoiceServiceNotReady,
    Session(VoiceSessionError),
}

impl fmt::Display for VoiceBridgeError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::SpeechServiceNotReady => f.write_str("the speech service is not ready"),
            Self::VoiceServiceNotReady => f.write_str("the voice service is not ready"),
            Self::Session(err) => write!(f, "{err}"),
        }
    }
}

impl std::error::Error for VoiceBridgeError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::Session(err) => Some(err),
            _ => None,
        }
    }
}

impl From<VoiceSessionError> for VoiceBridgeError {
    fn from(err: VoiceSessionError) -> Self {
        Self::Session(err)
    }
}

impl Shell {
    fn bg_server_op<O, F>(&self, req: HostIdPayload, reply: Replier, cx: &mut Context<Self>, run: F)
    where
        O: vibevalley_protocol::wire::Op,
        O::Result: Send + 'static,
        F: FnOnce(Option<std::sync::Arc<dyn vibevalley_server::gateway::bridge::Server>>, String) -> Result<O::Result, VoiceBridgeError> + Send + 'static,
    {
        let id = req.id.unwrap_or_default();
        let server = cx.try_global::<BridgeHub>().map(|b| b.0.server().clone());
        Self::bg(
            cx,
            move || run(server, id),
            move |_, result, _| reply_result::<O, _>(reply, BizCode::Refused, result),
        );
    }

    pub(super) fn host_speech_state(req: HostIdPayload) -> Envelope {
        Envelope::answer::<host_ops::SpeechState>(vibevalley_media::voice::speech::state(req.id.as_deref().unwrap_or_default()))
    }

    pub(super) fn host_speech_start(&self, req: HostIdPayload, reply: Replier, cx: &mut Context<Self>) {
        self.bg_server_op::<host_ops::SpeechStart, _>(req, reply, cx, |server, id| {
            let speech = server.and_then(|s| s.speech_streams()).ok_or(VoiceBridgeError::SpeechServiceNotReady)?;
            Ok(vibevalley_media::voice::speech::start(speech, &id)?)
        });
    }

    pub(super) fn host_speech_stop(&self, req: HostIdPayload, reply: Replier, cx: &mut Context<Self>) {
        let id = req.id;
        Self::bg(
            cx,
            move || vibevalley_media::voice::speech::stop(Some(id.as_deref().unwrap_or_default())),
            move |_, state, _| reply.send(Envelope::answer::<host_ops::SpeechStop>(state)),
        );
    }

    pub(super) fn host_asr_state(req: HostIdPayload) -> Envelope {
        Envelope::answer::<host_ops::AsrState>(vibevalley_media::voice::asr::state(req.id.as_deref().unwrap_or_default()))
    }

    pub(super) fn host_asr_start(&self, req: HostIdPayload, reply: Replier, cx: &mut Context<Self>) {
        self.bg_server_op::<host_ops::AsrStart, _>(req, reply, cx, |server, id| {
            let voice = server.and_then(|s| s.voice()).ok_or(VoiceBridgeError::VoiceServiceNotReady)?;
            Ok(vibevalley_media::voice::asr::start(voice, id)?)
        });
    }

    pub(super) fn host_asr_stop(&self, req: HostIdPayload, reply: Replier, cx: &mut Context<Self>) {
        let id = req.id;
        Self::bg(
            cx,
            move || vibevalley_media::voice::asr::stop(Some(id.as_deref().unwrap_or_default())),
            move |_, state, _| reply.send(Envelope::answer::<host_ops::AsrStop>(state)),
        );
    }

    pub(super) fn host_voice_state(req: HostIdPayload) -> Envelope {
        Envelope::answer::<host_ops::VoiceState>(vibevalley_media::voice::live::state(req.id.as_deref().unwrap_or_default()))
    }

    pub(super) fn host_voice_start(&self, req: HostIdPayload, reply: Replier, cx: &mut Context<Self>) {
        self.bg_server_op::<host_ops::VoiceStart, _>(req, reply, cx, |server, id| {
            let voice = server.and_then(|s| s.voice()).ok_or(VoiceBridgeError::VoiceServiceNotReady)?;
            Ok(vibevalley_media::voice::live::start(voice, id)?)
        });
    }

    pub(super) fn host_voice_stop(&self, req: HostIdPayload, reply: Replier, cx: &mut Context<Self>) {
        let id = req.id;
        Self::bg(
            cx,
            move || vibevalley_media::voice::live::stop(id.as_deref().filter(|s| !s.is_empty())),
            move |_, state, _| reply.send(Envelope::answer::<host_ops::VoiceStop>(state)),
        );
    }

    pub(super) fn host_voice_mute(req: HostVoiceMutePayload) -> Envelope {
        Envelope::answer::<host_ops::VoiceMute>(vibevalley_media::voice::live::mute(req.id.as_deref().unwrap_or_default(), req.muted))
    }

    pub(super) fn host_voice_say(req: HostVoiceSayPayload) -> Envelope {
        match vibevalley_media::voice::live::say(req.id.as_deref().unwrap_or_default(), &req.text) {
            Ok(state) => Envelope::answer::<host_ops::VoiceSay>(state),
            Err(err) => vibevalley_server::gateway::bridge::refusal(BizCode::Refused, err.to_string()),
        }
    }

    pub(super) fn host_play_audio(req: HostPlayAudioPayload, reply: Replier) {
        let seconds = req.position.unwrap_or(0.0);
        let path = PathBuf::from(req.path);
        crate::platform::audio::dispatch::<host_ops::PlayAudio>(reply, move || crate::platform::audio::play(&path, seconds));
    }

    pub(super) fn host_play_sound(req: HostPlaySoundPayload, reply: Replier) {
        let name = req.name;
        crate::platform::audio::dispatch::<host_ops::PlaySound>(reply, move || crate::platform::audio::play_sound(name));
    }

    pub(super) fn host_stop_audio(reply: Replier) {
        crate::platform::audio::dispatch::<host_ops::StopAudio>(reply, || {
            crate::platform::audio::stop();
            Ok(())
        });
    }
}
