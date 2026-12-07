package core

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

//go:embed locales/zh/*.json locales/en/*.json
var localesFS embed.FS

// I18nValue is a typed ICU MessageFormat parameter value.
type I18nValue struct {
	kind uint8 // 0=string, 1=num, 2=bool
	str  string
	num  float64
	b    bool
}

func StrVal(s string) I18nValue    { return I18nValue{kind: 0, str: s} }
func IntVal(n int64) I18nValue     { return I18nValue{kind: 1, num: float64(n)} }
func FloatVal(n float64) I18nValue { return I18nValue{kind: 1, num: n} }
func BoolVal(b bool) I18nValue     { return I18nValue{kind: 2, b: b} }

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

type I18nParam struct {
	Key   string
	Value I18nValue
}

func PStr(k, v string) I18nParam           { return I18nParam{Key: k, Value: StrVal(v)} }
func PInt(k string, v int64) I18nParam     { return I18nParam{Key: k, Value: IntVal(v)} }
func PFloat(k string, v float64) I18nParam { return I18nParam{Key: k, Value: FloatVal(v)} }
func PBool(k string, v bool) I18nParam     { return I18nParam{Key: k, Value: BoolVal(v)} }

var (
	i18nTablesOnce sync.Once
	i18nTables     map[string]map[string]string

	localeMu  sync.RWMutex
	curLocale = "zh"
)

func loadI18nTables() map[string]map[string]string {
	i18nTablesOnce.Do(func() {
		out := map[string]map[string]string{
			"zh": {},
			"en": {},
		}
		for _, lang := range []string{"zh", "en"} {
			dir := "locales/" + lang
			entries, err := fs.ReadDir(localesFS, dir)
			if err != nil {
				continue
			}
			dst := out[lang]
			for _, ent := range entries {
				if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
					continue
				}
				ns := strings.TrimSuffix(ent.Name(), ".json")
				raw, err := fs.ReadFile(localesFS, dir+"/"+ent.Name())
				if err != nil {
					continue
				}
				flattenLocaleJSON(ns, raw, dst)
			}
		}
		i18nTables = out
	})
	return i18nTables
}

func flattenLocaleJSON(prefix string, raw json.RawMessage, out map[string]string) {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		out[prefix] = s
		return
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err == nil {
		for k, v := range obj {
			flattenLocaleJSON(prefix+"."+k, v, out)
		}
	}
}

// SetLocale sets the process-wide default locale ("zh" or "en").
func SetLocale(locale string) {
	localeMu.Lock()
	curLocale = locale
	localeMu.Unlock()
}

// Locale returns the current default locale ("zh" or "en").
func Locale() string {
	localeMu.RLock()
	l := curLocale
	localeMu.RUnlock()
	return l
}

// T translates key in the current locale (falling back to zh, then key) and formats placeholders.
func T(key string, params ...I18nParam) string {
	return TIn(Locale(), key, params...)
}

// TIn translates key in an explicit locale without touching process-wide state.
func TIn(locale, key string, params ...I18nParam) string {
	tables := loadI18nTables()
	text := key
	if m, ok := tables[locale]; ok {
		if v, found := m[key]; found {
			text = v
		} else if zh, ok := tables["zh"]; ok {
			if v, found := zh[key]; found {
				text = v
			}
		}
	} else if zh, ok := tables["zh"]; ok {
		if v, found := zh[key]; found {
			text = v
		}
	}
	if len(params) == 0 {
		return text
	}
	return FormatMessage(text, params...)
}

// Maybe returns the raw template for key in the current locale (or zh fallback), or ("", false).
func Maybe(key string) (string, bool) {
	tables := loadI18nTables()
	if m, ok := tables[Locale()]; ok {
		if v, found := m[key]; found {
			return v, true
		}
	}
	if zh, ok := tables["zh"]; ok {
		if v, found := zh[key]; found {
			return v, true
		}
	}
	return "", false
}

// I18nList joins items using the active locale's list separator.
func I18nList(items []string) string {
	return strings.Join(items, T("shared.join.separator"))
}

// CatalogKeys returns all keys loaded for a given locale.
func CatalogKeys(locale string) map[string]string {
	tables := loadI18nTables()
	src := tables[locale]
	cp := make(map[string]string, len(src))
	for k, v := range src {
		cp[k] = v
	}
	return cp
}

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
	end := p.i + 16
	if end > len(p.s) {
		end = len(p.s)
	}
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
