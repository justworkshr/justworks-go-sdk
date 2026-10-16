package main

import (
	"context"
	"fmt"
	justworks "github.com/justworks-petri/justworks-go-sdk"
	"os"
	"time"
)

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run() error {
	client, e := justworks.FromEnv()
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
