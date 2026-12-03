# 代码风格

适用于 TS（`apps/mac/ui`、`apps/site`、`packages/`、测试）；Rust 格式与 lint 交 `cargo fmt` 与 clippy（`just check --only rust`），叫法、注释与空值原则相同。命名另见 [naming.md](docs/style/naming.md)。

## 格式

- 格式交 oxfmt（160 列，`vite.config.ts`），lint 交 oxlint（`vp check --fix --deny-warnings`，钩子与 CI 警告均拦截）；Markdown 不排，表格写 `|---|`。
- import 自动排五组：Node、第三方、`@vibevalley/*`、`#/`、同目录；文件说明注释放 import 上方；样式用 Tailwind v4 令牌 class（[vv-tailwind](.agents/skills/vv-tailwind/SKILL.md)）。
- 分隔线与分段标题注释由 `vibevalley/no-comment-divider` 拦截；语义冗余注释由 `vpx scripts/audit/comment-review.ts` 初审，核实删改照 [vv-comments](.agents/skills/vv-comments/SKILL.md)（[理由](docs/subsystems/process.md#为什么这样)）。

## 叫法

- 代码、接口与服务端文档用实际概念（`Issue`、`Session`、`Repo`，[概念](docs/concepts.md)），不用旧名 ticket 或网页时代命名。
- 用户文案放 `crates/i18n/locales`（中英各一，代码写 `t("key")`）；模型提示放 `crates/server/assets`（中文，[话放在哪](docs/subsystems/foundation.md#话放在哪)）；用语照 [用语表](docs/README.md#用语)；注释用英文。

## 没有值

| 写法 | 适用 | 例子 |
|---|---|---|
| 必有字段 + 默认值 | 「没有」等同「空」：`[]`、`{}`、`false`、`""` | `mentions: []`、`problem: ""` |
| `x?: T` | 「没有」本身是状态或请求不改 | `lastRun?: LastRun`、`IssueUpdate.title?` |
| `x: T \| undefined` | 内存可清空态或查找未命中 | `sess: OarSession \| undefined`、`Map.get` |
| `null` | 仅外部契约/JSX/「问过但无答案」 | `models: ModelEntry[] \| null` |

- 不写 `T | null | undefined`：入口把外部 `null` 转 `undefined`（[进门解码](docs/style/module-design.md#类型驱动与进门解码)）。必有字段不写多余 `?? []` / `?.`。
- 必有字符串兜底用 `||`，数字与布尔用 `??`（`prefer-nullish-coalescing`）。条件只放布尔与字符串（`strict-boolean-expressions`），多层比较用 `or(…)`（`apps/mac/ui/infra/base/search.ts`）。
- 展示文案只放切片视图形状（`SessionView`/`CronView`/`BoardSlice`），核心形状只留事实。闭合词集用 Rust enum / TS 联合，识别用 `isOneOf`、`variant`，不写 `as`。

## 检查管着的写法

- **三段式报错**：规则失败应写清「错在哪与原因 + `Fix:` 可直接照抄的改法 + `See` 仓库文件」（`scripts/audit/oxlint-plugin.ts` 的 `says`、`vite.config.ts` 的 `refused`、`oxlint-plugin.test.ts` 校验），能机械修复的提供自动修复。
- **不应收窄 `as`**：外部值用 Schema/守卫，DOM 用 `instanceof`；确需断言应加 `// oxlint-disable-next-line typescript/no-unsafe-type-assertion -- <原因>`。
- **全局门、正则、不可变与循环 `await`**：全局属性仅在 `vite.config.ts` `{ door: true }` 门内声明（`vibevalley/global-doors`）；正则带 `u`；排序/倒序用 `toSorted`/`toReversed`；独立循环 `await` 改 `Promise.all`，应串行的写明原因。

## 注释

只写不看就会改错的信息；代码能说清的不写。每条一两句，直接陈述事实，不用「This function …」。改代码时同步更新或删除失效注释，不复述文档。

### 建议写

| 类别 | 例子 |
|---|---|
| 为什么 / 不显然的坑 | `// A worktree with changes stays where it is: removing it would lose them.` |
| 顺序、锁与安全边界 | `// Inside the semaphore: one merge per repo at a time.` |
| 格式、单位、特殊值与跨处同步 | `// 0..1, 0.5 is noon.` / `// As keyBetween in packages/protocol: change together.` |
| 工具指令与行尾可选值 | `// @ts-expect-error …`、`/** @internal */`、`kind: string // conflict, error` |

### 不建议写

不写：复述名字/代码、文件头概述、分段标题与分隔线、测试旁白、历史出处、别处框架叫法、以及应放入 [docs](docs/README.md) 或 [子系统文档](docs/subsystems/README.md) 的推理与行为说明。
