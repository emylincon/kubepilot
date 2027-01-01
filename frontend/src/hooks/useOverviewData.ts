import { useCallback, useEffect, useState } from 'react';

import { isApiError } from '../services/apiClient';
import { getWorkloadHealth, listEvents, listNodes } from '../services/kubernetesService';
import type { KubernetesEvent, KubernetesNode, WorkloadHealthSummary } from '../types/kubernetes';
import type { ScopeError } from './useClusterScope';

export const RECENT_EVENTS_LIMIT = 20;
const NODE_PAGE_LIMIT = 500;
const MAX_NODE_PAGES = 10;

interface SettledResult<T> {
  key: string;
  data: T | null;
  error: ScopeError | null;
}

function toSectionError(err: unknown, fallbackMessage: string): ScopeError {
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

async function fetchAllNodes(
  signal: AbortSignal,
): Promise<{ items: KubernetesNode[]; isTruncated: boolean }> {
  const items: KubernetesNode[] = [];
  let cursor: string | undefined;
  let pagesFetched = 0;

  while (pagesFetched < MAX_NODE_PAGES) {
    const response = await listNodes(
      cursor === undefined ? { limit: NODE_PAGE_LIMIT } : { limit: NODE_PAGE_LIMIT, cursor },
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

/**
 * Shared request lifecycle hook keyed by active scope and retry count so
 * initial renders and scope transitions immediately report loading instead of
 * flashing empty or stale data.
 */
function useScopedResource<T>(
  selectedClusterId: string,
  scopeKey: string,
  isLoadingClusters: boolean,
  fetcher: (signal: AbortSignal) => Promise<T>,
  fallbackErrorMessage: string,
): {
  data: T | null;
  isLoading: boolean;
  error: ScopeError | null;
  retry: () => void;
} {
  const [retryCount, setRetryCount] = useState(0);
  const [settled, setSettled] = useState<SettledResult<T> | null>(null);

  const isEnabled = !isLoadingClusters && selectedClusterId !== '';
  const requestKey = isEnabled ? JSON.stringify([selectedClusterId, scopeKey, retryCount]) : '';

  useEffect(() => {
    if (!isEnabled) {
      return;
    }

    const controller = new AbortController();

    fetcher(controller.signal)
      .then((result) => {
        if (controller.signal.aborted) {
          return;
        }
        setSettled({ key: requestKey, data: result, error: null });
      })
      .catch((err: unknown) => {
        if (isAbortError(err, controller.signal)) {
          return;
        }
        setSettled({
          key: requestKey,
          data: null,
          error: toSectionError(err, fallbackErrorMessage),
        });
      });

    return () => {
      controller.abort();
    };
  }, [isEnabled, requestKey, fetcher, fallbackErrorMessage]);

  const retry = useCallback(() => {
    setRetryCount((count) => count + 1);
  }, []);

  if (!isEnabled) {
    return { data: null, isLoading: false, error: null, retry };
  }

  const current = settled?.key === requestKey ? settled : null;
  return {
    data: current?.data ?? null,
    isLoading: current === null,
    error: current?.error ?? null,
    retry,
  };
}

export interface ClusterNodesState {
  nodes: KubernetesNode[];
  isTruncated: boolean;
  isLoading: boolean;
  error: ScopeError | null;
  retry: () => void;
}

/**
 * Fetches normalised Kubernetes nodes across bounded cursor pages for the active cluster.
 */
export function useClusterNodes(
  selectedClusterId: string,
  isLoadingClusters: boolean,
): ClusterNodesState {
  const fetcher = useCallback((signal: AbortSignal) => fetchAllNodes(signal), []);
  const { data, isLoading, error, retry } = useScopedResource(
    selectedClusterId,
    '',
    isLoadingClusters,
    fetcher,
    'Unable to load cluster nodes.',
  );

  return {
    nodes: data?.items ?? [],
    isTruncated: data?.isTruncated ?? false,
    isLoading,
    error,
    retry,
  };
}

export interface WorkloadHealthState {
  summary: WorkloadHealthSummary | null;
  isLoading: boolean;
  error: ScopeError | null;
  retry: () => void;
}

/**
 * Fetches aggregate Pod and Deployment workload health counts scoped to the active namespace.
 */
export function useWorkloadHealth(
  selectedClusterId: string,
  selectedNamespace: string,
  isLoadingClusters: boolean,
): WorkloadHealthState {
  const fetcher = useCallback(
    (signal: AbortSignal) =>
      getWorkloadHealth(selectedNamespace ? { namespace: selectedNamespace } : undefined, {
        signal,
      }),
    [selectedNamespace],
  );

  const { data, isLoading, error, retry } = useScopedResource(
    selectedClusterId,
    selectedNamespace,
    isLoadingClusters,
    fetcher,
    'Unable to load workload health summary.',
  );

  return { summary: data, isLoading, error, retry };
}

export interface RecentEventsState {
  events: KubernetesEvent[];
  isLoading: boolean;
  error: ScopeError | null;
  retry: () => void;
}

/**
 * Fetches recent Kubernetes events scoped to the active namespace.
 */
export function useRecentEvents(
  selectedClusterId: string,
  selectedNamespace: string,
  isLoadingClusters: boolean,
): RecentEventsState {
  const fetcher = useCallback(
    (signal: AbortSignal) =>
      listEvents(
        selectedNamespace
          ? { namespace: selectedNamespace, limit: RECENT_EVENTS_LIMIT }
          : { limit: RECENT_EVENTS_LIMIT },
        { signal },
      ).then((response) => response.items),
    [selectedNamespace],
  );

  const { data, isLoading, error, retry } = useScopedResource(
    selectedClusterId,
    selectedNamespace,
    isLoadingClusters,
    fetcher,
    'Unable to load recent Kubernetes events.',
  );

  return { events: data ?? [], isLoading, error, retry };
}
