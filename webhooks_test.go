package justworks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestIndependentWebhookVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/webhooks/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var bundle struct {
		Contract string `json:"contract_id"`
		Vectors  []struct {
			Name, Timestamp, Signature string
			Body                       string `json:"body_base64"`
			Secrets                    []string
			Now                        int64  `json:"now_unix"`
			Tolerance                  int    `json:"tolerance_seconds"`
			Valid                      bool   `json:"expect_valid"`
			Error                      string `json:"expected_error"`
			Type                       string `json:"expected_event_type"`
		}
	}
	if err = json.Unmarshal(raw, &bundle); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range bundle.Vectors {
		t.Run(fixture.Name, func(t *testing.T) {
			secrets := make([][]byte, len(fixture.Secrets))
			for i, s := range fixture.Secrets {
				secrets[i] = []byte(s)
			}
			v, err := NewWebhookVerifier(WebhookConfig{Contract: bundle.Contract, Secrets: secrets, Clock: func() time.Time { return time.Unix(fixture.Now, 0) }, Tolerance: time.Duration(fixture.Tolerance) * time.Second})
			if err != nil {
				t.Fatal(err)
			}
			body, err := base64.StdEncoding.DecodeString(fixture.Body)
			if err != nil {
				t.Fatal(err)
			}
			h := http.Header{}
			h.Set(WebhookTimestampHeader, fixture.Timestamp)
			h.Set(WebhookSignatureHeader, fixture.Signature)
			event, err := v.Verify(body, h)
			if fixture.Valid {
				if err != nil || string(event.Type) != fixture.Type {
					t.Fatalf("expected valid %s: %v", fixture.Type, err)
				}
				if string(event.Raw) != string(body) {
					t.Fatal("raw body altered")
				}
				if strings.Contains(fmt.Sprintf("%v %#v", event, event), "dept_synthetic") {
					t.Fatal("unsafe default event formatting")
				}
				switch fixture.Name {
				case "department-unicode-null-pretty":
					data, ok := event.Data.(*EventDepartmentEventWebhookData)
					if !ok || !data.DeletedAt.IsNull() || string(data.AdditionalProperties["future_data"]) != "null" || event.AdditionalProperties["future_envelope"] == nil {
						t.Fatal("null/future fields lost")
					}
				case "member-null-department":
					data, ok := event.Data.(*EventMemberProfileEventWebhookData)
					if !ok || !data.Member.Department.IsNull() {
						t.Fatal("webhook nullable department lost")
					}
				case "unknown-event":
					if _, ok := event.Data.(*UnknownWebhookEvent); !ok {
						t.Fatal("unknown event missing fallback")
					}
				}
			} else {
				var webhook *WebhookError
				if !errors.As(err, &webhook) || webhook.Code != fixture.Error {
					t.Fatalf("wanted %s got %v", fixture.Error, err)
				}
			}
		})
	}
}
func signedWebhook(t *testing.T, body []byte) (*WebhookVerifier, http.Header) {
	t.Helper()
	secret := []byte("synthetic-test-signing-secret")
	now := time.Unix(1794225600, 0)
	v, err := NewWebhookVerifier(WebhookConfig{Contract: SourceObservedWebhookContract, Secrets: [][]byte{secret}, Clock: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	timestamp := "1794225600"
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(append([]byte(timestamp+"."), body...))
	h := http.Header{}
	h.Set(WebhookTimestampHeader, timestamp)
	h.Set(WebhookSignatureHeader, hex.EncodeToString(mac.Sum(nil)))
	return v, h
}
func TestWebhookBoundsHeadersConfigAndNoParseBeforeSignature(t *testing.T) {
	for _, config := range []WebhookConfig{{Secrets: [][]byte{[]byte("test")}}, {Contract: SourceObservedWebhookContract}, {Contract: SourceObservedWebhookContract, Secrets: [][]byte{{}}}, {Contract: SourceObservedWebhookContract, Secrets: [][]byte{[]byte("test")}, Tolerance: -time.Second}} {
		if _, err := NewWebhookVerifier(config); err == nil {
			t.Fatal("unsafe webhook configuration accepted")
		}
	}
	body := []byte(`{"id":"test","event_type":"future.test","event_created_at":"2026-11-09T12:00:00Z","event_delivered_at":"2026-11-09T12:00:00Z","data":{}}`)
	v, h := signedWebhook(t, body)
	for _, kind := range []string{"body", "header", "signatures", "duplicate-header", "missing-header", "invalid-json-wrong-sig"} {
		t.Run(kind, func(t *testing.T) {
			copyV := *v
			header := h.Clone()
			payload := body
			switch kind {
			case "body":
				copyV.config.MaxBodyBytes = len(body) - 1
			case "header":
				copyV.config.MaxHeaderBytes = 2
			case "signatures":
				copyV.config.MaxSignatures = 1
				header.Set(WebhookSignatureHeader, header.Get(WebhookSignatureHeader)+","+header.Get(WebhookSignatureHeader))
			case "duplicate-header":
				header.Add(WebhookTimestampHeader, header.Get(WebhookTimestampHeader))
			case "missing-header":
				header.Del(WebhookSignatureHeader)
			case "invalid-json-wrong-sig":
				payload = []byte("{")
			}
			_, err := copyV.Verify(payload, header)
			var rejected *WebhookError
			if !errors.As(err, &rejected) {
				t.Fatal("expected structured error")
			}
			if kind == "invalid-json-wrong-sig" && rejected.Code != "signature" {
				t.Fatal("decoded unverified body")
			}
		})
	}
	for _, data := range []string{"null", "[]", "42", "\"bad\""} {
		payload := []byte(strings.Replace(string(body), `"data":{}`, `"data":`+data, 1))
		verifier, header := signedWebhook(t, payload)
		_, err := verifier.Verify(payload, header)
		var rejected *WebhookError
		if !errors.As(err, &rejected) || rejected.Code != "decode" {
			t.Fatal("non-object data accepted")
		}
	}
	event, err := v.Verify(body, h)
	if err != nil {
		t.Fatal(err)
	}
	body[0] = '['
	if event.Raw[0] != '{' {
		t.Fatal("verified body aliases caller buffer")
	}
}
func TestWebhookOmittedAndNullFieldsDistinct(t *testing.T) {
	var null, omitted EventDepartmentEventWebhookData
	if json.Unmarshal([]byte(`{"deleted_at":null}`), &null) != nil || json.Unmarshal([]byte(`{}`), &omitted) != nil {
		t.Fatal("decode")
	}
	if !null.DeletedAt.IsNull() || omitted.DeletedAt.IsSpecified() {
		t.Fatal("omission/null collapsed")
	}
}

func TestWebhookArbitrarySettingsPreserveJSONPrecisionAndNull(t *testing.T) {
	var settings EventOAuthApplicationSettings
	if err := json.Unmarshal([]byte(`{"large":9007199254740993,"future":null}`), &settings); err != nil {
		t.Fatal(err)
	}
	if string(settings["large"]) != "9007199254740993" || string(settings["future"]) != "null" {
		t.Fatal("arbitrary webhook JSON lost precision/null")
	}
}
