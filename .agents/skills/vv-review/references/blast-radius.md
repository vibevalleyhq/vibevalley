# 爆炸半径支点验证

用于跨 `crates/protocol/src/contract/`、`crates/store-sql/src/{db,service}/`、HTTP `v1` 或 Rust ↔ TS 桥的小而险改动：不写泛泛影响面长文，只定位并证明**让本次改动安全的唯一核心事实（安全支点）**。

## 确定性阶梯（跨边界改动须达 L4 或 L5）

| 级别 | 证据 |
|---|---|
| L1 | 肉眼读 diff 推断（仅作假设） |
| L2 | 全仓检索：`cargo xtask trace <op\|slice>`、`cargo xtask deps`、`git grep` |
| L3 | 门禁全绿：`cargo clippy --workspace --all-targets -- -D warnings`、`just gen-protocol-check`、`vp check` |
| L4 | 真实执行覆盖：定向单测/集成测试、协议往返或迁移回放 |
| L5 | 隔离沙箱端到端：`scripts/release/verify-server.ts` 或 `just vdp` 实机截图 |

## 3 步执行
1. **一句话写安全支点**：写明「只要事实 X 成立，本次改动就不会破坏任何调用方或存量状态」。
2. **查 4 类 grep 盲区**：
   - **Wire 序列化**：`#[serde(rename/tag/flatten)]` 与生成的 `packages/protocol/src/schema.gen.ts` 字段对齐；
   - **数据库列与迁移**：SQL 字符串、SeaORM 列名、`CHECK`/外键与 SQLite/PG 双库差异；
   - **跨端/MCP 桥**：RPC `op` 名、SSE 切片、`crates/server/assets/tools/` Schema 与 `scripts/gen/` 生成物；
   - **异步与卸载时序**：任务取消、`Drop`/`close_async`、Loro 合并与前端 `effect()` 清理。
3. **推到 L4 / L5**：跑最小可执行命令证明支点成立，把命令与真实输出写入 `## Checks`。
