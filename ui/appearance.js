(function () {
  var theme = "auto";
  try {
    var saved = localStorage.getItem("pb-v22-theme");
    if (saved === "light" || saved === "dark" || saved === "auto") theme = saved;
  } catch (err) {}
  var dark = theme === "dark" || (theme !== "light" && window.matchMedia("(prefers-color-scheme: dark)").matches);
  document.documentElement.setAttribute("data-theme", dark ? "dark" : "light");
  var glass = 74;
  try {
    var raw = localStorage.getItem("pb-v23-glass");
    if (/^(?:0|[1-9]\d?|100)$/.test(raw)) glass = +raw;
  } catch (err) {}
  var alpha = (820 - Math.round(glass * 540 / 100)) / 1000;
  document.documentElement.style.setProperty("--glass-alpha", alpha.toFixed(3).replace(/0+$/, "").replace(/\.$/, ""));
})();
