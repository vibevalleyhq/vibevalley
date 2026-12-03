---
name: vv-typescript
description: 在 VibeValley 的 TS 侧（apps/mac/ui、apps/mobile、apps/site、packages/*、scripts/）写、改或评审异步逻辑、错误边界与 Zod 校验；Rust 代码（crates/、apps/mac/src）不适用。
---

# TypeScript 规矩

适用范围：`apps/mac/ui`（`just check --only mac`）、`apps/mobile`（`just check --only mobile`）、`apps/site`、`packages/*`、`scripts/`（其余走 `vp check`）。

## 1. 错误边界

- **服务端预期拒绝**：`ApiError`（`@vibevalley/protocol/api`，含 `bizCode`、`message`、`next?`）；调用方按 `bizCode` 分支，不解析 `message`。
- **模块内需分辨的失败**：自定义 `Error` 子类（`override readonly name` 全仓唯一），用 `instanceof` 捕获。
- **可预期分支结果**（找到/未找到、合并/冲突）：返回判别联合，不抛异常。
- **意外错误**：直接抛出，禁止空 `catch {}` 吞错；确需忽略须写原因并记日志。

## 2. 取消与资源

- 长操作末参收 `signal?: AbortSignal`，透传给 `fetch` 或 `Transport`，中断直接上抛 `AbortError`；不可中断段不传 `signal` 并注释原因。
- 禁止悬空 Promise（`no-floating-promises`）；拥有后台任务的对象在关闭时中止并等待完成。
- 订阅与计时器成对释放：页面在作用域 `cleanup` 释放，其它资源用 `using` 或 `try / finally`。

## 3. 运行时校验（只用 Zod 4）

- **契约以 Rust 为真源**：`packages/protocol/src/{shapes,schema,endpoints,client}.gen.ts` 均由 `just gen-protocol` 从 `crates/protocol/src/contract` 生成，不手改。手写非形状辅助编解码时用 `satisfies Codec<T.X>`（`packages/protocol/src/codec.ts`）。
- 可选字段用 `z.exactOptional(x)`（已开 `exactOptionalPropertyTypes`）；品牌主键用 `packages/protocol/src/schemaHelpers.ts` 铸造函数，禁 `as` 强转未解码值。
- 入口用 `X.parse(v)` 或 `X.safeParse(v)`；落盘 JSON 用 `jsonString(X)`（`@vibevalley/protocol/schema`），坏数据当场失败；密钥包进 `Secret`。

## 4. 测试

- 统一用 `vite-plus/test`；页面测试在 `apps/mac/ui` 用 `nsh/test` 喂样例 `Transport`。
- 定时逻辑用 `vi.useFakeTimers()` + `vi.advanceTimersByTimeAsync(ms)`，禁真实睡眠（`no-test-sleep`）；修缺陷补 `regression: ` 开头测试。
