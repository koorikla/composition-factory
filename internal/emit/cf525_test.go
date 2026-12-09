package emit

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/adopt"
	"github.com/koorikla/compositionfactory/internal/blueprint"
	"gopkg.in/yaml.v3"
)

func cf525SiblingBlueprint(engine string, params map[string]blueprint.Parameter, env map[string]blueprint.EnvironmentKey, saNameFrom string) *blueprint.Blueprint {
	return &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "test-cf525"},
		Spec: blueprint.Spec{
			Emit: &blueprint.Emit{Engine: engine},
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

func extractGoTemplateStep(t *testing.T, doc []byte) string {
	t.Helper()
	var parsed map[string]any
	if err := yaml.Unmarshal(doc, &parsed); err != nil {
		t.Fatalf("yaml.Unmarshal: %v", err)
	}
	spec, _ := parsed["spec"].(map[string]any)
	pipeline, _ := spec["pipeline"].([]any)
	for _, stepAny := range pipeline {
		step, _ := stepAny.(map[string]any)
		input, _ := step["input"].(map[string]any)
		if inline, ok := input["inline"].(map[string]any); ok {
			if tmpl, ok := inline["template"].(string); ok {
				return tmpl
			}
		}
	}
	t.Fatalf("no inline template step found in Composition:\n%s", doc)
	return ""
}

func assertCF525GoRendered(t *testing.T, rendered string, wantName string) {
	t.Helper()
	docs := renderedDocs(t, rendered)
	byRes := make(map[string]map[string]any, len(docs))
	for _, doc := range docs {
		meta, _ := doc["metadata"].(map[string]any)
		anns, _ := meta["annotations"].(map[string]any)
		resName, _ := anns["crossplane.io/composition-resource-name"].(string)
		byRes[resName] = doc
	}

	saDoc := byRes["sa"]
	if saDoc == nil {
		t.Fatalf("missing sa doc in rendered:\n%s", rendered)
	}
	saMeta, _ := saDoc["metadata"].(map[string]any)
	if got, _ := saMeta["name"].(string); got != wantName {
		t.Errorf("sa metadata.name = %q, want %q", got, wantName)
	}

	rbDoc := byRes["rb"]
	if rbDoc == nil {
		t.Fatalf("missing rb doc in rendered:\n%s", rendered)
	}
	rbMeta, _ := rbDoc["metadata"].(map[string]any)
	rbAnns, _ := rbMeta["annotations"].(map[string]any)
	if got, _ := rbAnns["example.com/sa"].(string); got != wantName {
		t.Errorf("rb annotation example.com/sa = %q, want %q", got, wantName)
	}
	subjects, _ := rbDoc["subjects"].([]any)
	if len(subjects) != 1 {
		t.Fatalf("rb subjects = %v, want 1 element", subjects)
	}
	sub0, _ := subjects[0].(map[string]any)
	if got, _ := sub0["name"].(string); got != wantName {
		t.Errorf("rb subjects[0].name = %q, want %q", got, wantName)
	}

	appDoc := byRes["app"]
	if appDoc == nil {
		t.Fatalf("missing app doc in rendered:\n%s", rendered)
	}
	specMap, _ := appDoc["spec"].(map[string]any)
	tmplMap, _ := specMap["template"].(map[string]any)
	podSpec, _ := tmplMap["spec"].(map[string]any)
	if got, _ := podSpec["serviceAccountName"].(string); got != wantName {
		t.Errorf("app serviceAccountName = %q, want %q", got, wantName)
	}

	secDoc := byRes["sec"]
	if secDoc == nil {
		t.Fatalf("missing sec doc in rendered:\n%s", rendered)
	}
	dataMap, _ := secDoc["data"].(map[string]any)
	wantB64 := base64.StdEncoding.EncodeToString([]byte(wantName))
	if got, _ := dataMap["sa_name"].(string); got != wantB64 {
		t.Errorf("sec data.sa_name = %q, want %q", got, wantB64)
	}
}

func TestCF525_SiblingMetadataNameFallback_GoTemplating(t *testing.T) {
	crds := nativeTestCRDs(t)
	bp := cf525SiblingBlueprint(
		blueprint.EngineGoTemplating,
		map[string]blueprint.Parameter{
			"saName": {Type: "string"},
		},
		nil,
		"params.saName",
	)
	if err := bp.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}

	comp, err := Composition(bp, crds)
	if err != nil {
		t.Fatalf("Composition: %v", err)
	}
	tmplBody := extractTemplate(t, comp)

	// Optional param omitted -> all sibling refs must resolve to my-xqueue-sa.
	renderedOmitted, err := renderTemplate(t, tmplBody, map[string]any{})
	if err != nil {
		t.Fatalf("renderTemplate (omitted): %v\n---\n%s", err, tmplBody)
	}
	assertCF525GoRendered(t, renderedOmitted, "my-xqueue-sa")
	if err := ValidateRendered([]byte(renderedOmitted), crds); err != nil {
		t.Fatalf("ValidateRendered (omitted): %v\n%s", err, renderedOmitted)
	}

	// Optional param provided -> all sibling refs must resolve to custom-sa.
	renderedSet, err := renderTemplate(t, tmplBody, map[string]any{"saName": "custom-sa"})
	if err != nil {
		t.Fatalf("renderTemplate (set): %v\n---\n%s", err, tmplBody)
	}
	assertCF525GoRendered(t, renderedSet, "custom-sa")
	if err := ValidateRendered([]byte(renderedSet), crds); err != nil {
		t.Fatalf("ValidateRendered (set): %v\n%s", err, renderedSet)
	}

	// Round-trip adopt -> re-emit must be lossless and byte-identical.
	xrdYAML, err := XRD(bp)
	if err != nil {
		t.Fatalf("XRD: %v", err)
	}
	fnsYAML, err := Functions(bp)
	if err != nil {
		t.Fatalf("Functions: %v", err)
	}
	manifest := string(xrdYAML) + "\n---\n" + string(comp) + "\n---\n" + string(fnsYAML)
	adoptedBP, report, err := adopt.Adopt([]byte(manifest), adopt.Options{})
	if err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	if report.IsLossy() {
		t.Errorf("expected zero drops on round-trip adopt, got: %+v", report.Drops)
	}
	reEmitted, err := Composition(adoptedBP, crds)
	if err != nil {
		t.Fatalf("re-emit Composition: %v", err)
	}
	if !bytes.Equal(comp, reEmitted) {
		t.Errorf("round-trip Composition mismatch:\n--- want ---\n%s\n--- got ---\n%s", comp, reEmitted)
	}
}

func TestCF525_SiblingMetadataNameFallback_NestedParamAndEnv(t *testing.T) {
	crds := nativeTestCRDs(t)

	t.Run("nested optional param in Go-templating", func(t *testing.T) {
		bp := cf525SiblingBlueprint(
			blueprint.EngineGoTemplating,
			map[string]blueprint.Parameter{
				"naming": {
					Type: "object",
					Properties: map[string]blueprint.Parameter{
						"saName": {Type: "string"},
					},
				},
			},
			nil,
			"params.naming.saName",
		)
		comp, err := Composition(bp, crds)
		if err != nil {
			t.Fatalf("Composition: %v", err)
		}
		tmplBody := extractGoTemplateStep(t, comp)

		renderedOmitted, err := renderTemplate(t, tmplBody, map[string]any{})
		if err != nil {
			t.Fatalf("renderTemplate (omitted): %v\n---\n%s", err, tmplBody)
		}
		assertCF525GoRendered(t, renderedOmitted, "my-xqueue-sa")

		renderedParentOnly, err := renderTemplate(t, tmplBody, map[string]any{"naming": map[string]any{}})
		if err != nil {
			t.Fatalf("renderTemplate (parent only): %v\n---\n%s", err, tmplBody)
		}
		assertCF525GoRendered(t, renderedParentOnly, "my-xqueue-sa")

		renderedSet, err := renderTemplate(t, tmplBody, map[string]any{"naming": map[string]any{"saName": "nested-sa"}})
		if err != nil {
			t.Fatalf("renderTemplate (set): %v\n---\n%s", err, tmplBody)
		}
		assertCF525GoRendered(t, renderedSet, "nested-sa")
	})

	t.Run("env key without default in Go-templating", func(t *testing.T) {
		bp := cf525SiblingBlueprint(
			blueprint.EngineGoTemplating,
			nil,
			map[string]blueprint.EnvironmentKey{
				"saName": {Type: "string"},
			},
			"env.saName",
		)
		comp, err := Composition(bp, crds)
		if err != nil {
			t.Fatalf("Composition: %v", err)
		}
		tmplBody := extractGoTemplateStep(t, comp)

		renderedOmitted, err := renderTemplateData(t, tmplBody, map[string]any{
			"observed": map[string]any{
				"composite": map[string]any{
					"resource": map[string]any{
						"metadata": map[string]any{"name": "my-xqueue"},
						"spec":     map[string]any{},
					},
				},
			},
			"context": map[string]any{},
		})
		if err != nil {
			t.Fatalf("renderTemplateData (omitted): %v\n---\n%s", err, tmplBody)
		}
		assertCF525GoRendered(t, renderedOmitted, "my-xqueue-sa")

		renderedSet, err := renderTemplateData(t, tmplBody, map[string]any{
			"observed": map[string]any{
				"composite": map[string]any{
					"resource": map[string]any{
						"metadata": map[string]any{"name": "my-xqueue"},
						"spec":     map[string]any{},
					},
				},
			},
			"context": map[string]any{
				"apiextensions.crossplane.io/environment": map[string]any{
					"saName": "env-sa",
				},
			},
		})
		if err != nil {
			t.Fatalf("renderTemplateData (set): %v\n---\n%s", err, tmplBody)
		}
		assertCF525GoRendered(t, renderedSet, "env-sa")
	})

	t.Run("env key with default uses env default instead of xr-resource", func(t *testing.T) {
		bp := cf525SiblingBlueprint(
			blueprint.EngineGoTemplating,
			nil,
			map[string]blueprint.EnvironmentKey{
				"saName": {Type: "string", Default: "env-default-sa"},
			},
			"env.saName",
		)
		comp, err := Composition(bp, crds)
		if err != nil {
			t.Fatalf("Composition: %v", err)
		}
		tmplBody := extractGoTemplateStep(t, comp)

		renderedOmitted, err := renderTemplateData(t, tmplBody, map[string]any{
			"observed": map[string]any{
				"composite": map[string]any{
					"resource": map[string]any{
						"metadata": map[string]any{"name": "my-xqueue"},
						"spec":     map[string]any{},
					},
				},
			},
			"context": map[string]any{},
		})
		if err != nil {
			t.Fatalf("renderTemplateData: %v\n---\n%s", err, tmplBody)
		}
		assertCF525GoRendered(t, renderedOmitted, "env-default-sa")
	})

	t.Run("chained metadata.name preserves root fallback and status target keeps status guard", func(t *testing.T) {
		allCRDs := append(crds, wireCRDs(t)...)
		bp := &blueprint.Blueprint{
			APIVersion: blueprint.APIVersion,
			Kind:       blueprint.Kind,
			Metadata:   blueprint.Metadata{Name: "test-chain"},
			Spec: blueprint.Spec{
				XRD: blueprint.XRD{
					Group:   "platform.example.org",
					Version: "v1alpha1",
					Kind:    "XApp",
					Plural:  "xapps",
					Scope:   "Namespaced",
					Parameters: map[string]blueprint.Parameter{
						"providerName": {Type: "string", Required: true},
						"saName":       {Type: "string"},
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
						Name: "main-queue",
						Kind: "Queue",
						Fields: map[string]blueprint.Field{
							"region": {Value: "eu-west-1"},
						},
					},
					{
						Name:     "status-sa",
						Kind:     "ServiceAccount",
						Provider: blueprint.NativeProvider,
						Fields: map[string]blueprint.Field{
							"metadata.name": {From: "resources.main-queue.status.atProvider.url"},
						},
					},
					{
						Name:     "status-rb",
						Kind:     "RoleBinding",
						Provider: blueprint.NativeProvider,
						Fields: map[string]blueprint.Field{
							"roleRef.apiGroup": {Value: "rbac.authorization.k8s.io"},
							"roleRef.kind":     {Value: "Role"},
							"roleRef.name":     {Value: "reader"},
							"subjects[0].kind": {Value: "ServiceAccount"},
							"subjects[0].name": {From: "resources.status-sa.metadata.name"},
						},
					},
				},
			},
		}
		comp, err := Composition(bp, allCRDs)
		if err != nil {
			t.Fatalf("Composition: %v", err)
		}
		tmplBody := extractGoTemplateStep(t, comp)

		// Unobserved queue: sa and cm both resolve to my-xqueue-sa; status-sa and status-rb are gated.
		renderedUnobs, err := renderTemplate(t, tmplBody, map[string]any{"providerName": "default"})
		if err != nil {
			t.Fatalf("renderTemplate: %v\n---\n%s", err, tmplBody)
		}
		docs := renderedDocs(t, renderedUnobs)
		byRes := make(map[string]map[string]any, len(docs))
		for _, doc := range docs {
			meta, _ := doc["metadata"].(map[string]any)
			anns, _ := meta["annotations"].(map[string]any)
			resName, _ := anns["crossplane.io/composition-resource-name"].(string)
			byRes[resName] = doc
		}
		cmMeta, _ := byRes["cm"]["metadata"].(map[string]any)
		if got, _ := cmMeta["name"].(string); got != "my-xqueue-sa" {
			t.Errorf("chained cm metadata.name = %q, want my-xqueue-sa", got)
		}
		cmData, _ := byRes["cm2"]["data"].(map[string]any)
		if got, _ := cmData["ref"].(string); got != "my-xqueue-sa" {
			t.Errorf("chained cm data[ref] = %q, want my-xqueue-sa", got)
		}
		if byRes["status-sa"] != nil || byRes["status-rb"] != nil {
			t.Errorf("expected status-sa and status-rb to stay gated while main-queue status is unobserved")
		}
	})
}

func TestCF525_SiblingMetadataNameFallback_KCL(t *testing.T) {
	crds := nativeTestCRDs(t)
	bp := cf525SiblingBlueprint(
		blueprint.EngineKCL,
		map[string]blueprint.Parameter{
			"saName": {Type: "string"},
			"naming": {
				Type: "object",
				Properties: map[string]blueprint.Parameter{
					"nested": {Type: "string"},
				},
			},
		},
		nil,
		"params.saName",
	)
	if err := bp.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	comp, err := Composition(bp, crds)
	if err != nil {
		t.Fatalf("Composition: %v", err)
	}
	s := string(comp)

	// Sibling fields must not be dropped by an optional guard, and must carry the "${_xr}-sa" fallback.
	if strings.Contains(s, "if _spec?.saName != None:") {
		t.Fatalf("KCL must not conditionally omit sibling fields wired to optional metadata.name:\n%s", s)
	}
	for _, want := range []string{
		`"example.com/sa" = _spec?.saName or "${_xr}-sa"`,
		`name = _spec?.saName or "${_xr}-sa"`,
		`serviceAccountName = _spec?.saName or "${_xr}-sa"`,
		`sa_name = base64.encode(_spec?.saName or "${_xr}-sa")`,
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("expected KCL output to contain %q, got:\n%s", want, s)
		}
	}

	// Also verify nested optional parameter on target metadata.name does not trigger kclNestedParamGuard.
	bpNested := cf525SiblingBlueprint(
		blueprint.EngineKCL,
		map[string]blueprint.Parameter{
			"naming": {
				Type: "object",
				Properties: map[string]blueprint.Parameter{
					"saName": {Type: "string"},
				},
			},
		},
		nil,
		"params.naming.saName",
	)
	compNested, err := Composition(bpNested, crds)
	if err != nil {
		t.Fatalf("Composition (nested): %v", err)
	}
	sNested := string(compNested)
	if strings.Contains(sNested, "if _spec?.naming?.saName != None:") {
		t.Fatalf("KCL must not emit kclNestedParamGuard on sibling metadata.name fallback:\n%s", sNested)
	}
	if !strings.Contains(sNested, `name = _spec?.naming?.saName or "${_xr}-sa"`) {
		t.Fatalf("expected nested KCL fallback expression, got:\n%s", sNested)
	}

	t.Run("docker runtime", func(t *testing.T) {
		dockerBin, err := exec.LookPath("docker")
		if err != nil {
			t.Skip("docker not found")
		}
		kclBody, err := kclTemplateBody(bp, crds)
		if err != nil {
			t.Fatalf("kclTemplateBody: %v", err)
		}

		runKCL := func(paramsJSON string) map[string]map[string]any {
			cmd := exec.Command(dockerBin, "run", "-i", "--rm", "kcllang/kcl:v0.11.0", "kcl", "run", "-D", "params="+paramsJSON, "-")
			cmd.Stdin = strings.NewReader(kclBody)
			out, err := cmd.CombinedOutput()
			if err != nil {
				if isDockerDaemonError(string(out), err) {
					t.Skipf("Docker daemon unavailable: %v\nOutput:\n%s", err, out)
				}
				t.Fatalf("kcl docker execution failed: %v\nOutput:\n%s", err, out)
			}
			var parsed struct {
				Items []map[string]any `yaml:"items"`
			}
			if err := yaml.Unmarshal(out, &parsed); err != nil {
				t.Fatalf("yaml.Unmarshal KCL output: %v\n%s", err, out)
			}
			byRes := make(map[string]map[string]any, len(parsed.Items))
			for _, item := range parsed.Items {
				meta, _ := item["metadata"].(map[string]any)
				anns, _ := meta["annotations"].(map[string]any)
				name, _ := anns["krm.kcl.dev/composition-resource-name"].(string)
				byRes[name] = item
			}
			return byRes
		}

		omitted := runKCL(`{"oxr": {"metadata": {"name": "test-xr"}, "spec": {}}}`)
		if got := omitted["rb"]["subjects"].([]any)[0].(map[string]any)["name"]; got != "test-xr-sa" {
			t.Errorf("KCL omitted rb subjects[0].name = %v, want test-xr-sa", got)
		}
		if got := omitted["app"]["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)["serviceAccountName"]; got != "test-xr-sa" {
			t.Errorf("KCL omitted app serviceAccountName = %v, want test-xr-sa", got)
		}

		provided := runKCL(`{"oxr": {"metadata": {"name": "test-xr"}, "spec": {"saName": "custom-sa"}}}`)
		if got := provided["rb"]["subjects"].([]any)[0].(map[string]any)["name"]; got != "custom-sa" {
			t.Errorf("KCL provided rb subjects[0].name = %v, want custom-sa", got)
		}
		if got := provided["app"]["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)["serviceAccountName"]; got != "custom-sa" {
			t.Errorf("KCL provided app serviceAccountName = %v, want custom-sa", got)
		}
	})
}

func TestCF525_SiblingMetadataNameFallback_Python(t *testing.T) {
	crds := nativeTestCRDs(t)
	pyBin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found")
	}

	runPython := func(bp *blueprint.Blueprint, oxrSpec map[string]any, envMap map[string]any) map[string]map[string]any {
		t.Helper()
		body, err := pythonTemplateBody(bp, crds)
		if err != nil {
			t.Fatalf("pythonTemplateBody: %v", err)
		}
		specJSON, _ := json.Marshal(oxrSpec)
		envJSON, _ := json.Marshal(envMap)
		pyRunner := `
import sys, types, json

m1 = types.ModuleType("google.protobuf.json_format")
m1.MessageToDict = lambda msg: msg if isinstance(msg, dict) else (getattr(msg, "__dict__", {}) if msg is not None else {})
sys.modules["google.protobuf.json_format"] = m1

m2 = types.ModuleType("crossplane.function.proto.v1")
m2.run_function_pb2 = types.ModuleType("run_function_pb2")
sys.modules["crossplane.function.proto.v1"] = m2

` + body + `

class _Res:
    def __init__(self):
        self.resource = {}

class _Desired:
    def __init__(self):
        self.composite = _Res()
        self.resources = {}
    def __getitem__(self, k):
        return self.resources.setdefault(k, _Res())

class _DictDesired(dict):
    def __getitem__(self, k):
        if k not in self:
            self[k] = _Res()
        return super().__getitem__(k)

class _Obj:
    def __init__(self, **kw):
        for k, v in kw.items():
            setattr(self, k, v)

obs = _Obj(composite=_Obj(resource={"metadata": {"name": "test-xr"}, "spec": json.loads(sys.argv[1])}), resources={})
des = _Obj(composite=_Obj(resource={}), resources=_DictDesired())
ctx = {"apiextensions.crossplane.io/environment": json.loads(sys.argv[2])}
req = _Obj(observed=obs, desired=_Obj(composite=_Obj(resource={}), resources=_DictDesired()), context=ctx)
rsp = _Obj(desired=des)
compose(req, rsp)
print(json.dumps({k: v.resource for k, v in rsp.desired.resources.items()}))
`
		cmd := exec.Command(pyBin, "-c", pyRunner, string(specJSON), string(envJSON))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("python3 execution failed: %v\nOutput:\n%s\nScript:\n%s", err, out, body)
		}
		var res map[string]map[string]any
		if err := json.Unmarshal(out, &res); err != nil {
			t.Fatalf("json.Unmarshal python output: %v\n%s", err, out)
		}
		return res
	}

	assertPy := func(res map[string]map[string]any, wantName string) {
		t.Helper()
		if got := res["sa"]["metadata"].(map[string]any)["name"]; got != wantName {
			t.Errorf("python sa metadata.name = %v, want %q", got, wantName)
		}
		if got := res["rb"]["metadata"].(map[string]any)["annotations"].(map[string]any)["example.com/sa"]; got != wantName {
			t.Errorf("python rb annotation = %v, want %q", got, wantName)
		}
		if got := res["rb"]["subjects"].([]any)[0].(map[string]any)["name"]; got != wantName {
			t.Errorf("python rb subjects[0].name = %v, want %q", got, wantName)
		}
		if got := res["app"]["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)["serviceAccountName"]; got != wantName {
			t.Errorf("python app serviceAccountName = %v, want %q", got, wantName)
		}
		wantB64 := base64.StdEncoding.EncodeToString([]byte(wantName))
		if got := res["sec"]["data"].(map[string]any)["sa_name"]; got != wantB64 {
			t.Errorf("python sec data.sa_name = %v, want %q", got, wantB64)
		}
	}

	bpParam := cf525SiblingBlueprint(
		blueprint.EnginePython,
		map[string]blueprint.Parameter{
			"saName": {Type: "string"},
		},
		nil,
		"params.saName",
	)
	assertPy(runPython(bpParam, map[string]any{}, map[string]any{}), "test-xr-sa")
	assertPy(runPython(bpParam, map[string]any{"saName": "custom-sa"}, map[string]any{}), "custom-sa")

	bpNested := cf525SiblingBlueprint(
		blueprint.EnginePython,
		map[string]blueprint.Parameter{
			"naming": {
				Type: "object",
				Properties: map[string]blueprint.Parameter{
					"saName": {Type: "string"},
				},
			},
		},
		nil,
		"params.naming.saName",
	)
	assertPy(runPython(bpNested, map[string]any{}, map[string]any{}), "test-xr-sa")
	assertPy(runPython(bpNested, map[string]any{"naming": map[string]any{"saName": "nested-sa"}}, map[string]any{}), "nested-sa")

	bpEnv := cf525SiblingBlueprint(
		blueprint.EnginePython,
		nil,
		map[string]blueprint.EnvironmentKey{
			"saName": {Type: "string"},
		},
		"env.saName",
	)
	assertPy(runPython(bpEnv, map[string]any{}, map[string]any{}), "test-xr-sa")
	assertPy(runPython(bpEnv, map[string]any{}, map[string]any{"saName": "env-sa"}), "env-sa")

	// Looped consumer referencing optional metadata.name target
	bpLooped := &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "test-cf525-loop"},
		Spec: blueprint.Spec{
			Emit: &blueprint.Emit{Engine: blueprint.EnginePython},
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
	loopOmitted := runPython(bpLooped, map[string]any{"replicas": 1}, map[string]any{})
	if got := loopOmitted["worker-0"]["metadata"].(map[string]any)["name"]; got != "test-xr-sa-0" {
		t.Errorf("python looped worker-0 metadata.name (omitted) = %v, want test-xr-sa-0", got)
	}
	loopSet := runPython(bpLooped, map[string]any{"replicas": 1, "saName": "custom-sa"}, map[string]any{})
	if got := loopSet["worker-0"]["metadata"].(map[string]any)["name"]; got != "custom-sa-0" {
		t.Errorf("python looped worker-0 metadata.name (set) = %v, want custom-sa-0", got)
	}
}

func TestCF525_LoopedAndRequiredAndManagedTarget(t *testing.T) {
	crds := append(nativeTestCRDs(t), wireCRDs(t)...)

	// 1. Looped ConfigMap referencing optional SA metadata.name in Go-templating and KCL
	for _, engine := range []string{blueprint.EngineGoTemplating, blueprint.EngineKCL} {
		bp := &blueprint.Blueprint{
			APIVersion: blueprint.APIVersion,
			Kind:       blueprint.Kind,
			Metadata:   blueprint.Metadata{Name: "test-cf525-loop"},
			Spec: blueprint.Spec{
				Emit: &blueprint.Emit{Engine: engine},
				XRD: blueprint.XRD{
					Group:   "platform.example.org",
					Version: "v1alpha1",
					Kind:    "XApp",
					Plural:  "xapps",
					Scope:   "Namespaced",
					Parameters: map[string]blueprint.Parameter{
						"providerName": {Type: "string", Required: true},
						"saName":       {Type: "string"},
						"replicas":     {Type: "integer", Required: true},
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
						Name:     "worker",
						Kind:     "ConfigMap",
						Provider: blueprint.NativeProvider,
						ForEach:  "params.replicas",
						Fields: map[string]blueprint.Field{
							"metadata.name": {From: "resources.sa.metadata.name"},
						},
					},
					{
						Name: "main-queue",
						Kind: "Queue",
						Fields: map[string]blueprint.Field{
							"region": {From: "resources.sa.metadata.name"},
						},
					},
				},
			},
		}
		comp, err := Composition(bp, crds)
		if err != nil {
			t.Fatalf("%s Composition: %v", engine, err)
		}
		if engine == blueprint.EngineGoTemplating {
			tmplBody := extractGoTemplateStep(t, comp)
			rendered, err := renderTemplate(t, tmplBody, map[string]any{"providerName": "default", "replicas": 1})
			if err != nil {
				t.Fatalf("renderTemplate: %v\n%s", err, tmplBody)
			}
			docs := renderedDocs(t, rendered)
			if got := docs[1]["metadata"].(map[string]any)["name"]; got != "my-xqueue-sa-0" {
				t.Errorf("looped worker-0 name = %v, want my-xqueue-sa-0", got)
			}
			if got := docs[2]["spec"].(map[string]any)["forProvider"].(map[string]any)["region"]; got != "my-xqueue-sa" {
				t.Errorf("managed main-queue region = %v, want my-xqueue-sa", got)
			}
		} else {
			s := string(comp)
			if !strings.Contains(s, `(_spec?.saName or "${_xr}-sa") + "-${_i}"`) {
				t.Errorf("expected KCL looped fallback expression, got:\n%s", s)
			}
			if !strings.Contains(s, `region = _spec?.saName or "${_xr}-sa"`) {
				t.Errorf("expected KCL managed forProvider fallback expression, got:\n%s", s)
			}
		}
	}

	// 2. Required param keeps unguarded direct expression without fallback
	bpReq := cf525SiblingBlueprint(
		blueprint.EngineGoTemplating,
		map[string]blueprint.Parameter{
			"saName": {Type: "string", Required: true},
		},
		nil,
		"params.saName",
	)
	compReq, err := Composition(bpReq, crds)
	if err != nil {
		t.Fatalf("Composition (required): %v", err)
	}
	if strings.Contains(string(compReq), "ternary") {
		t.Errorf("required param should not emit ternary fallback:\n%s", string(compReq))
	}
}
