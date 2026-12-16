(function () {
  "use strict";
  var L = window.PBSubs;
  if (!L) throw new Error("ui/features/subscriptions/logic.js must load before ui/features/subscriptions/page.js");

  var list = [];
  var shown = [];
  var loaded = false;
  var protectedList = false, locked = false, loadGen = 0;
  var busy = Object.create(null);
  var allBusy = false;
  var rootEl = null;
  var lastSig = "";
  var lastBusy = Object.create(null);

  function copySub(sub) {
    var next = Object.assign({}, sub || {});
    if (sub && sub.usage && typeof sub.usage === "object") next.usage = Object.assign({}, sub.usage);
    return next;
  }

  function copySubs(src) {
    return (src || []).map(copySub);
  }

  function copyBusy(src) {
    var next = Object.create(null);
    if (!src) return next;
    Object.keys(src).forEach(function (key) {
      if (src[key]) next[key] = true;
    });
    return next;
  }

  function rememberShown() {
    shown = copySubs(list);
    lastBusy = copyBusy(busy);
  }

  function paintBadge() {
    var n = L.errorCount(list);
    PB.setBadge("subs", n ? String(n) : "", n ? "err" : "");
  }

  function findCard(id) {
    if (!rootEl || !rootEl.querySelectorAll) return null;
    var cards = rootEl.querySelectorAll(".sub-card");
    for (var i = 0; i < cards.length; i++) if (cards[i].getAttribute("data-sid") === id) return cards[i];
    return null;
  }

  function paintStats(now) {
    if (!rootEl || !rootEl.querySelectorAll) return;
    var stats = L.summarize(list, now);
    var values = rootEl.querySelectorAll(".stat-v");
    if (!values.length) return;
    if (values[0]) values[0].innerHTML = stats.enabled + "<small>/ " + stats.total + "</small>";
    if (values[1]) values[1].innerHTML = stats.nodes + "<small>个</small>";
    if (values[2]) values[2].textContent = stats.next;
  }

  function show() {
    paintBadge();
    if (!rootEl || PB.current() !== "subs") return;
    var sig = JSON.stringify([protectedList, locked, L.subsSignature(list, busy)]);
    if (sig === lastSig && rootEl.querySelector && rootEl.querySelector(".subs")) return;
    var plan = L.diffSubs(shown, list, lastBusy, busy);
    if (!plan.reorder && plan.changed.length && rootEl.querySelector && rootEl.querySelector(".sub-card")) {
      var now = Date.now();
      var missed = false;
      for (var i = 0; i < plan.changed.length; i++) {
        var id = plan.changed[i];
        var card = findCard(id);
        var sub = null;
        for (var n = 0; n < list.length; n++) if (list[n] && String(list[n].id) === id) sub = list[n];
        if (!card || !sub) { missed = true; break; }
        var focus = typeof document !== "undefined" && document.activeElement && card.contains && card.contains(document.activeElement);
        card.outerHTML = L.cardHTML(sub, now, busy);
        if (focus) {
          var next = findCard(id);
          var button = next && next.querySelector && next.querySelector("[data-act='toggle']");
          if (button && button.focus) button.focus();
        }
      }
      if (!missed) {
        paintStats(now);
        rememberShown();
        lastSig = sig;
        return;
      }
    }
    rootEl.innerHTML = L.pageHTML(list, { now: Date.now(), busy: busy, loaded: loaded, locked: locked });
    rememberShown();
    lastSig = sig;
  }

  function remember(data) {
    var changed = protectedList !== !!data.protected || locked !== !!data.locked;
    protectedList = !!data.protected;
    locked = !!data.locked;
    if (changed) {
      shown = [];
      lastSig = "";
      if (PB.current() === "subs") mountTop();
    }
    var next = data && data.subscriptions;
    list = Array.isArray(next) ? next.filter(function (sub) { return sub && typeof sub === "object"; }) : [];
    list.forEach(function (sub) { sub.protected = protectedList; });
    loaded = true;
    show();
  }

  function load() {
    var gen = ++loadGen;
    return PB.api("GET", "/api/subs").then(function (data) {
      if (gen === loadGen) remember(data);
    }).catch(function (err) {
      if (gen !== loadGen) return;
      loaded = true;
      show();
      PB.toast((err && err.message) || "读取订阅失败", { tone: "err" });
    });
  }

  function subById(id) {
    for (var i = 0; i < list.length; i++) {
      if (list[i] && String(list[i].id) === String(id)) return list[i];
    }
    return null;
  }

  function markInvalid(card, input, errEl, message) {
    if (input) input.classList.add("invalid");
    if (errEl) errEl.textContent = message;
    if (input && input.focus) input.focus();
    card.classList.remove("shake");
    void card.offsetWidth;
    card.classList.add("shake");
  }

  function readForm(card, prev) {
    var name = card.querySelector("#fName").value.trim();
    var url = card.querySelector("#fUrl").value.trim();
    var filterEl = card.querySelector("#fFilter");
    var uaEl = card.querySelector("#fUa");
    var active = card.querySelector("#fInt .seg-btn.is-active");
    var interval = prev ? L.intervalMinutes(prev.updateIntervalMin) : 360;
    if (active) interval = L.intervalMinutes(active.getAttribute("data-v"));
    return {
      name: name,
      url: url,
      filter: filterEl ? filterEl.value : "",
      userAgent: uaEl ? uaEl.value.trim() : "",
      updateIntervalMin: interval
    };
  }

  function openEditor(sub) {
    var editing = !!sub;
    PB.openSheet({
      title: editing ? "编辑订阅" : "添加订阅",
      sub: editing ? (sub.name || "") : "支持 Clash / Mihomo YAML 与通用 Base64 订阅",
      icon: '<span class="sheet-ic">' + PB.ic(editing ? "pencil" : "link") + "</span>",
      body: L.formHTML(editing ? sub : null),
      onMount: function (card) {
        var seg = card.querySelector("#fInt");
        PB.mountSeg(seg);
        var url = card.querySelector("#fUrl");
        if (url) {
          url.addEventListener("input", function () {
            url.classList.remove("invalid");
            var err = card.querySelector("#eUrl");
            if (err) err.textContent = "";
          });
        }
      },
      actions: [
        { label: "取消", kind: "plain" },
        {
          label: editing ? "保存" : "添加并更新",
          kind: "prominent",
          fn: function (btn, card) {
            var current = editing ? (subById(sub.id) || sub) : null;
            var draft = readForm(card, current);
            if (!(editing && current.protected && !draft.url) && !L.validSubURL(draft.url)) {
              markInvalid(card, card.querySelector("#fUrl"), card.querySelector("#eUrl"), "请输入以 http:// 或 https:// 开头的有效链接");
              return false;
            }
            if (editing && !draft.name) {
              markInvalid(card, card.querySelector("#fName"), card.querySelector("#eName"), "请填写名称");
              return false;
            }
            if (!editing && !draft.name) draft.name = L.defaultName(draft.url);
            if (editing) {
              var body = L.diffSub(current, draft);
              if (!body) {
                PB.toast("没有需要保存的更改", { tone: "info" });
                return;
              }
              return PB.api("PUT", "/api/subs", body).then(function () {
                PB.toast("订阅已保存");
                return load();
              });
            }
            return PB.api("POST", "/api/subs", {
              name: draft.name,
              url: draft.url,
              userAgent: draft.userAgent,
              filter: draft.filter,
              updateIntervalMin: L.intervalMinutes(draft.updateIntervalMin),
              enabled: true
            }).then(function (created) {
              var id = created && created.subscription && created.subscription.id;
              if (!id) return { updated: false, error: "订阅已保存，但没有返回标识" };
              return PB.api("POST", "/api/subs/update", { id: id }).then(function () {
                return { updated: true };
              }, function (err) {
                return { updated: false, error: (err && err.message) || "更新失败" };
              });
            }).then(function (result) {
              return load().then(function () {
                if (result && result.updated) PB.toast("已添加并更新订阅");
                else PB.toast("已添加订阅，更新失败：" + ((result && result.error) || "更新失败"), { tone: "warn" });
              });
            });
          }
        }
      ]
    });
  }

  function replaceEnabled(id, enabled) {
    list = list.map(function (item) {
      if (!item || String(item.id) !== String(id)) return item;
      var copy = copySub(item);
      copy.enabled = enabled;
      return copy;
    });
  }

  function toggle(sub) {
    if (!sub || marked(sub.id)) return;
    var id = sub.id;
    var name = sub.name || "订阅";
    var next = !sub.enabled;
    busy[id] = true;
    replaceEnabled(id, next);
    show();
    PB.api("PUT", "/api/subs", L.enabledPatch(id, next)).then(function () {
      PB.toast((next ? "已启用「" : "已停用「") + name + "」", { tone: next ? "ok" : "info" });
    }).catch(function (err) {
      replaceEnabled(id, !next);
      PB.toast((err && err.message) || "保存失败", { tone: "err" });
    }).then(function () {
      delete busy[id];
      show();
    });
  }

  function marked(id) {
    return Object.prototype.hasOwnProperty.call(busy, id) && !!busy[id];
  }

  function updateOne(sub) {
    if (!sub || marked(sub.id)) return;
    busy[sub.id] = true;
    show();
    PB.api("POST", "/api/subs/update", { id: sub.id }).then(function () {
      PB.toast("「" + (sub.name || "订阅") + "」已更新");
      return load();
    }).catch(function (err) {
      PB.toast((err && err.message) || "更新失败", { tone: "err" });
      return load();
    }).then(function () {
      delete busy[sub.id];
      show();
    });
  }

  function updateAll() {
    if (allBusy) return;
    allBusy = true;
    var btn = document.getElementById("subAll");
    if (btn) {
      btn.disabled = true;
      btn.innerHTML = '<span class="spin xs"></span><span class="lbl">更新中</span>';
    }
    list.forEach(function (sub) {
      if (sub && sub.enabled && sub.id != null) busy[sub.id] = true;
    });
    show();
    PB.api("POST", "/api/subs/update", {}).then(function (data) {
      var summary = L.updateSummary(data && data.results);
      if (data && Array.isArray(data.subscriptions)) remember(data);
      else return load().then(function () { return summary; });
      return summary;
    }).then(function (summary) {
      if (summary) PB.toast(summary.text, { tone: summary.tone });
    }).catch(function (err) {
      PB.toast((err && err.message) || "更新失败", { tone: "err" });
      return load();
    }).then(function () {
      Object.keys(busy).forEach(function (id) { delete busy[id]; });
      allBusy = false;
      show();
      var again = document.getElementById("subAll");
      if (again) {
        again.disabled = false;
        again.innerHTML = PB.ic("refresh") + '<span class="lbl">全部更新</span>';
      }
    });
  }

  function remove(sub) {
    if (!sub) return;
    var nodes = Number(sub.nodeCount);
    if (!isFinite(nodes) || nodes < 0) nodes = 0;
    PB.confirmSheet({
      title: "删除「" + (sub.name || "订阅") + "」？",
      danger: true,
      okLabel: "删除订阅",
      body: "将删除该订阅及其 <b>" + Math.round(nodes) + "</b> 个节点。删除后不能撤销。",
      onOk: function () {
        return PB.api("DELETE", "/api/subs?id=" + encodeURIComponent(sub.id)).then(function () {
          PB.toast("已删除「" + (sub.name || "订阅") + "」", { tone: "info" });
          return load();
        });
      }
    });
  }

  function onClick(event) {
    var actEl = event.target && event.target.closest ? event.target.closest("[data-act]") : null;
    if (!actEl || actEl.disabled) return;
    var act = actEl.getAttribute("data-act");
    if (act === "unlock") return protectionSheet("unlock");
    if (act === "add") {
      openEditor(null);
      return;
    }
    var card = event.target.closest("[data-sid]");
    if (!card) return;
    var sub = subById(card.getAttribute("data-sid"));
    if (!sub) return;
    if (act === "toggle") toggle(sub);
    else if (act === "update") updateOne(sub);
    else if (act === "edit") openEditor(sub);
    else if (act === "del") remove(sub);
    else if (act === "copy") {
      if (protectedList) protectionSheet("copy", sub.id);
      else PB.copyText(sub.url || "", "订阅链接已复制");
    }
  }

  function protectionSheet(action, id) {
    var enable = action === "enable";
    var labels = {
      enable: ["加密订阅和节点缓存", "订阅链接和本地节点缓存将一起加密。退出程序后自动锁定，下次启动需要密码，忘记后无法恢复。解锁运行时，内核仍需使用节点凭据。", "启用加密"],
      unlock: ["解锁订阅", "本次运行期间可用，完全退出程序后自动锁定。", "解锁"],
      copy: ["复制订阅链接", "验证密码后，完整链接会进入系统剪贴板。", "验证并复制"],
      disable: ["关闭订阅保护", "关闭保护后，订阅列表和本地节点缓存都将以明文保存。", "关闭加密"]
    }[action];
    PB.openSheet({
      title: labels[0], sub: labels[1],
      body: '<div class="form"><label class="fl">订阅保护密码<input type="password" class="field" id="subPass" autocomplete="off" maxlength="256" autofocus></label>' +
        (enable ? '<label class="fl">再次输入密码<input class="field" id="subPassAgain" type="password" autocomplete="new-password" maxlength="256"></label><span class="caption">至少 10 个字符，请与其他密码分开使用。</span>' : "") +
        '<div class="row-err" id="subPassError" role="alert"></div></div>',
      actions: [{label:"取消"}, {label:labels[2], kind:action === "disable" ? "prominent danger" : "prominent", fn:async function (btn, card) {
        var password = card.querySelector("#subPass").value;
        var error = card.querySelector("#subPassError");
        if (!password || (enable && password !== card.querySelector("#subPassAgain").value)) {
          error.textContent = !password ? "请输入密码" : "两次密码输入不一致";
          return false;
        }
        try {
          var res = await PB.api("POST", "/api/subs/protection", {action:action, password:password, id:id});
          if (action === "copy") {
            if (btn.isConnected) await PB.copyText(res.url, "订阅链接已复制");
          } else {
            await load();
            PB.toast(res.warning || (enable ? "订阅和节点缓存已加密" : action === "unlock" ? "订阅已解锁" : "已关闭订阅保护"));
          }
        } catch (err) {
          error.textContent = err.message;
          return false;
        }
      }}]
    });
  }

  function mountTop() {
    PB.topbar({ actions: L.topbarHTML(protectedList, locked) });
    var bar = document.getElementById("tbActions");
    if (!bar) return;
    bar.onclick = function (event) {
      var target = event.target && event.target.closest ? event.target : null;
      if (!target || !target.closest) return;
      if (target.closest("#subAll")) updateAll();
      else if (target.closest("#subProtect")) protectionSheet(protectedList ? "disable" : "enable");
      else if (target.closest("#subAdd")) openEditor(null);
    };
  }

  var queueSubs = globalThis.PBUtil && PBUtil.coalesce ? PBUtil.coalesce(function () { load(); }) : function () { load(); };

  PB.registerTab("subs", {
    enter: function (root) {
      rootEl = root;
      mountTop();
      root.onclick = onClick;
      show();
      load();
    },
    onSSE: function (msg) {
      if (msg && msg.type === "subs") queueSubs();
    }
  });

  document.addEventListener("DOMContentLoaded", function () {
    if (!loaded) load();
  });
})();
