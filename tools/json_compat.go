package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
)

// preserveStandardJSON prevents generator upgrades from making the SDK's JSON
// behavior depend on an application-wide oapi-codegen runtime codec. Reject
// unfamiliar runtime uses so new generator features cannot be silently changed.
func preserveStandardJSON(output string) (string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "generated.go", output, parser.ParseComments)
	if err != nil {
		return "", fmt.Errorf("parse generated models: %w", err)
	}
	jsonImports, runtimeImports := 0, 0
	for _, spec := range f.Imports {
		switch spec.Path.Value {
		case `"encoding/json"`:
			if spec.Name != nil {
				return "", fmt.Errorf("aliased encoding/json import in generated models")
			}
			jsonImports++
		case `"github.com/oapi-codegen/runtime"`:
			if spec.Name != nil {
				return "", fmt.Errorf("aliased runtime import in generated models")
			}
			runtimeImports++
		}
	}
	if jsonImports != 1 || runtimeImports != 1 {
		return "", fmt.Errorf("expected one encoding/json and one oapi runtime import, got %d and %d", jsonImports, runtimeImports)
	}
	known := make(map[*ast.Ident]bool)
	var selectors []*ast.SelectorExpr
	ast.Inspect(f, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		ident, ok := selector.X.(*ast.Ident)
		if ok && ident.Name == "runtime" && (selector.Sel.Name == "JSONMarshal" || selector.Sel.Name == "JSONUnmarshal") {
			known[ident] = true
			selectors = append(selectors, selector)
		}
		return true
	})
	if len(selectors) == 0 {
		return "", fmt.Errorf("no expected runtime JSON calls in generated models")
	}
	var unexpected string
	ast.Inspect(f, func(node ast.Node) bool {
		if ident, ok := node.(*ast.Ident); ok {
			if ident.Name == "runtime" && !known[ident] || ident.Name == "json" && ident.Obj != nil {
				unexpected = ident.Name
			}
		}
		return true
	})
	if unexpected != "" {
		return "", fmt.Errorf("unexpected or shadowed %s identifier in generated models", unexpected)
	}
	for _, selector := range selectors {
		selector.X.(*ast.Ident).Name = "json"
		switch selector.Sel.Name {
		case "JSONMarshal":
			selector.Sel.Name = "Marshal"
		case "JSONUnmarshal":
			selector.Sel.Name = "Unmarshal"
		}
	}
	var decls []ast.Decl
	for _, decl := range f.Decls {
		if group, ok := decl.(*ast.GenDecl); ok && group.Tok == token.IMPORT {
			var specs []ast.Spec
			for _, spec := range group.Specs {
				if spec.(*ast.ImportSpec).Path.Value != `"github.com/oapi-codegen/runtime"` {
					specs = append(specs, spec)
				}
			}
			group.Specs = specs
			if len(specs) == 0 {
				continue
			}
		}
		decls = append(decls, decl)
	}
	f.Decls = decls
	var result bytes.Buffer
	if err := format.Node(&result, fset, f); err != nil {
		return "", fmt.Errorf("format generated models: %w", err)
	}
	return result.String(), nil
}
