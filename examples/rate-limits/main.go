// Package ratelimits shows sharing one conservative budget across account clients.
package ratelimits

import (
	"context"
	"errors"
	justworks "github.com/justworkshr/justworks-go-sdk"
	"time"
)

func Clients(providerA, providerB justworks.TokenProvider, observe func(justworks.RequestEvent)) (*justworks.Client, *justworks.Client, error) {
	coordinator, err := justworks.NewSharedCoordinator(2)
	if err != nil {
		return nil, nil, err
	}
	// Until the platform confirms budget scope, share across the app's accounts.
	options := []justworks.Option{justworks.WithRequestCoordinator("your-app-shared-budget", coordinator), justworks.WithRequestHook(observe)}
	a, err := justworks.New(justworks.Config{Headless: true}, append(options, justworks.WithTokenProvider(providerA))...)
	if err != nil {
		return nil, nil, err
	}
	b, err := justworks.New(justworks.Config{Headless: true}, append(options, justworks.WithTokenProvider(providerB))...)
	if err != nil {
		a.CloseIdleConnections()
		return nil, nil, err
	}
	return a, b, nil
}
func Read(ctx context.Context, client *justworks.Client) (*justworks.Response[justworks.Company], *time.Duration, error) {
	response, err := client.Company.Get(ctx)
	var limited *justworks.RateLimitError
	if errors.As(err, &limited) && limited.APIError != nil {
		return nil, limited.APIError.RateLimit.RetryAfter, err
	}
	return response, nil, err // caller chooses whether/when to schedule another read
}
