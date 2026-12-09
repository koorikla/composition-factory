package adopt

import (
	"bytes"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/emit"
	"github.com/koorikla/compositionfactory/internal/schema/k8s"
)

func cf529SiblingBlueprint(params map[string]blueprint.Parameter, env map[string]blueprint.EnvironmentKey, saNameFrom string) *blueprint.Blueprint {
	return &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "test-cf529"},
		Spec: blueprint.Spec{
			Emit: &blueprint.Emit{Engine: blueprint.EngineGoTemplating},
			XRD: blueprint.XRD{
				Group:      "platform.example.org",
				Version:    "v1alpha1",
				Kind:       "XApp",
				Plural:     "xapps",
				Scope:      "Namespaced",
				Parameters: params,
			},
			Environment: env,
			Resources: []blueprint.Resource{
				{
					Name:     "sa",
					Kind:     "ServiceAccount",
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"metadata.name":                {From: saNameFrom},
						"automountServiceAccountToken": {Value: "false"},
					},
				},
				{
					Name:     "rb",
					Kind:     "RoleBinding",
					Provider: blueprint.NativeProvider,
					Annotations: map[string]blueprint.Field{
						"example.com/sa": {From: "resources.sa.metadata.name"},
					},
					Fields: map[string]blueprint.Field{
						"roleRef.apiGroup": {Value: "rbac.authorization.k8s.io"},
						"roleRef.kind":     {Value: "Role"},
						"roleRef.name":     {Value: "reader"},
						"subjects[0].kind": {Value: "ServiceAccount"},
						"subjects[0].name": {From: "resources.sa.metadata.name"},
					},
				},
				{
					Name:     "app",
					Kind:     "Deployment",
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"spec.selector.matchLabels":              {Raw: "{app: web}"},
						"spec.template.metadata.labels":          {Raw: "{app: web}"},
						"spec.template.spec.containers[0].name":  {Value: "app"},
						"spec.template.spec.containers[0].image": {Value: "nginx:1.25"},
						"spec.template.spec.serviceAccountName":  {From: "resources.sa.metadata.name"},
					},
				},
				{
					Name:     "sec",
					Kind:     "Secret",
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"data[sa_name]": {From: "resources.sa.metadata.name"},
					},
				},
			},
		},
	}
}

func assertCF529AdoptedSiblingWires(t *testing.T, bp *blueprint.Blueprint, wantSAFrom string) {
	t.Helper()

	sa := bp.ResourceNamed("sa")
	if sa == nil {
		t.Fatalf("sa resource missing from adopted blueprint")
	}
	if got := sa.Fields["metadata.name"]; got.From != wantSAFrom || got.Raw != "" {
		t.Errorf("sa.Fields[metadata.name] = %+v, want From: %q, Raw: \"\"", got, wantSAFrom)
	}

	rb := bp.ResourceNamed("rb")
	if rb == nil {
		t.Fatalf("rb resource missing from adopted blueprint")
	}
	if got := rb.Fields["subjects[0].name"]; got.From != "resources.sa.metadata.name" || got.Raw != "" {
		t.Errorf("rb.Fields[subjects[0].name] = %+v, want From: resources.sa.metadata.name, Raw: \"\"", got)
	}
	if got := rb.Annotations["example.com/sa"]; got.From != "resources.sa.metadata.name" || got.Raw != "" {
		t.Errorf("rb.Annotations[example.com/sa] = %+v, want From: resources.sa.metadata.name, Raw: \"\"", got)
	}

	app := bp.ResourceNamed("app")
	if app == nil {
		t.Fatalf("app resource missing from adopted blueprint")
	}
	if got := app.Fields["spec.template.spec.serviceAccountName"]; got.From != "resources.sa.metadata.name" || got.Raw != "" {
		t.Errorf("app.Fields[spec.template.spec.serviceAccountName] = %+v, want From: resources.sa.metadata.name, Raw: \"\"", got)
	}

	sec := bp.ResourceNamed("sec")
	if sec == nil {
		t.Fatalf("sec resource missing from adopted blueprint")
	}
	if got := sec.Fields["data[sa_name]"]; got.From != "resources.sa.metadata.name" || got.Raw != "" {
		t.Errorf("sec.Fields[data[sa_name]] = %+v, want From: resources.sa.metadata.name, Raw: \"\"", got)
	}
}

func TestCF529_RoundTripOptionalAndEnvMetadataNameTernary(t *testing.T) {
	kinds, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}

	cases := []struct {
		name       string
		params     map[string]blueprint.Parameter
		env        map[string]blueprint.EnvironmentKey
		saNameFrom string
	}{
		{
			name: "optional flat param",
			params: map[string]blueprint.Parameter{
				"saName": {Type: "string"},
			},
			saNameFrom: "params.saName",
		},
		{
			name: "nested optional param (both optional)",
			params: map[string]blueprint.Parameter{
				"naming": {
					Type: "object",
					Properties: map[string]blueprint.Parameter{
						"saName": {Type: "string"},
					},
				},
			},
			saNameFrom: "params.naming.saName",
		},
		{
			name: "nested optional param (required parent, optional leaf)",
			params: map[string]blueprint.Parameter{
				"naming": {
					Type:     "object",
					Required: true,
					Properties: map[string]blueprint.Parameter{
						"saName": {Type: "string"},
					},
				},
			},
			saNameFrom: "params.naming.saName",
		},
		{
			name: "deep nested optional param (3 levels)",
			params: map[string]blueprint.Parameter{
				"app": {
					Type: "object",
					Properties: map[string]blueprint.Parameter{
						"naming": {
							Type: "object",
							Properties: map[string]blueprint.Parameter{
								"saName": {Type: "string"},
							},
						},
					},
				},
			},
			saNameFrom: "params.app.naming.saName",
		},
		{
			name: "un-defaulted env key",
			env: map[string]blueprint.EnvironmentKey{
				"saName": {Type: "string"},
			},
			saNameFrom: "env.saName",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bp := cf529SiblingBlueprint(tc.params, tc.env, tc.saNameFrom)
			if err := bp.Validate(); err != nil {
				t.Fatalf("Validate: %v", err)
			}

			xrdYAML, err := emit.XRD(bp)
			if err != nil {
				t.Fatalf("emit.XRD: %v", err)
			}
			compYAML, err := emit.Composition(bp, kinds)
			if err != nil {
				t.Fatalf("emit.Composition: %v", err)
			}
			fnsYAML, err := emit.Functions(bp)
			if err != nil {
				t.Fatalf("emit.Functions: %v", err)
			}

			// 1. Full directory-equivalent manifest (XRD + Composition + Functions)
			fullManifest := string(xrdYAML) + "\n---\n" + string(compYAML) + "\n---\n" + string(fnsYAML)
			adoptedBP, report, err := Adopt([]byte(fullManifest), Options{})
			if err != nil {
				t.Fatalf("Adopt(full): %v\nComposition:\n%s", err, compYAML)
			}
			if report.IsLossy() {
				t.Errorf("expected zero drops on full adopt, got: %+v", report.Drops)
			}
			assertCF529AdoptedSiblingWires(t, adoptedBP, tc.saNameFrom)

			// Re-emitting Go-templating must be byte-identical.
			reEmittedGo, err := emit.Composition(adoptedBP, kinds)
			if err != nil {
				t.Fatalf("re-emit Go Composition: %v", err)
			}
			if !bytes.Equal(compYAML, reEmittedGo) {
				t.Errorf("round-trip Go Composition mismatch:\n--- want ---\n%s\n--- got ---\n%s", compYAML, reEmittedGo)
			}

			// Switching engines to KCL (when no spec.environment) and Python must succeed cleanly without raw Go-template errors.
			engines := []string{blueprint.EngineKCL, blueprint.EnginePython}
			if len(tc.env) > 0 {
				engines = []string{blueprint.EnginePython}
			}
			for _, eng := range engines {
				clone := *adoptedBP
				clone.Spec.Emit = &blueprint.Emit{Engine: eng}
				if _, err := emit.Composition(&clone, kinds); err != nil {
					t.Errorf("switching adopted blueprint to %s failed: %v", eng, err)
				}
			}

			// 2. Standalone Composition adopt (no XRD)
			standaloneBP, _, err := Adopt(compYAML, Options{})
			if err != nil {
				t.Fatalf("Adopt(standalone): %v", err)
			}
			assertCF529AdoptedSiblingWires(t, standaloneBP, tc.saNameFrom)
		})
	}
}

func TestCF529_LoopedAndChainedMetadataNameTernary(t *testing.T) {
	kinds, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}

	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "test-cf529-loop-chain"},
		Spec: blueprint.Spec{
			Emit: &blueprint.Emit{Engine: blueprint.EngineGoTemplating},
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Version: "v1alpha1",
				Kind:    "XApp",
				Plural:  "xapps",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"saName":   {Type: "string"},
					"replicas": {Type: "integer", Required: true},
				},
			},
			Resources: []blueprint.Resource{
				{
					Name:     "sa",
					Kind:     "ServiceAccount",
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"metadata.name": {From: "params.saName"},
					},
				},
				{
					Name:     "cm",
					Kind:     "ConfigMap",
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"metadata.name": {From: "resources.sa.metadata.name"},
					},
				},
				{
					Name:     "cm2",
					Kind:     "ConfigMap",
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"data[ref]": {From: "resources.cm.metadata.name"},
					},
				},
				{
					Name:     "worker",
					Kind:     "ConfigMap",
					Provider: blueprint.NativeProvider,
					ForEach:  "params.replicas",
					Fields: map[string]blueprint.Field{
						"metadata.name": {From: "resources.sa.metadata.name"},
					},
				},
			},
		},
	}

	xrdYAML, err := emit.XRD(bp)
	if err != nil {
		t.Fatalf("emit.XRD: %v", err)
	}
	compYAML, err := emit.Composition(bp, kinds)
	if err != nil {
		t.Fatalf("emit.Composition: %v", err)
	}
	fnsYAML, err := emit.Functions(bp)
	if err != nil {
		t.Fatalf("emit.Functions: %v", err)
	}

	adoptedBP, report, err := Adopt([]byte(string(xrdYAML)+"\n---\n"+string(compYAML)+"\n---\n"+string(fnsYAML)), Options{})
	if err != nil {
		t.Fatalf("Adopt: %v\n%s", err, compYAML)
	}
	if report.IsLossy() {
		t.Errorf("expected zero drops, got: %+v", report.Drops)
	}

	for _, check := range []struct {
		res   string
		field string
	}{
		{"cm", "metadata.name"},
		{"cm2", "data[ref]"},
		{"worker", "metadata.name"},
	} {
		r := adoptedBP.ResourceNamed(check.res)
		if r == nil {
			t.Fatalf("missing resource %s", check.res)
		}
		f := r.Fields[check.field]
		if f.From != "resources.sa.metadata.name" || f.Raw != "" {
			t.Errorf("%s.Fields[%s] = %+v, want From: resources.sa.metadata.name, Raw: \"\"", check.res, check.field, f)
		}
	}

	for _, eng := range []string{blueprint.EngineKCL, blueprint.EnginePython} {
		clone := *adoptedBP
		clone.Spec.Emit = &blueprint.Emit{Engine: eng}
		if _, err := emit.Composition(&clone, kinds); err != nil {
			t.Errorf("switching chained+looped adopted blueprint to %s failed: %v", eng, err)
		}
	}
}

func TestCF529_NegativeMismatchedAndUnknownTargetsStayRaw(t *testing.T) {
	manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: test-cf529-neg
spec:
  compositeTypeRef:
    apiVersion: example.org/v1alpha1
    kind: XResource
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
            {{- $env := index .context "apiextensions.crossplane.io/environment" | default dict -}}
            apiVersion: v1
            kind: ServiceAccount
            metadata:
              name: {{ $xr }}-sa
              annotations:
                crossplane.io/composition-resource-name: sa
            ---
            apiVersion: v1
            kind: ServiceAccount
            metadata:
              {{- if hasKey $spec "otherName" }}
              name: {{ $spec.otherName | quote }}
              {{- else }}
              name: {{ $xr }}-other-sa
              {{- end }}
              annotations:
                crossplane.io/composition-resource-name: other-sa
            ---
            apiVersion: v1
            kind: ServiceAccount
            metadata:
              {{- if hasKey $spec "saName" }}
              name: {{ $spec.saName | quote }}
              {{- else }}
              name: {{ $xr }}-real-sa
              {{- end }}
              annotations:
                crossplane.io/composition-resource-name: real-sa
            ---
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: {{ $xr }}-cm
              annotations:
                crossplane.io/composition-resource-name: cm
                ann.defaultTarget: '{{ ternary (index $spec "saName") (printf "%s-sa" $xr) (hasKey $spec "saName") | quote }}'
                ann.wrongParam: '{{ ternary (index $spec "saName") (printf "%s-other-sa" $xr) (hasKey $spec "saName") | quote }}'
                ann.mismatchedGuard: '{{ ternary (index $spec "saName") (printf "%s-real-sa" $xr) (hasKey $spec "other") | quote }}'
                ann.extraFilter: '{{ ternary (index $spec "saName") (printf "%s-real-sa" $xr) (hasKey $spec "saName") | upper | quote }}'
                ann.unknownRes: '{{ ternary (index $spec "saName") (printf "%s-ghost" $xr) (hasKey $spec "saName") | quote }}'
            data:
              defaultTarget: '{{ ternary (index $spec "saName") (printf "%s-sa" $xr) (hasKey $spec "saName") | quote }}'
              wrongParam: '{{ ternary (index $spec "saName") (printf "%s-other-sa" $xr) (hasKey $spec "saName") | quote }}'
              mismatchedGuard: '{{ ternary (index $spec "saName") (printf "%s-real-sa" $xr) (hasKey $spec "other") | quote }}'
              extraFilter: '{{ ternary (index $spec "saName") (printf "%s-real-sa" $xr) (hasKey $spec "saName") | upper | quote }}'
              unknownRes: '{{ ternary (index $spec "saName") (printf "%s-ghost" $xr) (hasKey $spec "saName") | quote }}'
              validMatch: '{{ ternary (index $spec "saName") (printf "%s-real-sa" $xr) (hasKey $spec "saName") | quote }}'
`

	bp, _, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	cm := bp.ResourceNamed("cm")
	if cm == nil {
		t.Fatalf("cm missing")
	}
	for _, annKey := range []string{"ann.defaultTarget", "ann.wrongParam", "ann.mismatchedGuard", "ann.extraFilter", "ann.unknownRes"} {
		if a := cm.Annotations[annKey]; a.From != "" || a.Raw == "" {
			t.Errorf("annotation %s = %+v, want Raw preserved and From empty", annKey, a)
		}
	}
	for _, fldKey := range []string{"data[defaultTarget]", "data[wrongParam]", "data[mismatchedGuard]", "data[extraFilter]", "data[unknownRes]"} {
		if f := cm.Fields[fldKey]; f.From != "" || f.Raw == "" {
			t.Errorf("field %s = %+v, want Raw preserved and From empty", fldKey, f)
		}
	}
	if f := cm.Fields["data[validMatch]"]; f.From != "resources.real-sa.metadata.name" || f.Raw != "" {
		t.Errorf("field data[validMatch] = %+v, want From: resources.real-sa.metadata.name", f)
	}
}

func TestCF529_MatchResourceRefTernaryVariants(t *testing.T) {
	cases := []struct {
		input   string
		wantRes string
	}{
		{`{{ ternary (index $spec "saName") (printf "%s-sa" $xr) (hasKey $spec "saName") | quote }}`, "sa"},
		{`{{- ternary (index $spec "saName") (printf "%s-sa" $xr) (hasKey $spec "saName") | quote -}}`, "sa"},
		{`{{ ternary (index $spec "saName") (printf "%s-sa" $xr) (hasKey $spec "saName") | b64enc | quote }}`, "sa"},
		{`{{ (ternary (index $spec "saName") (printf "%s-sa" $xr) (hasKey $spec "saName")) | quote }}`, "sa"},
		{`{{ ternary (index (dig "naming" dict $spec) "saName") (printf "%s-sa" $xr) (and (hasKey $spec "naming") (hasKey $spec.naming "saName")) | quote }}`, "sa"},
		{`{{ ternary (index (dig "naming" dict $spec) "saName") (printf "%s-sa" $xr) (hasKey $spec.naming "saName") | quote }}`, "sa"},
		{`{{ ternary (index (dig "a" "b" dict $spec) "c") (printf "%s-my-sa" $xr) (and (hasKey $spec "a") (hasKey $spec.a "b") (hasKey $spec.a.b "c")) | quote }}`, "my-sa"},
		{`{{ ternary (index $env "saName") (printf "%s-sa" $xr) (hasKey $env "saName") | quote }}`, "sa"},
		// Negatives
		{`{{ ternary (index $spec "saName") (printf "%s-sa" $xr) (hasKey $spec "other") | quote }}`, ""},
		{`{{ ternary (index $env "saName") (printf "%s-sa" $xr) (hasKey $spec "saName") | quote }}`, ""},
		{`{{ ternary (index $spec "saName") "literal-fallback" (hasKey $spec "saName") | quote }}`, ""},
		{`{{ ternary (index $spec "saName") (printf "%s-sa" $xr) (hasKey $spec "saName") | upper | quote }}`, ""},
		{`{{ ternary (index $env "delaySeconds") 30 (hasKey $env "delaySeconds") }}`, ""},
	}
	for _, tc := range cases {
		if got := matchResourceRef(tc.input); got != tc.wantRes {
			t.Errorf("matchResourceRef(%q) = %q, want %q", tc.input, got, tc.wantRes)
		}
	}
}

func TestCF529_RenamedTargetResourceNameMapping(t *testing.T) {
	manifest := `apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: test-cf529-rename
spec:
  compositeTypeRef:
    apiVersion: example.org/v1alpha1
    kind: XResource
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
            kind: ServiceAccount
            metadata:
              {{- if hasKey $spec "saName" }}
              name: {{ $spec.saName | quote }}
              {{- else }}
              name: {{ $xr }}-sa_1
              {{- end }}
              annotations:
                crossplane.io/composition-resource-name: sa_1
            ---
            apiVersion: v1
            kind: ConfigMap
            metadata:
              name: {{ $xr }}-cm
              annotations:
                crossplane.io/composition-resource-name: cm
                example.com/sa: '{{ ternary (index $spec "saName") (printf "%s-sa_1" $xr) (hasKey $spec "saName") | quote }}'
            data:
              sa: '{{ ternary (index $spec "saName") (printf "%s-sa_1" $xr) (hasKey $spec "saName") | quote }}'
`

	bp, _, err := Adopt([]byte(manifest), Options{})
	if err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}
	cm := bp.ResourceNamed("cm")
	if cm == nil {
		t.Fatalf("cm missing")
	}
	if a := cm.Annotations["example.com/sa"]; a.From != "resources.sa-1.metadata.name" || a.Raw != "" {
		t.Errorf("annotation example.com/sa = %+v, want From: resources.sa-1.metadata.name", a)
	}
	if f := cm.Fields["data[sa]"]; f.From != "resources.sa-1.metadata.name" || f.Raw != "" {
		t.Errorf("field data[sa] = %+v, want From: resources.sa-1.metadata.name", f)
	}
}
