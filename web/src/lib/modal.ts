// A dialog keeps focus to itself, as aria-modal promises: everything outside it is inert while it is
// open, so a click, Tab or a screen reader cannot reach the page behind, and Tab and Shift+Tab wrap
// inside it. Every dialog with aria-modal uses it: <div role="dialog" aria-modal="true" use:modal>.

const focusable = "a[href], button:not([disabled]), input:not([disabled]):not([type=hidden]), select:not([disabled]), textarea:not([disabled]), iframe, summary, [tabindex]:not([tabindex='-1'])";

/** The elements in node that Tab reaches, in order. */
function stops(node: HTMLElement): HTMLElement[] {
  return [...node.querySelectorAll<HTMLElement>(focusable)].filter((el) => !el.closest("[inert]") && el.getClientRects().length > 0);
}

export function modal(node: HTMLElement) {
  // Each sibling on the way up to <body> goes inert; one that already was (an outer dialog's doing) stays as it is.
  const made: Element[] = [];
  for (let el: HTMLElement | null = node; el && el !== document.body; el = el.parentElement) {
    for (const sib of el.parentElement?.children ?? []) {
      // The app's status line (role=status) stays live: what a dialog did is said while it is open.
      if (sib !== el && !sib.hasAttribute("inert") && sib.tagName !== "SCRIPT" && sib.getAttribute("role") !== "status") {
        sib.setAttribute("inert", "");
        made.push(sib);
      }
    }
  }
  function keydown(e: KeyboardEvent) {
    // A dialog inside this one (Restore this version? in the lightbox) has wrapped the Tab already.
    if (e.key !== "Tab" || e.defaultPrevented) return;
    const all = stops(node);
    if (!all.length) return void e.preventDefault();
    const first = all[0], last = all[all.length - 1];
    const at = document.activeElement;
    if (e.shiftKey && (at === first || at === node || !node.contains(at))) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && (at === last || !node.contains(at))) {
      e.preventDefault();
      first.focus();
    }
  }
  node.addEventListener("keydown", keydown);
  return {
    destroy() {
      node.removeEventListener("keydown", keydown);
      for (const el of made) el.removeAttribute("inert");
    },
  };
}
