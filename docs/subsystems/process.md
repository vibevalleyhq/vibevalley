# 工程流程

管理 VibeValley 的工程防线与文档免疫系统：四层防错漏斗、双层 SSOT、四档文档/Skill 预算、Go 静态治理引擎 `cmd/ward`（`guard` / `doctor` / `modernize` / `docs`）与实机验收闭环。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 「代码 → 静态检查 → 文字 → 人审」四层防线与两级门禁编排 | 根目录常驻红线（[AGENTS.md](../../AGENTS.md#红线仅留机检拦不住的约束)） |
| 双层 SSOT、四档上下文预算与文档链接/旧名检查 | 文档目录分工（[docs/AGENTS.md](../AGENTS.md)） |
| `cmd/ward` 静态治理（`ward.toml`）与素材同步流水线 | 各 skill 具体步骤（[.agents/skills/README.md](../../.agents/skills/README.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `Makefile`、`cmd/ward/`、`ward.toml` | 门禁编排（`make check`）、零 CGO 守卫、包依赖边界、热点体量统计与文档链接检查 |
| `.agents/skills/`、`design/` | 仓库 skills 与素材同步脚本 |

## 工程防线与文档闭环

```mermaid
flowchart LR
  Change["Code / Doc Change"] --> L1["1. Go Types & Package Boundaries"]
  L1 --> L2["2. Deterministic Gates (go vet / ward guard+doctor+modernize+docs / go test)"]
  L2 -->|"real verification"| L3["3. Real Acceptance (vv-acceptance: CLI / VDP)"]
  L3 --> SSOT["Dual SSOT: Close Issue -> docs/subsystems/"]
```

## 模型和不变量

- **双层 SSOT**：未上线规划与缺陷留在 VibeValley Issues（`architecture` 须写 `Alternatives considered`）；长期架构现状沉淀进 `docs/subsystems/*.md`，待办只用 `#NN` 索引。
- **四档上下文预算与强制重写**：守根 `AGENTS.md`（5 KB）、子目录 `AGENTS.md`（3 KB）与 `docs/subsystems/*.md` 8 KB / 其余 L3 15 KB 软预警；Skills 守 `description`（单条 300 B、合计 1.2 KB）、`SKILL.md`（5 KB）、`references`（6 KB）与总计 25 KB；撞预算或核心前提翻转须整篇重写，禁局部凑字数。
- **报错即提示词与热点收敛**：`cmd/ward` 报错均含原因与 `fix:`；文件体量热点由 `ward doctor` 持续暴露，不对覆盖率设机械硬门槛防凑数。
- **两败验前提与回归保护**：同前提连败 2 次强制停手证伪前提；改/删回归测试须在 PR 正文说明原因。

## 怎么走

1. **非平凡改动**：Issue 定边界与 `criteria` → 代码与窄 `go test` 过 `make check` → 清理冗余新注释与死代码 → 沉淀现状进 `docs/subsystems/` 并关闭 Issue → 按 [vv-pr](../../.agents/skills/vv-pr/SKILL.md) 提交 PR 与跑 [vv-acceptance](../../.agents/skills/vv-acceptance/SKILL.md)。
2. **防复发**：优先 Go 类型系统与 `cmd/ward` 静态门禁，机检上线同批删掉 `AGENTS.md` 旧文字。
3. **同步素材**：在同级仓更新原素材后仅同步轻量成品至 `assets/`。

## 为什么这样

- **机检带 `fix:` + 上下文硬预算**：让 agent 一次改对，防止常驻规则与 skill 在局部补丁中无限膨胀。
- **双层 SSOT + 减法审查**：消除仓内过时过程文档，用只减不加的审查对抗 AI 加法偏置。
- **纯 Go `cmd/ward`**：直接基于 `go/packages` 与 `go/ast` 校验零 CGO、包边界与 AST 规范，零外部工具链依赖。

## 怎么验证

- `make check`、`make lint`、`go run ./cmd/ward guard`、`go run ./cmd/ward doctor`、`go run ./cmd/ward modernize`
