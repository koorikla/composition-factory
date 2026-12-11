// internal/adopt/cf530_test.go
package adopt

import (
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/emit"
	"github.com/koorikla/compositionfactory/internal/schema"
)

func TestCF530_RoundTripCompositeMetadataName(t *testing.T) {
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
					Annotations: map[string]blueprint.Field{
						"example.com/xr-name": {From: "composite.metadata.name"},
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
	full := string(xrdYAML) + "\n---\n" + string(compYAML) + "\n---\n" + string(fnsYAML)
	adoptedBP, report, err := Adopt([]byte(full), Options{})
	if err != nil {
		t.Fatalf("Adopt: %v\n%s", err, compYAML)
	}
	if report.IsLossy() {
		t.Errorf("expected zero drops, got: %+v", report.Drops)
	}
	wq := adoptedBP.ResourceNamed("work-queue")
	if wq == nil {
		t.Fatal("work-queue missing from adopted blueprint")
	}
	if got := wq.Envelope["writeConnectionSecretToRef.name"]; got.From != "composite.metadata.name" {
		t.Errorf("envelope = %+v, want From: composite.metadata.name", got)
	}
	if got := wq.Annotations["example.com/xr-name"]; got.From != "composite.metadata.name" {
		t.Errorf("annotation = %+v, want From: composite.metadata.name", got)
	}
}

func TestCF530_AdoptCompositeMetadataNameVariants(t *testing.T) {
	t.Run("go-templating variants in envelope, fields, annotations, and looped native metadata.name", func(t *testing.T) {
		manifest := `apiVersion: apiextensions.k8s.io/v1
kind: Composition
metadata:
  name: test-cf530-variants
spec:
  compositeTypeRef:
    apiVersion: example.org/v1alpha1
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
                crossplane.io/composition-resource-name: q1
                ann.io/bare: '{{ $xr }}'
                ann.io/quoted: '{{ $xr | quote }}'
                ann.io/trim: '{{- $xr -}}'
                ann.io/obs: '{{ .observed.composite.resource.metadata.name }}'
                ann.io/dollar-obs-q: '{{ $.observed.composite.resource.metadata.name | quote }}'
            spec:
              forProvider:
                f1: '{{ $xr }}'
                f2: '{{ $xr | quote }}'
                f3: '{{- $xr -}}'
                f4: '{{ .observed.composite.resource.metadata.name }}'
                f5: '{{ $.observed.composite.resource.metadata.name | quote }}'
              writeConnectionSecretToRef:
                name: '{{ .observed.composite.resource.metadata.name | quote }}'
            ---
            {{- range $i := until (int $spec.count) }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ printf "%s-%d" $xr $i }}'
              annotations:
                crossplane.io/composition-resource-name: '{{ printf "cm-%d" $i }}'
            ---
            {{- end }}
`
		bp, _, err := Adopt([]byte(manifest), Options{})
		if err != nil {
			t.Fatalf("Adopt: %v", err)
		}
		if err := bp.Validate(); err != nil {
			t.Fatalf("Validate: %v", err)
		}
		q1 := bp.ResourceNamed("q1")
		if q1 == nil {
			t.Fatal("q1 missing")
		}
		for _, ak := range []string{"ann.io/bare", "ann.io/quoted", "ann.io/trim", "ann.io/obs", "ann.io/dollar-obs-q"} {
			if got := q1.Annotations[ak]; got.From != blueprint.CompositeMetadataNameRef {
				t.Errorf("q1.Annotations[%q] = %+v, want From: %s", ak, got, blueprint.CompositeMetadataNameRef)
			}
		}
		for _, fk := range []string{"f1", "f2", "f3", "f4", "f5"} {
			if got := q1.Fields[fk]; got.From != blueprint.CompositeMetadataNameRef {
				t.Errorf("q1.Fields[%q] = %+v, want From: %s", fk, got, blueprint.CompositeMetadataNameRef)
			}
		}
		if got := q1.Envelope["writeConnectionSecretToRef.name"]; got.From != blueprint.CompositeMetadataNameRef {
			t.Errorf("q1.Envelope[writeConnectionSecretToRef.name] = %+v, want From: %s", got, blueprint.CompositeMetadataNameRef)
		}
		cm := bp.ResourceNamed("cm")
		if cm == nil {
			t.Fatal("cm missing")
		}
		if got := cm.Fields["metadata.name"]; got.From != blueprint.CompositeMetadataNameRef {
			t.Errorf("cm.Fields[metadata.name] = %+v, want From: %s", got, blueprint.CompositeMetadataNameRef)
		}
	})

	t.Run("Patch & Transform FromCompositeFieldPath metadata.name and refuses disallowed annotations", func(t *testing.T) {
		manifest := `apiVersion: apiextensions.k8s.io/v1
kind: Composition
metadata:
  name: test-cf530-pnt
spec:
  compositeTypeRef:
    apiVersion: example.org/v1alpha1
    kind: XQueue
  resources:
    - name: work-queue
      base:
        apiVersion: sqs.aws.m.upbound.io/v1beta1
        kind: Queue
        spec:
          forProvider:
            region: us-east-1
      patches:
        - type: FromCompositeFieldPath
          fromFieldPath: metadata.name
          toFieldPath: spec.writeConnectionSecretToRef.name
        - type: FromCompositeFieldPath
          fromFieldPath: metadata.name
          toFieldPath: spec.forProvider.queueName
        - type: FromCompositeFieldPath
          fromFieldPath: metadata.name
          toFieldPath: metadata.annotations["example.com/xr-name"]
        - type: FromCompositeFieldPath
          fromFieldPath: metadata.name
          toFieldPath: metadata.annotations["crossplane.io/composition-resource-name"]
`
		bp, report, err := Adopt([]byte(manifest), Options{})
		if err != nil {
			t.Fatalf("Adopt: %v", err)
		}
		if err := bp.Validate(); err != nil {
			t.Fatalf("Validate: %v", err)
		}
		wq := bp.ResourceNamed("work-queue")
		if wq == nil {
			t.Fatal("work-queue missing")
		}
		if got := wq.Envelope["writeConnectionSecretToRef.name"]; got.From != blueprint.CompositeMetadataNameRef {
			t.Errorf("envelope = %+v, want From: %s", got, blueprint.CompositeMetadataNameRef)
		}
		if got := wq.Fields["queueName"]; got.From != blueprint.CompositeMetadataNameRef {
			t.Errorf("fields[queueName] = %+v, want From: %s", got, blueprint.CompositeMetadataNameRef)
		}
		if got := wq.Annotations["example.com/xr-name"]; got.From != blueprint.CompositeMetadataNameRef {
			t.Errorf("annotations[example.com/xr-name] = %+v, want From: %s", got, blueprint.CompositeMetadataNameRef)
		}
		if _, exists := wq.Annotations["crossplane.io/composition-resource-name"]; exists {
			t.Errorf("reserved annotation key should not be adopted into wq.Annotations")
		}
		foundDrop := false
		for _, d := range report.Drops {
			if strings.Contains(d.Reason, "composition-resource-name") || strings.Contains(d.Path, "patches[3]") {
				foundDrop = true
				break
			}
		}
		if !foundDrop {
			t.Errorf("expected LossReport drop for disallowed reserved annotation target, got: %+v", report.Drops)
		}
	})
}
