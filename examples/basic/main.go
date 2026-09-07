// Command basic sends one alert to ITOC360 and then resolves it.
//
// It reads the source token from the ITOC360_TOKEN environment variable:
//
//	export ITOC360_TOKEN=...
//	go run ./examples/basic
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/itservtechnology/itoc360-go"
)

func main() {
	token := os.Getenv("ITOC360_TOKEN")
	if token == "" {
		log.Fatal("set ITOC360_TOKEN to the token of an ITOC360 source")
	}

	client, err := itoc360.NewClient(token)
	if err != nil {
		log.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// The fingerprint ties the two events below to the same alert, so keep it
	// derived from the condition rather than generated per run.
	const fingerprint = "example-service-disk-usage"

	firing, err := client.SendAlert(ctx, itoc360.Alert{
		Fingerprint: fingerprint,
		Summary:     "Disk usage on example-service is at 95%",
		Description: "The data volume has less than 5% free space left.",
		Severity:    itoc360.SeverityCritical,
		Status:      itoc360.StatusFiring,
		Labels: map[string]string{
			"instance": "example-01",
			"service":  "example-service",
		},
	})
	if err != nil {
		exit(err)
	}
	fmt.Printf("raised alert: id=%s type=%s\n", firing.ID, firing.Type)

	resolved, err := client.SendAlert(ctx, itoc360.Alert{
		Fingerprint: fingerprint,
		Summary:     "Disk usage on example-service is back to normal",
		Severity:    itoc360.SeverityCritical,
		Status:      itoc360.StatusResolved,
	})
	if err != nil {
		exit(err)
	}
	fmt.Printf("resolved alert: id=%s type=%s\n", resolved.ID, resolved.Type)
}

// exit reports the failure in the most useful terms available and stops.
func exit(err error) {
	var apiErr *itoc360.APIError
	if errors.As(err, &apiErr) {
		switch {
		case apiErr.Unauthorized():
			log.Fatal("ITOC360_TOKEN is not a valid source token")
		case apiErr.SubscriptionInactive():
			log.Fatal("the ITOC360 subscription for this organization is not active")
		}
	}
	log.Fatal(err)
}
