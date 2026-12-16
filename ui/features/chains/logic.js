(function (root) {
  "use strict";
  var regions = root.PBRegions || require("../../shared/regions.js");

  function same(a, b) {
    return !!(a && b && a.provider === b.provider && a.node === b.node);
  }

  function role(index, count) {
    if (!index) return "入口";
    return index === count - 1 ? "出口" : "中转 " + index;
  }

  function suggest(hops) {
    function label(hop) {
      var key = regions.detect(hop.node);
      return key === "other" ? hop.node.slice(0, 20) : regions.meta[key].name;
    }
    return label(hops[0]) + "中转 · " + label(hops[hops.length - 1]) + "落地";
  }

  // A datagram-based transport needs every preceding hop to carry UDP,
  // even when the final application only uses TCP.
  function problem(hops, mode, partial) {
    if (hops.length < 2 || hops.length > 4) return "请选择 2～4 个节点";
    var udp = true;
    for (var i = 0; i < hops.length; i++) {
      var h = hops[i];
      if (!h) {
        if (partial) continue;
        return "请选择" + role(i, hops.length) + "节点";
      }
      if (h.disabled) return h.disabled;
      for (var j = 0; j < i; j++) {
        if (same(hops[j], h)) return "该节点已用作" + role(j, hops.length);
      }
      if (h.needsUDP && !udp) return "前面的节点不支持 UDP，无法中转到该节点";
      if (mode === "on" && !h.udp) return "该节点不支持 UDP，请更换或选择自动";
      udp = udp && h.udp;
    }
    return "";
  }

  function unavailable(hops, index, target, mode) {
    if (target.disabled) return target.disabled;
    for (var i = 0; i < hops.length; i++) {
      if (i !== index && same(hops[i], target)) return "已用作" + role(i, hops.length);
    }
    var next = hops.map(function (h) {
      return h && !h.disabled ? h : null;
    });
    next[index] = target;
    return problem(next, mode, true);
  }

  function payload(draft) {
    return {
      id: draft.id,
      name: draft.name.trim(),
      udpMode: draft.udpMode,
      hops: draft.hops.map(function (h) {
        return { provider: h.provider, node: h.node };
      })
    };
  }

  // Keep the result on the original target so moving or replacing a hop
  // while a request is pending cannot apply its delay to a different node.
  async function measure(target, api) {
    if (target.measuring) return;
    target.measuring = true;
    target.delayError = "";
    try {
      var data = await api("POST", "/api/nodes/test", {
        client: "builtin",
        provider: target.provider,
        nodeName: target.node
      });
      target.delayMs = Number(data.delayMs);
      if (!(target.delayMs > 0)) target.delayError = "未连通";
    } catch (err) {
      target.delayMs = 0;
      target.delayError = "检测失败";
    } finally {
      target.measuring = false;
    }
  }

  var api = { same, role, suggest, problem, unavailable, payload, measure };
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  root.PBChainLogic = api;
})(globalThis);
