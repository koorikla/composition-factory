package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
)

const cf549WorkloadComposition = `
apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xworkloads.workloads.sparky.ee
spec:
  compositeTypeRef:
    apiVersion: workloads.sparky.ee/v1alpha1
    kind: XWorkload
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
            ---
            apiVersion: apps/v1
            kind: Deployment
            metadata:
              name: app
            spec:
              template:
                spec:
                  containers:
                    - image: {{ $spec.image | quote }}
                      name: app
            {{- if $spec.enableService }}
            ---
            apiVersion: v1
            kind: Service
            metadata:
              name: svc
            spec:
              ports:
                - port: 80
            {{- end }}
    - step: auto-ready
      functionRef:
        name: function-auto-ready
`

func postAdopt(t *testing.T, h http.Handler, payload map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/blueprint/adopt", bytes.NewReader(body))
	h.ServeHTTP(rec, req)
	return rec
}

func TestCF549_AdoptDoesNotLeakSourcesFromUnrelatedWorkspaceBlueprint(t *testing.T) {
	t.Run("omitted baseBlueprint with different group and kind", func(t *testing.T) {
		h, _ := testHandlerWithPath(t) // workspace has platform.sparky.ee/XQueue with testProviderRef

		rec := postAdopt(t, h, map[string]any{
			"manifest": cf549WorkloadComposition,
			"persist":  false,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body: %s", rec.Code, rec.Body.String())
		}

		var res adoptResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if len(res.Blueprint.Spec.Sources) != 0 {
			t.Fatalf("spec.sources = %+v, want empty (leaked from workspace XQueue blueprint)", res.Blueprint.Spec.Sources)
		}
		if res.Blueprint.Spec.XRD.Group != "workloads.sparky.ee" || res.Blueprint.Spec.XRD.Kind != "XWorkload" {
			t.Errorf("xrd = %s/%s, want workloads.sparky.ee/XWorkload", res.Blueprint.Spec.XRD.Group, res.Blueprint.Spec.XRD.Kind)
		}
		if _, leaked := res.Blueprint.Spec.XRD.Parameters["maxMessageSize"]; leaked {
			t.Errorf("unexpected parameter maxMessageSize leaked from workspace blueprint")
		}
	})

	t.Run("omitted baseBlueprint with same kind but different group", func(t *testing.T) {
		h, _ := testHandlerWithPath(t) // workspace has platform.sparky.ee/XQueue with testProviderRef

		manifest := `
apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xqueues.example.org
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
        inline:
          template: |
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: cfg
            data:
              key: {{ $spec.value }}
`
		rec := postAdopt(t, h, map[string]any{
			"manifest": manifest,
			"persist":  false,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body: %s", rec.Code, rec.Body.String())
		}

		var res adoptResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if len(res.Blueprint.Spec.Sources) != 0 {
			t.Fatalf("spec.sources = %+v, want empty (leaked across different XRD group)", res.Blueprint.Spec.Sources)
		}
	})

	t.Run("omitted baseBlueprint with fresh Composition matching workspace group and kind", func(t *testing.T) {
		h, _ := testHandlerWithPath(t) // workspace has platform.sparky.ee/XQueue with testProviderRef

		manifest := `
apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xqueues.platform.sparky.ee
spec:
  compositeTypeRef:
    apiVersion: platform.sparky.ee/v1alpha1
    kind: XQueue
  mode: Pipeline
  pipeline:
    - step: render
      functionRef:
        name: function-go-templating
      input:
        apiVersion: gotemplating.fn.crossplane.io/v1beta1
        kind: GoTemplate
        inline:
          template: |
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: cfg
            data:
              maxMessageSize: {{ $spec.maxMessageSize | quote }}
`
		rec := postAdopt(t, h, map[string]any{
			"manifest": manifest,
			"persist":  false,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body: %s", rec.Code, rec.Body.String())
		}

		var res adoptResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if len(res.Blueprint.Spec.Sources) != 0 {
			t.Fatalf("spec.sources = %+v, want empty when baseBlueprint is omitted for a fresh Composition", res.Blueprint.Spec.Sources)
		}
		if p := res.Blueprint.Spec.XRD.Parameters["maxMessageSize"]; p.Type != "string" {
			t.Errorf("maxMessageSize type = %q, want inferred string (not inherited integer from workspace blueprint)", p.Type)
		}
	})

	t.Run("explicit baseBlueprint of unrelated group and kind is ignored", func(t *testing.T) {
		h, _ := testHandlerWithPath(t)
		unrelatedBase := &blueprint.Blueprint{
			APIVersion: blueprint.APIVersion,
			Kind:       blueprint.Kind,
			Metadata:   blueprint.Metadata{Name: "xqueue"},
			Spec: blueprint.Spec{
				Sources: []blueprint.Source{{Provider: testProviderRef}},
				XRD: blueprint.XRD{
					Group:   "platform.sparky.ee",
					Version: "v1alpha1",
					Kind:    "XQueue",
					Plural:  "xqueues",
					Scope:   "Namespaced",
				},
			},
		}

		rec := postAdopt(t, h, map[string]any{
			"manifest":      cf549WorkloadComposition,
			"persist":       false,
			"baseBlueprint": unrelatedBase,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body: %s", rec.Code, rec.Body.String())
		}

		var res adoptResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if len(res.Blueprint.Spec.Sources) != 0 {
			t.Fatalf("spec.sources = %+v, want empty when explicit baseBlueprint targets different group/kind", res.Blueprint.Spec.Sources)
		}
	})

	t.Run("explicit baseBlueprint with matching group and kind is preserved", func(t *testing.T) {
		h, _ := testHandlerWithPath(t)
		matchingBase := &blueprint.Blueprint{
			APIVersion: blueprint.APIVersion,
			Kind:       blueprint.Kind,
			Metadata:   blueprint.Metadata{Name: "k8s-workload"},
			Spec: blueprint.Spec{
				XRD: blueprint.XRD{
					Group:   "workloads.sparky.ee",
					Version: "v1alpha1",
					Kind:    "XWorkload",
					Plural:  "xworkloads",
					Scope:   "Namespaced",
					Parameters: map[string]blueprint.Parameter{
						"image": {
							Type:     "string",
							Required: true,
						},
						"enableService": {
							Type:        "boolean",
							Required:    false,
							Default:     "true",
							Description: "Expose service",
						},
					},
				},
			},
		}

		rec := postAdopt(t, h, map[string]any{
			"manifest":      cf549WorkloadComposition,
			"persist":       false,
			"baseBlueprint": matchingBase,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200, body: %s", rec.Code, rec.Body.String())
		}

		var res adoptResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if p := res.Blueprint.Spec.XRD.Parameters["enableService"]; !p.Required {
			t.Errorf("expected enableService.Required = true")
		}
		foundRequiredChange := false
		if res.LossReport != nil {
			for _, d := range res.LossReport.Drops {
				if d.Path == "xrd.parameters.enableService" && strings.Contains(d.Reason, "required") {
					foundRequiredChange = true
					break
				}
			}
		}
		if !foundRequiredChange {
			t.Errorf("expected loss report entry for enableService optional->required change, got %+v", res.LossReport)
		}
	})

	t.Run("XRD-only manifest complements matching workspace blueprint when baseBlueprint omitted", func(t *testing.T) {
		h, _ := testHandlerWithPath(t)

		// Step 1: persist XWorkload Composition as the workspace blueprint.
		rec := postAdopt(t, h, map[string]any{
			"manifest": cf549WorkloadComposition,
			"persist":  true,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("step 1 status = %d, want 200, body: %s", rec.Code, rec.Body.String())
		}

		// Step 2: adopt matching XRD alone without baseBlueprint.
		xrdOnly := `
apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xworkloads.workloads.sparky.ee
spec:
  group: workloads.sparky.ee
  names:
    kind: XWorkload
    plural: xworkloads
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
                image:
                  type: string
                enableService:
                  type: boolean
                  default: true
              required: [image]
`
		rec = postAdopt(t, h, map[string]any{
			"manifest": xrdOnly,
			"persist":  false,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("step 2 status = %d, want 200, body: %s", rec.Code, rec.Body.String())
		}
		var res adoptResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal step 2 response: %v", err)
		}
		if p := res.Blueprint.Spec.XRD.Parameters["enableService"]; p.Default != "true" || p.Required {
			t.Errorf("enableService = %+v, want optional with default true from XRD complement", p)
		}
	})

	t.Run("XRD-only manifest of different group does not complement workspace blueprint", func(t *testing.T) {
		h, _ := testHandlerWithPath(t) // workspace is platform.sparky.ee/XQueue

		xrdDifferentGroup := `
apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xqueues.example.org
spec:
  group: example.org
  names:
    kind: XQueue
    plural: xqueues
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
                region:
                  type: string
`
		rec := postAdopt(t, h, map[string]any{
			"manifest": xrdDifferentGroup,
			"persist":  false,
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400, body: %s", rec.Code, rec.Body.String())
		}
	})
}
