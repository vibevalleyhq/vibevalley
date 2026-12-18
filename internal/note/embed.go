package note

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/cache"
	"vibevalley.dev/vibevalley/pkg/core"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

var (
	reMetaTag   = regexp.MustCompile(`(?is)<meta\s+[^>]*>`)
	reLinkTag   = regexp.MustCompile(`(?is)<link\s+[^>]*>`)
	reAttrPair  = regexp.MustCompile(`(?is)([a-zA-Z0-9_:-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>` + "`" + `]+))`)
	reTitleTag  = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reEntityDec = regexp.MustCompile(`&(amp|lt|gt|quot|#39|apos|nbsp);`)
	reEntityNum = regexp.MustCompile(`&#(x[0-9a-fA-F]+|[0-9]+);`)
	reBvid      = regexp.MustCompile(`\b(BV[0-9A-Za-z]{8,16})\b`)
)

var githubReserved = map[string]struct{}{
	"about": {}, "account": {}, "collections": {}, "contact": {}, "explore": {},
	"features": {}, "issues": {}, "login": {}, "marketplace": {}, "new": {},
	"notifications": {}, "orgs": {}, "pricing": {}, "pulls": {}, "search": {},
	"security": {}, "settings": {}, "signup": {}, "sponsors": {}, "topics": {}, "trending": {},
}

func baseEmbedMeta(provider protocol.EmbedKind, canonicalURL, siteName, faviconURL string) protocol.EmbedMeta {
	sn := siteName
	fav := faviconURL
	return protocol.EmbedMeta{
		Provider:     provider,
		CanonicalUrl: canonicalURL,
		SiteName:     &sn,
		FaviconUrl:   &fav,
	}
}

func hostMatches(host string, domains ...string) bool {
	for _, d := range domains {
		if host == d {
			return true
		}
		if prefix, ok := strings.CutSuffix(host, d); ok && strings.HasSuffix(prefix, ".") {
			return true
		}
	}
	return false
}

func pathSegs(parsed *url.URL) []string {
	var segs []string
	for p := range strings.SplitSeq(parsed.Path, "/") {
		if p != "" {
			segs = append(segs, p)
		}
	}
	return segs
}

func queryParam(parsed *url.URL, key string) (string, bool) {
	vals := parsed.Query()[key]
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t, true
		}
	}
	return "", false
}

func isValidYouTubeID(id string) bool {
	if id == "" || len(id) > 32 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !isASCIIAlnum(c) && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// ParseEmbedURL parses a URL string and returns normalized offline metadata
// (YouTube, Bilibili, Twitter, GitHub, Figma, or Web).
func ParseEmbedURL(rawURL string) (protocol.EmbedMeta, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return protocol.EmbedMeta{}, invalidInputErr("invalid embed url", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return protocol.EmbedMeta{}, invalidInputErr("embed url must use http or https", nil)
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return protocol.EmbedMeta{}, invalidInputErr("embed url must include a host", nil)
	}

	if hostMatches(host, "youtu.be", "youtube.com", "youtube-nocookie.com") {
		return parseYouTube(parsed, host), nil
	}
	if hostMatches(host, "bilibili.com", "b23.tv") {
		return parseBilibili(parsed), nil
	}
	if hostMatches(host, "x.com", "twitter.com") {
		return parseTwitter(parsed), nil
	}
	if hostMatches(host, "github.com") {
		return parseGitHub(parsed), nil
	}
	if hostMatches(host, "figma.com") {
		return parseFigma(parsed), nil
	}
	return baseEmbedMeta(
		protocol.EmbedKindWeb,
		parsed.String(),
		host,
		fmt.Sprintf("%s://%s/favicon.ico", scheme, host),
	), nil
}

func parseYouTube(parsed *url.URL, host string) protocol.EmbedMeta {
	segs := pathSegs(parsed)
	var videoID string
	if host == "youtu.be" && len(segs) >= 1 {
		videoID = segs[0]
	} else if len(segs) >= 2 && (segs[0] == "shorts" || segs[0] == "embed" || segs[0] == "live" || segs[0] == "v") {
		videoID = segs[1]
	}
	if videoID == "" {
		if v, ok := queryParam(parsed, "v"); ok {
			videoID = v
		}
	}
	if !isValidYouTubeID(videoID) {
		videoID = ""
	}

	var startSecs *uint32
	if rawT, ok := queryParam(parsed, "t"); ok {
		if s, ok := ParseTimeOffsetSecs(rawT); ok {
			startSecs = &s
		}
	} else if rawS, ok := queryParam(parsed, "start"); ok {
		if s, ok := ParseTimeOffsetSecs(rawS); ok {
			startSecs = &s
		}
	}

	canonicalURL := parsed.String()
	var embedURL *string
	var thumbURL *string
	if videoID != "" {
		if startSecs != nil && *startSecs > 0 {
			canonicalURL = fmt.Sprintf("https://www.youtube.com/watch?v=%s&t=%ds", videoID, *startSecs)
			embedURL = new(fmt.Sprintf("https://www.youtube-nocookie.com/embed/%s?start=%d", videoID, *startSecs))
		} else {
			canonicalURL = fmt.Sprintf("https://www.youtube.com/watch?v=%s", videoID)
			embedURL = new(fmt.Sprintf("https://www.youtube-nocookie.com/embed/%s", videoID))
		}
		thumbURL = new(fmt.Sprintf("https://i.ytimg.com/vi/%s/hqdefault.jpg", videoID))
	}

	meta := baseEmbedMeta(protocol.EmbedKindYoutube, canonicalURL, "YouTube", "https://www.youtube.com/favicon.ico")
	meta.EmbedUrl = embedURL
	meta.ThumbnailUrl = thumbURL
	meta.StartSecs = startSecs
	return meta
}

func parseBilibili(parsed *url.URL) protocol.EmbedMeta {
	segs := pathSegs(parsed)
	var bvid *string
	var aid *string

	for idx, seg := range segs {
		if seg == "video" && idx+1 < len(segs) {
			id := segs[idx+1]
			if m := reBvid.FindStringSubmatch(id); len(m) > 1 {
				bvid = new(m[1])
			} else if rest, ok := strings.CutPrefix(id, "av"); ok && isAllDigits(rest) {
				aid = new(rest)
			} else if rest, ok := strings.CutPrefix(id, "AV"); ok && isAllDigits(rest) {
				aid = new(rest)
			}
		} else if bvid == nil {
			if m := reBvid.FindStringSubmatch(seg); len(m) > 1 {
				bvid = new(m[1])
			}
		}
	}
	if bvid == nil {
		if qBvid, ok := queryParam(parsed, "bvid"); ok {
			if m := reBvid.FindStringSubmatch(qBvid); len(m) > 1 {
				bvid = new(m[1])
			}
		}
	}
	if aid == nil {
		if qAid, ok := queryParam(parsed, "aid"); ok && isAllDigits(qAid) {
			aid = new(qAid)
		}
	}

	var pageNum *uint32
	if rawP, ok := queryParam(parsed, "p"); ok {
		if p, err := strconv.ParseUint(rawP, 10, 32); err == nil && p >= 1 {
			v := uint32(p)
			pageNum = &v
		}
	} else if rawP, ok := queryParam(parsed, "page"); ok {
		if p, err := strconv.ParseUint(rawP, 10, 32); err == nil && p >= 1 {
			v := uint32(p)
			pageNum = &v
		}
	}

	var startSecs *uint32
	if rawT, ok := queryParam(parsed, "t"); ok {
		if s, ok := ParseTimeOffsetSecs(rawT); ok {
			startSecs = &s
		}
	}

	page := uint32(1)
	if pageNum != nil {
		page = *pageNum
	}
	start := uint32(0)
	if startSecs != nil {
		start = *startSecs
	}

	canonicalURL := parsed.String()
	var embedURL *string
	if bvid != nil {
		canonicalURL = fmt.Sprintf("https://www.bilibili.com/video/%s", *bvid)
		if pageNum != nil && *pageNum > 1 {
			canonicalURL = fmt.Sprintf("%s?p=%d", canonicalURL, page)
		}
		embedURL = new(fmt.Sprintf(
			"https://player.bilibili.com/player.html?bvid=%s&page=%d&t=%d&high_quality=1&autoplay=0",
			*bvid, page, start,
		))
	} else if aid != nil {
		canonicalURL = fmt.Sprintf("https://www.bilibili.com/video/av%s", *aid)
		embedURL = new(fmt.Sprintf(
			"https://player.bilibili.com/player.html?aid=%s&page=%d&t=%d&high_quality=1&autoplay=0",
			*aid, page, start,
		))
	}

	meta := baseEmbedMeta(protocol.EmbedKindBilibili, canonicalURL, "Bilibili", "https://www.bilibili.com/favicon.ico")
	meta.EmbedUrl = embedURL
	meta.StartSecs = startSecs
	meta.PageNum = pageNum
	meta.Bvid = bvid
	return meta
}

func parseTwitter(parsed *url.URL) protocol.EmbedMeta {
	segs := pathSegs(parsed)
	var handle *string
	canonicalURL := parsed.String()
	if len(segs) >= 3 && segs[1] == "status" && isAllDigits(segs[2]) {
		user, id := segs[0], segs[2]
		if user != "i" {
			handle = new("@" + user)
		}
		canonicalURL = fmt.Sprintf("https://x.com/%s/status/%s", user, id)
	} else if len(segs) >= 4 && segs[0] == "i" && segs[1] == "web" && segs[2] == "status" && isAllDigits(segs[3]) {
		canonicalURL = fmt.Sprintf("https://x.com/i/web/status/%s", segs[3])
	}
	meta := baseEmbedMeta(protocol.EmbedKindTwitter, canonicalURL, "X", "https://x.com/favicon.ico")
	meta.AuthorHandle = handle
	return meta
}

func parseGitHub(parsed *url.URL) protocol.EmbedMeta {
	segs := pathSegs(parsed)
	var title *string
	if len(segs) >= 2 {
		if _, reserved := githubReserved[strings.ToLower(segs[0])]; !reserved {
			repo := strings.TrimSuffix(segs[1], ".git")
			title = new(fmt.Sprintf("%s/%s", segs[0], repo))
		}
	}
	meta := baseEmbedMeta(protocol.EmbedKindGithub, parsed.String(), "GitHub", "https://github.com/favicon.ico")
	meta.Title = title
	return meta
}

func parseFigma(parsed *url.URL) protocol.EmbedMeta {
	segs := pathSegs(parsed)
	var title *string
	if len(segs) >= 3 && (segs[0] == "file" || segs[0] == "design" || segs[0] == "board" || segs[0] == "proto") {
		slug := strings.TrimSpace(strings.ReplaceAll(segs[2], "-", " "))
		if slug != "" {
			title = &slug
		}
	}
	meta := baseEmbedMeta(protocol.EmbedKindFigma, parsed.String(), "Figma", "https://static.figma.com/app/icon/1/favicon.png")
	meta.Title = title
	return meta
}

// ParseTimeOffsetSecs parses YouTube/Bilibili timestamp offsets ("90", "90s", "1m30s", "1h2m3s") into seconds.
func ParseTimeOffsetSecs(raw string) (uint32, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	if plain, err := strconv.ParseUint(trimmed, 10, 32); err == nil {
		return uint32(plain), true
	}
	var total uint64
	var cur strings.Builder
	matched := false
	for _, r := range trimmed {
		if r >= '0' && r <= '9' {
			cur.WriteRune(r)
			continue
		}
		val, err := strconv.ParseUint(cur.String(), 10, 64)
		if err != nil {
			return 0, false
		}
		cur.Reset()
		var mult uint64
		switch r {
		case 'h', 'H':
			mult = 3600
		case 'm', 'M':
			mult = 60
		case 's', 'S':
			mult = 1
		default:
			return 0, false
		}
		total += val * mult
		matched = true
	}
	if cur.Len() > 0 {
		trailing, err := strconv.ParseUint(cur.String(), 10, 64)
		if err != nil {
			return 0, false
		}
		total += trailing
		matched = true
	}
	if !matched || total > math.MaxUint32 {
		return 0, false
	}
	return uint32(total), true
}

type htmlMetaEntry struct {
	key string
	val string
}

// EnrichEmbedFromHTML enriches an existing EmbedMeta with OpenGraph, Twitter Card,
// `<title>`, and `<link rel="icon">` fields from html.
func EnrichEmbedFromHTML(meta *protocol.EmbedMeta, baseURL, html string) {
	if meta == nil {
		return
	}
	base, err := url.Parse(baseURL)
	if err != nil || base.Scheme == "" {
		base, _ = url.Parse(meta.CanonicalUrl)
	}

	metaList := extractHTMLMetaEntries(html)
	applyHTMLMetaFields(meta, base, metaList, html)

	favicon, canonicalLink := extractHTMLLinkURLs(html, base)
	if favicon != nil {
		meta.FaviconUrl = favicon
	}
	if meta.Provider == protocol.EmbedKindBilibili && meta.Bvid == nil {
		enrichBilibiliBvidFromHTML(meta, metaList, canonicalLink)
	}
}

func firstAttrMatchValue(m []string) string {
	if m[2] != "" {
		return m[2]
	}
	if m[3] != "" {
		return m[3]
	}
	return m[4]
}

func extractHTMLMetaEntries(html string) []htmlMetaEntry {
	var metaList []htmlMetaEntry
	for _, tag := range reMetaTag.FindAllString(html, -1) {
		var key, content string
		hasKey, hasContent := false, false
		for _, m := range reAttrPair.FindAllStringSubmatch(tag, -1) {
			val := firstAttrMatchValue(m)
			switch strings.ToLower(m[1]) {
			case "property", "name":
				key = strings.ToLower(strings.TrimSpace(val))
				hasKey = true
			case "content":
				content = decodeHTMLEntities(val)
				hasContent = true
			}
		}
		if hasKey && hasContent && strings.TrimSpace(content) != "" {
			metaList = append(metaList, htmlMetaEntry{key: key, val: content})
		}
	}
	return metaList
}

func findHTMLMeta(metaList []htmlMetaEntry, keys ...string) (string, bool) {
	for _, k := range keys {
		for _, item := range metaList {
			if item.key == k {
				return item.val, true
			}
		}
	}
	return "", false
}

func applyHTMLMetaFields(meta *protocol.EmbedMeta, base *url.URL, metaList []htmlMetaEntry, html string) {
	if title, ok := findHTMLMeta(metaList, "og:title", "twitter:title"); ok {
		meta.Title = new(truncateClean(title, 240))
	} else if m := reTitleTag.FindStringSubmatch(html); len(m) > 1 {
		if htmlTitle := decodeHTMLEntities(m[1]); htmlTitle != "" {
			meta.Title = new(truncateClean(htmlTitle, 240))
		}
	}
	if desc, ok := findHTMLMeta(metaList, "og:description", "twitter:description", "description"); ok {
		meta.Description = new(truncateClean(desc, 500))
	}
	if site, ok := findHTMLMeta(metaList, "og:site_name"); ok {
		meta.SiteName = new(truncateClean(site, 80))
	}
	if author, ok := findHTMLMeta(metaList, "author", "article:author", "twitter:creator"); ok {
		if strings.HasPrefix(author, "@") && meta.AuthorHandle == nil {
			meta.AuthorHandle = new(truncateClean(author, 80))
		} else if meta.AuthorName == nil {
			meta.AuthorName = new(truncateClean(author, 120))
		}
	}
	if pub, ok := findHTMLMeta(metaList, "article:published_time", "og:updated_time", "pubdate", "date"); ok && meta.PublishedAt == nil {
		meta.PublishedAt = new(truncateClean(pub, 64))
	}
	if rawImg, ok := findHTMLMeta(metaList, "og:image", "og:image:secure_url", "twitter:image", "twitter:image:src"); ok {
		if resolved, ok := resolveHTTPURL(base, rawImg); ok {
			meta.ThumbnailUrl = &resolved
		}
	}
}

func extractHTMLLinkURLs(html string, base *url.URL) (favicon, canonicalLink *string) {
	for _, tag := range reLinkTag.FindAllString(html, -1) {
		rel, href := parseLinkTagAttrs(tag)
		if rel == "" || href == "" {
			continue
		}
		tokens := strings.Fields(rel)
		isIcon := slices.Contains(tokens, "icon")
		if isIcon || rel == "shortcut icon" || slices.Contains(tokens, "apple-touch-icon") {
			if favicon == nil || isIcon {
				if resolved, ok := resolveHTTPURL(base, href); ok {
					favicon = &resolved
				}
			}
		} else if slices.Contains(tokens, "canonical") && canonicalLink == nil {
			if resolved, ok := resolveHTTPURL(base, href); ok {
				canonicalLink = &resolved
			}
		}
	}
	return favicon, canonicalLink
}

func parseLinkTagAttrs(tag string) (rel, href string) {
	for _, m := range reAttrPair.FindAllStringSubmatch(tag, -1) {
		val := firstAttrMatchValue(m)
		switch strings.ToLower(m[1]) {
		case "rel":
			rel = strings.ToLower(strings.TrimSpace(val))
		case "href":
			href = decodeHTMLEntities(val)
		}
	}
	return rel, href
}

func enrichBilibiliBvidFromHTML(meta *protocol.EmbedMeta, metaList []htmlMetaEntry, canonicalLink *string) {
	candidate := ""
	if ogURL, ok := findHTMLMeta(metaList, "og:url"); ok {
		candidate = ogURL
	} else if canonicalLink != nil {
		candidate = *canonicalLink
	}
	if candidate == "" {
		return
	}
	m := reBvid.FindStringSubmatch(candidate)
	if len(m) <= 1 {
		return
	}
	bvid := m[1]
	page := uint32(1)
	if meta.PageNum != nil {
		page = *meta.PageNum
	}
	start := uint32(0)
	if meta.StartSecs != nil {
		start = *meta.StartSecs
	}
	meta.EmbedUrl = new(fmt.Sprintf(
		"https://player.bilibili.com/player.html?bvid=%s&page=%d&t=%d&high_quality=1&autoplay=0",
		bvid, page, start,
	))
	meta.Bvid = &bvid
}

func resolveHTTPURL(base *url.URL, raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	var resolved *url.URL
	if base != nil {
		resolved = base.ResolveReference(parsed)
	} else {
		resolved = parsed
	}
	scheme := strings.ToLower(resolved.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	return resolved.String(), true
}

func decodeHTMLEntities(raw string) string {
	named := reEntityDec.ReplaceAllStringFunc(raw, func(match string) string {
		switch match {
		case "&amp;":
			return "&"
		case "&lt;":
			return "<"
		case "&gt;":
			return ">"
		case "&quot;":
			return `"`
		case "&#39;", "&apos;":
			return "'"
		default:
			return " "
		}
	})
	numeric := reEntityNum.ReplaceAllStringFunc(named, func(match string) string {
		inner := match[2 : len(match)-1]
		var code uint64
		var err error
		if strings.HasPrefix(inner, "x") || strings.HasPrefix(inner, "X") {
			code, err = strconv.ParseUint(inner[1:], 16, 32)
		} else {
			code, err = strconv.ParseUint(inner, 10, 32)
		}
		if err != nil || code > 0x10FFFF {
			return ""
		}
		return string(rune(code))
	})
	return strings.Join(strings.Fields(numeric), " ")
}

func truncateClean(s string, maxUTF16 int) string {
	trimmed := strings.TrimSpace(s)
	units := utf16.Encode([]rune(trimmed))
	if len(units) > maxUTF16 {
		prefix := string(utf16.Decode(units[:maxUTF16]))
		return prefix + "…"
	}
	return trimmed
}

const (
	unfurlCacheCapacity = 256
	unfurlCacheTTLMS    = int64(30 * 60 * 1000)
	unfurlFetchTimeout  = 8 * time.Second
	unfurlMaxBodyBytes  = 512 * 1024
	unfurlMaxRedirects  = 3
)

// UnfurlFetcher executes outbound HTTP GET requests for Unfurler (injectable for tests).
type UnfurlFetcher interface {
	Do(req *http.Request) (*http.Response, error)
}

type unfurlCacheEntry struct {
	meta      protocol.EmbedMeta
	expiresAt int64
}

// Unfurler is an SSRF-guarded, bounded-TTL metadata unfurler for external links in Block Doc notes.
type Unfurler struct {
	mu      sync.Mutex
	clock   core.Clock
	cache   *cache.LRU[string, unfurlCacheEntry]
	fetcher UnfurlFetcher
	enabled bool
}

// NewUnfurler creates a new Unfurler. When fetcher is nil and enabled is true, an SSRF-guarded
// http.Client (with redirects disabled so Unfurler validates every hop) is used.
func NewUnfurler(clock core.Clock, fetcher UnfurlFetcher, enabled bool) *Unfurler {
	if clock == nil {
		clock = core.DefaultClock()
	}
	if fetcher == nil {
		client := kitnet.NewSSRFSafeClient(unfurlFetchTimeout, 0)
		// Unfurler validates every redirect hop explicitly in fetchPublicBytes.
		client.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
		fetcher = client
	}
	return &Unfurler{
		clock:   clock,
		cache:   cache.NewLRU[string, unfurlCacheEntry](unfurlCacheCapacity),
		fetcher: fetcher,
		enabled: enabled,
	}
}

// SetFetcher swaps the outbound fetcher (primarily for tests or proxy reconfiguration).
func (u *Unfurler) SetFetcher(f UnfurlFetcher) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.fetcher = f
}

// CacheLen returns the current number of cached entries.
func (u *Unfurler) CacheLen() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.cache.Len()
}

// ClearCache flushes all cached unfurl entries.
func (u *Unfurler) ClearCache() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.cache.Clear()
}

// ValidateUnfurlURL verifies that raw uses http(s), has no embedded credentials, and does not
// target localhost, loopback, RFC1918 private networks, CGNAT, or link-local/cloud metadata IPs.
func ValidateUnfurlURL(parsed *url.URL) error {
	if parsed == nil {
		return noteRefusedErr("invalid embed url")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return noteRefusedErr("embed url must use http or https")
	}
	if parsed.User != nil {
		return noteRefusedErr("embed url must not contain credentials")
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "" {
		return noteRefusedErr("embed url must include a host")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if kitnet.IsForbiddenIP(addr) {
			return noteRefusedErr(fmt.Sprintf("blocked non-public ip: %s", addr))
		}
		return nil
	}
	if kitnet.IsInternalHostname(host) {
		return noteRefusedErr(fmt.Sprintf("blocked internal host: %s", host))
	}
	return nil
}

// Unfurl parses, validates (SSRF-guarded), caches, and optionally enriches metadata for rawURL.
func (u *Unfurler) Unfurl(ctx context.Context, rawURL string) (protocol.EmbedMeta, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return protocol.EmbedMeta{}, noteRefusedErr(fmt.Sprintf("invalid embed url: %v", err))
	}
	if err := ValidateUnfurlURL(parsed); err != nil {
		return protocol.EmbedMeta{}, err
	}

	meta, err := ParseEmbedURL(rawURL)
	if err != nil {
		return protocol.EmbedMeta{}, noteRefusedErr(err.Error())
	}
	if canon, err := url.Parse(meta.CanonicalUrl); err == nil {
		if err := ValidateUnfurlURL(canon); err != nil {
			return protocol.EmbedMeta{}, err
		}
	}

	cacheKey := unfurlCacheKey(meta)
	now := u.clock.NowMS()
	u.mu.Lock()
	if entry, ok := u.cache.Get(cacheKey); ok && now < entry.expiresAt {
		u.mu.Unlock()
		return entry.meta, nil
	}
	fetcher := u.fetcher
	enabled := u.enabled
	u.mu.Unlock()

	if enabled && fetcher != nil {
		switch meta.Provider {
		case protocol.EmbedKindTwitter:
			if tweetID, ok := extractTweetID(meta.CanonicalUrl); ok {
				if err := u.enrichTwitter(ctx, fetcher, &meta, tweetID); err != nil {
					return protocol.EmbedMeta{}, err
				}
			} else {
				if err := u.enrichHTML(ctx, fetcher, &meta); err != nil {
					return protocol.EmbedMeta{}, err
				}
			}
		case protocol.EmbedKindYoutube:
			if err := u.enrichYouTube(ctx, fetcher, &meta); err != nil {
				return protocol.EmbedMeta{}, err
			}
		case protocol.EmbedKindBilibili:
			if meta.Bvid != nil {
				if err := u.enrichBilibili(ctx, fetcher, &meta, *meta.Bvid); err != nil {
					return protocol.EmbedMeta{}, err
				}
			} else {
				if err := u.enrichHTML(ctx, fetcher, &meta); err != nil {
					return protocol.EmbedMeta{}, err
				}
			}
		default:
			if err := u.enrichHTML(ctx, fetcher, &meta); err != nil {
				return protocol.EmbedMeta{}, err
			}
		}
	}

	u.mu.Lock()
	u.cache.Insert(cacheKey, unfurlCacheEntry{
		meta:      meta,
		expiresAt: u.clock.NowMS() + unfurlCacheTTLMS,
	})
	u.mu.Unlock()
	return meta, nil
}

type fetchPayload struct {
	finalURL  *url.URL
	mediaType string
	body      []byte
}

func (u *Unfurler) fetchPublicBytes(ctx context.Context, fetcher UnfurlFetcher, startURL, accept string) (*fetchPayload, error) {
	current, err := url.Parse(startURL)
	if err != nil {
		return nil, nil
	}
	if err := ValidateUnfurlURL(current); err != nil {
		return nil, err
	}

	for hop := 0; hop <= unfurlMaxRedirects; hop++ {
		reqCtx, cancel := context.WithTimeout(ctx, unfurlFetchTimeout)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, current.String(), nil)
		if err != nil {
			cancel()
			return nil, nil
		}
		req.Header.Set("Accept", accept)
		req.Header.Set("User-Agent", "VibeValley/1.0")

		resp, err := fetcher.Do(req)
		if err != nil {
			cancel()
			return nil, nil
		}

		if resp.StatusCode == http.StatusMovedPermanently ||
			resp.StatusCode == http.StatusFound ||
			resp.StatusCode == http.StatusSeeOther ||
			resp.StatusCode == http.StatusTemporaryRedirect ||
			resp.StatusCode == http.StatusPermanentRedirect {
			loc := strings.TrimSpace(resp.Header.Get("Location"))
			_ = resp.Body.Close()
			cancel()
			if loc == "" {
				return nil, nil
			}
			rel, err := url.Parse(loc)
			if err != nil {
				return nil, noteRefusedErr("invalid redirect url")
			}
			next := current.ResolveReference(rel)
			if err := ValidateUnfurlURL(next); err != nil {
				return nil, err
			}
			current = next
			continue
		}

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			_ = resp.Body.Close()
			cancel()
			return nil, nil
		}
		ct := strings.ToLower(resp.Header.Get("Content-Type"))
		mediaType, _, _ := strings.Cut(ct, ";")
		mediaType = strings.TrimSpace(mediaType)
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, unfurlMaxBodyBytes))
		_ = resp.Body.Close()
		cancel()
		if readErr != nil {
			return nil, nil
		}
		return &fetchPayload{
			finalURL:  current,
			mediaType: mediaType,
			body:      body,
		}, nil
	}
	return nil, nil
}

func (u *Unfurler) enrichYouTube(ctx context.Context, fetcher UnfurlFetcher, meta *protocol.EmbedMeta) error {
	endpoint := "https://www.youtube.com/oembed?url=" + url.QueryEscape(meta.CanonicalUrl) + "&format=json"
	payload, err := u.fetchPublicBytes(ctx, fetcher, endpoint, "application/json, text/html")
	if err != nil || payload == nil {
		return err
	}
	if strings.Contains(payload.mediaType, "json") {
		var oembed struct {
			Title        *string `json:"title"`
			AuthorName   *string `json:"author_name"`
			ThumbnailURL *string `json:"thumbnail_url"`
		}
		if json.Unmarshal(payload.body, &oembed) == nil {
			if t := cleanOptStr(oembed.Title); t != nil {
				meta.Title = t
			}
			if a := cleanOptStr(oembed.AuthorName); a != nil {
				meta.AuthorName = a
			}
			if oembed.ThumbnailURL != nil && strings.HasPrefix(*oembed.ThumbnailURL, "http") {
				meta.ThumbnailUrl = oembed.ThumbnailURL
			}
		}
	} else if isHTMLMediaType(payload.mediaType) {
		EnrichEmbedFromHTML(meta, payload.finalURL.String(), string(payload.body))
	}
	return nil
}

func (u *Unfurler) enrichBilibili(ctx context.Context, fetcher UnfurlFetcher, meta *protocol.EmbedMeta, bvid string) error {
	endpoint := "https://api.bilibili.com/x/web-interface/view?bvid=" + url.QueryEscape(bvid)
	payload, err := u.fetchPublicBytes(ctx, fetcher, endpoint, "application/json, text/html")
	if err != nil || payload == nil {
		return err
	}
	if strings.Contains(payload.mediaType, "json") {
		var resp struct {
			Code int64 `json:"code"`
			Data *struct {
				Title    *string `json:"title"`
				Desc     *string `json:"desc"`
				Pic      *string `json:"pic"`
				Duration *uint32 `json:"duration"`
				Owner    *struct {
					Name *string `json:"name"`
					Face *string `json:"face"`
				} `json:"owner"`
				Stat *struct {
					View *uint64 `json:"view"`
					Like *uint64 `json:"like"`
				} `json:"stat"`
			} `json:"data"`
		}
		if json.Unmarshal(payload.body, &resp) == nil && resp.Code == 0 && resp.Data != nil {
			d := resp.Data
			if t := cleanOptStr(d.Title); t != nil {
				meta.Title = t
			}
			if desc := cleanOptStr(d.Desc); desc != nil {
				meta.Description = desc
			}
			if pic := cleanOptStr(d.Pic); pic != nil {
				meta.ThumbnailUrl = new(normalizeHTTPS(*pic))
			}
			if d.Duration != nil {
				meta.DurationSecs = d.Duration
			}
			if d.Owner != nil {
				if name := cleanOptStr(d.Owner.Name); name != nil {
					meta.AuthorName = name
				}
				if face := cleanOptStr(d.Owner.Face); face != nil {
					meta.AvatarUrl = new(normalizeHTTPS(*face))
				}
			}
			if d.Stat != nil {
				var views, likes uint64
				if d.Stat.View != nil {
					views = *d.Stat.View
				}
				if d.Stat.Like != nil {
					likes = *d.Stat.Like
				}
				meta.StatsLabel = new(fmt.Sprintf("%d views · %d likes", views, likes))
			}
		}
	} else if isHTMLMediaType(payload.mediaType) {
		EnrichEmbedFromHTML(meta, payload.finalURL.String(), string(payload.body))
	}
	return nil
}

func (u *Unfurler) enrichTwitter(ctx context.Context, fetcher UnfurlFetcher, meta *protocol.EmbedMeta, tweetID string) error {
	synURL := fmt.Sprintf("https://cdn.syndication.twimg.com/tweet-result?id=%s&lang=en", tweetID)
	payload, err := u.fetchPublicBytes(ctx, fetcher, synURL, "application/json, text/html")
	if err != nil {
		return err
	}
	if payload != nil {
		if strings.Contains(payload.mediaType, "json") {
			if applyTwitterJSON(meta, payload.body) {
				return nil
			}
		} else if isHTMLMediaType(payload.mediaType) {
			EnrichEmbedFromHTML(meta, payload.finalURL.String(), string(payload.body))
			return nil
		}
	}

	oembedURL := "https://publish.twitter.com/oembed?url=" + url.QueryEscape(meta.CanonicalUrl) + "&omit_script=1"
	payload, err = u.fetchPublicBytes(ctx, fetcher, oembedURL, "application/json, text/html")
	if err != nil || payload == nil {
		return err
	}
	if strings.Contains(payload.mediaType, "json") {
		_ = applyTwitterJSON(meta, payload.body)
	} else if isHTMLMediaType(payload.mediaType) {
		EnrichEmbedFromHTML(meta, payload.finalURL.String(), string(payload.body))
	}
	return nil
}

func (u *Unfurler) enrichHTML(ctx context.Context, fetcher UnfurlFetcher, meta *protocol.EmbedMeta) error {
	payload, err := u.fetchPublicBytes(ctx, fetcher, meta.CanonicalUrl, "text/html,application/xhtml+xml")
	if err != nil || payload == nil {
		return err
	}
	if isHTMLMediaType(payload.mediaType) {
		EnrichEmbedFromHTML(meta, payload.finalURL.String(), string(payload.body))
	}
	return nil
}

func unfurlCacheKey(meta protocol.EmbedMeta) string {
	var start, page uint32
	if meta.StartSecs != nil {
		start = *meta.StartSecs
	}
	if meta.PageNum != nil {
		page = *meta.PageNum
	}
	return fmt.Sprintf("%s|%d|%d", meta.CanonicalUrl, start, page)
}

func isHTMLMediaType(mt string) bool {
	return mt == "" || strings.Contains(mt, "html") || strings.Contains(mt, "xml")
}

func normalizeHTTPS(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if rest, ok := strings.CutPrefix(trimmed, "//"); ok {
		return "https://" + rest
	}
	if rest, ok := strings.CutPrefix(trimmed, "http://"); ok {
		return "https://" + rest
	}
	return trimmed
}

func extractTweetID(canonicalURL string) (string, bool) {
	parsed, err := url.Parse(canonicalURL)
	if err != nil {
		return "", false
	}
	segs := pathSegs(parsed)
	for i, s := range segs {
		if s == "status" && i+1 < len(segs) && isAllDigits(segs[i+1]) {
			return segs[i+1], true
		}
	}
	return "", false
}

func applyTwitterJSON(meta *protocol.EmbedMeta, body []byte) bool {
	var syn struct {
		Text              *string `json:"text"`
		CreatedAt         *string `json:"created_at"`
		FavoriteCount     *uint64 `json:"favorite_count"`
		ConversationCount *uint64 `json:"conversation_count"`
		User              *struct {
			Name                 *string `json:"name"`
			ScreenName           *string `json:"screen_name"`
			ProfileImageURLHTTPS *string `json:"profile_image_url_https"`
		} `json:"user"`
		MediaDetails []struct {
			MediaURLHTTPS *string `json:"media_url_https"`
		} `json:"mediaDetails"`
	}
	if json.Unmarshal(body, &syn) == nil && (syn.Text != nil || syn.User != nil) {
		if syn.User != nil {
			if name := cleanOptStr(syn.User.Name); name != nil {
				meta.AuthorName = name
			}
			if screen := cleanOptStr(syn.User.ScreenName); screen != nil {
				meta.AuthorHandle = new("@" + *screen)
			}
			if syn.User.ProfileImageURLHTTPS != nil && strings.HasPrefix(*syn.User.ProfileImageURLHTTPS, "http") {
				meta.AvatarUrl = syn.User.ProfileImageURLHTTPS
			}
		}
		if text := cleanOptStr(syn.Text); text != nil {
			meta.Description = text
		}
		if created := cleanOptStr(syn.CreatedAt); created != nil {
			meta.PublishedAt = created
		}
		for _, m := range syn.MediaDetails {
			if m.MediaURLHTTPS != nil && *m.MediaURLHTTPS != "" {
				meta.ThumbnailUrl = m.MediaURLHTTPS
				break
			}
		}
		if syn.FavoriteCount != nil || syn.ConversationCount != nil {
			var fav, rep uint64
			if syn.FavoriteCount != nil {
				fav = *syn.FavoriteCount
			}
			if syn.ConversationCount != nil {
				rep = *syn.ConversationCount
			}
			meta.StatsLabel = new(fmt.Sprintf("%d likes · %d replies", fav, rep))
		}
		if meta.AuthorName != nil && meta.AuthorHandle != nil {
			meta.Title = new(fmt.Sprintf("%s (%s)", *meta.AuthorName, *meta.AuthorHandle))
		}
		return true
	}

	var oembed struct {
		AuthorName *string `json:"author_name"`
		AuthorURL  *string `json:"author_url"`
		HTML       *string `json:"html"`
	}
	if json.Unmarshal(body, &oembed) == nil && (oembed.AuthorName != nil || oembed.HTML != nil) {
		if name := cleanOptStr(oembed.AuthorName); name != nil {
			meta.AuthorName = name
		}
		if oembed.AuthorURL != nil && meta.AuthorHandle == nil {
			trimmed := strings.TrimRight(*oembed.AuthorURL, "/")
			if idx := strings.LastIndexByte(trimmed, '/'); idx >= 0 && idx+1 < len(trimmed) {
				meta.AuthorHandle = new("@" + trimmed[idx+1:])
			}
		}
		if oembed.HTML != nil {
			plain := stripHTMLTags(*oembed.HTML)
			if plain != "" {
				meta.Description = &plain
			}
		}
		if meta.AuthorName != nil && meta.AuthorHandle != nil {
			meta.Title = new(fmt.Sprintf("%s (%s)", *meta.AuthorName, *meta.AuthorHandle))
		}
		return true
	}
	return false
}

func stripHTMLTags(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	inTag := false
	for _, r := range raw {
		switch {
		case r == '<':
			inTag = true
			if b.Len() > 0 && !strings.HasSuffix(b.String(), " ") {
				b.WriteByte(' ')
			}
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
