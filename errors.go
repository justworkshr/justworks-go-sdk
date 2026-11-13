package justworks

import (
	"fmt"
	"net/http"
	"time"
)

// ConfigurationError reports invalid local configuration before an API call.
type ConfigurationError struct{ Message string }

func (e *ConfigurationError) Error() string { return e.Message }

// OAuthRequiredError reports that company consent or reconnection is required.
type OAuthRequiredError struct{ Message string }

func (e *OAuthRequiredError) Error() string { return e.Message }

// StorageError reports an unsafe or unavailable managed credential store.
type StorageError struct{ Message string }

func (e *StorageError) Error() string { return e.Message }

// ResponseError reports a response that cannot be used under the pinned contract.
type ResponseError struct{ Message string }

func (e *ResponseError) Error() string { return e.Message }

// TransportError suppresses HTTP URLs and raw transport messages while retaining
// errors.Is/errors.As support for context cancellation and timeout inspection.
type TransportError struct{ cause error }

func (e *TransportError) Error() string {
	return "Justworks network request failed; a write may have an unknown server outcome"
}
func (e *TransportError) Unwrap() error    { return e.cause }
func (e *TransportError) GoString() string { return e.Error() }

// APIError is a non-2xx HTTP response. Error formatting omits raw server data;
// Reason and Header are explicit diagnostic access and may contain sensitive data.
type APIError struct {
	StatusCode int
	RequestID  string
	Header     http.Header
	Code       string
	Reason     any
	RetryAfter string
	RateLimit  RateLimitMetadata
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

// RetryPolicy bounds eligible GET retries by count, backoff ceiling and elapsed
// retry budget. RetryBudget does not replace a request context deadline or HTTP
// timeout. MaxDelay caps generated backoff, never a valid server minimum wait.
type RetryPolicy struct {
	MaxRetries                          int
	InitialDelay, MaxDelay, RetryBudget time.Duration
}

func defaultRetry() RetryPolicy {
	return RetryPolicy{2, 500 * time.Millisecond, 10 * time.Second, 20 * time.Second}
}
