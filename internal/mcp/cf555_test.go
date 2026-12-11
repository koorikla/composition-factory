package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestCF555_ParamInputSchemaDocumentsProperties(t *testing.T) {
	s := newStack(t)
	res, err := s.session.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, name := range []string{"add_parameter", "update_parameter"} {
		var found *mcp.Tool
		for _, tl := range res.Tools {
			if tl.Name == name {
				found = tl
				break
			}
		}
		if found == nil {
			t.Fatalf("missing tool %s", name)
		}
		raw, err := json.Marshal(found.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		props := m["properties"].(map[string]any)
		paramProp := props["parameter"].(map[string]any)
		desc, _ := paramProp["description"].(string)
		if !strings.Contains(desc, "properties") {
			t.Fatalf("%s InputSchema.properties.parameter.description omits properties: %q", name, desc)
		}
	}
}
