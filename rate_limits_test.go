package justworks

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRateMetadataUnknownZeroAndOverflow(t *testing.T) {
	now := time.Unix(1794225600, 0)
	for _, raw := range []string{"", "-1", "nope", "9223372036854775808", "1.5", "+1"} {
		h := http.Header{"X-Ratelimit-Limit": {raw}, "X-Ratelimit-Remaining": {raw}, "X-Ratelimit-Reset": {raw}}
		m := ParseRateLimit(h, now)
		if m.Limit != nil || m.Remaining != nil || m.Reset != nil {
			t.Fatalf("invalid interpreted as known: %q", raw)
		}
	}
	h := http.Header{}
	h.Set("X-RateLimit-Limit", "50")
	h.Set("X-RateLimit-Remaining", "0")
	h.Set("X-RateLimit-Reset", strconv.FormatInt(now.Add(-time.Minute).Unix(), 10))
	h.Set("Retry-After", now.Add(time.Minute).UTC().Format(http.TimeFormat))
	m := ParseRateLimit(h, now)
	if m.Limit == nil || *m.Limit != 50 || m.Remaining == nil || *m.Remaining != 0 || m.Reset == nil || !m.Reset.Before(now) || m.RetryAfter == nil || *m.RetryAfter != time.Minute {
		t.Fatal("lost typed metadata")
	}
	h.Add("X-RateLimit-Limit", "51")
	if ParseRateLimit(h, now).Limit != nil {
		t.Fatal("ambiguous duplicate header")
	}
	for _, raw := range []string{"9223372036854775808", "999999999999999999999999999999999999999999"} {
		d, ok := parseRetryAfter(raw, now)
		if !ok || d != time.Duration(1<<63-1) {
			t.Fatal("overflow must fail closed")
		}
	}
	h.Set("X-RateLimit-Reset", "9223372036854775807")
	if ParseRateLimit(h, now).Reset != nil {
		t.Fatal("unrepresentable reset accepted")
	}
}
func TestTypedMetadataOnSuccessErrorsAndHooks(t *testing.T) {
	for _, status := range []int{200, 429} {
		var events []RequestEvent
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-RateLimit-Limit", "123")
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{}`))
		}, WithRetryPolicy(RetryPolicy{}), WithRequestHook(func(e RequestEvent) { events = append(events, e) }))
		result, err := c.Company.Get(context.Background())
		var m RateLimitMetadata
		if status == 200 {
			if err != nil {
				t.Fatal(err)
			}
			m = result.RateLimit
		} else {
			var api *APIError
			var limited *RateLimitError
			if !errors.As(err, &api) || !errors.As(err, &limited) {
				t.Fatal("missing typed rate error")
			}
			m = api.RateLimit
		}
		if m.Limit == nil || *m.Limit != 123 || len(events) != 1 || events[0].RateLimit.Remaining == nil || events[0].Operation != "company.get" || events[0].Attempt != 0 {
			t.Fatal("metadata not exposed")
		}
	}
}
func TestRetryAfterMinimumIgnoresBackoffCap(t *testing.T) {
	var n atomic.Int32
	var first time.Time
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			first = time.Now()
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			return
		}
		if time.Since(first) < time.Second {
			t.Error("retried early")
		}
		_, _ = w.Write([]byte(`{}`))
	}, WithRetryPolicy(RetryPolicy{1, time.Millisecond, 2 * time.Millisecond, 3 * time.Second}))
	if _, err := c.Company.Get(context.Background()); err != nil || n.Load() != 2 {
		t.Fatal("valid minimum inside budget must wait", err)
	}
}
func TestRetryAfterOverflowBudgetDeadlineAndNoUnsafeReplay(t *testing.T) {
	for _, header := range []string{"9223372036854775808", "99999999999999999999999999999999", "2"} {
		var n atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			n.Add(1)
			w.Header().Set("Retry-After", header)
			w.WriteHeader(429)
		}, WithRetryPolicy(RetryPolicy{2, time.Millisecond, time.Second, time.Second}))
		_, err := c.Company.Get(context.Background())
		var limited *RateLimitError
		if !errors.As(err, &limited) || limited.APIError.RateLimit.RetryAfter == nil || n.Load() != 1 {
			t.Fatal("unserviceable minimum replayed", err)
		}
	}
	var n atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Header().Set("Retry-After", "5")
		w.WriteHeader(429)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := c.Company.Get(ctx)
	var limited *RateLimitError
	if !errors.As(err, &limited) || !errors.Is(err, context.DeadlineExceeded) || n.Load() != 1 || ctx.Err() != nil {
		t.Fatal("deadline must return immediately with metadata", err)
	}
	for _, method := range []string{"POST", "PATCH", "PUT", "DELETE"} {
		before := n.Load()
		_, err = c.Request(context.Background(), method, "/v1/company", nil, nil)
		if err == nil || n.Load() != before+1 {
			t.Fatal("unsafe replay")
		}
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(429)
	}))
	defer s.Close()
	o, err := NewOAuthClient(appConfig(s.URL))
	if err != nil {
		t.Fatal(err)
	}
	before := n.Load()
	_, err = o.Refresh(context.Background(), "synthetic-refresh")
	if err == nil || n.Load() != before+1 {
		t.Fatal("refresh replayed")
	}
	before = n.Load()
	err = o.Revoke(context.Background(), "synthetic-token")
	if err == nil || n.Load() != before+1 {
		t.Fatal("revoke replayed")
	}
	p, err := o.Authorize("https://partner.example/callback")
	if err != nil {
		t.Fatal(err)
	}
	before = n.Load()
	_, err = o.ExchangeCallback(context.Background(), p, "https://partner.example/callback?state="+p.State+"&code=synthetic-code")
	if err == nil || n.Load() != before+1 {
		t.Fatal("exchange replayed")
	}
}
func TestSharedCoordinatorConcurrencyCancellationAndMetadata(t *testing.T) {
	coordinator, err := NewSharedCoordinator(1)
	if err != nil {
		t.Fatal(err)
	}
	release, err := coordinator.Acquire(context.Background(), "shared-app")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = coordinator.Acquire(ctx, "shared-app"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	other, err := coordinator.Acquire(context.Background(), "other-confirmed-scope")
	if err != nil {
		t.Fatal(err)
	}
	other(ResponseObservation{})
	after := 100 * time.Millisecond
	release(ResponseObservation{StatusCode: 429, RateLimit: RateLimitMetadata{RetryAfter: &after}})
	release(ResponseObservation{}) // idempotent completion
	ctx, cancel = context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err = coordinator.Acquire(ctx, "shared-app"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("shared minimum ignored")
	}
	stale := time.Now().Add(-time.Second)
	zero := int64(0)
	r, err := coordinator.Acquire(context.Background(), "stale")
	if err != nil {
		t.Fatal(err)
	}
	r(ResponseObservation{RateLimit: RateLimitMetadata{Remaining: &zero, Reset: &stale}})
	r, err = coordinator.Acquire(context.Background(), "stale")
	if err != nil {
		t.Fatal(err)
	}
	r(ResponseObservation{})
}
func TestCoordinatorSharedAcrossClientsAndHookRetries(t *testing.T) {
	coordinator, _ := NewSharedCoordinator(1)
	var active, maxActive atomic.Int32
	var mu sync.Mutex
	var events []RequestEvent
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		current := active.Add(1)
		defer active.Add(-1)
		for old := maxActive.Load(); current > old && !maxActive.CompareAndSwap(old, current); old = maxActive.Load() {
		}
		time.Sleep(5 * time.Millisecond)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer s.Close()
	options := []Option{WithRequestCoordinator("confirmed-shared-app", coordinator), WithRequestHook(func(e RequestEvent) { mu.Lock(); defer mu.Unlock(); events = append(events, e) })}
	a, _ := New(Config{BaseURL: s.URL, AccessToken: "synthetic-a"}, options...)
	b, _ := New(Config{BaseURL: s.URL, AccessToken: "synthetic-b"}, options...)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Go(func() {
			if _, err := a.Company.Get(context.Background()); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if _, err := b.Company.Get(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if maxActive.Load() != 1 || len(events) != 12 {
		t.Fatal("budget not shared across clients")
	}
}

func TestSharedRateLimitVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/rate-limit-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var bundle struct {
		Now   int64 `json:"now_unix"`
		Cases []struct {
			Name     string
			Headers  map[string]string
			Expected struct {
				Limit, Remaining, Reset *int64
				Retry                   *int64 `json:"retry_after_seconds"`
				Unserviceable           bool   `json:"retry_after_unserviceable"`
			}
		}
	}
	if err = json.Unmarshal(raw, &bundle); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range bundle.Cases {
		t.Run(fixture.Name, func(t *testing.T) {
			h := http.Header{}
			for name, value := range fixture.Headers {
				h[name] = []string{value}
			}
			got := ParseRateLimit(h, time.Unix(bundle.Now, 0))
			expected := fixture.Expected
			same := func(a, b *int64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
			if !same(got.Limit, expected.Limit) || !same(got.Remaining, expected.Remaining) {
				t.Fatal("limit/remaining mismatch")
			}
			if expected.Reset != nil {
				if got.Reset == nil || got.Reset.Unix() != *expected.Reset {
					t.Fatal("reset mismatch")
				}
			} else if got.Reset != nil {
				t.Fatal("unexpected reset")
			}
			if expected.Unserviceable {
				if got.RetryAfter == nil || *got.RetryAfter != time.Duration(1<<63-1) {
					t.Fatal("oversized delay did not fail closed")
				}
			} else if expected.Retry == nil {
				if got.RetryAfter != nil {
					t.Fatal("unexpected retry")
				}
			} else if got.RetryAfter == nil || *got.RetryAfter != time.Duration(*expected.Retry)*time.Second {
				t.Fatal("retry mismatch")
			}
		})
	}
}

func TestRetryWaitCancellationAndHookAttempts(t *testing.T) {
	first := make(chan struct{}, 1)
	var n atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(429)
	}, WithRequestHook(func(RequestEvent) { first <- struct{}{} }))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := c.Company.Get(ctx); done <- err }()
	<-first
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || n.Load() != 1 {
			t.Fatal("wait not canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("retry wait hung")
	}
	var events []RequestEvent
	n.Store(0)
	c = testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.WriteHeader(429)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}, WithRetryPolicy(RetryPolicy{1, time.Millisecond, time.Millisecond, time.Second}), WithRequestHook(func(e RequestEvent) { events = append(events, e) }))
	if _, err := c.Company.Get(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].Attempt != 0 || events[0].StatusCode != 429 || events[1].Attempt != 1 || events[1].StatusCode != 200 {
		t.Fatal("retry attempts not observed")
	}
}

func TestServiceUnavailableRetryAfterBeyondBudgetRetainsRateError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Retry-After", "120"); w.WriteHeader(503) })
	_, err := c.Company.Get(context.Background())
	var limited *RateLimitError
	if !errors.As(err, &limited) || limited.APIError.StatusCode != 503 || limited.APIError.RateLimit.RetryAfter == nil {
		t.Fatal("unserviceable server minimum lost", err)
	}
}

// A server reset can pause the shared queue longer than the retry budget even
// when no Retry-After delay was supplied.
func TestRetryBudgetBoundsSharedCoordinatorWait(t *testing.T) {
	coordinator, err := NewSharedCoordinator(1)
	if err != nil {
		t.Fatal(err)
	}
	var sends atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		sends.Add(1)
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(time.Minute).Unix(), 10))
		w.Header().Set("X-Request-ID", "retry-queue-test")
		w.WriteHeader(http.StatusServiceUnavailable)
	}, WithRequestCoordinator("test-app", coordinator), WithRetryPolicy(RetryPolicy{MaxRetries: 1, RetryBudget: 200 * time.Millisecond}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = c.Company.Get(ctx)
	limited := requireError[*RateLimitError](t, err)
	api := requireError[*APIError](t, err)
	if sends.Load() != 1 || ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("retry escaped budget or lost caller context: sends=%d, ctx=%v, err=%v", sends.Load(), ctx.Err(), err)
	}
	if limited.APIError != api || api.StatusCode != 503 || api.RequestID != "retry-queue-test" || api.RateLimit.Reset == nil || api.Header.Get("X-RateLimit-Remaining") != "0" {
		t.Fatal("previous response metadata lost")
	}
}

type retryTestCoordinator func(context.Context, string) (func(ResponseObservation), error)

func (f retryTestCoordinator) Acquire(ctx context.Context, scope string) (func(ResponseObservation), error) {
	return f(ctx, scope)
}

type retryTestTransport func(*http.Request) (*http.Response, error)

func (f retryTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRetryQueueCancellationAndLatePermits(t *testing.T) {
	for _, mode := range []string{"budget", "late-permit", "caller-cancel", "transport"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var acquires, releases, sends atomic.Int32
			coordinator := retryTestCoordinator(func(acquireCtx context.Context, _ string) (func(ResponseObservation), error) {
				if acquires.Add(1) == 1 {
					return func(ResponseObservation) { releases.Add(1) }, nil
				}
				if mode == "caller-cancel" {
					cancel()
				}
				<-acquireCtx.Done()
				if mode == "late-permit" {
					return func(o ResponseObservation) {
						releases.Add(1)
						if o.StatusCode != 0 {
							t.Error("unused permit received response metadata")
						}
					}, nil
				}
				return nil, acquireCtx.Err()
			})
			options := []Option{WithRequestCoordinator("test-app", coordinator), WithRetryPolicy(RetryPolicy{MaxRetries: 1, RetryBudget: 200 * time.Millisecond})}
			transportFailure := errors.New("synthetic transport failure")
			if mode == "transport" {
				options = append(options, WithHTTPClient(&http.Client{Transport: retryTestTransport(func(*http.Request) (*http.Response, error) {
					sends.Add(1)
					return nil, transportFailure
				})}))
			}
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				sends.Add(1)
				w.Header().Set("X-Request-ID", "previous-response")
				w.WriteHeader(503)
			}, options...)
			_, err := c.Company.Get(ctx)
			wantReleases := int32(1)
			if mode == "late-permit" {
				wantReleases++
			}
			if sends.Load() != 1 || acquires.Load() != 2 || releases.Load() != wantReleases {
				t.Fatalf("unexpected sends/acquires/releases: %d/%d/%d", sends.Load(), acquires.Load(), releases.Load())
			}
			if mode == "transport" {
				requireError[*TransportError](t, err)
				if !errors.Is(err, transportFailure) {
					t.Fatal("original transport cause lost")
				}
			} else {
				limited := requireError[*RateLimitError](t, err)
				if limited.APIError.StatusCode != 503 || limited.APIError.RequestID != "previous-response" {
					t.Fatal("previous API metadata lost")
				}
			}
			if mode == "caller-cancel" {
				if !errors.Is(err, context.Canceled) {
					t.Fatal("caller cancellation lost")
				}
			} else if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("retry budget must not expire the caller context")
			}
		})
	}
}

func TestInitialCoordinatorWaitWithNoRetryBudget(t *testing.T) {
	coordinator := retryTestCoordinator(func(ctx context.Context, _ string) (func(ResponseObservation), error) {
		if _, ok := ctx.Deadline(); ok {
			t.Error("initial queue received a retry deadline")
		}
		return func(ResponseObservation) {}, nil
	})
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]any{}) }, WithRequestCoordinator("test-app", coordinator), WithRetryPolicy(RetryPolicy{}))
	if _, err := c.Company.Get(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestStartedRetryRetainsCallerContext(t *testing.T) {
	var acquires, sends atomic.Int32
	var retryDeadline time.Time
	coordinator := retryTestCoordinator(func(ctx context.Context, _ string) (func(ResponseObservation), error) {
		if acquires.Add(1) == 2 {
			var ok bool
			retryDeadline, ok = ctx.Deadline()
			if !ok {
				t.Error("retry acquisition missing deadline")
			}
		}
		return func(ResponseObservation) {}, nil
	})
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if sends.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		writeJSON(w, map[string]any{})
	}, WithRequestCoordinator("test-app", coordinator), WithRetryPolicy(RetryPolicy{MaxRetries: 1, RetryBudget: 200 * time.Millisecond}))
	originalTransport := c.http.Transport
	if originalTransport == nil {
		originalTransport = http.DefaultTransport
	}
	c.http.Transport = retryTestTransport(func(r *http.Request) (*http.Response, error) {
		if acquires.Load() == 2 {
			if deadline, ok := r.Context().Deadline(); ok && !deadline.After(retryDeadline) {
				t.Error("retry acquisition deadline leaked into HTTP exchange")
			}
			time.Sleep(max(0, time.Until(retryDeadline)) + 20*time.Millisecond)
			if err := r.Context().Err(); err != nil {
				t.Errorf("acquisition cancellation leaked into HTTP exchange: %v", err)
			}
		}
		return originalTransport.RoundTrip(r)
	})
	if _, err := c.Company.Get(context.Background()); err != nil || sends.Load() != 2 {
		t.Fatalf("started retry failed: sends=%d, err=%v", sends.Load(), err)
	}
}
