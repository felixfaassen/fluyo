# Fluyo web app

The web mail: Svelte 5, Vite and TypeScript, as a single-page app. `make web` builds it into
`internal/web/dist`, which the `fluyo` binary embeds; `fluyo serve` serves it at `/`. How the
login works is in [Architecture](../docs/architecture.md#web-app-and-web-login).

## Set up

Node's version is in [`.nvmrc`](.nvmrc) (`nvm use`); the lockfile pins every package.

```sh
npm --prefix web ci --include=dev
```

`--include=dev` installs the dev dependencies (Vite, svelte-check and the other checks) even when
your npm config sets `omit=dev` or `NODE_ENV=production`.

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
| `make web-check` | Builds the app, then ESLint, `svelte-check`, the Vitest unit tests, the token check and the page-load budget (the gzipped JS and CSS of the Inbox, at most 120 KB) |
| `make web-e2e` | Builds the app, installs Chromium for Playwright when it is missing, and runs the Playwright test with the API stubbed |

`make check` runs the web checks and the browser test next to the Go checks. On Linux, Chromium
needs system libraries: on Debian and Ubuntu install them once with
`npx --prefix web playwright install-deps chromium` (as root); elsewhere, install the libraries
Playwright lists with the distribution's package manager.

The browser test serves the build on a free port that `make web-e2e` picks, or on `E2E_PORT` when
it is set (4173 for a bare `npm --prefix web run e2e`). A port already in use fails the run.

## Design values come from tokens.json

[`src/design/tokens.json`](src/design/tokens.json) is the design system's file, copied unchanged.
Vite turns it into CSS custom properties at build time (`virtual:tokens.css`, from
[`src/design/tokens.ts`](src/design/tokens.ts)): `--ink`, `--space-4`, `--radius-card`,
`--status-reply-bg`, `--control-m`, `--sidebar-width`, `--font-sans`, and per type style
`--body-size` and the class `.t-body`.

Code uses them by name. Sizes live in tokens.json too: control, avatar and icon sizes in the `size`
group, column widths and the phone breakpoint in the `layout` group.
[`src/design/layout.css`](src/design/layout.css) holds only the phone layout, whose media query
repeats `layout.breakpoint-phone` literally because CSS variables do not work there.
`scripts/check-tokens.js` fails on a literal colour, size, duration or curve anywhere else in
`src/`, on a `var(--name)` that neither file defines, and on a media query width other than the
breakpoint token. A new design value goes into the design system first, as [design.md](../docs/design.md)
describes.
