package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/koorikla/compositionfactory/internal/adopt"
	"github.com/koorikla/compositionfactory/internal/blueprint"
	"github.com/koorikla/compositionfactory/internal/xpkg"
	"sigs.k8s.io/yaml"
)

type adoptRequest struct {
	Manifest      string               `json:"manifest"`
	Persist       bool                 `json:"persist"`
	Provider      string               `json:"provider"`
	BaseBlueprint *blueprint.Blueprint `json:"baseBlueprint,omitempty"`
}

type adoptResponse struct {
	Blueprint  *blueprint.Blueprint `json:"blueprint"`
	LossReport *adopt.LossReport    `json:"lossReport,omitempty"`
	Persisted  bool                 `json:"persisted"`
}

func (srv *server) handleAdoptBlueprint(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "read request body: "+err.Error())
		return
	}

	var req adoptRequest
	trimmed := strings.TrimSpace(string(body))
	if strings.HasPrefix(trimmed, "{") {
		if err := json.Unmarshal(body, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid JSON request: "+err.Error())
			return
		}
	} else {
		// Allow raw YAML manifest in request body
		req.Manifest = string(body)
	}

	if req.Manifest == "" {
		writeJSONError(w, http.StatusBadRequest, "manifest cannot be empty")
		return
	}

	opts := adopt.Options{
		DefaultProviderRef: req.Provider,
	}
	if srv.Store != nil {
		opts.Store = srv.Store
		opts.CacheDir = srv.Store.Root
		ctx, cancel := context.WithTimeout(r.Context(), srv.sourceTimeout())
		defer cancel()
		opts.Context = ctx
		if srv.fetchCtx != nil {
			opts.Fetch = func(ref string) (*xpkg.Package, error) {
				return srv.fetchCtx(ctx, ref)
			}
		} else {
			opts.Fetch = srv.fetch
		}
	}
	target, validTarget := inspectAdoptManifest([]byte(req.Manifest))
	if req.BaseBlueprint != nil {
		if validTarget && baseBlueprintMatchesTarget(req.BaseBlueprint, target) {
			opts.BaseBlueprint = req.BaseBlueprint
		}
	} else if validTarget && !target.hasComposition && target.hasXRD && srv.Blueprint != "" {
		// Only load the workspace blueprint as BaseBlueprint when adopting an XRD
		// alone to complement it; a fresh Composition with baseBlueprint omitted
		// must not inherit spec.sources or metadata from whatever is on disk.
		if data, err := os.ReadFile(srv.Blueprint); err == nil {
			if existingBP, err := blueprint.Parse(data); err == nil && baseBlueprintMatchesTarget(existingBP, target) {
				opts.BaseBlueprint = existingBP
			}
		}
	}
	bp, report, err := adopt.Adopt([]byte(req.Manifest), opts)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	persisted := false
	if req.Persist && srv.Blueprint != "" {
		srv.mu.Lock()
		if ifMatch := r.Header.Get("If-Match"); ifMatch != "" {
			if cur, err := blueprint.Load(srv.Blueprint); err == nil {
				curBytes, err := json.Marshal(cur)
				if err == nil && !etagMatches(ifMatch, etagFor(curBytes)) {
					srv.mu.Unlock()
					writeJSONError(w, http.StatusPreconditionFailed, "precondition failed: If-Match header does not match current blueprint revision")
					return
				}
			}
		}
		if !srv.persistBlueprint(w, r, bp) {
			srv.mu.Unlock()
			return
		}
		srv.mu.Unlock()
		persisted = true
	}

	writeJSON(w, http.StatusOK, adoptResponse{
		Blueprint:  bp,
		LossReport: report,
		Persisted:  persisted,
	})
}

type manifestTarget struct {
	hasComposition bool
	hasXRD         bool
	group          string
	kind           string
}

// inspectAdoptManifest extracts whether the manifest carries a Composition or XRD
// and resolves the target XRD group and kind so unrelated BaseBlueprints are ignored.
func inspectAdoptManifest(manifest []byte) (manifestTarget, bool) {
	var docs []map[string]any
	for _, chunk := range blueprint.SplitDocs(manifest) {
		var doc map[string]any
		if err := yaml.Unmarshal(chunk, &doc); err != nil {
			return manifestTarget{}, false
		}
		if len(doc) == 0 {
			continue
		}
		if kind, _ := doc["kind"].(string); kind == "List" {
			if items, ok := doc["items"].([]any); ok {
				for _, item := range items {
					if itemMap, ok := item.(map[string]any); ok {
						docs = append(docs, itemMap)
					}
				}
				continue
			}
		}
		docs = append(docs, doc)
	}

	var compDocs []map[string]any
	var xrdDocs []map[string]any
	for _, d := range docs {
		switch kind, _ := d["kind"].(string); kind {
		case "Composition":
			compDocs = append(compDocs, d)
		case "CompositeResourceDefinition":
			xrdDocs = append(xrdDocs, d)
		}
	}

	if len(compDocs) > 0 {
		if len(compDocs) > 1 {
			return manifestTarget{hasComposition: true}, false
		}
		target := manifestTarget{hasComposition: true, hasXRD: len(xrdDocs) > 0}
		if spec, ok := compDocs[0]["spec"].(map[string]any); ok {
			if ctr, ok := spec["compositeTypeRef"].(map[string]any); ok {
				target.kind, _ = ctr["kind"].(string)
				if av, ok := ctr["apiVersion"].(string); ok {
					if parts := strings.Split(av, "/"); len(parts) == 2 {
						target.group = parts[0]
					}
				}
			}
		}
		if target.kind != "" {
			for _, xd := range xrdDocs {
				xSpec, _ := xd["spec"].(map[string]any)
				names, _ := xSpec["names"].(map[string]any)
				xrdKind, _ := names["kind"].(string)
				if xrdKind != "" && strings.EqualFold(xrdKind, target.kind) {
					if g, ok := xSpec["group"].(string); ok && g != "" {
						target.group = g
					}
					target.kind = xrdKind
					break
				}
			}
		}
		if target.kind == "" {
			target.kind = "XComposite"
		}
		if target.group == "" {
			target.group = "example.org"
		}
		return target, true
	}

	if len(xrdDocs) > 0 {
		target := manifestTarget{hasXRD: true}
		if xSpec, ok := xrdDocs[0]["spec"].(map[string]any); ok {
			target.group, _ = xSpec["group"].(string)
			if names, ok := xSpec["names"].(map[string]any); ok {
				target.kind, _ = names["kind"].(string)
			}
		}
		if target.group == "" || target.kind == "" {
			return target, false
		}
		return target, true
	}

	return manifestTarget{}, false
}

func baseBlueprintMatchesTarget(base *blueprint.Blueprint, target manifestTarget) bool {
	if base == nil {
		return false
	}
	if base.Spec.XRD.Kind != "" && target.kind != "" && !strings.EqualFold(base.Spec.XRD.Kind, target.kind) {
		return false
	}
	if base.Spec.XRD.Group != "" && target.group != "" && !strings.EqualFold(base.Spec.XRD.Group, target.group) {
		return false
	}
	return true
}
