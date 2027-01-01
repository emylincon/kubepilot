import { useEffect } from 'react';

import { EmptyState } from '../components/common/EmptyState';
import { ErrorState } from '../components/common/ErrorState';
import { LoadingState } from '../components/common/LoadingState';
import { StatusBadge } from '../components/common/StatusBadge';
import { useClusterScope, type ConnectionStatus } from '../hooks/useClusterScope';
import { useClusterNodes, useRecentEvents, useWorkloadHealth } from '../hooks/useOverviewData';
import type { KubernetesEvent } from '../types/kubernetes';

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

function getEventTimestamp(event: KubernetesEvent): string | null {
  return event.last_timestamp ?? event.first_timestamp ?? null;
}

/**
 * Cluster overview dashboard displaying live cluster summary, workload health
 * counts, recent Kubernetes events, and clearly labelled placeholders for
 * upcoming observability and incident phases.
 */
export function OverviewPage() {
  const {
    selectedClusterId,
    selectedCluster,
    isLoadingClusters,
    clustersError,
    namespaces,
    isNamespacesTruncated,
    selectedNamespace,
    isLoadingNamespaces,
    namespacesError,
    connectionStatus,
  } = useClusterScope();

  const {
    nodes,
    isTruncated: isNodesTruncated,
    isLoading: isLoadingNodes,
    error: nodesError,
    retry: retryNodes,
  } = useClusterNodes(selectedClusterId, isLoadingClusters);

  const {
    summary: workloadSummary,
    isLoading: isLoadingWorkloads,
    error: workloadsError,
    retry: retryWorkloads,
  } = useWorkloadHealth(selectedClusterId, selectedNamespace, isLoadingClusters);

  const {
    events,
    isLoading: isLoadingEvents,
    error: eventsError,
    retry: retryEvents,
  } = useRecentEvents(selectedClusterId, selectedNamespace, isLoadingClusters);

  useEffect(() => {
    document.title = 'Overview · KubePilot';
  }, []);

  const connectionConfig = CONNECTION_STATUS_CONFIG[connectionStatus];
  const healthyNodeCount = nodes.filter((node) => node.health === 'healthy').length;
  const scopeLabel = selectedNamespace || 'All namespaces';

  return (
    <div className="space-y-6">
      <div className="space-y-1">
        <h1 className="text-2xl font-semibold tracking-tight text-slate-50">Overview</h1>
        <p className="text-sm text-slate-400">
          Live cluster health, workload status, and recent Kubernetes activity for{' '}
          <span className="font-mono text-slate-200">{scopeLabel}</span>.
        </p>
      </div>

      <section
        aria-labelledby="cluster-summary-heading"
        className="rounded-xl border border-slate-800 bg-slate-900/50 p-5"
      >
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          <h2 id="cluster-summary-heading" className="text-base font-semibold text-slate-100">
            Cluster summary
          </h2>
          <span
            className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium ${connectionConfig.badgeClass}`}
          >
            <span
              aria-hidden="true"
              className={`h-1.5 w-1.5 rounded-full ${connectionConfig.dotClass}`}
            />
            <span>{connectionConfig.label}</span>
          </span>
        </div>

        {isLoadingClusters ? (
          <LoadingState message="Loading cluster summary..." />
        ) : clustersError !== null && selectedCluster === null ? (
          <p className="text-sm text-slate-400">Cluster details are currently unavailable.</p>
        ) : selectedCluster === null ? (
          <EmptyState
            title="No clusters configured"
            description="Connect a Kubernetes cluster to view live cluster metadata and node health."
          />
        ) : (
          <div className="space-y-4">
            <dl className="grid gap-4 sm:grid-cols-2 lg:grid-cols-5">
              <div className="rounded-lg border border-slate-800/80 bg-slate-950/50 p-3.5">
                <dt className="text-xs font-medium text-slate-400">Cluster</dt>
                <dd className="mt-1 font-medium text-slate-100">{selectedCluster.name}</dd>
              </div>
              <div className="rounded-lg border border-slate-800/80 bg-slate-950/50 p-3.5">
                <dt className="text-xs font-medium text-slate-400">Kubernetes version</dt>
                <dd className="mt-1 font-mono text-sm text-slate-100">
                  {selectedCluster.kubernetes_version}
                </dd>
              </div>
              <div className="rounded-lg border border-slate-800/80 bg-slate-950/50 p-3.5">
                <dt className="text-xs font-medium text-slate-400">Total namespaces</dt>
                <dd className="mt-1 text-lg font-semibold text-slate-100">
                  {isLoadingNamespaces ? (
                    <span className="text-sm font-normal text-slate-400">Loading...</span>
                  ) : namespacesError !== null ? (
                    <span className="text-sm font-normal text-slate-400">Unavailable</span>
                  ) : (
                    <>
                      <span>{namespaces.length}</span>
                      {isNamespacesTruncated ? (
                        <span className="ml-1.5 text-xs font-normal text-amber-300">
                          (truncated)
                        </span>
                      ) : null}
                    </>
                  )}
                </dd>
              </div>
              <div className="rounded-lg border border-slate-800/80 bg-slate-950/50 p-3.5">
                <dt className="text-xs font-medium text-slate-400">Total nodes</dt>
                <dd className="mt-1 text-lg font-semibold text-slate-100">
                  {isLoadingNodes ? (
                    <span className="text-sm font-normal text-slate-400">Loading...</span>
                  ) : nodesError !== null ? (
                    <span className="text-sm font-normal text-slate-400">Unavailable</span>
                  ) : (
                    <>
                      <span>{nodes.length}</span>
                      {isNodesTruncated ? (
                        <span className="ml-1.5 text-xs font-normal text-amber-300">
                          (truncated)
                        </span>
                      ) : null}
                    </>
                  )}
                </dd>
              </div>
              <div className="rounded-lg border border-slate-800/80 bg-slate-950/50 p-3.5">
                <dt className="text-xs font-medium text-slate-400">Healthy nodes</dt>
                <dd className="mt-1 text-lg font-semibold text-slate-100">
                  {isLoadingNodes ? (
                    <span className="text-sm font-normal text-slate-400">Loading...</span>
                  ) : nodesError !== null ? (
                    <span className="text-sm font-normal text-slate-400">Unavailable</span>
                  ) : (
                    <span>{healthyNodeCount}</span>
                  )}
                </dd>
              </div>
            </dl>

            {isLoadingNodes ? (
              <LoadingState message="Loading cluster nodes..." />
            ) : nodesError !== null ? (
              <ErrorState
                title="Unable to load cluster nodes"
                message={nodesError.message}
                code={nodesError.code}
                requestId={nodesError.requestId}
                onRetry={retryNodes}
              />
            ) : nodes.length === 0 ? (
              <EmptyState
                title="No nodes"
                description="No Kubernetes nodes were returned for this cluster."
              />
            ) : null}
          </div>
        )}
      </section>

      <section
        aria-labelledby="workload-summary-heading"
        className="rounded-xl border border-slate-800 bg-slate-900/50 p-5"
      >
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          <h2 id="workload-summary-heading" className="text-base font-semibold text-slate-100">
            Workload summary
          </h2>
          <span className="font-mono text-xs text-slate-400">{scopeLabel}</span>
        </div>

        {isLoadingClusters || isLoadingWorkloads ? (
          <LoadingState message="Loading workload health..." />
        ) : clustersError !== null && selectedCluster === null ? (
          <p className="text-sm text-slate-400">Workload health is currently unavailable.</p>
        ) : selectedCluster === null ? (
          <EmptyState
            title="No workloads"
            description="Select a connected cluster to inspect workload health."
          />
        ) : workloadsError !== null ? (
          <ErrorState
            title="Unable to load workload health"
            message={workloadsError.message}
            code={workloadsError.code}
            requestId={workloadsError.requestId}
            onRetry={retryWorkloads}
          />
        ) : workloadSummary === null ||
          (workloadSummary.pods.total === 0 && workloadSummary.deployments.total === 0) ? (
          <EmptyState
            title="No workloads"
            description="No pods or deployments were found in the selected scope."
          />
        ) : (
          <div className="space-y-4">
            <dl className="flex flex-wrap items-center gap-4">
              <div className="flex items-center gap-2">
                <dt className="text-xs font-medium text-slate-400">Overall health</dt>
                <dd>
                  <StatusBadge status={workloadSummary.overall_health} />
                </dd>
              </div>
            </dl>

            <div className="grid gap-4 lg:grid-cols-2">
              <div
                role="group"
                aria-labelledby="workload-pods-heading"
                className="rounded-lg border border-slate-800/80 bg-slate-950/50 p-4"
              >
                <h3 id="workload-pods-heading" className="text-sm font-medium text-slate-200">
                  Pods
                </h3>
                <dl className="mt-3 grid grid-cols-2 gap-3 sm:grid-cols-5">
                  <div>
                    <dt className="text-xs text-slate-400">Total</dt>
                    <dd className="mt-0.5 text-lg font-semibold text-slate-100">
                      {workloadSummary.pods.total}
                    </dd>
                  </div>
                  <div>
                    <dt className="text-xs text-emerald-300/90">Healthy</dt>
                    <dd className="mt-0.5 text-lg font-semibold text-emerald-300">
                      {workloadSummary.pods.healthy}
                    </dd>
                  </div>
                  <div>
                    <dt className="text-xs text-amber-300/90">Degraded</dt>
                    <dd className="mt-0.5 text-lg font-semibold text-amber-300">
                      {workloadSummary.pods.degraded}
                    </dd>
                  </div>
                  <div>
                    <dt className="text-xs text-rose-300/90">Unhealthy</dt>
                    <dd className="mt-0.5 text-lg font-semibold text-rose-300">
                      {workloadSummary.pods.unhealthy}
                    </dd>
                  </div>
                  <div>
                    <dt className="text-xs text-slate-400">Unknown</dt>
                    <dd className="mt-0.5 text-lg font-semibold text-slate-300">
                      {workloadSummary.pods.unknown}
                    </dd>
                  </div>
                </dl>
              </div>

              <div
                role="group"
                aria-labelledby="workload-deployments-heading"
                className="rounded-lg border border-slate-800/80 bg-slate-950/50 p-4"
              >
                <h3
                  id="workload-deployments-heading"
                  className="text-sm font-medium text-slate-200"
                >
                  Deployments
                </h3>
                <dl className="mt-3 grid grid-cols-2 gap-3 sm:grid-cols-4">
                  <div>
                    <dt className="text-xs text-slate-400">Total</dt>
                    <dd className="mt-0.5 text-lg font-semibold text-slate-100">
                      {workloadSummary.deployments.total}
                    </dd>
                  </div>
                  <div>
                    <dt className="text-xs text-emerald-300/90">Healthy</dt>
                    <dd className="mt-0.5 text-lg font-semibold text-emerald-300">
                      {workloadSummary.deployments.healthy}
                    </dd>
                  </div>
                  <div>
                    <dt className="text-xs text-amber-300/90">Degraded</dt>
                    <dd className="mt-0.5 text-lg font-semibold text-amber-300">
                      {workloadSummary.deployments.degraded}
                    </dd>
                  </div>
                  <div>
                    <dt className="text-xs text-rose-300/90">Unhealthy</dt>
                    <dd className="mt-0.5 text-lg font-semibold text-rose-300">
                      {workloadSummary.deployments.unhealthy}
                    </dd>
                  </div>
                </dl>
              </div>
            </div>
          </div>
        )}
      </section>

      <section
        aria-labelledby="recent-activity-heading"
        className="rounded-xl border border-slate-800 bg-slate-900/50 p-5"
      >
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          <h2 id="recent-activity-heading" className="text-base font-semibold text-slate-100">
            Recent activity
          </h2>
          <span className="font-mono text-xs text-slate-400">{scopeLabel}</span>
        </div>

        {isLoadingClusters || isLoadingEvents ? (
          <LoadingState message="Loading recent Kubernetes events..." />
        ) : clustersError !== null && selectedCluster === null ? (
          <p className="text-sm text-slate-400">Recent activity is currently unavailable.</p>
        ) : selectedCluster === null ? (
          <EmptyState
            title="No recent events"
            description="Select a connected cluster to inspect recent Kubernetes events."
          />
        ) : eventsError !== null ? (
          <ErrorState
            title="Unable to load recent events"
            message={eventsError.message}
            code={eventsError.code}
            requestId={eventsError.requestId}
            onRetry={retryEvents}
          />
        ) : events.length === 0 ? (
          <EmptyState
            title="No recent events"
            description="No Kubernetes events were recorded for the selected scope."
          />
        ) : (
          <ul className="divide-y divide-slate-800/80">
            {events.map((event) => {
              const timestamp = getEventTimestamp(event);
              const isWarning = event.type === 'Warning';
              const eventNamespace = event.involved_object.namespace ?? event.namespace;
              return (
                <li
                  key={`${event.namespace}/${event.name}`}
                  className="flex flex-col gap-1.5 py-3 first:pt-0 last:pb-0"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex min-w-0 flex-wrap items-center gap-2">
                      <span
                        className={`inline-flex shrink-0 items-center rounded-full border px-2 py-0.5 text-xs font-medium ${
                          isWarning
                            ? 'border-amber-500/40 bg-amber-950/50 text-amber-300'
                            : 'border-slate-700 bg-slate-800/80 text-slate-300'
                        }`}
                      >
                        {event.type}
                      </span>
                      <span className="text-sm font-medium text-slate-100">{event.reason}</span>
                      <span className="font-mono text-xs wrap-anywhere text-slate-400">
                        {event.involved_object.kind}/{event.involved_object.name}
                      </span>
                      {selectedNamespace === '' && eventNamespace ? (
                        <span className="font-mono text-xs text-slate-500">({eventNamespace})</span>
                      ) : null}
                    </div>
                    <div className="flex shrink-0 items-center gap-3 text-xs text-slate-400">
                      <span>Count: {event.count}</span>
                      {timestamp !== null ? (
                        <time dateTime={timestamp} className="font-mono">
                          {timestamp}
                        </time>
                      ) : (
                        <span>Unknown time</span>
                      )}
                    </div>
                  </div>
                  <p className="text-sm wrap-anywhere text-slate-300">{event.message}</p>
                </li>
              );
            })}
          </ul>
        )}
      </section>

      <div className="grid gap-4 lg:grid-cols-2">
        <section
          aria-labelledby="resource-utilisation-heading"
          className="rounded-xl border border-dashed border-slate-800 bg-slate-900/30 p-5"
        >
          <div className="flex items-center justify-between gap-2">
            <h2
              id="resource-utilisation-heading"
              className="text-base font-semibold text-slate-200"
            >
              Resource utilisation
            </h2>
            <span className="rounded-full border border-slate-700 bg-slate-800 px-2.5 py-0.5 text-xs font-medium text-slate-300">
              Pending Phase 4
            </span>
          </div>
          <p className="mt-2 text-sm text-slate-400">
            CPU, memory, and node utilisation trends will appear here once Prometheus metrics
            integration is enabled.
          </p>
        </section>

        <section
          aria-labelledby="incident-summary-heading"
          className="rounded-xl border border-dashed border-slate-800 bg-slate-900/30 p-5"
        >
          <div className="flex items-center justify-between gap-2">
            <h2 id="incident-summary-heading" className="text-base font-semibold text-slate-200">
              Incident summary
            </h2>
            <span className="rounded-full border border-slate-700 bg-slate-800 px-2.5 py-0.5 text-xs font-medium text-slate-300">
              Pending Phase 5
            </span>
          </div>
          <p className="mt-2 text-sm text-slate-400">
            Active, critical, and recently resolved incidents will appear here once incident
            management is enabled.
          </p>
        </section>
      </div>
    </div>
  );
}
