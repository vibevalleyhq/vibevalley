//! Pure-Rust offline Web Audio DSP graph, EBU R128 loudness, lookahead limiter,
//! waveform peaks, and stem mixing (unified from `dolly-audio-dsp`, zero dependencies).

#![allow(
    clippy::assign_op_pattern,
    clippy::chunks_exact_to_as_chunks,
    clippy::excessive_precision,
    clippy::explicit_counter_loop,
    clippy::if_same_then_else,
    clippy::len_without_is_empty,
    clippy::manual_clamp,
    clippy::manual_div_ceil,
    clippy::missing_safety_doc,
    clippy::needless_late_init,
    clippy::needless_range_loop,
    clippy::neg_cmp_op_on_partial_ord,
    clippy::new_without_default,
    clippy::should_implement_trait,
    clippy::too_many_arguments,
    clippy::type_complexity,
    clippy::unnecessary_unwrap,
    reason = "ported numerical Dolly audio DSP kernels preserving bit-exact parity"
)]

pub mod biquad;
pub mod buffer_source;
pub mod bus;
#[path = "codes.generated.rs"]
pub mod codes;
pub mod compressor;
pub mod convolver;
pub mod delay;
pub mod fft;
pub mod graph;
pub mod listen;
pub mod mix;
pub mod oscillator;
pub mod panner;
pub mod param;
pub mod project_sound;
pub(crate) mod simd;
#[path = "sound.generated.rs"]
pub mod sound_generated;
pub mod wav;
