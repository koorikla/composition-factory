package emit

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/schema"
	"github.com/koorikla/compositionfactory/internal/schema/k8s"
)

func cf519CRDs(t *testing.T) []schema.CRD {
	t.Helper()
	docs := [][]byte{
		[]byte(`
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata: {name: roles.iam.aws.m.upbound.io}
spec:
  group: iam.aws.m.upbound.io
  scope: Namespaced
  names: {kind: Role, plural: roles, categories: [managed]}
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
                properties:
                  assumeRolePolicy: {type: string}
                  description: {type: string}
          status:
            properties:
              atProvider:
                properties:
                  id: {type: string}
                  arn: {type: string}
                  uniqueId: {type: string}
`),
		[]byte(`
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata: {name: rolepolicies.iam.aws.m.upbound.io}
spec:
  group: iam.aws.m.upbound.io
  scope: Namespaced
  names: {kind: RolePolicy, plural: rolepolicies, categories: [managed]}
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
                required: [policy, role]
                properties:
                  policy: {type: string}
                  role: {type: string}
                  tags:
                    type: object
                    additionalProperties: {type: string}
`),
	}
	crds, err := schema.ParseCRDs(docs)
	if err != nil {
		t.Fatalf("ParseCRDs: %v", err)
	}
	native, err := k8s.Kinds()
	if err != nil {
		t.Fatalf("k8s.Kinds: %v", err)
	}
	return append(crds, native...)
}

func cf519IRSABlueprint(engine string) *blueprint.Blueprint {
	return &blueprint.Blueprint{
		APIVersion: "factory.crossplane.io/v1alpha1",
		Kind:       "Blueprint",
		Metadata:   blueprint.Metadata{Name: "irsa-test"},
		Spec: blueprint.Spec{
			Emit: &blueprint.Emit{Engine: engine},
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Version: "v1alpha1",
				Kind:    "XIrsa",
				Plural:  "xirsas",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"providerName": {Type: "string", Required: true},
				},
			},
			Resources: []blueprint.Resource{
				{
					Name: "role",
					Kind: "Role",
					Fields: map[string]blueprint.Field{
						"description": {Value: "irsa role"},
					},
				},
				{
					Name: "role-policy",
					Kind: "RolePolicy",
					Fields: map[string]blueprint.Field{
						"role":   {From: "resources.role.status.atProvider.id"},
						"policy": {Value: `{"Version":"2012-10-17"}`},
					},
				},
				{
					Name:     "service-account",
					Kind:     "ServiceAccount",
					Provider: blueprint.NativeProvider,
					Annotations: map[string]blueprint.Field{
						"eks.amazonaws.com/role-arn": {From: "resources.role.status.atProvider.arn"},
					},
				},
			},
		},
	}
}

func runPythonComposeTest(t *testing.T, pyBody string, scriptTail string) {
	t.Helper()
	pyBin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available in PATH")
	}
	pyRunner := `
import sys, types
from collections import defaultdict

m = types.ModuleType("google.protobuf.json_format")
m.MessageToDict = lambda x: x
sys.modules["google.protobuf.json_format"] = m
m2 = types.ModuleType("crossplane.function.proto.v1")
m2.run_function_pb2 = types.ModuleType("run_function_pb2")
m2.run_function_pb2.RunFunctionRequest = object
m2.run_function_pb2.RunFunctionResponse = object
sys.modules["crossplane.function.proto.v1"] = m2
sys.modules["crossplane.function.proto.v1.run_function_pb2"] = m2.run_function_pb2

` + pyBody + `

class MockRes:
    def __init__(self):
        self.resource = {}
    def update(self, d):
        self.resource.update(d)

def new_rsp():
    return types.SimpleNamespace(
        desired=types.SimpleNamespace(
            resources=defaultdict(MockRes)
        )
    )

` + scriptTail
	cmd := exec.Command(pyBin, "-c", pyRunner)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python execution failed: %v\nOutput:\n%s\nGenerated script:\n%s", err, out, pyBody)
	}
}

func TestCF519_KCLStatusWireGatesDependentResources(t *testing.T) {
	crds := cf519CRDs(t)
	b := cf519IRSABlueprint(blueprint.EngineKCL)

	kclBody, err := kclTemplateBody(b, crds)
	if err != nil {
		t.Fatalf("kclTemplateBody: %v", err)
	}

	// Both RolePolicy (body status wire) and ServiceAccount (annotation status wire)
	// must be gated at the resource level before their dict literal `{` inside _items = [...].
	wantRolePolicyGate := "    if ocds?[\"role\"]?.Resource?.status?.atProvider?.id != None:\n        {\n            apiVersion = \"iam.aws.m.upbound.io/v1beta1\"\n            kind = \"RolePolicy\""
	if !strings.Contains(kclBody, wantRolePolicyGate) {
		t.Errorf("KCL must gate RolePolicy at resource level on role.status.atProvider.id, got:\n%s", kclBody)
	}

	wantSAGate := "    if ocds?[\"role\"]?.Resource?.status?.atProvider?.arn != None:\n        {\n            apiVersion = \"v1\"\n            kind = \"ServiceAccount\""
	if !strings.Contains(kclBody, wantSAGate) {
		t.Errorf("KCL must gate ServiceAccount at resource level on role.status.atProvider.arn, got:\n%s", kclBody)
	}

	// Role itself has no status wires, so it remains ungated directly under _items = [.
	wantRoleUngated := "_items = [\n    {\n        apiVersion = \"iam.aws.m.upbound.io/v1beta1\"\n        kind = \"Role\""
	if !strings.Contains(kclBody, wantRoleUngated) {
		t.Errorf("KCL must emit Role unconditionally, got:\n%s", kclBody)
	}

	// Determinism across repeated runs.
	c1, err := Composition(b, crds)
	if err != nil {
		t.Fatalf("Composition run 1: %v", err)
	}
	c2, err := Composition(b, crds)
	if err != nil {
		t.Fatalf("Composition run 2: %v", err)
	}
	if !bytes.Equal(c1, c2) {
		t.Errorf("KCL Composition output is not deterministic")
	}
}

func TestCF519_KCLStatusWireDockerRuntime(t *testing.T) {
	dockerBin := requireDocker(t)
	crds := cf519CRDs(t)
	b := cf519IRSABlueprint(blueprint.EngineKCL)

	kclBody, err := kclTemplateBody(b, crds)
	if err != nil {
		t.Fatalf("kclTemplateBody: %v", err)
	}

	runKCL := func(paramsJSON string) string {
		cmd := exec.Command(dockerBin, "run", "-i", "--rm", "kcllang/kcl:v0.11.0", "kcl", "run", "-D", "params="+paramsJSON, "-")
		cmd.Stdin = strings.NewReader(kclBody)
		out, err := cmd.CombinedOutput()
		if err != nil {
			if isDockerDaemonError(string(out), err) {
				t.Skipf("Docker daemon unavailable: %v\nOutput:\n%s", err, out)
			}
			t.Fatalf("kcl docker execution failed: %v\nOutput:\n%s", err, out)
		}
		return string(out)
	}

	// Pass 1: unobserved -> only Role emitted.
	out1 := runKCL(`{"oxr": {"metadata": {"name": "demo-irsa"}, "spec": {"providerName": "default"}}}`)
	if !strings.Contains(out1, "kind: Role") {
		t.Fatalf("pass 1 must emit Role, got:\n%s", out1)
	}
	if strings.Contains(out1, "kind: RolePolicy") || strings.Contains(out1, "kind: ServiceAccount") {
		t.Fatalf("pass 1 must omit RolePolicy and ServiceAccount while unobserved, got:\n%s", out1)
	}

	// Pass 2: both id and arn observed -> all three emitted.
	out2 := runKCL(`{"oxr": {"metadata": {"name": "demo-irsa"}, "spec": {"providerName": "default"}}, "ocds": {"role": {"Resource": {"status": {"atProvider": {"id": "role-123", "arn": "arn:aws:iam::123:role/demo"}}}}}}`)
	for _, want := range []string{"kind: RolePolicy", "role: role-123", "kind: ServiceAccount", "eks.amazonaws.com/role-arn: arn:aws:iam::123:role/demo"} {
		if !strings.Contains(out2, want) {
			t.Errorf("pass 2 missing %q, got:\n%s", want, out2)
		}
	}
}

func TestCF519_PythonStatusWireGatesDependentResources(t *testing.T) {
	crds := cf519CRDs(t)
	b := cf519IRSABlueprint(blueprint.EnginePython)

	pyBody, err := pythonTemplateBody(b, crds)
	if err != nil {
		t.Fatalf("pythonTemplateBody: %v", err)
	}

	runPythonComposeTest(t, pyBody, `
def make_req(observed_resources):
    return types.SimpleNamespace(
        observed=types.SimpleNamespace(
            composite=types.SimpleNamespace(resource={
                "metadata": {"name": "demo-irsa"},
                "spec": {"providerName": "default"},
            }),
            resources=observed_resources,
        ),
        desired=types.SimpleNamespace(composite=types.SimpleNamespace(resource={}), resources={}),
        context={},
    )

# Pass 1: empty observed.resources -> ONLY "role" must be emitted.
rsp1 = new_rsp()
compose(make_req({}), rsp1)
keys1 = sorted(rsp1.desired.resources.keys())
if keys1 != ["role"]:
    print(f"FAIL pass 1: expected only ['role'], got {keys1}; role-policy={rsp1.desired.resources.get('role-policy') and rsp1.desired.resources['role-policy'].resource}, sa={rsp1.desired.resources.get('service-account') and rsp1.desired.resources['service-account'].resource}")
    sys.exit(1)

# All unobserved / malformed shapes must gate dependent resources cleanly.
unobserved_shapes = [
    {},
    {"role": types.SimpleNamespace(resource={})},
    {"role": types.SimpleNamespace(resource={"status": None})},
    {"role": types.SimpleNamespace(resource={"status": "weird"})},
    {"role": types.SimpleNamespace(resource={"status": {}})},
    {"role": types.SimpleNamespace(resource={"status": {"atProvider": None}})},
    {"role": types.SimpleNamespace(resource={"status": {"atProvider": "weird"}})},
    {"role": types.SimpleNamespace(resource={"status": {"atProvider": {}}})},
    {"role": types.SimpleNamespace(resource={"status": {"atProvider": {"id": None, "arn": None}}})},
]
for idx, shape in enumerate(unobserved_shapes):
    rsp = new_rsp()
    compose(make_req(shape), rsp)
    keys = sorted(rsp.desired.resources.keys())
    if keys != ["role"]:
        print(f"FAIL shape {idx}: expected ['role'], got {keys}")
        sys.exit(1)

# Partial: only role.status.atProvider.id observed -> "role" and "role-policy", NOT "service-account".
rsp2 = new_rsp()
compose(make_req({
    "role": types.SimpleNamespace(resource={"status": {"atProvider": {"id": "role-123"}}}),
}), rsp2)
keys2 = sorted(rsp2.desired.resources.keys())
if keys2 != ["role", "role-policy"]:
    print(f"FAIL partial: expected ['role', 'role-policy'], got {keys2}")
    sys.exit(2)
if rsp2.desired.resources["role-policy"].resource["spec"]["forProvider"]["role"] != "role-123":
    print(f"FAIL partial role-policy: {rsp2.desired.resources['role-policy'].resource}")
    sys.exit(2)

# Pass 2: both id and arn observed -> all three emitted with wired values.
rsp3 = new_rsp()
compose(make_req({
    "role": types.SimpleNamespace(resource={"status": {"atProvider": {"id": "role-123", "arn": "arn:aws:iam::123:role/demo"}}}),
}), rsp3)
keys3 = sorted(rsp3.desired.resources.keys())
if keys3 != ["role", "role-policy", "service-account"]:
    print(f"FAIL pass 2: expected all three resources, got {keys3}")
    sys.exit(3)
sa_anns = rsp3.desired.resources["service-account"].resource["metadata"]["annotations"]
if sa_anns.get("eks.amazonaws.com/role-arn") != "arn:aws:iam::123:role/demo":
    print(f"FAIL pass 2 sa annotation: {sa_anns}")
    sys.exit(3)

# Falsy status values (empty string) still count as observed (is not None).
rsp4 = new_rsp()
compose(make_req({
    "role": types.SimpleNamespace(resource={"status": {"atProvider": {"id": "", "arn": ""}}}),
}), rsp4)
keys4 = sorted(rsp4.desired.resources.keys())
if keys4 != ["role", "role-policy", "service-account"]:
    print(f"FAIL falsy status: expected all three resources, got {keys4}")
    sys.exit(4)

print("OK")
`)
}

func TestCF519_MultiGuardWhenForEachMetadataAndMap_KCLAndPython(t *testing.T) {
	crds := cf519CRDs(t)
	buildBP := func(engine string) *blueprint.Blueprint {
		return &blueprint.Blueprint{
			APIVersion: "factory.crossplane.io/v1alpha1",
			Kind:       "Blueprint",
			Metadata:   blueprint.Metadata{Name: "multi-status-test"},
			Spec: blueprint.Spec{
				Emit: &blueprint.Emit{Engine: engine},
				XRD: blueprint.XRD{
					Group:   "platform.example.org",
					Version: "v1alpha1",
					Kind:    "XIrsa",
					Plural:  "xirsas",
					Scope:   "Namespaced",
					Parameters: map[string]blueprint.Parameter{
						"providerName": {Type: "string", Required: true},
						"enable":       {Type: "boolean", Required: true},
						"replicas":     {Type: "integer", Required: true},
					},
				},
				Resources: []blueprint.Resource{
					{
						Name: "role",
						Kind: "Role",
						Fields: map[string]blueprint.Field{
							"description": {Value: "base"},
						},
					},
					{
						// Status wires in annotation + map entry + when condition + forEach loop.
						Name:    "policy-set",
						Kind:    "RolePolicy",
						When:    "params.enable",
						ForEach: "params.replicas",
						Annotations: map[string]blueprint.Field{
							"eks.amazonaws.com/role-arn": {From: "resources.role.status.atProvider.arn"},
						},
						Fields: map[string]blueprint.Field{
							"role":           {From: "resources.role.status.atProvider.id"},
							"policy":         {Value: "{}"},
							"tags[uniqueId]": {From: "resources.role.status.atProvider.uniqueId"},
						},
					},
					{
						// Status wire in native metadata.namespace and metadata.labels map.
						Name:     "meta-sa",
						Kind:     "ServiceAccount",
						Provider: blueprint.NativeProvider,
						Fields: map[string]blueprint.Field{
							"metadata.namespace":     {From: "resources.role.status.atProvider.id"},
							"metadata.labels[owner]": {From: "resources.role.status.atProvider.arn"},
						},
					},
				},
			},
		}
	}

	// KCL checks: combined when + all 3 sorted status guards wrapping *[, and native metadata status gate.
	kclBody, err := kclTemplateBody(buildBP(blueprint.EngineKCL), crds)
	if err != nil {
		t.Fatalf("kclTemplateBody: %v", err)
	}
	wantKCLCombined := `    if _spec?.enable and ocds?["role"]?.Resource?.status?.atProvider?.arn != None and ocds?["role"]?.Resource?.status?.atProvider?.id != None and ocds?["role"]?.Resource?.status?.atProvider?.uniqueId != None:` + "\n" + `        *[`
	if !strings.Contains(kclBody, wantKCLCombined) {
		t.Errorf("expected KCL combined when + sorted status guards before *[, got:\n%s", kclBody)
	}
	wantKCLMetaSA := `    if ocds?["role"]?.Resource?.status?.atProvider?.arn != None and ocds?["role"]?.Resource?.status?.atProvider?.id != None:` + "\n        {\n            apiVersion = \"v1\"\n            kind = \"ServiceAccount\""
	if !strings.Contains(kclBody, wantKCLMetaSA) {
		t.Errorf("expected KCL meta-sa resource gate for metadata.namespace + metadata.labels, got:\n%s", kclBody)
	}

	// Python runtime checks.
	pyBody, err := pythonTemplateBody(buildBP(blueprint.EnginePython), crds)
	if err != nil {
		t.Fatalf("pythonTemplateBody: %v", err)
	}

	runPythonComposeTest(t, pyBody, `
def make_req(enable, replicas, observed_resources):
    return types.SimpleNamespace(
        observed=types.SimpleNamespace(
            composite=types.SimpleNamespace(resource={
                "metadata": {"name": "demo"},
                "spec": {"providerName": "default", "enable": enable, "replicas": replicas},
            }),
            resources=observed_resources,
        ),
        desired=types.SimpleNamespace(composite=types.SimpleNamespace(resource={}), resources={}),
        context={},
    )

all_obs = {
    "role": types.SimpleNamespace(resource={
        "status": {"atProvider": {"id": "ns-a", "arn": "arn-a", "uniqueId": "uid-a"}}
    })
}
partial_obs = {
    "role": types.SimpleNamespace(resource={
        "status": {"atProvider": {"id": "ns-a", "arn": "arn-a"}}
    })
}

# 1. Partial observation (missing uniqueId): meta-sa (needs id + arn) renders, policy-set (also needs uniqueId) MUST NOT.
rsp1 = new_rsp()
compose(make_req(True, 2, partial_obs), rsp1)
if sorted(rsp1.desired.resources.keys()) != ["meta-sa", "role"]:
    print(f"FAIL partial: got {sorted(rsp1.desired.resources.keys())}")
    sys.exit(1)

# 2. When false even with all observed: policy-set MUST NOT render.
rsp2 = new_rsp()
compose(make_req(False, 2, all_obs), rsp2)
if sorted(rsp2.desired.resources.keys()) != ["meta-sa", "role"]:
    print(f"FAIL when=False: got {sorted(rsp2.desired.resources.keys())}")
    sys.exit(2)

# 3. When true + all observed: policy-set-0, policy-set-1, meta-sa, role all render.
rsp3 = new_rsp()
compose(make_req(True, 2, all_obs), rsp3)
if sorted(rsp3.desired.resources.keys()) != ["meta-sa", "policy-set-0", "policy-set-1", "role"]:
    print(f"FAIL all observed: got {sorted(rsp3.desired.resources.keys())}")
    sys.exit(3)
if rsp3.desired.resources["meta-sa"].resource["metadata"]["namespace"] != "ns-a":
    print(f"FAIL meta-sa namespace: {rsp3.desired.resources['meta-sa'].resource}")
    sys.exit(3)
if rsp3.desired.resources["policy-set-1"].resource["spec"]["forProvider"]["tags"]["uniqueId"] != "uid-a":
    print(f"FAIL policy-set-1 tags: {rsp3.desired.resources['policy-set-1'].resource}")
    sys.exit(3)

print("OK")
`)
}
