package receiver

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	justworks "github.com/justworkshr/justworks-go-sdk"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"
)

// This fake models atomic acceptance to test HTTP acknowledgement. It does not
// replace production durable SQL/queue acceptance or DB transaction acceptance.
type fakeQueue struct {
	mu          sync.Mutex
	accepted    map[string]bool
	jobs        int
	fail        bool
	quarantined int
}

func (q *fakeQueue) Accept(ctx context.Context, s, id string, raw []byte, resolve func(context.Context) (string, error)) (bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.fail {
		return false, errors.New("synthetic persistence failure")
	}
	key := s + ":" + id
	if q.accepted[key] {
		return false, nil
	}
	account, err := resolve(ctx)
	if err != nil {
		return false, err
	}
	if q.accepted == nil {
		q.accepted = map[string]bool{}
	}
	q.accepted[key] = true
	q.jobs++
	if account == "" {
		q.quarantined++
	}
	return true, nil
}
func TestVerifiedReceiverDedupQueueFailureAndAccountMapping(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/webhooks/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var bundle struct {
		Vectors []struct {
			Body                 string `json:"body_base64"`
			Signature, Timestamp string
			Secrets              []string
			Now                  int64 `json:"now_unix"`
		}
	}
	if json.Unmarshal(raw, &bundle) != nil {
		t.Fatal("fixture")
	}
	f := bundle.Vectors[0]
	body, _ := base64.StdEncoding.DecodeString(f.Body)
	verifier, err := justworks.NewWebhookVerifier(justworks.WebhookConfig{Contract: justworks.SourceObservedWebhookContract, Secrets: [][]byte{[]byte(f.Secrets[0])}, Clock: func() time.Time { return time.Unix(f.Now, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	queue := &fakeQueue{}
	mapped := 0
	handler := Handler{Verifier: verifier, SubscriptionID: "configured-subscription", Queue: queue, ResolveAccount: func(_ context.Context, subscription string, event *justworks.WebhookEvent) (string, error) {
		mapped++
		if subscription != "configured-subscription" || event.ID == "" {
			t.Fatal("mapping context lost")
		}
		return "authoritative-account", nil
	}}
	send := func(signature string) int {
		req := httptest.NewRequest("POST", "https://receiver.example/", bytes.NewReader(body))
		req.Header.Set(justworks.WebhookTimestampHeader, f.Timestamp)
		req.Header.Set(justworks.WebhookSignatureHeader, signature)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		return out.Code
	}
	first, duplicate := send(f.Signature), send(f.Signature)
	if first != http.StatusAccepted || duplicate != http.StatusAccepted || queue.jobs != 1 {
		t.Fatal("duplicate not durably deduplicated/acked")
	}
	queue.fail = true
	if send(f.Signature) != 503 {
		t.Fatal("persistence failure acknowledged")
	}
	queue.fail = false
	handler.ResolveAccount = func(context.Context, string, *justworks.WebhookEvent) (string, error) {
		return "", errors.New("mapping unavailable")
	}
	if send(f.Signature) != 202 || queue.jobs != 1 {
		t.Fatal("previously accepted duplicate must bypass unavailable mapping")
	}
	handler.SubscriptionID = "new-subscription"
	if send(f.Signature) != 503 || queue.jobs != 1 {
		t.Fatal("new known unmapped event queued/acked")
	}
	before := mapped
	if send("bad-signature") != 400 || mapped != before {
		t.Fatal("unverified event reached mapping")
	}
}

func TestUnknownUnmappedEventDurablyQuarantined(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/webhooks/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var bundle struct {
		Vectors []struct {
			Name                 string
			Body                 string `json:"body_base64"`
			Signature, Timestamp string
			Secrets              []string
			Now                  int64 `json:"now_unix"`
		}
	}
	if json.Unmarshal(raw, &bundle) != nil {
		t.Fatal("fixture")
	}
	for _, f := range bundle.Vectors {
		if f.Name != "unknown-event" {
			continue
		}
		body, _ := base64.StdEncoding.DecodeString(f.Body)
		verifier, err := justworks.NewWebhookVerifier(justworks.WebhookConfig{Contract: justworks.SourceObservedWebhookContract, Secrets: [][]byte{[]byte(f.Secrets[0])}, Clock: func() time.Time { return time.Unix(f.Now, 0) }})
		if err != nil {
			t.Fatal(err)
		}
		queue := &fakeQueue{}
		handler := Handler{Verifier: verifier, SubscriptionID: "configured-subscription", Queue: queue, ResolveAccount: func(context.Context, string, *justworks.WebhookEvent) (string, error) {
			return "", errors.New("future resource ownership unknown")
		}}
		req := httptest.NewRequest("POST", "https://receiver.example/", bytes.NewReader(body))
		req.Header.Set(justworks.WebhookTimestampHeader, f.Timestamp)
		req.Header.Set(justworks.WebhookSignatureHeader, f.Signature)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		if out.Code != 202 || queue.jobs != 1 || queue.quarantined != 1 {
			t.Fatal("unknown event was not durably quarantined/acked")
		}
		return
	}
	t.Fatal("unknown fixture missing")
}
