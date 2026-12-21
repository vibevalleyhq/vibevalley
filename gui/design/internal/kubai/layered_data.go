// Copyright (c) 2026 Kubai087 and the Kubai Icons contributors (MIT License)
// Copyright (c) 2026 yldm-tech (MIT License)
package kubai

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"sync"
)

// Family decodes a Kubai layered icon family blob once on first use.
type LayeredFamily struct {
	once  sync.Once
	icons map[string]*LayeredIcon
}

// Icon returns the named layered icon from the family blob.
func (f *LayeredFamily) Icon(data, name string) *LayeredIcon {
	f.once.Do(func() { f.icons = decodeFamily(data) })
	return f.icons[name]
}

type iconData struct {
	Tone      string     `json:"tone"`
	Tap       bool       `json:"tap"`
	Templates []template `json:"templates"`
	Tracks    []layeredTrack    `json:"tracks"`
}

type template struct {
	Text []string `json:"text"`
	Refs []int    `json:"refs"`
}

type layeredTrack struct {
	Active bool        `json:"active"`
	Out    bool        `json:"out"`
	Keys   [][]float64 `json:"keys"`
}

func decodeFamily(data string) map[string]*LayeredIcon {
	raw, err := io.ReadAll(flate.NewReader(base64.NewDecoder(base64.StdEncoding, strings.NewReader(strings.ReplaceAll(data, "\n", "")))))
	if err != nil {
		panic("kubai layered: corrupt icon data: " + err.Error())
	}
	var m map[string]iconData
	if err := json.NewDecoder(bytes.NewReader(raw)).Decode(&m); err != nil {
		panic("kubai layered: corrupt icon data: " + err.Error())
	}
	out := make(map[string]*LayeredIcon, len(m))
	for name, d := range m {
		out[name] = &LayeredIcon{name: name, tone: d.Tone, tap: d.Tap, templates: d.Templates, tracks: d.Tracks}
	}
	return out
}

type layeredPose struct {
	t     int
	slots []float64
}

func (tr *layeredTrack) at(v float64) layeredPose {
	keys := tr.Keys
	v = min(max(v, 0), 1)
	i := 1
	for i < len(keys)-1 && keys[i][0] < v {
		i++
	}
	a, b := keys[i-1], keys[i]
	span := b[0] - a[0]
	k := 0.0
	if span > 0 {
		k = (v - a[0]) / span
	}
	if a[1] != b[1] {
		if k < 0.5 {
			return layeredPose{t: int(a[1]), slots: a[2:]}
		}
		return layeredPose{t: int(b[1]), slots: b[2:]}
	}
	return layeredPose{t: int(a[1]), slots: lerp(a[2:], b[2:], k)}
}

func lerp(a, b []float64, k float64) []float64 {
	out := make([]float64, len(a))
	for i := range a {
		out[i] = a[i] + (b[i]-a[i])*k
	}
	return out
}

func (t *template) render(slots []float64) string {
	var sb strings.Builder
	sb.WriteString(t.Text[0])
	var buf [24]byte
	for i, r := range t.Refs {
		sb.Write(fmtNum(buf[:0], slots[r]))
		sb.WriteString(t.Text[i+1])
	}
	return sb.String()
}

const (
	layerPlain  = '\x1e'
	layerShadow = '\x1f'
)

type layer struct {
	body   string
	shadow bool
}

func splitLayers(m string) (defs string, ls []layer) {
	i := strings.IndexAny(m, string([]rune{layerPlain, layerShadow}))
	if i < 0 {
		return "", []layer{{body: m}}
	}
	defs = m[:i]
	for rest := m[i:]; rest != ""; {
		shadow := rest[0] == layerShadow
		rest = rest[1:]
		j := strings.IndexAny(rest, string([]rune{layerPlain, layerShadow}))
		if j < 0 {
			j = len(rest)
		}
		ls = append(ls, layer{body: rest[:j], shadow: shadow})
		rest = rest[j:]
	}
	return defs, ls
}

func whole(m string) string {
	return strings.Map(func(r rune) rune {
		if r == layerPlain || r == layerShadow {
			return -1
		}
		return r
	}, m)
}

func fmtNum(b []byte, n float64) []byte {
	b = strconv.AppendFloat(b, float64(int64(n*1000+copysignHalf(n)))/1000, 'f', -1, 64)
	return b
}

func copysignHalf(n float64) float64 {
	if n < 0 {
		return -0.5
	}
	return 0.5
}
