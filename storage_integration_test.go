package justworks

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"testing"
	"time"
)

// This explicit probe uses only fabricated tokens in a unique vault entry. It
// never reads app configuration, an existing connection or employee data.
func TestPlatformCredentialStoreAcceptance(t *testing.T) {
	if os.Getenv("JUSTWORKS_TEST_KEYRING") != "1" {
		t.Skip("opt in with JUSTWORKS_TEST_KEYRING=1; may prompt the platform vault")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	binding := fmt.Sprintf("acceptance-%x", rand.Text())
	store := &KeyringTokenStore{}
	t.Cleanup(func() {
		if err := store.Delete(context.Background(), binding); err != nil {
			t.Error("remove synthetic credential-store probe", err)
		}
	})
	unlock, err := store.Lock(ctx, binding, "refresh")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	before, err := store.Load(ctx, binding)
	if err != nil || before != nil {
		t.Fatal("unique vault entry was not empty", err)
	}
	record := StoredToken{Binding: binding, Token: Token{AccessToken: "synthetic-access", RefreshToken: "synthetic-refresh", Scope: "time_off:read", ExpiresAt: time.Now().Add(time.Hour)}}
	if err := store.Save(ctx, binding, record); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load(ctx, binding)
	if err != nil || got == nil || got.Token.RefreshToken != record.Token.RefreshToken {
		t.Fatal("vault roundtrip failed", err)
	}
	record.Pending = true
	if err := store.Save(ctx, binding, record); err != nil {
		t.Fatal(err)
	}
	_, err = store.Load(ctx, binding)
	requireError[*OAuthRequiredError](t, err)
	if err := store.Delete(ctx, binding); err != nil {
		t.Fatal(err)
	}
	got, err = store.Load(ctx, binding)
	if err != nil || got != nil {
		t.Fatal("vault reset failed", err)
	}
}
