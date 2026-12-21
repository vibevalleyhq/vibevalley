// Copyright (c) 2026 Kubai087 and the Kubai Icons contributors (MIT License)
// Copyright (c) 2026 yldm-tech (MIT License)
package kubai

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

var pathTokens = regexp.MustCompile(`[a-zA-Z]|-?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?`)
var bendPath = regexp.MustCompile(`@\[([^\]]+)\]([^"]*)`)

// Apply the same coordinate scaling as scalePath in line-motion.js. In
// particular an arc reverses its sweep when exactly one axis flips.
func bend(svg string, l layers) string {
	return bendPath.ReplaceAllStringFunc(svg, func(slot string) string {
		key, d, _ := strings.Cut(slot[2:], "]")
		v := l[key]
		x, y := v.g("gx", 1), v.g("gy", 1)
		if x == 1 && y == 1 {
			return d
		}
		var b strings.Builder
		var cmd string
		var rel bool
		index := 0
		for _, token := range pathTokens.FindAllString(d, -1) {
			if c := token[0]; c >= 'A' {
				b.WriteString(token)
				cmd = strings.ToLower(token)
				rel = cmd == token
				index = 0
				continue
			}
			z, err := strconv.ParseFloat(token, 64)
			if err != nil {
				panic(err)
			}
			if index > 0 {
				b.WriteByte(' ')
			}
			j := index % 7
			switch {
			case cmd == "a" && j < 5:
				switch j {
				case 0:
					z *= math.Abs(x)
				case 1:
					z *= math.Abs(y)
				case 4:
					if x*y < 0 {
						z = 1 - z
					}
				}
			default:
				vertical := index%2 == 1
				switch cmd {
				case "a":
					vertical = j == 6
				case "h":
					vertical = false
				case "v":
					vertical = true
				}
				k, o := x, v.g("ox", 12)
				if vertical {
					k, o = y, v.g("oy", 12)
				}
				if rel {
					o = 0
				}
				z = o + (z-o)*k
			}
			b.WriteString(num(z))
			index++
		}
		return b.String()
	})
}
