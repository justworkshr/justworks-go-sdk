package justworks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testClient(t *testing.T, handler http.HandlerFunc, options ...Option) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c, e := New(Config{BaseURL: server.URL, AccessToken: "test-access"}, options...)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(c.CloseIdleConnections)
	return c
}
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
func requireError[T error](t *testing.T, e error) T {
	t.Helper()
	var target T
	if !errors.As(e, &target) {
		t.Fatalf("expected %T, got %v", target, e)
	}
	return target
}

// Every generated resource method is invoked against a synthetic HTTP server.
// Fixtures come from required schema types in the checksum-pinned contract.
func TestEveryPublicOperation(t *testing.T) {
	raw, e := os.ReadFile("testdata/operations.json")
	if e != nil {
		t.Fatal(e)
	}
	var cases []struct {
		ID, Service, MethodName, Method, Path, ContentType string
		PathNames                                          []string
		Query, Body, Response                              json.RawMessage
		Status                                             int
		Binary                                             bool
	}
	if e = json.Unmarshal(raw, &cases); e != nil {
		t.Fatal(e)
	}
	if len(cases) != 43 || len(Operations()) != 43 {
		t.Fatal("incomplete public inventory")
	}
	seen := map[string]bool{}
	for _, tc := range cases {
		t.Run(tc.ID, func(t *testing.T) {
			seen[tc.ID] = true
			path := tc.Path
			for _, name := range tc.PathNames {
				path = strings.ReplaceAll(path, "{"+name+"}", "fixture")
			}
			var expectedQuery map[string]any
			_ = json.Unmarshal(tc.Query, &expectedQuery)
			requests := 0
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				requests++
				if tc.Binary && r.Header.Get("Accept") != "image/*" {
					t.Error("binary media negotiation")
				}
				if r.Method != tc.Method || r.URL.EscapedPath() != path {
					t.Errorf("wire route: %s %s", r.Method, r.URL.EscapedPath())
				}
				for key, v := range expectedQuery {
					if r.URL.Query().Get(key) != fmt.Sprint(v) {
						t.Errorf("query %s: %q expected %v", key, r.URL.Query().Get(key), v)
					}
				}
				unauth := tc.Path == "/oauth/token" || tc.Path == "/v1/oauth/revoke" || strings.HasPrefix(tc.Path, "/images/")
				if (r.Header.Get("Authorization") == "") != unauth {
					t.Error("wrong auth choice")
				}
				if len(tc.Body) > 0 {
					if r.Header.Get("Content-Type") != tc.ContentType {
						t.Error("wrong body media")
					}
					var expected map[string]any
					_ = json.Unmarshal(tc.Body, &expected)
					if tc.ContentType == "application/json" {
						var got map[string]any
						if json.NewDecoder(r.Body).Decode(&got) != nil {
							t.Error("invalid request JSON")
						}
						for k, v := range expected {
							if !reflect.DeepEqual(got[k], v) {
								t.Errorf("body field %s differs", k)
							}
						}
					} else {
						_ = r.ParseForm()
						for k, v := range expected {
							if r.PostForm.Get(k) != fmt.Sprint(v) {
								t.Errorf("form field %s differs", k)
							}
						}
					}
				}
				w.Header().Set("X-Request-ID", "fixture-request")
				w.WriteHeader(tc.Status)
				if tc.Binary {
					_, _ = w.Write([]byte("image"))
				} else if len(tc.Response) > 0 {
					_, _ = w.Write(tc.Response)
				}
			})
			service := reflect.ValueOf(c).Elem().FieldByName(tc.Service)
			method := service.MethodByName(tc.MethodName)
			if !method.IsValid() {
				t.Fatal("missing resource method")
			}
			args := []reflect.Value{reflect.ValueOf(context.Background())}
			for range tc.PathNames {
				args = append(args, reflect.ValueOf("fixture"))
			}
			if len(tc.Query) > 0 {
				v := reflect.New(method.Type().In(len(args)).Elem())
				if e := json.Unmarshal(tc.Query, v.Interface()); e != nil {
					t.Fatal(e)
				}
				args = append(args, v)
			}
			if len(tc.Body) > 0 {
				kind := method.Type().In(len(args))
				v := reflect.New(kind)
				if e := json.Unmarshal(tc.Body, v.Interface()); e != nil {
					t.Fatal(e)
				}
				args = append(args, v.Elem())
			}
			out := method.Call(args)
			if !out[1].IsNil() {
				dataType, _ := method.Type().Out(0).Elem().FieldByName("Data")
				v := reflect.New(dataType.Type)
				t.Log("fixture decode:", json.Unmarshal(tc.Response, v.Interface()))
				t.Fatal(out[1].Interface())
			}
			if requests != 1 {
				t.Fatal("unexpected request count")
			}
			response := out[0].Elem()
			if response.FieldByName("StatusCode").Int() != int64(tc.Status) || response.FieldByName("RequestID").String() != "fixture-request" {
				t.Fatal("response metadata lost")
			}
		})
	}
	for _, op := range Operations() {
		if !seen[op.ID] {
			t.Fatal("uncovered operation", op.ID)
		}
	}
}

func TestAPIKeyExclusiveAndReadOnly(t *testing.T) {
	for _, cfg := range []Config{{APIKey: "key", ClientID: "app"}, {APIKey: "key", AccessToken: "token"}, {APIKey: "key", Scopes: []string{"time_off:write"}}, {APIKey: "bad\nkey"}} {
		if _, e := New(cfg); e == nil {
			t.Fatal("accepted incompatible credentials")
		}
	}
	requests := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("X-API-Key") != "read-key" || r.Header.Get("Authorization") != "" {
			t.Error("key header")
		}
		writeJSON(w, map[string]any{})
	}))
	defer s.Close()
	c, e := New(Config{BaseURL: s.URL, APIKey: "read-key"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = c.Company.Get(context.Background()); e != nil {
		t.Fatal(e)
	}
	_, e = c.Request(context.Background(), "POST", "/v1/company", nil, map[string]string{})
	requireError[*OAuthRequiredError](t, e)
	if requests != 1 {
		t.Fatal("write escaped")
	}
}
func TestProviderAndStaticNeverUseManagedStore(t *testing.T) {
	for _, provider := range []bool{false, true} {
		t.Run(fmt.Sprint(provider), func(t *testing.T) {
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer test-access" {
					t.Error("bearer")
				}
				writeJSON(w, map[string]any{})
			}, WithBrowser(func(string) error { t.Error("browser opened"); return nil }))
			c.store = &panicStore{}
			if provider {
				c.config.AccessToken = ""
				c.provider = TokenProviderFunc(func(context.Context) (string, error) { return "test-access", nil })
			}
			if _, e := c.Company.Get(context.Background()); e != nil {
				t.Fatal(e)
			}
		})
	}
	if _, e := New(Config{ClientID: "app"}, WithTokenProvider(TokenProviderFunc(func(context.Context) (string, error) { return "x", nil }))); e == nil {
		t.Fatal("provider mixed with app")
	}
}

type panicStore struct{}

func (*panicStore) Load(context.Context, string) (*StoredToken, error)         { panic("store used") }
func (*panicStore) Save(context.Context, string, StoredToken) error            { panic("store used") }
func (*panicStore) Delete(context.Context, string) error                       { panic("store used") }
func (*panicStore) Lock(context.Context, string, string) (func() error, error) { panic("store used") }

func TestReadRetriesAndNoWriteOrAuthReplay(t *testing.T) {
	for _, method := range []string{"GET", "POST", "PUT", "PATCH"} {
		for _, status := range []int{401, 403, 408, 429, 500, 502, 503, 504} {
			t.Run(fmt.Sprintf("%s/%d", method, status), func(t *testing.T) {
				var n atomic.Int32
				c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
					n.Add(1)
					w.Header().Set("X-Request-ID", "safe-id")
					w.WriteHeader(status)
					_, _ = io.WriteString(w, `{"error":"fixture","reason":"secret-response"}`)
				}, WithRetryPolicy(RetryPolicy{2, 0, time.Millisecond, time.Second}))
				_, e := c.Request(context.Background(), method, "/v1/company", nil, nil)
				api := requireError[*APIError](t, e)
				want := int32(1)
				if method == "GET" && status != 401 && status != 403 {
					want = 3
				}
				if n.Load() != want {
					t.Fatalf("%d sends, expected %d", n.Load(), want)
				}
				if api.RequestID != "safe-id" || api.Code != "fixture" || api.Reason != "secret-response" || strings.Contains(fmt.Sprintf("%v %#v", e, e), "secret-response") {
					t.Fatal("metadata/redaction")
				}
			})
		}
	}
}
func TestRetryAfterBudgetAndCancellation(t *testing.T) {
	n := 0
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		n++
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(429)
	}, WithRetryPolicy(RetryPolicy{2, 0, time.Second, time.Second}))
	_, e := c.Company.Get(context.Background())
	requireError[*APIError](t, e)
	if n != 1 {
		t.Fatal("ignored Retry-After ceiling")
	}
	c = testClient(t, func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Retry-After", "1"); w.WriteHeader(503) })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, e = c.Company.Get(ctx)
	if !errors.Is(e, context.DeadlineExceeded) {
		t.Fatal(e)
	}
}
func TestTransportBoundaries(t *testing.T) {
	for _, body := range []string{"", "null", "{", "{} {}"} {
		t.Run("response/"+body, func(t *testing.T) {
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, body) })
			_, e := c.Company.Get(context.Background())
			requireError[*ResponseError](t, e)
		})
	}
	t.Run("response-size", func(t *testing.T) {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, `{"large":"response"}`) }, WithMaxResponseBytes(4))
		_, e := c.Company.Get(context.Background())
		requireError[*ResponseError](t, e)
	})
	t.Run("paths", func(t *testing.T) {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unsafe path sent") })
		for _, p := range []string{"https://evil.invalid/v1/company", "//evil.invalid/v1/company", "/v1/../oauth/token", "/v1/%2e%2e/x", "/v1/x?token=secret", "/oauth/token"} {
			_, e := c.Request(context.Background(), "GET", p, nil, nil)
			requireError[*ConfigurationError](t, e)
		}
	})
	t.Run("escaped-ID", func(t *testing.T) {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.EscapedPath() != "/v1/members/a%2Fb%3F%23" {
				t.Error(r.URL.EscapedPath())
			}
			writeJSON(w, map[string]any{})
		})
		if _, e := c.Members.Get(context.Background(), "a/b?#"); e != nil {
			t.Fatal(e)
		}
	})
	t.Run("redirect", func(t *testing.T) {
		followed := false
		destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { followed = true }))
		defer destination.Close()
		source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, destination.URL, http.StatusFound) }))
		defer source.Close()
		shared := &http.Client{Timeout: time.Second}
		c, e := New(Config{BaseURL: source.URL, AccessToken: "secret"}, WithHTTPClient(shared))
		if e != nil {
			t.Fatal(e)
		}
		_, e = c.Company.Get(context.Background())
		if requireError[*APIError](t, e).StatusCode != 302 || followed || shared.CheckRedirect != nil {
			t.Fatal("redirect policy")
		}
	})
	t.Run("204", func(t *testing.T) {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
		if _, e := c.Request(context.Background(), "DELETE", "/v1/resource", nil, nil); e != nil {
			t.Fatal(e)
		}
	})
	t.Run("deadline", func(t *testing.T) {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		_, e := c.Company.Get(ctx)
		if !errors.Is(e, context.DeadlineExceeded) {
			t.Fatal(e)
		}
	})
}
func TestQueryAndModelEvolution(t *testing.T) {
	date := Date{Time: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)}
	q, e := queryValues(&ListMembersParams{UpdatedAt: &date, Limit: Ptr(int32(100)), Cursor: Ptr("opaque+/=")})
	if e != nil || q.Get("updated_at") != "2026-11-01" || q.Get("cursor") != "opaque+/=" {
		t.Fatal(q, e)
	}
	q, e = queryValues(&ListSubscriptionsParams{IncludeExpired: Ptr(false)})
	if e != nil || q.Get("include_expired") != "false" {
		t.Fatal(q, e)
	}
	if _, e = queryValues(&ListMembersParams{Limit: Ptr(int32(101))}); e == nil {
		t.Fatal("limit accepted")
	}
	var item TimeOffRequest
	if e = json.Unmarshal([]byte(`{"status":"future-status","future":{"big":9007199254740993}}`), &item); e != nil {
		t.Fatal(e)
	}
	if string(item.Status) != "future-status" || string(item.AdditionalProperties["future"]) != `{"big":9007199254740993}` {
		t.Fatal("future fields lost")
	}
	raw, e := json.Marshal(item)
	if e != nil || !strings.Contains(string(raw), "9007199254740993") {
		t.Fatal("unknown number changed")
	}
	// Verify presence/null/value through an actual generated model's JSON methods.
	for _, raw := range []string{`{}`, `{"end_date":null}`, `{"end_date":"2026-11-30T00:00:00Z"}`} {
		var subscription Subscription
		if e := json.Unmarshal([]byte(raw), &subscription); e != nil {
			t.Fatal(e)
		}
		encoded, e := json.Marshal(subscription)
		if e != nil {
			t.Fatal(e)
		}
		var fields map[string]json.RawMessage
		json.Unmarshal(encoded, &fields)
		switch raw {
		case `{}`:
			if _, present := fields["end_date"]; present {
				t.Fatal("absent became specified")
			}
		case `{"end_date":null}`:
			if string(fields["end_date"]) != "null" {
				t.Fatal("explicit null lost")
			}
		default:
			if string(fields["end_date"]) != `"2026-11-30T00:00:00Z"` {
				t.Fatal("nullable value changed")
			}
		}
	}

}
func TestIteratorsLazyReusableAndStop(t *testing.T) {
	var requests atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		q := r.URL.Query()
		if q.Get("status") != "active" || q.Get("limit") != "2" {
			t.Error("filters lost")
		}
		if q.Get("cursor") == "" {
			writeJSON(w, map[string]any{"items": []any{map[string]any{"id": "one"}}, "next_cursor": "opaque+/="})
		} else {
			if q.Get("cursor") != "opaque+/=" {
				t.Error("cursor changed")
			}
			writeJSON(w, map[string]any{"items": []any{map[string]any{"id": "two"}}})
		}
	})
	params := &ListMembersParams{Status: Ptr(MemberStatusActive), Limit: Ptr(int32(2))}
	sequence := c.Members.All(context.Background(), params)
	if requests.Load() != 0 {
		t.Fatal("not lazy")
	}
	for _, e := range sequence {
		if e != nil {
			t.Fatal(e)
		}
		break
	}
	if requests.Load() != 1 {
		t.Fatal("early exit fetched another page")
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			count := 0
			for _, e := range sequence {
				if e != nil {
					t.Error(e)
					return
				}
				count++
			}
			if count != 2 {
				t.Error("wrong item count")
			}
		})
	}
	wg.Wait()
	if params.Cursor != nil || requests.Load() != 9 {
		t.Fatal("iterator mutated input")
	}
	c = testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"items": []any{}, "next_cursor": "repeat"})
	})
	var e error
	for _, err := range c.Members.All(context.Background(), nil) {
		e = err
	}
	requireError[*ResponseError](t, e)
}
func TestConfigAndRedaction(t *testing.T) {
	if _, e := New(Config{Environment: "staging", BaseURL: "https://public-api.justworks.com"}); e == nil {
		t.Fatal("cross-environment accepted")
	}
	for _, v := range []any{Config{ClientSecret: "secret"}, Token{AccessToken: "secret"}, StoredToken{Token: Token{AccessToken: "secret"}}, OAuthTokenRequest{ClientSecret: Ptr("secret")}, OAuthTokenResponse{AccessToken: "secret"}} {
		if strings.Contains(fmt.Sprintf("%v %#v", v, v), "secret") {
			t.Fatal("format leaked credential")
		}
	}
	original := Operations()
	original[0].SuccessStatuses[0] = 999
	if Operations()[0].SuccessStatuses[0] == 999 {
		t.Fatal("inventory mutated")
	}
	t.Setenv("JUSTWORKS_ENVIRONMENT", "staging")
	t.Setenv("JUSTWORKS_INTERACTIVE", "false")
	cfg, e := ConfigFromEnv()
	if e != nil || !cfg.Headless || !strings.Contains(cfg.BaseURL, "staging") {
		t.Fatal(cfg, e)
	}
}

func TestEveryCursorResource(t *testing.T) {
	raw, e := os.ReadFile("testdata/operations.json")
	if e != nil {
		t.Fatal(e)
	}
	var cases []struct {
		Service, MethodName, Method, Path string
		PathNames                         []string
		Query, Response                   json.RawMessage
	}
	if e = json.Unmarshal(raw, &cases); e != nil {
		t.Fatal(e)
	}
	count := 0
	for _, tc := range cases {
		var query map[string]any
		_ = json.Unmarshal(tc.Query, &query)
		if _, cursor := query["cursor"]; !cursor {
			continue
		}
		count++
		t.Run(tc.Service+tc.MethodName, func(t *testing.T) {
			var requests atomic.Int32
			var response map[string]json.RawMessage
			if e := json.Unmarshal(tc.Response, &response); e != nil {
				t.Fatal(e)
			}
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				q := r.URL.Query()
				for key, v := range query {
					if key != "cursor" && q.Get(key) != fmt.Sprint(v) {
						t.Errorf("filter %s lost", key)
					}
				}
				if requests.Load() == 1 {
					if q.Get("cursor") != "fixture" {
						t.Error("initial cursor lost")
					}
					response["next_cursor"] = json.RawMessage(`"next+/="`)
				} else {
					if q.Get("cursor") != "next+/=" {
						t.Error("next cursor lost")
					}
					delete(response, "next_cursor")
				}
				writeJSON(w, response)
			})
			name := "Iter" + tc.MethodName
			if tc.MethodName == "List" {
				name = "All"
			}
			iterator := reflect.ValueOf(c).Elem().FieldByName(tc.Service).MethodByName(name)
			if !iterator.IsValid() {
				t.Fatal("missing iterator")
			}
			args := []reflect.Value{reflect.ValueOf(context.Background())}
			for range tc.PathNames {
				args = append(args, reflect.ValueOf("fixture"))
			}
			params := reflect.New(iterator.Type().In(len(args)).Elem())
			if e := json.Unmarshal(tc.Query, params.Interface()); e != nil {
				t.Fatal(e)
			}
			args = append(args, params)
			sequence := iterator.Call(args)[0]
			if requests.Load() != 0 {
				t.Fatal("eager iterator")
			}
			items := 0
			for _, err := range sequence.Seq2() {
				if !err.IsNil() {
					t.Fatal(err.Interface())
				}
				items++
			}
			if requests.Load() != 2 || items != 2 {
				t.Fatal("pages/items", requests.Load(), items)
			}
		})
	}
	if count != 16 {
		t.Fatal("cursor inventory changed", count)
	}
}
