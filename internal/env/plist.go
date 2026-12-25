package env

import (
	"encoding/xml"
	"io"
	"strings"
)

type plistValue struct {
	IsBool bool
	Str    string
	Bool   bool
}

type plistDict struct {
	fields map[string]plistValue
}

func parsePlistDict(xmlText string) plistDict {
	fields := make(map[string]plistValue)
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
						fields[currentKey] = plistValue{Str: v}
					}
					hasKey = false
				}
			case "true":
				if dictDepth <= 1 && hasKey {
					fields[currentKey] = plistValue{IsBool: true, Bool: true}
					hasKey = false
				}
				_ = dec.Skip()
			case "false":
				if dictDepth <= 1 && hasKey {
					fields[currentKey] = plistValue{IsBool: true, Bool: false}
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
	return plistDict{fields: fields}
}

func (d plistDict) String(key string) (string, bool) {
	v, ok := d.fields[key]
	if !ok || v.IsBool {
		return "", false
	}
	return v.Str, true
}

func plistStringImpl(xmlText, key string) (string, bool) {
	d := parsePlistDict(xmlText)
	v, ok := d.String(key)
	if !ok {
		return "", false
	}
	return strings.TrimSpace(v), true
}

func plistVersionImpl(xmlText string) (string, bool) {
	if v, ok := PlistString(xmlText, "VibeValleyVersion"); ok {
		return v, true
	}
	return PlistString(xmlText, "CFBundleShortVersionString")
}
