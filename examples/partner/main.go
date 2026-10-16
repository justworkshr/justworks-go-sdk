// Compileable partner integration points. This is not a runnable OAuth web app.
package main

import (
	"context"
	"fmt"
	justworks "github.com/justworks-petri/justworks-go-sdk"
)

// The partner supplies one company's token and owns expiry/persistence/refresh
// coordination. The SDK will not open a browser or touch its managed store.
func companyClient(tokenForCompany func(context.Context) (string, error)) (*justworks.Client, error) {
	return justworks.New(justworks.Config{Headless: true}, justworks.WithTokenProvider(justworks.TokenProviderFunc(tokenForCompany)))
}

// Persist pending JSON only in the protected, expiring server-side login session.
// Bind it to the signed-in user/company and atomically consume it once before
// calling ExchangeCallback. Never put its verifier in a cookie or browser storage.
func begin(oauth *justworks.OAuthClient) (*justworks.PendingAuthorization, error) {
	return oauth.Authorize("https://partner.example/callback")
}
func complete(ctx context.Context, oauth *justworks.OAuthClient, consumedSession *justworks.PendingAuthorization, callbackURL string) (justworks.Token, error) {
	return oauth.ExchangeCallback(ctx, consumedSession, callbackURL)
}
func main() {
	fmt.Println("Partner integration example: wire these functions into your own sessions and token store.")
}
