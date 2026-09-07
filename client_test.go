package itoc360

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testToken = "itoc-test-token-do-not-use"

// successBody mirrors the event row ITOC360 returns on a successful send.
const successBody = `{
	"id": "3f0a1c2e-1111-4222-8333-444455556666",
	"tenant_id": "aaaa1111-2222-3333-4444-555566667777",
	"provider_id": 21,
	"source_id": "bbbb1111-2222-3333-4444-555566667777",
	"type": "ALERT",
	"fingerprint": "9c1185a5c5e9fc54612808977ee8f548",
	"payload": {"status": "firing"},
	"created_at": "2026-09-07T11:04:22.123456+00:00"
}`

// newTestClient starts a server running handler and returns a client aimed at
// it, along with the server for the caller to inspect.
func newTestClient(t *testing.T, handler http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	client, err := NewClient(testToken, WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return client, srv
}

// sampleAlert is a valid alert used wherever the alert itself is not the
// subject of the test.
func sampleAlert() Alert {
	return Alert{
		Fingerprint: "db-primary-disk-full",
		Summary:     "Disk usage on db-primary is at 95%",
		Severity:    SeverityCritical,
		Status:      StatusFiring,
	}
}

func TestNewClientRejectsEmptyToken(t *testing.T) {
	for _, token := range []string{"", "   "} {
		if _, err := NewClient(token); !errors.Is(err, ErrMissingToken) {
			t.Errorf("NewClient(%q) error = %v, want ErrMissingToken", token, err)
		}
	}
}

func TestNewClientDefaults(t *testing.T) {
	client, err := NewClient(testToken)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if client.baseURL != DefaultBaseURL {
		t.Errorf("baseURL = %q, want %q", client.baseURL, DefaultBaseURL)
	}
	if client.httpClient.Timeout != 30*time.Second {
		t.Errorf("timeout = %v, want 30s", client.httpClient.Timeout)
	}
	// The version is read from the build info when the SDK is a dependency,
	// so only the product token is fixed.
	if !strings.HasPrefix(client.userAgent, "itoc360-go/") {
		t.Errorf("userAgent = %q, want the itoc360-go/ prefix", client.userAgent)
	}
	if client.userAgent == "itoc360-go/" {
		t.Error("userAgent carries no version")
	}
}

func TestWithBaseURLTrimsTrailingSlash(t *testing.T) {
	client, err := NewClient(testToken, WithBaseURL("https://example.test/"))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if client.baseURL != "https://example.test" {
		t.Errorf("baseURL = %q, want %q", client.baseURL, "https://example.test")
	}
}

func TestWithHTTPClientIsUsed(t *testing.T) {
	var used bool
	custom := &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		used = true
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(successBody)),
			Header:     http.Header{"Content-Type": []string{"application/json"}},
		}, nil
	})}

	client, err := NewClient(testToken, WithHTTPClient(custom))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if _, err := client.SendAlert(context.Background(), sampleAlert()); err != nil {
		t.Fatalf("SendAlert: %v", err)
	}
	if !used {
		t.Error("custom http.Client was not used")
	}
}

func TestWithUserAgent(t *testing.T) {
	var got string
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, successBody)
	})
	WithUserAgent("acme-pager/2.1")(client)

	if _, err := client.SendAlert(context.Background(), sampleAlert()); err != nil {
		t.Fatalf("SendAlert: %v", err)
	}
	if got != "acme-pager/2.1" {
		t.Errorf("User-Agent = %q, want %q", got, "acme-pager/2.1")
	}
}

func TestSendAlertRequestShape(t *testing.T) {
	var (
		gotMethod string
		gotPath   string
		gotAuth   string
		gotType   string
		gotQuery  string
		gotBody   []byte
	)

	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotType = r.Header.Get("Content-Type")
		gotQuery = r.URL.RawQuery
		gotBody, _ = io.ReadAll(r.Body)

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, successBody)
	})

	resp, err := client.SendAlert(context.Background(), sampleAlert())
	if err != nil {
		t.Fatalf("SendAlert: %v", err)
	}

	if gotMethod != http.MethodPost {
		t.Errorf("method = %q, want POST", gotMethod)
	}
	if gotPath != eventsPath {
		t.Errorf("path = %q, want %q", gotPath, eventsPath)
	}
	if want := "Bearer " + testToken; gotAuth != want {
		t.Errorf("Authorization = %q, want %q", gotAuth, want)
	}
	if gotType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", gotType)
	}
	if gotQuery != "" {
		t.Errorf("query string = %q, want empty: the token must not travel in the URL", gotQuery)
	}
	if strings.Contains(gotQuery, testToken) {
		t.Error("token leaked into the query string")
	}

	var payload alertmanagerPayload
	if err := json.Unmarshal(gotBody, &payload); err != nil {
		t.Fatalf("request body is not valid JSON: %v", err)
	}
	if payload.Status != "firing" {
		t.Errorf("status = %q, want firing", payload.Status)
	}
	if len(payload.Alerts) != 1 {
		t.Fatalf("len(alerts) = %d, want 1", len(payload.Alerts))
	}
	if payload.Alerts[0].Fingerprint != "db-primary-disk-full" {
		t.Errorf("fingerprint = %q, want db-primary-disk-full", payload.Alerts[0].Fingerprint)
	}

	if resp.Type != "ALERT" {
		t.Errorf("response Type = %q, want ALERT", resp.Type)
	}
	if resp.ID != "3f0a1c2e-1111-4222-8333-444455556666" {
		t.Errorf("response ID = %q", resp.ID)
	}
	if resp.CreatedAt.IsZero() {
		t.Error("response CreatedAt was not parsed")
	}
}

func TestSendRawSendsPayloadVerbatim(t *testing.T) {
	var gotBody []byte
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, successBody)
	})

	// A Datadog-shaped payload, to show SendRaw imposes no format of its own.
	in := map[string]any{
		"alert_id":         "42",
		"alert_transition": "Triggered",
		"alert_title":      "CPU high",
		"alert_type":       "error",
	}
	if _, err := client.SendRaw(context.Background(), in); err != nil {
		t.Fatalf("SendRaw: %v", err)
	}

	var out map[string]any
	if err := json.Unmarshal(gotBody, &out); err != nil {
		t.Fatalf("request body is not valid JSON: %v", err)
	}
	for k, want := range in {
		if out[k] != want {
			t.Errorf("body[%q] = %v, want %v", k, out[k], want)
		}
	}
	if _, ok := out["alerts"]; ok {
		t.Error("SendRaw added Alertmanager fields to the payload")
	}
}

func TestSendRawRejectsUnmarshalablePayload(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("request should not have been sent")
	})

	if _, err := client.SendRaw(context.Background(), make(chan int)); err == nil {
		t.Fatal("SendRaw error = nil, want an encoding error")
	}
}

func TestAPIErrors(t *testing.T) {
	tests := []struct {
		name             string
		status           int
		body             string
		wantMessage      string
		wantUnauthorized bool
		wantSubscription bool
		wantRetryable    bool
	}{
		{
			name:        "invalid payload",
			status:      http.StatusBadRequest,
			body:        `{"error":"Invalid payload"}`,
			wantMessage: "Invalid payload",
		},
		{
			name:             "missing token",
			status:           http.StatusUnauthorized,
			body:             `{"error":"Unauthorized"}`,
			wantMessage:      "Unauthorized",
			wantUnauthorized: true,
		},
		{
			name:             "unknown token",
			status:           http.StatusNotFound,
			body:             `{"error":"Source not found"}`,
			wantMessage:      "Source not found",
			wantUnauthorized: true,
		},
		{
			name:             "lapsed subscription",
			status:           http.StatusPaymentRequired,
			body:             `{"error":"Tenant subscription is not active"}`,
			wantMessage:      "Tenant subscription is not active",
			wantSubscription: true,
		},
		{
			// A 404 naming the source is a credential failure, and the
			// wording is matched loosely.
			name:             "unknown token, lowercased",
			status:           http.StatusNotFound,
			body:             `{"error":"source not found"}`,
			wantMessage:      "source not found",
			wantUnauthorized: true,
		},
		{
			// A 404 naming anything else is not.
			name:        "missing tenant",
			status:      http.StatusNotFound,
			body:        `{"error":"Tenant not found"}`,
			wantMessage: "Tenant not found",
		},
		{
			name:          "request timeout",
			status:        http.StatusRequestTimeout,
			body:          `{"error":"Request Timeout"}`,
			wantMessage:   "Request Timeout",
			wantRetryable: true,
		},
		{
			name:          "rate limited",
			status:        http.StatusTooManyRequests,
			body:          `{"error":"Too Many Requests"}`,
			wantMessage:   "Too Many Requests",
			wantRetryable: true,
		},
		{
			name:          "server failure",
			status:        http.StatusInternalServerError,
			body:          `{"error":"Internal Server Error"}`,
			wantMessage:   "Internal Server Error",
			wantRetryable: true,
		},
		{
			name:          "non-JSON gateway reply",
			status:        http.StatusBadGateway,
			body:          "<html>\n  <body>bad gateway</body>\n</html>",
			wantMessage:   "<html> <body>bad gateway</body> </html>",
			wantRetryable: true,
		},
		{
			name:        "empty body",
			status:      http.StatusForbidden,
			body:        "",
			wantMessage: "Forbidden",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			})

			_, err := client.SendAlert(context.Background(), sampleAlert())
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("error = %v, want *APIError", err)
			}
			if apiErr.StatusCode != tt.status {
				t.Errorf("StatusCode = %d, want %d", apiErr.StatusCode, tt.status)
			}
			if apiErr.Message != tt.wantMessage {
				t.Errorf("Message = %q, want %q", apiErr.Message, tt.wantMessage)
			}
			if apiErr.Unauthorized() != tt.wantUnauthorized {
				t.Errorf("Unauthorized() = %v, want %v", apiErr.Unauthorized(), tt.wantUnauthorized)
			}
			if apiErr.SubscriptionInactive() != tt.wantSubscription {
				t.Errorf("SubscriptionInactive() = %v, want %v", apiErr.SubscriptionInactive(), tt.wantSubscription)
			}
			if apiErr.Retryable() != tt.wantRetryable {
				t.Errorf("Retryable() = %v, want %v", apiErr.Retryable(), tt.wantRetryable)
			}
			if strings.Contains(apiErr.Error(), testToken) {
				t.Error("token leaked into the error message")
			}
		})
	}
}

func TestErrorsNeverCarryTheToken(t *testing.T) {
	// An error from every stage that can fail: a rejected request, an
	// unreachable server, and a malformed success body.
	cases := map[string]func(t *testing.T) error{
		"rejected request": func(t *testing.T) error {
			client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"error":"Unauthorized"}`)
			})
			_, err := client.SendAlert(context.Background(), sampleAlert())
			return err
		},
		"unreachable server": func(t *testing.T) error {
			srv := httptest.NewServer(http.NotFoundHandler())
			url := srv.URL
			srv.Close() // nothing is listening any more
			client, err := NewClient(testToken, WithBaseURL(url))
			if err != nil {
				t.Fatalf("NewClient: %v", err)
			}
			_, err = client.SendAlert(context.Background(), sampleAlert())
			return err
		},
		"malformed response": func(t *testing.T) error {
			client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, "{not json")
			})
			_, err := client.SendAlert(context.Background(), sampleAlert())
			return err
		},
	}

	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			err := run(t)
			if err == nil {
				t.Fatal("error = nil, want a failure")
			}
			if strings.Contains(err.Error(), testToken) {
				t.Errorf("token leaked into error: %v", err)
			}
		})
	}
}

func TestContextCancellation(t *testing.T) {
	release := make(chan struct{})
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, successBody)
	})
	defer close(release)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := client.SendAlert(ctx, sampleAlert())
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}

// roundTripperFunc adapts a function to http.RoundTripper.
type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
