(function () {
  "use strict";
  var L = PBChainLogic,
    esc = PB.esc,
    ic = PB.ic;
  var results = new Map(),
    pending = new Set();
  var selected = {},
    generation = 0,
    collapsed = false,
    compact = false;
  var onChange;
  PB.state.chains = [];

  function current() {
    return PB.state.nodeGroup === "ai" ? "ai" : "daily";
  }
  function running() {
    return !!(PB.state.core && PB.state.core.running);
  }
  function channelName(ch) {
    return ch === "ai" ? "专属通道" : "日常代理";
  }
  function testKey(c) {
    return JSON.stringify([
      c.udpMode,
      c.hops.map(function (h) {
        return [h.provider, h.node];
      })
    ]);
  }
  function byID(id) {
    return PB.state.chains.find(function (c) {
      return c.id === id;
    });
  }

  function refresh() {
    var ticket = ++generation;
    return PB.api("GET", "/api/chains")
      .then(function (data) {
        if (ticket !== generation) return;
        PB.state.chains = data.chains || [];
        paint();
      })
      .catch(function (err) {
        var host = document.getElementById("ndChains");
        if (ticket !== generation || !host) return;
        host.innerHTML = '<div class="notice warn">' + esc(err.message) + '<button class="btn sm">重试</button></div>';
        host.querySelector("button").onclick = refresh;
      });
  }

  function delayHTML(hop) {
    if (hop.measuring) return '<span class="spin xxs"></span> 测延迟中…';
    if (hop.delayError) return '<span class="d-bad">' + esc(hop.delayError) + "</span>";
    if (hop.delayMs > 0) {
      var badge = PBNodeFilter.delayBadge(hop);
      return '<span class="' + badge.cls + '">' + badge.text + " ms</span>";
    }
    return "未测延迟";
  }

  function flow(hops, active, failed, confirm) {
    var arrow = '<span class="chain-arrow">' + ic("chev-right") + "</span>";
    var parts = hops.map(function (hop, i) {
      var last = i === hops.length - 1,
        bad = failed === i + 1 || (hop && hop.disabled);
      var role = L.role(i, hops.length);
      var label = !i ? "入口 · 负责中转" : last ? "出口 · 决定最终 IP" : role;
      var value = hop ? PB.nodeLabel(hop.node) : ic("plus", "xs") + " 选" + role;
      var cls = "chain-hop" + (last ? " exit" : "") + (i === active ? " focus" : "") + (bad ? " bad" : "");
      var body = "<small>" + label + '</small><strong class="ellipsis">' + value + "</strong>";
      var title = esc(hop ? [hop.subscription, hop.node].filter(Boolean).join(" · ") : label);
      if (active == null && !confirm) return '<div class="' + cls + '" title="' + title + '">' + body + "</div>";
      if (hop) {
        body += '<span class="chain-hop-meta"><span data-delay role="status" title="单个节点的延迟">' +
          (hop.disabled ? esc(hop.disabled) : delayHTML(hop)) + "</span>" +
          (confirm ? '<span class="chain-change">' + ic("pencil", "xs") + "更换</span>" : "") + "</span>";
      }
      var action = confirm
        ? 'aria-controls="hopReplacement" aria-expanded="' + (i === active) + '"'
        : 'aria-pressed="' + (i === active) + '" draggable="' + !!hop + '"';
      return (
        '<button type="button" class="' +
        cls +
        '" data-hop="' +
        i +
        '" ' + action +
        ' title="' +
        title +
        '">' +
        body +
        "</button>"
      );
    });
    return (
      '<div class="chain-flow"><span class="chain-edge">' +
      ic("desktop") +
      "本机</span>" +
      arrow +
      parts.join(arrow) +
      arrow +
      '<span class="chain-edge">' +
      ic("globe") +
      "目标网站</span></div>"
    );
  }

  function status(result) {
    if (!result) return "";
    if (result.testing) return '<span class="chain-result"><span class="spin xs"></span> 正在测试整条链路…</span>';
    if (!result.ok) return '<span class="chain-result row-err">' + ic("warn", "sm") + esc(result.message) + "</span>";
    return (
      '<span class="chain-result good">' +
      ic("ok-circle", "sm") +
      esc(result.message) +
      " · " +
      esc(result.delayMs) +
      " ms" +
      (result.exitIP ? " · " + esc(result.region || "") + " " + esc(result.exitIP) : "") +
      "</span>"
    );
  }

  function card(c) {
    var using = running() && selected[current()] === c.group;
    var blocked = c.issue || (current() === "ai" && c.restricted ? "此出口地区不适用于专属通道" : "");
    var issue = blocked ? '<span class="row-err">' + esc(blocked) + "</span>" : "";
    var result = pending.has(c.id) ? { testing: true } : results.get(testKey(c));
    var controls =
      '<button class="btn sm" data-chain="test"' +
      (pending.has(c.id) || c.issue || !running() ? " disabled" : "") +
      ">测试链路</button>" +
      '<button class="btn sm" data-chain="edit"' +
      (!running() ? " disabled" : "") +
      ">" +
      (c.failedStep ? "替换节点" : "编辑") +
      "</button>" +
      '<button class="ibtn" data-chain="delete" aria-label="删除链路" title="删除链路">' +
      ic("trash") +
      "</button>";
    if (!using && !blocked)
      controls +=
        '<button class="btn sm prominent" data-chain="use"' + (!running() ? " disabled" : "") + ">使用</button>";
    return (
      '<article class="chain-card' +
      (using ? " active" : "") +
      '" data-chain-id="' +
      esc(c.id) +
      '">' +
      '<div class="chain-name">' +
      ic("link") +
      '<strong class="ellipsis">' +
      esc(c.name) +
      "</strong>" +
      (using ? '<span class="chain-current">' + (c.issue ? "已阻断" : "使用中") + "</span>" : "") +
      "<small>" +
      c.hops.length +
      " 跳" +
      (c.tcpOnly ? " · 仅 TCP" : "") +
      "</small></div>" +
      flow(c.hops, null, c.failedStep) +
      '<div class="chain-actions"><div role="status">' +
      (issue + (c.issue ? "" : status(result))) +
      "</div>" +
      controls +
      "</div></article>"
    );
  }

  function paint() {
    var host = document.getElementById("ndChains");
    if (!host) return;
    var rows = PB.state.chains;
    var add = document.getElementById("ndChainAdd");
    if (add) {
      add.disabled = !running();
      add.title = running() ? "新建链式代理" : "请先启动内核";
    }
    if (!rows.length) {
      host.innerHTML = "";
      return;
    }
    host.classList.toggle("compact", compact);
    host.innerHTML =
      '<button class="chain-heading" data-chain="collapse" aria-expanded="' +
      !collapsed +
      '">' +
      ic(collapsed ? "chev-right" : "chev-down", "sm") +
      "我的链路 <small>" +
      rows.length +
      "</small></button>" +
      (collapsed ? "" : '<div class="chain-grid">' + rows.map(card).join("") + "</div>") +
      '<h3 class="chain-heading">全部节点</h3>';
  }

  async function use(c, ch) {
    await PB.api("POST", "/api/nodes/select", {
      client: "builtin",
      group: ch === "ai" ? "🤖 AI-IDE" : "PROXY",
      nodeName: c.group
    });
    selected[ch] = c.group;
    paint();
    if (onChange) onChange();
    PB.toast(channelName(ch) + "已切换到「" + c.name + "」", "ok");
  }

  async function test(c) {
    var key = testKey(c);
    var result = await PB.api("POST", "/api/chains/test", L.payload(c));
    results.set(key, result);
    return result;
  }

  function remove(c) {
    var refs = c.uses || [];
    if (refs.length) {
      PB.openSheet({
        title: "链路正在使用",
        body: "请先为以下项目更换出口，再删除链路。<p>" + esc(refs.join("、")) + "</p>",
        actions: [{ label: "知道了" }]
      });
      return;
    }
    PB.confirmSheet({
      title: "删除链路？",
      body: "将删除「" + esc(c.name) + "」，其中的节点仍可单独使用。",
      danger: true,
      okLabel: "删除",
      onOk: async function () {
        await PB.api("DELETE", "/api/chains", { id: c.id });
        await refresh();
      }
    });
  }

  async function onClick(e) {
    var btn = e.target.closest("[data-chain]");
    if (!btn || btn.disabled) return;
    var act = btn.dataset.chain;
    if (act === "collapse") {
      collapsed = !collapsed;
      paint();
      return;
    }
    var c = byID(btn.closest("[data-chain-id]").dataset.chainId);
    if (!c) return;
    if (act === "delete") return remove(c);
    if (act === "edit") return edit(c);
    try {
      btn.disabled = true;
      if (act === "test") {
        results.delete(testKey(c));
        pending.add(c.id);
        paint();
        await test(c);
      }
      if (act === "use") await use(c, current());
    } catch (err) {
      PB.toast(err.message, "err");
    } finally {
      pending.delete(c.id);
      paint();
    }
  }

  async function edit(original) {
    if (!running()) return PB.toast("请先启动内核", "warn");
    var ch = current(),
      targets;
    try {
      targets = (await PB.api("GET", "/api/routes/targets")).targets || [];
    } catch (err) {
      PB.toast(err.message, "err");
      return;
    }
    if (PB.current() !== "nodes") return;
    if (!targets.length) {
      PB.openSheet({
        title: "暂无可用节点",
        body: "请先添加或更新订阅，再选择入口和出口。",
        actions: [
          { label: "取消" },
          {
            label: "订阅管理",
            kind: "prominent",
            fn: function () {
              PB.goTab("subs");
            }
          }
        ]
      });
      return;
    }
    var draft = {
      id: original && original.id,
      name: original ? original.name : "",
      udpMode: original ? original.udpMode : "auto",
      hops: [null, null]
    };
    if (original)
      draft.hops = original.hops.map(function (h) {
        return (
          targets.find(function (item) {
            return L.same(h, item);
          }) || Object.assign({}, h, { disabled: "节点缺失，请重新选择" })
        );
      });
    var regionItems = [{ v: "", label: "全部地区" }],
      providerItems = [{ v: "", label: "全部订阅" }];
    var udpItems = [
      { v: "auto", label: "自动适配" },
      { v: "off", label: "仅 TCP" },
      { v: "on", label: "要求支持 UDP" }
    ];
    var regions = new Set(),
      subs = new Map();
    targets.forEach(function (t) {
      regions.add(PBRegions.detect(t.node));
      subs.set(t.provider, t.subscription);
    });
    PBRegions.order.forEach(function (key) {
      if (regions.has(key)) regionItems.push({ v: key, label: PBRegions.meta[key].name });
    });
    subs.forEach(function (name, id) {
      providerItems.push({ v: id, label: name });
    });
    var active = original && original.failedStep ? original.failedStep - 1 : 0;
    var editor;
    var manualName = !!original,
      busy = false;

    function chooserHTML(replacing) {
      return (
        '<div class="chain-chooser-head"><h3 id="hopLabel"></h3>' +
        (replacing ? '<button type="button" class="btn sm plain" id="hopCancel">取消更换</button>' : "") +
        '</div><div class="chain-filters">' +
        '<input id="hopQuery" type="search" class="field" placeholder="搜索节点或订阅" aria-label="搜索节点或订阅"' +
        (replacing ? "" : " autofocus") + ">" +
        PB.choiceHTML("hopRegion", "地区", regionItems, "") +
        PB.choiceHTML("hopProvider", "订阅", providerItems, "") +
        '</div><div class="chain-options" id="hopChoices"></div>'
      );
    }

    function measure(target, index) {
      L.measure(target, PB.api).then(function () {
        // Only patch the badges. A rerender would interrupt typing, scrolling or dragging.
        if (!editor.isConnected) return;
        var position = draft.hops.indexOf(target);
        var badge = editor.querySelector('[data-hop="' + position + '"] [data-delay]');
        if (badge) badge.innerHTML = delayHTML(target);
        var row = editor.querySelector('[data-target="' + index + '"] [data-delay]');
        if (row) row.innerHTML = delayHTML(target);
      });
    }

    function pick() {
      PB.openSheet({
        title: original ? "编辑链路" : "新建链路",
        icon: '<span class="sheet-ic">' + ic("link") + "</span>",
        sub: "先选入口，再选出口。拖动节点可以调整顺序。",
        body:
          '<div class="chain-editor"><div id="chainPath"></div>' +
          '<div class="chain-tools"><button class="btn sm plain" id="hopSwap">' +
          ic("sort") +
          "互换首尾</button>" +
          '<button class="btn sm plain" id="hopAdd">' +
          ic("plus") +
          "添加中转</button>" +
          '<button class="btn sm plain" id="hopDrop">移除此跳</button></div>' +
          chooserHTML(false) +
          '<div class="row-err" id="hopError" role="alert"></div></div>',
        onMount: mountPicker,
        actions: [
          { label: "取消" },
          {
            label: "下一步",
            kind: "prominent",
            fn: function () {
              if (L.problem(draft.hops, draft.udpMode)) return false;
              if (!manualName) draft.name = L.suggest(draft.hops);
              confirmPath();
              return false;
            }
          }
        ]
      });
    }

    function mountChooser(sheet, onSelect) {
      editor = sheet.querySelector(".chain-editor");
      var list = sheet.querySelector("#hopChoices");
      var query = sheet.querySelector("#hopQuery"),
        region = sheet.querySelector("#hopRegion"),
        sub = sheet.querySelector("#hopProvider");
      var label = sheet.querySelector("#hopLabel");
      var action = sheet.querySelector("#hopCancel") ? "更换" : "选择";
      PB.mountChoice(region, "地区", regionItems, choices);
      PB.mountChoice(sub, "订阅", providerItems, choices);
      function choices() {
        var q = query.value.trim().toLowerCase();
        list.innerHTML =
          targets
            .map(function (t, i) {
              if (
                (sub.value && sub.value !== t.provider) ||
                (region.value && region.value !== PBRegions.detect(t.node))
              )
                return "";
              if (q && !(t.node + " " + t.subscription).toLowerCase().includes(q)) return "";
              var reason = L.unavailable(draft.hops, active, t, draft.udpMode);
              if (!reason && ch === "ai" && active === draft.hops.length - 1 && t.restricted)
                reason = "专属通道不支持此出口地区";
              var chosen = L.same(draft.hops[active], t);
              return (
                '<button type="button" data-target="' +
                i +
                '" aria-pressed="' +
                chosen +
                '"' +
                (reason ? " disabled" : "") +
                ">" +
                '<span class="ellipsis">' +
                PB.nodeLabel(t.node) +
                '</span><small class="ellipsis">' +
                esc(t.subscription) +
                "</small>" +
                "<small>" +
                (reason ? esc(reason) : (t.udp ? "" : "仅 TCP · ") + '<span data-delay>' + delayHTML(t) + "</span>") +
                "</small>" +
                (chosen ? ic("check", "sm") : "") +
                "</button>"
              );
            })
            .join("") || '<p class="caption">没有匹配的节点，请调整筛选条件。</p>';
        list.scrollTop = 0;
      }
      query.oninput = choices;
      list.onclick = function (e) {
        var btn = e.target.closest("[data-target]");
        if (!btn || btn.disabled) return;
        var index = Number(btn.dataset.target);
        var target = targets[index];
        var changed = !L.same(draft.hops[active], target);
        draft.hops[active] = target;
        measure(target, index);
        onSelect(changed);
      };
      return function showChoices(reset) {
        var middle = active > 0 && active < draft.hops.length - 1;
        label.textContent = action + L.role(active, draft.hops.length) + (middle ? "" : "节点");
        if (reset) {
          query.value = "";
          [region, sub].forEach(function (control, i) {
            var placeholder = i ? "全部订阅" : "全部地区";
            control.value = "";
            control.querySelector("span").textContent = placeholder;
            control.setAttribute("aria-label", placeholder);
          });
        }
        choices();
      };
    }

    function mountPicker(sheet) {
      var path = sheet.querySelector("#chainPath"),
        query = sheet.querySelector("#hopQuery");
      var add = sheet.querySelector("#hopAdd"),
        drop = sheet.querySelector("#hopDrop"),
        swap = sheet.querySelector("#hopSwap");
      var error = sheet.querySelector("#hopError"),
        next = sheet.querySelector(".sheet-f .prominent");
      var dragFrom;
      var showChoices = mountChooser(sheet, function () {
        var empty = draft.hops.findIndex(function (h) {
          return !h || h.disabled;
        });
        if (empty >= 0) active = empty;
        render(empty >= 0);
        if (empty >= 0) query.focus();
        else next.focus();
      });
      function render(reset) {
        path.innerHTML = flow(draft.hops, active);
        add.disabled = draft.hops.length >= 4;
        drop.hidden = draft.hops.length <= 2;
        swap.disabled = !draft.hops[0] || !draft.hops[draft.hops.length - 1];
        var problem = L.problem(draft.hops, draft.udpMode);
        if (!problem && ch === "ai" && draft.hops[draft.hops.length - 1].restricted)
          problem = "专属通道不支持此出口地区，请更换出口";
        next.disabled = !!problem;
        error.textContent = draft.hops.every(Boolean) ? problem : "";
        showChoices(reset);
      }
      path.onclick = function (e) {
        var el = e.target.closest("[data-hop]");
        if (el) {
          active = Number(el.dataset.hop);
          render(true);
          query.focus();
        }
      };
      path.ondragstart = function (e) {
        var el = e.target.closest("[data-hop]");
        if (!el) return;
        dragFrom = Number(el.dataset.hop);
        e.dataTransfer.setData("text/plain", String(dragFrom));
      };
      path.ondragover = function (e) {
        if (e.target.closest("[data-hop]")) e.preventDefault();
      };
      path.ondragend = function () {
        dragFrom = undefined;
      };
      path.ondrop = function (e) {
        var el = e.target.closest("[data-hop]");
        if (!el || dragFrom == null) return;
        e.preventDefault();
        active = Number(el.dataset.hop);
        draft.hops.splice(active, 0, draft.hops.splice(dragFrom, 1)[0]);
        dragFrom = undefined;
        render(true);
      };
      swap.onclick = function () {
        var last = draft.hops.length - 1;
        [draft.hops[0], draft.hops[last]] = [draft.hops[last], draft.hops[0]];
        render(true);
      };
      add.onclick = function () {
        if (draft.hops.length === 4) return;
        active = draft.hops.length - 1;
        draft.hops.splice(active, 0, null);
        render(true);
      };
      drop.onclick = function () {
        if (draft.hops.length <= 2) return;
        draft.hops.splice(active, 1);
        active = Math.min(active, draft.hops.length - 1);
        render(true);
      };
      render(true);
    }

    function confirmPath() {
      var output, name, udp, saveOnly, saveUse, testBtn, back;
      var path, replacement, details, protocols, footer, showChoices;

      function drawPath() {
        var result = results.get(testKey(draft));
        var failed = result && !result.ok ? result.failedStep : 0;
        path.innerHTML = flow(draft.hops, replacement.hidden ? null : active, failed, true);
        protocols.innerHTML = draft.hops
          .map(function (h, i) {
            return '<div class="caption">' + L.role(i, draft.hops.length) + " · " + esc(h.type) +
              " · " + (h.udp ? "支持 UDP" : "仅 TCP") + "</div>";
          })
          .join("");
      }

      function replaceHop(index) {
        if (busy) return;
        if (!replacement.hidden && active === index) return closeChooser();
        active = index;
        replacement.hidden = false;
        details.hidden = footer.hidden = true;
        showChoices(true);
        drawPath();
        replacement.querySelector("#hopQuery").focus();
      }

      function closeChooser() {
        replacement.hidden = true;
        details.hidden = footer.hidden = false;
        drawPath();
        update();
        path.querySelector('[data-hop="' + active + '"]').focus({ preventScroll: true });
      }

      function update() {
        var problem = L.problem(draft.hops, draft.udpMode);
        var result = results.get(testKey(draft));
        var restricted = ch === "ai" && draft.hops[draft.hops.length - 1].restricted;
        saveOnly.disabled = busy || !!problem || !draft.name.trim();
        saveUse.disabled = saveOnly.disabled || restricted;
        saveUse.title = restricted ? "专属通道不支持此出口地区，请更换出口或仅保存" : "";
        back.disabled = name.disabled = udp.disabled = busy;
        testBtn.disabled = busy || !!problem;
        path.querySelectorAll("[data-hop]").forEach(function (btn) { btn.disabled = busy; });
        output.innerHTML = problem
          ? '<span class="row-err">' + esc(problem) + "</span>"
          : status(busy ? { testing: true } : result);
        if (!busy && !problem && result && !result.ok && result.failedStep) {
          var index = result.failedStep - 1;
          output.innerHTML += '<button type="button" class="btn sm plain" id="replaceFailed">更换' +
            L.role(index, draft.hops.length) + "</button>";
          output.querySelector("#replaceFailed").onclick = function () { replaceHop(index); };
        }
      }
      async function save(enable) {
        if (busy) return false;
        busy = true;
        var saved;
        try {
          saveUse.disabled = saveOnly.disabled = back.disabled = testBtn.disabled = udp.disabled = name.disabled = true;
          saved = await PB.api(draft.id ? "PUT" : "POST", "/api/chains", L.payload(draft));
          draft.id = saved.id;
          collapsed = false;
          await refresh();
          if (enable) await use({ group: saved.group, name: draft.name }, ch);
          else PB.toast("链路已保存", "ok");
          return true;
        } catch (err) {
          if (saved) {
            PB.toast("链路已保存，切换失败：" + err.message, "warn");
            return true;
          }
          busy = false;
          update();
          output.textContent = err.message;
          return false;
        }
      }
      PB.openSheet({
        title: "确认链路",
        sub: "点击节点可直接更换。保存并使用会将" + channelName(ch) + "切换到这条链路。",
        body:
          '<div class="chain-editor"><div id="chainPath"></div>' +
          '<section id="hopReplacement" hidden>' + chooserHTML(true) + '</section>' +
          '<div id="chainDetails">' +
          '<label class="fl">链路名称<input autofocus class="field" id="chainName" maxlength="64" value="' +
          esc(draft.name) +
          '"></label>' +
          '<div class="chain-test"><button class="btn sm" id="chainTest">' +
          ic("pulse") +
          '测试链路</button><div role="status" id="chainOutput"></div></div>' +
          '<details class="chain-advanced"><summary>高级设置</summary><div class="fl">UDP 转发' +
          PB.choiceHTML("chainUDP", "UDP 转发", udpItems, draft.udpMode) +
          '</div><div id="chainProtocols"></div></details></div></div>',
        onMount: function (sheet) {
          path = sheet.querySelector("#chainPath");
          replacement = sheet.querySelector("#hopReplacement");
          details = sheet.querySelector("#chainDetails");
          protocols = sheet.querySelector("#chainProtocols");
          footer = sheet.querySelector(".sheet-f");
          output = sheet.querySelector("#chainOutput");
          name = sheet.querySelector("#chainName");
          udp = sheet.querySelector("#chainUDP");
          testBtn = sheet.querySelector("#chainTest");
          [back, saveOnly, saveUse] = footer.querySelectorAll("button");
          showChoices = mountChooser(sheet, function (changed) {
            if (changed) {
              results.delete(testKey(draft));
              if (!manualName) draft.name = name.value = L.suggest(draft.hops);
            }
            closeChooser();
          });
          path.onclick = function (e) {
            var hop = e.target.closest("[data-hop]");
            if (hop) replaceHop(Number(hop.dataset.hop));
          };
          replacement.querySelector("#hopCancel").onclick = closeChooser;
          editor.onkeydown = function (e) {
            if (replacement.hidden || e.isComposing) return;
            if (e.key === "Escape") {
              e.stopPropagation();
              e.preventDefault();
              closeChooser();
            } else if (e.key === "Enter" && e.target.id === "hopQuery") {
              e.stopPropagation();
              e.preventDefault();
            }
          };
          PB.mountChoice(udp, "UDP 转发", udpItems, function (value) {
            draft.udpMode = value;
            drawPath();
            update();
          });
          name.oninput = function () {
            manualName = true;
            draft.name = name.value;
            update();
          };
          testBtn.onclick = async function () {
            busy = true;
            results.delete(testKey(draft));
            drawPath();
            update();
            try {
              await test(draft);
              busy = false;
              drawPath();
              update();
            } catch (err) {
              busy = false;
              update();
              output.textContent = err.message;
            }
          };
          drawPath();
          update();
        },
        actions: [
          {
            label: "上一步",
            kind: "plain",
            fn: function () {
              pick();
              return false;
            }
          },
          {
            label: "保存",
            fn: function () {
              return save(false);
            }
          },
          {
            label: "保存并使用",
            kind: "prominent",
            fn: function () {
              return save(true);
            }
          }
        ]
      });
    }
    pick();
  }

  PB.chains = {
    edit,
    refresh,
    byID,
    mount: function (reload) {
      onChange = reload;
      document.getElementById("ndChains").onclick = onClick;
      refresh();
    },
    view: function (list) {
      if (compact !== list) {
        compact = list;
        paint();
      }
    },
    select: function (ch, name) {
      selected[ch] = name;
      paint();
    }
  };
  PB.on("subs", function () {
    results.clear();
    if (PB.current() === "nodes") refresh();
  });
  PB.on("core", function (event) {
    if (event.core && event.core.phase === "stopped") {
      selected = {};
      results.clear();
    }
  });
  PB.on("reconnect", function () {
    if (PB.current() === "nodes") refresh();
  });
})();
