package justworks

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestLegacyMemberUpdateRetainsMetadata(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PATCH" || r.URL.Path != "/v1/members/member_test" {
			t.Fatal(r.Method, r.URL.Path)
		}
		w.Header().Set("X-Request-ID", "compat-request")
		writeJSON(w, map[string]any{"id": "member_test", "name": map[string]any{}, "future": true})
	})
	var update func(context.Context, string, UpdateMemberByIDRequest) (*Response[struct{}], error) = c.Members.Update
	r, err := update(context.Background(), "member_test", UpdateMemberByIDRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if r.StatusCode != 200 || r.Header.Get("X-Request-ID") != "compat-request" {
		t.Fatalf("lost metadata: %#v", r)
	}
	typed, err := c.Members.UpdateAndGet(context.Background(), "member_test", UpdateMemberByIDRequest{})
	if err != nil || typed.Data.ID != "member_test" {
		t.Fatalf("typed update: %#v, %v", typed, err)
	}
}

func TestLegacyMemberUpdateAllowsEmptySuccessfulBody(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	response, err := c.Members.Update(context.Background(), "member_test", UpdateMemberByIDRequest{})
	if err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("legacy empty response: %#v, %v", response, err)
	}
}

func TestLegacyBalancesReportAndAliases(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/time-off/balances/report_test" || r.URL.RawQuery != "" {
			t.Fatal(r.URL.String())
		}
		_, _ = io.WriteString(w, `{"status":"complete","items":[{"member_id":"member_test","policy_id":"policy_test","unit_type":"minutes","used":1,"available":2}],"next_cursor":"page2"}`)
	})
	var report func(context.Context, string) (*Response[GetTimeOffBalancesReportResponse], error) = c.TimeOff.BalancesReport
	r, err := report(context.Background(), "report_test")
	if err != nil {
		t.Fatal(err)
	}
	var legacy []TimeOffBalance = r.Data.Items
	if len(legacy) != 1 || legacy[0].MemberID != "member_test" || r.Data.NextCursor == nil {
		t.Fatalf("report: %#v", r.Data)
	}
	var policies []TimeOffPolicy = ListTimeOffPoliciesResponse{}.Items
	_ = policies
}

func TestMemberCreationUnionPreservesBaseAndUnknownFields(t *testing.T) {
	for _, kind := range []string{"contractor", "employee_full_time"} {
		t.Run(kind, func(t *testing.T) {
			raw := `{"member_type":"` + kind + `","first_name":"Example","last_name":"Person","work_email":"example@example.com","start_date":"2026-12-17","job_title":"Engineer","recipient_email":"work_email","send_now":false,"future_number":9007199254740993}`
			var body CreateMemberRequest
			if kind == "contractor" {
				var member CreateContractor
				if err := json.Unmarshal([]byte(raw), &member); err != nil {
					t.Fatal(err)
				}
				if err := body.FromCreateContractor(member); err != nil {
					t.Fatal(err)
				}
			} else {
				var member CreateEmployeeFullTime
				if err := json.Unmarshal([]byte(raw), &member); err != nil {
					t.Fatal(err)
				}
				if err := body.FromCreateEmployeeFullTime(member); err != nil {
					t.Fatal(err)
				}
			}
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/v1/members" {
					t.Fatal(r.Method, r.URL.Path)
				}
				encoded, _ := io.ReadAll(r.Body)
				for _, value := range []string{`"first_name":"Example"`, `"member_type":"` + kind + `"`, `"send_now":false`, `"future_number":9007199254740993`} {
					if !strings.Contains(string(encoded), value) {
						t.Fatalf("lost field %s in %s", value, encoded)
					}
				}
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"id":"member_created"}`)
			})
			result, err := c.Members.Create(context.Background(), body)
			if err != nil || result.Data.ID != "member_created" {
				t.Fatalf("create: %#v, %v", result, err)
			}
		})
	}
}
