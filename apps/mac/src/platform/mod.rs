//! L0 macOS platform layer: isolated FFI/Objective-C safety boundaries plus
//! OS services (audio, capture, video export, host ops, storage/env, logging,
//! perf telemetry, theme tokens, auto-updater, island client, and VDP bus).
//!
//! Zero dependencies on `hosted`, `shell`, or `debug`.

pub mod assets;
pub mod audio;
pub mod audio_ffi;
pub mod capture;
pub mod capture_ffi;
pub mod command_line;
pub mod env;
pub mod host;
pub mod island;
pub mod log;
pub mod memory_ffi;
pub mod objc_app;
pub mod oslog_ffi;
pub mod perf;
pub mod preview_audio;
pub mod remote_layer_ffi;
pub mod system_observer_ffi;
pub mod terminate_ffi;
pub mod theme;
pub mod tray_ffi;
pub mod update;
pub mod vdp_bus;
pub mod video_export;
