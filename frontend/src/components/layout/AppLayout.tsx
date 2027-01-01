import { NavLink, Outlet, useLocation } from 'react-router-dom';

import { useClusterScope, type ConnectionStatus } from '../../hooks/useClusterScope';
import { ErrorState } from '../common/ErrorState';
import { NAVIGATION_ITEMS } from './navigation';

const NAV_LINK_BASE_CLASS =
  'flex w-full items-center justify-between gap-2 rounded-md px-3 py-2 text-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-sky-400';

const SELECT_CLASS =
  'rounded-md border border-slate-700 bg-slate-800 px-2.5 py-1.5 text-sm font-medium text-slate-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-sky-400 disabled:cursor-not-allowed disabled:opacity-60';

const CONNECTION_STATUS_CONFIG: Record<
  ConnectionStatus,
  { label: string; badgeClass: string; dotClass: string }
> = {
  connecting: {
    label: 'Connecting',
    badgeClass: 'border-slate-600/60 bg-slate-800 text-slate-300',
    dotClass: 'bg-slate-400',
  },
  connected: {
    label: 'Connected',
    badgeClass: 'border-emerald-500/40 bg-emerald-950/50 text-emerald-300',
    dotClass: 'bg-emerald-400',
  },
  disconnected: {
    label: 'Disconnected',
    badgeClass: 'border-rose-500/40 bg-rose-950/50 text-rose-300',
    dotClass: 'bg-rose-400',
  },
};

/**
 * Dark-first SRE operations dashboard layout shell with a top context bar
 * (cluster selector, namespace selector, connection status), primary sidebar
 * navigation, and main content region.
 */
export function AppLayout() {
  const location = useLocation();
  const {
    clusters,
    selectedClusterId,
    setSelectedClusterId,
    isLoadingClusters,
    clustersError,
    retryClusters,
    namespaces,
    isNamespacesTruncated,
    selectedNamespace,
    setSelectedNamespace,
    isLoadingNamespaces,
    namespacesError,
    retryNamespaces,
    connectionStatus,
  } = useClusterScope();

  const statusConfig = CONNECTION_STATUS_CONFIG[connectionStatus];
  const isSelectedNamespaceListed = namespaces.some(({ name }) => name === selectedNamespace);

  return (
    <div className="flex min-h-screen flex-col bg-slate-950 text-slate-100">
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:top-3 focus:left-3 focus:z-50 focus:rounded-md focus:bg-sky-500 focus:px-3 py-2 focus:text-sm focus:font-semibold focus:text-slate-950 focus:outline-2 focus:outline-offset-2 focus:outline-sky-300"
      >
        Skip to main content
      </a>
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-slate-800 bg-slate-900 px-6 py-3">
        <div className="flex items-center gap-3">
          <span className="text-lg font-semibold tracking-tight text-slate-50">KubePilot</span>
          <span className="rounded border border-slate-700 bg-slate-800 px-2 py-0.5 text-xs font-medium text-slate-300">
            Operations
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-4 text-sm text-slate-300">
          <div className="flex items-center gap-2">
            <label htmlFor="cluster-selector" className="text-slate-400">
              Cluster
            </label>
            <select
              id="cluster-selector"
              value={selectedClusterId}
              onChange={(event) => {
                setSelectedClusterId(event.target.value);
              }}
              disabled={isLoadingClusters || clusters.length === 0}
              className={SELECT_CLASS}
            >
              {isLoadingClusters ? (
                <option value="">Loading clusters…</option>
              ) : clusters.length === 0 ? (
                <option value="">No clusters</option>
              ) : (
                clusters.map((cluster) => (
                  <option key={cluster.cluster_id} value={cluster.cluster_id}>
                    {cluster.name}
                  </option>
                ))
              )}
            </select>
          </div>

          <div className="flex items-center gap-2">
            <label htmlFor="namespace-selector" className="text-slate-400">
              Namespace
            </label>
            <select
              id="namespace-selector"
              value={selectedNamespace}
              onChange={(event) => {
                setSelectedNamespace(event.target.value);
              }}
              disabled={isLoadingNamespaces}
              aria-describedby={isNamespacesTruncated ? 'namespace-truncation-notice' : undefined}
              className={SELECT_CLASS}
            >
              {isLoadingNamespaces ? (
                <option value="">Loading namespaces…</option>
              ) : (
                <>
                  <option value="">All namespaces</option>
                  {selectedNamespace !== '' && !isSelectedNamespaceListed ? (
                    <option value={selectedNamespace}>{selectedNamespace} (not in list)</option>
                  ) : null}
                  {namespaces.map((namespace) => (
                    <option key={namespace.name} value={namespace.name}>
                      {namespace.name}
                    </option>
                  ))}
                </>
              )}
            </select>
            {isNamespacesTruncated ? (
              <span id="namespace-truncation-notice" className="text-xs text-amber-300">
                List truncated
              </span>
            ) : null}
          </div>

          <div
            role="status"
            className={`flex items-center gap-2 rounded-full border px-3 py-1 text-xs font-medium ${statusConfig.badgeClass}`}
          >
            <span className="sr-only">Cluster connection: </span>
            <span className={`h-2 w-2 rounded-full ${statusConfig.dotClass}`} aria-hidden="true" />
            <span>{statusConfig.label}</span>
          </div>
        </div>
      </header>

      <div className="flex flex-1 flex-col md:flex-row">
        <aside className="w-full border-b border-slate-800 bg-slate-900/60 p-4 md:w-64 md:border-r md:border-b-0">
          <nav aria-label="Primary">
            <ul className="space-y-1">
              {NAVIGATION_ITEMS.map((item) => {
                const Icon = item.icon;
                return (
                  <li key={item.path}>
                    <NavLink
                      to={{ pathname: item.path, search: location.search }}
                      end={item.path === '/'}
                      className={({ isActive }) =>
                        isActive
                          ? `${NAV_LINK_BASE_CLASS} border-l-2 border-sky-400 bg-slate-800 font-semibold text-sky-400`
                          : `${NAV_LINK_BASE_CLASS} border-l-2 border-transparent font-medium text-slate-300 hover:bg-slate-800/70 hover:text-slate-100`
                      }
                    >
                      <span className="flex items-center gap-2.5">
                        <Icon className="h-4 w-4 shrink-0" aria-hidden="true" />
                        <span>{item.label}</span>
                      </span>
                      {item.isComingSoon ? (
                        <span className="rounded border border-slate-700 bg-slate-800/80 px-1.5 py-0.5 text-[10px] font-medium text-slate-400">
                          Coming soon
                        </span>
                      ) : null}
                    </NavLink>
                  </li>
                );
              })}
            </ul>
          </nav>
        </aside>

        <main id="main-content" tabIndex={-1} className="flex-1 space-y-6 p-6 focus:outline-none">
          {clustersError !== null ? (
            <ErrorState
              title="Failed to load clusters"
              message={clustersError.message}
              code={clustersError.code}
              requestId={clustersError.requestId}
              onRetry={retryClusters}
            />
          ) : null}

          {namespacesError !== null ? (
            <ErrorState
              title="Failed to load namespaces"
              message={namespacesError.message}
              code={namespacesError.code}
              requestId={namespacesError.requestId}
              onRetry={retryNamespaces}
            />
          ) : null}

          <Outlet />
        </main>
      </div>
    </div>
  );
}
