package itoc360

import (
	"time"
)

// Severity is the urgency of an alert. ITOC360 maps it to the alert's
// priority: critical to CRITICAL, error to HIGH, warning to MEDIUM and info
// to LOW.
type Severity string

// Severities recognised by ITOC360. Any other value leaves the alert without
// a priority.
const (
	SeverityCritical Severity = "critical"
	SeverityError    Severity = "error"
	SeverityWarning  Severity = "warning"
	SeverityInfo     Severity = "info"
)

// Status says whether an alert is starting or ending.
type Status string

// Statuses recognised by ITOC360. StatusFiring opens or updates an alert and
// StatusResolved closes it. No other value is accepted.
const (
	StatusFiring   Status = "firing"
	StatusResolved Status = "resolved"
)

// defaultReceiver labels events as coming from this SDK. It appears in the
// payload ITOC360 stores and is useful when tracing where an alert came from.
const defaultReceiver = "itoc360-go"

// Alert is a single alert to send to ITOC360.
//
// Fingerprint and Summary are required. Status defaults to StatusFiring,
// Severity to SeverityWarning and StartsAt to the current time.
type Alert struct {
	// Fingerprint identifies the alert across its lifetime and is required.
	//
	// ITOC360 deduplicates on this value: an event whose fingerprint matches
	// an open alert updates that alert instead of raising a new one. Derive it
	// from what makes the condition unique — the host, the check and the
	// object it watches, say — and keep it stable between the firing and the
	// resolved event.
	Fingerprint string

	// Summary is the one-line description shown as the alert's title in
	// ITOC360 and in the notifications it sends. It is required.
	Summary string

	// Description is optional longer text shown alongside the summary.
	Description string

	// Severity sets the alert's priority. Defaults to SeverityWarning.
	Severity Severity

	// Status says whether the alert is firing or resolved. Defaults to
	// StatusFiring.
	Status Status

	// Labels are arbitrary key-value pairs describing the alert, such as the
	// instance or the service it concerns. Escalation rules can match on them.
	//
	// A "severity" key is added from the Severity field; an explicit entry
	// here does not override it.
	Labels map[string]string

	// Annotations are additional key-value pairs carried with the alert.
	// "summary" and "description" are filled in from the fields above.
	Annotations map[string]string

	// StartsAt is when the condition began. Defaults to the current time.
	StartsAt time.Time

	// EndsAt is when the condition cleared. It is sent only for resolved
	// alerts, where it defaults to the current time.
	EndsAt time.Time

	// GeneratorURL optionally links back to whatever raised the alert — a
	// dashboard, a run, a log query.
	GeneratorURL string

	// Receiver names the sender in the stored payload. Defaults to
	// "itoc360-go".
	Receiver string
}

// Validate reports whether the alert can be sent. Client.SendAlert calls it
// before every request, so calling it directly is only useful to check user
// input early.
func (a Alert) Validate() error {
	if a.Fingerprint == "" {
		return &ValidationError{
			Field:   "Fingerprint",
			Message: "required: ITOC360 deduplicates alerts on this value, and events sent without one collapse into a single alert",
		}
	}
	if a.Summary == "" {
		return &ValidationError{
			Field:   "Summary",
			Message: "required: it is the alert title shown in ITOC360 and in notifications",
		}
	}
	switch a.Status {
	case "", StatusFiring, StatusResolved:
	default:
		return &ValidationError{
			Field:   "Status",
			Message: string(a.Status) + `: must be either "firing" or "resolved"`,
		}
	}
	return nil
}

// alertmanagerPayload is the Prometheus Alertmanager webhook body. It is the
// format ITOC360 expects from prometheus, mimir, cortex, loki, signoz and
// grafana sources.
type alertmanagerPayload struct {
	Receiver          string              `json:"receiver"`
	Status            string              `json:"status"`
	Alerts            []alertmanagerAlert `json:"alerts"`
	GroupLabels       map[string]string   `json:"groupLabels,omitempty"`
	CommonLabels      map[string]string   `json:"commonLabels,omitempty"`
	CommonAnnotations map[string]string   `json:"commonAnnotations,omitempty"`
	ExternalURL       string              `json:"externalURL,omitempty"`
	Version           string              `json:"version,omitempty"`
	GroupKey          string              `json:"groupKey,omitempty"`
}

// alertmanagerAlert is one entry of alertmanagerPayload.Alerts.
type alertmanagerAlert struct {
	Status       string            `json:"status"`
	Labels       map[string]string `json:"labels,omitempty"`
	Annotations  map[string]string `json:"annotations,omitempty"`
	StartsAt     string            `json:"startsAt,omitempty"`
	EndsAt       string            `json:"endsAt,omitempty"`
	GeneratorURL string            `json:"generatorURL,omitempty"`
	Fingerprint  string            `json:"fingerprint"`
}

// payload expands the alert into the Alertmanager body ITOC360 reads,
// applying the documented defaults. now is the clock reading used for the
// timestamps the caller left unset.
func (a Alert) payload(now time.Time) alertmanagerPayload {
	status := a.Status
	if status == "" {
		status = StatusFiring
	}

	severity := a.Severity
	if severity == "" {
		severity = SeverityWarning
	}

	receiver := a.Receiver
	if receiver == "" {
		receiver = defaultReceiver
	}

	labels := make(map[string]string, len(a.Labels)+1)
	for k, v := range a.Labels {
		labels[k] = v
	}
	// ITOC360 reads the priority from alerts[0].labels.severity, so the field
	// wins over any entry the caller put in Labels.
	labels["severity"] = string(severity)

	annotations := make(map[string]string, len(a.Annotations)+2)
	for k, v := range a.Annotations {
		annotations[k] = v
	}
	// ITOC360 renders the alert title from commonAnnotations.summary.
	annotations["summary"] = a.Summary
	if a.Description != "" {
		annotations["description"] = a.Description
	}

	startsAt := a.StartsAt
	if startsAt.IsZero() {
		startsAt = now
	}

	entry := alertmanagerAlert{
		Status:       string(status),
		Labels:       labels,
		Annotations:  annotations,
		StartsAt:     startsAt.UTC().Format(time.RFC3339),
		GeneratorURL: a.GeneratorURL,
		Fingerprint:  a.Fingerprint,
	}

	if status == StatusResolved {
		endsAt := a.EndsAt
		if endsAt.IsZero() {
			endsAt = now
		}
		entry.EndsAt = endsAt.UTC().Format(time.RFC3339)
	} else if !a.EndsAt.IsZero() {
		entry.EndsAt = a.EndsAt.UTC().Format(time.RFC3339)
	}

	return alertmanagerPayload{
		Receiver:          receiver,
		Status:            string(status),
		Alerts:            []alertmanagerAlert{entry},
		GroupLabels:       map[string]string{"fingerprint": a.Fingerprint},
		CommonLabels:      labels,
		CommonAnnotations: annotations,
		Version:           "4",
		GroupKey:          a.Fingerprint,
	}
}
