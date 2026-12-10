package design

import (
	"hash/fnv"
	"hash/maphash"
	"path"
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
