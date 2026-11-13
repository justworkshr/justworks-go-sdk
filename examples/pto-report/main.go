// A consuming application: no callback server, token parsing, or Login call.
package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"time"

	justworks "github.com/justworkshr/justworks-go-sdk"
)

func main() {
	// Populate this config from your application's settings or secret provider.
	config := justworks.Config{
		Environment:  "staging",
		ClientID:     "your-client-id",
		ClientSecret: "your-client-secret",
		ConnectionID: "my-company",
		RedirectURI:  "http://127.0.0.1:8765/callback",
	}
	if e := run(config); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run(config justworks.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	client, e := justworks.New(config)
	if e != nil {
		return e
	}
	defer client.CloseIdleConnections()
	now := time.Now()
	start := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, now.Location())
	end := start.AddDate(0, 1, -1)
	report := csv.NewWriter(os.Stdout)
	defer report.Flush()
	if e = report.Write([]string{"request_id", "member_id", "start_date", "end_date", "amount", "unit", "status"}); e != nil {
		return e
	}
	for request, e := range client.TimeOff.IterRequests(ctx, &justworks.ListTimeOffRequestsParams{StartDate: start.Format("2006-01-02"), EndDate: end.Format("2006-01-02"), Limit: justworks.Ptr(int32(100))}) {
		if e != nil {
			return e
		}
		if e = report.Write([]string{request.ID, request.MemberID, request.StartDate.String(), request.EndDate.String(), strconv.FormatFloat(float64(request.Amount), 'f', -1, 32), string(request.UnitType), string(request.Status)}); e != nil {
			return e
		}
	}
	report.Flush()
	return report.Error()
}
