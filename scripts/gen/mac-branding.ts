import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, relative, resolve } from "node:path";
import { parseArgs } from "node:util";

const ROOT = resolve(import.meta.dirname, "../..");
const ASSETS_REPO = process.env.VIBEVALLEY_ASSETS_REPO ? resolve(process.env.VIBEVALLEY_ASSETS_REPO) : resolve(ROOT, "..", "vibevalley-assets");
const DEFAULT_RAW_DIR = join(ASSETS_REPO, "dist", "brand");
const DEFAULT_OUT_DIR = join(ROOT, "apps", "mac", "resources");

const FAVICON_SIZES: readonly number[] = [32, 64, 256];

const ICON_SIZE = 1024;
const FALLBACK_SQUIRCLE_SIZE = 824;
const FALLBACK_SQUIRCLE_OFFSET = (ICON_SIZE - FALLBACK_SQUIRCLE_SIZE) / 2;

const ICONSET_SIZES: readonly { readonly filename: string; readonly dim: number }[] = [
  { filename: "icon_16x16.png", dim: 16 },
  { filename: "icon_16x16@2x.png", dim: 32 },
  { filename: "icon_32x32.png", dim: 32 },
  { filename: "icon_32x32@2x.png", dim: 64 },
  { filename: "icon_128x128.png", dim: 128 },
  { filename: "icon_128x128@2x.png", dim: 256 },
  { filename: "icon_256x256.png", dim: 256 },
  { filename: "icon_256x256@2x.png", dim: 512 },
  { filename: "icon_512x512.png", dim: 512 },
  { filename: "icon_512x512@2x.png", dim: 1024 },
];

type Rgb = readonly [number, number, number];
type Rgba = readonly [number, number, number, number];

interface ChannelBadge {
  readonly channel: string;
  readonly icnsName: string;
  readonly label?: string;
  readonly fillTop: Rgb;
  readonly fillBottom: Rgb;
  readonly border: Rgb;
  readonly highlight: Rgba;
  readonly textColor: Rgb;
  readonly width: number;
}

const CHANNELS: readonly ChannelBadge[] = [
  {
    channel: "release",
    icnsName: "icon.icns",
    fillTop: [0, 0, 0],
    fillBottom: [0, 0, 0],
    border: [0, 0, 0],
    highlight: [0, 0, 0, 0],
    textColor: [0, 0, 0],
    width: 0,
  },
  {
    channel: "alpha",
    icnsName: "icon-alpha.icns",
    label: "ALPHA",
    fillTop: [236, 179, 71],
    fillBottom: [215, 152, 42],
    border: [78, 59, 41],
    highlight: [255, 248, 224, 155],
    textColor: [56, 39, 24],
    width: 326,
  },
  {
    channel: "beta",
    icnsName: "icon-beta.icns",
    label: "BETA",
    fillTop: [106, 171, 180],
    fillBottom: [80, 144, 153],
    border: [78, 59, 41],
    highlight: [228, 247, 249, 140],
    textColor: [250, 244, 230],
    width: 284,
  },
  {
    channel: "dev",
    icnsName: "icon-dev.icns",
    label: "DEV",
    fillTop: [128, 173, 81],
    fillBottom: [100, 143, 56],
    border: [78, 59, 41],
    highlight: [228, 245, 202, 140],
    textColor: [250, 244, 230],
    width: 248,
  },
];

const SWIFT_RENDERER = String.raw`
import AppKit
import CoreGraphics
import CoreImage
import CoreText
import Foundation
import ImageIO
import UniformTypeIdentifiers

struct ChannelSpec: Decodable {
    let channel: String
    let label: String?
    let fillTop: [Double]
    let fillBottom: [Double]
    let border: [Double]
    let highlight: [Double]
    let textColor: [Double]
    let width: Double
    let fullBleedOut: String
    let fallbackOut: String
}

struct RenderPlan: Decodable {
    let rawIcon: String
    let iconSize: Int
    let squircleSize: Int
    let squircleOffset: Int
    let channels: [ChannelSpec]
}

func color(_ rgb: [Double], alpha: Double? = nil) -> CGColor {
    let a = alpha ?? (rgb.count > 3 ? rgb[3] / 255.0 : 1.0)
    return CGColor(srgbRed: rgb[0] / 255.0, green: rgb[1] / 255.0, blue: rgb[2] / 255.0, alpha: a)
}

func makeContext(width: Int, height: Int) -> CGContext {
    let cs = CGColorSpace(name: CGColorSpace.sRGB)!
    let ctx = CGContext(
        data: nil,
        width: width,
        height: height,
        bitsPerComponent: 8,
        bytesPerRow: width * 4,
        space: cs,
        bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
    )!
    ctx.interpolationQuality = .high
    return ctx
}

func loadImage(_ path: String) -> CGImage {
    let url = URL(fileURLWithPath: path)
    guard let src = CGImageSourceCreateWithURL(url as CFURL, nil),
          let img = CGImageSourceCreateImageAtIndex(src, 0, nil) else {
        fputs("Failed to load image: \(path)\n", stderr)
        exit(1)
    }
    return img
}

func writePng(_ image: CGImage, to path: String, opaqueRgb: Bool = false) {
    let finalImage: CGImage
    if opaqueRgb {
        let cs = CGColorSpace(name: CGColorSpace.sRGB)!
        let ctx = CGContext(
            data: nil,
            width: image.width,
            height: image.height,
            bitsPerComponent: 8,
            bytesPerRow: image.width * 4,
            space: cs,
            bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue
        )!
        ctx.draw(image, in: CGRect(x: 0, y: 0, width: image.width, height: image.height))
        finalImage = ctx.makeImage()!
    } else {
        finalImage = image
    }

    let url = URL(fileURLWithPath: path)
    guard let dest = CGImageDestinationCreateWithURL(url as CFURL, UTType.png.identifier as CFString, 1, nil) else {
        fputs("Failed to create PNG destination: \(path)\n", stderr)
        exit(1)
    }
    CGImageDestinationAddImage(dest, finalImage, nil)
    if !CGImageDestinationFinalize(dest) {
        fputs("Failed to finalize PNG: \(path)\n", stderr)
        exit(1)
    }
}

func resize(_ image: CGImage, width: Int, height: Int) -> CGImage {
    let ctx = makeContext(width: width, height: height)
    ctx.draw(image, in: CGRect(x: 0, y: 0, width: width, height: height))
    return ctx.makeImage()!
}

func gaussianBlur(_ image: CGImage, radius: Double) -> CGImage {
    let ciInput = CIImage(cgImage: image)
    let filter = CIFilter(name: "CIGaussianBlur")!
    filter.setValue(ciInput, forKey: kCIInputImageKey)
    filter.setValue(radius, forKey: kCIInputRadiusKey)
    let ciContext = CIContext(options: [.workingColorSpace: CGColorSpace(name: CGColorSpace.sRGB)!])
    let extent = CGRect(x: 0, y: 0, width: image.width, height: image.height)
    return ciContext.createCGImage(filter.outputImage!, from: extent)!
}

func drawRoundedRectPath(_ ctx: CGContext, rect: CGRect, radius: Double) {
    let path = CGPath(roundedRect: rect, cornerWidth: radius, cornerHeight: radius, transform: nil)
    ctx.addPath(path)
}

func badgeFont(sizePx: Double) -> CTFont {
    let candidates: [(String, String?)] = [
        ("/System/Library/Fonts/SFNSRounded.ttf", "Heavy"),
        ("/System/Library/Fonts/SFCompactRounded.ttf", "Heavy"),
        ("/System/Library/Fonts/SFNS.ttf", "Bold"),
        ("/System/Library/Fonts/Helvetica.ttc", nil),
    ]
    for (path, _) in candidates {
        if FileManager.default.fileExists(atPath: path) {
            let url = URL(fileURLWithPath: path) as CFURL
            if let descs = CTFontManagerCreateFontDescriptorsFromURL(url) as? [CTFontDescriptor],
               let first = descs.first {
                let base = CTFontCreateWithFontDescriptor(first, sizePx, nil)
                if let bold = CTFontCreateCopyWithSymbolicTraits(base, sizePx, nil, .boldTrait, .boldTrait) {
                    return bold
                }
                return base
            }
        }
    }
    return CTFontCreateWithName("Helvetica-Bold" as CFString, sizePx, nil)
}

func applyChannelBadge(baseIcon: CGImage, spec: ChannelSpec, iconSize: Int) -> CGImage {
    guard let label = spec.label else {
        return baseIcon
    }
    let ss = 2.0
    let w = Int(Double(iconSize) * ss)
    let h = Int(Double(iconSize) * ss)

    let pillH = 122.0 * ss
    let pillW = spec.width * ss
    let x2 = 946.0 * ss
    let y2Top = 922.0 * ss
    let x1 = x2 - pillW
    // CoreGraphics origin is bottom-left.
    let cgY = Double(h) - y2Top
    let pillRect = CGRect(x: x1, y: cgY, width: pillW, height: pillH)
    // Papertrails folded cardstock tab radius (soft tactile corners matching mount slots)
    let radius = 34.0 * ss
    let borderW = 5.5 * ss

    // Warm sepia drop shadow layer (#5B432B).
    let shadowCtx = makeContext(width: w, height: h)
    shadowCtx.setFillColor(CGColor(srgbRed: 91.0 / 255.0, green: 67.0 / 255.0, blue: 43.0 / 255.0, alpha: 118.0 / 255.0))
    drawRoundedRectPath(shadowCtx, rect: CGRect(x: x1 + 2.0 * ss, y: cgY - 8.0 * ss, width: pillW, height: pillH), radius: radius)
    shadowCtx.fillPath()
    let blurredShadow = gaussianBlur(shadowCtx.makeImage()!, radius: 12.0 * ss)

    let canvas = makeContext(width: w, height: h)
    canvas.draw(blurredShadow, in: CGRect(x: 0, y: 0, width: w, height: h))

    // Gradient fill inside pill.
    canvas.saveGState()
    drawRoundedRectPath(canvas, rect: pillRect, radius: radius)
    canvas.clip()
    let cs = CGColorSpace(name: CGColorSpace.sRGB)!
    let gradient = CGGradient(
        colorsSpace: cs,
        colors: [color(spec.fillTop), color(spec.fillBottom)] as CFArray,
        locations: [0.0, 1.0]
    )!
    canvas.drawLinearGradient(
        gradient,
        start: CGPoint(x: x1, y: cgY + pillH),
        end: CGPoint(x: x1, y: cgY),
        options: []
    )
    canvas.restoreGState()

    // Subtle top inner highlight arc.
    let hiCtx = makeContext(width: Int(pillW), height: Int(pillH))
    let inset = borderW + 2.0 * ss
    hiCtx.setStrokeColor(color(spec.highlight))
    hiCtx.setLineWidth(2.0 * ss)
    drawRoundedRectPath(
        hiCtx,
        rect: CGRect(x: inset, y: inset, width: pillW - 2 * inset, height: pillH - 2 * inset),
        radius: max(1.0, radius - inset)
    )
    hiCtx.strokePath()
    if let hiImg = hiCtx.makeImage() {
        let maskedCtx = makeContext(width: Int(pillW), height: Int(pillH))
        let fadeGrad = CGGradient(
            colorsSpace: cs,
            colors: [
                CGColor(srgbRed: 1, green: 1, blue: 1, alpha: 1),
                CGColor(srgbRed: 1, green: 1, blue: 1, alpha: 0),
            ] as CFArray,
            locations: [0.0, 0.55]
        )!
        maskedCtx.drawLinearGradient(
            fadeGrad,
            start: CGPoint(x: 0, y: pillH),
            end: CGPoint(x: 0, y: 0),
            options: [.drawsAfterEndLocation]
        )
        if let maskImg = maskedCtx.makeImage() {
            let finalHi = makeContext(width: Int(pillW), height: Int(pillH))
            let bounds = CGRect(x: 0, y: 0, width: pillW, height: pillH)
            finalHi.clip(to: bounds, mask: maskImg)
            finalHi.draw(hiImg, in: bounds)
            if let composedHi = finalHi.makeImage() {
                canvas.draw(composedHi, in: pillRect)
            }
        }
    }

    // Dark outline.
    canvas.setStrokeColor(color(spec.border))
    canvas.setLineWidth(borderW)
    drawRoundedRectPath(
        canvas,
        rect: pillRect.insetBy(dx: borderW / 2.0, dy: borderW / 2.0),
        radius: max(1.0, radius - borderW / 2.0)
    )
    canvas.strokePath()

    // Bold tracked text centered optically inside the pill.
    let font = badgeFont(sizePx: 65.0 * ss)
    let attrs: [NSAttributedString.Key: Any] = [
        .font: font,
        .foregroundColor: NSColor(cgColor: color(spec.textColor))!,
        .kern: 2.5 * ss,
    ]
    let attrStr = NSAttributedString(string: label, attributes: attrs)
    let line = CTLineCreateWithAttributedString(attrStr)
    let bounds = CTLineGetBoundsWithOptions(line, .useOpticalBounds)
    let textW = bounds.width
    let textH = bounds.height
    let centerX = x1 + pillW / 2.0
    let centerY = cgY + pillH / 2.0 + 1.0 * ss
    let drawX = centerX - textW / 2.0 - bounds.origin.x
    let drawY = centerY - textH / 2.0 - bounds.origin.y
    canvas.textPosition = CGPoint(x: drawX, y: drawY)
    CTLineDraw(line, canvas)

    let badge1x = resize(canvas.makeImage()!, width: iconSize, height: iconSize)
    let outCtx = makeContext(width: iconSize, height: iconSize)
    let fullRect = CGRect(x: 0, y: 0, width: iconSize, height: iconSize)
    outCtx.draw(baseIcon, in: fullRect)
    outCtx.draw(badge1x, in: fullRect)
    return outCtx.makeImage()!
}

func makeSquircleMask(size: Int, supersample: Int = 2, exponent: Double = 5.0) -> CGImage {
    let n = size * supersample
    let half = Double(n - 1) / 2.0
    let halfLen = (n + 1) / 2
    let invHalf = 1.0 / half
    var pows = [Double](repeating: 0.0, count: halfLen)
    for i in 0..<halfLen {
        pows[i] = pow(abs((Double(i) - half) * invHalf), exponent)
    }
    var bytes = [UInt8](repeating: 0, count: n * n * 4)
    for y in 0..<halfLen {
        let py = pows[y]
        let yMir = n - 1 - y
        for x in 0..<halfLen {
            let d = py + pows[x]
            let val: UInt8
            if d <= 0.992 {
                val = 255
            } else if d >= 1.008 {
                val = 0
            } else {
                val = UInt8(max(0, min(255, Int((255.0 * (1.008 - d) / 0.016).rounded()))))
            }
            if val > 0 {
                let xMir = n - 1 - x
                for (px, pyCoord) in [(x, y), (xMir, y), (x, yMir), (xMir, yMir)] {
                    let idx = (pyCoord * n + px) * 4
                    bytes[idx] = val
                    bytes[idx + 1] = val
                    bytes[idx + 2] = val
                    bytes[idx + 3] = val
                }
            }
        }
    }
    let cs = CGColorSpace(name: CGColorSpace.sRGB)!
    let ctx = CGContext(
        data: &bytes,
        width: n,
        height: n,
        bitsPerComponent: 8,
        bytesPerRow: n * 4,
        space: cs,
        bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
    )!
    return resize(ctx.makeImage()!, width: size, height: size)
}

func renderFallbackSquircle(fullBleed: CGImage, squircleMask: CGImage, iconSize: Int, sqSize: Int, offset: Int) -> CGImage {
    let inner = resize(fullBleed, width: sqSize, height: sqSize)
    let maskedCtx = makeContext(width: sqSize, height: sqSize)
    let innerRect = CGRect(x: 0, y: 0, width: sqSize, height: sqSize)
    maskedCtx.clip(to: innerRect, mask: squircleMask)
    maskedCtx.draw(inner, in: innerRect)
    let masked = maskedCtx.makeImage()!

    // Dock drop shadow.
    let shadowCtx = makeContext(width: iconSize, height: iconSize)
    let cgShadowY = Double(iconSize - offset - sqSize - 12)
    let shadowRect = CGRect(x: Double(offset), y: cgShadowY, width: Double(sqSize), height: Double(sqSize))
    shadowCtx.saveGState()
    shadowCtx.clip(to: shadowRect, mask: squircleMask)
    shadowCtx.setFillColor(CGColor(srgbRed: 18.0 / 255.0, green: 12.0 / 255.0, blue: 6.0 / 255.0, alpha: 0.28))
    shadowCtx.fill(shadowRect)
    shadowCtx.restoreGState()
    let blurredShadow = gaussianBlur(shadowCtx.makeImage()!, radius: 22.0)

    let outCtx = makeContext(width: iconSize, height: iconSize)
    outCtx.draw(blurredShadow, in: CGRect(x: 0, y: 0, width: iconSize, height: iconSize))
    outCtx.draw(masked, in: CGRect(x: offset, y: iconSize - offset - sqSize, width: sqSize, height: sqSize))
    return outCtx.makeImage()!
}

let planData = try Data(contentsOf: URL(fileURLWithPath: CommandLine.arguments[1]))
let plan = try JSONDecoder().decode(RenderPlan.self, from: planData)
let baseIcon = resize(loadImage(plan.rawIcon), width: plan.iconSize, height: plan.iconSize)
let squircleMask = makeSquircleMask(size: plan.squircleSize)

for spec in plan.channels {
    let fullBleed = applyChannelBadge(baseIcon: baseIcon, spec: spec, iconSize: plan.iconSize)
    writePng(fullBleed, to: spec.fullBleedOut, opaqueRgb: true)
    let fallback = renderFallbackSquircle(
        fullBleed: fullBleed,
        squircleMask: squircleMask,
        iconSize: plan.iconSize,
        sqSize: plan.squircleSize,
        offset: plan.squircleOffset
    )
    writePng(fallback, to: spec.fallbackOut)
}

`;

function buildIcns(fallbackPng: string, dest: string): void {
  const work = mkdtempSync(join(tmpdir(), "vv-iconset-"));
  const iconset = join(work, "AppIcon.iconset");
  try {
    mkdirSync(iconset);
    for (const slot of ICONSET_SIZES) {
      execFileSync("sips", ["-z", String(slot.dim), String(slot.dim), fallbackPng, "--out", join(iconset, slot.filename)], {
        stdio: ["ignore", "ignore", "pipe"],
      });
    }
    execFileSync("/usr/bin/iconutil", ["-c", "icns", iconset, "-o", dest], { stdio: ["ignore", "ignore", "pipe"] });
  } finally {
    rmSync(work, { recursive: true, force: true });
  }
}

function buildFavicons(fallbackPng: string, iconsDir: string): void {
  mkdirSync(iconsDir, { recursive: true });
  for (const dim of FAVICON_SIZES) {
    const dest = join(iconsDir, `app-${dim}.png`);
    execFileSync("sips", ["-z", String(dim), String(dim), fallbackPng, "--out", dest], {
      stdio: ["ignore", "ignore", "pipe"],
    });
    console.log(`Generated ${relative(ROOT, dest)} (${dim}x${dim})`);
  }
}

export function generateMacBranding(rawDir = DEFAULT_RAW_DIR, outDir = DEFAULT_OUT_DIR, iconsOutDir?: string): number {
  const rawIcon = join(rawDir, "app-icon.png");
  if (!existsSync(rawIcon)) {
    console.error(`Missing raw asset: ${rawIcon}. Run vibevalley-assets/scripts/pack_all.sh or ./design/sync-assets.sh --build first.`);
    return 1;
  }

  mkdirSync(outDir, { recursive: true });
  const work = mkdtempSync(join(tmpdir(), "vv-branding-"));
  try {
    const swiftPath = join(work, "render.swift");
    const planPath = join(work, "plan.json");
    writeFileSync(swiftPath, SWIFT_RENDERER);

    const channels = CHANNELS.map((spec) => ({
      channel: spec.channel,
      label: spec.label ?? null,
      fillTop: spec.fillTop,
      fillBottom: spec.fillBottom,
      border: spec.border,
      highlight: spec.highlight,
      textColor: spec.textColor,
      width: spec.width,
      fullBleedOut: join(outDir, `appicon-${spec.channel}.png`),
      fallbackOut: join(work, `fallback-${spec.channel}.png`),
    }));

    writeFileSync(
      planPath,
      JSON.stringify({
        rawIcon,
        iconSize: ICON_SIZE,
        squircleSize: FALLBACK_SQUIRCLE_SIZE,
        squircleOffset: FALLBACK_SQUIRCLE_OFFSET,
        channels,
      }),
    );

    execFileSync("swift", [swiftPath, planPath], { stdio: ["ignore", "inherit", "inherit"] });

    for (const spec of CHANNELS) {
      const pngPath = join(outDir, `appicon-${spec.channel}.png`);
      const fallbackPng = join(work, `fallback-${spec.channel}.png`);
      const icnsPath = join(outDir, spec.icnsName);
      buildIcns(fallbackPng, icnsPath);
      console.log(`Generated ${relative(ROOT, pngPath)} and ${relative(ROOT, icnsPath)}`);
    }
    if (iconsOutDir) {
      buildFavicons(join(work, "fallback-release.png"), iconsOutDir);
    }

    return 0;
  } finally {
    rmSync(work, { recursive: true, force: true });
  }
}

if (import.meta.main) {
  const { values } = parseArgs({
    options: {
      "raw-dir": { type: "string" },
      "out-dir": { type: "string" },
      "icons-dir": { type: "string" },
    },
  });
  const outDir = values["out-dir"] ?? DEFAULT_OUT_DIR;
  process.exitCode = generateMacBranding(values["raw-dir"] ?? DEFAULT_RAW_DIR, outDir, values["icons-dir"]);
}
