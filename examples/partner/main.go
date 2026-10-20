// Package partner shows integration points for an application-owned OAuth flow.
package partner

import (
	"context"
	justworks "github.com/justworks-petri/justworks-go-sdk"
)

// The partner supplies one company's token and owns expiry/persistence/refresh
// coordination. The SDK will not open a browser or touch its managed store.
func CompanyClient(tokenForCompany func(context.Context) (string, error)) (*justworks.Client, error) {
	return justworks.New(justworks.Config{Headless: true}, justworks.WithTokenProvider(justworks.TokenProviderFunc(tokenForCompany)))
}

// Persist pending JSON only in the protected, expiring server-side login session.
// Bind it to the signed-in user/company and atomically consume it once before
// calling ExchangeCallback. Never put its verifier in a cookie or browser storage.
func Begin(oauth *justworks.OAuthClient) (*justworks.PendingAuthorization, error) {
	return oauth.Authorize("https://partner.example/callback")
}
func Complete(ctx context.Context, oauth *justworks.OAuthClient, consumedSession *justworks.PendingAuthorization, callbackURL string) (justworks.Token, error) {
	return oauth.ExchangeCallback(ctx, consumedSession, callbackURL)
}
