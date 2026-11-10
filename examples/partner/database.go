package partner

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	justworks "github.com/justworkshr/justworks-go-sdk"
	"time"
)

// Connections demonstrates PostgreSQL-owned whole-token records. Account IDs
// come from your authenticated server session and authoritative authorization
// mapping. Never accept an arbitrary account ID from an OAuth callback query.
// Create with your own migrations/driver and durable database configuration:
// CREATE TABLE oauth_connections(account_id text PRIMARY KEY,token_record bytea NOT NULL,pending boolean NOT NULL DEFAULT false,revision bigint NOT NULL DEFAULT 0);
// The DB owns cross-worker row locks and a durable pending-rotation fence.
type Connections struct {
	DB    *sql.DB
	OAuth *justworks.OAuthClient
}

func (c Connections) SaveAuthorized(ctx context.Context, accountID string, token justworks.Token) error {
	if accountID == "" {
		return errors.New("authorized account required")
	}
	raw, err := json.Marshal(token)
	if err != nil {
		return err
	}
	_, err = c.DB.ExecContext(ctx, "INSERT INTO oauth_connections(account_id,token_record) VALUES($1,$2) ON CONFLICT(account_id) DO UPDATE SET token_record=EXCLUDED.token_record,pending=false,revision=oauth_connections.revision+1", accountID, raw)
	return err
}
func (c Connections) Provider(accountID string) justworks.TokenProvider {
	return justworks.TokenProviderFunc(func(ctx context.Context) (string, error) { return c.token(ctx, accountID) })
}
func (c Connections) token(ctx context.Context, accountID string) (string, error) {
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var raw []byte
	var pending bool
	var revision int64
	err = tx.QueryRowContext(ctx, "SELECT token_record,pending,revision FROM oauth_connections WHERE account_id=$1 FOR UPDATE", accountID).Scan(&raw, &pending, &revision)
	if err != nil {
		return "", err
	}
	if pending {
		return "", errors.New("refresh in progress or previous outcome uncertain; read again later or reconnect if unresolved")
	}
	var token justworks.Token
	if json.Unmarshal(raw, &token) != nil {
		return "", errors.New("invalid protected token record")
	}
	if token.ExpiresAt.After(time.Now().Add(30 * time.Second)) {
		if err = tx.Commit(); err != nil {
			return "", err
		}
		return token.AccessToken, nil
	}
	// Commit the pending fence before sending a rotating refresh. Other workers
	// will fail closed rather than reuse the old grant while this call is pending.
	if _, err = tx.ExecContext(ctx, "UPDATE oauth_connections SET pending=true,revision=revision+1 WHERE account_id=$1", accountID); err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	fresh, err := c.OAuth.Refresh(ctx, token.RefreshToken)
	if err != nil {
		return "", err
	}
	if fresh.RefreshToken == "" || fresh.ExpiresAt.IsZero() {
		return "", errors.New("replacement grant incomplete; reconnect")
	}
	if fresh.Scope == "" {
		fresh.Scope = token.Scope
	}
	raw, err = json.Marshal(fresh)
	if err != nil {
		return "", err
	}
	result, err := c.DB.ExecContext(ctx, "UPDATE oauth_connections SET token_record=$1,pending=false WHERE account_id=$2 AND pending=true AND revision=$3", raw, accountID, revision+1)
	if err != nil {
		return "", err
	}
	rows, err := result.RowsAffected()
	if err != nil || rows != 1 {
		return "", errors.New("grant changed during refresh; replacement was not saved")
	}
	return fresh.AccessToken, nil // persistence completed before exposing the token
}
func (c Connections) TwoAccountClients(accountA, accountB string) (*justworks.Client, *justworks.Client, error) {
	if accountA == "" || accountB == "" || accountA == accountB {
		return nil, nil, fmt.Errorf("two independently authorized accounts required")
	}
	a, err := CompanyClient(func(ctx context.Context) (string, error) { return c.Provider(accountA).Token(ctx) })
	if err != nil {
		return nil, nil, err
	}
	b, err := CompanyClient(func(ctx context.Context) (string, error) { return c.Provider(accountB).Token(ctx) })
	if err != nil {
		a.CloseIdleConnections()
		return nil, nil, err
	}
	return a, b, nil
}
