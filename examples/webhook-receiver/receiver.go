// Package receiver demonstrates an application-owned HTTP receiver. The app
// supplies TLS hosting, its SQL driver/database, account mapping and workers.
package receiver

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"time"

	justworks "github.com/justworkshr/justworks-go-sdk"
)

// Queue must atomically deduplicate and durably enqueue; true means a new job,
// false means a previously durable acceptance. An error must never be acked.
type Queue interface {
	Accept(context.Context, string, string, []byte, func(context.Context) (string, error)) (bool, error)
}
type Handler struct {
	Verifier       *justworks.WebhookVerifier
	SubscriptionID string
	Queue          Queue
	ResolveAccount func(context.Context, string, *justworks.WebhookEvent) (string, error)
}

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "Invalid delivery", http.StatusBadRequest)
		return
	}
	event, err := h.Verifier.Verify(body, r.Header)
	if err != nil {
		http.Error(w, "Invalid delivery", http.StatusBadRequest)
		return
	}
	// The signed envelope has no company ID. Resolve event resource ownership from
	// your authoritative account registry; never select an arbitrary OAuth token.
	resolve := func(ctx context.Context) (string, error) {
		account, err := h.ResolveAccount(ctx, h.SubscriptionID, event)
		if err != nil || account == "" {
			if _, unknown := event.Data.(*justworks.UnknownWebhookEvent); unknown {
				return "", nil
			} // durable quarantine
			return "", errors.New("authoritative account mapping unavailable")
		}
		return account, nil
	}
	// The queue checks its durable receipt first, inside the same transaction as
	// enqueue. Previously accepted duplicates do not need another account lookup.
	if _, err = h.Queue.Accept(ctx, h.SubscriptionID, event.ID, event.Raw, resolve); err != nil {
		http.Error(w, "Persistence or mapping unavailable", http.StatusServiceUnavailable)
		return
	}
	// New and already durably accepted duplicate deliveries both receive2xx.
	w.WriteHeader(http.StatusAccepted)
}

// SQLQueue uses PostgreSQL syntax. Configure a durable DB and create:
// CREATE TABLE webhook_receipts(subscription_id text,event_id text,PRIMARY KEY(subscription_id,event_id));
// CREATE TABLE webhook_jobs(subscription_id text,event_id text,account_id text,payload bytea,PRIMARY KEY(subscription_id,event_id));
// Retain receipt rows for your retry/replay policy; handlers must be idempotent.
// Workers consume only jobs with account_id IS NOT NULL; resolve quarantined
// unknown events authoritatively before dispatch, with durable app retry policy.
type SQLQueue struct{ DB *sql.DB }

func (q SQLQueue) Accept(ctx context.Context, subscription, event string, raw []byte, resolve func(context.Context) (string, error)) (bool, error) {
	tx, err := q.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var inserted string
	err = tx.QueryRowContext(ctx, "INSERT INTO webhook_receipts(subscription_id,event_id) VALUES($1,$2) ON CONFLICT DO NOTHING RETURNING event_id", subscription, event).Scan(&inserted)
	if errors.Is(err, sql.ErrNoRows) {
		return false, tx.Commit()
	}
	if err != nil {
		return false, err
	}
	account, err := resolve(ctx)
	if err != nil {
		return false, err
	}
	var destination any
	if account != "" {
		destination = account
	} // SQL NULL means pending mapping/quarantine.
	if _, err = tx.ExecContext(ctx, "INSERT INTO webhook_jobs(subscription_id,event_id,account_id,payload) VALUES($1,$2,$3,$4)", subscription, event, destination, raw); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
