// Turns the design system's tokens.json, the one source of design values, into CSS: one custom
// property per token (--ink, --space-4, --status-reply-bg, --control-m, --sidebar-width), --font-<family>, and per type style
// its properties (--body-size) and a class (.t-body). Vite runs it at build time.

interface Token {
  name: string;
  value: string;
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
  const classes: string[] = [];
  for (const [key, family] of Object.entries(t)) {
    const list = (family as { tokens?: Token[] } | null)?.tokens;
    if (key === "type" || !Array.isArray(list)) continue;
    for (const tok of list) vars.push(`--${dash(tok.name)}:${ref(tok.value)};`);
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
  return `:root{${vars.join("")}}\n${classes.join("\n")}\n`;
}
