# Fluyo web app

The web mail: Svelte 5, Vite and TypeScript, as a single-page app. `make web` builds it into
`internal/web/dist`, which the `fluyo` binary embeds; `fluyo serve` serves it at `/`. How the
login works is in [Architecture](../docs/architecture.md#web-app-and-web-login).

## Set up

Node's version is in [`.nvmrc`](.nvmrc) (`nvm use`); the lockfile pins every package.

```sh
npm --prefix web ci
```

## Run it

Against a `fluyo serve` on port 8080 that sends the login back to the Vite dev server:

```sh
fluyo serve --server https://mail.fluyo.test:31443 --public-url http://127.0.0.1:5173
npm --prefix web run dev
```

Open `http://127.0.0.1:5173`. Vite sends `/api` and `/auth` to port 8080, so the session cookie
belongs to the dev server's origin.

## Check it

| Command | What it does |
| --- | --- |
| `make web-check` | ESLint, `svelte-check`, the Vitest unit tests and the token check |
| `make web-e2e` | Builds the app and runs the Playwright test (Chromium) with the API stubbed |
| `npm --prefix web run budget` | After a build: the gzipped JS and CSS of the Inbox, at most 100 KB |

`make check` runs the web checks next to the Go checks; CI also runs the budget and the browser
test.

## Design values come from tokens.json

[`src/design/tokens.json`](src/design/tokens.json) is the design system's file, copied unchanged.
Vite turns it into CSS custom properties at build time (`virtual:tokens.css`, from
[`src/design/tokens.ts`](src/design/tokens.ts)): `--ink`, `--space-4`, `--radius-card`,
`--status-reply-bg`, `--font-sans`, and per type style `--body-size` and the class `.t-body`.

Code uses them by name. Layout dimensions of the canvas that tokens.json does not hold (the
sidebar width, avatar and control sizes, the phone breakpoint) live in
[`src/design/layout.css`](src/design/layout.css). `scripts/check-tokens.js` fails on a literal
colour, size, duration or curve anywhere else in `src/`, and on a `var(--name)` neither file
defines. A new design value goes into the design system first, as [design.md](../docs/design.md)
describes.
