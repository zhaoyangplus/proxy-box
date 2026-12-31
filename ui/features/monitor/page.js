(function () {
  "use strict";

  function sample(prev, data, at) {
    var up = Number(data.uploadTotal),
      down = Number(data.downloadTotal);
    if (![up, down].every(Number.isFinite)) throw new Error("未收到流量统计");
    var elapsed = prev && (at - prev.at) / 1000;
    var valid = elapsed > 0 && elapsed < 6 && up >= prev.up && down >= prev.down;
    return {
      at: at,
      up: up,
      down: down,
      tx: valid ? (up - prev.up) / elapsed : null,
      rx: valid ? (down - prev.down) / elapsed : null,
      count: data.connections ? data.connections.length : Number(data.count) || 0
    };
  }

  function channel(c) {
    var path = c.chains || [];
    if (c.chainName) return "链式代理";
    if (path[0] === "DIRECT") return "直连";
    if (path[0] === "REJECT") return "阻止";
    if (
      path.some(function (s) {
        return s.startsWith("PB-PIN-");
      })
    )
      return "指定节点";
    if (path.includes("🤖 AI-IDE") || path.includes("⚡ AI-Auto")) return "专属";
    if (path.includes("🧪 SPEEDTEST")) return "测速";
    if (path.includes("PROXY") || path.includes("⚡ AUTO")) return "日常";
    return path.includes("GLOBAL") ? "全局" : "其他";
  }

  function mergeClosed(recent, previous, next, at) {
    var active = new Set(
      next.map(function (c) {
        return c.id;
      })
    );
    return previous
      .filter(function (c) {
        return c.id && !active.has(c.id);
      })
      .map(function (c) {
        return Object.assign({ closed: at }, c);
      })
      .concat(recent)
      .slice(0, 300);
  }

  function aggregate(rows) {
    var apps = new Map();
    rows.forEach(function (r) {
      var name = r.process || "未知应用";
      if (!apps.has(name)) apps.set(name, { name: name, count: 0, down: 0, up: 0, routes: new Set() });
      var app = apps.get(name);
      app.count++;
      app.up += r.upload;
      app.down += r.download;
      app.routes.add(channel(r));
    });
    return Array.from(apps.values()).sort(function (a, b) {
      return b.down + b.up - a.down - a.up;
    });
  }

  var archiveLimit = 1000;

  // Only the latest full sample tells us that a connection has ended. Keep
  // identities across pauses, tab changes and failed requests, never on disk.
  function newArchive() {
    return { records: new Map(), ignored: new Set() };
  }

  function capture(archive, active, at) {
    var next = newArchive();
    // Active rows arrive newest-first. Prefer them to older closed records.
    for (var c of active) {
      if (next.records.size + next.ignored.size >= archiveLimit) break;
      if (!c.id) continue;
      var key = JSON.stringify([c.id, c.start || ""]);
      if (archive.ignored.has(key)) next.ignored.add(key);
      else next.records.set(key, Object.assign({}, c, { seenAt: at }));
    }
    for (var [id, row] of archive.records) {
      if (next.records.size >= archiveLimit) break;
      if (!next.records.has(id)) next.records.set(id, row.closed ? row : Object.assign({}, row, { closed: at }));
    }
    return next;
  }

  function clearArchive(archive) {
    // Keep only the identities of ongoing connections until they disappear.
    archive.records.forEach(function (c, id) {
      if (!c.closed) archive.ignored.add(id);
    });
    archive.records.clear();
  }

  function ruleName(c) {
    return (c.rule || "").trim().toUpperCase();
  }

  function defaultRule(c) {
    return /^(MATCH|FINAL)$/.test(ruleName(c));
  }

  function groupKey(c, defaults) {
    return JSON.stringify(
      defaults
        ? [channel(c), c.inbound || "", (c.host || "").toLowerCase(), c.port || "", c.process || ""]
        : [channel(c), ruleName(c), c.ruleId || c.rulePayload || ""]
    );
  }

  function groupSamples(list, defaults) {
    var groups = new Map();
    list.forEach(function (c) {
      if (defaults && !defaultRule(c)) return;
      var key = groupKey(c, defaults);
      if (!groups.has(key)) groups.set(key, { key: key, latest: c, count: 0, active: 0 });
      var g = groups.get(key);
      g.count++;
      if (!c.closed) g.active++;
      if (c.seenAt > g.latest.seenAt) g.latest = c;
    });
    return Array.from(groups.values()).sort(function (a, b) {
      if (!defaults && a.count !== b.count) return b.count - a.count;
      return b.latest.seenAt - a.latest.seenAt || b.count - a.count;
    });
  }

  function targetKind(host) {
    if (!host || typeof host !== "string") return "";
    if (host.includes(":")) {
      if (!/^[a-f0-9:.]+$/i.test(host)) return "";
      try {
        return new URL("http://[" + host + "]/").hostname ? "ip" : "";
      } catch (_) {
        return "";
      }
    }
    if (/^[0-9.]+$/.test(host)) {
      var octets = host.split(".");
      return octets.length === 4 && octets.every(function (v) {
        return /^(0|[1-9]\d{0,2})$/.test(v) && Number(v) <= 255;
      }) ? "ip" : "";
    }
    var domain = host.toLowerCase().replace(/\.$/, "");
    if (domain === "localhost") return "local";
    return domain.length <= 253 && domain.includes(".") && domain.split(".").every(function (v) {
      return /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(v);
    }) ? "site" : "";
  }

  if (typeof module !== "undefined" && module.exports)
    module.exports = { sample, channel, mergeClosed, aggregate, newArchive, capture, clearArchive, groupSamples, targetKind };
  if (typeof PB === "undefined") return;
  var esc = PB.esc,
    bytes = PB.fmt.bytes,
    clock = new Intl.DateTimeFormat("zh-CN", { hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false });
  var points = [],
    last,
    problem = "",
    timer,
    generation = 0,
    key = "";
  var rows = [],
    recent = [],
    archive = newArchive(),
    drill = null,
    paused = false,
    view = "live",
    query = "",
    scope = "",
    limit = 80;
  var root,
    visibleRows = [];

  function rate(value) {
    return value == null ? "—" : bytes(value) + "/s";
  }
  function windowMs() {
    return points.length < 2 ? 5000 : Math.max(5000, last.at - points[0].at);
  }
  function chart() {
    var span = windowMs();
    var max = Math.max(
      1,
      ...points.map(function (p) {
        return Math.max(p.tx, p.rx);
      })
    );
    function line(field) {
      var pts = points
        .map(function (p) {
          var x = 400 * (1 - (last.at - p.at) / span);
          return x.toFixed(1) + "," + (74 - (67 * p[field]) / max).toFixed(1);
        })
        .join(" ");
      return '<polyline class="' + field + '" points="' + pts + '"/>';
    }
    return (
      '<svg class="live-chart" viewBox="0 0 400 80" preserveAspectRatio="none" aria-hidden="true">' +
      '<path d="M0 6H400 M0 40H400 M0 74H400" stroke="currentColor" opacity=".12" stroke-dasharray="3 4"/>' +
      line("rx") +
      line("tx") +
      "</svg>"
    );
  }

  function paintTraffic() {
    var host = document.getElementById("livePreview") || document.getElementById("liveStats");
    if (!host) return;
    var full = host.id === "liveStats";
    if (!PB.state.core || !PB.state.core.running || !last || problem) {
      host.textContent =
        !PB.state.core || !PB.state.core.running ? "启动内核后可查看实时流量" : problem || "正在读取流量…";
      return;
    }
    host.innerHTML =
      '<span class="live-numbers"><span><i class="rx"></i>下载 <b>' +
      rate(last.rx) +
      "</b></span>" +
      '<span><i class="tx"></i>上传 <b>' +
      rate(last.tx) +
      "</b></span>" +
      '<span class="live-count">' +
      last.count +
      " 条连接 " +
      (full ? "" : PB.ic("chev-right")) +
      "</span></span>" +
      chart() +
      (full
        ? '<span class="live-foot">近 ' +
          Math.round(windowMs() / 1000) +
          " 秒 · 内核累计下载 " +
          bytes(last.down) +
          " · 上传 " +
          bytes(last.up) +
          "</span>"
        : "");
  }
  PB.paintTraffic = paintTraffic;

  function target(c) {
    var host = c.host || "未知目标";
    return c.port ? (host.includes(":") ? "[" + host + "]" : host) + ":" + c.port : host;
  }
  function label(c) {
    var name = defaultRule(c) ? ruleName(c) : (c.rule || "").trim();
    return [name || "未知规则", c.rulePayload].filter(Boolean).join(" · ");
  }
  function route(c) {
    return channel(c) + " · " + (c.chainName || (c.chains || [])[0] || "未知节点");
  }
  function inbound(c) {
    return c.inbound === "proxybox-ai-dedicated" ? "专属入口" : c.inbound || "未知入口";
  }
  function seenTime(c) {
    return clock.format(c.seenAt);
  }
  function groupTitle(c, defaults) {
    return defaults ? target(c) : label(c);
  }
  function groupRow(g, i, defaults) {
    var c = g.latest,
      title = groupTitle(c, defaults),
      app = c.process || "未知应用",
      via = channel(c) + " · " + (defaults ? inbound(c) : target(c)),
      desc = defaults ? app + " · " + ruleName(c) : app,
      site = defaults && targetKind(c.host) === "site";
    return (
      '<div class="conn-group"><button type="button" class="conn-row" data-row="' + i + '" data-cid="' + esc(g.key) + '">' +
      '<span><strong class="ellipsis" title="' + esc(title) + '">' + esc(title) + '</strong><small class="ellipsis">' +
      esc(desc) + '</small></span><span><strong class="ellipsis">' + esc(via) +
      '</strong><small class="ellipsis">最近 ' + esc(seenTime(c)) + '</small></span>' +
      '<span class="byte-pair"><strong>' + g.count + ' 次</strong><small>' + g.active + ' 活跃 · ' +
      (g.count - g.active) + ' 已结束</small></span>' + PB.ic("chev-right") + "</button>" +
      (site ? '<button type="button" class="btn sm" data-site="' + i + '" data-cid="site' + esc(g.key) + '" aria-label="为 ' +
        esc(c.host) + ' 添加网站规则">添加规则</button>' : "") + "</div>"
    );
  }

  var viewNotes = {
    live: "点击连接查看命中规则与代理链。未被内核接管的流量不会显示。",
    apps: "按应用汇总当前活跃连接的累计流量。无法识别进程时归为未知应用。",
    recent: "仅记录本页采样到的已结束连接，最多 300 条。极短连接可能未被采样。",
    defaults: "只收录 MATCH 和 FINAL，按目标、应用、入口与通道分组。",
    hits: "按规则、规则值与通道分组，每条连接只计一次。点击查看样本。"
  };
  var emptyNotes = {
    recent: "暂无已结束的连接",
    defaults: "暂未采样到命中默认规则的连接",
    hits: "暂无连接样本"
  };

  function showRows() {
    if (PB.current() !== "monitor" || !root) return;
    var host = root.querySelector("#connectionRows");
    var needle = query.toLowerCase().trim();
    var defaults = view === "defaults",
      archived = defaults || view === "hits",
      grouped = archived && !drill,
      apps = view === "apps";
    var source = archived ? Array.from(archive.records.values()) : view === "recent" ? recent : rows;
    var list = source.filter(function (c) {
      return (
        (!drill || ((!defaults || defaultRule(c)) && groupKey(c, defaults) === drill.key)) &&
        (!scope || channel(c) === scope) &&
        (!needle ||
          [c.process || "未知应用", target(c), label(c), route(c), c.network, inbound(c), c.inbound]
            .join(" ").toLowerCase().includes(needle))
      );
    });
    visibleRows = grouped ? groupSamples(list, defaults) : apps ? aggregate(list) : list;
    var unit = grouped ? " 组" : apps ? " 个应用" : archived ? " 条样本" : " 条连接";
    root.querySelector("#resultCount").textContent = visibleRows.length + unit;
    var clear = root.querySelector("#clearHistory");
    clear.hidden = view !== "recent" && !grouped;
    clear.disabled = archived ? !archive.records.size : !recent.length;
    clear.textContent = archived ? "清空全部采样" : "清空记录";
    clear.title = archived ? "清空默认规则与命中统计，保留已结束列表" : "仅清空已结束列表";
    root.querySelector("#connDrill").hidden = !drill;
    root.querySelector("#connGroup").textContent = drill ? drill.title : "";
    var note = drill ? "点击样本查看连接详情。" : viewNotes[view];
    if (archived) note += "仅统计本窗口最近 " + archiveLimit + " 条连接样本，短连接可能漏采。";
    root.querySelector("#liveNote").textContent = note;
    if (!visibleRows.length) {
      var empty = drill ? "此组样本已移出记录" : emptyNotes[view] || "暂无活跃连接";
      host.innerHTML = '<div class="live-empty">' + esc(needle || scope ? "没有匹配的结果" : empty) + "</div>";
      return;
    }
    var focus = document.activeElement && document.activeElement.dataset.cid;
    var html = visibleRows
      .slice(0, limit)
      .map(function (c, i) {
        if (grouped) return groupRow(c, i, defaults);
        var name = apps ? c.name : c.process || "未知应用";
        var title = apps ? name : target(c);
        var desc = apps ? c.count + " 条连接" : name + " · " + (c.network || "").toUpperCase();
        if (drill) desc = (c.closed ? "已结束" : "活跃") + " · " + seenTime(c) + " · " + name;
        var via = apps
          ? esc(Array.from(c.routes).join(" / "))
          : esc(channel(c)) + " · " + PB.nodeLabel(c.chainName || (c.chains || [])[0] || "未知节点");
        var rule = apps ? "" : label(c);
        return (
          '<button type="button" class="conn-row" data-row="' +
          i +
          '" data-cid="' +
          esc(apps ? name : c.id) +
          '">' +
          '<span><strong class="ellipsis">' +
          esc(title) +
          '</strong><small class="ellipsis">' +
          esc(desc) +
          "</small></span>" +
          '<span><strong class="ellipsis">' +
          via +
          '</strong><small class="ellipsis">' +
          esc(rule) +
          "</small></span>" +
          '<span class="byte-pair">↓ ' +
          bytes(apps ? c.down : c.download) +
          " <small>↑ " +
          bytes(apps ? c.up : c.upload) +
          "</small></span>" +
          PB.ic("chev-right") +
          "</button>"
        );
      })
      .join("");
    host.innerHTML = html + (visibleRows.length > limit ? '<button class="btn sm show-more">显示更多</button>' : "");
    if (focus)
      Array.from(host.querySelectorAll("[data-cid]")).some(function (b) {
        if (b.dataset.cid !== focus) return false;
        b.focus({ preventScroll: true });
        return true;
      });
  }

  function inspect(c) {
    var info = [
      ["应用", c.process || "未知应用"],
      ["目标", target(c)],
      ["协议", (c.network || "").toUpperCase()],
      ["入口", c.inbound],
      ["命中规则", label(c)],
      ["通道", channel(c)],
      ["代理链", c.chainPath ? c.chainPath.join(" → ") : (c.chains || []).slice().reverse().join(" → ")],
      ["开始时间", c.start && new Date(c.start).toLocaleString()],
      ["下载 / 上传", bytes(c.download) + " / " + bytes(c.upload)]
    ];
    if (c.seenAt) info.push(["最近采样", new Date(c.seenAt).toLocaleString()]);
    if (c.closed) info.push(["发现已结束", new Date(c.closed).toLocaleString()]);
    var actions = [{ label: "关闭" }];
    var kind = targetKind(c.host);
    if (kind && typeof PB.openRoutePreview === "function")
      actions.push({
        label: "模拟分流",
        fn: function () {
          PB.openRoutePreview({
            target: c.host,
            process: c.process || "",
            channel: c.inbound === "proxybox-ai-dedicated" ? "ai" : "daily"
          });
          return false;
        }
      });
    if (kind === "site")
      actions.push({
        label: "添加网站规则",
        kind: "prominent",
        fn: function () {
          PB.closeSheet();
          PB.policy.editSite(null, c.host);
          return false;
        }
      });
    PB.openSheet({
      title: "连接详情",
      body:
        '<dl class="conn-data">' +
        info
          .map(function (pair) {
            return "<dt>" + pair[0] + "</dt><dd>" + esc(pair[1] || "—") + "</dd>";
          })
          .join("") +
        "</dl>",
      actions: actions
    });
  }

  function sync() {
    var running = PB.state.core && PB.state.core.running;
    var next =
      !running || document.hidden || PB.state.hidden
        ? ""
        : PB.current() === "overview"
          ? "summary"
          : PB.current() === "monitor" && !paused
            ? "full"
            : "";
    if (!running) {
      rows = [];
      recent = [];
      archive = newArchive();
      drill = null;
      points = [];
      last = null;
      problem = "";
    }
    if (key === next) {
      if (!running) {
        paintTraffic();
        showRows();
      }
      return;
    }
    clearTimeout(timer);
    key = next;
    var gen = ++generation;
    if (!next) {
      paintTraffic();
      showRows();
      return;
    }
    if (last && performance.now() - last.at > 5000) {
      last = null;
      points = [];
    }
    function poll() {
      PB.api("GET", "/api/connections" + (next === "summary" ? "?summary=1" : ""))
        .then(function (data) {
          if (gen !== generation) return;
          var at = performance.now(),
            p = sample(last, data, at);
          if (p.tx == null) points = [];
          else
            points = points
              .filter(function (x) {
                return at - x.at <= 60000;
              })
              .concat(p);
          last = p;
          problem = "";
          if (next === "full") {
            if (!Array.isArray(data.connections)) throw new Error("未收到连接列表");
            var capturedAt = Date.now();
            recent = mergeClosed(recent, rows, data.connections, capturedAt);
            rows = data.connections.slice().sort(function (a, b) {
              return String(b.start).localeCompare(String(a.start));
            });
            archive = capture(archive, rows, capturedAt);
            showRows();
          }
          paintTraffic();
        })
        .catch(function (err) {
          if (gen !== generation) return;
          problem = err.message || "无法读取流量";
          last = null;
          points = [];
          rows = [];
          paintTraffic();
          showRows();
        })
        .finally(function () {
          if (gen === generation) timer = setTimeout(poll, 1000);
        });
    }
    poll();
  }

  PB.on("navigate", sync);
  document.addEventListener("visibilitychange", sync);
  PB.registerTab("monitor", {
    onVisibility: sync,
    enter: function (el) {
      root = el;
      paused = false;
      view = "live";
      drill = null;
      query = "";
      scope = "";
      limit = 80;
      PB.topbar({ actions: '<button class="btn" id="pauseMonitor">暂停刷新</button>' });
      var scopes = ["全部通道", "日常", "专属", "指定节点", "链式代理", "直连", "测速", "全局", "阻止", "其他"].map(function (v, i) {
        return { v: i ? v : "", label: v };
      });
      root.innerHTML =
        '<div class="monitor"><section class="card" id="liveStats"></section><div class="conn-bar">' +
        PB.segHTML(
          "connView",
          [
            { v: "live", html: "活跃" },
            { v: "apps", html: "按应用" },
            { v: "recent", html: "已结束" },
            { v: "defaults", html: "默认规则" },
            { v: "hits", html: "命中统计" }
          ],
          "live",
          "sm"
        ) +
        '<label class="search">' +
        PB.ic("search") +
        '<input class="field" type="search" data-search aria-label="搜索连接" placeholder="搜索应用、目标、入口、规则或节点"></label>' +
        PB.choiceHTML("connScope", "筛选通道", scopes, scope) +
        '<span id="resultCount" class="count"></span></div><div class="conn-note"><span class="caption" id="liveNote"></span><button class="btn sm" id="clearHistory" hidden>清空记录</button></div>' +
        '<div id="connDrill" hidden><button type="button" class="btn sm" id="connBack">返回汇总</button>' +
        '<strong id="connGroup" class="ellipsis"></strong></div><section class="list" id="connectionRows"></section></div>';
      var search = root.querySelector("input"),
        pause = document.getElementById("pauseMonitor");
      PB.mountSeg(root.querySelector("#connView"), function (v) {
        view = v;
        drill = null;
        limit = 80;
        showRows();
      });
      search.oninput = function () {
        query = search.value;
        limit = 80;
        showRows();
      };
      PB.mountChoice(root.querySelector("#connScope"), "筛选通道", scopes, function (value) {
        scope = value;
        drill = null;
        limit = 80;
        showRows();
      });
      pause.onclick = function () {
        paused = !paused;
        pause.textContent = paused ? "继续刷新" : "暂停刷新";
        sync();
      };
      root.onclick = function (e) {
        if (e.target.closest("#clearHistory")) {
          if (view === "recent") recent = [];
          else clearArchive(archive);
          limit = 80;
          showRows();
          return;
        }
        if (e.target.closest("#connBack")) {
          drill = null;
          limit = 80;
          showRows();
          return;
        }
        if (e.target.closest(".show-more")) {
          limit += 80;
          showRows();
          return;
        }
        var siteButton = e.target.closest("[data-site]");
        if (siteButton) {
          var g = visibleRows[Number(siteButton.dataset.site)];
          if (g && g.latest && targetKind(g.latest.host) === "site") PB.policy.editSite(null, g.latest.host);
          return;
        }
        var button = e.target.closest("[data-row]");
        if (!button) return;
        var c = visibleRows[Number(button.dataset.row)];
        if (!c) return;
        if (!drill && (view === "defaults" || view === "hits")) {
          drill = { key: c.key, title: groupTitle(c.latest, view === "defaults") + " · " + channel(c.latest) };
          limit = 80;
          showRows();
        } else if (view === "apps") {
          view = "live";
          PB.segSet(root.querySelector("#connView"), "live");
          search.value = query = c.name;
          showRows();
        } else inspect(c);
      };
      paintTraffic();
      showRows();
      sync();
    },
    onCore: sync,
    leave: function () {
      paused = false;
      root = null;
      drill = null;
      rows = [];
      visibleRows = [];
    }
  });
})();
