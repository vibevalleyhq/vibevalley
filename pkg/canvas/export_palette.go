package canvas

const diagramFontSans = "PingFang SC, -apple-system, BlinkMacSystemFont, Helvetica Neue, sans-serif"

type svgColors struct {
	page              string
	side              string
	ink               string
	muted             string
	faint             string
	line              string
	gridMinor         string
	gridMajor         string
	gridDot           string
	tlStart           string
	tlMid             string
	tlEnd             string
	pillBg            string
	pillInk           string
	minorBg           string
	minorBorder       string
	highlightBg       string
	highlightInk      string
	arrowDefault      string
	arrowLabelBg      string
	containerBg       string
	containerBorder   string
	containerHeaderBg string
	tableHeaderBg     string
	shadowColor       string
	shadowOpacity     string
}

var svgColorsLight = svgColors{
	page:              "#fcfcfb",
	side:              "#f6f5f3",
	ink:               "#1c1917",
	muted:             "#5e5852",
	faint:             "#716a64",
	line:              "#ded8ce",
	gridMinor:         "#f2efe9",
	gridMajor:         "#e6e2da",
	gridDot:           "#d6cfc5",
	tlStart:           "#dd6f57",
	tlMid:             "#ec9658",
	tlEnd:             "#e5864c",
	pillBg:            "#d86c51",
	pillInk:           "#fefefe",
	minorBg:           "#fcfcfb",
	minorBorder:       "#d4cdc3",
	highlightBg:       "#e0ebf9",
	highlightInk:      "#2c5ea8",
	arrowDefault:      "#8a8178",
	arrowLabelBg:      "#fcfcfb",
	containerBg:       "#ffffff",
	containerBorder:   "#e5e1db",
	containerHeaderBg: "#ebe6de",
	tableHeaderBg:     "#f3f0eb",
	shadowColor:       "#1c1917",
	shadowOpacity:     "0.09",
}

var svgColorsDark = svgColors{
	page:              "#151413",
	side:              "#1b1a18",
	ink:               "#ecebe8",
	muted:             "#a9a49e",
	faint:             "#8b867f",
	line:              "#3a3732",
	gridMinor:         "#201e1b",
	gridMajor:         "#2b2824",
	gridDot:           "#3b3732",
	tlStart:           "#e48369",
	tlMid:             "#ef9f64",
	tlEnd:             "#e8925c",
	pillBg:            "#d87158",
	pillInk:           "#fcfcfb",
	minorBg:           "#262421",
	minorBorder:       "#524d47",
	highlightBg:       "#263952",
	highlightInk:      "#8ec1f2",
	arrowDefault:      "#9e978f",
	arrowLabelBg:      "#1b1a18",
	containerBg:       "#1d1c19",
	containerBorder:   "#3a3732",
	containerHeaderBg: "#262420",
	tableHeaderBg:     "#23211e",
	shadowColor:       "#000000",
	shadowOpacity:     "0.34",
}

func svgColorsForMode(dark bool) *svgColors {
	if dark {
		return &svgColorsDark
	}
	return &svgColorsLight
}

func fillToneHex(fill WbFill, dark bool) (bg, border, ink string) {
	if dark {
		switch fill {
		case "", FillDefault:
			return "#23211e", "#3e3a35", "#ecebe8"
		case FillSun:
			return "#4a3d1f", "#8a6f2e", "#f9ecc2"
		case FillPeach:
			return "#4d3121", "#9e633f", "#fadbc4"
		case FillLeaf:
			return "#253b25", "#4d7a44", "#d7eec7"
		case FillWater:
			return "#1f344b", "#4a7bad", "#d2e7fc"
		case FillLavender:
			return "#322848", "#7861aa", "#e7defc"
		case FillBerry:
			return "#492825", "#a85b52", "#fad8d2"
		case FillSide:
			return "#1b1a18", "#383530", "#ecebe8"
		default:
			return string(fill), "#4a4640", "#ecebe8"
		}
	}
	switch fill {
	case "", FillDefault:
		return "#fffdf9", "#ded8ce", "#1c1917"
	case FillSun:
		return "#ffe57f", "#e8c456", "#1c1917"
	case FillPeach:
		return "#f9ba7b", "#e29a57", "#1c1917"
	case FillLeaf:
		return "#cce6b6", "#9ac17a", "#1c1917"
	case FillWater:
		return "#cde2f8", "#94bae2", "#1c1917"
	case FillLavender:
		return "#dfd4f8", "#b39de4", "#1c1917"
	case FillBerry:
		return "#f8d0ca", "#de9a90", "#1c1917"
	case FillSide:
		return "#f6f5f3", "#d8d2c7", "#1c1917"
	default:
		return string(fill), "#cfc9bf", "#1c1917"
	}
}

func shapeToneHex(shape ShapeKind, fill WbFill, dark bool) (bg, border, ink string) {
	if shape == ShapeSticky {
		if dark {
			switch fill {
			case FillSun:
				return "#5b4814", "#9d7b22", "#fceeae"
			case FillPeach:
				return "#59351a", "#ab6b39", "#ffe2c7"
			case FillLeaf:
				return "#1f4a24", "#458c4d", "#d7f6d9"
			case FillWater:
				return "#1b3b5c", "#4482bf", "#d8ecff"
			case FillLavender:
				return "#382b59", "#7c63bd", "#e9e0ff"
			case FillBerry:
				return "#542239", "#a64d75", "#ffdce9"
			case FillSide:
				return "#2d2c28", "#47453f", "#ecebe8"
			default:
				return fillToneHex(fill, dark)
			}
		}
		switch fill {
		case FillSun:
			return "#f7d02c", "#e0b918", "#1c1917"
		case FillPeach:
			return "#f8b16e", "#de9450", "#241911"
		case FillLeaf:
			return "#6ed16f", "#55b856", "#152015"
		case FillWater:
			return "#69aef4", "#4f95dc", "#141d26"
		case FillLavender:
			return "#b39bf2", "#957bd9", "#1d172c"
		case FillBerry:
			return "#f080ae", "#d76594", "#23141c"
		case FillSide:
			return "#d8d6d2", "#c5c2bc", "#1c1917"
		default:
			return fillToneHex(fill, dark)
		}
	}
	if shape == ShapePill || shape == ShapeRounded {
		if dark {
			switch fill {
			case FillSide:
				return "#2c2b28", "#45423d", "#ecebe8"
			case FillLavender:
				return "#3d2e66", "#7d64c2", "#efeaff"
			default:
				return fillToneHex(fill, dark)
			}
		}
		switch fill {
		case FillSide:
			return "#d6d5d2", "#c4c2be", "#1c1917"
		case FillLavender:
			return "#b5a2f2", "#947de0", "#1c1917"
		default:
			return fillToneHex(fill, dark)
		}
	}
	return fillToneHex(fill, dark)
}

func presenceHex(color PresenceColor, dark bool) string {
	if dark {
		switch color {
		case PresenceTeal:
			return "#3ab2a4"
		case PresenceBlue:
			return "#6aa6dc"
		case PresenceLeaf:
			return "#8dbb5c"
		case PresenceWheat:
			return "#e5a93c"
		case PresenceLavender:
			return "#b48ef5"
		default:
			return "#d96d3d"
		}
	}
	switch color {
	case PresenceTeal:
		return "#1a7f74"
	case PresenceBlue:
		return "#2c6aa3"
	case PresenceLeaf:
		return "#4d7a2a"
	case PresenceWheat:
		return "#c48b20"
	case PresenceLavender:
		return "#7c52a8"
	default:
		return "#c8561f"
	}
}

// DiagramFontSans is the default sans-serif font stack for canvas text.
const DiagramFontSans = diagramFontSans

// SVGPageHex returns the default page background hex color for light/dark mode.
func SVGPageHex(dark bool) string { return svgColorsForMode(dark).page }
