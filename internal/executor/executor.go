package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"llmgate/internal/auth"
	"llmgate/internal/provider"
	"llmgate/internal/types"
)

const (
	defaultConnectTimeout = 60 * time.Second
	defaultTTFBTimeout    = 30 * time.Second
	maxResponseBytes      = 64 << 20
	defaultUserAgent      = "llmgate/0.1"
)

var (
	ErrRedirectRefused = errors.New("executor: upstream redirect refused")
	ErrInvalidModel    = errors.New("executor: invalid model")
)

type Config struct {
	ConnectTimeout time.Duration
	TTFBTimeout    time.Duration
}

type Request struct {
	Provider    *provider.Provider
	Transport   *provider.Transport
	Target      types.Format
	Model       *provider.Model
	Body        map[string]any
	Stream      bool
	Account     *auth.Account
	TTFBTimeout time.Duration
}

type Result struct {
	Status int
	Header http.Header
	Body   io.ReadCloser
	JSON   map[string]any
}

type Executor struct {
	cfg    Config
	client *http.Client
}

func New(cfg Config) *Executor {
	if cfg.ConnectTimeout <= 0 {
		cfg.ConnectTimeout = defaultConnectTimeout
	}
	if cfg.TTFBTimeout <= 0 {
		cfg.TTFBTimeout = defaultTTFBTimeout
	}
	dialer := &net.Dialer{Timeout: cfg.ConnectTimeout, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   10,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	return &Executor{cfg: cfg, client: &http.Client{Transport: transport, CheckRedirect: checkRedirect}}
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("%w: stopped after 10 redirects", ErrRedirectRefused)
	}
	if len(via) > 0 && !sameOrigin(req.URL, via[0].URL) {
		return fmt.Errorf("%w: cross-origin redirect to %s", ErrRedirectRefused, req.URL.Host)
	}
	return nil
}

func sameOrigin(left, right *url.URL) bool {
	return strings.EqualFold(left.Scheme, right.Scheme) &&
		strings.EqualFold(left.Hostname(), right.Hostname()) &&
		effectivePort(left) == effectivePort(right)
}

func effectivePort(value *url.URL) string {
	if port := value.Port(); port != "" {
		return port
	}
	if strings.EqualFold(value.Scheme, "https") {
		return "443"
	}
	return "80"
}

func (e *Executor) Do(ctx context.Context, req *Request) (*Result, error) {
	if req == nil || req.Provider == nil {
		return nil, errors.New("executor: provider is required")
	}
	target := req.Target
	if target == "" {
		target = targetFormat(req)
	}
	url, err := targetURL(req, target)
	if err != nil {
		return nil, err
	}
	headers := requestHeaders(req, target)
	payload, err := requestPayload(req)
	if err != nil {
		return nil, err
	}

	ttfb := req.TTFBTimeout
	if ttfb <= 0 {
		ttfb = e.cfg.TTFBTimeout
	}
	resp, err := e.post(ctx, url, headers, payload, ttfb)
	if err != nil {
		return nil, err
	}
	return e.result(resp, req.Stream)
}

func (e *Executor) post(ctx context.Context, url string, headers http.Header, payload []byte, ttfb time.Duration) (*http.Response, error) {
	requestCtx, cancel := context.WithCancel(ctx)
	timer := time.AfterFunc(ttfb, cancel)

	httpReq, err := http.NewRequestWithContext(requestCtx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		timer.Stop()
		cancel()
		return nil, err
	}
	httpReq.Header = headers.Clone()

	resp, err := e.client.Do(httpReq)
	stopped := timer.Stop()
	if err != nil {
		cancel()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !stopped {
			return nil, fmt.Errorf("upstream %s: time to first byte timeout after %s", url, ttfb)
		}
		return nil, fmt.Errorf("upstream %s: %w", url, err)
	}
	if !stopped {
		resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("upstream %s: time to first byte timeout after %s", url, ttfb)
	}
	return resp, nil
}

func (e *Executor) result(resp *http.Response, stream bool) (*Result, error) {
	result := &Result{Status: resp.StatusCode, Header: resp.Header, Body: resp.Body}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return result, nil
	}

	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(contentType, "text/event-stream") {
		if stream {
			return result, nil
		}
		return mergeStream(result)
	}
	if stream && !strings.Contains(contentType, "json") {
		return result, nil
	}
	return readJSON(result)
}

func readJSON(result *Result) (*Result, error) {
	defer result.Body.Close()
	data, err := io.ReadAll(io.LimitReader(result.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("read upstream response: %w", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("decode upstream response: %w", err)
	}
	result.JSON = payload
	return result, nil
}

func mergeStream(result *Result) (*Result, error) {
	defer result.Body.Close()
	payload, err := ReadOpenAIStream(result.Body)
	if err != nil {
		return nil, err
	}
	result.JSON = payload
	return result, nil
}

func targetFormat(req *Request) types.Format {
	if req.Transport != nil && req.Transport.Format != "" {
		return req.Transport.Format
	}
	if req.Model != nil && req.Model.TargetFormat != "" {
		return req.Model.TargetFormat
	}
	return req.Provider.Format
}

func targetURL(req *Request, target types.Format) (string, error) {
	base := req.Provider.BaseURL
	if req.Transport != nil && req.Transport.BaseURL != "" {
		base = req.Transport.BaseURL
	}
	if base == "" || strings.Contains(base, "{") {
		return "", fmt.Errorf("executor: invalid upstream base URL %q", base)
	}
	if target != types.FormatGemini {
		return base, nil
	}

	model := ""
	if req.Model != nil {
		model = req.Model.UpstreamID
		if model == "" {
			model = req.Model.ID
		}
	}
	if model == "" {
		return "", errors.New("executor: gemini request requires a model")
	}
	if !ValidGeminiModel(model) {
		return "", fmt.Errorf("%w: invalid gemini model id", ErrInvalidModel)
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("executor: invalid upstream base URL %q", base)
	}
	action := ":generateContent"
	if req.Stream {
		action = ":streamGenerateContent"
		query := parsed.Query()
		query.Set("alt", "sse")
		parsed.RawQuery = query.Encode()
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/" + model + action
	return parsed.String(), nil
}

func ValidGeminiModel(value string) bool {
	if len(value) == 0 || len(value) > 200 {
		return false
	}
	for index, char := range value {
		letter := char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z'
		digit := char >= '0' && char <= '9'
		if index == 0 {
			if !letter && !digit {
				return false
			}
			continue
		}
		if !letter && !digit && char != '.' && char != '_' && char != '-' && char != '@' {
			return false
		}
	}
	return true
}

func requestPayload(req *Request) ([]byte, error) {
	body := make(map[string]any, len(req.Body)+1)
	for key, value := range req.Body {
		body[key] = value
	}
	body["stream"] = req.Stream
	if !req.Stream {
		delete(body, "stream_options")
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode upstream request: %w", err)
	}
	return payload, nil
}

func requestHeaders(req *Request, target types.Format) http.Header {
	headers := make(http.Header)
	headers.Set("Content-Type", "application/json")

	configured := req.Provider.Headers
	if req.Transport != nil && req.Transport.Headers != nil {
		configured = req.Transport.Headers
	}
	for key, value := range configured {
		headers.Set(key, value)
	}

	if req.Account != nil {
		spec := authSpec(req, target)
		value := req.Account.Key
		if strings.EqualFold(spec.Scheme, "bearer") {
			value = "Bearer " + value
		}
		headers.Set(spec.Header, value)
	}
	if req.Stream {
		headers.Set("Accept", "text/event-stream")
	}
	if headers.Get("User-Agent") == "" {
		headers.Set("User-Agent", defaultUserAgent)
	}
	return headers
}

func authSpec(req *Request, target types.Format) provider.Auth {
	var spec provider.Auth
	switch {
	case req.Transport != nil && req.Transport.Auth != nil && req.Transport.Auth.Header != "":
		spec = *req.Transport.Auth
	case req.Provider.Auth.Header != "":
		spec = req.Provider.Auth
	case target == types.FormatClaude:
		spec = provider.Auth{Header: "x-api-key", Scheme: "raw"}
	case target == types.FormatGemini:
		spec = provider.Auth{Header: "x-goog-api-key", Scheme: "raw"}
	default:
		spec = provider.Auth{Header: "Authorization", Scheme: "bearer"}
	}
	if spec.Scheme == "" {
		spec.Scheme = "bearer"
	}
	return spec
}
