// internal/emit/cf530_test.go
package emit

import (
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/schema"
	"github.com/koorikla/compositionfactory/internal/schema/k8s"
	"sigs.k8s.io/yaml"
)

func cf530Blueprint(engine string) *blueprint.Blueprint {
	b := testBlueprint()
	b.Spec.Emit = &blueprint.Emit{Engine: engine}
	b.Spec.Resources[0].Envelope = map[string]blueprint.Field{
		"writeConnectionSecretToRef.name": {From: "composite.metadata.name"},
	}
	b.Spec.Resources[0].Annotations = map[string]blueprint.Field{
		"example.com/xr-name": {From: "composite.metadata.name"},
	}
	return b
}

func TestCF530_CompositeMetadataNameAllEngines(t *testing.T) {
	crds := envelopeTestCRDs(t)

	t.Run("go-templating", func(t *testing.T) {
		b := cf530Blueprint(blueprint.EngineGoTemplating)
		if err := b.Validate(); err != nil {
			t.Fatalf("Validate: %v", err)
		}
		got, err := Composition(b, crds)
		if err != nil {
			t.Fatalf("Composition: %v", err)
		}
		tmpl := extractTemplate(t, got)
		if !strings.Contains(tmpl, "writeConnectionSecretToRef:\n    name: {{ $xr | quote }}") {
			t.Fatalf("expected quoted $xr in writeConnectionSecretToRef.name, got:\n%s", tmpl)
		}
		if !strings.Contains(tmpl, `'example.com/xr-name': {{ $xr | quote }}`) {
			t.Fatalf("expected quoted $xr in annotation, got:\n%s", tmpl)
		}
		rendered, err := renderTemplateData(t, tmpl, map[string]any{
			"observed": map[string]any{
				"composite": map[string]any{
					"resource": map[string]any{
						"metadata": map[string]any{"name": "12345"},
						"spec":     map[string]any{"providerName": "aws-provider"},
					},
				},
			},
		})
		if err != nil {
			t.Fatalf("renderTemplateData: %v", err)
		}
		var doc map[string]any
		if err := yaml.Unmarshal([]byte(rendered), &doc); err != nil {
			t.Fatalf("yaml.Unmarshal: %v\n%s", err, rendered)
		}
		spec := doc["spec"].(map[string]any)
		ref := spec["writeConnectionSecretToRef"].(map[string]any)
		if s, ok := ref["name"].(string); !ok || s != "12345" {
			t.Fatalf("numeric XR name rendered as %T (%v), want string \"12345\"", ref["name"], ref["name"])
		}
	})

	t.Run("kcl", func(t *testing.T) {
		b := cf530Blueprint(blueprint.EngineKCL)
		if err := b.Validate(); err != nil {
			t.Fatalf("Validate: %v", err)
		}
		got, err := Composition(b, crds)
		if err != nil {
			t.Fatalf("Composition(kcl): %v", err)
		}
		s := string(got)
		if !strings.Contains(s, "writeConnectionSecretToRef = {") || !strings.Contains(s, "name = _xr") {
			t.Fatalf("expected KCL writeConnectionSecretToRef.name = _xr, got:\n%s", s)
		}
		if !strings.Contains(s, `"example.com/xr-name" = _xr`) {
			t.Fatalf("expected KCL annotation = _xr, got:\n%s", s)
		}
	})

	t.Run("python", func(t *testing.T) {
		b := cf530Blueprint(blueprint.EnginePython)
		if err := b.Validate(); err != nil {
			t.Fatalf("Validate: %v", err)
		}
		got, err := Composition(b, crds)
		if err != nil {
			t.Fatalf("Composition(python): %v", err)
		}
		s := string(got)
		if !strings.Contains(s, `"writeConnectionSecretToRef": _present({`) || !strings.Contains(s, `"name": xr_name,`) {
			t.Fatalf("expected Python writeConnectionSecretToRef.name = xr_name, got:\n%s", s)
		}
		if !strings.Contains(s, `"example.com/xr-name": xr_name`) {
			t.Fatalf("expected Python annotation = xr_name, got:\n%s", s)
		}
	})
}

func TestCF530_FieldsByteTargetLoopedAndTypeChecks(t *testing.T) {
	crds := envelopeTestCRDs(t)
	nativeCRDs, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}
	allCRDs := append(append([]schema.CRD{}, nativeCRDs...), crds...)

	t.Run("secret byte target and looped native metadata.name across engines", func(t *testing.T) {
		for _, engine := range []string{blueprint.EngineGoTemplating, blueprint.EngineKCL, blueprint.EnginePython} {
			t.Run(engine, func(t *testing.T) {
				b := testBlueprint()
				b.Spec.Emit = &blueprint.Emit{Engine: engine}
				b.Spec.XRD.Parameters["count"] = blueprint.Parameter{Type: "integer", Required: true}
				b.Spec.Resources = []blueprint.Resource{
					{
						Name:     "xr-secret",
						Kind:     "Secret",
						Provider: blueprint.NativeProvider,
						Fields: map[string]blueprint.Field{
							"data[xr]": {From: blueprint.CompositeMetadataNameRef},
						},
					},
					{
						Name:     "looped-cm",
						Kind:     "ConfigMap",
						Provider: blueprint.NativeProvider,
						ForEach:  "params.count",
						Fields: map[string]blueprint.Field{
							"metadata.name": {From: blueprint.CompositeMetadataNameRef},
						},
					},
				}
				if err := b.Validate(); err != nil {
					t.Fatalf("Validate: %v", err)
				}
				got, err := Composition(b, allCRDs)
				if err != nil {
					t.Fatalf("Composition(%s): %v", engine, err)
				}
				s := string(got)
				switch engine {
				case blueprint.EngineGoTemplating:
					if !strings.Contains(s, "xr: {{ $xr | b64enc | quote }}") {
						t.Errorf("go-templating missing b64enc Secret.data[xr]:\n%s", s)
					}
					if !strings.Contains(s, `name: {{ printf "%s-%d" $xr $i }}`) {
						t.Errorf("go-templating missing looped metadata.name:\n%s", s)
					}
				case blueprint.EngineKCL:
					if !strings.Contains(s, "xr = base64.encode(_xr)") {
						t.Errorf("kcl missing base64.encode(_xr):\n%s", s)
					}
					if !strings.Contains(s, `name = "${_xr}-${_i}"`) {
						t.Errorf("kcl missing looped metadata.name:\n%s", s)
					}
				case blueprint.EnginePython:
					if !strings.Contains(s, `"xr": _b64(xr_name)`) {
						t.Errorf("python missing _b64(xr_name):\n%s", s)
					}
					if !strings.Contains(s, `"name": f"{xr_name}-{_i}"`) {
						t.Errorf("python missing looped metadata.name:\n%s", s)
					}
				}
			})
		}
	})

	t.Run("rejects incompatible non-string targets in fields and envelope", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			fields   map[string]blueprint.Field
			envelope map[string]blueprint.Field
		}{
			{
				name:   "integer field",
				fields: map[string]blueprint.Field{"maxMessageSize": {From: blueprint.CompositeMetadataNameRef}},
			},
			{
				name:     "boolean envelope",
				envelope: map[string]blueprint.Field{"enableDriftDetection": {From: blueprint.CompositeMetadataNameRef}},
			},
			{
				name:     "integer envelope",
				envelope: map[string]blueprint.Field{"syncIntervalSeconds": {From: blueprint.CompositeMetadataNameRef}},
			},
			{
				name:     "number envelope",
				envelope: map[string]blueprint.Field{"syncJitterFactor": {From: blueprint.CompositeMetadataNameRef}},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				b := testBlueprint()
				if tc.fields != nil {
					b.Spec.Resources[0].Fields = tc.fields
				}
				if tc.envelope != nil {
					b.Spec.Resources[0].Envelope = tc.envelope
				}
				if _, err := Composition(b, crds); err == nil {
					t.Fatalf("expected type incompatibility error for %s, got nil", tc.name)
				}
			})
		}
	})

	t.Run("isFieldUnconditional treats composite.metadata.name as unconditional", func(t *testing.T) {
		b := testBlueprint()
		if !isFieldUnconditional(b, blueprint.Field{From: blueprint.CompositeMetadataNameRef}) {
			t.Fatal("expected isFieldUnconditional to return true for composite.metadata.name")
		}
	})
}
