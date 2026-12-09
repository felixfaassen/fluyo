// Applies the saved appearance (src/lib/theme.ts) before the first paint, so a page never flashes
// the wrong mode. A file of its own: the page's Content-Security-Policy allows no inline script.
try {
  var a = localStorage.getItem("fluyo-appearance");
  if (a === "light" || a === "dark") document.documentElement.dataset.theme = a;
} catch {
  // Storage off: the device's setting decides.
}
