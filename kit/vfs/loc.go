package vfs

import (
	"bytes"
	"cmp"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const (
	locChunkBytes     = 64 * 1024
	locMaxRetainedBuf = 1024 * 1024
)

var locExcludedDirs = []string{
	".git",
	"node_modules",
	"vendor",
	"dist",
	"build",
	"target",
	".venv",
	"venv",
	"__pycache__",
	".next",
	"coverage",
}

var locExcludedFiles = []string{
	"pnpm-lock.yaml",
	"package-lock.json",
	"yarn.lock",
	"bun.lock",
	"bun.lockb",
	"Cargo.lock",
	"go.sum",
	"poetry.lock",
	"uv.lock",
	"Pipfile.lock",
	"Gemfile.lock",
	"composer.lock",
}

var locExcludedSuffixes = []string{".min.js", ".min.css", ".map"}

type blockCommentSpec struct {
	start         []byte
	end           []byte
	nested        bool
	lineStartOnly bool
}

func bc(start, end string, nested bool) blockCommentSpec {
	return blockCommentSpec{start: []byte(start), end: []byte(end), nested: nested}
}

func bcLine(start, end string) blockCommentSpec {
	return blockCommentSpec{start: []byte(start), end: []byte(end), lineStartOnly: true}
}

var (
	blockC          = []blockCommentSpec{bc("/*", "*/", false)}
	blockCNested    = []blockCommentSpec{bc("/*", "*/", true)}
	blockHTML       = []blockCommentSpec{bc("<!--", "-->", false)}
	blockVue        = []blockCommentSpec{bc("<!--", "-->", false), bc("/*", "*/", false)}
	blockLua        = []blockCommentSpec{bc("--[[", "]]", false)}
	blockHaskell    = []blockCommentSpec{bc("{-", "-}", true)}
	blockML         = []blockCommentSpec{bc("(*", "*)", true)}
	blockJulia      = []blockCommentSpec{bc("#=", "=#", true)}
	blockPowerShell = []blockCommentSpec{bc("<#", "#>", false)}
	blockCMake      = []blockCommentSpec{bc("#[[", "]]", false)}
	blockRuby       = []blockCommentSpec{bcLine("=begin", "=end")}
	blockPerl       = []blockCommentSpec{bcLine("=pod", "=cut")}
)

type langSpec struct {
	name              string
	extensions        []string
	filenames         []string
	lineComments      [][]byte
	blocks            []blockCommentSpec
	doubleQuotes      bool
	singleQuotes      bool
	charLiterals      bool
	backtickQuotes    bool
	multilineBacktick bool
	backtickEscapes   bool
	rustRawStrings    bool
	tripleQuotes      bool
	proseIsComment    bool
}

func lcs(ss ...string) [][]byte {
	out := make([][]byte, len(ss))
	for i, s := range ss {
		out[i] = []byte(s)
	}
	return out
}

var locLanguages = []langSpec{
	{name: "Rust", extensions: []string{"rs"}, lineComments: lcs("//"), blocks: blockCNested, doubleQuotes: true, charLiterals: true, rustRawStrings: true},
	{name: "TypeScript", extensions: []string{"ts", "mts", "cts"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true, singleQuotes: true, backtickQuotes: true, multilineBacktick: true, backtickEscapes: true},
	{name: "TSX", extensions: []string{"tsx"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true, singleQuotes: true, backtickQuotes: true, multilineBacktick: true, backtickEscapes: true},
	{name: "JavaScript", extensions: []string{"js", "mjs", "cjs"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true, singleQuotes: true, backtickQuotes: true, multilineBacktick: true, backtickEscapes: true},
	{name: "JSX", extensions: []string{"jsx"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true, singleQuotes: true, backtickQuotes: true, multilineBacktick: true, backtickEscapes: true},
	{name: "Python", extensions: []string{"py", "pyi", "pyw"}, lineComments: lcs("#"), doubleQuotes: true, singleQuotes: true, tripleQuotes: true},
	{name: "Go", extensions: []string{"go"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true, charLiterals: true, backtickQuotes: true, multilineBacktick: true},
	{name: "Java", extensions: []string{"java"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true, charLiterals: true},
	{name: "Kotlin", extensions: []string{"kt", "kts"}, lineComments: lcs("//"), blocks: blockCNested, doubleQuotes: true, charLiterals: true},
	{name: "Swift", extensions: []string{"swift"}, lineComments: lcs("//"), blocks: blockCNested, doubleQuotes: true},
	{name: "C", extensions: []string{"c", "h"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true, charLiterals: true},
	{name: "C++", extensions: []string{"cpp", "cc", "cxx", "c++", "hpp", "hh", "hxx", "h++", "ipp", "inl"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true, charLiterals: true},
	{name: "Objective-C", extensions: []string{"m", "mm"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true, charLiterals: true},
	{name: "C#", extensions: []string{"cs", "csx"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true, charLiterals: true},
	{name: "Ruby", extensions: []string{"rb", "rake", "gemspec"}, filenames: []string{"Rakefile", "Gemfile"}, lineComments: lcs("#"), blocks: blockRuby, doubleQuotes: true, singleQuotes: true},
	{name: "PHP", extensions: []string{"php", "phtml", "php3", "php4", "php5", "phps"}, lineComments: lcs("//", "#"), blocks: blockC, doubleQuotes: true, singleQuotes: true},
	{name: "Shell", extensions: []string{"sh", "bash", "zsh", "fish", "ksh", "dash", "command"}, filenames: []string{".bashrc", ".bash_profile", ".bash_aliases", ".zshrc", ".zshenv", ".zprofile", ".profile", ".envrc", "PKGBUILD"}, lineComments: lcs("#"), doubleQuotes: true, singleQuotes: true},
	{name: "PowerShell", extensions: []string{"ps1", "psm1", "psd1"}, lineComments: lcs("#"), blocks: blockPowerShell, doubleQuotes: true, singleQuotes: true},
	{name: "SQL", extensions: []string{"sql", "ddl", "dml"}, lineComments: lcs("--"), blocks: blockC, doubleQuotes: true, singleQuotes: true},
	{name: "HTML", extensions: []string{"html", "htm", "xhtml"}, blocks: blockHTML, doubleQuotes: true, singleQuotes: true},
	{name: "XML", extensions: []string{"xml", "xsl", "xslt", "plist"}, blocks: blockHTML, doubleQuotes: true, singleQuotes: true},
	{name: "SVG", extensions: []string{"svg"}, blocks: blockHTML, doubleQuotes: true, singleQuotes: true},
	{name: "CSS", extensions: []string{"css"}, blocks: blockC, doubleQuotes: true, singleQuotes: true},
	{name: "Sass", extensions: []string{"scss", "sass"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true, singleQuotes: true},
	{name: "Less", extensions: []string{"less"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true, singleQuotes: true},
	{name: "JSON", extensions: []string{"json", "geojson", "webmanifest"}, filenames: []string{".babelrc", ".eslintrc", ".prettierrc", "flake.lock"}, doubleQuotes: true},
	{name: "JSONC", extensions: []string{"jsonc", "json5"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true, singleQuotes: true},
	{name: "YAML", extensions: []string{"yaml", "yml"}, filenames: []string{".clang-format", ".clang-tidy"}, lineComments: lcs("#"), doubleQuotes: true, singleQuotes: true},
	{name: "TOML", extensions: []string{"toml"}, filenames: []string{"Pipfile"}, lineComments: lcs("#"), doubleQuotes: true, singleQuotes: true},
	{name: "Markdown", extensions: []string{"md", "markdown", "mdx", "mdown", "mkd"}, blocks: blockHTML, proseIsComment: true},
	{name: "Dart", extensions: []string{"dart"}, lineComments: lcs("//"), blocks: blockCNested, doubleQuotes: true, singleQuotes: true},
	{name: "Lua", extensions: []string{"lua", "luau"}, lineComments: lcs("--"), blocks: blockLua, doubleQuotes: true, singleQuotes: true},
	{name: "Scala", extensions: []string{"scala", "sc"}, lineComments: lcs("//"), blocks: blockCNested, doubleQuotes: true, charLiterals: true},
	{name: "Elixir", extensions: []string{"ex", "exs"}, lineComments: lcs("#"), doubleQuotes: true, singleQuotes: true},
	{name: "Erlang", extensions: []string{"erl", "hrl"}, lineComments: lcs("%"), doubleQuotes: true},
	{name: "Haskell", extensions: []string{"hs", "lhs"}, lineComments: lcs("--"), blocks: blockHaskell, doubleQuotes: true, charLiterals: true},
	{name: "Zig", extensions: []string{"zig", "zon"}, lineComments: lcs("//"), doubleQuotes: true, charLiterals: true},
	{name: "R", extensions: []string{"r", "rmd"}, lineComments: lcs("#"), doubleQuotes: true, singleQuotes: true},
	{name: "Julia", extensions: []string{"jl"}, lineComments: lcs("#"), blocks: blockJulia, doubleQuotes: true},
	{name: "Vue", extensions: []string{"vue"}, lineComments: lcs("//"), blocks: blockVue, doubleQuotes: true, singleQuotes: true, backtickQuotes: true, multilineBacktick: true, backtickEscapes: true},
	{name: "Svelte", extensions: []string{"svelte"}, lineComments: lcs("//"), blocks: blockVue, doubleQuotes: true, singleQuotes: true, backtickQuotes: true, multilineBacktick: true, backtickEscapes: true},
	{name: "Astro", extensions: []string{"astro"}, lineComments: lcs("//"), blocks: blockVue, doubleQuotes: true, singleQuotes: true, backtickQuotes: true, multilineBacktick: true, backtickEscapes: true},
	{name: "Dockerfile", extensions: []string{"dockerfile"}, filenames: []string{"Dockerfile", "dockerfile"}, lineComments: lcs("#"), doubleQuotes: true, singleQuotes: true},
	{name: "Makefile", extensions: []string{"mk", "mak"}, filenames: []string{"Makefile", "makefile", "GNUmakefile"}, lineComments: lcs("#"), doubleQuotes: true, singleQuotes: true},
	{name: "Terraform", extensions: []string{"tf", "tfvars", "hcl"}, lineComments: lcs("#", "//"), blocks: blockC, doubleQuotes: true},
	{name: "Nix", extensions: []string{"nix"}, lineComments: lcs("#"), blocks: blockC, doubleQuotes: true},
	{name: "Protocol Buffers", extensions: []string{"proto"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true, singleQuotes: true},
	{name: "GraphQL", extensions: []string{"graphql", "gql"}, lineComments: lcs("#"), doubleQuotes: true},
	{name: "Clojure", extensions: []string{"clj", "cljs", "cljc", "edn"}, lineComments: lcs(";"), doubleQuotes: true},
	{name: "OCaml", extensions: []string{"ml", "mli"}, blocks: blockML, doubleQuotes: true},
	{name: "F#", extensions: []string{"fs", "fsi", "fsx"}, lineComments: lcs("//"), blocks: blockML, doubleQuotes: true},
	{name: "Perl", extensions: []string{"pl", "pm", "t"}, lineComments: lcs("#"), blocks: blockPerl, doubleQuotes: true, singleQuotes: true},
	{name: "Groovy", extensions: []string{"groovy", "gradle"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true, singleQuotes: true},
	{name: "Solidity", extensions: []string{"sol"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true, singleQuotes: true},
	{name: "WGSL", extensions: []string{"wgsl"}, lineComments: lcs("//"), blocks: blockCNested, doubleQuotes: true},
	{name: "GLSL", extensions: []string{"glsl", "vert", "frag", "comp"}, lineComments: lcs("//"), blocks: blockC, doubleQuotes: true},
	{name: "CMake", extensions: []string{"cmake"}, filenames: []string{"CMakeLists.txt"}, lineComments: lcs("#"), blocks: blockCMake, doubleQuotes: true},
	{name: "INI", extensions: []string{"ini", "cfg", "conf"}, lineComments: lcs(";", "#"), doubleQuotes: true, singleQuotes: true},
	{name: "Batch", extensions: []string{"bat", "cmd"}, lineComments: lcs("::", "REM ", "rem "), doubleQuotes: true},
	{name: "Just", extensions: []string{"just"}, filenames: []string{"justfile", "Justfile"}, lineComments: lcs("#"), doubleQuotes: true, singleQuotes: true},
	{name: "Jupyter", extensions: []string{"ipynb"}, doubleQuotes: true},
}

type langAcc struct {
	files    int
	code     int
	comments int
	blanks   int
}

type fileCounts struct {
	code     int
	comments int
	blanks   int
}

func isExcludedLocFile(path string) bool {
	name := filepath.Base(path)
	if slices.Contains(locExcludedFiles, name) {
		return true
	}
	for _, suf := range locExcludedSuffixes {
		if strings.HasSuffix(name, suf) {
			return true
		}
	}
	return false
}

func languageIndexForPath(path string) int {
	name := filepath.Base(path)
	for i := range locLanguages {
		if slices.Contains(locLanguages[i].filenames, name) {
			return i
		}
	}
	ext := strings.TrimPrefix(filepath.Ext(name), ".")
	if ext == "" {
		return -1
	}
	for i := range locLanguages {
		for _, cand := range locLanguages[i].extensions {
			if strings.EqualFold(cand, ext) {
				return i
			}
		}
	}
	return -1
}

func readTextFileForLoc(path string) ([]byte, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()

	var sniff [sniffBytes]byte
	sniffed := 0
	for sniffed < sniffBytes {
		n, rerr := f.Read(sniff[sniffed:])
		if n > 0 {
			if bytes.IndexByte(sniff[sniffed:sniffed+n], 0) >= 0 {
				return nil, false
			}
			sniffed += n
		}
		if rerr == io.EOF {
			return append([]byte(nil), sniff[:sniffed]...), true
		}
		if rerr != nil {
			return nil, false
		}
	}

	buf := make([]byte, sniffed, sniffed*2)
	copy(buf, sniff[:sniffed])
	var chunk [locChunkBytes]byte
	for {
		n, rerr := f.Read(chunk[:])
		if n > 0 {
			if bytes.IndexByte(chunk[:n], 0) >= 0 {
				return nil, false
			}
			buf = append(buf, chunk[:n]...)
		}
		if rerr == io.EOF {
			return buf, true
		}
		if rerr != nil {
			return nil, false
		}
	}
}

func isASCIIBlankByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v'
}

func isAllASCIIWhitespace(line []byte) bool {
	for _, b := range line {
		if !isASCIIBlankByte(b) {
			return false
		}
	}
	return true
}

func trimASCIIStart(b []byte) []byte {
	i := 0
	for i < len(b) && isASCIIBlankByte(b[i]) {
		i++
	}
	return b[i:]
}

func splitPhysicalLines(data []byte) [][]byte {
	body := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if len(body) == 0 {
		return nil
	}
	body = bytes.TrimSuffix(body, []byte{'\n'})
	raw := bytes.Split(body, []byte{'\n'})
	for i := range raw {
		raw[i] = bytes.TrimSuffix(raw[i], []byte{'\r'})
	}
	return raw
}

func parseFence(trimmed []byte) (byte, int, bool) {
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	return ch, n, true
}

func countMarkdownLines(data []byte) fileCounts {
	var counts fileCounts
	inFence := false
	var fenceCh byte
	fenceLen := 0
	inHTMLComment := false

	for _, line := range splitPhysicalLines(data) {
		if isAllASCIIWhitespace(line) {
			counts.blanks++
			continue
		}
		if inFence {
			counts.code++
			trimmed := trimASCIIStart(line)
			if ch, l, ok := parseFence(trimmed); ok && ch == fenceCh && l >= fenceLen && isAllASCIIWhitespace(trimmed[l:]) {
				inFence = false
			}
			continue
		}
		trimmed := trimASCIIStart(line)
		if !inHTMLComment {
			if ch, l, ok := parseFence(trimmed); ok {
				counts.code++
				if ch == '~' || bytes.IndexByte(trimmed[l:], ch) < 0 {
					inFence = true
					fenceCh = ch
					fenceLen = l
				}
				continue
			}
		}
		for i := 0; i < len(line); {
			if inHTMLComment {
				if bytes.HasPrefix(line[i:], []byte("-->")) {
					inHTMLComment = false
					i += 3
				} else {
					i++
				}
			} else if bytes.HasPrefix(line[i:], []byte("<!--")) {
				inHTMLComment = true
				i += 4
			} else {
				i++
			}
		}
		counts.comments++
	}
	return counts
}

func blockMatchesAt(line []byte, pos int, marker []byte, lineStartOnly bool) bool {
	if lineStartOnly && pos != 0 {
		return false
	}
	if !bytes.HasPrefix(line[pos:], marker) {
		return false
	}
	if !lineStartOnly {
		return true
	}
	after := pos + len(marker)
	return after >= len(line) || isASCIIBlankByte(line[after])
}

func skipQuotedBytes(line []byte, i int, quote byte) int {
	i++
	for i < len(line) {
		if line[i] == '\\' && i+1 < len(line) {
			i += 2
		} else if line[i] == quote {
			return i + 1
		} else {
			i++
		}
	}
	return i
}

func tryRustRawString(line []byte, pos int) (int, int, bool) {
	if line[pos] != 'r' {
		return 0, 0, false
	}
	j := pos + 1
	hashes := 0
	for j < len(line) && line[j] == '#' {
		hashes++
		j++
	}
	if j < len(line) && line[j] == '"' {
		return j + 1, hashes, true
	}
	return 0, 0, false
}

func scanRustRawString(line []byte, i, hashes int) (int, bool) {
	for i < len(line) {
		if line[i] == '"' && len(line)-i > hashes {
			allHash := true
			for k := 1; k <= hashes; k++ {
				if line[i+k] != '#' {
					allHash = false
					break
				}
			}
			if allHash {
				return i + 1 + hashes, false
			}
		}
		i++
	}
	return i, true
}

func countCodeLines(data []byte, spec *langSpec) fileCounts {
	var counts fileCounts
	activeBlock := -1
	blockDepth := 0
	inBacktick := false
	inRustRaw := false
	rustRawHashes := 0
	var tripleQuote byte

	for _, line := range splitPhysicalLines(data) {
		if isAllASCIIWhitespace(line) {
			counts.blanks++
			continue
		}
		hasCode := false
		hasComment := false
		i := 0
		for i < len(line) {
			if activeBlock >= 0 {
				hasComment = true
				blk := &spec.blocks[activeBlock]
				if blockMatchesAt(line, i, blk.end, blk.lineStartOnly) {
					blockDepth--
					i += len(blk.end)
					if blockDepth == 0 {
						activeBlock = -1
					}
				} else if blk.nested && blockMatchesAt(line, i, blk.start, false) {
					blockDepth++
					i += len(blk.start)
				} else {
					i++
				}
				continue
			}

			if inRustRaw {
				hasCode = true
				nextI, stillOpen := scanRustRawString(line, i, rustRawHashes)
				i = nextI
				if !stillOpen {
					inRustRaw = false
				}
				continue
			}

			if tripleQuote != 0 {
				hasCode = true
				needle := [3]byte{tripleQuote, tripleQuote, tripleQuote}
				if line[i] == '\\' && i+1 < len(line) {
					i += 2
				} else if bytes.HasPrefix(line[i:], needle[:]) {
					tripleQuote = 0
					i += 3
				} else {
					i++
				}
				continue
			}

			if inBacktick {
				hasCode = true
				if spec.backtickEscapes && line[i] == '\\' && i+1 < len(line) {
					i += 2
				} else if line[i] == '`' {
					inBacktick = false
					i++
				} else {
					i++
				}
				continue
			}

			if isASCIIBlankByte(line[i]) {
				i++
				continue
			}

			// Block comments before line comments so `--[[` and `#=` are not swallowed.
			matchedBlock := -1
			for bi := range spec.blocks {
				if blockMatchesAt(line, i, spec.blocks[bi].start, spec.blocks[bi].lineStartOnly) {
					matchedBlock = bi
					break
				}
			}
			if matchedBlock >= 0 {
				hasComment = true
				activeBlock = matchedBlock
				blockDepth = 1
				i += len(spec.blocks[matchedBlock].start)
				continue
			}

			matchedLine := false
			for _, lc := range spec.lineComments {
				if bytes.HasPrefix(line[i:], lc) {
					matchedLine = true
					break
				}
			}
			if matchedLine {
				hasComment = true
				break
			}

			if spec.tripleQuotes && (bytes.HasPrefix(line[i:], []byte(`"""`)) || bytes.HasPrefix(line[i:], []byte(`'''`))) {
				hasCode = true
				tripleQuote = line[i]
				i += 3
				continue
			}

			if spec.rustRawStrings {
				if afterOpen, hashes, ok := tryRustRawString(line, i); ok {
					hasCode = true
					nextI, stillOpen := scanRustRawString(line, afterOpen, hashes)
					i = nextI
					if stillOpen {
						inRustRaw = true
						rustRawHashes = hashes
					}
					continue
				}
			}

			if spec.doubleQuotes && line[i] == '"' {
				hasCode = true
				i = skipQuotedBytes(line, i, '"')
				continue
			}

			if spec.singleQuotes && line[i] == '\'' {
				hasCode = true
				i = skipQuotedBytes(line, i, '\'')
				continue
			}

			if spec.charLiterals && line[i] == '\'' {
				hasCode = true
				if i+2 < len(line) && line[i+1] != '\\' && line[i+2] == '\'' {
					i += 3
				} else if i+3 < len(line) && line[i+1] == '\\' && line[i+3] == '\'' {
					i += 4
				} else {
					i++
				}
				continue
			}

			if spec.backtickQuotes && line[i] == '`' {
				hasCode = true
				if spec.multilineBacktick {
					inBacktick = true
					i++
				} else {
					i = skipQuotedBytes(line, i, '`')
				}
				continue
			}

			hasCode = true
			i++
		}

		if hasCode {
			counts.code++
		} else if hasComment {
			counts.comments++
		}
	}
	return counts
}

// CountLOC counts code, comment, and blank lines per language under root in
// parallel, honoring .gitignore and excluding build/vendor/lock/minified/binary files.
func CountLOC(root string) ([]LocStat, error) {
	st, err := os.Stat(root)
	if err != nil {
		return nil, ioErr(root, err)
	}
	if !st.IsDir() {
		return nil, ioErr(root, "not a directory")
	}

	var mu sync.Mutex
	totals := make([]langAcc, len(locLanguages))

	err = Walk(root, WalkOptions{ExcludeDirs: locExcludedDirs}, func(entry WalkEntry) bool {
		if entry.Kind != EntryFile {
			return true
		}
		if isExcludedLocFile(entry.Path) {
			return true
		}
		langIdx := languageIndexForPath(entry.Path)
		if langIdx < 0 {
			return true
		}
		data, ok := readTextFileForLoc(entry.Path)
		if !ok {
			return true
		}
		spec := &locLanguages[langIdx]
		var counts fileCounts
		if spec.proseIsComment {
			counts = countMarkdownLines(data)
		} else {
			counts = countCodeLines(data, spec)
		}
		mu.Lock()
		acc := &totals[langIdx]
		acc.files++
		acc.code += counts.code
		acc.comments += counts.comments
		acc.blanks += counts.blanks
		mu.Unlock()
		return true
	})
	if err != nil {
		return nil, err
	}

	out := make([]LocStat, 0, len(totals))
	for i, acc := range totals {
		if acc.code+acc.comments == 0 {
			continue
		}
		out = append(out, LocStat{
			Name:     locLanguages[i].name,
			Files:    acc.files,
			Code:     acc.code,
			Comments: acc.comments,
			Blanks:   acc.blanks,
		})
	}

	slices.SortFunc(out, func(a, b LocStat) int {
		if c := cmp.Compare(b.Code+b.Comments, a.Code+a.Comments); c != 0 {
			return c
		}
		if c := cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return out, nil
}
