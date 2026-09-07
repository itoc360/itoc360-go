# ITOC360 Go SDK

[![Go Reference](https://pkg.go.dev/badge/github.com/itservtechnology/itoc360-go.svg)](https://pkg.go.dev/github.com/itservtechnology/itoc360-go)
[![Test](https://github.com/itservtechnology/itoc360-go/actions/workflows/test.yml/badge.svg)](https://github.com/itservtechnology/itoc360-go/actions/workflows/test.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)

Go client for the [ITOC360](https://www.itoc360.com) Events API.

ITOC360 is an incident management and on-call platform. This SDK sends
events to an ITOC360 source, which runs them through your escalation policies,
on-call schedules and notification channels — SMS, voice calls, email and push.

Zero dependencies outside the standard library.

## Installation

```bash
go get github.com/itservtechnology/itoc360-go
```

Requires Go 1.22 or later.

## Quick start

```go
package main

import (
	"context"
	"log"
	"os"

	"github.com/itservtechnology/itoc360-go"
)

func main() {
	client, err := itoc360.NewClient(os.Getenv("ITOC360_TOKEN"))
	if err != nil {
		log.Fatal(err)
	}

	_, err = client.SendAlert(context.Background(), itoc360.Alert{
		Fingerprint: "db-primary-disk-full",
		Summary:     "Disk usage on db-primary is at 95%",
		Severity:    itoc360.SeverityCritical,
		Status:      itoc360.StatusFiring,
	})
	if err != nil {
		log.Fatal(err)
	}
}
```

## Authentication

Every request carries a **source token**. Create a source in the
[ITOC360 app](https://itoc360.app), choose its provider type, and copy the
token it generates. The
token identifies both the organization the events belong to and the payload
format the endpoint expects.

The SDK sends it as an RFC 6750 bearer token. Read it from the environment or
a secret store — never commit it, and never put it in a URL.

## Sending alerts

`SendAlert` takes a provider-independent `Alert` and expands it into the
Prometheus Alertmanager webhook payload:

```go
alert := itoc360.Alert{
	Fingerprint: "db-primary-disk-full",
	Summary:     "Disk usage on db-primary is at 95%",
	Description: "The data volume has less than 5% free space left.",
	Severity:    itoc360.SeverityCritical,
	Status:      itoc360.StatusFiring,
	Labels: map[string]string{
		"instance": "db-01",
		"service":  "payments",
	},
}

resp, err := client.SendAlert(ctx, alert)
```

Resolve it later by sending the same fingerprint with `StatusResolved`:

```go
_, err = client.SendAlert(ctx, itoc360.Alert{
	Fingerprint: "db-primary-disk-full",
	Summary:     "Disk usage on db-primary is back to normal",
	Status:      itoc360.StatusResolved,
})
```

### Fingerprints

`Fingerprint` is the deduplication key. ITOC360 groups every event carrying the
same fingerprint into one alert, so an event whose fingerprint matches an open
alert updates it instead of paging someone again.

Derive it from whatever makes the condition unique — the host, the check and
the object it watches — and keep it identical between the firing and the
resolved event. A value that changes per run raises a new alert every time.

### Severity

`Severity` becomes the alert's priority in ITOC360:

| Severity           | Priority |
| ------------------ | -------- |
| `SeverityCritical` | CRITICAL |
| `SeverityError`    | HIGH     |
| `SeverityWarning`  | MEDIUM   |
| `SeverityInfo`     | LOW      |

Defaults to `SeverityWarning` when unset.

### Which sources SendAlert works with

`SendAlert` produces the Alertmanager payload, so the source must be configured
for a provider that speaks it:

`prometheus` · `mimir` · `cortex` · `loki` · `signoz` · `grafana`

## Other providers

ITOC360 supports over forty providers, each expecting its own vendor payload —
Datadog, Zabbix, Dynatrace, CloudWatch, Splunk and the rest. `SendRaw` sends
any value that marshals to JSON and imposes no shape of its own:

```go
_, err := client.SendRaw(ctx, map[string]any{
	"alert_id":         "42",
	"alert_transition": "Triggered",
	"alert_title":      "CPU high on web-03",
	"alert_type":       "error",
})
```

Match the payload to the provider your source is configured for; see the
[ITOC360 documentation](https://docs.itoc360.com) for each format.

## Configuration

```go
client, err := itoc360.NewClient(token,
	itoc360.WithBaseURL("https://itoc360.internal.example"),
	itoc360.WithHTTPClient(&http.Client{Timeout: 10 * time.Second}),
	itoc360.WithUserAgent("acme-pager/2.1"),
)
```

| Option            | Purpose                                                        |
| ----------------- | -------------------------------------------------------------- |
| `WithBaseURL`     | Point at a self-hosted deployment or a test server              |
| `WithHTTPClient`  | Supply your own timeouts, proxy, transport or instrumentation   |
| `WithUserAgent`   | Identify your application in ITOC360's request logs             |

The default base URL is `https://api.itoc360.app` and the default timeout is
30 seconds.

## Error handling

A rejected request returns an `*APIError` carrying the status and the server's
own message. Neither the token nor any request header ever appears in it.

```go
_, err := client.SendAlert(ctx, alert)

var apiErr *itoc360.APIError
switch {
case errors.As(err, &apiErr) && apiErr.Unauthorized():
	// The token is missing or matches no source.
case errors.As(err, &apiErr) && apiErr.SubscriptionInactive():
	// The organization's ITOC360 subscription has lapsed; the event was dropped.
case errors.As(err, &apiErr) && apiErr.Retryable():
	// A server-side failure — worth sending again.
case err != nil:
	log.Printf("sending alert: %v", err)
}
```

An `Alert` missing its fingerprint or summary is rejected locally with a
`*ValidationError`, before any request is made.

## Development

```bash
go test ./...
go vet ./...
```

The tests run entirely against `net/http/httptest` and never contact ITOC360.

## Links

- [itoc360.com](https://www.itoc360.com) — product
- [itoc360.app](https://itoc360.app) — sign in
- [docs.itoc360.com](https://docs.itoc360.com) — documentation

## License

Apache License 2.0. Copyright 2026 ITOC360 INC. See [LICENSE](LICENSE).
