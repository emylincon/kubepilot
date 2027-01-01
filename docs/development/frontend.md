# Frontend Development

The React application in `frontend/` owns presentation, user interaction and the approval UI (see
[ADR 0001](../decisions/0001-service-boundaries.md)). It currently provides a dark-first application
shell with routed navigation, cluster and namespace selectors, a connection status, an
[overview dashboard](#overview-dashboard) and a [clusters view](#clusters-view). These use the
Kubernetes service; every other section still renders a placeholder page.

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
The frontend reads no environment variables yet.

This server does not proxy `/api/v1`, so the top bar shows "Disconnected" and the page shows a
cluster load error, even when the backend services are running. Navigation still works. To use the
selectors and data views with a real cluster, run the [full stack](#backend-access) instead.

To preview the production build:

```bash
npm --prefix frontend run build
npm --prefix frontend run preview
```

## Structure

| Path                                   | Purpose                                               |
| -------------------------------------- | ----------------------------------------------------- |
| `src/main.tsx`                         | Mounts the application inside `BrowserRouter`         |
| `src/App.tsx`                          | Defines the routes inside `ClusterScopeProvider`      |
| `src/components/layout/AppLayout.tsx`  | Top bar, primary navigation and main content region   |
| `src/components/layout/navigation.ts`  | Section labels, paths, icons and coming-soon flags    |
| `src/components/common/`               | Shared loading, empty, error and status components    |
| `src/hooks/ClusterScopeProvider.tsx`   | Loads clusters and namespaces; syncs scope to the URL |
| `src/hooks/useClusterScope.ts`         | Hook and types for reading and changing the scope     |
| `src/hooks/useOverviewData.ts`         | Loads nodes, workload health and events for Overview  |
| `src/hooks/useNodesPage.ts`            | Loads one page of nodes at a time for Clusters        |
| `src/pages/OverviewPage.tsx`           | Overview dashboard                                    |
| `src/pages/ClustersPage.tsx`           | Clusters, nodes and namespaces view                   |
| `src/pages/SectionPlaceholderPage.tsx` | Shared page for sections that are not built yet       |
| `src/services/apiClient.ts`            | HTTP client: timeout, cancellation and `ApiError`     |
| `src/services/kubernetesService.ts`    | One typed function per Kubernetes service endpoint    |
| `src/types/kubernetes.ts`              | Types matching the Kubernetes service OpenAPI file    |
| `src/index.css`                        | Loads Tailwind CSS and sets the dark colour scheme    |
| `src/test/setup.ts`                    | Adds DOM matchers and cleans up after each test       |
| `vite.config.ts`                       | Configures the React and Tailwind plugins, and Vitest |

Tailwind CSS 4 runs through its Vite plugin, so there is no `tailwind.config.js` or PostCSS
configuration.

## Routing and navigation

`react-router-dom` handles routing in the browser. `NAVIGATION_ITEMS` in `navigation.ts` defines
both the sidebar links and the routes:

| Section         | Path              | Current page             |
| --------------- | ----------------- | ------------------------ |
| Overview        | `/`               | `OverviewPage`           |
| Clusters        | `/clusters`       | `ClustersPage`           |
| Workloads       | `/workloads`      | Placeholder              |
| AI Assistant    | `/ai-assistant`   | Placeholder, coming soon |
| Incidents       | `/incidents`      | Placeholder, coming soon |
| Logs and Events | `/logs-events`    | Placeholder              |
| Knowledge Base  | `/knowledge-base` | Placeholder, coming soon |
| Settings        | `/settings`       | Placeholder, coming soon |

Unknown paths redirect to Overview. Sidebar links and this redirect keep the URL search parameters,
so the selected scope is not lost. Use `useLocation().search` in the same way when you add links
between views.

To add a section, add an entry to `NAVIGATION_ITEMS` and to `SECTIONS` in `App.test.tsx`. `App.tsx`
renders `OverviewPage` at `/`, `ClustersPage` at `/clusters` and `SectionPlaceholderPage` for every
other entry, so change its route mapping when you add a real page.

## Cluster and namespace scope

`ClusterScopeProvider` shares the selected cluster and namespace with every view. The URL holds the
selection, so it survives a reload and can be shared as a link:

```text
/workloads?cluster=local&namespace=payments
```

- **`cluster`:** a `cluster_id` from `/api/v1/clusters`. If it is absent or unknown, the first
  cluster is used and the URL is not changed.
- **`namespace`:** a namespace name. If it is absent, the scope is "All namespaces" and
  `selectedNamespace` is an empty string.

Read the scope with `useClusterScope`, not directly from the URL:

```tsx
const { selectedClusterId, selectedNamespace } = useClusterScope();
```

The hook also returns the available options, setters, loading flags, errors, retry functions and
`connectionStatus`. It throws an error when used outside the provider. Selector changes replace the
current browser history entry, so the Back button does not step through earlier selections.

The top bar shows the connection status as text:

| Status         | Meaning                                                                              |
| -------------- | ------------------------------------------------------------------------------------ |
| `Connecting`   | The cluster request is pending                                                       |
| `Connected`    | The selected cluster reports `connected`                                             |
| `Disconnected` | The request failed, returned no clusters, or the cluster does not report `connected` |

A failed cluster or namespace request shows an error with a **Retry** button above the page content.
Cluster connection status is refreshed every 30 seconds while the browser tab is visible, keeping
the last known cluster list if a background refresh fails. The namespace selector fetches pages of
up to 500 namespaces (capped at 10 pages) and renders an explicit `(not in list)` option when the
URL specifies a namespace that is not in the loaded list so it remains visible and clearable. See
[the scope data flow](../architecture/data-flows.md#frontend-cluster-and-namespace-scope) for the
request sequence.

Current limitations:

- Changing the cluster keeps the selected namespace, even if the new cluster does not have it. The
  Kubernetes service currently supports one cluster, and namespace requests do not include the
  cluster ID.

## Overview dashboard

`OverviewPage` combines the shared scope with the hooks in `useOverviewData.ts`:

| Section              | Source                                                        | Scope              |
| -------------------- | ------------------------------------------------------------- | ------------------ |
| Cluster summary      | `useClusterScope`, and `useClusterNodes` for the node counts  | Whole cluster      |
| Workload summary     | `useWorkloadHealth`, from `/api/v1/workloads/health`          | Selected namespace |
| Recent activity      | `useRecentEvents`, the newest 20 events from `/api/v1/events` | Selected namespace |
| Resource utilisation | None; labelled "Pending Phase 4"                              | n/a                |
| Incident summary     | None; labelled "Pending Phase 5"                              | n/a                |

The two pending sections contain no metrics. Do not add sample values to them.

Each hook returns its own loading flag, error and `retry` function, so one failed request does not
hide the other sections. A failed node request leaves the cluster name, version and namespace count
visible and marks both node counts "Unavailable". If the cluster list itself fails to load, the
sections say that their data is unavailable, and the **Retry** button is in the error above the
page.

Workload counts use the Kubernetes service's
[health classification](kubernetes-service.md#workload-health), not pod phases such as `Running` or
`Pending`.

Current limitations:

- Node counts, workload health and events load when the page opens, when the scope changes or on
  **Retry**. Only the cluster details and connection status refresh every 30 seconds.
- Node and namespace counts cover at most 10 pages of 500 items. Beyond that, the total is marked
  `(truncated)`, and the healthy node count covers only the loaded nodes.

See [the overview data flow](../architecture/data-flows.md#frontend-overview-dashboard) for the
request sequence.

## Clusters view

`ClustersPage` shows three sections:

| Section    | Source                                         | Contents                                                       |
| ---------- | ---------------------------------------------- | -------------------------------------------------------------- |
| Clusters   | `useClusterScope`                              | Name, ID, Kubernetes version, connection status, switch button |
| Nodes      | `useNodesPage`, 20 per page of `/api/v1/nodes` | Name, readiness and health, roles, kubelet version             |
| Namespaces | `useClusterScope`                              | Name, status, select button                                    |

Switching the cluster or selecting a namespace changes the
[shared scope](#cluster-and-namespace-scope), so the top bar, the URL and every other view follow.
**All namespaces** clears the namespace filter. Nodes are cluster-scoped, so the filter does not
affect them.

The API returns only a `next_cursor`, so `useNodesPage` remembers the cursors it has visited to
support **Previous**. Changing the cluster returns to page 1, and **Retry** repeats the page that
failed. Cordoned nodes are also labelled `SchedulingDisabled`.

Each section has its own loading, empty and error states. If a background cluster refresh fails, the
last known clusters stay visible below the error.

Current limitations:

- Nodes load when the page opens, when the cluster or page changes, or on **Retry**. They are not
  polled.
- The table shows the page number but not the total, because the API does not return one.
- The namespace list has the same limit as the namespace selector, and is marked
  `(Showing partial list)` when it is incomplete.
- Cluster and namespace errors appear twice: above the page content and in their own section.

See [the clusters view data flow](../architecture/data-flows.md#frontend-clusters-view) for the
request sequence.

## Backend access

The browser reaches both services through a single origin, the Nginx reverse proxy (see
[ADR 0004](../decisions/0004-nginx-reverse-proxy-and-routing.md)). `make dev` serves the production
build of the frontend and the API together at `http://localhost:3000`; see
[local stack development](local-stack.md) for the routes. That build has no hot reload, so rerun
`make dev` to pick up source changes.

The Vite server started by `make dev-frontend` has no development proxy configured, so `/api/v1`
requests to it return 404 instead of reaching the services. Keep all HTTP calls in `src/services/`,
use relative `/api/v1` URLs and do not call either service's port directly.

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
