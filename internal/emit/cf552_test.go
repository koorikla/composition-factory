package emit

import (
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
)

func TestCF552_ResourceMetadataNameWithOptionalParamIsUnconditional(t *testing.T) {
	crds := planTestCRDs(t)
	bp := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "cf552-test"},
		Spec: blueprint.Spec{
			Environment: map[string]blueprint.EnvironmentKey{
				"envSaName": {Type: "string"},
			},
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Kind:    "XTest",
				Plural:  "xtests",
				Version: "v1alpha1",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"providerName": {Type: "string", Required: true},
					"optSaName":    {Type: "string", Required: false},
					"optContName":  {Type: "string", Required: false},
				},
			},
			Resources: []blueprint.Resource{
				{
					Name:     "sa-param",
					Kind:     "ServiceAccount",
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"metadata.name": {From: "params.optSaName"},
					},
				},
				{
					Name:     "sa-env",
					Kind:     "ServiceAccount",
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"metadata.name": {From: "env.envSaName"},
					},
				},
				{
					Name:     "app",
					Kind:     "Deployment",
					Provider: blueprint.NativeProvider,
					Fields: map[string]blueprint.Field{
						"spec.selector.matchLabels[app]":        {Value: "web"},
						"spec.template.metadata.labels[app]":    {Value: "web"},
						"spec.template.spec.restartPolicy":      {Value: "Always"},
						"spec.template.spec.containers[0].name": {From: "params.optContName"},
						"spec.template.spec.containers[1].name": {From: "resources.sa-param.metadata.name"},
						"spec.template.spec.containers[2].name": {From: "resources.sa-env.metadata.name"},
					},
				},
			},
		},
	}

	t.Run("CheckOptionalParamWires treats target metadata.name with optional param or un-defaulted env as unconditional", func(t *testing.T) {
		warnings := CheckOptionalParamWires(bp, crds)
		if len(warnings) != 0 {
			t.Fatalf("expected 0 warnings when sibling container names use resources.<target>.metadata.name, got: %v", warnings)
		}
	})

	t.Run("isFieldUnconditional returns true for param/env metadata.name and false for status metadata.name", func(t *testing.T) {
		if !isFieldUnconditional(bp, blueprint.Field{From: "resources.sa-param.metadata.name"}) {
			t.Error("expected resources.sa-param.metadata.name to be unconditional (falls back to {{ $xr }}-sa-param)")
		}
		if !isFieldUnconditional(bp, blueprint.Field{From: "resources.sa-env.metadata.name"}) {
			t.Error("expected resources.sa-env.metadata.name to be unconditional (falls back to {{ $xr }}-sa-env)")
		}

		// Control: target metadata.name wired from another resource's observed status has no {{ $xr }}-<target> fallback and stays conditional.
		bpStatusMeta := &blueprint.Blueprint{
			Spec: blueprint.Spec{
				Resources: []blueprint.Resource{
					{
						Name:     "cm-src",
						Kind:     "ConfigMap",
						Provider: blueprint.NativeProvider,
					},
					{
						Name:     "sa-status",
						Kind:     "ServiceAccount",
						Provider: blueprint.NativeProvider,
						Fields: map[string]blueprint.Field{
							"metadata.name": {From: "resources.cm-src.status.phase"},
						},
					},
				},
			},
		}
		if isFieldUnconditional(bpStatusMeta, blueprint.Field{From: "resources.sa-status.metadata.name"}) {
			t.Error("expected resources.sa-status.metadata.name (wired to observed status) to remain conditional")
		}
	})
}

func TestCF552_MetadataNameChainedAndEdgeCases(t *testing.T) {
	bp := &blueprint.Blueprint{
		Spec: blueprint.Spec{
			Templates: map[string]string{
				"nameTpl": "{{ $xr }}-tpl",
			},
			Resources: []blueprint.Resource{
				{Name: "sa-default", Kind: "ServiceAccount", Provider: blueprint.NativeProvider},
				{Name: "sa-val", Kind: "ServiceAccount", Provider: blueprint.NativeProvider, Fields: map[string]blueprint.Field{"metadata.name": {Value: "fixed"}}},
				{Name: "sa-raw", Kind: "ServiceAccount", Provider: blueprint.NativeProvider, Fields: map[string]blueprint.Field{"metadata.name": {Raw: "raw-name"}}},
				{Name: "sa-tpl", Kind: "ServiceAccount", Provider: blueprint.NativeProvider, Fields: map[string]blueprint.Field{"metadata.name": {Template: "nameTpl"}}},
				{Name: "sa-xr", Kind: "ServiceAccount", Provider: blueprint.NativeProvider, Fields: map[string]blueprint.Field{"metadata.name": {From: "composite.metadata.name"}}},
				{Name: "sa-param", Kind: "ServiceAccount", Provider: blueprint.NativeProvider, Fields: map[string]blueprint.Field{"metadata.name": {From: "params.opt"}}},
				{Name: "sa-chain-ok", Kind: "ServiceAccount", Provider: blueprint.NativeProvider, Fields: map[string]blueprint.Field{"metadata.name": {From: "resources.sa-param.metadata.name"}}},
				{Name: "cm-src", Kind: "ConfigMap", Provider: blueprint.NativeProvider},
				{Name: "sa-status", Kind: "ServiceAccount", Provider: blueprint.NativeProvider, Fields: map[string]blueprint.Field{"metadata.name": {From: "resources.cm-src.status.phase"}}},
				{Name: "sa-chain-status", Kind: "ServiceAccount", Provider: blueprint.NativeProvider, Fields: map[string]blueprint.Field{"metadata.name": {From: "resources.sa-status.metadata.name"}}},
				{Name: "sa-cycle-a", Kind: "ServiceAccount", Provider: blueprint.NativeProvider, Fields: map[string]blueprint.Field{"metadata.name": {From: "resources.sa-cycle-b.metadata.name"}}},
				{Name: "sa-cycle-b", Kind: "ServiceAccount", Provider: blueprint.NativeProvider, Fields: map[string]blueprint.Field{"metadata.name": {From: "resources.sa-cycle-a.metadata.name"}}},
				{Name: "sa-self-cycle", Kind: "ServiceAccount", Provider: blueprint.NativeProvider, Fields: map[string]blueprint.Field{"metadata.name": {From: "resources.sa-self-cycle.metadata.name"}}},
				{Name: "sa-looped", Kind: "ServiceAccount", Provider: blueprint.NativeProvider, ForEach: "params.replicas"},
			},
		},
	}

	for _, ref := range []string{
		"resources.sa-default.metadata.name",
		"resources.sa-val.metadata.name",
		"resources.sa-raw.metadata.name",
		"resources.sa-tpl.metadata.name",
		"resources.sa-xr.metadata.name",
		"resources.sa-chain-ok.metadata.name",
	} {
		if !isFieldUnconditional(bp, blueprint.Field{From: ref}) {
			t.Errorf("expected %s to be unconditional", ref)
		}
	}

	for _, ref := range []string{
		"resources.sa-chain-status.metadata.name",
		"resources.sa-cycle-a.metadata.name",
		"resources.sa-self-cycle.metadata.name",
		"resources.sa-looped.metadata.name",
	} {
		if isFieldUnconditional(bp, blueprint.Field{From: ref}) {
			t.Errorf("expected %s to remain conditional", ref)
		}
	}
}
