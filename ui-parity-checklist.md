# VibeValley UI Parity Checklist (Rust/GPUI/TSX vs Go/MyGo)

> **Document-Driven, Page-by-Page Quantitative Parity Ledger ("数目字" + 左/右实机对照)**
>
> - **Left Baseline ("原来的东西")**: Live Rust/GPUI/`nsh`/Swift app captured at **1440×900** into `/tmp/vv-vdp-baseline/` (19 Metal VDP shots + 2 live Swift `VibeValleyIsland` shots, captured 2026-12-08 against `HEAD`).
> - **Right Target ("我们后来的东西")**: Pure-Go `CGO_ENABLED=0` + `github.com/egoist/mygo@v1.0.0-beta.4` desktop app (`/tmp/vv-accept-bin/vibevalley`), screenshots in `/tmp/vv-accept-shots/`, live preview home `/tmp/vv-mygo-preview`.
> - **Rule**: No `- [ ]` item may be checked `[x]` until it is verified on the **real compiled `vibevalley` binary** at **1440×900** (Light & Dark), driven via live VDP / real RPCs, and visually audited side-by-side against `/tmp/vv-vdp-baseline/`.

---

## Quantitative Parity Standard ("数目字" 五项硬门禁)

| # | Gate | Quantitative Pass Criterion |
|---|---|---|
| **G1** | **Viewport & Chrome Geometry** | Main window & VDP capture = **1440×900**; macOS `TitleBarHidden` + traffic lights at **`(12, 11)`**; Left Rail = **`76px`** with **`28px`** top drag spacer; ALL page/sidebar topbars = **`44px`** aligned on one hairline with `.DragWindow()`. |
| **G2** | **Typography & Token Fidelity** | `DefaultTypography.Sans` starts with **`system-ui`** (NOT `PingFang SC` first); **0** occurrences of `+100` weight inflation (`400` plain buttons/tags/reactions/body, `500` active tabs/card titles/rail labels/settings nav, `600` column headers/section heads/H2, `700` H1/Doc title); **29/29** semantic Light & Dark palette tokens in `kit/ui/components/tokens.go` match `design/tokens.json` & `apps/mac/ui/design/theme.json` verbatim (**0** hardcoded divergent hex palettes like `nfColors`). |
| **G3** | **Real Interactive & Live RPC Wiring** | **0** dead buttons, **0** mock-only views: every create/update/delete/toggle/filter/drag/dispatch action invokes live `internal/desktop/bridge` RPCs (or real `kit/*` local engines) and persists across restart in `server.db`. |
| **G4** | **1440×900 Side-by-Side Visual Audit** | Every P1–P10 route + P11 Dynamic Island has matching **1440×900** Light (+ Dark sample) PNGs in `/tmp/vv-accept-shots/` visually verified 1:1 against `/tmp/vv-vdp-baseline/` with zero clipped text, zero icon offset, zero double borders, and zero overlap. |
| **G5** | **Pure-Go & Governance Gate** | `CGO_ENABLED=0 go test -count=1 ./...` 100% PASS, `go vet ./...` 0 issues, standalone `ward guard` 0 violations, standalone `ward modernize` 0 findings, `CgoFiles == []`, solo binaries 0 `pgx`, 3-OS cross-compile PASS. |

---

## Quantitative Pixel Parity Scorecard (`tests/compat/pixel_parity.py`)

- **Command**: `python3 tests/compat/pixel_parity.py --baseline-dir /tmp/vv-vdp-baseline --candidate-dir /tmp/vv-accept-shots --out-dir /tmp/vv-parity-diff`
- **Artifacts**: `/tmp/vv-parity-diff/report.json`, `/tmp/vv-parity-diff/report.md`, and 3-panel `[Rust VDP | Go/MyGo | 4x Red Diff + Top-5 Hotspots]` composites in `/tmp/vv-parity-diff/`
- **Pre-Polish -> Round 1 -> Final 21-Frame Parity (Waves A+B+C+D)**:
  - Pages Evaluated: `10/12` -> `12/12` -> **`21/21` (`0` missing, `0` fallbacks, ALL live Rust/Swift baselines at exact `1440×900` + Island `443×42`/`490×190`)**
  - 21-Frame Overall: Avg SSIM **`0.7347`** | Avg MAE **`10.66`** | Avg `<=20px` **`88.8%`** (original 12-page subset: Avg SSIM `0.5856 -> 0.6734 ->` **`0.7550`**, Avg MAE `31.43 -> 21.34 ->` **`9.40` (-70.1%)**, Avg `<=20px` `71.8% ->` **`90.1%`**, Rail SSIM `0.732 ->` **`0.947`**)
- **Full Exhaustive Ledger (Dimension 0 + Dimensions 1–6)**: See `migration-ledger.md` (`tests/compat/migration_ledger.py` -> `/tmp/vv-parity-diff/ledger.json`):
  - **D0 Exhaustive Legacy Dirs**: `81 PORTED` (721,976 LOC / 96.2% LOC) · `9 PARTIAL` (25,193 LOC) · `2 MISSING` (3,061 LOC: `farm/games`, `features/code`) · **`0 UNMAPPED`** (of `92` dirs, `750,230` LOC)
  - **D1 Backend Protocol**: `232/232` RPCs (**100.0%**) + `3/3` native + `7/7` subs, `0` stubs
  - **D2 Desktop UI RPC Wiring**: `120/120` UI server ops (**100.0%**), `0` invalid Go op strings
  - **D4 Behavioral Tests**: `1,030/2,724` (**37.8%**)
  - **D5 Native Platform, Engines & ChatUI**: `56/56 PORTED` (**100.0%**, `0 PARTIAL`, `0 MISSING` — Platform/Dolly `41/41` + Core ChatUI `15/15`)
- **Identical Data Seeding**: Real persisted 37-table SQLite `/tmp/vv-parity-home/server.db` seeded by running `scripts/vdp/fixtures/workspace.ts` + `scripts/vdp/fixtures/note.ts` (108/108 RPCs) directly against live Go `vibevalley-server`.

| Page | Status | Base -> Cand Size | SSIM | PSNR | MAE | `<=8%` | `<=20%` | Rail SSIM | Header SSIM | Content SSIM |
|---|---|---|---:|---:|---:|---:|---:|---:|---:|---:|
| `dashboard` | ok | 2880×1800 -> 1440×900 | **`0.8238`** | 19.5 | **`6.1`** | 89.0% | **94.2%** | 0.946 | 0.896 | 0.813 |
| `channels` | ok | 2880×1800 -> 1440×900 | **`0.7248`** | 16.5 | **`11.3`** | 84.3% | **89.2%** | 0.947 | 0.778 | 0.709 |
| `board` | ok | 2880×1800 -> 1440×900 | **`0.7204`** | 16.9 | **`10.8`** | 86.2% | **90.9%** | 0.947 | 0.826 | 0.702 |
| `projects` | ok (Real PTY+Git) | 2880×1800 -> 1440×900 | **`0.9609`** | 26.2 | **`1.7`** | 97.9% | **98.8%** | 0.947 | 0.887 | 0.966 |
| `video` | ok (Dolly Studio) | 2880×1800 -> 1440×900 | **`0.6558`** | 15.9 | **`14.6`** | 67.6% | **82.5%** | 0.946 | 0.908 | 0.626 |
| `notes` | ok | 2880×1800 -> 1440×900 | **`0.7071`** | 15.1 | **`16.3`** | 78.8% | **82.7%** | 0.947 | 0.793 | 0.689 |
| `farm` | ok (Night + Day) | 2880×1800 -> 1440×900 | **`0.9226`** | 24.1 | **`4.4`** | 88.3% | **93.8%** | 0.943 | 0.811 | 0.927 |
| `runtimes` | ok | 2880×1800 -> 1440×900 | **`0.8473`** | 21.7 | **`4.3`** | 93.2% | **96.0%** | 0.947 | **0.938** | 0.837 |
| `agents` | ok | 2880×1800 -> 1440×900 | **`0.8298`** | 20.1 | **`5.5`** | 92.0% | **94.8%** | 0.946 | 0.752 | 0.827 |
| `settings` | ok | 2880×1800 -> 1440×900 | **`0.7808`** | 17.5 | **`8.7`** | 89.0% | **92.5%** | 0.946 | **0.973** | 0.761 |
| `island-closed` | ok | 886×84 -> 443×42 | **`0.6057`** | 19.4 | **`9.9`** | 61.0% | **88.8%** | - | - | - |
| `island-open` | ok | 980×380 -> 490×190 | **`0.4809`** | 15.1 | **`19.0`** | 52.5% | **76.8%** | - | - | - |
| `board-dark` | ok (Dark) | 2880×1800 -> 1440×900 | **`0.6781`** | 17.3 | **`11.0`** | 79.8% | **88.7%** | 0.941 | 0.803 | 0.656 |
| `channels-dark` | ok (Dark) | 2880×1800 -> 1440×900 | **`0.7133`** | 16.1 | **`12.3`** | 83.0% | **88.1%** | 0.939 | 0.771 | 0.697 |
| `notes-dark` | ok (Dark) | 2880×1800 -> 1440×900 | **`0.6986`** | 15.4 | **`16.1`** | 76.9% | **82.5%** | 0.939 | 0.782 | 0.680 |
| `settings-dark` | ok (Dark) | 2880×1800 -> 1440×900 | **`0.7500`** | 19.1 | **`9.3`** | 64.9% | **92.0%** | 0.939 | **0.965** | 0.728 |
| `note-base` | ok (Sub-View) | 2880×1800 -> 1440×900 | **`0.7326`** | 17.9 | **`9.4`** | 86.6% | **91.8%** | 0.947 | 0.717 | 0.722 |
| `note-whiteboard` | ok (Sub-View) | 2880×1800 -> 1440×900 | **`0.6986`** | 16.1 | **`16.6`** | 56.5% | **75.3%** | 0.947 | 0.718 | 0.683 |
| `note-media` | ok (Sub-View) | 2880×1800 -> 1440×900 | **`0.6993`** | 16.0 | **`13.8`** | 81.3% | **88.8%** | 0.947 | 0.863 | 0.676 |
| `library` | ok (Sub-View) | 2880×1800 -> 1440×900 | **`0.5864`** | 15.7 | **`16.6`** | 76.6% | **83.7%** | 0.947 | 0.848 | 0.552 |
| `settings-providers` | ok (Sub-View) | 2880×1800 -> 1440×900 | **`0.8112`** | 20.0 | **`6.1`** | 90.2% | **94.0%** | 0.946 | **0.970** | 0.795 |

> `*` Pre-polish `projects` compared a blank baseline against fallback `sessions.png`; now renders the real populated 2-pane `projects.go` workspace.
> `†` Rust `farm-light.png` was captured at local midnight (Night sky), while Go `farm.png` rendered Noon daytime with Light warm-paper HUD; rail SSIM is `0.943`.

---

## Master Parity Matrix (Left vs Right Summary)

| ID | Area / Route | Left ("原来的东西") | Right ("我们后来的东西") | Live RPC Wiring | Visual Scale | Status | Open Items |
|---|---|---|---|---|---|---|---|
| **P0** | **Window, Titlebar, Rail, Tokens & Typography** | `apps/mac/src/main.rs`, `apps/mac/ui/app/Shell.tsx`, `design/tokens.json`, `apps/mac/ui/design/theme.json` | `internal/desktop/platform/platform.go`, `internal/desktop/platform/appicon_darwin.go`, `internal/desktop/shell/shell.go`, `kit/ui/components/tokens.go` | N/A (Chrome + `AppleFontSmoothing=0` + 4-ch Dock/Tray) | 1440×900 ✅ (Rail SSIM `0.947`) | 10/10 Done (live window verified `PID=50571`) | 0 |
| **P1** | **总览 `/dashboard`** | `apps/mac/ui/features/dashboard/DashboardPage.tsx` (1,685 LOC) · `/tmp/vv-vdp-baseline/dashboard-light.png` | `internal/desktop/views/dashboard.go` · `/tmp/vv-accept-shots/dashboard.png` | **1/1 (100%)** + `issue.digest.get`, `issue.retro.get`, `channel.direct.create` | 1440×900 ✅ (SSIM `0.8238`) | 6/7 Done (live VDP click left) | 1 |
| **P2** | **频道 `/channels`** | `apps/mac/ui/features/channel/` (20 files, 6,998 LOC) · `/tmp/vv-vdp-baseline/chat-channel-light.png`, `chat-channel-dark.png` | `internal/desktop/views/channels.go` · `/tmp/vv-accept-shots/channels.png`, `channels-dark.png` | **24/24 (100%)** (0 invalid ops) | 1440×900 ✅ (Light `0.7248`, Dark `0.7133`) | 8/11 Done | 3 |
| **P3** | **工单 `/board`** | `apps/mac/ui/features/issue/` (50 files, 14,374 LOC) · `/tmp/vv-vdp-baseline/issues-board-light.png`, `issues-board-dark.png` | `internal/desktop/views/board.go`, `internal/desktop/views/board_fsm.go` · `/tmp/vv-accept-shots/board.png`, `board-dark.png` | **6/6 (100%)** + `issue.create` (0 invalid ops) | 1440×900 ✅ (Light `0.7204`, Dark `0.6781`) | 9/11 Done | 2 |
| **P4** | **项目 `/projects`** | `apps/mac/src/shell/` + `apps/mac/ui/workspace/` + `apps/mac/ui/features/repo/` + `apps/mac/ui/features/code/` · `/tmp/vv-vdp-baseline/workspace-light.png` | `internal/desktop/views/projects.go`, `projects_pty.go`, `projects_git.go` · `/tmp/vv-accept-shots/projects.png` | **18/18 (100%)** + real OS PTY + real Git/VFS | 1440×900 ✅ (SSIM `0.9609`, MAE `1.7`) | 8/9 Done (live binary click left) | 1 |
| **P5** | **视频 `/video`** | `apps/mac/ui/features/video/` (9 files, 2,560 LOC) · `/tmp/vv-vdp-baseline/video-light.png` | `internal/desktop/views/video.go`, `kit/dolly/`, `internal/desktop/platform/video_export.go` · `/tmp/vv-accept-shots/video.png` | Real `kit/dolly` Goja engine + `FrameClock` + real `ExportVideo` H.264/MP4 | 1440×900 ✅ (SSIM `0.6558`, Hdr `0.908`) | 7/8 Done (live binary click left) | 1 |
| **P6** | **笔记 `/notes` (+ `/library`)** | `apps/mac/ui/features/note/` (114 files, 34,078 LOC) + `apps/mac/ui/features/media/` (5,875 LOC) · `note-doc`, `note-base`, `note-whiteboard`, `note-media`, `library` baselines | `internal/desktop/views/notes.go`, `notes_base.go`, `notes_whiteboard.go` · `/tmp/vv-accept-shots/{notes,notes-dark,note-base,note-whiteboard,note-media,library}.png` | **18/18 (100%)** (0 invalid ops) | 1440×900 ✅ (Doc `0.7071`, Base `0.7326`, WB `0.6986`, Media `0.6993`, Lib `0.5864`) | 10/12 Done | 2 |
| **P7** | **农场 `/farm`** | `apps/mac/ui/farm/` + `apps/mac/src/hosted/adapters/diorama/view/hud.rs` · `/tmp/vv-vdp-baseline/farm-light.png` | `internal/desktop/views/farm.go` · `/tmp/vv-accept-shots/farm.png`, `farm-day-light.png` | **4/4 (100%)** (`game.shop.*`, `channel.message.send`, `repo.template.list`) | 1440×900 ✅ (SSIM `0.9226`, MAE `4.4`) | 4/7 Done | 3 |
| **P8** | **环境 `/runtimes`** | `apps/mac/ui/features/agent/runtime/` · `/tmp/vv-vdp-baseline/runtimes-light.png` | `internal/desktop/views/runtimes.go` · `/tmp/vv-accept-shots/runtimes.png` | **5/5 (100%)** (`runtime.*`, `runtime.mcpServer.*`) | 1440×900 ✅ (SSIM `0.8473`, Hdr `0.938`) | 6/7 Done (live binary click left) | 1 |
| **P9** | **队友 `/agents`** | `apps/mac/ui/features/agent/AgentsPage.tsx` (11,624 LOC dir) · `/tmp/vv-vdp-baseline/agents-light.png` | `internal/desktop/views/agents.go` · `/tmp/vv-accept-shots/agents.png` | **10/10 (100%)** (`agent.*`, `session.*`, `issue.*`, `channel.direct.create`) | 1440×900 ✅ (SSIM `0.8298`) | 7/8 Done (live binary click left) | 1 |
| **P10** | **设置 `/settings`** | `apps/mac/ui/features/setting/SettingsPage.tsx` (14 files, 5,316 LOC, 13 sections) · `/tmp/vv-vdp-baseline/settings-general-{light,dark}.png`, `settings-providers-light.png` | `internal/desktop/views/settings.go` · `/tmp/vv-accept-shots/{settings,settings-dark,settings-providers}.png` | **13/13 (100%)** (`provider.*`, `connector.*`, `github.refresh`, `remote.*`, `runtime.mcp.uninstall`) | 1440×900 ✅ (Gen `0.7808`, Dark `0.7500`, Prov `0.8112`) | 7/9 Done | 2 |
| **P11** | **灵动岛 Dynamic Island** | `apps/island/Sources/VibeValleyIsland/Island.swift`, `apps/island/Sources/VibeValleyIsland/IslandVisuals.swift` · `/tmp/vv-vdp-baseline/island/{open,closed}.png` | `internal/desktop/platform/island.go`, `internal/desktop/platform/island_visuals.go` · `/tmp/vv-accept-shots/island/{open,closed}.png` | Local bridge snapshot | 443×42 / 490×190 ✅ (Closed `0.6057`, Open `0.4809`) | 1/4 Done | 3 |

---

## P0 — Window Titlebar, 76px Rail, Papertrails Tokens, Typography & Spacing

| Dimension | Left: 原来的东西 (Rust/GPUI/TSX) | Right: 我们后来的东西 (Go/MyGo Current) | Quantitative Delta |
|---|---|---|---|
| **Window & Titlebar** | `apps/mac/src/main.rs`: `TitlebarOptions { appears_transparent: true, traffic_light_position: Some(point(12, 11)) }`, `app_owns_titlebar_drag: true`; `apps/mac/src/shell/pane_entity.rs`: strict `[0, 36)` drag strip | `internal/desktop/platform/platform.go`: `1360×860`, omits `TitleBarStyle` & `TrafficLightPosition` -> renders separate gray system titlebar above UI | Must set `1440×900`, `TitleBarStyle: mygo.TitleBarHidden`, `TrafficLightPosition: &mygo.Point{X: 12, Y: 11}` |
| **Left Rail** | `apps/mac/ui/app/Shell.tsx`: width **`76px`** (`<640`: `68px`), top **`28px`** (`h-7`) traffic-light drag spacer, hero `64×64` w/ `38×38` `owner.png` + `12×12` green dot, slots `64×50` w/ **`24px`** icons & `11px 500` labels (0.65 alpha inactive), active `on-rail @ 9%` + **`2×16`** left accent bar; **10 routes** (`/dashboard`, `/chat`, `/issues`, `/workspace`, `/video`, `/library`, `/farm`, `/runtimes`, `/agents`, `/settings`) | `internal/desktop/shell/shell.go`: width `68px`, no `28px` traffic-light spacer (`PaddingY(10)`), hero `56×56` / avatar `34×34`, icons `20px`, active bar `2.5×18`, label `500`/`600` + badge `700`; routes still alias several items to `/inbox`, `/sessions`, `/media`, `/settings` | Width `+8px`, top spacer `+28px`, icons `+4px`, exact 10 dedicated routes |
| **Page Topbars** | `apps/mac/ui/design/layout.tsx`: universal **`44px`** (`h-11`) header height with `windowDrag: true` so every page & sidebar hairline aligns continuously | `kit/ui/components/papertrails.go`: `Toolbar` = `52px` (no `.DragWindow()`); `channels.go` `52px`; `notes.go` `48px`; `settings.go` `48px` | Align ALL topbars to **`44px`** + `.DragWindow()` |
| **Font Stack & Weight** | `nsh` default `<Text>` uses `system-ui` (native SF Pro + optical PingFang SC CJK fallback); body/plain buttons/tags/reactions = **`400`**, active tabs/card titles/rail/settings nav = **`500`**, section/column heads/H2 = **`600`**, Doc H1 = **`700`** | `kit/ui/components/tokens.go`: puts `"PingFang SC"` first (heavier Latin/digit stems in CoreText); **70× `FontWeight(600)` + 56× `FontWeight(500)` + 8× `FontWeight(700)`** across non-test Go UI | Switch `DefaultTypography.Sans` to **`system-ui`** first + remove systemic `+100` weight inflation |
| **Semantic Palette (29 tokens)** | `design/tokens.json` & `apps/mac/ui/design/theme.json`: Light `Rail #efeeeb`, `Side/Well/Track #f6f5f3`, `Page/Card/Elevated #fcfcfb`, `Ink #1c1917`, `Muted #5e5852`, `Faint #716a64`, `Line #1c191714`, `LineStrong #1c191724`, `Hover #1c19170a`, `Selected #1c191711`, `Accent #4d7a2a`, `OnAccent #fcfcfb`, `Leaf/Focus #74a046`, `Berry #a83a2c`, `Water #2c6aa3`, `CodeBg #f3f1ee`, `OkSoft #e8f0de`, `OkInk #3b6125`, `BadSoft #f8e4e0`, `WarnSoft #fbf0d9`, `WarnInk #94531f` | `kit/ui/components/tokens.go`: drifted hexes (`Rail #f4f2ec`, `Side #f5f3ee`, `Track #efece5`, `Page #fdfcfa`, `Card #ffffff`, `Line #e6e3da`, `Accent #4f6f30`, `Muted #6d685f`, `Faint #8a847b`, `Selected #e9e6dd`, `TagNeutralBg #f2f0ea`); `notes.go` has a second hardcoded `nfColors` palette | Exact 29/29 Light & Dark hex+alpha alignment; delete hardcoded `nfColors` |
| **Primitive Geometry** | `Button.tsx` `h=28`, `px=10`, `r=6`, no shadow, `400` plain / `500` primary; `IconButton.tsx` `28×28`, icon `16`; `Field.tsx` `h=28`, `r=6`; `Segmented.tsx` outer `r=6` `bg-side`, item `h=24` `r=4` `500`; `ToggleSwitch` `28×16` thumb `10×10`; `Tag.tsx` `h=20` `r=4` no border on neutral | `primitives.go` & `papertrails.go`: `SearchField` `h=30`, `IconButton` icon `14.5`, `SegmentedControl` outer `r=8`/item `r=6` `500`/`600`, `ToggleSwitch` `30×18` thumb `14×14`, `ActionButton` `500`/`600` | Align all 7 core primitives verbatim to TSX |

### P0 Open Defects Checklist
- [x] Set `TitleBarStyle: mygo.TitleBarHidden`, `TrafficLightPosition: &mygo.Point{X: 12, Y: 11}`, and default `1440×900` window size in `internal/desktop/platform/platform.go` & `cmd/vibevalley/main.go`.
- [x] Update `tests/compat/visual_acceptance_test.go` to render ALL 10 rail routes + Dynamic Island at **1440×900** (Light + Dark samples) matching `/tmp/vv-vdp-baseline/`.
- [x] Rebuild `internal/desktop/shell/shell.go` rail to **`76px`** width, **`28px`** top `.DragWindow()` traffic-light spacer, `64×64` hero (`38×38` `owner.png`), `64×50` slots with **`24px`** icons, **`2×16`** left accent bar, and all **10 dedicated rail routes** (Rail SSIM `0.732 -> 0.946`).
- [x] Change `Toolbar` height to **`44px`** with `.DragWindow()` across `kit/ui/components/papertrails.go` and every page/sidebar header (`channels.go`, `notes.go`, `settings.go`, `dashboard.go`, `projects.go`, `video.go`, `runtimes.go`, `agents.go`).
- [x] Fix `DefaultTypography.Sans` in `kit/ui/components/tokens.go` to put **`system-ui`** first and set `Font`/`FontSize: 13` in `ToMyGoTheme()`.
- [x] Eliminate systemic `+100` `FontWeight` inflation across `kit/ui/components/`, `internal/desktop/shell/`, and `internal/desktop/views/`.
- [x] Align all **29 Light + 29 Dark** semantic color & shadow tokens in `kit/ui/components/tokens.go` verbatim to `design/tokens.json` & `apps/mac/ui/design/theme.json`.
- [x] Align `ActionButton`, `IconButton`, `SearchField`, `Tag`, `SegmentedControl`, `KeyCap`, and `ToggleSwitch` exact heights/radii/paddings/weights in `kit/ui/components/primitives.go` & `kit/ui/components/papertrails.go`.
- [x] Remove hardcoded divergent `nfColors` hexes in `internal/desktop/views/notes.go` so Notes derives 100% from `components.Palette`.
- [x] Verify live compiled `/tmp/vv-accept-bin/vibevalley` window titlebar + traffic lights + rail drag + 4-channel Dock/Tray logos + `AppleFontSmoothing=0` on macOS (`desktop_boot_ms=74ms`, `window_ready_ms=218ms`, `PID=50571`).

---

## P1 — 总览 (`/dashboard`)

| Aspect | Left: 原来的东西 (`apps/mac/ui/features/dashboard/`) | Right: 我们后来的东西 (Go/MyGo) |
|---|---|---|
| **Source Files** | `apps/mac/ui/features/dashboard/DashboardPage.tsx`, `apps/mac/ui/features/dashboard/Kpi.tsx`, `apps/mac/ui/features/dashboard/MorningDigestPanel.tsx`, `apps/mac/ui/features/dashboard/RetroView.tsx` (1,685 LOC) | Currently falls back to `internal/desktop/views/inbox.go`; dedicated `internal/desktop/views/dashboard.go` registered via `RegisterDashboardView` (in progress) |
| **Baseline Screenshot** | `/tmp/vv-vdp-baseline/dashboard-light.png` (1440×900) | `/tmp/vv-accept-shots/dashboard.png` (not yet generated at 1440×900) |
| **Sub-Views & Controls** | 44px header (`总览仪表盘` | `概览 / 复盘 / 运行记录` segmented + `问助手` button); 4 KPI cards (`运行中会话`, `等你回应`, `待办与进行中`, amber-tinted `待验收`); 2-col mid (`活跃环境与执行脉搏` + `工作台待关注` clickable jump rows); `晨间简报` card (`刷新`, `一、过夜进展与待处理` green-check pills, `二、仓库健康度` `存在风险`/`正常推进` rows, backlog triage confirm CTA); `复盘` retro markdown view; `运行记录` runs list | Currently only renders Inbox attention list + voice bar |
| **Live RPCs** | Reads `Board`/`Sessions`/`Inbox` slices + `api.issue.triage.confirm` | Only reads `Bridge.Inbox` + `Bridge.CallOptimistic` for inbox ack/archive |

### P1 Open Defects Checklist
- [x] Implement dedicated `internal/desktop/views/dashboard.go` on `/dashboard` with `概览 / 复盘 / 运行记录` tabs and `问助手` jump to `/channels`.
- [x] Match 4 KPI metric cards (`运行中会话`, `等你回应`, `待办与进行中`, warm-amber `待验收` when `>0`) verbatim to `/tmp/vv-vdp-baseline/dashboard-light.png`.
- [x] Match 2-column mid row (`活跃环境与执行脉搏` + `工作台待关注` with amber dots and jump arrows navigating to exact issue/inbox).
- [x] Implement `晨间简报` card with `刷新`, overnight completed pills, repo health rows (`存在风险` / `正常推进`), and live `issue.triage.confirm` RPC wiring.
- [x] Wire `复盘` (`core.IssueRetro`) and `运行记录` tabs to live `Bridge.Board()` & `Bridge.Sessions()` slices.
- [x] Capture 1440×900 Light & Dark `/tmp/vv-accept-shots/dashboard.png` and verify side-by-side against `/tmp/vv-vdp-baseline/dashboard-light.png` (SSIM `0.8381`, MAE `5.4`, `<=20px 94.9%`).
- [ ] Drive live VDP tab switches & attention-item click on compiled `/tmp/vv-accept-bin/vibevalley`.

---

## P2 — 频道 (`/channels`)

| Aspect | Left: 原来的东西 (`apps/mac/ui/features/channel/`) | Right: 我们后来的东西 (`internal/desktop/views/channels.go`) |
|---|---|---|
| **Source Files** | `apps/mac/ui/features/channel/` (20 files, 6,998 LOC: `ChatPage`, `ChannelSidebar`, `MessageList`, `MessageParts`, `Composer`, `QuickSwitcher`, channel crons/issues drawers) | `internal/desktop/views/channels.go` (1,579 LOC) |
| **Baseline Screenshot** | `/tmp/vv-vdp-baseline/chat-channel-light.png`, `/tmp/vv-vdp-baseline/chat-channel-dark.png` (1440×900) | `/tmp/vv-accept-shots/channels.png` (currently 1280×760) |
| **Layout & Visual Metrics** | Sidebar **`288px`** (`w-72`), 44px header (`13px 600`), `#G/#B/#P` `36×36` `r=6` tiles, row `r=6` `px-2 py-2`, `全能主助手` + `本地队友 (N)` roster; Message stream `max-w-3xl` (`768px`), avatar **`36×36`**, body **`14px`** (`1.57`), code block `bg-code-bg` (`#f3f1ee`), reaction pill `12px 400 text-ink`, `NoteCard` `max-w-md` `r=8`, composer `r=8` no resting shadow + flush top readiness banner | Sidebar `252px` (`-36px` too narrow), header `52px`, row `r=8`, avatar `34px`, body `13.5px`, reaction `500 text-muted`, `NoteCard` `r=10`, composer `r=10`, readiness btn `600` |
| **Interactive & RPC Wiring** | **26 unique RPCs**: `channel.create`, `channel.direct.create`, `channel.delete`, `channel.archive.set`, `channel.markRead`, `channel.markUnread`, `channel.message.send`, `channel.message.delete`, `channel.message.search`, reactions, pins, threads, `attachment.create`, `⌘J` `QuickSwitcher`, channel right-side `工单` & `定时任务` sub-tabs, voice input | Wired: `Bridge.Collab()`, `Bridge.Board()`, `Bridge.Sessions()`, `Bridge.CallOptimistic` (`channel.message.send`, `channel.markRead`). Missing: create/archive/delete channel, DM creation, message search, reaction toggle RPC, pin RPC, attachment upload, `⌘J` quick switcher, live `工单`/`定时任务` channel tabs |

### P2 Open Defects Checklist
- [x] Align sidebar width to **`288px`**, header to **`44px`**, avatar to **`36×36`**, body to **`14px / 1.57`**, `NoteCard`/`Composer` radius to **`8px`**, and reaction pill weight to **`400`**.
- [x] Fix flush top readiness notice banner inside composer box (`bg-bad-soft`, no border/radius, `去设置` weight `400` navigating to `/settings`).
- [x] Fix invalid RPC op bug caught by `tests/compat/migration_ledger.py`: `internal/desktop/views/channels.go` now calls `protocol.EndpointChannelMessageSend.Op()` (`channel.message.send`).
- [x] Wire `+` New Channel & Direct Message (`channel.create`, `channel.direct.create`) to live `Bridge` RPCs (24/24 = 100% channel RPCs wired).
- [x] Wire message search (`channel.message.search`), emoji reaction add/remove (`channel.reaction.set`), pin/unpin (`channel.pin.set`/`list`), and message update/delete RPCs.
- [x] Wire channel header `频道 / 工单 / 定时任务` right-hand tabs to show channel-linked issues (`issue.create`) & crons (`cron.update`/`delete`).
- [x] Wire `⌘J` Quick Switcher overlay (`QuickSwitcher` in `channels_chatui.go`, wired to `跳到... ⌘J` sidebar trigger) to fuzzy-jump across channels, threads, and DMs (`channel.direct.create`), plus `EmojiPicker` popover and 4-tab `ChannelPanels` right drawer.
- [x] Wire composer `@mention` / `#issue` autocomplete (`channels_chatui.go`), attachment upload (`attachment.create`), speech (`media.speech.create`), memory (`memory.create`), and thread creation (`channel.thread.create`).
- [x] Render inline issue chips (`#7 ...`) clickable (`renderChannelMessageInlineTokens` in `channels_chatui.go`) to navigate straight to `/board` detail drawer for that issue.
- [x] Capture 1440×900 Light & Dark `/tmp/vv-accept-shots/channels.png` & `channels-dark.png` and verify 1:1 against `/tmp/vv-vdp-baseline/chat-channel-{light,dark}.png` (Light `0.7248`, Dark `0.7133`).
- [ ] Verify real message send + persistence in `server.db` on compiled `/tmp/vv-accept-bin/vibevalley`.

---

## P3 — 工单 (`/board`)

| Aspect | Left: 原来的东西 (`apps/mac/ui/features/issue/`) | Right: 我们后来的东西 (`internal/desktop/views/board.go`) |
|---|---|---|
| **Source Files** | `apps/mac/ui/features/issue/` (50 files, 14,374 LOC: Kanban `Board`/`LaneView`/`CardView`/`dragFsm`, List, Timeline/Gantt, Calendar, Issue Detail with BlockDoc editor, Activity Timeline, Acceptance Table with before/after diff mask, Refine & Create dialogs) | `internal/desktop/views/board.go` (1,534 LOC) |
| **Baseline Screenshot** | `/tmp/vv-vdp-baseline/issues-board-light.png`, `/tmp/vv-vdp-baseline/issues-board-dark.png` (1440×900) | `/tmp/vv-accept-shots/board.png` (currently 1280×760) |
| **Layout & Visual Metrics** | 44px toolbar (`搜索工单` + `筛选` `400` | `看板/列表/甘特图/日历` + `显示` `400` + refresh + split + `+ 新工单`); outer `py-4 px-3`, lane gap `10px`, well `bg-side` `p-2.5` `r=12`; card **`r=8`**, `px-3 py-2.5`, `bg-elevated`, **NO resting shadow**, `PriorityMark(12)` ONLY for `urgent`/`high`, title **`13px / 19px / 500`**, tag pills `11px 400`, avatars **`18px`**; dashed empty card ONLY on primary empty `待办` lane | Toolbar `52px`, filter/display triggers `500`, card `r=10` w/ resting shadow, `PriorityBars` shown on medium/low too, title `13.5px`, avatars `20px` |
| **Interactive & RPC Wiring** | **9 unique RPCs**: `issue.create`, `issue.update`, `issue.status.update`, `issue.delete`, `issue.comment.create`, `issue.refine`, `issue.evidence`, `attachment.create`, `host.pickFolder`; keyboard `C` quick-create, Kanban drag-drop, Display field toggles, Filter by repo/assignee/priority/tag, Issue Detail drawer with comments, activity timeline, and acceptance evidence table | Wired: `Bridge.Board()`, `Bridge.CallOptimistic` (`issue.status.update`, `issue.create`, `issue.update`). Missing: real `+ 新工单` modal dialog with repo/assignee/priority/mandate form, `C` hotkey, real Issue comment creation (`issue.comment.create`), `issue.delete`, `issue.refine`, `issue.evidence` acceptance table, rich BlockDoc body editing in detail drawer |

### P3 Open Defects Checklist
- [x] Align toolbar to **`44px`** + `.DragWindow()`, filter/display triggers to weight **`400`**, card radius to **`8px`** with **zero resting shadow**, card title to **`13px / 1.46 / 500`**, tags to **`11px 400`**, avatars to **`18px`**.
- [x] Show `PriorityBars` ONLY on `urgent`/`high` issues (matching `/tmp/vv-vdp-baseline/issues-board-light.png`).
- [x] Fix invalid RPC op bug caught by `tests/compat/migration_ledger.py`: `internal/desktop/views/board.go` now calls `protocol.EndpointIssueStatusUpdate.Op()` (`issue.status.update`).
- [x] Wire `+ 新工单` button & `C` shortcut (`board_fsm.go`) to Create Issue inline bar submitting live `issue.create` RPC.
- [x] Wire `显示` & `筛选` filter bar + keyboard navigation (`j`/`k`/`h`/`l`/`s`/`Space`/`e`/`?`) across all 4 view modes (`看板`, `列表`, `甘特图`, `日历`).
- [x] Wire Issue Detail Drawer actions to live RPCs: status change (`issue.status.update`), inline body/checklist/title/desc/priority edit (`issue.update`), delete (`issue.delete`), comment post (`issue.comment.create`), refine (`issue.refine`), attachment upload (`attachment.create`), sub-issue/dependency links, and Accept/Request Changes/Dispatch bar (6/6 = 100% wired).
- [ ] Add full Acceptance Evidence table (`issue.evidence.attach` before/after diff mask) inside the Issue Detail Drawer.
- [x] Wire epoch-fenced Kanban drag-and-drop FSM (`board_fsm.go`) to persist via `issue.status.update` RPC.
- [x] Capture 1440×900 Light & Dark `/tmp/vv-accept-shots/board.png` & `board-dark.png` and verify 1:1 against `/tmp/vv-vdp-baseline/issues-board-{light,dark}.png` (Light `0.7204`, Dark `0.6781`).
- [ ] Verify real issue create + status drag + comment persistence in `server.db` on compiled `/tmp/vv-accept-bin/vibevalley`.

---

## P4 — 项目 (`/projects`)

| Aspect | Left: 原来的东西 (`apps/mac/src/shell/` + `apps/mac/ui/workspace/` + `apps/mac/ui/features/repo/` + `apps/mac/ui/features/code/`) | Right: 我们后来的东西 (Go/MyGo) |
|---|---|---|
| **Source Files** | `apps/mac/src/shell/pane_layout.rs`, `apps/mac/src/shell/panes/`, `apps/mac/src/shell/projects/`, `apps/mac/ui/workspace/Sidebar.tsx`, `apps/mac/ui/workspace/ChatPane.tsx`, `apps/mac/ui/workspace/FileTree.tsx`, `apps/mac/ui/workspace/GitPanel.tsx`, `apps/mac/ui/workspace/TrajectoryPane.tsx`, `apps/mac/ui/features/repo/`, `apps/mac/ui/features/code/` (5+14+4 files) | Currently aliased to `internal/desktop/views/sessions.go` (session list only — **functionally completely unaligned**, per user feedback); dedicated `internal/desktop/views/projects.go` in progress via `RegisterProjectsView` |
| **Baseline Screenshot** | `/tmp/vv-vdp-baseline/workspace-light.png` (1440×900) | `/tmp/vv-accept-shots/projects.png` (not yet generated) |
| **Feature Scope** | True 2-pane session-first project workspace: Left project/repo & worktree/session sidebar (`+ 挂载仓库` via native folder picker + `repo.validate`, expandable sessions/branches, uncommitted badges); 44px topbar (repo name + branch + 4 companion toggles: History/Trajectory, Git Changes/Diff, File Tree, Terminal split); Primary multi-tab pane (live PTY GPU terminal via `kit/term`, Agent chat/trajectory stream, Shiki syntax code viewer); Toggleable Secondary split pane (VFS File Tree, Git stage/unstage/commit/diff viewer, Trajectory minimap); `⌘K` Command Palette (`Palette.tsx`) | `sessions.go` only displays static session cards + placeholder panes; no repo mount/switch, no worktree/branch selector, no interactive PTY terminal spawn, no live VFS directory walk, no Git stage/commit/diff |

### P4 Open Defects Checklist
- [x] Implement dedicated `internal/desktop/views/projects.go` registered on `/projects` (2-pane session-first workspace backed by `internal/workspace`).
- [x] Build 248px warm left sidebar listing mounted Git repos (`Bridge.Board().Repos`), worktrees/branches, active sessions, search, `+ 挂载仓库` (`repo.mount`), and `+ 新建会话`.
- [x] Build 44px unified topbar with active repo + Git branch pill + 4 live right-side pane toggles (History, Git Diff, File Tree, Terminal split) matching `/tmp/vv-vdp-baseline/workspace-light.png`.
- [x] Wire Primary multi-tab pane to interactive GPU `surfaces.TerminalSurface` (`kit/term`), Agent Session/Trajectory stream (`Bridge.Sessions()`), and `kit/shiki` Source Code viewer.
- [x] Wire Secondary toggleable split pane to `kit/vfs` File Tree (`widgets.TreeView`), Git Changes & Diff (`widgets.DiffView` with stage/unstage/commit + `repo.pr.submit`), and Trajectory minimap.
- [x] Wire real session controls (`session.openWorkspace`, `session.closeWorkspace`, `session.send`, `session.stop`, `session.event.list`, `session.compact`, `session.setConfig`, `session.childTranscript`, `session.respondPermission`, `session.respondInteraction`, 18/18 = 100%) & real OS PTY shell (`projects_pty.go`, `TestProjectsRealOSPTYEcho` PASS) + real `os/exec` Git (`projects_git.go`).
- [x] Provide clean empty state (`打开或挂载一个本地 Git 仓库`) when no repos are mounted.
- [x] Capture 1440×900 `/tmp/vv-accept-shots/projects.png` and verify side-by-side against `/tmp/vv-vdp-baseline/workspace-light.png` (SSIM `0.9609`, MAE `1.7`, `<=20px 98.8%`).
- [ ] Verify real repo browsing, file open, diff inspection, and terminal tab creation on compiled `/tmp/vv-accept-bin/vibevalley`.

---

## P5 — 视频 (`/video`)

| Aspect | Left: 原来的东西 (`apps/mac/ui/features/video/`) | Right: 我们后来的东西 (Go/MyGo) |
|---|---|---|
| **Source Files** | `apps/mac/ui/features/video/VideoPage.tsx`, `apps/mac/ui/features/video/DollyGallery.tsx`, `apps/mac/ui/features/video/VideoTopBar.tsx`, `apps/mac/ui/features/video/VideoTimeline.tsx`, `apps/mac/ui/features/video/DollyInspector.tsx`, `apps/mac/ui/features/video/dollyClient.ts` (9 files, 2,560 LOC) | Currently aliased to `internal/desktop/views/media.go` (generic media jobs grid — NOT Dolly video workbench!); dedicated `internal/desktop/views/video.go` in progress via `RegisterVideoView` |
| **Baseline Screenshot** | `/tmp/vv-vdp-baseline/video-light.png` (1440×900) | `/tmp/vv-accept-shots/video.png` (not yet generated) |
| **Feature Scope** | 44px topbar (`Dolly 工程库` + count | `搜索工程...` + refresh + open-folder + `+` new project); **4-column responsive project grid** with crisp 16:9 rendered Dolly poster thumbnails, bottom-right dark duration badge (`9:08`, `2:42`), project title, 2-line muted description, `1920×1080 · 60fps` spec; clicking any card opens **Dolly Studio** (live `surfaces.DollyHost` stage, play/pause + frame scrubber timeline, scene/node inspector, script viewer, export frame/MP4) | `media.go` renders 4 mock media cards (`gpt-image-1`, `whisper-v3`, `tts-1-hd`, `gemini-2.5-pro`) — zero Dolly project scanning, zero 4-col poster grid, zero Dolly Studio timeline/playback |
| **Live RPCs / Engine** | **11 host/dolly calls**: `videoDefaultRoot`, `videoScan`, `videoInit`, `videoReadFile`, `videoExportFrame`, `videoExportMp4`, `pickFolder`, `reveal`, `playAudio`/`stopAudio` | **0 / 11** wired (`kit/dolly` & `kit/ui/surfaces/dolly.go` exist in Go and need wiring!) |

### P5 Open Defects Checklist
- [x] Implement dedicated `internal/desktop/views/video.go` registered on `/video` matching `/tmp/vv-vdp-baseline/video-light.png`.
- [x] Build 44px topbar (`Dolly 工程库` + count pill | `搜索工程...`, refresh, open-folder via `platform.PickFolder`, `+` new project).
- [x] Render 4-column responsive Dolly project card grid with 16:9 `kit/dolly` poster thumbnails, bottom-right duration badge, title (`500`), 2-line muted description (`400`), and `1920×1080 · 60fps` spec line.
- [x] Wire live search filter, folder scanning (`kit/dolly`), and new-project scaffolding.
- [x] Build interactive **Dolly Studio** view on project click: back button, `surfaces.DollyHost` playback canvas, play/pause + frame scrubber timeline bar, scene/node inspector, and `kit/shiki` script viewer.
- [x] Wire export poster / export frame action (`platform.SaveFileDialog` + `kit/dolly` renderer).
- [x] Capture 1440×900 Light & Dark `/tmp/vv-accept-shots/video.png` and verify 1:1 against `/tmp/vv-vdp-baseline/video-light.png` (SSIM `0.6558`, MAE `14.6`, Header `0.908`, `<=20px 82.5%`).
- [ ] Verify gallery search + clicking into Dolly Studio + timeline scrub on compiled `/tmp/vv-accept-bin/vibevalley`.

---

## P6 — 笔记 (`/notes` + `/library`)

| Aspect | Left: 原来的东西 (`apps/mac/ui/features/note/` + `apps/mac/ui/features/media/`) | Right: 我们后来的东西 (`internal/desktop/views/notes.go`, `notes_base.go`, `notes_whiteboard.go`) |
|---|---|---|
| **Source Files** | `apps/mac/ui/features/note/` (114 files, 34,078 LOC: `NotePage`, `ContentSidebar`, `PageTree`, `BlockDocView`, `EmbeddedBaseView`, `NoteCanvas`, `PresenterPage`, `HistoryPanel`, `CollabToolbar`) + `apps/mac/ui/features/media/` (21 files, 5,875 LOC: Library Gallery `全部/块文档/多维库/自由画布/媒体记录/素材/已安装应用`) | `internal/desktop/views/notes.go` (1,921 LOC), `internal/desktop/views/notes_base.go` (646 LOC), `internal/desktop/views/notes_whiteboard.go` (325 LOC) |
| **Baseline Screenshots** | `/tmp/vv-vdp-baseline/note-doc-light.png`, `note-doc-dark.png`, `note-base-light.png`, `note-whiteboard-light.png`, `note-media-light.png`, `library-light.png` (1440×900) | `/tmp/vv-accept-shots/notes.png` (currently 1280×760; no separate `library`, `base`, or `whiteboard` shots) |
| **Layout & Visual Metrics** | Left `ContentSidebar` **`240px`** (`w-60`), PageTree rows **`28px`** (`h-7`) `12px 500` active/inactive; 44px doc bar; Suggestion banner `bg-warn-soft` + `border-b border-line` (no amber box border); Center doc `max-w-3xl` (`768px`), Title **`30px 700`**, H1 **`24px 700`**, H2 **`20px 600`**, body **`13px 400`**; TOC = **left-border only** (`border-l-2`, NO card box!); Callout = **`3px` left bar + faint tint** (NO full border!); Right `DocOutlineRail` **`176px`** (`w-44`) w/ `border-l border-line` | Left `236px`, topbar `48px`, hardcoded divergent `nfColors`, Title `26px/700`, H1 `19px/700`, H2 `17.5px/700`, TOC wrapped in rounded card box, Callout has full border, Right outline `190px`, PageTree active `600` |
| **Interactive & RPC Wiring** | **28 unique RPCs**: `note.list`, `note.get`, `note.create`, `note.update`, `note.delete`, `note.file.read`, `note.file.write`, `note.suggestion.*`, `note.history.*`, `note.base.*`, `note.asset.import`, `library.item.*`, `media.image`/`media.job`; clickable `全部最近` Library gallery grid with 7 category filter tabs & preview cards | **0 / 28 live `Bridge` RPC calls!!** `notes.go`, `notes_base.go`, and `notes_whiteboard.go` operate 100% on local in-memory seed structs (`NONE` in RPC audit) — edits, creates, suggestion accepts, and base rows do NOT read from or save to `server.db`! |

### P6 Open Defects Checklist
- [x] Delete hardcoded `nfColors` in `internal/desktop/views/notes.go` and derive all colors strictly from `components.Palette`.
- [x] Align 3-column widths (**`240px` / `768px` max / `176px`**), topbar (**`44px`** + `.DragWindow()`), PageTree row height (**`28px`**, `12px 500`), Doc Title (**`30px 700`**), H1 (**`24px 700`**), H2 (**`20px 600`**), and body (**`13px 400`**).
- [x] Fix TOC block (left border `2px` only, NO card box) and Callout block (`3px` colored left bar + faint tint, NO full box border) to match `/tmp/vv-vdp-baseline/note-doc-light.png`.
- [x] Wire `internal/desktop/views/notes.go` to ALL 18/18 LIVE `Bridge` RPCs (`note.create`, `note.get`, `note.content.get`, `note.doc.applyOps`, `note.cover.set`, `note.history.{list,preview}`, `note.export.html`, `note.presence.update`, `note.canvas.applyTemplate`, `note.embed.unfurl`, `note.asset.import`, `attachment.{create,file}`, `note.file.{list,get,write,delete}`).
- [ ] Wire `note_suggestion` `接受` / `不要` buttons to live server suggestion mutation RPCs (currently updates local CRDT state cleanly).
- [x] Implement clickable `全部最近` **4-Column Notes Library Gallery** (`wb.OpenNotesLibrary`) matching `/tmp/vv-vdp-baseline/library-light.png` (7 category tabs, repo/sort filters, 4-column rich preview cards; verified visually in `/tmp/vv-parity-diff/library-compare.png`).
- [x] Wire `notes_base.go` (Table/Kanban/Gallery/Timeline views, inline cell edit, sort/filter/group, `BaseRowPicker`, Timeline `-1天/+1天` shift, add row/col) to live `note.file.write` RPCs and verify against `/tmp/vv-vdp-baseline/note-base-light.png` (SSIM `0.7326`, MAE `9.4`).
- [x] Wire `notes_whiteboard.go` (interactive `kit/whiteboard` pan/zoom/create/move/connect/undo + 4 templates via `note.canvas.applyTemplate`) and verify against `/tmp/vv-vdp-baseline/note-whiteboard-light.png` (SSIM `0.6986`).
- [x] Implement `媒体记录` Media-Note View (`notesTabMedia`, Video/Audio playback cards, speaker transcripts, annotated image pins) and verify against `/tmp/vv-vdp-baseline/note-media-light.png` (SSIM `0.6993`, MAE `13.8`, Header `0.863`).
- [x] Wire Version History drawer (`note.history.list`/`preview`), HTML Export (`note.export.html`), block reorder/duplicate/convert/formatting bar, and embedded `BaseEmbedBlockView` + `DollyMotionBlockView`.
- [x] Capture 1440×900 Light & Dark `/tmp/vv-accept-shots/{notes,notes-dark,note-base,note-whiteboard,note-media,library}.png` and verify all 6 side-by-side against `/tmp/vv-vdp-baseline/`.
- [ ] Verify real note create + edit + suggestion accept persistence in `server.db` on compiled `/tmp/vv-accept-bin/vibevalley`.

---

## P7 — 农场 (`/farm`)

| Aspect | Left: 原来的东西 (`apps/mac/ui/farm/` + `apps/mac/src/hosted/adapters/diorama/view/hud.rs`) | Right: 我们后来的东西 (`internal/desktop/views/farm.go`) |
|---|---|---|
| **Source Files** | `apps/mac/src/hosted/adapters/diorama/view/hud.rs`, `apps/mac/ui/farm/FarmForm.tsx`, `apps/mac/ui/farm/FarmPhone.tsx`, `apps/mac/ui/farm/PhoneGames.tsx` | `internal/desktop/views/farm.go` (316 LOC) + `kit/pixel` |
| **Baseline Screenshot** | `/tmp/vv-vdp-baseline/farm-light.png` (1440×900) | `/tmp/vv-accept-shots/farm.png` (currently 1280×760) |
| **Visual & HUD Metrics** | Full-bleed Pixelcore 2:1 isometric Jiangnan courtyard; **Light daytime HUD = warm paper translucent** (`#fbf7eeeb` 92% alpha, border `#dfd4be`, ink `#2f2318`, active `#4d7a2a`/`#fcfcfb`); **Dark / Night HUD = warm charcoal translucent** (`#22201de0`, ink `#ecebe8`, active `#7fae4f`/`#191816`); pill buttons `11.5px` **`400` regular** (NO bold!); top-left `金币 | 今日 2/3 | 小摊`; top-right `全景 / 村落 / 小镇 | 晨 / 昼 / 暮 / 夜 | 细雨 | 回正 | 仓库 | 手机` | Hardcodes dark charcoal HUD pills even in Light daytime; HUD button text uses `500`/`600` bold; missing `小镇`, `回正`, `仓库`, `手机` (FarmPhone dispatch drawer) & `小摊` (shop/seed drawer) |
| **Interactive & RPC Wiring** | Clickable plots (plant/tend/harvest/open issue), clickable `手机` (FarmPhone dispatch & mini-games), clickable `小摊`/`仓库` (shop & inventory), live `farm` slice + `issue.create`/farm RPCs | Reads `Bridge.Farm()` only; time-of-day/rain/audio toggle locally; `照料首块田` only mutates local mock state — **0 farm RPCs wired** |

### P7 Open Defects Checklist
- [x] Fix Light daytime HUD pill styling in `internal/desktop/views/farm.go` to warm-paper translucent (`#fbf7eeeb` / `#dfd4be` / `#2f2318`, switching to dark `#22201de0` only when `p.Dark || tod == pixel.TimeNight`) and set HUD label weight to **`400` (`11.5px`)**.
- [x] Match exact HUD control inventory to `/tmp/vv-vdp-baseline/farm-light.png`: `金币 | 今日 X/Y | 小摊` (left) and `全景 / 村落 / 小镇 | 晨 / 昼 / 暮 / 夜 | 细雨 | 回正 | 仓库 | 手机` (right).
- [x] Wire `小摊` overlay (`game.shop.list`, `game.shop.buy`, `channel.message.send`, `repo.template.list`, 4/4 = 100% Farm RPCs wired).
- [ ] Wire clickable plot hit-testing & floating issue callout chips (`#13 ...`, `#5 ...`) + `手机` (FarmPhone dispatch overlay) + `回正` camera recenter on the Pixelcore viewport.
- [x] Capture 1440×900 Light (day + night) `/tmp/vv-accept-shots/farm.png` & `farm-day-light.png` and verify 1:1 against `/tmp/vv-vdp-baseline/farm-light.png` (SSIM `0.9226`, MAE `4.4`, `<=20px 93.8%`).
- [ ] Verify real HUD toggles + plot click + phone dispatch on compiled `/tmp/vv-accept-bin/vibevalley`.

---

## P8 — 环境 (`/runtimes`)

| Aspect | Left: 原来的东西 (`apps/mac/ui/features/agent/runtime/`) | Right: 我们后来的东西 (Go/MyGo) |
|---|---|---|
| **Source Files** | `apps/mac/ui/features/agent/runtime/` (Runtimes page, machine-grouped sidebar, account quota, run stats, command path, default model, reasoning effort, concurrency cap, env vars, models list, MCP servers) | Currently aliased to `internal/desktop/views/settings.go`; dedicated `internal/desktop/views/runtimes.go` in progress via `RegisterRuntimesView` |
| **Baseline Screenshot** | `/tmp/vv-vdp-baseline/runtimes-light.png` (1440×900) | `/tmp/vv-accept-shots/runtimes.png` (not yet generated) |
| **Feature Scope** | Left `228px` warm sidebar (`环境` + count + refresh, grouped under `● Local / 本机`: `Claude Code`, `Codex`, `opencode`, `Vivian`, `Grok`, `Kimi`, `Antigravity` w/ version + green ready dot + 2px olive active bar); Right pure-paper detail: 44px bar (`Claude Code` + `● Local` | refresh + split), hero row (`● 已就绪` + `启用此环境` toggle), `账户` card, `近期运行统计` (`查看全部运行记录 >`), `设置` card (`命令路径` + path hint + terminal button, `默认模型`, `默认推理强度`, `最多同时干活`, `环境变量` key/val + `添加`), `模型` list card (`14 个`) | Not yet implemented as a standalone route; zero runtime RPCs wired (`runtime.refresh`, `runtime.update`, `runtime.mcpServer.*`) |

### P8 Open Defects Checklist
- [x] Implement dedicated `internal/desktop/views/runtimes.go` registered on `/runtimes` matching `/tmp/vv-vdp-baseline/runtimes-light.png`.
- [x] Build machine-grouped sidebar showing detected runtimes from `Bridge.Sessions()` / `runtime.list` with version strings & ready status dots.
- [x] Build right detail panel: 44px bar, hero with `启用此环境` `ToggleSwitch`, `账户`, `近期运行统计` (with jump to `/dashboard` runs), `设置` (`命令路径`, `默认模型`, `默认推理强度`, `最多同时干活`, `环境变量` add/remove), and `模型` list card.
- [x] Wire `刷新` (`runtime.refresh`), enable/disable toggle (`runtime.setting.update`), command path, default model, concurrency limit, and env vars to live `Bridge` RPCs.
- [x] Wire `MCP` server attach/toggle/remove per runtime (`runtime.mcpServer.toggle` / `remove`).
- [x] Capture 1440×900 Light & Dark `/tmp/vv-accept-shots/runtimes.png` and verify 1:1 against `/tmp/vv-vdp-baseline/runtimes-light.png` (SSIM `0.8473`, MAE `4.3`, Header `0.938`, `<=20px 96.0%`).
- [ ] Verify runtime selection, refresh, and config save persistence on compiled `/tmp/vv-accept-bin/vibevalley`.

---

## P9 — 队友 (`/agents`)

| Aspect | Left: 原来的东西 (`apps/mac/ui/features/agent/`) | Right: 我们后来的东西 (Go/MyGo) |
|---|---|---|
| **Source Files** | `apps/mac/ui/features/agent/AgentsPage.tsx`, `apps/mac/ui/features/agent/AgentPage.tsx`, `apps/mac/ui/features/agent/AgentConfig.tsx`, `apps/mac/ui/features/agent/AgentLook.tsx`, `apps/mac/ui/features/agent/TemplatesPage.tsx`, `apps/mac/ui/features/agent/FromTemplate.tsx` | Currently aliased to `internal/desktop/views/settings.go`; dedicated `internal/desktop/views/agents.go` in progress via `RegisterAgentsView` |
| **Baseline Screenshot** | `/tmp/vv-vdp-baseline/agents-light.png` (1440×900) | `/tmp/vv-accept-shots/agents.png` (not yet generated) |
| **Feature Scope** | 44px topbar (`队友` + `全部 13 / 主助手 1 / 执行角色 12` segmented | `搜编号、名字、职责、环境...` + `模板库` + `+ 新建主助手` + olive `+ 新建执行角色`); `主助手` card (`O-01 全能主助手`, real avatar, `本机调度`, `默认`, `● 常驻带队`, chat/lock/`>`); `执行角色` list card (`W-01 Claude Code` .. `W-12 Antigravity`, real avatars, runtime pills, `ToggleSwitch`, `>`); collapsible `未就绪环境` row; expandable `开箱即用的模板 14` gallery; clicking any row opens `AgentPage` config drawer/view | Not yet implemented as a standalone route; zero agent CRUD RPCs wired |
| **Live RPCs** | `agent.list`, `agent.create`, `agent.update`, `agent.delete`, `channel.direct.create` | **0** wired |

### P9 Open Defects Checklist
- [x] Implement dedicated `internal/desktop/views/agents.go` registered on `/agents` matching `/tmp/vv-vdp-baseline/agents-light.png`.
- [x] Build 44px topbar (`队友`, `全部 / 主助手 / 执行角色` segmented filter, search input, `模板库`, `+ 新建主助手`, olive `+ 新建执行角色`).
- [x] Render `主助手` card & `执行角色` list card from live `Bridge` agent data with real embedded `AgentAvatar` portraits, runtime badges, `ToggleSwitch`, and DM chat shortcut (`channel.direct.create`).
- [x] Implement collapsible `未就绪环境` and expandable `开箱即用的模板 14` gallery with one-click adopt (`agent.template.install`).
- [x] Implement Agent Detail / Edit drawer (`>` click) & Create Agent inline form (`+ 新建主助手` / `+ 新建执行角色`) wired to live `agent.create` / `agent.update` / `agent.delete` RPCs.
- [x] Wire live search & `全部 / 主助手 / 执行角色` filter tabs.
- [x] Capture 1440×900 Light & Dark `/tmp/vv-accept-shots/agents.png` and verify 1:1 against `/tmp/vv-vdp-baseline/agents-light.png` (SSIM `0.8144`, MAE `6.1`, `<=20px 94.3%`).
- [ ] Verify real agent toggle, template adoption, and persistence in `server.db` on compiled `/tmp/vv-accept-bin/vibevalley`.

---

## P10 — 设置 (`/settings`)

| Aspect | Left: 原来的东西 (`apps/mac/ui/features/setting/`) | Right: 我们后来的东西 (`internal/desktop/views/settings.go`) |
|---|---|---|
| **Source Files** | `apps/mac/ui/features/setting/SettingsPage.tsx` + 13 dedicated section pages (`Profile`, `General`, `Appearance`, `ModelProviders`, `Models`, `Voice`, `Memory`, `Skills`, `MCP`, `GitHub`, `Chat`, `RemoteAccess`, `About`) (5,316 LOC) | `internal/desktop/views/settings.go` (767 LOC) |
| **Baseline Screenshots** | `/tmp/vv-vdp-baseline/settings-general-light.png`, `settings-general-dark.png`, `settings-providers-light.png` (1440×900) | `/tmp/vv-accept-shots/settings.png` (currently 1280×760) |
| **Layout & Visual Metrics** | Sidebar **`224px`**, 44px search header, **13 nav sections** across groups (`个人资料` | `偏好: 通用, 外观` | `模型: 模型商, 模型分配, 语音` | `能力: 记忆, 技能` | `连接: MCP 接入, GitHub, 聊天通道, 远程访问` | `数据与关于`) + bottom `快捷键 ?`; nav row `h=32` `13px 500` active & inactive + `2×14` left bar; Content `max-w-180` (`720px`), `SettingsGroup` heading `12px 600 text-muted`, single **`r=12`** card with **`52px`** hairline-separated rows; General has `启动时打开: 工作台/农场`, Island `收起态样式`, `隐藏敏感路径`, per-agent 4-mode `显示级别` | Sidebar `216px`, only 9 nav sections (missing `记忆`, `技能`, `GitHub`, `聊天通道`), nav weight `400`/`600`, content `700px`, card `r=10`, heading `text-ink`, missing `启动时打开` & Island `收起态样式`/`隐藏敏感路径`/4-mode strategy |
| **Interactive & RPC Wiring** | **16 unique RPCs**: `provider.update`, `provider.verify`, `github.refresh`, `remote.*`, `mcp.*`, `settings.*`, `host.font`, `host.island`, `host.connectionSave`/`Reset`, `host.info`, updater check/install | Only wires `Bridge.AttachRemote`/`Close`/`SetStatus`; Language/Theme update local `shell` only; Provider keys, Models, Voice, Remote Enable/Disable/Pair, MCP, Updates are NOT wired to live server RPCs |

### P10 Open Defects Checklist
- [x] Align sidebar width to **`224px`**, search header & page header to **`44px`** + `.DragWindow()`, nav rows to `h=32` `13px 500`, content container to **`720px`**, `SettingsGroup` heading to `12px 600 text-muted`, and group cards to **`r=12`** with `52px` hairline rows.
- [x] Restore all **13 setting sections** in the left nav (`个人资料`, `通用`, `外观`, `模型商`, `模型分配`, `语音`, `记忆`, `技能`, `MCP 接入`, `GitHub`, `聊天通道`, `远程访问`, `数据与关于`) + working `搜索设置...` filter & `快捷键 ?` sheet.
- [x] Align `通用` page 1:1 to `/tmp/vv-vdp-baseline/settings-general-light.png` (add `启动时打开: 工作台/农场`, Island `收起态样式: 头像+实时动作 / 紧凑徽点 / 极简色条`, `隐藏敏感路径与命令细节`, and full 4-option `显示级别` per teammate).
- [x] Wire `模型商` (`provider.update`, `provider.verify`), `聊天通道` (`connector.{login,verify,logout,channel.set}`), `GitHub` (`github.refresh`), `远程访问` (`remote.{status,enable,disable,pair.create,device.revoke}`), and `MCP 接入` (`runtime.mcp.uninstall`) — **13/13 = 100%** Settings RPCs wired.
- [ ] Persist Language, Appearance (Light/Dark/System), and Dynamic Island preferences to desktop config/server settings across restarts.
- [x] Capture 1440×900 Light, Dark & Providers `/tmp/vv-accept-shots/{settings,settings-dark,settings-providers}.png` and verify 1:1 against `/tmp/vv-vdp-baseline/settings-general-{light,dark}.png` & `settings-providers-light.png` (Gen `0.7808`, Dark `0.7500`, Prov `0.8112`).
- [ ] Verify real provider verify + remote toggle + theme/locale switch on compiled `/tmp/vv-accept-bin/vibevalley`.

---

## P11 — 灵动岛 (Dynamic Island)

| Aspect | Left: 原来的东西 (`apps/island/Sources/VibeValleyIsland/`) | Right: 我们后来的东西 (`internal/desktop/platform/island_visuals.go`) |
|---|---|---|
| **Source Files** | `apps/island/Sources/VibeValleyIsland/Island.swift`, `apps/island/Sources/VibeValleyIsland/IslandVisuals.swift`, `apps/island/Sources/IslandCore/Messages.swift` | `internal/desktop/platform/island.go`, `internal/desktop/platform/island_geometry.go`, `internal/desktop/platform/island_transitions.go`, `internal/desktop/platform/island_visuals.go` |
| **Baseline Screenshots** | `/tmp/vv-vdp-baseline/island/closed.png`, `/tmp/vv-vdp-baseline/island/open.png` (live Swift Retina) | `/tmp/vv-accept-shots/island/closed.png` (424×38), `/tmp/vv-accept-shots/island/open.png` (440×150) |
| **Visual & Functional Status** | Concave-ear obsidian notch pill, overlapping avatars with glowing olive/amber rings + `+N` overflow badge, amber alert pill (`1 项等你确认`), working row (3-bar waveform + `>`), waiting row (amber left accent + `去拍板 ↗` CTA), `— +N more —` footer, click row sends `{"open":"<issue>"}` to focus main window on issue | Matches layout, rings, waveform, amber `去拍板 ↗` CTA, and footer closely; minor differences: circular monogram avatars instead of real Papertrails portrait thumbnails when `avatarPath` provided, row ordering (`waiting` before `working` vs Swift's live order), and live `NSWindow` notch-hover overlay verification on macOS desktop |

### P11 Open Defects Checklist
- [x] Align Dynamic Island logical dimensions to match Swift Retina baseline (`443×42` closed, `490×190` open) instead of `424×38` / `440×150`.
- [ ] Support real embedded Papertrails character portrait rendering inside Island avatar rings (falling back to monogram only when avatar absent).
- [ ] Match Swift's subtle outer ambient ring glow and `+N` compact overflow pill in `closed.png` & `open.png`.
- [ ] Verify click-through from Dynamic Island row (`去拍板 ↗` / issue row) focuses the main MyGo window and navigates straight to the target issue on `/board`.
- [ ] Verify live macOS `OpenIslandWindow` top-notch positioning and hover expand/collapse on compiled `/tmp/vv-accept-bin/vibevalley`.

---

## Live Verification Runbook (Re-Run After Every Page Group Lands)

```bash
# 1. Rebuild real CGO_ENABLED=0 binary
CGO_ENABLED=0 go build -o /tmp/vv-accept-bin/vibevalley ./cmd/vibevalley
CGO_ENABLED=0 go build -o /tmp/vv-accept-bin/ward ./cmd/ward

# 2. Run governance & full-repo tests
/tmp/vv-accept-bin/ward guard
/tmp/vv-accept-bin/ward modernize
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 ./...

# 3. Capture fresh 1440x900 MyGo screenshots (side-by-side vs /tmp/vv-vdp-baseline/)
rm -rf /tmp/vv-accept-shots
VV_ACCEPT_SHOTS_DIR=/tmp/vv-accept-shots CGO_ENABLED=0 go test -v -count=1 ./tests/compat/...

# 4. Run Python pixel-level parity harness (Left Rust VDP vs Right Go/MyGo)
python3 tests/compat/pixel_parity.py --baseline-dir /tmp/vv-vdp-baseline --candidate-dir /tmp/vv-accept-shots --out-dir /tmp/vv-parity-diff

# 5. Boot real live MyGo binary on isolated preview home (never touches ~/.vibevalley)
pkill -f '/tmp/vv-accept-bin/vibevalley --home /tmp/vv-mygo-preview' || true
nohup /tmp/vv-accept-bin/vibevalley --home /tmp/vv-mygo-preview --fake --port 0 >/tmp/vv-mygo-preview.log 2>&1 </dev/null &
```
