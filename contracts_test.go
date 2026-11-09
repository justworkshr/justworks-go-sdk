package justworks

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

func TestContractEvidenceMatchesReceivingInputs(t *testing.T) {
	raw, err := os.ReadFile("contracts/contracts.json")
	if err != nil {
		t.Fatal(err)
	}
	var evidence struct {
		Webhook struct {
			ID      string `json:"contract_id"`
			Fixture string `json:"fixture_sha256"`
			Schema  string `json:"event_schema_sha256"`
		}
	}
	if json.Unmarshal(raw, &evidence) != nil || evidence.Webhook.ID != SourceObservedWebhookContract {
		t.Fatal("contract identity drift")
	}
	for path, want := range map[string]string{"testdata/webhooks/vectors.json": evidence.Webhook.Fixture, "contracts/webhook-event-schemas.json": evidence.Webhook.Schema} {
		data, err := os.ReadFile(path)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != want {
			t.Fatalf("contract evidence changed: %s", path)
		}
	}
}
