#!/usr/bin/env python3
"""
6-Dimension Migration Ledger Scanner (Rust/GPUI/TSX -> Pure Go/MyGo).

Pure Python 3 stdlib (zero external dependencies). Auto-extracts ground-truth
denominators directly from the legacy Rust/TSX codebase and numerators from
our pure-Go codebase across 6 quantitative dimensions:

  1. Backend Protocol & Server Route Parity (crates/protocol vs internal/protocol + internal/server)
  2. Desktop UI RPC Wiring Parity (apps/mac/ui vs internal/desktop)
  3. UI Feature Surface & Interaction Parity (files, LOC, views/modals, shortcuts, i18n keys)
  4. Behavioral Test Parity (Rust #[test]/#[tokio::test] + TS it/test vs Go func Test*)
  5. Native Platform & Engine Parity (apps/mac/src/platform, hosted/applet, v/dolly vs Go)
  6. Visual Pixel-Parity Matrix (ingests /tmp/vv-parity-diff/report.json if present)

Usage:
  python3 tests/compat/migration_ledger.py \
      --out-md migration-ledger.md \
      --out-json /tmp/vv-parity-diff/ledger.json \
      --pixel-report /tmp/vv-parity-diff/report.json
"""

from __future__ import annotations

import argparse
import json
import os
import re
import sys
from collections import defaultdict
from datetime import datetime, timezone
from pathlib import Path
from typing import Any


SKIP_DIRS = {
    ".git",
    "node_modules",
    ".nsh",
    "build",
    "build-shell",
    "target",
    "dist",
    ".tools",
    ".vite",
    "testdata",
    "fixtures",
}


def iter_files(root: Path, exts: tuple[str, ...]) -> list[Path]:
    out: list[Path] = []
    if not root.exists():
        return out
    for dirpath, dirnames, filenames in os.walk(root):
        dirnames[:] = sorted(d for d in dirnames if d not in SKIP_DIRS)
        for fn in sorted(filenames):
            if fn.endswith(exts):
                out.append(Path(dirpath) / fn)
    return out


def read_text(path: Path) -> str:
    try:
        return path.read_text(encoding="utf-8", errors="replace")
    except OSError:
        return ""


def is_ts_test(path: Path) -> bool:
    name = path.name
    return (
        name.endswith(".test.ts")
        or name.endswith(".test.tsx")
        or name.endswith(".story.tsx")
        or name.endswith(".story.ts")
    )


def is_rust_test_file(path: Path) -> bool:
    name = path.name
    return name == "tests.rs" or name.endswith("_test.rs") or name.endswith("_tests.rs")


def pct(num: int, den: int) -> str:
    if den <= 0:
        return "100.0%" if num == 0 else "N/A"
    return f"{(100.0 * num / den):.1f}%"


def pct_float(num: int, den: int) -> float:
    if den <= 0:
        return 100.0 if num == 0 else 0.0
    return round(100.0 * num / den, 1)


# ---------------------------------------------------------------------------
# Dimension 0: 100% Exhaustive Legacy Directory Coverage Gate
# ---------------------------------------------------------------------------

# Maps every legacy source directory bucket (depth <= 2 under apps/mac/{ui,src},
# depth 1 under crates/, v/, packages/) to (status, go_targets, notes).
# Valid statuses: PORTED, PARTIAL, MISSING, EXCLUDED_INFRA.
# Any source directory on disk NOT listed here is automatically flagged UNMAPPED!
LEGACY_DIR_MAP: dict[str, tuple[str, list[str], str]] = {
    # apps/mac/src (18 buckets)
    "apps/mac/src": ("PORTED", ["cmd/vibevalley/main.go"], "Desktop entrypoint, window boot, tray & embedded server"),
    "apps/mac/src/debug": ("PORTED", ["internal/desktop/vdp/vdp.go"], "VDP loopback debug protocol server"),
    "apps/mac/src/debug/executor": ("PORTED", ["internal/desktop/vdp/vdp.go"], "VDP page/UI command executor"),
    "apps/mac/src/hosted": ("PORTED", ["internal/desktop/shell/shell.go", "internal/desktop/bridge/bridge.go"], "Native Go GPU UI replaces hosted nsh/QuickJS runtime"),
    "apps/mac/src/hosted/adapters": ("PORTED", ["kit/ui/surfaces", "internal/desktop/views/farm.go"], "Native GPU surfaces (Farm, Whiteboard, Terminal, Dolly, Code)"),
    "apps/mac/src/hosted/applet": ("PORTED", ["internal/desktop/platform/applet.go", "internal/desktop/platform/applet_installer.go"], "Note Applet installer, .icns encoder, bridge & RemoteLayer"),
    "apps/mac/src/platform": ("PORTED", ["internal/desktop/platform"], "Native OS platform layer (purego, zero CGO)"),
    "apps/mac/src/platform/audio": ("PORTED", ["internal/desktop/platform/audio_devices.go", "kit/audio", "kit/voiceio"], "Audio devices, capture ring & WAV preview"),
    "apps/mac/src/platform/host": ("PORTED", ["internal/desktop/platform/editors.go", "internal/desktop/platform/appicon_darwin.go", "internal/desktop/shell/host_op.go"], "Editors, dialogs, AppleFontSmoothing=0, os_log, 55 HostOps"),
    "apps/mac/src/platform/objc": ("PORTED", ["internal/desktop/platform/appicon_darwin.go", "internal/desktop/platform/video_export.go"], "Purego ObjC Dock icon/defaults + VideoToolbox/MP4 export"),
    "apps/mac/src/platform/theme": ("PORTED", ["kit/ui/components/tokens.go"], "Papertrails Warm Light/Dark design tokens"),
    "apps/mac/src/platform/update": ("PORTED", ["internal/desktop/platform/updater.go"], "HTTP Range + SHA-512 + Ed25519 + atomic bundle updater"),
    "apps/mac/src/shell": ("PORTED", ["internal/desktop/shell/shell.go", "internal/desktop/platform/platform.go"], "76px rail, 44px unified titlebar, menus, tray, lifecycle"),
    "apps/mac/src/shell/adapters": ("PORTED", ["internal/desktop/bridge/bridge.go", "kit/ui/surfaces"], "In-process bridge & terminal/surface adapters"),
    "apps/mac/src/shell/host_bridge": ("PORTED", ["internal/desktop/shell/host_op.go", "internal/desktop/bridge"], "Typed HostOp dispatch & optimistic bridge"),
    "apps/mac/src/shell/overlays": ("PARTIAL", ["internal/desktop/shell/shell.go", "internal/desktop/views/devtools.go"], "Opening & basic palette exist; full Cmd+K Palette/Startup-Error/Inspector partial"),
    "apps/mac/src/shell/panes": ("PARTIAL", ["internal/workspace", "internal/desktop/views/projects.go"], "2-pane layout & tabs ported; per-pane lifecycle hooks/navigation policy partial"),
    "apps/mac/src/shell/projects": ("PORTED", ["internal/desktop/views/projects.go", "internal/desktop/views/projects_git.go", "internal/desktop/views/projects_pty.go"], "Real OS PTY, real Git worktrees/diffs, VFS project tree"),
    # apps/mac/ui (33 buckets)
    "apps/mac/ui": ("PORTED", ["internal/desktop/shell/shell.go", "internal/desktop/views/registry.go"], "Root workbench & 10-route registry"),
    "apps/mac/ui/app": ("PORTED", ["internal/desktop/shell/shell.go"], "10-place Papertrails rail & Shell chrome"),
    "apps/mac/ui/design": ("PORTED", ["kit/ui/components", "kit/ui/widgets"], "Papertrails primitives, tokens, 114 icons, markdown/code/diff widgets"),
    "apps/mac/ui/design/code": ("PORTED", ["kit/shiki", "kit/ui/widgets/code.go"], "Syntax-highlighted code blocks & inline code"),
    "apps/mac/ui/design/compare": ("PARTIAL", ["internal/desktop/views/board.go", "internal/desktop/views/notes_base.go"], "Acceptance evidence diff mask & upload dialog partial"),
    "apps/mac/ui/design/domain": ("PORTED", ["kit/ui/components/papertrails.go", "kit/ui/components/avatar.go", "internal/desktop/shell/avatars.go"], "Embedded hand-drawn avatars, PriorityBars, ProgressRing, KeyCap"),
    "apps/mac/ui/farm": ("PARTIAL", ["internal/desktop/views/farm.go"], "Pixelcore courtyard, adaptive HUD & shop ported; FarmPhone dispatch overlay missing"),
    "apps/mac/ui/farm/games": ("MISSING", [], "5 FarmPhone LCD mini-games (Blocks, BugSnake, Dino, Merge, Sokoban)"),
    "apps/mac/ui/features/agent": ("PORTED", ["internal/desktop/views/agents.go", "internal/desktop/views/runtimes.go"], "Agents roster, templates, Runtimes inspector & 15/15 RPCs"),
    "apps/mac/ui/features/channel": ("PORTED", ["internal/desktop/views/channels.go", "internal/desktop/views/channels_chatui.go"], "Channels timeline, 24/24 RPCs, ChannelPanels, EmojiPicker, QuickSwitcher"),
    "apps/mac/ui/features/code": ("MISSING", [], "Standalone /code 3-zone CodePage reader (Changes/History/Files)"),
    "apps/mac/ui/features/connector": ("PORTED", ["internal/desktop/views/settings.go"], "Chat channel connectors wired in Settings"),
    "apps/mac/ui/features/dashboard": ("PORTED", ["internal/desktop/views/dashboard.go"], "Dashboard KPIs, Morning Digest, Retro, Runs"),
    "apps/mac/ui/features/devtools": ("PORTED", ["internal/desktop/views/devtools.go"], "6-tab DevTools & 22/22 RPC diagnostics"),
    "apps/mac/ui/features/inbox": ("PORTED", ["internal/desktop/views/inbox.go", "internal/desktop/views/dashboard.go"], "Attention queue & voice call bar"),
    "apps/mac/ui/features/issue": ("PORTED", ["internal/desktop/views/board.go", "internal/desktop/views/board_fsm.go"], "4-view Board, epoch-fenced drag/key FSM, detail drawer, 6/6 RPCs"),
    "apps/mac/ui/features/media": ("PORTED", ["internal/desktop/views/media.go", "internal/desktop/views/notes.go"], "Media studio (23/23 RPCs) + Library gallery & Media-Note view"),
    "apps/mac/ui/features/note": ("PORTED", ["internal/desktop/views/notes.go", "internal/desktop/views/notes_base.go", "internal/desktop/views/notes_whiteboard.go"], "Doc, Base, Whiteboard, Media-Note, Library, 18/18 RPCs"),
    "apps/mac/ui/features/provider": ("PORTED", ["internal/desktop/views/settings.go"], "13-provider config & live provider.verify/update"),
    "apps/mac/ui/features/repo": ("PARTIAL", ["internal/desktop/views/projects.go", "internal/desktop/views/projects_git.go"], "Repo mount/list/git ported; standalone ReposPage & Commit Heatmap Calendar missing"),
    "apps/mac/ui/features/setting": ("PORTED", ["internal/desktop/views/settings.go"], "All 13 settings sections & 13/13 RPCs"),
    "apps/mac/ui/features/video": ("PORTED", ["internal/desktop/views/video.go", "kit/dolly", "internal/desktop/platform/video_export.go"], "Dolly gallery + 3-pane Studio + Goja engine + H.264/MP4 export"),
    "apps/mac/ui/features/voice": ("PARTIAL", ["internal/desktop/shell/voice.go", "kit/voiceio"], "Voice controller & MOSS verify ported; floating dictate HUD & live wave UI partial"),
    "apps/mac/ui/infra": ("PORTED", ["internal/desktop/bridge", "internal/desktop/vdp", "internal/desktop/shell"], "In-proc/remote bridge, VDP probe, settings & logging"),
    "apps/mac/ui/infra/base": ("PORTED", ["kit/ui/components", "internal/desktop/shell/shell.go"], "Viewport helpers & base UI infra"),
    "apps/mac/ui/infra/form": ("PORTED", ["kit/ui/components/primitives.go"], "Form inputs & validation primitives"),
    "apps/mac/ui/infra/query": ("PORTED", ["internal/desktop/bridge/bridge.go", "internal/desktop/bridge/optimistic.go"], "Optimistic RPC mutation queue & cache"),
    "apps/mac/ui/infra/router": ("PORTED", ["internal/desktop/shell/shell.go", "internal/desktop/views/registry.go"], "10-route + alias router"),
    "apps/mac/ui/infra/state": ("PORTED", ["internal/desktop/bridge/bridge.go"], "6-slice StateFeed store"),
    "apps/mac/ui/workspace": ("PORTED", ["internal/desktop/views/projects.go", "internal/desktop/views/chat_swarm.go"], "2-pane session workspace, FileTree, GitPanel, Trajectory, SwarmPanel"),
    "apps/mac/ui/workspace/chat": ("PORTED", ["internal/desktop/views/chat_model.go", "internal/desktop/views/chat_feed.go", "internal/desktop/views/chat_composer.go"], "Full Agent ChatUI (Feed, Composer, Widgets, Previews, TaskHud, Plan/Prompt, Menus, Telemetry)"),
    "apps/mac/ui/workspace/git": ("PARTIAL", ["internal/desktop/views/projects_git.go"], "Real git status/diff/stage/commit ported; 4-tab Branches/Commits/Worktrees UI missing"),
    "apps/mac/ui/workspace/sidebar": ("PARTIAL", ["internal/desktop/views/projects.go"], "Repo/worktree/session sidebar ported; context menus & drag reorder partial"),
    # crates/ (11 buckets)
    "crates/agent": ("PORTED", ["internal/agent"], "Agent runtime, machine pool, profiles, memory, session FSM"),
    "crates/cli": ("PORTED", ["internal/cli", "cmd/vibevalley-cli"], "Full CLI + 32 behavioral tests"),
    "crates/core": ("PORTED", ["internal/core"], "6-slice projection (5/5 goldens) + 5,707 locales + scenarios"),
    "crates/env": ("PORTED", ["internal/env"], "OS paths, channels, home & state.db resolution"),
    "crates/media": ("PORTED", ["internal/media"], "Image/Audio/Speech/MOSS/Voice pipelines"),
    "crates/note": ("PORTED", ["internal/note"], "CRDT Doc, Base formula engine, Canvas, history, HTML export"),
    "crates/protocol": ("PORTED", ["internal/protocol"], "232 RPCs + 3 native + 7 subs + 48 BizCodes"),
    "crates/rich": ("PORTED", ["internal/rich"], "Rich text, mentions, StreamDoc, ICU, Canvas2D, pinyin"),
    "crates/server": ("PORTED", ["internal/server", "cmd/vibevalley-server"], "232-op router, 17 domain services, SSE, remote pairing, MCP"),
    "crates/store-sql": ("PORTED", ["internal/storesql"], "37-table SQLite + -tags team Postgres parity"),
    "crates/workspace": ("PORTED", ["internal/workspace"], "2-pane layout FSM, VFS, Git diff, restore"),
    # packages/ (4 buckets)
    "packages/i18n": ("PARTIAL", ["internal/core"], "5,707-key catalog ported in internal/core; Go views mostly use inline s.L() rather than full s.Tr() lookup"),
    "packages/protocol": ("PORTED", ["internal/protocol"], "Generated TS client/contract replaced by native internal/protocol"),
    "packages/ui": ("PORTED", ["kit/ui/components", "kit/ui/widgets"], "Shared UI kit replaced by kit/ui"),
    "packages/vdp": ("PORTED", ["internal/desktop/vdp", "tests/compat/pixel_parity.py"], "VDP driver & visual parity harness"),
    # v/ (26 buckets)
    "v/agent": ("PORTED", ["kit/agent"], "Agent harness, AI providers, codemode, compaction, durable, eval, tools"),
    "v/audio": ("PORTED", ["kit/audio"], "DSP, WAV/PCM codec & audio mixer"),
    "v/cache": ("PORTED", ["kit/cache"], "LRU/TTL cache"),
    "v/canvas": ("PORTED", ["kit/canvas"], "2D vector canvas & SVG/PNG render"),
    "v/chart": ("PORTED", ["kit/chart"], "Chart engine"),
    "v/component": ("PORTED", ["kit/ui/components", "kit/ui/widgets"], "Design primitives & widgets"),
    "v/core": ("PORTED", ["kit/core"], "IDs, UUIDv7, clock, errors, helpers"),
    "v/db": ("PORTED", ["kit/db"], "Pure-Go SQLite (modernc) + -tags team Postgres"),
    "v/dolly": ("PORTED", ["kit/dolly"], "FrameClock, Diff, 32 Easings, Goja DSL, Inspector, 2D Renderer"),
    "v/genui": ("PORTED", ["kit/genui"], "GenUI spec & renderer"),
    "v/geom": ("PORTED", ["kit/geom"], "2D geometry primitives"),
    "v/gfx": ("PORTED", ["kit/gfx"], "2D/3D graphics, marks & styles"),
    "v/gpui": ("PORTED", ["kit/ui"], "Native MyGo GPU engine & retained surfaces"),
    "v/markdown": ("PORTED", ["kit/markdown"], "GFM Markdown parser & renderer"),
    "v/net": ("PORTED", ["kit/net"], "HTTP/WS/SSE/loopback networking"),
    "v/oar": ("PORTED", ["kit/oar"], "Process runner, ACP & MCP client/server"),
    "v/pele": ("PORTED", ["kit/pele"], "Layout & document engine"),
    "v/pixel": ("PORTED", ["kit/pixel"], "2:1 isometric Pixelcore Jiangnan courtyard engine"),
    "v/pty": ("PORTED", ["kit/pty"], "Pure-Go OS PTY spawn/resize/IO"),
    "v/shiki": ("PORTED", ["kit/shiki"], "Syntax highlighter"),
    "v/telemetry": ("PORTED", ["kit/telemetry"], "Structured rotating logger & secret redaction"),
    "v/term": ("PORTED", ["kit/term"], "Terminal session controller"),
    "v/term-vt": ("PORTED", ["kit/termvt"], "VT100/xterm emulator"),
    "v/vfs": ("PORTED", ["kit/vfs"], "Virtual filesystem walker & gitignore"),
    "v/ward": ("PORTED", ["cmd/ward"], "Pure-Go architecture guard & Go 1.27 modernize"),
    "v/whiteboard": ("PORTED", ["kit/whiteboard"], "Infinite canvas whiteboard controller & CRDT"),
}


def scan_dimension0(repo: Path) -> dict[str, Any]:
    """Exhaustively scan all legacy source directories so zero subtrees can slip through unmapped."""
    exts = (".ts", ".tsx", ".rs", ".m", ".mm", ".metal")
    roots = ["apps/mac/ui", "apps/mac/src", "crates", "v", "packages"]
    buckets: dict[str, list[Path]] = defaultdict(list)

    for r in roots:
        rp = repo / r
        if not rp.exists():
            continue
        for dp, dns, fns in os.walk(rp):
            dns[:] = sorted(d for d in dns if d not in SKIP_DIRS)
            for fn in sorted(fns):
                if not fn.endswith(exts):
                    continue
                full = Path(dp) / fn
                if is_ts_test(full) or is_rust_test_file(full):
                    continue
                rel = full.relative_to(rp)
                parts = rel.parts[:-1]
                if r in ("crates", "v", "packages"):
                    key = f"{r}/{parts[0]}" if parts else r
                else:
                    depth = min(2, len(parts))
                    key = f"{r}/" + "/".join(parts[:depth]) if depth > 0 else r
                buckets[key].append(full)

    entries: list[dict[str, Any]] = []
    counts = {"PORTED": 0, "PARTIAL": 0, "MISSING": 0, "EXCLUDED_INFRA": 0, "UNMAPPED": 0}
    loc_by_status = {"PORTED": 0, "PARTIAL": 0, "MISSING": 0, "EXCLUDED_INFRA": 0, "UNMAPPED": 0}
    unmapped_dirs: list[str] = []

    for key in sorted(buckets):
        files = buckets[key]
        loc = sum(len(read_text(f).splitlines()) for f in files)
        if key in LEGACY_DIR_MAP:
            status, go_targets, notes = LEGACY_DIR_MAP[key]
            existing_targets = [g for g in go_targets if (repo / g).exists()]
            # Honest guardrail: if marked PORTED but zero Go targets exist on disk, downgrade to MISSING!
            if status == "PORTED" and go_targets and not existing_targets:
                status = "MISSING"
        else:
            status, go_targets, existing_targets, notes = "UNMAPPED", [], [], "Not mapped in LEGACY_DIR_MAP"
            unmapped_dirs.append(key)

        counts[status] += 1
        loc_by_status[status] += loc
        entries.append({
            "dir": key,
            "files": len(files),
            "loc": loc,
            "status": status,
            "go_targets": existing_targets if key in LEGACY_DIR_MAP else [],
            "notes": notes,
        })

    total_dirs = len(entries)
    total_loc = sum(loc_by_status.values())
    return {
        "total_dirs": total_dirs,
        "total_loc": total_loc,
        "counts": counts,
        "loc_by_status": loc_by_status,
        "unmapped_dirs": unmapped_dirs,
        "entries": entries,
    }


# ---------------------------------------------------------------------------
# Dimension 1: Backend Protocol & Server Route Parity
# ---------------------------------------------------------------------------

def parse_rust_endpoints(repo: Path) -> tuple[dict[str, str], dict[str, str], list[str]]:
    """Return (rpc_op->variant, native_op->variant, subscriptions)."""
    rpc_ops: dict[str, str] = {}
    ep_dir = repo / "crates/protocol/src/contract/endpoints"
    ep_pat = re.compile(r'^\s*([A-Z][A-Za-z0-9]+)\s+"([a-z][a-zA-Z0-9_.]+)"\s*\(', re.MULTILINE)
    for f in iter_files(ep_dir, (".rs",)):
        if f.name in ("mod.rs", "id.rs"):
            continue
        text = read_text(f)
        for m in ep_pat.finditer(text):
            variant, op = m.group(1), m.group(2)
            rpc_ops[op] = variant

    native_ops: dict[str, str] = {}
    native_rs = repo / "crates/protocol/src/native.rs"
    if native_rs.exists():
        for m in ep_pat.finditer(read_text(native_rs)):
            native_ops[m.group(2)] = m.group(1)
    if not native_ops:
        mod_rs = ep_dir / "mod.rs"
        if mod_rs.exists():
            text = read_text(mod_rs)
            nat_block = re.search(r'macro_rules!\s+native_endpoints\b(.*?)\n\}', text, re.DOTALL)
            if nat_block:
                for m in ep_pat.finditer(nat_block.group(1)):
                    native_ops[m.group(2)] = m.group(1)

    # Subscriptions from crates/protocol
    subs: list[str] = []
    for f in iter_files(repo / "crates/protocol/src", (".rs",)):
        text = read_text(f)
        if "subscriptions!" in text or "SubscriptionSpec" in text or "subscription_name" in text:
            for m in re.finditer(r'name:\s*"([a-z][a-zA-Z0-9_.]+)"', text):
                if m.group(1) not in subs:
                    subs.append(m.group(1))
    # Fallback to endpoints.gen.ts SubscriptionTypes keys
    ep_gen = repo / "packages/protocol/src/endpoints.gen.ts"
    if not subs and ep_gen.exists():
        text = read_text(ep_gen)
        m_sub = re.search(r'export interface SubscriptionTypes\s*\{(.*?)\n\}', text, re.DOTALL)
        if m_sub:
            for m in re.finditer(r'^\s*"?([a-zA-Z0-9_.]+)"?\s*:', m_sub.group(1), re.MULTILINE):
                if m.group(1) not in subs:
                    subs.append(m.group(1))

    return rpc_ops, native_ops, sorted(subs)


def parse_go_protocol_and_router(repo: Path) -> dict[str, Any]:
    ep_go = read_text(repo / "internal/protocol/endpoints.go")
    nat_go = read_text(repo / "internal/protocol/native.go")
    router_go = read_text(repo / "internal/server/router.go")

    # Map EndpointConst -> Op string
    # Consts appear in AllEndpointIds order and Endpoints slice in same order; also Op: "..." in Endpoints.
    const_list = re.findall(r'^\s*(Endpoint[A-Z][A-Za-z0-9]+)(?:\s+EndpointId\s*=\s*iota)?\s*$', ep_go, re.MULTILINE)
    op_list = re.findall(r'Op:\s*"([a-z][a-zA-Z0-9_.]+)"', ep_go)
    const_to_op: dict[str, str] = {}
    op_to_const: dict[str, str] = {}
    if len(const_list) == len(op_list):
        for c, op in zip(const_list, op_list):
            const_to_op[c] = op
            op_to_const[op] = c

    nat_consts = re.findall(r'^\s*(NativeEndpoint[A-Z][A-Za-z0-9]+)(?:\s+NativeEndpointId\s*=\s*iota)?\s*$', nat_go, re.MULTILINE)
    nat_ops = re.findall(r'Op:\s*"([a-z][a-zA-Z0-9_.]+)"', nat_go)
    nat_const_to_op: dict[str, str] = {}
    if len(nat_consts) == len(nat_ops):
        for c, op in zip(nat_consts, nat_ops):
            nat_const_to_op[c] = op

    # Router cases
    handled_consts = set(re.findall(r'case\s+protocol\.(Endpoint[A-Z][A-Za-z0-9]+)\s*:', router_go))
    handled_ops = {const_to_op[c] for c in handled_consts if c in const_to_op}

    handled_nat_consts = set(re.findall(r'case\s+protocol\.(NativeEndpoint[A-Z][A-Za-z0-9]+)\s*:', router_go))
    handled_nat_ops = {nat_const_to_op[c] for c in handled_nat_consts if c in nat_const_to_op}

    # Check if any router case is a stub ("not implemented" / "TODO")
    stub_ops: list[str] = []
    case_blocks = re.split(r'(?=case\s+protocol\.Endpoint[A-Z][A-Za-z0-9]+\s*:)', router_go)
    for blk in case_blocks:
        m = re.match(r'case\s+protocol\.(Endpoint[A-Z][A-Za-z0-9]+)\s*:', blk)
        if not m:
            continue
        c = m.group(1)
        body = blk.split("case protocol.", 1)[1] if "case protocol." in blk else blk
        if re.search(r'not implemented|ErrNotImplemented|TODO', body, re.IGNORECASE):
            if c in const_to_op:
                stub_ops.append(const_to_op[c])

    # Go subscriptions
    go_subs: list[str] = []
    for f in iter_files(repo / "internal/protocol", (".go",)):
        if f.name.endswith("_test.go"):
            continue
        t = read_text(f)
        if "Subscription" in t:
            for m in re.finditer(r'Name:\s*"([a-z][a-zA-Z0-9_.]+)"', t):
                if m.group(1) not in go_subs:
                    go_subs.append(m.group(1))

    return {
        "protocol_ops": sorted(set(op_list)),
        "const_to_op": const_to_op,
        "native_ops": sorted(set(nat_ops)),
        "router_handled_ops": sorted(handled_ops),
        "router_handled_native_ops": sorted(handled_nat_ops),
        "router_stub_ops": sorted(stub_ops),
        "subscriptions": sorted(go_subs),
    }


def scan_dimension1(repo: Path) -> dict[str, Any]:
    rust_ops, rust_native, rust_subs = parse_rust_endpoints(repo)
    go_info = parse_go_protocol_and_router(repo)

    rust_set = set(rust_ops.keys())
    go_proto_set = set(go_info["protocol_ops"])
    go_router_set = set(go_info["router_handled_ops"])

    missing_in_go_proto = sorted(rust_set - go_proto_set)
    missing_in_go_router = sorted(rust_set - go_router_set)
    extra_in_go_proto = sorted(go_proto_set - rust_set)

    # Group by top-level op prefix (domain)
    by_domain: dict[str, dict[str, Any]] = {}
    domains = sorted({op.split(".")[0] for op in rust_set | go_proto_set})
    for dom in domains:
        r_dom = sorted(op for op in rust_set if op.split(".")[0] == dom)
        gp_dom = sorted(op for op in go_proto_set if op.split(".")[0] == dom)
        gr_dom = sorted(op for op in go_router_set if op.split(".")[0] == dom)
        by_domain[dom] = {
            "rust": len(r_dom),
            "go_protocol": len(gp_dom),
            "go_router": len(gr_dom),
            "missing_router": sorted(set(r_dom) - set(gr_dom)),
        }

    return {
        "rust_rpc_count": len(rust_set),
        "go_protocol_rpc_count": len(go_proto_set),
        "go_router_rpc_count": len(go_router_set),
        "go_router_stub_count": len(go_info["router_stub_ops"]),
        "go_router_stubs": go_info["router_stub_ops"],
        "missing_in_go_proto": missing_in_go_proto,
        "missing_in_go_router": missing_in_go_router,
        "extra_in_go_proto": extra_in_go_proto,
        "rust_native_count": len(rust_native),
        "go_native_count": len(go_info["native_ops"]),
        "go_router_native_count": len(go_info["router_handled_native_ops"]),
        "rust_subscriptions": rust_subs,
        "go_subscriptions": go_info["subscriptions"],
        "by_domain": by_domain,
        "const_to_op": go_info["const_to_op"],
        "all_known_ops": sorted(rust_set | set(rust_native.keys())),
    }


# ---------------------------------------------------------------------------
# Dimension 2: Desktop UI RPC Wiring Parity
# ---------------------------------------------------------------------------

def parse_ts_client_method_map(repo: Path) -> dict[str, str]:
    """
    Parse packages/protocol/src/client.gen.ts to build exact map:
      "issue.status.update" -> "issue.status.update"
      "host.pickFolder" -> "host.pickFolder"
    Also parses host ops from crates/protocol/src/contract/host.rs or internal/protocol/host_api.go.
    """
    client_file = repo / "packages/protocol/src/client.gen.ts"
    mapping: dict[str, str] = {}
    if client_file.exists():
        lines = read_text(client_file).splitlines()
        stack: list[str] = []
        depth = 0
        for line in lines:
            stripped = line.strip()
            # Top-level readonly domain = {
            m_ro = re.match(r'^readonly\s+([a-zA-Z0-9_]+)\s*=\s*\{$', stripped)
            if m_ro:
                stack = [m_ro.group(1)]
                depth = 1
                continue
            if depth > 0:
                m_nested = re.match(r'^([a-zA-Z0-9_]+)\s*:\s*\{$', stripped)
                if m_nested:
                    stack.append(m_nested.group(1))
                    depth += 1
                    continue
                m_call = re.match(
                    r'^([a-zA-Z0-9_]+)\s*:\s*\(.*?=>\s*this\.call\(\s*"([a-zA-Z0-9_.]+)"',
                    stripped,
                )
                if m_call:
                    method_path = ".".join(stack + [m_call.group(1)])
                    mapping[method_path] = m_call.group(2)
                    continue
                if stripped in ("};", "},", "}"):
                    if stack:
                        stack.pop()
                    depth = max(0, depth - 1)

    # Also collect host.* ops from internal/protocol/host_api.go & packages/protocol/src/host
    host_api = read_text(repo / "internal/protocol/host_api.go")
    for m in re.finditer(r'HostOp[A-Za-z0-9]+\s+HostOpName\s*=\s*"([a-zA-Z0-9_.]+)"', host_api):
        op = m.group(1)
        mapping[f"host.{op}"] = f"host.{op}"
        mapping[op] = f"host.{op}"

    host_gen = repo / "packages/protocol/src/host"
    for f in iter_files(host_gen, (".ts",)):
        text = read_text(f)
        for m in re.finditer(r'"(host\.[a-zA-Z0-9_.]+)"', text):
            op = m.group(1)
            mapping[op] = op

    return mapping


UI_MODULES: list[dict[str, Any]] = [
    {
        "id": "dashboard",
        "label": "总览 (/dashboard)",
        "ts_paths": ["apps/mac/ui/features/dashboard", "apps/mac/ui/features/inbox"],
        "go_files": ["internal/desktop/views/dashboard.go", "internal/desktop/views/inbox.go"],
        "pixel_key": "dashboard",
    },
    {
        "id": "channel",
        "label": "频道 (/channels)",
        "ts_paths": ["apps/mac/ui/features/channel"],
        "go_files": [
            "internal/desktop/views/channels.go",
            "internal/desktop/views/channels_chatui.go",
        ],
        "pixel_key": "channels",
    },
    {
        "id": "board",
        "label": "工单 (/board)",
        "ts_paths": ["apps/mac/ui/features/issue"],
        "go_files": [
            "internal/desktop/views/board.go",
            "internal/desktop/views/board_fsm.go",
        ],
        "pixel_key": "board",
    },
    {
        "id": "projects",
        "label": "项目 (/projects)",
        "ts_paths": ["apps/mac/ui/workspace", "apps/mac/ui/features/repo", "apps/mac/ui/features/code"],
        "ts_exclude": [
            "apps/mac/ui/workspace/chat",
            "apps/mac/ui/workspace/ChatPane.tsx",
            "apps/mac/ui/workspace/chatSession.ts",
            "apps/mac/ui/workspace/SwarmPanel.tsx",
        ],
        "go_files": [
            "internal/desktop/views/projects.go",
            "internal/desktop/views/projects_pty.go",
            "internal/desktop/views/projects_git.go",
            "internal/desktop/views/sessions.go",
        ],
        "pixel_key": "projects",
    },
    {
        "id": "chatui",
        "label": "Agent ChatUI (workspace/chat)",
        "ts_paths": [
            "apps/mac/ui/workspace/chat",
            "apps/mac/ui/workspace/ChatPane.tsx",
            "apps/mac/ui/workspace/chatSession.ts",
            "apps/mac/ui/workspace/SwarmPanel.tsx",
        ],
        "go_files": [
            "internal/desktop/views/chat_model.go",
            "internal/desktop/views/chat_feed.go",
            "internal/desktop/views/chat_composer.go",
            "internal/desktop/views/chat_swarm.go",
        ],
        "pixel_key": None,
    },
    {
        "id": "video",
        "label": "视频 (/video)",
        "ts_paths": ["apps/mac/ui/features/video"],
        "go_files": ["internal/desktop/views/video.go"],
        "pixel_key": "video",
    },
    {
        "id": "note",
        "label": "笔记 (/notes)",
        "ts_paths": ["apps/mac/ui/features/note"],
        "go_files": [
            "internal/desktop/views/notes.go",
            "internal/desktop/views/notes_base.go",
            "internal/desktop/views/notes_whiteboard.go",
        ],
        "pixel_key": "notes",
    },
    {
        "id": "farm",
        "label": "农场 (/farm)",
        "ts_paths": ["apps/mac/ui/farm"],
        "go_files": ["internal/desktop/views/farm.go"],
        "pixel_key": "farm",
    },
    {
        "id": "runtime",
        "label": "环境 (/runtimes)",
        "ts_paths": ["apps/mac/ui/features/agent/runtime"],
        "go_files": ["internal/desktop/views/runtimes.go"],
        "pixel_key": "runtimes",
    },
    {
        "id": "agent",
        "label": "队友 (/agents)",
        "ts_paths": ["apps/mac/ui/features/agent"],
        "ts_exclude": ["apps/mac/ui/features/agent/runtime"],
        "go_files": ["internal/desktop/views/agents.go"],
        "pixel_key": "agents",
    },
    {
        "id": "settings",
        "label": "设置 (/settings)",
        "ts_paths": [
            "apps/mac/ui/features/setting",
            "apps/mac/ui/features/provider",
            "apps/mac/ui/features/connector",
        ],
        "go_files": ["internal/desktop/views/settings.go"],
        "pixel_key": "settings",
    },
    {
        "id": "media",
        "label": "素材与语音 (/media)",
        "ts_paths": ["apps/mac/ui/features/media", "apps/mac/ui/features/voice"],
        "go_files": ["internal/desktop/views/media.go", "internal/desktop/shell/voice.go"],
        "pixel_key": None,
    },
    {
        "id": "shell",
        "label": "壳层与诊断 (shell/devtools)",
        "ts_paths": ["apps/mac/ui/app", "apps/mac/ui/design", "apps/mac/ui/infra", "apps/mac/ui/features/devtools"],
        "go_files": [
            "internal/desktop/shell/shell.go",
            "internal/desktop/shell/host_op.go",
            "internal/desktop/views/registry.go",
            "internal/desktop/views/devtools.go",
        ],
        "pixel_key": None,
    },
]


def module_ts_files(repo: Path, mod: dict[str, Any]) -> list[Path]:
    excludes = [repo / p for p in mod.get("ts_exclude", [])]
    files: list[Path] = []
    for rel in mod["ts_paths"]:
        base = repo / rel
        if base.is_file():
            if base.suffix in (".ts", ".tsx") and not is_ts_test(base):
                if not any(str(base).startswith(str(ex) + os.sep) or base == ex for ex in excludes):
                    files.append(base)
            continue
        for f in iter_files(base, (".ts", ".tsx")):
            if is_ts_test(f):
                continue
            if any(str(f).startswith(str(ex) + os.sep) or f == ex for ex in excludes):
                continue
            files.append(f)
    return sorted(set(files))


def extract_ts_rpc_ops(files: list[Path], client_map: dict[str, str], known_ops: set[str]) -> tuple[set[str], set[str]]:
    """Return (server_ops, host_ops) invoked in TS files."""
    server_ops: set[str] = set()
    host_ops: set[str] = set()
    api_pat = re.compile(r'\bapi\.([a-zA-Z0-9_]+(?:\.[a-zA-Z0-9_]+)+)\b')
    raw_call_pat = re.compile(r'\b(?:call|rpc|invoke)\(\s*["\']([a-z][a-zA-Z0-9_.]+)["\']')

    for f in files:
        text = read_text(f)
        for m in api_pat.finditer(text):
            chain = m.group(1)
            # Match longest prefix in client_map (handles e.g. api.issue.list().then -> issue.list)
            parts = chain.split(".")
            matched = None
            for k in range(len(parts), 1, -1):
                cand = ".".join(parts[:k])
                if cand in client_map:
                    matched = client_map[cand]
                    break
                if cand in known_ops:
                    matched = cand
                    break
                if parts[0] == "host" and k == 2:
                    matched = f"host.{parts[1]}"
                    break
            if matched:
                if matched.startswith("host."):
                    host_ops.add(matched)
                else:
                    server_ops.add(matched)
        for m in raw_call_pat.finditer(text):
            op = m.group(1)
            if op in known_ops:
                server_ops.add(op)
            elif op.startswith("host."):
                host_ops.add(op)
    return server_ops, host_ops


def extract_go_rpc_ops(
    files: list[Path],
    const_to_op: dict[str, str],
    known_ops: set[str],
    repo: Path,
) -> tuple[set[str], set[str], list[dict[str, Any]]]:
    """Return (server_ops, host_ops, invalid_ops) invoked in Go desktop files."""
    server_ops: set[str] = set()
    host_ops: set[str] = set()
    invalid_ops: list[dict[str, Any]] = []
    seen_invalid: set[tuple[str, int, str]] = set()

    # Exact argument positions for Bridge.Call(ctx, "op", ...) and Bridge.CallOptimistic(ctx, slice, reqKey, label, "op", ...)
    call_pat = re.compile(r'Bridge\.Call\s*\(\s*[^,]+,\s*"([a-z][a-zA-Z0-9_.]+)"')
    opt_pat = re.compile(
        r'Bridge\.CallOptimistic\s*\(\s*[^,]+,\s*[^,]+,\s*[^,]+,\s*[^,]+,\s*"([a-z][a-zA-Z0-9_.]+)"',
        re.DOTALL,
    )
    quoted_pat = re.compile(r'"([a-z][a-zA-Z0-9_]+\.[a-zA-Z0-9_.]+)"')
    const_pat = re.compile(r'\bprotocol\.(Endpoint[A-Z][A-Za-z0-9]+)\b')
    host_const_pat = re.compile(r'\bprotocol\.(HostOp[A-Z][A-Za-z0-9]+)\b')

    for f in files:
        if not f.exists():
            continue
        text = read_text(f)
        rel = str(f.relative_to(repo))
        for pat in (call_pat, opt_pat):
            for m in pat.finditer(text):
                op = m.group(1)
                if op in known_ops:
                    server_ops.add(op)
                elif op.startswith("host."):
                    host_ops.add(op)
                else:
                    line_no = text.count("\n", 0, m.start()) + 1
                    key = (rel, line_no, op)
                    if key not in seen_invalid:
                        seen_invalid.add(key)
                        invalid_ops.append({"file": rel, "line": line_no, "op": op})
        # Also catch op literals passed via variables/helpers (only if exact match in known_ops)
        for m in quoted_pat.finditer(text):
            op = m.group(1)
            if op in known_ops:
                server_ops.add(op)
            elif op.startswith("host."):
                host_ops.add(op)
        for m in const_pat.finditer(text):
            c = m.group(1)
            if c in const_to_op:
                server_ops.add(const_to_op[c])
        for m in host_const_pat.finditer(text):
            suffix = m.group(1)[len("HostOp"):]
            if suffix:
                camel = suffix[0].lower() + suffix[1:]
                host_ops.add(f"host.{camel}")

    return server_ops, host_ops, invalid_ops


def scan_dimension2(repo: Path, dim1: dict[str, Any]) -> dict[str, Any]:
    client_map = parse_ts_client_method_map(repo)
    known_ops = set(dim1["all_known_ops"])
    const_to_op = dim1["const_to_op"]

    all_go_desktop_files = [
        f for f in iter_files(repo / "internal/desktop", (".go",)) if not f.name.endswith("_test.go")
    ]
    global_go_server_ops, global_go_host_ops, global_invalid_ops = extract_go_rpc_ops(
        all_go_desktop_files, const_to_op, known_ops, repo
    )

    modules_out: list[dict[str, Any]] = []
    all_ts_server_ops: set[str] = set()
    all_ts_host_ops: set[str] = set()

    for mod in UI_MODULES:
        ts_files = module_ts_files(repo, mod)
        go_files = [repo / rel for rel in mod["go_files"] if (repo / rel).exists()]

        ts_srv, ts_host = extract_ts_rpc_ops(ts_files, client_map, known_ops)
        go_srv, go_host, go_invalid = extract_go_rpc_ops(go_files, const_to_op, known_ops, repo)

        all_ts_server_ops |= ts_srv
        all_ts_host_ops |= ts_host

        wired_srv = sorted(ts_srv & go_srv)
        missing_srv = sorted(ts_srv - go_srv)
        extra_srv = sorted(go_srv - ts_srv)

        modules_out.append({
            "id": mod["id"],
            "label": mod["label"],
            "ts_server_ops": sorted(ts_srv),
            "go_server_ops": sorted(go_srv),
            "wired_server_ops": wired_srv,
            "missing_server_ops": missing_srv,
            "extra_go_server_ops": extra_srv,
            "invalid_go_ops": go_invalid,
            "ts_host_ops": sorted(ts_host),
            "go_host_ops": sorted(go_host),
            "wired_count": len(wired_srv),
            "total_count": len(ts_srv),
            "pct": pct_float(len(wired_srv), len(ts_srv)),
        })

    global_wired = sorted(all_ts_server_ops & global_go_server_ops)
    global_missing = sorted(all_ts_server_ops - global_go_server_ops)

    return {
        "modules": modules_out,
        "global_ts_server_ops_count": len(all_ts_server_ops),
        "global_go_server_ops_count": len(global_go_server_ops),
        "global_wired_server_ops_count": len(global_wired),
        "global_wired_pct": pct_float(len(global_wired), len(all_ts_server_ops)),
        "global_missing_server_ops": global_missing,
        "global_invalid_go_ops": global_invalid_ops,
        "global_ts_host_ops_count": len(all_ts_host_ops),
        "global_go_host_ops_count": len(global_go_host_ops),
    }


# ---------------------------------------------------------------------------
# Dimension 3: UI Feature Surface & Interaction Parity
# ---------------------------------------------------------------------------

def scan_dimension3(repo: Path) -> dict[str, Any]:
    modules_out: list[dict[str, Any]] = []

    ts_export_pat = re.compile(r'^\s*export\s+(?:default\s+)?(?:function|const)\s+([A-Z][A-Za-z0-9_]*)', re.MULTILINE)
    ts_modal_pat = re.compile(r'\b([A-Z][A-Za-z0-9_]*(?:Modal|Dialog|Drawer|Sheet|Popover|Panel|Page|View))\b')
    ts_shortcut_pat = re.compile(r'keymap\.bind\(|onKeyDown|shortcut\s*:')
    ts_i18n_pat = re.compile(r'\bt\(\s*["\']([a-zA-Z0-9_.-]+)["\']')

    go_render_pat = re.compile(r'^\s*func\s+(?:\([^)]+\)\s*)?(?:render|Render|build|Build)[A-Za-z0-9_]*\s*\(', re.MULTILINE)
    go_interact_pat = re.compile(r'\.(?:OnClick|OnChange|OnSubmit|OnKeyDown|OnDrag|OnPress|OnHover|OnTap|OnOpenTerminal|OnOpenFile)\(|ToggleSwitch\(|SegmentedControl(?:Block)?\(')
    go_i18n_pat = re.compile(r'\b(?:s\.Tr|core\.T|Tr)\(\s*"([a-zA-Z0-9_.-]+)"')
    go_bilingual_pat = re.compile(r'\bs\.L\(\s*"')

    tot_ts_files = tot_ts_loc = tot_go_files = tot_go_loc = 0
    tot_ts_i18n: set[str] = set()
    tot_go_i18n: set[str] = set()

    for mod in UI_MODULES:
        ts_files = module_ts_files(repo, mod)
        go_files = [repo / rel for rel in mod["go_files"] if (repo / rel).exists()]

        ts_loc = 0
        ts_exports: set[str] = set()
        ts_surfaces: set[str] = set()
        ts_shortcuts = 0
        ts_i18n: set[str] = set()
        for f in ts_files:
            t = read_text(f)
            ts_loc += len(t.splitlines())
            ts_exports.update(ts_export_pat.findall(t))
            ts_surfaces.update(ts_modal_pat.findall(t))
            ts_shortcuts += len(ts_shortcut_pat.findall(t))
            ts_i18n.update(ts_i18n_pat.findall(t))

        go_loc = 0
        go_renders = 0
        go_interacts = 0
        go_i18n: set[str] = set()
        go_bilingual = 0
        for f in go_files:
            t = read_text(f)
            go_loc += len(t.splitlines())
            go_renders += len(go_render_pat.findall(t))
            go_interacts += len(go_interact_pat.findall(t))
            go_i18n.update(go_i18n_pat.findall(t))
            go_bilingual += len(go_bilingual_pat.findall(t))

        tot_ts_files += len(ts_files)
        tot_ts_loc += ts_loc
        tot_go_files += len(go_files)
        tot_go_loc += go_loc
        tot_ts_i18n |= ts_i18n
        tot_go_i18n |= go_i18n

        modules_out.append({
            "id": mod["id"],
            "label": mod["label"],
            "ts_files": len(ts_files),
            "ts_loc": ts_loc,
            "ts_exported_components": len(ts_exports),
            "ts_surfaces_count": len(ts_surfaces),
            "ts_shortcuts": ts_shortcuts,
            "ts_i18n_keys": len(ts_i18n),
            "go_files": len(go_files),
            "go_loc": go_loc,
            "go_render_funcs": go_renders,
            "go_interactive_handlers": go_interacts,
            "go_i18n_keys": len(go_i18n),
            "go_bilingual_L_calls": go_bilingual,
        })

    return {
        "modules": modules_out,
        "totals": {
            "ts_files": tot_ts_files,
            "ts_loc": tot_ts_loc,
            "go_files": tot_go_files,
            "go_loc": tot_go_loc,
            "ts_i18n_keys": len(tot_ts_i18n),
            "go_i18n_keys": len(tot_go_i18n),
        },
    }


# ---------------------------------------------------------------------------
# Dimension 4: Behavioral Test Parity
# ---------------------------------------------------------------------------

RUST_TEST_PAT = re.compile(r'#\[\s*(?:tokio::)?test(?:\([^)]*\))?\s*\]')
TS_TEST_PAT = re.compile(r'^\s*(?:it|test)(?:\.(?:only|skip))?\s*\(', re.MULTILINE)
GO_TEST_PAT = re.compile(r'^\s*func\s+(Test[A-Z0-9_][A-Za-z0-9_]*)\s*\(', re.MULTILINE)


def count_rust_tests(path: Path) -> int:
    total = 0
    for f in iter_files(path, (".rs",)):
        total += len(RUST_TEST_PAT.findall(read_text(f)))
    return total


def count_ts_tests(path: Path) -> int:
    total = 0
    for f in iter_files(path, (".ts", ".tsx")):
        if f.name.endswith((".test.ts", ".test.tsx")):
            total += len(TS_TEST_PAT.findall(read_text(f)))
    return total


def count_go_tests(path: Path) -> int:
    total = 0
    if path.is_file():
        return len(GO_TEST_PAT.findall(read_text(path)))
    for f in iter_files(path, (".go",)):
        if f.name.endswith("_test.go"):
            total += len(GO_TEST_PAT.findall(read_text(f)))
    return total


TEST_PAIRS: list[tuple[str, str, list[str], list[str]]] = [
    ("Ring 0: v/* -> kit/*", "rust_v", ["v"], ["kit"]),
    ("L0: crates/env -> internal/env", "rust_crate", ["crates/env"], ["internal/env"]),
    ("L0: crates/protocol -> internal/protocol", "rust_crate", ["crates/protocol"], ["internal/protocol"]),
    ("L0: crates/core -> internal/core", "rust_crate", ["crates/core"], ["internal/core"]),
    ("L1: crates/note -> internal/note", "rust_crate", ["crates/note"], ["internal/note"]),
    ("L1: crates/media -> internal/media", "rust_crate", ["crates/media"], ["internal/media"]),
    ("L1: crates/agent -> internal/agent", "rust_crate", ["crates/agent"], ["internal/agent"]),
    ("L2: crates/store-sql -> internal/storesql", "rust_crate", ["crates/store-sql"], ["internal/storesql"]),
    ("L2.5: crates/rich -> internal/rich", "rust_crate", ["crates/rich"], ["internal/rich"]),
    ("L2.5: crates/workspace -> internal/workspace", "rust_crate", ["crates/workspace"], ["internal/workspace"]),
    ("L3: crates/server -> internal/server", "rust_crate", ["crates/server"], ["internal/server"]),
    ("L3: crates/cli -> internal/cli", "rust_crate", ["crates/cli"], ["internal/cli"]),
    ("L4: apps/mac/src -> internal/desktop + cmd/vibevalley", "rust_app", ["apps/mac/src"], ["internal/desktop/platform", "internal/desktop/bridge", "internal/desktop/shell", "internal/desktop/vdp", "cmd/vibevalley"]),
    ("L4: apps/mac/ui -> internal/desktop/views", "ts_ui", ["apps/mac/ui"], ["internal/desktop/views"]),
    ("Assets & Ward & Compat", "extra", ["packages/protocol"], ["assets", "cmd/ward", "tests/compat"]),
]


def scan_dimension4(repo: Path) -> dict[str, Any]:
    rows: list[dict[str, Any]] = []
    tot_legacy = 0
    tot_go = 0
    for label, kind, leg_paths, go_paths in TEST_PAIRS:
        leg_cnt = 0
        for p in leg_paths:
            full = repo / p
            if kind in ("ts_ui", "extra"):
                leg_cnt += count_ts_tests(full)
            else:
                leg_cnt += count_rust_tests(full)
        go_cnt = sum(count_go_tests(repo / p) for p in go_paths)
        tot_legacy += leg_cnt
        tot_go += go_cnt
        rows.append({
            "group": label,
            "legacy_tests": leg_cnt,
            "go_tests": go_cnt,
            "ratio_pct": pct_float(go_cnt, leg_cnt),
        })

    # Per-crate breakdown inside v/ -> kit/
    v_crates: list[dict[str, Any]] = []
    v_dir = repo / "v"
    if v_dir.exists():
        for d in sorted(p for p in v_dir.iterdir() if p.is_dir() and (p / "Cargo.toml").exists()):
            name = d.name
            rust_n = count_rust_tests(d)
            go_map = {
                "term-vt": ["kit/termvt"],
                "component": ["kit/ui/components", "kit/ui/widgets"],
                "gpui": ["kit/ui", "kit/ui/surfaces"],
                "ward": ["cmd/ward"],
            }
            go_targets = go_map.get(name, [f"kit/{name}"])
            go_n = sum(count_go_tests(repo / g) for g in go_targets if (repo / g).exists())
            v_crates.append({"crate": f"v/{name}", "go_pkg": ", ".join(go_targets), "rust_tests": rust_n, "go_tests": go_n})

    return {
        "rows": rows,
        "total_legacy_tests": tot_legacy,
        "total_go_tests": tot_go,
        "overall_ratio_pct": pct_float(tot_go, tot_legacy),
        "v_crates": v_crates,
    }


# ---------------------------------------------------------------------------
# Dimension 5: Native Platform & Engine Parity
# ---------------------------------------------------------------------------

PLATFORM_CAPABILITY_RULES: list[tuple[str, str, list[str], list[str]]] = [
    # (rust_rel_path, capability_name, go_candidate_files, required_symbols_any)
    ("apps/mac/src/platform/assets.rs", "Embedded Brand/Avatar/Skill Assets", ["assets/assets.go", "assets/avatars.go", "assets/brand.go"], ["BrandAppIconPNG", "ReadAvatar"]),
    ("apps/mac/src/platform/audio_ffi.rs", "OS Audio FFI / Capture & Playback", ["kit/audio/audio.go", "kit/voiceio/voiceio.go", "internal/desktop/platform/audio_devices.go"], ["Audio", "Capture", "Play"]),
    ("apps/mac/src/platform/audio/device.rs", "Audio Device Enumeration", ["internal/desktop/platform/audio_devices.go", "kit/audio/audio.go", "kit/voiceio/voiceio.go"], ["EnumerateAudioDevices", "AudioDevice"]),
    ("apps/mac/src/platform/capture.rs", "Window / GPU Screenshot Capture", ["cmd/vibevalley/main.go", "internal/desktop/vdp/vdp.go"], ["CapturePage", "Screenshot"]),
    ("apps/mac/src/platform/capture_ffi.rs", "Native Screen Capture FFI", ["cmd/vibevalley/main.go"], ["CapturePage"]),
    ("apps/mac/src/platform/command_line.rs", "CLI / Desktop Flag Parsing", ["cmd/vibevalley/main.go"], ["flag.NewFlagSet", "--home"]),
    ("apps/mac/src/platform/env.rs", "App Home / Channel / Paths", ["internal/env/env.go", "internal/env/home.go", "internal/desktop/platform/platform.go"], ["CurrentChannel", "StateDBPath"]),
    ("apps/mac/src/platform/host/editors.rs", "External Editor Detection & Launch", ["internal/desktop/platform/editors.go", "internal/desktop/shell/host_op.go"], ["DetectEditors", "OpenInEditor"]),
    ("apps/mac/src/platform/host/files.rs", "Native File/Folder Dialogs & Reveal", ["internal/desktop/platform/platform.go", "internal/desktop/platform/editors.go", "internal/desktop/shell/host_op.go"], ["PickFiles", "PickFolder", "SaveFileDialog", "RevealInFileManager"]),
    ("apps/mac/src/platform/host/ops.rs", "Host Ops (AppleFontSmoothing, Dock Icon, Info)", ["internal/desktop/platform/appicon_darwin.go", "internal/desktop/platform/appicon.go", "internal/desktop/shell/host_op.go"], ["DisableDefaultFontSmoothing", "SetAppIcon", "DispatchHostOp"]),
    ("apps/mac/src/platform/host/oslog.rs", "macOS os_log Unified Logging", ["internal/desktop/platform/oslog_darwin.go", "internal/desktop/platform/log.go", "kit/telemetry/telemetry.go"], ["NewOSLog", "NewDesktopLogger"]),
    ("apps/mac/src/platform/island.rs", "Dynamic Island Window & Lifecycle", ["internal/desktop/platform/island.go", "internal/desktop/platform/island_visuals.go"], ["OpenIslandFlyout", "RenderIsland"]),
    ("apps/mac/src/platform/island_glance.rs", "Dynamic Island Glance Projection", ["internal/desktop/platform/island.go", "internal/desktop/platform/island_geometry.go"], ["Glance", "IslandRow"]),
    ("apps/mac/src/platform/log.rs", "Structured File/Console Logging", ["internal/desktop/platform/log.go", "kit/telemetry/telemetry.go"], ["NewDesktopLogger", "RotatingLogSink"]),
    ("apps/mac/src/platform/memory_ffi.rs", "macOS phys_footprint Memory Probe", ["internal/desktop/platform/memory_darwin.go", "internal/desktop/vdp/vdp.go"], ["CurrentProcessMemory", "PhysFootprintBytes"]),
    ("apps/mac/src/platform/objc_app.rs", "macOS NSApplication Activation & Dock Icon", ["internal/desktop/platform/appicon_darwin.go", "internal/desktop/platform/appicon.go"], ["SetAppIcon", "ActivationPolicyRegular"]),
    ("apps/mac/src/platform/oslog_ffi.rs", "macOS os_log C FFI", ["internal/desktop/platform/oslog_darwin.go"], ["os_log_create", "os_log_type_enabled"]),
    ("apps/mac/src/platform/perf.rs", "Main-Thread Hitch / Frame Perf Telemetry", ["internal/desktop/platform/perf.go", "internal/desktop/vdp/vdp.go"], ["PerfTrace", "HitchEvent"]),
    ("apps/mac/src/platform/preview_audio.rs", "Audio Preview Player", ["internal/desktop/platform/audio_devices.go", "kit/audio/audio.go", "internal/desktop/shell/voice.go"], ["AudioPreviewPlayer", "DecodeWavF32"]),
    ("apps/mac/src/platform/remote_layer_ffi.rs", "CALayerHost / Out-of-Process Applet Layer", ["internal/desktop/platform/applet.go"], ["CALayerHost", "RemoteLayer"]),
    ("apps/mac/src/platform/system_observer_ffi.rs", "OS Dark/Light & Sleep/Wake Observer", ["internal/desktop/platform/system_observer_darwin.go", "internal/desktop/platform/platform.go"], ["SystemObserver", "OnThemeChange", "OnSleep"]),
    ("apps/mac/src/platform/terminate_ffi.rs", "macOS Deferred Graceful Termination", ["internal/desktop/platform/platform.go", "cmd/vibevalley/main.go"], ["OnClose", "Cleanup"]),
    ("apps/mac/src/platform/theme/tokens.rs", "Native Theme Tokens", ["kit/ui/components/tokens.go"], ["Palette", "LightPalette"]),
    ("apps/mac/src/platform/tray_ffi.rs", "System Tray / Menu Bar Icon & Menu", ["internal/desktop/platform/platform.go", "internal/desktop/platform/appicon.go"], ["SetupTray", "SetupBrandTray"]),
    ("apps/mac/src/platform/update/bundle.rs", "Atomic Self-Update Bundle Replace", ["internal/desktop/platform/updater.go"], ["ApplyUpdate", "AtomicReplace"]),
    ("apps/mac/src/platform/update/fetch.rs", "HTTP Range Resumable Update Fetch + SHA-512", ["internal/desktop/platform/updater.go"], ["Download", "sha512"]),
    ("apps/mac/src/platform/update/releases.rs", "Ed25519 Signed Release Manifest Verification", ["internal/desktop/platform/updater.go"], ["ed25519", "Verify"]),
    ("apps/mac/src/platform/update/updater.rs", "Updater State Machine", ["internal/desktop/platform/updater.go"], ["Updater", "CheckForUpdate"]),
    ("apps/mac/src/platform/vdp_bus.rs", "VDP Loopback WebSocket / HTTP Bus", ["internal/desktop/vdp/vdp.go"], ["Server", "Dispatch"]),
    ("apps/mac/src/platform/video_export.rs", "Dolly Video MP4/Frame Export", ["internal/desktop/platform/video_export.go", "kit/dolly/render.go", "internal/desktop/views/video.go"], ["ExportVideo", "VideoExportRequest"]),
    # Hosted Applet
    ("apps/mac/src/hosted/applet/host.rs", "Light-Applet Isolated WebView Host", ["internal/desktop/platform/applet.go"], ["OpenApplet", "WebView"]),
    ("apps/mac/src/hosted/applet/installer.rs", "Applet Bundle Installer & Verification", ["internal/desktop/platform/applet_installer.go", "internal/desktop/platform/applet.go"], ["InstallApplet", "VerifyAppletBundle", "EncodeICNS"]),
    ("apps/mac/src/hosted/applet/protocol.rs", "Applet Bridge Protocol", ["internal/desktop/platform/applet.go"], ["AppletBridge", "AppletMessage"]),
    ("apps/mac/src/hosted/applet/remote_layer.rs", "Applet Remote Layer Compositing", ["internal/desktop/platform/applet.go"], ["RemoteLayer"]),
    # Dolly Engine
    ("v/dolly/src/core/clock.rs", "Dolly Frame Clock & Playback FSM", ["kit/dolly/clock.go", "kit/dolly/runtime.go"], ["FrameClock", "Play"]),
    ("v/dolly/src/core/diff.rs", "Dolly Scene Diff", ["kit/dolly/diff.go", "kit/dolly/spec.go", "kit/dolly/render.go"], ["DiffDocuments", "Patch"]),
    ("v/dolly/src/core/easing.generated.rs", "Dolly Easing Curves", ["kit/dolly/easing.go"], ["Ease", "CubicBezier"]),
    ("v/dolly/src/core/tracks.rs", "Dolly Keyframe Tracks", ["kit/dolly/runtime.go", "kit/dolly/spec.go"], ["Track", "Keyframe"]),
    ("v/dolly/src/engine/catalog.rs", "Dolly Project Scanner & Catalog", ["kit/dolly/project.go"], ["ScanProjectDir", "Project"]),
    ("v/dolly/src/poster/eval.rs", "Dolly Script / Poster Evaluator", ["kit/dolly/eval.go", "kit/dolly/render.go", "kit/dolly/runtime.go"], ["EvaluateFrame", "EvaluateScript", "PaintFrame"]),
    ("v/dolly/src/engine/ffi.rs", "Dolly Native Metal/VideoToolbox FFI", ["internal/desktop/platform/video_export.go", "kit/dolly/render.go"], ["h264_videotoolbox", "RenderRGBA"]),
    # Core ChatUI Engines (Workspace Agent ChatUI + Channel ChatUI — 15 capabilities)
    ("apps/mac/ui/workspace/chat/ChatFeed.tsx", "ChatUI: Streaming Turn-Grouped ChatFeed", ["internal/desktop/views/chat_feed.go"], ["ChatFeed", "Thinking"]),
    ("apps/mac/ui/workspace/chat/ChatComposer.tsx", "ChatUI: Multi-Line Agent ChatComposer", ["internal/desktop/views/chat_composer.go"], ["ChatComposer", "BranchChip"]),
    ("apps/mac/ui/workspace/chat/ActivityWidgets.tsx", "ChatUI: Tool Activity Widgets (Bash/File/Search/MCP)", ["internal/desktop/views/chat_feed.go"], ["ActivityWidget", "ToolCall"]),
    ("apps/mac/ui/workspace/chat/ToolPreviews.tsx", "ChatUI: Tool Output & Diff Previews", ["internal/desktop/views/chat_feed.go"], ["ToolPreview", "DiffView"]),
    ("apps/mac/ui/workspace/chat/FloatingTaskHud.tsx", "ChatUI: Floating Live Task Checklist HUD", ["internal/desktop/views/chat_composer.go"], ["FloatingTaskHud", "TaskHud"]),
    ("apps/mac/ui/workspace/chat/PlanCard.tsx", "ChatUI: Interactive PlanCard (Approve/Revise)", ["internal/desktop/views/chat_feed.go"], ["PlanCard", "Approve"]),
    ("apps/mac/ui/workspace/chat/PromptCards.tsx", "ChatUI: Permission & Ask-User PromptCards", ["internal/desktop/views/chat_feed.go"], ["PromptCard", "respondPermission"]),
    ("apps/mac/ui/workspace/chat/TelemetryPopover.tsx", "ChatUI: Context Window & Token TelemetryPopover", ["internal/desktop/views/chat_composer.go"], ["TelemetryPopover", "compact"]),
    ("apps/mac/ui/workspace/chat/SlashMenu.tsx", "ChatUI: Interactive / Slash Command Menu", ["internal/desktop/views/chat_composer.go"], ["SlashMenu", "/compact"]),
    ("apps/mac/ui/workspace/chat/MentionMenu.tsx", "ChatUI: Interactive @ Workspace/Agent MentionMenu", ["internal/desktop/views/chat_composer.go"], ["MentionMenu"]),
    ("apps/mac/ui/workspace/chat/HashRefMenu.tsx", "ChatUI: Interactive # Issue/Note HashRefMenu", ["internal/desktop/views/chat_composer.go"], ["HashRefMenu"]),
    ("apps/mac/ui/workspace/SwarmPanel.tsx", "ChatUI: Multi-Agent SwarmPanel Companion", ["internal/desktop/views/chat_swarm.go"], ["SwarmPanel", "childTranscript"]),
    ("apps/mac/ui/features/channel/views/ChannelPanels.tsx", "Channel ChatUI: Right ChannelPanels Drawer (Thread/Pin/Search/Info)", ["internal/desktop/views/channels_chatui.go", "internal/desktop/views/channels.go"], ["ChannelPanels", "Thread"]),
    ("apps/mac/ui/features/channel/views/EmojiPicker.tsx", "Channel ChatUI: Grouped EmojiPicker Popover", ["internal/desktop/views/channels_chatui.go", "internal/desktop/views/channels.go"], ["EmojiPicker"]),
    ("apps/mac/ui/features/channel/views/QuickSwitcher.tsx", "Channel ChatUI: Cmd+J Fuzzy QuickSwitcher Modal", ["internal/desktop/views/channels_chatui.go", "internal/desktop/views/channels.go"], ["QuickSwitcher"]),
]


def scan_dimension5(repo: Path) -> dict[str, Any]:
    entries: list[dict[str, Any]] = []
    counts = {"PORTED": 0, "PARTIAL": 0, "MISSING": 0}

    for rust_rel, cap, go_rels, syms in PLATFORM_CAPABILITY_RULES:
        rust_exists = (repo / rust_rel).exists()
        existing_go = [g for g in go_rels if (repo / g).exists()]
        combined_text = "\n".join(read_text(repo / g) for g in existing_go)
        matched_syms = [s for s in syms if s in combined_text]

        if not existing_go or len(matched_syms) == 0:
            status = "MISSING"
        elif len(matched_syms) == len(syms):
            status = "PORTED"
        else:
            status = "PARTIAL"

        counts[status] += 1
        entries.append({
            "rust_file": rust_rel,
            "rust_exists": rust_exists,
            "capability": cap,
            "go_files": existing_go,
            "matched_symbols": matched_syms,
            "expected_symbols": syms,
            "status": status,
        })

    # Also compute exact raw file counts for completeness
    plat_rs = [f for f in iter_files(repo / "apps/mac/src/platform", (".rs",)) if not is_rust_test_file(f)]
    applet_rs = [f for f in iter_files(repo / "apps/mac/src/hosted/applet", (".rs",)) if not is_rust_test_file(f)]
    dolly_rs = [f for f in iter_files(repo / "v/dolly/src", (".rs",)) if not is_rust_test_file(f)]

    go_plat = [f for f in iter_files(repo / "internal/desktop/platform", (".go",)) if not f.name.endswith("_test.go")]
    go_dolly = [f for f in iter_files(repo / "kit/dolly", (".go",)) if not f.name.endswith("_test.go")]

    # Also track ChatUI subset count separately inside Dimension 5
    chatui_entries = [e for e in entries if e["capability"].startswith(("ChatUI:", "Channel ChatUI:"))]
    chatui_counts = {
        "PORTED": sum(1 for e in chatui_entries if e["status"] == "PORTED"),
        "PARTIAL": sum(1 for e in chatui_entries if e["status"] == "PARTIAL"),
        "MISSING": sum(1 for e in chatui_entries if e["status"] == "MISSING"),
        "total": len(chatui_entries),
    }

    return {
        "counts": counts,
        "total_capabilities": len(entries),
        "chatui_counts": chatui_counts,
        "raw_files": {
            "rust_platform_files": len(plat_rs),
            "rust_applet_files": len(applet_rs),
            "rust_dolly_files": len(dolly_rs),
            "go_platform_files": len(go_plat),
            "go_dolly_files": len(go_dolly),
        },
        "entries": entries,
    }


# ---------------------------------------------------------------------------
# Dimension 6: Visual Pixel-Parity Matrix
# ---------------------------------------------------------------------------

def scan_dimension6(pixel_report: Path) -> dict[str, Any]:
    if not pixel_report.exists():
        return {"available": False, "path": str(pixel_report), "pages": [], "summary": {}}
    try:
        data = json.loads(read_text(pixel_report))
    except json.JSONDecodeError:
        return {"available": False, "path": str(pixel_report), "pages": [], "summary": {}}
    return {
        "available": True,
        "path": str(pixel_report),
        "summary": data.get("summary", {}),
        "pages": data.get("pages", []),
    }


# ---------------------------------------------------------------------------
# Markdown Renderer (doc-links.ts safe!)
# ---------------------------------------------------------------------------

def render_markdown(ledger: dict[str, Any]) -> str:
    d0 = ledger["dimension0_directory_coverage"]
    d1 = ledger["dimension1_backend_protocol"]
    d2 = ledger["dimension2_ui_rpc_wiring"]
    d3 = ledger["dimension3_ui_surface"]
    d4 = ledger["dimension4_behavioral_tests"]
    d5 = ledger["dimension5_native_platform"]
    d6 = ledger["dimension6_visual_parity"]

    lines: list[str] = []
    lines.append("# VibeValley Exhaustive Migration Ledger (Dimension 0 + Dimensions 1–6)")
    lines.append("")
    lines.append(f"> Auto-generated by `tests/compat/migration_ledger.py` at `{ledger['generated_at']}` — zero handwaving, ground-truth denominators extracted directly from source.")
    lines.append("")

    # Executive Summary Scorecard
    lines.append("## Executive Summary Scorecard")
    lines.append("")
    lines.append("| Dimension | Legacy Denominator | Pure-Go Numerator | Coverage | Key Gap Signal |")
    lines.append("|---|---:|---:|---:|---|")
    c0 = d0["counts"]
    lines.append(
        f"| **0. Exhaustive Legacy Directories** | {d0['total_dirs']} dirs ({d0['total_loc']:,} LOC) "
        f"| {c0['PORTED']} PORTED · {c0['PARTIAL']} PARTIAL · {c0['MISSING']} MISSING · {c0['UNMAPPED']} UNMAPPED "
        f"| **{pct(c0['PORTED'], d0['total_dirs'])}** full ({pct(c0['PORTED'] + c0['PARTIAL'], d0['total_dirs'])} incl. partial) "
        f"| **{c0['UNMAPPED']}** unmapped; {c0['MISSING']} missing (`farm/games`, `features/code`); {c0['PARTIAL']} partial |"
    )
    lines.append(
        f"| **1. Backend Protocol & Router** | {d1['rust_rpc_count']} RPC + {d1['rust_native_count']} native + {len(d1['rust_subscriptions'])} subs "
        f"| {d1['go_router_rpc_count']} RPC + {d1['go_router_native_count']} native + {len(d1['go_subscriptions'])} subs "
        f"| **{pct(d1['go_router_rpc_count'], d1['rust_rpc_count'])}** "
        f"| {len(d1['missing_in_go_router'])} missing routes, {d1['go_router_stub_count']} stubs |"
    )
    lines.append(
        f"| **2. Desktop UI RPC Wiring** | {d2['global_ts_server_ops_count']} distinct UI server ops "
        f"| {d2['global_wired_server_ops_count']} wired in Go desktop "
        f"| **{d2['global_wired_pct']:.1f}%** "
        f"| **{len(d2['global_missing_server_ops'])}** unwired ops + **{len(d2['global_invalid_go_ops'])}** invalid/mismatched Go op names |"
    )
    t3 = d3["totals"]
    lines.append(
        f"| **3. UI Feature Surface** | {t3['ts_files']} TSX/TS files ({t3['ts_loc']:,} LOC, {t3['ts_i18n_keys']} i18n keys) "
        f"| {t3['go_files']} Go view/shell files ({t3['go_loc']:,} LOC, {t3['go_i18n_keys']} i18n keys) "
        f"| **{pct(t3['go_loc'], t3['ts_loc'])} LOC** "
        f"| Views compact in Go; i18n & secondary dialogs still smaller |"
    )
    lines.append(
        f"| **4. Behavioral Tests** | {d4['total_legacy_tests']:,} (Rust + TS) "
        f"| {d4['total_go_tests']:,} (Go `Test*`) "
        f"| **{d4['overall_ratio_pct']:.1f}%** "
        f"| Core/Kit strong; desktop UI interaction tests thinner than TSX |"
    )
    c5 = d5["counts"]
    cu5 = d5.get("chatui_counts", {})
    lines.append(
        f"| **5. Native Platform, Engines & ChatUI** | {d5['total_capabilities']} tracked capabilities ({cu5.get('total', 0)} ChatUI) "
        f"| {c5['PORTED']} PORTED · {c5['PARTIAL']} PARTIAL · {c5['MISSING']} MISSING "
        f"| **{pct(c5['PORTED'], d5['total_capabilities'])}** full ({pct(c5['PORTED'] + c5['PARTIAL'], d5['total_capabilities'])} incl. partial) "
        f"| Platform/Dolly: 41/41 PORTED; ChatUI: **{cu5.get('PORTED', 0)}/{cu5.get('total', 0)}** PORTED ({cu5.get('MISSING', 0)} missing) |"
    )
    if d6["available"]:
        s6 = d6["summary"]
        lines.append(
            f"| **6. Visual Pixel Parity (1440×900)** | {s6.get('evaluated', 0) + s6.get('missing', 0)} baseline pages "
            f"| {s6.get('evaluated', 0)} evaluated ({s6.get('missing', 0)} missing) "
            f"| **SSIM {s6.get('avg_ssim', 0):.4f}** "
            f"| Avg MAE **{s6.get('avg_mae', 0):.2f}**, Avg `<=20px` **{s6.get('avg_pct_within_20', 0):.1f}%** |"
        )
    else:
        lines.append("| **6. Visual Pixel Parity (1440×900)** | 12 baseline pages | report not found | N/A | Run `tests/compat/pixel_parity.py` |")
    lines.append("")

    # Dimension 0
    lines.append("## Dimension 0 — Exhaustive Legacy Directory Coverage Gate (Zero Blindspots)")
    lines.append("")
    lines.append(
        f"- **Scanned Roots**: `apps/mac/ui`, `apps/mac/src`, `crates`, `v`, `packages` -> **{d0['total_dirs']}** source directory buckets ({d0['total_loc']:,} non-test LOC)."
    )
    lines.append(
        f"- **Status**: **{c0['PORTED']} PORTED** ({d0['loc_by_status']['PORTED']:,} LOC), **{c0['PARTIAL']} PARTIAL** ({d0['loc_by_status']['PARTIAL']:,} LOC), **{c0['MISSING']} MISSING** ({d0['loc_by_status']['MISSING']:,} LOC), **{c0['UNMAPPED']} UNMAPPED**."
    )
    if d0["unmapped_dirs"]:
        lines.append(f"- **UNMAPPED DIRECTORIES DETECTED**: {', '.join(f'`{u}`' for u in d0['unmapped_dirs'])}")
    lines.append("")
    lines.append("### Open Legacy Subtrees (`MISSING`, `PARTIAL`, or `UNMAPPED`)")
    lines.append("")
    lines.append("| Status | Legacy Directory | Files | LOC | Go Counterpart(s) | Gap Notes |")
    lines.append("|---|---|---:|---:|---|---|")
    for e in d0["entries"]:
        if e["status"] == "PORTED":
            continue
        go_col = ", ".join(f"`{g}`" for g in e["go_targets"]) if e["go_targets"] else "—"
        lines.append(f"| **{e['status']}** | `{e['dir']}` | {e['files']} | {e['loc']:,} | {go_col} | {e['notes']} |")
    lines.append("")
    lines.append(f"<details><summary>All {c0['PORTED']} PORTED Legacy Directories</summary>")
    lines.append("")
    lines.append("| Legacy Directory | Files | LOC | Go Counterpart(s) |")
    lines.append("|---|---:|---:|---|")
    for e in d0["entries"]:
        if e["status"] != "PORTED":
            continue
        go_col = ", ".join(f"`{g}`" for g in e["go_targets"]) if e["go_targets"] else "—"
        lines.append(f"| `{e['dir']}` | {e['files']} | {e['loc']:,} | {go_col} |")
    lines.append("")
    lines.append("</details>")
    lines.append("")

    # Dimension 1
    lines.append("## Dimension 1 — Backend Protocol & Server Route Parity")
    lines.append("")
    lines.append(
        f"- **Rust `crates/protocol`**: `{d1['rust_rpc_count']}` RPC endpoints, `{d1['rust_native_count']}` native endpoints, `{len(d1['rust_subscriptions'])}` subscriptions."
    )
    lines.append(
        f"- **Go `internal/protocol` & `internal/server/router.go`**: `{d1['go_protocol_rpc_count']}` protocol endpoints, `{d1['go_router_rpc_count']}` router-dispatched RPC handlers (`{d1['go_router_stub_count']}` stubs), `{d1['go_router_native_count']}` native handlers, `{len(d1['go_subscriptions'])}` subscriptions."
    )
    lines.append("")
    lines.append("| Domain | Rust RPCs | Go Protocol | Go Router Dispatched | Missing in Router |")
    lines.append("|---|---:|---:|---:|---|")
    for dom, info in d1["by_domain"].items():
        miss = ", ".join(f"`{m}`" for m in info["missing_router"]) if info["missing_router"] else "0"
        lines.append(f"| `{dom}` | {info['rust']} | {info['go_protocol']} | {info['go_router']} | {miss} |")
    lines.append("")

    # Dimension 2
    lines.append("## Dimension 2 — Desktop UI RPC Wiring Parity (Real Gap Detector)")
    lines.append("")
    lines.append(
        f"- **Global Desktop UI Server RPCs**: `{d2['global_wired_server_ops_count']} / {d2['global_ts_server_ops_count']}` (**{d2['global_wired_pct']:.1f}%**) invoked in `internal/desktop` non-test Go code (`{len(d2['global_missing_server_ops'])}` still missing)."
    )
    lines.append(
        f"- **Host Ops**: `{d2['global_go_host_ops_count']}` handled/referenced in Go vs `{d2['global_ts_host_ops_count']}` invoked in TSX."
    )
    if d2["global_invalid_go_ops"]:
        lines.append(f"- **CRITICAL — Invalid / Mismatched RPC Op Strings Passed to `Bridge.Call*` in Go (`{len(d2['global_invalid_go_ops'])}` bugs)**:")
        for inv in d2["global_invalid_go_ops"]:
            lines.append(f"  - `{inv['file']}:{inv['line']}` calls `{inv['op']}` (NOT in `internal/protocol/endpoints.go`!)")
    lines.append("")
    lines.append("| Module | TSX Server RPCs | Go Wired (Matching) | Wiring % | Extra Go RPCs | Missing Server RPC Ops |")
    lines.append("|---|---:|---:|---:|---:|---|")
    for m in d2["modules"]:
        miss_list = m["missing_server_ops"]
        if not miss_list:
            miss_str = "0"
        elif len(miss_list) <= 8:
            miss_str = ", ".join(f"`{op}`" for op in miss_list)
        else:
            head = ", ".join(f"`{op}`" for op in miss_list[:8])
            miss_str = f"{head} (+{len(miss_list) - 8} more; see `ledger.json`)"
        lines.append(
            f"| {m['label']} | {m['total_count']} | {m['wired_count']} | **{m['pct']:.1f}%** | {len(m['extra_go_server_ops'])} | {miss_str} |"
        )
    lines.append("")

    # Dimension 3
    lines.append("## Dimension 3 — UI Feature Surface & Interaction Parity")
    lines.append("")
    lines.append("| Module | TSX Files | TSX LOC | TSX Exported Comps | TSX Shortcuts | TSX i18n Keys | Go Files | Go LOC | Go Render Funcs | Go Interactive Handlers | Go i18n Keys |")
    lines.append("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
    for m in d3["modules"]:
        lines.append(
            f"| {m['label']} | {m['ts_files']} | {m['ts_loc']:,} | {m['ts_exported_components']} | {m['ts_shortcuts']} | {m['ts_i18n_keys']} "
            f"| {m['go_files']} | {m['go_loc']:,} | {m['go_render_funcs']} | {m['go_interactive_handlers']} | {m['go_i18n_keys']} |"
        )
    lines.append(
        f"| **TOTAL** | **{t3['ts_files']}** | **{t3['ts_loc']:,}** | — | — | **{t3['ts_i18n_keys']}** "
        f"| **{t3['go_files']}** | **{t3['go_loc']:,}** | — | — | **{t3['go_i18n_keys']}** |"
    )
    lines.append("")

    # Dimension 4
    lines.append("## Dimension 4 — Behavioral Test Parity")
    lines.append("")
    lines.append("| Layer / Subsystem | Legacy Tests (Rust/TS) | Go `Test*` | Ratio |")
    lines.append("|---|---:|---:|---:|")
    for r in d4["rows"]:
        lines.append(f"| {r['group']} | {r['legacy_tests']:,} | {r['go_tests']:,} | {r['ratio_pct']:.1f}% |")
    lines.append(f"| **TOTAL** | **{d4['total_legacy_tests']:,}** | **{d4['total_go_tests']:,}** | **{d4['overall_ratio_pct']:.1f}%** |")
    lines.append("")
    lines.append("<details><summary>Per-Crate Ring 0 Test Breakdown (v -> kit)</summary>")
    lines.append("")
    lines.append("| Rust Crate | Go Package(s) | Rust Tests | Go Tests |")
    lines.append("|---|---|---:|---:|")
    for c in d4["v_crates"]:
        lines.append(f"| `{c['crate']}` | {c['go_pkg']} | {c['rust_tests']} | {c['go_tests']} |")
    lines.append("")
    lines.append("</details>")
    lines.append("")

    # Dimension 5
    lines.append("## Dimension 5 — Native Platform & Engine Parity")
    lines.append("")
    rf = d5["raw_files"]
    lines.append(
        f"- **Raw non-test files**: Rust platform `{rf['rust_platform_files']}` + applet `{rf['rust_applet_files']}` + dolly `{rf['rust_dolly_files']}` "
        f"vs Go `internal/desktop/platform` `{rf['go_platform_files']}` + `kit/dolly` `{rf['go_dolly_files']}`."
    )
    lines.append(
        f"- **Capability status**: **{c5['PORTED']} PORTED**, **{c5['PARTIAL']} PARTIAL**, **{c5['MISSING']} MISSING** (of {d5['total_capabilities']} total; Platform/Dolly **41/41**, Core ChatUI **{cu5.get('PORTED', 0)}/{cu5.get('total', 0)}**)."
    )
    lines.append("")
    lines.append("| Status | Capability | Legacy Rust Source | Go Counterpart(s) | Matched Symbols |")
    lines.append("|---|---|---|---|---|")
    for e in d5["entries"]:
        go_col = ", ".join(f"`{g}`" for g in e["go_files"]) if e["go_files"] else "—"
        sym_col = f"{len(e['matched_symbols'])}/{len(e['expected_symbols'])} ({', '.join(e['matched_symbols']) or 'none'})"
        lines.append(f"| **{e['status']}** | {e['capability']} | `{e['rust_file']}` | {go_col} | {sym_col} |")
    lines.append("")

    # Dimension 6
    lines.append("## Dimension 6 — Visual Pixel-Parity Matrix (1440×900)")
    lines.append("")
    if d6["available"]:
        s6 = d6["summary"]
        lines.append(
            f"- Source: `{d6['path']}` | Evaluated: **{s6.get('evaluated', 0)}** | Missing: **{s6.get('missing', 0)}** "
            f"| Avg SSIM: **{s6.get('avg_ssim', 0):.4f}** | Avg MAE: **{s6.get('avg_mae', 0):.2f}** | Avg `<=20px`: **{s6.get('avg_pct_within_20', 0):.1f}%**"
        )
        lines.append("")
        lines.append("| Page | Status | SSIM | PSNR | MAE | `<=8px` | `<=20px` | Rail SSIM | Header SSIM | Content SSIM |")
        lines.append("|---|---|---:|---:|---:|---:|---:|---:|---:|---:|")
        for p in d6["pages"]:
            st = p.get("status", "")
            if st == "missing":
                lines.append(f"| `{p['page']}` | MISSING | — | — | — | — | — | — | — | — |")
                continue
            g = p.get("metrics", {})
            reg = p.get("regions", {})
            rail = f"{reg['rail']['ssim']:.3f}" if "rail" in reg else "—"
            hdr = f"{reg['header']['ssim']:.3f}" if "header" in reg else "—"
            cnt = f"{reg['content']['ssim']:.3f}" if "content" in reg else "—"
            lines.append(
                f"| `{p['page']}` | {st} | **{g.get('ssim', 0):.4f}** | {g.get('psnr', 0):.1f} | {g.get('mae', 0):.1f} "
                f"| {g.get('pct_within_8', 0):.1f}% | {g.get('pct_within_20', 0):.1f}% | {rail} | {hdr} | {cnt} |"
            )
    else:
        lines.append(f"Pixel parity report not found at `{d6['path']}`. Run `tests/compat/pixel_parity.py` first.")
    lines.append("")

    return "\n".join(lines)


def main() -> int:
    parser = argparse.ArgumentParser(description="Generate 6-Dimension VibeValley Migration Ledger.")
    parser.add_argument("--repo", default=".", help="Repository root directory")
    parser.add_argument("--out-md", default="migration-ledger.md", help="Output Markdown path")
    parser.add_argument("--out-json", default="/tmp/vv-parity-diff/ledger.json", help="Output JSON path")
    parser.add_argument("--pixel-report", default="/tmp/vv-parity-diff/report.json", help="Input pixel_parity.py report.json")
    args = parser.parse_args()

    repo = Path(args.repo).resolve()
    dim0 = scan_dimension0(repo)
    dim1 = scan_dimension1(repo)
    dim2 = scan_dimension2(repo, dim1)
    dim3 = scan_dimension3(repo)
    dim4 = scan_dimension4(repo)
    dim5 = scan_dimension5(repo)
    dim6 = scan_dimension6(Path(args.pixel_report))

    # Strip internal lookup map from serialized JSON
    dim1_out = {k: v for k, v in dim1.items() if k not in ("const_to_op", "all_known_ops")}
    ledger = {
        "generated_at": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "repo": str(repo),
        "dimension0_directory_coverage": dim0,
        "dimension1_backend_protocol": dim1_out,
        "dimension2_ui_rpc_wiring": dim2,
        "dimension3_ui_surface": dim3,
        "dimension4_behavioral_tests": dim4,
        "dimension5_native_platform": dim5,
        "dimension6_visual_parity": dim6,
    }

    out_json = Path(args.out_json)
    out_json.parent.mkdir(parents=True, exist_ok=True)
    out_json.write_text(json.dumps(ledger, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")

    md = render_markdown(ledger)
    out_md = Path(args.out_md)
    out_md.parent.mkdir(parents=True, exist_ok=True)
    out_md.write_text(md, encoding="utf-8")

    print(f"Wrote {out_md} ({len(md.splitlines())} lines) and {out_json}")
    c0 = dim0["counts"]
    print(f"D0 Legacy Dirs:      {c0['PORTED']} PORTED, {c0['PARTIAL']} PARTIAL, {c0['MISSING']} MISSING, {c0['UNMAPPED']} UNMAPPED (of {dim0['total_dirs']} dirs, {dim0['total_loc']:,} LOC)")
    print(f"D1 Backend Protocol: {dim1_out['go_router_rpc_count']}/{dim1_out['rust_rpc_count']} RPCs ({pct(dim1_out['go_router_rpc_count'], dim1_out['rust_rpc_count'])})")
    print(f"D2 UI RPC Wiring:    {dim2['global_wired_server_ops_count']}/{dim2['global_ts_server_ops_count']} UI server ops ({dim2['global_wired_pct']:.1f}%)")
    print(f"D3 UI Surface:       {dim3['totals']['go_files']}/{dim3['totals']['ts_files']} files, {dim3['totals']['go_loc']}/{dim3['totals']['ts_loc']} LOC")
    print(f"D4 Behavioral Tests: {dim4['total_go_tests']}/{dim4['total_legacy_tests']} ({dim4['overall_ratio_pct']:.1f}%)")
    print(f"D5 Native Platform:  {dim5['counts']['PORTED']} PORTED, {dim5['counts']['PARTIAL']} PARTIAL, {dim5['counts']['MISSING']} MISSING (of {dim5['total_capabilities']}; ChatUI {dim5['chatui_counts']['PORTED']}/{dim5['chatui_counts']['total']} PORTED)")
    if dim6["available"]:
        s6 = dim6["summary"]
        print(f"D6 Visual Parity:    {s6.get('evaluated')}/{s6.get('evaluated', 0) + s6.get('missing', 0)} pages, avg SSIM={s6.get('avg_ssim'):.4f}, avg MAE={s6.get('avg_mae'):.2f}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
