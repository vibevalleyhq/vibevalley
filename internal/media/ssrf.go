package media

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

// ErrRedirectDisallowed signals that an outbound download attempted an HTTP redirect.
var ErrRedirectDisallowed = errors.New("redirects are disallowed")

// NewSafeDownloadFetcher returns an outbound HTTP Fetcher enforcing:
//   - HTTPS on port 443 only (validated via pkg/net.ValidatePublicHTTPSURL)
//   - No redirects
//   - No Authorization / Cookie headers forwarded
//   - DNS-pinned socket DialContext rejecting all forbidden IPs via pkg/net.SSRFSafeDialer
func NewSafeDownloadFetcher(defaultTimeout time.Duration) Fetcher {
	if defaultTimeout <= 0 {
		defaultTimeout = 60 * time.Second
	}
	safeDialer := kitnet.NewSSRFSafeDialer(15 * time.Second)
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if _, port, err := net.SplitHostPort(addr); err != nil || port != "443" {
				return nil, kitnet.ErrSSRFBadURL
			}
			return safeDialer.DialContext(ctx, network, addr)
		},
		TLSHandshakeTimeout: 15 * time.Second,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   defaultTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return ErrRedirectDisallowed
		},
	}
	return FetchFunc(func(ctx context.Context, req HTTPRequest) (*HTTPResponse, error) {
		if _, err := kitnet.ValidatePublicHTTPSURL(req.URL); err != nil {
			return nil, err
		}
		return doHTTPFetch(ctx, client, req, true)
	})
}

// NewStandardHTTPFetcher returns a no-redirect HTTP client suitable for MOSS API calls.
func NewStandardHTTPFetcher(defaultTimeout time.Duration) Fetcher {
	if defaultTimeout <= 0 {
		defaultTimeout = 120 * time.Second
	}
	client := &http.Client{
		Timeout: defaultTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return ErrRedirectDisallowed
		},
	}
	return FetchFunc(func(ctx context.Context, req HTTPRequest) (*HTTPResponse, error) {
		return doHTTPFetch(ctx, client, req, false)
	})
}

func doHTTPFetch(ctx context.Context, client *http.Client, req HTTPRequest, stripAuth bool) (*HTTPResponse, error) {
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}
	httpReq, err := http.NewRequestWithContext(ctx, req.Method, req.URL, req.Body)
	if err != nil {
		return nil, err
	}
	for _, h := range req.Headers {
		if stripAuth && (strings.EqualFold(h[0], "authorization") || strings.EqualFold(h[0], "cookie")) {
			continue
		}
		httpReq.Header.Set(h[0], h[1])
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, ErrFetchTimeout
		}
		return nil, err
	}
	headers := make([][2]string, 0, len(resp.Header))
	for k, vals := range resp.Header {
		if len(vals) > 0 {
			headers = append(headers, [2]string{strings.ToLower(k), vals[0]})
		}
	}
	return &HTTPResponse{
		Status:  resp.StatusCode,
		Headers: headers,
		Body:    resp.Body,
	}, nil
}
