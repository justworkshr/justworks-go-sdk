package main

import "fmt"

// preserveV1GoAPI changes only the generator's in-memory view. The published
// contract stays byte-for-byte intact; existing SDK names and scalar/date/null
// representations remain source compatible when upstream annotations change.
func preserveV1GoAPI(document map[string]any) {
	schemas := document["components"].(map[string]any)["schemas"].(map[string]any)
	property := func(schema, name string) map[string]any {
		model, ok := schemas[schema].(map[string]any)
		if !ok {
			panic("missing compatibility schema: " + schema)
		}
		properties, _ := model["properties"].(map[string]any)
		field, ok := properties[name].(map[string]any)
		if !ok {
			panic(fmt.Sprintf("missing compatibility property: %s.%s", schema, name))
		}
		return field
	}
	for _, field := range []struct{ schema, property, name string }{
		{"CompanyDataUS", "structure", "LegalEntityStructure"},
		{"MemberTaxIDUS", "ssn", "SSN"},
		{"PayDataUS", "flsa_status", "FLSAStatus"},
		{"Paystub", "paystub_id", "ID"},
		{"PaystubListItem", "paystub_id", "ID"},
	} {
		property(field.schema, field.property)["x-go-name"] = field.name
	}
	for _, field := range []struct{ schema, property, goType string }{
		{"Payroll", "debit_date", "string"}, {"Payroll", "pay_date", "string"},
		{"Paystub", "pay_date", "string"}, {"Paystub", "pay_period_start", "string"}, {"Paystub", "pay_period_end", "string"},
		{"PaystubListItem", "pay_date", "string"}, {"PaystubListItem", "pay_period_start", "string"}, {"PaystubListItem", "pay_period_end", "string"},
		{"DiscountAmountTiers", "consumable_current_counts", "int"}, {"DiscountAmountTiers", "consumable_initial_counts", "int"},
	} {
		property(field.schema, field.property)["x-go-type"] = field.goType
	}
	for _, field := range []struct{ schema, property string }{
		{"Discount", "end_date"}, {"Subscription", "end_date"}, {"TimeOffRequest", "private_review_note"},
	} {
		property(field.schema, field.property)["nullable"] = true
	}
	paths := document["paths"].(map[string]any)
	for _, path := range []string{"/v1/payrolls", "/v1/time-off/requests"} {
		operation := paths[path].(map[string]any)["get"].(map[string]any)
		for _, raw := range operation["parameters"].([]any) {
			parameter := raw.(map[string]any)
			if parameter["name"] == "start_date" || parameter["name"] == "end_date" {
				parameter["schema"].(map[string]any)["x-go-type"] = "string"
			}
		}
	}
}
