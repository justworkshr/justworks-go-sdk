// Deterministically generate from the pinned public contract, never a remote URL.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/oapi-codegen/oapi-codegen/v2/pkg/codegen"
	"go.yaml.in/yaml/v3"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func read(path string) []byte { b, e := os.ReadFile(path); must(e); return b }
func write(path string, b []byte) {
	formatted, e := format.Source(b)
	if e != nil {
		panic(fmt.Sprintf("%s: %s\n%s", path, e, b))
	}
	must(os.WriteFile(path, formatted, 0644))
}

func main() {
	root, e := filepath.Abs("..")
	must(e)
	raw := read(filepath.Join(root, "openapi/public-api.yaml"))
	var manifest struct {
		SHA256, Version, Generator string
		Operations                 int
	}
	must(json.Unmarshal(read(filepath.Join(root, "openapi/source.json")), &manifest))
	if manifest.Generator != "github.com/oapi-codegen/oapi-codegen/v2@"+generatorVersion() {
		panic("Pinned generator identity differs from locked tools; update provenance")
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != manifest.SHA256 {
		panic("Pinned spec checksum changed")
	}
	// OpenAPI permits additional fields when additionalProperties is omitted.
	// Make that default explicit for the model generator, without modifying source.
	var document map[string]any
	must(yaml.Unmarshal(raw, &document))
	preserveV1GoAPI(document)
	var visit func(any, bool)
	visit = func(node any, implicitAdditionalProperties bool) {
		switch n := node.(type) {
		case map[string]any:
			if allowed, ok := n["additionalProperties"].(bool); ok && allowed {
				n["additionalProperties"] = map[string]any{"x-go-type": "json.RawMessage"}
			}
			if _, explicit := n["x-go-type"]; n["format"] == "date" && !explicit {
				n["x-go-type"] = "Date"
			}
			if _, ok := n["properties"]; ok && implicitAdditionalProperties {
				if _, explicit := n["additionalProperties"]; !explicit {
					n["additionalProperties"] = map[string]any{"x-go-type": "json.RawMessage"}
				}
			}
			for key, child := range n {
				// An allOf extension inherits the referenced object's unknown-field
				// map. Adding a second map to its inline fragment makes oapi-codegen
				// unable to merge otherwise compatible object schemas.
				if key == "allOf" {
					parts, _ := child.([]any)
					hasObjectRef := false
					for _, part := range parts {
						fragment, _ := part.(map[string]any)
						ref, _ := fragment["$ref"].(string)
						if strings.HasPrefix(ref, "#/components/schemas/") {
							components := document["components"].(map[string]any)["schemas"].(map[string]any)
							base, _ := components[strings.TrimPrefix(ref, "#/components/schemas/")].(map[string]any)
							_, hasProperties := base["properties"]
							hasObjectRef = hasObjectRef || hasProperties
						}
					}
					if hasObjectRef && len(parts) > 1 {
						for _, part := range parts {
							visit(part, false)
						}
						continue
					}
				}
				visit(child, true)
			}
		case []any:
			for _, child := range n {
				visit(child, true)
			}
		}
	}
	visit(document, true)
	normalized, e := yaml.Marshal(document)
	must(e)
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = false
	spec, e := loader.LoadFromData(normalized)
	must(e)
	var opts codegen.Configuration
	must(yaml.Unmarshal(read(filepath.Join(root, "openapi/generator.yaml")), &opts))
	must(opts.Validate())
	output, e := codegen.Generate(spec, opts)
	must(e)
	// OAuth model formatting must not casually print secrets. Serialization stays explicit.
	for _, name := range []string{"OAuthTokenRequest", "OAuthTokenResponse", "RevokeOAuthTokenRequest"} {
		output += fmt.Sprintf("\nfunc (%s) String() string { return %q }\nfunc (%s) GoString() string { return %q }\n", name, name+"{redacted}", name, name+"{redacted}")
	}
	output = generatorHeader(output)
	write(filepath.Join(root, "models.gen.go"), []byte(output))
	// Receiving models use an event-only generator input. Prefix every schema to
	// avoid borrowing REST nullability or exposing hidden administration routes.
	var eventSnapshot map[string]any
	must(json.Unmarshal(read(filepath.Join(root, "openapi/webhooks.json")), &eventSnapshot))
	eventSchemas := eventSnapshot["components"].(map[string]any)["schemas"].(map[string]any)
	var prefixRefs func(any)
	prefixRefs = func(node any) {
		switch n := node.(type) {
		case map[string]any:
			if names, ok := n["x-enum-varnames"].([]any); ok {
				for i, name := range names {
					names[i] = "Event" + name.(string)
				}
			}
			if ref, ok := n["$ref"].(string); ok {
				n["$ref"] = strings.Replace(ref, "#/components/schemas/", "#/components/schemas/Event", 1)
			}
			for _, v := range n {
				prefixRefs(v)
			}
		case []any:
			for _, v := range n {
				prefixRefs(v)
			}
		}
	}
	prefixed := map[string]any{}
	for name, schema := range eventSchemas {
		prefixRefs(schema)
		prefixed["Event"+name] = schema
	}
	eventDoc := map[string]any{"openapi": "3.0.3", "info": map[string]any{"title": "Webhook receiving events", "version": "1"}, "paths": map[string]any{}, "components": map[string]any{"schemas": prefixed}}
	visit(eventDoc, true)
	eventRaw, e := json.Marshal(eventDoc)
	must(e)
	eventSpec, e := loader.LoadFromData(eventRaw)
	must(e)
	eventOutput, e := codegen.Generate(eventSpec, opts)
	must(e)
	eventNames := make([]string, 0, len(prefixed))
	for name := range prefixed {
		eventNames = append(eventNames, name)
	}
	sort.Strings(eventNames)
	for _, name := range eventNames {
		if prefixed[name].(map[string]any)["type"] != "object" {
			continue
		}
		eventOutput += fmt.Sprintf("\nfunc (%s) String() string { return %q }\nfunc (%s) GoString() string { return %q }\n", name, name+"{redacted}", name, name+"{redacted}")
	}
	write(filepath.Join(root, "webhook_models.gen.go"), []byte(generatorHeader(eventOutput)))
	spec, e = loader.LoadFromData(normalized)
	must(e)
	var names map[string]string
	must(json.Unmarshal(read(filepath.Join(root, "openapi/names.json")), &names))
	var facade, registry bytes.Buffer
	facade.WriteString("// Code generated by tools/main.go; DO NOT EDIT.\npackage justworks\nimport (\"context\"; \"iter\")\n")
	fmt.Fprintf(&registry, "// Code generated by tools/main.go; DO NOT EDIT.\npackage justworks\nconst APIVersion = %q\nconst SpecSHA256 = %q\n// Operation describes an operation in the pinned public API contract.\ntype Operation struct {ID, Method, Path, SDKName string; Authenticated bool; SuccessStatuses []int}\nvar operations = []Operation{\n", manifest.Version, manifest.SHA256)
	groups := map[string]bool{}
	ids := map[string]bool{}
	paths := spec.Paths.Map()
	keys := make([]string, 0, len(paths))
	for p := range paths {
		keys = append(keys, p)
	}
	sort.Strings(keys)
	for _, path := range keys {
		item := paths[path]
		methods := item.Operations()
		methodKeys := make([]string, 0, len(methods))
		for m := range methods {
			methodKeys = append(methodKeys, m)
		}
		sort.Strings(methodKeys)
		for _, method := range methodKeys {
			op := methods[method]
			id := op.OperationID
			sdk, ok := names[id]
			if !ok {
				panic("Missing SDK name: " + id)
			}
			ids[id] = true
			split := strings.Split(sdk, ".")
			group := codegen.ToCamelCase(split[0])
			methodName := codegen.ToCamelCaseWithInitialisms(split[1])
			if group == "Oauth" {
				group = "OAuth"
			}
			if !groups[group] {
				fmt.Fprintf(&facade, "// %sService provides the public %s operations.\ntype %sService struct { client *Client }\n", group, group, group)
				groups[group] = true
			}
			opName := codegen.SchemaNameToTypeName(id)
			parameters := "ctx context.Context"
			args := "ctx"
			requestPath := fmt.Sprintf("%q", path)
			hasQuery := false
			for _, param := range op.Parameters {
				p := param.Value
				if p.In == "path" {
					v := codegen.ToCamelCaseWithInitialisms(p.Name)
					v = strings.ToLower(v[:1]) + v[1:]
					parameters += ", " + v + " string"
					args += ", " + v
					requestPath = "replacePath(" + requestPath + ", " + fmt.Sprintf("%q", p.Name) + ", " + v + ")"
				}
				if p.In == "query" {
					hasQuery = true
				}
			}
			query := "nil"
			if hasQuery {
				parameters += ", params *" + opName + "Params"
				args += ", params"
				query = "params"
			}
			body := "nil"
			if op.RequestBody != nil {
				content := op.RequestBody.Value.Content
				media := content.Get("application/json")
				if media == nil {
					media = content.Get("application/x-www-form-urlencoded")
				}
				if media == nil {
					panic("Unsupported request media")
				}
				bodyType := schemaType(media.Schema)
				if !op.RequestBody.Value.Required {
					bodyType = "*" + bodyType
				}
				parameters += ", body " + bodyType
				args += ", body"
				body = "body"
			}
			result := "struct{}"
			binary := false
			statuses := []int{}
			for status, response := range op.Responses.Map() {
				if strings.HasPrefix(status, "2") {
					var code int
					_, e = fmt.Sscan(status, &code)
					must(e)
					statuses = append(statuses, code)
					for media, content := range response.Value.Content {
						if media == "application/json" {
							result = schemaType(content.Schema)
						} else {
							result = "[]byte"
							binary = true
						}
					}
				}
			}
			sort.Ints(statuses)
			authenticated := len(spec.Security) > 0
			if op.Security != nil {
				authenticated = len(*op.Security) > 0
			}
			form := op.RequestBody != nil && op.RequestBody.Value.Content.Get("application/x-www-form-urlencoded") != nil
			fmt.Fprintf(&registry, "{ID:%q, Method:%q, Path:%q, SDKName:%q, Authenticated:%t, SuccessStatuses:%#v},\n", id, method, path, sdk, authenticated, statuses)
			fmt.Fprintf(&facade, "// %s calls %s (%s %s).\nfunc (s *%sService) %s(%s) (*Response[%s], error) {\n", methodName, strings.TrimSuffix(op.Summary, "."), method, path, group, methodName, parameters, result)
			if hasQuery {
				facade.WriteString("query, err := queryValues(params); if err != nil { return nil, err }; ")
				query = "query"
			}
			if form {
				facade.WriteString("encoded, err := formValues(body); if err != nil { return nil, err }; ")
				body = "encoded"
			}
			fmt.Fprintf(&facade, "return call[%s](ctx,s.client,%q,%s,%s,%s,%t,%t,%#v) }\n", result, method, requestPath, query, body, authenticated, binary, statuses)
			if hasQuery {
				_, cursor := findParam(op, "cursor")
				if cursor {
					response := successSchema(op)
					itemSchema := response.Value.Properties["items"].Value.Items
					itemType := schemaType(itemSchema)
					iterName := "Iter" + methodName
					if methodName == "List" {
						iterName = "All"
					}
					fmt.Fprintf(&facade, "// %s lazily fetches pages and stops when the consumer stops.\nfunc (s *%sService) %s(%s) iter.Seq2[%s,error] { return func(yield func(%s,error)bool) {\n var zero %s; copyParams := %sParams{}; if params!=nil {copyParams=*params}; pageParams:=&copyParams; seen:=map[string]bool{}; if pageParams.Cursor!=nil {seen[*pageParams.Cursor]=true};\n for {page,err:=s.%s(%s); if err!=nil {yield(zero,err);return}; for _,item:=range page.Data.Items {if err:=ctx.Err();err!=nil {yield(zero,err);return}; if !yield(item,nil){return}}; next:=page.Data.NextCursor; if next==nil || *next==\"\" {return}; if seen[*next] {yield(zero,&ResponseError{Message:\"API returned a repeated pagination cursor\"});return}; seen[*next]=true; pageParams.Cursor=next } } }\n", iterName, group, iterName, parameters, itemType, itemType, itemType, opName, methodName, strings.ReplaceAll(args, ", params", ", pageParams"))
				}
			}
		}
	}
	if len(ids) != manifest.Operations || len(ids) != len(names) {
		panic("Operation coverage mismatch")
	}

	registry.WriteString("}\n// Operations returns a copy of the pinned public inventory.\nfunc Operations() []Operation {out:=append([]Operation(nil), operations...); for i:=range out {out[i].SuccessStatuses=append([]int(nil),out[i].SuccessStatuses...)};return out}\n")
	write(filepath.Join(root, "resources.gen.go"), facade.Bytes())
	write(filepath.Join(root, "operations.gen.go"), registry.Bytes())
	generateFixtures(root, spec, names)
	fmt.Printf("Generated %d public operations from OpenAPI %s\n", len(ids), manifest.Version)
}
func schemaType(s *openapi3.SchemaRef) string {
	if s.Ref != "" {
		return codegen.SchemaNameToTypeName(strings.TrimPrefix(s.Ref, "#/components/schemas/"))
	}
	if s.Value.Type.Is("array") {
		return "[]" + schemaType(s.Value.Items)
	}
	panic("Unsupported anonymous schema")
}
func findParam(op *openapi3.Operation, name string) (*openapi3.Parameter, bool) {
	for _, p := range op.Parameters {
		if p.Value.Name == name {
			return p.Value, true
		}
	}
	return nil, false
}
func successSchema(op *openapi3.Operation) *openapi3.SchemaRef {
	for status, r := range op.Responses.Map() {
		if strings.HasPrefix(status, "2") {
			if m := r.Value.Content.Get("application/json"); m != nil {
				return m.Schema
			}
		}
	}
	panic("No successful JSON schema")
}

// Fixture values are fabricated from schema types, never copied from live data.
func sample(s *openapi3.SchemaRef, depth int) any {
	if s == nil || s.Value == nil || depth > 15 {
		return nil
	}
	v := s.Value
	if len(v.Enum) > 0 {
		return v.Enum[0]
	}
	if len(v.AllOf) > 0 {
		out := map[string]any{}
		var scalar any
		for _, part := range v.AllOf {
			value := sample(part, depth+1)
			if m, ok := value.(map[string]any); ok {
				for k, x := range m {
					out[k] = x
				}
			} else if scalar == nil {
				scalar = value
			}
		}
		if scalar != nil {
			return scalar
		}
		// Required fields declared by an allOf extension may live in its
		// referenced base, rather than in that extension's own properties.
		for _, part := range v.AllOf {
			for _, name := range part.Value.Required {
				if _, exists := out[name]; exists {
					continue
				}
				if property := composedProperty(v, name); property != nil {
					out[name] = sample(property, depth+1)
				}
			}
		}
		return out
	}
	if len(v.OneOf) > 0 {
		return sample(v.OneOf[0], depth+1)
	}
	if len(v.AnyOf) > 0 {
		return sample(v.AnyOf[0], depth+1)
	}
	switch {
	case v.Type.Is("object") || len(v.Properties) > 0:
		out := map[string]any{}
		for _, k := range v.Required {
			if p, ok := v.Properties[k]; ok {
				out[k] = sample(p, depth+1)
			}
		}
		return out
	case v.Type.Is("array"):
		if depth > 5 {
			return []any{}
		}
		return []any{sample(v.Items, depth+1)}
	case v.Type.Is("boolean"):
		return false
	case v.Type.Is("integer"), v.Type.Is("number"):
		if v.Min != nil {
			return *v.Min
		}
		return 1
	default:
		switch v.Format {
		case "date":
			return "2026-11-01"
		case "date-time":
			return "2026-11-01T00:00:00Z"
		case "uuid":
			return "00000000-0000-4000-8000-000000000001"
		}
		return "fixture"
	}
}

func composedProperty(schema *openapi3.Schema, name string) *openapi3.SchemaRef {
	if property := schema.Properties[name]; property != nil {
		return property
	}
	for _, part := range schema.AllOf {
		if property := composedProperty(part.Value, name); property != nil {
			return property
		}
	}
	return nil
}
func generateFixtures(root string, spec *openapi3.T, names map[string]string) {
	cases := []map[string]any{}
	paths := spec.Paths.Map()
	keys := []string{}
	for k := range paths {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, path := range keys {
		methods := paths[path].Operations()
		ms := []string{}
		for m := range methods {
			ms = append(ms, m)
		}
		sort.Strings(ms)
		for _, method := range ms {
			op := methods[method]
			sdk := strings.Split(names[op.OperationID], ".")
			group := codegen.ToCamelCase(sdk[0])
			if group == "Oauth" {
				group = "OAuth"
			}
			c := map[string]any{"ID": op.OperationID, "Service": group, "MethodName": codegen.ToCamelCaseWithInitialisms(sdk[1]), "Method": method, "Path": path}
			query := map[string]any{}
			pathNames := []string{}
			for _, p := range op.Parameters {
				if p.Value.In == "path" {
					pathNames = append(pathNames, p.Value.Name)
				}
				if p.Value.In == "query" {
					query[p.Value.Name] = sample(p.Value.Schema, 0)
				}
			}
			c["PathNames"] = pathNames
			if len(query) > 0 {
				c["Query"] = query
			}
			if op.RequestBody != nil {
				for _, kind := range []string{"application/json", "application/x-www-form-urlencoded"} {
					if media := op.RequestBody.Value.Content.Get(kind); media != nil {
						c["Body"] = sample(media.Schema, 0)
						c["ContentType"] = kind
						break
					}
				}
			}
			statuses := []string{}
			for status := range op.Responses.Map() {
				if strings.HasPrefix(status, "2") {
					statuses = append(statuses, status)
				}
			}
			sort.Strings(statuses)
			status := statuses[0]
			var n int
			fmt.Sscan(status, &n)
			c["Status"] = n
			for kind, media := range op.Responses.Value(status).Value.Content {
				if kind == "application/json" {
					c["Response"] = sample(media.Schema, 0)
				} else {
					c["Binary"] = true
				}
			}
			cases = append(cases, c)
		}
	}
	raw, e := json.MarshalIndent(cases, "", "  ")
	must(e)
	must(os.MkdirAll(filepath.Join(root, "testdata"), 0755))
	must(os.WriteFile(filepath.Join(root, "testdata/operations.json"), append(raw, '\n'), 0644))
}

func generatorVersion() string {
	version := "unknown"
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == "github.com/oapi-codegen/oapi-codegen/v2" {
				version = dep.Version
			}
		}
	}
	return version
}
func generatorHeader(output string) string {
	return strings.ReplaceAll(output, "Code generated by github.com/justworkshr/justworks-go-sdk/tools version (devel) DO NOT EDIT.", "Code generated by oapi-codegen "+generatorVersion()+" via tools/main.go; DO NOT EDIT.")
}
