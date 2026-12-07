package adopt

import (
	"bytes"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/cache"
	"github.com/koorikla/compositionfactory/internal/emit"
	"github.com/koorikla/compositionfactory/internal/schema"
	"github.com/koorikla/compositionfactory/internal/schema/k8s"
)

func TestCF511_RoundTripGuardedMetadataNameConfigMap(t *testing.T) {
	nativeCRDs, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}

	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "cm-app"},
		Spec: blueprint.Spec{
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Kind:    "XApp",
				Plural:  "xapps",
				Version: "v1alpha1",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"cmName": {Type: "string"},
				},
			},
			Resources: []blueprint.Resource{
				{
					Name:     "cfg",
					Kind:     "ConfigMap",
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"metadata.name": {From: "params.cmName"},
					},
				},
			},
		},
	}

	xrdYAML, err := emit.XRD(bp)
	if err != nil {
		t.Fatalf("emit.XRD: %v", err)
	}
	compYAML, err := emit.Composition(bp, nativeCRDs)
	if err != nil {
		t.Fatalf("emit.Composition: %v", err)
	}
	fnsYAML, err := emit.Functions(bp)
	if err != nil {
		t.Fatalf("emit.Functions: %v", err)
	}

	compStr := string(compYAML)
	if !strings.Contains(compStr, `{{- if hasKey $spec "cmName" }}`) ||
		!strings.Contains(compStr, `name: {{ $spec.cmName | quote }}`) ||
		!strings.Contains(compStr, `{{- else }}`) ||
		!strings.Contains(compStr, `name: {{ $xr }}-cfg`) {
		t.Fatalf("expected guarded metadata.name with else fallback in generated composition, got:\n%s", compStr)
	}

	manifest := string(xrdYAML) + "\n---\n" + compStr + "\n---\n" + string(fnsYAML)
	adoptedBP, report, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	if report.IsLossy() {
		t.Errorf("expected zero drops on round-trip adopt, got: %+v", report.Drops)
	}

	cfg := adoptedBP.ResourceNamed("cfg")
	if cfg == nil {
		t.Fatalf("adopted blueprint missing cfg resource")
	}
	if got := cfg.Fields["metadata.name"]; got.From != "params.cmName" {
		t.Fatalf("cfg.Fields[metadata.name] = %+v, want {From: params.cmName}", got)
	}

	reEmittedComp, err := emit.Composition(adoptedBP, nativeCRDs)
	if err != nil {
		t.Fatalf("round-trip emit.Composition: %v", err)
	}
	if !bytes.Equal(compYAML, reEmittedComp) {
		t.Errorf("round-trip Composition mismatch:\n--- want ---\n%s\n--- got ---\n%s", compYAML, reEmittedComp)
	}
}

func TestCF511_RoundTripGuardedMetadataNameVariants(t *testing.T) {
	nativeCRDs, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}

	queueCRD := []byte(`
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: queues.sqs.aws.upbound.io
spec:
  group: sqs.aws.upbound.io
  scope: Namespaced
  names:
    kind: Queue
    plural: queues
    categories: [managed]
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
                  properties: {kind: {type: string}, name: {type: string}}
            status:
              properties:
                atProvider:
                  properties:
                    id: {type: string}
`)
	crds, err := schema.ParseCRDs([][]byte{queueCRD})
	if err != nil {
		t.Fatalf("ParseCRDs: %v", err)
	}
	providerRef := "xpkg.upbound.io/upbound/provider-aws-sqs:v1.14.0"
	cacheDir := t.TempDir()
	store := cache.New(cacheDir)
	if err := store.SaveCRDs(providerRef, "sha256:test", crds); err != nil {
		t.Fatalf("SaveCRDs: %v", err)
	}
	allCRDs := append(nativeCRDs, crds...)

	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "guarded-variants"},
		Spec: blueprint.Spec{
			Sources: []blueprint.Source{{Provider: providerRef}},
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Kind:    "XVariants",
				Plural:  "xvariants",
				Version: "v1alpha1",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"providerName": {Type: "string", Required: true},
					"replicas":     {Type: "integer", Required: true},
					"prefix":       {Type: "string"},
					"naming": {
						Type: "object",
						Properties: map[string]blueprint.Parameter{
							"cmName": {Type: "string"},
						},
					},
				},
			},
			Environment: map[string]blueprint.EnvironmentKey{
				"envCmName": {Type: "string"},
			},
			Resources: []blueprint.Resource{
				{
					Name:     "main-queue",
					Kind:     "Queue",
					Provider: providerRef,
					Fields: map[string]blueprint.Field{
						"region": {Value: "eu-west-1"},
					},
				},
				{
					Name:     "nested-cm",
					Kind:     "ConfigMap",
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"metadata.name": {From: "params.naming.cmName"},
					},
				},
				{
					Name:     "env-cm",
					Kind:     "ConfigMap",
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"metadata.name": {From: "env.envCmName"},
					},
				},
				{
					Name:     "status-cm",
					Kind:     "ConfigMap",
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"metadata.name": {From: "resources.main-queue.status.atProvider.id"},
					},
				},
				{
					Name:     "looped-cm",
					Kind:     "ConfigMap",
					Provider: blueprint.NativeProvider,
					ForEach:  "params.replicas",
					Fields: map[string]blueprint.Field{
						"metadata.name": {From: "params.prefix"},
					},
				},
			},
		},
	}

	xrdYAML, err := emit.XRD(bp)
	if err != nil {
		t.Fatalf("emit.XRD: %v", err)
	}
	compYAML, err := emit.Composition(bp, allCRDs)
	if err != nil {
		t.Fatalf("emit.Composition: %v", err)
	}
	fnsYAML, err := emit.Functions(bp)
	if err != nil {
		t.Fatalf("emit.Functions: %v", err)
	}

	manifest := string(xrdYAML) + "\n---\n" + string(compYAML) + "\n---\n" + string(fnsYAML)
	adoptedBP, report, err := Adopt([]byte(manifest), Options{
		Store:    store,
		CacheDir: cacheDir,
	})
	if err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	if report.IsLossy() {
		t.Errorf("expected zero drops on round-trip adopt, got: %+v", report.Drops)
	}

	wants := map[string]string{
		"nested-cm": "params.naming.cmName",
		"env-cm":    "env.envCmName",
		"status-cm": "resources.main-queue.status.atProvider.id",
		"looped-cm": "params.prefix",
	}
	for resName, wantFrom := range wants {
		res := adoptedBP.ResourceNamed(resName)
		if res == nil {
			t.Fatalf("missing resource %q", resName)
		}
		if got := res.Fields["metadata.name"]; got.From != wantFrom {
			t.Errorf("%s metadata.name = %+v, want {From: %q}", resName, got, wantFrom)
		}
	}

	reEmittedComp, err := emit.Composition(adoptedBP, allCRDs)
	if err != nil {
		t.Fatalf("round-trip emit.Composition: %v", err)
	}
	if !bytes.Equal(compYAML, reEmittedComp) {
		t.Errorf("round-trip Composition mismatch:\n--- want ---\n%s\n--- got ---\n%s", compYAML, reEmittedComp)
	}
}

func TestCF511_AdoptXRDlessGuardedMetadataName(t *testing.T) {
	nativeCRDs, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}

	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "cm-xrdless"},
		Spec: blueprint.Spec{
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Kind:    "XApp",
				Plural:  "xapps",
				Version: "v1alpha1",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"cmName": {Type: "string"},
				},
			},
			Resources: []blueprint.Resource{
				{
					Name:     "cfg",
					Kind:     "ConfigMap",
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"metadata.name": {From: "params.cmName"},
					},
				},
			},
		},
	}

	compYAML, err := emit.Composition(bp, nativeCRDs)
	if err != nil {
		t.Fatalf("emit.Composition: %v", err)
	}

	adoptedBP, _, err := Adopt(compYAML, Options{})
	if err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	cfg := adoptedBP.ResourceNamed("cfg")
	if cfg == nil {
		t.Fatalf("missing cfg resource")
	}
	if got := cfg.Fields["metadata.name"]; got.From != "params.cmName" {
		t.Fatalf("cfg.Fields[metadata.name] = %+v, want {From: params.cmName}", got)
	}
	param, ok := adoptedBP.Spec.XRD.Parameters["cmName"]
	if !ok {
		t.Fatalf("missing inferred parameter cmName")
	}
	if param.Type != "string" || param.Required {
		t.Errorf("inferred cmName = %+v, want optional string", param)
	}
}

func TestCF511_CustomElseFallbackRecordedInLossReport(t *testing.T) {
	manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xapps.platform.example.org
spec:
  group: platform.example.org
  names:
    kind: XApp
    plural: xapps
  versions:
    - name: v1alpha1
      served: true
      referenceable: true
      schema:
        openAPIV3Schema:
          type: object
          properties:
            spec:
              type: object
              properties:
                cmName:
                  type: string
---
apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: custom-else
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XApp
  mode: Pipeline
  pipeline:
    - step: render-resources
      functionRef:
        name: function-go-templating
      input:
        apiVersion: gotemplating.fn.crossplane.io/v1beta1
        kind: GoTemplate
        source: Inline
        inline:
          template: |
            {{- $spec := .observed.composite.resource.spec -}}
            {{- $xr := .observed.composite.resource.metadata.name -}}
            ---
            apiVersion: v1
            kind: ConfigMap
            metadata:
              {{- if hasKey $spec "cmName" }}
              name: {{ $spec.cmName | quote }}
              {{- else }}
              name: custom-fallback-name
              {{- end }}
              annotations:
                {{ setResourceNameAnnotation "cfg" }}
            data:
              {{- if hasKey $spec "cmName" }}
              mode: custom
              {{- else }}
              mode: default
              {{- end }}
    - step: auto-ready
      functionRef:
        name: function-auto-ready
`
	bp, report, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	cfg := bp.ResourceNamed("cfg")
	if cfg == nil {
		t.Fatalf("missing cfg resource")
	}
	if got := cfg.Fields["metadata.name"]; got.From != "params.cmName" {
		t.Errorf("cfg.Fields[metadata.name] = %+v, want {From: params.cmName}", got)
	}
	if got := cfg.Fields["data[mode]"]; got.Value != "custom" {
		t.Errorf("cfg.Fields[data[mode]] = %+v, want {Value: custom}", got)
	}
	if !report.HasTrueLoss() {
		t.Fatalf("expected LossReport to record dropped custom else fallbacks, got no drops")
	}
	var sawNameDrop, sawModeDrop bool
	for _, d := range report.Drops {
		if strings.Contains(d.Reason, "custom-fallback-name") {
			sawNameDrop = true
		}
		if strings.Contains(d.Reason, "mode: default") {
			sawModeDrop = true
		}
	}
	if !sawNameDrop || !sawModeDrop {
		t.Errorf("expected LossReport entries for both dropped else fallbacks, got: %+v", report.Drops)
	}
}

func TestCF511_WhenPlusGuardedMetadataNameAndOptionalMapElse(t *testing.T) {
	nativeCRDs, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}

	bucketCRD := []byte(`
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: buckets.s3.aws.upbound.io
spec:
  group: s3.aws.upbound.io
  scope: Namespaced
  names:
    kind: Bucket
    plural: buckets
    categories: [managed]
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
                    tags:
                      type: object
                      additionalProperties: {type: string}
                providerConfigRef:
                  type: object
                  properties: {kind: {type: string}, name: {type: string}}
`)
	crds, err := schema.ParseCRDs([][]byte{bucketCRD})
	if err != nil {
		t.Fatalf("ParseCRDs: %v", err)
	}
	providerRef := "xpkg.upbound.io/upbound/provider-aws-s3:v1.14.0"
	cacheDir := t.TempDir()
	store := cache.New(cacheDir)
	if err := store.SaveCRDs(providerRef, "sha256:test", crds); err != nil {
		t.Fatalf("SaveCRDs: %v", err)
	}
	allCRDs := append(nativeCRDs, crds...)

	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "when-and-map-else"},
		Spec: blueprint.Spec{
			Sources: []blueprint.Source{{Provider: providerRef}},
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Kind:    "XApp",
				Plural:  "xapps",
				Version: "v1alpha1",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"providerName": {Type: "string", Required: true},
					"enableCfg":    {Type: "boolean", Required: true},
					"cmName":       {Type: "string"},
					"envTag":       {Type: "string"},
				},
			},
			Resources: []blueprint.Resource{
				{
					Name:     "cfg",
					Kind:     "ConfigMap",
					Provider: blueprint.NativeProvider,
					When:     "params.enableCfg",
					Fields: map[string]blueprint.Field{
						"metadata.name": {From: "params.cmName"},
						"data[key]":     {Value: "val"},
					},
				},
				{
					Name:     "bucket",
					Kind:     "Bucket",
					Provider: providerRef,
					Fields: map[string]blueprint.Field{
						"region":    {Value: "us-east-1"},
						"tags[env]": {From: "params.envTag"},
					},
				},
			},
		},
	}

	xrdYAML, err := emit.XRD(bp)
	if err != nil {
		t.Fatalf("emit.XRD: %v", err)
	}
	compYAML, err := emit.Composition(bp, allCRDs)
	if err != nil {
		t.Fatalf("emit.Composition: %v", err)
	}
	fnsYAML, err := emit.Functions(bp)
	if err != nil {
		t.Fatalf("emit.Functions: %v", err)
	}

	manifest := string(xrdYAML) + "\n---\n" + string(compYAML) + "\n---\n" + string(fnsYAML)
	adoptedBP, report, err := Adopt([]byte(manifest), Options{
		Store:    store,
		CacheDir: cacheDir,
	})
	if err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	if report.IsLossy() {
		t.Errorf("expected zero drops on round-trip adopt, got: %+v", report.Drops)
	}

	cfg := adoptedBP.ResourceNamed("cfg")
	if cfg == nil {
		t.Fatalf("missing cfg")
	}
	if cfg.When != "params.enableCfg" {
		t.Errorf("cfg.When = %q, want params.enableCfg", cfg.When)
	}
	if got := cfg.Fields["metadata.name"]; got.From != "params.cmName" {
		t.Errorf("cfg metadata.name = %+v, want {From: params.cmName}", got)
	}

	bucket := adoptedBP.ResourceNamed("bucket")
	if bucket == nil {
		t.Fatalf("missing bucket")
	}
	if got := bucket.Fields["tags[env]"]; got.From != "params.envTag" {
		t.Errorf("bucket tags[env] = %+v, want {From: params.envTag}", got)
	}

	reEmittedComp, err := emit.Composition(adoptedBP, allCRDs)
	if err != nil {
		t.Fatalf("round-trip emit.Composition: %v", err)
	}
	if !bytes.Equal(compYAML, reEmittedComp) {
		t.Errorf("round-trip Composition mismatch:\n--- want ---\n%s\n--- got ---\n%s", compYAML, reEmittedComp)
	}
}
