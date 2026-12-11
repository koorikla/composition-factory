// internal/emit/cf545_test.go
package emit

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/schema"
)

func cf545Blueprint(engine string) *blueprint.Blueprint {
	return &blueprint.Blueprint{
		APIVersion: blueprint.APIVersion,
		Kind:       blueprint.Kind,
		Metadata:   blueprint.Metadata{Name: "xstatus-test"},
		Spec: blueprint.Spec{
			Emit:    &blueprint.Emit{Engine: engine},
			Sources: []blueprint.Source{{Provider: "aws-sqs"}},
			XRD: blueprint.XRD{
				Group:   "platform.example.org",
				Version: "v1alpha1",
				Kind:    "XStatusQueue",
				Plural:  "xstatusqueues",
				Scope:   "Namespaced",
				Parameters: map[string]blueprint.Parameter{
					"providerName": {Type: "string", Required: true, Default: "default"},
				},
				Status: map[string]blueprint.Parameter{
					"queueUrl": {
						Type: "string",
						From: "resources.main-queue.status.atProvider.url",
					},
					"details": {
						Type: "object",
						Properties: map[string]blueprint.Parameter{
							"maxSize": {
								Type: "integer",
								From: "resources.main-queue.status.atProvider.maxMessageSize",
							},
						},
					},
				},
			},
			Resources: []blueprint.Resource{
				{
					Name:     "main-queue",
					Provider: "aws-sqs",
					Kind:     "Queue",
					Fields: map[string]blueprint.Field{
						"region": {Value: "eu-north-1"},
					},
				},
			},
		},
	}
}

func TestCF545_KCLAndPythonEmitCompositeStatus(t *testing.T) {
	crds := wireCRDs(t)

	kclOut, err := Composition(cf545Blueprint(blueprint.EngineKCL), crds)
	if err != nil {
		t.Fatalf("Composition(kcl) failed: %v", err)
	}
	kclStr := string(kclOut)
	if !strings.Contains(kclStr, "queueUrl") || !strings.Contains(kclStr, `ocds?["main-queue"]?.Resource?.status?.atProvider?.url`) {
		t.Fatalf("KCL composition omitted spec.xrd.status mapping for queueUrl:\n%s", kclStr)
	}
	if !strings.Contains(kclStr, "maxSize") || !strings.Contains(kclStr, `ocds?["main-queue"]?.Resource?.status?.atProvider?.maxMessageSize`) {
		t.Fatalf("KCL composition omitted nested spec.xrd.status mapping for details.maxSize:\n%s", kclStr)
	}
	if !strings.Contains(kclStr, "dxr") || !strings.Contains(kclStr, "status") {
		t.Fatalf("KCL composition did not write dxr status:\n%s", kclStr)
	}

	pyBody, err := pythonTemplateBody(cf545Blueprint(blueprint.EnginePython), crds)
	if err != nil {
		t.Fatalf("pythonTemplateBody failed: %v", err)
	}
	if !strings.Contains(pyBody, "rsp.desired.composite.resource") || !strings.Contains(pyBody, "queueUrl") {
		t.Fatalf("Python script omitted rsp.desired.composite.resource status mapping:\n%s", pyBody)
	}

	pyBin, err := exec.LookPath("python3")
	if err == nil {
		pyRunner := `
import sys, types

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

class MockRsp:
    def __init__(self):
        self.desired = types.SimpleNamespace(
            composite=MockRes(),
            resources={"main-queue": MockRes()},
        )

# Case 1: unobserved status -> status fields must be omitted cleanly
req1 = types.SimpleNamespace(
    observed=types.SimpleNamespace(composite=types.SimpleNamespace(resource={"metadata": {"name": "test-xr"}, "spec": {}}), resources={}),
    desired=types.SimpleNamespace(composite=types.SimpleNamespace(resource={}), resources={}),
    context={},
)
rsp1 = MockRsp()
compose(req1, rsp1)
st1 = rsp1.desired.composite.resource.get("status", {})
if st1:
    print(f"FAIL case 1: expected empty/absent composite status when unobserved, got {st1}")
    sys.exit(1)

# Case 2: observed status -> queueUrl and details.maxSize populated on desired composite
req2 = types.SimpleNamespace(
    observed=types.SimpleNamespace(
        composite=types.SimpleNamespace(resource={"metadata": {"name": "test-xr"}, "spec": {}}),
        resources={
            "main-queue": types.SimpleNamespace(resource={
                "status": {"atProvider": {"url": "https://sqs.example.com/q", "maxMessageSize": 262144}}
            })
        },
    ),
    desired=types.SimpleNamespace(composite=types.SimpleNamespace(resource={}), resources={}),
    context={},
)
rsp2 = MockRsp()
compose(req2, rsp2)
st2 = rsp2.desired.composite.resource.get("status", {})
if st2.get("queueUrl") != "https://sqs.example.com/q":
    print(f"FAIL case 2: queueUrl={st2.get('queueUrl')!r}")
    sys.exit(1)
if st2.get("details", {}).get("maxSize") != 262144:
    print(f"FAIL case 2: details={st2.get('details')!r}")
    sys.exit(1)
print("OK")
`
		out, err := exec.Command(pyBin, "-c", pyRunner).CombinedOutput()
		if err != nil {
			t.Fatalf("python execution failed: %v\nOutput:\n%s", err, out)
		}
	}
}

func TestCF545_KCLAndPythonRejectInvalidXRDStatus(t *testing.T) {
	crds := wireCRDs(t)
	for _, engine := range []string{blueprint.EngineKCL, blueprint.EnginePython} {
		bp := cf545Blueprint(engine)
		bp.Spec.XRD.Status["queueUrl"] = blueprint.Parameter{
			Type: "string",
			From: "resources.main-queue.status.atProvider.doesNotExist",
		}
		_, err := Composition(bp, crds)
		if err == nil || !strings.Contains(err.Error(), "doesNotExist") {
			t.Fatalf("%s: expected Composition to reject unknown status path doesNotExist, got: %v", engine, err)
		}
	}
}

func TestCF545_PlanCompositeStatusFieldsStructuredRHS(t *testing.T) {
	crds := wireCRDs(t)
	bp := cf545Blueprint(blueprint.EngineGoTemplating)
	plan, err := planCompositeStatusFields(bp, crds, true)
	if err != nil {
		t.Fatalf("planCompositeStatusFields failed: %v", err)
	}
	if len(plan) != 2 {
		t.Fatalf("len(plan) = %d, want 2", len(plan))
	}
	want := map[string]struct {
		statusPath string
		targetType string
		sourceType string
	}{
		"details.maxSize": {statusPath: "atProvider.maxMessageSize", targetType: "integer", sourceType: "integer"},
		"queueUrl":        {statusPath: "atProvider.url", targetType: "string", sourceType: "string"},
	}
	for _, f := range plan {
		w, ok := want[f.path]
		if !ok {
			t.Fatalf("unexpected planned field %q", f.path)
		}
		s := f.structured
		if s.kind != rhsStatus || s.resource != "main-queue" || s.statusPath != w.statusPath ||
			s.targetType != w.targetType || s.sourceType != w.sourceType || !s.optional {
			t.Fatalf("field %q structured = %+v, want rhsStatus/main-queue/%s/%s/%s/optional=true",
				f.path, s, w.statusPath, w.targetType, w.sourceType)
		}
	}
}

func TestCF545_AllScalarTypesAndPartialObservation(t *testing.T) {
	crds, err := schema.ParseCRDs([][]byte{[]byte(`
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata: {name: queues.sqs.aws.m.upbound.io}
spec:
  group: sqs.aws.m.upbound.io
  scope: Namespaced
  names: {kind: Queue, plural: queues, categories: [managed]}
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
                required: [region]
                properties:
                  region: {type: string}
          status:
            properties:
              atProvider:
                properties:
                  url: {type: string}
                  maxMessageSize: {type: integer}
                  costRate: {type: number}
                  fifoQueue: {type: boolean}
`)})
	if err != nil {
		t.Fatalf("ParseCRDs: %v", err)
	}

	makeBP := func(engine string) *blueprint.Blueprint {
		return &blueprint.Blueprint{
			APIVersion: blueprint.APIVersion,
			Kind:       blueprint.Kind,
			Metadata:   blueprint.Metadata{Name: "xstatus-scalars"},
			Spec: blueprint.Spec{
				Emit:    &blueprint.Emit{Engine: engine},
				Sources: []blueprint.Source{{Provider: "aws-sqs"}},
				XRD: blueprint.XRD{
					Group:   "platform.example.org",
					Version: "v1alpha1",
					Kind:    "XStatusQueue",
					Plural:  "xstatusqueues",
					Scope:   "Namespaced",
					Parameters: map[string]blueprint.Parameter{
						"providerName": {Type: "string", Required: true, Default: "default"},
					},
					Status: map[string]blueprint.Parameter{
						"url": {Type: "string", From: "resources.main-queue.status.atProvider.url"},
						"nested": {
							Type: "object",
							Properties: map[string]blueprint.Parameter{
								"size": {Type: "integer", From: "resources.main-queue.status.atProvider.maxMessageSize"},
								"rate": {Type: "number", From: "resources.main-queue.status.atProvider.costRate"},
								"fifo": {Type: "boolean", From: "resources.main-queue.status.atProvider.fifoQueue"},
							},
						},
					},
				},
				Resources: []blueprint.Resource{
					{
						Name:     "main-queue",
						Provider: "aws-sqs",
						Kind:     "Queue",
						Fields:   map[string]blueprint.Field{"region": {Value: "eu-north-1"}},
					},
				},
			},
		}
	}

	// go-templating emits all 4 status paths
	goOut, err := Composition(makeBP(blueprint.EngineGoTemplating), crds)
	if err != nil {
		t.Fatalf("Composition(go-templating): %v", err)
	}
	for _, want := range []string{"url:", "size:", "rate:", "fifo:"} {
		if !strings.Contains(string(goOut), want) {
			t.Errorf("go-templating composition missing %q", want)
		}
	}

	// KCL emits guarded dxr | { ... } with all 4 status paths
	kclBody, err := kclTemplateBody(makeBP(blueprint.EngineKCL), crds)
	if err != nil {
		t.Fatalf("kclTemplateBody: %v", err)
	}
	for _, want := range []string{
		"dxr | {",
		`apiVersion = "platform.example.org/v1alpha1"`,
		`kind = "XStatusQueue"`,
		`ocds?["main-queue"]?.Resource?.status?.atProvider?.url != None`,
		`ocds?["main-queue"]?.Resource?.status?.atProvider?.maxMessageSize != None`,
		`ocds?["main-queue"]?.Resource?.status?.atProvider?.costRate != None`,
		`ocds?["main-queue"]?.Resource?.status?.atProvider?.fifoQueue != None`,
	} {
		if !strings.Contains(kclBody, want) {
			t.Errorf("kclTemplateBody missing %q:\n%s", want, kclBody)
		}
	}

	// Python handles partial observation and falsy scalars (0, 0.0, False, "")
	pyBody, err := pythonTemplateBody(makeBP(blueprint.EnginePython), crds)
	if err != nil {
		t.Fatalf("pythonTemplateBody: %v", err)
	}
	pyBin, err := exec.LookPath("python3")
	if err == nil {
		pyRunner := `
import sys, types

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

class MockRsp:
    def __init__(self):
        self.desired = types.SimpleNamespace(
            composite=MockRes(),
            resources={"main-queue": MockRes()},
        )

# Partial observation: only url observed -> nested object must be omitted entirely
req_partial = types.SimpleNamespace(
    observed=types.SimpleNamespace(
        composite=types.SimpleNamespace(resource={"metadata": {"name": "xr"}, "spec": {}}),
        resources={"main-queue": types.SimpleNamespace(resource={"status": {"atProvider": {"url": "https://q"}}})},
    ),
    desired=types.SimpleNamespace(composite=types.SimpleNamespace(resource={}), resources={}),
    context={},
)
rsp_partial = MockRsp()
compose(req_partial, rsp_partial)
st_p = rsp_partial.desired.composite.resource.get("status")
if st_p != {"url": "https://q"}:
    print(f"FAIL partial: got {st_p!r}")
    sys.exit(1)

# Falsy scalars: "", 0, 0.0, False must all be preserved (not dropped by _present)
req_falsy = types.SimpleNamespace(
    observed=types.SimpleNamespace(
        composite=types.SimpleNamespace(resource={"metadata": {"name": "xr"}, "spec": {}}),
        resources={"main-queue": types.SimpleNamespace(resource={"status": {"atProvider": {
            "url": "", "maxMessageSize": 0, "costRate": 0.0, "fifoQueue": False,
        }}})},
    ),
    desired=types.SimpleNamespace(composite=types.SimpleNamespace(resource={}), resources={}),
    context={},
)
rsp_falsy = MockRsp()
compose(req_falsy, rsp_falsy)
st_f = rsp_falsy.desired.composite.resource.get("status")
if st_f != {"url": "", "nested": {"size": 0, "rate": 0.0, "fifo": False}}:
    print(f"FAIL falsy: got {st_f!r}")
    sys.exit(1)
print("OK")
`
		out, err := exec.Command(pyBin, "-c", pyRunner).CombinedOutput()
		if err != nil {
			t.Fatalf("python execution failed: %v\nOutput:\n%s", err, out)
		}
	}
}

func TestCF545_KCLAndPythonRejectTypeMismatchAndUnwiredStatusNoop(t *testing.T) {
	crds := wireCRDs(t)
	for _, engine := range []string{blueprint.EngineKCL, blueprint.EnginePython} {
		// Type mismatch: integer into boolean
		bpMismatch := cf545Blueprint(engine)
		bpMismatch.Spec.XRD.Status["queueUrl"] = blueprint.Parameter{
			Type: "boolean",
			From: "resources.main-queue.status.atProvider.maxMessageSize",
		}
		if _, err := Composition(bpMismatch, crds); err == nil || !strings.Contains(err.Error(), "incompatible types") {
			t.Fatalf("%s: expected incompatible types error, got: %v", engine, err)
		}

		// Unwired status field (no from:) should emit no composite status update
		bpUnwired := cf545Blueprint(engine)
		bpUnwired.Spec.XRD.Status = map[string]blueprint.Parameter{
			"note": {Type: "string"},
		}
		comp, err := Composition(bpUnwired, crds)
		if err != nil {
			t.Fatalf("%s: unwired status failed: %v", engine, err)
		}
		if strings.Contains(string(comp), "note") || strings.Contains(string(comp), "rsp.desired.composite.resource.update") || strings.Contains(string(comp), "dxr |") {
			t.Fatalf("%s: expected no composite status emission for unwired status field, got:\n%s", engine, string(comp))
		}
	}
}
