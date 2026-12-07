package emit

import (
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
)

func cf518LoopedRawBlueprint(rawName string) *blueprint.Blueprint {
	return &blueprint.Blueprint{
		APIVersion: "factory.crossplane.io/v1alpha1",
		Kind:       "Blueprint",
		Metadata:   blueprint.Metadata{Name: "test-cf518"},
		Spec: blueprint.Spec{
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Version: "v1alpha1",
				Kind:    "XApp",
				Plural:  "xapps",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"count": {Type: "integer", Required: true},
					"id":    {Type: "string"},
				},
			},
			Resources: []blueprint.Resource{
				{
					Name:     "assets",
					Kind:     "ConfigMap",
					Provider: blueprint.NativeProvider,
					ForEach:  "params.count",
					Fields: map[string]blueprint.Field{
						"metadata.name": {Raw: rawName},
						"data[key]":     {Value: "val"},
					},
				},
			},
		},
	}
}

func TestCF518_LoopedRawMetadataNameWithLoopIndex(t *testing.T) {
	bp := cf518LoopedRawBlueprint(`{{ printf "%s-assets-%d" $xr $i }}`)
	if err := bp.Validate(); err != nil {
		t.Fatalf("bp.Validate: %v", err)
	}
	out, err := Composition(bp, nativeTestCRDs(t))
	if err != nil {
		t.Fatalf("Composition: %v", err)
	}
	comp := string(out)

	wantLine := `  name: {{ printf "%s-assets-%d" $xr $i }}`
	badLine := `  name: {{ printf "%s-assets-%d" $xr $i }}-{{ $i }}`
	if strings.Contains(comp, badLine) {
		t.Fatalf("emitted Composition appended duplicate -{{ $i }}:\n%s", comp)
	}
	if !strings.Contains(comp, wantLine) {
		t.Fatalf("expected %q in emitted Composition, got:\n%s", wantLine, comp)
	}

	rendered, err := renderTemplate(t, extractTemplate(t, out), map[string]any{"count": 2})
	if err != nil {
		t.Fatalf("renderTemplate: %v", err)
	}
	docs := renderedDocs(t, rendered)
	if len(docs) != 2 {
		t.Fatalf("rendered %d docs, want 2:\n%s", len(docs), rendered)
	}
	for i, want := range []string{"my-xqueue-assets-0", "my-xqueue-assets-1"} {
		meta, _ := docs[i]["metadata"].(map[string]any)
		got, _ := meta["name"].(string)
		if got != want {
			t.Errorf("doc[%d] metadata.name = %q, want %q", i, got, want)
		}
	}
}

func TestCF518_LoopedRawMetadataNameVariants(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		wantName string
	}{
		{
			name:     "printf with $i",
			raw:      `{{ printf "%s-assets-%d" $xr $i }}`,
			wantName: `{{ printf "%s-assets-%d" $xr $i }}`,
		},
		{
			name:     "trimmed delimiters with $i",
			raw:      `{{- printf "%s-assets-%d" $xr $i -}}`,
			wantName: `{{- printf "%s-assets-%d" $xr $i -}}`,
		},
		{
			name:     "inline $i action",
			raw:      `{{ $xr }}-assets-{{ $i }}`,
			wantName: `{{ $xr }}-assets-{{ $i }}`,
		},
		{
			name:     "bare expression with $i",
			raw:      `printf "%s-assets-%d" $xr $i`,
			wantName: `{{ printf "%s-assets-%d" $xr $i }}`,
		},
		{
			name:     "template expression without $i",
			raw:      `{{ printf "%s-assets" $xr }}`,
			wantName: `{{ printf "%s-assets" $xr }}-{{ $i }}`,
		},
		{
			name:     "prefix collision $id does not count as $i",
			raw:      `{{ $xr }}-{{ $spec.id }}`,
			wantName: `{{ $xr }}-{{ $spec.id }}-{{ $i }}`,
		},
		{
			name:     "prefix collision $item variable does not count as $i",
			raw:      `{{ $xr }}-{{ $item }}`,
			wantName: `{{ $xr }}-{{ $item }}-{{ $i }}`,
		},
		{
			name:     "literal $i outside template delimiters still appends index",
			raw:      `{{ $xr }}-$i`,
			wantName: `{{ $xr }}-$i-{{ $i }}`,
		},
		{
			name:     "plain string without delimiters wraps in printf",
			raw:      `static-assets`,
			wantName: `{{ printf "%s-%d" "static-assets" $i }}`,
		},
	}

	crds := nativeTestCRDs(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bp := cf518LoopedRawBlueprint(tc.raw)
			out, err := Composition(bp, crds)
			if err != nil {
				t.Fatalf("Composition: %v", err)
			}
			comp := string(out)
			wantLine := "  name: " + tc.wantName + "\n"
			if !strings.Contains(comp, wantLine) {
				t.Fatalf("expected line %q in emitted Composition, got:\n%s", strings.TrimSpace(wantLine), comp)
			}
		})
	}
}
