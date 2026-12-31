import type {
  ClusterInfo,
  ClusterListResponse,
  Deployment,
  DeploymentHistory,
  DeploymentListResponse,
  EventListResponse,
  GetPodLogsParams,
  GetWorkloadHealthParams,
  HealthResponse,
  ListDeploymentsParams,
  ListEventsParams,
  ListNamespacesParams,
  ListNodesParams,
  ListPodsParams,
  ListServicesParams,
  NamespaceListResponse,
  NodeListResponse,
  Pod,
  PodListResponse,
  PodLogs,
  ReadinessResponse,
  ServiceEndpoints,
  ServiceListResponse,
  WorkloadHealthSummary,
} from '../types/kubernetes';
import { apiGet, type RequestOptions } from './apiClient';

function encodeSegment(segment: string): string {
  if (segment === '' || segment === '.' || segment === '..') {
    throw new RangeError(`Invalid path segment: ${JSON.stringify(segment)}`);
  }
  return encodeURIComponent(segment);
}

/** Reports whether the Kubernetes service process is alive. */
export function getHealth(options?: RequestOptions): Promise<HealthResponse> {
  return apiGet<HealthResponse>('/health', undefined, options);
}

/** Reports whether the Kubernetes service can accept traffic. */
export function getReadiness(options?: RequestOptions): Promise<ReadinessResponse> {
  return apiGet<ReadinessResponse>('/ready', undefined, options);
}

/** Returns metadata and connection status for the configured cluster. */
export function getCluster(options?: RequestOptions): Promise<ClusterInfo> {
  return apiGet<ClusterInfo>('/cluster', undefined, options);
}

/** Lists configured Kubernetes clusters. */
export function listClusters(options?: RequestOptions): Promise<ClusterListResponse> {
  return apiGet<ClusterListResponse>('/clusters', undefined, options);
}

/** Lists normalised Kubernetes namespaces with optional filtering and pagination. */
export function listNamespaces(
  params?: ListNamespacesParams,
  options?: RequestOptions,
): Promise<NamespaceListResponse> {
  return apiGet<NamespaceListResponse>('/namespaces', params ? { ...params } : undefined, options);
}

/** Lists normalised Kubernetes nodes with optional filtering and pagination. */
export function listNodes(
  params?: ListNodesParams,
  options?: RequestOptions,
): Promise<NodeListResponse> {
  return apiGet<NodeListResponse>('/nodes', params ? { ...params } : undefined, options);
}

/** Lists normalised Kubernetes pods with optional filtering and pagination. */
export function listPods(
  params?: ListPodsParams,
  options?: RequestOptions,
): Promise<PodListResponse> {
  return apiGet<PodListResponse>('/pods', params ? { ...params } : undefined, options);
}

/** Retrieves details for a single Kubernetes pod. */
export function getPod(namespace: string, name: string, options?: RequestOptions): Promise<Pod> {
  return apiGet<Pod>(
    `/pods/${encodeSegment(namespace)}/${encodeSegment(name)}`,
    undefined,
    options,
  );
}

/** Retrieves bounded container logs for a Kubernetes pod. */
export function getPodLogs(
  namespace: string,
  name: string,
  params?: GetPodLogsParams,
  options?: RequestOptions,
): Promise<PodLogs> {
  return apiGet<PodLogs>(
    `/pods/${encodeSegment(namespace)}/${encodeSegment(name)}/logs`,
    params ? { ...params } : undefined,
    options,
  );
}

/** Lists normalised Kubernetes deployments with optional filtering and pagination. */
export function listDeployments(
  params?: ListDeploymentsParams,
  options?: RequestOptions,
): Promise<DeploymentListResponse> {
  return apiGet<DeploymentListResponse>(
    '/deployments',
    params ? { ...params } : undefined,
    options,
  );
}

/** Retrieves details for a single Kubernetes deployment. */
export function getDeployment(
  namespace: string,
  name: string,
  options?: RequestOptions,
): Promise<Deployment> {
  return apiGet<Deployment>(
    `/deployments/${encodeSegment(namespace)}/${encodeSegment(name)}`,
    undefined,
    options,
  );
}

/** Retrieves ReplicaSet rollout history for a Kubernetes deployment. */
export function getDeploymentHistory(
  namespace: string,
  name: string,
  options?: RequestOptions,
): Promise<DeploymentHistory> {
  return apiGet<DeploymentHistory>(
    `/deployments/${encodeSegment(namespace)}/${encodeSegment(name)}/history`,
    undefined,
    options,
  );
}

/** Lists normalised Kubernetes services with optional filtering and pagination. */
export function listServices(
  params?: ListServicesParams,
  options?: RequestOptions,
): Promise<ServiceListResponse> {
  return apiGet<ServiceListResponse>('/services', params ? { ...params } : undefined, options);
}

/** Retrieves endpoints for a Kubernetes service. */
export function getServiceEndpoints(
  namespace: string,
  name: string,
  options?: RequestOptions,
): Promise<ServiceEndpoints> {
  return apiGet<ServiceEndpoints>(
    `/services/${encodeSegment(namespace)}/${encodeSegment(name)}/endpoints`,
    undefined,
    options,
  );
}

/** Retrieves aggregate Pod and Deployment workload health counts. */
export function getWorkloadHealth(
  params?: GetWorkloadHealthParams,
  options?: RequestOptions,
): Promise<WorkloadHealthSummary> {
  return apiGet<WorkloadHealthSummary>(
    '/workloads/health',
    params ? { ...params } : undefined,
    options,
  );
}

/** Lists normalised Kubernetes events with optional filtering and pagination. */
export function listEvents(
  params?: ListEventsParams,
  options?: RequestOptions,
): Promise<EventListResponse> {
  return apiGet<EventListResponse>('/events', params ? { ...params } : undefined, options);
}
