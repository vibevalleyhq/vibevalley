//go:build darwin && !ios

package motion

import (
	"image"
	"math"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/ui"
)

const (
	cfStringEncodingUTF8    uint32  = 0x08000100
	cfNumberFloat64Type     uintptr = 13
	cfNumberInt32Type       uintptr = 3
	ctFontMgrScopeProcess   uint32  = 1
	cgAlphaPremultLast      uint32  = 1
	cgLineJoinRound         int32   = 1
	cgTextFill              int32   = 0
	cgTextStroke            int32   = 1
	ctVariationWghtAxisTag  int32   = 0x77676874 // 'wght'
)

type coreTextAPI struct {
	once sync.Once
	ok   bool

	// CoreFoundation
	cfStringCreateWithCString func(alloc uintptr, cstr *byte, enc uint32) uintptr
	cfURLCreateFromFSRep      func(alloc uintptr, buf *byte, bufLen int, isDir bool) uintptr
	cfNumberCreate            func(alloc uintptr, numType uintptr, valPtr unsafe.Pointer) uintptr
	cfDictCreateMutable       func(alloc uintptr, cap int, keyCB, valCB uintptr) uintptr
	cfDictSetValue            func(dict, key, val uintptr)
	cfAttrStrCreate           func(alloc, str, attrs uintptr) uintptr
	cfRelease                 func(cf uintptr)
	cfTypeDictKeyCB           uintptr
	cfTypeDictValCB           uintptr
	cfBooleanTrue             uintptr

	// CoreText
	ctFontMgrRegisterURL          func(url uintptr, scope uint32, errPtr unsafe.Pointer) bool
	ctFontDescCreate              func(attrs uintptr) uintptr
	ctFontCreateWithDesc          func(desc uintptr, size float64, matrix uintptr) uintptr
	ctFontCreateWithName          func(name uintptr, size float64, matrix uintptr) uintptr
	ctFontCreateCopyWithSymTraits func(font uintptr, size float64, matrix uintptr, symTraitValue, symTraitMask uint32) uintptr
	ctFontGetAscent        func(font uintptr) float64
	ctFontGetDescent       func(font uintptr) float64
	ctLineCreate           func(astr uintptr) uintptr
	ctLineGetTypoBounds    func(line uintptr, asc, desc, lead *float64) float64
	ctLineDraw             func(line, cgCtx uintptr)
	kCTFontAttr            uintptr
	kCTFGColorFromCtxAttr  uintptr
	kCTTrackingAttr        uintptr
	kCTFontFamilyNameAttr  uintptr
	kCTFontTraitsAttr      uintptr
	kCTFontWeightTrait     uintptr
	kCTFontVariationAttr   uintptr

	// CoreGraphics
	cgColorSpaceCreateRGB   func() uintptr
	cgColorSpaceRelease     func(cs uintptr)
	cgBitmapCtxCreate       func(data unsafe.Pointer, w, h, bpc, bpr uintptr, cs uintptr, info uint32) uintptr
	cgCtxRelease            func(ctx uintptr)
	cgCtxSetRGBFillColor    func(ctx uintptr, r, g, b, a float64)
	cgCtxSetRGBStrokeColor  func(ctx uintptr, r, g, b, a float64)
	cgCtxSetLineWidth       func(ctx uintptr, w float64)
	cgCtxSetLineJoin        func(ctx uintptr, join int32)
	cgCtxSetTextDrawingMode func(ctx uintptr, mode int32)
	cgCtxSetTextPosition    func(ctx uintptr, x, y float64)
	cgCtxSetShouldAA        func(ctx uintptr, aa bool)
	cgCtxSetShouldSmooth    func(ctx uintptr, smooth bool)
	cgColorSpace            uintptr
}

var ctHost coreTextAPI

func loadCFConstPtr(handle uintptr, sym string) uintptr {
	addr, err := purego.Dlsym(handle, sym)
	if err != nil || addr == 0 {
		return 0
	}
	return **(**uintptr)(unsafe.Pointer(&addr))
}

func (c *coreTextAPI) init() bool {
	c.once.Do(func() {
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		ct, err := purego.Dlopen("/System/Library/Frameworks/CoreText.framework/CoreText", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&c.cfStringCreateWithCString, cf, "CFStringCreateWithCString")
		purego.RegisterLibFunc(&c.cfURLCreateFromFSRep, cf, "CFURLCreateFromFileSystemRepresentation")
		purego.RegisterLibFunc(&c.cfNumberCreate, cf, "CFNumberCreate")
		purego.RegisterLibFunc(&c.cfDictCreateMutable, cf, "CFDictionaryCreateMutable")
		purego.RegisterLibFunc(&c.cfDictSetValue, cf, "CFDictionarySetValue")
		purego.RegisterLibFunc(&c.cfAttrStrCreate, cf, "CFAttributedStringCreate")
		purego.RegisterLibFunc(&c.cfRelease, cf, "CFRelease")
		c.cfTypeDictKeyCB, _ = purego.Dlsym(cf, "kCFTypeDictionaryKeyCallBacks")
		c.cfTypeDictValCB, _ = purego.Dlsym(cf, "kCFTypeDictionaryValueCallBacks")
		c.cfBooleanTrue = loadCFConstPtr(cf, "kCFBooleanTrue")

		purego.RegisterLibFunc(&c.ctFontMgrRegisterURL, ct, "CTFontManagerRegisterFontsForURL")
		purego.RegisterLibFunc(&c.ctFontDescCreate, ct, "CTFontDescriptorCreateWithAttributes")
		purego.RegisterLibFunc(&c.ctFontCreateWithDesc, ct, "CTFontCreateWithFontDescriptor")
		purego.RegisterLibFunc(&c.ctFontCreateWithName, ct, "CTFontCreateWithName")
		purego.RegisterLibFunc(&c.ctFontCreateCopyWithSymTraits, ct, "CTFontCreateCopyWithSymbolicTraits")
		purego.RegisterLibFunc(&c.ctFontGetAscent, ct, "CTFontGetAscent")
		purego.RegisterLibFunc(&c.ctFontGetDescent, ct, "CTFontGetDescent")
		purego.RegisterLibFunc(&c.ctLineCreate, ct, "CTLineCreateWithAttributedString")
		purego.RegisterLibFunc(&c.ctLineGetTypoBounds, ct, "CTLineGetTypographicBounds")
		purego.RegisterLibFunc(&c.ctLineDraw, ct, "CTLineDraw")
		c.kCTFontAttr = loadCFConstPtr(ct, "kCTFontAttributeName")
		c.kCTFGColorFromCtxAttr = loadCFConstPtr(ct, "kCTForegroundColorFromContextAttributeName")
		c.kCTTrackingAttr = loadCFConstPtr(ct, "kCTTrackingAttributeName")
		c.kCTFontFamilyNameAttr = loadCFConstPtr(ct, "kCTFontFamilyNameAttribute")
		c.kCTFontTraitsAttr = loadCFConstPtr(ct, "kCTFontTraitsAttribute")
		c.kCTFontWeightTrait = loadCFConstPtr(ct, "kCTFontWeightTrait")
		c.kCTFontVariationAttr = loadCFConstPtr(ct, "kCTFontVariationAttribute")

		purego.RegisterLibFunc(&c.cgColorSpaceCreateRGB, cg, "CGColorSpaceCreateDeviceRGB")
		purego.RegisterLibFunc(&c.cgColorSpaceRelease, cg, "CGColorSpaceRelease")
		purego.RegisterLibFunc(&c.cgBitmapCtxCreate, cg, "CGBitmapContextCreate")
		purego.RegisterLibFunc(&c.cgCtxRelease, cg, "CGContextRelease")
		purego.RegisterLibFunc(&c.cgCtxSetRGBFillColor, cg, "CGContextSetRGBFillColor")
		purego.RegisterLibFunc(&c.cgCtxSetRGBStrokeColor, cg, "CGContextSetRGBStrokeColor")
		purego.RegisterLibFunc(&c.cgCtxSetLineWidth, cg, "CGContextSetLineWidth")
		purego.RegisterLibFunc(&c.cgCtxSetLineJoin, cg, "CGContextSetLineJoin")
		purego.RegisterLibFunc(&c.cgCtxSetTextDrawingMode, cg, "CGContextSetTextDrawingMode")
		purego.RegisterLibFunc(&c.cgCtxSetTextPosition, cg, "CGContextSetTextPosition")
		purego.RegisterLibFunc(&c.cgCtxSetShouldAA, cg, "CGContextSetShouldAntialias")
		purego.RegisterLibFunc(&c.cgCtxSetShouldSmooth, cg, "CGContextSetShouldSmoothFonts")
		c.cgColorSpace = c.cgColorSpaceCreateRGB()
		c.ok = c.cgColorSpace != 0 && c.kCTFontAttr != 0 && c.cfBooleanTrue != 0
	})
	return c.ok
}

func (c *coreTextAPI) cfString(s string) uintptr {
	b := append([]byte(s), 0)
	return c.cfStringCreateWithCString(0, &b[0], cfStringEncodingUTF8)
}

func registerCoreTextFontFile(path string) {
	if path == "" || !ctHost.init() {
		return
	}
	b := []byte(path)
	url := ctHost.cfURLCreateFromFSRep(0, &b[0], len(b), false)
	if url == 0 {
		return
	}
	defer ctHost.cfRelease(url)
	_ = ctHost.ctFontMgrRegisterURL(url, ctFontMgrScopeProcess, nil)
}

func cssWeightToCTTrait(w int) float64 {
	switch {
	case w <= 150:
		return -0.80
	case w <= 250:
		return -0.60
	case w <= 350:
		return -0.40
	case w <= 450:
		return 0.0
	case w <= 550:
		return 0.23
	case w <= 650:
		return 0.30
	case w <= 750:
		return 0.40
	case w <= 850:
		return 0.56
	default:
		return 0.62
	}
}

type ctFontCacheKey struct {
	fam    string
	sizeQ  int32
	weight int16
	italic bool
}

type cgAffineTransform struct {
	a, b, c, d, tx, ty float64
}

var (
	ctFontMu    sync.Mutex
	ctFontCache = make(map[ctFontCacheKey]uintptr, 256)
)

func (c *coreTextAPI) getFont(family string, size float64, weight int, italic bool) uintptr {
	registerMotionBuiltinFonts()
	fam := strings.TrimSpace(family)
	if fam == "" || fam == "sans-serif" || fam == "system-ui" {
		fam = "Inter"
	} else if fam == "monospace" {
		fam = "JetBrains Mono"
	} else if fam == "serif" {
		fam = "Georgia"
	}
	key := ctFontCacheKey{fam: fam, sizeQ: int32(math.Round(size * 10)), weight: int16(weight), italic: italic}
	ctFontMu.Lock()
	if f, ok := ctFontCache[key]; ok {
		ctFontMu.Unlock()
		return f
	}
	ctFontMu.Unlock()

	attrs := c.cfDictCreateMutable(0, 4, c.cfTypeDictKeyCB, c.cfTypeDictValCB)
	cfFam := c.cfString(fam)
	c.cfDictSetValue(attrs, c.kCTFontFamilyNameAttr, cfFam)
	c.cfRelease(cfFam)

	traits := c.cfDictCreateMutable(0, 2, c.cfTypeDictKeyCB, c.cfTypeDictValCB)
	wTrait := cssWeightToCTTrait(weight)
	cfW := c.cfNumberCreate(0, cfNumberFloat64Type, unsafe.Pointer(&wTrait))
	c.cfDictSetValue(traits, c.kCTFontWeightTrait, cfW)
	c.cfRelease(cfW)
	c.cfDictSetValue(attrs, c.kCTFontTraitsAttr, traits)
	c.cfRelease(traits)

	if c.kCTFontVariationAttr != 0 && weight > 0 {
		vars := c.cfDictCreateMutable(0, 1, c.cfTypeDictKeyCB, c.cfTypeDictValCB)
		axisTag := ctVariationWghtAxisTag
		cfAxis := c.cfNumberCreate(0, cfNumberInt32Type, unsafe.Pointer(&axisTag))
		wVal := float64(weight)
		cfWVal := c.cfNumberCreate(0, cfNumberFloat64Type, unsafe.Pointer(&wVal))
		c.cfDictSetValue(vars, cfAxis, cfWVal)
		c.cfRelease(cfAxis)
		c.cfRelease(cfWVal)
		c.cfDictSetValue(attrs, c.kCTFontVariationAttr, vars)
		c.cfRelease(vars)
	}

	desc := c.ctFontDescCreate(attrs)
	c.cfRelease(attrs)
	var font uintptr
	if desc != 0 {
		font = c.ctFontCreateWithDesc(desc, size, 0)
	}
	if font == 0 {
		cfName := c.cfString(fam)
		font = c.ctFontCreateWithName(cfName, size, 0)
		c.cfRelease(cfName)
	}
	if italic && font != 0 {
		// kCTFontTraitItalic = 1 << 0
		if itFont := c.ctFontCreateCopyWithSymTraits(font, size, 0, 1, 1); itFont != 0 {
			c.cfRelease(font)
			font = itFont
		} else {
			// Fallback to synthetic oblique shear for font families without a dedicated italic face.
			oblique := cgAffineTransform{a: 1, b: 0, c: 0.20, d: 1, tx: 0, ty: 0}
			var slantFont uintptr
			if desc != 0 {
				slantFont = c.ctFontCreateWithDesc(desc, size, uintptr(unsafe.Pointer(&oblique)))
			}
			if slantFont != 0 {
				c.cfRelease(font)
				font = slantFont
			}
		}
	}
	if desc != 0 {
		c.cfRelease(desc)
	}
	if font != 0 {
		ctFontMu.Lock()
		if len(ctFontCache) < 1024 {
			ctFontCache[key] = font
		}
		ctFontMu.Unlock()
	}
	return font
}

func (c *coreTextAPI) makeLine(font uintptr, text string, tracking float64) uintptr {
	attrs := c.cfDictCreateMutable(0, 3, c.cfTypeDictKeyCB, c.cfTypeDictValCB)
	c.cfDictSetValue(attrs, c.kCTFontAttr, font)
	c.cfDictSetValue(attrs, c.kCTFGColorFromCtxAttr, c.cfBooleanTrue)
	if tracking != 0 && c.kCTTrackingAttr != 0 {
		tr := tracking
		cfTr := c.cfNumberCreate(0, cfNumberFloat64Type, unsafe.Pointer(&tr))
		c.cfDictSetValue(attrs, c.kCTTrackingAttr, cfTr)
		c.cfRelease(cfTr)
	}
	cfTxt := c.cfString(text)
	astr := c.cfAttrStrCreate(0, cfTxt, attrs)
	c.cfRelease(cfTxt)
	c.cfRelease(attrs)
	if astr == 0 {
		return 0
	}
	line := c.ctLineCreate(astr)
	c.cfRelease(astr)
	return line
}

func coreTextMeasure(text, fontCSS string, tracking float64) (float64, bool) {
	if text == "" {
		return 0, true
	}
	if !ctHost.init() {
		return 0, false
	}
	fam, sz, wt, italic := parseCSSFont(fontCSS)
	font := ctHost.getFont(fam, sz, wt, italic)
	if font == 0 {
		return 0, false
	}
	line := ctHost.makeLine(font, text, tracking)
	if line == 0 {
		return 0, false
	}
	defer ctHost.cfRelease(line)
	return ctHost.ctLineGetTypoBounds(line, nil, nil, nil), true
}

type ctBitmapKey struct {
	text       string
	fam        string
	sizeQ      int32
	weight     int16
	italic     bool
	trackQ     int32
	fillRGBA   uint32
	hasFill    bool
	strokeRGBA uint32
	strokeWQ   int16
}

type ctRenderedLine struct {
	bm          *ui.Bitmap
	pad         float32
	baseFromTop float32
	width       float32
	ascent      float32
	desc        float32
	pixW        int
	pixH        int
	hiDPI       float32
}

var (
	ctLineMu    sync.Mutex
	ctLineCache = make(map[ctBitmapKey]*ctRenderedLine, 512)
)

func packRGBAu32(c RGBAf) uint32 {
	r := uint32(math.Round(clamp01(c.R) * 255))
	g := uint32(math.Round(clamp01(c.G) * 255))
	b := uint32(math.Round(clamp01(c.B) * 255))
	a := uint32(math.Round(clamp01(c.A) * 255))
	return (r << 24) | (g << 16) | (b << 8) | a
}

func coreTextAvailable() bool {
	return ctHost.init()
}

func coreTextRenderLine(text, fam string, scaledFS float64, weight int, italic bool, tracking float64, fill RGBAf, hasFill bool, stroke RGBAf, strokeW float64) (*ctRenderedLine, bool) {
	if text == "" || !ctHost.init() {
		return nil, false
	}
	hiDPI := 2.0
	if scaledFS > 120 {
		hiDPI = 1.0
	}
	key := ctBitmapKey{
		text:       text,
		fam:        fam,
		sizeQ:      int32(math.Round(scaledFS * 10)),
		weight:     int16(weight),
		italic:     italic,
		trackQ:     int32(math.Round(tracking * 10)),
		fillRGBA:   packRGBAu32(fill),
		hasFill:    hasFill,
		strokeRGBA: packRGBAu32(stroke),
		strokeWQ:   int16(math.Round(strokeW * 10)),
	}
	ctLineMu.Lock()
	if hit, ok := ctLineCache[key]; ok {
		ctLineMu.Unlock()
		return hit, true
	}
	ctLineMu.Unlock()

	rFS := scaledFS * hiDPI
	rTrack := tracking * hiDPI
	rStrokeW := strokeW * hiDPI
	font := ctHost.getFont(fam, rFS, weight, italic)
	if font == 0 {
		return nil, false
	}
	line := ctHost.makeLine(font, text, rTrack)
	if line == 0 {
		return nil, false
	}
	defer ctHost.cfRelease(line)

	var lineAsc, lineDesc, lineLead float64
	wPx := ctHost.ctLineGetTypoBounds(line, &lineAsc, &lineDesc, &lineLead)
	fa := ctHost.ctFontGetAscent(font)
	fd := ctHost.ctFontGetDescent(font)
	topH := math.Max(fa, lineAsc)
	botH := math.Max(fd, lineDesc)
	pad := math.Ceil(math.Max(4, rStrokeW+3))
	bw := int(math.Ceil(wPx + pad*2))
	bh := int(math.Ceil(topH + botH + pad*2))
	if bw <= 0 || bh <= 0 || bw > 4096 || bh > 2048 {
		return nil, false
	}

	img := image.NewRGBA(image.Rect(0, 0, bw, bh))
	ctx := ctHost.cgBitmapCtxCreate(unsafe.Pointer(&img.Pix[0]), uintptr(bw), uintptr(bh), 8, uintptr(img.Stride), ctHost.cgColorSpace, cgAlphaPremultLast)
	if ctx == 0 {
		return nil, false
	}
	ctHost.cgCtxSetShouldAA(ctx, true)
	ctHost.cgCtxSetShouldSmooth(ctx, false)
	baseY := pad + botH
	if rStrokeW > 0 {
		ctHost.cgCtxSetTextDrawingMode(ctx, cgTextStroke)
		ctHost.cgCtxSetLineWidth(ctx, rStrokeW)
		ctHost.cgCtxSetLineJoin(ctx, cgLineJoinRound)
		ctHost.cgCtxSetRGBStrokeColor(ctx, stroke.R, stroke.G, stroke.B, stroke.A)
		ctHost.cgCtxSetTextPosition(ctx, pad, baseY)
		ctHost.ctLineDraw(line, ctx)
	}
	if hasFill {
		ctHost.cgCtxSetTextDrawingMode(ctx, cgTextFill)
		ctHost.cgCtxSetRGBFillColor(ctx, fill.R, fill.G, fill.B, fill.A)
		ctHost.cgCtxSetTextPosition(ctx, pad, baseY)
		ctHost.ctLineDraw(line, ctx)
	}
	ctHost.cgCtxRelease(ctx)

	res := &ctRenderedLine{
		bm:          ui.NewBitmap(img),
		pad:         float32(pad / hiDPI),
		baseFromTop: float32((float64(bh) - baseY) / hiDPI),
		width:       float32(wPx / hiDPI),
		ascent:      float32(fa / hiDPI),
		desc:        float32(fd / hiDPI),
		pixW:        bw,
		pixH:        bh,
		hiDPI:       float32(hiDPI),
	}
	ctLineMu.Lock()
	if len(ctLineCache) >= 4096 {
		clear(ctLineCache)
	}
	ctLineCache[key] = res
	ctLineMu.Unlock()
	return res, true
}
