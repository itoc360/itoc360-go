// Package itoc360 is the Go client for the ITOC360 Events API.
//
// ITOC360 is an incident management and on-call platform. This package sends
// events to an ITOC360 source, which then runs them through the tenant's
// escalation policies, on-call schedules and notification channels.
//
// # Authentication
//
// Every request is authenticated with a source token. A source is created in
// the ITOC360 web application; each one carries its own token and is bound to
// a single provider type. The token is sent as an RFC 6750 bearer token.
//
//	client, err := itoc360.NewClient(os.Getenv("ITOC360_TOKEN"))
//	if err != nil {
//		return err
//	}
//
// # Sending alerts
//
// [Client.SendAlert] takes a provider-independent [Alert] and expands it into
// the Prometheus Alertmanager webhook payload. It works with any source whose
// provider speaks that format: prometheus, mimir, cortex, loki, signoz and
// grafana.
//
//	_, err = client.SendAlert(ctx, itoc360.Alert{
//		Fingerprint: "db-primary-disk-full",
//		Summary:     "Disk usage on db-primary is at 95%",
//		Severity:    itoc360.SeverityCritical,
//		Status:      itoc360.StatusFiring,
//	})
//
// Fingerprint is the deduplication key. ITOC360 groups every event carrying
// the same fingerprint into one alert, so send the same value for the firing
// and the resolved event, and a different value for an unrelated alert.
//
// # Sending other payloads
//
// A source configured for a different provider — Datadog, Zabbix, Dynatrace
// and so on — expects that vendor's own payload. [Client.SendRaw] sends any
// value that marshals to JSON, leaving the shape entirely to the caller.
//
//	_, err = client.SendRaw(ctx, map[string]any{"alert_id": "42"})
package itoc360
