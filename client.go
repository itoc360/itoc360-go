package itoc360

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is the ITOC360 API endpoint used unless WithBaseURL says
	// otherwise.
	DefaultBaseURL = "https://api.itoc360.app"

	// Version is the version of this SDK. It is the fallback for the
	// User-Agent header when the build carries no module version, which is
	// the case while developing on this module itself.
	Version = "0.1.0"

	// modulePath is this module's import path, used to find its recorded
	// version in the build info.
	modulePath = "github.com/itservtechnology/itoc360-go"

	// eventsPath is the path of the events endpoint under the base URL.
	eventsPath = "/functions/v1/events"

	// maxErrorBody caps how much of an error response is read before the body
	// is discarded, so a misbehaving proxy cannot stream an unbounded reply
	// into an error message.
	maxErrorBody = 8 << 10
)

// Client sends events to a single ITOC360 source. It is safe for concurrent
// use by multiple goroutines.
type Client struct {
	token      string
	baseURL    string
	httpClient *http.Client
	userAgent  string
	now        func() time.Time
}

// Option configures a Client. Options are applied by NewClient in the order
// they are given.
type Option func(*Client)

// WithBaseURL points the client at a different ITOC360 deployment. Use it for
// self-hosted installations and for tests. A trailing slash is ignored.
func WithBaseURL(baseURL string) Option {
	return func(c *Client) {
		c.baseURL = strings.TrimRight(baseURL, "/")
	}
}

// WithHTTPClient supplies the http.Client used for requests, which is where
// timeouts, proxies, transports and instrumentation belong. The default
// client has a 30 second timeout.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.httpClient = hc
		}
	}
}

// WithUserAgent replaces the User-Agent header. The default identifies this
// SDK and its version; prefer appending to it over replacing it.
func WithUserAgent(userAgent string) Option {
	return func(c *Client) {
		if userAgent != "" {
			c.userAgent = userAgent
		}
	}
}

// NewClient returns a Client that authenticates with the given ITOC360 source
// token. It returns ErrMissingToken if the token is empty.
//
// The token is created alongside a source in the ITOC360 web application and
// determines which tenant the events belong to and which payload format the
// endpoint expects. Read it from the environment or a secret store; never
// commit it.
func NewClient(token string, opts ...Option) (*Client, error) {
	if strings.TrimSpace(token) == "" {
		return nil, ErrMissingToken
	}

	c := &Client{
		token:      token,
		baseURL:    DefaultBaseURL,
		httpClient: &http.Client{Timeout: 30 * time.Second},
		userAgent:  "itoc360-go/" + sdkVersion(),
		now:        time.Now,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c, nil
}

// sdkVersion reports the version of this module as recorded in the build,
// which is the accurate value once the SDK is a dependency of another
// program. It falls back to Version when no build info is available or this
// module is the one being built, so the constant and the tag only have to
// agree for that fallback to read well.
func sdkVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return Version
	}
	for _, dep := range info.Deps {
		if dep.Path != modulePath {
			continue
		}
		if v := strings.TrimPrefix(dep.Version, "v"); v != "" && v != "(devel)" {
			return v
		}
		break
	}
	return Version
}

// EventResponse is the event ITOC360 recorded, returned on success.
type EventResponse struct {
	// ID is the identifier of the stored event.
	ID string `json:"id"`
	// TenantID is the organization the source belongs to.
	TenantID string `json:"tenant_id"`
	// ProviderID is the provider the source is configured for.
	ProviderID int64 `json:"provider_id"`
	// SourceID is the source the token resolved to.
	SourceID string `json:"source_id"`
	// Type is "ALERT" for a firing event and "RESOLVE" for a resolved one.
	Type string `json:"type"`
	// Fingerprint is the deduplication key ITOC360 derived from the payload.
	Fingerprint string `json:"fingerprint"`
	// Payload is the body as ITOC360 stored it.
	Payload json.RawMessage `json:"payload"`
	// CreatedAt is when the event was recorded.
	CreatedAt time.Time `json:"created_at"`
}

// SendAlert sends an alert to ITOC360.
//
// The alert is expanded into the Prometheus Alertmanager webhook payload, so
// the source must be configured for a provider that speaks it: prometheus,
// mimir, cortex, loki, signoz or grafana. For any other provider, build that
// vendor's payload and use SendRaw.
//
// A [ValidationError] is returned, without contacting ITOC360, when the alert
// is missing a fingerprint or a summary.
func (c *Client) SendAlert(ctx context.Context, alert Alert) (*EventResponse, error) {
	if err := alert.Validate(); err != nil {
		return nil, err
	}
	return c.SendRaw(ctx, alert.payload(c.now()))
}

// SendRaw sends payload to ITOC360 as the event body, marshalled as JSON.
//
// It applies no shape of its own, so it works with every provider ITOC360
// supports: pass the payload that provider documents. Use SendAlert instead
// when the source speaks the Alertmanager format.
func (c *Client) SendRaw(ctx context.Context, payload any) (*EventResponse, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("itoc360: encoding payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+eventsPath, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("itoc360: building request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		// The transport reports the failure with the request URL attached.
		// The URL carries no credentials, because the token travels in a
		// header, so it is safe to keep the cause.
		return nil, fmt.Errorf("itoc360: sending request: %w", err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, newAPIError(resp)
	}

	var event EventResponse
	if err := json.NewDecoder(resp.Body).Decode(&event); err != nil {
		return nil, fmt.Errorf("itoc360: decoding response: %w", err)
	}
	return &event, nil
}

// newAPIError turns a non-2xx response into an APIError, preferring the
// server's own message when the body is the documented error object.
func newAPIError(resp *http.Response) *APIError {
	apiErr := &APIError{StatusCode: resp.StatusCode}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	if err != nil || len(bytes.TrimSpace(body)) == 0 {
		apiErr.Message = http.StatusText(resp.StatusCode)
		if apiErr.Message == "" {
			apiErr.Message = "no message returned"
		}
		return apiErr
	}

	var payload struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err == nil {
		switch {
		case payload.Error != "":
			apiErr.Message = payload.Error
			return apiErr
		case payload.Message != "":
			apiErr.Message = payload.Message
			return apiErr
		}
	}

	// Not the documented shape — a gateway or proxy replied. Keep a bounded,
	// single-line excerpt so the caller can tell what answered.
	excerpt := strings.TrimSpace(string(body))
	excerpt = strings.Join(strings.Fields(excerpt), " ")
	if len(excerpt) > 200 {
		excerpt = excerpt[:200] + "..."
	}
	apiErr.Message = excerpt
	return apiErr
}
