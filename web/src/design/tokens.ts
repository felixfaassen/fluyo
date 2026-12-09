// Turns the design system's tokens.json, the one source of design values, into CSS: one custom
// property per token (--ink, --space-4, --status-reply-bg, --control-m, --sidebar-width), --font-<family>, and per type style
// its properties (--body-size) and a class (.t-body). Vite runs it at build time.
//
// A value {light, dark} has a value per mode. Light is on :root and on .mode-light, the surface of
// mail styled by its sender, which stays light. Dark applies under data-theme="dark" on the root
// element, and under prefers-color-scheme: dark unless the person chose light (data-theme="light").

interface Token {
  name: string;
  value: string | { light: string; dark: string };
}
interface TypeStyle {
  name: string;
  fontSize: string;
  lineHeight: number;
  fontWeight: number;
  letterSpacing?: string;
}
export interface Tokens {
  type: {
    families: Record<string, string>;
    groups: { family: string; styles: TypeStyle[] }[];
  };
  [family: string]: unknown;
}

const dash = (name: string) => name.replaceAll(".", "-");

// A value may name another token as {name}.
const ref = (v: string) => v.replace(/\{([^}]+)\}/g, (_, n: string) => `var(--${dash(n)})`);

export function tokensCSS(t: Tokens): string {
  const vars: string[] = [];
  const dark: string[] = [];
  const pinned: string[] = []; // what .mode-light repeats: every value that differs per mode, and the references to them
  const classes: string[] = [];
  for (const [key, family] of Object.entries(t)) {
    const list = (family as { tokens?: Token[] } | null)?.tokens;
    if (key === "type" || !Array.isArray(list)) continue;
    for (const tok of list) {
      const v = tok.value;
      const light = `--${dash(tok.name)}:${ref(typeof v === "string" ? v : v.light)};`;
      vars.push(light);
      if (typeof v !== "string") dark.push(`--${dash(tok.name)}:${ref(v.dark)};`);
      if (typeof v !== "string" || v.includes("{")) pinned.push(light);
    }
  }
  for (const [name, stack] of Object.entries(t.type.families)) vars.push(`--font-${name}:${stack};`);
  for (const group of t.type.groups) {
    for (const s of group.styles) {
      const p = `--${s.name}`;
      vars.push(
        `${p}-size:${s.fontSize};`,
        `${p}-line:${s.lineHeight};`,
        `${p}-weight:${s.fontWeight};`,
        `${p}-tracking:${s.letterSpacing ?? "normal"};`,
      );
      classes.push(
        `.t-${s.name}{font-family:var(--font-${group.family});font-size:var(${p}-size);` +
          `line-height:var(${p}-line);font-weight:var(${p}-weight);letter-spacing:var(${p}-tracking)}`,
      );
    }
  }
  const d = `color-scheme:dark;${dark.join("")}`;
  return (
    `:root{color-scheme:light;${vars.join("")}}\n` +
    `:root[data-theme=dark]{${d}}\n` +
    `@media (prefers-color-scheme: dark){:root:not([data-theme=light]){${d}}}\n` +
    `.mode-light{color-scheme:light;${pinned.join("")}}\n` +
    `${classes.join("\n")}\n`
  );
}
