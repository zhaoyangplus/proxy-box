(function (root, factory) {
  "use strict";
  var api = factory();
  if (typeof module !== "undefined" && module && module.exports) module.exports = api;
  if (root) root.PBDiag = api;
})(typeof window !== "undefined" ? window : globalThis, function () {
  "use strict";

  function util() {
    var u = globalThis.PBUtil;
    if (!u) throw new Error("ui/shared/util.js must load before ui/features/diagnostics/logic.js");
    return u;
  }

  function portNumber(port) {
    if (typeof port === "number" && Number.isInteger(port) && port >= 1 && port <= 65535) return port;
    if (typeof port === "string" && /^\d{1,5}$/.test(port)) {
      var n = Number(port);
      if (n >= 1 && n <= 65535) return n;
    }
    return 0;
  }

  function mapStatus(status) {
    if (status === "ok") return "ok";
    if (status === "warn") return "warn";
    return "fail";
  }

  function ringTotals(rows) {
    var list = rows || [];
    var pass = 0;
    var warn = 0;
    var fail = 0;
    list.forEach(function (row) {
      var status = row && row.status;
      if (status === "ok") pass += 1;
      else if (status === "warn") warn += 1;
      else fail += 1;
    });
    var total = list.length;
    var circ = 2 * Math.PI * 24;
    var frac = total ? pass / total : 0;
    return {
      pass: pass,
      warn: warn,
      fail: fail,
      total: total,
      issues: warn + fail,
      label: pass + "/" + total,
      circumference: circ,
      dashOffset: circ * (1 - frac),
      color: fail ? "var(--red)" : warn ? "var(--orange)" : "var(--green)"
    };
  }

  function mapReport(report) {
    var src = report || {};
    var items = Array.isArray(src.items) ? src.items : [];
    var rows = items.map(function (item, index) {
      item = item || {};
      var latency = Number(item.latencyMs);
      if (!isFinite(latency) || latency < 0) latency = 0;
      return {
        id: item.id ? String(item.id) : "item-" + index,
        name: item.name == null ? "" : String(item.name),
        target: item.target == null ? "" : String(item.target),
        status: mapStatus(item.status),
        latencyMs: latency,
        detail: item.detail == null ? "" : String(item.detail)
      };
    });
    return {
      channel: src.channel === "daily" ? "daily" : "ai",
      port: portNumber(src.port),
      exitIp: src.exitIp == null ? "" : String(src.exitIp),
      exitRegionName: src.exitRegionName == null ? "" : String(src.exitRegionName),
      checkedAt: src.checkedAt == null ? "" : String(src.checkedAt),
      rows: rows,
      totals: ringTotals(rows)
    };
  }

  function badgeFor(report) {
    if (!report || !report.totals || !report.totals.issues) return { text: "", cls: "" };
    return { text: String(report.totals.issues), cls: report.totals.fail ? "err" : "warn" };
  }

  function visibleRows(rows, onlyIssues) {
    var list = rows || [];
    if (!onlyIssues) return list;
    return list.filter(function (row) { return row.status === "warn" || row.status === "fail"; });
  }

  function latencyLabel(row) {
    if (!(row.latencyMs > 0)) return row.status === "fail" ? "失败" : "\u2014";
    return Math.round(row.latencyMs) + " ms";
  }

  function latencyClass(row) {
    if (!(row.latencyMs > 0)) return row.status === "ok" ? "" : "d-bad";
    if (row.latencyMs <= 120) return "d-good";
    if (row.latencyMs <= 250) return "d-mid";
    return "d-bad";
  }

  function markClass(status) {
    if (status === "ok") return "ok";
    if (status === "warn") return "warn";
    return "err";
  }

  function iconName(status) {
    if (status === "ok") return "check";
    if (status === "warn") return "warn";
    return "x";
  }

  function isOpen(open, channel, id) {
    var key = channel + ":" + id;
    return !!(open && Object.prototype.hasOwnProperty.call(open, key) && open[key]);
  }

  function localKey(data) {
    if (!data) return "";
    return JSON.stringify([data.channel, data.running, data.port, data.mode, data.node, data.chainName, data.chainPath, data.tunEnabled, data.tunStack, data.dnsMode]);
  }

  function localHTML(data, canPreview) {
    var u = util();
    if (!data) return '<div class="notice">' + u.ic("info") + "<span>正在读取本机状态…</span></div>";
    var port = portNumber(data.port);
    var mode = { rule: "规则分流", global: "全局代理", direct: "全部直连" }[data.mode] || "未知";
    var proxy = data.server ? "服务器模式不接管" : !data.running ? "内核已停止" :
      ({ active: "已接管日常入口", disabled: "系统已关闭代理", other: "系统代理已变更", unknown: "状态待核实" }[data.systemProxyStatus] || "未接管");
    var health = data.health;
    var recent = "暂无匹配记录";
    if (!data.running) recent = "内核已停止";
    else if (data.chainName) recent = "请在代理节点中测试链路";
    else if (data.mode === "direct" || data.node === "DIRECT") recent = "直连模式不检测节点";
    else if (health && health.node && health.node === data.node && isFinite(Date.parse(health.checkedAt))) {
      recent = (health.delayMs > 0 ? Math.round(health.delayMs) + " ms" : "未通过") + " · " +
        new Date(health.checkedAt).toLocaleTimeString("zh-CN", { hour12: false });
    }
    var selection = data.running ? data.node || "未获取到当前节点" : "等待内核启动";
    if (data.running && data.chainName) {
      selection = data.chainName;
      if (Array.isArray(data.chainPath) && data.chainPath.length) selection += " · " + data.chainPath.join(" → ");
    }
    var tun = data.server ? "服务器模式不启用" : data.tunEnabled ?
      (data.tunStack || "mixed") + " · " + (data.dnsMode || "DNS 模式未知") : "TUN 与内核 DNS 均已关闭";
    var warning = !data.server && data.running && (data.systemProxyStatus === "other" || data.systemProxyStatus === "disabled");
    var rows = [
      [data.running ? "本机入口" : "配置入口", port ? "127.0.0.1:" + port : "端口未知"],
      [data.running ? "路由模式" : "路由配置", mode],
      ["系统代理", proxy, warning],
      [data.chainName ? "通道链路" : "通道节点", selection],
      ["最近健康检查", recent, recent.indexOf("未通过") === 0],
      ["TUN / DNS 配置（未实测）", tun]
    ];
    var note = !data.running ? "内核已停止。启动后可检测端口、探测出口及服务连通性。" :
      warning ? "系统代理与预期不一致。请前往总览重新启用或取消接管。" :
      data.channel === "ai" && (data.mode === "direct" || data.mode === "global") ? "此模式下专属入口仍固定使用专属通道，应用和网站规则暂停生效。" :
      data.mode === "direct" ? "日常入口直连，所选节点不参与转发。" :
      data.mode === "global" ? "全局模式按内核全局选择转发，通道节点仅供参考。" :
      "通道选择仅供参考。不同域名可能命中不同规则，可在实时连接中核对。";
    return '<section class="card diag-local"><div class="card-h"><h2 class="card-t">' +
      (data.channel === "daily" ? "日常代理" : "专属通道") + (data.server ? " · 服务器状态" : " · 本机状态") + "</h2>" +
      (canPreview ? '<button type="button" class="btn sm tinted" data-act="preview">模拟分流</button>' : "") +
      '</div><dl>' + rows.map(function (row) {
        return '<div><dt class="caption">' + u.esc(row[0]) + '</dt><dd' + (row[2] ? ' class="diag-alert"' : "") + '>' + u.esc(row[1]) + "</dd></div>";
      }).join("") + '</dl><div class="diag-note caption"><span>' + u.esc(note) + "</span>" +
      (warning || !data.running ? '<button type="button" class="btn sm plain" data-act="overview">前往总览</button>' : "") +
      "</div></section>";
  }

  function rowHTML(row, channel, open) {
    var u = util();
    var opened = isOpen(open, channel, row.id);
    return '<div class="drow' + (opened ? " open" : "") + '" data-k="' + u.esc(row.id) + '">' +
      '<button type="button" class="drow-btn" aria-expanded="' + (opened ? "true" : "false") + '">' +
        '<span class="st ' + markClass(row.status) + '">' + u.ic(iconName(row.status)) + "</span>" +
        '<span class="drow-name">' + u.esc(row.name) + "</span>" +
        '<span class="drow-target mono ellipsis">' + u.esc(row.target) + "</span>" +
        '<span class="drow-ms ' + latencyClass(row) + '">' + u.esc(latencyLabel(row)) + "</span>" +
        u.ic("chev-right", "chev") +
      "</button>" +
      '<div class="drow-detail"><div><p>' + u.esc(row.detail) + "</p></div></div></div>";
  }

  function pageHTML(report, state) {
    var u = util();
    state = state || {};
    report = report || { rows: [], totals: ringTotals([]) };
    var channel = report.channel === "daily" ? "daily" : "ai";
    var totals = report.totals && isFinite(report.totals.circumference) ? report.totals : ringTotals(report.rows);
    var color = totals.color === "var(--red)" || totals.color === "var(--orange)" ? totals.color : "var(--green)";
    var port = portNumber(report.port);
    var host = port ? "127.0.0.1:" + port : "";
    var exit = [report.exitIp, report.exitRegionName].filter(Boolean).join(" · ");
    var caption = "Cloudflare 探测出口 " + (exit || "\u2014");
    if (report.checkedAt) caption += " · 检测于 " + report.checkedAt;
    var issues = totals.issues || 0;
    var pill = !totals.total
      ? '<span class="pill">没有检测项</span>'
      : !issues
        ? '<span class="pill green">' + u.ic("check") + "全部正常</span>"
        : '<span class="pill ' + (totals.fail ? "red" : "orange") + '">' + issues + " 项异常</span>";
    var rows = visibleRows(report.rows, state.onlyIssues);
    var list = rows.length
      ? rows.map(function (row) { return rowHTML(row, channel, state.open); }).join("")
      : '<div class="row"><span class="caption">' + (state.onlyIssues ? "没有异常项，所有检测都通过了。" : "没有检测项。") + "</span></div>";
    var notice = channel === "daily" && !state.hasLocal
      ? '<div class="notice" data-ch="daily">' + u.ic("info") + "<span>日常代理用于浏览器与常规流量。规则分流时，内置 AI 域名可能走专属通道。</span></div>"
      : "";
    return '<div class="diag" data-ch="' + channel + '">' +
      '<section class="card diag-sum">' +
        '<div class="ring" style="--ring-c:' + color + '"><svg viewBox="0 0 60 60">' +
          '<circle class="trk" cx="30" cy="30" r="24"></circle>' +
          '<circle class="val" cx="30" cy="30" r="24" stroke-dasharray="' + totals.circumference.toFixed(1) + '" stroke-dashoffset="' + totals.dashOffset.toFixed(1) + '"></circle>' +
        "</svg><b>" + u.esc(totals.label) + "</b></div>" +
        '<div class="diag-info"><div class="card-t">' + (state.hasLocal ? "连通性实测" : channel === "ai" ? "专属通道" : "日常代理通道") +
          (host && !state.hasLocal ? ' · <span class="mono">' + u.esc(host) + "</span>" : "") + "</div>" +
          '<div class="caption">' + u.esc(caption) + "</div><div>" + pill + "</div></div>" +
        '<label class="only-issues" data-act="only">只看异常' +
          u.sw(!!state.onlyIssues, 'id="dgOnly" aria-label="只看异常"', !!state.inflight, "sm") + "</label>" +
      "</section>" + notice +
      '<section class="list diag-list">' + list + "</section></div>";
  }

  function blockedHTML(message) {
    var u = util();
    var text = String(message == null ? "" : message).trim();
    if (!text) {
      return '<div class="empty"><div class="empty-ic">' + u.ic("pulse") + '</div><div class="empty-t">正在诊断…</div></div>';
    }
    return '<div class="empty"><div class="empty-ic">' + u.ic("warn") + '</div><div class="empty-t">无法诊断</div>' +
      '<p class="caption">' + u.esc(text) + "</p>" +
      '<button type="button" class="btn sm prominent" data-act="overview">前往总览</button></div>';
  }

  function emptySlot() {
    return { run: 0, running: false, report: null, error: "" };
  }

  function channelName(channel) {
    return channel === "daily" ? "daily" : "ai";
  }

  function copySlot(slot) {
    slot = slot || emptySlot();
    return {
      run: slot.run || 0,
      running: !!slot.running,
      report: slot.report || null,
      error: slot.error ? String(slot.error) : ""
    };
  }

  function emptyRuns() {
    return { ai: emptySlot(), daily: emptySlot() };
  }

  function cloneRuns(book) {
    book = book || emptyRuns();
    return { ai: copySlot(book.ai), daily: copySlot(book.daily) };
  }

  function beginRun(book, channel) {
    var next = cloneRuns(book);
    var name = channelName(channel);
    next[name].run += 1;
    next[name].running = true;
    next[name].error = "";
    return { book: next, channel: name, run: next[name].run };
  }

  function finishRun(book, channel, run, payload) {
    var name = channelName(channel);
    var current = cloneRuns(book);
    if (!current[name] || current[name].run !== run) return { book: current, applied: false };
    payload = payload || {};
    current[name].running = false;
    if (payload.ok) {
      current[name].report = payload.report || null;
      current[name].error = "";
    } else if (!current[name].report) {
      current[name].error = payload.error ? String(payload.error) : "";
    }
    return { book: current, applied: true };
  }

  function viewRun(book, channel) {
    var slot = copySlot(book && book[channelName(channel)]);
    var status = slot.running ? "running" : slot.report ? "result" : slot.error ? "error" : "idle";
    return { status: status, running: slot.running, report: slot.report, error: slot.error };
  }

  function clearRuns(book) {
    var next = cloneRuns(book);
    ["ai", "daily"].forEach(function (name) {
      next[name] = { run: next[name].run + 1, running: false, report: null, error: "" };
    });
    return next;
  }

  function actionsHTML(channel) {
    var u = util();
    return u.segHTML("dgCh", [
      { v: "ai", html: '<span class="ch-dot ai"></span>专属通道' },
      { v: "daily", html: '<span class="ch-dot daily"></span>日常代理' }
    ], channel === "daily" ? "daily" : "ai", "sm tinted") +
      '<button type="button" class="btn sm prominent" id="dgRun">' + u.ic("refresh") + "重新诊断</button>";
  }

  return {
    localHTML: localHTML,
    localKey: localKey,
    portNumber: portNumber,
    mapStatus: mapStatus,
    ringTotals: ringTotals,
    mapReport: mapReport,
    badgeFor: badgeFor,
    visibleRows: visibleRows,
    pageHTML: pageHTML,
    blockedHTML: blockedHTML,
    actionsHTML: actionsHTML,
    emptyRuns: emptyRuns,
    beginRun: beginRun,
    finishRun: finishRun,
    viewRun: viewRun,
    clearRuns: clearRuns
  };
});
