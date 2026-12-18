package design

import (
	"hash/fnv"
	"hash/maphash"
	"math"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/pkg/cache"
)

// AvatarResolver maps an agent/user (name, role) pair to raw PNG/JPEG portrait bytes
// (for example, VibeValley's hand-drawn Papertrails portraits embedded in package assets).
type AvatarResolver func(name, role string) []byte

const (
	avatarBitmapPoolCap  = 64
	avatarLookupIndexCap = 128
)

var (
	avatarResolverMu sync.RWMutex
	avatarResolver   AvatarResolver
	avatarHashSeed   = maphash.MakeSeed()
	avatarCacheMu    sync.Mutex
	avatarBitmapPool = cache.NewLRU[uint64, *myui.Bitmap](avatarBitmapPoolCap)
	avatarStemToHash = cache.NewLRU[string, uint64](avatarLookupIndexCap)
)

var emptyBitmapSentinel = new(myui.Bitmap)

// SetAvatarResolver installs a global portrait resolver used by AgentAvatar and clears
// any previously cached bitmaps. Pass nil to revert to procedural Papertrails portraits.
func SetAvatarResolver(fn AvatarResolver) {
	avatarResolverMu.Lock()
	avatarResolver = fn
	avatarResolverMu.Unlock()

	avatarCacheMu.Lock()
	avatarBitmapPool.Clear()
	avatarStemToHash.Clear()
	avatarCacheMu.Unlock()
}

func canonicalAvatarStem(name, role string) string {
	norm := func(s string) string {
		clean := strings.ToLower(strings.TrimSpace(s))
		if clean == "" {
			return ""
		}
		if strings.Contains(clean, "/") || strings.HasSuffix(clean, ".png") || strings.HasSuffix(clean, ".jpg") || strings.HasSuffix(clean, ".jpeg") {
			clean = path.Base(clean)
			clean = strings.TrimSuffix(clean, path.Ext(clean))
			clean = strings.TrimSuffix(clean, "-2x")
			clean = strings.TrimSuffix(clean, "-1x")
		}
		return clean
	}
	return norm(name) + "|" + norm(role)
}

func hashAvatarBytes(raw []byte) uint64 {
	h := maphash.Bytes(avatarHashSeed, raw)
	if h == 0 {
		h = 1 // reserve 0 as negative-lookup sentinel in avatarStemToHash
	}
	return h
}

func resolveAvatarBitmap(name, role string) *myui.Bitmap {
	avatarResolverMu.RLock()
	fn := avatarResolver
	avatarResolverMu.RUnlock()
	if fn == nil {
		return nil
	}
	stemKey := canonicalAvatarStem(name, role)
	avatarCacheMu.Lock()
	if contentHash, ok := avatarStemToHash.Get(stemKey); ok {
		if contentHash == 0 {
			avatarCacheMu.Unlock()
			return nil
		}
		if bmp, hit := avatarBitmapPool.Get(contentHash); hit {
			avatarCacheMu.Unlock()
			return bmp
		}
	}
	avatarCacheMu.Unlock()

	raw := fn(name, role)
	if len(raw) == 0 {
		avatarCacheMu.Lock()
		avatarStemToHash.Insert(stemKey, 0)
		avatarCacheMu.Unlock()
		return nil
	}
	contentHash := hashAvatarBytes(raw)
	avatarCacheMu.Lock()
	if bmp, hit := avatarBitmapPool.Get(contentHash); hit {
		avatarStemToHash.Insert(stemKey, contentHash)
		avatarCacheMu.Unlock()
		return bmp
	}
	avatarCacheMu.Unlock()

	bmp, err := myui.DecodeBitmapScaled(raw, 128)
	if err != nil || bmp == nil {
		avatarCacheMu.Lock()
		avatarStemToHash.Insert(stemKey, 0)
		avatarCacheMu.Unlock()
		return nil
	}
	avatarCacheMu.Lock()
	avatarBitmapPool.Insert(contentHash, bmp)
	avatarStemToHash.Insert(stemKey, contentHash)
	avatarCacheMu.Unlock()
	return bmp
}

func decodeCachedAvatarBytes(pngBytes []byte) *myui.Bitmap {
	if len(pngBytes) == 0 {
		return nil
	}
	contentHash := hashAvatarBytes(pngBytes)
	avatarCacheMu.Lock()
	if bmp, ok := avatarBitmapPool.Get(contentHash); ok {
		avatarCacheMu.Unlock()
		return bmp
	}
	avatarCacheMu.Unlock()

	bmp, err := myui.DecodeBitmapScaled(pngBytes, 128)
	if err != nil || bmp == nil {
		return nil
	}
	avatarCacheMu.Lock()
	avatarBitmapPool.Insert(contentHash, bmp)
	avatarCacheMu.Unlock()
	return bmp
}

type avatarArchetype uint8

const (
	archetypeOwner avatarArchetype = iota
	archetypeBunny
	archetypeFox
	archetypeBear
	archetypeCat
	archetypeShiba
	archetypePanda
	archetypeOwl
)

type avatarColors struct {
	backdrop style.Color
	fur      style.Color
	furDark  style.Color
	muzzle   style.Color
	earInner style.Color
	shirt    style.Color
	hat      style.Color
	cheek    style.Color
	ink      style.Color
}

var archetypePalettes = [8]avatarColors{
	// 0: Owner / Jiangnan farmer (straw hat + fluffy brown hair + olive tunic)
	{
		backdrop: hexRGB(0xe9efe0),
		fur:      hexRGB(0xf5d7ba),
		furDark:  hexRGB(0x6b472b),
		muzzle:   hexRGB(0xfbe5cf),
		earInner: hexRGB(0xe8b498),
		shirt:    hexRGB(0x557834),
		hat:      hexRGB(0xdcb464),
		cheek:    hexRGB(0xea9a8b),
		ink:      hexRGB(0x2c2017),
	},
	// 1: Orchestrator Bunny (cream bunny + pink inner ears + sage collar)
	{
		backdrop: hexRGB(0xf9f1de),
		fur:      hexRGB(0xfffaf0),
		furDark:  hexRGB(0xd9ccb8),
		muzzle:   hexRGB(0xffffff),
		earInner: hexRGB(0xf0b5a8),
		shirt:    hexRGB(0x6e9846),
		hat:      hexRGB(0xe5a93c),
		cheek:    hexRGB(0xf0a69b),
		ink:      hexRGB(0x362a20),
	},
	// 2: Fox Architect (terracotta fox + cream cheeks + slate-blue vest)
	{
		backdrop: hexRGB(0xe1edf7),
		fur:      hexRGB(0xd9743b),
		furDark:  hexRGB(0x9b4820),
		muzzle:   hexRGB(0xfdf5e6),
		earInner: hexRGB(0xf4c89e),
		shirt:    hexRGB(0x3b6e9c),
		hat:      hexRGB(0x4a5d6e),
		cheek:    hexRGB(0xec9e84),
		ink:      hexRGB(0x2a1f18),
	},
	// 3: Bear Ops (cocoa bear + round ears + wheat cap)
	{
		backdrop: hexRGB(0xe4efd9),
		fur:      hexRGB(0x9a6d48),
		furDark:  hexRGB(0x6d4a2d),
		muzzle:   hexRGB(0xeed7bc),
		earInner: hexRGB(0xd5b08e),
		shirt:    hexRGB(0x4f6f30),
		hat:      hexRGB(0xe2aa44),
		cheek:    hexRGB(0xdf9080),
		ink:      hexRGB(0x281c13),
	},
	// 4: Cat Frontend (warm ginger/cream cat + berry collar)
	{
		backdrop: hexRGB(0xf7eae2),
		fur:      hexRGB(0xeba863),
		furDark:  hexRGB(0xc07634),
		muzzle:   hexRGB(0xfff6e8),
		earInner: hexRGB(0xf2b5a4),
		shirt:    hexRGB(0xba5144),
		hat:      hexRGB(0x7c9c56),
		cheek:    hexRGB(0xef9c8c),
		ink:      hexRGB(0x2e2118),
	},
	// 5: Shiba QA (golden shiba + white muzzle + teal scarf)
	{
		backdrop: hexRGB(0xf5eedb),
		fur:      hexRGB(0xdca04c),
		furDark:  hexRGB(0xa67028),
		muzzle:   hexRGB(0xfff9ee),
		earInner: hexRGB(0xeec492),
		shirt:    hexRGB(0x2c7a72),
		hat:      hexRGB(0x526b40),
		cheek:    hexRGB(0xeb9e8e),
		ink:      hexRGB(0x2c2016),
	},
	// 6: Panda HR (warm ivory panda + charcoal ears/patches + olive shirt)
	{
		backdrop: hexRGB(0xe3f1ed),
		fur:      hexRGB(0xfcfaf4),
		furDark:  hexRGB(0x3a3530),
		muzzle:   hexRGB(0xffffff),
		earInner: hexRGB(0x5a534c),
		shirt:    hexRGB(0x5d843c),
		hat:      hexRGB(0x4d7a2a),
		cheek:    hexRGB(0xf0a69b),
		ink:      hexRGB(0x221e1b),
	},
	// 7: Owl / Tanuki Builder (warm taupe owl + glasses + amber vest)
	{
		backdrop: hexRGB(0xede9f5),
		fur:      hexRGB(0xa8927c),
		furDark:  hexRGB(0x6e5b48),
		muzzle:   hexRGB(0xf4eadc),
		earInner: hexRGB(0xd9c3aa),
		shirt:    hexRGB(0xc27b2b),
		hat:      hexRGB(0x67482d),
		cheek:    hexRGB(0xe69f8f),
		ink:      hexRGB(0x2b221a),
	},
}

func resolveArchetype(name, role string) avatarArchetype {
	combined := strings.ToLower(strings.TrimSpace(name + " " + role))
	switch {
	case strings.Contains(combined, "owner"),
		strings.Contains(combined, "user"),
		strings.Contains(combined, "总览"),
		strings.Contains(combined, "farmer"),
		strings.TrimSpace(name) == "你":
		return archetypeOwner
	case strings.Contains(combined, "orchestrator"),
		strings.Contains(combined, "assistant"),
		strings.Contains(combined, "助手"),
		strings.Contains(combined, "bunny"),
		strings.Contains(combined, "o-01"):
		return archetypeBunny
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(strings.TrimSpace(name))))
	_, _ = h.Write([]byte("|"))
	_, _ = h.Write([]byte(strings.ToLower(strings.TrimSpace(role))))
	// Spread workers across the 6 animal archetypes (Fox, Bear, Cat, Shiba, Panda, Owl).
	return avatarArchetype(2 + (h.Sum32() % 6))
}

// AvatarFromBitmap renders a pre-decoded Papertrails portrait *myui.Bitmap clipped
// to rounded cardstock corners with a delicate 1px border.
func AvatarFromBitmap(bmp *myui.Bitmap, size float32, p Palette) myui.Element {
	if size <= 0 {
		size = 24
	}
	borderCol := p.Line
	bg := p.Side
	return myui.Box().Style(
		style.Width(size),
		style.Height(size),
		style.NoShrink(true),
	).Draw(func(pt *myui.Painter, r myui.Rect) {
		rad := DefaultRadii.SM
		if min(r.W, r.H) >= 32 {
			rad = DefaultRadii.MD
		}
		pt.Clip(r, rad, func() {
			pt.Fill(r, bg, rad)
			if bmp != nil {
				pt.Image(bmp, r, myui.Cover)
			}
		})
		pt.Border(r, borderCol, 1, rad)
	})
}

// Avatar renders a Papertrails portrait using explicit pngBytes (decoded once and cached)
// when supplied, or falls back to AgentAvatar (resolver bitmap -> procedural Papertrails art).
func Avatar(name, role string, pngBytes []byte, size float32, p Palette) myui.Element {
	if len(pngBytes) > 0 {
		if bmp := decodeCachedAvatarBytes(pngBytes); bmp != nil {
			return AvatarFromBitmap(bmp, size, p)
		}
	}
	return AgentAvatar(name, role, size, p)
}

// AgentAvatar renders a deterministic Papertrails character portrait with rounded cardstock
// corners at any size (16..64px). If an AvatarResolver is registered (e.g. embedded
// assets/avatars/*.png), it renders the real hand-drawn Papertrails portrait; otherwise
// it falls back to deterministic procedural Papertrails character art.
func AgentAvatar(name, role string, size float32, p Palette) myui.Element {
	if size <= 0 {
		size = 24
	}
	if bmp := resolveAvatarBitmap(name, role); bmp != nil {
		return AvatarFromBitmap(bmp, size, p)
	}
	kind := resolveArchetype(name, role)
	c := archetypePalettes[kind]
	borderCol := p.Line

	return myui.Box().Style(
		style.Width(size),
		style.Height(size),
		style.NoShrink(true),
	).Draw(func(pt *myui.Painter, r myui.Rect) {
		// Soft cardstock rounded square matching Papertrails Face.tsx (rounded-sm/md).
		rad := DefaultRadii.SM
		if min(r.W, r.H) >= 32 {
			rad = DefaultRadii.MD
		}
		pt.Clip(r, rad, func() {
			// Warm cardstock backdrop.
			pt.Fill(r, c.backdrop, rad)

			s := min(r.W, r.H) / 32.0
			ox := r.X + (r.W-32*s)*0.5
			oy := r.Y + (r.H-32*s)*0.5
			rect := func(x, y, w, h float32) myui.Rect {
				return myui.Rect{X: ox + x*s, Y: oy + y*s, W: w * s, H: h * s}
			}

			// Shoulders / tunic.
			pt.Fill(rect(6, 23.5, 20, 10), c.shirt, 6*s)
			// Subtle collar accent.
			pt.Fill(rect(13, 23.5, 6, 3.2), c.muzzle.Alpha(0.85), 1.5*s)

			switch kind {
			case archetypeOwner:
				drawOwnerPortrait(pt, rect, s, c)
			case archetypeBunny:
				drawBunnyPortrait(pt, rect, s, c)
			case archetypePanda:
				drawPandaPortrait(pt, rect, s, c)
			case archetypeOwl:
				drawOwlPortrait(pt, rect, s, c)
			default:
				drawAnimalPortrait(pt, rect, s, kind, c)
			}
		})
		// Delicate cardstock border.
		pt.Border(r, borderCol, 1, rad)
	})
}

func drawOwnerPortrait(pt *myui.Painter, rect func(x, y, w, h float32) myui.Rect, s float32, c avatarColors) {
	// Fluffy brown hair back.
	pt.Fill(rect(7.5, 9, 17, 13.5), c.furDark, 7*s)
	// Warm face.
	pt.Fill(rect(9.5, 11.5, 13, 12), c.fur, 6*s)
	// Hair bangs.
	pt.Fill(rect(9, 9.5, 14, 4.8), c.furDark, 2.4*s)
	// Straw farmer hat brim & crown.
	pt.Fill(rect(5.5, 8.2, 21, 3.2), c.hat, 1.6*s)
	pt.Fill(rect(9.5, 4.5, 13, 4.5), c.hat, 2.2*s)
	pt.Fill(rect(9.5, 7.6, 13, 1.4), c.shirt, 0.7*s)
	// Eyes, rosy cheeks & gentle smile.
	pt.Fill(rect(12.2, 16.0, 2.1, 2.3), c.ink, 1*s)
	pt.Fill(rect(17.7, 16.0, 2.1, 2.3), c.ink, 1*s)
	pt.Fill(rect(10.5, 18.4, 2.4, 1.4), c.cheek.Alpha(0.7), 0.7*s)
	pt.Fill(rect(19.1, 18.4, 2.4, 1.4), c.cheek.Alpha(0.7), 0.7*s)
	pt.Fill(rect(14.7, 19.6, 2.6, 1.1), c.furDark.Alpha(0.75), 0.5*s)
}

func drawBunnyPortrait(pt *myui.Painter, rect func(x, y, w, h float32) myui.Rect, s float32, c avatarColors) {
	// Tall upright bunny ears.
	pt.Fill(rect(9.5, 3.0, 4.5, 11.5), c.fur, 2.2*s)
	pt.Fill(rect(18.0, 3.0, 4.5, 11.5), c.fur, 2.2*s)
	pt.Fill(rect(10.6, 4.6, 2.3, 8.0), c.earInner, 1.1*s)
	pt.Fill(rect(19.1, 4.6, 2.3, 8.0), c.earInner, 1.1*s)
	// Round bunny head.
	pt.Fill(rect(8.0, 11.2, 16.0, 13.0), c.fur, 6.5*s)
	pt.Border(rect(8.0, 11.2, 16.0, 13.0), c.furDark.Alpha(0.5), 0.8*s, 6.5*s)
	// Eyes, pink nose & rosy cheeks.
	pt.Fill(rect(11.6, 16.2, 2.1, 2.3), c.ink, 1*s)
	pt.Fill(rect(18.3, 16.2, 2.1, 2.3), c.ink, 1*s)
	pt.Fill(rect(15.0, 18.2, 2.0, 1.4), c.earInner, 0.7*s)
	pt.Fill(rect(9.8, 18.6, 2.3, 1.4), c.cheek.Alpha(0.65), 0.7*s)
	pt.Fill(rect(19.9, 18.6, 2.3, 1.4), c.cheek.Alpha(0.65), 0.7*s)
}

func drawPandaPortrait(pt *myui.Painter, rect func(x, y, w, h float32) myui.Rect, s float32, c avatarColors) {
	// Round charcoal panda ears.
	pt.Fill(rect(7.5, 7.2, 5.2, 5.2), c.furDark, 2.6*s)
	pt.Fill(rect(19.3, 7.2, 5.2, 5.2), c.furDark, 2.6*s)
	// Ivory head.
	pt.Fill(rect(8.0, 10.2, 16.0, 13.8), c.fur, 6.8*s)
	// Charcoal eye patches + bright inner eyes.
	pt.Fill(rect(10.2, 14.5, 4.4, 4.0), c.furDark, 1.8*s)
	pt.Fill(rect(17.4, 14.5, 4.4, 4.0), c.furDark, 1.8*s)
	pt.Fill(rect(11.8, 15.8, 1.5, 1.5), c.muzzle, 0.75*s)
	pt.Fill(rect(18.7, 15.8, 1.5, 1.5), c.muzzle, 0.75*s)
	// Nose & cheeks.
	pt.Fill(rect(14.8, 18.6, 2.4, 1.5), c.ink, 0.7*s)
	pt.Fill(rect(9.6, 19.2, 2.2, 1.3), c.cheek.Alpha(0.6), 0.6*s)
	pt.Fill(rect(20.2, 19.2, 2.2, 1.3), c.cheek.Alpha(0.6), 0.6*s)
}

func drawOwlPortrait(pt *myui.Painter, rect func(x, y, w, h float32) myui.Rect, s float32, c avatarColors) {
	// Ear tufts.
	pt.Fill(rect(8.2, 7.6, 4.2, 4.8), c.furDark, 1.6*s)
	pt.Fill(rect(19.6, 7.6, 4.2, 4.8), c.furDark, 1.6*s)
	// Round feathered head.
	pt.Fill(rect(8.0, 10.0, 16.0, 14.0), c.fur, 6.8*s)
	// Cream facial disc.
	pt.Fill(rect(9.6, 13.0, 12.8, 9.2), c.muzzle, 4.6*s)
	// Cozy round glasses frames + eyes.
	pt.Border(rect(10.0, 14.2, 5.2, 5.0), c.hat, 1.1*s, 2.5*s)
	pt.Border(rect(16.8, 14.2, 5.2, 5.0), c.hat, 1.1*s, 2.5*s)
	pt.Fill(rect(15.0, 16.2, 2.0, 1.0), c.hat, 0.5*s)
	pt.Fill(rect(11.8, 15.8, 1.8, 2.0), c.ink, 0.9*s)
	pt.Fill(rect(18.4, 15.8, 1.8, 2.0), c.ink, 0.9*s)
	// Tiny beak.
	pt.Fill(rect(14.9, 18.6, 2.2, 2.0), c.shirt, 0.9*s)
}

func drawAnimalPortrait(pt *myui.Painter, rect func(x, y, w, h float32) myui.Rect, s float32, kind avatarArchetype, c avatarColors) {
	// Ears: round for bear, perky pointed for fox/cat/shiba.
	if kind == archetypeBear {
		pt.Fill(rect(7.2, 7.2, 5.5, 5.5), c.fur, 2.7*s)
		pt.Fill(rect(19.3, 7.2, 5.5, 5.5), c.fur, 2.7*s)
		pt.Fill(rect(8.5, 8.5, 2.9, 2.9), c.earInner, 1.4*s)
		pt.Fill(rect(20.6, 8.5, 2.9, 2.9), c.earInner, 1.4*s)
	} else {
		pt.Fill(rect(8.0, 6.4, 5.0, 6.8), c.furDark, 1.8*s)
		pt.Fill(rect(19.0, 6.4, 5.0, 6.8), c.furDark, 1.8*s)
		pt.Fill(rect(9.2, 7.8, 2.6, 4.2), c.earInner, 1.0*s)
		pt.Fill(rect(20.2, 7.8, 2.6, 4.2), c.earInner, 1.0*s)
	}
	// Head.
	pt.Fill(rect(8.0, 10.2, 16.0, 13.8), c.fur, 6.6*s)
	// Cream lower muzzle / cheeks.
	pt.Fill(rect(10.4, 16.8, 11.2, 6.6), c.muzzle, 3.2*s)
	// Cute little cap on Bear.
	if kind == archetypeBear {
		pt.Fill(rect(10.0, 7.4, 12.0, 3.8), c.hat, 1.8*s)
	}
	// Eyes, nose & rosy cheeks.
	pt.Fill(rect(11.6, 15.0, 2.1, 2.3), c.ink, 1*s)
	pt.Fill(rect(18.3, 15.0, 2.1, 2.3), c.ink, 1*s)
	pt.Fill(rect(14.8, 17.8, 2.4, 1.6), c.ink, 0.8*s)
	pt.Fill(rect(9.8, 18.0, 2.2, 1.3), c.cheek.Alpha(0.65), 0.6*s)
	pt.Fill(rect(20.0, 18.0, 2.2, 1.3), c.cheek.Alpha(0.65), 0.6*s)
}

// AgentPill renders a compact Papertrails assignee badge:
// 16px circular AgentAvatar + subtle mono code pill (e.g. "W-01") + display name.
func AgentPill(code, name, role string, p Palette) myui.Element {
	return myui.Row().Style(
		style.MinWidth(0),
		style.Align(style.Center),
		style.Gap(4),
	).Children(func() {
		AgentAvatar(name, role, 18, p)
		if code != "" {
			myui.Box().Style(
				style.NoShrink(true),
				style.PaddingX(4),
				style.PaddingY(1),
				style.Radius(DefaultRadii.XS),
				style.Background(p.TagNeutralBg),
				style.BorderWidth(1),
				style.BorderColor(p.TagNeutralBorder),
			).Children(func() {
				myui.Text(code).Style(
					style.Font(DefaultTypography.Mono),
					style.FontSize(DefaultTypography.Size2XS.Size),
					style.FontWeight(FontWeightRegular),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
			})
		}
		if name != "" {
			myui.Text(name).Style(
				style.MinWidth(0),
				style.Font(DefaultTypography.Sans),
				style.FontSize(DefaultTypography.SizeXS.Size),
				style.FontWeight(FontWeightRegular),
				style.TextColor(p.Muted),
				style.SingleLine(true),
			)
		}
	})
}

// ChannelTileColors returns a deterministic theme-aware (bg, fg) pair from Palette's
// semantic soft/ink tokens for a channel name.
func ChannelTileColors(name string, p Palette) (style.Color, style.Color) {
	trimmed := strings.TrimSpace(name)
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(trimmed)))
	switch h.Sum32() % 5 {
	case 0:
		return p.OkSoft, p.OkInk
	case 1:
		return p.WarnSoft, p.WarnInk
	case 2:
		return p.InfoSoft, p.InfoInk
	case 3:
		return p.BadSoft, p.Berry
	default:
		return p.VioletSoft, p.VioletInk
	}
}

// ChannelTile renders VibeValley's tinted rounded-square channel monogram badge (e.g. "#G", "#B", "#P")
// matching the live Channels sidebar in chat-channel-light.png.
func ChannelTile(name string, size float32, p Palette) myui.Element {
	if size <= 0 {
		size = 30
	}
	trimmed := strings.TrimSpace(name)
	initial := "C"
	if trimmed != "" {
		r := []rune(trimmed)
		initial = strings.ToUpper(string(r[0]))
	}
	bg, fg := ChannelTileColors(trimmed, p)
	fontSize := size * 0.38
	if fontSize < 10 {
		fontSize = 10
	}
	return myui.Box().Style(
		style.Width(size),
		style.Height(size),
		style.NoShrink(true),
		style.Radius(DefaultRadii.MD),
		style.Background(bg),
		style.Align(style.Center),
		style.Justify(style.Center),
	).Children(func() {
		myui.Text("#"+initial).Style(
			style.Font(DefaultTypography.Mono),
			style.FontSize(fontSize),
			style.FontWeight(FontWeightMedium),
			style.TextColor(fg),
			style.SingleLine(true),
		)
	})
}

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

// FileIconKind identifies a semantic file or folder glyph in VibeValley's warm-paper icon set.
type FileIconKind string

const (
	FileKindFolder     FileIconKind = "folder"
	FileKindFolderOpen FileIconKind = "folder-open"
	FileKindGo         FileIconKind = "go"
	FileKindTypeScript FileIconKind = "ts"
	FileKindReact      FileIconKind = "react"
	FileKindJavaScript FileIconKind = "js"
	FileKindRust       FileIconKind = "rust"
	FileKindPython     FileIconKind = "python"
	FileKindSwift      FileIconKind = "swift"
	FileKindCode       FileIconKind = "code"
	FileKindMarkup     FileIconKind = "markup"
	FileKindStyle      FileIconKind = "style"
	FileKindShell      FileIconKind = "shell"
	FileKindDocker     FileIconKind = "docker"
	FileKindTest       FileIconKind = "test"
	FileKindMarkdown   FileIconKind = "markdown"
	FileKindConfig     FileIconKind = "config"
	FileKindDatabase   FileIconKind = "database"
	FileKindGit        FileIconKind = "git"
	FileKindLock       FileIconKind = "lock"
	FileKindImage      FileIconKind = "image"
	FileKindVideo      FileIconKind = "video"
	FileKindAudio      FileIconKind = "audio"
	FileKindPDF        FileIconKind = "pdf"
	FileKindArchive    FileIconKind = "archive"
	FileKindFile       FileIconKind = "file"
)

var allFileIconKinds = []FileIconKind{
	FileKindFolder,
	FileKindFolderOpen,
	FileKindGo,
	FileKindTypeScript,
	FileKindReact,
	FileKindJavaScript,
	FileKindRust,
	FileKindPython,
	FileKindSwift,
	FileKindCode,
	FileKindMarkup,
	FileKindStyle,
	FileKindShell,
	FileKindDocker,
	FileKindTest,
	FileKindMarkdown,
	FileKindConfig,
	FileKindDatabase,
	FileKindGit,
	FileKindLock,
	FileKindImage,
	FileKindVideo,
	FileKindAudio,
	FileKindPDF,
	FileKindArchive,
	FileKindFile,
}

// AllFileIconKinds returns a copy of all registered semantic FileIconKind values.
func AllFileIconKinds() []FileIconKind {
	out := make([]FileIconKind, len(allFileIconKinds))
	copy(out, allFileIconKinds)
	return out
}

// Custom 24x24 vector silhouettes designed specifically for 11px-16px legibility.
// Folders use a balanced 1:1 square proportion (16x16 in the 24x24 grid) rather than a flat landscape box.
// Kinds omitted here delegate directly to their matching workbench icon ("image", "archive", etc.).
var customFileIconShapes = map[FileIconKind][]IconShape{
	FileKindFolder: {
		{D: "M4 6.4C4 5.07 5.07 4 6.4 4H9.35C10.05 4 10.7 4.34 11.1 4.92L12.02 6.26C12.28 6.64 12.71 6.86 13.17 6.86H17.6C18.93 6.86 20 7.93 20 9.26V17.6C20 18.93 18.93 20 17.6 20H6.4C5.07 20 4 18.93 4 17.6V6.4Z", Fill: true, Opacity: 0.16},
		strokedRoundIcon("M4 6.4C4 5.07 5.07 4 6.4 4H9.35C10.05 4 10.7 4.34 11.1 4.92L12.02 6.26C12.28 6.64 12.71 6.86 13.17 6.86H17.6C18.93 6.86 20 7.93 20 9.26V17.6C20 18.93 18.93 20 17.6 20H6.4C5.07 20 4 18.93 4 17.6V6.4Z", 1.55),
		{D: "M4.5 9.8H19.5", Stroke: 1.25, Cap: LineCapRound, Join: LineJoinRound, Opacity: 0.42},
	},
	FileKindFolderOpen: {
		{D: "M4.3 18.2L5.85 11.35C6.12 10.18 7.16 9.35 8.36 9.35H18.85C20.16 9.35 21.1 10.6 20.76 11.86L19.35 18.12C19.08 19.22 18.08 20 16.95 20H6.05C4.88 20 4.04 19.34 4.3 18.2Z", Fill: true, Opacity: 0.22},
		strokedRoundIcon("M4 17.5V6.4C4 5.07 5.07 4 6.4 4H9.35C10.05 4 10.7 4.34 11.1 4.92L12.02 6.26C12.28 6.64 12.71 6.86 13.17 6.86H17.6C18.93 6.86 20 7.93 20 9.26V9.4", 1.55),
		strokedRoundIcon("M4.3 18.2L5.85 11.35C6.12 10.18 7.16 9.35 8.36 9.35H18.85C20.16 9.35 21.1 10.6 20.76 11.86L19.35 18.12C19.08 19.22 18.08 20 16.95 20H6.05C4.88 20 4.04 19.34 4.3 18.2Z", 1.55),
	},
	FileKindGo: {
		strokedRoundIcon("M2.2 9.5H5.8", 1.65),
		strokedRoundIcon("M1.6 12.5H4.8", 1.65),
		strokedRoundIcon("M2.8 15.5H5.4", 1.65),
		strokedRoundIcon("M19.5 9.1C18.3 7.55 16.4 6.75 14.2 6.75C10.5 6.75 7.75 9.1 7.75 12C7.75 14.9 10.5 17.25 14.2 17.25C17.6 17.25 20.25 15.1 20.25 12.2H14.5", 1.75),
	},
	FileKindTypeScript: {
		strokedRoundIcon("M3.75 6.5C3.75 4.98 4.98 3.75 6.5 3.75H17.5C19.02 3.75 20.25 4.98 20.25 6.5V17.5C20.25 19.02 19.02 20.25 17.5 20.25H6.5C4.98 20.25 3.75 19.02 3.75 17.5V6.5Z", 1.45),
		strokedRoundIcon("M6.8 9.8H11.6", 1.65),
		strokedRoundIcon("M9.2 9.8V16.6", 1.65),
		strokedRoundIcon("M17.2 10.4C16.6 9.85 15.5 9.65 14.65 10.05C13.75 10.5 13.8 11.8 14.85 12.35L16.05 12.95C17.25 13.55 17.25 15.2 16.1 16C15.2 16.6 13.95 16.4 13.35 15.8", 1.6),
	},
	FileKindJavaScript: {
		strokedRoundIcon("M3.75 6.5C3.75 4.98 4.98 3.75 6.5 3.75H17.5C19.02 3.75 20.25 4.98 20.25 6.5V17.5C20.25 19.02 19.02 20.25 17.5 20.25H6.5C4.98 20.25 3.75 19.02 3.75 17.5V6.5Z", 1.45),
		strokedRoundIcon("M10.4 9.8V14.6C10.4 15.8 9.55 16.45 8.45 16.45C7.65 16.45 7.05 16.05 6.75 15.45", 1.65),
		strokedRoundIcon("M17.2 10.4C16.6 9.85 15.5 9.65 14.65 10.05C13.75 10.5 13.8 11.8 14.85 12.35L16.05 12.95C17.25 13.55 17.25 15.2 16.1 16C15.2 16.6 13.95 16.4 13.35 15.8", 1.6),
	},
	FileKindReact: {
		filledIcon("M12 10.3C11.06 10.3 10.3 11.06 10.3 12C10.3 12.94 11.06 13.7 12 13.7C12.94 13.7 13.7 12.94 13.7 12C13.7 11.06 12.94 10.3 12 10.3Z"),
		strokedRoundIcon("M2.5 12A9.5 3.8 0 1 0 21.5 12A9.5 3.8 0 1 0 2.5 12Z", 1.4),
		strokedRoundIcon("M7.25 3.77A9.5 3.8 60 1 0 16.75 20.23A9.5 3.8 60 1 0 7.25 3.77Z", 1.4),
		strokedRoundIcon("M16.75 3.77A9.5 3.8 120 1 0 7.25 20.23A9.5 3.8 120 1 0 16.75 3.77Z", 1.4),
	},
	FileKindRust: {
		strokedRoundIcon("M5.5 12A6.5 6.5 0 1 0 18.5 12A6.5 6.5 0 1 0 5.5 12Z", 1.65),
		strokedRoundIcon("M12 2.5V5.2", 1.75),
		strokedRoundIcon("M12 18.8V21.5", 1.75),
		strokedRoundIcon("M2.5 12H5.2", 1.75),
		strokedRoundIcon("M18.8 12H21.5", 1.75),
		strokedRoundIcon("M5.3 5.3L7.2 7.2", 1.75),
		strokedRoundIcon("M16.8 16.8L18.7 18.7", 1.75),
		strokedRoundIcon("M18.7 5.3L16.8 7.2", 1.75),
		strokedRoundIcon("M7.2 16.8L5.3 18.7", 1.75),
		strokedRoundIcon("M9.8 14.8V9.4H12.6C13.7 9.4 14.4 10.05 14.4 11C14.4 11.95 13.7 12.55 12.6 12.55H9.8", 1.45),
		strokedRoundIcon("M12.5 12.6L14.5 14.8", 1.45),
	},
	FileKindPython: {
		strokedRoundIcon("M8.5 6.5V5.5C8.5 4.12 9.62 3 11 3H13C14.38 3 15.5 4.12 15.5 5.5V9.5C15.5 10.88 14.38 12 13 12H11C9.62 12 8.5 13.12 8.5 14.5V18.5C8.5 19.88 9.62 21 11 21H13C14.38 21 15.5 19.88 15.5 18.5V17.5", 1.55),
		strokedRoundIcon("M11 8.5H5.5C4.12 8.5 3 9.62 3 11V13C3 14.38 4.12 15.5 5.5 15.5H8.5", 1.55),
		strokedRoundIcon("M15.5 8.5H18.5C19.88 8.5 21 9.62 21 11V13C21 14.38 19.88 15.5 18.5 15.5H13", 1.55),
	},
	FileKindSwift: {
		strokedRoundIcon("M20.2 16.2C18.9 18.1 16.6 19.4 13.8 19.4C9.6 19.4 6.1 17 3.8 13.4C6.2 14.8 8.9 15.3 11.3 14.7C8.2 12.5 6 9.5 4.8 6.5C7.4 8.8 10.3 10.6 13 11.5C11.3 9.2 10.2 6.8 9.8 4.6C13.4 7.4 16.4 10.6 17.7 13.2C18.3 11.8 18.5 10.2 18.2 8.6C19.8 10.8 20.5 13.7 19.6 15.6L21.3 17", 1.55),
	},
	FileKindCode: {
		strokedRoundIcon("M8.5 8L4 12L8.5 16", 1.7),
		strokedRoundIcon("M15.5 8L20 12L15.5 16", 1.7),
	},
	FileKindMarkup: {
		strokedRoundIcon("M8 8.5L3.5 12L8 15.5", 1.65),
		strokedRoundIcon("M16 8.5L20.5 12L16 15.5", 1.65),
		strokedRoundIcon("M13.5 6.5L10.5 17.5", 1.55),
	},
	FileKindStyle: {
		strokedRoundIcon("M9.8 4.5L7.8 19.5", 1.65),
		strokedRoundIcon("M16.2 4.5L14.2 19.5", 1.65),
		strokedRoundIcon("M4.5 9.5H20", 1.65),
		strokedRoundIcon("M4 14.5H19.5", 1.65),
	},
	FileKindDocker: {
		strokedRoundIcon("M3.5 13.5H20.5C19.9 17.6 16.7 19.8 12 19.8C7.4 19.8 4.1 17.4 3.5 13.5Z", 1.55),
		strokedRoundIcon("M6.5 9.8H15.5V13.5H6.5Z", 1.45),
		strokedRoundIcon("M9.5 9.8V13.5", 1.45),
		strokedRoundIcon("M12.5 9.8V13.5", 1.45),
		strokedRoundIcon("M9.5 6.5H12.5V9.8H9.5Z", 1.45),
	},
	FileKindTest: {
		strokedRoundIcon("M9.2 3.5H14.8", 1.6),
		strokedRoundIcon("M10.4 3.5V8.4L5.3 17.1C4.55 18.38 5.47 20 6.96 20H17.04C18.53 20 19.45 18.38 18.7 17.1L13.6 8.4V3.5", 1.6),
		strokedRoundIcon("M7.2 15.2H16.8", 1.5),
	},
	FileKindMarkdown: {
		strokedRoundIcon("M3 6.5C3 5.4 3.9 4.5 5 4.5H19C20.1 4.5 21 5.4 21 6.5V17.5C21 18.6 20.1 19.5 19 19.5H5C3.9 19.5 3 18.6 3 17.5V6.5Z", 1.5),
		strokedRoundIcon("M6.5 15V9L9.2 12.2L11.9 9V15", 1.6),
		strokedRoundIcon("M16.5 9V15", 1.6),
		strokedRoundIcon("M14.3 12.8L16.5 15L18.7 12.8", 1.6),
	},
	FileKindConfig: {
		strokedRoundIcon("M9.5 4.8C7.7 4.8 6.8 5.75 6.8 7.4V10.1C6.8 11.15 5.95 12 4.6 12C5.95 12 6.8 12.85 6.8 13.9V16.6C6.8 18.25 7.7 19.2 9.5 19.2", 1.65),
		strokedRoundIcon("M14.5 4.8C16.3 4.8 17.2 5.75 17.2 7.4V10.1C17.2 11.15 18.05 12 19.4 12C18.05 12 17.2 12.85 17.2 13.9V16.6C17.2 18.25 16.3 19.2 14.5 19.2", 1.65),
	},
	FileKindDatabase: {
		strokedRoundIcon("M4.5 6.5A7.5 2.8 0 1 0 19.5 6.5A7.5 2.8 0 1 0 4.5 6.5Z", 1.55),
		strokedRoundIcon("M4.5 6.5V17.5C4.5 19.05 7.86 20.3 12 20.3C16.14 20.3 19.5 19.05 19.5 17.5V6.5", 1.55),
		strokedRoundIcon("M4.5 12C4.5 13.55 7.86 14.8 12 14.8C16.14 14.8 19.5 13.55 19.5 12", 1.55),
	},
}

// fallbackWorkbenchIcon maps non-custom FileIconKind values to their canonical 114-icon name.
func fallbackWorkbenchIcon(kind FileIconKind) string {
	switch kind {
	case FileKindFolder:
		return "folder"
	case FileKindFolderOpen:
		return "folderOpen"
	case FileKindShell:
		return "terminal"
	case FileKindGit:
		return "branch"
	case FileKindLock:
		return "lock"
	case FileKindImage:
		return "image"
	case FileKindVideo:
		return "video"
	case FileKindAudio:
		return "audio"
	case FileKindPDF:
		return "pdf"
	case FileKindArchive:
		return "archive"
	default:
		return "file"
	}
}

type fileIconSlot struct {
	once     sync.Once
	compiled CompiledIcon
	err      error
}

var (
	fileIconOnce  sync.Once
	fileIconSlots map[FileIconKind]*fileIconSlot
)

func initFileIconSlots() {
	fileIconOnce.Do(func() {
		fileIconSlots = make(map[FileIconKind]*fileIconSlot, len(customFileIconShapes))
		for k := range customFileIconShapes {
			fileIconSlots[k] = &fileIconSlot{}
		}
	})
}

// CompileFileIcon compiles (or fetches from cache) the custom vector shapes for kind.
// Generic file kinds (folder, file, image, etc.) return (nil, nil) and render via Kubai Line DrawIcon.
func CompileFileIcon(kind FileIconKind) (*CompiledIcon, error) {
	initFileIconSlots()
	slot, ok := fileIconSlots[kind]
	if !ok {
		return nil, nil
	}
	slot.once.Do(func() {
		raw := customFileIconShapes[kind]
		compiled := make([]CompiledIconShape, 0, len(raw))
		for _, sh := range raw {
			pt, err := myui.ParsePath(sh.D)
			if err != nil {
				slot.err = err
				return
			}
			if sh.EvenOdd {
				pt.FillRule(myui.EvenOdd)
			} else {
				pt.FillRule(myui.NonZero)
			}
			switch sh.Cap {
			case LineCapRound:
				pt.Cap(myui.RoundCap)
			case LineCapSquare:
				pt.Cap(myui.SquareCap)
			default:
				pt.Cap(myui.ButtCap)
			}
			switch sh.Join {
			case LineJoinRound:
				pt.Join(myui.RoundJoin)
			case LineJoinBevel:
				pt.Join(myui.BevelJoin)
			default:
				pt.Join(myui.MiterJoin)
			}
			compiled = append(compiled, CompiledIconShape{
				Path:    pt,
				Fill:    sh.Fill,
				Stroke:  sh.Stroke,
				Opacity: sh.Opacity,
			})
		}
		slot.compiled = CompiledIcon{Name: string(kind), Shapes: compiled}
	})
	if slot.err != nil {
		return nil, slot.err
	}
	return &slot.compiled, nil
}

// DrawFileIcon paints a semantic file/folder vector icon directly onto a mygo/ui Painter inside rect r.
func DrawFileIcon(pt *myui.Painter, kind FileIconKind, r myui.Rect, color style.Color) bool {
	if r.W <= 0 || r.H <= 0 {
		return false
	}
	compiled, err := CompileFileIcon(kind)
	if err != nil {
		return false
	}
	if compiled == nil {
		return DrawIcon(pt, fallbackWorkbenchIcon(kind), r, color)
	}
	scaleX := r.W / IconViewBox
	scaleY := r.H / IconViewBox
	scale := min(scaleX, scaleY)
	offsetX := r.X + (r.W-IconViewBox*scale)*0.5
	offsetY := r.Y + (r.H-IconViewBox*scale)*0.5

	xf := myui.Scaling(scale, scale).Then(myui.Translation(offsetX, offsetY))
	pt.Transform(xf, func() {
		for _, sh := range compiled.Shapes {
			c := color
			if sh.Opacity > 0 && sh.Opacity < 1 {
				c = c.Alpha(sh.Opacity)
			}
			if sh.Fill {
				pt.FillPath(sh.Path, c)
			}
			if sh.Stroke > 0 {
				pt.StrokePath(sh.Path, effectiveIconStroke(sh.Stroke, scale, minIconScreenStroke), c)
			}
		}
	})
	return true
}

// ResolveFileIcon classifies a file or directory path/name into its semantic FileIconKind and
// warm-paper low-saturation color token (adapting automatically between light and dark palettes).
func ResolveFileIcon(nameOrPath string, isDir, expanded bool, p Palette) (FileIconKind, style.Color) {
	if isDir {
		if expanded {
			return FileKindFolderOpen, fileKindColor(FileKindFolderOpen, p)
		}
		return FileKindFolder, fileKindColor(FileKindFolder, p)
	}
	clean := strings.TrimSpace(nameOrPath)
	// Strip optional `:line` suffix (e.g. "internal/app.go:42" from tool file links).
	if idx := strings.LastIndexByte(clean, ':'); idx > 1 {
		tail := clean[idx+1:]
		allDigits := len(tail) > 0
		for i := 0; i < len(tail); i++ {
			if tail[i] < '0' || tail[i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			clean = clean[:idx]
		}
	}
	base := strings.ToLower(filepath.Base(filepath.ToSlash(clean)))
	kind := classifyFilename(base)
	return kind, fileKindColor(kind, p)
}

func classifyFilename(base string) FileIconKind {
	if base == "" || base == "." || base == "/" {
		return FileKindFile
	}

	// 1. Exact filename & prefix rules.
	switch base {
	case "dockerfile", "containerfile", "docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml":
		return FileKindDocker
	case "makefile", "gnumakefile", "justfile", ".zshrc", ".bashrc", ".bash_profile", ".zprofile", ".profile":
		return FileKindShell
	case "go.mod", "go.work":
		return FileKindGo
	case "cargo.toml":
		return FileKindRust
	case "go.sum", "go.work.sum", "cargo.lock", "pnpm-lock.yaml", "package-lock.json",
		"yarn.lock", "bun.lock", "bun.lockb", "uv.lock", "poetry.lock", "gemfile.lock", "composer.lock":
		return FileKindLock
	case ".gitignore", ".gitattributes", ".gitmodules", ".gitkeep", ".mailmap":
		return FileKindGit
	case "license", "licence", "readme", "changelog":
		return FileKindMarkdown
	}
	if strings.HasPrefix(base, "dockerfile.") || strings.HasPrefix(base, "containerfile.") {
		return FileKindDocker
	}
	if base == ".env" || strings.HasPrefix(base, ".env.") {
		return FileKindLock
	}
	if strings.HasPrefix(base, "tsconfig.") && strings.HasSuffix(base, ".json") {
		return FileKindTypeScript
	}

	// 2. Compound test / declaration suffixes (so test files pop out next to source files).
	for _, suf := range []string{
		"_test.go",
		".test.ts", ".test.tsx", ".test.js", ".test.jsx", ".test.mjs",
		".spec.ts", ".spec.tsx", ".spec.js", ".spec.jsx",
		"_test.rs", "_test.py",
	} {
		if strings.HasSuffix(base, suf) {
			return FileKindTest
		}
	}
	if strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py") {
		return FileKindTest
	}
	if strings.HasSuffix(base, ".d.ts") || strings.HasSuffix(base, ".d.mts") || strings.HasSuffix(base, ".d.cts") {
		return FileKindTypeScript
	}

	// 3. Single extension rules.
	switch filepath.Ext(base) {
	case ".go", ".s":
		return FileKindGo
	case ".ts", ".mts", ".cts":
		return FileKindTypeScript
	case ".tsx", ".jsx":
		return FileKindReact
	case ".js", ".mjs", ".cjs":
		return FileKindJavaScript
	case ".rs":
		return FileKindRust
	case ".py", ".pyi":
		return FileKindPython
	case ".swift":
		return FileKindSwift
	case ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".m", ".mm", ".zig", ".java", ".kt", ".kts", ".rb", ".php", ".cs", ".lua", ".proto":
		return FileKindCode
	case ".html", ".htm", ".vue", ".svelte", ".astro", ".xml", ".plist", ".xaml":
		return FileKindMarkup
	case ".css", ".scss", ".sass", ".less":
		return FileKindStyle
	case ".sh", ".bash", ".zsh", ".fish", ".ps1", ".bat", ".cmd":
		return FileKindShell
	case ".md", ".mdx", ".markdown", ".rst":
		return FileKindMarkdown
	case ".json", ".jsonc", ".json5", ".yaml", ".yml", ".toml", ".ini", ".conf", ".cfg", ".editorconfig":
		return FileKindConfig
	case ".sql", ".sqlite", ".sqlite3", ".db", ".prisma":
		return FileKindDatabase
	case ".lock":
		return FileKindLock
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".bmp", ".ico", ".icns", ".svg", ".tiff":
		return FileKindImage
	case ".mp4", ".mov", ".webm", ".mkv", ".avi", ".m4v":
		return FileKindVideo
	case ".mp3", ".wav", ".m4a", ".aac", ".ogg", ".flac", ".opus":
		return FileKindAudio
	case ".pdf":
		return FileKindPDF
	case ".zip", ".tar", ".gz", ".tgz", ".bz2", ".xz", ".7z", ".zst", ".dmg", ".pkg":
		return FileKindArchive
	default:
		return FileKindFile
	}
}

func fileKindColor(kind FileIconKind, p Palette) style.Color {
	pick := func(lightHex, darkHex uint32) style.Color {
		if p.Dark {
			return hexRGB(darkHex)
		}
		return hexRGB(lightHex)
	}
	switch kind {
	case FileKindFolder:
		return pick(0x7c6f5f, 0xa89b8a)
	case FileKindFolderOpen:
		return pick(0x8c6b43, 0xcba675)
	case FileKindGo:
		return pick(0x1f7a8c, 0x5eb3c4)
	case FileKindTypeScript:
		return p.Water
	case FileKindReact:
		return pick(0x23789c, 0x64b8db)
	case FileKindJavaScript:
		return pick(0xb57b1e, 0xe5b85c)
	case FileKindRust:
		return pick(0xa34e32, 0xd98266)
	case FileKindPython:
		return pick(0x346e8a, 0x70acc7)
	case FileKindSwift:
		return pick(0xc2552d, 0xe8835c)
	case FileKindCode:
		return pick(0x4b6478, 0x8ba6bd)
	case FileKindMarkup:
		return pick(0xad4b3e, 0xd97b6f)
	case FileKindStyle:
		return pick(0x6e3ca6, 0xb38ce0)
	case FileKindShell:
		if p.Dark {
			return p.Leaf
		}
		return p.OkInk
	case FileKindDocker:
		return p.Water
	case FileKindTest:
		if p.Dark {
			return p.Leaf
		}
		return p.Accent
	case FileKindMarkdown:
		return pick(0x52527a, 0xa3a3cc)
	case FileKindDatabase:
		if p.Dark {
			return p.Wheat
		}
		return p.WarnInk
	case FileKindImage:
		return pick(0x7a4ba3, 0xb68cd9)
	case FileKindVideo:
		return pick(0xa83a55, 0xd9758d)
	case FileKindAudio:
		return pick(0x2b7a78, 0x68bab7)
	case FileKindPDF:
		return p.Berry
	case FileKindConfig, FileKindArchive, FileKindFile:
		return p.Muted
	case FileKindGit, FileKindLock:
		return p.Faint
	default:
		return p.Muted
	}
}

// FileIcon renders a GPU-painted semantic file or folder vector icon sized to `size` DIPs.
// Generic kinds delegate to animated Kubai Line icons; language badges render crisp custom glyphs.
func FileIcon(nameOrPath string, isDir, expanded bool, size float32, p Palette) myui.Element {
	return FileIconWithHover(nameOrPath, isDir, expanded, size, nil, p)
}

// FileIconWithHover renders a FileIcon whose Kubai Line hover micro-animation is coupled
// to an enclosing row HoverGroup. Folders use Kubai's LineDuo variant for subtle surface depth.
func FileIconWithHover(nameOrPath string, isDir, expanded bool, size float32, hg *HoverGroup, p Palette) myui.Element {
	if size <= 0 {
		size = DefaultIconSize
	}
	kind, col := ResolveFileIcon(nameOrPath, isDir, expanded, p)
	if _, custom := customFileIconShapes[kind]; !custom {
		opts := IconOptions{
			Size:       size,
			Color:      col,
			HoverGroup: hg,
		}
		if kind == FileKindFolder || kind == FileKindFolderOpen {
			fillAlpha := float32(0.14)
			if kind == FileKindFolderOpen {
				fillAlpha = 0.19
			}
			if p.Dark {
				fillAlpha += 0.05
			}
			opts.Variant = IconLineDuo
			opts.FillColor = col.Alpha(fillAlpha)
		}
		return IconWithOptions(fallbackWorkbenchIcon(kind), opts)
	}
	return myui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		DrawFileIcon(pt, kind, r, col)
	})
}
