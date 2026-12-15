package design

import (
	"math"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
)

// EngineLogoResolver maps a runtime/engine identifier (e.g. "claude", "codex", "antigravity")
// to raw PNG bytes embedded in package assets.
type EngineLogoResolver func(runtime string) []byte

// ProviderLogoResolver maps a model provider identifier (e.g. "anthropic", "openai", "deepseek")
// to raw PNG bytes embedded in package assets.
type ProviderLogoResolver func(providerID string) ([]byte, bool)

var (
	engineLogoResolverMu   sync.RWMutex
	engineLogoResolver     EngineLogoResolver
	engineLogoBitmapPool   sync.Map // key string -> *myui.Bitmap (nil stored as emptyBitmapSentinel)
	providerLogoResolverMu sync.RWMutex
	providerLogoResolver   ProviderLogoResolver
	providerLogoBitmapPool sync.Map // key string -> *myui.Bitmap (nil stored as emptyBitmapSentinel)
)

// SetProviderLogoResolver installs a global model-provider logo resolver used by ProviderLogo
// and clears any previously cached bitmaps.
func SetProviderLogoResolver(fn ProviderLogoResolver) {
	providerLogoResolverMu.Lock()
	providerLogoResolver = fn
	providerLogoResolverMu.Unlock()
	providerLogoBitmapPool.Range(func(k, _ any) bool {
		providerLogoBitmapPool.Delete(k)
		return true
	})
}

func resolveProviderLogoBitmap(providerID string) *myui.Bitmap {
	providerLogoResolverMu.RLock()
	fn := providerLogoResolver
	providerLogoResolverMu.RUnlock()
	if fn == nil {
		return nil
	}
	key := strings.ToLower(strings.TrimSpace(providerID))
	if key == "" {
		return nil
	}
	if cached, ok := providerLogoBitmapPool.Load(key); ok {
		bmp, _ := cached.(*myui.Bitmap)
		if bmp == emptyBitmapSentinel {
			return nil
		}
		return bmp
	}
	raw, ok := fn(key)
	if !ok || len(raw) == 0 {
		providerLogoBitmapPool.Store(key, emptyBitmapSentinel)
		return nil
	}
	bmp, err := myui.DecodeBitmapScaled(raw, 96)
	if err != nil || bmp == nil {
		providerLogoBitmapPool.Store(key, emptyBitmapSentinel)
		return nil
	}
	providerLogoBitmapPool.Store(key, bmp)
	return bmp
}

// ProviderLogo renders the embedded Papertrails cardstock brand emblem for an AI model provider
// (Anthropic, OpenAI, Gemini, DeepSeek, Grok, Kimi, Qwen, MiniMax, Zhipu, Doubao, OpenRouter,
// SiliconFlow, MOSS, Custom), falling back cleanly to a geometric brand mark when unconfigured.
func ProviderLogo(providerID string, size float32, p Palette) myui.Element {
	if size <= 0 {
		size = 20
	}
	id := strings.ToLower(strings.TrimSpace(providerID))
	rad := max(float32(4), size*0.24)
	if bmp := resolveProviderLogoBitmap(id); bmp != nil {
		return myui.Box().
			Label("provider-logo-"+id).
			Style(
				style.Width(size),
				style.Height(size),
				style.NoShrink(true),
			).Draw(func(pt *myui.Painter, r myui.Rect) {
			pt.Clip(r, rad, func() {
				pt.Image(bmp, r, myui.Contain)
			})
			pt.Border(r, p.Line, 0.8, rad)
		})
	}
	return fallbackProviderEmblem(id, size, rad, p)
}

func fallbackProviderEmblem(id string, size, rad float32, p Palette) myui.Element {
	return myui.Box().
		Label("provider-logo-"+id).
		Style(
			style.Width(size),
			style.Height(size),
			style.NoShrink(true),
		).Draw(func(pt *myui.Painter, r myui.Rect) {
		cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
		u := min(r.W, r.H) * 0.34
		accent := p.Muted
		switch {
		case strings.Contains(id, "anthropic") || strings.Contains(id, "claude"):
			accent = style.RGB(0xd9, 0x77, 0x4f)
		case strings.Contains(id, "openai"):
			accent = style.RGB(0x10, 0xa3, 0x7f)
		case strings.Contains(id, "deepseek"):
			accent = style.RGB(0x3b, 0x82, 0xf6)
		case strings.Contains(id, "gemini") || strings.Contains(id, "google"):
			accent = style.RGB(0x42, 0x85, 0xf4)
		case strings.Contains(id, "moss"):
			accent = p.Leaf
		case strings.Contains(id, "qwen") || strings.Contains(id, "zhipu"):
			accent = style.RGB(0x63, 0x66, 0xf1)
		case strings.Contains(id, "minimax") || strings.Contains(id, "doubao"):
			accent = style.RGB(0xec, 0x48, 0x99)
		}
		pt.Fill(r, accent.Alpha(0.14), rad)
		pt.Border(r, accent.Alpha(0.35), 0.9, rad)
		var mark myui.Path
		mark.Circle(cx, cy, u)
		pt.StrokePath(&mark, max(1.3, size*0.09), accent)
	})
}

// SetEngineLogoResolver installs a global engine logo resolver used by EngineLogo
// and clears any previously cached bitmaps.
func SetEngineLogoResolver(fn EngineLogoResolver) {
	engineLogoResolverMu.Lock()
	engineLogoResolver = fn
	engineLogoResolverMu.Unlock()
	engineLogoBitmapPool.Range(func(k, _ any) bool {
		engineLogoBitmapPool.Delete(k)
		return true
	})
}

func resolveEngineLogoBitmap(runtime string) *myui.Bitmap {
	engineLogoResolverMu.RLock()
	fn := engineLogoResolver
	engineLogoResolverMu.RUnlock()
	if fn == nil {
		return nil
	}
	key := strings.ToLower(strings.TrimSpace(runtime))
	if key == "" {
		key = "antigravity"
	}
	if cached, ok := engineLogoBitmapPool.Load(key); ok {
		bmp, _ := cached.(*myui.Bitmap)
		if bmp == emptyBitmapSentinel {
			return nil
		}
		return bmp
	}
	raw := fn(key)
	if len(raw) == 0 {
		engineLogoBitmapPool.Store(key, emptyBitmapSentinel)
		return nil
	}
	bmp, err := myui.DecodeBitmapScaled(raw, 96)
	if err != nil || bmp == nil {
		engineLogoBitmapPool.Store(key, emptyBitmapSentinel)
		return nil
	}
	engineLogoBitmapPool.Store(key, bmp)
	return bmp
}

// EngineLogo renders the Papertrails cardstock runtime emblem PNG when available
// (Claude Code, Codex, opencode, Antigravity, Cursor, Kimi, Grok, Vivian, etc.),
// falling back cleanly to a crisp geometric brand mark.
func EngineLogo(runtime string, size float32, p Palette) myui.Element {
	if size <= 0 {
		size = 16
	}
	id := strings.ToLower(strings.TrimSpace(runtime))
	if bmp := resolveEngineLogoBitmap(id); bmp != nil {
		rad := max(float32(3), size*0.22)
		return myui.Box().Style(
			style.Width(size),
			style.Height(size),
			style.NoShrink(true),
		).Draw(func(pt *myui.Painter, r myui.Rect) {
			pt.Clip(r, rad, func() {
				pt.Image(bmp, r, myui.Contain)
			})
		})
	}
	return fallbackEngineEmblem(id, size, p)
}

func fallbackEngineEmblem(id string, size float32, p Palette) myui.Element {
	return myui.Box().Style(
		style.Width(size),
		style.Height(size),
		style.NoShrink(true),
	).Draw(func(pt *myui.Painter, r myui.Rect) {
		cx := r.X + r.W*0.5
		cy := r.Y + r.H*0.5
		rad := min(r.W, r.H) * 0.42
		tileRad := min(r.W, r.H) * 0.22
		pt.Fill(r, p.Side, tileRad)
		pt.Border(r, p.Line, 0.9, tileRad)

		switch {
		case strings.Contains(id, "claude"):
			coral := style.RGB(0xd9, 0x77, 0x4f)
			for i := range 8 {
				ang := float64(i) * math.Pi / 4.0
				var ray myui.Path
				ray.MoveTo(cx, cy)
				ray.LineTo(cx+rad*float32(math.Cos(ang)), cy+rad*float32(math.Sin(ang)))
				pt.StrokePath(&ray, max(1.2, size*0.09), coral)
			}
		case strings.Contains(id, "codex"):
			blue := style.RGB(0x5b, 0x7c, 0xf2)
			var ring myui.Path
			ring.Circle(cx, cy, rad*0.78)
			pt.StrokePath(&ring, max(1.4, size*0.11), blue)
			var dot myui.Path
			dot.Circle(cx, cy, rad*0.30)
			pt.FillPath(&dot, blue.Alpha(0.7))
		case strings.Contains(id, "opencode"):
			u := rad * 0.68
			pt.Border(myui.Rect{X: cx - u, Y: cy - u, W: u * 2, H: u * 2}, p.Ink, max(1.3, size*0.1), 2)
			pt.Fill(myui.Rect{X: cx - u*0.45, Y: cy - u*0.45, W: u * 0.9, H: u * 0.9}, p.Muted.Alpha(0.35), 1)
		case strings.Contains(id, "vivian"):
			olive := style.RGB(0x55, 0x78, 0x34)
			var disc myui.Path
			disc.Circle(cx, cy, rad*0.82)
			pt.FillPath(&disc, olive.Alpha(0.22))
			var vPath myui.Path
			vPath.MoveTo(cx-rad*0.48, cy-rad*0.35)
			vPath.LineTo(cx, cy+rad*0.45)
			vPath.LineTo(cx+rad*0.48, cy-rad*0.35)
			pt.StrokePath(&vPath, max(1.4, size*0.11), olive)
		case strings.Contains(id, "grok"):
			var ring myui.Path
			ring.Circle(cx, cy, rad*0.72)
			pt.StrokePath(&ring, max(1.3, size*0.1), p.Ink)
			var slash myui.Path
			slash.MoveTo(cx-rad*0.65, cy+rad*0.65)
			slash.LineTo(cx+rad*0.65, cy-rad*0.65)
			pt.StrokePath(&slash, max(1.4, size*0.1), p.Ink)
		case strings.Contains(id, "kimi"):
			var kPath myui.Path
			kPath.MoveTo(cx-rad*0.4, cy-rad*0.55)
			kPath.LineTo(cx-rad*0.4, cy+rad*0.55)
			kPath.MoveTo(cx+rad*0.42, cy-rad*0.52)
			kPath.LineTo(cx-rad*0.32, cy)
			kPath.LineTo(cx+rad*0.45, cy+rad*0.52)
			pt.StrokePath(&kPath, max(1.4, size*0.11), p.Ink)
		case id == "" || id == "agy" || strings.Contains(id, "antigravity"):
			var aPath myui.Path
			aPath.MoveTo(cx-rad*0.52, cy+rad*0.52)
			aPath.LineTo(cx, cy-rad*0.58)
			aPath.LineTo(cx+rad*0.52, cy+rad*0.52)
			pt.StrokePath(&aPath, max(1.5, size*0.11), style.RGB(0x42, 0x85, 0xf4))
		case id == "dsh" || strings.Contains(id, "deepseek"):
			ocean := style.RGB(0x25, 0x63, 0xeb)
			var arc myui.Path
			arc.Circle(cx, cy, rad*0.74)
			pt.StrokePath(&arc, max(1.4, size*0.11), ocean)
			var fin myui.Path
			fin.MoveTo(cx-rad*0.36, cy+rad*0.18)
			fin.LineTo(cx+rad*0.08, cy-rad*0.34)
			fin.LineTo(cx+rad*0.38, cy+rad*0.18)
			pt.StrokePath(&fin, max(1.3, size*0.10), ocean)
		case id == "pi" || id == "pi-agent" || id == "pi-coding-agent" || id == "pi-durable":
			terra := style.RGB(0xc4, 0x5a, 0x47)
			var piPath myui.Path
			piPath.MoveTo(cx-rad*0.56, cy-rad*0.36)
			piPath.LineTo(cx+rad*0.56, cy-rad*0.36)
			piPath.MoveTo(cx-rad*0.26, cy-rad*0.36)
			piPath.LineTo(cx-rad*0.26, cy+rad*0.50)
			piPath.MoveTo(cx+rad*0.26, cy-rad*0.36)
			piPath.LineTo(cx+rad*0.26, cy+rad*0.50)
			pt.StrokePath(&piPath, max(1.4, size*0.11), terra)
		case strings.Contains(id, "minimax"):
			cyan := style.RGB(0x00, 0xa8, 0xff)
			var mPath myui.Path
			mPath.MoveTo(cx-rad*0.56, cy+rad*0.44)
			mPath.LineTo(cx-rad*0.32, cy-rad*0.42)
			mPath.LineTo(cx, cy+rad*0.18)
			mPath.LineTo(cx+rad*0.32, cy-rad*0.42)
			mPath.LineTo(cx+rad*0.56, cy+rad*0.44)
			pt.StrokePath(&mPath, max(1.4, size*0.11), cyan)
		case strings.Contains(id, "qwen"):
			indigo := style.RGB(0x63, 0x66, 0xf1)
			var hex myui.Path
			for i := range 6 {
				ang := float64(i)*math.Pi/3.0 - math.Pi/6.0
				px, py := cx+rad*0.74*float32(math.Cos(ang)), cy+rad*0.74*float32(math.Sin(ang))
				if i == 0 {
					hex.MoveTo(px, py)
				} else {
					hex.LineTo(px, py)
				}
			}
			hex.Close()
			pt.StrokePath(&hex, max(1.3, size*0.10), indigo)
		case strings.Contains(id, "qoder"):
			var qRing myui.Path
			qRing.Circle(cx, cy-rad*0.06, rad*0.64)
			pt.StrokePath(&qRing, max(1.3, size*0.10), p.Ink)
			var tail myui.Path
			tail.MoveTo(cx+rad*0.18, cy+rad*0.22)
			tail.LineTo(cx+rad*0.58, cy+rad*0.60)
			pt.StrokePath(&tail, max(1.4, size*0.11), p.Accent)
		case strings.Contains(id, "codebuddy"):
			emerald := style.RGB(0x10, 0xb9, 0x81)
			var cb myui.Path
			cb.MoveTo(cx-rad*0.20, cy-rad*0.50)
			cb.LineTo(cx-rad*0.58, cy)
			cb.LineTo(cx-rad*0.20, cy+rad*0.50)
			cb.MoveTo(cx+rad*0.20, cy-rad*0.50)
			cb.LineTo(cx+rad*0.58, cy)
			cb.LineTo(cx+rad*0.20, cy+rad*0.50)
			pt.StrokePath(&cb, max(1.4, size*0.11), emerald)
		default:
			DrawIcon(pt, "runtimes", myui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}, p.Muted)
		}
	})
}
