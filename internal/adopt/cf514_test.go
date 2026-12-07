// internal/adopt/cf514_test.go
package adopt

import (
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/emit"
	"github.com/koorikla/compositionfactory/internal/schema"
	"github.com/koorikla/compositionfactory/internal/schema/k8s"
)

func TestCF514_AdoptInlineParamDefaultNotSilentlyDropped(t *testing.T) {
	hasDefaultDrop := func(report *LossReport, needle string) bool {
		if report == nil {
			return false
		}
		for _, d := range report.Drops {
			joined := strings.ToLower(d.Path + " " + d.Reason)
			if strings.Contains(joined, strings.ToLower(needle)) && strings.Contains(joined, "default") {
				return true
			}
		}
		return false
	}

	// 1. Combined XRD+Composition: inline scalar fallbacks on un-defaulted parameters
	//    must either be preserved (e.g. via Parameter.Default) or reported in LossReport.
	manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xapps.example.org
spec:
  group: example.org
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
                tier:
                  type: string
                replicas:
                  type: string
---
apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xapps.example.org
spec:
  compositeTypeRef:
    apiVersion: example.org/v1alpha1
    kind: XApp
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
            {{- $spec := .observed.composite.resource.spec }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: app-cm
              annotations:
                crossplane.io/composition-resource-name: cm
            data:
              tier: '{{ $spec.tier | default "standard" }}'
              replicas: '{{ default "2" $spec.replicas }}'
`

	bp, report, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if err := bp.Validate(); err != nil {
		t.Fatalf("bp.Validate failed: %v", err)
	}

	kinds, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}
	outputs, err := emit.Generate(bp, kinds, "")
	if err != nil {
		t.Fatalf("emit.Generate failed: %v", err)
	}
	var sb strings.Builder
	for _, o := range outputs {
		if o.Path == "xrds/xapps.example.org.yaml" || o.Path == "compositions/xapps.example.org.yaml" {
			sb.Write(o.Body)
			sb.WriteByte('\n')
		}
	}
	allEmitted := sb.String()

	tierParam := bp.Spec.XRD.Parameters["tier"]
	tierPreserved := tierParam.Default == "standard" && strings.Contains(allEmitted, "standard")
	if !tierPreserved && !hasDefaultDrop(report, "tier") {
		t.Errorf("inline default \"standard\" for tier was silently dropped (Default=%q, Drops=%+v)", tierParam.Default, report.Drops)
	}

	replicasParam := bp.Spec.XRD.Parameters["replicas"]
	replicasPreserved := replicasParam.Default == "2" && strings.Contains(allEmitted, "2")
	if !replicasPreserved && !hasDefaultDrop(report, "replicas") {
		t.Errorf("inline default \"2\" for replicas was silently dropped (Default=%q, Drops=%+v)", replicasParam.Default, report.Drops)
	}

	// 2. Conflicting XRD default vs inline default, and non-scalar fallback expression:
	//    must not be silently dropped.
	conflictManifest := `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xapps.example.org
spec:
  group: example.org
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
                mode:
                  type: string
                  default: fast
                host:
                  type: string
---
apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xapps.example.org
spec:
  compositeTypeRef:
    apiVersion: example.org/v1alpha1
    kind: XApp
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
            {{- $spec := .observed.composite.resource.spec }}
            {{- $xr := .observed.composite.resource.metadata.name }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: app-cm
              annotations:
                crossplane.io/composition-resource-name: cm
            data:
              mode: '{{ $spec.mode | default "safe" }}'
              host: '{{ default (printf "%s-host" $xr) $spec.host }}'
`
	bp2, report2, err := Adopt([]byte(conflictManifest), Options{})
	if err != nil {
		t.Fatalf("Adopt(conflictManifest) failed: %v", err)
	}
	if bp2.Spec.XRD.Parameters["mode"].Default != "fast" {
		t.Errorf("XRD default for mode = %q, want %q", bp2.Spec.XRD.Parameters["mode"].Default, "fast")
	}
	if !hasDefaultDrop(report2, "mode") {
		t.Errorf("conflicting inline default \"safe\" for mode was silently dropped (Drops=%+v)", report2.Drops)
	}
	if !hasDefaultDrop(report2, "host") {
		t.Errorf("non-scalar inline default for host was silently dropped (Drops=%+v)", report2.Drops)
	}
}

func TestCF514_InlineParamDefaultAllPositionsAndNested(t *testing.T) {
	manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xapps.example.org
spec:
  group: example.org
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
                env:
                  type: string
                secretNs:
                  type: string
                replicas:
                  type: integer
                enabled:
                  type: boolean
                cluster:
                  type: object
                  properties:
                    tier:
                      type: string
---
apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xapps.example.org
spec:
  compositeTypeRef:
    apiVersion: example.org/v1alpha1
    kind: XApp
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
            {{- $spec := .observed.composite.resource.spec }}
            apiVersion: apps/v1
            kind: Deployment
            metadata:
              name: app-deploy
              annotations:
                crossplane.io/composition-resource-name: deploy
                example.org/env: '{{ ($spec.env | default "dev") | quote }}'
            spec:
              replicas: {{ default 3 $spec.replicas }}
              paused: {{ $spec.enabled | default false }}
              template:
                spec:
                  containers:
                    - name: app
                      image: nginx:1.25
                      env:
                        - name: CLUSTER_TIER
                          value: '{{ $spec.cluster.tier | default "standard" }}'
            ---
            apiVersion: s3.aws.upbound.io/v1beta1
            kind: Bucket
            metadata:
              name: app-bucket
              annotations:
                crossplane.io/composition-resource-name: bucket
            spec:
              forProvider:
                region: us-east-1
              writeConnectionSecretToRef:
                name: bucket-conn
                namespace: '{{ default "default" $spec.secretNs }}'
`
	bp, report, err := Adopt([]byte(manifest), Options{
		DefaultProviderRef: "xpkg.upbound.io/upbound/provider-aws-s3:v1.14.0",
	})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if err := bp.Validate(); err != nil {
		t.Fatalf("bp.Validate failed: %v", err)
	}
	for _, d := range report.Drops {
		if strings.Contains(strings.ToLower(d.Reason), "default") {
			t.Errorf("unexpected default drop: %+v", d)
		}
	}

	wantDefaults := map[string]string{
		"env":      "dev",
		"secretNs": "default",
		"replicas": "3",
		"enabled":  "false",
	}
	for k, want := range wantDefaults {
		if got := bp.Spec.XRD.Parameters[k].Default; got != want {
			t.Errorf("parameter %q Default = %q, want %q", k, got, want)
		}
	}
	clusterTier := bp.Spec.XRD.Parameters["cluster"].Properties["tier"]
	if clusterTier.Default != "standard" {
		t.Errorf("cluster.tier Default = %q, want %q", clusterTier.Default, "standard")
	}

	kinds, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}
	bucketCRD, err := schema.ParseCRDs([][]byte{[]byte(`apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: buckets.s3.aws.upbound.io
spec:
  group: s3.aws.upbound.io
  names:
    kind: Bucket
    plural: buckets
    categories: ["crossplane", "managed"]
  scope: Namespaced
  versions:
    - name: v1beta1
      served: true
      storage: true
      schema:
        openAPIV3Schema:
          type: object
          properties:
            spec:
              type: object
              properties:
                writeConnectionSecretToRef:
                  type: object
                  properties:
                    name:
                      type: string
                    namespace:
                      type: string
                forProvider:
                  type: object
                  properties:
                    region:
                      type: string
`)})
	if err != nil {
		t.Fatalf("schema.ParseCRDs: %v", err)
	}
	kinds = append(kinds, bucketCRD...)
	outputs, err := emit.Generate(bp, kinds, "")
	if err != nil {
		t.Fatalf("emit.Generate failed: %v", err)
	}
	var xrdBody string
	for _, o := range outputs {
		if o.Path == "xrds/xapps.example.org.yaml" {
			xrdBody = string(o.Body)
		}
	}
	for _, needle := range []string{`default: 'dev'`, `default: 'default'`, `default: 3`, `default: false`, `default: 'standard'`} {
		if !strings.Contains(xrdBody, needle) {
			t.Errorf("emitted XRD missing %s:\n%s", needle, xrdBody)
		}
	}

	// Slice elements with inline defaults in combined XRD+Composition.
	sliceManifest := `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xwidgets.example.org
spec:
  group: example.org
  names:
    kind: XWidget
    plural: xwidgets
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
                arg1:
                  type: string
                arg2:
                  type: string
---
apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xwidgets.example.org
spec:
  compositeTypeRef:
    apiVersion: example.org/v1alpha1
    kind: XWidget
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
            {{- $spec := .observed.composite.resource.spec }}
            apiVersion: example.org/v1alpha1
            kind: CustomWidget
            metadata:
              annotations:
                crossplane.io/composition-resource-name: widget
            spec:
              forProvider:
                items:
                  - '{{ $spec.arg1 | default "serve" }}'
                  - '{{ default "--verbose" (index $spec "arg2") }}'
`
	sliceBP, sliceReport, err := Adopt([]byte(sliceManifest), Options{})
	if err != nil {
		t.Fatalf("Adopt(sliceManifest) failed: %v", err)
	}
	if err := sliceBP.Validate(); err != nil {
		t.Fatalf("sliceBP.Validate failed: %v", err)
	}
	for _, d := range sliceReport.Drops {
		if strings.Contains(strings.ToLower(d.Reason), "default") {
			t.Errorf("unexpected default drop for sliceManifest: %+v", d)
		}
	}
	if got := sliceBP.Spec.XRD.Parameters["arg1"].Default; got != "serve" {
		t.Errorf("arg1 Default = %q, want %q", got, "serve")
	}
	if got := sliceBP.Spec.XRD.Parameters["arg2"].Default; got != "--verbose" {
		t.Errorf("arg2 Default = %q, want %q", got, "--verbose")
	}
}

func TestCF514_InlineParamDefaultConflictsAndCompatibility(t *testing.T) {
	hasDefaultDrop := func(report *LossReport, needle string) bool {
		if report == nil {
			return false
		}
		for _, d := range report.Drops {
			joined := strings.ToLower(d.Path + " " + d.Reason)
			if strings.Contains(joined, strings.ToLower(needle)) && strings.Contains(joined, "default") {
				return true
			}
		}
		return false
	}

	manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xapps.example.org
spec:
  group: example.org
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
                agreed:
                  type: string
                matchedXrd:
                  type: string
                  default: prod
                conflictingWires:
                  type: string
                barePeer:
                  type: string
                hasKeyPeer:
                  type: string
                rawPeer:
                  type: string
                badInt:
                  type: integer
                enumMismatch:
                  type: string
                  enum: ["small", "large"]
                emptyDef:
                  type: string
---
apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xapps.example.org
spec:
  compositeTypeRef:
    apiVersion: example.org/v1alpha1
    kind: XApp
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
            {{- $spec := .observed.composite.resource.spec }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: app-cm
              annotations:
                crossplane.io/composition-resource-name: cm
            data:
              agreed1: '{{ $spec.agreed | default "alpha" }}'
              agreed2: '{{ default "alpha" $spec.agreed }}'
              matched: '{{ $spec.matchedXrd | default "prod" }}'
              cw1: '{{ $spec.conflictingWires | default "one" }}'
              cw2: '{{ $spec.conflictingWires | default "two" }}'
              bp1: '{{ $spec.barePeer | default "fallback" }}'
              bp2: '{{ $spec.barePeer | quote }}'
              hk1: '{{ $spec.hasKeyPeer | default "fallback" }}'
              {{- if hasKey $spec "hasKeyPeer" }}
              hk2: "present"
              {{- end }}
              rp1: '{{ $spec.rawPeer | default "fallback" }}'
              rp2: '{{ printf "%s-suffix" $spec.rawPeer }}'
              bi: '{{ $spec.badInt | default "notAnInt" }}'
              em: '{{ $spec.enumMismatch | default "medium" }}'
              ed: '{{ $spec.emptyDef | default "" }}'
`
	bp, report, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if err := bp.Validate(); err != nil {
		t.Fatalf("bp.Validate failed: %v", err)
	}

	if got := bp.Spec.XRD.Parameters["agreed"].Default; got != "alpha" {
		t.Errorf("agreed Default = %q, want %q", got, "alpha")
	}
	if hasDefaultDrop(report, "agreed") {
		t.Errorf("agreed should not report a default drop: %+v", report.Drops)
	}
	if got := bp.Spec.XRD.Parameters["matchedXrd"].Default; got != "prod" {
		t.Errorf("matchedXrd Default = %q, want %q", got, "prod")
	}
	if hasDefaultDrop(report, "matchedXrd") {
		t.Errorf("matchedXrd should not report a default drop: %+v", report.Drops)
	}

	for _, name := range []string{"conflictingWires", "barePeer", "hasKeyPeer", "rawPeer", "badInt", "enumMismatch", "emptyDef"} {
		if got := bp.Spec.XRD.Parameters[name].Default; got != "" {
			t.Errorf("parameter %q Default = %q, want empty", name, got)
		}
		if !hasDefaultDrop(report, name) {
			t.Errorf("expected LossReport default drop for %q, got Drops=%+v", name, report.Drops)
		}
	}
}

func TestCF514_XRDlessLossReportAccuracy(t *testing.T) {
	manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xapps.example.org
spec:
  compositeTypeRef:
    apiVersion: example.org/v1alpha1
    kind: XApp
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
            {{- $spec := .observed.composite.resource.spec }}
            {{- $xr := .observed.composite.resource.metadata.name }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: app-cm
              annotations:
                crossplane.io/composition-resource-name: cm
            data:
              tier: '{{ $spec.tier | default "standard" }}'
              host: '{{ default (printf "%s-host" $xr) $spec.host }}'
`
	bp, report, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if err := bp.Validate(); err != nil {
		t.Fatalf("bp.Validate failed: %v", err)
	}

	tier := bp.Spec.XRD.Parameters["tier"]
	if tier.Default != "standard" || tier.Required {
		t.Errorf("tier = %+v, want Required:false Default:\"standard\"", tier)
	}
	host := bp.Spec.XRD.Parameters["host"]
	if host.Default != "" || host.Required {
		t.Errorf("host = %+v, want Required:false Default:\"\"", host)
	}

	var tierXRDReason, hostXRDReason, hostFieldReason string
	for _, d := range report.Drops {
		switch d.Path {
		case "xrd.parameters.tier":
			tierXRDReason = d.Reason
		case "xrd.parameters.host":
			hostXRDReason = d.Reason
		case "resource.cm.fields.data[host]":
			hostFieldReason = d.Reason
		}
	}
	if tierXRDReason == "" {
		t.Fatalf("expected xrd.parameters.tier entry in LossReport, got %+v", report.Drops)
	}
	if strings.Contains(tierXRDReason, "default") {
		t.Errorf("xrd.parameters.tier must not claim default was unrecovered when Default=\"standard\": %q", tierXRDReason)
	}
	if !strings.Contains(hostXRDReason, "default") {
		t.Errorf("xrd.parameters.host must report unrecovered default: %q", hostXRDReason)
	}
	if !strings.Contains(hostFieldReason, "default") || !strings.Contains(hostFieldReason, "host") {
		t.Errorf("expected resource.cm.fields.data[host] to report dropped inline default: %q", hostFieldReason)
	}
}
