package itoc360

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// fixedNow is the clock reading used wherever a test needs the defaults to be
// predictable.
var fixedNow = time.Date(2026, 9, 7, 11, 4, 22, 0, time.UTC)

func TestAlertValidate(t *testing.T) {
	tests := []struct {
		name      string
		alert     Alert
		wantField string
	}{
		{
			name:  "complete alert",
			alert: Alert{Fingerprint: "fp", Summary: "s"},
		},
		{
			name:  "resolved alert",
			alert: Alert{Fingerprint: "fp", Summary: "s", Status: StatusResolved},
		},
		{
			name:      "missing fingerprint",
			alert:     Alert{Summary: "s"},
			wantField: "Fingerprint",
		},
		{
			name:      "missing summary",
			alert:     Alert{Fingerprint: "fp"},
			wantField: "Summary",
		},
		{
			// ITOC360 answers 500 rather than 400 for an unknown status, so
			// the SDK rejects it before the request goes out.
			name:      "unknown status",
			alert:     Alert{Fingerprint: "fp", Summary: "s", Status: Status("acknowledged")},
			wantField: "Status",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.alert.Validate()
			if tt.wantField == "" {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}

			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("Validate() = %v, want *ValidationError", err)
			}
			if verr.Field != tt.wantField {
				t.Errorf("Field = %q, want %q", verr.Field, tt.wantField)
			}
		})
	}
}

func TestPayloadDefaults(t *testing.T) {
	got := Alert{Fingerprint: "fp", Summary: "Disk full"}.payload(fixedNow)

	if got.Status != string(StatusFiring) {
		t.Errorf("status = %q, want firing", got.Status)
	}
	if got.Receiver != defaultReceiver {
		t.Errorf("receiver = %q, want %q", got.Receiver, defaultReceiver)
	}
	if len(got.Alerts) != 1 {
		t.Fatalf("len(alerts) = %d, want 1", len(got.Alerts))
	}

	entry := got.Alerts[0]
	if entry.Labels["severity"] != string(SeverityWarning) {
		t.Errorf("severity = %q, want warning", entry.Labels["severity"])
	}
	if entry.StartsAt != "2026-09-07T11:04:22Z" {
		t.Errorf("startsAt = %q, want the current time", entry.StartsAt)
	}
	if entry.EndsAt != "" {
		t.Errorf("endsAt = %q, want empty for a firing alert", entry.EndsAt)
	}
}

func TestPayloadCarriesTheFieldsITOC360Reads(t *testing.T) {
	alert := Alert{
		Fingerprint: "db-primary-disk-full",
		Summary:     "Disk usage on db-primary is at 95%",
		Description: "The data volume has less than 5% free space left.",
		Severity:    SeverityCritical,
		Labels:      map[string]string{"instance": "db-01"},
	}
	got := alert.payload(fixedNow)
	entry := got.Alerts[0]

	// ITOC360 deduplicates on alerts[0].fingerprint.
	if entry.Fingerprint != alert.Fingerprint {
		t.Errorf("alerts[0].fingerprint = %q, want %q", entry.Fingerprint, alert.Fingerprint)
	}
	// It reads the priority from alerts[0].labels.severity.
	if entry.Labels["severity"] != string(SeverityCritical) {
		t.Errorf("alerts[0].labels.severity = %q, want critical", entry.Labels["severity"])
	}
	// It renders the alert title from commonAnnotations.summary.
	if got.CommonAnnotations["summary"] != alert.Summary {
		t.Errorf("commonAnnotations.summary = %q, want %q", got.CommonAnnotations["summary"], alert.Summary)
	}
	if got.CommonAnnotations["description"] != alert.Description {
		t.Errorf("commonAnnotations.description = %q, want %q", got.CommonAnnotations["description"], alert.Description)
	}
	if entry.Labels["instance"] != "db-01" {
		t.Errorf("alerts[0].labels.instance = %q, want db-01", entry.Labels["instance"])
	}
}

func TestPayloadSeverityOverridesLabel(t *testing.T) {
	got := Alert{
		Fingerprint: "fp",
		Summary:     "s",
		Severity:    SeverityCritical,
		Labels:      map[string]string{"severity": "info"},
	}.payload(fixedNow)

	if sev := got.Alerts[0].Labels["severity"]; sev != string(SeverityCritical) {
		t.Errorf("severity = %q, want the Severity field to win", sev)
	}
}

func TestPayloadDoesNotMutateTheAlert(t *testing.T) {
	labels := map[string]string{"instance": "db-01"}
	annotations := map[string]string{"runbook": "https://example.test/runbook"}
	alert := Alert{
		Fingerprint: "fp",
		Summary:     "s",
		Labels:      labels,
		Annotations: annotations,
	}

	_ = alert.payload(fixedNow)

	if _, ok := labels["severity"]; ok {
		t.Error("payload wrote severity back into the caller's Labels map")
	}
	if _, ok := annotations["summary"]; ok {
		t.Error("payload wrote summary back into the caller's Annotations map")
	}
}

func TestPayloadResolvedSetsEndsAt(t *testing.T) {
	got := Alert{
		Fingerprint: "fp",
		Summary:     "s",
		Status:      StatusResolved,
	}.payload(fixedNow)

	if got.Status != string(StatusResolved) {
		t.Errorf("status = %q, want resolved", got.Status)
	}
	if got.Alerts[0].EndsAt != "2026-09-07T11:04:22Z" {
		t.Errorf("endsAt = %q, want the current time", got.Alerts[0].EndsAt)
	}
}

func TestPayloadTimestampsAreRFC3339UTC(t *testing.T) {
	istanbul, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		t.Skipf("timezone database unavailable: %v", err)
	}

	got := Alert{
		Fingerprint: "fp",
		Summary:     "s",
		Status:      StatusResolved,
		StartsAt:    time.Date(2026, 9, 7, 14, 4, 22, 0, istanbul),
		EndsAt:      time.Date(2026, 9, 7, 14, 9, 22, 0, istanbul),
	}.payload(fixedNow)

	entry := got.Alerts[0]
	if entry.StartsAt != "2026-09-07T11:04:22Z" {
		t.Errorf("startsAt = %q, want the UTC form", entry.StartsAt)
	}
	if entry.EndsAt != "2026-09-07T11:09:22Z" {
		t.Errorf("endsAt = %q, want the UTC form", entry.EndsAt)
	}
	for _, ts := range []string{entry.StartsAt, entry.EndsAt} {
		if _, err := time.Parse(time.RFC3339, ts); err != nil {
			t.Errorf("timestamp %q is not RFC 3339: %v", ts, err)
		}
	}
}

func TestPayloadMatchesTheProviderSchema(t *testing.T) {
	// The prometheus provider's JSON Schema requires receiver, status and
	// alerts; everything else is optional.
	body, err := json.Marshal(Alert{Fingerprint: "fp", Summary: "s"}.payload(fixedNow))
	if err != nil {
		t.Fatalf("marshalling payload: %v", err)
	}

	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("unmarshalling payload: %v", err)
	}
	for _, field := range []string{"receiver", "status", "alerts"} {
		if _, ok := out[field]; !ok {
			t.Errorf("payload is missing the required field %q", field)
		}
	}
	if _, ok := out["alerts"].([]any); !ok {
		t.Error("alerts is not an array")
	}
}
