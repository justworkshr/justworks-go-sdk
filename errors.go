package justworks

import (
	"fmt"
	"net/http"
	"time"
)

type ConfigurationError struct{ Message string }

func (e *ConfigurationError) Error() string { return e.Message }

type OAuthRequiredError struct{ Message string }

func (e *OAuthRequiredError) Error() string { return e.Message }

type StorageError struct{ Message string }

func (e *StorageError) Error() string { return e.Message }

type ResponseError struct{ Message string }

func (e *ResponseError) Error() string { return e.Message }

// TransportError suppresses HTTP URLs and raw transport messages while retaining
// errors.Is/errors.As support for context cancellation and timeout inspection.
type TransportError struct{ cause error }

func (e *TransportError) Error() string {
	return "Justworks network request failed; a write may have an unknown server outcome"
}
func (e *TransportError) Unwrap() error { return e.cause }

type APIError struct {
	StatusCode int
	RequestID  string
	Header     http.Header
	Code       string
	Reason     any
	RetryAfter string
}

func (e *APIError) Error() string {
	m := fmt.Sprintf("Justworks returned HTTP %d", e.StatusCode)
	if e.StatusCode == 401 || e.StatusCode == 403 {
		m += "; check scopes, company permissions and grant revocation; explicitly Login to reconnect a managed script"
	}
	return m
}

// Formatting errors does not include server reason strings that may echo PII.
func (e *APIError) GoString() string { return e.Error() }

type RetryPolicy struct {
	MaxRetries                          int
	InitialDelay, MaxDelay, RetryBudget time.Duration
}

func defaultRetry() RetryPolicy {
	return RetryPolicy{2, 500 * time.Millisecond, 10 * time.Second, 20 * time.Second}
}
