package itoc360_test

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/itservtechnology/itoc360-go"
)

// Create a client from a source token held in the environment.
func ExampleNewClient() {
	client, err := itoc360.NewClient(os.Getenv("ITOC360_TOKEN"))
	if err != nil {
		log.Fatal(err)
	}

	_ = client
}

// Configure the client for a self-hosted deployment and a tighter timeout.
func ExampleNewClient_options() {
	client, err := itoc360.NewClient(
		os.Getenv("ITOC360_TOKEN"),
		itoc360.WithBaseURL("https://itoc360.internal.example"),
		itoc360.WithHTTPClient(&http.Client{Timeout: 10 * time.Second}),
		itoc360.WithUserAgent("acme-pager/2.1"),
	)
	if err != nil {
		log.Fatal(err)
	}

	_ = client
}

// Raise an alert. The fingerprint is what ITOC360 deduplicates on, so derive
// it from the condition rather than generating one per run.
func ExampleClient_SendAlert() {
	client, err := itoc360.NewClient(os.Getenv("ITOC360_TOKEN"))
	if err != nil {
		log.Fatal(err)
	}

	event, err := client.SendAlert(context.Background(), itoc360.Alert{
		Fingerprint: "db-primary-disk-full",
		Summary:     "Disk usage on db-primary is at 95%",
		Description: "The data volume has less than 5% free space left.",
		Severity:    itoc360.SeverityCritical,
		Status:      itoc360.StatusFiring,
		Labels: map[string]string{
			"instance": "db-01",
			"service":  "payments",
		},
	})
	if err != nil {
		log.Fatal(err)
	}

	log.Printf("raised alert %s (%s)", event.ID, event.Type)
}

// Close an alert by sending the same fingerprint with StatusResolved.
func ExampleClient_SendAlert_resolve() {
	client, err := itoc360.NewClient(os.Getenv("ITOC360_TOKEN"))
	if err != nil {
		log.Fatal(err)
	}

	_, err = client.SendAlert(context.Background(), itoc360.Alert{
		Fingerprint: "db-primary-disk-full",
		Summary:     "Disk usage on db-primary is back to normal",
		Status:      itoc360.StatusResolved,
	})
	if err != nil {
		log.Fatal(err)
	}
}

// Send a vendor payload to a source configured for a provider other than the
// Alertmanager family — here, Datadog.
func ExampleClient_SendRaw() {
	client, err := itoc360.NewClient(os.Getenv("ITOC360_TOKEN"))
	if err != nil {
		log.Fatal(err)
	}

	_, err = client.SendRaw(context.Background(), map[string]any{
		"alert_id":         "42",
		"alert_transition": "Triggered",
		"alert_title":      "CPU high on web-03",
		"alert_type":       "error",
	})
	if err != nil {
		log.Fatal(err)
	}
}

// Tell the failure modes apart when a send is rejected.
func ExampleAPIError() {
	client, err := itoc360.NewClient(os.Getenv("ITOC360_TOKEN"))
	if err != nil {
		log.Fatal(err)
	}

	_, err = client.SendAlert(context.Background(), itoc360.Alert{
		Fingerprint: "db-primary-disk-full",
		Summary:     "Disk usage on db-primary is at 95%",
	})

	var apiErr *itoc360.APIError
	switch {
	case err == nil:
		return
	case errors.As(err, &apiErr) && apiErr.Unauthorized():
		log.Fatal("ITOC360_TOKEN is not a valid source token")
	case errors.As(err, &apiErr) && apiErr.SubscriptionInactive():
		log.Fatal("the ITOC360 subscription for this organization is not active")
	case errors.As(err, &apiErr) && apiErr.Retryable():
		log.Printf("ITOC360 is unavailable, will retry: %v", apiErr)
	default:
		log.Printf("sending alert: %v", err)
	}
}

// Check user input before a send. SendAlert runs the same check itself, so
// this is only worth doing to report the problem earlier.
func ExampleAlert_Validate() {
	alert := itoc360.Alert{Summary: "Disk usage on db-primary is at 95%"}

	var verr *itoc360.ValidationError
	if err := alert.Validate(); errors.As(err, &verr) {
		log.Printf("alert field %s is not usable: %s", verr.Field, verr.Message)
	}
}
