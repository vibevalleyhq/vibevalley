# 架构、模块边界与测试设计

先定业务语义与不变量，再划模块边界；模块设计与测试策略同步落地，测试作为调用方检验设计。现行结构见 [架构](docs/architecture.md)，测试分层见 [测试金字塔](docs/subsystems/foundation.md#测试金字塔)。

## 责任和边界

- **语义先行**：谁拥有状态、何时算成功、重复/并发/取消/失败/重启留什么、满载如何降级，均在所属子系统明确（如 [Session](docs/subsystems/session.md)），不用放宽断言或调大超时掩盖。
- **阶段显式**：异步方法应在名字、返回类型或注释中写清返回时处于已接收、已持久化还是已执行；跨模块一致性靠事务或恢复，不靠调用顺序巧合。
- **依赖在边界注入**：时间、随机数与外部 I/O 由拥有方获取，纯规则显式收值（如 [cron/mod.rs](crates/core/src/cron/mod.rs) 的 `due_crons(all, now)`）；仅跨真实依赖边界才建 trait，不为每个函数配时钟。
- **三道防线**：
  - **类型化**：用结构体、带数据 enum、newtype（`Secret`）与 `Result` 让非法状态不可编译；门内不传 `serde_json::Value`、不按字符串分支、不夹带 `ok: bool`。
  - **静态化**：服务端在 [lib.rs](crates/server/src/lib.rs) 暴露窄结构体，在 [app.rs](crates/server/src/app.rs) 静态装配并按 `Hub::on::<O: Op>` 注册，不运行期拼装。
  - **可分析化**：能交给编译器、clippy（`-D warnings`）与 [oxlint-plugin.ts](scripts/audit/oxlint-plugin.ts) 的约束静态化。
- **可测试性三要素**：**可控制**（边界控输入/时间/交错，不改私有状态）、**可观察**（看结果/状态/事件，不暴露内部字段）、**可关闭**（明确资源归属与停止完成）。测试设施应具备截止与取消、替身拒意外调用、观察不漏窗口。设计是否变好以「去掉测试后模块仍更清晰、难误用」为准。

## 契约与证据

非平凡链路应在所属子系统或计划中明确：不变量、所有权、依赖方向、输入输出与返回阶段、锁/事务与一致性、错误/重试/幂等、时间/时区/排序、生命周期、容量上限、验证层与证据。

### 模块内部三分：决定、执行、驱动

| 部分 | 职责 | 证明内容 |
|---|---|---|
| 决定 | 依显式状态与输入计算业务结果 | 边界值、组合与不变量 |
| 执行 | 在锁与事务内应用决定、调外部能力、发事实 | 并发安全、失败残留、持久化与恢复 |
| 驱动 | 响应接口/事件/周期并管生命周期 | 接线、启动次序、取消与关闭 |

三者留在原模块内，仅在可独立命名且降耦合时拆出（例：[到期计算](crates/core/src/cron/mod.rs) 与 [服务执行](crates/work/src/cron/mod.rs)）。提取纯决定时应保住「读–判–提交」并发边界，防止把判断挪出锁外读到过期快照。

### 类型驱动与进门解码

不变量在入口一次性解析（Parse, don't validate）：

- **进门一次解析**：HTTP（`Hub::on::<O>`，[lib.rs](crates/server/src/lib.rs)）、模型工具参数（[tool/mod.rs](crates/server/src/agent/tool/mod.rs) 单处宽松解析）、`settings.json`（[setting.rs](crates/server/src/setting.rs)）在边界用 serde 解为强类型，格式错即失败不兜底。
- **密钥与契约**：密钥包进 `Secret`（[setting.rs](crates/server/src/setting.rs)），显式 `expose()` 取原文；契约以 [contract](crates/protocol/src/contract/mod.rs) 为单源，前端用 Zod 解码，闭合词集用 enum。
- **引用与损坏分离**：名称/编号/`vv://` 在模块入口解析成主键 id，内部只传 id；可空列读 `Option`，非空损坏立即报错。

### 显式状态与错误契约

- **显式状态**：线性状态机用带数据 enum（Rust `match` 穷尽，如 [job.rs](crates/media/src/job.rs) `Held`、[dispatch.rs](crates/work/src/channel/dispatch.rs) `HeldBy`）或 TS 判别联合（如 [intent.ts](apps/mac/ui/infra/state/intent.ts) `IntentAt`），不写三个以上松散布尔；正交维度分开放（如 [form.ts](apps/mac/ui/infra/form/form.ts)）；删除冗余副本；异步中断前先同步记原因；闭包改写状态放入具名类型属性；页面整帧（[frame.ts](apps/mac/ui/infra/frame.ts)）不拆，列表用 `<Each>` 保行。
- **三层错误**：外部 I/O 失败包模块错误保原因；业务拒绝返 `ApiError`（带 `BizCode` 与可选 `next`，[db/mod.rs](crates/store-sql/src/db/mod.rs)）；内部自相矛盾按缺陷报。内部失败走 `Result`，多步资源靠 `Drop` 逆序回滚；客户端 `faultOf`（[api.ts](apps/mac/ui/infra/api.ts)）无损映射 `ApiError` 为 `UiFault`。

### 从测试困难诊断设计

| 信号 | 检查点 | 方向 |
|---|---|---|
| 测一处判断需起全应用 / 准备大量 mock | 决定混入外部执行或依赖过宽 | 提取纯决定，收窄端口 |
| 返回后需 sleep / 改私有字段注入失败 | 完成语义不明或缺少外部故障边界 | 等待明确阶段，在边界控结果 |
| 关闭后仍有回调 / 重构坏大量测试 | 生命周期归属不明或断言绑私有步骤 | 成对释放（`Drop` / `await using`），只断公开契约 |

不应加 `isTesting`、跳校验开关或复制业务的替身。

### 时间、同步与最小真实环境

- **时间分离**：业务期限与跨重启恢复用 epoch + 时区（纯规则显式收时间）；进程内等待用单调时长不落盘；防挂死用独立真实截止；后台完成靠状态/事件确认不靠 sleep。`Clock` 读取不推进时间；观察先订阅后读取，且生产返回不依赖观察器速度。
- **最小真实环境**：纯决定测函数；事务/锁测真实库 + 可控外部交错；git/文件测临时真实目录；外部服务用脚本端口；跨模块恢复测真实组合；竞态应写清「前态 → 阶段 → 阻塞点 → 取消/故障 → 不变量 → 观察点 → 收尾」。
- **重构 PR**：应写明哪个模块减责、删了哪些旧路径、哪些行为在更小真实环境获证；仅增接口未减耦合的重做。

## 工具

API 细节见 [vv-typescript](.agents/skills/vv-typescript/SKILL.md)，验收见 [开发](docs/development.md) 与 [vv-acceptance](.agents/skills/vv-acceptance/SKILL.md)。

| 边界 | 工具 | 限制 |
|---|---|---|
| 解码与装配 | serde、`Secret`、Zod（`satisfies Codec<T.X>`）；[app.rs](crates/server/src/app.rs)、[tests/issue.rs](crates/server/tests/issue.rs) | 装配前替换依赖，不另建测试装配 |
| 外部端口 | oar [scripted.rs](crates/oar/src/scripted.rs)、替身 `pi`（[runtime.rs](crates/server/src/fake/runtime.rs)） | 只控协议不复制业务，意外调用应失败 |
| 页面与门禁 | `AbortSignal`、`cleanup`、`nsh/test`、[应用验收](.agents/skills/vv-acceptance/references/app.md)；`just rust-clippy`、`just check --only audit`、[oxlint-plugin.ts](scripts/audit/oxlint-plugin.ts)、`just check --only mac` | 页面与服务端时钟独立；工具堆积先查架构边界 |
