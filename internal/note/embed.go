package note

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"vibevalley.dev/vibevalley/internal/protocol"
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
	for _, p := range strings.Split(parsed.Path, "/") {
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
			embedURL = strPtr(fmt.Sprintf("https://www.youtube-nocookie.com/embed/%s?start=%d", videoID, *startSecs))
		} else {
			canonicalURL = fmt.Sprintf("https://www.youtube.com/watch?v=%s", videoID)
			embedURL = strPtr(fmt.Sprintf("https://www.youtube-nocookie.com/embed/%s", videoID))
		}
		thumbURL = strPtr(fmt.Sprintf("https://i.ytimg.com/vi/%s/hqdefault.jpg", videoID))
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
				bvid = strPtr(m[1])
			} else if rest, ok := strings.CutPrefix(id, "av"); ok && isAllDigits(rest) {
				aid = strPtr(rest)
			} else if rest, ok := strings.CutPrefix(id, "AV"); ok && isAllDigits(rest) {
				aid = strPtr(rest)
			}
		} else if bvid == nil {
			if m := reBvid.FindStringSubmatch(seg); len(m) > 1 {
				bvid = strPtr(m[1])
			}
		}
	}
	if bvid == nil {
		if qBvid, ok := queryParam(parsed, "bvid"); ok {
			if m := reBvid.FindStringSubmatch(qBvid); len(m) > 1 {
				bvid = strPtr(m[1])
			}
		}
	}
	if aid == nil {
		if qAid, ok := queryParam(parsed, "aid"); ok && isAllDigits(qAid) {
			aid = strPtr(qAid)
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
		embedURL = strPtr(fmt.Sprintf(
			"https://player.bilibili.com/player.html?bvid=%s&page=%d&t=%d&high_quality=1&autoplay=0",
			*bvid, page, start,
		))
	} else if aid != nil {
		canonicalURL = fmt.Sprintf("https://www.bilibili.com/video/av%s", *aid)
		embedURL = strPtr(fmt.Sprintf(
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
			handle = strPtr("@" + user)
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
			title = strPtr(fmt.Sprintf("%s/%s", segs[0], repo))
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

	type kv struct{ k, v string }
	var metaList []kv
	for _, tag := range reMetaTag.FindAllString(html, -1) {
		var key, content string
		hasKey, hasContent := false, false
		for _, m := range reAttrPair.FindAllStringSubmatch(tag, -1) {
			attrName := strings.ToLower(m[1])
			val := m[2]
			if val == "" {
				val = m[3]
			}
			if val == "" {
				val = m[4]
			}
			switch attrName {
			case "property", "name":
				key = strings.ToLower(strings.TrimSpace(val))
				hasKey = true
			case "content":
				content = decodeHTMLEntities(val)
				hasContent = true
			}
		}
		if hasKey && hasContent && strings.TrimSpace(content) != "" {
			metaList = append(metaList, kv{k: key, v: content})
		}
	}

	findMeta := func(keys ...string) (string, bool) {
		for _, k := range keys {
			for _, item := range metaList {
				if item.k == k {
					return item.v, true
				}
			}
		}
		return "", false
	}

	htmlTitle := ""
	if m := reTitleTag.FindStringSubmatch(html); len(m) > 1 {
		htmlTitle = decodeHTMLEntities(m[1])
	}

	if title, ok := findMeta("og:title", "twitter:title"); ok {
		meta.Title = strPtr(truncateClean(title, 240))
	} else if htmlTitle != "" {
		meta.Title = strPtr(truncateClean(htmlTitle, 240))
	}
	if desc, ok := findMeta("og:description", "twitter:description", "description"); ok {
		meta.Description = strPtr(truncateClean(desc, 500))
	}
	if site, ok := findMeta("og:site_name"); ok {
		meta.SiteName = strPtr(truncateClean(site, 80))
	}
	if author, ok := findMeta("author", "article:author", "twitter:creator"); ok {
		if strings.HasPrefix(author, "@") && meta.AuthorHandle == nil {
			meta.AuthorHandle = strPtr(truncateClean(author, 80))
		} else if meta.AuthorName == nil {
			meta.AuthorName = strPtr(truncateClean(author, 120))
		}
	}
	if pub, ok := findMeta("article:published_time", "og:updated_time", "pubdate", "date"); ok && meta.PublishedAt == nil {
		meta.PublishedAt = strPtr(truncateClean(pub, 64))
	}
	if rawImg, ok := findMeta("og:image", "og:image:secure_url", "twitter:image", "twitter:image:src"); ok {
		if resolved, ok := resolveHTTPURL(base, rawImg); ok {
			meta.ThumbnailUrl = &resolved
		}
	}

	var favicon, canonicalLink *string
	for _, tag := range reLinkTag.FindAllString(html, -1) {
		var rel, href string
		for _, m := range reAttrPair.FindAllStringSubmatch(tag, -1) {
			attrName := strings.ToLower(m[1])
			val := m[2]
			if val == "" {
				val = m[3]
			}
			if val == "" {
				val = m[4]
			}
			switch attrName {
			case "rel":
				rel = strings.ToLower(strings.TrimSpace(val))
			case "href":
				href = decodeHTMLEntities(val)
			}
		}
		if rel == "" || href == "" {
			continue
		}
		tokens := strings.Fields(rel)
		hasToken := func(t string) bool {
			for _, tok := range tokens {
				if tok == t {
					return true
				}
			}
			return false
		}
		if hasToken("icon") || rel == "shortcut icon" || hasToken("apple-touch-icon") {
			if favicon == nil || hasToken("icon") {
				if resolved, ok := resolveHTTPURL(base, href); ok {
					favicon = &resolved
				}
			}
		} else if hasToken("canonical") && canonicalLink == nil {
			if resolved, ok := resolveHTTPURL(base, href); ok {
				canonicalLink = &resolved
			}
		}
	}
	if favicon != nil {
		meta.FaviconUrl = favicon
	}

	if meta.Provider == protocol.EmbedKindBilibili && meta.Bvid == nil {
		candidate := ""
		if ogURL, ok := findMeta("og:url"); ok {
			candidate = ogURL
		} else if canonicalLink != nil {
			candidate = *canonicalLink
		}
		if candidate != "" {
			if m := reBvid.FindStringSubmatch(candidate); len(m) > 1 {
				bvid := m[1]
				page := uint32(1)
				if meta.PageNum != nil {
					page = *meta.PageNum
				}
				start := uint32(0)
				if meta.StartSecs != nil {
					start = *meta.StartSecs
				}
				meta.EmbedUrl = strPtr(fmt.Sprintf(
					"https://player.bilibili.com/player.html?bvid=%s&page=%d&t=%d&high_quality=1&autoplay=0",
					bvid, page, start,
				))
				meta.Bvid = &bvid
			}
		}
	}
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
