// The appearance a person chose: light, dark, or the device's own setting (system, the default).
// It is kept on this device in localStorage; public/theme.js applies it before the first paint,
// with the same key and values, so a page never shows the wrong mode first.

export type Appearance = "light" | "dark" | "system";
export const appearanceKey = "fluyo-appearance";

type Root = { dataset: DOMStringMap };

/** The saved choice; system when there is none, or storage is off. */
export function readAppearance(store: Pick<Storage, "getItem"> | undefined = globalThis.localStorage): Appearance {
  try {
    const v = store?.getItem(appearanceKey);
    return v === "light" || v === "dark" ? v : "system";
  } catch {
    return "system";
  }
}

/** Light and dark set data-theme on the root element; system leaves it to prefers-color-scheme. */
export function applyAppearance(a: Appearance, root: Root = document.documentElement) {
  if (a === "system") delete root.dataset.theme;
  else root.dataset.theme = a;
}

/** Saves the choice on this device and applies it now. */
export function saveAppearance(a: Appearance, store: Pick<Storage, "setItem" | "removeItem"> | undefined = globalThis.localStorage, root?: Root) {
  try {
    if (a === "system") store?.removeItem(appearanceKey);
    else store?.setItem(appearanceKey, a);
  } catch {
    // Storage off (a private window): the choice holds until the page closes.
  }
  applyAppearance(a, root);
}
