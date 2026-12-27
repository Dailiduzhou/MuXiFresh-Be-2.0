package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"strconv"
	"strings"
	"testing"
)

func selectorName(expr ast.Expr) string {
	if s, ok := expr.(*ast.SelectorExpr); ok {
		return s.Sel.Name
	}
	return ""
}

func literalString(t *testing.T, expr ast.Expr) string {
	t.Helper()
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		t.Fatalf("expected string literal, got %T", expr)
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func registeredRoutes(t *testing.T, file string) map[string]bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	routes := map[string]bool{}
	ast.Inspect(f, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || selectorName(call.Fun) != "AddRoutes" {
			return true
		}
		prefix := ""
		for _, arg := range call.Args[1:] {
			if opt, ok := arg.(*ast.CallExpr); ok && selectorName(opt.Fun) == "WithPrefix" {
				prefix = literalString(t, opt.Args[0])
			}
		}
		list, ok := call.Args[0].(*ast.CompositeLit)
		if !ok {
			t.Fatal("expected literal route list")
		}
		for _, item := range list.Elts {
			var method, route string
			for _, field := range item.(*ast.CompositeLit).Elts {
				kv := field.(*ast.KeyValueExpr)
				switch kv.Key.(*ast.Ident).Name {
				case "Method":
					if _, ok := kv.Value.(*ast.BasicLit); ok {
						method = literalString(t, kv.Value)
					} else {
						method = strings.ToUpper(strings.TrimPrefix(selectorName(kv.Value), "Method"))
					}
				case "Path":
					route = literalString(t, kv.Value)
				}
			}
			if method == "" || route == "" {
				t.Fatal("missing method or path")
			}
			parts := strings.Split(path.Join("/", prefix, route), "/")
			for i, p := range parts {
				if name, ok := strings.CutPrefix(p, ":"); ok {
					parts[i] = "{" + name + "}"
				}
			}
			key := method + " " + strings.Join(parts, "/")
			if routes[key] {
				t.Fatal("duplicate route", key)
			}
			routes[key] = true
		}
		return false
	})
	if len(routes) == 0 {
		t.Fatal("no registered routes")
	}
	return routes
}

func TestSwaggerRoutes(t *testing.T) {
	for _, name := range []string{"form", "review", "task", "user"} {
		t.Run(name, func(t *testing.T) {
			dir := "../../app/" + name + "/cmd/api/"
			if name == "form" {
				dir = "../../app/form/api/"
			}
			routes := registeredRoutes(t, dir+"internal/handler/routes.go")
			data, err := os.ReadFile(dir + name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var doc struct {
				BasePath string                                `json:"basePath"`
				Paths    map[string]map[string]json.RawMessage `json:"paths"`
			}
			if err := json.Unmarshal(data, &doc); err != nil {
				t.Fatal(err)
			}
			for route, ops := range doc.Paths {
				for verb := range ops {
					switch verb {
					case "parameters", "$ref", "summary", "description", "servers":
						continue
					}
					if strings.HasPrefix(verb, "x-") {
						continue
					}
					key := strings.ToUpper(verb) + " " + path.Join("/", doc.BasePath, route)
					if !routes[key] {
						t.Errorf("obsolete Swagger operation %s", key)
					}
					delete(routes, key)
				}
			}
			for key := range routes {
				t.Errorf("missing Swagger operation %s", key)
			}
		})
	}
}
