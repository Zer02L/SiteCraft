package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	defaultGigaChatBaseURL = "https://gigachat.devices.sberbank.ru/api/v1"
	defaultGigaChatAuthURL = "https://ngw.devices.sberbank.ru:9443/api/v2/oauth"
	defaultGigaChatScope   = "GIGACHAT_API_PERS"
	gigaChatRefreshBuffer  = 60 * time.Second
	gigaChatDefaultTTL     = 30 * time.Minute
)

type cachedGigaChatToken struct {
	token     string
	expiresAt time.Time
}

var (
	gigaChatCacheMu sync.Mutex
	gigaChatCache   = make(map[string]cachedGigaChatToken)
)

// ClearGigaChatTokenCache clears cached GigaChat OAuth access tokens (primarily for tests).
func ClearGigaChatTokenCache() {
	gigaChatCacheMu.Lock()
	clear(gigaChatCache)
	gigaChatCacheMu.Unlock()
}

var defaultMinTsifryCAPaths = []string{
	"/etc/ssl/certs/russian_trusted_root_ca.crt",
	"/etc/ssl/certs/russian_trusted_sub_ca.crt",
	"/usr/local/share/ca-certificates/russian_trusted_root_ca.crt",
	"/usr/local/share/ca-certificates/russian_trusted_sub_ca.crt",
	"certs/russian_trusted_root_ca.pem",
}

// BuildGigaChatTLSConfig constructs a tls.Config trusting the system cert pool plus
// Russian Ministry of Digital Development (MinTsifry RF) CA certificates when present or configured.
func BuildGigaChatTLSConfig(caBundlePath string, insecureSkipVerify bool) (*tls.Config, error) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}

	caBundlePath = strings.TrimSpace(caBundlePath)
	if caBundlePath != "" {
		pemBytes, err := os.ReadFile(filepath.Clean(caBundlePath)) //nolint:gosec // G703: operator-configured GIGACHAT_CA_BUNDLE path
		if err != nil {
			return nil, fmt.Errorf("read GigaChat CA bundle %q: %w", caBundlePath, err)
		}
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("parse GigaChat CA bundle %q: no valid PEM certificates", caBundlePath)
		}
	} else {
		for _, candidate := range defaultMinTsifryCAPaths {
			if pemBytes, err := os.ReadFile(candidate); err == nil {
				_ = pool.AppendCertsFromPEM(pemBytes)
			}
		}
	}

	if insecureSkipVerify {
		slog.Warn("GigaChat TLS verification disabled via GIGACHAT_INSECURE_SKIP_VERIFY")
	}

	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		RootCAs:            pool,
		InsecureSkipVerify: insecureSkipVerify, //nolint:gosec // Explicit opt-in for environments missing MinTsifry root certs
	}, nil
}

type gigaChatHTTPClientKey struct {
	base     *http.Client
	timeout  time.Duration
	caBundle string
	insecure bool
}

var (
	gigaChatHTTPClientMu   sync.RWMutex
	gigaChatHTTPClientPool = make(map[gigaChatHTTPClientKey]*http.Client)
)

func clearGigaChatHTTPClientCache() {
	gigaChatHTTPClientMu.Lock()
	clear(gigaChatHTTPClientPool)
	gigaChatHTTPClientMu.Unlock()
}

func cloneHTTPClientWithGigaChatTLS(client *http.Client) *http.Client {
	caBundle := strings.TrimSpace(os.Getenv("GIGACHAT_CA_BUNDLE"))
	insecure := strings.EqualFold(strings.TrimSpace(os.Getenv("GIGACHAT_INSECURE_SKIP_VERIFY")), "true")

	cacheable := client == nil || isPooledHTTPClient(client)
	var timeout time.Duration
	if client != nil {
		timeout = client.Timeout
		if !cacheable && client.Transport != nil {
			if _, ok := client.Transport.(*http.Transport); !ok {
				cloned := *client
				return &cloned
			}
		}
	}

	cacheKey := gigaChatHTTPClientKey{
		base:     client,
		timeout:  timeout,
		caBundle: caBundle,
		insecure: insecure,
	}
	if cacheable {
		gigaChatHTTPClientMu.RLock()
		if cached, ok := gigaChatHTTPClientPool[cacheKey]; ok {
			gigaChatHTTPClientMu.RUnlock()
			return cached
		}
		gigaChatHTTPClientMu.RUnlock()
	}

	base := client
	if base == nil {
		base = &http.Client{Timeout: 90 * time.Second}
	}
	cloned := *base

	var tr *http.Transport
	if baseTr, ok := base.Transport.(*http.Transport); ok && baseTr != nil {
		tr = baseTr.Clone()
	} else {
		tr = &http.Transport{
			MaxIdleConns:          100,
			MaxIdleConnsPerHost:   20,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
			ForceAttemptHTTP2:     true,
		}
	}

	// Preserve existing RootCAs from injected test clients when no explicit CA bundle override is given.
	if caBundle == "" && tr.TLSClientConfig != nil && tr.TLSClientConfig.RootCAs != nil {
		tlsCfg := tr.TLSClientConfig.Clone()
		for _, candidate := range defaultMinTsifryCAPaths {
			if pemBytes, err := os.ReadFile(candidate); err == nil {
				_ = tlsCfg.RootCAs.AppendCertsFromPEM(pemBytes)
			}
		}
		if insecure {
			tlsCfg.InsecureSkipVerify = true //nolint:gosec // Explicit opt-in
		}
		tr.TLSClientConfig = tlsCfg
	} else {
		tlsCfg, err := BuildGigaChatTLSConfig(caBundle, insecure)
		if err != nil {
			slog.Warn("failed to initialize custom GigaChat TLS config, falling back to system defaults", "error", err)
		} else {
			tr.TLSClientConfig = tlsCfg
		}
	}

	cloned.Transport = tr
	res := &cloned

	if cacheable {
		gigaChatHTTPClientMu.Lock()
		if len(gigaChatHTTPClientPool) >= maxHTTPClientCache {
			clear(gigaChatHTTPClientPool)
		}
		if existing, ok := gigaChatHTTPClientPool[cacheKey]; ok {
			gigaChatHTTPClientMu.Unlock()
			return existing
		}
		gigaChatHTTPClientPool[cacheKey] = res
		gigaChatHTTPClientMu.Unlock()
	}

	return res
}

// GigaChatClient interacts with Sber GigaChat API via OAuth 2.0 token exchange + OpenAI-compatible completions.
type GigaChatClient struct {
	baseURL    string
	authURL    string
	scope      string
	apiKey     string
	model      string
	httpClient *http.Client
	nowFn      func() time.Time
}

// NewGigaChatClient creates a client for Sber GigaChat with OAuth token caching and MinTsifry TLS support.
func NewGigaChatClient(baseURL, apiKey, model string, client *http.Client) *GigaChatClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultGigaChatBaseURL
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")

	authURL := strings.TrimSpace(os.Getenv("GIGACHAT_AUTH_URL"))
	if authURL == "" {
		authURL = defaultGigaChatAuthURL
	}
	scope := strings.TrimSpace(os.Getenv("GIGACHAT_SCOPE"))
	if scope == "" {
		scope = defaultGigaChatScope
	}
	if strings.TrimSpace(model) == "" {
		model = "GigaChat"
	}

	return &GigaChatClient{
		baseURL:    baseURL,
		authURL:    authURL,
		scope:      scope,
		apiKey:     strings.TrimSpace(apiKey),
		model:      model,
		httpClient: cloneHTTPClientWithGigaChatTLS(client),
		nowFn:      time.Now,
	}
}

// SetAuthURL overrides the OAuth endpoint URL (primarily for testing).
func (c *GigaChatClient) SetAuthURL(authURL string) {
	if strings.TrimSpace(authURL) != "" {
		c.authURL = strings.TrimRight(strings.TrimSpace(authURL), "/")
	}
}

// SetScope overrides the GigaChat OAuth scope (e.g. GIGACHAT_API_PERS, GIGACHAT_API_B2B, GIGACHAT_API_CORP).
func (c *GigaChatClient) SetScope(scope string) {
	if strings.TrimSpace(scope) != "" {
		c.scope = strings.TrimSpace(scope)
	}
}

// SetClock overrides the time source (primarily for testing token refresh).
func (c *GigaChatClient) SetClock(nowFn func() time.Time) {
	if nowFn != nil {
		c.nowFn = nowFn
	}
}

func (c *GigaChatClient) Name() string {
	return "gigachat"
}

func (c *GigaChatClient) cacheKey() string {
	sum := sha256.Sum256([]byte(c.authURL + "|" + c.scope + "|" + c.apiKey))
	return hex.EncodeToString(sum[:])
}

func formatGigaChatBasicAuth(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 6 && strings.EqualFold(raw[:6], "basic ") {
		return "Basic " + strings.TrimSpace(raw[6:])
	}
	if strings.Contains(raw, ":") {
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(raw))
	}
	return "Basic " + raw
}

type gigaChatOAuthResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresAt   int64  `json:"expires_at"`
	Error       string `json:"error,omitempty"`
	Message     string `json:"message,omitempty"`
}

func (c *GigaChatClient) invalidateToken() {
	key := c.cacheKey()
	gigaChatCacheMu.Lock()
	delete(gigaChatCache, key)
	gigaChatCacheMu.Unlock()
}

func (c *GigaChatClient) getAccessToken(ctx context.Context, forceRefresh bool) (string, error) {
	if c.apiKey == "" {
		return "", fmt.Errorf("gigachat credentials (api_key / authorization key) are empty")
	}

	key := c.cacheKey()
	now := c.nowFn()

	if !forceRefresh {
		gigaChatCacheMu.Lock()
		entry, ok := gigaChatCache[key]
		gigaChatCacheMu.Unlock()
		if ok && entry.token != "" && now.Add(gigaChatRefreshBuffer).Before(entry.expiresAt) {
			return entry.token, nil
		}
	}

	form := url.Values{}
	form.Set("scope", c.scope)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.authURL, strings.NewReader(form.Encode())) //nolint:gosec // G704: configured GigaChat OAuth endpoint
	if err != nil {
		return "", fmt.Errorf("create GigaChat OAuth request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("RqUID", uuid.New().String())
	req.Header.Set("Authorization", formatGigaChatBasicAuth(c.apiKey))

	resp, err := c.httpClient.Do(req) //nolint:gosec // G704: configured GigaChat OAuth endpoint
	if err != nil {
		return "", fmt.Errorf("GigaChat OAuth request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read GigaChat OAuth response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GigaChat OAuth returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(bytes.TrimSpace(body))))
	}

	var tokenResp gigaChatOAuthResponse
	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return "", fmt.Errorf("parse GigaChat OAuth response: %w", err)
	}
	if strings.TrimSpace(tokenResp.AccessToken) == "" {
		return "", fmt.Errorf("GigaChat OAuth response missing access_token")
	}

	var expiresAt time.Time
	switch {
	case tokenResp.ExpiresAt >= 1_000_000_000_000:
		expiresAt = time.UnixMilli(tokenResp.ExpiresAt)
	case tokenResp.ExpiresAt > 0:
		expiresAt = time.Unix(tokenResp.ExpiresAt, 0)
	default:
		expiresAt = now.Add(gigaChatDefaultTTL)
	}

	gigaChatCacheMu.Lock()
	gigaChatCache[key] = cachedGigaChatToken{
		token:     tokenResp.AccessToken,
		expiresAt: expiresAt,
	}
	gigaChatCacheMu.Unlock()

	return tokenResp.AccessToken, nil
}

func (c *GigaChatClient) GenerateContent(ctx context.Context, prompt string, opts GenerateOpts) (string, error) {
	token, err := c.getAccessToken(ctx, false)
	if err != nil {
		return "", err
	}

	res, err := NewOpenAICompatibleClient(c.baseURL, token, c.model, "gigachat", c.httpClient).GenerateContent(ctx, prompt, opts)
	if err != nil && strings.Contains(err.Error(), "HTTP 401") {
		c.invalidateToken()
		refreshed, refreshErr := c.getAccessToken(ctx, true)
		if refreshErr != nil {
			return "", refreshErr
		}
		return NewOpenAICompatibleClient(c.baseURL, refreshed, c.model, "gigachat", c.httpClient).GenerateContent(ctx, prompt, opts)
	}
	return res, err
}

func (c *GigaChatClient) GenerateSEO(ctx context.Context, text string) (SEOMeta, error) {
	token, err := c.getAccessToken(ctx, false)
	if err != nil {
		return SEOMeta{}, err
	}

	res, err := NewOpenAICompatibleClient(c.baseURL, token, c.model, "gigachat", c.httpClient).GenerateSEO(ctx, text)
	if err != nil && strings.Contains(err.Error(), "HTTP 401") {
		c.invalidateToken()
		refreshed, refreshErr := c.getAccessToken(ctx, true)
		if refreshErr != nil {
			return SEOMeta{}, refreshErr
		}
		return NewOpenAICompatibleClient(c.baseURL, refreshed, c.model, "gigachat", c.httpClient).GenerateSEO(ctx, text)
	}
	return res, err
}
