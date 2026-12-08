package env

import (
	"encoding/xml"
	"io"
	"strings"
)

// XMLEscape escapes special XML characters.
func XMLEscape(raw string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(raw))
	return b.String()
}

type PlistValue struct {
	IsBool bool
	Str    string
	Bool   bool
}

type PlistDict struct {
	fields map[string]PlistValue
}

func ParsePlistDict(xmlText string) PlistDict {
	fields := make(map[string]PlistValue)
	dec := xml.NewDecoder(strings.NewReader(xmlText))
	dictDepth := 0
	var currentKey string
	hasKey := false

	for {
		tok, err := dec.Token()
		if err == io.EOF || err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "dict":
				dictDepth++
			case "key":
				if dictDepth <= 1 {
					var k string
					if err := dec.DecodeElement(&k, &t); err == nil {
						currentKey = strings.TrimSpace(k)
						hasKey = true
					}
				}
			case "string":
				if dictDepth <= 1 && hasKey {
					var v string
					if err := dec.DecodeElement(&v, &t); err == nil {
						fields[currentKey] = PlistValue{Str: v}
					}
					hasKey = false
				}
			case "true":
				if dictDepth <= 1 && hasKey {
					fields[currentKey] = PlistValue{IsBool: true, Bool: true}
					hasKey = false
				}
				_ = dec.Skip()
			case "false":
				if dictDepth <= 1 && hasKey {
					fields[currentKey] = PlistValue{IsBool: true, Bool: false}
					hasKey = false
				}
				_ = dec.Skip()
			default:
				if dictDepth <= 1 && hasKey {
					hasKey = false
				}
			}
		case xml.EndElement:
			if t.Name.Local == "dict" && dictDepth > 0 {
				dictDepth--
			}
		}
	}
	return PlistDict{fields: fields}
}

func (d PlistDict) String(key string) (string, bool) {
	v, ok := d.fields[key]
	if !ok || v.IsBool {
		return "", false
	}
	return v.Str, true
}

func (d PlistDict) Bool(key string) bool {
	v, ok := d.fields[key]
	return ok && v.IsBool && v.Bool
}

func PlistString(xmlText, key string) (string, bool) {
	d := ParsePlistDict(xmlText)
	v, ok := d.String(key)
	if !ok {
		return "", false
	}
	return strings.TrimSpace(v), true
}

func PlistVersion(xmlText string) (string, bool) {
	if v, ok := PlistString(xmlText, "VibeValleyVersion"); ok {
		return v, true
	}
	return PlistString(xmlText, "CFBundleShortVersionString")
}
