// Fails when web/src carries a design value of its own: a colour, a size, a duration or a curve.
// Design values come from tokens.json (as var(--name)), sizes included. It also fails on
// var(--name) for a name neither tokens.json nor design/layout.css defines, so a typo shows here and
// not as a missing colour in the browser, and on a media query width other than
// layout.breakpoint-phone, which media queries repeat literally.
import { readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../src", import.meta.url));
// tokens.ts writes the CSS from tokens.json, so it names variables by pattern.
const allowed = new Set(["design/tokens.json", "design/tokens.ts", "design/layout.css"]);

const rules = [
  [/#[0-9a-f]{3}(?:[0-9a-f]{3}(?:[0-9a-f]{2})?)?\b(?![-\w])/i, "a literal colour"],
  [/\b(?:rgba?|hsla?|oklch|oklab|lab|lch)\(/, "a literal colour"],
  [/cubic-bezier\(|(?<![-\w])ease(?:-in|-out|-in-out)?\b(?![-\w])|\blinear\b(?=\s*[;,)])/, "a literal easing"],
  [/(?<![\w.-])\d*\.?\d+(?:px|rem|em|pt|vw|ms|s)\b/, "a literal size or duration"],
];

/** Problems in one file's text, as [line, message]. */
export function problems(text, defined) {
  const out = [];
  text.split("\n").forEach((line, i) => {
    const code = line.replace(/\/\/.*$|\/\*.*?\*\/|<!--.*?-->/g, "");
    for (const [re, what] of rules) {
      const m = code.match(re);
      if (m) out.push([i + 1, `${what}: ${m[0]}`]);
    }
    for (const m of code.matchAll(/var\(--([\w-]+)/g)) {
      if (!defined.has(m[1])) out.push([i + 1, `var(--${m[1]}) is not a token or layout dimension`]);
    }
  });
  return out;
}

/** Media query widths in one file's text that differ from the layout.breakpoint-phone token. */
export function breakpointProblems(text, tokens) {
  const phone = tokens.layout.tokens.find((t) => t.name === "breakpoint-phone").value;
  const out = [];
  text.split("\n").forEach((line, i) => {
    if (!line.includes("@media")) return;
    for (const m of line.matchAll(/(?:max|min)-width:\s*([^)\s]+)/g)) {
      if (m[1] !== phone) out.push([i + 1, `media query width ${m[1]} is not layout.breakpoint-phone (${phone})`]);
    }
  });
  return out;
}

/** Tokens that hold a colour (a shadow too) with one value: each needs {light, dark}. A reference follows its target. */
export function missingDark(tokens) {
  const colour = /#[0-9a-f]{3,8}\b|\b(?:rgba?|hsla?|oklch|oklab|lab|lch)\(/i;
  const out = [];
  for (const [key, family] of Object.entries(tokens)) {
    if (key === "type" || !Array.isArray(family?.tokens)) continue;
    for (const t of family.tokens) {
      const v = t.value;
      if (typeof v === "string" ? colour.test(v) : !v?.light || !v?.dark) out.push(t.name);
    }
  }
  return out;
}

/** Every custom property tokens.json and layout.css define. */
export function definedNames(tokens, layoutCSS) {
  const names = new Set();
  for (const [key, family] of Object.entries(tokens)) {
    if (key !== "type" && Array.isArray(family?.tokens)) family.tokens.forEach((t) => names.add(t.name.replaceAll(".", "-")));
  }
  for (const f of Object.keys(tokens.type.families)) names.add(`font-${f}`);
  for (const g of tokens.type.groups) for (const s of g.styles) for (const p of ["size", "line", "weight", "tracking"]) names.add(`${s.name}-${p}`);
  for (const m of layoutCSS.matchAll(/--([\w-]+)\s*:/g)) names.add(m[1]);
  return names;
}

function files(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? files(join(dir, e.name)) : /\.(svelte|ts|css|js)$/.test(e.name) && !/\.test\.ts$/.test(e.name) ? [join(dir, e.name)] : [],
  );
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const tokens = JSON.parse(readFileSync(join(root, "design/tokens.json"), "utf8"));
  const defined = definedNames(tokens, readFileSync(join(root, "design/layout.css"), "utf8"));
  let n = 0;
  for (const name of missingDark(tokens)) {
    console.error(`web/src/design/tokens.json: ${name} has no dark value; give it {"light": …, "dark": …}`);
    n++;
  }
  for (const f of files(root)) {
    const rel = relative(root, f);
    const text = readFileSync(f, "utf8");
    const found = breakpointProblems(text, tokens);
    if (!allowed.has(rel)) found.push(...problems(text, defined));
    for (const [line, msg] of found) {
      console.error(`web/src/${rel}:${line}: ${msg}`);
      n++;
    }
  }
  if (n) {
    console.error(`\n${n} problem(s): use a token (var(--name)) for a design value, and give every colour its dark value.`);
    process.exit(1);
  }
  console.log("tokens: every design value in web/src comes from tokens.json, every colour has a dark value, and the phone breakpoint matches its token");
}
