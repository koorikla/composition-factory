/**
 * Region: PALETTE (left rail). Root element: #region-palette (see index.html).
 *
 * Tabs (prototype-exact):
 *   KINDS   — live /api/kinds grouped by group; server-side search (?q=);
 *             per-kind required-count badge; rows draggable with a
 *             dataTransfer JSON payload {kind, apiVersion, provider}.
 *   SHARED  — XRD parameters from doc.spec.xrd.parameters, rendered with the
 *             prototype's Vars card look; badge = fan-out count (wires.js).
 *   SOURCES — the server's provider list as src-rows. A declared source the
 *             server could not load is listed too, in a failed state with the
 *             fetch reason and a remove/replace action (CF-152): either edits
 *             spec.sources server-side, then the doc reloads and regenerates.
 *
 * Exported init(rootEl, {store, api}) is the single entry point — main.js
 * calls it once with the region root and the shared store/api.
 */

import { store as defaultStore } from "../store.js";
import * as defaultApi from "../api.js";
import { esc } from "../dom.js";
import { fanOut, envFanOut, findEnvWires } from "../wires.js";
import { famOf, uniqueResourceName, COLORS, deleteEnvKeyFromDoc } from "../utils.js";
import { cleanParamRefs } from "./inspector/xrd.js";
import { scaffoldResourceFields } from "./canvas.js";

const HINT_KINDS =
  'Drag a kind onto the canvas. Schemas load per-kind — <span class="mono">4.5 KB</span> median.';
const HINT_SHARED =
  'Wires are explicit in the doc — <span class="mono">from: params.X</span> on a resource field. Keys are dragged from the EnvironmentConfig card. Badge = fan-out.';
const HINT_SRC =
  'Pinned by digest in <span class="mono">.cf.lock</span> or discovered live from your cluster.';

/* ---------------- module-scoped state ---------------- */

let store = defaultStore;
let api = defaultApi;
let booted = false;

let tabsEl = null;
let searchWrapEl = null;
let searchEl = null;
let railEl = null;
let hintEl = null;

let rail = "kinds";          // "kinds" | "shared" | "src" | "guide"
let kinds = [];              // last /api/kinds result rows
let hiddenKinds = {};
let collapsedGroups = {};
let toastTimer = null;
let kindsError = null;       // verbatim server message, or null
let kindsLoaded = false;
let searchSeq = 0;
let debounceTimer = null;
let kindsCatMatches = [];

let paramFormOpen = false;
let paramErr = null;
let paramType = "string";    // add-form type; controls which inputs render
let paramMembers = [];       // typed-object member rows in the add form

let envFormOpen = false;
let envErr = null;
let envType = "string";      // environment add-form type

let providers = null;        // server-side cached providers, null = not loaded
let providersLoaded = false;
let providerSeq = 0;
let providerPollTimer = null;
let providersErr = null;     // verbatim server error from the last add/list
let replaceRef = null;       // failed source the add field is replacing (CF-152), or null
let catRows = null;          // catalogue search results, null = untouched
let catTimer = null;
let catQuery = "";           // active search query for catalogue
let fnRows = null;           // functions catalogue search results, null = untouched
let fnTimer = null;
let srcSubTab = "prov";      // "prov" | "fn" | "cls"
let expandedProvider = null; // ref whose detail row is open
let providerKinds = null;    // kinds of the expanded provider, null = loading
let clusterInfo = null;      // live cluster connection status
let clusterLoading = false;
let clusterErr = null;
let guideExamples = null;    // /api/examples starter blueprints, null = not loaded
let guideExamplesErr = null;
let guideExamplesLoading = false;
let guideExamplesSeq = 0;

function cleanProviderErr(err) {
  const m = (err && err.message) || String(err || "");
  return m.replace(/(https?:\/\/[^\s"'`<>?]+)\?[^\s"'`<>]+/g, "$1");
}

let previewTimer = null;
let previewFor = null;       // "kind|av" currently shown/loading
const previewCache = {};     // "kind|av" -> {total, required:[{path,type,description}]}
let lastSourcesSig = "";

/* ---------------- helpers & persistence ---------------- */



function loadHiddenKinds() {
  try {
    hiddenKinds = JSON.parse(localStorage.getItem("cf-hidden-kinds")) || {};
  } catch (_) {
    hiddenKinds = {};
  }
}

function saveHidden() {
  try {
    localStorage.setItem("cf-hidden-kinds", JSON.stringify(hiddenKinds));
  } catch (_) {
    /* private mode */
  }
}

// identity is kind|apiVersion — Namespaced and Cluster variants share the
// kind name under one provider (the classic kind-alone collision).
function isHidden(provider, kind, apiVersion) {
  const l = hiddenKinds[provider];
  return !!l && l.indexOf(kind + "|" + (apiVersion || "")) >= 0;
}

function showToast(html, onLinkClick) {
  var old = document.getElementById("palette-toast");
  if (old) old.remove();
  clearTimeout(toastTimer);
  var container = document.getElementById("toast-container") || document.body;
  var t = document.createElement("div");
  t.id = "palette-toast";
  t.className = "toast-bar";
  t.innerHTML = html;
  container.appendChild(t);
  if (onLinkClick) {
    t.addEventListener("click", function (e) {
      if (e.target.closest(".toast-link")) {
        onLinkClick();
        t.remove();
      }
    });
  }
  toastTimer = setTimeout(function () { if (t.parentNode) t.remove(); }, 6000);
}

export function switchTab(r) {
  if (r === "sources") r = "src";
  rail = r;
  providersErr = null;
  paramErr = null;
  envErr = null;
  clusterErr = null;
  if (tabsEl) {
    [].forEach.call(tabsEl.children, function (c) {
      c.setAttribute("aria-pressed", String(c.getAttribute("data-r") === rail));
    });
  }
  if (rail === "kinds") {
    loadKinds();
    loadProviders();
  }
  if (rail === "src") {
    if (providers === null) loadProviders();
    loadCluster();
    if (searchEl && searchEl.value) {
      searchEl.value = "";
      loadKinds();
    }
  }
  if (rail === "guide") {
    if (guideExamples === null || guideExamplesErr) {
      loadGuideExamples();
    }
  }
  drawRail();
}

/* ---------------- data loaders ---------------- */

/* ---- kinds fetch (server-side search via api.getKinds(q)) ---- */
function loadKinds() {
  const q = (rail === "kinds" && searchEl && searchEl.value || "").trim();
  const seq = ++searchSeq;
  if (!q) {
    kindsCatMatches = [];
  }
  const pKinds = api.getKinds(q);
  const pCat = q
    ? api.getCatalogue(q, "provider").catch(function () { return { providers: [] }; })
    : Promise.resolve({ providers: [] });
  Promise.all([pKinds, pCat]).then(function (results) {
    if (seq !== searchSeq) return; // stale response
    const d = results[0];
    const cat = results[1];
    kinds = d && d.kinds || [];
    kindsCatMatches = cat && cat.providers || [];
    kindsError = null;
    kindsLoaded = true;
    if (rail === "kinds" || rail === "src") drawRail();
  }, function (e) {
    if (seq !== searchSeq) return;
    kindsError = e.message;
    kindsLoaded = true;
    if (rail === "kinds" || rail === "src") drawRail();
  });
}

function loadCluster() {
  api.getCluster().then(function (info) {
    clusterInfo = info;
    if (rail === "src") drawRail();
  }).catch(function (e) {
    clusterInfo = { connected: false, error: e && e.message || String(e) };
    if (rail === "src") drawRail();
  });
}

function loadGuideExamples() {
  if (!api || typeof api.getExamples !== "function") return;
  if (guideExamplesLoading) return;
  guideExamplesLoading = true;
  const seq = ++guideExamplesSeq;
  api.getExamples().then(function (data) {
    if (seq !== guideExamplesSeq) return;
    guideExamplesLoading = false;
    const next = (data && data.examples) || [];
    const changed = guideExamplesErr !== null || JSON.stringify(guideExamples) !== JSON.stringify(next);
    guideExamples = next;
    guideExamplesErr = null;
    if (rail === "guide" && changed) drawRail();
  }).catch(function (err) {
    if (seq !== guideExamplesSeq) return;
    guideExamplesLoading = false;
    const nextErr = (err && err.message) || String(err || "Failed to load starter blueprints.");
    const changed = guideExamples === null || guideExamplesErr !== nextErr;
    guideExamplesErr = nextErr;
    if (guideExamples === null) guideExamples = [];
    if (rail === "guide" && changed) drawRail();
  });
}

function scheduleProviderPoll() {
  clearTimeout(providerPollTimer);
  providerPollTimer = setTimeout(pollBackgroundProviders, 500);
}

function loadProviders() {
  const seq = ++providerSeq;
  api.getProviders().then(function (r) {
    if (seq !== providerSeq) return;
    providers = r.providers || [];
    providersLoaded = true;
    const hasLoading = (providers || []).some(function (p) { return p.status === "loading"; });
    clearTimeout(providerPollTimer);
    if (hasLoading) {
      scheduleProviderPoll();
    } else {
      providerPollTimer = null;
    }
    if (rail === "src" || rail === "kinds") drawRail();
  }).catch(function () {
    if (seq !== providerSeq) return;
    providers = null;        // endpoint absent or down: fall back to doc sources
    providersLoaded = true;
    clearTimeout(providerPollTimer);
    providerPollTimer = null;
    if (rail === "src" || rail === "kinds") drawRail();
  });
}

function pollBackgroundProviders() {
  clearTimeout(providerPollTimer);
  const prevLoading = (providers || []).filter(function (p) { return p.status === "loading"; });
  api.getProviders().then(function (r) {
    ++providerSeq;
    providers = r.providers || [];
    providersLoaded = true;
    const stillLoading = (providers || []).filter(function (p) { return p.status === "loading"; });

    if (stillLoading.length > 0) {
      scheduleProviderPoll();
    } else {
      providerPollTimer = null;
    }

    if (prevLoading.length > 0) {
      loadKinds();
    }
    if (rail === "src" || rail === "kinds") drawRail();
  }).catch(function () {
    const stillLoading = (providers || []).some(function (p) { return p.status === "loading"; });
    if (stillLoading) {
      providerPollTimer = setTimeout(pollBackgroundProviders, 1000);
    } else {
      providerPollTimer = null;
    }
  });
}

function loadFunctions(q) {
  api.getCatalogue(q || "", "function").then(function (r) {
    fnRows = r.providers || [];
    if (rail === "src") drawRail();
  }).catch(function () {
    fnRows = [];
    if (rail === "src") drawRail();
  });
}

/* ---------------- tab renderers ---------------- */

function renderCatMatchReason(c, qLower) {
  if (!qLower || !c) return "";
  const isNameMatch = (c.name || "").toLowerCase().indexOf(qLower) !== -1;
  if (isNameMatch) return "";
  const spanOpen = '<span class="cat-match-reason dg" style="display:block;font-size:9.5px;color:var(--muted);margin-top:2px" title="';
  const matchedKind = c.matchedKind || c.matched_kind;
  if (matchedKind && matchedKind.toLowerCase().indexOf(qLower) !== -1) {
    return spanOpen + esc(matchedKind) + '">' + esc("Matches kind: " + matchedKind) + "</span>";
  }
  const matchedAlias = c.matchedAlias || c.matched_alias;
  if (matchedAlias && matchedAlias.toLowerCase().indexOf(qLower) !== -1) {
    const aliasKind = c.matchedAliasKind || c.matched_alias_kind;
    const label = aliasKind ? (matchedAlias + " (kind: " + aliasKind + ")") : matchedAlias;
    return spanOpen + esc(label) + '">' + esc("Matches alias: " + label) + "</span>";
  }
  if (c.description && c.description.toLowerCase().indexOf(qLower) !== -1) {
    return spanOpen + esc(c.description) + '">' + esc("Matches description: " + c.description) + "</span>";
  }
  return "";
}

function drawKindsEmpty(q) {
  const loading = (providers || []).filter(function (p) { return p.status === "loading"; });
  if (!q) {
    if (loading.length > 0) {
      const names = loading.map(function (p) { return (p.ref || "").split("/").pop() || p.ref; }).join(", ");
      return '<div class="empty" data-state="loading-providers" style="padding:18px 12px;text-align:center">' +
        '<div style="display:inline-flex;align-items:center;gap:6px;font-weight:600;color:var(--ink);margin-bottom:6px">' +
        '<span class="spinner"></span> Downloading provider schemas\u2026</div>' +
        '<div class="dg" style="color:var(--muted);font-size:11px;word-break:break-all">' + esc(names) + '</div>' +
        '<div class="dg" style="color:var(--faint);font-size:10.5px;margin-top:8px">Kinds will appear automatically once downloaded.</div>' +
        '</div>';
    }
    return '<div class="empty">No kinds available. Add a provider in <button class="btn link" data-tab-switch="src" style="font-weight:600;text-decoration:underline;cursor:pointer;color:inherit;background:none;border:none;padding:0;font-size:inherit">SOURCES</button> or run: <code>cf provider add &lt;ref&gt;</code>.</div>';
  }

  let h = '<div class="empty">';
  if (loading.length > 0) {
    const names = loading.map(function (p) { return (p.ref || "").split("/").pop() || p.ref; }).join(", ");
    h += '<div class="warnbar provider-download-banner" role="status" style="margin:0 0 10px;text-align:left;display:flex;align-items:center;gap:6px;background:var(--wire-status-soft);color:var(--wire-status)">' +
      '<span class="spinner"></span>' +
      '<span style="flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis">Downloading ' + esc(names) + '\u2026</span>' +
      '</div>';
  }
  if (providersErr) {
    h += '<div class="warnbar" role="alert" style="margin:0 0 10px;text-align:left;display:block;white-space:normal;word-break:break-word;overflow-wrap:anywhere;line-height:1.4">' + esc(providersErr) + '</div>';
  }
  h += '<div style="margin-bottom:8px">No kinds match search query. Add a provider in <button class="btn link" data-tab-switch="src" style="font-weight:600;text-decoration:underline;cursor:pointer;color:inherit;background:none;border:none;padding:0;font-size:inherit">SOURCES</button>.</div>';

  if (kindsCatMatches && kindsCatMatches.length > 0) {
    const doc = store && store.state && store.state.doc;
    const installed = (doc && doc.spec && doc.spec.sources) || [];
    const qLower = (q || "").toLowerCase();
    const rankedCat = kindsCatMatches.slice();
    if (qLower) {
      rankedCat.sort(function (a, b) {
        const aMatch = (a.name || "").toLowerCase().indexOf(qLower) !== -1;
        const bMatch = (b.name || "").toLowerCase().indexOf(qLower) !== -1;
        if (aMatch && !bMatch) return -1;
        if (!aMatch && bMatch) return 1;
        return 0;
      });
    }

    h += '<div style="margin-top:12px;text-align:left;border:1px solid var(--rule);border-radius:6px;background:var(--surface);overflow:hidden">';
    h += '<div style="padding:6px 10px;font-size:10px;font-weight:600;color:var(--muted);background:var(--sunk);border-bottom:1px solid var(--rule);text-transform:uppercase;letter-spacing:0.5px">Matching Catalogue Providers</div>';
    rankedCat.slice(0, 5).forEach(function (c) {
      const isInstalled = (installed || []).some(function (s) {
        if (/** @type {any} */ (s).error) return false;
        const sp = (s.provider || s.crds || "").split(":")[0];
        const cr = (c.ref || "").split(":")[0];
        return (s.provider || s.crds) === c.ref || (cr && sp && sp === cr);
      });
      const instInfo = (providers || []).find(function (p) { return p.ref === c.ref; });
      const countLabel = instInfo && instInfo.kinds ? 'Installed \u00b7 ' + instInfo.kinds + ' kinds' : 'Installed';
      const matchReasonHtml = renderCatMatchReason(c, qLower);

      h += '<div class="cat-row src-row' + (isInstalled ? ' is-installed' : '') + '" style="cursor:default" title="' + esc(c.description || c.name) + '">' +
        '<span class="cat-body" style="min-width:0;' + (isInstalled ? 'flex:1 1 100%' : 'flex:1') + '">' +
        '<span class="nm" style="display:block">' + esc(c.name) + '</span>' +
        '<span class="dg cat-ref" title="' + esc(c.ref || "") + '">' + esc(c.ref || "no published image \u2014 publishes elsewhere") + '</span>' +
        matchReasonHtml + '</span>' +
        (isInstalled
          ? '<span class="pill" style="font-size:9.5px;background:var(--wire-status-soft);color:var(--wire-status)">' + esc(countLabel) + '</span>'
          : (c.ref ? '<button class="btn sm cat-add" data-cat-ref="' + esc(c.ref) + '">Add</button>' : '')) +
        '</div>';
    });
    h += '</div>';
  }

  h += '</div>';
  return h;
}

function isNamespacedKind(k) {
  if (!k) return false;
  if (k.namespaced === true || k.scope === "Namespaced") return true;
  if (/\.m\./.test(k.apiVersion || "") || /\.m\./.test(k.group || "")) return true;
  return false;
}

function isV2Kind(k) {
  if (!k) return false;
  return /\.m\./.test(k.apiVersion || "") || /\.m\./.test(k.group || "");
}

function isNamespacedGroup(g, items) {
  if (/\.m\./.test(g || "")) return true;
  if (!items || !items.length) return false;
  if (items.some(function (k) { return k.provider === "cluster" || /\.ya?ml$/.test(k.provider || ""); })) return false;
  return items.every(isNamespacedKind);
}

function isV2Group(g, items) {
  if (/\.m\./.test(g || "")) return true;
  if (!items || !items.length) return false;
  return items.some(isV2Kind);
}

function isClusterGroup(g, items) {
  if (!items || !items.length) return false;
  if (isNamespacedGroup(g, items)) return false;
  if (items.some(function (k) { return k.provider === "cluster" || /\.ya?ml$/.test(k.provider || ""); })) return false;
  return items.every(function (k) {
    return k.scope === "Cluster" || k.namespaced === false || (!isNamespacedKind(k) && k.provider !== "k8s");
  });
}

function drawKinds() {
  if (kindsError) return '<div class="empty">' + esc(kindsError) + "</div>";
  if (!kindsLoaded || !providersLoaded) return '<div class="empty">Loading kinds…</div>';
  const q = (searchEl && searchEl.value || "").trim();
  const loading = (providers || []).filter(function (p) { return p.status === "loading"; });
  if (!kinds.length) {
    return drawKindsEmpty(q);
  }
  // Group by `group`, first-appearance order (header rows like the prototype).
  const order = [];
  const byGroup = {};
  kinds.forEach(function (k) {
    if (isHidden(k.provider, k.kind, k.apiVersion)) return;
    const g = k.group || k.apiVersion || "";
    if (!byGroup[g]) { byGroup[g] = []; order.push(g); }
    byGroup[g].push(k);
  });
  if (!order.length) {
    return drawKindsEmpty(q);
  }
  const doc = store.state.doc;
  const xrdScope = (doc && doc.spec && doc.spec.xrd && doc.spec.xrd.scope) || "Namespaced";
  const isNamespacedXRD = xrdScope !== "Cluster";

  // Rank matching groups above scope-mismatched groups
  order.sort(function (ga, gb) {
    const aItems = byGroup[ga] || [];
    const bItems = byGroup[gb] || [];
    const aMatch = isNamespacedXRD ? isNamespacedGroup(ga, aItems) : isClusterGroup(ga, aItems);
    const bMatch = isNamespacedXRD ? isNamespacedGroup(gb, bItems) : isClusterGroup(gb, bItems);
    if (aMatch && !bMatch) return -1;
    if (!aMatch && bMatch) return 1;
    return 0;
  });

  let h = "";
  if (loading.length > 0) {
    const names = loading.map(function (p) { return (p.ref || "").split("/").pop() || p.ref; }).join(", ");
    h += '<div class="warnbar provider-download-banner" role="status" style="margin:0 0 6px;padding:6px 10px;font-size:11px;background:var(--wire-status-soft);color:var(--wire-status);border-radius:4px;display:flex;align-items:center;gap:6px">' +
      '<span class="spinner"></span>' +
      '<span style="flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="' + esc(names) + '">Downloading ' + esc(names) + '\u2026</span>' +
      '</div>';
  }
  order.forEach(function (g) {
    const items = byGroup[g];
    items.sort(function (a, b) { return (a.kind || "").localeCompare(b.kind || ""); });

    const isNs = isNamespacedGroup(g, items);
    const isV2 = isV2Group(g, items);
    const isCluster = isClusterGroup(g, items);
    const matchesXRD = isNamespacedXRD ? isNs : isCluster;
    const isMismatch = isNamespacedXRD ? isCluster : isNs;

    let scopeTag = "";
    if (isNs) {
      const scopeLabel = isV2 ? "namespaced (v2)" : "namespaced";
      const tagText = matchesXRD ? scopeLabel + " \u00b7 matches XRD" : scopeLabel;
      const bg = matchesXRD ? "rgba(34,197,94,0.12)" : "rgba(255,255,255,0.06)";
      const color = matchesXRD ? "var(--ok)" : "var(--faint)";
      const title = matchesXRD ? "Matches composition XRD scope" : "Does not match composition XRD scope";
      scopeTag = '<span class="pill" style="font-size:9.5px;padding:1px 4px;background:' + bg + ';color:' + color + ';border-radius:3px" title="' + title + '">' + esc(tagText) + '</span>';
    } else if (isCluster) {
      const tagText = matchesXRD ? "cluster-scoped \u00b7 matches XRD" : "cluster-scoped";
      const bg = matchesXRD ? "rgba(34,197,94,0.12)" : "rgba(255,255,255,0.06)";
      const color = matchesXRD ? "var(--ok)" : "var(--faint)";
      const title = matchesXRD ? "Matches composition XRD scope" : "Does not match composition XRD scope";
      scopeTag = '<span class="pill" style="font-size:9.5px;padding:1px 4px;background:' + bg + ';color:' + color + ';border-radius:3px" title="' + title + '">' + esc(tagText) + '</span>';
    }

    const isCollapsible = isMismatch && items.length > 0;
    const isCollapsed = isCollapsible && collapsedGroups[g] !== false && !q;
    const arrow = isCollapsible
      ? '<span class="grp-toggle" style="font-size:9px;color:var(--faint);margin-right:4px;user-select:none">' + (isCollapsed ? '▶' : '▼') + '</span>'
      : '';
    const cursorStyle = isCollapsible ? 'cursor:pointer;' : '';

    h += '<div class="grp' + (isCluster ? ' grp-cluster' : '') + '"' +
      (isCollapsible ? ' data-grp-toggle="' + esc(g) + '"' : '') +
      ' style="' + cursorStyle + '">' +
      '<div class="grp-line">' + arrow + '<span class="lbl" title="' + esc(g) + '">' + esc(g) + '</span><span class="n">' + items.length + '</span></div>' +
      scopeTag + '</div>';

    if (!isCollapsed) {
      items.forEach(function (k) {
        const fam = famOf(k);
        const kClusterTag = k.provider === "cluster"
          ? '<span class="pill" style="font-size:9.5px;padding:1px 4px;background:rgba(6,182,212,0.12);color:#06b6d4;border-radius:3px">cluster</span>'
          : "";
        const isNsK = isNamespacedKind(k);
        const isV2K = isV2Kind(k);
        const isClusterK = !isNsK || k.scope === "Cluster" || k.namespaced === false;
        const kMatchesXRD = isNamespacedXRD ? isNsK : isClusterK;

        let kScopeTag = "";
        if (k.provider !== "cluster" && !/\.ya?ml$/.test(k.provider || "")) {
          if (isNsK) {
            const kScopeLabel = isV2K ? "namespaced (v2)" : "namespaced";
            kScopeTag = '<span class="pill" style="font-size:9px;padding:0 4px;border-radius:3px;background:' + (kMatchesXRD ? 'rgba(34,197,94,0.12);color:var(--ok)' : 'rgba(255,255,255,0.06);color:var(--faint)') + '" title="' + (kMatchesXRD ? 'Matches XRD scope' : 'Does not match XRD scope') + '">' + esc(kScopeLabel) + '</span>';
          } else if (isClusterK) {
            kScopeTag = '<span class="pill" style="font-size:9px;padding:0 4px;border-radius:3px;background:' + (kMatchesXRD ? 'rgba(34,197,94,0.12);color:var(--ok)' : 'rgba(255,255,255,0.06);color:var(--faint)') + '" title="' + (kMatchesXRD ? 'Matches XRD scope' : 'Does not match XRD scope') + '">cluster-scoped</span>';
          }
        }

        const fullTitle = k.kind +
          (k.apiVersion ? " \u00b7 " + k.apiVersion : "") +
          (k.provider ? " (" + k.provider + ")" : "");
        const metaTags = kClusterTag + kScopeTag;
        const metaHtml = metaTags ? '<div class="kind-meta">' + metaTags + '</div>' : '';
        h += '<div class="kind" draggable="true"' +
          ' title="' + esc(fullTitle) + '"' +
          ' tabindex="0" role="button" aria-label="Add ' + esc(k.kind) + '"' +
          ' data-kind="' + esc(k.kind) + '"' +
          ' data-av="' + esc(k.apiVersion) + '"' +
          ' data-provider="' + esc(k.provider || "") + '"' +
          ' data-fam="' + esc(fam) + '"' +
          ' data-fields="' + (k.fields || 0) + '"' +
          ' data-scope="' + (isNsK ? "Namespaced" : "Cluster") + '">' +
          '<span class="sw" style="background:' + COLORS[fam] + '"></span>' +
          '<span class="nm" title="' + esc(fullTitle) + '">' + esc(k.kind) + '</span>' +
          '<span class="req">' + (k.required | 0) + " req</span>" +
          metaHtml +
          '</div>';
      });
    }
  });
  return h;
}

function paramLines(p) {
  const lines = ["type " + (p.type || "string") + (p.required ? ", required" : "")];
  if (p.enum && p.enum.length) lines.push("enum " + p.enum.join(" | "));
  if (p.default !== undefined && p.default !== "") lines.push("default " + p.default);
  if (p.description) lines.push(p.description);
  return lines.map(esc).join("\n");
}

function memberSummary(props, depth) {
  if (!props) return "";
  return Object.keys(props).sort().map(function (mn) {
    const mp = props[mn];
    let row = '<div class="dg" style="padding-left:' + (depth * 8) + 'px">.' + esc(mn) + " \u00b7 " + esc(mp.type) +
      (mp.required ? " req" : "") + (mp.default ? " = " + esc(mp.default) : "") + "</div>";
    if (mp.type === "object") row += memberSummary(mp.properties, depth + 1);
    return row;
  }).join("");
}

function drawShared() {
  const doc = store.state.doc;
  if (!doc) return '<div class="empty">No document loaded.</div>';
  const params = doc.spec && doc.spec.xrd && doc.spec.xrd.parameters || {};
  const names = Object.keys(params);
  let h = '<div class="grp"><span class="lbl">Parameters</span><span class="n">' + names.length + "</span></div>";
  if (!names.length) h += '<div class="empty">No parameters declared.</div>';
  names.forEach(function (n) {
    h += '<div class="card"><div class="card-h">' +
      '<span class="nm" style="color:var(--shared)">$' + esc(n) + "</span>" +
      '<span class="sp"></span><span class="bind">' + fanOut(doc, n) + " bound</span>" +
      '<button class="del" data-param-del="' + esc(n) + '" title="Delete parameter">\u00d7</button></div>' +
      '<div class="card-b">' + paramLines(params[n]) +
      memberSummary(params[n].properties, 1) + "</div></div>";
  });
  if (!paramFormOpen) {
    h += '<div style="padding:8px 10px"><button class="btn sm" id="param-add-btn">+ Add parameter</button></div>';
  } else {
    h += '<div class="card" id="param-add-form" style="padding:8px 10px;display:flex;flex-direction:column;gap:6px">' +
      '<input id="param-add-name" class="search" placeholder="parameterName" aria-label="Parameter name">' +
      '<div style="display:flex;gap:6px;align-items:center">' +
      '<select id="param-add-type" class="search" style="flex:1" aria-label="Type">' +
      ["string","integer","number","boolean","object"].map(function (t) {
        return '<option value="' + t + '"' + (t === paramType ? " selected" : "") + ">" + t + "</option>";
      }).join("") + "</select>" +
      '<label style="display:flex;gap:4px;align-items:center;font-size:10.5px;color:var(--faint)">' +
      '<input type="checkbox" id="param-add-req">required</label></div>' +
      '<input id="param-add-default" class="search" placeholder="default (optional)"' +
      (paramType === "object" ? " hidden" : "") + ' aria-label="Default value">' +
      '<input id="param-add-enum" class="search" placeholder="enum values, comma-separated"' +
      (paramType === "string" ? "" : " hidden") + ' aria-label="Enum values">' +
      (paramType === "object"
        ? '<div class="dg">no members \u2192 a free-form string map (like tags); declare members for a typed object</div>' +
          paramMembers.map(function (m, mi) {
            return '<div style="display:flex;gap:4px;align-items:center">' +
              '<input class="search" data-member-name data-mi="' + mi + '" placeholder="memberName" value="' + esc(m.name) + '" style="flex:1;min-width:0">' +
              '<select class="search" data-member-type data-mi="' + mi + '" style="flex:0 0 auto">' +
              ["string","integer","number","boolean","object"].map(function (t) {
                return '<option' + (m.type === t ? " selected" : "") + ">" + t + "</option>";
              }).join("") + "</select>" +
              '<input class="search" data-member-default data-mi="' + mi + '" placeholder="default" value="' + esc(m.default || "") + '" style="flex:0 0 70px">' +
              '<button class="del" data-member-del="' + mi + '" title="Remove member">\u00d7</button></div>';
          }).join("") +
          '<button class="btn sm" id="param-add-member">+ member</button>'
        : "") +
      '<div style="display:flex;gap:6px">' +
      '<button class="btn sm pri" id="param-add-submit">Add</button>' +
      '<button class="btn sm" id="param-add-cancel">Cancel</button></div></div>';
  }
  if (paramErr) h += '<div class="warnbar" role="alert" style="margin:0 10px">' + esc(paramErr) + "</div>";

  const env = doc.spec && doc.spec.environment || {};
  const envKeys = Object.keys(env).sort();
  h += '<div class="grp"><span class="lbl">Environment</span><span class="n">' + envKeys.length + "</span></div>";
  if (!envKeys.length) {
    h += '<div class="empty">No environment declared.</div>';
  } else {
    h += '<div class="card" data-config="default">' +
      '<div class="card-h">' +
      '<span class="nm" style="color:var(--shared)">default</span>' +
      '<span class="sp"></span>' +
      '<span class="dg" style="font-size:9.5px;color:var(--faint)">EnvironmentConfig</span>' +
      '</div>' +
      '<div class="card-b" style="padding:0">';
    envKeys.forEach(function (k, idx) {
      const ek = /** @type {EnvironmentKey|Record<string, any>} */ (env[k] || {});
      const border = idx < envKeys.length - 1 ? "border-bottom:1px solid var(--rule);" : "";
      let lines = "type " + (ek.type || "string");
      if (ek.default !== undefined && ek.default !== "") lines += ", default " + ek.default;
      if (ek.description) lines += "\n" + ek.description;
      h += '<div class="env-row" data-env-row="' + esc(k) + '" style="padding:7px 9px;' + border + '">' +
        '<div style="display:flex;align-items:center;gap:6px">' +
        '<span class="nm" style="color:var(--shared);font-weight:600">$env.' + esc(k) + "</span>" +
        '<span class="sp"></span><span class="bind">' + envFanOut(doc, k) + " bound</span>" +
        '<button class="del" data-env-del="' + esc(k) + '" title="Delete environment key">\u00d7</button></div>' +
        '<div style="padding-top:3px;font-family:var(--mono);font-size:10px;color:var(--muted);white-space:pre-wrap">' + esc(lines) + "</div></div>";
    });
    h += '</div></div>';
  }
  if (!envFormOpen) {
    h += '<div style="padding:8px 10px"><button class="btn sm" id="env-add-btn">+ Add environment key</button></div>';
  } else {
    h += '<div class="card" id="env-add-form" style="padding:8px 10px;display:flex;flex-direction:column;gap:6px">' +
      '<input id="env-add-name" class="search" placeholder="keyName" aria-label="Environment key name">' +
      '<div style="display:flex;gap:6px;align-items:center">' +
      '<select id="env-add-type" class="search" style="flex:1" aria-label="Type">' +
      ["string","integer","number","boolean"].map(function (t) {
        return '<option value="' + t + '"' + (t === envType ? " selected" : "") + ">" + t + "</option>";
      }).join("") + "</select></div>" +
      '<input id="env-add-default" class="search" placeholder="default (optional)" aria-label="Default value">' +
      '<div style="display:flex;gap:6px">' +
      '<button class="btn sm pri" id="env-add-submit">Add</button>' +
      '<button class="btn sm" id="env-add-cancel">Cancel</button></div></div>';
  }
  if (envErr) h += '<div class="warnbar" role="alert" style="margin:0 10px">' + esc(envErr) + "</div>";
  return h;
}

function drawSources() {
  const doc = store.state.doc;
  if (!doc) return '<div class="empty">No document loaded.</div>';

  // Subtabs switcher
  let h = '<div style="padding:6px 10px 4px">' +
    '<div class="rtabs" id="src-subtabs">' +
    '<button data-src-sub="prov" aria-pressed="' + (srcSubTab === "prov") + '">Providers</button>' +
    '<button data-src-sub="fn" aria-pressed="' + (srcSubTab === "fn") + '">Functions</button>' +
    '<button data-src-sub="cls" aria-pressed="' + (srcSubTab === "cls") + '">Cluster</button>' +
    '</div></div>';

  if (srcSubTab === "fn") {
    h += '<div class="grp"><span class="lbl">Crossplane Functions</span></div>' +
      '<div style="padding:0 10px 6px"><input id="fn-search" class="search" placeholder="Search functions (kcl, ready, extra\u2026)" aria-label="Search functions"></div>';
    if (fnRows === null) {
      loadFunctions("");
      h += '<div class="empty">Loading functions catalogue\u2026</div>';
    } else if (!fnRows.length) {
      h += '<div class="empty">No function matches found.</div>';
    } else {
      h += '<div style="padding:0 10px 4px;font-size:10.5px;color:var(--faint)">Add steps to <code>spec.pipeline</code>:</div>';
      fnRows.forEach(function (c) {
        const isAdded = (doc.spec && doc.spec.pipeline || []).some(function (p) {
          return p.functionRef === c.name || (p.package && p.package.indexOf(c.name) !== -1);
        });
        h += '<div class="cat-row src-row" style="cursor:default;align-items:flex-start;padding:6px 10px;gap:6px" title="' + esc(c.description || c.name) + '">' +
          '<span class="sw" style="width:5px;height:24px;border-radius:1.5px;background:var(--wire-xrd);flex:0 0 auto;margin-top:2px"></span>' +
          '<span style="min-width:0;flex:1"><span class="nm" style="display:block;font-weight:600">' + esc(c.name) + "</span>" +
          '<span class="dg" style="display:block;font-size:10px;line-height:1.3;margin-top:1px;color:var(--muted)">' + esc(c.description || "") + '</span>' +
          '<span class="dg" style="display:block;font-size:9.5px;margin-top:2px;color:var(--faint);word-break:break-all">' + esc(c.ref || "") + '</span></span>' +
          (isAdded
            ? '<span class="pill" style="font-size:9.5px;background:var(--wire-status-soft);color:var(--wire-status);align-self:center;flex:0 0 auto">Active</span>'
            : '<button class="btn sm fn-add-pipe" data-add-fn-pipe="' + esc(c.name) + '|' + esc(c.ref || "") + '" style="align-self:center;flex:0 0 auto" title="Add step to pipeline">+ Pipe</button>') +
          "</div>";
      });
    }
    return h;
  }

  if (srcSubTab === "cls") {
    h += '<div class="grp"><span class="lbl">Live Cluster</span></div>';
    if (clusterLoading) {
      h += '<div class="empty">Syncing CRDs with cluster\u2026</div>';
    } else if (clusterInfo && clusterInfo.connected) {
      h += '<div class="src-row" style="cursor:default;padding:8px 10px">' +
        '<span class="sw" style="width:5px;height:22px;border-radius:1.5px;background:#06b6d4"></span>' +
        '<span style="min-width:0;flex:1"><span class="nm" style="display:block">' + esc(clusterInfo.context || "connected") + '</span>' +
        '<span class="dg">' + esc(clusterInfo.server || "") + ' \u00b7 ' + (clusterInfo.crdCount || 0) + ' CRDs</span></span>' +
        '<button class="btn sm" id="cluster-sync-btn" title="Sync CRDs from cluster">Sync</button></div>';
    } else {
      h += '<div style="padding:8px 10px;display:flex;flex-direction:column;gap:6px">' +
        '<div class="dg" style="color:var(--faint);font-size:10.5px">' + (clusterInfo && clusterInfo.error ? esc(clusterInfo.error) : "Not connected to a live Kubernetes cluster.") + '</div>' +
        '<button class="btn sm pri" id="cluster-sync-btn" style="align-self:flex-start">Connect &amp; Sync CRDs</button>' +
        '</div>';
    }
    if (clusterErr) h += '<div class="warnbar" role="alert" style="margin:0 10px">' + esc(clusterErr) + "</div>";
    return h;
  }

  // Providers tab
  const declaredSources = (doc.spec && doc.spec.sources || []).map(function (s) {
    const ref = s.provider || s.crds || "";
    const p = (providers || []).find(function (item) {
      if (item.ref === ref) return true;
      if (s.provider && item.ref) {
        const sp = s.provider.split(":")[0];
        const ip = item.ref.split(":")[0];
        return sp && ip && sp === ip;
      }
      return false;
    });
    /** @type {{ provider: string, digest: string, kinds: number, error: string, status: string, crds?: string, native?: boolean }} */
    const itemEntry = {
      provider: ref,
      digest: (p && p.digest) || "",
      kinds: (p && p.kinds) !== undefined ? p.kinds : 0,
      error: (p && p.error) || "",
      status: (p && p.status) || "",
      crds: s.crds,
      native: false
    };
    return itemEntry;
  });
  let sources = declaredSources.slice();
  (providers || []).forEach(function (p) {
    if (p.status === "loading") {
      const already = sources.some(function (s) {
        if (s.provider === p.ref) return true;
        if (s.provider && p.ref) {
          const sp = s.provider.split(":")[0];
          const ip = p.ref.split(":")[0];
          return sp && ip && sp === ip;
        }
        return false;
      });
      if (!already) {
        /** @type {{ provider: string, digest: string, kinds: number, error: string, status: string, crds?: string, native?: boolean }} */
        const loadEntry = {
          provider: p.ref,
          digest: p.digest || "",
          kinds: p.kinds || 0,
          error: p.error || "",
          status: "loading",
          native: false
        };
        sources.push(loadEntry);
      }
    }
  });
  const nativeCount = kinds.filter(function (k) { return k.provider === "k8s"; }).length;
  const docUsesK8s = (doc.spec && doc.spec.resources || []).some(function (r) { return r.provider === "k8s"; });
  if (nativeCount || docUsesK8s) {
    sources = sources.concat([{ provider: "k8s", digest: "", kinds: nativeCount, error: "", status: "", native: true }]);
  }
  h += '<div class="grp"><span class="lbl">Installed Providers</span><span class="n">' + sources.length + "</span></div>";
  h += '<div style="padding:2px 10px 8px"><button class="btn" id="addCrdsBtn" ' +
    'title="Add any CRD-backed kind (an Argo Workflow, another composition\u2019s XR\u2026) from a CRD manifest file">+ Add CRDs from file</button>' +
    '<input type="file" id="addCrdsFile" accept=".yaml,.yml" hidden></div>';
  if (!declaredSources.length && !sources.some(function (s) { return s.status === "loading"; })) h += '<div class="empty">No sources declared.</div>';
  sources.forEach(function (s) {
    const ref = s && s.provider || "";
    if (s.error) {
      // A declared source that failed to load: no digest, no kinds, nothing
      // to expand — the row carries the reason and the two ways out.
      h += '<div class="src-row" data-ref="' + esc(ref) + '" data-state="failed" style="cursor:default;align-items:flex-start;flex-wrap:wrap" ' +
        'title="This source is declared in the blueprint but could not be loaded">' +
        '<span class="sw" style="width:5px;height:22px;border-radius:1.5px;background:var(--err)"></span>' +
        '<span style="min-width:0;flex:1"><span class="nm" style="display:block">' + esc(ref.split("/").pop()) + "</span>" +
        '<span class="dg" style="display:block;word-break:break-all">' + esc(ref) + '</span>' +
        '<span class="dg src-fail-reason" role="alert" style="display:block;color:var(--err);white-space:normal;word-break:break-word;margin-top:2px">' + esc(s.error) + '</span></span>' +
        '<span class="pill" style="background:transparent;color:var(--err);border:1px solid var(--err);flex:0 0 auto;margin-top:3px">failed</span>' +
        '<button class="btn sm" data-replace-ref="' + esc(ref) + '" style="flex:0 0 auto" title="Replace this source with another ref (e.g. a version that exists)">Replace</button>' +
        '<button class="del src-row-remove" data-remove-ref="' + esc(ref) + '" title="Remove this source from the blueprint">&#215;</button>' +
        '</div>';
      return;
    }
    if (s.status === "loading") {
      const fam = famOf(ref);
      h += '<div class="src-row" data-ref="' + esc(ref) + '" data-state="loading" style="cursor:default;align-items:flex-start;flex-wrap:wrap" ' +
        'title="Downloading provider package in background">' +
        '<span class="sw" style="width:5px;height:22px;border-radius:1.5px;background:' + COLORS[fam] + '"></span>' +
        '<span style="min-width:0;flex:1"><span class="nm" style="display:block">' + esc(ref.split("/").pop()) + "</span>" +
        '<span class="dg" style="display:block;word-break:break-all">' + esc(ref) + '</span>' +
        '<span class="dg" style="display:block;color:var(--muted);margin-top:2px"><span class="spinner" style="margin-right:4px"></span>Downloading schemas\u2026</span></span>' +
        '<span class="pill" style="font-size:9.5px;background:var(--wire-status-soft);color:var(--wire-status);display:inline-flex;align-items:center;gap:4px;flex:0 0 auto;margin-top:3px"><span class="spinner"></span>downloading</span>' +
        '</div>';
      return;
    }
    const fam = famOf(ref);
    const meta = (s.digest ? s.digest.slice(0, 19) : "") + (s.kinds ? " \u00b7 " + s.kinds + " kinds" : "");
    h += '<div class="src-row" data-ref="' + esc(ref) + '" style="cursor:pointer" title="Click for details" aria-expanded="' + (expandedProvider === ref) + '">' +
      '<span class="sw" style="width:5px;height:22px;border-radius:1.5px;background:' + COLORS[fam] + '"></span>' +
      '<span style="min-width:0;flex:1"><span class="nm" style="display:block">' + esc(ref.split("/").pop()) + "</span>" +
      '<span class="dg" style="display:block;white-space:nowrap;overflow:hidden;text-overflow:ellipsis" title="' + esc(meta || ref) + '">' + esc(meta || ref) + '</span></span>' +
      (s.native ? "" : '<button class="del src-row-remove" data-remove-ref="' + esc(ref) + '" title="Remove this provider from sources">&#215;</button>') +
      '</div>';
    if (expandedProvider === ref) {
      const hiddenList = hiddenKinds[ref] || [];
      const kindsHtml = providerKinds === null
        ? '<div class="g">loading kinds\u2026</div>'
        : '<label style="display:flex;gap:6px;align-items:center;font-size:10.5px;margin:2px 0">' +
          '<input type="checkbox" data-pick-all data-ref="' + esc(ref) + '"' +
          (hiddenList.length === 0 ? " checked" : "") + ">show all kinds</label>" +
          providerKinds.map(function (k) {
            return '<label style="display:flex;gap:6px;align-items:center;font-size:10.5px">' +
              '<input type="checkbox" data-pick-kind="' + esc(k.kind) + '" data-av="' + esc(k.apiVersion) + '" data-ref="' + esc(ref) + '"' +
              (isHidden(ref, k.kind, k.apiVersion) ? "" : " checked") + ">" +
              '<span style="font-family:var(--mono);font-size:11px">' + esc(k.kind) + "</span>" +
              '<span class="dg" style="margin-left:auto">' + esc(k.scope) + "</span></label>";
          }).join("");
      h += '<div class="src-detail" style="padding:4px 12px 10px 22px;display:flex;flex-direction:column;gap:3px">' +
        '<span class="dg" style="word-break:break-all" title="Full registry reference">' + esc(ref) + "</span>" +
        (s.digest ? '<span class="dg" style="word-break:break-all">' + esc(s.digest) + "</span>" : "") +
        (s.native ? "" :
          '<button class="btn sm" id="src-remove-btn" style="align-self:flex-start;margin:2px 0 4px" ' +
          'title="Remove this provider from sources">Remove provider</button>') +
        kindsHtml + "</div>";
    }
  });
  if (replaceRef) {
    h += '<div id="src-replace-note" class="dg" style="padding:6px 10px 0;display:flex;gap:6px;align-items:center;white-space:normal">' +
      '<span style="min-width:0;flex:1;word-break:break-all">Replacing <b>' + esc(replaceRef) + '</b> \u2014 enter the new ref and press Replace.</span>' +
      '<button class="btn sm" id="src-replace-cancel" title="Keep the failed source as it is">Cancel</button></div>';
  }
  h += '<div style="padding:8px 10px;display:flex;gap:6px">' +
    '<input id="src-add-ref" class="search" style="flex:1;min-width:0" placeholder="ghcr.io/\u2026/provider-x:vN" aria-label="' + (replaceRef ? "Replacement provider ref" : "Provider ref") + '">' +
    '<button class="btn sm" id="src-add-btn">' + (replaceRef ? "Replace" : "Add") + '</button></div>';
  // add/remove failures surface here, verbatim (the refactor that added
  // the functions rail dropped this render and the add handler with it —
  // both are load-bearing: without them the Add button is silently dead)
  if (providersErr) h += '<div class="warnbar" role="alert" style="margin:0 10px;display:block;white-space:normal;word-break:break-word;overflow-wrap:anywhere;line-height:1.4;text-align:left">' + esc(providersErr) + "</div>";
  h += '<div class="grp"><span class="lbl">Providers Catalogue</span></div>' +
    '<div style="padding:0 10px 6px"><input id="cat-search" class="search" placeholder="Search OSS providers\u2026" aria-label="Search catalogue"></div>';
  if (catRows === null) {
    h += '<div class="empty">Type to search the catalogue.</div>';
  } else if (!catRows.length) {
    h += '<div class="empty">No catalogue matches.</div>';
  } else {
    var curSearch = railEl && railEl.querySelector ? railEl.querySelector("#cat-search") : null;
    var activeQ = catQuery || (curSearch && curSearch.value ? curSearch.value.trim() : "");
    var qLower = activeQ.toLowerCase();
    var ranked = catRows.slice();
    if (qLower) {
      ranked.sort(function (a, b) {
        var aMatch = (a.name || "").toLowerCase().indexOf(qLower) !== -1;
        var bMatch = (b.name || "").toLowerCase().indexOf(qLower) !== -1;
        if (aMatch && !bMatch) return -1;
        if (!aMatch && bMatch) return 1;
        return 0;
      });
    }
    ranked.slice(0, 20).forEach(function (c) {
      var isInstalled = (sources || []).some(function (s) {
        if (s.error) return false;            // a failed source serves nothing
        var sp = (s.provider || "").split(":")[0];
        var cr = (c.ref || "").split(":")[0];
        return s.provider === c.ref || (cr && sp && sp === cr);
      });
      var instInfo = (providers || []).find(function (p) { return p.ref === c.ref; });
      var countLabel = instInfo && instInfo.kinds ? "Installed \u00b7 " + instInfo.kinds + " kinds" : "Installed";
      var matchReasonHtml = renderCatMatchReason(c, qLower);
      h += '<div class="cat-row src-row' + (isInstalled ? " is-installed" : "") + '" style="cursor:default" title="' + esc(c.description || c.name) + '">' +
        '<span class="cat-body" style="min-width:0;' + (isInstalled ? 'flex:1 1 100%' : 'flex:1') + '">' +
        '<span class="nm" style="display:block">' + esc(c.name) + "</span>" +
        '<span class="dg cat-ref" title="' + esc(c.ref || "") + '">' + esc(c.ref || "no published image \u2014 publishes elsewhere") + "</span>" +
        matchReasonHtml + "</span>" +
        (isInstalled
          ? '<span class="pill" style="font-size:9.5px;background:var(--wire-status-soft);color:var(--wire-status)">' + esc(countLabel) + "</span>"
          : (c.ref ? '<button class="btn sm cat-add" data-cat-ref="' + esc(c.ref) + '">Add</button>' : "")) +
        "</div>";
    });
  }
  // Live Kubernetes Cluster section
  h += '<div class="grp"><span class="lbl">Live Cluster</span></div>';
  if (clusterLoading) {
    h += '<div class="empty">Syncing CRDs with cluster\u2026</div>';
  } else if (clusterInfo && clusterInfo.connected) {
    h += '<div class="src-row" style="cursor:default;padding:8px 10px">' +
      '<span class="sw" style="width:5px;height:22px;border-radius:1.5px;background:#06b6d4"></span>' +
      '<span style="min-width:0;flex:1"><span class="nm" style="display:block">' + esc(clusterInfo.context || "connected") + '</span>' +
      '<span class="dg">' + esc(clusterInfo.server || "") + ' \u00b7 ' + (clusterInfo.crdCount || 0) + ' CRDs</span></span>' +
      '<button class="btn sm" id="cluster-sync-btn" title="Sync CRDs from cluster">Sync</button></div>';
  } else {
    h += '<div style="padding:8px 10px;display:flex;flex-direction:column;gap:6px">' +
      '<div class="dg" style="color:var(--faint);font-size:10.5px">' + (clusterInfo && clusterInfo.error ? esc(clusterInfo.error) : "Not connected to a live Kubernetes cluster.") + '</div>' +
      '<button class="btn sm pri" id="cluster-sync-btn" style="align-self:flex-start">Connect &amp; Sync CRDs</button>' +
      '</div>';
  }
  if (clusterErr) h += '<div class="warnbar" role="alert" style="margin:0 10px">' + esc(clusterErr) + "</div>";
  return h;
}

function drawGuide() {
  function sec(t, body) {
    return '<div class="grp"><span class="lbl">' + t + '</span></div>' +
      '<div style="padding:4px 12px 10px;font-size:11px;line-height:1.55;color:var(--ink-2)">' + body + "</div>";
  }
  function kbd(k) { return '<b style="font-family:var(--mono);font-size:10px">' + k + "</b>"; }
  const mod = /Mac/.test(navigator.platform) ? "\u2318" : "Ctrl";
  let examplesHtml;
  if (guideExamples === null) {
    examplesHtml = '<div class="dg" style="margin-top:6px;color:var(--faint)">Loading starter blueprints\u2026</div>';
  } else if (guideExamplesErr && guideExamples.length === 0) {
    examplesHtml = '<div class="warnbar" role="alert" style="margin-top:6px">' + esc(guideExamplesErr) + "</div>";
  } else if (guideExamples.length === 0) {
    examplesHtml = '<div class="dg" style="margin-top:6px;color:var(--faint)">No starter blueprints available.</div>';
  } else {
    examplesHtml = '<div class="guide-ex-list">' +
      guideExamples.map(function (ex) {
        const ic = ex.icon || { label: "EX", color: "var(--wire-xrd)" };
        const title = ex.description ? (' title="' + esc(ex.description) + '"') : "";
        return '<button class="btn sm guide-ex-btn" data-guide-example="' + esc(ex.id) + '"' + title + '>' +
          '<span class="guide-ex-icon" style="background:' + esc(ic.color || "var(--wire-xrd)") + '">' + esc(ic.label || "EX") + "</span>" +
          '<span class="guide-ex-name">' + esc(ex.name || ex.id) + "</span>" +
          "</button>";
      }).join("") +
      "</div>";
  }
  return sec("Starter Blueprints",
      "Explore canonical compositions (click to load):" +
      examplesHtml) +
    sec("The loop",
      "1. <b>Discover &amp; Add Sources:</b> Add provider packages in SOURCES or scan live cluster CRDs.<br>" +
      "2. <b>Compose Kinds:</b> Drag a kind from KINDS onto the canvas \u2014 every field validates against real provider schemas.<br>" +
      "3. <b>Wire Parameters &amp; Status:</b> Drag parameter dots onto resource cards to bind inputs, or status ports to dependent fields.<br>" +
      "4. <b>Inspect &amp; Refine:</b> Edit values, envelopes, pipeline steps, and conditionals in the inspector.<br>" +
      "5. <b>Live Generation:</b> The generated YAML below updates live and is written by <b>cf gen</b> byte-for-byte the same.") +
    sec("Wires",
      '<span style="color:var(--wire-xrd)">\u2500\u2500</span> XRD spec (params.X) \u00b7 ' +
      '<span style="color:var(--shared)">\u2500\u2500</span> shared (one parameter feeding multiple fields) \u00b7 ' +
      '<span style="color:var(--wire-status)">\u2500\u2500</span> status wire (resources.A.status.atProvider.X) \u00b7 ' +
      '<span style="color:var(--wire-ref)">\u2500\u2500</span> native ref (Kubernetes references)') +
    sec("Keyboard &amp; Gestures",
      kbd(mod + "C") + " / " + kbd(mod + "V") + " copy &amp; paste to duplicate a resource \u00b7 " +
      kbd(mod + "Z") + " / " + kbd("Shift+" + mod + "Z") + " undo &amp; redo \u00b7 " +
      kbd("Delete") + " remove card or selected wire \u00b7 " +
      kbd("Ctrl+B") + " toggle File Tree Explorer \u00b7 " +
      "wheel zooms to the cursor, " + kbd("Shift+wheel") + " pans (or drag the empty ground), " + kbd("\u2302") + " resets zoom.") +
    sec("Validate",
      "Runs a real <b>crossplane composition render</b> against a sample XR synthesized " +
      "from your XRD \u2014 the chip reports the composed resource count or the engine's " +
      "error verbatim.") +
    sec("Files",
      "Generate writes compositions/, xrds/, functions.yaml, and providerconfigs/ to the output directory " +
      "cf serve was started with; the blueprint file is the single source of truth.");
}

function drawRail() {
  if (searchWrapEl) searchWrapEl.style.display = rail === "kinds" ? "" : "none";
  let h, hint;
  if (rail === "kinds") { h = drawKinds(); hint = HINT_KINDS; }
  else if (rail === "shared") { h = drawShared(); hint = HINT_SHARED; }
  else if (rail === "guide") { h = drawGuide(); hint = ""; }
  else { h = drawSources(); hint = HINT_SRC; }
  // A re-render (e.g. the providers list arriving) must not eat what the
  // user is typing into the add-provider field.
  var keepIds = ["src-add-ref", "cat-search", "fn-search", "param-add-name", "param-add-type", "param-add-req", "env-add-name", "env-add-type", "env-add-default"];
  var kept = {};
  keepIds.forEach(function (id) {
    var el = railEl.querySelector("#" + id);
    if (el) kept[id] = {
      v: el.type === "checkbox" ? el.checked : el.value,
      focus: document.activeElement === el,
      selStart: el.selectionStart,
      selEnd: el.selectionEnd,
    };
  });
  railEl.innerHTML = h;
  keepIds.forEach(function (id) {
    var st = kept[id], el = railEl.querySelector("#" + id);
    if (!st || !el) return;
    if (el.type === "checkbox") el.checked = st.v; else el.value = st.v;
    if (st.focus) {
      el.focus();
      if (typeof st.selStart === "number" && typeof st.selEnd === "number") {
        try { el.setSelectionRange(st.selStart, st.selEnd); } catch (_) {}
      }
    }
  });
  if (hintEl) hintEl.innerHTML = hint;
}

/* ---------------- member sync & previews ---------------- */

function syncMemberRows() {
  railEl.querySelectorAll("[data-member-name]").forEach(function (el) {
    const mi = Number(el.getAttribute("data-mi"));
    if (paramMembers[mi]) paramMembers[mi].name = el.value;
  });
  railEl.querySelectorAll("[data-member-type]").forEach(function (el) {
    const mi = Number(el.getAttribute("data-mi"));
    if (paramMembers[mi]) paramMembers[mi].type = el.value;
  });
  railEl.querySelectorAll("[data-member-default]").forEach(function (el) {
    const mi = Number(el.getAttribute("data-mi"));
    if (paramMembers[mi]) paramMembers[mi].default = el.value;
  });
}

export function hideKindPreview() {
  clearTimeout(previewTimer); previewTimer = null; previewFor = null;
  const el = document.getElementById("kind-preview");
  if (el) {
    el.hidden = true;
    el.remove();
  }
}

function showKindPreview(row) {
  const kind = row.getAttribute("data-kind"), av = row.getAttribute("data-av");
  const key = kind + "|" + av;
  previewFor = key;
  const paint = function (info) {
    if (previewFor !== key) return;
    let el = document.getElementById("kind-preview");
    if (!el) {
      el = document.createElement("div");
      el.id = "kind-preview";
      el.style.cssText = "position:fixed;z-index:50;max-width:260px;background:var(--surface);" +
        "border:1px solid var(--rule-2);border-radius:7px;box-shadow:var(--shadow-lg);" +
        "padding:9px 11px;font-size:10.5px;pointer-events:none";
      document.body.appendChild(el);
    }
    const r = row.getBoundingClientRect();
    el.style.left = (r.right + 8) + "px";
    el.style.top = Math.min(r.top, innerHeight - 180) + "px";
    const scope = row.getAttribute("data-scope") || (/\.m\./.test(av) || row.getAttribute("data-provider") === "k8s" ? "Namespaced" : "Cluster");
    const prov = row.getAttribute("data-provider");
    let h = '<div style="font-family:var(--mono);font-size:12px;font-weight:600">' + esc(kind) + "</div>" +
      '<div class="dg" style="margin:1px 0 6px">' + esc(av) + " \u00b7 " + scope + (prov ? " \u00b7 " + esc(prov) : "") + "</div>";
    if (info) {
      if (info.missingSchema) {
        h += '<div class="dg" style="margin-bottom:4px">No schema found for kind ' + esc(kind) + '.</div>' +
          '<div class="dg">Run: <code>cf provider add ' + esc(info.provider || "<ref>") + '</code></div>';
      } else {
        h += '<div class="dg" style="margin-bottom:4px">' + info.total + " fields \u00b7 " +
          info.required.length + " required</div>";
        info.required.slice(0, 5).forEach(function (f) {
          h += '<div style="margin-bottom:3px"><span style="font-family:var(--mono)">' + esc(f.path) +
            '</span> <span class="dg">' + esc(f.type) + "</span>" +
            (f.description ? '<div class="dg" style="font-size:9.5px;line-height:1.4">' +
              esc(f.description.slice(0, 110)) + (f.description.length > 110 ? "\u2026" : "") + "</div>" : "") +
            "</div>";
        });
      }
    } else {
      h += '<div class="dg">loading\u2026</div>';
    }
    el.hidden = false;
    el.innerHTML = h;
  };
  if (previewCache[key]) { paint(previewCache[key]); return; }
  paint(null);
  let total = row.hasAttribute("data-fields") ? Number(row.getAttribute("data-fields")) : NaN;
  if (isNaN(total)) {
    const kRec = kinds.find(function (k) { return k.kind === kind && k.apiVersion === av; });
    total = kRec && typeof kRec.fields === "number" ? kRec.fields : NaN;
  }
  api.getKindFields(av, kind, { requiredOnly: true }).then(function (req) {
    const resolvedTotal = !isNaN(total) ? Math.max(total, (req.fields || []).length) : (req.total || (req.fields || []).length || 0);
    previewCache[key] = { total: resolvedTotal, required: req.fields || [] };
    paint(previewCache[key]);
  }).catch(function () {
    if (previewFor === key) {
      const prov = row.getAttribute("data-provider");
      previewCache[key] = { missingSchema: true, provider: prov };
      paint(previewCache[key]);
    }
  });
}

/* ---------------- kind placement (CF-050) ---------------- */



function nextCardPosition(d) {
  const positions = store.state.positions || {};
  const resources = (d && d.spec && d.spec.resources) || [];
  const canvasEl = typeof document !== "undefined" ? document.getElementById("canvas") : null;

  const DEFAULT_W = 240;
  const DEFAULT_H = 160;
  const MAX_NEW_W = 340; // .node max-width in proto.css
  const NEW_CARD_H = 480;
  const GAP_X = 32;
  const GAP_Y = 24;
  const BASE_X = 330;
  const START_Y = 40;
  const COL_MAX_Y = 560;

  const rects = [];
  const sourceRects = [];
  const resourceXs = [];
  const seenIds = new Set();

  function escapeId(id) {
    return typeof CSS !== "undefined" && CSS.escape ? CSS.escape(id) : id;
  }

  function addRect(id, isSource) {
    if (!id || seenIds.has(id)) return;
    seenIds.add(id);
    const el = /** @type {HTMLElement | null} */ (canvasEl ? canvasEl.querySelector('.node[data-id="' + escapeId(id) + '"]') : null);
    const p = positions[id];
    const x = p ? p.x : (el ? el.offsetLeft : NaN);
    const y = p ? p.y : (el ? el.offsetTop : NaN);
    if (isNaN(x) || isNaN(y)) return;
    const stackExtra = (el && el.classList && el.classList.contains("stack")) ? 8 : 0;
    const w = (el && el.offsetWidth > 0 ? el.offsetWidth : DEFAULT_W) + stackExtra;
    const h = (el && el.offsetHeight > 0 ? el.offsetHeight : DEFAULT_H) + stackExtra;
    const rect = { x: x, y: y, w: w, h: h };
    rects.push(rect);
    if (isSource) {
      sourceRects.push(rect);
    } else {
      resourceXs.push(x);
    }
  }

  addRect("xrd", true);
  addRect("environment", true);
  resources.forEach(function (r) {
    if (r && r.name) addRect(r.name, false);
  });
  if (canvasEl) {
    canvasEl.querySelectorAll(".node[data-id]").forEach(function (el) {
      const id = el.getAttribute("data-id");
      addRect(id, id === "xrd" || id === "environment");
    });
  }

  function overlaps(a, b) {
    return a.x < b.x + b.w + GAP_X &&
      b.x < a.x + a.w + GAP_X &&
      a.y < b.y + b.h + GAP_Y &&
      b.y < a.y + a.h + GAP_Y;
  }

  // Keep the starting resource column clear of xrd/environment cards.
  let startX = BASE_X;
  sourceRects.sort(function (a, b) { return a.x - b.x; });
  for (let i = 0; i < sourceRects.length; i++) {
    const s = sourceRects[i];
    if (s.x < startX + MAX_NEW_W + GAP_X && s.x + s.w + GAP_X > startX) {
      startX = s.x + s.w + GAP_X;
    }
  }

  // Phase 1: try placing below existing cards in an existing column (within COL_MAX_Y).
  const existingCols = [startX];
  resourceXs.forEach(function (x) {
    if (x >= startX && existingCols.indexOf(x) === -1) existingCols.push(x);
  });
  existingCols.sort(function (a, b) { return a - b; });

  for (let ci = 0; ci < existingCols.length; ci++) {
    const colX = existingCols[ci];
    let y = START_Y;
    for (let step = 0; step <= rects.length; step++) {
      const cand = { x: colX, y: y, w: MAX_NEW_W, h: NEW_CARD_H };
      let maxBottom = -1;
      for (let ri = 0; ri < rects.length; ri++) {
        if (overlaps(cand, rects[ri])) {
          const bottom = rects[ri].y + rects[ri].h + GAP_Y;
          if (bottom > maxBottom) maxBottom = bottom;
        }
      }
      if (maxBottom < 0) {
        if (y <= COL_MAX_Y) return { x: colX, y: y };
        break;
      }
      y = maxBottom;
      if (y > COL_MAX_Y) break;
    }
  }

  // Phase 2: start a new column at START_Y that is horizontally clear of all existing cards.
  const newCols = [startX];
  rects.forEach(function (r) {
    const nx = r.x + r.w + GAP_X;
    if (nx >= startX && newCols.indexOf(nx) === -1) newCols.push(nx);
  });
  newCols.sort(function (a, b) { return a - b; });

  for (let ci = 0; ci < newCols.length; ci++) {
    const colX = newCols[ci];
    const blocked = rects.some(function (r) {
      return colX < r.x + r.w + GAP_X && r.x < colX + MAX_NEW_W + GAP_X;
    });
    if (!blocked) {
      return { x: colX, y: START_Y };
    }
  }

  return { x: startX, y: START_Y };
}

async function placeKind(kindName, apiVersion, provider) {
  const d = store.state.doc;
  if (!d || !kindName) return;

  let resolvedAv = apiVersion || "";
  let resolvedProvider = provider || "";
  if (!resolvedAv || !resolvedProvider) {
    const match = kinds.find(function (k) {
      return k.kind === kindName &&
        (!resolvedAv || k.apiVersion === resolvedAv) &&
        (!resolvedProvider || (k.provider || "") === resolvedProvider);
    });
    if (match) {
      if (!resolvedAv) resolvedAv = match.apiVersion || "";
      if (!resolvedProvider) resolvedProvider = match.provider || "";
    }
  }

  let flds = null;
  if (resolvedAv && kindName) {
    try {
      flds = await api.getKindFields(resolvedAv, kindName, { requiredOnly: true });
    } catch (_) {}
  }

  let finalName = "";
  const res = await store.replaceDoc(function (next) {
    next.spec = next.spec || {};
    if (resolvedProvider && resolvedProvider !== "k8s" && resolvedProvider !== "cluster") {
      next.spec.sources = next.spec.sources || [];
      const isCrds = /\.ya?ml$/.test(resolvedProvider);
      const declared = next.spec.sources.some(function (s) {
        return isCrds ? s.crds === resolvedProvider : s.provider === resolvedProvider;
      });
      if (!declared) next.spec.sources.push(isCrds ? { crds: resolvedProvider } : { provider: resolvedProvider });
    }
    next.spec.resources = next.spec.resources || [];
    finalName = uniqueResourceName(next, kindName);
    const pos = nextCardPosition(next);
    store.setPosition(finalName, pos);
    const scaffoldedFields = scaffoldResourceFields(
      {
        name: finalName,
        kind: kindName,
        provider: resolvedProvider,
        apiVersion: resolvedAv,
      },
      flds
    );
    next.spec.resources.push({
      name: finalName,
      kind: kindName,
      provider: resolvedProvider,
      fields: scaffoldedFields,
    });
  });
  if (res && finalName) store.select(finalName);
}

/* ---------------- event handlers & subscriptions ---------------- */

let isPaletteDragging = false;

function bindPaletteEvents() {
  if (tabsEl) {
    tabsEl.addEventListener("click", function (e) {
      const b = e.target.closest("button");
      if (!b) return;
      switchTab(b.getAttribute("data-r"));
    });
  }

  if (searchEl) {
    searchEl.addEventListener("input", function () {
      clearTimeout(debounceTimer);
      debounceTimer = setTimeout(loadKinds, 150);
    });
  }

  if (!railEl) return;

  railEl.addEventListener("change", function (e) {
    if (e.target.id === "addCrdsFile") {
      var f = e.target.files && e.target.files[0];
      e.target.value = "";
      if (!f) return;
      var reader = new FileReader();
      reader.onload = function () {
        var name = f.name.replace(/\.(yaml|yml)$/, "").toLowerCase().replace(/[^a-z0-9-]/g, "-");
        api.addCRDSource(name, String(reader.result)).then(function () {
          providers = null;                    // provider rows may change
          return store.loadDoc();              // pull the doc the server just extended
        }).then(function () {
          loadKinds();
          if (rail === "src") { loadProviders(); drawRail(); }
        }).catch(function (err) {
          alert("add CRDs failed: " + (err && err.message || err));
        });
      };
      reader.readAsText(f);
      return;
    }
    if (e.target.id === "param-add-type") { syncMemberRows(); paramType = e.target.value; drawRail(); return; }
    if (e.target.id === "env-add-type") { envType = e.target.value; drawRail(); return; }
    if (e.target.closest("[data-member-name],[data-member-type],[data-member-default]")) { syncMemberRows(); return; }
    const pickAll = e.target.closest("input[data-pick-all]");
    if (pickAll) {
      const ref = pickAll.getAttribute("data-ref");
      if (pickAll.checked) delete hiddenKinds[ref];
      else hiddenKinds[ref] = (providerKinds || [])
        .map(function (k) { return k.kind + "|" + k.apiVersion; });
      saveHidden(); drawRail(); return;
    }
    const pick = e.target.closest("input[data-pick-kind]");
    if (pick) {
      const ref = pick.getAttribute("data-ref");
      const key = pick.getAttribute("data-pick-kind") + "|" + (pick.getAttribute("data-av") || "");
      const l = (hiddenKinds[ref] || []).filter(function (k) { return k !== key; });
      if (!pick.checked) l.push(key);
      if (l.length) hiddenKinds[ref] = l; else delete hiddenKinds[ref];
      saveHidden(); drawRail(); return;
    }
  });

  railEl.addEventListener("click", function (e) {
    const tabSwitchBtn = e.target.closest("[data-tab-switch]");
    if (tabSwitchBtn) {
      switchTab(tabSwitchBtn.getAttribute("data-tab-switch"));
      return;
    }
    const kindRow = e.target.closest(".kind[data-kind]");
    if (kindRow && !isPaletteDragging) {
      hideKindPreview();
      const kindName = kindRow.getAttribute("data-kind");
      const apiVersion = kindRow.getAttribute("data-av");
      const provider = kindRow.getAttribute("data-provider");
      placeKind(kindName, apiVersion, provider);
      return;
    }
    const grpToggle = e.target.closest("[data-grp-toggle]");
    if (grpToggle) {
      const g = grpToggle.getAttribute("data-grp-toggle");
      if (g) {
        collapsedGroups[g] = collapsedGroups[g] === false ? true : false;
        drawRail();
        return;
      }
    }
    if (e.target.id === "addCrdsBtn") {
      var fi = document.getElementById("addCrdsFile");
      if (fi) fi.click();
      return;
    }
    if (e.target.closest("#cluster-sync-btn")) {
      clusterLoading = true;
      clusterErr = null;
      drawRail();
      api.syncCluster().then(function (info) {
        clusterLoading = false;
        clusterInfo = info;
        loadKinds();
        loadProviders();
      }).catch(function (err) {
        clusterLoading = false;
        clusterErr = err && err.message || String(err);
        drawRail();
      });
      return;
    }
    function removeProviderWithConfirm(ref) {
      if (!window.confirm("Remove " + ref + " from sources?")) return;
      providersErr = null;
      api.removeProvider(ref).then(function () {
        if (expandedProvider === ref) {
          expandedProvider = null;
          providerKinds = null;
        }
        loadProviders();
        loadKinds();
        return store.loadDoc();
      }).then(function () {
        store.generate(false);
      }).catch(function (err) {
        providersErr = cleanProviderErr(err);
        drawRail();
      });
    }
    if (e.target.closest("#src-remove-btn") && expandedProvider) {
      removeProviderWithConfirm(expandedProvider);
      return;
    }
    const rowRemove = e.target.closest(".src-row-remove, [data-remove-ref]");
    if (rowRemove) {
      e.stopPropagation();
      const ref = rowRemove.getAttribute("data-remove-ref");
      if (ref) removeProviderWithConfirm(ref);
      return;
    }
    const replaceBtn = e.target.closest("button[data-replace-ref]");
    if (replaceBtn) {
      e.stopPropagation();
      // Put the failed ref in the add field to be edited (most repairs are a
      // tag change) and arm the add flow to swap it server-side.
      replaceRef = replaceBtn.getAttribute("data-replace-ref");
      providersErr = null;
      drawRail();
      const fld = railEl.querySelector("#src-add-ref");
      if (fld) { fld.value = replaceRef; fld.focus(); fld.select(); }
      return;
    }
    if (e.target.closest("#src-replace-cancel")) {
      replaceRef = null;
      drawRail();
      const fld = railEl.querySelector("#src-add-ref");
      if (fld) fld.value = "";
      return;
    }
    const guideExBtn = e.target.closest("button[data-guide-example]");
    if (guideExBtn) {
      const exId = guideExBtn.getAttribute("data-guide-example");
      guideExBtn.disabled = true;
      var loadP = (store.loadExample && typeof store.loadExample === "function")
        ? store.loadExample(exId)
        : api.getExample(exId).then(function (res) {
            if (res && res.example && res.example.yaml) return store.importBlueprint(res.example.yaml);
          });
      loadP.then(function (doc) {
        if (doc) store.select(null);
      }).catch(function (err) {
        if (hintEl) hintEl.innerHTML = '<span style="color:var(--err)">Failed to load example: ' + esc(err.message) + '</span>';
      }).finally(function () {
        guideExBtn.disabled = false;
      });
      return;
    }
    const addBtn = e.target.closest("#src-add-btn");
    if (addBtn) {
      const addInput = railEl.querySelector("#src-add-ref");
      const addRef = addInput && addInput.value.trim();
      if (!addRef) return;
      const origBtnText = addBtn.innerHTML;
      addBtn.disabled = true;
      addBtn.innerHTML = '<span class="spinner"></span> Adding\u2026';
      if (addInput) addInput.disabled = true;
      providersErr = null;
      const replacing = replaceRef;
      api.addProvider(addRef, replacing || undefined).then(function () {
        if (replacing && replaceRef === replacing) replaceRef = null;
        if (addInput) addInput.value = "";
        loadProviders();
        loadKinds();             // new kinds must appear in the KINDS tab
        return store.loadDoc();
      }).then(function () {
        store.generate(false);
      }).catch(function (err) {
        providersErr = cleanProviderErr(err);
        drawRail();
      }).finally(function () {
        addBtn.disabled = false;
        addBtn.innerHTML = origBtnText || "Add";
        if (addInput) addInput.disabled = false;
      });
      return;
    }
    const catBtn = e.target.closest("button.cat-add");
    if (catBtn) {
      const catRef = catBtn.getAttribute("data-cat-ref");
      catBtn.disabled = true;
      catBtn.innerHTML = '<span class="spinner"></span> Adding\u2026';
      providersErr = null;
      api.addProvider(catRef).then(function () {
        const q = (rail === "kinds" && searchEl && searchEl.value || "").trim();
        return Promise.all([
          api.getProviders().then(function (r) { providers = r.providers || []; }),
          api.getKinds(q).then(function (d) { kinds = d.kinds || []; kindsLoaded = true; }),
          store.loadDoc()
        ]);
      }).then(function () {
        store.generate(false);
        const inst = (providers || []).find(function (p) { return p.ref === catRef; });
        const kCount = inst && inst.kinds ? (inst.kinds + " kinds") : "schemas loaded";
        showToast("Installed <strong>" + esc(catRef.split("/").pop()) + "</strong> (" + kCount + ") \u2014 <span class=\"toast-link\">Open KINDS</span>", function () {
          switchTab("kinds");
        });
        drawRail();
      }).catch(function (err) {
        providersErr = cleanProviderErr(err);
        drawRail();
      });
      return;
    }
    if (e.target.closest(".src-detail")) return; // the change listener owns it
    const srcRow = e.target.closest(".src-row[data-ref]");
    if (srcRow && srcRow.getAttribute("data-state") === "failed") return; // nothing to expand
    if (srcRow) {
      const ref = srcRow.getAttribute("data-ref");
      if (expandedProvider === ref) { expandedProvider = null; providerKinds = null; drawRail(); return; }
      expandedProvider = ref;
      providerKinds = null;
      drawRail();
      api.getKinds().then(function (r) {
        if (expandedProvider !== ref) return;
        providerKinds = (r.kinds || []).filter(function (k) { return k.provider === ref; });
        drawRail();
      }).catch(function () { providerKinds = []; if (expandedProvider === ref) drawRail(); });
      return;
    }
    const pdel = e.target.closest("[data-param-del]");
    if (pdel) {
      const n = pdel.getAttribute("data-param-del");
      const doc = store.state.doc;
      const fo = doc ? fanOut(doc, n) : 0;
      if (fo > 0) {
        if (!window.confirm('Parameter "' + n + '" is wired into ' + fo + " field" + (fo === 1 ? "" : "s") + ". Delete it and unwire all referencing fields?")) return;
        paramErr = null;
        const draft = JSON.parse(JSON.stringify(doc));
        if (draft.spec && draft.spec.xrd && draft.spec.xrd.parameters) {
          delete draft.spec.xrd.parameters[n];
        }
        cleanParamRefs(draft, n);
        store.replaceDoc(draft);
        return;
      }
      if (!window.confirm("Delete parameter $" + n + "?")) return;
      paramErr = null;
      store.deleteParameter(n);   // failure surfaces via the error topic below
      return;
    }
    const edel = e.target.closest("[data-env-del]");
    if (edel) {
      const k = edel.getAttribute("data-env-del");
      const wires = findEnvWires(store.state.doc, k);
      if (wires.length > 0) {
        const prompt = 'Environment key "' + k + '" is wired into ' + wires.length + " field" + (wires.length === 1 ? "" : "s") + ". Delete it and unwire all referencing fields?";
        if (!window.confirm(prompt)) return;
      } else {
        if (!window.confirm("Delete environment key $env." + k + "?")) return;
      }
      envErr = null;
      store.replaceDoc(function (d) {
        deleteEnvKeyFromDoc(d, k);
      });
      return;
    }
    if (e.target.closest("#param-add-member")) {
      syncMemberRows();
      paramMembers.push({ name: "", type: "string", default: "" });
      drawRail(); return;
    }
    const mdel = e.target.closest("[data-member-del]");
    if (mdel) {
      syncMemberRows();
      paramMembers.splice(Number(mdel.getAttribute("data-member-del")), 1);
      drawRail(); return;
    }
    if (e.target.closest("#param-add-btn")) { paramFormOpen = true; paramErr = null; paramType = "string"; paramMembers = []; drawRail(); return; }
    if (e.target.closest("#param-add-cancel")) { paramFormOpen = false; paramErr = null; drawRail(); return; }
    if (e.target.closest("#param-add-submit")) {
      const name = (railEl.querySelector("#param-add-name") || {}).value || "";
      const type = (railEl.querySelector("#param-add-type") || {}).value || "string";
      const req = !!(railEl.querySelector("#param-add-req") || {}).checked;
      if (!name.trim()) return;
      const param = { type: type, required: req };
      const dv = (railEl.querySelector("#param-add-default") || {}).value || "";
      const ev = (railEl.querySelector("#param-add-enum") || {}).value || "";
      if (dv.trim() && type !== "object") param.default = dv.trim();
      if (ev.trim() && type === "string") param.enum = ev.split(",").map(function (x) { return x.trim(); }).filter(Boolean);
      if (type === "object") {
        syncMemberRows();
        const props = {};
        paramMembers.forEach(function (m) {
          if (!m.name.trim()) return;
          const mp = { type: m.type };
          // objects take no default (the engine refuses it); nested members
          // are declared afterwards in the inspector's member tree
          if ((m.default || "").trim() && m.type !== "object") mp.default = m.default.trim();
          props[m.name.trim()] = mp;
        });
        if (Object.keys(props).length) param.properties = props;
      }
      paramErr = null;
      store.addParameter(name.trim(), param).then(function (res) {
        // the store resolves null on failure and emits the verbatim error;
        // the error subscription below paints it — keep the form open.
        if (res) { paramFormOpen = false; paramErr = null; drawRail(); }
      });
      return;
    }
    if (e.target.closest("#env-add-btn")) {
      envFormOpen = true; envErr = null; envType = "string"; drawRail(); return;
    }
    if (e.target.closest("#env-add-cancel")) {
      envFormOpen = false; envErr = null; drawRail(); return;
    }
    if (e.target.closest("#env-add-submit")) {
      const name = (railEl.querySelector("#env-add-name") || {}).value || "";
      const type = (railEl.querySelector("#env-add-type") || {}).value || "string";
      const dv = (railEl.querySelector("#env-add-default") || {}).value || "";
      if (!name.trim()) return;
      const keyObj = { type: type };
      if (dv.trim()) keyObj.default = dv.trim();
      envErr = null;
      store.replaceDoc(function (d) {
        d.spec = d.spec || {};
        d.spec.environment = d.spec.environment || {};
        d.spec.environment[name.trim()] = keyObj;
      }).then(function (res) {
        if (res) {
          envFormOpen = false;
          envErr = null;
          drawRail();
        }
      });
      return;
    }
    const srcSubBtn = e.target.closest("#src-subtabs button[data-src-sub]");
    if (srcSubBtn) {
      srcSubTab = srcSubBtn.getAttribute("data-src-sub");
      if (srcSubTab === "fn" && fnRows === null) loadFunctions("");
      if (srcSubTab === "cls") loadCluster();
      drawRail();
      return;
    }

    const fnBtn = e.target.closest("[data-add-fn-pipe]");
    if (fnBtn) {
      const val = fnBtn.getAttribute("data-add-fn-pipe") || "";
      const parts = val.split("|");
      const fnName = parts[0];
      let fnRef = parts[1];
      if (!fnRef || !/:|@sha256:/.test(fnRef)) {
        fnRef = "ghcr.io/crossplane-contrib/" + fnName + ":latest";
      }
      const stepName = fnName.replace(/^function-/, "");
      const pos = (fnName === "function-auto-ready" || fnName === "function-sequencer") ? "after" : "before";
      store.replaceDoc(function (d) {
        d.spec = d.spec || {};
        d.spec.pipeline = d.spec.pipeline || [];
        if (!d.spec.pipeline.some(function (p) { return p.functionRef === fnName; })) {
          d.spec.pipeline.push({
            name: stepName,
            functionRef: fnName,
            package: fnRef,
            position: pos
          });
        }
      }).then(function () {
        drawRail();
      });
      return;
    }
  });

  railEl.addEventListener("input", function (e) {
    if (e.target.id === "fn-search") {
      const q = e.target.value.trim();
      clearTimeout(fnTimer);
      fnTimer = setTimeout(function () {
        loadFunctions(q);
      }, 200);
      return;
    }
    var wb;
    if (e.target.id === "cat-search" || e.target.id === "src-add-ref") {
      if (providersErr) {
        providersErr = null;
        wb = railEl.querySelector('.warnbar[role="alert"]');
        if (wb) wb.remove();
      }
    }
    if (e.target.id === "param-add-name" || e.target.id === "param-add-default") {
      if (paramErr) {
        paramErr = null;
        wb = railEl.querySelector('.warnbar[role="alert"]');
        if (wb) wb.remove();
      }
    }
    if (e.target.id === "env-add-name" || e.target.id === "env-add-default") {
      if (envErr) {
        envErr = null;
        wb = railEl.querySelector('.warnbar[role="alert"]');
        if (wb) wb.remove();
      }
    }
    if (e.target.id !== "cat-search") return;
    const q = e.target.value.trim();
    clearTimeout(catTimer);
    catTimer = setTimeout(function () {
      if (!q) { catRows = null; catQuery = ""; drawRail(); return; }
      api.getCatalogue(q).then(function (r) {
        catQuery = q;
        catRows = r.providers || [];
        if (rail === "src") drawRail();
      }).catch(function () { catQuery = q; catRows = []; if (rail === "src") drawRail(); });
    }, 200);
  });

  /* ---- kind hover preview (slice 28) ---- */
  railEl.addEventListener("mouseover", function (e) {
    if (isPaletteDragging) return;
    const row = e.target.closest(".kind[data-kind]");
    if (!row) { hideKindPreview(); return; }
    const key = row.getAttribute("data-kind") + "|" + row.getAttribute("data-av");
    if (key === previewFor) return;
    clearTimeout(previewTimer);
    previewTimer = setTimeout(function () { showKindPreview(row); }, 150);
  });

  railEl.addEventListener("mouseleave", hideKindPreview);

  railEl.addEventListener("dragstart", function (e) {
    isPaletteDragging = true;
    hideKindPreview();
    const k = e.target.closest(".kind");
    if (!k) return;
    const payload = JSON.stringify({
      kind: k.getAttribute("data-kind"),
      apiVersion: k.getAttribute("data-av"),
      provider: k.getAttribute("data-provider"),
    });
    e.dataTransfer.effectAllowed = "copy";
    try {
      e.dataTransfer.setData("application/json", payload);
      e.dataTransfer.setData("text/plain", payload);
    } catch (_) { /* older engines */ }
  });

  railEl.addEventListener("dragend", function () {
    hideKindPreview();
    setTimeout(function () { isPaletteDragging = false; }, 50);
  });

  document.addEventListener("drop", hideKindPreview);
  document.addEventListener("dragend", hideKindPreview);

  railEl.addEventListener("keydown", function (e) {
    if (e.key === "Enter" || e.key === " ") {
      const kindRow = e.target.closest(".kind[data-kind]");
      if (kindRow) {
        e.preventDefault();
        hideKindPreview();
        const kindName = kindRow.getAttribute("data-kind");
        const apiVersion = kindRow.getAttribute("data-av");
        const provider = kindRow.getAttribute("data-provider");
        placeKind(kindName, apiVersion, provider);
      }
    }
  });
}

function bindPaletteStoreSubscriptions() {
  store.subscribe("error", function (e) {
    if (e && (e.source === "addParameter" || e.source === "deleteParameter")) {
      paramErr = e.message;
      drawRail();
    }
    if (e && e.source === "replaceDoc") {
      envErr = e.message;
      drawRail();
    }
  });

  store.subscribe("doc", function () {
    // Errors attached to actions on the prior document state must not outlive the document (CF-147)
    providersErr = null;
    paramErr = null;
    envErr = null;
    clusterErr = null;

    // Sources and kinds only change when a new doc has different sources (providers).
    const d = store.state.doc;
    const sig = ((d && d.spec && d.spec.sources) || [])
      .map(function (s) { return s.provider || s.crds || ""; }).join("|");
    if (sig !== lastSourcesSig) {
      lastSourcesSig = sig;
      providers = null;
      providersLoaded = false;
      expandedProvider = null;
      providerKinds = null;
      replaceRef = null;       // the source being replaced may be gone
      loadKinds();
      loadProviders();
    }
    drawRail();
  });
}

/* ---------------- entry point ---------------- */

/**
 * init — wire the palette region into its root element.
 * @param {HTMLElement} rootEl #region-palette
 * @param {{store: Object, api: Object}} deps
 */
export function init(rootEl, deps) {
  if (booted) return;
  booted = true;

  store = deps && deps.store || defaultStore;
  api = deps && deps.api || defaultApi;

  tabsEl = rootEl.querySelector("#rtabs");
  searchWrapEl = rootEl.querySelector("#lsearch");
  searchEl = rootEl.querySelector("#psearch");
  railEl = rootEl.querySelector("#lrail");
  hintEl = rootEl.querySelector("#lhint");

  loadHiddenKinds();
  bindPaletteEvents();
  bindPaletteStoreSubscriptions();

  /* ---- boot ---- */
  drawRail();   // paints "Loading kinds…" immediately
  loadKinds();
  loadProviders();
  loadGuideExamples();
}
