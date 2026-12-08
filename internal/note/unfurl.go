package note

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/cache"
	"vibevalley.dev/vibevalley/kit/core"
	kitnet "vibevalley.dev/vibevalley/kit/net"
)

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
	if host == "localhost" ||
		strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") ||
		strings.HasSuffix(host, ".arpa") ||
		host == "metadata" {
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
