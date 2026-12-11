package emit

import (
	"fmt"
	"sort"
	"strings"

	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/index"
	"github.com/koorikla/compositionfactory/internal/schema"
)

// plannedResource holds all resolved schemas, convention merges, and planned field/envelope/annotation lists for a single resource.
type plannedResource struct {
	Resource   blueprint.Resource
	CRD        schema.CRD
	APIVersion string
	Looped     bool
	Plan       []forProviderField
	MetaPlan   []forProviderField
	BodyPlan   []forProviderField
	EnvPlan    []envField
	AnnPlan    []forProviderField
}

// planSingleResource performs the common validation, CRD resolution, conventions merge,
// field planning, and envelope/annotation planning across all three emitters.
func planSingleResource(r blueprint.Resource, b *blueprint.Blueprint, crds []schema.CRD, wantNamespaced bool) (plannedResource, error) {
	crd, err := resolveKind(crds, r, wantNamespaced)
	if err != nil {
		return plannedResource{}, err
	}

	apiVersion, err := crd.APIVersion()
	if err != nil {
		return plannedResource{}, fmt.Errorf("resource %q (kind %q): %w", r.Name, r.Kind, err)
	}

	if err := checkFieldPaths(r, crd); err != nil {
		return plannedResource{}, err
	}

	envNodes, err := checkEnvelopePaths(r, crd)
	if err != nil {
		return plannedResource{}, err
	}

	if err := checkStatusRefs(r, b, crds, wantNamespaced); err != nil {
		return plannedResource{}, err
	}

	annPlan, err := planAnnotations(r, b, crds, wantNamespaced)
	if err != nil {
		return plannedResource{}, err
	}

	fields, cerr := conventionFields(r, b, crd)
	if cerr != nil {
		return plannedResource{}, cerr
	}
	rc := r
	rc.Fields = fields
	plan, err := planFields(rc, b, crds, wantNamespaced)
	if err != nil {
		return plannedResource{}, err
	}

	var metaPlan, bodyPlan []forProviderField
	if crd.Native {
		for _, fld := range plan {
			if strings.HasPrefix(fld.path, "metadata.") || fld.path == "name" {
				metaPlan = append(metaPlan, fld)
			} else {
				bodyPlan = append(bodyPlan, fld)
			}
		}
		var err error
		annPlan, err = mergeNativeAnnotations(r.Name, annPlan, metaPlan)
		if err != nil {
			return plannedResource{}, err
		}
	} else {
		bodyPlan = plan
	}

	envPlan, err := planEnvelope(r, b, envNodes)
	if err != nil {
		return plannedResource{}, err
	}

	return plannedResource{
		Resource:   r,
		CRD:        crd,
		APIVersion: apiVersion,
		Looped:     r.ForEach != "",
		Plan:       plan,
		MetaPlan:   metaPlan,
		BodyPlan:   bodyPlan,
		EnvPlan:    envPlan,
		AnnPlan:    annPlan,
	}, nil
}

// refuseGoTemplateOnlyFeatures rejects conventions, template: blocks, template: fields/annotations,
// and Go-template syntax "{{ ... }}" in raw: fields when running non-Go engines (KCL, Python).
func refuseGoTemplateOnlyFeatures(b *blueprint.Blueprint) error {
	if len(b.Spec.Conventions) > 0 {
		return fmt.Errorf("spec.conventions: engine %q does not support template: conventions", b.Engine())
	}
	if len(b.Spec.Templates) > 0 {
		return fmt.Errorf("spec.templates: engine %q does not support template: blocks", b.Engine())
	}
	for _, r := range b.Spec.Resources {
		for k, f := range r.Fields {
			if f.Template != "" {
				return fmt.Errorf("resource %q field %q: engine %q does not support template: fields", r.Name, k, b.Engine())
			}
			if f.Raw != "" && (strings.Contains(f.Raw, "{{") || blueprint.IsBareGoTemplateExpr(f.Raw)) {
				return fmt.Errorf("resource %q field %q: raw %q contains Go-template syntax which is only supported with the go-templating engine (current engine is %q)", r.Name, k, f.Raw, b.Engine())
			}
		}
		for k, a := range r.Annotations {
			if a.Template != "" {
				return fmt.Errorf("resource %q annotation %q: engine %q does not support template: fields", r.Name, k, b.Engine())
			}
			if a.Raw != "" && (strings.Contains(a.Raw, "{{") || blueprint.IsBareGoTemplateExpr(a.Raw)) {
				return fmt.Errorf("resource %q annotation %q: raw %q contains Go-template syntax which is only supported with the go-templating engine (current engine is %q)", r.Name, k, a.Raw, b.Engine())
			}
		}
		for k, ef := range r.Envelope {
			if ef.Raw != "" && (strings.Contains(ef.Raw, "{{") || blueprint.IsBareGoTemplateExpr(ef.Raw)) {
				return fmt.Errorf("resource %q envelope %q: raw %q contains Go-template syntax which is only supported with the go-templating engine (current engine is %q)", r.Name, k, ef.Raw, b.Engine())
			}
		}
	}
	return nil
}

// CheckRequiredFields validates that every resource in b has all CRD-required fields specified.
// Native K8s resources are skipped as their schemas include fields populated by admission controllers.
func CheckRequiredFields(b *blueprint.Blueprint, crds []schema.CRD) error {
	return checkRequiredFields(b, crds, false)
}

// CheckRequiredFieldsDraft validates that every configured resource in b has all CRD-required fields specified.
// Unconfigured resources (fields: {}) are skipped so canvas draft workflow and preview generation
// remain green until fields are authored.
func CheckRequiredFieldsDraft(b *blueprint.Blueprint, crds []schema.CRD) error {
	return checkRequiredFields(b, crds, true)
}

func checkRequiredFields(b *blueprint.Blueprint, crds []schema.CRD, allowUnconfigured bool) error {
	wantNamespaced := b.Spec.XRD.Scope == "Namespaced"
	for _, r := range b.Spec.Resources {
		if allowUnconfigured && len(r.Fields) == 0 {
			continue
		}
		crd, err := resolveKind(crds, r, wantNamespaced)
		if err != nil {
			return err
		}
		fields, cerr := conventionFields(r, b, crd)
		if cerr != nil {
			return cerr
		}
		rc := r
		rc.Fields = fields
		if err := checkResourceRequiredFields(rc, crd, allowUnconfigured); err != nil {
			return err
		}
	}
	return nil
}

func checkResourceRequiredFields(r blueprint.Resource, crd schema.CRD, allowUnconfigured bool) error {
	if crd.Native || (allowUnconfigured && len(r.Fields) == 0) {
		return nil
	}
	nodes, err := crd.FieldTree()
	if err != nil {
		return fmt.Errorf("resource %q (kind %q): %w", r.Name, r.Kind, err)
	}
	if len(nodes) == 0 {
		return nil
	}

	reqFields := index.Fields(nodes, index.FieldQuery{RequiredOnly: true})
	reqBranches := index.RequiredBranches(nodes)

	var missing []string
	for _, l := range reqFields {
		found := false
		ancestors := ancestorPaths(l.Path)
		for p := range r.Fields {
			basePath, _, isMap := blueprint.ParseFieldPath(p)
			norm := arrayIdxRE.ReplaceAllString(p, "[0]")
			normBase := arrayIdxRE.ReplaceAllString(basePath, "[0]")
			if norm == l.Path || normBase == l.Path || (isMap && normBase == l.Path) {
				found = true
				break
			}
			for _, anc := range ancestors {
				if norm == anc || normBase == anc || (isMap && normBase == anc) {
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if !found {
			missing = append(missing, l.Path)
		}
	}

	for _, br := range reqBranches {
		found := false
		for p := range r.Fields {
			basePath, _, _ := blueprint.ParseFieldPath(p)
			norm := arrayIdxRE.ReplaceAllString(p, "[0]")
			normBase := arrayIdxRE.ReplaceAllString(basePath, "[0]")
			if norm == br.Path || normBase == br.Path ||
				strings.HasPrefix(norm, br.Path+".") || strings.HasPrefix(normBase, br.Path+".") ||
				strings.HasPrefix(norm, br.Path+"[") || strings.HasPrefix(normBase, br.Path+"[") {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, br.Path)
		}
	}

	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("resource %q: missing required field %q in %s spec.forProvider", r.Name, missing[0], crd.Kind)
	}
	return nil
}

// CheckOptionalParamWires inspects all resource fields in b wired from XRD parameters (from: params.<name>).
// For every wire where the parameter is not guaranteed present (neither required nor carrying an OpenAPI default
// with required/defaulted ancestors) but the target CRD field is effectively required (required from the root,
// or an ancestor branch is required or kept active by another set field), it returns a diagnostic warning string
// naming the resource, the parameter, and the field path.
func CheckOptionalParamWires(b *blueprint.Blueprint, crds []schema.CRD) []string {
	if b == nil {
		return nil
	}
	wantNamespaced := b.Spec.XRD.Scope == "Namespaced"
	var warnings []string

	for _, r := range b.Spec.Resources {
		if len(r.Fields) == 0 {
			continue
		}
		crd, err := resolveKind(crds, r, wantNamespaced)
		if err != nil {
			continue
		}
		nodes, err := crd.FieldTree()
		if err != nil || len(nodes) == 0 {
			continue
		}

		leafFields := index.Fields(nodes, index.FieldQuery{})
		branches := index.RequiredBranches(nodes)

		byPath := make(map[string]index.Field, len(leafFields)+len(branches))
		for _, f := range leafFields {
			byPath[f.Path] = f
		}
		for _, br := range branches {
			byPath[br.Path] = br
		}

		knownNodes := make(map[string]*schema.Node, len(leafFields)+len(branches))
		walkNodes(nodes, "", knownNodes)

		normFields := normalizeFieldKeys(r.Fields, !crd.Native)

		// Sort field keys for deterministic diagnostic output.
		fieldKeys := make([]string, 0, len(r.Fields))
		for p := range r.Fields {
			fieldKeys = append(fieldKeys, p)
		}
		sort.Strings(fieldKeys)

		for _, p := range fieldKeys {
			f := r.Fields[p]
			from := strings.TrimSpace(f.From)
			if !strings.HasPrefix(from, "params.") {
				continue
			}

			sf, schemaPath, ok := lookupFieldSchema(p, !crd.Native, byPath)
			if !ok || !isFieldEffectivelyRequired(b, schemaPath, sf, normFields, knownNodes) {
				continue
			}

			paramPath := strings.TrimSpace(strings.TrimPrefix(from, "params."))
			if isXRDParamRequired(b.Spec.XRD, paramPath) {
				continue
			}

			warnings = append(warnings, fmt.Sprintf("resource %q: optional parameter %q feeds required field %q — if omitted, Crossplane will reject the composed resource at runtime", r.Name, paramPath, p))
		}
	}

	return warnings
}

func normalizeFieldKey(p string, stripForProvider bool) string {
	if stripForProvider {
		p = strings.TrimPrefix(p, "spec.forProvider.")
	}
	if basePath, mapKey, isMap := blueprint.ParseFieldPath(p); isMap {
		return basePath + "[" + mapKey + "]"
	}
	return p
}

func normalizeFieldKeys(fields map[string]blueprint.Field, stripForProvider bool) map[string]blueprint.Field {
	out := make(map[string]blueprint.Field, len(fields))
	for k, f := range fields {
		out[normalizeFieldKey(k, stripForProvider)] = f
	}
	return out
}

func lookupFieldSchema(p string, stripForProvider bool, byPath map[string]index.Field) (index.Field, string, bool) {
	normKey := normalizeFieldKey(p, stripForProvider)
	if sf, ok := byPath[normKey]; ok {
		return sf, normKey, true
	}
	norm := arrayIdxRE.ReplaceAllString(normKey, "[0]")
	if sf, ok := byPath[norm]; ok {
		return sf, normKey, true
	}
	basePath, _, isMap := blueprint.ParseFieldPath(normKey)
	if isMap {
		if sf, ok := byPath[basePath]; ok {
			return sf, normKey, true
		}
		normBase := arrayIdxRE.ReplaceAllString(basePath, "[0]")
		if sf, ok := byPath[normBase]; ok {
			return sf, normKey, true
		}
	}
	return index.Field{}, "", false
}

// isFieldEffectivelyRequired reports whether a schema-matched field will
// actually be required at apply time given the other set fields on the resource.
// A field with RequiredChain is always required; a field that is only Required
// within an optional ancestor object is only effectively required when every
// ancestor branch is either required by an active parent or kept emitted by
// another set field.
func isFieldEffectivelyRequired(b *blueprint.Blueprint, schemaPath string, sf index.Field, normFields map[string]blueprint.Field, knownNodes map[string]*schema.Node) bool {
	if !sf.Required && !sf.RequiredChain {
		return false
	}
	if sf.RequiredChain {
		return true
	}

	basePath, _, isMap := blueprint.ParseFieldPath(schemaPath)
	if !isMap {
		basePath = schemaPath
	}
	if isMap && hasUnconditionalOtherMapEntry(b, basePath, schemaPath, normFields) {
		return false
	}

	parts := strings.Split(basePath, ".")
	ancActive := true
	for i := 1; i < len(parts); i++ {
		anc := strings.Join(parts[:i], ".")
		if hasOtherActiveFieldUnder(anc, schemaPath, normFields) {
			ancActive = true
			continue
		}
		ancNode := lookupSchemaBranchNode(anc, knownNodes)
		if ancActive && ancNode != nil && ancNode.Required {
			_, _, indexed := cutArrayIndex(parts[i-1])
			if indexed && hasUnconditionalOtherArrayElement(b, anc, normFields) {
				ancActive = false
			} else {
				ancActive = true
			}
			continue
		}
		ancActive = false
	}
	return ancActive
}

func lookupSchemaBranchNode(anc string, knownNodes map[string]*schema.Node) *schema.Node {
	normAnc := arrayIdxRE.ReplaceAllString(anc, "[0]")
	if n, ok := knownNodes[normAnc]; ok {
		return n
	}
	if trimmed, ok := strings.CutSuffix(normAnc, "[0]"); ok {
		return knownNodes[trimmed]
	}
	return nil
}

func hasOtherActiveFieldUnder(anc, selfPath string, fields map[string]blueprint.Field) bool {
	for k, f := range fields {
		if isFieldEmpty(f) {
			continue
		}
		if k == selfPath || strings.HasPrefix(k, selfPath+".") || strings.HasPrefix(k, selfPath+"[") {
			continue
		}
		if k == anc || strings.HasPrefix(k, anc+".") || strings.HasPrefix(k, anc+"[") {
			return true
		}
	}
	return false
}

func hasUnconditionalOtherMapEntry(b *blueprint.Blueprint, basePath, selfPath string, fields map[string]blueprint.Field) bool {
	prefix := basePath + "["
	for k, f := range fields {
		if k == selfPath || !strings.HasPrefix(k, prefix) {
			continue
		}
		if isFieldUnconditional(b, f) {
			return true
		}
	}
	return false
}

func hasUnconditionalOtherArrayElement(b *blueprint.Blueprint, anc string, fields map[string]blueprint.Field) bool {
	open := strings.LastIndex(anc, "[")
	if open <= 0 {
		return false
	}
	arrPrefix := anc[:open+1]
	for k, f := range fields {
		if !strings.HasPrefix(k, arrPrefix) {
			continue
		}
		if k == anc || strings.HasPrefix(k, anc+".") || strings.HasPrefix(k, anc+"[") {
			continue
		}
		if isFieldUnconditional(b, f) {
			return true
		}
	}
	return false
}

func isFieldUnconditional(b *blueprint.Blueprint, f blueprint.Field) bool {
	return isFieldUnconditionalVisited(b, f, nil)
}

func isFieldUnconditionalVisited(b *blueprint.Blueprint, f blueprint.Field, visited map[string]bool) bool {
	if f.Value != "" || f.Raw != "" || f.Template != "" {
		return true
	}
	from := strings.TrimSpace(f.From)
	if from == "" {
		return false
	}
	ref, err := blueprint.ParseFrom(from)
	if err != nil {
		return false
	}
	if ref.IsCompositeMetadataName() {
		return true
	}
	if ref.Param != "" {
		return b != nil && isXRDParamRequired(b.Spec.XRD, ref.Param)
	}
	if ref.Env != "" && b != nil {
		envDecl, ok := b.Spec.Environment[ref.Env]
		return ok && envDecl.Default != ""
	}
	if ref.IsMetadataName() && b != nil {
		if visited[ref.Resource] {
			return false
		}
		target := b.ResourceNamed(ref.Resource)
		if target == nil {
			return true
		}
		if target.ForEach != "" {
			return false
		}
		targetName, ok := targetCustomNameField(target)
		if !ok {
			return true
		}
		return isMetadataNameFieldUnconditional(b, targetName, ref.Resource, visited)
	}
	return false
}

// isMetadataNameFieldUnconditional reports whether a target resource's custom
// metadata.name field guarantees a non-empty value when referenced via
// resources.<target>.metadata.name. Mirroring resolveMetadataNameRef, literals,
// templates, composite.metadata.name, and any params.* or env.* wire are
// unconditional (the latter two fall back to {{ $xr }}-<target>), while
// resources.<other>.status.* stays conditional and chained
// resources.<other>.metadata.name references are followed with cycle detection.
func isMetadataNameFieldUnconditional(b *blueprint.Blueprint, targetName blueprint.Field, targetResource string, visited map[string]bool) bool {
	if targetName.Value != "" || targetName.Raw != "" || targetName.Template != "" {
		return true
	}
	from := strings.TrimSpace(targetName.From)
	if from == "" {
		return false
	}
	ref, err := blueprint.ParseFrom(from)
	if err != nil {
		return false
	}
	if ref.IsCompositeMetadataName() || ref.Param != "" || ref.Env != "" {
		return true
	}
	if ref.IsMetadataName() {
		nextVisited := make(map[string]bool, len(visited)+1)
		for k, v := range visited {
			nextVisited[k] = v
		}
		nextVisited[targetResource] = true
		return isFieldUnconditionalVisited(b, targetName, nextVisited)
	}
	return false
}

func isParamPresent(p blueprint.Parameter) bool {
	return p.Required || p.Default != ""
}

func isXRDParamRequired(xrd blueprint.XRD, paramPath string) bool {
	parts := strings.Split(paramPath, ".")
	if len(parts) == 0 {
		return false
	}
	p, ok := xrd.Parameters[parts[0]]
	if !ok || !isParamPresent(p) {
		return false
	}
	for i := 1; i < len(parts); i++ {
		if p.Properties == nil {
			return false
		}
		sub, ok := p.Properties[parts[i]]
		if !ok || !isParamPresent(sub) {
			return false
		}
		p = sub
	}
	return true
}
