package adopt

import (
	"testing"

	"github.com/koorikla/compositionfactory/internal/emit"
	"github.com/koorikla/compositionfactory/internal/schema/k8s"
)

func TestAdoptGoTemplate_XRNonResourceRefPreservedAsRaw(t *testing.T) {
	manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: test-xr-nonresource-ref
spec:
  compositeTypeRef:
    apiVersion: example.org/v1alpha1
    kind: XBucket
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
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ $xr }}-cm'
              annotations:
                crossplane.io/composition-resource-name: cm
                example.com/bucket: '{{ $xr }}-ann-bucket'
                example.com/suite: '{{ printf "%s-ann-suite" $xr }}'
              labels:
                app.kubernetes.io/part-of: '{{ printf "%s-suite" $xr }}'
            data:
              bucket: '{{ $xr }}-assets'
              items:
                - '{{ $xr }}-item'
                - '{{ printf "%s-other" $xr }}'
`

	bp, _, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if err := bp.Validate(); err != nil {
		t.Fatalf("bp.Validate() failed: %v", err)
	}

	cm := bp.ResourceNamed("cm")
	if cm == nil {
		t.Fatalf("cm resource not found in %+v", bp.Spec.Resources)
	}

	wantFields := map[string]string{
		"data[bucket]": "{{ $xr }}-assets",
		"metadata.labels[app.kubernetes.io/part-of]": `{{ printf "%s-suite" $xr }}`,
		"data[items][0]": "{{ $xr }}-item",
		"data[items][1]": `{{ printf "%s-other" $xr }}`,
	}
	for path, wantRaw := range wantFields {
		f, ok := cm.Fields[path]
		if !ok {
			t.Errorf("field %q missing from cm.Fields: %+v", path, cm.Fields)
			continue
		}
		if f.From != "" || f.Raw != wantRaw {
			t.Errorf("field %q = {From: %q, Raw: %q, Value: %q}, want {From: \"\", Raw: %q}", path, f.From, f.Raw, f.Value, wantRaw)
		}
	}

	wantAnns := map[string]string{
		"example.com/bucket": "{{ $xr }}-ann-bucket",
		"example.com/suite":  `{{ printf "%s-ann-suite" $xr }}`,
	}
	for key, wantRaw := range wantAnns {
		a, ok := cm.Annotations[key]
		if !ok {
			t.Errorf("annotation %q missing from cm.Annotations: %+v", key, cm.Annotations)
			continue
		}
		if a.From != "" || a.Raw != wantRaw {
			t.Errorf("annotation %q = {From: %q, Raw: %q, Value: %q}, want {From: \"\", Raw: %q}", key, a.From, a.Raw, a.Value, wantRaw)
		}
	}
}

func TestAdoptGoTemplate_XRResourceRefForwardAndBackward(t *testing.T) {
	manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: test-xr-resource-ref-order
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
            {{- $xr := .observed.composite.resource.metadata.name -}}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ $xr }}-front'
              annotations:
                crossplane.io/composition-resource-name: front
                example.com/dep: '{{ $xr }}-dep'
                example.com/other: '{{ $xr }}-not-a-resource'
            data:
              depRef: '{{ printf "%s-dep" $xr }}'
              nonRef: '{{ printf "%s-assets" $xr }}'
            ---
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ $xr }}-dep'
              annotations:
                crossplane.io/composition-resource-name: dep
            ---
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ $xr }}-back'
              annotations:
                crossplane.io/composition-resource-name: back
            data:
              depRef: '{{ $xr }}-dep'
              nonRef: '{{ $xr }}-external'
`

	bp, _, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if err := bp.Validate(); err != nil {
		t.Fatalf("bp.Validate() failed: %v", err)
	}

	front := bp.ResourceNamed("front")
	if front == nil {
		t.Fatalf("front resource not found")
	}
	if a := front.Annotations["example.com/dep"]; a.From != "resources.dep.metadata.name" {
		t.Errorf("front annotation dep = %+v, want From: resources.dep.metadata.name", a)
	}
	if a := front.Annotations["example.com/other"]; a.From != "" || a.Raw != "{{ $xr }}-not-a-resource" {
		t.Errorf("front annotation other = %+v, want Raw: {{ $xr }}-not-a-resource", a)
	}
	if f := front.Fields["data[depRef]"]; f.From != "resources.dep.metadata.name" {
		t.Errorf("front data[depRef] = %+v, want From: resources.dep.metadata.name", f)
	}
	if f := front.Fields["data[nonRef]"]; f.From != "" || f.Raw != `{{ printf "%s-assets" $xr }}` {
		t.Errorf("front data[nonRef] = %+v, want Raw", f)
	}

	back := bp.ResourceNamed("back")
	if back == nil {
		t.Fatalf("back resource not found")
	}
	if f := back.Fields["data[depRef]"]; f.From != "resources.dep.metadata.name" {
		t.Errorf("back data[depRef] = %+v, want From: resources.dep.metadata.name", f)
	}
	if f := back.Fields["data[nonRef]"]; f.From != "" || f.Raw != "{{ $xr }}-external" {
		t.Errorf("back data[nonRef] = %+v, want Raw: {{ $xr }}-external", f)
	}
}

func TestAdoptGoTemplate_XRSelfAndLoopedRefPreservedAsRaw(t *testing.T) {
	manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: test-xr-self-and-looped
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
            {{- $xr := .observed.composite.resource.metadata.name -}}
            {{- $spec := .observed.composite.resource.spec -}}
            {{- range $i := until (int $spec.count) }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ printf "%s-worker-%d" $xr $i }}'
              annotations:
                crossplane.io/composition-resource-name: '{{ printf "worker-%d" $i }}'
            ---
            {{- end }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ $xr }}-cm'
              annotations:
                crossplane.io/composition-resource-name: cm
            data:
              selfRef: '{{ $xr }}-cm'
              loopedRef: '{{ $xr }}-worker'
`

	bp, _, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if err := bp.Validate(); err != nil {
		t.Fatalf("bp.Validate() failed: %v", err)
	}

	cm := bp.ResourceNamed("cm")
	if cm == nil {
		t.Fatalf("cm resource not found")
	}
	if f := cm.Fields["data[selfRef]"]; f.From != "" || f.Raw != "{{ $xr }}-cm" {
		t.Errorf("data[selfRef] = %+v, want Raw: {{ $xr }}-cm", f)
	}
	if f := cm.Fields["data[loopedRef]"]; f.From != "" || f.Raw != "{{ $xr }}-worker" {
		t.Errorf("data[loopedRef] = %+v, want Raw: {{ $xr }}-worker", f)
	}
}

func TestAdoptGoTemplate_XRNonResourceRefRoundTrip(t *testing.T) {
	manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: test-xr-nonresource-rt
spec:
  compositeTypeRef:
    apiVersion: example.org/v1alpha1
    kind: XBucket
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
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ $xr }}-cm'
              annotations:
                crossplane.io/composition-resource-name: cm
              labels:
                app.kubernetes.io/part-of: '{{ printf "%s-suite" $xr }}'
            data:
              bucket: '{{ $xr }}-assets'
`

	bp, _, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}

	kinds, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}
	compBytes, err := emit.Composition(bp, kinds)
	if err != nil {
		t.Fatalf("emit.Composition failed: %v", err)
	}

	bp2, _, err := Adopt(compBytes, Options{})
	if err != nil {
		t.Fatalf("re-Adopt failed: %v\nEmitted:\n%s", err, string(compBytes))
	}
	if err := bp2.Validate(); err != nil {
		t.Fatalf("re-adopted bp.Validate() failed: %v", err)
	}

	cm := bp2.ResourceNamed("cm")
	if cm == nil {
		t.Fatalf("cm resource missing after round-trip")
	}
	if f := cm.Fields["data[bucket]"]; f.From != "" || f.Raw == "" {
		t.Errorf("round-trip data[bucket] = %+v, want non-empty Raw and empty From", f)
	}
	if f := cm.Fields["metadata.labels[app.kubernetes.io/part-of]"]; f.From != "" || f.Raw == "" {
		t.Errorf("round-trip label = %+v, want non-empty Raw and empty From", f)
	}
}
