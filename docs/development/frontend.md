# Frontend Development

The React application in `frontend/` owns presentation, user interaction and the approval UI (see
[ADR 0001](../decisions/0001-service-boundaries.md)). It is currently a scaffold: a dark-first
layout shell with placeholder navigation. A typed Kubernetes API client and shared state components
exist, but no view uses them yet, so the running application makes no API calls. The cluster,
namespace and "Disconnected" values in the top bar are static placeholders.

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
| `src/components/common/`              | Shared loading, empty, error and status components    |
| `src/services/apiClient.ts`           | HTTP client: timeout, cancellation and `ApiError`     |
| `src/services/kubernetesService.ts`   | One typed function per Kubernetes service endpoint    |
| `src/types/kubernetes.ts`             | Types matching the Kubernetes service OpenAPI file    |
| `src/index.css`                       | Loads Tailwind CSS and sets the dark colour scheme    |
| `src/test/setup.ts`                   | Adds DOM matchers and cleans up after each test       |
| `vite.config.ts`                      | Configures the React and Tailwind plugins, and Vitest |

Navigation uses component state, not a router, so sections have no URLs and a page reload returns to
Overview. To add a section, update `NAVIGATION_SECTIONS` in `AppLayout.tsx` and the expected list in
`App.test.tsx`.

Tailwind CSS 4 runs through its Vite plugin, so there is no `tailwind.config.js` or PostCSS
configuration.

## Backend access

The browser reaches both services through a single origin, the Nginx reverse proxy (see
[ADR 0004](../decisions/0004-nginx-reverse-proxy-and-routing.md)). `make dev` serves the production
build of the frontend and the API together at `http://localhost:3000`; see
[local stack development](local-stack.md) for the routes. That build has no hot reload, so rerun
`make dev` to pick up source changes.

The Vite server started by `make dev-frontend` has no development proxy configured, so `/api/v1`
requests to it do not reach the services. Keep all HTTP calls in `src/services/`, use relative
`/api/v1` URLs and do not call either service's port directly.

### Kubernetes API client

Call the functions in `src/services/kubernetesService.ts` rather than `fetch`. Each accepts optional
`RequestOptions`: `signal` to cancel the request, `timeoutMs` (15 seconds by default) and
`requestId`, which is sent as `X-Request-ID`.

```ts
const page = await listPods({ namespace: 'payments', limit: 50 }, { signal: controller.signal });
```

List functions, except `listClusters`, return one page. To get the next page, pass `next_cursor`
back as `cursor` until it is absent.

Failed requests throw an `ApiError` with `status`, `code`, `message` and, when the server supplies
one, `requestId` (from the structured error or the `X-Request-ID` response header). Use `isApiError`
to narrow a caught value. API errors keep the `code` from the
[OpenAPI specification](../../contracts/openapi/kubernetes-service.yaml); the client adds these:

| Code               | `status`    | Cause                                                     |
| ------------------ | ----------- | --------------------------------------------------------- |
| `http_error`       | HTTP status | Error response without the structured error format        |
| `invalid_response` | HTTP status | Successful response with a body that is not valid JSON    |
| `timeout`          | 0           | No complete response within `timeoutMs`                   |
| `aborted`          | 0           | The caller's `signal` was aborted; usually safe to ignore |
| `network_error`    | 0           | The server could not be reached                           |

The client does not retry requests or check successful responses against the types at runtime. The
types are maintained by hand, so update `src/types/kubernetes.ts` in the same change as the OpenAPI
specification.

## Shared state components

Use the components in `src/components/common/` so that every data view handles its states
consistently:

| Component      | Use for                                                                           |
| -------------- | --------------------------------------------------------------------------------- |
| `LoadingState` | A pending request; announced politely to screen readers                           |
| `EmptyState`   | A successful request with no results; accepts an optional action                  |
| `ErrorState`   | A failed request; announced as an alert, with optional code, request ID and retry |
| `StatusBadge`  | `healthy`, `degraded`, `unhealthy` or `unknown` health; always shows a text label |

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
need the [Kubernetes service](kubernetes-service.md) and [AI service](ai-service.md) toolchains, and
`make test` also runs the [infrastructure tests](local-stack.md#test-and-validate).

The `test` workflow in `.github/workflows/test.yml` runs all of these checks on pull requests and on
pushes to `main`, and [builds the frontend image](local-stack.md#test-and-validate). The separate
`pre-commit` workflow also runs ESLint, Prettier and the type check. `make lint` does not run
Prettier, so run `npm run format:check` before pushing.
