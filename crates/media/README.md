# vibevalley-media

媒体与素材库领域包（L1）：收拢音视频/图像容器与 `symphonia` 音频流校验（`validate`）、PNG 校验（`png`）、MOSS 多模态厂商客户端（`vendor`：图像生成、TTS 流式语音、多人对话、音色设计/复刻、流式 ASR 转写与视觉理解）、11 状态媒体任务引擎（`Media`）以及跨渠道素材库（`Library`）。

零 `SeaORM`、零 `vibevalley-store-sql`、零 `&Tx`、零 `Context` 依赖，通过窄端口 `MediaHost` 与服务端解耦，详见 [媒体子系统文档](docs/subsystems/media.md)。
