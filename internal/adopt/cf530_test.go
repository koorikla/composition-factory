package adopt

import (
	"bytes"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/emit"
	"github.com/koorikla/compositionfactory/internal/schema"
)

func cf530EnvelopeCRDs(t *testing.T) []schema.CRD {
	t.Helper()
	docs := [][]byte{[]byte(`
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata: {name: queues.sqs.aws.m.upbound.io}
spec:
  group: sqs.aws.m.upbound.io
  scope: Namespaced
  names: {kind: Queue, plural: queues, categories: [managed]}
  versions:
  - name: v1beta1
    served: true
    storage: true
    schema:
      openAPIV3Schema:
        properties:
          spec:
            required: [forProvider]
            properties:
              forProvider:
                required: [region]
                properties:
                  region: {type: string}
              providerConfigRef:
                type: object
                required: [kind, name]
                properties: {kind: {type: string}, name: {type: string}}
              writeConnectionSecretToRef:
                type: object
                required: [name]
                properties: {name: {type: string}}
`)}
	crds, err := schema.ParseCRDs(docs)
	if err != nil {
		t.Fatal(err)
	}
	return crds
}

func TestCF530_RoundTripEnvelopeXRName(t *testing.T) {
	crds := cf530EnvelopeCRDs(t)
	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "test-cf530"},
		Spec: blueprint.Spec{
			Emit: &blueprint.Emit{Engine: blueprint.EngineGoTemplating},
			Sources: []blueprint.Source{
				{Provider: "xpkg.upbound.io/upbound/provider-aws-sqs:v1.14.0"},
			},
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Version: "v1alpha1",
				Kind:    "XQueue",
				Plural:  "xqueues",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"providerName": {Type: "string", Required: true},
					"region":       {Type: "string", Required: true},
				},
			},
			Resources: []blueprint.Resource{
				{
					Name:     "work-queue",
					Kind:     "Queue",
					Provider: "xpkg.upbound.io/upbound/provider-aws-sqs:v1.14.0",
					Fields: map[string]blueprint.Field{
						"region": {From: "params.region"},
					},
					Envelope: map[string]blueprint.Field{
						"writeConnectionSecretToRef.name": {From: "composite.metadata.name"},
					},
				},
			},
		},
	}
	if err := bp.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}

	xrdYAML, err := emit.XRD(bp)
	if err != nil {
		t.Fatalf("emit.XRD: %v", err)
	}
	compYAML, err := emit.Composition(bp, crds)
	if err != nil {
		t.Fatalf("emit.Composition: %v", err)
	}
	fnsYAML, err := emit.Functions(bp)
	if err != nil {
		t.Fatalf("emit.Functions: %v", err)
	}

	fullManifest := string(xrdYAML) + "\n---\n" + string(compYAML) + "\n---\n" + string(fnsYAML)
	adoptedBP, report, err := Adopt([]byte(fullManifest), Options{})
	if err != nil {
		t.Fatalf("Adopt(full): %v\n%s", err, compYAML)
	}
	if report.IsLossy() {
		t.Errorf("expected zero drops on full adopt, got: %+v", report.Drops)
	}

	wq := adoptedBP.ResourceNamed("work-queue")
	if wq == nil {
		t.Fatal("work-queue missing from adopted blueprint")
	}
	gotEnv := wq.Envelope["writeConnectionSecretToRef.name"]
	if gotEnv.From != "composite.metadata.name" || gotEnv.Raw != "" || gotEnv.Value != "" {
		t.Fatalf("work-queue.Envelope[writeConnectionSecretToRef.name] = %+v, want {From: composite.metadata.name}", gotEnv)
	}

	reEmittedGo, err := emit.Composition(adoptedBP, crds)
	if err != nil {
		t.Fatalf("re-emit Go Composition: %v", err)
	}
	if !bytes.Equal(compYAML, reEmittedGo) {
		t.Errorf("round-trip Go Composition mismatch:\n--- want ---\n%s\n--- got ---\n%s", compYAML, reEmittedGo)
	}

	for _, eng := range []string{blueprint.EngineKCL, blueprint.EnginePython} {
		clone := *adoptedBP
		clone.Spec.Emit = &blueprint.Emit{Engine: eng}
		if _, err := emit.Composition(&clone, crds); err != nil {
			t.Errorf("switching adopted blueprint to %s failed: %v", eng, err)
		}
	}
}

func TestCF530_AdoptRawXRNameVariantsInEnvelope(t *testing.T) {
	variants := []string{
		"{{ $xr }}",
		"{{ $xr | quote }}",
		"{{- $xr -}}",
		"{{ .observed.composite.resource.metadata.name }}",
		"{{ $.observed.composite.resource.metadata.name | quote }}",
	}
	for _, expr := range variants {
		t.Run(expr, func(t *testing.T) {
			manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xqueues.platform.example.org
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XQueue
  mode: Pipeline
  pipeline:
    - step: render
      functionRef:
        name: function-go-templating
      input:
        apiVersion: gotemplating.fn.crossplane.io/v1beta1
        kind: GoTemplate
        source: Inline
        inline:
          template: |
            {{- $xr := .observed.composite.resource.metadata.name -}}
            {{- $spec := .observed.composite.resource.spec -}}
            apiVersion: sqs.aws.m.upbound.io/v1beta1
            kind: Queue
            metadata:
              annotations:
                crossplane.io/composition-resource-name: work-queue
            spec:
              forProvider:
                region: eu-north-1
              writeConnectionSecretToRef:
                name: ` + expr + `
`
			bp, _, err := Adopt([]byte(manifest), Options{})
			if err != nil {
				t.Fatalf("Adopt: %v", err)
			}
			wq := bp.ResourceNamed("work-queue")
			if wq == nil {
				t.Fatal("work-queue missing")
			}
			got := wq.Envelope["writeConnectionSecretToRef.name"]
			if got.From != "composite.metadata.name" || got.Raw != "" {
				t.Errorf("expr %q adopted as %+v, want From: composite.metadata.name", expr, got)
			}
		})
	}
}

func TestCF530_AdoptPatchAndTransformCompositeMetadataName(t *testing.T) {
	manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xqueues.platform.example.org
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XQueue
  mode: Pipeline
  pipeline:
    - step: patch-and-transform
      functionRef:
        name: function-patch-and-transform
      input:
        apiVersion: pt.fn.crossplane.io/v1beta1
        kind: Resources
        resources:
          - name: work-queue
            base:
              apiVersion: sqs.aws.m.upbound.io/v1beta1
              kind: Queue
              spec:
                forProvider:
                  region: eu-north-1
            patches:
              - type: FromCompositeFieldPath
                fromFieldPath: metadata.name
                toFieldPath: spec.writeConnectionSecretToRef.name
`
	bp, report, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	if report.IsLossy() {
		t.Errorf("expected zero drops, got: %+v", report.Drops)
	}
	wq := bp.ResourceNamed("work-queue")
	if wq == nil {
		t.Fatal("work-queue missing")
	}
	got := wq.Envelope["writeConnectionSecretToRef.name"]
	if got.From != "composite.metadata.name" || got.Raw != "" {
		t.Fatalf("got %+v, want From: composite.metadata.name", got)
	}
}
