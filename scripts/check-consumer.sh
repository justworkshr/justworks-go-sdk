#!/bin/sh
set -eu
task_source=$(pwd)
task_consumer=$(mktemp -d)
trap 'rm -rf "$task_consumer"' EXIT
cd "$task_consumer"
go mod init example.com/justworks-consumer
go mod edit -replace "github.com/justworks-petri/justworks-go-sdk=$task_source"
cat > main.go <<'GO'
package main
import("context";"encoding/json";"fmt";"net/http";"net/http/httptest";jw "github.com/justworks-petri/justworks-go-sdk")
func main(){s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){if r.Header.Get("X-API-Key")!="fixture-key"{panic("missing auth")};json.NewEncoder(w).Encode(map[string]any{"display_name":"Synthetic Company"})}));defer s.Close();c,e:=jw.New(jw.Config{BaseURL:s.URL,APIKey:"fixture-key"});if e!=nil{panic(e)};defer c.CloseIdleConnections();company,e:=c.Company.Get(context.Background());if e!=nil||company.Data.DisplayName!="Synthetic Company"{panic("consumer call failed")};fmt.Println("Clean consumer verified",jw.Version,jw.APIVersion)}
GO
go mod tidy
go run .
