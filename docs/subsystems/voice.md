# 语音

实时通话、听写（ASR）与主助手旁白（`Voice::speak`）由 `crates/server/src/voice/` 管理。桌面宿主（`apps/mac`）经进程内窄端口 `Server::voice()`（`LiveVoicePort`）驱动，对外仅暴露校验密钥接口 `voice.moss.verify`；音频采集、播放与 MOSS Live WebSocket 连接均在宿主侧完成。

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/server/src/context/api.rs`、`crates/server/src/voice/` | `LiveVoicePort` 窄端口与 `Voice` 实现：凭据签发、会话管理、ASR 转写、MOSS `Setup` 与 `verify_moss_async`；提示词在 `voice/prompt.rs`；人设在 `setting.rs`（`VoiceSettings`） |
| `crates/realtime/src/moss/` | MOSS 客户端门面：`Setup`/`Session`/`Effect`/`LiveFrame`、`connect_async`、`pcm16_to_wav`、`Moss` 与 `moss::http`（线协议与 `tagged-v1` 分帧私有） |
| `apps/mac/src/{live_voice.rs,voice_asr.rs,audio.{rs,m}}`、`apps/mac/ui/features/{voice/,channel/views/Composer.tsx}` | 原生 MOSS Live 通话与 ASR 驱动、AVAudioEngine 采集/输出租约；`/settings/voice`（`VoiceOrb`/`MicWaveform`）与输入框一键听写 |

接口见 [capabilities.md](docs/reference/capabilities.md)（`voice.*`）。

## 模型和不变量

- **原生音频链路与权限**：`audio.m` 采集 16 kHz 单声道 16-bit PCM，每 20 ms 经 `Session::push_mic` 附 `tagged-v1` 发送，按协商采样率（默认 48 kHz）播放；仅在握手 `media.configured` 进入 `Live` 后打开音频设备，无权限说明的开发包明确拒绝申请麦克风。启动与发包限时，采集/播放缓冲各上限 5 秒，溢出即断且不自动重连付费请求。
- **回执、打断与独占租约**：播完才回 `chunk.completed`/`playback.completed`；打断时按已播帧上报 `played_audio_ms` 并留 run 墓碑防迟到重播。输出租约（`reserve_output`）、采集租约（`reserve_capture`）与通话双租约（`reserve_for_call`）互斥，互不抢占。页面按独立 owner ID 管通话，离开即撤回未回包请求。Composer 优先直连 `Use::Transcription` 分段转写，未绑定则回落 MOSS Live 流式转写。
- **安全与离线测试**：MOSS 密钥仅留在服务端与宿主 Authorization 头，不进页面；出站直连 WebSocket，不开放公网端口；`VoiceGrant` 1 小时有效且一次性；`voice.moss.verify` 不开音频会话；单测经 `Fetch`/`Realtime` trait 全离线运行（`crates/server/tests/voice.rs`）。

## 一通电话

1. 宿主调 `LiveVoicePort::grant()` 领凭据，调 `moss_line()` 取连接配置并发送 `session_update()`（人设、开场白与 `ask_orchestrator` 工具），再调 `start(channel, uid)` 登记会话（`Voice::start` 可传响铃缘由 `about`）。
2. 通话中双向转发帧并经 `heard`/`said` 记入默认频道（问候语不记）；模型调 `ask_orchestrator` 时转问主助手并写回 `outgoing`，服务端可经 `Voice::speak` 注入旁白；调 `stop(agent_id)` 或断连即释放。

## 还没做的

- 通话中主动播报收件箱事项（`Voice::speak` 已就绪，待接订阅）；Vision 相机与屏幕输入。
