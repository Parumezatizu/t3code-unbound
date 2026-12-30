(function () {
  "use strict";
  if (window.__T3_UNBOUND_COMPANION__) return;
  try {
    if (new URLSearchParams(window.location.search).get("lite") === "1") return;
  } catch (_) {}
  window.__T3_UNBOUND_COMPANION__ = true;

  var isJA = ((document.documentElement.lang || navigator.language || "").toLowerCase().indexOf("ja") === 0);
  var ICON_PLUG = '<svg class="size-4 shrink-0" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 22v-5"/><path d="M9 8V2"/><path d="M15 8V2"/><path d="M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8Z"/></svg>';
  var ICON_CLOSE = '<svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" aria-hidden="true"><path d="M4 4l8 8M12 4l-8 8"/></svg>';

  var L = isJA ? {
    pluginsNav: "プラグイン",
    cardTitle: "Unbound",
    cardDesc: "フロンティア専用ミニマル ACP ハーネス（~195語契約・単一 bash・AGENTS.md 専用読込）",
    enabledLbl: "有効",
    disabledLbl: "無効",
    configureBtn: "モデル・境界設定",
    agentsBtnPrefix: "利用モデルを選択",
    workbenchBtn: "Workbench (:18795)",
    modalTitle: "Unbound ハーネス設定・利用モデル選択",
    modalSub: "オンにしたモデルのみ、Unbound ハーネス選択時のモデルピッカーに表示されます。",
    policyHeading: "境界・コンテキスト設定",
    optAgents: "ワークスペースの AGENTS.md を自動読込（CLAUDE.md / SKILL.md は自動隔離）",
    optBwrap: "境界内コマンドに bubblewrap (bwrap) プロセス隔離を適用",
    optPush: "git push を T3 Code 承認カードで保護",
    optQuota: "t3code-quota-plugin サブスク残量メーター連動",
    modelsHeading: "利用可能モデルの選択",
    searchPlaceholder: "モデル名・プロバイダで絞り込み…",
    colModel: "モデル",
    colTier: "階層",
    colCtx: "コンテキスト",
    colEnable: "利用",
    colDefault: "既定",
    defaultTag: "既定",
    setDefault: "既定にする",
    closeLabel: "閉じる",
    readonlyWarn: "Unbound API (:18795) に未接続のため読み取り専用表示です。",
    pluginsPageTitle: "プラグイン",
    pluginsPageSub: "拡張ハーネスおよびプラグインの有効/無効と利用モデルを管理します。"
  } : {
    pluginsNav: "Plugins",
    cardTitle: "Unbound",
    cardDesc: "Frontier-only minimal ACP harness (~195-word contract, single bash, AGENTS.md-only context)",
    enabledLbl: "Enabled",
    disabledLbl: "Disabled",
    configureBtn: "Models & Policy",
    agentsBtnPrefix: "Select Models",
    workbenchBtn: "Workbench (:18795)",
    modalTitle: "Unbound Harness & Model Selection",
    modalSub: "Only enabled models appear under Unbound in T3 Code's Model Picker.",
    policyHeading: "Boundary & Context Policy",
    optAgents: "Auto-load workspace AGENTS.md (quarantines CLAUDE.md / SKILL.md)",
    optBwrap: "Isolate in-boundary commands with bubblewrap (bwrap)",
    optPush: "Gate git push via T3 Code approval card",
    optQuota: "Link t3code-quota-plugin subscription telemetry",
    modelsHeading: "Available Models",
    searchPlaceholder: "Filter models or providers…",
    colModel: "Model",
    colTier: "Tier",
    colCtx: "Context",
    colEnable: "Enable",
    colDefault: "Default",
    defaultTag: "Default",
    setDefault: "Set Default",
    closeLabel: "Close",
    readonlyWarn: "Unbound API (:18795) unreachable; showing read-only snapshot.",
    pluginsPageTitle: "Plugins",
    pluginsPageSub: "Manage extension harnesses, active status, and exposed models."
  };

  var styleEl = document.createElement("style");
  styleEl.id = "t3-unbound-styles";
  styleEl.textContent = [
    "[data-t3ub-hidden='1'], #t3ub-root [hidden] { display: none !important; }",
    "#t3ub-root {",
    "  --ub-bg: var(--popover, #ffffff);",
    "  --ub-surface: var(--card, #fafafa);",
    "  --ub-hover: var(--accent, rgba(0,0,0,0.045));",
    "  --ub-fg1: var(--popover-foreground, #111111);",
    "  --ub-fg2: var(--muted-foreground, #4d4d4d);",
    "  --ub-fg3: #6e6e6e;",
    "  --ub-line: var(--border, #e5e5e5);",
    "  --ub-line-strong: #cccccc;",
    "  --ub-sw-off: rgba(0,0,0,0.18);",
    "  --ub-sw-on: #111111;",
    "  --ub-sw-knob: #ffffff;",
    "  --ub-warn: #b45309;",
    "  color-scheme: light;",
    "  color: var(--ub-fg1);",
    "  font-family: 'BIZ UDPGothic','Noto Sans JP','Hiragino Sans',-apple-system,BlinkMacSystemFont,sans-serif;",
    "  font-size: 12.5px;",
    "  line-height: 1.5;",
    "}",
    "#t3ub-root.dark {",
    "  --ub-bg: var(--popover, #0a0a0a);",
    "  --ub-surface: var(--card, #111111);",
    "  --ub-hover: var(--accent, rgba(255,255,255,0.06));",
    "  --ub-fg1: var(--popover-foreground, #ededed);",
    "  --ub-fg2: #b4b4b4;",
    "  --ub-fg3: #949494;",
    "  --ub-line: var(--border, #242424);",
    "  --ub-line-strong: #3a3a3a;",
    "  --ub-sw-off: rgba(255,255,255,0.18);",
    "  --ub-sw-on: #ededed;",
    "  --ub-sw-knob: #0a0a0a;",
    "  --ub-warn: #f59e0b;",
    "  color-scheme: dark;",
    "}",
    "#t3ub-root * { box-sizing: border-box; min-width: 0; }",
    "#t3ub-root :focus-visible { outline: 2px solid var(--ub-fg1); outline-offset: 2px; }",
    "#t3ub-root .t3ub-nav-btn {",
    "  position: fixed; z-index: 2147483000; pointer-events: auto;",
    "  display: flex; align-items: center; gap: 8px; padding: 0 10px;",
    "  border: 1px solid transparent; border-radius: 7px;",
    "  background: var(--sidebar, var(--ub-bg)); color: var(--ub-fg2);",
    "  font: inherit; font-size: 13px; font-weight: 500; cursor: pointer;",
    "}",
    "#t3ub-root .t3ub-nav-btn:hover, #t3ub-root .t3ub-nav-btn[aria-current='page'] { background: var(--ub-hover); color: var(--ub-fg1); }",
    "#t3ub-root .t3ub-embed {",
    "  position: fixed; z-index: 2147483000; pointer-events: auto;",
    "  background: var(--background, var(--ub-bg)); color: var(--ub-fg1);",
    "  display: flex; flex-direction: column; overflow: hidden;",
    "}",
    "#t3ub-root .t3ub-embed-scroll { flex: 1; overflow-y: auto; padding: 24px 32px 40px; }",
    "#t3ub-root .t3ub-embed-inner { max-width: 760px; margin: 0 auto; }",
    "#t3ub-root .t3ub-agents-chip {",
    "  position: fixed; z-index: 2147483001; pointer-events: auto;",
    "  height: 28px; padding: 0 10px; border: 1px solid var(--ub-line-strong); border-radius: 6px;",
    "  background: var(--ub-surface); color: var(--ub-fg1);",
    "  font: inherit; font-size: 12px; font-weight: 500; cursor: pointer;",
    "  display: inline-flex; align-items: center; gap: 6px; white-space: nowrap;",
    "}",
    "#t3ub-root .t3ub-agents-chip:hover { background: var(--ub-hover); }",
    "#t3ub-root dialog.t3ub-dialog {",
    "  position: fixed; z-index: 2147483005; margin: 0; padding: 0;",
    "  background: var(--ub-bg); color: var(--ub-fg1);",
    "  border: 1px solid var(--ub-line-strong); border-radius: 10px;",
    "  display: flex; flex-direction: column; overflow: hidden;",
    "}",
    "#t3ub-root dialog.t3ub-dialog::backdrop { background: rgba(0,0,0,0.48); }",
    "#t3ub-root .t3ub-dhead {",
    "  display: flex; align-items: center; justify-content: space-between; gap: 12px;",
    "  padding: 12px 16px; border-bottom: 1px solid var(--ub-line); background: var(--ub-surface);",
    "}",
    "#t3ub-root .t3ub-dtitle { margin: 0; font-size: 14px; font-weight: 600; }",
    "#t3ub-root .t3ub-dsub { margin: 2px 0 0; font-size: 12px; color: var(--ub-fg2); }",
    "#t3ub-root .t3ub-dbody { flex: 1; overflow-y: auto; padding: 14px 16px 20px; display: flex; flex-direction: column; gap: 14px; }",
    "#t3ub-root .t3ub-card, .t3ub-shared-box {",
    "  border: 1px solid var(--ub-line, rgba(128,128,128,0.22)); border-radius: 8px;",
    "  background: var(--ub-surface, transparent); padding: 12px 14px;",
    "}",
    "#t3ub-root .t3ub-row, .t3ub-inline-ctl { display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; }",
    "#t3ub-root .t3ub-row + .t3ub-row { margin-top: 8px; padding-top: 8px; border-top: 1px solid var(--ub-line); }",
    "#t3ub-root .t3ub-btn, .t3ub-ext-btn {",
    "  height: 28px; padding: 0 10px; border: 1px solid var(--ub-line-strong, rgba(128,128,128,0.35));",
    "  border-radius: 5px; background: transparent; color: inherit; font: inherit; font-size: 12px; font-weight: 500; cursor: pointer;",
    "}",
    "#t3ub-root .t3ub-btn:hover, .t3ub-ext-btn:hover { background: rgba(128,128,128,0.12); }",
    "#t3ub-root .t3ub-icon-btn {",
    "  width: 28px; height: 28px; padding: 0; border: none; border-radius: 5px;",
    "  background: transparent; color: var(--ub-fg2); display: inline-flex; align-items: center; justify-content: center; cursor: pointer;",
    "}",
    "#t3ub-root .t3ub-icon-btn:hover { background: var(--ub-hover); color: var(--ub-fg1); }",
    "#t3ub-root .t3ub-sw, .t3ub-shared-sw {",
    "  position: relative; width: 32px; height: 18px; min-width: 32px; padding: 0;",
    "  border: 1px solid transparent; border-radius: 999px; background: var(--ub-sw-off, rgba(128,128,128,0.25)); cursor: pointer;",
    "}",
    "#t3ub-root .t3ub-sw[aria-checked='true'], .t3ub-shared-sw[aria-checked='true'] { background: var(--ub-sw-on, currentColor); }",
    "#t3ub-root .t3ub-knob, .t3ub-shared-knob {",
    "  position: absolute; top: 2px; left: 2px; width: 12px; height: 12px; border-radius: 50%;",
    "  background: var(--ub-sw-knob, #ffffff); transition: transform 0.12s ease;",
    "}",
    "#t3sr.dark .t3ub-shared-sw[aria-checked='true'] .t3ub-shared-knob { background: #111111; }",
    "#t3ub-root .t3ub-sw[aria-checked='true'] .t3ub-knob, .t3ub-shared-sw[aria-checked='true'] .t3ub-shared-knob { transform: translateX(14px); }",
    "#t3ub-root .t3ub-input {",
    "  width: 100%; padding: 6px 9px; border: 1px solid var(--ub-line); border-radius: 5px;",
    "  background: transparent; color: var(--ub-fg1); font: inherit; font-size: 12.5px;",
    "}",
    "#t3ub-root .t3ub-table-wrap { border: 1px solid var(--ub-line); border-radius: 6px; overflow-x: auto; }",
    "#t3ub-root .t3ub-table { width: 100%; border-collapse: collapse; font-size: 12px; }",
    "#t3ub-root .t3ub-table th, #t3ub-root .t3ub-table td { padding: 7px 10px; border-bottom: 1px solid var(--ub-line); text-align: left; vertical-align: middle; }",
    "#t3ub-root .t3ub-table th.num, #t3ub-root .t3ub-table td.num { text-align: right; font-variant-numeric: tabular-nums; white-space: nowrap; }",
    "#t3ub-root .t3ub-mono { font-family: 'JetBrains Mono','SFMono-Regular',Consolas,monospace; overflow-wrap: anywhere; word-break: break-word; font-size: 11px; color: var(--ub-fg3); }",
    "#t3ub-root .t3ub-tag { display: inline-block; padding: 1px 6px; border: 1px solid var(--ub-line-strong); border-radius: 3px; font-size: 11px; font-weight: 500; }",
    "#t3ub-root .t3ub-warn { font-size: 12px; color: var(--ub-warn); }"
  ].join("\n");

  var root = document.createElement("div");
  root.id = "t3ub-root";

  var navBtn = document.createElement("button");
  navBtn.type = "button";
  navBtn.className = "t3ub-nav-btn";
  navBtn.hidden = true;
  navBtn.innerHTML = ICON_PLUG + '<span class="t3ub-nav-lbl">' + L.pluginsNav + "</span>";

  var embed = document.createElement("div");
  embed.className = "t3ub-embed";
  embed.hidden = true;
  var embedScroll = document.createElement("div");
  embedScroll.className = "t3ub-embed-scroll";
  var embedInner = document.createElement("div");
  embedInner.className = "t3ub-embed-inner";
  embedScroll.appendChild(embedInner);
  embed.appendChild(embedScroll);

  var agentsChip = document.createElement("button");
  agentsChip.type = "button";
  agentsChip.className = "t3ub-agents-chip";
  agentsChip.hidden = true;

  var dialog = document.createElement("dialog");
  dialog.className = "t3ub-dialog";
  dialog.setAttribute("aria-label", L.modalTitle);

  root.appendChild(navBtn);
  root.appendChild(embed);
  root.appendChild(agentsChip);
  root.appendChild(dialog);

  var state = null;
  var online = false;
  var apiBase = "";
  var standaloneTabActive = false;
  var modelFilterQuery = "";
  var loading = false;
  var queued = false;
  var queuedTimer = null;
  var lastSyncAt = -1e9;
  var lastRefreshAt = 0;
  var refreshTimer = null;
  var REFRESH_VISIBLE_MS = 120000;
  var REFRESH_HIDDEN_MS = 300000;
  var SYNC_MIN_INTERVAL_MS = 150;

  function visible(n) {
    return !!(n && n.getClientRects && n.getClientRects().length && getComputedStyle(n).visibility !== "hidden");
  }

  function px(n) {
    return Math.round(n) + "px";
  }

  async function fetchJSON(url, method, body) {
    var m = (method || "GET").toUpperCase();
    var init = { method: m, cache: "no-store" };
    if (typeof AbortSignal !== "undefined" && AbortSignal.timeout) {
      init.signal = AbortSignal.timeout(5000);
    }
    if (body !== undefined || (m !== "GET" && m !== "HEAD")) {
      init.headers = {
        "Content-Type": "application/json",
        "X-Unbound-Request": "1"
      };
      if (body !== undefined) {
        init.body = JSON.stringify(body);
      }
    }
    var res = await fetch(url, init);
    if (!res.ok) throw new Error("HTTP " + res.status);
    return res.json();
  }

  async function refresh() {
    if (loading) return;
    loading = true;
    try {
      var snap = await fetchJSON("/t3-unbound-state.json?_=" + Date.now()).catch(function () { return null; });
      var port = (snap && Number(snap.apiPort)) || 18795;
      var proto = location.protocol === "https:" ? "http:" : location.protocol;
      var candidates = [];
      if (window.T3_UNBOUND_URL) candidates.push(window.T3_UNBOUND_URL.replace(/\/+$/, ""));
      candidates.push(proto + "//" + location.hostname + ":" + port);
      if (location.hostname !== "127.0.0.1") candidates.push("http://127.0.0.1:" + port);

      var live = null;
      for (var i = 0; i < candidates.length; i++) {
        try {
          live = await fetchJSON(candidates[i] + "/api/overview");
          if (live && live.config) {
            apiBase = candidates[i];
            break;
          }
        } catch (_) {}
      }
      if (!apiBase) apiBase = candidates[0];
      online = !!(live && live.config);
      state = online ? live : (snap && snap.config ? snap : state);
      lastRefreshAt = Date.now();
      if (dialog.open) renderDialog();
      if (standaloneTabActive) renderStandaloneEmbed();
      schedule();
    } finally {
      loading = false;
    }
  }

  async function mutate(path, payload) {
    if (!online) return;
    try {
      var res = await fetchJSON(apiBase + path, "POST", payload);
      if (res && res.overview) {
        state = res.overview;
      } else {
        await refresh();
      }
      if (dialog.open) renderDialog();
      if (standaloneTabActive) renderStandaloneEmbed();
      syncSharedRosterPluginCard();
      schedule();
    } catch (_) {}
  }

  function makeSwitch(checked, label, disabled, onChange, sharedStyle) {
    var b = document.createElement("button");
    b.type = "button";
    b.className = sharedStyle ? "t3ub-shared-sw" : "t3ub-sw";
    b.setAttribute("role", "switch");
    b.setAttribute("aria-label", label);
    b.setAttribute("aria-checked", checked ? "true" : "false");
    b.disabled = !!disabled;
    var k = document.createElement("span");
    k.className = sharedStyle ? "t3ub-shared-knob" : "t3ub-knob";
    b.appendChild(k);
    b.addEventListener("click", function (e) {
      e.stopPropagation();
      if (b.disabled) return;
      var next = b.getAttribute("aria-checked") !== "true";
      b.setAttribute("aria-checked", next ? "true" : "false");
      onChange(next);
    });
    return b;
  }

  function buildModelsAndPolicyBody() {
    var wrap = document.createElement("div");
    wrap.style.display = "flex";
    wrap.style.flexDirection = "column";
    wrap.style.gap = "14px";

    if (!online) {
      var w = document.createElement("div");
      w.className = "t3ub-warn";
      w.textContent = L.readonlyWarn;
      wrap.appendChild(w);
    }

    var cfg = (state && state.config) || {};
    var enabled = state ? !!state.t3Enabled : true;

    // 1. Master + Policy Card
    var pCard = document.createElement("div");
    pCard.className = "t3ub-card";

    var masterRow = document.createElement("div");
    masterRow.className = "t3ub-row";
    var mCopy = document.createElement("div");
    var mTitle = document.createElement("div");
    mTitle.style.fontWeight = "600";
    mTitle.textContent = L.cardTitle + " (" + (enabled ? L.enabledLbl : L.disabledLbl) + ")";
    var mSub = document.createElement("div");
    mSub.style.fontSize = "11.5px";
    mSub.style.color = "var(--ub-fg2)";
    mSub.textContent = L.cardDesc;
    mCopy.appendChild(mTitle);
    mCopy.appendChild(mSub);

    var rightCtl = document.createElement("div");
    rightCtl.className = "t3ub-inline-ctl";
    var wbBtn = document.createElement("button");
    wbBtn.type = "button";
    wbBtn.className = "t3ub-btn";
    wbBtn.textContent = L.workbenchBtn;
    wbBtn.addEventListener("click", function () {
      window.open(apiBase || "http://127.0.0.1:18795", "_blank", "noopener,noreferrer");
    });
    rightCtl.appendChild(wbBtn);
    rightCtl.appendChild(makeSwitch(enabled, L.cardTitle, !online, function (v) {
      mutate("/api/plugin/toggle", { enabled: v });
    }, false));
    masterRow.appendChild(mCopy);
    masterRow.appendChild(rightCtl);
    pCard.appendChild(masterRow);

    [
      { key: "trustAcpWorkspaces", label: L.optAgents },
      { key: "useBwrapSandbox", label: L.optBwrap },
      { key: "gateGitPush", label: L.optPush },
      { key: "quotaEnabled", label: L.optQuota }
    ].forEach(function (opt) {
      var r = document.createElement("div");
      r.className = "t3ub-row";
      var sp = document.createElement("span");
      sp.textContent = opt.label;
      r.appendChild(sp);
      r.appendChild(makeSwitch(!!cfg[opt.key], opt.label, !online, function (v) {
        var patch = {};
        patch[opt.key] = v;
        mutate("/api/config", patch);
      }, false));
      pCard.appendChild(r);
    });
    wrap.appendChild(pCard);

    // 2. Per-Model Selection Table
    var mCard = document.createElement("div");
    mCard.className = "t3ub-card";
    var headRow = document.createElement("div");
    headRow.className = "t3ub-row";
    headRow.style.marginBottom = "10px";
    var mh = document.createElement("div");
    mh.style.fontWeight = "600";
    mh.textContent = L.modelsHeading;

    var searchIn = document.createElement("input");
    searchIn.type = "search";
    searchIn.className = "t3ub-input";
    searchIn.style.maxWidth = "260px";
    searchIn.placeholder = L.searchPlaceholder;
    searchIn.setAttribute("aria-label", L.searchPlaceholder);
    searchIn.value = modelFilterQuery;
    headRow.appendChild(mh);
    headRow.appendChild(searchIn);
    mCard.appendChild(headRow);

    var tblWrap = document.createElement("div");
    tblWrap.className = "t3ub-table-wrap";
    var tbl = document.createElement("table");
    tbl.className = "t3ub-table";
    tbl.innerHTML = "<thead><tr><th>" + L.colModel + "</th><th>" + L.colTier + "</th><th class='num'>" + L.colCtx + "</th><th class='num'>" + L.colEnable + "</th><th class='num'>" + L.colDefault + "</th></tr></thead>";
    var tbody = document.createElement("tbody");

    var models = (state && state.models) || [];
    function populateRows() {
      tbody.innerHTML = "";
      var q = modelFilterQuery.trim().toLowerCase();
      models.forEach(function (m) {
        var hay = (m.displayName + " " + m.routeId + " " + m.provider).toLowerCase();
        if (q && hay.indexOf(q) < 0) return;

        var tr = document.createElement("tr");
        var tdN = document.createElement("td");
        tdN.textContent = m.displayName;
        var sub = document.createElement("div");
        sub.className = "t3ub-mono";
        sub.textContent = m.routeId;
        tdN.appendChild(sub);

        var tdT = document.createElement("td");
        var tag = document.createElement("span");
        tag.className = "t3ub-tag";
        tag.textContent = (m.classification && m.classification.baseTier) || "borderline";
        tdT.appendChild(tag);

        var tdC = document.createElement("td");
        tdC.className = "num t3ub-mono";
        tdC.textContent = Math.round((m.contextWindow || 0) / 1000) + "k";

        var tdE = document.createElement("td");
        tdE.className = "num";
        tdE.appendChild(makeSwitch(!!m.selected, m.displayName, !online, function (v) {
          mutate("/api/models/selection", { routeId: m.routeId, selected: v });
        }, false));

        var tdD = document.createElement("td");
        tdD.className = "num";
        var isDef = cfg.defaultModel === m.routeId || (!cfg.defaultModel && models[0] && models[0].routeId === m.routeId);
        if (isDef) {
          var sp = document.createElement("span");
          sp.className = "t3ub-mono";
          sp.textContent = L.defaultTag;
          tdD.appendChild(sp);
        } else {
          var db = document.createElement("button");
          db.type = "button";
          db.className = "t3ub-btn";
          db.disabled = !online;
          db.textContent = L.setDefault;
          db.addEventListener("click", function () {
            mutate("/api/models/selection", { routeId: m.routeId, selected: true, setDefault: true });
          });
          tdD.appendChild(db);
        }

        tr.appendChild(tdN);
        tr.appendChild(tdT);
        tr.appendChild(tdC);
        tr.appendChild(tdE);
        tr.appendChild(tdD);
        tbody.appendChild(tr);
      });
    }
    searchIn.addEventListener("input", function () {
      modelFilterQuery = searchIn.value;
      populateRows();
    });
    populateRows();

    tbl.appendChild(tbody);
    tblWrap.appendChild(tbl);
    mCard.appendChild(tblWrap);
    wrap.appendChild(mCard);
    return wrap;
  }

  function scheduleRefresh(delay) {
    if (refreshTimer) clearTimeout(refreshTimer);
    refreshTimer = setTimeout(function () {
      refreshTimer = null;
      if (document.hidden) {
        scheduleRefresh(REFRESH_HIDDEN_MS);
        return;
      }
      Promise.resolve(refresh()).catch(function () {}).then(function () {
        scheduleRefresh();
      });
    }, typeof delay === "number" ? delay : (document.hidden ? REFRESH_HIDDEN_MS : REFRESH_VISIBLE_MS));
  }

  function openModelModal() {
    renderDialog();
    if (!dialog.open) {
      try { dialog.showModal(); } catch (_) { dialog.setAttribute("open", ""); }
    }
    if (!state || Date.now() - lastRefreshAt > 30000) refresh();
    schedule();
  }

  function closeModelModal() {
    if (dialog.open) {
      try { dialog.close(); } catch (_) {}
    }
    dialog.removeAttribute("open");
    schedule();
  }

  function renderDialog() {
    var head = document.createElement("div");
    head.className = "t3ub-dhead";
    var titles = document.createElement("div");
    var h2 = document.createElement("h2");
    h2.className = "t3ub-dtitle";
    h2.textContent = L.modalTitle;
    var sub = document.createElement("p");
    sub.className = "t3ub-dsub";
    sub.textContent = L.modalSub;
    titles.appendChild(h2);
    titles.appendChild(sub);

    var closeB = document.createElement("button");
    closeB.type = "button";
    closeB.className = "t3ub-icon-btn";
    closeB.title = L.closeLabel;
    closeB.setAttribute("aria-label", L.closeLabel);
    closeB.innerHTML = ICON_CLOSE;
    closeB.addEventListener("click", closeModelModal);

    head.appendChild(titles);
    head.appendChild(closeB);

    var body = document.createElement("div");
    body.className = "t3ub-dbody";
    body.appendChild(buildModelsAndPolicyBody());
    dialog.replaceChildren(head, body);
  }

  function renderStandaloneEmbed() {
    var h1 = document.createElement("h1");
    h1.style.cssText = "font-size:18px;font-weight:600;margin:0 0 4px;";
    h1.textContent = L.pluginsPageTitle;
    var p = document.createElement("p");
    p.style.cssText = "font-size:12px;color:var(--ub-fg2);margin:0 0 16px;";
    p.textContent = L.pluginsPageSub;
    embedInner.replaceChildren(h1, p, buildModelsAndPolicyBody());
  }

  // Coexist seamlessly with t3code-subagent-roster's #t3sr Plugins tab card when present!
  function syncSharedRosterPluginCard() {
    var rosterCard = document.querySelector("#t3sr .t3sr-embed:not([hidden]) .t3sr-plugin-card");
    if (!rosterCard) return;

    var existing = rosterCard.querySelector("[data-t3-unbound-row='1']");
    if (existing) existing.remove();

    var enabled = state ? !!state.t3Enabled : true;
    var row = document.createElement("div");
    row.className = "t3sr-plugin-row";
    row.setAttribute("data-t3-unbound-row", "1");

    var copy = document.createElement("div");
    var nm = document.createElement("div");
    nm.className = "t3sr-plugin-name";
    nm.textContent = L.cardTitle;
    var ds = document.createElement("div");
    ds.className = "t3sr-plugin-desc";
    ds.textContent = L.cardDesc;
    copy.appendChild(nm);
    copy.appendChild(ds);

    var ctl = document.createElement("div");
    ctl.className = "t3ub-inline-ctl";
    var cfgBtn = document.createElement("button");
    cfgBtn.type = "button";
    cfgBtn.className = "t3ub-ext-btn";
    cfgBtn.textContent = L.configureBtn;
    cfgBtn.addEventListener("click", function () {
      openModelModal();
    });
    ctl.appendChild(cfgBtn);
    ctl.appendChild(makeSwitch(enabled, L.cardTitle, !online, function (v) {
      mutate("/api/plugin/toggle", { enabled: v });
    }, true));

    row.appendChild(copy);
    row.appendChild(ctl);
    rosterCard.appendChild(row);
  }

  // Filter T3 Code's live Model Picker immediately based on user's Unbound On/Off & per-model selection
  function filterModelPicker() {
    if (!state || !state.models) return;
    var enabled = state.t3Enabled !== false;

    document.querySelectorAll("[data-model-picker-provider='acpRegistry_unbound']").forEach(function (tabEl) {
      if (!enabled) tabEl.setAttribute("data-t3ub-hidden", "1");
      else tabEl.removeAttribute("data-t3ub-hidden");
    });

    var deselectedNames = {};
    state.models.forEach(function (m) {
      if (!m.selected) {
        deselectedNames[(m.routeId || "").toLowerCase()] = true;
        deselectedNames[(m.displayName || "").toLowerCase()] = true;
        deselectedNames[(m.modelId || "").toLowerCase()] = true;
      }
    });

    var activeSel = "[aria-pressed='true'],[aria-selected='true'],[data-state='active'],[data-active='true']";
    document.querySelectorAll("[data-model-picker-content]").forEach(function (picker) {
      var provTabs = Array.prototype.slice.call(picker.querySelectorAll("[data-model-picker-sidebar] [data-model-picker-provider]"));
      var active = provTabs.find(function (t) { return t.matches(activeSel) || t.querySelector(activeSel); });
      var prov = active ? active.getAttribute("data-model-picker-provider") : "";
      var isUnbound = prov === "acpRegistry_unbound";

      picker.querySelectorAll("[role='option']").forEach(function (opt) {
        if (!isUnbound) {
          if (opt.hasAttribute("data-t3ub-hidden")) opt.removeAttribute("data-t3ub-hidden");
          return;
        }
        var texts = [opt.textContent, opt.getAttribute("aria-label")];
        opt.querySelectorAll("span,div").forEach(function (n) { texts.push(n.textContent); });
        var shouldHide = texts.some(function (tx) {
          var norm = (tx || "").trim().toLowerCase();
          return norm && deselectedNames[norm];
        });
        if (shouldHide) opt.setAttribute("data-t3ub-hidden", "1");
        else opt.removeAttribute("data-t3ub-hidden");
      });
    });
  }

  function findSettingsModal() {
    var list = document.querySelectorAll("[data-slot='dialog-popup'][data-app-modal]");
    for (var i = 0; i < list.length; i++) {
      if (visible(list[i]) && !list[i].hasAttribute("data-ending-style")) return list[i];
    }
    return null;
  }

  function findUnboundCardInSettings(settingsScroll) {
    if (!settingsScroll) return null;
    // Do not display over the Plugins overlay
    var rosterEmbed = document.querySelector("#t3sr .t3sr-embed:not([hidden])");
    if (rosterEmbed || standaloneTabActive) return null;

    var nodes = settingsScroll.querySelectorAll("h2, h3, h4, div, span");
    for (var i = 0; i < nodes.length; i++) {
      var el = nodes[i];
      if (el.children.length === 0 && (el.textContent || "").trim() === "Unbound" && visible(el)) {
        var boxEl = el.closest("section, article, [data-slot='card'], li") || el.parentElement;
        if (boxEl && visible(boxEl)) return boxEl;
      }
    }
    return null;
  }

  function sync() {
    if (document.hidden) return;
    if (root.inert) root.inert = false;
    if (root.hasAttribute("inert")) root.removeAttribute("inert");
    if (root.getAttribute("aria-hidden") === "true") root.removeAttribute("aria-hidden");

    var html = document.documentElement;
    var theme = html.dataset.theme || (html.classList.contains("dark") ? "dark" : (html.classList.contains("light") ? "light" : ""));
    var isDark = (theme || getComputedStyle(html).colorScheme) === "dark" ||
      (!theme && matchMedia("(prefers-color-scheme: dark)").matches);
    root.classList.toggle("dark", isDark);

    filterModelPicker();
    syncSharedRosterPluginCard();

    var v = window.visualViewport;
    var vx = (v && v.offsetLeft) || 0;
    var vy = (v && v.offsetTop) || 0;
    var vw = (v && v.width) || window.innerWidth;
    var vh = (v && v.height) || window.innerHeight;

    if (dialog.open) {
      var dw = Math.min(740, vw - 24);
      var dh = Math.min(680, vh - 28);
      Object.assign(dialog.style, {
        width: px(dw),
        height: px(dh),
        left: px(vx + (vw - dw) / 2),
        top: px(vy + (vh - dh) / 2)
      });
    }

    var settingsModal = findSettingsModal();
    var settingsScroll = settingsModal ? settingsModal.querySelector("[data-settings-page-scroll]") : null;
    var hasRosterPluginNav = !!document.querySelector("#t3sr .t3sr-nav-btn");

    // 1. Standalone Plugins tab button ONLY when t3code-subagent-roster is not already providing it
    if (settingsModal && settingsScroll && !hasRosterPluginNav && !dialog.open) {
      var nav = settingsModal.querySelector("nav[role='navigation']");
      var items = nav ? Array.prototype.slice.call(nav.querySelectorAll("[data-settings-section]")).filter(visible) : [];
      var lastItem = items.length ? items[items.length - 1] : null;
      if (nav) {
        var nr = nav.getBoundingClientRect();
        if (nr.width >= 36 && nr.height >= 80) {
          var h = lastItem ? Math.max(30, Math.round(lastItem.getBoundingClientRect().height)) : 32;
          var ir = lastItem ? lastItem.getBoundingClientRect() : null;
          var natTop = ir ? ir.bottom + 4 : nr.bottom - h - 10;
          var fits = !!ir && natTop >= nr.top + 4 && natTop + h <= nr.bottom - 6;
          var top = fits ? natTop : Math.max(nr.top + 8, nr.bottom - h - 10);
          var left = ir ? ir.left : nr.left + 8;
          var width = ir ? ir.width : Math.max(32, nr.width - 16);
          var lbl = navBtn.querySelector(".t3ub-nav-lbl");
          if (lbl) lbl.hidden = width < 80;
          navBtn.hidden = false;
          Object.assign(navBtn.style, { left: px(left), top: px(top), width: px(width), height: px(h) });
          if (standaloneTabActive) navBtn.setAttribute("aria-current", "page");
          else navBtn.removeAttribute("aria-current");
        } else {
          navBtn.hidden = true;
        }
      } else {
        navBtn.hidden = true;
      }

      embed.hidden = !standaloneTabActive;
      if (standaloneTabActive) {
        var sr = settingsScroll.getBoundingClientRect();
        Object.assign(embed.style, { left: px(sr.left), top: px(sr.top), width: px(sr.width), height: px(sr.height) });
      }
    } else {
      standaloneTabActive = false;
      navBtn.hidden = true;
      embed.hidden = true;
    }

    // 2. Agents / Providers / Models tab: anchor "Select Available Models (N/M)" button right onto the Unbound provider card!
    var ubCard = (!dialog.open && settingsScroll) ? findUnboundCardInSettings(settingsScroll) : null;
    if (ubCard) {
      var cr = ubCard.getBoundingClientRect();
      var srRect = settingsScroll.getBoundingClientRect();
      var models = (state && state.models) || [];
      var selCount = models.filter(function (m) { return !!m.selected; }).length;
      agentsChip.textContent = L.agentsBtnPrefix + (models.length ? " (" + selCount + "/" + models.length + ")" : "");
      var chipTop = cr.top + 10;
      var chipVisible = chipTop >= srRect.top + 4 && chipTop + 28 <= srRect.bottom - 4;
      agentsChip.hidden = !chipVisible;
      if (chipVisible) {
        var chipW = Math.max(130, agentsChip.offsetWidth || 152);
        var chipLeft = Math.max(srRect.left + 12, cr.right - chipW - 110);
        Object.assign(agentsChip.style, {
          left: px(chipLeft),
          top: px(chipTop)
        });
      }
    } else {
      agentsChip.hidden = true;
    }
  }

  function schedule() {
    if (document.hidden || queued || queuedTimer) return;
    var wait = Math.max(0, SYNC_MIN_INTERVAL_MS - (Date.now() - lastSyncAt));
    if (wait === 0) {
      queued = true;
      requestAnimationFrame(function () {
        queued = false;
        if (document.hidden) return;
        lastSyncAt = Date.now();
        sync();
      });
      return;
    }
    queuedTimer = setTimeout(function () {
      queuedTimer = null;
      schedule();
    }, wait);
  }

  navBtn.addEventListener("click", function (e) {
    e.preventDefault();
    e.stopPropagation();
    standaloneTabActive = true;
    renderStandaloneEmbed();
    if (!state) refresh();
    schedule();
  });

  agentsChip.addEventListener("click", function (e) {
    e.preventDefault();
    e.stopPropagation();
    openModelModal();
  });

  dialog.addEventListener("cancel", function (e) {
    e.preventDefault();
    closeModelModal();
  });
  dialog.addEventListener("click", function (e) {
    if (e.target !== dialog) return;
    var r = dialog.getBoundingClientRect();
    if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) {
      closeModelModal();
    }
  });

  function boot() {
    document.head.appendChild(styleEl);
    document.body.appendChild(root);

    new MutationObserver(function (records) {
      if (records.some(function (m) { return !root.contains(m.target); })) schedule();
    }).observe(document.documentElement, {
      subtree: true,
      childList: true,
      attributes: true,
      attributeFilter: ["aria-selected", "aria-pressed", "aria-hidden", "inert", "data-state", "data-active", "class", "hidden", "data-theme", "data-model-picker-provider", "data-app-modal", "data-settings-page-scroll", "data-ending-style"]
    });

    document.addEventListener("pointerdown", function (e) {
      if (standaloneTabActive && e.target instanceof Element && e.target.closest("nav[role='navigation']") && !navBtn.contains(e.target)) {
        standaloneTabActive = false;
        embed.hidden = true;
        navBtn.removeAttribute("aria-current");
      }
    }, true);

    document.addEventListener("keydown", function (e) {
      if (e.key === "Escape") {
        if (dialog.open) { e.preventDefault(); closeModelModal(); }
        else if (standaloneTabActive) { standaloneTabActive = false; embed.hidden = true; schedule(); }
      }
    }, true);

    [window, window.visualViewport].filter(Boolean).forEach(function (t) {
      t.addEventListener("resize", schedule, { passive: true });
      t.addEventListener("scroll", schedule, { capture: true, passive: true });
    });
    window.addEventListener("popstate", schedule);

    refresh();
    schedule();
    scheduleRefresh();
    document.addEventListener("visibilitychange", function () {
      if (!document.hidden) {
        if (Date.now() - lastRefreshAt > 60000) refresh();
        schedule();
        scheduleRefresh();
      } else {
        scheduleRefresh(REFRESH_HIDDEN_MS);
      }
    });
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", boot, { once: true });
  } else {
    boot();
  }
})();
