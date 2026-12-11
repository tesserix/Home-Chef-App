package apidocs

import (
	"encoding/json"
	"testing"
)

func TestDocumentCoversHTTPRoutesWithoutExposingInternalEndpoints(t *testing.T) {
	raw, err := Generate([]Route{{"GET", "/api/v1/chefs/:id", "handlers.GetChef"}, {"POST", "/api/v1/orders", "handlers.CreateOrder"}, {"POST", "/internal/users/upsert", "handlers.Upsert"}, {"GET", "/metrics", "metrics"}}, "https://api.homechef-dev.tesserix.app")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		OpenAPI string                                `json:"openapi"`
		Paths   map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.OpenAPI != "3.1.0" || len(doc.Paths) != 2 {
		t.Fatalf("unexpected document: %s", raw)
	}
	if _, ok := doc.Paths["/api/v1/chefs/{id}"]["get"]; !ok {
		t.Fatal("parameterized route missing")
	}
	if _, ok := doc.Paths["/api/v1/orders"]["post"]; !ok {
		t.Fatal("POST operation missing")
	}
	var op struct {
		Parameters []struct {
			Name     string
			In       string
			Required bool
		}
	}
	if err := json.Unmarshal(doc.Paths["/api/v1/chefs/{id}"]["get"], &op); err != nil {
		t.Fatal(err)
	}
	if len(op.Parameters) != 1 || op.Parameters[0].Name != "id" || op.Parameters[0].In != "path" || !op.Parameters[0].Required {
		t.Fatalf("invalid path parameter: %+v", op)
	}
}

func TestDocumentRejectsUnsafeServerURLsAndAmbiguousRoutes(t *testing.T) {
	for _, server := range []string{"http://example.com", "https://user:secret@example.com", "https://example.com/?token=x"} {
		if _, err := Generate(nil, server); err == nil {
			t.Errorf("accepted unsafe server %q", server)
		}
	}
	if _, err := Generate([]Route{{"GET", "/api/v1/chefs/:id", "a"}, {"GET", "/api/v1/chefs/:id", "b"}}, "https://example.com"); err == nil {
		t.Fatal("accepted ambiguous route")
	}
}
