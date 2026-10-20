package justworks_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"

	justworks "github.com/justworks-petri/justworks-go-sdk"
)

// The synthetic server keeps this executable documentation independent of
// credentials, live employee data and backend company-key availability.
func ExampleClient() {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"id": "synthetic-company", "display_name": "Example Company"})
	}))
	defer server.Close()
	client, err := justworks.New(justworks.Config{BaseURL: server.URL, AccessToken: "synthetic-access"})
	if err != nil {
		panic(err)
	}
	defer client.CloseIdleConnections()
	company, err := client.Company.Get(context.Background())
	if err != nil {
		panic(err)
	}
	fmt.Println(company.Data.DisplayName)
	// Output: Example Company
}

func ExampleAPIError() {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", "example-request")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	client, err := justworks.New(justworks.Config{BaseURL: server.URL, AccessToken: "synthetic-access"})
	if err != nil {
		panic(err)
	}
	defer client.CloseIdleConnections()
	_, err = client.Company.Get(context.Background())
	var apiErr *justworks.APIError
	if errors.As(err, &apiErr) {
		fmt.Println(apiErr.StatusCode, apiErr.RequestID)
	}
	// Output: 403 example-request
}

func ExampleMembersService_All() {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("cursor") == "" {
			fmt.Fprint(w, `{"items":[{"id":"one"}],"next_cursor":"opaque-cursor"}`)
		} else {
			fmt.Fprint(w, `{"items":[{"id":"two"}]}`)
		}
	}))
	defer server.Close()
	client, err := justworks.New(justworks.Config{BaseURL: server.URL, AccessToken: "synthetic-access"})
	if err != nil {
		panic(err)
	}
	defer client.CloseIdleConnections()
	for member, err := range client.Members.All(context.Background(), &justworks.ListMembersParams{Limit: justworks.Ptr(int32(100))}) {
		if err != nil {
			panic(err)
		}
		fmt.Println(member.ID)
	}
	// Output:
	// one
	// two
}
