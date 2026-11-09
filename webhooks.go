package justworks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// SourceObservedWebhookContract requires explicit opt-in. It describes pinned
// backend source, not an approved or proven deployed public signing protocol.
const SourceObservedWebhookContract = "jw-hmac-sha256-hex-v1-source-observed"
const WebhookTimestampHeader = "X-Justworks-Webhook-Signature-Timestamp"
const WebhookSignatureHeader = "X-Justworks-Webhook-Signature"

type WebhookError struct{ Code string }

func (e *WebhookError) Error() string    { return "Justworks webhook rejected: " + e.Code }
func (e *WebhookError) GoString() string { return e.Error() }

// WebhookConfig signing secrets belong to one configured subscription, never to
// an OAuth app/token. Five minutes is an SDK replay tolerance, not a server SLA.
// Clock must be concurrency-safe when the verifier is shared.
// Defaults bound bodies to1MiB, headers to8KiB and signatures/secrets to8 each.
type WebhookConfig struct {
	Contract                                    string
	Secrets                                     [][]byte
	Tolerance                                   time.Duration
	Clock                                       func() time.Time
	MaxBodyBytes, MaxHeaderBytes, MaxSignatures int
}

func (WebhookConfig) String() string     { return "justworks.WebhookConfig{redacted}" }
func (c WebhookConfig) GoString() string { return c.String() }

type WebhookVerifier struct{ config WebhookConfig }

func (WebhookVerifier) String() string     { return "justworks.WebhookVerifier{redacted}" }
func (v WebhookVerifier) GoString() string { return v.String() }
func NewWebhookVerifier(config WebhookConfig) (*WebhookVerifier, error) {
	if config.Contract != SourceObservedWebhookContract {
		return nil, &ConfigurationError{"Explicit source-observed webhook contract opt-in is required; approval remains pending"}
	}
	if len(config.Secrets) < 1 || len(config.Secrets) > 8 {
		return nil, &ConfigurationError{"Configure one to eight webhook signing secrets"}
	}
	secrets := make([][]byte, len(config.Secrets))
	for i, secret := range config.Secrets {
		if len(secret) == 0 || len(secret) > 4096 {
			return nil, &ConfigurationError{"Webhook signing secret length is invalid"}
		}
		secrets[i] = append([]byte(nil), secret...)
	}
	config.Secrets = secrets
	if config.Tolerance == 0 {
		config.Tolerance = 5 * time.Minute
	}
	if config.Tolerance < 0 {
		return nil, &ConfigurationError{"Webhook tolerance must be positive"}
	}
	if config.Clock == nil {
		config.Clock = time.Now
	}
	if config.MaxBodyBytes == 0 {
		config.MaxBodyBytes = 1 << 20
	}
	if config.MaxHeaderBytes == 0 {
		config.MaxHeaderBytes = 8 << 10
	}
	if config.MaxSignatures == 0 {
		config.MaxSignatures = 8
	}
	if config.MaxBodyBytes < 1 || config.MaxHeaderBytes < 1 || config.MaxSignatures < 1 || config.MaxSignatures > 64 {
		return nil, &ConfigurationError{"Webhook bounds are invalid"}
	}
	return &WebhookVerifier{config}, nil
}

// WebhookEvent is returned only after verifying the exact raw bytes. No company
// ID is invented: resolve account authorization from your subscription mapping.
// Raw and AdditionalProperties may contain employee data; never log them.
type WebhookEvent struct {
	ID                     string
	Type                   EventWebhookEventType
	CreatedAt, DeliveredAt time.Time
	Data                   any
	AdditionalProperties   map[string]json.RawMessage
	Raw                    json.RawMessage
}

func (WebhookEvent) String() string     { return "justworks.WebhookEvent{redacted}" }
func (e WebhookEvent) GoString() string { return e.String() }

// UnknownWebhookEvent preserves forward-compatible data without pretending to
// understand its business meaning. Queue it durably with its original envelope.
type UnknownWebhookEvent struct{ Data json.RawMessage }

func (UnknownWebhookEvent) String() string     { return "justworks.UnknownWebhookEvent{redacted}" }
func (e UnknownWebhookEvent) GoString() string { return e.String() }

// Verify authenticates headers/body before any JSON decoding. It has no network,
// browser, server, token-store or persistence side effects. Caller owns hosting,
// authoritative account mapping, durable dedup/enqueue and prompt2xx acceptance.
func (v *WebhookVerifier) Verify(body []byte, headers http.Header) (*WebhookEvent, error) {
	reject := func(code string) (*WebhookEvent, error) { return nil, &WebhookError{code} }
	if len(body) == 0 || len(body) > v.config.MaxBodyBytes {
		return reject("bounds")
	}
	size := 0
	for name, values := range headers {
		if len(name) > v.config.MaxHeaderBytes-size {
			return reject("bounds")
		}
		size += len(name)
		for _, value := range values {
			if len(value) > v.config.MaxHeaderBytes-size {
				return reject("bounds")
			}
			size += len(value)
		}
	}
	timestamps, signatures := headerValues(headers, WebhookTimestampHeader), headerValues(headers, WebhookSignatureHeader)
	if len(timestamps) != 1 || len(signatures) != 1 {
		return reject("headers")
	}
	timestamp := timestamps[0]
	if !decimal(timestamp) || len(timestamp) > 12 {
		return reject("timestamp")
	}
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || strconv.FormatInt(seconds, 10) != timestamp || seconds > 253402300799 {
		return reject("timestamp")
	}
	now := v.config.Clock()
	delivered := time.Unix(seconds, 0)
	if delivered.Before(now.Add(-v.config.Tolerance)) || delivered.After(now.Add(v.config.Tolerance)) {
		return reject("timestamp")
	}
	pieces := strings.Split(signatures[0], ",")
	if len(pieces) > v.config.MaxSignatures {
		return reject("bounds")
	}
	decoded := make([][]byte, len(pieces))
	for i, piece := range pieces {
		if len(piece) != 64 || strings.ToLower(piece) != piece {
			return reject("signature")
		}
		decoded[i], err = hex.DecodeString(piece)
		if err != nil {
			return reject("signature")
		}
	}
	matched := false
	for _, secret := range v.config.Secrets {
		mac := hmac.New(sha256.New, secret)
		_, _ = mac.Write([]byte(timestamp + "."))
		_, _ = mac.Write(body)
		expected := mac.Sum(nil)
		for _, signature := range decoded {
			equal := hmac.Equal(expected, signature)
			matched = equal || matched
		}
	}
	if !matched {
		return reject("signature")
	}
	// Keep original bytes independent of caller mutation after verification.
	raw := append([]byte(nil), body...)
	var envelope struct {
		ID          string                `json:"id"`
		Type        EventWebhookEventType `json:"event_type"`
		CreatedAt   time.Time             `json:"event_created_at"`
		DeliveredAt time.Time             `json:"event_delivered_at"`
		Data        json.RawMessage       `json:"data"`
	}
	if json.Unmarshal(raw, &envelope) != nil || envelope.ID == "" || envelope.Type == "" || envelope.CreatedAt.IsZero() || envelope.DeliveredAt.IsZero() || len(envelope.Data) == 0 {
		return reject("decode")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return reject("decode")
	}
	for _, name := range []string{"id", "event_type", "event_created_at", "event_delivered_at", "data"} {
		delete(fields, name)
	}
	var dataFields map[string]json.RawMessage
	if json.Unmarshal(envelope.Data, &dataFields) != nil || dataFields == nil {
		return reject("decode")
	}
	var data any
	switch string(envelope.Type) {
	case "department.created", "department.updated", "department.deleted":
		data = &EventDepartmentEventWebhookData{}
	case "member.profile.created", "member.profile.updated":
		data = &EventMemberProfileEventWebhookData{}
	case "member.employment_state.termination_scheduled":
		data = &EventMemberTerminationScheduledWebhookEventData{}
	case "member.employment_state.termination_canceled":
		data = &EventMemberTerminationCancelledWebhookEventData{}
	default:
		data = &UnknownWebhookEvent{append(json.RawMessage(nil), envelope.Data...)}
	}
	if _, unknown := data.(*UnknownWebhookEvent); !unknown {
		if string(envelope.Data) == "null" || json.Unmarshal(envelope.Data, data) != nil {
			return reject("decode")
		}
	}
	return &WebhookEvent{ID: envelope.ID, Type: envelope.Type, CreatedAt: envelope.CreatedAt, DeliveredAt: envelope.DeliveredAt, Data: data, AdditionalProperties: fields, Raw: raw}, nil
}
