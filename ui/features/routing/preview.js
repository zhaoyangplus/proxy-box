(function () {
  "use strict";
  var esc = PB.esc;

  function appProcess(app) {
    if (app.exePath) return app.exePath;
    var name = app.exeName || (app.executables || [])[0] || "";
    if (!name || app.matchMode !== "dir" || !app.appRoot) return name;
    var separator = app.appRoot.includes("\\") ? "\\" : "/";
    return app.appRoot.replace(/[/\\]+$/, "") + separator + name;
  }

  function choices(rules, isApp) {
    var items = new Map();
    rules.forEach(function (rule) {
      if (!rule.enabled || rule.policy === "default") return;
      var value = isApp ? appProcess(rule) : rule.domain;
      if (!value || items.has(value)) return;
      var label = isApp && rule.name && rule.name !== value ? rule.name + " · " + value : value;
      items.set(value, { v: value, label: label });
    });
    return Array.from(items.values());
  }

  function field(id, title, hint, pickLabel, items) {
    var pick = items.length
      ? '<button type="button" class="rp-pick" id="' + id + 'Pick" aria-haspopup="menu" aria-expanded="false">' +
        pickLabel + PB.ic("chev-down") + "</button>"
      : "";
    return '<div class="fl"><div class="rp-label"><label for="' + id + '">' + title + "</label>" + pick + "</div>" +
      '<input class="field" id="' + id + '" placeholder="' + hint + '" spellcheck="false" autocapitalize="off"' +
      ' aria-describedby="routePreviewError"' + (id === "routePreviewTarget" ? ' autofocus aria-required="true"' : "") + "></div>";
  }

  function previewTarget(raw) {
    var value = raw.trim();
    if (!value) return { error: "请输入域名、IP 或完整的 HTTP(S) 网址。" };
    if (Array.from(value).length > 2048) return { error: "目标地址不能超过 2048 个字符。" };
    if (/[\x00-\x1f\x7f-\x9f]/.test(raw)) return { error: "目标地址不能包含控制字符。" };
    var prefix = /^https?:\/\//i.exec(value);
    var host = prefix ? value.slice(prefix[0].length).split(/[/?#]/)[0] : value;
    if (host.includes("@")) return { error: "请移除地址中的用户名和密码。" };
    if (!host || /[\s\\/?#*]/.test(host)) return { error: "请填写域名、IP，或以 http:// 或 https:// 开头的网址。" };
    // The URL parser needs brackets around a bare IPv6 address.
    var ipv6 = !prefix && host[0] !== "[" && host.split(":").length > 2;
    try {
      var parsed = new URL("http://" + (ipv6 ? "[" + host + "]" : host));
      if ((!ipv6 && host.endsWith(":")) || parsed.port === "0") return { error: "端口应在 1 到 65535 之间。" };
      // Browsers silently expand 127.1 and other numeric forms to IPv4.
      if (/^\d+\.\d+\.\d+\.\d+$/.test(parsed.hostname) && host.replace(/:\d+$/, "").replace(/\.$/, "") !== parsed.hostname) {
        return { error: "请使用完整的点分十进制 IPv4 地址。" };
      }
    } catch (_) {
      return { error: "请检查域名、IP 和端口格式。" };
    }
    // The matcher never needs paths or tokens in query strings or fragments.
    return { value: prefix ? prefix[0] + host : host };
  }

  function matchHTML(m) {
    var tag = m.state === "hit" ? '<span class="pill green">预计命中</span>'
      : m.state === "shadowed" ? '<span class="pill">被覆盖</span>'
      : '<span class="pill orange">可能命中</span>';
    if (m.conflict) tag += '<span class="pill orange">策略冲突</span>';
    return '<li><span class="rp-order">' + esc(m.order) + '</span><div>' +
      '<div class="rp-source"><b>' + esc(m.source) + "</b>" + tag + "</div>" +
      '<div class="rp-rule">' + esc(m.rule) + ' <span aria-hidden="true">→</span> ' + esc(m.policy) + "</div>" +
      '<p class="caption">' + esc(m.reason) + "</p></div></li>";
  }

  function resultHTML(data) {
    var mode = data.mode === "direct" ? "全部直连" : data.mode === "global" ? "全局代理" : data.mode === "rule" ? "规则分流" : "模式未知";
    var via = (data.channel === "ai" ? "专属通道" : "日常代理") + (data.port ? " · " + data.port : "");
    var matches = (data.matches || []).slice().sort(function (a, b) { return a.order - b.order; });
    var notes = (data.notes || []).map(function (text) { return "<p>" + esc(text) + "</p>"; }).join("");
    return '<div class="rp-result" data-ch="' + (data.channel === "ai" ? "ai" : "daily") + '">' +
      '<div class="rp-summary"><div class="rp-source">' + esc(via) + " · " + mode +
      (data.running === false ? '<span class="pill orange">内核未运行</span>' : "") + "</div>" +
      '<div class="rp-outcome">预计策略 <strong' + (data.uncertain ? ' class="rp-uncertain">' + PB.ic("warn") : ">") +
      esc(data.policy || "无法确定") + "</strong></div>" +
      '<p class="caption">' + esc([data.process, data.host].filter(Boolean).join(" → ")) + "</p></div>" +
      (notes ? '<div class="rp-notes">' + notes + "</div>" : "") +
      (matches.length ? '<h3>匹配规则 <span class="caption">序号越小，优先级越高</span></h3><ol>' + matches.map(matchHTML).join("") + "</ol>" : "") +
      "</div>";
  }

  PB.policy.preview = function (seed, apps, sites) {
    var channel = seed.channel === "ai" ? "ai" : "daily";
    var targets = choices(sites, false), processes = choices(apps, true);
    PB.openSheet({
      title: "模拟分流",
      sub: "仅按当前配置推演，不联网访问目标。实际出口请查看「实时连接」。",
      icon: '<span class="sheet-ic">' + PB.ic("route") + "</span>",
      body: '<form class="route-preview form" autocomplete="off">' +
        field("routePreviewTarget", "目标地址", "域名、IP 或 HTTP(S) 网址", "从网站规则选择", targets) +
        field("routePreviewProcess", "进程（可选）", "进程名或可执行文件完整路径", "从应用规则选择", processes) +
        '<div class="rp-actions"><div class="rp-channel"><span>入口</span>' +
        PB.segHTML("routePreviewChannel", [{ v: "daily", html: "日常代理" }, { v: "ai", html: "专属通道" }], channel, "tinted") +
        '</div><button type="submit" class="btn prominent" id="routePreviewRun">开始模拟</button></div>' +
        '<div id="routePreviewError" class="row-err" role="alert" hidden></div></form>' +
        '<div id="routePreviewResult" aria-live="polite" hidden></div>',
      onMount: function (card) {
        var form = card.querySelector(".route-preview");
        var target = card.querySelector("#routePreviewTarget");
        var process = card.querySelector("#routePreviewProcess");
        var run = card.querySelector("#routePreviewRun");
        var output = card.querySelector("#routePreviewResult");
        var error = card.querySelector("#routePreviewError");
        var version = 0;
        card.scrollTop = 0;
        target.value = seed.target || "";
        process.value = seed.process || "";

        function reset() {
          version++;
          error.hidden = output.hidden = true;
          error.textContent = output.textContent = "";
          run.disabled = false;
          run.textContent = "开始模拟";
          [target, process].forEach(function (el) { el.removeAttribute("aria-invalid"); });
        }
        function invalid(message, el) {
          error.textContent = message;
          error.hidden = false;
          if (el) {
            el.setAttribute("aria-invalid", "true");
            el.focus();
          }
        }
        function simulate(event) {
          if (event) event.preventDefault();
          if (run.disabled) return;
          reset();
          var address = previewTarget(target.value);
          if (address.error) return invalid(address.error, target);
          if (Array.from(process.value.trim()).length > 2048 || /[\x00-\x1f\x7f-\x9f]/.test(process.value)) {
            return invalid("进程名或路径不能包含控制字符，长度不能超过 2048 个字符。", process);
          }
          var request = version;
          run.disabled = true;
          run.textContent = "模拟中…";
          return PB.api("POST", "/api/routes/preview", { target: address.value, process: process.value.trim(), channel: channel })
            .then(function (data) {
              if (request !== version) return;
              output.innerHTML = resultHTML(data);
              output.hidden = false;
            }).catch(function (err) {
              if (request === version) invalid(err.message || "无法模拟分流，请重试。");
            }).finally(function () {
              if (request !== version) return;
              run.disabled = false;
              run.textContent = "重新模拟";
            });
        }
        function bindField(input, items) {
          input.oninput = reset;
          if (!items.length) return;
          var picker = card.querySelector("#" + input.id + "Pick");
          picker.onclick = function () {
            PB.openMenu(picker, {
              items: items, value: input.value, label: picker.textContent,
              onPick: function (value) { reset(); input.value = value; input.focus(); }
            });
          };
        }
        bindField(target, targets);
        bindField(process, processes);
        var segment = card.querySelector("#routePreviewChannel");
        segment.setAttribute("aria-label", "代理入口");
        PB.mountSeg(segment, function (v) { channel = v; reset(); });
        form.onsubmit = simulate;
        if (target.value.trim()) simulate();
      }
    });
  };
})();
