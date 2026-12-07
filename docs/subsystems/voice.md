# 语音

实时通话、听写（ASR）与主助手旁白（`Voice::speak`）由 `crates/server/src/voice/` 与 `crates/server/src/orchestration/voice.rs` 管理；桌面宿主经进程内窄端口 `LiveVoicePort` 驱动，音频采集、播放与 MOSS Live 单 WebSocket 连接均在宿主侧完成。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `LiveVoicePort` 凭据签发、会话登记、ASR 转写、MOSS Live 单连接状态机（`Session` + `DelegationBridge` + 扩展模态）、快工具与原生音频租约 | 供应商连接管理（[AI 服务](docs/subsystems/provider.md)）、主助手编排（[助手](docs/subsystems/orchestrator.md)）、频道落库（[频道](docs/subsystems/channel.md)） |

## 在哪

`crates/server/src/voice/`（服务端窄端口、`MossLine` 与 `verify_moss`）、`crates/server/src/orchestration/voice.rs`（`VoiceWorkflow`、7 个表驱动快工具 `VoiceFastTool`、`VoiceDelegationRunner: TaskRunner` 与 `NotePresence` 白板协同订阅）、`crates/media/src/moss/`（MOSS Live 协议栈：`Session`、`DelegationBridge`、视频帧 `0x05`/`0x06`、MLD1 低码率 Opus、服务端沙箱与同声传译 `/v1/realtime/interpret`）、`crates/media/src/voice/`（原生通话/ASR 状态机）与 `apps/mac/src/platform/audio/`（AVAudioEngine 租约）。接口见 [capabilities.md](docs/reference/capabilities.md)（`voice.*`）。

## 实时通话链路

```mermaid
flowchart LR
  Host["apps/mac (AVAudioEngine 16kHz PCM)"] -->|"grant + moss_line"| Voice["VoiceWorkflow (LiveVoicePort)"]
  Host <-->|"single WS: Session + DelegationBridge (tagged-v1)"| MOSS["MOSS Live"]
  MOSS -->|"Sync ToolCall / ToolCancelled"| Tools["VoiceFastTool (orchestration/voice.rs)"]
  Tools -->|"ToolOutput { text, is_error }"| MOSS
  Tools -->|"CanvasGuidance / canvas ops"| Pres["NoteManager PresenceHub"]
  MOSS -->|"session.delegation.created / cancelled"| Bridge["DelegationBridge + VoiceDelegationRunner"]
  Bridge <-->|"brief + cancel"| Orch["Orchestrator"]
  Bridge -->|"thinking.append / commentary.append"| MOSS
  Host -->|"heard / said"| Chan["Default Channel"]
```

## 模型和不变量

- **单连接双通道与共享 `NotePresence` 协同总线**：通话以 `delegation: { type: "client" }` 建连；重任务与推理经 `Effect::DelegationEvent` 路由到 `DelegationBridge`（`TaskRunner` 静默回传 `session.thinking.append`，结果超 2000 字先压缩再 `session.commentary.append`，取消即刻 drop `Reply`），轻量状态与白板操控走 `VoiceFastTool` 表驱动同步快工具（透传 `is_error`，支持按 `call_id` 取消）；用户白板视口/选区与语音助手的 `focus`/`highlight` 导引统一走 `NoteManager` 的 `NotePresence`（`CanvasGuidance`）总线，零私有旁路通道。
- **握手后全双工开图、有界续连与空闲护栏**：仅握手 `media.configured` 进入 `Live` 后以单一原子 VPIO 图建起全双工采集/播放（环形缓冲滑窗丢旧帧 + 路由热插拔自愈）；下行按 100ms 切片保障打断 `played_audio_ms` 精度；已 `Live` 后的网络闪断或 `reconnect: true` 最多自动 `Session::resume` 3 次（`1008` 拒绝不重试），并配 5 分钟无声自动挂断护栏；前端收口为全局单例跨页不断线，支持 `host.voiceSay` 混输与白板场景热上下文推送（`session.instructions.append`）。
- **互斥租约与打断回执**：输出、采集与通话双租约互斥不抢占；打断按已播帧上报 `played_audio_ms` 并留 run 墓碑防迟到重播；Composer 听写优先直连 `Use::Transcription`，未绑回落 MOSS Live。
- **密钥隔离与离线测试**：MOSS 密钥仅留服务端与宿主 Authorization 头不进页面，`VoiceGrant` 1 小时一次性有效；单测与 `verify_adapter_contract` / `verify_progress_contract` 契约验证全离线跑。

## 还没做的

- 通话中主动播报收件箱事项（`Voice::speak` 待接订阅）；宿主侧摄像头/屏幕采集推流接入 `video.state` 与 `0x05`/`0x06` 帧。

## 怎么验证

- `cargo test -p vibevalley-media`、`cargo test -p vibevalley-server --lib orchestration::voice`、`cargo test -p vibevalley-mac`。
