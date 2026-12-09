package exporthtml

import (
	"fmt"
	"strings"
	"unicode"
)

// Pure-Go safe LaTeX math -> standalone MathML renderer for offline HTML/print export.
// Rejects malformed / unbalanced expressions (returning ok=false) so callers can show the raw
// source box cleanly, matching the Rust ratex fallback semantics.

var mathSymbols = map[string]string{
	// Greek lowercase
	"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "epsilon": "ϵ", "varepsilon": "ε",
	"zeta": "ζ", "eta": "η", "theta": "θ", "vartheta": "ϑ", "iota": "ι", "kappa": "κ",
	"lambda": "λ", "mu": "μ", "nu": "ν", "xi": "ξ", "pi": "π", "varpi": "ϖ",
	"rho": "ρ", "varrho": "ϱ", "sigma": "σ", "varsigma": "ς", "tau": "τ", "upsilon": "υ",
	"phi": "ϕ", "varphi": "φ", "chi": "χ", "psi": "ψ", "omega": "ω",
	// Greek uppercase
	"Gamma": "Γ", "Delta": "Δ", "Theta": "Θ", "Lambda": "Λ", "Xi": "Ξ", "Pi": "Π",
	"Sigma": "Σ", "Upsilon": "Υ", "Phi": "Φ", "Psi": "Ψ", "Omega": "Ω",
	// Operators & relations
	"pm": "±", "mp": "∓", "times": "×", "div": "÷", "cdot": "·", "cdots": "⋯", "ldots": "…",
	"dots": "…", "star": "⋆", "circ": "∘", "bullet": "•", "oplus": "⊕", "otimes": "⊗",
	"le": "≤", "leq": "≤", "ge": "≥", "geq": "≥", "neq": "≠", "ne": "≠", "approx": "≈",
	"equiv": "≡", "sim": "∼", "simeq": "≃", "cong": "≅", "propto": "∝", "ll": "≪", "gg": "≫",
	"in": "∈", "notin": "∉", "ni": "∋", "subset": "⊂", "supset": "⊃", "subseteq": "⊆", "supseteq": "⊇",
	"cup": "∪", "cap": "∩", "emptyset": "∅", "varnothing": "∅",
	"forall": "∀", "exists": "∃", "neg": "¬", "lnot": "¬", "land": "∧", "lor": "∨",
	"to": "→", "rightarrow": "→", "leftarrow": "←", "leftrightarrow": "↔",
	"Rightarrow": "⇒", "Leftarrow": "⇐", "Leftrightarrow": "⇔", "iff": "⇔", "mapsto": "↦",
	"infty": "∞", "partial": "∂", "nabla": "∇", "hbar": "ℏ", "ell": "ℓ", "Re": "ℜ", "Im": "ℑ",
	"sum": "∑", "prod": "∏", "int": "∫", "iint": "∬", "iiint": "∭", "oint": "∮",
	"bigcup": "⋃", "bigcap": "⋂", "bigoplus": "⨁", "bigotimes": "⨂",
	"quad": "\u2001", "qquad": "\u2001\u2001", ",": "\u2009", ";": "\u2005", "!": "",
	" ": " ", "{": "{", "}": "}", "%": "%", "&": "&", "#": "#", "_": "_", "$": "$",
}

var mathFunctions = map[string]struct{}{
	"sin": {}, "cos": {}, "tan": {}, "cot": {}, "sec": {}, "csc": {},
	"arcsin": {}, "arccos": {}, "arctan": {}, "sinh": {}, "cosh": {}, "tanh": {},
	"log": {}, "ln": {}, "exp": {}, "lim": {}, "limsup": {}, "liminf": {},
	"sup": {}, "inf": {}, "min": {}, "max": {}, "arg": {}, "det": {}, "dim": {},
	"gcd": {}, "hom": {}, "ker": {}, "Pr": {}, "deg": {}, "mod": {},
}

// RenderMathHTML parses a LaTeX math expression and returns self-contained MathML HTML
// (`<math xmlns="http://www.w3.org/1998/Math/MathML" display="...">...</math>`).
// Returns ("", false) when the expression is empty or has unbalanced braces / missing arguments.
func RenderMathHTML(tex string, display bool) (string, bool) {
	trimmed := strings.TrimSpace(tex)
	if trimmed == "" {
		return "", false
	}
	p := &mathParser{src: []rune(trimmed)}
	body, ok := p.parseSeq(false)
	if !ok || p.pos != len(p.src) {
		return "", false
	}
	mode := "inline"
	if display {
		mode = "block"
	}
	return fmt.Sprintf(`<math xmlns="http://www.w3.org/1998/Math/MathML" display="%s">%s</math>`, mode, body), true
}

type mathParser struct {
	src []rune
	pos int
}

func (p *mathParser) skipSpaces() {
	for p.pos < len(p.src) && unicode.IsSpace(p.src[p.pos]) {
		p.pos++
	}
}

func (p *mathParser) parseSeq(stopAtCloseBrace bool) (string, bool) {
	var out strings.Builder
	for p.pos < len(p.src) {
		p.skipSpaces()
		if p.pos >= len(p.src) {
			break
		}
		ch := p.src[p.pos]
		if ch == '}' {
			if stopAtCloseBrace {
				p.pos++
				return out.String(), true
			}
			return "", false
		}
		atom, ok := p.parseScriptedAtom()
		if !ok {
			return "", false
		}
		out.WriteString(atom)
	}
	if stopAtCloseBrace {
		return "", false
	}
	return out.String(), true
}

func (p *mathParser) parseScriptedAtom() (string, bool) {
	base, ok := p.parseAtom()
	if !ok {
		return "", false
	}
	var sub, sup string
	hasSub, hasSup := false, false
	for {
		p.skipSpaces()
		if p.pos >= len(p.src) {
			break
		}
		if p.src[p.pos] == '_' && !hasSub {
			p.pos++
			arg, ok := p.parseArg()
			if !ok {
				return "", false
			}
			sub = arg
			hasSub = true
			continue
		}
		if p.src[p.pos] == '^' && !hasSup {
			p.pos++
			arg, ok := p.parseArg()
			if !ok {
				return "", false
			}
			sup = arg
			hasSup = true
			continue
		}
		break
	}
	switch {
	case hasSub && hasSup:
		return fmt.Sprintf("<msubsup>%s%s%s</msubsup>", base, sub, sup), true
	case hasSub:
		return fmt.Sprintf("<msub>%s%s</msub>", base, sub), true
	case hasSup:
		return fmt.Sprintf("<msup>%s%s</msup>", base, sup), true
	default:
		return base, true
	}
}

func (p *mathParser) parseArg() (string, bool) {
	p.skipSpaces()
	if p.pos >= len(p.src) {
		return "", false
	}
	if p.src[p.pos] == '{' {
		p.pos++
		inner, ok := p.parseSeq(true)
		if !ok {
			return "", false
		}
		return "<mrow>" + inner + "</mrow>", true
	}
	return p.parseAtom()
}

func (p *mathParser) parseAtom() (string, bool) {
	p.skipSpaces()
	if p.pos >= len(p.src) {
		return "", false
	}
	ch := p.src[p.pos]
	switch ch {
	case '{':
		p.pos++
		inner, ok := p.parseSeq(true)
		if !ok {
			return "", false
		}
		return "<mrow>" + inner + "</mrow>", true
	case '}':
		return "", false
	case '\\':
		return p.parseCommand()
	case '^', '_':
		// Bare script without base: attach to empty mrow.
		return "<mrow></mrow>", true
	}

	// Numbers
	if ch >= '0' && ch <= '9' {
		start := p.pos
		for p.pos < len(p.src) && ((p.src[p.pos] >= '0' && p.src[p.pos] <= '9') || p.src[p.pos] == '.') {
			p.pos++
		}
		return "<mn>" + escapeXML(string(p.src[start:p.pos])) + "</mn>", true
	}
	// Letters / identifiers
	if unicode.IsLetter(ch) {
		p.pos++
		return "<mi>" + escapeXML(string(ch)) + "</mi>", true
	}
	// Operators / punctuation
	p.pos++
	return "<mo>" + escapeXML(string(ch)) + "</mo>", true
}

func (p *mathParser) parseCommand() (string, bool) {
	p.pos++ // skip '\'
	if p.pos >= len(p.src) {
		return "", false
	}
	var cmd string
	if unicode.IsLetter(p.src[p.pos]) {
		start := p.pos
		for p.pos < len(p.src) && unicode.IsLetter(p.src[p.pos]) {
			p.pos++
		}
		cmd = string(p.src[start:p.pos])
	} else {
		cmd = string(p.src[p.pos])
		p.pos++
	}

	switch cmd {
	case "frac", "dfrac", "tfrac":
		num, ok := p.parseArg()
		if !ok {
			return "", false
		}
		den, ok := p.parseArg()
		if !ok {
			return "", false
		}
		return fmt.Sprintf("<mfrac>%s%s</mfrac>", num, den), true

	case "sqrt":
		p.skipSpaces()
		var index string
		if p.pos < len(p.src) && p.src[p.pos] == '[' {
			p.pos++
			start := p.pos
			for p.pos < len(p.src) && p.src[p.pos] != ']' {
				p.pos++
			}
			if p.pos >= len(p.src) {
				return "", false
			}
			idxSrc := string(p.src[start:p.pos])
			p.pos++
			subP := &mathParser{src: []rune(idxSrc)}
			rendered, ok := subP.parseSeq(false)
			if !ok {
				return "", false
			}
			index = "<mrow>" + rendered + "</mrow>"
		}
		radicand, ok := p.parseArg()
		if !ok {
			return "", false
		}
		if index != "" {
			return fmt.Sprintf("<mroot>%s%s</mroot>", radicand, index), true
		}
		return fmt.Sprintf("<msqrt>%s</msqrt>", radicand), true

	case "text", "textrm", "mathrm", "operatorname":
		raw, ok := p.parseRawBracedText()
		if !ok {
			return "", false
		}
		return "<mtext>" + escapeXML(raw) + "</mtext>", true

	case "mathbf", "boldsymbol":
		arg, ok := p.parseArg()
		if !ok {
			return "", false
		}
		return `<mstyle mathvariant="bold">` + arg + "</mstyle>", true

	case "mathbb":
		arg, ok := p.parseArg()
		if !ok {
			return "", false
		}
		return `<mstyle mathvariant="double-struck">` + arg + "</mstyle>", true

	case "mathcal":
		arg, ok := p.parseArg()
		if !ok {
			return "", false
		}
		return `<mstyle mathvariant="script">` + arg + "</mstyle>", true

	case "overline", "bar":
		arg, ok := p.parseArg()
		if !ok {
			return "", false
		}
		return fmt.Sprintf("<mover accent=\"true\">%s<mo>‾</mo></mover>", arg), true

	case "hat":
		arg, ok := p.parseArg()
		if !ok {
			return "", false
		}
		return fmt.Sprintf("<mover accent=\"true\">%s<mo>^</mo></mover>", arg), true

	case "vec":
		arg, ok := p.parseArg()
		if !ok {
			return "", false
		}
		return fmt.Sprintf("<mover accent=\"true\">%s<mo>→</mo></mover>", arg), true

	case "left", "right":
		p.skipSpaces()
		if p.pos >= len(p.src) {
			return "", false
		}
		delim := p.src[p.pos]
		p.pos++
		if delim == '.' {
			return "", true
		}
		if delim == '\\' && p.pos < len(p.src) {
			next := p.src[p.pos]
			p.pos++
			return `<mo stretchy="true">` + escapeXML(string(next)) + "</mo>", true
		}
		return `<mo stretchy="true">` + escapeXML(string(delim)) + "</mo>", true

	case "\\":
		return "<mspace linebreak=\"newline\"/>", true
	}

	if sym, ok := mathSymbols[cmd]; ok {
		if sym == "" {
			return "", true
		}
		return "<mo>" + escapeXML(sym) + "</mo>", true
	}
	if _, ok := mathFunctions[cmd]; ok {
		return "<mi>" + escapeXML(cmd) + "</mi>", true
	}
	return "<mi>" + escapeXML("\\"+cmd) + "</mi>", true
}

func (p *mathParser) parseRawBracedText() (string, bool) {
	p.skipSpaces()
	if p.pos >= len(p.src) || p.src[p.pos] != '{' {
		return "", false
	}
	p.pos++
	depth := 1
	start := p.pos
	for p.pos < len(p.src) && depth > 0 {
		switch p.src[p.pos] {
		case '{':
			depth++
		case '}':
			depth--
		}
		if depth > 0 {
			p.pos++
		}
	}
	if depth != 0 {
		return "", false
	}
	out := string(p.src[start:p.pos])
	p.pos++ // consume closing '}'
	return out, true
}
