import { useEffect } from 'react';

import { EmptyState } from '../components/common/EmptyState';
import { ErrorState } from '../components/common/ErrorState';
import { LoadingState } from '../components/common/LoadingState';
import { StatusBadge, type StatusVariant } from '../components/common/StatusBadge';
import { useClusterScope, type ConnectionStatus } from '../hooks/useClusterScope';
import { useNodesPage } from '../hooks/useNodesPage';

const CONNECTION_STATUS_CONFIG: Record<
  ConnectionStatus,
  { label: string; badgeClass: string; dotClass: string }
> = {
  connecting: {
    label: 'Connecting',
    badgeClass: 'border-amber-500/40 bg-amber-950/50 text-amber-300',
    dotClass: 'bg-amber-400',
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

function getNamespaceStatusVariant(status: string): StatusVariant {
  const normalised = status.toLowerCase();
  if (normalised === 'active') {
    return 'healthy';
  }
  if (normalised === 'terminating') {
    return 'degraded';
  }
  return 'unknown';
}

function formatNodeRoles(roles: string[]): string {
  if (roles.length === 0) {
    return 'none';
  }
  return roles.join(', ');
}

/**
 * Clusters, nodes, and namespaces management view displaying configured
 * clusters with active switching, paginated node health, and namespace
 * quick-selection into the shared dashboard filter.
 */
export function ClustersPage() {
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

  const {
    nodes,
    pageNumber,
    hasPreviousPage,
    hasNextPage,
    isLoading: isLoadingNodes,
    error: nodesError,
    goToNextPage,
    goToPreviousPage,
    retry: retryNodes,
  } = useNodesPage(selectedClusterId, isLoadingClusters);

  useEffect(() => {
    document.title = 'Clusters · KubePilot';
  }, []);

  return (
    <div className="space-y-6">
      <div className="space-y-1">
        <h1 className="text-2xl font-semibold tracking-tight text-slate-50">Clusters</h1>
        <p className="text-sm text-slate-400">
          Inspect connected Kubernetes clusters, node readiness, and namespaces.
        </p>
      </div>

      <section
        aria-labelledby="clusters-heading"
        className="rounded-xl border border-slate-800 bg-slate-900/50 p-5"
      >
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          <h2 id="clusters-heading" className="text-base font-semibold text-slate-100">
            Clusters
          </h2>
        </div>

        {isLoadingClusters ? (
          <LoadingState message="Loading clusters..." />
        ) : clusters.length === 0 && clustersError !== null ? (
          <ErrorState
            title="Unable to load clusters"
            message={clustersError.message}
            code={clustersError.code}
            requestId={clustersError.requestId}
            onRetry={retryClusters}
          />
        ) : clusters.length === 0 ? (
          <EmptyState
            title="No clusters configured"
            description="No Kubernetes clusters were returned by the Kubernetes service."
          />
        ) : (
          <div className="space-y-4">
            {clustersError !== null && (
              <ErrorState
                title="Unable to refresh clusters"
                message={clustersError.message}
                code={clustersError.code}
                requestId={clustersError.requestId}
                onRetry={retryClusters}
              />
            )}

            <ul className="divide-y divide-slate-800/80 rounded-lg border border-slate-800">
              {clusters.map((cluster) => {
                const isActive = cluster.cluster_id === selectedClusterId;
                const statusKey: ConnectionStatus = isActive ? connectionStatus : cluster.status;
                const statusConfig = CONNECTION_STATUS_CONFIG[statusKey];

                return (
                  <li
                    key={cluster.cluster_id}
                    aria-current={isActive ? 'true' : undefined}
                    className={`flex flex-wrap items-center justify-between gap-4 px-4 py-3.5 ${
                      isActive ? 'bg-slate-800/40' : 'bg-slate-950/30'
                    }`}
                  >
                    <div className="min-w-0 space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="text-sm font-medium text-slate-100">{cluster.name}</span>
                        <span
                          className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium ${statusConfig.badgeClass}`}
                        >
                          <span
                            aria-hidden="true"
                            className={`h-1.5 w-1.5 rounded-full ${statusConfig.dotClass}`}
                          />
                          <span>{statusConfig.label}</span>
                        </span>
                        {isActive && (
                          <span className="rounded-full border border-sky-500/40 bg-sky-950/50 px-2 py-0.5 text-xs font-medium text-sky-300">
                            Active
                          </span>
                        )}
                      </div>
                      <div className="flex flex-wrap items-center gap-3 text-xs text-slate-400">
                        <span className="font-mono">{cluster.cluster_id}</span>
                        <span className="font-mono">{cluster.kubernetes_version}</span>
                      </div>
                    </div>

                    <div>
                      {isActive ? (
                        <span className="text-xs font-medium text-slate-400">Active cluster</span>
                      ) : (
                        <button
                          type="button"
                          onClick={() => {
                            setSelectedClusterId(cluster.cluster_id);
                          }}
                          className="rounded-md border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs font-medium text-slate-100 hover:bg-slate-800 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-sky-400"
                        >
                          Switch to {cluster.name}
                        </button>
                      )}
                    </div>
                  </li>
                );
              })}
            </ul>
          </div>
        )}
      </section>

      <section
        aria-labelledby="nodes-heading"
        className="rounded-xl border border-slate-800 bg-slate-900/50 p-5"
      >
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          <h2 id="nodes-heading" className="text-base font-semibold text-slate-100">
            Nodes
          </h2>
          {!isLoadingNodes && nodesError === null && nodes.length > 0 && (
            <span className="text-xs text-slate-400">Page {pageNumber}</span>
          )}
        </div>

        {isLoadingClusters || isLoadingNodes ? (
          <LoadingState message="Loading nodes..." />
        ) : selectedClusterId === '' ? (
          <p className="text-sm text-slate-400">Select a connected cluster to inspect its nodes.</p>
        ) : nodesError !== null ? (
          <ErrorState
            title="Unable to load nodes"
            message={nodesError.message}
            code={nodesError.code}
            requestId={nodesError.requestId}
            onRetry={retryNodes}
          />
        ) : nodes.length === 0 ? (
          <EmptyState
            title={pageNumber > 1 ? 'No nodes on this page' : 'No nodes found'}
            description={
              pageNumber > 1
                ? 'The node list may have changed. Go back to the previous page.'
                : 'No Kubernetes nodes were reported for the active cluster.'
            }
          />
        ) : (
          <div className="overflow-x-auto rounded-lg border border-slate-800">
            <table
              aria-labelledby="nodes-heading"
              className="min-w-full divide-y divide-slate-800 text-left text-sm"
            >
              <thead className="bg-slate-950/60 text-xs uppercase tracking-wider text-slate-400">
                <tr>
                  <th scope="col" className="px-4 py-3 font-medium">
                    Name
                  </th>
                  <th scope="col" className="px-4 py-3 font-medium">
                    Status
                  </th>
                  <th scope="col" className="px-4 py-3 font-medium">
                    Roles
                  </th>
                  <th scope="col" className="px-4 py-3 font-medium">
                    Version
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/80 bg-slate-950/20">
                {nodes.map((node) => (
                  <tr key={node.name} className="hover:bg-slate-800/30">
                    <td className="whitespace-nowrap px-4 py-3 font-mono text-xs text-slate-100">
                      {node.name}
                    </td>
                    <td className="whitespace-nowrap px-4 py-3">
                      <div className="flex flex-wrap items-center gap-2">
                        <StatusBadge status={node.health} label={node.status} />
                        {!node.schedulable && (
                          <span className="rounded border border-amber-500/40 bg-amber-950/40 px-1.5 py-0.5 text-xs text-amber-300">
                            SchedulingDisabled
                          </span>
                        )}
                      </div>
                    </td>
                    <td className="whitespace-nowrap px-4 py-3 text-xs text-slate-300">
                      {formatNodeRoles(node.roles)}
                    </td>
                    <td className="whitespace-nowrap px-4 py-3 font-mono text-xs text-slate-300">
                      {node.kubelet_version}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}

        {!isLoadingClusters &&
          selectedClusterId !== '' &&
          (nodes.length > 0 || pageNumber > 1 || isLoadingNodes) && (
            <div className="mt-4 flex items-center justify-between gap-4">
              <span className="text-xs text-slate-400">
                {isLoadingNodes || nodesError !== null ? (
                  <>Page {pageNumber}</>
                ) : (
                  <>
                    Showing {nodes.length} {nodes.length === 1 ? 'node' : 'nodes'} on page{' '}
                    {pageNumber}
                  </>
                )}
              </span>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => {
                    if (!isLoadingNodes && hasPreviousPage) {
                      goToPreviousPage();
                    }
                  }}
                  disabled={!isLoadingNodes && !hasPreviousPage}
                  aria-disabled={isLoadingNodes || !hasPreviousPage}
                  className="rounded-md border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs font-medium text-slate-100 hover:bg-slate-800 disabled:cursor-not-allowed disabled:opacity-50 aria-disabled:cursor-not-allowed aria-disabled:opacity-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-sky-400"
                >
                  Previous
                </button>
                <button
                  type="button"
                  onClick={() => {
                    if (!isLoadingNodes && hasNextPage) {
                      goToNextPage();
                    }
                  }}
                  disabled={!isLoadingNodes && !hasNextPage}
                  aria-disabled={isLoadingNodes || !hasNextPage}
                  className="rounded-md border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs font-medium text-slate-100 hover:bg-slate-800 disabled:cursor-not-allowed disabled:opacity-50 aria-disabled:cursor-not-allowed aria-disabled:opacity-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-sky-400"
                >
                  Next
                </button>
              </div>
            </div>
          )}
      </section>

      <section
        aria-labelledby="namespaces-heading"
        className="rounded-xl border border-slate-800 bg-slate-900/50 p-5"
      >
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <h2 id="namespaces-heading" className="text-base font-semibold text-slate-100">
              Namespaces
            </h2>
            {isNamespacesTruncated && (
              <span className="text-xs text-amber-300">(Showing partial list)</span>
            )}
          </div>
          <button
            type="button"
            onClick={() => {
              setSelectedNamespace('');
            }}
            disabled={selectedNamespace === ''}
            className="rounded-md border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs font-medium text-slate-100 hover:bg-slate-800 disabled:cursor-not-allowed disabled:opacity-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-sky-400"
          >
            All namespaces
          </button>
        </div>

        {isLoadingClusters || isLoadingNamespaces ? (
          <LoadingState message="Loading namespaces..." />
        ) : selectedClusterId === '' ? (
          <p className="text-sm text-slate-400">
            Select a connected cluster to inspect its namespaces.
          </p>
        ) : namespacesError !== null ? (
          <ErrorState
            title="Unable to load namespaces"
            message={namespacesError.message}
            code={namespacesError.code}
            requestId={namespacesError.requestId}
            onRetry={retryNamespaces}
          />
        ) : namespaces.length === 0 ? (
          <EmptyState
            title="No namespaces found"
            description="The active cluster did not return any items."
          />
        ) : (
          <ul className="divide-y divide-slate-800/80 rounded-lg border border-slate-800">
            {namespaces.map((namespace) => {
              const isSelected = namespace.name === selectedNamespace;
              return (
                <li
                  key={namespace.name}
                  aria-current={isSelected ? 'true' : undefined}
                  className={`flex flex-wrap items-center justify-between gap-4 px-4 py-3 ${
                    isSelected ? 'bg-slate-800/40' : 'bg-slate-950/30'
                  }`}
                >
                  <div className="flex flex-wrap items-center gap-2.5">
                    <span className="font-mono text-sm text-slate-100">{namespace.name}</span>
                    <StatusBadge
                      status={getNamespaceStatusVariant(namespace.status)}
                      label={namespace.status}
                    />
                  </div>

                  <div>
                    {isSelected ? (
                      <span className="rounded-full border border-sky-500/40 bg-sky-950/50 px-2.5 py-0.5 text-xs font-medium text-sky-300">
                        Active filter
                      </span>
                    ) : (
                      <button
                        type="button"
                        onClick={() => {
                          setSelectedNamespace(namespace.name);
                        }}
                        className="rounded-md border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs font-medium text-slate-100 hover:bg-slate-800 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-sky-400"
                      >
                        Select {namespace.name}
                      </button>
                    )}
                  </div>
                </li>
              );
            })}
          </ul>
        )}
      </section>
    </div>
  );
}
