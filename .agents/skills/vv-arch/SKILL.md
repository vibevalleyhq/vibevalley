---
name: vv-arch
description: 架构收敛与深模块审查：结合 cmd/ward（guard/doctor/modernize/docs）、接缝四分类与 Design-It-Twice 收敛模块边界。
---

# 架构收敛（`vv-arch`）

融合深模块哲学与 `cmd/ward` 静态门禁；统一用 **Module / Interface / Seam / Adapter / Depth / Locality** 与 [用语表](../../../docs/README.md#用语)。

## 1. 基线采样（`cmd/ward`）

先锁定当前架构、热点与可达性基线：

```bash
go run ./cmd/ward guard
go run ./cmd/ward doctor
go run ./cmd/ward modernize
go run ./cmd/ward docs
```

重点识别：单实现假接口（1 实现 = 假接缝）、跨包镜像 DTO、超过 800 行的热点文件、违背分层 DAG 的反向导入，以及对 4 个 `cmd/*` 入口不可达的死包。

## 2. 接缝四分类与删除测试

结合 `docs/subsystems/` 裁决（删后复杂度消失即透传税）：

- **C1 进程内**：直接合并进深模块，禁建冗余 Port/Adapter 与单实现接口。
- **C2 本地可替身**（SQLite、`kit/crdt`、`StateFeed`、`Outbox`）：收拢到 `internal/storesql` 或 `StateFeed`，不泄露内部接缝。
- **C3 自有跨进程**（`/api/v1`、VDP、CLI）：在 `internal/protocol` 统一强类型声明，边界一次解码，禁叠二层镜像 DTO。
- **C4 真实外部/系统桥**（LLM/外部编码 CLI、OS `purego` 桥接、Swift `apps/island`）：唯一保留窄接口处，配离线契约测试。

## 3. Design-It-Twice 与替换测试

1. 非平凡接缝对比至少两套正交设计（优先 1–3 个深入口、调用方零样板、内部不留兼容层）。
2. 遵循 `AGENTS.md` 红线：先做减法、单一存储 `internal/storesql`、坚守 `CGO_ENABLED=0`。
3. 删旧碎片单测，在深模块公开契约上用真实 SQLite / 临时目录 / 协议桩直接测试。

## 4. 验算与门禁咬合

1. 给出 Before/After 依赖图与量化对比（文件数、热点行数、公开符号数）。
2. 运行 `just check && go run ./cmd/ward docs && just build` 确认全部门禁咬合通过，并按需补跑 [vv-acceptance](../vv-acceptance/SKILL.md)。
