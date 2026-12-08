# 语音

实时通话、听写（ASR）与主助手旁白（`Voice`）由 `internal/server/domains/voice.go` 与 `internal/media/voice/` 管理；桌面宿主（`internal/desktop/shell/voice.go`）经进程内窄端口 `LiveVoicePort` 驱动，音频采集、播放与 MOSS Live 单 WebSocket 连接均在宿主侧完成。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `LiveVoicePort` 凭据签发、会话登记、ASR 转写、MOSS Live 单连接状态机（`Session` + `DelegationBridge` + 扩展模态）、快工具与原生音频租约 | 供应商连接管理（[AI 服务](provider.md)）、主助手编排（[助手](orchestrator.md)）、频道落库（[频道](channel.md)） |

## 在哪

`internal/server/domains/voice.go`（服务端窄端口与快工具/委托编排）、`internal/media/moss/`（MOSS Live 协议栈：`session.go`、`bridge.go`、`delegation_protocol.go`、视频帧 `frame.go`、纯 Go `purego` Opus `opus.go` 与扩展模态）、`internal/media/voice/`（原生通话/ASR 状态机）与 `kit/voiceio/` + `internal/desktop/platform/audio_devices.go`（零 CGO 音频设备与采集播放）。接口见 [capabilities.md](../reference/capabilities.md)（`voice.*`）。

## 实时通话链路

```mermaid
flowchart LR
  Host["cmd/vibevalley (kit/voiceio 16kHz PCM)"] -->|"grant + moss_line"| Voice["domains/voice.go (LiveVoicePort)"]
  Host <-->|"single WS: Session + DelegationBridge (tagged-v1)"| MOSS["MOSS Live"]
  MOSS -->|"Sync ToolCall / ToolCancelled"| Tools["VoiceFastTool"]
  Tools -->|"ToolOutput { text, is_error }"| MOSS
  Tools -->|"CanvasGuidance / canvas ops"| Pres["Note PresenceHub"]
  MOSS -->|"session.delegation.created / cancelled"| Bridge["DelegationBridge"]
  Bridge <-->|"brief + cancel"| Orch["Orchestrator"]
  Bridge -->|"thinking.append / commentary.append"| MOSS
  Host -->|"heard / said"| Chan["Default Channel"]
```

## 模型和不变量

- **单连接双通道与共享 `NotePresence` 协同总线**：通话以 `delegation: { type: "client" }` 建连；重任务与推理经委托桥静默回传 `session.thinking.append`，结果超 2000 字先压缩再 `session.commentary.append`；轻量状态与白板操控走同步快工具（透传 `is_error`，支持按 `call_id` 取消）；用户白板视口/选区与语音助手的 `focus`/`highlight` 导引统一走 `NotePresence`（`CanvasGuidance`）总线，零私有旁路通道。
- **握手后全双工开图、有界续连与空闲护栏**：握手 `media.configured` 进入 `Live` 后建立全双工采集/播放（环形缓冲滑窗丢旧帧 + 路由热插拔自愈）；下行按 100ms 切片保障打断 `played_audio_ms` 精度；已 `Live` 后的网络闪断最多自动续连 3 次（`1008` 拒绝不重试），并配 5 分钟无声自动挂断护栏；桌面端收口为全局单例跨页不断线，支持文本混输与白板场景热上下文推送。
- **互斥租约与打断回执**：输出、采集与通话双租约互斥不抢占；打断按已播帧上报 `played_audio_ms` 并留 run 墓碑防迟到重播；输入框听写优先直连 `Transcription`，未绑回落 MOSS Live。
- **密钥隔离与离线测试**：MOSS 密钥仅留服务端与宿主 Authorization 头，`VoiceGrant` 1 小时一次性有效；全部契约与状态机单测离线可跑。

## 还没做的

- 通话中主动播报收件箱事项；宿主侧摄像头/屏幕采集推流接入 `video.state` 与帧通道。

## 怎么验证

- `go test ./internal/media/moss/... ./internal/media/voice/... ./kit/voiceio/... ./internal/server/domains/...`
