package memory

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"io"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

//go:embed data/zh_s.txt.gz
var zhDictGz []byte

//go:embed data/hmm_emit.json.gz
var hmmEmitGz []byte

// GoLower mirrors Go's strings.ToLower where Turkish dotted İ becomes plain i.
func GoLower(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "İ", "i"))
}

func lowerable(r rune) bool {
	return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= 0xaa && r <= 0x7ff)
}

func keyOf(text string) string {
	hasLowerable := false
	for _, r := range text {
		if lowerable(r) {
			hasLowerable = true
			break
		}
	}
	if !hasLowerable {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range text {
		if r < 0x800 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteString(GoLower(string(r)))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

type dictEntry struct {
	offset uint32
	length uint16
	freq   float64
}

func (e dictEntry) word(blob string) string {
	start := int(e.offset)
	return blob[start : start+int(e.length)]
}

type dictionary struct {
	blob    string
	entries []dictEntry
	total   float64
}

func gunzipText(data []byte) string {
	gr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		panic("memory: invalid gzip data: " + err.Error())
	}
	defer gr.Close()
	raw, err := io.ReadAll(gr)
	if err != nil {
		panic("memory: gzip read failed: " + err.Error())
	}
	return string(raw)
}

var goFloatRe = regexp.MustCompile(`^[+-]?([0-9]+\.?[0-9]*|\.[0-9]+)([eE][+-]?[0-9]+)?$`)

func goParseFloat(text string) (float64, bool) {
	if !goFloatRe.MatchString(text) {
		return 0, false
	}
	v, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

var (
	dictOnce sync.Once
	dictInst *dictionary
)

func buildDictFromGzip(gzData []byte) *dictionary {
	gr, err := gzip.NewReader(bytes.NewReader(gzData))
	if err != nil {
		panic("memory: invalid gzip data: " + err.Error())
	}
	defer gr.Close()

	var blob strings.Builder
	blob.Grow(4 << 20)
	entries := make([]dictEntry, 0, 360000)

	scanner := bufio.NewScanner(gr)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		before, after, ok0 := strings.Cut(line, " ")
		if !ok0 {
			continue
		}
		word := strings.TrimSpace(before)
		freqText := after
		if head, _, ok1 := strings.Cut(after, " "); ok1 {
			freqText = head
		}
		freqText = strings.TrimSpace(freqText)
		f, ok := goParseFloat(freqText)
		if !ok || f < 2.0 {
			continue
		}
		if utf8.RuneCountInString(word) < 2 {
			f = 2.0
		}
		key := keyOf(word)
		if len(key) <= math.MaxUint16 && blob.Len() <= math.MaxUint32 {
			off := uint32(blob.Len())
			blob.WriteString(key)
			entries = append(entries, dictEntry{
				offset: off,
				length: uint16(len(key)),
				freq:   f,
			})
		}
	}
	if err := scanner.Err(); err != nil {
		panic("memory: gzip scan failed: " + err.Error())
	}

	blobStr := blob.String()
	// SortStableFunc preserves input order for equal keys so first-occurrence wins during dedup.
	slices.SortStableFunc(entries, func(a, b dictEntry) int {
		return strings.Compare(a.word(blobStr), b.word(blobStr))
	})

	total := 0.0
	write := 0
	for i := range entries {
		if write > 0 && entries[i].word(blobStr) == entries[write-1].word(blobStr) {
			continue
		}
		entries[write] = entries[i]
		total += entries[i].freq
		write++
	}
	entries = entries[:write]

	return &dictionary{
		blob:    blobStr,
		entries: entries,
		total:   total,
	}
}

func loadDict() *dictionary {
	dictOnce.Do(func() {
		dictInst = buildDictFromGzip(zhDictGz)
	})
	return dictInst
}

// findWord returns (freq, true) if exact match, (0, true) if prefix of a word,
// or (0, false) if neither.
func findWord(word string) (float64, bool) {
	d := loadDict()
	at := sort.Search(len(d.entries), func(i int) bool {
		return d.entries[i].word(d.blob) >= word
	})
	if at >= len(d.entries) {
		return 0, false
	}
	cand := d.entries[at].word(d.blob)
	if cand == word {
		return d.entries[at].freq, true
	}
	if strings.HasPrefix(cand, word) {
		return 0, true
	}
	return 0, false
}

func dagOf(runes []rune) [][]int {
	n := len(runes)
	dag := make([][]int, n)
	for k := range n {
		var ends []int
		i := k
		var frag strings.Builder
		frag.WriteRune(runes[k])
		for {
			f, ok := findWord(frag.String())
			if !ok {
				break
			}
			if f > 0.0 {
				ends = append(ends, i)
			}
			i++
			if i >= n {
				break
			}
			frag.WriteRune(runes[i])
		}
		if len(ends) == 0 {
			dag[k] = []int{k}
		} else {
			dag[k] = ends
		}
	}
	return dag
}

type routeEntry struct {
	score float64
	end   int
}

func routesOf(runes []rune) []routeEntry {
	dag := dagOf(runes)
	n := len(runes)
	routes := make([]routeEntry, n+1)
	logT := math.Log(loadDict().total)
	for idx := n - 1; idx >= 0; idx-- {
		scoreOf := func(end int) routeEntry {
			word := string(runes[idx : end+1])
			f, ok := findWord(word)
			lf := 0.0
			if ok {
				lf = math.Log(f)
			}
			return routeEntry{score: lf - logT + routes[end+1].score, end: end}
		}
		ends := dag[idx]
		best := scoreOf(ends[0])
		for _, end := range ends[1:] {
			r := scoreOf(end)
			if r.score > best.score || (r.score == best.score && r.end > best.end) {
				best = r
			}
		}
		routes[idx] = best
	}
	return routes
}

type hmmState int

// Ordered B < E < M < S to match Rust's derive(Ord) tie-breaking!
const (
	stateB hmmState = iota
	stateE
	stateM
	stateS
)

var hmmStates = [4]hmmState{stateB, stateM, stateE, stateS}

const minFloat = -3.14e100

var (
	emitOnce   sync.Once
	emitTables [4]map[rune]float64
)

func loadEmit() *[4]map[rune]float64 {
	emitOnce.Do(func() {
		text := gunzipText(hmmEmitGz)
		var raw map[string]map[string]float64
		if err := json.Unmarshal([]byte(text), &raw); err != nil {
			panic("memory: invalid bundled HMM table: " + err.Error())
		}
		for i := range emitTables {
			emitTables[i] = make(map[rune]float64)
		}
		for k, v := range raw {
			var s hmmState
			switch k {
			case "B":
				s = stateB
			case "E":
				s = stateE
			case "M":
				s = stateM
			case "S":
				s = stateS
			default:
				continue
			}
			target := emitTables[s]
			for chStr, prob := range v {
				rs := []rune(chStr)
				if len(rs) == 1 {
					target[rs[0]] = prob
				}
			}
		}
	})
	return &emitTables
}

func prevStatus(s hmmState) [2]hmmState {
	switch s {
	case stateB:
		return [2]hmmState{stateE, stateS}
	case stateM:
		return [2]hmmState{stateM, stateB}
	case stateS:
		return [2]hmmState{stateS, stateE}
	default:
		return [2]hmmState{stateB, stateM}
	}
}

func probStart(s hmmState) float64 {
	switch s {
	case stateB:
		return -0.26268660809250016
	case stateS:
		return -1.4652633398537678
	default:
		return minFloat
	}
}

func probTrans(from, to hmmState) float64 {
	switch {
	case from == stateB && to == stateE:
		return -0.51082562376599
	case from == stateB && to == stateM:
		return -0.916290731874155
	case from == stateE && to == stateB:
		return -0.5897149736854513
	case from == stateE && to == stateS:
		return -0.8085250474669937
	case from == stateM && to == stateE:
		return -0.33344856811948514
	case from == stateM && to == stateM:
		return -1.2603623820268226
	case from == stateS && to == stateB:
		return -0.7211965654669841
	case from == stateS && to == stateS:
		return -0.6658631448798212
	default:
		return minFloat
	}
}

type scoredState struct {
	score float64
	state hmmState
}

func betterState(a, b scoredState) scoredState {
	if b.score > a.score || (b.score == a.score && b.state > a.state) {
		return b
	}
	return a
}

func viterbi(obs []rune) []hmmState {
	e := loadEmit()
	em := func(s hmmState, r rune) float64 {
		if v, ok := e[s][r]; ok {
			return v
		}
		return minFloat
	}
	var vtb [4]float64
	var path [4][]hmmState
	first := obs[0]
	for _, y := range hmmStates {
		vtb[y] = em(y, first) + probStart(y)
		path[y] = []hmmState{y}
	}
	for _, ch := range obs[1:] {
		var nextVtb [4]float64
		var nextPath [4][]hmmState
		for _, y := range hmmStates {
			emP := em(y, ch)
			prevs := prevStatus(y)
			s0 := scoredState{score: vtb[prevs[0]] + probTrans(prevs[0], y) + emP, state: prevs[0]}
			s1 := scoredState{score: vtb[prevs[1]] + probTrans(prevs[1], y) + emP, state: prevs[1]}
			best := betterState(s0, s1)
			nextVtb[y] = best.score
			p := make([]hmmState, len(path[best.state])+1)
			copy(p, path[best.state])
			p[len(p)-1] = y
			nextPath[y] = p
		}
		vtb = nextVtb
		path = nextPath
	}
	last := betterState(
		scoredState{score: vtb[stateE], state: stateE},
		scoredState{score: vtb[stateS], state: stateS},
	)
	return path[last.state]
}

func hmmInternal(text string) []string {
	runes := []rune(text)
	if len(runes) == 0 {
		return nil
	}
	pos := viterbi(runes)
	var out []string
	begin, next := 0, 0
	for i, ch := range runes {
		if i < len(pos) {
			switch pos[i] {
			case stateB:
				begin = i
			case stateE:
				out = append(out, string(runes[begin:i+1]))
				next = i + 1
			case stateS:
				out = append(out, string(ch))
				next = i + 1
			}
		}
	}
	if next < len(runes) {
		out = append(out, string(runes[next:]))
	}
	return out
}

var (
	hanRunRe  = regexp.MustCompile(`\p{Han}+`)
	skipRunRe = regexp.MustCompile(`([0-9]+\.[0-9]+|[a-zA-Z0-9]+)`)
)

func hmmCut(input string) []string {
	var out []string
	text := input
	for len(text) > 0 {
		cut := hanRunRe.FindStringIndex(text)
		if cut != nil && cut[0] == 0 {
			out = append(out, hmmInternal(text[cut[0]:cut[1]])...)
			text = text[cut[1]:]
			continue
		}
		nonCut := skipRunRe.FindStringIndex(text)
		if nonCut != nil && nonCut[0] == 0 {
			out = append(out, text[nonCut[0]:nonCut[1]])
			text = text[nonCut[1]:]
			continue
		}
		at := -1
		if cut != nil && nonCut != nil {
			at = min(cut[0], nonCut[0])
		} else if cut != nil {
			at = cut[0]
		} else if nonCut != nil {
			at = nonCut[0]
		}
		if at < 0 {
			out = append(out, text)
			break
		}
		out = append(out, text[:at])
		text = text[at:]
	}
	return out
}

func hmmRun(buf []rune) []string {
	text := string(buf)
	if f, ok := findWord(text); ok && f > 0.0 {
		out := make([]string, len(buf))
		for i, c := range buf {
			out[i] = string(c)
		}
		return out
	}
	return hmmCut(text)
}

func cutDAG(input string) []string {
	runes := []rune(GoLower(input))
	routes := routesOf(runes)
	var out []string
	var buf []rune
	flush := func() {
		if len(buf) == 1 {
			out = append(out, string(buf[0]))
		} else if len(buf) > 1 {
			out = append(out, hmmRun(buf)...)
		}
		buf = buf[:0]
	}
	x := 0
	for x < len(runes) {
		y := routes[x].end + 1
		if y-x == 1 {
			buf = append(buf, runes[x])
		} else {
			flush()
			out = append(out, string(runes[x:y]))
		}
		x = y
	}
	flush()
	return out
}

// CutSearch mirrors gse's CutSearch(text, true): each word preceded by the
// 2- and 3-character dictionary words inside it.
func CutSearch(text string) []string {
	out := make([]string, 0)
	for _, word := range cutDAG(text) {
		runes := []rune(word)
		for _, incr := range [2]int{2, 3} {
			if len(runes) <= incr {
				continue
			}
			for i := 0; i <= len(runes)-incr; i++ {
				gram := string(runes[i : i+incr])
				if f, ok := findWord(gram); ok && f > 0.0 {
					out = append(out, gram)
				}
			}
		}
		out = append(out, word)
	}
	return out
}

// CutAll mirrors gse's CutAll: every dictionary word in the text.
func CutAll(text string) []string {
	runes := []rune(GoLower(text))
	dag := dagOf(runes)
	out := make([]string, 0)
	start := -1
	for k, ends := range dag {
		if len(ends) == 1 && k > start {
			out = append(out, string(runes[k:ends[0]+1]))
			start = ends[0]
			continue
		}
		for _, j := range ends {
			if j > k {
				out = append(out, string(runes[k:j+1]))
				start = j
			}
		}
	}
	return out
}
