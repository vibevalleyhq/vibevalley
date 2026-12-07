package rich

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// LocaleLookup resolves a raw message template for (locale, key).
type LocaleLookup func(locale, key string) (string, bool)

// Translator is the minimal i18n lookup and formatting contract used by rich UI widgets.
type Translator interface {
	Translate(locale, key string, params ...I18nParam) string
	Lookup(locale, key string) (string, bool)
}

// I18nValue is a typed ICU MessageFormat parameter value (string, number, or bool).
type I18nValue struct {
	kind uint8 // 0=string, 1=num, 2=bool
	str  string
	num  float64
	b    bool
}

// StrVal constructs a string I18nValue.
func StrVal(s string) I18nValue { return I18nValue{kind: 0, str: s} }

// IntVal constructs an integer I18nValue.
func IntVal(n int64) I18nValue { return I18nValue{kind: 1, num: float64(n)} }

// FloatVal constructs a float64 I18nValue.
func FloatVal(n float64) I18nValue { return I18nValue{kind: 1, num: n} }

// BoolVal constructs a boolean I18nValue.
func BoolVal(b bool) I18nValue { return I18nValue{kind: 2, b: b} }

func (v I18nValue) String() string {
	switch v.kind {
	case 0:
		return v.str
	case 1:
		if math.Trunc(v.num) == v.num && math.Abs(v.num) < 1e21 {
			return strconv.FormatInt(int64(v.num), 10)
		}
		return strconv.FormatFloat(v.num, 'f', -1, 64)
	case 2:
		if v.b {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

// I18nParam is a named parameter passed to VvI18n.Translate / Format.
type I18nParam struct {
	Key   string
	Value I18nValue
}

// PStr constructs a string i18n parameter.
func PStr(k, v string) I18nParam { return I18nParam{Key: k, Value: StrVal(v)} }

// PInt constructs an integer i18n parameter.
func PInt(k string, v int64) I18nParam { return I18nParam{Key: k, Value: IntVal(v)} }

// PFloat constructs a float64 i18n parameter.
func PFloat(k string, v float64) I18nParam { return I18nParam{Key: k, Value: FloatVal(v)} }

// PBool constructs a boolean i18n parameter.
func PBool(k string, v bool) I18nParam { return I18nParam{Key: k, Value: BoolVal(v)} }

// Built-in rich UI and status strings matching crates/rich/src/i18n.rs + shared.status.*.
var builtinRichCatalogs = map[string]map[string]string{
	"zh": {
		"web.base.rich.lines":           "{n} 行",
		"web.base.rich.wrap":            "自动换行",
		"web.base.rich.unwrap":          "取消换行",
		"web.base.rich.copy":            "复制",
		"web.base.rich.copied":          "已复制",
		"web.base.rich.more":            "展开",
		"web.base.rich.less":            "收起",
		"web.base.rich.diagram":         "图表",
		"web.base.rich.expand":          "放大查看",
		"web.base.rich.diagramFailed":   "图表渲染失败：{why}",
		"web.note.doc.chartLegendSolo":  "仅显示此系列",
		"web.note.svgStage.svgLabel":    "SVG 视图",
		"web.note.widget.faultTitle":    "微件运行异常",
		"web.note.widget.timeoutError":  "微件执行超时（超出 CPU 预算）",
		"web.note.widget.oomError":      "微件超出内存限制（16 MiB 沙箱上限）",
		"web.note.widget.emptySource":   "微件代码为空",
		"web.note.widget.resetState":    "重置状态",
		"web.note.widget.askAgentFix":   "请 Agent 修复",
		"web.base.rich.imageMissing":    "图片不可用",
		"web.base.rich.attachmentLabel": "附件",
		"shared.status.backlog":         "待定",
		"shared.status.todo":            "待办",
		"shared.status.in_progress":     "进行中",
		"shared.status.in_review":       "待验收",
		"shared.status.done":            "已完成",
		"shared.status.canceled":        "已取消",
	},
	"en": {
		"web.base.rich.lines":           "{n, plural, one {# line} other {# lines}}",
		"web.base.rich.wrap":            "Wrap",
		"web.base.rich.unwrap":          "No wrap",
		"web.base.rich.copy":            "Copy",
		"web.base.rich.copied":          "Copied",
		"web.base.rich.more":            "More",
		"web.base.rich.less":            "Less",
		"web.base.rich.diagram":         "Diagram",
		"web.base.rich.expand":          "Expand",
		"web.base.rich.diagramFailed":   "Diagram failed: {why}",
		"web.note.doc.chartLegendSolo":  "Solo series",
		"web.note.svgStage.svgLabel":    "SVG Stage",
		"web.note.widget.faultTitle":    "Widget Fault",
		"web.note.widget.timeoutError":  "Widget execution timed out (exceeded CPU budget)",
		"web.note.widget.oomError":      "Widget exceeded memory limit (16 MiB sandbox cap)",
		"web.note.widget.emptySource":   "Widget source is empty",
		"web.note.widget.resetState":    "Reset state",
		"web.note.widget.askAgentFix":   "Ask agent to fix",
		"web.base.rich.imageMissing":    "Image unavailable",
		"web.base.rich.attachmentLabel": "Attachment",
		"shared.status.backlog":         "Backlog",
		"shared.status.todo":            "Todo",
		"shared.status.in_progress":     "In Progress",
		"shared.status.in_review":       "In Review",
		"shared.status.done":            "Done",
		"shared.status.canceled":        "Canceled",
	},
}

// I18nOption configures a VvI18n instance.
type I18nOption func(*VvI18n)

// WithDefaultLocale sets the initial active locale ("zh" or "en").
func WithDefaultLocale(locale string) I18nOption {
	return func(v *VvI18n) {
		if norm := normalizeLocale(locale); norm != "" {
			v.locale = norm
		}
	}
}

// WithLookup installs a custom LocaleLookup hook (e.g. bound to internal/core catalogs)
// consulted before built-in rich catalogs.
func WithLookup(fn LocaleLookup) I18nOption {
	return func(v *VvI18n) {
		v.customLookup = fn
	}
}

// WithFallbackLookup installs a secondary LocaleLookup hook consulted after built-in rich catalogs
// (ideal for binding internal/core's CatalogKeys or TIn without overriding rich web.* entries).
func WithFallbackLookup(fn LocaleLookup) I18nOption {
	return func(v *VvI18n) {
		v.fallbackLookup = fn
	}
}

// WithCatalog registers additional message templates for a locale.
func WithCatalog(locale string, entries map[string]string) I18nOption {
	return func(v *VvI18n) {
		norm := normalizeLocale(locale)
		if norm == "" || len(entries) == 0 {
			return
		}
		if v.extra[norm] == nil {
			v.extra[norm] = make(map[string]string, len(entries))
		}
		for k, val := range entries {
			v.extra[norm][k] = val
		}
	}
}

// WithLocaleFS loads flattened `<locale>/*.json` catalogs from an fs.FS (such as internal/core/locales).
func WithLocaleFS(fsys fs.FS) I18nOption {
	return func(v *VvI18n) {
		if fsys == nil {
			return
		}
		for _, lang := range []string{"zh", "en"} {
			entries, err := fs.ReadDir(fsys, lang)
			if err != nil {
				continue
			}
			if v.extra[lang] == nil {
				v.extra[lang] = make(map[string]string)
			}
			for _, ent := range entries {
				if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
					continue
				}
				ns := strings.TrimSuffix(ent.Name(), ".json")
				raw, err := fs.ReadFile(fsys, lang+"/"+ent.Name())
				if err != nil {
					continue
				}
				flattenLocaleJSON(ns, raw, v.extra[lang])
			}
		}
	}
}

// WithLocaleDir loads flattened `<dir>/<locale>/*.json` catalogs from disk (e.g. `internal/core/locales`).
func WithLocaleDir(dir string) I18nOption {
	return func(v *VvI18n) {
		if strings.TrimSpace(dir) == "" {
			return
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			return
		}
		WithLocaleFS(os.DirFS(abs))(v)
	}
}

// WithFallbackChain overrides the fallback locale order (default: [locale, "zh"]).
func WithFallbackChain(locales ...string) I18nOption {
	return func(v *VvI18n) {
		var chain []string
		for _, loc := range locales {
			if norm := normalizeLocale(loc); norm != "" {
				chain = append(chain, norm)
			}
		}
		if len(chain) > 0 {
			v.fallbacks = chain
		}
	}
}

func flattenLocaleJSON(prefix string, raw json.RawMessage, out map[string]string) {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		out[prefix] = s
		return
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err == nil {
		for k, val := range obj {
			flattenLocaleJSON(prefix+"."+k, val, out)
		}
	}
}

// VvI18n provides synchronous locale resolution ("zh"/"en"), ICU interpolation,
// fallback chain lookup, and clean binding hooks for internal/core catalogs.
type VvI18n struct {
	mu             sync.RWMutex
	locale         string
	fallbacks      []string
	customLookup   LocaleLookup
	fallbackLookup LocaleLookup
	extra          map[string]map[string]string
}

var defaultI18n = NewVvI18n()

// DefaultI18n returns the shared default VvI18n instance.
func DefaultI18n() *VvI18n { return defaultI18n }

// BindDefaultI18nLookup attaches a core LocaleLookup (e.g., from internal/core) to DefaultI18n().
func BindDefaultI18nLookup(fn LocaleLookup) {
	defaultI18n.SetFallbackLookup(fn)
}

// NewVvI18n constructs a new VvI18n instance with built-in rich catalogs and optional hooks.
func NewVvI18n(opts ...I18nOption) *VvI18n {
	v := &VvI18n{
		locale:    "zh",
		fallbacks: []string{"zh"},
		extra:     make(map[string]map[string]string),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(v)
		}
	}
	return v
}

func normalizeLocale(locale string) string {
	l := strings.ToLower(strings.TrimSpace(locale))
	if l == "" {
		return ""
	}
	if strings.HasPrefix(l, "zh") {
		return "zh"
	}
	if strings.HasPrefix(l, "en") {
		return "en"
	}
	return l
}

// SetLocale updates the active locale on v.
func (v *VvI18n) SetLocale(locale string) {
	norm := normalizeLocale(locale)
	if norm == "" {
		return
	}
	v.mu.Lock()
	v.locale = norm
	v.mu.Unlock()
}

// Locale returns the active locale on v ("zh" or "en").
func (v *VvI18n) Locale() string {
	v.mu.RLock()
	l := v.locale
	v.mu.RUnlock()
	return l
}

// SetFallbackLookup updates the secondary LocaleLookup hook on v.
func (v *VvI18n) SetFallbackLookup(fn LocaleLookup) {
	v.mu.Lock()
	v.fallbackLookup = fn
	v.mu.Unlock()
}

func (v *VvI18n) lookupSingleLocale(locale, key string) (string, bool) {
	v.mu.RLock()
	custom := v.customLookup
	fallback := v.fallbackLookup
	var extraVal string
	var hasExtra bool
	if m := v.extra[locale]; m != nil {
		extraVal, hasExtra = m[key]
	}
	v.mu.RUnlock()

	if custom != nil {
		if tpl, ok := custom(locale, key); ok {
			return tpl, true
		}
	}
	if hasExtra {
		return extraVal, true
	}
	if m := builtinRichCatalogs[locale]; m != nil {
		if tpl, ok := m[key]; ok {
			return tpl, true
		}
	}
	if fallback != nil {
		if tpl, ok := fallback(locale, key); ok {
			return tpl, true
		}
	}
	return "", false
}

// Lookup resolves a raw template string for (locale, key), walking the fallback chain
// (requested locale -> configured fallbacks, defaulting to "zh").
func (v *VvI18n) Lookup(locale, key string) (string, bool) {
	norm := normalizeLocale(locale)
	if norm == "" {
		norm = v.Locale()
	}
	if tpl, ok := v.lookupSingleLocale(norm, key); ok {
		return tpl, true
	}
	v.mu.RLock()
	fallbacks := v.fallbacks
	v.mu.RUnlock()
	for _, fb := range fallbacks {
		if fb == norm {
			continue
		}
		if tpl, ok := v.lookupSingleLocale(fb, key); ok {
			return tpl, true
		}
	}
	return "", false
}

// Format interpolates ICU placeholders ({name}, {n, plural, ...}, select, selectordinal) in template.
func (v *VvI18n) Format(template string, params ...I18nParam) string {
	if len(params) == 0 {
		return template
	}
	return FormatMessage(template, params...)
}

// Translate looks up key in locale (falling back to "zh", then key) and interpolates params.
func (v *VvI18n) Translate(locale, key string, params ...I18nParam) string {
	tpl, ok := v.Lookup(locale, key)
	if !ok {
		tpl = key
	}
	return v.Format(tpl, params...)
}

// T translates key using v's active locale and interpolates params.
func (v *VvI18n) T(key string, params ...I18nParam) string {
	return v.Translate(v.Locale(), key, params...)
}

// TranslateJSON translates key in locale, optionally interpolating a JSON object of
// primitive parameters (string, number, or boolean). Empty, "{}", or malformed JSON
// gracefully falls back to zero parameters without failing.
func (v *VvI18n) TranslateJSON(locale, key, paramsJSON string) string {
	trimmed := strings.TrimSpace(paramsJSON)
	if trimmed == "" || trimmed == "{}" {
		return v.Translate(locale, key)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil || len(raw) == 0 {
		return v.Translate(locale, key)
	}
	params := make([]I18nParam, 0, len(raw))
	for k, rawVal := range raw {
		if p, ok := decodeJSONI18nParam(k, rawVal); ok {
			params = append(params, p)
		}
	}
	return v.Translate(locale, key, params...)
}

func decodeJSONI18nParam(key string, raw json.RawMessage) (I18nParam, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return I18nParam{}, false
	}
	switch trimmed[0] {
	case '"':
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			return PStr(key, s), true
		}
	case 't', 'f':
		var b bool
		if err := json.Unmarshal(raw, &b); err == nil {
			return PBool(key, b), true
		}
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		var f float64
		if err := json.Unmarshal(raw, &f); err == nil {
			return PFloat(key, f), true
		}
	}
	return I18nParam{}, false
}

// TranslateJSON translates key in locale using DefaultI18n().
func TranslateJSON(locale, key, paramsJSON string) string {
	return defaultI18n.TranslateJSON(locale, key, paramsJSON)
}

// --- Pure-Go ICU MessageFormat parser & formatter ---

type icuPart struct {
	isPlace bool
	text    string
	name    string
	kind    string
	cases   []icuCase
}

type icuCase struct {
	key  string
	body []icuPart
}

type icuParser struct {
	s []rune
	i int
}

func (p *icuParser) parts(until rune) []icuPart {
	var out []icuPart
	var buf strings.Builder
	for p.i < len(p.s) && p.s[p.i] != until {
		if p.s[p.i] != '{' {
			buf.WriteRune(p.s[p.i])
			p.i++
			continue
		}
		if pl, ok := p.placeholder(); ok {
			if buf.Len() > 0 {
				out = append(out, icuPart{text: buf.String()})
				buf.Reset()
			}
			out = append(out, pl)
		} else {
			buf.WriteRune(p.s[p.i])
			p.i++
		}
	}
	if buf.Len() > 0 {
		out = append(out, icuPart{text: buf.String()})
	}
	return out
}

func (p *icuParser) skipSpaces() {
	for p.i < len(p.s) && unicode.IsSpace(p.s[p.i]) {
		p.i++
	}
}

func (p *icuParser) placeholder() (icuPart, bool) {
	start := p.i
	p.i++
	p.skipSpaces()
	nameStart := p.i
	for p.i < len(p.s) && (unicode.IsLetter(p.s[p.i]) || unicode.IsDigit(p.s[p.i]) || p.s[p.i] == '_' || p.s[p.i] == '$') {
		p.i++
	}
	if p.i == nameStart || (p.s[nameStart] >= '0' && p.s[nameStart] <= '9') {
		p.i = start
		return icuPart{}, false
	}
	name := string(p.s[nameStart:p.i])
	p.skipSpaces()
	if p.i < len(p.s) && p.s[p.i] == '}' {
		p.i++
		return icuPart{isPlace: true, name: name}, true
	}
	if p.i >= len(p.s) || p.s[p.i] != ',' {
		p.i = start
		return icuPart{}, false
	}
	p.i++
	p.skipSpaces()
	end := min(p.i+16, len(p.s))
	rest := string(p.s[p.i:end])
	kind := ""
	for _, k := range []string{"selectordinal", "plural", "select"} {
		if strings.HasPrefix(rest, k) {
			kind = k
			break
		}
	}
	if kind == "" {
		p.i = start
		return icuPart{}, false
	}
	p.i += len(kind)
	p.skipSpaces()
	if p.i >= len(p.s) || p.s[p.i] != ',' {
		p.i = start
		return icuPart{}, false
	}
	p.i++
	var cases []icuCase
	for {
		p.skipSpaces()
		keyStart := p.i
		for p.i < len(p.s) && !unicode.IsSpace(p.s[p.i]) && p.s[p.i] != '{' && p.s[p.i] != '}' {
			p.i++
		}
		if p.i == keyStart {
			break
		}
		key := string(p.s[keyStart:p.i])
		p.skipSpaces()
		if p.i >= len(p.s) || p.s[p.i] != '{' {
			p.i = start
			return icuPart{}, false
		}
		p.i++
		body := p.parts('}')
		if p.i < len(p.s) {
			p.i++
		}
		cases = append(cases, icuCase{key: key, body: body})
	}
	for p.i < len(p.s) && p.s[p.i] == ' ' {
		p.i++
	}
	if p.i >= len(p.s) || p.s[p.i] != '}' {
		p.i = start
		return icuPart{}, false
	}
	p.i++
	return icuPart{isPlace: true, name: name, kind: kind, cases: cases}, true
}

func pluralEn(n float64) string {
	if n == 1.0 {
		return "one"
	}
	return "other"
}

func ordinalEn(n float64) string {
	if math.Trunc(n) != n {
		return "other"
	}
	i := int64(math.Abs(n))
	m10, m100 := i%10, i%100
	switch {
	case m10 == 1 && m100 != 11:
		return "one"
	case m10 == 2 && m100 != 12:
		return "two"
	case m10 == 3 && m100 != 13:
		return "few"
	default:
		return "other"
	}
}

func renderICUParts(parts []icuPart, params []I18nParam, count *float64) string {
	var out strings.Builder
	lookup := func(name string) (I18nValue, bool) {
		for _, p := range params {
			if p.Key == name {
				return p.Value, true
			}
		}
		return I18nValue{}, false
	}
	for _, p := range parts {
		if !p.isPlace {
			if count != nil {
				out.WriteString(strings.ReplaceAll(p.text, "#", FloatVal(*count).String()))
			} else {
				out.WriteString(p.text)
			}
			continue
		}
		if p.kind == "" {
			if v, ok := lookup(p.name); ok {
				out.WriteString(v.String())
			} else {
				out.WriteString("{" + p.name + "}")
			}
			continue
		}
		v, hasV := lookup(p.name)
		counted := p.kind != "select"
		number := math.NaN()
		if hasV {
			switch v.kind {
			case 1:
				number = v.num
			case 0:
				if f, err := strconv.ParseFloat(v.str, 64); err == nil {
					number = f
				}
			case 2:
				if v.b {
					number = 1
				} else {
					number = 0
				}
			}
		}
		var key string
		if counted {
			exact := fmt.Sprintf("=%s", FloatVal(number).String())
			foundExact := false
			if hasV && v.kind == 1 {
				for _, c := range p.cases {
					if c.key == exact {
						foundExact = true
						break
					}
				}
			}
			if foundExact {
				key = exact
			} else if p.kind == "selectordinal" {
				key = ordinalEn(number)
			} else {
				key = pluralEn(number)
			}
		} else if hasV {
			key = v.String()
		} else {
			key = "undefined"
		}
		var chosen []icuPart
		for _, c := range p.cases {
			if c.key == key {
				chosen = c.body
				break
			}
		}
		if chosen == nil {
			for _, c := range p.cases {
				if c.key == "other" {
					chosen = c.body
					break
				}
			}
		}
		nextCount := count
		if counted {
			n := number
			nextCount = &n
		}
		out.WriteString(renderICUParts(chosen, params, nextCount))
	}
	return out.String()
}

// FormatMessage fills ICU placeholders: {name}, {n, plural, ...}, selectordinal, select.
func FormatMessage(text string, params ...I18nParam) string {
	p := icuParser{s: []rune(text)}
	parts := p.parts(0)
	return renderICUParts(parts, params, nil)
}
