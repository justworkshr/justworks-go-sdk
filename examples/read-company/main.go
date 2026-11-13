package main

import (
	"context"
	"fmt"
	"os"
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
	client, e := justworks.New(config)
	if e != nil {
		return e
	}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	company, e := client.Company.Get(ctx)
	if e != nil {
		return e
	}
	fmt.Println(company.Data.DisplayName)
	return nil
}
