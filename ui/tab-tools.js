(function () {
  "use strict";
  var L = window.PBTools;
  if (!L) throw new Error("ui/tools-logic.js must load before ui/tab-tools.js");

  var rootEl = null;
  var pending = null;
  var seenPort = null;
  var lastSig = "";
  var lastTargets = null;
  var lastPort;
  var lastBusyId = "";
  var lastRouteSig = "";
  var routeQuery = "";
  var routeFilter = "all";

  function rawTargets() {
    var snap = PB.state.snapshot;
    return (snap && snap.targets) || [];
  }

  function viewTargets() {
    if (!pending) return rawTargets();
    return L.applyEnabled(rawTargets(), pending.id, pending.enabled);
  }

  function port() {
    return PB.state.core && PB.state.core.aiDedicatedPort;
  }

  function paintBadge() {
    var n = L.enabledCount(viewTargets());
    PB.setBadge("tools", n ? String(n) : "");
  }

  function show() {
    paintBadge();
    if (!rootEl || PB.current() !== "tools") return;
    var targets = viewTargets();
    var busyId = pending ? pending.id : "";
    var nowPort = port();
    var routeState = {
      apps: (PB.state && PB.state.appRoutes) || [],
      tun: (PB.state && PB.state.tun) || {},
      query: routeQuery,
      filter: routeFilter
    };
    var sig = L.toolsSignature(targets, nowPort, busyId);
    var routeSig = L.routingSignature(routeState);
    if (sig === lastSig && routeSig === lastRouteSig && rootEl.querySelector && rootEl.querySelector(".tools")) return;
    var changed = lastTargets ? L.diffTargets(lastTargets, targets, lastPort, nowPort, lastBusyId, busyId) : L.ORDER.slice();
    if (routeSig === lastRouteSig && lastSig && changed.length && changed.length < L.ORDER.length && rootEl.querySelector && rootEl.querySelector(".tool")) {
      var missed = false;
      for (var i = 0; i < changed.length; i++) if (!replaceTool(changed[i], targets, busyId)) missed = true;
      if (!missed) {
        lastSig = sig;
        lastRouteSig = routeSig;
        lastTargets = targets;
        lastPort = nowPort;
        lastBusyId = busyId;
        return;
      }
    }
    rootEl.innerHTML = L.pageHTML(targets, {
      port: nowPort,
      busyId: busyId,
      routing: true,
      apps: routeState.apps,
      tun: routeState.tun,
      query: routeQuery,
      filter: routeFilter
    });
    lastSig = sig;
    lastRouteSig = routeSig;
    lastTargets = targets;
    lastPort = nowPort;
    lastBusyId = busyId;
    mountRouting();
  }

  function mountRouting() {
    if (!rootEl) return;
    var search = rootEl.querySelector("[data-act=route-search]");
    if (search) {
      var onInput = function () {
        routeQuery = search.value || "";
        var pos = search.selectionStart;
        show();
        var again = rootEl && rootEl.querySelector("[data-act=route-search]");
        if (!again) return;
        if (again.focus) again.focus();
        if (pos != null && again.setSelectionRange) again.setSelectionRange(pos, pos);
      };
      if (search.addEventListener) search.addEventListener("input", onInput);
      else search.oninput = onInput;
    }
    if (!PB.mountSeg) return;
    var filterSeg = rootEl.querySelector("#route-filter");
    if (filterSeg) {
      PB.mountSeg(filterSeg, function (value) {
        routeFilter = value || "all";
        show();
      });
    }
    var segs = rootEl.querySelectorAll(".route-row .seg");
    for (var i = 0; i < segs.length; i++) {
      (function (seg) {
        PB.mountSeg(seg, function (value) {
          saveRoute(appById(seg.getAttribute("data-app")), value);
        });
      })(segs[i]);
    }
  }

  function appById(id) {
    var apps = (PB.state && PB.state.appRoutes) || [];
    for (var i = 0; i < apps.length; i++) if (apps[i] && apps[i].id === id) return apps[i];
    return { id: id };
  }

  function saveRoute(app, policy) {
    return PB.api("POST", "/api/apps/routes", L.routePayload(app, policy)).then(function () {
      return PB.api("GET", "/api/apps/discover");
    }).then(function (res) {
      PB.state.appRoutes = (res && res.apps) || [];
      show();
    }).catch(function (err) {
      PB.toast((err && err.message) || "保存失败", { tone: "err" });
    });
  }

  function loadRouting() {
    if (!PB.api) return;
    PB.api("GET", "/api/apps/discover").then(function (res) {
      PB.state.appRoutes = (res && res.apps) || [];
      show();
    }).catch(function () {});
    PB.api("GET", "/api/tun/status").then(function (res) {
      PB.state.tun = res || {};
      show();
    }).catch(function () {});
  }

  function replaceTool(id, targets, busyId) {
    var cards = rootEl.querySelectorAll(".tool");
    var card = null;
    for (var i = 0; i < cards.length; i++) if (cards[i].getAttribute("data-tid") === id) card = cards[i];
    var view = L.orderedTargets(targets);
    var target = null;
    for (var n = 0; n < view.length; n++) if (view[n].id === id) target = view[n];
    if (!card || !target) return false;
    var focus = typeof document !== "undefined" && document.activeElement && card.contains && card.contains(document.activeElement);
    card.outerHTML = L.cardHTML(target, port(), busyId);
    if (focus) {
      var next = null;
      var again = rootEl.querySelectorAll(".tool");
      for (var j = 0; j < again.length; j++) if (again[j].getAttribute("data-tid") === id) next = again[j];
      var button = next && next.querySelector("[data-act='toggle']");
      if (button && button.focus) button.focus();
    }
    return true;
  }

  function targetById(id) {
    var list = L.orderedTargets(viewTargets());
    for (var i = 0; i < list.length; i++) {
      if (list[i].id === id) return list[i];
    }
    return null;
  }

  function toggle(target) {
    if (!target || pending) return;
    var next = !target.enabledByUser;
    pending = { id: target.id, enabled: next };
    show();
    PB.api("POST", "/api/tools/toggle", { targetId: target.id, enabled: next }).then(function (res) {
      pending = null;
      if (res && res.snapshot) PB.state.snapshot = res.snapshot;
      PB.toast((res && res.message) || (next ? "已开启" : "已关闭"), { tone: next ? "ok" : "info" });
      if (res && res.snapshot) return null;
      return PB.refreshSnapshot().catch(function () { return null; });
    }).then(function () {
      show();
    }).catch(function (err) {
      pending = null;
      show();
      PB.toast((err && err.message) || "切换失败", { tone: "err" });
    });
  }

  function launch(target) {
    var restart = !!target.running;
    PB.api("POST", "/api/launch", { targetId: target.id, restartIfRunning: restart }).then(function (res) {
      PB.toast((res && res.message) || (restart ? "已重启" : "已代理启动"));
      return PB.refreshSnapshot().catch(function () { return null; });
    }).then(function () {
      show();
    }).catch(function (err) {
      PB.toast((err && err.message) || "启动失败", { tone: "err" });
    });
  }

  function shortcut(target) {
    PB.api("POST", "/api/shortcut", { targetId: target.id }).then(function (res) {
      PB.toast((res && res.message) || "已创建桌面快捷方式");
    }).catch(function (err) {
      PB.toast((err && err.message) || "创建快捷方式失败", { tone: "err" });
    });
  }

  function openDir(target) {
    PB.api("POST", "/api/open-path", { path: target.settingsPath || "", parent: true }).then(function () {
      PB.toast("已打开所在目录", { tone: "info" });
    }).catch(function (err) {
      PB.toast((err && err.message) || "打开目录失败", { tone: "err" });
    });
  }

  function copyPath(target) {
    if (!target.settingsPath) {
      PB.toast("没有可复制的路径", { tone: "info" });
      return;
    }
    PB.copyText(target.settingsPath, "配置路径已复制");
  }

  function copyEnv() {
    var snippet = L.envSnippet(port(), PB.state && PB.state.platform);
    if (!snippet) {
      PB.toast("AI 端口未知", { tone: "err" });
      return;
    }
    PB.copyText(snippet, "PowerShell 环境变量命令已复制");
  }

  function restoreAll() {
    PB.confirmSheet({
      title: "还原全部应用？",
      danger: true,
      okLabel: "全部还原",
      body: "将关闭所有应用的托管，并只回滚 Proxy Box 写入的代理相关键值。",
      onOk: function () {
        return PB.api("POST", "/api/restore-all", {}).then(function (res) {
          PB.toast((res && res.message) || "已还原全部应用", { tone: "info" });
          return PB.refreshSnapshot().catch(function () { return null; });
        }).then(function () {
          show();
        });
      }
    });
  }

  function syncOn() {
    var btn = document.getElementById("tlSync");
    if (btn && btn.disabled) return;
    if (btn) btn.disabled = true;
    PB.api("POST", "/api/one-click", {}).then(function (res) {
      PB.toast((res && res.message) || "已同步已开启的应用");
      return PB.refreshSnapshot().catch(function () { return null; });
    }).then(function () {
      show();
    }).catch(function (err) {
      PB.toast((err && err.message) || "同步失败", { tone: "err" });
    }).then(function () {
      var again = document.getElementById("tlSync");
      if (again) again.disabled = false;
    });
  }

  function onClick(event) {
    var actEl = event.target && event.target.closest ? event.target.closest("[data-act]") : null;
    if (!actEl || actEl.disabled) return;
    var card = event.target.closest("[data-tid]");
    if (!card) {
      routeClick(actEl);
      return;
    }
    var target = targetById(card.getAttribute("data-tid"));
    if (!target) return;
    var act = actEl.getAttribute("data-act");
    if (act === "toggle") toggle(target);
    else if (act === "copy") copyPath(target);
    else if (act === "dir") openDir(target);
    else if (act === "launch") launch(target);
    else if (act === "shortcut") shortcut(target);
    else if (act === "env") copyEnv();
  }

  function routeClick(actEl) {
    var act = actEl.getAttribute("data-act");
    if (act === "tun-toggle") {
      var tun = (PB.state && PB.state.tun) || {};
      if (!tun.serviceInstalled && !tun.enabled) {
        PB.confirmSheet({
          title: "安装 TUN 服务？",
          okLabel: "安装并开启",
          body: "首次开启 TUN 需要一次系统授权，用来安装后台服务。之后可以随时关闭。",
          onOk: function () {
            return PB.api("POST", "/api/tun/service/install", {}).then(function () {
              return PB.api("POST", "/api/tun/set", { enabled: true, stack: tun.stack || "mixed" });
            }).then(function (res) {
              PB.state.tun = res;
              show();
            });
          }
        });
        return;
      }
      PB.api("POST", "/api/tun/set", { enabled: !tun.enabled, stack: tun.stack || "mixed" }).then(function (res) {
        PB.state.tun = res;
        show();
      }).catch(function (err) {
        PB.toast((err && err.message) || "TUN 切换失败", { tone: "err" });
      });
      return;
    }
    if (act === "tun-install") {
      PB.api("POST", "/api/tun/service/install", {}).then(function (res) { PB.state.tun = res; show(); }).catch(function (err) {
        PB.toast((err && err.message) || "安装失败", { tone: "err" });
      });
      return;
    }
    if (act === "tun-uninstall") {
      PB.api("POST", "/api/tun/service/uninstall", {}).then(function (res) { PB.state.tun = res; show(); }).catch(function (err) {
        PB.toast((err && err.message) || "卸载失败", { tone: "err" });
      });
      return;
    }
    if (act === "route-filter") {
      routeFilter = actEl.getAttribute("data-filter") || "all";
      show();
      return;
    }
    if (act === "route-refresh") {
      PB.api("GET", "/api/apps/discover").then(function (res) {
        PB.state.appRoutes = (res && res.apps) || [];
        show();
      }).catch(function (err) { PB.toast((err && err.message) || "刷新失败", { tone: "err" }); });
      return;
    }
    if (act === "route-add") {
      PB.api("POST", "/api/apps/browse", {}).then(function (res) {
        if (res && res.manual) PB.toast(res.message || "请手动输入路径", { tone: "info" });
        else if (res && res.app) {
          return PB.api("POST", "/api/apps/routes", { id: res.app.id, name: res.app.name, exeName: res.app.exeName, appRoot: res.app.appRoot, matchMode: res.app.matchMode, policy: "dedicated", enabled: true });
        }
      }).then(function () { return PB.api("GET", "/api/apps/discover"); }).then(function (res) {
        if (res && res.apps) PB.state.appRoutes = res.apps;
        show();
      }).catch(function (err) { PB.toast((err && err.message) || "添加失败", { tone: "err" }); });
      return;
    }
    if (act === "remove-route") saveRoute(appById(actEl.getAttribute("data-app")), "default");
  }

  function bindTop() {
    var bar = document.getElementById("tbActions");
    if (!bar) return;
    bar.onclick = function (event) {
      var node = event.target && event.target.closest ? event.target : null;
      if (!node || !node.closest) return;
      if (node.closest("#tlRestore")) restoreAll();
      else if (node.closest("#tlSync")) syncOn();
    };
  }

  PB.registerTab("tools", {
    enter: function (root) {
      rootEl = root;
      PB.topbar({ actions: L.topbarHTML() });
      bindTop();
      root.onclick = onClick;
      show();
      loadRouting();
      if (!PB.state.snapshot) {
        PB.refreshSnapshot().then(show).catch(function (err) {
          PB.toast((err && err.message) || "读取应用失败", { tone: "err" });
        });
      }
    },
    onSSE: function (msg) {
      if (!msg || msg.type !== "sync" || pending) return;
      show();
    },
    onCore: function (status) {
      var next = status && status.aiDedicatedPort;
      if (seenPort === next) {
        paintBadge();
        return;
      }
      seenPort = next;
      if (PB.current() === "tools") show();
      else paintBadge();
    }
  });

  document.addEventListener("DOMContentLoaded", function () {
    if (PB.state.snapshot) paintBadge();
    else PB.refreshSnapshot().then(paintBadge).catch(function () {});
  });
})();
