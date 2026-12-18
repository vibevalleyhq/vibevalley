package net

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/pkg/core"
)

const (
	awsAlgorithm          = "AWS4-HMAC-SHA256"
	awsServiceS3          = "s3"
	unsignedPayload       = "UNSIGNED-PAYLOAD"
	emptySHA256           = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	maxPresignExpiresSecs = 7 * 24 * 60 * 60
	defaultS3Timeout      = 60 * time.Second
	defaultMaxListPages   = 10_000
)

// HMACSHA256 computes RFC 2104 HMAC-SHA256.
func HMACSHA256(key, data []byte) [32]byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(data)
	var out [32]byte
	copy(out[:], mac.Sum(nil))
	return out
}

// URIEncode performs RFC 3986 percent-encoding following AWS SigV4 rules (uppercase hex).
func URIEncode(input string, encodeSlash bool) string {
	var b strings.Builder
	b.Grow(len(input))
	const hexUpper = "0123456789ABCDEF"
	for i := 0; i < len(input); i++ {
		c := input[i]
		isUnreserved := (c >= 'A' && c <= 'Z') ||
			(c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~'
		if isUnreserved || (!encodeSlash && c == '/') {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hexUpper[c>>4])
			b.WriteByte(hexUpper[c&0x0f])
		}
	}
	return b.String()
}

func formatAmzTimestamps(ts time.Time) (amzDate, dateStamp string) {
	utc := ts.UTC()
	return utc.Format("20060102T150405Z"), utc.Format("20060102")
}

// QueryParam is a key-value query pair for deterministic SigV4 canonicalization.
type QueryParam struct {
	Key   string
	Value string
}

func canonicalQueryString(params []QueryParam) string {
	if len(params) == 0 {
		return ""
	}
	encoded := make([]QueryParam, len(params))
	for i, p := range params {
		encoded[i] = QueryParam{
			Key:   URIEncode(p.Key, true),
			Value: URIEncode(p.Value, true),
		}
	}
	slices.SortFunc(encoded, func(a, b QueryParam) int {
		if a.Key != b.Key {
			return strings.Compare(a.Key, b.Key)
		}
		return strings.Compare(a.Value, b.Value)
	})
	var b strings.Builder
	for i, p := range encoded {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(p.Key)
		b.WriteByte('=')
		b.WriteString(p.Value)
	}
	return b.String()
}

func deriveSigningKey(secret core.Secret[string], dateStamp, region string) [32]byte {
	initial := append([]byte("AWS4"), []byte(secret.Expose())...)
	kDate := HMACSHA256(initial, []byte(dateStamp))
	kRegion := HMACSHA256(kDate[:], []byte(region))
	kService := HMACSHA256(kRegion[:], []byte(awsServiceS3))
	return HMACSHA256(kService[:], []byte("aws4_request"))
}

// SigV4Headers holds the signed headers and canonical components produced by SignV4Request.
type SigV4Headers struct {
	Authorization     string
	XAmzDate          string
	XAmzContentSHA256 string
	CanonicalRequest  string
	StringToSign      string
	Signature         string
}

// SignV4Request signs an S3 HTTP request using AWS Signature Version 4.
func SignV4Request(
	method string,
	canonicalURI string,
	queryParams []QueryParam,
	host string,
	extraHeaders map[string]string,
	payloadSHA256 string,
	accessKeyID string,
	secretAccessKey core.Secret[string],
	region string,
	timestamp time.Time,
) SigV4Headers {
	amzDate, dateStamp := formatAmzTimestamps(timestamp)
	canonicalQuery := canonicalQueryString(queryParams)

	type kv struct{ k, v string }
	headers := make([]kv, 0, 3+len(extraHeaders))
	headers = append(headers,
		kv{"host", strings.TrimSpace(host)},
		kv{"x-amz-content-sha256", payloadSHA256},
		kv{"x-amz-date", amzDate},
	)
	for name, val := range extraHeaders {
		lower := strings.ToLower(strings.TrimSpace(name))
		if lower == "host" || lower == "x-amz-content-sha256" || lower == "x-amz-date" {
			continue
		}
		headers = append(headers, kv{lower, strings.TrimSpace(val)})
	}
	slices.SortFunc(headers, func(a, b kv) int {
		if a.k != b.k {
			return strings.Compare(a.k, b.k)
		}
		return strings.Compare(a.v, b.v)
	})

	var canonicalHeaders strings.Builder
	signedNames := make([]string, len(headers))
	for i, h := range headers {
		canonicalHeaders.WriteString(h.k)
		canonicalHeaders.WriteByte(':')
		canonicalHeaders.WriteString(h.v)
		canonicalHeaders.WriteByte('\n')
		signedNames[i] = h.k
	}
	signedHeaders := strings.Join(signedNames, ";")
	canonicalReq := fmt.Sprintf("%s\n%s\n%s\n%s\n%s\n%s",
		method, canonicalURI, canonicalQuery, canonicalHeaders.String(), signedHeaders, payloadSHA256,
	)
	scope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, awsServiceS3)
	stringToSign := fmt.Sprintf("%s\n%s\n%s\n%s",
		awsAlgorithm, amzDate, scope, core.SHA256Hex([]byte(canonicalReq)),
	)

	signingKey := deriveSigningKey(secretAccessKey, dateStamp, region)
	sigBytes := HMACSHA256(signingKey[:], []byte(stringToSign))
	sig := hex.EncodeToString(sigBytes[:])
	auth := fmt.Sprintf("%s Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		awsAlgorithm, accessKeyID, scope, signedHeaders, sig,
	)

	return SigV4Headers{
		Authorization:     auth,
		XAmzDate:          amzDate,
		XAmzContentSHA256: payloadSHA256,
		CanonicalRequest:  canonicalReq,
		StringToSign:      stringToSign,
		Signature:         sig,
	}
}

// PresignV4Get generates an AWS SigV4 presigned GET URL using query authentication.
func PresignV4Get(
	scheme string,
	host string,
	canonicalURI string,
	accessKeyID string,
	secretAccessKey core.Secret[string],
	region string,
	timestamp time.Time,
	expiresSecs uint64,
) string {
	if expiresSecs < 1 {
		expiresSecs = 1
	}
	if expiresSecs > maxPresignExpiresSecs {
		expiresSecs = maxPresignExpiresSecs
	}
	amzDate, dateStamp := formatAmzTimestamps(timestamp)
	scope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, awsServiceS3)
	credential := fmt.Sprintf("%s/%s", accessKeyID, scope)

	params := []QueryParam{
		{Key: "X-Amz-Algorithm", Value: awsAlgorithm},
		{Key: "X-Amz-Credential", Value: credential},
		{Key: "X-Amz-Date", Value: amzDate},
		{Key: "X-Amz-Expires", Value: strconv.FormatUint(expiresSecs, 10)},
		{Key: "X-Amz-SignedHeaders", Value: "host"},
	}
	canonicalQuery := canonicalQueryString(params)
	canonicalHeaders := fmt.Sprintf("host:%s\n", host)
	canonicalReq := fmt.Sprintf("GET\n%s\n%s\n%s\nhost\n%s",
		canonicalURI, canonicalQuery, canonicalHeaders, unsignedPayload,
	)
	stringToSign := fmt.Sprintf("%s\n%s\n%s\n%s",
		awsAlgorithm, amzDate, scope, core.SHA256Hex([]byte(canonicalReq)),
	)
	signingKey := deriveSigningKey(secretAccessKey, dateStamp, region)
	sigBytes := HMACSHA256(signingKey[:], []byte(stringToSign))
	sig := hex.EncodeToString(sigBytes[:])

	return fmt.Sprintf("%s://%s%s?%s&X-Amz-Signature=%s", scheme, host, canonicalURI, canonicalQuery, sig)
}

// S3Config configures an S3-compatible object storage client (AWS S3, R2, MinIO, LocalStack).
type S3Config struct {
	Endpoint        string
	Region          string
	Bucket          string
	Prefix          string
	AccessKeyID     string
	SecretAccessKey core.Secret[string]
	PathStyle       bool
}

// ObjectMeta describes a stored object's metadata.
type ObjectMeta struct {
	Key            string `json:"key"`
	Size           uint64 `json:"size"`
	ContentType    string `json:"contentType,omitempty"`
	ETag           string `json:"etag,omitempty"`
	LastModifiedMS int64  `json:"lastModifiedMs,omitempty"`
}

// ListObjectsV2Page represents one parsed page of an S3 ListObjectsV2 response.
type ListObjectsV2Page struct {
	Objects               []ObjectMeta
	IsTruncated           bool
	NextContinuationToken string
}

type s3EndpointSpec struct {
	scheme   string
	host     string
	basePath string
}

func parseS3Endpoint(cfg S3Config) (s3EndpointSpec, error) {
	if strings.TrimSpace(cfg.Endpoint) == "" {
		host := fmt.Sprintf("%s.s3.%s.amazonaws.com", cfg.Bucket, cfg.Region)
		if cfg.PathStyle {
			host = fmt.Sprintf("s3.%s.amazonaws.com", cfg.Region)
		}
		return s3EndpointSpec{scheme: "https", host: host}, nil
	}
	parsed, err := url.Parse(cfg.Endpoint)
	if err != nil {
		return s3EndpointSpec{}, fmt.Errorf("invalid S3 endpoint %q: %w", cfg.Endpoint, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return s3EndpointSpec{}, fmt.Errorf("S3 endpoint must use http or https: %q", cfg.Endpoint)
	}
	rawHost := parsed.Hostname()
	if rawHost == "" {
		return s3EndpointSpec{}, fmt.Errorf("S3 endpoint missing host: %q", cfg.Endpoint)
	}
	host := rawHost
	if !cfg.PathStyle {
		host = cfg.Bucket + "." + rawHost
	}
	if port := parsed.Port(); port != "" {
		host = host + ":" + port
	}
	return s3EndpointSpec{
		scheme:   parsed.Scheme,
		host:     host,
		basePath: strings.TrimRight(parsed.Path, "/"),
	}, nil
}

func (e s3EndpointSpec) objectURI(cfg S3Config, fullKey string) string {
	encKey := URIEncode(fullKey, false)
	if cfg.PathStyle {
		return fmt.Sprintf("%s/%s/%s", e.basePath, URIEncode(cfg.Bucket, true), encKey)
	}
	return fmt.Sprintf("%s/%s", e.basePath, encKey)
}

func (e s3EndpointSpec) bucketURI(cfg S3Config) string {
	if cfg.PathStyle {
		return fmt.Sprintf("%s/%s", e.basePath, URIEncode(cfg.Bucket, true))
	}
	if e.basePath == "" {
		return "/"
	}
	return e.basePath + "/"
}

func (e s3EndpointSpec) fullURL(canonicalURI string, params []QueryParam) string {
	base := fmt.Sprintf("%s://%s%s", e.scheme, e.host, canonicalURI)
	if len(params) == 0 {
		return base
	}
	return base + "?" + canonicalQueryString(params)
}

// S3Client is a lightweight pure-stdlib AWS SigV4 S3 client.
type S3Client struct {
	config       S3Config
	endpoint     s3EndpointSpec
	httpClient   *http.Client
	clock        core.Clock
	retryPolicy  core.RetryPolicy
	maxListPages int
}

// NewS3Client validates cfg and creates an S3Client.
func NewS3Client(cfg S3Config) (*S3Client, error) {
	if strings.TrimSpace(cfg.Bucket) == "" {
		return nil, errors.New("S3 bucket must not be empty")
	}
	if strings.TrimSpace(cfg.Region) == "" {
		return nil, errors.New("S3 region must not be empty")
	}
	if strings.TrimSpace(cfg.AccessKeyID) == "" || cfg.SecretAccessKey.IsEmpty() {
		return nil, errors.New("S3 credentials must not be empty")
	}
	ep, err := parseS3Endpoint(cfg)
	if err != nil {
		return nil, err
	}
	return &S3Client{
		config:       cfg,
		endpoint:     ep,
		httpClient:   &http.Client{Timeout: defaultS3Timeout},
		clock:        core.DefaultClock(),
		retryPolicy:  core.RetryPolicy{MaxRetries: 3, InitialBackoff: 100 * time.Millisecond, MaxBackoff: 2 * time.Second},
		maxListPages: defaultMaxListPages,
	}, nil
}

// WithClock overrides the clock used for SigV4 timestamps (for deterministic tests).
func (c *S3Client) WithClock(clk core.Clock) *S3Client {
	if clk != nil {
		c.clock = clk
	}
	return c
}

// WithHTTPClient overrides the underlying *http.Client.
func (c *S3Client) WithHTTPClient(hc *http.Client) *S3Client {
	if hc != nil {
		c.httpClient = hc
	}
	return c
}

func normalizeS3Key(key string) (string, error) {
	trimmed := strings.Trim(strings.TrimSpace(key), "/")
	if trimmed == "" || strings.Contains(trimmed, "..") {
		return "", fmt.Errorf("invalid S3 object key %q", key)
	}
	return trimmed, nil
}

func (c *S3Client) prefixedKey(normKey string) string {
	p := strings.Trim(strings.TrimSpace(c.config.Prefix), "/")
	if p == "" {
		return normKey
	}
	return p + "/" + normKey
}

func (c *S3Client) sendSigned(ctx context.Context, method, canonicalURI string, params []QueryParam, extraHeaders map[string]string, body []byte) (*http.Response, error) {
	payloadHash := emptySHA256
	if len(body) > 0 {
		payloadHash = core.SHA256Hex(body)
	}
	fullURL := c.endpoint.fullURL(canonicalURI, params)

	return core.RunWithRetry(ctx, c.retryPolicy, func(err error) core.RetryDecision {
		if he, ok := errors.AsType[*HTTPError](err); ok && he.Retryable {
			return core.RetryAfter(he.RetryAfter)
		}
		return core.StopRetry()
	}, func(ctx context.Context, _ int) (*http.Response, error) {
		signed := SignV4Request(
			method,
			canonicalURI,
			params,
			c.endpoint.host,
			extraHeaders,
			payloadHash,
			c.config.AccessKeyID,
			c.config.SecretAccessKey,
			c.config.Region,
			c.clock.Now(),
		)
		var r io.Reader
		if len(body) > 0 {
			r = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, fullURL, r)
		if err != nil {
			return nil, err
		}
		req.Host = c.endpoint.host
		req.Header.Set("X-Amz-Date", signed.XAmzDate)
		req.Header.Set("X-Amz-Content-Sha256", signed.XAmzContentSHA256)
		req.Header.Set("Authorization", signed.Authorization)
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, &HTTPError{Kind: HTTPErrTransport, Retryable: true, Cause: err}
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusInternalServerError || resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusGatewayTimeout {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			return nil, &HTTPError{Kind: HTTPErrStatus, Status: resp.StatusCode, Retryable: true}
		}
		return resp, nil
	})
}

// Put uploads bytes to key with optional contentType and returns ObjectMeta.
func (c *S3Client) Put(ctx context.Context, key string, data []byte, contentType string) (ObjectMeta, error) {
	norm, err := normalizeS3Key(key)
	if err != nil {
		return ObjectMeta{}, err
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	uri := c.endpoint.objectURI(c.config, c.prefixedKey(norm))
	resp, err := c.sendSigned(ctx, http.MethodPut, uri, nil, map[string]string{"content-type": contentType}, data)
	if err != nil {
		return ObjectMeta{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := ReadBounded(resp.Body, 4096)
		return ObjectMeta{}, &HTTPError{Kind: HTTPErrStatus, Status: resp.StatusCode, Message: string(msg)}
	}
	etag := strings.Trim(strings.TrimSpace(resp.Header.Get("ETag")), `"`)
	if etag == "" {
		etag = core.SHA256Hex(data)
	}
	return ObjectMeta{
		Key:            norm,
		Size:           uint64(len(data)),
		ContentType:    contentType,
		ETag:           etag,
		LastModifiedMS: c.clock.NowMS(),
	}, nil
}

// Get downloads key, returning (nil, false, nil) on HTTP 404.
func (c *S3Client) Get(ctx context.Context, key string) ([]byte, bool, error) {
	norm, err := normalizeS3Key(key)
	if err != nil {
		return nil, false, err
	}
	uri := c.endpoint.objectURI(c.config, c.prefixedKey(norm))
	resp, err := c.sendSigned(ctx, http.MethodGet, uri, nil, nil, nil)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := ReadBounded(resp.Body, 4096)
		return nil, false, &HTTPError{Kind: HTTPErrStatus, Status: resp.StatusCode, Message: string(msg)}
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, false, &HTTPError{Kind: HTTPErrTransport, Retryable: true, Cause: err}
	}
	return data, true, nil
}

// Head fetches object metadata for key, returning (ObjectMeta{}, false, nil) on HTTP 404.
func (c *S3Client) Head(ctx context.Context, key string) (ObjectMeta, bool, error) {
	norm, err := normalizeS3Key(key)
	if err != nil {
		return ObjectMeta{}, false, err
	}
	uri := c.endpoint.objectURI(c.config, c.prefixedKey(norm))
	resp, err := c.sendSigned(ctx, http.MethodHead, uri, nil, nil, nil)
	if err != nil {
		return ObjectMeta{}, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ObjectMeta{}, false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ObjectMeta{}, false, &HTTPError{Kind: HTTPErrStatus, Status: resp.StatusCode}
	}
	size, _ := strconv.ParseUint(strings.TrimSpace(resp.Header.Get("Content-Length")), 10, 64)
	lm := parseS3Timestamp(resp.Header.Get("Last-Modified"))
	return ObjectMeta{
		Key:            norm,
		Size:           size,
		ContentType:    strings.TrimSpace(resp.Header.Get("Content-Type")),
		ETag:           strings.Trim(strings.TrimSpace(resp.Header.Get("ETag")), `"`),
		LastModifiedMS: lm,
	}, true, nil
}

// Delete removes key, returning (false, nil) on HTTP 404.
func (c *S3Client) Delete(ctx context.Context, key string) (bool, error) {
	norm, err := normalizeS3Key(key)
	if err != nil {
		return false, err
	}
	uri := c.endpoint.objectURI(c.config, c.prefixedKey(norm))
	resp, err := c.sendSigned(ctx, http.MethodDelete, uri, nil, nil, nil)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := ReadBounded(resp.Body, 4096)
		return false, &HTTPError{Kind: HTTPErrStatus, Status: resp.StatusCode, Message: string(msg)}
	}
	return true, nil
}

// List enumerates objects under prefix using ListObjectsV2 pagination.
func (c *S3Client) List(ctx context.Context, prefix string) ([]ObjectMeta, error) {
	normPrefix := strings.TrimLeft(strings.TrimSpace(prefix), "/")
	cfgPrefix := strings.Trim(strings.TrimSpace(c.config.Prefix), "/")
	fullPrefix := normPrefix
	stripPrefix := ""
	if cfgPrefix != "" {
		stripPrefix = cfgPrefix + "/"
		if normPrefix == "" {
			fullPrefix = stripPrefix
		} else {
			fullPrefix = stripPrefix + normPrefix
		}
	}
	uri := c.endpoint.bucketURI(c.config)
	var out []ObjectMeta
	var token string
	seenTokens := make(map[string]struct{})
	for page := 1; ; page++ {
		if page > c.maxListPages {
			return nil, fmt.Errorf("S3 ListObjectsV2 exceeded max pages (%d)", c.maxListPages)
		}
		params := []QueryParam{{Key: "list-type", Value: "2"}}
		if fullPrefix != "" {
			params = append(params, QueryParam{Key: "prefix", Value: fullPrefix})
		}
		if token != "" {
			params = append(params, QueryParam{Key: "continuation-token", Value: token})
		}
		resp, err := c.sendSigned(ctx, http.MethodGet, uri, params, nil, nil)
		if err != nil {
			return nil, err
		}
		rawXML, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, &HTTPError{Kind: HTTPErrStatus, Status: resp.StatusCode, Message: string(rawXML)}
		}
		parsed, err := ParseListObjectsV2XML(rawXML, stripPrefix)
		if err != nil {
			return nil, err
		}
		out = append(out, parsed.Objects...)
		if !parsed.IsTruncated || parsed.NextContinuationToken == "" {
			break
		}
		if _, dup := seenTokens[parsed.NextContinuationToken]; dup {
			return nil, fmt.Errorf("S3 ListObjectsV2 repeated continuation token %q", parsed.NextContinuationToken)
		}
		seenTokens[parsed.NextContinuationToken] = struct{}{}
		token = parsed.NextContinuationToken
	}
	slices.SortFunc(out, func(a, b ObjectMeta) int {
		return strings.Compare(a.Key, b.Key)
	})
	return out, nil
}

// PresignedGetURL generates a SigV4 presigned GET URL using the client's injected clock.
func (c *S3Client) PresignedGetURL(key string, expiresSecs uint64) (string, error) {
	norm, err := normalizeS3Key(key)
	if err != nil {
		return "", err
	}
	uri := c.endpoint.objectURI(c.config, c.prefixedKey(norm))
	return PresignV4Get(
		c.endpoint.scheme,
		c.endpoint.host,
		uri,
		c.config.AccessKeyID,
		c.config.SecretAccessKey,
		c.config.Region,
		c.clock.Now(),
		expiresSecs,
	), nil
}

type xmlListBucketResult struct {
	IsTruncated           string `xml:"IsTruncated"`
	NextContinuationToken string `xml:"NextContinuationToken"`
	Contents              []struct {
		Key          string `xml:"Key"`
		LastModified string `xml:"LastModified"`
		ETag         string `xml:"ETag"`
		Size         uint64 `xml:"Size"`
	} `xml:"Contents"`
}

// ParseListObjectsV2XML parses an S3 ListObjectsV2 XML body into a ListObjectsV2Page.
func ParseListObjectsV2XML(raw []byte, stripPrefix string) (ListObjectsV2Page, error) {
	var doc xmlListBucketResult
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return ListObjectsV2Page{}, fmt.Errorf("invalid S3 XML response: %w", err)
	}
	page := ListObjectsV2Page{
		IsTruncated:           strings.EqualFold(strings.TrimSpace(doc.IsTruncated), "true"),
		NextContinuationToken: strings.TrimSpace(doc.NextContinuationToken),
	}
	for _, item := range doc.Contents {
		k := item.Key
		if stripPrefix != "" {
			rest, ok := strings.CutPrefix(k, stripPrefix)
			if !ok || rest == "" {
				continue
			}
			k = rest
		}
		page.Objects = append(page.Objects, ObjectMeta{
			Key:            k,
			Size:           item.Size,
			ETag:           strings.Trim(strings.TrimSpace(item.ETag), `"`),
			LastModifiedMS: parseS3Timestamp(item.LastModified),
		})
	}
	return page, nil
}

func parseS3Timestamp(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, http.TimeFormat, time.RFC1123, time.RFC1123Z} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}
