use std::path::PathBuf;

use gpui::Context;
use vibevalley_protocol::{HostIdPayload, HostPlayAudioPayload, HostPlaySoundPayload, HostVoiceMutePayload, host_ops};
use vibevalley_server::gateway::bridge::{BizCode, Envelope, ServerExt as _};

use crate::hosted::{BridgeHub, Replier};

use super::super::Shell;
use super::reply_result;

impl Shell {
    pub(super) fn host_speech_state(req: HostIdPayload) -> Envelope {
        Envelope::answer::<host_ops::SpeechState>(crate::speech_audio::state(req.id.as_deref().unwrap_or_default()))
    }

    pub(super) fn host_speech_start(&self, req: HostIdPayload, reply: Replier, cx: &mut Context<Self>) {
        let id = req.id.unwrap_or_default();
        let server = cx.try_global::<BridgeHub>().map(|b| b.0.server().clone());
        Self::bg(
            cx,
            move || {
                let speech = server
                    .and_then(|s| s.speech_streams())
                    .ok_or_else(|| "the speech service is not ready".to_string())?;
                crate::speech_audio::start(speech, &id)
            },
            move |_, result, _| reply_result::<host_ops::SpeechStart>(reply, BizCode::Refused, result),
        );
    }

    pub(super) fn host_speech_stop(req: HostIdPayload) -> Envelope {
        Envelope::answer::<host_ops::SpeechStop>(crate::speech_audio::stop(Some(req.id.as_deref().unwrap_or_default())))
    }

    pub(super) fn host_asr_state(req: HostIdPayload) -> Envelope {
        Envelope::answer::<host_ops::AsrState>(crate::voice_asr::state(req.id.as_deref().unwrap_or_default()))
    }

    pub(super) fn host_asr_start(&self, req: HostIdPayload, reply: Replier, cx: &mut Context<Self>) {
        let id = req.id.unwrap_or_default();
        let server = cx.try_global::<BridgeHub>().map(|b| b.0.server().clone());
        Self::bg(
            cx,
            move || {
                let voice = server.and_then(|s| s.voice()).ok_or_else(|| "the voice service is not ready".to_string())?;
                crate::voice_asr::start(voice, id)
            },
            move |_, result, _| reply_result::<host_ops::AsrStart>(reply, BizCode::Refused, result),
        );
    }

    pub(super) fn host_asr_stop(req: HostIdPayload) -> Envelope {
        Envelope::answer::<host_ops::AsrStop>(crate::voice_asr::stop(Some(req.id.as_deref().unwrap_or_default())))
    }

    pub(super) fn host_voice_state(req: HostIdPayload) -> Envelope {
        Envelope::answer::<host_ops::VoiceState>(crate::live_voice::state(req.id.as_deref().unwrap_or_default()))
    }

    pub(super) fn host_voice_start(&self, req: HostIdPayload, reply: Replier, cx: &mut Context<Self>) {
        let id = req.id.unwrap_or_default();
        let server = cx.try_global::<BridgeHub>().map(|b| b.0.server().clone());
        Self::bg(
            cx,
            move || {
                let voice = server.and_then(|s| s.voice()).ok_or_else(|| "the voice service is not ready".to_string())?;
                crate::live_voice::start(voice, id)
            },
            move |_, result, _| reply_result::<host_ops::VoiceStart>(reply, BizCode::Refused, result),
        );
    }

    pub(super) fn host_voice_stop(req: HostIdPayload) -> Envelope {
        Envelope::answer::<host_ops::VoiceStop>(crate::live_voice::stop(Some(req.id.as_deref().unwrap_or_default())))
    }

    pub(super) fn host_voice_mute(req: HostVoiceMutePayload) -> Envelope {
        Envelope::answer::<host_ops::VoiceMute>(crate::live_voice::mute(req.id.as_deref().unwrap_or_default(), req.muted))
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
