import { useCallback, useEffect, useState } from 'react';

import { isApiError } from '../services/apiClient';
import { listNodes } from '../services/kubernetesService';
import type { KubernetesNode, NodeListResponse } from '../types/kubernetes';
import type { ScopeError } from './useClusterScope';

export const NODES_PAGE_LIMIT = 20;

interface PaginationState {
  clusterId: string;
  cursorStack: Array<string | undefined>;
}

interface SettledNodesPage {
  key: string;
  data: NodeListResponse | null;
  error: ScopeError | null;
}

export interface NodesPageResult {
  nodes: KubernetesNode[];
  pageNumber: number;
  hasPreviousPage: boolean;
  hasNextPage: boolean;
  isLoading: boolean;
  error: ScopeError | null;
  goToNextPage: () => void;
  goToPreviousPage: () => void;
  retry: () => void;
}

function toNodeError(err: unknown): ScopeError {
  if (isApiError(err)) {
    return {
      message: err.message,
      code: err.code,
      requestId: err.requestId,
    };
  }
  return { message: 'Unable to load Kubernetes nodes.' };
}

function isAbortError(err: unknown, signal: AbortSignal): boolean {
  return signal.aborted || (isApiError(err) && err.code === 'aborted');
}

/**
 * Fetches paginated Kubernetes nodes for the active cluster using opaque cursor
 * pagination. Resets to page 1 whenever the active cluster changes.
 */
export function useNodesPage(
  selectedClusterId: string,
  isLoadingClusters: boolean,
): NodesPageResult {
  const [pagination, setPagination] = useState<PaginationState>({
    clusterId: selectedClusterId,
    cursorStack: [undefined],
  });
  const [retryCount, setRetryCount] = useState(0);
  const [settled, setSettled] = useState<SettledNodesPage | null>(null);

  if (pagination.clusterId !== selectedClusterId) {
    setPagination({
      clusterId: selectedClusterId,
      cursorStack: [undefined],
    });
  }

  const cursorStack =
    pagination.clusterId === selectedClusterId ? pagination.cursorStack : [undefined];
  const currentCursor = cursorStack[cursorStack.length - 1];
  const pageNumber = cursorStack.length;

  const isEnabled = !isLoadingClusters && selectedClusterId !== '';
  const requestKey = isEnabled
    ? JSON.stringify([selectedClusterId, currentCursor ?? '', retryCount])
    : '';

  useEffect(() => {
    if (!isEnabled) {
      return;
    }

    const controller = new AbortController();

    listNodes(
      currentCursor === undefined
        ? { limit: NODES_PAGE_LIMIT }
        : { limit: NODES_PAGE_LIMIT, cursor: currentCursor },
      { signal: controller.signal },
    )
      .then((response) => {
        if (controller.signal.aborted) {
          return;
        }
        setSettled({ key: requestKey, data: response, error: null });
      })
      .catch((err: unknown) => {
        if (isAbortError(err, controller.signal)) {
          return;
        }
        setSettled({ key: requestKey, data: null, error: toNodeError(err) });
      });

    return () => {
      controller.abort();
    };
  }, [isEnabled, requestKey, currentCursor]);

  const isCurrentSettled = isEnabled && settled !== null && settled.key === requestKey;
  const activeData = isCurrentSettled ? settled.data : null;
  const nextCursor = activeData?.next_cursor;

  const goToNextPage = useCallback(() => {
    if (!nextCursor) {
      return;
    }
    setPagination((prev) => {
      const baseStack = prev.clusterId === selectedClusterId ? prev.cursorStack : [undefined];
      return {
        clusterId: selectedClusterId,
        cursorStack: [...baseStack, nextCursor],
      };
    });
  }, [nextCursor, selectedClusterId]);

  const goToPreviousPage = useCallback(() => {
    setPagination((prev) => {
      const baseStack = prev.clusterId === selectedClusterId ? prev.cursorStack : [undefined];
      if (baseStack.length <= 1) {
        return prev;
      }
      return {
        clusterId: selectedClusterId,
        cursorStack: baseStack.slice(0, -1),
      };
    });
  }, [selectedClusterId]);

  const retry = useCallback(() => {
    setRetryCount((count) => count + 1);
  }, []);

  if (!isEnabled) {
    return {
      nodes: [],
      pageNumber: 1,
      hasPreviousPage: false,
      hasNextPage: false,
      isLoading: false,
      error: null,
      goToNextPage,
      goToPreviousPage,
      retry,
    };
  }

  return {
    nodes: activeData?.items ?? [],
    pageNumber,
    hasPreviousPage: pageNumber > 1,
    hasNextPage: Boolean(nextCursor),
    isLoading: !isCurrentSettled,
    error: isCurrentSettled ? settled.error : null,
    goToNextPage,
    goToPreviousPage,
    retry,
  };
}
