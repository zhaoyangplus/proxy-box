(function () {
  "use strict";
  var L = window.PBDiag;
  if (!L) throw new Error("ui/features/diagnostics/logic.js must load before ui/features/diagnostics/page.js");

  var rootEl = null;
  var channel = "ai";
  var runs = L.emptyRuns();
  var local = null;
  var localError = "";
  var localRequest = null;
  var probe = null;
  var stale = false;
  var openMap = Object.create(null);
  var onlyIssues = false;
  var sawRunning = null;

  function coreRunning() {
    return !!(PB.state.core && PB.state.core.running);
  }

  function view() {
    return L.viewRun(runs, channel);
  }

  function paintBadge() {
    var badge = L.badgeFor(view().report);
    PB.setBadge("diag", badge.text, badge.cls);
  }

  function paintRun() {
    var btn = document.getElementById("dgRun");
    if (!btn) return;
    var busy = view().running;
    btn.disabled = busy || !coreRunning();
    btn.innerHTML = busy ? '<span class="spin xs"></span>诊断中…' : PB.ic("refresh") + "重新诊断";
  }

  function render() {
    paintBadge();
    paintRun();
    if (!rootEl || PB.current() !== "diag") return;
    var current = view();
    PB.setChannel(channel);
    var localView = localError ? '<div class="notice warn">本机状态读取失败，请检查内核配置。</div>' :
      L.localHTML(local, typeof PB.openRoutePreview === "function");
    var results = "";
    if (coreRunning()) {
      if (stale) results = '<div class="notice">通道或路由已更改，请重新诊断。</div>';
      else if (!current.report) results = L.blockedHTML(current.error);
      else results = L.pageHTML(current.report, { onlyIssues: onlyIssues, open: openMap, inflight: current.running, hasLocal: !!local });
    }
    rootEl.innerHTML = '<div class="diag diag-loop">' + localView + results + '</div>';
  }

  function clearProbes() {
    if (probe) probe.abort();
    probe = null;
    runs = L.clearRuns(runs);
    openMap = Object.create(null);
  }

  function refreshLocal() {
    if (localRequest) localRequest.abort();
    var request = new AbortController();
    localRequest = request;
    var asked = channel;
    PB.api("GET", "/api/diagnostics?local=1&channel=" + asked, undefined, request.signal).then(function (data) {
      if (request.signal.aborted || asked !== channel || data.channel !== asked) return;
      if (local && L.localKey(local) !== L.localKey(data)) {
        clearProbes();
        stale = true;
      }
      if (local && JSON.stringify(local) === JSON.stringify(data)) return;
      local = data;
      localError = "";
      render();
    }).catch(function () {
      if (request.signal.aborted) return;
      local = null;
      localError = "读取失败";
      render();
    });
  }

  function run(fromUser) {
    clearProbes();
    stale = false;
    local = null;
    localError = "";
    refreshLocal();
    if (!coreRunning()) {
      render();
      return;
    }
    probe = new AbortController();
    var started = L.beginRun(runs, channel);
    runs = started.book;
    var asked = started.channel;
    var token = started.run;
    render();
    PB.api("POST", "/api/diagnostics", { channel: asked }, probe.signal).then(function (data) {
      var report = L.mapReport(data);
      report.channel = asked;
      var done = L.finishRun(runs, asked, token, { ok: true, report: report });
      if (!done.applied) return;
      runs = done.book;
      if (coreRunning()) {
        report.rows.forEach(function (row) {
          if (row.status !== "ok") openMap[asked + ":" + row.id] = true;
        });
        if (fromUser && asked === channel) {
          var name = asked === "ai" ? "专属通道" : "日常代理通道";
          var issues = report.totals.issues;
          PB.toast(
            issues ? name + "诊断完成，" + issues + " 项异常" : name + "诊断完成，全部 " + report.totals.total + " 项正常",
            { tone: issues ? (report.totals.fail ? "err" : "warn") : "ok" }
          );
        }
      }
      render();
    }).catch(function (err) {
      var message = (err && err.message) || "诊断失败";
      var done = L.finishRun(runs, asked, token, { ok: false, error: coreRunning() ? message : "" });
      if (!done.applied) return;
      runs = done.book;
      render();
    });
  }

  function onCore() {
    var running = coreRunning();
    var changed = sawRunning !== running;
    sawRunning = running;
    if (!rootEl || PB.current() !== "diag") return;
    if (changed) run(false);
    else refreshLocal();
  }

  function onClick(event) {
    var node = event.target && event.target.closest ? event.target : null;
    if (!node || !node.closest) return;
    if (node.closest("[data-act='overview']")) {
      PB.go("overview");
      return;
    }
    if (node.closest("[data-act='preview']") && typeof PB.openRoutePreview === "function") {
      PB.openRoutePreview({ channel: channel });
      return;
    }
    if (node.closest("[data-act='only']")) {
      if (view().running) return;
      onlyIssues = !onlyIssues;
      render();
      return;
    }
    var btn = node.closest(".drow-btn");
    if (!btn) return;
    var row = btn.closest(".drow");
    if (!row) return;
    var key = channel + ":" + row.getAttribute("data-k");
    if (openMap[key]) delete openMap[key];
    else openMap[key] = true;
    render();
  }

  function bindTop() {
    PB.topbar({ actions: L.actionsHTML(channel) });
    PB.mountSeg(document.getElementById("dgCh"), function (value) {
      if ((value !== "ai" && value !== "daily") || value === channel) return;
      channel = value;
      PB.setChannel(channel);
      run(false);
    });
    var bar = document.getElementById("tbActions");
    if (!bar) return;
    bar.onclick = function (event) {
      var node = event.target && event.target.closest ? event.target : null;
      if (node && node.closest && node.closest("#dgRun")) run(true);
    };
  }

  function enter(root) {
    rootEl = root;
    PB.setChannel(channel);
    bindTop();
    root.onclick = onClick;
    sawRunning = coreRunning();
    run(false);
  }

  PB.registerTab("diag", {
    enter: enter,
    onVisibility: function (visible) {
      if (!rootEl || PB.current() !== "diag") return;
      if (!visible) {
        if (localRequest) localRequest.abort();
        if (view().running) {
          clearProbes();
          stale = true;
        }
      } else {
        refreshLocal();
        render();
      }
    },
    leave: function () {
      if (localRequest) localRequest.abort();
      clearProbes();
      local = null;
      rootEl = null;
      paintBadge();
    },
    onSSE: function (event) {
      if (rootEl && PB.current() === "diag" && event.type === "sync") refreshLocal();
    },
    onCore: onCore
  });
})();
