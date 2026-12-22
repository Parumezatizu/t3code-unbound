(function () {
  "use strict";

  const I18N = {
    ja: {
      subtitle: "Frontier Minimal ACP Harness",
      primaryNavAria: "主要セクション",
      langTitle: "言語を切替 (日本語 / English)",
      themeTitle: "テーマ切替 (Dark / Light)",
      navOverview: "概要・モデル選択",
      navAgents: "AGENTS.md 検証・蒸留",
      navBoundary: "境界ガード・監査",
      navSessions: "作業メモリ履歴",
      kpiFrontierModels: "有効モデル数",
      kpiT3Integration: "T3 Code 連携状態",
      kpiSandbox: "プロセス隔離 (bwrap)",
      kpiQuotaMode: "Quota Plugin 連携",
      modelsHeading: "Unbound 利用モデル選択",
      modelsCaption: "ホスト認証を自動再利用（T3 Code 設定タブと同期）",
      colModel: "モデル",
      colSource: "認証ソース",
      colTier: "階層",
      colCtx: "コンテキスト",
      colEnabled: "利用",
      colAction: "既定",
      quotaHeading: "サブスク利用枠テレメトリ",
      settingsHeading: "プラグイン・ハーネス設定",
      btnSyncT3: "T3 Code に再同期",
      optPluginEnabled: "T3 Code で Unbound ハーネスを有効化",
      optPluginEnabledDesc: "T3 Code 設定の Plugins タブと連動してオン・オフを切替",
      optTrustAcp: "ACP ワークスペースの AGENTS.md を自動読込",
      optTrustAcpDesc: "CLAUDE.md / SKILL.md は自動隔離し、AGENTS.md のみ注入",
      optBwrap: "境界内コマンドに bubblewrap 隔離を適用",
      optBwrapDesc: "ワークツリー外への書込と認証情報ディレクトリを遮断",
      optGatePush: "git push を T3 Code 承認カードで保護",
      optGatePushDesc: "リモートへの反映前にクライアントで確認",
      optQuota: "t3code-quota-plugin 自動連携",
      optQuotaDesc: "未導入環境ではエラーなしで単独動作モードへ自動切替",
      apiKeyLabel: "追加 API キー登録 (~/.unbound/auth.json · 0600)",
      apiKeyInputAria: "APIキー入力",
      btnSaveKey: "保存",
      agentsEditorHeading: "AGENTS.md 蒸留・エディタ",
      agentsBudgetHint: "推奨予算: 250 語以下",
      repoPathAria: "リポジトリパス",
      agentsEditorAria: "AGENTS.md 編集エリア",
      btnDistill: "レガシー指示書から蒸留",
      btnWriteAgents: "AGENTS.md を保存",
      btnLint: "A1-A5 / SkillLens 検証を実行",
      lintReportHeading: "SkillLens 密度スコア・検証結果",
      lblUtilityScore: "有用性密度スコア",
      lblWordCount: "語数 / 250",
      lblEnvTraps: "環境事実 / 罠 / 境界",
      lblViolations: "検出ルール (AGT001–AGT006)",
      lblQuarantined: "隔離済みレガシー指示ファイル (モデル非注入)",
      simHeading: "境界 AST・Taint シミュレータ",
      simCaption: "コマンド実行前の ALLOW / ASK / DENY 判定を検証",
      presetAllow: "境界内＋履歴圧縮 (ALLOW)",
      presetAsk: "境界外への書込 (ASK)",
      presetDenyExfil: "認証情報の外部送信 (DENY)",
      presetDenyDaemon: "ホストサービス停止 (DENY)",
      simWorktreeAria: "対象ワークツリー",
      simCommandAria: "検証コマンド",
      lblPlanMode: "Plan モード",
      btnEval: "境界判定を実行",
      auditHeading: "境界ガード監査ログ",
      colTime: "時刻",
      colDecision: "判定",
      colCommand: "コマンド",
      colExit: "終了コード",
      sessionsHeading: "セッション一覧",
      colSession: "セッション",
      colModelShort: "モデル",
      colCtxUsed: "コンテキスト",
      colSelfEdits: "自己圧縮",
      transcriptHeading: "transcript.json 作業メモリ内訳",
      colRole: "役割",
      colChars: "文字数",
      colPreview: "内容プレビュー",
      registered: "有効",
      disabledState: "無効 (OFF)",
      standaloneMode: "単独動作",
      zeroErrorsOpt: "エラー 0（任意連携）",
      providersActiveSuffix: " プロバイダ有効",
      bwrapOff: "無効",
      bwrapFallback: "環境変数隔離",
      remPctPrefix: "残り ",
      tierFrontier: "フロンティア",
      tierBorderline: "準フロンティア",
      tierLower: "下位モデル",
      passLabel: "適合",
      cageDetectedLabel: "過剰制約を検出",
      wordsUnit: " 語",
      itemsUnit: " 件 · ",
      errNeedRepoPath: "ワークスペースのディレクトリパスを入力してください。",
      distilledSourceReason: "蒸留元レガシーファイル",
      savedPrefix: "保存完了: ",
      distilledSummary: "蒸留完了: ",
      droppedLinesSuffix: " 行の手順制約を除外",
      offlineLabel: "オフライン",
      standaloneTitle: "単独動作モード（t3code-quota-plugin 未検出）",
      standaloneDesc: "エラーなしで動作中です。コンテキスト・キャッシュ・コスト計器は通常通り注入され、t3code-quota-plugin を導入すると 5時間 / 週次サブスク残量も自動連動します。",
      defaultTag: "既定",
      setDefault: "既定にする",
      noViolations: "違反なし — FreeHand A1-A5 および SkillLens 基準を満たしています。",
      noQuarantined: "隔離対象のレガシーファイルはありません。",
      paused: "一時停止中",
      pauseTitle: "自動更新を一時停止",
      resumeTitle: "自動更新を再開",
      savedKey: "API キーを更新しました。"
    },
    en: {
      subtitle: "Frontier Minimal ACP Harness",
      primaryNavAria: "Primary sections",
      langTitle: "Switch language (JA / EN)",
      themeTitle: "Switch theme (Dark / Light)",
      navOverview: "Overview & Models",
      navAgents: "AGENTS.md Lint & Distill",
      navBoundary: "Boundary Guard & Audit",
      navSessions: "Working Memory",
      kpiFrontierModels: "Enabled Models",
      kpiT3Integration: "T3 Code Status",
      kpiSandbox: "Process Isolation (bwrap)",
      kpiQuotaMode: "Quota Plugin Link",
      modelsHeading: "Unbound Model Selection",
      modelsCaption: "Reuses host credentials automatically (synced with T3 Code Settings)",
      colModel: "Model",
      colSource: "Auth Source",
      colTier: "Tier",
      colCtx: "Context",
      colEnabled: "Enable",
      colAction: "Default",
      quotaHeading: "Subscription Quota Telemetry",
      settingsHeading: "Plugin & Harness Configuration",
      btnSyncT3: "Sync to T3 Code",
      optPluginEnabled: "Enable Unbound Harness in T3 Code",
      optPluginEnabledDesc: "Synced with the Plugins tab switch inside T3 Code Settings",
      optTrustAcp: "Auto-load AGENTS.md in T3 Code ACP workspaces",
      optTrustAcpDesc: "Quarantines legacy CLAUDE.md / SKILL.md; injects AGENTS.md only",
      optBwrap: "Isolate in-boundary commands with bubblewrap",
      optBwrapDesc: "Masks credential vaults and blocks outside-worktree writes",
      optGatePush: "Gate git push via T3 Code approval card",
      optGatePushDesc: "Prompts in client before mutating remote refs",
      optQuota: "Auto-link t3code-quota-plugin when active",
      optQuotaDesc: "Falls back to standalone mode with zero errors when absent",
      apiKeyLabel: "Add API Key (~/.unbound/auth.json · 0600)",
      apiKeyInputAria: "API key value",
      btnSaveKey: "Save",
      agentsEditorHeading: "AGENTS.md Distiller & Editor",
      agentsBudgetHint: "Recommended budget: <= 250 words",
      repoPathAria: "Repository path",
      agentsEditorAria: "AGENTS.md markdown editor",
      btnDistill: "Distill Legacy Files",
      btnWriteAgents: "Write AGENTS.md",
      btnLint: "Run A1-A5 / SkillLens Lint",
      lintReportHeading: "SkillLens Utility Density & Diagnostics",
      lblUtilityScore: "Utility Score",
      lblWordCount: "Words / 250",
      lblEnvTraps: "Env / Traps / Boundaries",
      lblViolations: "Rule Findings (AGT001–AGT006)",
      lblQuarantined: "Quarantined Legacy Files (Excluded from Context)",
      simHeading: "Boundary AST & Taint Simulator",
      simCaption: "Verify ALLOW / ASK / DENY classification before execution",
      presetAllow: "In-Boundary + Transcript (ALLOW)",
      presetAsk: "Outside Write (ASK)",
      presetDenyExfil: "Credential Exfil (DENY)",
      presetDenyDaemon: "Host Daemon Kill (DENY)",
      simWorktreeAria: "Target worktree root",
      simCommandAria: "Shell command to evaluate",
      lblPlanMode: "Plan Mode",
      btnEval: "Evaluate Command",
      auditHeading: "Boundary Audit Log",
      colTime: "Time",
      colDecision: "Decision",
      colCommand: "Command",
      colExit: "Exit",
      sessionsHeading: "Sessions",
      colSession: "Session",
      colModelShort: "Model",
      colCtxUsed: "Context",
      colSelfEdits: "Self-Edits",
      transcriptHeading: "transcript.json Working Memory",
      colRole: "Role",
      colChars: "Chars",
      colPreview: "Preview",
      registered: "Enabled",
      disabledState: "Disabled (OFF)",
      standaloneMode: "standalone",
      zeroErrorsOpt: "0 errors (optional)",
      providersActiveSuffix: " provider(s) active",
      bwrapOff: "off",
      bwrapFallback: "env-scrub",
      remPctPrefix: "",
      tierFrontier: "frontier",
      tierBorderline: "flagship",
      tierLower: "lower",
      passLabel: "PASS",
      cageDetectedLabel: "CAGE DETECTED",
      wordsUnit: " words",
      itemsUnit: " items · ",
      errNeedRepoPath: "Enter a workspace directory path first.",
      distilledSourceReason: "Distilled legacy source",
      savedPrefix: "Saved ",
      distilledSummary: "Distilled ",
      droppedLinesSuffix: " procedural lines dropped",
      offlineLabel: "offline",
      standaloneTitle: "Standalone Mode (t3code-quota-plugin not detected)",
      standaloneDesc: "Operating cleanly with zero errors. Context, cache, and cost meters remain active; install t3code-quota-plugin at any time to add 5-hour / Weekly subscription telemetry.",
      defaultTag: "Default",
      setDefault: "Set Default",
      noViolations: "0 violations — satisfies FreeHand A1-A5 and SkillLens utility criteria.",
      noQuarantined: "No quarantined legacy files in target workspace.",
      paused: "Paused",
      pauseTitle: "Pause auto-polling",
      resumeTitle: "Resume auto-polling",
      savedKey: "API key updated."
    }
  };

  let state = {
    lang: localStorage.getItem("unbound_lang") || ((navigator.language || "").startsWith("ja") ? "ja" : "en"),
    theme: localStorage.getItem("unbound_theme") || "dark",
    paused: false,
    overview: null,
    lastLintReport: null,
    lastQuarantined: [],
    lastSessionDetail: null,
    selectedSessionId: ""
  };

  function t(key) {
    return (I18N[state.lang] && I18N[state.lang][key]) !== undefined
      ? I18N[state.lang][key]
      : (I18N.en[key] || key);
  }

  function applyThemeAndLang() {
    document.documentElement.setAttribute("data-theme", state.theme);
    document.documentElement.setAttribute("lang", state.lang);
    document.querySelectorAll("[data-i18n]").forEach(function (el) {
      const k = el.getAttribute("data-i18n");
      if (k) el.textContent = t(k);
    });
    document.querySelectorAll("[data-i18n-aria]").forEach(function (el) {
      const k = el.getAttribute("data-i18n-aria");
      if (k) el.setAttribute("aria-label", t(k));
    });
    const nav = document.getElementById("primaryNav");
    if (nav) nav.setAttribute("aria-label", t("primaryNavAria"));

    const langBtn = document.getElementById("btnLang");
    if (langBtn) {
      langBtn.setAttribute("title", t("langTitle"));
      langBtn.setAttribute("aria-label", t("langTitle"));
    }
    const themeBtn = document.getElementById("btnTheme");
    if (themeBtn) {
      themeBtn.setAttribute("title", t("themeTitle"));
      themeBtn.setAttribute("aria-label", t("themeTitle"));
    }
    const pauseBtn = document.getElementById("btnPausePoll");
    const pausePath = document.getElementById("iconPausePath");
    if (pauseBtn) {
      const lbl = state.paused ? t("resumeTitle") : t("pauseTitle");
      pauseBtn.setAttribute("title", lbl);
      pauseBtn.setAttribute("aria-label", lbl);
    }
    if (pausePath) {
      pausePath.setAttribute("d", state.paused ? "M5.5 3.5L12.5 8L5.5 12.5Z" : "M6 3.5V12.5M10 3.5V12.5");
    }

    if (state.overview) renderOverview(state.overview);
    if (state.lastLintReport) renderLintReport(state.lastLintReport, state.lastQuarantined);
    if (state.lastSessionDetail) renderSessionDetail(state.lastSessionDetail);
  }

  async function apiJSON(path, opts) {
    const init = Object.assign({}, opts || {});
    init.headers = Object.assign({
      "Content-Type": "application/json",
      "X-Unbound-Request": "1"
    }, (opts && opts.headers) || {});
    const res = await fetch(path, init);
    const data = await res.json();
    if (!res.ok) {
      throw new Error(data.error || ("HTTP " + res.status));
    }
    return data;
  }

  async function loadOverview() {
    if (state.paused) return;
    try {
      const data = await apiJSON("/api/overview");
      state.overview = data;
      renderOverview(data);
    } catch (_) {
      const meta = document.getElementById("pollStateText");
      if (meta) meta.textContent = t("offlineLabel");
    }
  }

  function formatTimeShort(ts) {
    if (!ts) return "—";
    const d = new Date(ts);
    if (isNaN(d.getTime())) return "—";
    return d.toLocaleTimeString([], { hour12: false, hour: "2-digit", minute: "2-digit", second: "2-digit" });
  }

  function formatTierLabel(baseTier) {
    if (baseTier === "frontier") return t("tierFrontier");
    if (baseTier === "lower") return t("tierLower");
    return t("tierBorderline");
  }

  function renderOverview(data) {
    const pollEl = document.getElementById("pollStateText");
    if (pollEl) {
      pollEl.textContent = state.paused ? t("paused") : formatTimeShort(data.fetchedAt);
    }

    const models = data.models || [];
    const providers = data.providers || [];
    const cfg = data.config || {};
    const selectedCount = models.filter(function (m) { return Boolean(m.selected); }).length;
    const activeProvs = providers.filter(function (p) { return p.configured; }).length;

    document.getElementById("kpiModelCount").textContent = selectedCount + " / " + models.length;
    document.getElementById("kpiProviderSub").textContent = activeProvs + t("providersActiveSuffix");

    const t3El = document.getElementById("kpiT3Status");
    t3El.textContent = data.t3Registered ? t("registered") : t("disabledState");
    t3El.className = data.t3Registered ? "kpi-value" : "kpi-value text-warn";

    const pluginBtn = document.getElementById("btnPluginToggle");
    if (pluginBtn) {
      pluginBtn.setAttribute("aria-checked", data.t3Registered ? "true" : "false");
    }

    document.getElementById("kpiBwrapStatus").textContent = data.bwrapAvailable
      ? (cfg.useBwrapSandbox ? "bwrap" : t("bwrapOff"))
      : t("bwrapFallback");
    document.getElementById("kpiBwrapSub").textContent = data.bwrapPath || "—";

    const q = data.quota || {};
    document.getElementById("kpiQuotaStatus").textContent = q.available ? q.mode : t("standaloneMode");
    document.getElementById("kpiQuotaSub").textContent = q.available
      ? Object.keys(q.providers || {}).join(", ")
      : t("zeroErrorsOpt");

    const provSource = {};
    providers.forEach(function (p) { provSource[p.id] = p.source; });

    const tbody = document.getElementById("modelsTableBody");
    tbody.innerHTML = "";
    if (models.length === 0) {
      tbody.innerHTML = '<tr><td colspan="6" class="empty-cell">—</td></tr>';
    } else {
      models.forEach(function (m) {
        const tr = document.createElement("tr");
        const baseTier = (m.classification && m.classification.baseTier) || "borderline";

        const tdName = document.createElement("td");
        tdName.textContent = m.displayName;
        const sub = document.createElement("div");
        sub.className = "muted-note mono";
        sub.textContent = m.routeId;
        tdName.appendChild(sub);

        const tdSrc = document.createElement("td");
        tdSrc.className = "mono";
        tdSrc.textContent = provSource[m.provider] || "—";

        const tdTier = document.createElement("td");
        const tag = document.createElement("span");
        tag.className = baseTier === "frontier"
          ? "tier-tag"
          : (baseTier === "lower" ? "tier-tag is-warn" : "tier-tag is-muted");
        tag.textContent = formatTierLabel(baseTier);
        tdTier.appendChild(tag);

        const tdCtx = document.createElement("td");
        tdCtx.className = "num mono";
        tdCtx.textContent = Math.round((m.contextWindow || 0) / 1000) + "k";

        const tdSel = document.createElement("td");
        tdSel.className = "num";
        const sw = document.createElement("button");
        sw.type = "button";
        sw.className = "toggle-btn";
        sw.setAttribute("role", "switch");
        sw.setAttribute("aria-label", m.displayName);
        sw.setAttribute("aria-checked", m.selected ? "true" : "false");
        const knob = document.createElement("span");
        knob.className = "toggle-knob";
        sw.appendChild(knob);
        sw.addEventListener("click", async function () {
          const next = sw.getAttribute("aria-checked") !== "true";
          const res = await apiJSON("/api/models/selection", {
            method: "POST",
            body: JSON.stringify({ routeId: m.routeId, selected: next })
          });
          if (res.overview) {
            state.overview = res.overview;
            renderOverview(res.overview);
          }
        });
        tdSel.appendChild(sw);

        const tdAct = document.createElement("td");
        tdAct.className = "num";
        const isDef = cfg.defaultModel === m.routeId || (!cfg.defaultModel && models[0].routeId === m.routeId);
        if (isDef) {
          const sp = document.createElement("span");
          sp.className = "panel-caption mono";
          sp.textContent = t("defaultTag");
          tdAct.appendChild(sp);
        } else {
          const btn = document.createElement("button");
          btn.type = "button";
          btn.className = "btn-secondary";
          btn.textContent = t("setDefault");
          btn.addEventListener("click", async function () {
            const res = await apiJSON("/api/models/selection", {
              method: "POST",
              body: JSON.stringify({ routeId: m.routeId, selected: true, setDefault: true })
            });
            if (res.overview) {
              state.overview = res.overview;
              renderOverview(res.overview);
            }
          });
          tdAct.appendChild(btn);
        }

        tr.appendChild(tdName);
        tr.appendChild(tdSrc);
        tr.appendChild(tdTier);
        tr.appendChild(tdCtx);
        tr.appendChild(tdSel);
        tr.appendChild(tdAct);
        tbody.appendChild(tr);
      });
    }

    renderQuotaPanel(q);
    renderToggles(cfg);
    renderAuditTable(data.audit || []);
    renderSessionsTable(data.sessions || []);
  }

  function renderQuotaPanel(q) {
    const tag = document.getElementById("quotaModeTag");
    const box = document.getElementById("quotaContainer");
    tag.textContent = q.available ? q.mode : t("standaloneMode");
    box.innerHTML = "";

    if (!q.available || !q.providers) {
      const title = document.createElement("div");
      title.className = "setting-label";
      title.textContent = t("standaloneTitle");

      const desc = document.createElement("p");
      desc.className = "muted-note";
      desc.style.marginTop = "4px";
      desc.textContent = t("standaloneDesc") + " ";

      const link = document.createElement("a");
      link.className = "ext-link";
      link.href = "https://github.com/Parumezatizu/t3code-quota-plugin";
      link.target = "_blank";
      link.rel = "noopener noreferrer";
      link.textContent = "Parumezatizu/t3code-quota-plugin";
      desc.appendChild(link);

      const preview = document.createElement("div");
      preview.className = "meter-preview mono";
      preview.textContent = "[meter | ctx 38.4k/272k (14%) | cache 91% | step 2 · 9s]";

      box.appendChild(title);
      box.appendChild(desc);
      box.appendChild(preview);
      return;
    }

    const wrap = document.createElement("div");
    wrap.className = "quota-group";
    let sample5h = "";
    let sample1w = "";

    Object.keys(q.providers).sort().forEach(function (provKey) {
      const pq = q.providers[provKey];
      (pq.windows || []).forEach(function (w) {
        const rem = typeof w.remainingPercent === "number" ? w.remainingPercent : Math.max(0, 100 - (w.usedPercent || 0));
        if (!sample5h && w.tier === "five_hour") sample5h = Math.round(rem) + "%";
        if (!sample1w && w.tier === "weekly") sample1w = Math.round(rem) + "%";

        const row = document.createElement("div");
        row.className = "quota-row";

        const top = document.createElement("div");
        top.className = "quota-row-top";

        const lbl = document.createElement("span");
        lbl.textContent = provKey + (w.card ? " · " + w.card : "") + " (" + (w.label || w.tier) + ")";

        const val = document.createElement("span");
        val.className = "mono num";
        val.textContent = state.lang === "ja"
          ? (t("remPctPrefix") + rem.toFixed(0) + "%")
          : (rem.toFixed(0) + "% rem");
        if (rem <= 10) val.classList.add("text-danger");
        else if (rem <= 25) val.classList.add("text-warn");

        top.appendChild(lbl);
        top.appendChild(val);

        const track = document.createElement("div");
        track.className = "quota-track";
        const fill = document.createElement("div");
        fill.className = "quota-fill";
        if (rem <= 10) fill.classList.add("is-danger");
        else if (rem <= 25) fill.classList.add("is-warn");
        fill.style.width = Math.max(0, Math.min(100, rem)) + "%";
        track.appendChild(fill);

        row.appendChild(top);
        row.appendChild(track);
        wrap.appendChild(row);
      });
    });

    const preview = document.createElement("div");
    preview.className = "meter-preview mono";
    const qSeg = "quota" + (sample5h ? " 5h:" + sample5h : "") + (sample1w ? " 1w:" + sample1w : "");
    preview.textContent = "[meter | ctx 38.4k/272k (14%) | cache 91% | step 2 · 9s | " + qSeg + "]";

    box.appendChild(wrap);
    box.appendChild(preview);
  }

  function renderToggles(cfg) {
    document.querySelectorAll(".toggle-btn[data-cfg]").forEach(function (btn) {
      const k = btn.getAttribute("data-cfg");
      const on = Boolean(cfg[k]);
      btn.setAttribute("aria-checked", on ? "true" : "false");
    });
  }

  async function updateConfig(patch) {
    const res = await apiJSON("/api/config", {
      method: "POST",
      body: JSON.stringify(patch)
    });
    if (state.overview && res.config) {
      state.overview.config = res.config;
    }
    await loadOverview();
  }

  function renderAuditTable(events) {
    const tbody = document.getElementById("auditTableBody");
    tbody.innerHTML = "";
    if (!events || events.length === 0) {
      tbody.innerHTML = '<tr><td colspan="4" class="empty-cell">—</td></tr>';
      return;
    }
    events.slice().reverse().forEach(function (ev) {
      const tr = document.createElement("tr");

      const tdTime = document.createElement("td");
      tdTime.className = "mono";
      tdTime.textContent = formatTimeShort(ev.timestamp);

      const tdDec = document.createElement("td");
      const tag = document.createElement("span");
      tag.className = ev.decision === "DENY"
        ? "tier-tag is-danger"
        : (ev.decision.indexOf("ASK") === 0 ? "tier-tag is-warn" : "tier-tag is-muted");
      tag.textContent = ev.decision;
      tdDec.appendChild(tag);

      const tdCmd = document.createElement("td");
      tdCmd.className = "mono";
      tdCmd.textContent = ev.command;

      const tdExit = document.createElement("td");
      tdExit.className = "num mono";
      tdExit.textContent = String(ev.exitCode);

      tr.appendChild(tdTime);
      tr.appendChild(tdDec);
      tr.appendChild(tdCmd);
      tr.appendChild(tdExit);
      tbody.appendChild(tr);
    });
  }

  function renderSessionsTable(sessions) {
    const tbody = document.getElementById("sessionsTableBody");
    tbody.innerHTML = "";
    if (!sessions || sessions.length === 0) {
      tbody.innerHTML = '<tr><td colspan="4" class="empty-cell">—</td></tr>';
      return;
    }
    sessions.forEach(function (s) {
      const isSel = state.selectedSessionId === s.id;
      const tr = document.createElement("tr");
      tr.className = "clickable-row" + (isSel ? " is-selected" : "");
      tr.tabIndex = 0;
      tr.setAttribute("aria-selected", isSel ? "true" : "false");

      const selectRow = function () {
        state.selectedSessionId = s.id;
        inspectSession(s.id);
        renderSessionsTable(sessions);
      };
      tr.addEventListener("click", selectRow);
      tr.addEventListener("keydown", function (e) {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          selectRow();
        }
      });

      const tdTitle = document.createElement("td");
      tdTitle.textContent = s.title || s.id;
      const sub = document.createElement("div");
      sub.className = "muted-note mono";
      sub.textContent = s.worktreeRoot || "—";
      tdTitle.appendChild(sub);

      const tdMod = document.createElement("td");
      tdMod.className = "mono";
      tdMod.textContent = s.modelRoute || "—";

      const tdCtx = document.createElement("td");
      tdCtx.className = "num mono";
      tdCtx.textContent = ((s.lastContextTokens || 0) / 1000).toFixed(1) + "k";

      const tdEd = document.createElement("td");
      tdEd.className = "num mono";
      tdEd.textContent = String(s.selfEditCount || 0);

      tr.appendChild(tdTitle);
      tr.appendChild(tdMod);
      tr.appendChild(tdCtx);
      tr.appendChild(tdEd);
      tbody.appendChild(tr);
    });
  }

  async function inspectSession(id) {
    try {
      const detail = await apiJSON("/api/sessions/" + encodeURIComponent(id));
      state.lastSessionDetail = detail;
      renderSessionDetail(detail);
    } catch (_) {}
  }

  function renderSessionDetail(detail) {
    document.getElementById("transcriptMetaCaption").textContent =
      detail.itemCount + t("itemsUnit") + ((detail.transcriptBytes || 0) / 1024).toFixed(1) + " KiB";
    const tbody = document.getElementById("transcriptTableBody");
    tbody.innerHTML = "";
    (detail.items || []).forEach(function (it) {
      const tr = document.createElement("tr");
      const tdIdx = document.createElement("td");
      tdIdx.className = "num mono";
      tdIdx.textContent = String(it.index);

      const tdRole = document.createElement("td");
      tdRole.className = "mono";
      tdRole.textContent = it.role + (it.toolName ? " (" + it.toolName + ")" : "");

      const tdChars = document.createElement("td");
      tdChars.className = "num mono";
      tdChars.textContent = String(it.charCount);

      const tdPrev = document.createElement("td");
      tdPrev.className = "mono";
      tdPrev.textContent = it.preview || "—";

      tr.appendChild(tdIdx);
      tr.appendChild(tdRole);
      tr.appendChild(tdChars);
      tr.appendChild(tdPrev);
      tbody.appendChild(tr);
    });
  }

  async function runLint() {
    const content = document.getElementById("agentsTextarea").value;
    const repoRoot = document.getElementById("agentsRepoPath").value.trim();
    try {
      const res = await apiJSON("/api/agents/lint", {
        method: "POST",
        body: JSON.stringify({ content: content, repoRoot: repoRoot })
      });
      if (!content && res.content) {
        document.getElementById("agentsTextarea").value = res.content;
      }
      state.lastLintReport = res.report;
      state.lastQuarantined = res.quarantined || [];
      renderLintReport(state.lastLintReport, state.lastQuarantined);
    } catch (err) {
      document.getElementById("agentsStatusNote").textContent = err.message;
    }
  }

  function renderLintReport(rep, quarantined) {
    if (!rep) return;
    document.getElementById("lintScore").textContent = rep.utilityScore + " / 100";
    const wordsEl = document.getElementById("lintWords");
    wordsEl.textContent = rep.wordCount + " / " + rep.recommendedBudget;
    wordsEl.className = rep.wordCount > 400
      ? "kpi-value num text-danger"
      : (rep.wordCount > rep.recommendedBudget ? "kpi-value num text-warn" : "kpi-value num");

    document.getElementById("lintSignals").textContent =
      rep.envFactCount + " / " + rep.failureTrapCount + " / " + rep.blacklistCount;

    const validLbl = document.getElementById("lintValidLabel");
    validLbl.textContent = rep.valid ? t("passLabel") : t("cageDetectedLabel");
    validLbl.className = rep.valid ? "panel-caption mono" : "panel-caption mono text-danger";

    const vBox = document.getElementById("lintViolationsList");
    if (!rep.violations || rep.violations.length === 0) {
      vBox.textContent = t("noViolations");
    } else {
      vBox.textContent = rep.violations.map(function (v) {
        return "[" + v.severity + " · " + v.ruleId + " L" + v.line + "] " + v.message +
          (v.excerpt ? "\n  > " + v.excerpt : "");
      }).join("\n\n");
    }

    const qBox = document.getElementById("quarantinedList");
    if (!quarantined || quarantined.length === 0) {
      qBox.textContent = t("noQuarantined");
    } else {
      qBox.textContent = quarantined.map(function (q) {
        return q.relPath + " (" + q.wordCount + t("wordsUnit") + ") — " + q.reason;
      }).join("\n");
    }
  }

  async function runDistill(writeToDisk) {
    const repoRoot = document.getElementById("agentsRepoPath").value.trim();
    const note = document.getElementById("agentsStatusNote");
    if (!repoRoot) {
      note.textContent = t("errNeedRepoPath");
      return;
    }
    try {
      const res = await apiJSON("/api/agents/distill", {
        method: "POST",
        body: JSON.stringify({ repoRoot: repoRoot, write: Boolean(writeToDisk) })
      });
      const d = res.distilled;
      document.getElementById("agentsTextarea").value = d.markdown;
      state.lastLintReport = d.lintReport;
      state.lastQuarantined = (d.sourceFiles || []).map(function (f) {
        return { relPath: f, wordCount: d.originalWords, reason: t("distilledSourceReason") };
      });
      renderLintReport(state.lastLintReport, state.lastQuarantined);
      note.textContent = res.wrotePath
        ? (t("savedPrefix") + res.wrotePath + " (" + d.distilledWords + t("wordsUnit") + ")")
        : (t("distilledSummary") + d.originalWords + " -> " + d.distilledWords + t("wordsUnit") + " (" + d.droppedCageItems + " " + t("droppedLinesSuffix") + ")");
    } catch (err) {
      note.textContent = err.message;
    }
  }

  async function runPolicySim() {
    const command = document.getElementById("simCommand").value;
    const worktreeRoot = document.getElementById("simWorktree").value.trim();
    const planMode = document.getElementById("simPlanMode").checked;
    const box = document.getElementById("simResultBox");
    try {
      const v = await apiJSON("/api/policy/evaluate", {
        method: "POST",
        body: JSON.stringify({ command: command, worktreeRoot: worktreeRoot, planMode: planMode })
      });
      const lines = [
        "Decision      : " + v.decisionLabel,
        "PrimaryReason : " + v.primaryReason,
        "VirtualCwd    : " + (v.virtualCwd || "—")
      ];
      if (v.findings && v.findings.length > 0) {
        lines.push("");
        v.findings.forEach(function (f) {
          lines.push("[" + f.decisionLabel + " · " + f.reason + "] " + f.summary);
          lines.push("  ScopeKey: " + f.scopeKey);
        });
      }
      box.textContent = lines.join("\n");
      box.className = v.decisionLabel === "DENY"
        ? "inset-box mono text-danger"
        : (v.decisionLabel === "ASK" ? "inset-box mono text-warn" : "inset-box mono");
    } catch (err) {
      box.textContent = err.message;
    }
  }

  function bindEvents() {
    document.querySelectorAll(".rail-tab").forEach(function (btn) {
      btn.addEventListener("click", function () {
        const target = btn.getAttribute("data-tab");
        document.querySelectorAll(".rail-tab").forEach(function (b) {
          const active = b === btn;
          b.classList.toggle("is-active", active);
          if (active) b.setAttribute("aria-current", "page");
          else b.removeAttribute("aria-current");
        });
        document.querySelectorAll(".pane").forEach(function (p) {
          p.classList.toggle("is-active", p.id === "tab-" + target);
        });
      });
    });

    document.getElementById("btnLang").addEventListener("click", function () {
      state.lang = state.lang === "ja" ? "en" : "ja";
      localStorage.setItem("unbound_lang", state.lang);
      applyThemeAndLang();
    });

    document.getElementById("btnTheme").addEventListener("click", function () {
      state.theme = state.theme === "dark" ? "light" : "dark";
      localStorage.setItem("unbound_theme", state.theme);
      applyThemeAndLang();
    });

    document.getElementById("btnPausePoll").addEventListener("click", function () {
      state.paused = !state.paused;
      applyThemeAndLang();
      if (!state.paused) loadOverview();
    });

    document.getElementById("btnPluginToggle").addEventListener("click", async function () {
      const btn = document.getElementById("btnPluginToggle");
      const next = btn.getAttribute("aria-checked") !== "true";
      const res = await apiJSON("/api/plugin/toggle", {
        method: "POST",
        body: JSON.stringify({ enabled: next })
      });
      if (res.overview) {
        state.overview = res.overview;
        renderOverview(res.overview);
      }
    });

    document.querySelectorAll(".toggle-btn[data-cfg]").forEach(function (btn) {
      btn.addEventListener("click", function () {
        const k = btn.getAttribute("data-cfg");
        const next = btn.getAttribute("aria-checked") !== "true";
        const patch = {};
        patch[k] = next;
        updateConfig(patch);
      });
    });

    document.getElementById("btnRegisterT3").addEventListener("click", async function () {
      await apiJSON("/api/t3/register", { method: "POST", body: "{}" });
      await loadOverview();
    });

    document.getElementById("apiKeyForm").addEventListener("submit", async function (e) {
      e.preventDefault();
      const prov = document.getElementById("apiKeyProvider").value;
      const key = document.getElementById("apiKeyInput").value;
      const fb = document.getElementById("apiKeyFeedback");
      try {
        await apiJSON("/api/auth", {
          method: "POST",
          body: JSON.stringify({ provider: prov, apiKey: key })
        });
        document.getElementById("apiKeyInput").value = "";
        fb.textContent = t("savedKey");
        await loadOverview();
      } catch (err) {
        fb.textContent = err.message;
      }
    });

    document.getElementById("btnLintNow").addEventListener("click", runLint);
    document.getElementById("btnDistillPreview").addEventListener("click", function () { runDistill(false); });
    document.getElementById("btnDistillWrite").addEventListener("click", function () { runDistill(true); });
    document.getElementById("btnEvalPolicy").addEventListener("click", runPolicySim);

    document.querySelectorAll(".chip-btn[data-preset]").forEach(function (chip) {
      chip.addEventListener("click", function () {
        document.getElementById("simCommand").value = chip.getAttribute("data-preset");
        runPolicySim();
      });
    });
  }

  bindEvents();
  applyThemeAndLang();
  loadOverview();
  runLint();
  runPolicySim();
  setInterval(loadOverview, 5000);
})();
