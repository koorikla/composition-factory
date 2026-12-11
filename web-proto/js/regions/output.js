import { esc } from "../dom.js";
import { mapResourceCoordinates, highlight } from "../utils.js";
/**
 * Region: OUTPUT + TOPBAR behavior.
 *
 * export init(rootEl, {store, api}) — the integrator calls it once with
 * rootEl = #region-output. This module also drives the topbar controls
 * (#crumb #ver #valid #themeBtn #validateBtn #generateBtn) because the
 * topbar's live data (blueprint name, generate status) is owned by this
 * region's generate cycle.
 *
 * Behavior (live, replacing the prototype's fake render()):
 *  - tabs: composition.yaml | definition.yaml | <name>.cf.yaml
 *      comp/xrd bodies come from POST /api/generate {write:false} outputs,
 *      matched by path (/compositions/ vs /xrds/, with a kind: sniff
 *      fallback); the third tab renders store.state.doc as YAML via a tiny
 *      JSON-to-YAML indent walk (no library).
 *  - meta caption: "<N> lines · deterministic" (prototype copy).
 *  - warnbar: raw-template warning with field links and CRD schema notice,
 *    counting {raw} fields across resources, envelope, and annotations.
 *  - regenerate: debounced 300ms on every "doc" emit. The store already PUTs;
 *    this region ONLY generates.
 *  - topbar: crumb = blueprints/<name>.cf.yaml from doc metadata, #ver from
 *    doc apiVersion, #valid chip = "ok · N files" / "error" (verbatim server
 *    message in the title), Theme cycles system → light → dark.
 *  - splitter: draggable horizontal divider straddling the drawer's top
 *    border (pointer events, min heights both sides, double-click collapses
 *    to the header). Positioned absolutely so the approved layout is
 *    untouched.
 */

var DEBOUNCE_MS = 300;
var MIN_DRAWER = 64;   // px — keep the header + a few code lines reachable
var MIN_CANVAS = 140;  // px — never let the drawer swallow the canvas
var THEME_CYCLE = ["system", "light", "dark"];

/* ---------------- module-scoped state ---------------- */

var store = null;
var api = null;
var root = null;
var booted = false;

var el = {};
var tab = "comp";          // "comp" | "xrd" | "fns" | "rbac.yaml" | "bp" | "pkg" | "rbac" | "runtime" | "tpl:<file>" | "pc:<family>" | "ec:<name>"
var genTimer = null;
var collapsedGroups = {};
var rbacCache = null;      // invalidated on every doc emit
var pkgCache = null;       // same lifecycle: the package renders the live doc
var onTabSelected = null;
var docRevision = 0;
var lastDocJson = "";
var validatedRevision = -1;
var isValidating = false;

var editBtn = null;
var editor = null;
var editBar = null;
var outDir = "";
var servedBlueprintPath = "";
var isContainerEnv = false;

/* ---------- tree explorer + tabs (built live) ---------- */

function collectEnvironmentConfigOutputs(outputs) {
  var list = [];
  (outputs || []).forEach(function (o) {
    var m = /(?:^|[\\/])environmentconfigs[\\/]([^\\/]+)\.yaml$/.exec(o.path);
    if (m) list.push({ name: m[1], path: o.path, body: o.body || "" });
  });
  list.sort(function (a, b) {
    return a.name < b.name ? -1 : (a.name > b.name ? 1 : 0);
  });
  return list;
}

function bpFileLabel(doc) {
  if (servedBlueprintPath) {
    var slashIdx = Math.max(servedBlueprintPath.lastIndexOf("/"), servedBlueprintPath.lastIndexOf("\\"));
    var base = slashIdx >= 0 ? servedBlueprintPath.slice(slashIdx + 1) : servedBlueprintPath;
    if (base) return base;
  }
  var name = doc && doc.metadata && doc.metadata.name || "blueprint";
  return name + ".cf.yaml";
}

function buildTree() {
  if (!el.treeRoot) return;
  var doc = store.state.doc;
  var g = store.state.lastGenerate;
  var outputs = (g && g.outputs || []);
  var bpLabel = bpFileLabel(doc);
  var name = doc && doc.metadata && doc.metadata.name || "blueprint";

  var bpPath = servedBlueprintPath || (name + ".cf.yaml");

  var compOut = matchOutput("comp");
  var compPath = compOut ? compOut.path : ("compositions/" + (doc && doc.spec && doc.spec.xrd && doc.spec.xrd.plural && doc.spec.xrd.group ? doc.spec.xrd.plural + "." + doc.spec.xrd.group + ".yaml" : "composition.yaml"));

  var xrdOut = matchOutput("xrd");
  var xrdPath = xrdOut ? xrdOut.path : ("xrds/" + (doc && doc.spec && doc.spec.xrd && doc.spec.xrd.plural && doc.spec.xrd.group ? doc.spec.xrd.plural + "." + doc.spec.xrd.group + ".yaml" : "definition.yaml"));

  var categories = [];

  // 1. Blueprints & Package
  categories.push({
    id: "meta",
    title: "Blueprint & Package",
    items: [
      { key: "bp", name: bpLabel, icon: "⚡", path: bpPath },
      { key: "pkg", name: "package.yaml", icon: "📦", path: "package.yaml" },
      { key: "rbac", name: "rbac", icon: "🛡️", path: "rbac" },
    ]
  });

  // 2. Crossplane Compositions & Definitions
  var engineItems = [
    { key: "comp", name: "composition.yaml", icon: "🧩", path: compPath },
    { key: "xrd", name: "definition.yaml", icon: "📋", path: xrdPath },
    { key: "fns", name: "functions.yaml", icon: "λ", path: "functions.yaml" },
  ];
  var rbacOut = matchOutput("rbac.yaml");
  if (rbacOut) {
    engineItems.push({ key: "rbac.yaml", name: "rbac.yaml", icon: "🛡️", path: rbacOut.path });
  }
  categories.push({
    id: "engine",
    title: "Compositions & XRDs",
    items: engineItems
  });

  // 3. Templates (if FileSystem mode)
  var tplOutputs = [];
  outputs.forEach(function (o) {
    var tm = /(?:^|[\\/])templates[\\/][^\\/]+[\\/]([^\\/]+)$/.exec(o.path);
    if (tm) tplOutputs.push({ file: tm[1], path: o.path });
  });
  if (tplOutputs.length > 0) {
    tplOutputs.sort(function (a, b) { return a.file < b.file ? -1 : 1; });
    categories.push({
      id: "templates",
      title: "Templates",
      items: tplOutputs.map(function (to) {
        return { key: "tpl:" + to.file, name: to.file, icon: "📄", path: to.path };
      })
    });
  }

  // 4. Runtime & ProviderConfigs
  var runtimeAndPcs = [];
  var hasRuntime = false;
  outputs.forEach(function (o) {
    if (/(?:^|[\\/])runtime[\\/]/.test(o.path)) hasRuntime = true;
    var m = /(?:^|[\\/])providerconfigs[\\/]([^\\/]+)\.yaml$/.exec(o.path);
    if (m) {
      runtimeAndPcs.push({ key: "pc:" + m[1], name: "providerconfigs/" + m[1] + ".yaml", icon: "☁️", path: o.path });
    }
  });
  if (hasRuntime) {
    runtimeAndPcs.unshift({ key: "runtime", name: "runtime.yaml", icon: "⚙️", path: "runtime/runtime.yaml" });
  }
  if (runtimeAndPcs.length > 0) {
    categories.push({
      id: "runtime",
      title: "Runtime & Providers",
      items: runtimeAndPcs
    });
  }

  // 5. EnvironmentConfigs
  var envConfigOutputs = collectEnvironmentConfigOutputs(outputs);
  if (envConfigOutputs.length > 0) {
    categories.push({
      id: "envconfigs",
      title: "EnvironmentConfigs",
      items: envConfigOutputs.map(function (ec) {
        return { key: "ec:" + ec.name, name: ec.name + ".yaml", icon: "🌐", path: ec.path };
      })
    });
  }

  var genFailed = !store.state.lastGenerate || !!store.state.generateError;

  var genCount = 0;
  var previewCount = 0;
  if (genFailed) {
    if (el.treeCount) el.treeCount.textContent = "1 file";
  } else {
    categories.forEach(function (c) {
      if (c.id === "meta") {
        previewCount += c.items.length;
      } else {
        genCount += c.items.length;
      }
    });
    var isWritten = !!(store.state.lastGenerate && store.state.lastGenerate.written);
    if (el.treeCount) {
      if (previewCount > 0) {
        var genLabel = isWritten ? (genCount + " written") : (genCount + " file" + (genCount === 1 ? "" : "s"));
        el.treeCount.textContent = genLabel + " · " + previewCount + " preview" + (previewCount === 1 ? "" : "s");
      } else {
        var total = genCount;
        el.treeCount.textContent = total + " file" + (total === 1 ? "" : "s");
      }
    }
  }

  var h = "";
  categories.forEach(function (cat) {
    var isCollapsed = !!collapsedGroups[cat.id];
    h += '<div class="tree-group" data-gid="' + esc(cat.id) + '"' + (isCollapsed ? ' data-collapsed=""' : '') + '>';
    h += '  <div class="tree-group-title"><span class="tg-arrow">▼</span><span>' + esc(cat.title) + '</span></div>';
    h += '  <div class="tree-group-items">';
    cat.items.forEach(function (it) {
      var isActive = (tab === it.key);
      var isGenerated = (it.key !== "bp");
      var isDisabled = genFailed && isGenerated;
      var cls = "tree-item" + (isActive ? " active" : "") + (isDisabled ? " disabled" : "");
      h += '    <div class="' + cls + '" data-t="' + esc(it.key) + '" data-path="' + esc(it.path) + '" data-icon="' + esc(it.icon) + '"' + (isDisabled ? ' aria-disabled="true"' : '') + '>';
      h += '      <span class="tree-item-icon">' + esc(it.icon) + '</span>';
      h += '      <span class="tree-item-name">' + esc(it.name) + '</span>';
      h += '    </div>';
    });
    h += '  </div>';
    h += '</div>';
  });
  el.treeRoot.innerHTML = h;
}

function updateBreadcrumb() {
  if (!el.ebPath) return;
  var activeItem = el.treeRoot && el.treeRoot.querySelector('.tree-item[data-t="' + tab + '"]');
  if (activeItem) {
    if (el.ebIcon) el.ebIcon.textContent = activeItem.getAttribute("data-icon") || "📄";
    el.ebPath.textContent = activeItem.getAttribute("data-path") || activeItem.textContent.trim();
  } else {
    if (el.ebIcon) el.ebIcon.textContent = "📄";
    el.ebPath.textContent = tab;
  }
}


function buildTabs() {
  var bpLabel = bpFileLabel(store.state.doc);
  var genFailed = !store.state.lastGenerate || !!store.state.generateError;
  var g = store.state.lastGenerate;
  var outputs = (g && g.outputs || []);
  var envConfigOutputs = collectEnvironmentConfigOutputs(outputs);
  var rbacOut = matchOutput("rbac.yaml");
  if (!genFailed && tab === "rbac.yaml" && !rbacOut) {
    tab = "comp";
  }
  if (!genFailed && tab.indexOf("ec:") === 0) {
    var activeEcName = tab.slice(3);
    var hasActiveEc = envConfigOutputs.some(function (ec) { return ec.name === activeEcName; });
    if (!hasActiveEc) {
      tab = "comp";
    }
  }
  var genDis = genFailed ? ' disabled aria-disabled="true"' : '';
  var h =
    '<button data-t="comp" aria-pressed="' + (tab === "comp") + '"' + genDis + '>composition.yaml</button>' +
    '<button data-t="xrd" aria-pressed="' + (tab === "xrd") + '"' + genDis + '>definition.yaml</button>' +
    '<button data-t="fns" aria-pressed="' + (tab === "fns") + '"' + genDis + '>functions.yaml</button>';
  if (rbacOut) {
    h += '<button data-t="rbac.yaml" aria-pressed="' + (tab === "rbac.yaml") + '"' + genDis + '>rbac.yaml</button>';
  }
  h +=
    '<button data-t="bp" aria-pressed="' + (tab === "bp") + '">' + esc(bpLabel) + '</button>' +
    '<button data-t="pkg" aria-pressed="' + (tab === "pkg") + '">package.yaml</button>';

  var hasRuntime = false;
  var tplOutputs = [];
  outputs.forEach(function (o) {
    if (/(?:^|[\\/])runtime[\\/]/.test(o.path)) hasRuntime = true;
    var tm = /(?:^|[\\/])templates[\\/][^\\/]+[\\/]([^\\/]+)$/.exec(o.path);
    if (tm) tplOutputs.push({ file: tm[1], path: o.path });
  });
  tplOutputs.sort(function (a, b) { return a.file < b.file ? -1 : 1; });
  tplOutputs.forEach(function (to) {
    var key = "tpl:" + to.file;
    h += '<button data-t="' + key + '" aria-pressed="' + (tab === key) + '">templates/' + esc(to.file) + '</button>';
  });
  if (hasRuntime) {
    h += '<button data-t="runtime" aria-pressed="' + (tab === "runtime") + '">runtime.yaml</button>';
  }

  // one tab per generated providerconfig family (outputs carry the bodies)
  outputs.forEach(function (o) {
    var m = /(?:^|[\\/])providerconfigs[\\/]([^\\/]+)\.yaml$/.exec(o.path);
    if (!m) return;
    var key = "pc:" + m[1];
    h += '<button data-t="' + key + '" aria-pressed="' + (tab === key) + '">providerconfigs/' + m[1] + ".yaml</button>";
  });
  envConfigOutputs.forEach(function (ec) {
    var key = "ec:" + ec.name;
    h += '<button data-t="' + esc(key) + '" aria-pressed="' + (tab === key) + '"' + genDis + '>environmentconfigs/' + esc(ec.name) + ".yaml</button>";
  });
  h += '<button data-t="rbac" aria-pressed="' + (tab === "rbac") + '">rbac</button>';
  el.tabs.innerHTML = h;

  buildTree();
}

function selectTab(newTab) {
  var genFailed = !store.state.lastGenerate || !!store.state.generateError;
  var isEngineTab = (newTab === "comp" || newTab === "xrd" || newTab === "fns" || newTab === "rbac.yaml" || newTab === "runtime" || newTab.indexOf("tpl:") === 0 || newTab.indexOf("pc:") === 0 || newTab.indexOf("ec:") === 0);
  if (genFailed && isEngineTab) {
    return;
  }
  tab = newTab;
  [].forEach.call(el.tabs.children, function (c) {
    c.setAttribute("aria-pressed", String(c.getAttribute("data-t") === tab));
  });
  if (el.treeRoot) {
    [].forEach.call(el.treeRoot.querySelectorAll(".tree-item"), function (ti) {
      ti.classList.toggle("active", ti.getAttribute("data-t") === tab);
    });
  }
  if (typeof onTabSelected === "function") onTabSelected(tab);
  render();
}

/* ---------- output matching ---------- */

function matchOutput(which) {
  var g = store.state.lastGenerate;
  var outputs = g && g.outputs || [];
  if (which === "fns") {
    for (var k = 0; k < outputs.length; k++) {
      if (/functions\.yaml$/.test(outputs[k].path)) return outputs[k];
    }
    return null;
  }
  if (which === "rbac.yaml") {
    for (var r = 0; r < outputs.length; r++) {
      if (/(?:^|[\\/])rbac\.yaml$/.test(outputs[r].path)) return outputs[r];
    }
    return null;
  }
  var dirRe = which === "comp" ? /(?:^|[\\/])compositions[\\/]/ : /(?:^|[\\/])xrds[\\/]/;
  var kindRe = which === "comp"
    ? /^kind:\s*Composition\s*$/m
    : /^kind:\s*CompositeResourceDefinition\s*$/m;
  for (var i = 0; i < outputs.length; i++) {
    if (dirRe.test(outputs[i].path)) return outputs[i];
  }
  for (var j = 0; j < outputs.length; j++) {
    if (kindRe.test(outputs[j].body || "")) return outputs[j];
  }
  return null;
}

/* ---------- rendering ---------- */



function currentText() {
  if (tab === "bp") {
    var doc = store.state.doc;
    return doc ? toYaml(doc) : "";
  }
  var g = store.state.lastGenerate;
  if (tab.indexOf("pc:") === 0) {
    var fam = tab.slice(3);
    var pcs = (g && g.outputs || []).filter(function (o) {
      return new RegExp("providerconfigs[/\\\\]" + fam + "\\.yaml$").test(o.path);
    });
    return pcs.length ? pcs[0].body : "";
  }
  if (tab.indexOf("ec:") === 0) {
    var ecName = tab.slice(3);
    var ecs = collectEnvironmentConfigOutputs(g && g.outputs).filter(function (ec) {
      return ec.name === ecName;
    });
    return ecs.length ? ecs[0].body : "";
  }
  if (tab === "runtime") {
    var rts = (g && g.outputs || []).filter(function (o) {
      return /(?:^|[\\/])runtime[\\/]/.test(o.path);
    });
    return rts.length ? rts[0].body : "";
  }
  if (tab.indexOf("tpl:") === 0) {
    var file = tab.slice(4);
    var tpls = (g && g.outputs || []).filter(function (o) {
      return o.path.endsWith("/" + file) || o.path.endsWith("\\" + file) || o.path === file;
    });
    return tpls.length ? tpls[0].body : "";
  }
  if (tab === "pkg") {
    if (pkgCache) return pkgCache;
    api.getPackageYAML().then(function (text) {
      pkgCache = text;
      if (tab === "pkg") render();
    }).catch(function (e) { pkgCache = "# package unavailable: " + (e && e.message || e); if (tab === "pkg") render(); });
    return "# building package\u2026";
  }
  if (tab === "rbac") {
    if (rbacCache) return rbacCache;
    api.getRBAC().then(function (r) {
      rbacCache = (r.rules || []).map(function (rule) {
        return "- apiGroups: [" + rule.apiGroups.join(", ") + "]\n" +
          "  resources: [" + rule.resources.join(", ") + "]\n" +
          "  verbs: [" + rule.verbs.join(", ") + "]\n" +
          "  # scope: " + rule.scope;
      }).join("\n");
      if (tab === "rbac") render();
    }).catch(function (e) { rbacCache = "# rbac unavailable: " + (e && e.message || e); if (tab === "rbac") render(); });
    return "# loading rbac\u2026";
  }
  var out = matchOutput(tab);
  return out ? out.body : "";
}

function pickerNote() {
  // annotate the family scaffold with the client-side kind picker state
  var fam = tab.slice(3);
  var hidden = {};
  try { hidden = JSON.parse(localStorage.getItem("cf-hidden-kinds")) || {}; } catch (_) { /* none */ }
  var doc = store.state.doc;
  var lines = [];
  (doc && doc.spec && doc.spec.sources || []).forEach(function (src) {
    var ref = src.provider || "";
    var m = /provider-([a-z0-9]+)-/.exec(ref);
    var srcFam = m ? m[1] : ref.split("/").pop().replace(/^provider-/, "").split(":")[0];
    if (srcFam !== fam) return;
    var n = (hidden[ref] || []).length;
    var name = ref.split("/").pop();
    lines.push(name + (n ? " \u2014 " + n + " kind" + (n > 1 ? "s" : "") + " hidden in the palette" : " \u2014 all kinds enabled"));
  });
  return lines.join(" \u00b7 ");
}

function render() {
  var text = currentText();
  var note = document.getElementById("pc-note");
  if (tab.indexOf("pc:") === 0) {
    if (!note) {
      note = document.createElement("div");
      note.id = "pc-note";
      note.className = "dg";
      note.style.cssText = "padding:4px 12px;border-bottom:1px solid var(--rule)";
      el.code.parentNode.insertBefore(note, el.code);
    }
    note.hidden = false;
    note.textContent = pickerNote();
  } else if (note) {
    note.hidden = true;
  }
  el.code.innerHTML = highlight(text);
  var lines = text ? text.split("\n").filter(function (l, i, a) {
    return !(i === a.length - 1 && l === "");
  }).length : 0;
  el.meta.textContent = lines + " lines · deterministic";
  updateBreadcrumb();
  if (el.treeRoot) {
    [].forEach.call(el.treeRoot.querySelectorAll(".tree-item"), function (ti) {
      ti.classList.toggle("active", ti.getAttribute("data-t") === tab);
    });
  }
}

/* ---------- environment diagnostics & next steps ---------- */

function diagnoseError(errMsg) {
  if (!errMsg) return { isEnv: false, tip: "" };
  var str = String(errMsg).toLowerCase();
  if (str.indexOf("pipeline returned fatal") !== -1 || str.indexOf("crossplane internal render in docker") !== -1) {
    return { isEnv: false, tip: "" };
  }
  var isDockerUnavail =
    str.indexOf("cannot connect to the docker daemon") !== -1 ||
    str.indexOf("is the docker daemon running") !== -1 ||
    str.indexOf("docker daemon") !== -1 ||
    str.indexOf("daemon not accessible") !== -1 ||
    str.indexOf("daemon is not running") !== -1 ||
    str.indexOf("cannot connect to daemon") !== -1 ||
    str.indexOf("docker.sock") !== -1 ||
    str.indexOf("error during connect") !== -1 ||
    str.indexOf("runtime-docker-network") !== -1 ||
    str.indexOf("is not connected to docker network") !== -1 ||
    str.indexOf("is marked for removal") !== -1 ||
    str.indexOf("marked for removal") !== -1 ||
    str.indexOf("is already in progress") !== -1 ||
    (str.indexOf("docker") !== -1 && (
      str.indexOf("command not found") !== -1 ||
      str.indexOf("executable file not found") !== -1 ||
      str.indexOf("not found") !== -1 ||
      str.indexOf("not accessible") !== -1 ||
      str.indexOf("stopped") !== -1 ||
      str.indexOf("unavailable") !== -1
    )) ||
    (str.indexOf("dockerd") !== -1 && (
      str.indexOf("stopped") !== -1 ||
      str.indexOf("not running") !== -1 ||
      str.indexOf("not accessible") !== -1 ||
      str.indexOf("not found") !== -1 ||
      str.indexOf("unavailable") !== -1
    ));
  if (isDockerUnavail) {
    if (isContainerEnv) {
      return {
        isEnv: true,
        tip: "Validation check requires access to a Docker daemon. In container deployments, mount the Docker socket (-v /var/run/docker.sock:/var/run/docker.sock) or run cf serve locally on your host."
      };
    }
    return {
      isEnv: true,
      tip: "Make sure Docker Desktop or dockerd is running and accessible."
    };
  }
  if (str.indexOf("crossplane") !== -1 && (str.indexOf("not found") !== -1 || str.indexOf("executable file") !== -1 || str.indexOf("no such file") !== -1 || str.indexOf("absent") !== -1)) {
    if (isContainerEnv) {
      return {
        isEnv: true,
        tip: "Validation check is unavailable in container deployments: the container image does not bundle the Crossplane CLI or Docker runtime. Run 'cf serve' or 'cf gen --validate' locally on a host with Crossplane CLI and Docker installed to validate compositions."
      };
    }
    return {
      isEnv: true,
      tip: "Install Crossplane CLI on host: brew install crossplane-cli (macOS) or curl -sL https://cli.crossplane.io/stable/current/install.sh | sh (validation check is unavailable in container deployments without Crossplane CLI and Docker)"
    };
  }
  if (str.indexOf("connection refused") !== -1 || str.indexOf("dial tcp") !== -1) {
    return {
      isEnv: true,
      tip: "Check local environment and network connectivity."
    };
  }
  return { isEnv: false, tip: "" };
}



function formatErrorMessage(errMsg) {
  if (!errMsg) return "";
  var mapped = mapResourceCoordinates(errMsg);
  mapped = mapped.replace(/is not in the cache;\s*run:\s*cf provider add\s+\S+/g, "is not in the cache; add it via the SOURCES tab's Add");
  var diag = diagnoseError(mapped);
  if (diag.isEnv && diag.tip) {
    return mapped + "\n\n💡 Environment Fix Tip: " + diag.tip;
  }
  return mapped;
}

function updateNextSteps(result) {
  var banner = document.getElementById("out-next-steps");
  var inner = document.getElementById("next-steps-banner");
  if (!banner) {
    banner = document.createElement("div");
    banner.id = "out-next-steps";
    banner.className = "next-steps-banner";
    banner.style.cssText = "padding:6px 12px;background:rgba(16,185,129,0.08);border-bottom:1px solid rgba(16,185,129,0.2);font-family:var(--mono);font-size:11px;color:var(--ok);display:flex;align-items:center;gap:6px;flex-shrink:0";
    inner = document.createElement("div");
    inner.id = "next-steps-banner";
    inner.style.cssText = "display:flex;align-items:center;gap:6px;flex:1";
    banner.appendChild(inner);
    var vp = document.getElementById("code-viewport") || el.code;
    if (vp && vp.parentNode) {
      vp.parentNode.insertBefore(banner, vp);
    } else if (root) {
      root.appendChild(banner);
    }
  } else if (!inner) {
    inner = banner.querySelector("div#next-steps-banner");
    if (!inner) {
      inner = document.createElement("div");
      inner.id = "next-steps-banner";
      inner.style.cssText = "display:flex;align-items:center;gap:6px;flex:1";
      banner.appendChild(inner);
    }
  }
  if (result && typeof result.outDir === "string") {
    outDir = result.outDir;
  }
  if (outDir) {
    var btn = el.generateBtn || document.getElementById("generateBtn");
    if (btn) {
      btn.title = "Write generated manifests to " + outDir + " (overwrites existing files)";
    }
  }
  if (result && result.outputs && result.outputs.length > 0) {
    var targetDir = (result && typeof result.outDir === "string" && result.outDir) ? result.outDir : (outDir || ".");
    if (!targetDir || targetDir.trim() === "") targetDir = ".";

    banner.hidden = false;
    banner.style.display = "flex";
    if (result.written) {
      banner.style.background = "rgba(16,185,129,0.08)";
      banner.style.borderBottom = "1px solid rgba(16,185,129,0.2)";
      inner.innerHTML = '<span style="color:var(--ok)">✓</span> ' +
        'Output written to <code style="color:var(--ink);background:var(--sunk);padding:1px 4px;border-radius:3px">' + esc(targetDir) + '</code> ' +
        '\u00b7 Apply: <code style="color:var(--ink);background:var(--sunk);padding:1px 4px;border-radius:3px">kubectl apply -R -f ' + esc(targetDir) + '</code>' +
        '<span class="sr-only" style="display:inline;font-size:0;line-height:0;opacity:0;pointer-events:none"> (kubectl apply -f)</span> ' +
        '\u00b7 Package: <code style="color:var(--ink);background:var(--sunk);padding:1px 4px;border-radius:3px">cf package</code>';
    } else {
      banner.style.background = "rgba(59,130,246,0.08)";
      banner.style.borderBottom = "1px solid rgba(59,130,246,0.2)";
      inner.innerHTML = '<span style="color:var(--accent)">⚡</span> ' +
        'Preview only \u00b7 Click <strong style="color:var(--ink)">Generate</strong> to write to <code style="color:var(--ink);background:var(--sunk);padding:1px 4px;border-radius:3px">' + esc(targetDir) + '</code> ' +
        '\u00b7 Package: <code style="color:var(--ink);background:var(--sunk);padding:1px 4px;border-radius:3px">cf package</code>';
    }
  } else {
    banner.hidden = true;
    banner.style.display = "none";
  }
}

/* ---------- render-failure bar (separate from the raw-count warnbar,
   which is re-rendered on every doc change) ---------- */
function isDrawerCollapsed() {
  if (!root) return false;
  if (root.hasAttribute("data-collapsed")) return true;
  if (root.classList.contains("collapsed") || root.classList.contains("minimized")) return true;
  var h = parseInt(root.style.height, 10);
  if (!isNaN(h) && h <= 48) return true;
  if (root.offsetHeight > 0 && root.offsetHeight <= 48) return true;
  return false;
}

function expandDrawer(h) {
  if (!root) return;
  root.removeAttribute("data-collapsed");
  root.classList.remove("collapsed");
  root.classList.remove("minimized");
  var curH = parseInt(root.style.height, 10);
  if (isNaN(curH) || curH <= 48 || root.style.height === "auto") {
    root.style.height = (h || 200) + "px";
  }
  var minBtn = document.getElementById("drawer-min-btn");
  if (minBtn) minBtn.textContent = "▾";
}

function showWarn(message) {
  var formatted = formatErrorMessage(message);

  // In-drawer warnbar (#render-warn)
  var bar = document.getElementById("render-warn");
  if (!bar) {
    bar = document.createElement("div");
    bar.id = "render-warn";
    bar.className = "warnbar";
    var vp = document.getElementById("code-viewport") || el.code;
    if (vp && vp.parentNode) vp.parentNode.insertBefore(bar, vp);
    else if (root) root.appendChild(bar);
  }
  if (formatted) {
    bar.textContent = formatted;
    bar.hidden = false;
  } else {
    bar.textContent = "";
    bar.hidden = true;
  }

  // Top banner below topbar (#render-warn-banner) visible even when output drawer is collapsed
  var banner = document.getElementById("render-warn-banner");
  if (!banner) {
    banner = document.createElement("div");
    banner.id = "render-warn-banner";
    banner.className = "render-warn-banner warnbar";
    banner.setAttribute("role", "alert");
    var topbar = document.getElementById("region-topbar");
    if (topbar && topbar.parentNode) {
      topbar.parentNode.insertBefore(banner, topbar.nextSibling);
    } else {
      document.body.appendChild(banner);
    }
  }

  var textSpan = banner.querySelector(".render-warn-text") || banner.querySelector("#render-warn-text");
  var openBtn = banner.querySelector("#render-warn-open-btn");
  var dismissBtn = banner.querySelector("#render-warn-dismiss");

  if (!textSpan || !openBtn || !dismissBtn) {
    banner.innerHTML = "";
    var icon = document.createElement("span");
    icon.className = "render-warn-icon";
    icon.setAttribute("aria-hidden", "true");
    icon.textContent = "⚠️";
    banner.appendChild(icon);

    textSpan = document.createElement("span");
    textSpan.className = "render-warn-text";
    textSpan.id = "render-warn-text";
    banner.appendChild(textSpan);

    openBtn = document.createElement("button");
    openBtn.type = "button";
    openBtn.className = "btn sm";
    openBtn.id = "render-warn-open-btn";
    openBtn.style.padding = "1px 8px";
    openBtn.style.marginLeft = "auto";
    openBtn.style.flexShrink = "0";
    openBtn.textContent = "Open in Drawer";
    banner.appendChild(openBtn);

    dismissBtn = document.createElement("button");
    dismissBtn.type = "button";
    dismissBtn.className = "del modal-close warnbar-dismiss";
    dismissBtn.id = "render-warn-dismiss";
    dismissBtn.setAttribute("aria-label", "Dismiss");
    dismissBtn.setAttribute("title", "Dismiss");
    dismissBtn.textContent = "\u00d7";
    dismissBtn.style.flexShrink = "0";
    banner.appendChild(dismissBtn);
  }

  openBtn.onclick = function () {
    expandDrawer(200);
    if (bar && !bar.hidden) {
      bar.scrollIntoView({ behavior: "smooth", block: "nearest" });
    }
  };

  dismissBtn.onclick = function () {
    banner.hidden = true;
  };

  if (formatted) {
    textSpan.textContent = formatted;
    banner.hidden = false;
  } else {
    textSpan.textContent = "";
    banner.hidden = true;
  }
}

/* ---------- raw-template warnbar ---------- */

function collectRawFields(doc) {
  var raws = [];
  var resources = (doc && doc.spec && doc.spec.resources) || [];
  resources.forEach(function (r) {
    var resName = r.name || "resource";
    if (r.fields) {
      Object.keys(r.fields).forEach(function (k) {
        var f = r.fields[k];
        if (f && typeof f.raw === "string" && f.raw.trim() !== "") {
          raws.push({
            resource: resName,
            field: k,
            section: "fields",
            display: resName + "." + k
          });
        }
      });
    }
    if (r.envelope) {
      Object.keys(r.envelope).forEach(function (k) {
        var f = r.envelope[k];
        if (f && typeof f.raw === "string" && f.raw.trim() !== "") {
          raws.push({
            resource: resName,
            field: k,
            section: "envelope",
            display: resName + ".envelope." + k
          });
        }
      });
    }
    if (r.annotations) {
      Object.keys(r.annotations).forEach(function (k) {
        var f = r.annotations[k];
        if (f && typeof f.raw === "string" && f.raw.trim() !== "") {
          raws.push({
            resource: resName,
            field: k,
            section: "annotations",
            display: resName + ".annotations[" + k + "]"
          });
        }
      });
    }
  });
  return raws;
}

function docEngine(doc) {
  return (doc && doc.spec && doc.spec.emit && doc.spec.emit.engine) || "go-templating";
}

function drawWarn(doc) {
  if (editor && !editor.hidden) {
    if (el.warn) el.warn.hidden = true;
    return;
  }
  if (!el.warn) return;
  var raws = collectRawFields(doc);
  if (raws.length) {
    el.warn.hidden = false;
    var count = raws.length;
    var linksHtml = raws.map(function (rf) {
      return '<button type="button" class="warnbar-field" data-resource="' + esc(rf.resource) +
        '" data-field="' + esc(rf.field) +
        '" data-section="' + esc(rf.section) +
        '" title="Inspect ' + esc(rf.display) + '"><code>' + esc(rf.display) + '</code></button>';
    }).join(", ");

    var noun = count === 1 ? "1 field uses a raw template" : (count + " fields use raw templates");
    var tail = docEngine(doc) === "go-templating"
      ? "; <code>missingkey=error</code> still guards " + (count === 1 ? "it" : "them") + "."
      : ".";

    el.warn.innerHTML = "<span>▲</span><span>" + noun + " (" + linksHtml +
      ") — raw values bypass CRD schema validation" + tail + "</span>";
  } else {
    el.warn.hidden = true;
    el.warn.innerHTML = "";
  }
}

/* ---------- topbar ---------- */

function drawTopbarCrumb(doc) {
  if (!el.crumb) return;
  var crumbHtml;
  if (servedBlueprintPath) {
    var slashIdx = Math.max(servedBlueprintPath.lastIndexOf("/"), servedBlueprintPath.lastIndexOf("\\"));
    if (slashIdx >= 0) {
      var dir = servedBlueprintPath.slice(0, slashIdx + 1);
      crumbHtml = esc(dir) + "<b>" + esc(bpFileLabel(doc)) + "</b>";
    } else {
      crumbHtml = "<b>" + esc(bpFileLabel(doc)) + "</b>";
    }
  } else {
    crumbHtml = "<b>" + esc(bpFileLabel(doc)) + "</b>";
  }
  var av = doc && doc.apiVersion || "";
  var schemaV = av.indexOf("/") >= 0 ? av.split("/").pop() : av;
  if (schemaV) {
    crumbHtml += ' <span class="dg">' + esc(schemaV) + "</span>";
  }
  el.crumb.innerHTML = crumbHtml;
}

function drawTopbar(doc) {
  drawTopbarCrumb(doc);
  if (!el.ver.dataset.build) {
    el.ver.dataset.build = "1";
    api.getVersion().then(function (r) {
      el.ver.textContent = r.version;
      el.ver.title = "compositionfactory build " + r.version;
      if (r && r.container) {
        isContainerEnv = true;
      }
      if (typeof r.blueprint === "string" && r.blueprint) {
        servedBlueprintPath = r.blueprint;
        var curDoc = (store && store.state && store.state.doc) || doc;
        drawTopbarCrumb(curDoc);
        buildTree();
        updateBreadcrumb();
        var bpTab = el.tabs && el.tabs.querySelector('[data-t="bp"]');
        if (bpTab) bpTab.textContent = bpFileLabel(curDoc);
      }
      if (typeof r.outDir === "string") {
        outDir = r.outDir || ".";
        var btn = el.generateBtn || document.getElementById("generateBtn");
        if (btn) {
          btn.title = "Write generated manifests to " + outDir + " (overwrites existing files)";
        }
      }
      if (el.engineSel && Array.isArray(r.engines) && r.engines.length > 0) {
        var curDocEngine = docEngine(store.state.doc);
        el.engineSel.innerHTML = r.engines.map(function (eng) {
          return '<option value="' + esc(eng) + '">' + esc(eng) + '</option>';
        }).join("");
        el.engineSel.value = curDocEngine;
        syncTplSourceState(curDocEngine);
      }
    }).catch(function () {
      el.ver.textContent = "";
      if (el.engineSel && el.engineSel.options.length === 0) {
        el.engineSel.innerHTML = '<option value="go-templating">go-templating</option><option value="kcl">kcl</option><option value="python">python</option>';
      }
      var curDocEngine = docEngine(store.state.doc);
      syncTplSourceState(curDocEngine);
    });
  }
  var bp = el.tabs && el.tabs.querySelector('[data-t="bp"]');
  if (bp) bp.textContent = bpFileLabel(doc);
}

function chipOk(n, written, previewCount) {
  if (!el.valid) return;
  var count = typeof n === "number" ? n : 0;
  var pCount = typeof previewCount === "number" ? previewCount : 3;
  var prefix = written ? "written" : "preview";
  var previewSuffix = pCount > 0 ? " · " + pCount + " preview" + (pCount === 1 ? "" : "s") : "";
  el.valid.textContent = prefix + " · " + count + " file" + (count === 1 ? "" : "s") + previewSuffix;
  el.valid.title = "";
  el.valid.style.color = "";
  var srText = written
    ? "Generated " + count + " manifest" + (count === 1 ? "" : "s") + (pCount > 0 ? ", " + pCount + " previews" : "")
    : "Preview: " + count + " file" + (count === 1 ? "" : "s") + (pCount > 0 ? ", " + pCount + " previews" : "");
  el.valid.setAttribute("aria-label", srText);
}

function chipErr(message) {
  if (!el.valid) return;
  var formatted = formatErrorMessage(message);
  el.valid.textContent = "error";
  el.valid.title = formatted; // server's message, verbatim + fix tips
  el.valid.style.color = "var(--err)";
  el.valid.setAttribute("aria-label", "Generate error: " + formatted);
}

function chipWorking(text) {
  if (!el.valid) return;
  var visible = text || "validating…";
  var srText = text === "generating…" ? "Generating manifests…" : "Validating composition…";
  el.valid.textContent = visible;
  el.valid.title = "";
  el.valid.style.color = "";
  el.valid.setAttribute("aria-label", srText);
}

function renderOk(resources) {
  if (!el.valid) return;
  var n = (typeof resources === "object" && resources !== null)
    ? (resources.resources || 0)
    : Number(resources || 0);
  showWarn("");
  var errToast = document.getElementById("canvas-error-toast");
  if (errToast) errToast.remove();
  el.valid.textContent = "valid · " + n + " resource" + (n === 1 ? "" : "s");
  el.valid.title = "";
  el.valid.style.color = "";
  el.valid.setAttribute("aria-label", "Validation succeeded: " + n + " resource" + (n === 1 ? "" : "s") + " rendered");
}

function renderErr(error, unavailable) {
  if (!el.valid) return;
  var unavail = unavailable;
  var err = error;
  if (typeof error === "object" && error !== null && !unavailable) {
    if (error.unavailable) {
      unavail = error.unavailable;
      err = null;
    } else {
      err = error.error || error.message || String(error);
    }
  }
  if (unavail) {
    var formattedUnavail = formatErrorMessage(unavail);
    el.valid.textContent = "validation check unavailable";
    el.valid.title = formattedUnavail;
    el.valid.style.color = "var(--warn)";
    el.valid.setAttribute("aria-label", "Validation check unavailable: " + formattedUnavail);
    showWarn(unavail);
  } else {
    var formattedErr = formatErrorMessage(err || "");
    el.valid.textContent = "validation error";
    el.valid.title = formattedErr;
    el.valid.style.color = "var(--err)";
    el.valid.setAttribute("aria-label", "Validation error: " + formattedErr);
    showWarn(err || "");
  }
}

/* ---------- theme: system → light → dark → system ---------- */

function applyTheme(mode) {
  var r = document.documentElement;
  if (mode === "light" || mode === "dark") r.setAttribute("data-theme", mode);
  else r.removeAttribute("data-theme");
  el.themeBtn.title = "Theme: " + mode;
  try { localStorage.setItem("cf-theme", mode); } catch (_) { /* private mode */ }
}

function initTheme() {
  var savedTheme = null;
  try { savedTheme = localStorage.getItem("cf-theme"); } catch (_) { /* ignore */ }
  if (savedTheme === "light" || savedTheme === "dark") applyTheme(savedTheme);
  else el.themeBtn.title = "Theme: system";
}

/* ---------- generate cycle ---------- */

function generateNow() {
  if (genTimer) { clearTimeout(genTimer); genTimer = null; }
  var dest = outDir || ".";
  var lastGen = store && store.state && store.state.lastGenerate;
  var existing = lastGen && lastGen.existingFiles;
  var hasExisting = Array.isArray(existing) && existing.length > 0;
  var msg = hasExisting
    ? "Generate will write manifests to disk in '" + dest + "', overwriting existing files.\n\nProceed?"
    : "Generate will write manifests to disk in '" + dest + "'.\n\nProceed?";
  var ok = window.confirm(msg);
  if (!ok) return;
  store.generate(true);
}

function scheduleGenerate() {
  if (genTimer) clearTimeout(genTimer);
  genTimer = setTimeout(function () { genTimer = null; store.generate(false); }, DEBOUNCE_MS);
}

/* ---------- selection → scroll the output to that resource ---------- */

function anchorLine(text, name) {
  var lines = text.split("\n");
  var marks = [
    'setResourceNameAnnotation "' + name + '"',
    "- name: " + name,
    '"krm.kcl.dev/composition-resource-name" = "' + name + '"',
    '"krm.kcl.dev/composition-resource-name": "' + name + '"',
    'krm.kcl.dev/composition-resource-name: ' + name
  ];
  for (var m = 0; m < marks.length; m++) {
    for (var i = 0; i < lines.length; i++) {
      if (lines[i].indexOf(marks[m]) !== -1) return i;
    }
  }
  return -1;
}

/* ---------- blueprint tab editor (yaml back through the import gate) ---------- */

function hideEditor() {
  if (editor) editor.hidden = true;
  if (editBar) editBar.hidden = true;
  if (el.code) el.code.hidden = false;
  var subbar = document.getElementById("editor-subbar");
  if (subbar) subbar.hidden = false;
  drawWarn(store && store.state && store.state.doc);
}

function initBlueprintEditor() {
  editBtn = document.createElement("button");
  editBtn.id = "code-edit";
  editBtn.className = "btn";
  editBtn.textContent = "edit";
  editBtn.title = "Edit the blueprint YAML in place — applied through the same parse+validate gate as an import (one undo step)";
  editBtn.hidden = true;
  el.meta.parentNode.insertBefore(editBtn, el.meta);

  editor = document.createElement("textarea");
  editor.id = "code-editor";
  editor.spellcheck = false;
  editor.hidden = true;
  editor.style.cssText = "flex:1;min-height:0;width:100%;box-sizing:border-box;resize:none;border:0;outline:none;" +
    "background:transparent;color:inherit;font:inherit;padding:10px 12px;";
  el.code.parentNode.insertBefore(editor, el.code.nextSibling);

  editBar = document.createElement("div");
  editBar.id = "code-editbar";
  editBar.hidden = true;
  editBar.style.cssText = "display:flex;gap:8px;padding:6px 12px;border-top:1px solid var(--rule);flex-shrink:0";
  editBar.innerHTML = '<button class="btn" id="code-apply">Apply</button>' +
    '<button class="btn" id="code-cancel">Cancel</button>' +
    '<span class="dg" style="align-self:center">applied through the same gate as an import — invalid YAML never lands</span>';
  editor.parentNode.insertBefore(editBar, editor.nextSibling);

  editBtn.addEventListener("click", function () {
    if (typeof isDrawerCollapsed === "function" && isDrawerCollapsed()) {
      expandDrawer(200);
    }
    editor.value = currentText();
    el.code.hidden = true;
    var subbar = document.getElementById("editor-subbar");
    if (subbar) subbar.hidden = true;
    if (el.warn) el.warn.hidden = true;
    editor.hidden = false;
    editBar.hidden = false;
    editor.focus({ preventScroll: true });
    editor.setSelectionRange(0, 0);
    editor.scrollTop = 0;
  });

  editBar.addEventListener("click", function (e) {
    if (e.target.id === "code-cancel") { hideEditor(); return; }
    if (e.target.id !== "code-apply") return;
    store.importBlueprint(editor.value).then(function (doc) {
      if (doc) hideEditor(); // a rejected edit stays open so it can be fixed
    });
  });

  onTabSelected = function (t) {
    editBtn.hidden = t !== "bp";
    hideEditor();
  };
}

/* ---------------- event handlers & subscriptions ---------------- */

function bindOutputEvents() {
  if (el.treeRoot) {
    el.treeRoot.addEventListener("click", function (e) {
      var gt = e.target.closest(".tree-group-title");
      if (gt) {
        var gEl = gt.closest(".tree-group");
        var gid = gEl.getAttribute("data-gid");
        if (gEl.hasAttribute("data-collapsed")) {
          gEl.removeAttribute("data-collapsed");
          delete collapsedGroups[gid];
        } else {
          gEl.setAttribute("data-collapsed", "");
          collapsedGroups[gid] = true;
        }
        return;
      }
      var it = e.target.closest(".tree-item");
      if (!it) return;
      selectTab(it.getAttribute("data-t"));
    });
  }

  if (el.treeToggleBtn) {
    el.treeToggleBtn.addEventListener("click", function () {
      if (root.hasAttribute("data-tree-collapsed")) {
        root.removeAttribute("data-tree-collapsed");
        try { localStorage.setItem("cf-tree-collapsed", "0"); } catch (_) {}
      } else {
        root.setAttribute("data-tree-collapsed", "");
        try { localStorage.setItem("cf-tree-collapsed", "1"); } catch (_) {}
      }
    });
  }
  try {
    if (localStorage.getItem("cf-tree-collapsed") === "1") {
      root.setAttribute("data-tree-collapsed", "");
    }
  } catch (_) {}

  if (el.copyBtn) {
    el.copyBtn.addEventListener("click", function () {
      var text = currentText();
      navigator.clipboard.writeText(text).then(function () {
        var old = el.copyBtn.textContent;
        el.copyBtn.textContent = "Copied!";
        setTimeout(function () { el.copyBtn.textContent = old; }, 1500);
      }).catch(function () {});
    });
  }

  window.addEventListener("keydown", function (e) {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "b") {
      if (!e.target.matches("input, textarea, select")) {
        e.preventDefault();
        if (el.treeToggleBtn) el.treeToggleBtn.click();
      }
    }
  });

  el.tabs.addEventListener("click", function (e) {
    var b = e.target.closest("button");
    if (!b || !el.tabs.contains(b)) return;
    selectTab(b.getAttribute("data-t"));
    if (onTabSelected) onTabSelected(tab);
  });

  if (el.warn) {
    el.warn.addEventListener("click", function (e) {
      var btn = e.target.closest(".warnbar-field");
      if (!btn) return;
      e.preventDefault();
      var resName = btn.getAttribute("data-resource");
      var fieldPath = btn.getAttribute("data-field");
      var fieldSec = btn.getAttribute("data-section");
      if (!resName) return;

      store.select(resName);

      var insp = document.getElementById("region-inspector") || document.getElementById("insp");
      if (insp) {
        var safePath = (window.CSS && CSS.escape) ? CSS.escape(fieldPath) : fieldPath.replace(/(["\\])/g, "\\$1");
        var selector;
        if (fieldSec === "envelope") {
          selector = 'textarea[data-env-raw="' + safePath + '"]';
        } else if (fieldSec === "annotations") {
          selector = '[data-ann-del="' + safePath + '"]';
        } else {
          selector = 'textarea[data-raw="' + safePath + '"]';
        }
        var target = insp.querySelector(selector);
        if (target) {
          target.scrollIntoView({ behavior: "smooth", block: "center" });
          if (target.focus) target.focus();
        }
      }

      if (tab === "comp" || tab === "bp") {
        var idx = anchorLine(currentText(), resName);
        if (idx >= 0 && el.code) {
          var lh = parseFloat(getComputedStyle(el.code).lineHeight) || 16;
          el.code.scrollTo({ top: Math.max(0, idx * lh - 40), behavior: "smooth" });
        }
      }
    });
  }

  el.themeBtn.addEventListener("click", function () {
    var cur = document.documentElement.getAttribute("data-theme") || "system";
    var next = THEME_CYCLE[(THEME_CYCLE.indexOf(cur) + 1) % THEME_CYCLE.length];
    applyTheme(next);
  });

  el.generateBtn.addEventListener("click", generateNow);
  el.generateBtn.disabled = false;   // wired: markup ships them disabled so an
  var btnOut = outDir || ".";
  el.generateBtn.title = "Write generated manifests to " + btnOut + " (overwrites existing files)";
  el.validateBtn.disabled = false;   // early click can't hit a dead button

  if (el.valid) {
    el.valid.style.cursor = "pointer";
    function triggerValidAction() {
      if (isDrawerCollapsed()) {
        expandDrawer(200);
      }
      var warnBar = document.getElementById("render-warn");
      if (warnBar && !warnBar.hidden) {
        warnBar.scrollIntoView({ behavior: "smooth", block: "nearest" });
      }
      var banner = document.getElementById("render-warn-banner");
      if (banner) {
        var txt = banner.querySelector(".render-warn-text");
        if (txt && txt.textContent) {
          banner.hidden = false;
        }
      }
    }
    el.valid.addEventListener("click", triggerValidAction);
    el.valid.addEventListener("keydown", function (e) {
      if (e.key === "Enter" || e.key === " " || e.key === "Spacebar") {
        e.preventDefault();
        triggerValidAction();
      }
    });
  }

  el.validateBtn.addEventListener("click", function () {
    el.validateBtn.disabled = true;
    isValidating = true;
    var runRevision = docRevision;
    chipWorking("validating\u2026");
    api.renderCheck().then(function (r) {
      if (r && r.container) {
        isContainerEnv = true;
      }
      if (r.ok) {
        renderOk(r);
      } else if (r.unavailable) {
        renderErr(null, r.unavailable);
      } else {
        renderErr(r.error);
      }
      validatedRevision = runRevision;
    }).catch(function (err) {
      var msg = err && err.message || String(err);
      renderErr(msg);
      validatedRevision = runRevision;
    }).finally(function () {
      isValidating = false;
      el.validateBtn.disabled = false;
    });
  });

  if (el.engineSel) {
    el.engineSel.addEventListener("change", function () {
      var val = el.engineSel.value;
      syncTplSourceState(val);
      store.replaceDoc(function (doc) {
        doc.spec = doc.spec || {};
        if (val && val !== "go-templating") {
          doc.spec.emit = doc.spec.emit || {};
          doc.spec.emit.engine = val;
          delete doc.spec.emit.templateSource;
          if (Object.keys(doc.spec.emit).length === 0) {
            delete doc.spec.emit;
          }
        } else {
          if (doc.spec.emit) {
            delete doc.spec.emit.engine;
            if (Object.keys(doc.spec.emit).length === 0) {
              delete doc.spec.emit;
            }
          }
        }
      }).then(function (doc) {
        if (doc) {
          store.generate(false);
        } else if (el.engineSel) {
          var curEng = docEngine(store.state.doc);
          el.engineSel.value = curEng;
          syncTplSourceState(curEng);
        }
      });
    });
  }

  if (el.tplSource) {
    el.tplSource.addEventListener("change", function () {
      var curEng = docEngine(store.state.doc);
      if (curEng !== "go-templating") {
        el.tplSource.value = "Inline";
        return;
      }
      var val = el.tplSource.value;
      store.replaceDoc(function (doc) {
        doc.spec = doc.spec || {};
        if (val === "FileSystem") {
          doc.spec.emit = doc.spec.emit || {};
          doc.spec.emit.templateSource = "FileSystem";
        } else {
          if (doc.spec.emit) {
            delete doc.spec.emit.templateSource;
            if (Object.keys(doc.spec.emit).length === 0) {
              delete doc.spec.emit;
            }
          }
        }
      }).then(function (doc) {
        if (doc) {
          store.generate(false);
        } else if (el.tplSource) {
          var curDoc = store.state.doc;
          var curMode = (curDoc && curDoc.spec && curDoc.spec.emit && curDoc.spec.emit.templateSource) || "Inline";
          el.tplSource.value = curMode;
        }
      });
    });
  }
}

function syncTplSourceState(engine) {
  if (!el.tplSource) return;
  var isGo = !engine || engine === "go-templating";
  var fsOpt = el.tplSource.querySelector('option[value="FileSystem"]');
  var tooltip = isGo ? "" : "FileSystem template emission is only available for go-templating";
  if (fsOpt) {
    fsOpt.disabled = !isGo;
    fsOpt.title = tooltip;
  }
  el.tplSource.disabled = !isGo;
  el.tplSource.title = tooltip;
  if (!isGo) {
    el.tplSource.value = "Inline";
  }
}

function bindOutputStoreSubscriptions() {
  store.subscribe("doc", function (doc) {
    var curJson = JSON.stringify(doc);
    if (curJson !== lastDocJson) {
      lastDocJson = curJson;
      docRevision++;
    }
    drawTopbar(doc);
    drawWarn(doc);
    var curEng = docEngine(doc);
    if (el.engineSel) {
      if (el.engineSel.value !== curEng) {
        el.engineSel.value = curEng;
      }
    }
    syncTplSourceState(curEng);
    if (el.tplSource) {
      var curMode = (doc && doc.spec && doc.spec.emit && doc.spec.emit.templateSource) || "Inline";
      if (curEng !== "go-templating") {
        curMode = "Inline";
      }
      if (el.tplSource.value !== curMode) {
        el.tplSource.value = curMode;
      }
    }
    if (tab === "bp") render();
    scheduleGenerate();
  });

  store.subscribe("doc", function () { rbacCache = null; pkgCache = null; });
  store.subscribe("generate", function (result) {
    var isWritten = !!(result && result.written);
    var isValidationActive = isValidating || (validatedRevision === docRevision && validatedRevision >= 0);
    if (isWritten) {
      isValidating = false;
      validatedRevision = -1;
      showWarn("");
      chipOk(result && result.outputs ? result.outputs.length : 0, true);
    } else if (!isValidationActive) {
      showWarn("");
      chipOk(result && result.outputs ? result.outputs.length : 0, false);
    }
    buildTabs(); // providerconfig families can appear/vanish with sources
    updateNextSteps(result);
    if (tab !== "bp") render();
  });

  store.subscribe("error", function (err) {
    if (err) {
      // Mutation errors leave state.doc unmodified and surface via toasts;
      // only generation/validation or document-load failures should transition the header chip.
      if (err.source && err.source !== "generate" && err.source !== "loadDoc") {
        return;
      }
      isValidating = false;
      validatedRevision = -1;
      chipErr(err.message || String(err));
      if (err.source === "generate") {
        buildTabs();
        render();
      }
    }
  });

  store.subscribe("selection", function (name) {
    if (!name || (tab !== "comp" && tab !== "bp")) return;
    var idx = anchorLine(currentText(), name);
    if (idx < 0) return;
    var lh = parseFloat(getComputedStyle(el.code).lineHeight) || 16;
    el.code.scrollTo({ top: Math.max(0, idx * lh - 40), behavior: "smooth" });
  });
}

/* ---------------- entry point ---------------- */

export function init(rootEl, deps) {
  if (booted) return;
  booted = true;

  store = deps.store;
  api = deps.api;
  root = rootEl;

  el = {
    root: rootEl,
    tabs: rootEl.querySelector("#tabs") || document.getElementById("tabs"),
    meta: rootEl.querySelector("#meta") || document.getElementById("meta"),
    warn: rootEl.querySelector("#warn") || document.getElementById("warn"),
    code: rootEl.querySelector("#code") || document.getElementById("code"),
    crumb: document.getElementById("crumb"),
    ver: document.getElementById("ver"),
    valid: document.getElementById("valid"),
    themeBtn: document.getElementById("themeBtn"),
    validateBtn: document.getElementById("validateBtn"),
    generateBtn: document.getElementById("generateBtn"),
    engineSel: document.getElementById("engineSel"),
    tplSource: document.getElementById("tplSource"),
    treeToggleBtn: document.getElementById("treeToggleBtn"),
    treeRoot: document.getElementById("tree-root"),
    treeCount: document.getElementById("tree-files-count"),
    ebIcon: document.getElementById("eb-icon"),
    ebPath: document.getElementById("eb-path"),
    copyBtn: document.getElementById("code-copy-btn"),
  };

  initBlueprintEditor();
  initTheme();
  bindOutputEvents();
  bindOutputStoreSubscriptions();

  /* ---------- splitter (canvas ↕ output) ---------- */
  initSplitter(rootEl);

  /* ---------- first paint ---------- */
  buildTabs();
  var initialEng = docEngine(store.state.doc);
  syncTplSourceState(initialEng);
  if (store.state.doc) {
    lastDocJson = JSON.stringify(store.state.doc);
    docRevision = 0;
    drawTopbar(store.state.doc);
    drawWarn(store.state.doc);
    scheduleGenerate();
  }
  render();
}

/* ======================================================================
 * Splitter: an absolutely-positioned grab strip straddling the drawer's
 * top border. Dragging resizes the drawer (the .cols row is 1fr, so the
 * canvas absorbs the difference). Double-click collapses to the header.
 * ==================================================================== */

function initSplitter(rootEl) {
  var style = document.createElement("style");
  style.id = "of-split-style";
  style.textContent =
    "#region-output{position:relative}" +
    ".of-split{position:absolute;top:-4px;left:0;right:0;height:9px;cursor:row-resize;" +
    "z-index:20;touch-action:none;background:transparent}" +
    ".of-split::after{content:\"\";position:absolute;left:0;right:0;top:3px;height:2px;" +
    "background:transparent;transition:background .12s}" +
    ".of-split:hover::after,.of-split.drag::after{background:var(--wire-xrd)}" +
    "#region-output[data-collapsed] .drawer-body,#region-output[data-collapsed] .warnbar,#region-output[data-collapsed] .code{display:none!important}";
  document.head.appendChild(style);

  var split = document.createElement("div");
  split.className = "of-split";
  split.setAttribute("role", "separator");
  split.setAttribute("aria-orientation", "horizontal");
  split.setAttribute("aria-label", "Resize output drawer");
  split.title = "Drag to resize · double-click to collapse";
  rootEl.insertBefore(split, rootEl.firstChild);

  var lastExpanded = rootEl.offsetHeight || 200;
  var drag = null;
  var expandedByDown = false; // pointerdown on a collapsed drawer expands it;
                              // the dblclick that follows must not re-collapse

  function maxHeight() {
    var app = rootEl.closest(".app") || document.body;
    var bar = document.getElementById("region-topbar");
    var barH = bar ? bar.offsetHeight : 46;
    return Math.max(MIN_DRAWER, app.clientHeight - barH - MIN_CANVAS);
  }

  function collapsed() { return rootEl.hasAttribute("data-collapsed"); }

  function setHeight(h) {
    h = Math.min(Math.max(h, MIN_DRAWER), maxHeight());
    rootEl.style.height = h + "px";
    return h;
  }

  function collapse() {
    lastExpanded = rootEl.offsetHeight || lastExpanded;
    rootEl.setAttribute("data-collapsed", "");
    rootEl.classList.add("collapsed");
    rootEl.style.height = "auto"; // header (+ splitter) only
    var minBtn = document.getElementById("drawer-min-btn");
    if (minBtn) minBtn.textContent = "▴";
  }

  function expand(h) {
    rootEl.removeAttribute("data-collapsed");
    rootEl.classList.remove("collapsed");
    setHeight(h || lastExpanded);
    var minBtn = document.getElementById("drawer-min-btn");
    if (minBtn) minBtn.textContent = "▾";
  }

  split.addEventListener("pointerdown", function (e) {
    if (e.button !== 0) return;
    if (collapsed()) { expand(Math.max(rootEl.offsetHeight, MIN_DRAWER)); expandedByDown = true; }
    else expandedByDown = false;
    drag = { y: e.clientY, h: rootEl.offsetHeight, moved: false };
    split.classList.add("drag");
    split.setPointerCapture(e.pointerId);
    e.preventDefault();
  });

  split.addEventListener("pointermove", function (e) {
    if (!drag) return;
    var dy = drag.y - e.clientY; // up = bigger drawer
    if (Math.abs(dy) > 2) drag.moved = true;
    setHeight(drag.h + dy);
  });

  function endDrag(e) {
    if (!drag) return;
    split.classList.remove("drag");
    try { split.releasePointerCapture(e.pointerId); } catch (_) { /* already released */ }
    if (!collapsed()) lastExpanded = rootEl.offsetHeight;
    drag = null;
  }
  split.addEventListener("pointerup", endDrag);
  split.addEventListener("pointercancel", endDrag);

  split.addEventListener("dblclick", function () {
    if (expandedByDown) { expandedByDown = false; return; }
    if (collapsed()) expand();
    else collapse();
  });
}

/* ======================================================================
 * Tiny JSON-to-YAML formatter — an indent walk, no library.
 * Faithful enough for the blueprint doc: objects, arrays, scalars,
 * multi-line strings as block literals, insertion order preserved.
 * ==================================================================== */

var PLAIN_KEY = /^[A-Za-z0-9_][A-Za-z0-9_.-]*$/;
var NEEDS_QUOTE = /^$|^[\s>|&*!%@`"'#{}[\],]|[:#]\s|:$|\s$|^\s|^(true|false|null|yes|no|on|off|~)$|^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$/i;

function yamlKey(k) {
  return PLAIN_KEY.test(k) ? k : JSON.stringify(k);
}

function yamlScalar(v) {
  if (v === null || v === undefined) return "null";
  if (typeof v === "number" || typeof v === "boolean") return String(v);
  var s = String(v);
  if (NEEDS_QUOTE.test(s) || /[\n\t]/.test(s)) return JSON.stringify(s);
  return s;
}

function yamlLines(v, indent, out) {
  var pad = new Array(indent + 1).join(" ");
  if (Array.isArray(v)) {
    v.forEach(function (item) {
      if (item !== null && typeof item === "object") {
        var sub = [];
        yamlLines(item, indent + 2, sub);
        if (!sub.length) { out.push(pad + "- {}"); return; }
        out.push(pad + "- " + sub[0].slice(indent + 2));
        for (var i = 1; i < sub.length; i++) out.push(sub[i]);
      } else {
        out.push(pad + "- " + yamlScalar(item));
      }
    });
    return;
  }
  Object.keys(v).forEach(function (k) {
    var val = v[k];
    var key = pad + yamlKey(k) + ":";
    if (val !== null && typeof val === "object") {
      var empty = Array.isArray(val) ? val.length === 0 : Object.keys(val).length === 0;
      if (empty) { out.push(key + " " + (Array.isArray(val) ? "[]" : "{}")); return; }
      out.push(key);
      yamlLines(val, indent + 2, out);
    } else if (typeof val === "string" && val.indexOf("\n") >= 0) {
      out.push(key + " |" + (/\n$/.test(val) ? "" : "-"));
      val.replace(/\n$/, "").split("\n").forEach(function (l) {
        out.push(pad + "  " + l);
      });
    } else {
      out.push(key + " " + yamlScalar(val));
    }
  });
}

/** @param {Object} doc @returns {string} YAML text */
export function toYaml(doc) {
  var out = [];
  yamlLines(doc, 0, out);
  return out.join("\n") + "\n";
}

export function setContainerEnv(val) {
  isContainerEnv = !!val;
}

export { diagnoseError, formatErrorMessage };

