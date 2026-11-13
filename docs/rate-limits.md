# Rate limits

Typed optional hints are available on `Response.RateLimit`, `APIError.RateLimit`
and the opt-in request hook. `Limit`/`Remaining` are pointers, `Reset` is an absolute
Unix-seconds time, and `RetryAfter` is a duration. Missing, malformed or overflowing
quota/reset values are unknown (`nil`), not zero. Raw headers remain available.
Stale reset timestamps never grant fresh local quota.

```go
var limited *justworks.RateLimitError
if errors.As(err, &limited) {
    hints := limited.APIError.RateLimit
    // Your app decides whether to schedule another attempt using these hints.
    _ = hints.RetryAfter
}
```

Default GET retries remain at most two, with jittered500ms–10s backoff and a20s
retry budget, separate from each30s HTTP timeout. Retry queue acquisition counts
toward this budget; an initial queue wait follows the caller context, and an
already-started exchange retains the caller context and HTTP timeout. Budget
exhaustion preserves the previous API response or transport cause. A valid seconds or HTTP-date
`Retry-After` is a minimum and can exceed the jitter cap. The SDK waits cancelably
only if the delay fits the remaining retry budget and caller deadline; otherwise
it returns a rate-limit error retaining API metadata. Oversized decimal delays
fail closed, never fall back to a short retry. Non-GET calls, report POSTs and
OAuth code/refresh/revoke calls are never automatically replayed, including429.

Share `NewSharedCoordinator(maxConcurrent)` through
`WithRequestCoordinator(explicitBudgetKey, coordinator)` across your clients for
in-process concurrency and conservative pauses from429/Retry-After or exhausted
future reset hints. See the [two-client example](../examples/rate-limits/main.go).
Applications can implement `RequestCoordinator` for distributed coordination.
Acquire must honor context cancellation; release receives response hints once.
The SDK creates no background traffic or durable coordinator state. Without
confirmed refill hints the coordinator limits concurrency rather than inventing
a rate; it does not reserve an imaginary count from Remaining or promise strict
cluster quota enforcement.

Quota and budget scope belong to the API's OpenAPI definition. Configure the
shared budget key from that API guidance and use response hints; the SDK does not
invent a quota, fixed refill window or allowance per account/process. This update
does not change the pinned Public API1.39.1 snapshot or assume upcoming spec content.

The optional synchronous `WithRequestHook` provides method, pinned operation name
(never a raw URL/resource ID), status, duration, attempt, request ID and rate hints;
it must be fast and concurrency-safe. No external telemetry or logging runs by default.
