// internal/adopt/cf551_test.go
package adopt

import (
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
)

func TestCF551_UnknownObservedResourcesPreservedAsRaw(t *testing.T) {
	manifest := `apiVersion: apiextensions.k8s.io/v1
kind: Composition
metadata:
  name: test-cf551
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XTest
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
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: {{ $xr }}-cm
              annotations:
                {{ setResourceNameAnnotation "cm" }}
                example.com/ghost: {{ .observed.resources.ghost.resource.status.atProvider.arn }}
            data:
              ghostStatus: {{ .observed.resources.ghost.resource.status.atProvider.val }}
              forwardStatus: {{ .observed.resources.later.resource.status.atProvider.arn }}
              selfStatus: {{ .observed.resources.cm.resource.status.atProvider.val }}
              loopedStatus: {{ .observed.resources.workers.resource.status.atProvider.id }}
            ---
            apiVersion: apps/v1
            kind: Deployment
            metadata:
              name: {{ $xr }}-app
              annotations:
                {{ setResourceNameAnnotation "app" }}
            spec:
              selector:
                matchLabels:
                  app: test
              template:
                metadata:
                  labels:
                    app: test
                spec:
                  containers:
                    - name: web
                      image: nginx:1.27
                      args:
                        - {{ .observed.resources.ghostArr.resource.status.atProvider.id }}
            ---
            {{- range $i := until (int $spec.count) }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: {{ printf "%s-%d" .observed.resources.ghostLoop.resource.metadata.name $i }}
              annotations:
                {{ setResourceNameAnnotation (printf "workers-%d" $i) }}
            data:
              idx: "{{ $i }}"
            {{- end }}
            ---
            apiVersion: sqs.aws.m.upbound.io/v1beta1
            kind: Queue
            metadata:
              annotations:
                {{ setResourceNameAnnotation "later" }}
            spec:
              forProvider:
                region: eu-north-1
`

	bp, _, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if err := bp.Validate(); err != nil {
		t.Fatalf("adopted blueprint failed Validate: %v", err)
	}

	cm := bp.ResourceNamed("cm")
	if cm == nil {
		t.Fatal("cm resource missing")
	}
	// Unknown resource in annotation must stay raw
	if got := cm.Annotations["example.com/ghost"]; got.From != "" || got.Raw == "" {
		t.Errorf("cm annotation ghost = %+v, want Raw preserved and From empty", got)
	}
	// Unknown resource in scalar field must stay raw
	if got := cm.Fields["data[ghostStatus]"]; got.From != "" || got.Raw == "" {
		t.Errorf("cm data[ghostStatus] = %+v, want Raw preserved and From empty", got)
	}
	// Self-reference must stay raw
	if got := cm.Fields["data[selfStatus]"]; got.From != "" || got.Raw == "" {
		t.Errorf("cm data[selfStatus] = %+v, want Raw preserved and From empty", got)
	}
	// Looped resource reference must stay raw
	if got := cm.Fields["data[loopedStatus]"]; got.From != "" || got.Raw == "" {
		t.Errorf("cm data[loopedStatus] = %+v, want Raw preserved and From empty", got)
	}
	// Valid forward reference to declared unlooped resource "later" must still promote to From
	if got := cm.Fields["data[forwardStatus]"]; got != (blueprint.Field{From: "resources.later.status.atProvider.arn"}) {
		t.Errorf("cm data[forwardStatus] = %+v, want From: resources.later.status.atProvider.arn", got)
	}

	app := bp.ResourceNamed("app")
	if app == nil {
		t.Fatal("app resource missing")
	}
	// Unknown resource in array field must stay raw
	if got := app.Fields["spec.template.spec.containers[0].args[0]"]; got.From != "" || got.Raw == "" {
		t.Errorf("app containers[0].args[0] = %+v, want Raw preserved and From empty", got)
	}

	workers := bp.ResourceNamed("workers")
	if workers == nil {
		t.Fatal("workers resource missing")
	}
	if workers.ForEach != "params.count" {
		t.Errorf("workers.ForEach = %q, want params.count", workers.ForEach)
	}
	// Unknown resource in looped metadata.name printf must stay raw
	if got := workers.Fields["metadata.name"]; got.From != "" || got.Raw == "" {
		t.Errorf("workers metadata.name = %+v, want Raw preserved and From empty", got)
	}
}

func TestCF551_ObservedResourceEdgeCases(t *testing.T) {
	manifest := `apiVersion: apiextensions.k8s.io/v1
kind: Composition
metadata:
  name: test-cf551-edge
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XTest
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
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: {{ $xr }}-cm
              annotations:
                {{ setResourceNameAnnotation "cm" }}
                example.com/valid-status: {{ .observed.resources.My_Queue.resource.status.atProvider.arn }}
                example.com/valid-meta: {{ .observed.resources.My_Queue.resource.metadata.name }}
                example.com/bad-meta: {{ .observed.resources.My_Queue.resource.metadata.uid }}
                example.com/snake-status: {{ .observed.resources.My_Queue.resource.status.atProvider.bad_snake }}
                example.com/self-ann: {{ .observed.resources.cm.resource.metadata.name }}
                example.com/looped-ann: {{ .observed.resources.workers.resource.metadata.name }}
            data:
              snakeStatus: {{ .observed.resources.My_Queue.resource.status.atProvider.bad_snake }}
              kebabStatus: {{ .observed.resources.My_Queue.resource.status.atProvider.bad-kebab }}
              metaUid: {{ .observed.resources.My_Queue.resource.metadata.uid }}
              validMeta: {{ .observed.resources.My_Queue.resource.metadata.name }}
            ---
            {{- range $i := until (int $spec.count) }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: {{ printf "%s-%d" (index .observed.resources "My_Queue").resource.metadata.name $i }}
              annotations:
                {{ setResourceNameAnnotation (printf "workers-%d" $i) }}
            data:
              idx: "{{ $i }}"
            {{- end }}
            ---
            {{- range $i := until (int $spec.count) }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: {{ printf "%s-%d" .observed.resources.selfLoop.resource.metadata.name $i }}
              annotations:
                {{ setResourceNameAnnotation (printf "selfLoop-%d" $i) }}
            data:
              idx: "{{ $i }}"
            {{- end }}
            ---
            {{- range $i := until (int $spec.count) }}
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: {{ printf "%s-%d" .observed.resources.workers.resource.metadata.name $i }}
              annotations:
                {{ setResourceNameAnnotation (printf "loopTarget-%d" $i) }}
            data:
              idx: "{{ $i }}"
            {{- end }}
            ---
            apiVersion: sqs.aws.m.upbound.io/v1beta1
            kind: Queue
            metadata:
              annotations:
                {{ setResourceNameAnnotation "My_Queue" }}
            spec:
              forProvider:
                region: eu-north-1
`

	bp, _, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	if err := bp.Validate(); err != nil {
		t.Fatalf("adopted blueprint failed Validate: %v", err)
	}

	cm := bp.ResourceNamed("cm")
	if cm == nil {
		t.Fatal("cm resource missing")
	}
	if got := cm.Annotations["example.com/valid-status"]; got != (blueprint.Field{From: "resources.my-queue.status.atProvider.arn"}) {
		t.Errorf("valid-status = %+v, want From: resources.my-queue.status.atProvider.arn", got)
	}
	if got := cm.Annotations["example.com/valid-meta"]; got != (blueprint.Field{From: "resources.my-queue.metadata.name"}) {
		t.Errorf("valid-meta = %+v, want From: resources.my-queue.metadata.name", got)
	}
	for _, annKey := range []string{"example.com/bad-meta", "example.com/snake-status", "example.com/self-ann", "example.com/looped-ann"} {
		if got := cm.Annotations[annKey]; got.From != "" || got.Raw == "" {
			t.Errorf("annotation %s = %+v, want Raw preserved and From empty", annKey, got)
		}
	}
	for _, fieldKey := range []string{"data[snakeStatus]", "data[kebabStatus]", "data[metaUid]"} {
		if got := cm.Fields[fieldKey]; got.From != "" || got.Raw == "" {
			t.Errorf("field %s = %+v, want Raw preserved and From empty", fieldKey, got)
		}
	}
	if got := cm.Fields["data[validMeta]"]; got != (blueprint.Field{From: "resources.my-queue.metadata.name"}) {
		t.Errorf("data[validMeta] = %+v, want From: resources.my-queue.metadata.name", got)
	}

	workers := bp.ResourceNamed("workers")
	if workers == nil {
		t.Fatal("workers resource missing")
	}
	if got := workers.Fields["metadata.name"]; got != (blueprint.Field{From: "resources.my-queue.metadata.name"}) {
		t.Errorf("workers metadata.name = %+v, want From: resources.my-queue.metadata.name", got)
	}

	selfLoop := bp.ResourceNamed("selfloop")
	if selfLoop == nil {
		t.Fatal("selfloop resource missing")
	}
	if got := selfLoop.Fields["metadata.name"]; got.From != "" || got.Raw == "" {
		t.Errorf("selfloop metadata.name = %+v, want Raw preserved and From empty", got)
	}

	loopTarget := bp.ResourceNamed("looptarget")
	if loopTarget == nil {
		t.Fatal("looptarget resource missing")
	}
	if got := loopTarget.Fields["metadata.name"]; got.From != "" || got.Raw == "" {
		t.Errorf("looptarget metadata.name = %+v, want Raw preserved and From empty", got)
	}
}
