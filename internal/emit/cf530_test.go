package emit

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/schema/k8s"
	"sigs.k8s.io/yaml"
)

func cf530EnvelopeBlueprint(engine string) *blueprint.Blueprint {
	b := testBlueprint()
	b.Spec.Emit = &blueprint.Emit{Engine: engine}
	b.Spec.Resources[0].Envelope = map[string]blueprint.Field{
		"writeConnectionSecretToRef.name": {From: "composite.metadata.name"},
	}
	return b
}

func TestCF530_EnvelopeXRNameWireAllEngines(t *testing.T) {
	crds := envelopeTestCRDs(t)

	t.Run("go-templating", func(t *testing.T) {
		b := cf530EnvelopeBlueprint(blueprint.EngineGoTemplating)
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
		rendered, err := renderTemplate(t, tmpl, map[string]any{"providerName": "aws-provider"})
		if err != nil {
			t.Fatalf("renderTemplate: %v", err)
		}
		var doc map[string]any
		if err := yaml.Unmarshal([]byte(rendered), &doc); err != nil {
			t.Fatalf("yaml.Unmarshal: %v\n%s", err, rendered)
		}
		spec := doc["spec"].(map[string]any)
		ref, ok := spec["writeConnectionSecretToRef"].(map[string]any)
		if !ok || ref["name"] != "my-xqueue" {
			t.Fatalf("writeConnectionSecretToRef = %v, want {name: my-xqueue}", spec["writeConnectionSecretToRef"])
		}

		// Numeric XR names must stay YAML strings.
		renderedNum, err := renderTemplateData(t, tmpl, map[string]any{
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
			t.Fatalf("renderTemplateData numeric: %v", err)
		}
		var numDoc map[string]any
		if err := yaml.Unmarshal([]byte(renderedNum), &numDoc); err != nil {
			t.Fatalf("yaml.Unmarshal numeric: %v\n%s", err, renderedNum)
		}
		numSpec := numDoc["spec"].(map[string]any)
		numRef := numSpec["writeConnectionSecretToRef"].(map[string]any)
		if s, ok := numRef["name"].(string); !ok || s != "12345" {
			t.Fatalf("numeric XR name rendered as %T (%v), want string \"12345\"", numRef["name"], numRef["name"])
		}
	})

	t.Run("kcl", func(t *testing.T) {
		b := cf530EnvelopeBlueprint(blueprint.EngineKCL)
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
	})

	t.Run("python", func(t *testing.T) {
		b := cf530EnvelopeBlueprint(blueprint.EnginePython)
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

		if pyBin, err := exec.LookPath("python3"); err == nil {
			var comp struct {
				Spec struct {
					Pipeline []struct {
						Input struct {
							Script string `json:"script"`
						} `json:"input"`
					} `json:"pipeline"`
				} `json:"spec"`
			}
			if err := yaml.Unmarshal(got, &comp); err != nil {
				t.Fatalf("unmarshal python composition: %v", err)
			}
			body := comp.Spec.Pipeline[0].Input.Script
			pyRunner := `
import sys, types

m = types.ModuleType("google.protobuf.json_format")
m.MessageToDict = lambda x: x
sys.modules["google.protobuf.json_format"] = m
m2 = types.ModuleType("crossplane.function.proto.v1")
m2.run_function_pb2 = types.ModuleType("run_function_pb2")
m2.run_function_pb2.RunFunctionRequest = object
m2.run_function_pb2.RunFunctionResponse = object
sys.modules["crossplane.function.proto.v1"] = m2
sys.modules["crossplane.function.proto.v1.run_function_pb2"] = m2.run_function_pb2

` + body + `

class MockRes:
    def __init__(self):
        self.resource = {}
    def update(self, d):
        self.resource.update(d)

class MockRsp:
    def __init__(self):
        self.desired = types.SimpleNamespace(resources={"main-queue": MockRes()})

req = types.SimpleNamespace(
    observed=types.SimpleNamespace(composite=types.SimpleNamespace(resource={"metadata": {"name": "my-xr"}, "spec": {"providerName": "aws"}}), resources={}),
    desired=types.SimpleNamespace(composite=types.SimpleNamespace(resource={}), resources={}),
    context={}
)
rsp = MockRsp()
compose(req, rsp)
spec = rsp.desired.resources["main-queue"].resource.get("spec", {})
if spec.get("writeConnectionSecretToRef") != {"name": "my-xr"}:
    print(f"FAIL: writeConnectionSecretToRef = {spec.get('writeConnectionSecretToRef')}")
    sys.exit(1)
`
			out, err := exec.Command(pyBin, "-c", pyRunner).CombinedOutput()
			if err != nil {
				t.Fatalf("python execution failed: %v\n%s", err, out)
			}
		}
	})
}

func TestCF530_EnvelopeXRNameTypeMismatchRejected(t *testing.T) {
	crds := envelopeTestCRDs(t)
	b := testBlueprint()
	b.Spec.Resources[0].Envelope = map[string]blueprint.Field{
		"enableDriftDetection": {From: "composite.metadata.name"},
	}
	if err := b.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	_, err := Composition(b, crds)
	if err == nil || !strings.Contains(err.Error(), "composite.metadata.name") {
		t.Fatalf("Composition error = %v, want type mismatch naming composite.metadata.name", err)
	}
}

func TestCF530_FieldsXRNameAllEngines(t *testing.T) {
	native, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}
	for _, eng := range blueprint.SupportedEngines {
		t.Run(eng, func(t *testing.T) {
			b := &blueprint.Blueprint{
				APIVersion: blueprint.APIVersion,
				Kind:       blueprint.Kind,
				Metadata:   blueprint.Metadata{Name: "test-cf530-fields"},
				Spec: blueprint.Spec{
					Emit: &blueprint.Emit{Engine: eng},
					XRD: blueprint.XRD{
						Group:      "platform.example.org",
						Version:    "v1alpha1",
						Kind:       "XApp",
						Plural:     "xapps",
						Scope:      "Namespaced",
						Parameters: map[string]blueprint.Parameter{},
					},
					Resources: []blueprint.Resource{
						{
							Name:     "cfg",
							Kind:     "ConfigMap",
							Provider: blueprint.NativeProvider,
							Fields: map[string]blueprint.Field{
								"metadata.name": {From: "composite.metadata.name"},
								"data[xr]":      {From: "composite.metadata.name"},
							},
						},
					},
				},
			}
			if err := b.Validate(); err != nil {
				t.Fatalf("Validate(%s): %v", eng, err)
			}
			got, err := Composition(b, native)
			if err != nil {
				t.Fatalf("Composition(%s): %v", eng, err)
			}
			if len(got) == 0 {
				t.Fatalf("empty Composition for %s", eng)
			}
		})
	}
}
