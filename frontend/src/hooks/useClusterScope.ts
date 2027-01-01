import { createContext, useContext } from 'react';

import type { ClusterInfo, Namespace } from '../types/kubernetes';

export type ConnectionStatus = 'connecting' | 'connected' | 'disconnected';

export interface ScopeError {
  message: string;
  code?: string;
  requestId?: string;
}

export interface ClusterScopeContextValue {
  clusters: ClusterInfo[];
  selectedClusterId: string;
  selectedCluster: ClusterInfo | null;
  setSelectedClusterId: (clusterId: string) => void;
  isLoadingClusters: boolean;
  clustersError: ScopeError | null;
  retryClusters: () => void;
  namespaces: Namespace[];
  isNamespacesTruncated: boolean;
  selectedNamespace: string;
  setSelectedNamespace: (namespace: string) => void;
  isLoadingNamespaces: boolean;
  namespacesError: ScopeError | null;
  retryNamespaces: () => void;
  connectionStatus: ConnectionStatus;
}

export const ClusterScopeContext = createContext<ClusterScopeContextValue | null>(null);

/**
 * Returns the active cluster and namespace scope shared across dashboard routes.
 * Must be called inside {@link ClusterScopeProvider}.
 */
export function useClusterScope(): ClusterScopeContextValue {
  const context = useContext(ClusterScopeContext);
  if (context === null) {
    throw new Error('useClusterScope must be used within a ClusterScopeProvider.');
  }
  return context;
}
