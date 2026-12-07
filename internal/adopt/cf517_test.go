package adopt

import (
	"testing"

	"github.com/koorikla/compositionfactory/internal/emit"
	"github.com/koorikla/compositionfactory/internal/schema/k8s"
)

func TestCF517_LoopedXRNonResourceRefPreservedAsRaw(t *testing.T) {
	manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: test-looped-xr-nonresource-ref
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
            {{- $spec := .observed.composite.resource.spec -}}
            {{- range $i := until (int $spec.count) }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ printf "%s-assets-%d" $xr $i }}'
              annotations:
                crossplane.io/composition-resource-name: '{{ printf "cm-%d" $i }}'
            ---
            {{- end }}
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
	f, ok := cm.Fields["metadata.name"]
	if !ok {
		t.Fatalf("metadata.name missing from cm.Fields: %+v", cm.Fields)
	}
	wantRaw := `{{ printf "%s-assets-%d" $xr $i }}`
	if f.From != "" || f.Raw != wantRaw {
		t.Errorf("cm metadata.name = %+v, want {From: \"\", Raw: %q}", f, wantRaw)
	}
}

func TestCF517_LoopedXRResourceRefForwardBackwardAndInvalid(t *testing.T) {
	manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: test-looped-xr-ref-targets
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
              name: '{{ printf "%s-dep-%d" $xr $i }}'
              annotations:
                crossplane.io/composition-resource-name: '{{ printf "front-cm-%d" $i }}'
            ---
            {{- end }}
            {{- range $i := until (int $spec.count) }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ printf "%s-other-loop-%d" $xr $i }}'
              annotations:
                crossplane.io/composition-resource-name: '{{ printf "looped-ref-cm-%d" $i }}'
            ---
            {{- end }}
            {{- range $i := until (int $spec.count) }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ printf "%s-other-loop-%d" $xr $i }}'
              annotations:
                crossplane.io/composition-resource-name: '{{ printf "other-loop-%d" $i }}'
            ---
            {{- end }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ $xr }}-dep'
              annotations:
                crossplane.io/composition-resource-name: dep
            ---
            {{- range $i := until (int $spec.count) }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ printf "%s-dep-%d" $xr $i }}'
              annotations:
                crossplane.io/composition-resource-name: '{{ printf "back-cm-%d" $i }}'
            ---
            {{- end }}
            {{- range $i := until (int $spec.count) }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ printf "%s-assets-%d" $xr $i }}'
              annotations:
                crossplane.io/composition-resource-name: '{{ printf "nonref-cm-%d" $i }}'
            ---
            {{- end }}
            {{- range $i := until (int $spec.count) }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ printf "%s-self-cm-%d" .observed.composite.resource.metadata.name $i }}'
              annotations:
                crossplane.io/composition-resource-name: '{{ printf "self-cm-%d" $i }}'
            ---
            {{- end }}
            {{- range $i := until (int $spec.count) }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ printf "%s-self-cm-2-%d" $xr $i }}'
              annotations:
                crossplane.io/composition-resource-name: '{{ printf "self-cm-%d" $i }}'
            ---
            {{- end }}
`

	bp, _, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if err := bp.Validate(); err != nil {
		t.Fatalf("bp.Validate() failed: %v", err)
	}

	for _, name := range []string{"front-cm", "back-cm"} {
		res := bp.ResourceNamed(name)
		if res == nil {
			t.Fatalf("%s resource not found", name)
		}
		if f := res.Fields["metadata.name"]; f.From != "resources.dep.metadata.name" {
			t.Errorf("%s metadata.name = %+v, want From: resources.dep.metadata.name", name, f)
		}
	}

	loopedRef := bp.ResourceNamed("looped-ref-cm")
	if loopedRef == nil {
		t.Fatalf("looped-ref-cm resource not found")
	}
	if f := loopedRef.Fields["metadata.name"]; f.From != "" || f.Raw != `{{ printf "%s-other-loop-%d" $xr $i }}` {
		t.Errorf("looped-ref-cm metadata.name = %+v, want Raw", f)
	}

	nonRef := bp.ResourceNamed("nonref-cm")
	if nonRef == nil {
		t.Fatalf("nonref-cm resource not found")
	}
	if f := nonRef.Fields["metadata.name"]; f.From != "" || f.Raw != `{{ printf "%s-assets-%d" $xr $i }}` {
		t.Errorf("nonref-cm metadata.name = %+v, want Raw", f)
	}

	selfRef := bp.ResourceNamed("self-cm-2")
	if selfRef == nil {
		t.Fatalf("self-cm-2 resource not found")
	}
	if f := selfRef.Fields["metadata.name"]; f.From != "" || f.Raw != `{{ printf "%s-self-cm-2-%d" $xr $i }}` {
		t.Errorf("self-cm-2 metadata.name = %+v, want Raw", f)
	}
}

func TestCF517_LoopedXRNonResourceRefRoundTrip(t *testing.T) {
	manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: test-looped-xr-nonresource-rt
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
            {{- $spec := .observed.composite.resource.spec -}}
            {{- range $i := until (int $spec.count) }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: '{{ printf "%s-assets-%d" $xr $i }}'
              annotations:
                crossplane.io/composition-resource-name: '{{ printf "cm-%d" $i }}'
            ---
            {{- end }}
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
	if f := cm.Fields["metadata.name"]; f.From != "" || f.Raw == "" {
		t.Errorf("round-trip metadata.name = %+v, want non-empty Raw and empty From", f)
	}
}
