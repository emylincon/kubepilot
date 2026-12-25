# Frontend Development

The React application in `frontend/` owns presentation, user interaction and the approval UI (see
[ADR 0001](../decisions/0001-service-boundaries.md)). It is currently a scaffold: a dark-first
layout shell with placeholder navigation. It makes no API calls, and the cluster, namespace and
"Disconnected" values in the top bar are static placeholders.

## Prerequisites

- Node.js 22, the version used in CI
- `npm`, which is included with Node.js

## Run locally

From the repository root, install the locked dependencies once, and again whenever
`package-lock.json` changes:

```bash
npm --prefix frontend ci
```

Then start the development server:

```bash
make dev-frontend
```

Open `http://localhost:5173`. If that port is in use, Vite selects another one and prints the URL.
The backend services do not need to be running, and the frontend reads no environment variables yet.

To preview the production build:

```bash
npm --prefix frontend run build
npm --prefix frontend run preview
```

## Structure

| Path                                  | Purpose                                               |
| ------------------------------------- | ----------------------------------------------------- |
| `src/main.tsx`                        | Mounts the application                                |
| `src/App.tsx`                         | Holds the active section and renders its placeholder  |
| `src/components/layout/AppLayout.tsx` | Top bar, primary navigation and main content region   |
| `src/index.css`                       | Loads Tailwind CSS and sets the dark colour scheme    |
| `src/test/setup.ts`                   | Adds DOM matchers and cleans up after each test       |
| `vite.config.ts`                      | Configures the React and Tailwind plugins, and Vitest |

Navigation uses component state, not a router, so sections have no URLs and a page reload returns to
Overview. To add a section, update `NAVIGATION_SECTIONS` in `AppLayout.tsx` and the expected list in
`App.test.tsx`.

Tailwind CSS 4 runs through its Vite plugin, so there is no `tailwind.config.js` or PostCSS
configuration.

## Backend access

The browser will reach both services through a single API origin (see
[ADR 0002](../decisions/0002-thin-reverse-proxy-and-sse.md)). The reverse proxy does not exist yet;
choosing one belongs to [#7](https://github.com/emylincon/kubepilot/issues/7). Vite has no
development proxy configured. When API calls are added, keep them in `src/services/` and do not call
either service's port directly.

## Test and validate

Run the checks from `frontend/`:

```bash
npm run lint
npm run typecheck
npm run format:check
npm run test
npm run build
```

`npm run build` does not check types, so run `npm run typecheck` as well. Use `npm run test:watch`
to rerun tests as files change, and `npm run format` to format files with Prettier.

From the repository root, `make lint`, `make test` and `make build` include the frontend. They also
need the [Kubernetes service](kubernetes-service.md) and [AI service](ai-service.md) toolchains.

The `test` workflow in `.github/workflows/test.yml` runs the frontend tests and build on pull
requests and on pushes to `main`. ESLint, Prettier and the type check run in the separate
`pre-commit` workflow.
