package main

import (
	"context"
	"encoding/json"
	"fmt"
	justworks "github.com/justworks-petri/justworks-go-sdk"
	"os"
	"os/signal"
)

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run() error {
	if len(os.Args) != 2 {
		return fmt.Errorf("usage: jw doctor|login|reset")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	c, e := justworks.FromEnv()
	if e != nil {
		return e
	}
	defer c.CloseIdleConnections()
	switch os.Args[1] {
	case "doctor":
		result, e := c.Doctor(ctx)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	case "login":
		return c.Login(ctx)
	case "reset":
		if e = c.ClearTokens(ctx); e != nil {
			return e
		}
		fmt.Println("Local connection cleared; app environment variables are unchanged.")
		return nil
	default:
		return fmt.Errorf("usage: jw doctor|login|reset")
	}
}
