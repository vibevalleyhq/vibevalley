//! Cozy 16-bit procedural pixel-art SFX synthesizer (pentatonic chimes, warm triangle plucks,
//! wooden marimba clicks) encoded directly to PCM16 WAV via `v-audio`.

use serde::{Deserialize, Serialize};

const SAMPLE_RATE: u32 = 32_000;
const MASTER_GAIN: f32 = 0.42;

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum SoundKind {
    FoldUp,
    CardTap,
    HarvestStamp,
    PaperStep,
    HarvestChime,
    AlertSoft,
}

/// Synthesizes a crisp, warm 16-bit cozy retro WAV buffer for `kind` with zero disk assets.
pub fn synthesize_wav(kind: SoundKind) -> Vec<u8> {
    let samples = match kind {
        // Gentle rising 2-note fifth swell (mood / view transition).
        SoundKind::FoldUp => synth_notes(&[(440.0, 0.0, 0.08, Wave::Triangle, 0.7), (659.25, 0.05, 0.14, Wave::Triangle, 0.65)], 0.22),
        // Crisp wooden pixel UI pluck.
        SoundKind::CardTap => synth_notes(&[(587.33, 0.0, 0.055, Wave::Pulse25, 0.55), (880.0, 0.015, 0.05, Wave::Triangle, 0.4)], 0.09),
        // Warm low thump + fifth pop (plot stamp / seed).
        SoundKind::HarvestStamp => synth_notes(&[(220.0, 0.0, 0.09, Wave::Triangle, 0.8), (523.25, 0.03, 0.11, Wave::Pulse25, 0.45)], 0.16),
        // Soft tiny pixel footstep tick.
        SoundKind::PaperStep => synth_notes(&[(330.0, 0.0, 0.035, Wave::Triangle, 0.35)], 0.055),
        // Joyful 16-bit pentatonic harvest arpeggio (C5-E5-G5-C6).
        SoundKind::HarvestChime => synth_notes(
            &[
                (523.25, 0.00, 0.12, Wave::Pulse25, 0.55),
                (659.25, 0.06, 0.12, Wave::Pulse25, 0.55),
                (783.99, 0.12, 0.14, Wave::Triangle, 0.70),
                (1046.5, 0.18, 0.20, Wave::Triangle, 0.72),
            ],
            0.40,
        ),
        // Gentle two-tone alert chime (waiting / broken plot).
        SoundKind::AlertSoft => synth_notes(&[(392.0, 0.0, 0.08, Wave::Triangle, 0.65), (329.63, 0.07, 0.11, Wave::Triangle, 0.55)], 0.20),
    };
    let pcm: Vec<i16> = samples.into_iter().map(|s| (s.clamp(-1.0, 1.0) * i16::MAX as f32) as i16).collect();
    v_audio::encode_wav_pcm16(SAMPLE_RATE, 1, &pcm)
}

#[derive(Clone, Copy)]
enum Wave {
    Triangle,
    Pulse25,
}

fn synth_notes(notes: &[(f32, f32, f32, Wave, f32)], total_sec: f32) -> Vec<f32> {
    let total = (total_sec * SAMPLE_RATE as f32).round() as usize;
    let mut buf = vec![0.0f32; total];
    for &(freq, start_s, dur_s, wave, amp) in notes {
        let start = (start_s * SAMPLE_RATE as f32).round() as usize;
        let len = (dur_s * SAMPLE_RATE as f32).round().max(1.0) as usize;
        let end = (start + len).min(total);
        for (i, sample) in buf[start..end].iter_mut().enumerate() {
            let t = i as f32 / SAMPLE_RATE as f32;
            let u = i as f32 / len as f32;
            let attack = (u * 18.0).min(1.0);
            let decay = (1.0 - u).powf(1.8);
            let env = attack * decay;
            let phase = (t * freq).fract();
            let raw = match wave {
                Wave::Triangle => 1.0 - 4.0 * (phase - 0.5).abs(),
                // Softened 25% duty pulse (subtle harmonic warmth, never harsh).
                Wave::Pulse25 => {
                    let sq = if phase < 0.25 { 0.7 } else { -0.3 };
                    let tri = 1.0 - 4.0 * (phase - 0.5).abs();
                    sq * 0.45 + tri * 0.55
                }
            };
            *sample += raw * env * amp * MASTER_GAIN;
        }
    }
    for s in &mut buf {
        *s = s.clamp(-0.95, 0.95);
    }
    buf
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_sound_kind_synthesizes_valid_wav() {
        for kind in [
            SoundKind::FoldUp,
            SoundKind::CardTap,
            SoundKind::HarvestStamp,
            SoundKind::PaperStep,
            SoundKind::HarvestChime,
            SoundKind::AlertSoft,
        ] {
            let wav = synthesize_wav(kind);
            assert!(wav.len() > 44, "wav header + pcm samples expected for {kind:?}");
            assert_eq!(&wav[0..4], b"RIFF");
            assert_eq!(&wav[8..12], b"WAVE");
        }
    }
}
