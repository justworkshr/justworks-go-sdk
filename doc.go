// Package justworks provides a typed, context-aware client for the Justworks
// Public API. Pass a Config to New to create a reusable Client, then call its
// Company, Members, Payrolls, Paystubs, Deductions, Subscriptions or TimeOff
// service. Each operation returns a Response containing typed Data, HTTP status,
// copied headers and a request ID. Cursor resources also provide lazy iterators.
//
// New never reads JUSTWORKS_* environment variables. FromEnv is an explicit
// opt-in convenience for applications that want environment configuration.
//
// # Authentication
//
// For a company admin script, configure an OAuth app ID and secret. Scopes are
// optional: omit them to use authorization-server defaults for the registered
// app, or supply a subset. The first resource call handles consent with state,
// S256 PKCE, a registered loopback callback, platform storage and serialized
// rotating refresh. Application code does not need to call Login. Headless mode
// forbids browser consent; establish a managed connection interactively first or
// inject an application-owned TokenProvider. A company API key is exclusive of
// OAuth and is restricted to GET operations. Backend company-key availability
// must be verified separately.
//
// Partner applications use NewOAuthClient for explicit authorization, exchange,
// refresh and revoke, and WithTokenProvider for company resource clients. The
// partner owns callback sessions, token storage and refresh coordination.
//
// # Requests and errors
//
// Pass a context to every operation to control cancellation and deadlines.
// Eligible GET failures have bounded retries; writes and token exchanges are
// never replayed by the SDK. Resource 401/403 responses return an APIError without
// automatic consent or replay. Use errors.As to inspect error types and request
// metadata. Default error formatting omits raw server bodies. Models, headers,
// callback URLs and explicitly serialized tokens can contain sensitive data.
//
// APIVersion and SpecSHA256 identify the locally pinned OpenAPI contract;
// Version identifies the independently versioned SDK. See the repository README
// for setup, supported platforms, examples and release status.
package justworks
