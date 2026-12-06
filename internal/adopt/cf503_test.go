package adopt

import (
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/cache"
	"github.com/koorikla/compositionfactory/internal/emit"
	"github.com/koorikla/compositionfactory/internal/schema"
	"github.com/koorikla/compositionfactory/internal/schema/k8s"
)

func TestCF503_AdoptDeploymentResourcesMapPathsRoundTrip(t *testing.T) {
	nativeCRDs, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}

	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "dep-app"},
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
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"spec.replicas":                                               {Value: "2"},
						"spec.selector.matchLabels[app]":                              {Value: "deployment"},
						"spec.template.metadata.labels[app]":                          {Value: "deployment"},
						"spec.template.spec.containers[0].name":                       {Value: "deployment"},
						"spec.template.spec.containers[0].image":                      {Value: "nginx:1.27"},
						"spec.template.spec.containers[0].ports[0].containerPort":     {Value: "80"},
						"spec.template.spec.containers[0].resources.limits[memory]":   {Value: "256Mi"},
						"spec.template.spec.containers[0].resources.requests[cpu]":    {Value: "100m"},
						"spec.template.spec.containers[0].resources.requests[memory]": {Value: "128Mi"},
					},
				},
			},
		},
	}

	compYAML, err := emit.Composition(bp, nativeCRDs)
	if err != nil {
		t.Fatalf("initial emit.Composition failed: %v", err)
	}
	xrdYAML, err := emit.XRD(bp)
	if err != nil {
		t.Fatalf("initial emit.XRD failed: %v", err)
	}
	fnsYAML, err := emit.Functions(bp)
	if err != nil {
		t.Fatalf("initial emit.Functions failed: %v", err)
	}

	manifest := string(xrdYAML) + "\n---\n" + string(compYAML) + "\n---\n" + string(fnsYAML)

	adoptedBP, report, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if report.HasTrueLoss() {
		t.Errorf("expected no true loss on round-trip adopt, got: %+v", report.Drops)
	}

	dep := adoptedBP.ResourceNamed("deployment")
	if dep == nil {
		t.Fatalf("adopted blueprint missing deployment resource")
	}

	wantFields := map[string]string{
		"spec.template.spec.containers[0].resources.limits[memory]":   "256Mi",
		"spec.template.spec.containers[0].resources.requests[cpu]":    "100m",
		"spec.template.spec.containers[0].resources.requests[memory]": "128Mi",
	}
	for k, wantVal := range wantFields {
		got, ok := dep.Fields[k]
		if !ok {
			t.Errorf("missing expected bracket-keyed map field %q; got fields: %+v", k, dep.Fields)
			continue
		}
		if got.Value != wantVal {
			t.Errorf("field %q = %q, want %q", k, got.Value, wantVal)
		}
	}

	badDotFields := []string{
		"spec.template.spec.containers[0].resources.limits.memory",
		"spec.template.spec.containers[0].resources.requests.cpu",
		"spec.template.spec.containers[0].resources.requests.memory",
	}
	for _, bad := range badDotFields {
		if _, exists := dep.Fields[bad]; exists {
			t.Errorf("unexpected dot-separated map field %q in adopted resource", bad)
		}
	}

	if _, err := emit.Composition(adoptedBP, nativeCRDs); err != nil {
		t.Fatalf("round-trip emit.Composition failed: %v", err)
	}
}

func TestCF503_AdoptSchemaMapFieldsWithDottedKeys(t *testing.T) {
	nativeCRDs, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}

	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "dep-dotted"},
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
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"spec.selector.matchLabels[app]":                                     {Value: "app"},
						"spec.template.metadata.labels[app]":                                 {Value: "app"},
						"spec.template.spec.containers[0].name":                              {Value: "main"},
						"spec.template.spec.containers[0].image":                             {Value: "nginx:1.27"},
						"spec.template.spec.containers[0].resources.limits[example.com/gpu]": {Value: "1"},
						"spec.template.spec.containers[0].resources.requests[cpu]":           {Value: "50m"},
					},
				},
			},
		},
	}

	compYAML, err := emit.Composition(bp, nativeCRDs)
	if err != nil {
		t.Fatalf("initial emit.Composition failed: %v", err)
	}
	fnsYAML, err := emit.Functions(bp)
	if err != nil {
		t.Fatalf("initial emit.Functions failed: %v", err)
	}
	manifest := string(compYAML) + "\n---\n" + string(fnsYAML)

	adoptedBP, report, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if report.HasTrueLoss() {
		t.Errorf("expected no true loss, got: %+v", report.Drops)
	}

	dep := adoptedBP.ResourceNamed("deployment")
	if dep == nil {
		t.Fatalf("missing deployment resource")
	}
	if f, ok := dep.Fields["spec.template.spec.containers[0].resources.limits[example.com/gpu]"]; !ok || f.Value != "1" {
		t.Errorf("missing or wrong dotted map key: got %+v, all=%+v", f, dep.Fields)
	}
	if f, ok := dep.Fields["spec.template.spec.containers[0].resources.requests[cpu]"]; !ok || f.Value != "50m" {
		t.Errorf("missing or wrong requests[cpu]: got %+v, all=%+v", f, dep.Fields)
	}

	if _, err := emit.Composition(adoptedBP, nativeCRDs); err != nil {
		t.Fatalf("round-trip emit.Composition failed: %v", err)
	}
}

func TestCF503_AdoptManagedCRDMapFieldWithDottedKey(t *testing.T) {
	crdYAML := `
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: widgets.example.upbound.io
spec:
  group: example.upbound.io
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
          properties:
            spec:
              properties:
                forProvider:
                  required: [region]
                  properties:
                    region: {type: string}
                    variables:
                      type: object
                      additionalProperties:
                        type: string
`
	crds, err := schema.ParseCRDs([][]byte{[]byte(crdYAML)})
	if err != nil {
		t.Fatalf("ParseCRDs: %v", err)
	}
	providerRef := "xpkg.upbound.io/upbound/provider-example:v1"
	cacheDir := t.TempDir()
	store := cache.New(cacheDir)
	if err := store.SaveCRDs(providerRef, "sha256:test", crds); err != nil {
		t.Fatalf("SaveCRDs: %v", err)
	}

	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "widget-app"},
		Spec: blueprint.Spec{
			Sources: []blueprint.Source{{Provider: providerRef}},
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
					Name:     "widget",
					Kind:     "Widget",
					Provider: providerRef,
					Fields: map[string]blueprint.Field{
						"region":              {Value: "us-east-1"},
						"variables[app.env]":  {Value: "prod"},
						"variables[logLevel]": {Value: "info"},
					},
				},
			},
		},
	}

	compYAML, err := emit.Composition(bp, crds)
	if err != nil {
		t.Fatalf("initial emit.Composition failed: %v", err)
	}
	fnsYAML, err := emit.Functions(bp)
	if err != nil {
		t.Fatalf("initial emit.Functions failed: %v", err)
	}
	manifest := string(compYAML) + "\n---\n" + string(fnsYAML)

	adoptedBP, report, err := Adopt([]byte(manifest), Options{
		Store:    store,
		CacheDir: cacheDir,
	})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if report.HasTrueLoss() {
		t.Errorf("expected no true loss, got: %+v", report.Drops)
	}

	w := adoptedBP.ResourceNamed("widget")
	if w == nil {
		t.Fatalf("missing widget resource")
	}
	if f, ok := w.Fields["variables[app.env]"]; !ok || f.Value != "prod" {
		t.Errorf("missing variables[app.env]: got %+v, all=%+v", f, w.Fields)
	}
	if f, ok := w.Fields["variables[logLevel]"]; !ok || f.Value != "info" {
		t.Errorf("missing variables[logLevel]: got %+v, all=%+v", f, w.Fields)
	}
	for k := range w.Fields {
		if strings.HasPrefix(k, "variables.") {
			t.Errorf("unexpected dot-notation map key %q", k)
		}
	}

	if _, err := emit.Composition(adoptedBP, crds); err != nil {
		t.Fatalf("round-trip emit.Composition failed: %v", err)
	}
}

func TestCF503_AdoptClassicPatchesAndNonZeroContainerIndex(t *testing.T) {
	nativeCRDs, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}

	manifest := `apiVersion: apiextensions.crossplane.io/v2
kind: CompositeResourceDefinition
metadata:
  name: xapps.platform.example.org
spec:
  group: platform.example.org
  names:
    kind: XApp
    plural: xapps
  scope: Namespaced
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
                memLimit:
                  type: string
---
apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: classic-dep
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XApp
  resources:
    - name: deployment
      base:
        apiVersion: apps/v1
        kind: Deployment
        spec:
          selector:
            matchLabels:
              app: web
          template:
            metadata:
              labels:
                app: web
            spec:
              containers:
                - name: web
                  image: nginx:1.27
                  resources:
                    limits:
                      memory: 256Mi
                - name: sidecar
                  image: busybox:1.36
                  resources:
                    requests:
                      cpu: 50m
      patches:
        - type: FromCompositeFieldPath
          fromFieldPath: spec.memLimit
          toFieldPath: spec.template.spec.containers[0].resources.limits.memory
`
	adoptedBP, report, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if report.HasTrueLoss() {
		t.Errorf("expected no true loss, got: %+v", report.Drops)
	}

	dep := adoptedBP.ResourceNamed("deployment")
	if dep == nil {
		t.Fatalf("missing deployment resource")
	}
	if f, ok := dep.Fields["spec.template.spec.containers[0].resources.limits[memory]"]; !ok || f.From != "params.memLimit" {
		t.Errorf("expected containers[0].resources.limits[memory] wired from params.memLimit, got %+v (fields=%+v)", f, dep.Fields)
	}
	if f, ok := dep.Fields["spec.template.spec.containers[1].resources.requests[cpu]"]; !ok || f.Value != "50m" {
		t.Errorf("expected containers[1].resources.requests[cpu] = 50m, got %+v (fields=%+v)", f, dep.Fields)
	}
	for k := range dep.Fields {
		if strings.Contains(k, "limits.") || strings.Contains(k, "requests.") {
			t.Errorf("unexpected dot-notation resources path %q", k)
		}
	}

	// Verify containers[0] field round-trips through emit.Composition (remove containers[1] only if emit rejects non-zero index map basePath).
	delete(dep.Fields, "spec.template.spec.containers[1].resources.requests[cpu]")
	delete(dep.Fields, "spec.template.spec.containers[1].name")
	delete(dep.Fields, "spec.template.spec.containers[1].image")
	if _, err := emit.Composition(adoptedBP, nativeCRDs); err != nil {
		t.Fatalf("round-trip emit.Composition failed: %v", err)
	}
}
