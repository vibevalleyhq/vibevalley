# 语音

实时通话、听写（ASR）与主助手旁白（`Voice::speak`）由 `crates/server/src/voice/` 管理；桌面宿主经进程内窄端口 `LiveVoicePort` 驱动，音频采集、播放与 MOSS Live WebSocket 连接均在宿主侧完成。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `LiveVoicePort` 凭据签发、会话登记、ASR 转写、MOSS Live 客户端门面与原生音频租约 | 供应商连接管理（[AI 服务](docs/subsystems/provider.md)）、主助手编排（[助手](docs/subsystems/orchestrator.md)）、频道落库（[频道](docs/subsystems/channel.md)） |

## 在哪

`crates/server/src/voice/`（服务端窄端口与 `verify_moss_async`）、`crates/realtime/src/moss/`（MOSS Live 门面，线协议私有）、`apps/mac/src/{live_voice.rs,voice_asr.rs,audio.rs}`（原生通话/ASR 与 AVAudioEngine 租约）。接口见 [capabilities.md](docs/reference/capabilities.md)（`voice.*`）。

## 实时通话链路

```mermaid
flowchart LR
  Host["apps/mac (AVAudioEngine 16kHz PCM)"] -->|"grant + moss_line"| Voice["Server LiveVoicePort"]
  Host <-->|"outbound WS (tagged-v1)"| MOSS["MOSS Live"]
  MOSS -->|"ask_orchestrator"| Orch["Orchestrator"]
  Orch -->|"outgoing / Voice::speak"| MOSS
  Host -->|"heard / said"| Chan["Default Channel"]
```

## 模型和不变量

- **握手后开设备与有界缓冲**：仅握手 `media.configured` 进入 `Live` 后打开音频设备；采集/播放缓冲各上限 5 秒，溢出即断且不自动重连付费会话。
- **互斥租约与打断回执**：输出、采集与通话双租约互斥不抢占；打断按已播帧上报 `played_audio_ms` 并留 run 墓碑防迟到重播；Composer 听写优先直连 `Use::Transcription`，未绑回落 MOSS Live。
- **密钥隔离与离线测试**：MOSS 密钥仅留服务端与宿主 Authorization 头不进页面，`VoiceGrant` 1 小时一次性有效；单测经 `Fetch`/`Realtime` trait 全离线跑。

## 还没做的

- 通话中主动播报收件箱事项（`Voice::speak` 待接订阅）；Vision 相机与屏幕输入。

## 怎么验证

- `cargo test -p vibevalley-realtime`、`cargo test -p vibevalley-server --test voice`。
