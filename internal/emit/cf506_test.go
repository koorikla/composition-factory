package emit

import (
	"bytes"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/adopt"
	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/schema"
)

func TestCF506NonZeroArrayMapFields(t *testing.T) {
	crds := testCRDsWithNative(t)

	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "two-containers"},
		Spec: blueprint.Spec{
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Kind:    "XApp",
				Plural:  "xapps",
				Version: "v1alpha1",
				Scope:   "Namespaced",
			},
			Resources: []blueprint.Resource{
				{
					Name:     "deployment",
					Kind:     "Deployment",
					Provider: "k8s",
					Fields: map[string]blueprint.Field{
						"spec.selector.matchLabels[app]":                                {Value: "app"},
						"spec.template.metadata.labels[app]":                            {Value: "app"},
						"spec.template.spec.containers[0].name":                         {Value: "main"},
						"spec.template.spec.containers[0].image":                        {Value: "nginx:1.27"},
						"spec.template.spec.containers[1].name":                         {Value: "sidecar"},
						"spec.template.spec.containers[1].image":                        {Value: "busybox:1.36"},
						"spec.template.spec.containers[1].resources.requests[cpu]":      {Value: "50m"},
						"spec.template.spec.initContainers[0].name":                     {Value: "init-a"},
						"spec.template.spec.initContainers[0].image":                    {Value: "busybox:1.36"},
						"spec.template.spec.initContainers[1].name":                     {Value: "init-b"},
						"spec.template.spec.initContainers[1].image":                    {Value: "busybox:1.36"},
						"spec.template.spec.initContainers[1].resources.limits[memory]": {Value: "64Mi"},
					},
				},
			},
		},
	}

	compBytes, err := Composition(bp, crds)
	if err != nil {
		t.Fatalf("Composition failed on valid non-zero array map fields: %v", err)
	}
	if !strings.Contains(string(compBytes), "cpu: '50m'") {
		t.Errorf("emitted Composition missing containers[1].resources.requests[cpu]:\n%s", compBytes)
	}
	if !strings.Contains(string(compBytes), "memory: '64Mi'") {
		t.Errorf("emitted Composition missing initContainers[1].resources.limits[memory]:\n%s", compBytes)
	}

	xrdBytes, err := XRD(bp)
	if err != nil {
		t.Fatalf("XRD failed: %v", err)
	}

	manifest := bytes.Join([][]byte{xrdBytes, compBytes}, []byte("---\n"))
	adopted, report, err := adopt.Adopt(manifest, adopt.Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if report != nil && report.IsLossy() {
		t.Fatalf("unexpected drops during Adopt round-trip:\n%s", report.String())
	}

	reemitted, err := Composition(adopted, crds)
	if err != nil {
		t.Fatalf("Composition on adopted blueprint failed: %v", err)
	}
	if !bytes.Equal(compBytes, reemitted) {
		t.Errorf("round-trip Composition mismatch:\n--- want ---\n%s\n--- got ---\n%s", compBytes, reemitted)
	}
}

func TestCF506NonZeroArrayMapFieldTypoStillCaught(t *testing.T) {
	crds := testCRDsWithNative(t)

	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "typo-containers"},
		Spec: blueprint.Spec{
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Kind:    "XApp",
				Plural:  "xapps",
				Version: "v1alpha1",
				Scope:   "Namespaced",
			},
			Resources: []blueprint.Resource{
				{
					Name:     "deployment",
					Kind:     "Deployment",
					Provider: "k8s",
					Fields: map[string]blueprint.Field{
						"spec.template.spec.containers[0].name":                    {Value: "main"},
						"spec.template.spec.containers[1].name":                    {Value: "sidecar"},
						"spec.template.spec.containers[1].resources.reqeusts[cpu]": {Value: "50m"},
					},
				},
			},
		},
	}

	_, err := Composition(bp, crds)
	if err == nil {
		t.Fatal("expected error for misspelled map basePath under containers[1], got nil")
	}
	if !strings.Contains(err.Error(), "did you mean \"spec.template.spec.containers[0].resources.requests\"") {
		t.Errorf("expected nearest-match suggestion for requests, got: %v", err)
	}
}

func TestCF506ManagedArrayMapField(t *testing.T) {
	crdYAML := []byte(`
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: widgets.example.org
spec:
  group: example.org
  scope: Namespaced
  names:
    kind: Widget
    plural: widgets
    categories: [managed]
  versions:
  - name: v1beta1
    served: true
    storage: true
    schema:
      openAPIV3Schema:
        type: object
        properties:
          spec:
            properties:
              forProvider:
                properties:
                  items:
                    type: array
                    items:
                      type: object
                      properties:
                        name: {type: string}
                        labels:
                          type: object
                          additionalProperties:
                            type: string
              providerConfigRef:
                type: object
                required: [kind, name]
                properties: {kind: {type: string}, name: {type: string}}
`)
	crds, err := schema.ParseCRDs([][]byte{crdYAML})
	if err != nil {
		t.Fatalf("ParseCRDs: %v", err)
	}

	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "managed-array-map"},
		Spec: blueprint.Spec{
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Kind:    "XWidget",
				Plural:  "xwidgets",
				Version: "v1alpha1",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"providerName": {Type: "string", Required: true},
				},
			},
			Resources: []blueprint.Resource{
				{
					Name: "widget",
					Kind: "Widget",
					Fields: map[string]blueprint.Field{
						"items[0].name":        {Value: "first"},
						"items[1].name":        {Value: "second"},
						"items[1].labels[env]": {Value: "prod"},
					},
				},
			},
		},
	}

	if _, err := Composition(bp, crds); err != nil {
		t.Fatalf("Composition failed on managed array map field: %v", err)
	}
}
