// internal/adopt/cf563_test.go
package adopt

import (
	"strings"
	"testing"
)

func TestCF563_UnsupportedRangeLoopRecordsLossDrop(t *testing.T) {
	cases := []struct {
		name     string
		template string
	}{
		{
			name: "untilStep range loop in same chunk",
			template: `{{- range $i := untilStep 0 2 1 }}
apiVersion: v1
kind: ConfigMap
metadata:
  name: worker-{{ $i }}
  annotations:
    {{ setResourceNameAnnotation (printf "worker-%v" $i) }}
data:
  idx: "{{ $i }}"
{{- end }}`,
		},
		{
			name: "untilStep range loop across document separator",
			template: `{{- range $i := untilStep 0 2 1 }}
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: worker-{{ $i }}
  annotations:
    {{ setResourceNameAnnotation (printf "worker-%v" $i) }}
data:
  idx: "{{ $i }}"
{{- end }}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xworkers.platform.example.org
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XWorker
  mode: Pipeline
  pipeline:
    - step: render-templates
      functionRef:
        name: function-go-templating
      input:
        apiVersion: gotemplating.fn.crossplane.io/v1beta1
        kind: GoTemplate
        source: Inline
        inline:
          template: |
` + indentYAML(tc.template, 12)

			bp, report, err := Adopt([]byte(manifest), Options{})
			if err != nil {
				t.Fatalf("Adopt failed: %v", err)
			}
			if len(bp.Spec.Resources) == 0 {
				t.Fatalf("expected adopted resource, got 0")
			}
			res := bp.Spec.Resources[0]
			if res.ForEach != "" {
				t.Errorf("expected empty ForEach for unsupported untilStep range loop, got %q", res.ForEach)
			}

			foundRangeDrop := false
			for _, d := range report.Drops {
				if strings.Contains(strings.ToLower(d.Reason), "range") || strings.Contains(d.Path, "forEach") {
					foundRangeDrop = true
					break
				}
			}
			if !foundRangeDrop {
				t.Fatalf("expected LossReport drop recording stripped unsupported range loop, got drops: %+v", report.Drops)
			}
		})
	}
}

func indentYAML(s string, spaces int) string {
	pad := strings.Repeat(" ", spaces)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = pad + l
		}
	}
	return strings.Join(lines, "\n")
}

func TestCF563_RangeLoopContractCases(t *testing.T) {
	wrapComp := func(tmpl string) string {
		return `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: xworkers.platform.example.org
spec:
  compositeTypeRef:
    apiVersion: platform.example.org/v1alpha1
    kind: XWorker
  mode: Pipeline
  pipeline:
    - step: render-templates
      functionRef:
        name: function-go-templating
      input:
        apiVersion: gotemplating.fn.crossplane.io/v1beta1
        kind: GoTemplate
        source: Inline
        inline:
          template: |
` + indentYAML(tmpl, 12)
	}

	t.Run("supported range loops produce no drops", func(t *testing.T) {
		cases := []struct {
			name        string
			template    string
			wantForEach string
			resIdx      int
		}{
			{
				name: "params loop",
				template: `{{- range $i := until (int $spec.count) }}
apiVersion: v1
kind: ConfigMap
metadata:
  name: worker-{{ $i }}
  annotations:
    {{ setResourceNameAnnotation (printf "worker-%d" $i) }}
data:
  idx: "{{ $i }}"
{{- end }}`,
				wantForEach: "params.count",
				resIdx:      0,
			},
			{
				name: "env loop",
				template: `{{- range $i := until (int $env.count) }}
apiVersion: v1
kind: ConfigMap
metadata:
  name: worker-{{ $i }}
  annotations:
    {{ setResourceNameAnnotation (printf "worker-%d" $i) }}
data:
  idx: "{{ $i }}"
{{- end }}`,
				wantForEach: "env.count",
				resIdx:      0,
			},
			{
				name: "resource status loop",
				template: `apiVersion: v1
kind: ConfigMap
metadata:
  name: main-cm
  annotations:
    {{ setResourceNameAnnotation "main" }}
data:
  count: "2"
---
{{- range $i := until (int .observed.resources.main.resource.status.count) }}
apiVersion: v1
kind: ConfigMap
metadata:
  name: worker-{{ $i }}
  annotations:
    {{ setResourceNameAnnotation (printf "worker-%d" $i) }}
data:
  idx: "{{ $i }}"
{{- end }}`,
				wantForEach: "resources.main.status.count",
				resIdx:      1,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				bp, report, err := Adopt([]byte(wrapComp(tc.template)), Options{})
				if err != nil {
					t.Fatalf("Adopt failed: %v", err)
				}
				if len(bp.Spec.Resources) <= tc.resIdx {
					t.Fatalf("expected at least %d resources, got %d", tc.resIdx+1, len(bp.Spec.Resources))
				}
				if got := bp.Spec.Resources[tc.resIdx].ForEach; got != tc.wantForEach {
					t.Errorf("ForEach = %q, want %q", got, tc.wantForEach)
				}
				for _, d := range report.Drops {
					if strings.Contains(d.Path, "forEach") || strings.Contains(strings.ToLower(d.Reason), "range") {
						t.Errorf("unexpected forEach/range LossReport drop for supported range loop: %+v", d)
					}
				}
			})
		}
	})

	t.Run("nested param range loop keeps single existing drop", func(t *testing.T) {
		tmpl := `{{- range $i := until (int $spec.cluster.count) }}
apiVersion: v1
kind: ConfigMap
metadata:
  name: worker-{{ $i }}
  annotations:
    {{ setResourceNameAnnotation (printf "worker-%d" $i) }}
data:
  idx: "{{ $i }}"
{{- end }}`
		bp, report, err := Adopt([]byte(wrapComp(tmpl)), Options{})
		if err != nil {
			t.Fatalf("Adopt failed: %v", err)
		}
		if len(bp.Spec.Resources) == 0 {
			t.Fatalf("expected adopted resource, got 0")
		}
		if bp.Spec.Resources[0].ForEach != "" {
			t.Errorf("expected empty ForEach, got %q", bp.Spec.Resources[0].ForEach)
		}
		var forEachDrops []Drop
		for _, d := range report.Drops {
			if strings.Contains(d.Path, "forEach") || strings.Contains(strings.ToLower(d.Reason), "range") {
				forEachDrops = append(forEachDrops, d)
			}
		}
		if len(forEachDrops) != 1 {
			t.Fatalf("expected exactly 1 forEach/range LossReport drop (no duplicate), got %d: %+v", len(forEachDrops), forEachDrops)
		}
		if !strings.Contains(forEachDrops[0].Reason, "cluster.count") {
			t.Errorf("expected existing nested param reason mentioning cluster.count, got %+v", forEachDrops[0])
		}
	})

	t.Run("unsupported inline range inside resource body records drop", func(t *testing.T) {
		tmpl := `apiVersion: v1
kind: ConfigMap
metadata:
  name: worker
  annotations:
    {{ setResourceNameAnnotation "worker" }}
data:
{{- range $i := untilStep 0 2 1 }}
  idx: "{{ $i }}"
{{- end }}`
		bp, report, err := Adopt([]byte(wrapComp(tmpl)), Options{})
		if err != nil {
			t.Fatalf("Adopt failed: %v", err)
		}
		if len(bp.Spec.Resources) == 0 {
			t.Fatalf("expected adopted resource, got 0")
		}
		if bp.Spec.Resources[0].ForEach != "" {
			t.Errorf("expected empty ForEach, got %q", bp.Spec.Resources[0].ForEach)
		}
		if len(report.Drops) != 1 {
			t.Fatalf("expected 1 LossReport drop, got %+v", report.Drops)
		}
		d := report.Drops[0]
		if d.Path != "template.forEach" || !strings.Contains(d.Reason, "untilStep 0 2 1") {
			t.Errorf("unexpected drop: %+v", d)
		}
	})

	t.Run("unsupported range with right whitespace trim records clean directive", func(t *testing.T) {
		tmpl := `{{- range $i := untilStep 0 2 1 -}}
apiVersion: v1
kind: ConfigMap
metadata:
  name: worker-{{ $i }}
  annotations:
    {{ setResourceNameAnnotation (printf "worker-%v" $i) }}
data:
  idx: "{{ $i }}"
{{- end }}`
		_, report, err := Adopt([]byte(wrapComp(tmpl)), Options{})
		if err != nil {
			t.Fatalf("Adopt failed: %v", err)
		}
		if len(report.Drops) != 1 {
			t.Fatalf("expected 1 LossReport drop, got %+v", report.Drops)
		}
		d := report.Drops[0]
		if d.Path != "template.forEach" || !strings.Contains(d.Reason, `"range $i := untilStep 0 2 1"`) {
			t.Errorf("unexpected drop: %+v", d)
		}
	})
}
