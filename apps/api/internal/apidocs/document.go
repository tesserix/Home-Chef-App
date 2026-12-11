// Package apidocs builds a route-derived OpenAPI reference without database access.
package apidocs

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

type Route struct{ Method, Path, Handler string }

// Generate documents the registered public HTTP surface. Handler-specific JSON
// schemas are deliberately not inferred from Go types: validation, permissions
// and response envelopes belong to the handlers and may differ from model types.
func Generate(routes []Route, server string) ([]byte, error) {
	u, err := url.Parse(server)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("OpenAPI server must be an HTTPS origin without credentials or query parameters")
	}
	paths := map[string]map[string]any{}
	for _, route := range routes {
		if strings.HasPrefix(route.Path, "/internal/") || route.Path == "/metrics" {
			continue
		}
		method := strings.ToLower(route.Method)
		if !strings.Contains(" get put post delete options head patch trace ", " "+method+" ") {
			continue // CONNECT is a tunnel, not an OpenAPI operation.
		}
		segments := strings.Split(route.Path, "/")
		parameters := []any{}
		for i, segment := range segments {
			if strings.HasPrefix(segment, ":") || strings.HasPrefix(segment, "*") {
				name := segment[1:]
				segments[i] = "{" + name + "}"
				parameters = append(parameters, map[string]any{"name": name, "in": "path", "required": true, "schema": map[string]string{"type": "string"}})
			}
		}
		path := strings.Join(segments, "/")
		if paths[path] == nil {
			paths[path] = map[string]any{}
		}
		if paths[path][method] != nil {
			return nil, fmt.Errorf("duplicate operation %s %s", route.Method, path)
		}
		tag := "platform"
		if len(segments) > 3 && segments[1] == "api" {
			tag = segments[3]
		}
		paths[path][method] = map[string]any{
			"summary":     route.Method + " " + route.Path,
			"operationId": method + "_" + strings.NewReplacer("/", "_", "{", "", "}", "", "-", "_").Replace(strings.TrimPrefix(path, "/")),
			"tags":        []string{tag}, "parameters": parameters,
			"description": "Registered handler: " + route.Handler + ". Application authentication, role and resource ownership checks still apply. Request and response schemas are not yet modeled in this route reference.",
			"responses":   map[string]any{"default": map[string]string{"description": "Handler-defined response; authentication and validation errors use the API error response."}},
		}
	}
	doc := map[string]any{
		"openapi":    "3.1.0",
		"info":       map[string]string{"title": "HomeChef development API", "version": "1.0.0", "description": "Route reference generated from the running router configuration. This documentation and its OpenAPI JSON require Google authentication restricted to the two configured documentation users. Ordinary application login accepts verified Google users; application authentication, roles and ownership checks protect API operations. This reference covers methods, paths and path parameters; it is not a complete request/response schema contract."},
		"servers":    []any{map[string]string{"url": strings.TrimRight(server, "/")}},
		"paths":      paths,
		"security":   []any{map[string]any{"applicationSession": []string{}}},
		"components": map[string]any{"securitySchemes": map[string]any{"applicationSession": map[string]string{"type": "apiKey", "in": "cookie", "name": "hc_dev_admin_session", "description": "Use Enable API requests to establish the application session in this browser. Do not paste Google tokens into the API. Documentation access alone does not authorize business operations."}}},
	}
	return json.MarshalIndent(doc, "", "  ")
}
