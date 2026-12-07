#!/usr/bin/env python3
"""Pixel-level visual parity harness comparing Rust/GPUI VDP baselines vs Go/MyGo screenshots.

Computes exact quantitative metrics (SSIM, PSNR, MAE, tolerance percentages,
regional breakdowns for rail/header/content, top-5 hotspot bounding boxes) and
renders 3-panel side-by-side + red-diff-heatmap composites into --out-dir.
"""

from __future__ import annotations

import argparse
import json
import math
import sys
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import numpy as np
from PIL import Image, ImageDraw


@dataclass(frozen=True)
class PageSpec:
    name: str
    baseline: str
    candidate: str
    fallback_candidate: str | None = None
    is_island: bool = False
    optional: bool = False


DEFAULT_PAGES: tuple[PageSpec, ...] = (
    PageSpec("dashboard", "dashboard-light.png", "dashboard.png", fallback_candidate="inbox.png"),
    PageSpec("channels", "chat-channel-light.png", "channels.png"),
    PageSpec("board", "issues-board-light.png", "board.png"),
    PageSpec("projects", "workspace-light.png", "projects.png", fallback_candidate="sessions.png"),
    PageSpec("video", "video-light.png", "video.png", fallback_candidate="media.png"),
    PageSpec("notes", "note-doc-light.png", "notes.png"),
    PageSpec("farm", "farm-light.png", "farm.png"),
    PageSpec("runtimes", "runtimes-light.png", "runtimes.png"),
    PageSpec("agents", "agents-light.png", "agents.png"),
    PageSpec("settings", "settings-general-light.png", "settings.png"),
    PageSpec("island-closed", "island/closed.png", "island/closed.png", is_island=True),
    PageSpec("island-open", "island/open.png", "island/open.png", is_island=True),
    # 4 Dark Mode live baselines
    PageSpec("board-dark", "issues-board-dark.png", "board-dark.png"),
    PageSpec("channels-dark", "chat-channel-dark.png", "channels-dark.png"),
    PageSpec("notes-dark", "note-doc-dark.png", "notes-dark.png"),
    PageSpec("settings-dark", "settings-general-dark.png", "settings-dark.png"),
    # 5 Sub-View live baselines
    PageSpec("note-base", "note-base-light.png", "note-base.png"),
    PageSpec("note-whiteboard", "note-whiteboard-light.png", "note-whiteboard.png"),
    PageSpec("note-media", "note-media-light.png", "note-media.png"),
    PageSpec("library", "library-light.png", "library.png"),
    PageSpec("settings-providers", "settings-providers-light.png", "settings-providers.png"),
)


def box_blur_2d(img: np.ndarray, radius: int) -> np.ndarray:
    """Fast separable 2D box filter using cumulative sums (zero external deps beyond numpy)."""
    if radius <= 0 or img.shape[0] < 2 or img.shape[1] < 2:
        return img.astype(np.float64, copy=False)
    r = min(radius, (img.shape[0] - 1) // 2, (img.shape[1] - 1) // 2)
    if r <= 0:
        return img.astype(np.float64, copy=False)
    k = 2 * r + 1

    # Horizontal pass with edge replication padding.
    padded_h = np.pad(img, ((0, 0), (r, r)), mode="edge")
    cs_h = np.cumsum(np.pad(padded_h, ((0, 0), (1, 0)), mode="constant"), axis=1)
    blur_h = (cs_h[:, k:] - cs_h[:, :-k]) / float(k)

    # Vertical pass with edge replication padding.
    padded_v = np.pad(blur_h, ((r, r), (0, 0)), mode="edge")
    cs_v = np.cumsum(np.pad(padded_v, ((1, 0), (0, 0)), mode="constant"), axis=0)
    return (cs_v[k:, :] - cs_v[:-k, :]) / float(k)


def to_luma(rgb: np.ndarray) -> np.ndarray:
    return 0.299 * rgb[..., 0] + 0.587 * rgb[..., 1] + 0.114 * rgb[..., 2]


def compute_ssim(a_rgb: np.ndarray, b_rgb: np.ndarray, radius: int = 4) -> float:
    """Windowed luminance SSIM (Wang et al. 2004, C1=(0.01*255)^2, C2=(0.03*255)^2)."""
    x = to_luma(a_rgb.astype(np.float64))
    y = to_luma(b_rgb.astype(np.float64))
    c1 = (0.01 * 255.0) ** 2
    c2 = (0.03 * 255.0) ** 2

    mu_x = box_blur_2d(x, radius)
    mu_y = box_blur_2d(y, radius)
    mu_x2 = mu_x * mu_x
    mu_y2 = mu_y * mu_y
    mu_xy = mu_x * mu_y

    sigma_x2 = np.maximum(box_blur_2d(x * x, radius) - mu_x2, 0.0)
    sigma_y2 = np.maximum(box_blur_2d(y * y, radius) - mu_y2, 0.0)
    sigma_xy = box_blur_2d(x * y, radius) - mu_xy

    num = (2.0 * mu_xy + c1) * (2.0 * sigma_xy + c2)
    den = (mu_x2 + mu_y2 + c1) * (sigma_x2 + sigma_y2 + c2)
    ssim_map = num / np.where(den == 0.0, 1.0, den)
    return float(np.mean(ssim_map))


def compute_metrics(a_rgb: np.ndarray, b_rgb: np.ndarray) -> dict[str, float]:
    diff = np.abs(a_rgb.astype(np.float64) - b_rgb.astype(np.float64))
    mae = float(np.mean(diff))
    mse = float(np.mean(diff * diff))
    psnr = 99.99 if mse <= 1e-12 else float(10.0 * math.log10((255.0 * 255.0) / mse))
    max_ch = np.max(diff, axis=2)
    pct_8 = float(np.mean(max_ch <= 8.0) * 100.0)
    pct_20 = float(np.mean(max_ch <= 20.0) * 100.0)
    ssim = compute_ssim(a_rgb, b_rgb)
    return {
        "ssim": round(ssim, 4),
        "psnr": round(psnr, 2),
        "mae": round(mae, 2),
        "pct_within_8": round(pct_8, 2),
        "pct_within_20": round(pct_20, 2),
    }


def compute_regions(a_rgb: np.ndarray, b_rgb: np.ndarray, is_island: bool) -> dict[str, dict[str, float]]:
    if is_island:
        return {}
    h, w, _ = a_rgb.shape
    rail_w = min(76, w)
    header_h = min(44, h)
    regions: dict[str, tuple[slice, slice]] = {
        "rail": (slice(0, h), slice(0, rail_w)),
        "header": (slice(0, header_h), slice(rail_w, w)),
        "content": (slice(header_h, h), slice(rail_w, w)),
    }
    out: dict[str, dict[str, float]] = {}
    for name, (ys, xs) in regions.items():
        sub_a = a_rgb[ys, xs]
        sub_b = b_rgb[ys, xs]
        if sub_a.size == 0:
            continue
        m = compute_metrics(sub_a, sub_b)
        out[name] = {
            "ssim": m["ssim"],
            "mae": m["mae"],
            "pct_within_20": m["pct_within_20"],
        }
    return out


def compute_hotspots(a_rgb: np.ndarray, b_rgb: np.ndarray, is_island: bool, top_k: int = 5) -> list[dict[str, Any]]:
    h, w, _ = a_rgb.shape
    cols, rows = (4, 2) if is_island else (8, 5)
    cell_w = max(1, w // cols)
    cell_h = max(1, h // rows)
    diff = np.abs(a_rgb.astype(np.float64) - b_rgb.astype(np.float64))
    max_ch = np.max(diff, axis=2)

    cells: list[dict[str, Any]] = []
    for r in range(rows):
        y0 = r * cell_h
        y1 = h if r == rows - 1 else (r + 1) * cell_h
        for c in range(cols):
            x0 = c * cell_w
            x1 = w if c == cols - 1 else (c + 1) * cell_w
            sub_diff = diff[y0:y1, x0:x1]
            sub_max = max_ch[y0:y1, x0:x1]
            cells.append(
                {
                    "x": int(x0),
                    "y": int(y0),
                    "w": int(x1 - x0),
                    "h": int(y1 - y0),
                    "mae": round(float(np.mean(sub_diff)), 2),
                    "pct_diff_gt_20": round(float(np.mean(sub_max > 20.0) * 100.0), 2),
                }
            )
    cells.sort(key=lambda item: item["mae"], reverse=True)
    return cells[:top_k]


def normalize_pair(
    base_img: Image.Image, cand_img: Image.Image, target_w: int, target_h: int, is_island: bool
) -> tuple[Image.Image, Image.Image, tuple[int, int], bool]:
    """Normalize pair to matching logical pixels (handles 2x Retina baselines cleanly)."""
    bw, bh = base_img.size
    cw, ch = cand_img.size
    if is_island:
        # Retina Swift snapshots are 2x logical pixels (e.g. 848x76 -> 424x38).
        norm_w = bw // 2 if (bw >= cw * 1.75 and bw % 2 == 0) else bw
        norm_h = bh // 2 if (bh >= ch * 1.75 and bh % 2 == 0) else bh
        norm_w = max(norm_w, 1)
        norm_h = max(norm_h, 1)
    else:
        norm_w, norm_h = target_w, target_h

    exact_logical = (
        (bw == norm_w and bh == norm_h) or (bw == norm_w * 2 and bh == norm_h * 2)
    ) and ((cw == norm_w and ch == norm_h) or (cw == norm_w * 2 and ch == norm_h * 2))

    b_norm = base_img.convert("RGB")
    c_norm = cand_img.convert("RGB")
    if b_norm.size != (norm_w, norm_h):
        b_norm = b_norm.resize((norm_w, norm_h), Image.Resampling.LANCZOS)
    if c_norm.size != (norm_w, norm_h):
        c_norm = c_norm.resize((norm_w, norm_h), Image.Resampling.LANCZOS)
    return b_norm, c_norm, (norm_w, norm_h), exact_logical


def build_heatmap_image(
    a_rgb: np.ndarray, b_rgb: np.ndarray, hotspots: list[dict[str, Any]]
) -> Image.Image:
    """Create an amplified red diff heatmap over dimmed candidate grayscale + top-5 hotspot boxes."""
    diff_mag = np.max(np.abs(a_rgb.astype(np.float64) - b_rgb.astype(np.float64)), axis=2)
    amp = np.clip(diff_mag * 4.0, 0.0, 255.0)
    gray = to_luma(b_rgb.astype(np.float64)) * 0.25

    heat = np.zeros_like(a_rgb, dtype=np.uint8)
    heat[..., 0] = np.clip(gray + amp, 0.0, 255.0).astype(np.uint8)
    heat[..., 1] = np.clip(gray + np.maximum(amp - 140.0, 0.0) * 0.55, 0.0, 255.0).astype(np.uint8)
    heat[..., 2] = np.clip(gray * 0.8, 0.0, 255.0).astype(np.uint8)

    img = Image.fromarray(heat, mode="RGB")
    draw = ImageDraw.Draw(img)
    for idx, hs in enumerate(hotspots, start=1):
        x0, y0 = hs["x"], hs["y"]
        x1, y1 = x0 + hs["w"] - 1, y0 + hs["h"] - 1
        color = (255, 224, 64) if idx == 1 else (255, 130, 64)
        draw.rectangle([x0, y0, x1, y1], outline=color, width=2)
        label = f"#{idx} MAE={hs['mae']}"
        draw.rectangle([x0 + 2, y0 + 2, x0 + 2 + len(label) * 6 + 6, y0 + 16], fill=(20, 20, 20))
        draw.text((x0 + 5, y0 + 4), label, fill=color)
    return img


def render_composite(
    page_name: str,
    b_img: Image.Image,
    c_img: Image.Image,
    heat_img: Image.Image,
    metrics: dict[str, float],
    note: str,
    out_path: Path,
) -> None:
    w, h = b_img.size
    header_h = 34
    gap = 6
    comp = Image.new("RGB", (w * 3 + gap * 2, h + header_h), (24, 24, 22))
    comp.paste(b_img, (0, header_h))
    comp.paste(c_img, (w + gap, header_h))
    comp.paste(heat_img, (w * 2 + gap * 2, header_h))

    draw = ImageDraw.Draw(comp)
    summary = (
        f"{page_name} | SSIM={metrics['ssim']:.4f} PSNR={metrics['psnr']:.2f}dB "
        f"MAE={metrics['mae']:.2f} <=8:{metrics['pct_within_8']:.1f}% <=20:{metrics['pct_within_20']:.1f}%"
    )
    if note:
        summary += f" [{note}]"
    draw.text((10, 10), f"LEFT: Rust/GPUI VDP Baseline ({w}x{h})", fill=(235, 232, 224))
    draw.text((w + gap + 10, 10), f"CENTER: Go/MyGo Candidate ({summary})", fill=(176, 224, 130))
    draw.text((w * 2 + gap * 2 + 10, 10), "RIGHT: 4x Red Diff Heatmap + Top-5 Hotspots", fill=(255, 160, 120))
    out_path.parent.mkdir(parents=True, exist_ok=True)
    comp.save(out_path)


def format_markdown(report: dict[str, Any]) -> str:
    lines = [
        "# Pixel Parity Scorecard (Rust/GPUI VDP vs Go/MyGo)",
        "",
        f"- Baseline dir: `{report['baseline_dir']}`",
        f"- Candidate dir: `{report['candidate_dir']}`",
        f"- Target logical dimensions: `{report['target_size']}`",
        f"- Pages evaluated: `{report['summary']['evaluated']}` | Missing: `{report['summary']['missing']}` | "
        f"Avg SSIM: **`{report['summary']['avg_ssim']:.4f}`** | Avg MAE: **`{report['summary']['avg_mae']:.2f}`** | "
        f"Avg <=20px: **`{report['summary']['avg_pct_within_20']:.1f}%`**",
        "",
        "| Page | Status | Base -> Cand Size | SSIM | PSNR | MAE | <=8% | <=20% | Rail SSIM | Header SSIM | Content SSIM | Top Hotspot |",
        "| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |",
    ]
    for row in report["pages"]:
        if row["status"] == "missing":
            lines.append(
                f"| `{row['page']}` | MISSING (`{row['candidate_expected']}`) | {row.get('baseline_size', '-')} -> - | - | - | - | - | - | - | - | - | - |"
            )
            continue
        m = row["metrics"]
        reg = row.get("regions", {})
        rail_s = f"{reg['rail']['ssim']:.3f}" if "rail" in reg else "-"
        hdr_s = f"{reg['header']['ssim']:.3f}" if "header" in reg else "-"
        cnt_s = f"{reg['content']['ssim']:.3f}" if "content" in reg else "-"
        hs = row["hotspots"][0] if row.get("hotspots") else None
        hs_str = f"({hs['x']},{hs['y']} {hs['w']}x{hs['h']}) MAE {hs['mae']}" if hs else "-"
        status = row["status"]
        if row.get("used_fallback"):
            status = f"FALLBACK(`{row['candidate_rel']}`)"
        elif not row.get("exact_logical_size_match"):
            status = "RESIZED"
        lines.append(
            f"| `{row['page']}` | {status} | {row['baseline_size']} -> {row['candidate_size']} | "
            f"{m['ssim']:.4f} | {m['psnr']:.1f} | {m['mae']:.1f} | {m['pct_within_8']:.1f}% | {m['pct_within_20']:.1f}% | "
            f"{rail_s} | {hdr_s} | {cnt_s} | {hs_str} |"
        )
    lines.append("")
    return "\n".join(lines)


def main() -> int:
    parser = argparse.ArgumentParser(description="Compare Rust VDP baseline screenshots vs Go/MyGo candidate screenshots.")
    parser.add_argument("--baseline-dir", default="/tmp/vv-vdp-baseline")
    parser.add_argument("--candidate-dir", default="/tmp/vv-accept-shots")
    parser.add_argument("--out-dir", default="/tmp/vv-parity-diff")
    parser.add_argument("--width", type=int, default=1440)
    parser.add_argument("--height", type=int, default=900)
    parser.add_argument("--pages", default="", help="Optional comma-separated subset of page names.")
    parser.add_argument("--min-ssim", type=float, default=0.0, help="Optional minimum average SSIM gate.")
    args = parser.parse_args()

    base_dir = Path(args.baseline_dir)
    cand_dir = Path(args.candidate_dir)
    out_dir = Path(args.out_dir)
    out_dir.mkdir(parents=True, exist_ok=True)

    wanted = {p.strip() for p in args.pages.split(",") if p.strip()}
    results: list[dict[str, Any]] = []

    for spec in DEFAULT_PAGES:
        if wanted and spec.name not in wanted:
            continue
        base_path = base_dir / spec.baseline
        cand_path = cand_dir / spec.candidate
        used_fallback = False
        cand_rel = spec.candidate

        if not base_path.exists():
            if spec.optional:
                continue
            results.append(
                {
                    "page": spec.name,
                    "status": "missing",
                    "reason": f"baseline missing: {base_path}",
                    "candidate_expected": spec.candidate,
                }
            )
            continue

        if not cand_path.exists():
            if spec.fallback_candidate and (cand_dir / spec.fallback_candidate).exists():
                cand_path = cand_dir / spec.fallback_candidate
                cand_rel = spec.fallback_candidate
                used_fallback = True
            elif spec.optional:
                continue
            else:
                with Image.open(base_path) as bi:
                    bsize = f"{bi.size[0]}x{bi.size[1]}"
                results.append(
                    {
                        "page": spec.name,
                        "status": "missing",
                        "baseline_rel": spec.baseline,
                        "baseline_size": bsize,
                        "candidate_expected": spec.candidate,
                    }
                )
                continue

        with Image.open(base_path) as b_raw, Image.open(cand_path) as c_raw:
            b_orig_size = f"{b_raw.size[0]}x{b_raw.size[1]}"
            c_orig_size = f"{c_raw.size[0]}x{c_raw.size[1]}"
            b_norm, c_norm, norm_size, exact_size = normalize_pair(
                b_raw, c_raw, args.width, args.height, spec.is_island
            )

        a_rgb = np.asarray(b_norm, dtype=np.uint8)
        b_rgb = np.asarray(c_norm, dtype=np.uint8)
        metrics = compute_metrics(a_rgb, b_rgb)
        regions = compute_regions(a_rgb, b_rgb, spec.is_island)
        hotspots = compute_hotspots(a_rgb, b_rgb, spec.is_island)
        heat_img = build_heatmap_image(a_rgb, b_rgb, hotspots)

        note = f"fallback:{cand_rel}" if used_fallback else ("" if exact_size else f"resized:{c_orig_size}")
        comp_path = out_dir / f"{spec.name}-compare.png"
        render_composite(spec.name, b_norm, c_norm, heat_img, metrics, note, comp_path)

        results.append(
            {
                "page": spec.name,
                "status": "ok",
                "baseline_rel": spec.baseline,
                "candidate_rel": cand_rel,
                "used_fallback": used_fallback,
                "baseline_size": b_orig_size,
                "candidate_size": c_orig_size,
                "normalized_size": f"{norm_size[0]}x{norm_size[1]}",
                "exact_logical_size_match": exact_size,
                "metrics": metrics,
                "regions": regions,
                "hotspots": hotspots,
                "compare_png": str(comp_path),
            }
        )

    evaluated = [r for r in results if r["status"] == "ok"]
    missing = [r for r in results if r["status"] == "missing"]
    avg_ssim = float(np.mean([r["metrics"]["ssim"] for r in evaluated])) if evaluated else 0.0
    avg_mae = float(np.mean([r["metrics"]["mae"] for r in evaluated])) if evaluated else 0.0
    avg_pct20 = float(np.mean([r["metrics"]["pct_within_20"] for r in evaluated])) if evaluated else 0.0

    report = {
        "baseline_dir": str(base_dir),
        "candidate_dir": str(cand_dir),
        "out_dir": str(out_dir),
        "target_size": f"{args.width}x{args.height}",
        "summary": {
            "evaluated": len(evaluated),
            "missing": len(missing),
            "avg_ssim": round(avg_ssim, 4),
            "avg_mae": round(avg_mae, 2),
            "avg_pct_within_20": round(avg_pct20, 2),
        },
        "pages": results,
    }

    (out_dir / "report.json").write_text(json.dumps(report, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    md = format_markdown(report)
    (out_dir / "report.md").write_text(md, encoding="utf-8")
    print(md)

    if args.min_ssim > 0.0 and avg_ssim < args.min_ssim:
        print(f"FAIL: avg_ssim {avg_ssim:.4f} < min_ssim {args.min_ssim:.4f}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
