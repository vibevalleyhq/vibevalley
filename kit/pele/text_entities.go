package pele

import (
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

const namedEntitiesList = "amp:38,lt:60,gt:62,quot:34,apos:39,nbsp:160,shy:173,iexcl:161,cent:162,pound:163,curren:164,yen:165,sect:167," +
	"copy:169,laquo:171,not:172,reg:174,deg:176,plusmn:177,sup2:178,sup3:179,micro:181,para:182,middot:183," +
	"sup1:185,raquo:187,frac14:188,frac12:189,frac34:190,iquest:191,times:215,divide:247,ndash:8211,mdash:8212," +
	"lsquo:8216,rsquo:8217,sbquo:8218,ldquo:8220,rdquo:8221,bdquo:8222,dagger:8224,Dagger:8225,bull:8226," +
	"hellip:8230,permil:8240,prime:8242,Prime:8243,lsaquo:8249,rsaquo:8250,euro:8364,trade:8482,larr:8592," +
	"uarr:8593,rarr:8594,darr:8595,harr:8596,lArr:8656,uArr:8657,rArr:8658,dArr:8659,hArr:8660,forall:8704," +
	"part:8706,exist:8707,empty:8709,nabla:8711,isin:8712,notin:8713,ni:8715,prod:8719,sum:8721,minus:8722," +
	"radic:8730,infin:8734,and:8743,or:8744,cap:8745,cup:8746,int:8747,there4:8756,sim:8764,cong:8773," +
	"asymp:8776,ne:8800,equiv:8801,le:8804,ge:8805,sub:8834,sup:8835,sube:8838,supe:8839,oplus:8853,otimes:8855," +
	"perp:8869,sdot:8901,loz:9674,spades:9824,clubs:9827,hearts:9829,diams:9830,check:10003,cross:10007," +
	"AMP:38,LT:60,GT:62,QUOT:34,lsqb:91,rsqb:93,lcub:123,rcub:125,verbar:124,VerticalLine:124,midast:42," +
	"DiacriticalGrave:96,Hat:94,UnderBar:95," +
	"equals:61,colon:58,semi:59,num:35,percnt:37,lpar:40,rpar:41,lbrack:91,rbrack:93,lbrace:123,rbrace:125," +
	"vert:124,sol:47,bsol:92,quest:63,excl:33,ast:42,plus:43,comma:44,period:46,dollar:36,commat:64,grave:96," +
	"hat:94,lowbar:95,tilde:126,Alpha:913,Beta:914,Gamma:915,Delta:916,Epsilon:917,Zeta:918,Eta:919,Theta:920," +
	"Iota:921,Kappa:922,Lambda:923,Mu:924,Nu:925,Xi:926,Omicron:927,Pi:928,Rho:929,Sigma:931,Tau:932," +
	"Upsilon:933,Phi:934,Chi:935,Psi:936,Omega:937,alpha:945,beta:946,gamma:947,delta:948,epsilon:949,zeta:950," +
	"eta:951,theta:952,iota:953,kappa:954,lambda:955,mu:956,nu:957,xi:958,omicron:959,pi:960,rho:961,sigmaf:962," +
	"sigma:963,tau:964,upsilon:965,phi:966,chi:967,psi:968,omega:969"

var (
	namedEntitiesOnce sync.Once
	namedEntitiesMap  map[string]rune
)

func lookupNamedEntity(name string) (rune, bool) {
	namedEntitiesOnce.Do(func() {
		m := make(map[string]rune, 160)
		for _, pair := range strings.Split(namedEntitiesList, ",") {
			if k, v, ok := strings.Cut(pair, ":"); ok {
				if code, err := strconv.ParseUint(v, 10, 32); err == nil {
					m[k] = rune(code)
				}
			}
		}
		namedEntitiesMap = m
	})
	ch, ok := namedEntitiesMap[name]
	return ch, ok
}

func decodeCodepoint(n uint64) (rune, bool) {
	if n > 0 && n <= 0x10ffff && !(n >= 0xd800 && n <= 0xdfff) {
		return rune(n), true
	}
	return 0, false
}

const (
	entityOpen   = "ﬂ°"
	entityClose  = "¶ß"
	entityDegree = "°"
)

func restorePlaceholders(text string) string {
	var out strings.Builder
	out.Grow(len(text))
	last := 0
	search := 0
	pilcrowLen := len("¶")
	sharpSLen := len("ß")
	for {
		rel := strings.Index(text[search:], entityOpen)
		if rel < 0 {
			break
		}
		from := search + rel
		afterOpen := from + len(entityOpen)
		stopRel := strings.Index(text[afterOpen:], "¶")
		if stopRel < 0 {
			break
		}
		stop := afterOpen + stopRel
		afterPilcrow := stop + pilcrowLen
		if strings.HasPrefix(text[afterPilcrow:], "ß") {
			numeric := strings.HasPrefix(text[afterOpen:], entityDegree)
			innerStart := afterOpen
			if numeric {
				innerStart += len(entityDegree)
			}
			out.WriteString(text[last:from])
			if numeric {
				out.WriteString("&#")
			} else {
				out.WriteByte('&')
			}
			out.WriteString(text[innerStart:stop])
			out.WriteByte(';')
			last = afterPilcrow + sharpSLen
		}
		search = afterPilcrow
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	return out.String()
}

// WrittenCodes restores encoded placeholder codes back to `#name;` syntax for error messages.
func WrittenCodes(text string) string {
	if !strings.Contains(text, entityClose) {
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	last := 0
	search := 0
	for {
		rel := strings.Index(text[search:], entityOpen)
		if rel < 0 {
			break
		}
		from := search + rel
		afterOpen := from + len(entityOpen)
		innerStart := afterOpen
		if strings.HasPrefix(text[afterOpen:], entityDegree) {
			innerStart += len(entityDegree)
		}
		end := innerStart
		for end < len(text) && IsWord(rune(text[end])) {
			end++
		}
		if end > innerStart && strings.HasPrefix(text[end:], entityClose) {
			out.WriteString(text[last:from])
			out.WriteByte('#')
			out.WriteString(text[innerStart:end])
			out.WriteByte(';')
			last = end + len(entityClose)
			search = last
		} else {
			search = afterOpen
		}
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	return out.String()
}

// DecodeEntities decodes Mermaid `#35;` / `#quot;` placeholders and HTML entities in a single pass.
func DecodeEntities(text string) string {
	src := text
	if strings.Contains(src, entityClose) {
		src = restorePlaceholders(src)
	}
	if !strings.ContainsRune(src, '&') {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	i := 0
	for i < len(src) {
		if src[i] == '&' {
			if decoded, nextI, ok := tryDecodeEntity(src, i); ok {
				out.WriteRune(decoded)
				i = nextI
				continue
			}
		}
		r, size := utf8.DecodeRuneInString(src[i:])
		out.WriteRune(r)
		i += size
	}
	return out.String()
}

func tryDecodeEntity(src string, amp int) (rune, int, bool) {
	start := amp + 1
	if start >= len(src) {
		return 0, 0, false
	}
	if src[start] == '#' {
		afterHash := start + 1
		if afterHash >= len(src) {
			return 0, 0, false
		}
		if src[afterHash] == 'x' || src[afterHash] == 'X' {
			hexStart := afterHash + 1
			j := hexStart
			for j < len(src) && IsHex(rune(src[j])) {
				j++
			}
			if j > hexStart && j < len(src) && src[j] == ';' {
				if code, err := strconv.ParseUint(src[hexStart:j], 16, 32); err == nil {
					if r, ok := decodeCodepoint(code); ok {
						return r, j + 1, true
					}
				}
			}
		} else {
			j := afterHash
			for j < len(src) && IsDigit(rune(src[j])) {
				j++
			}
			if j > afterHash && j < len(src) && src[j] == ';' {
				if code, err := strconv.ParseUint(src[afterHash:j], 10, 32); err == nil {
					if r, ok := decodeCodepoint(code); ok {
						return r, j + 1, true
					}
				}
			}
		}
		return 0, 0, false
	}
	j := start
	for j < len(src) && IsWord(rune(src[j])) {
		j++
	}
	if j > start && j < len(src) && src[j] == ';' {
		if r, ok := lookupNamedEntity(src[start:j]); ok {
			return r, j + 1, true
		}
	}
	return 0, 0, false
}
