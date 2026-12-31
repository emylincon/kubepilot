/**
 * TypeScript types matching `contracts/openapi/kubernetes-service.yaml`.
 */

export type ResourceHealth = 'healthy' | 'degraded' | 'unhealthy' | 'unknown';

export type NodeHealth = ResourceHealth;
export type NodeStatus = 'Ready' | 'NotReady' | 'Unknown';

export type PodPhase = 'Pending' | 'Running' | 'Succeeded' | 'Failed' | 'Unknown';
export type PodHealth = ResourceHealth;
export type ContainerState = 'running' | 'waiting' | 'terminated' | 'unknown';

export type DeploymentHealth = 'healthy' | 'degraded' | 'unhealthy';
export type EventType = 'Normal' | 'Warning';

export interface HealthResponse {
  status: 'ok';
  service: string;
  cluster_id: string;
  timestamp: string;
}

export interface ReadinessResponse {
  status: 'ready';
  service: string;
  cluster_id: string;
  timestamp: string;
}

export interface ClusterInfo {
  cluster_id: string;
  name: string;
  kubernetes_version: string;
  status: 'connected';
  timestamp: string;
}

export interface ClusterListResponse {
  clusters: ClusterInfo[];
}

export interface PaginatedListResponse<T> {
  items: T[];
  limit: number;
  next_cursor?: string;
  cluster_id: string;
}

export interface Namespace {
  cluster_id: string;
  name: string;
  status: string;
  labels: Record<string, string>;
  created_at: string | null;
}

export type NamespaceListResponse = PaginatedListResponse<Namespace>;

export interface NodeCondition {
  type: string;
  status: string;
  reason: string;
  message: string;
  last_transition_time: string | null;
}

export interface NodeResources {
  cpu: string;
  memory: string;
  pods: string;
  ephemeral_storage: string;
}

/** Normalised Kubernetes node (`Node` schema in OpenAPI). */
export interface KubernetesNode {
  cluster_id: string;
  name: string;
  health: NodeHealth;
  status: NodeStatus;
  schedulable: boolean;
  roles: string[];
  kubelet_version: string;
  conditions: NodeCondition[];
  capacity: NodeResources;
  allocatable: NodeResources;
  labels: Record<string, string>;
  created_at: string | null;
}

export type NodeListResponse = PaginatedListResponse<KubernetesNode>;

export interface ResourceQuantities {
  cpu: string;
  memory: string;
}

export interface ContainerResources {
  requests: ResourceQuantities;
  limits: ResourceQuantities;
}

export interface ContainerTermination {
  exit_code: number;
  reason?: string;
  message?: string;
  finished_at?: string;
}

export interface PodContainer {
  name: string;
  image: string;
  ready: boolean;
  restart_count: number;
  state: ContainerState;
  state_reason?: string;
  state_message?: string;
  termination?: ContainerTermination;
  resources: ContainerResources;
}

export interface PodLogs {
  cluster_id: string;
  namespace: string;
  pod: string;
  container: string;
  previous: boolean;
  logs: string;
  truncated: boolean;
  bytes_returned: number;
}

export interface Pod {
  cluster_id: string;
  name: string;
  namespace: string;
  phase: PodPhase;
  status: string;
  health: PodHealth;
  reason?: string;
  message?: string;
  node_name: string;
  restart_count: number;
  containers: PodContainer[];
  init_containers: PodContainer[];
  labels: Record<string, string>;
  created_at: string | null;
}

export type PodListResponse = PaginatedListResponse<Pod>;

export interface DeploymentCondition {
  type: string;
  status: string;
  reason?: string;
  message?: string;
  last_transition_time?: string | null;
}

export interface Deployment {
  cluster_id: string;
  name: string;
  namespace: string;
  replicas: number;
  ready_replicas: number;
  available_replicas: number;
  updated_replicas: number;
  unavailable_replicas: number;
  health: DeploymentHealth;
  strategy: string;
  images: string[];
  conditions: DeploymentCondition[];
  labels: Record<string, string>;
  created_at: string | null;
}

export type DeploymentListResponse = PaginatedListResponse<Deployment>;

export interface DeploymentRevision {
  revision: number;
  replica_set: string;
  images: string[];
  replicas: number;
  ready_replicas: number;
  available_replicas: number;
  is_current: boolean;
  created_at: string | null;
}

export interface DeploymentHistory {
  cluster_id: string;
  deployment: string;
  namespace: string;
  current_revision: number;
  revisions: DeploymentRevision[];
}

export interface ServicePort {
  name?: string;
  protocol: string;
  port: number;
  target_port: string;
  node_port?: number;
}

export interface Service {
  cluster_id: string;
  name: string;
  namespace: string;
  type: string;
  cluster_ip: string;
  external_ips: string[];
  ports: ServicePort[];
  selector: Record<string, string>;
  labels: Record<string, string>;
  created_at: string | null;
}

export type ServiceListResponse = PaginatedListResponse<Service>;

export interface EndpointAddress {
  ip: string;
  node_name?: string;
}

export interface EndpointPort {
  name?: string;
  port: number;
  protocol: string;
}

export interface EndpointSubset {
  addresses: EndpointAddress[];
  not_ready_addresses: EndpointAddress[];
  ports: EndpointPort[];
}

export interface ServiceEndpoints {
  cluster_id: string;
  service_name: string;
  namespace: string;
  ready_addresses: number;
  not_ready_addresses: number;
  subsets: EndpointSubset[];
}

export interface PodHealthCounts {
  total: number;
  healthy: number;
  degraded: number;
  unhealthy: number;
  unknown: number;
}

export interface DeploymentHealthCounts {
  total: number;
  healthy: number;
  degraded: number;
  unhealthy: number;
}

export interface WorkloadHealthSummary {
  cluster_id: string;
  namespace?: string;
  overall_health: DeploymentHealth;
  pods: PodHealthCounts;
  deployments: DeploymentHealthCounts;
}

export interface EventInvolvedObject {
  kind: string;
  name: string;
  namespace?: string;
  uid?: string;
  api_version?: string;
  field_path?: string;
}

export interface EventSource {
  component?: string;
  host?: string;
}

/** Normalised Kubernetes event (`Event` schema in OpenAPI). */
export interface KubernetesEvent {
  cluster_id: string;
  name: string;
  namespace: string;
  type: string;
  reason: string;
  message: string;
  count: number;
  first_timestamp?: string;
  last_timestamp?: string;
  involved_object: EventInvolvedObject;
  source: EventSource;
}

export type EventListResponse = PaginatedListResponse<KubernetesEvent>;

export interface ApiErrorDetail {
  code: string;
  message: string;
  request_id: string;
}

export interface ErrorResponse {
  error: ApiErrorDetail;
}

export interface PaginationParams {
  limit?: number;
  cursor?: string;
}

export interface ListNamespacesParams extends PaginationParams {
  label_selector?: string;
}

export interface ListNodesParams extends PaginationParams {
  label_selector?: string;
}

export interface ListPodsParams extends PaginationParams {
  namespace?: string;
  label_selector?: string;
  status?: string;
}

export interface GetPodLogsParams {
  container?: string;
  previous?: boolean;
  tail_lines?: number;
  since_seconds?: number;
}

export interface ListDeploymentsParams extends PaginationParams {
  namespace?: string;
  label_selector?: string;
  status?: string;
}

export interface ListServicesParams extends PaginationParams {
  namespace?: string;
  label_selector?: string;
}

export interface GetWorkloadHealthParams {
  namespace?: string;
}

export interface ListEventsParams extends PaginationParams {
  namespace?: string;
  label_selector?: string;
  involved_kind?: string;
  involved_name?: string;
  type?: EventType;
}
