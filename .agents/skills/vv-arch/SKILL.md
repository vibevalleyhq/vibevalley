---
name: vv-arch
description: 数智架构收敛（ward arch 数学+Git共变扫描 × LLM接缝四分类与Design-It-Twice × 李雅普诺夫收敛与棘轮咬合证明）。
---

# 数智架构收敛（`vv-arch`）

融合 `improve-codebase-architecture` / `codebase-design` 深模块哲学与 `ward arch` 全仓数学指标；统一用 **Module / Interface / Seam / Adapter / Depth / Leverage / Locality** 与[用语表](docs/README.md#用语)，根治纯 LLM 盲区、定性手挥与回退失忆。

## 1. 数学 + Git 共变扫描（`ward arch`）

先采样锁基线（配 `ward doctor` 总 token 与复杂度上限，防注水刷深度）：

```bash
./scripts/ward.sh arch --scope "<glob>" --concept <业务词> --commits 200 --save /tmp/arch-before.json
```

- **深度与透传**：$D=(T_{\text{prod}}-T_{\text{pub}})/\max(1,T_{\text{pub}})$，$\tau=F_{\text{pass}}/|F|$；近 200 次提交加权抓热区（YAGNI）。
- **单实现假接缝** $U_{\text{trait}}$（*1 adapter = hypothetical seam; 2 = real*）：$m(T)\ge 4 \land k_{\text{prod}}(T)=1$ 方法数。
- **跨 Crate 镜像 DTO** $K_{\text{iso}}$（$\ge 4$ 字段，Jaccard $\ge 0.80$）。
- **散射熵与共变**：有效触达区 $N_{\text{eff}}(c)=2^{H(c)}$ 与跨区同改热点（Locality 流失）。
- **能量** $\mathcal{E} = 4 U_{\text{trait}} + 10 K_{\text{iso}} + 1.5 F_{\text{pass}} + 8 N_{\text{eff}}(c) - 6\ln(1+D_{\text{agg}})$。

## 2. LLM 接缝四分类与删除测试

结合 [docs/subsystems/](docs/subsystems/) 裁决（删后复杂度消失即透传税，散至 $N$ 处才有 Leverage）：

- **C1 进程内**：合并进深模块，禁建 Port/Adapter。
- **C2 本地可替身**（SQLite / Loro / `PresenceHub` / 虚拟时钟）：收拢或走共享总线（`StateFeed` / `NotePresence` / `Outbox`），接口不漏内部接缝。
- **C3 自有跨进程**（`/api/v1`、`nsh`）：`crates/protocol` 进门解码一次，禁叠二层镜像 DTO。
- **C4 真实外部/硬件或破环脊柱**（MOSS / LLM / OS 音视频 / `GatewayPorts`）：唯一留窄 Port 处，剥离业务词并配离线契约测试。
- **同构与记忆**：意外镜像归并至 `crates/protocol`；Ring-0（`v/*`）隔离或承重否决记入 `docs/subsystems/*.md`。

## 3. Design-It-Twice 与替换测试

1. 非平凡接缝并行起 2–3 个正交子代理（1–3 入口窄接口 / 共享总线 / 调用方零样板；非 `C4` 禁加 Adapter），对比先验 $(\Delta T_{\text{pub}}, \Delta U_{\text{trait}}, \Delta K_{\text{iso}}, \Delta N_{\text{eff}})$ 并与用户对齐。
2. 内部不留兼容，认知复杂度 $\le 25$、`LCOM4` $\le 2$；删旧碎片单测，在深模块 Interface 上用真实 `C2` 替身直测。

## 4. 收敛验算与规则咬合

```bash
./scripts/ward.sh arch --scope "<glob>" --concept <业务词> --verify /tmp/arch-before.json
```

1. `ward arch --verify` 须 **`CONVERGED`**（$\Delta \mathcal{E}<0$，$\Delta U_{\text{trait}}\le 0$，$\Delta K_{\text{iso}}\le 0$），附 Before/After Mermaid 图与量化表。
2. **Prove the rules bite**：收紧 `ward.toml` / `ward.lock` 验证违例必拦；跑通 `just check`、[vv-acceptance](.agents/skills/vv-acceptance/SKILL.md) 并 **Callback** 初始问题。
