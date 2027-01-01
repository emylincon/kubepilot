import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useSearchParams } from 'react-router-dom';

import { isApiError } from '../services/apiClient';
import { listClusters, listNamespaces } from '../services/kubernetesService';
import type { ClusterInfo, Namespace } from '../types/kubernetes';
import {
  ClusterScopeContext,
  type ClusterScopeContextValue,
  type ConnectionStatus,
  type ScopeError,
} from './useClusterScope';

export const CLUSTER_POLL_INTERVAL_MS = 30_000;
const NAMESPACE_PAGE_LIMIT = 500;
const MAX_NAMESPACE_PAGES = 10;

function toScopeError(err: unknown, fallbackMessage: string): ScopeError {
  if (isApiError(err)) {
    return {
      message: err.message,
      code: err.code,
      requestId: err.requestId,
    };
  }
  return { message: fallbackMessage };
}

function isAbortError(err: unknown, signal: AbortSignal): boolean {
  return signal.aborted || (isApiError(err) && err.code === 'aborted');
}

async function fetchAllNamespaces(
  signal: AbortSignal,
): Promise<{ items: Namespace[]; isTruncated: boolean }> {
  const items: Namespace[] = [];
  let cursor: string | undefined;
  let pagesFetched = 0;

  while (pagesFetched < MAX_NAMESPACE_PAGES) {
    const response = await listNamespaces(
      cursor === undefined
        ? { limit: NAMESPACE_PAGE_LIMIT }
        : { limit: NAMESPACE_PAGE_LIMIT, cursor },
      { signal },
    );

    items.push(...response.items);
    pagesFetched += 1;

    if (!response.next_cursor) {
      return { items, isTruncated: false };
    }
    if (response.next_cursor === cursor) {
      return { items, isTruncated: true };
    }
    cursor = response.next_cursor;
  }

  return { items, isTruncated: true };
}

export interface ClusterScopeProviderProps {
  children: ReactNode;
}

/**
 * Provides shared cluster and namespace selection state across all dashboard views,
 * synchronised with URL search parameters (`cluster` and `namespace`), with bounded
 * background polling for live cluster connection status.
 */
export function ClusterScopeProvider({ children }: ClusterScopeProviderProps) {
  const [searchParams, setSearchParams] = useSearchParams();

  const [clusters, setClusters] = useState<ClusterInfo[]>([]);
  const [isLoadingClusters, setIsLoadingClusters] = useState(true);
  const [isClusterReachable, setIsClusterReachable] = useState(false);
  const [clustersError, setClustersError] = useState<ScopeError | null>(null);
  const [clustersRetryCount, setClustersRetryCount] = useState(0);

  const [namespaces, setNamespaces] = useState<Namespace[]>([]);
  const [isNamespacesTruncated, setIsNamespacesTruncated] = useState(false);
  const [isLoadingNamespaces, setIsLoadingNamespaces] = useState(false);
  const [namespacesError, setNamespacesError] = useState<ScopeError | null>(null);
  const [namespacesRetryCount, setNamespacesRetryCount] = useState(0);

  const isPollingRef = useRef(false);

  const urlClusterId = searchParams.get('cluster') ?? '';
  const urlNamespace = searchParams.get('namespace') ?? '';

  useEffect(() => {
    const controller = new AbortController();
    setIsLoadingClusters(true);
    setClustersError(null);

    listClusters({ signal: controller.signal })
      .then((response) => {
        if (controller.signal.aborted) {
          return;
        }
        setClusters(response.clusters);
        setIsClusterReachable(true);
      })
      .catch((err: unknown) => {
        if (isAbortError(err, controller.signal)) {
          return;
        }
        setIsClusterReachable(false);
        setClustersError(toScopeError(err, 'Unable to load Kubernetes clusters.'));
      })
      .finally(() => {
        if (!controller.signal.aborted) {
          setIsLoadingClusters(false);
        }
      });

    return () => {
      controller.abort();
    };
  }, [clustersRetryCount]);

  useEffect(() => {
    if (isLoadingClusters) {
      return;
    }

    const controller = new AbortController();

    const refreshClusters = () => {
      if (isPollingRef.current || document.visibilityState === 'hidden') {
        return;
      }
      isPollingRef.current = true;

      listClusters({ signal: controller.signal })
        .then((response) => {
          if (controller.signal.aborted) {
            return;
          }
          setClusters(response.clusters);
          setIsClusterReachable(true);
          setClustersError(null);
        })
        .catch((err: unknown) => {
          if (isAbortError(err, controller.signal)) {
            return;
          }
          setIsClusterReachable(false);
          setClustersError(toScopeError(err, 'Unable to load Kubernetes clusters.'));
        })
        .finally(() => {
          isPollingRef.current = false;
        });
    };

    const intervalId = setInterval(refreshClusters, CLUSTER_POLL_INTERVAL_MS);
    const onVisibilityChange = () => {
      if (document.visibilityState === 'visible') {
        refreshClusters();
      }
    };
    document.addEventListener('visibilitychange', onVisibilityChange);

    return () => {
      clearInterval(intervalId);
      document.removeEventListener('visibilitychange', onVisibilityChange);
      controller.abort();
      isPollingRef.current = false;
    };
  }, [isLoadingClusters]);

  const selectedCluster = useMemo<ClusterInfo | null>(() => {
    if (clusters.length === 0) {
      return null;
    }
    return clusters.find((cluster) => cluster.cluster_id === urlClusterId) ?? clusters[0];
  }, [clusters, urlClusterId]);

  const selectedClusterId = selectedCluster?.cluster_id ?? '';

  useEffect(() => {
    if (isLoadingClusters) {
      return;
    }
    if (selectedClusterId === '') {
      setNamespaces([]);
      setIsNamespacesTruncated(false);
      setIsLoadingNamespaces(false);
      setNamespacesError(null);
      return;
    }

    const controller = new AbortController();
    setIsLoadingNamespaces(true);
    setNamespacesError(null);

    fetchAllNamespaces(controller.signal)
      .then((result) => {
        if (controller.signal.aborted) {
          return;
        }
        setNamespaces(result.items);
        setIsNamespacesTruncated(result.isTruncated);
      })
      .catch((err: unknown) => {
        if (isAbortError(err, controller.signal)) {
          return;
        }
        setNamespaces([]);
        setIsNamespacesTruncated(false);
        setNamespacesError(toScopeError(err, 'Unable to load Kubernetes namespaces.'));
      })
      .finally(() => {
        if (!controller.signal.aborted) {
          setIsLoadingNamespaces(false);
        }
      });

    return () => {
      controller.abort();
    };
  }, [isLoadingClusters, selectedClusterId, namespacesRetryCount]);

  const setSelectedClusterId = useCallback(
    (clusterId: string) => {
      setSearchParams(
        (prev) => {
          const next = new URLSearchParams(prev);
          if (clusterId) {
            next.set('cluster', clusterId);
          } else {
            next.delete('cluster');
          }
          return next;
        },
        { replace: true },
      );
    },
    [setSearchParams],
  );

  const setSelectedNamespace = useCallback(
    (namespace: string) => {
      setSearchParams(
        (prev) => {
          const next = new URLSearchParams(prev);
          if (namespace) {
            next.set('namespace', namespace);
          } else {
            next.delete('namespace');
          }
          return next;
        },
        { replace: true },
      );
    },
    [setSearchParams],
  );

  const retryClusters = useCallback(() => {
    setClustersRetryCount((count) => count + 1);
  }, []);

  const retryNamespaces = useCallback(() => {
    setNamespacesRetryCount((count) => count + 1);
  }, []);

  const connectionStatus: ConnectionStatus = isLoadingClusters
    ? 'connecting'
    : isClusterReachable && selectedCluster?.status === 'connected'
      ? 'connected'
      : 'disconnected';

  const value = useMemo<ClusterScopeContextValue>(
    () => ({
      clusters,
      selectedClusterId,
      selectedCluster,
      setSelectedClusterId,
      isLoadingClusters,
      clustersError,
      retryClusters,
      namespaces,
      isNamespacesTruncated,
      selectedNamespace: urlNamespace,
      setSelectedNamespace,
      isLoadingNamespaces,
      namespacesError,
      retryNamespaces,
      connectionStatus,
    }),
    [
      clusters,
      selectedClusterId,
      selectedCluster,
      setSelectedClusterId,
      isLoadingClusters,
      clustersError,
      retryClusters,
      namespaces,
      isNamespacesTruncated,
      urlNamespace,
      setSelectedNamespace,
      isLoadingNamespaces,
      namespacesError,
      retryNamespaces,
      connectionStatus,
    ],
  );

  return <ClusterScopeContext.Provider value={value}>{children}</ClusterScopeContext.Provider>;
}
