import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type {
  ClusterInfo,
  ClusterListResponse,
  Deployment,
  DeploymentHistory,
  DeploymentListResponse,
  EventListResponse,
  HealthResponse,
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
import type { RequestOptions } from './apiClient';
import {
  getCluster,
  getDeployment,
  getDeploymentHistory,
  getHealth,
  getPod,
  getPodLogs,
  getReadiness,
  getServiceEndpoints,
  getWorkloadHealth,
  listClusters,
  listDeployments,
  listEvents,
  listNamespaces,
  listNodes,
  listPods,
  listServices,
} from './kubernetesService';

const REQUEST_ID = '0b6f6c1e-6f0e-4e0a-9f43-0d8f3c6d2a11';
const TIMESTAMP = '2026-01-02T03:04:05Z';
const PAGE = { limit: 50, next_cursor: 'next-page', cluster_id: 'local' };

const health: HealthResponse = {
  status: 'ok',
  service: 'kubernetes-service',
  cluster_id: 'local',
  timestamp: TIMESTAMP,
};

const readiness: ReadinessResponse = { ...health, status: 'ready' };

const cluster: ClusterInfo = {
  cluster_id: 'local',
  name: 'Local Kind',
  kubernetes_version: 'v1.34.0',
  status: 'connected',
  timestamp: TIMESTAMP,
};

const clusters: ClusterListResponse = { clusters: [cluster] };

const namespaces: NamespaceListResponse = {
  ...PAGE,
  items: [
    {
      cluster_id: 'local',
      name: 'payments',
      status: 'Active',
      labels: { team: 'payments' },
      created_at: null,
    },
  ],
};

const nodeResources = { cpu: '4', memory: '8Gi', pods: '110', ephemeral_storage: '100Gi' };

const nodes: NodeListResponse = {
  ...PAGE,
  items: [
    {
      cluster_id: 'local',
      name: 'kubepilot-control-plane',
      health: 'healthy',
      status: 'Ready',
      schedulable: true,
      roles: ['control-plane'],
      kubelet_version: 'v1.34.0',
      conditions: [
        {
          type: 'Ready',
          status: 'True',
          reason: 'KubeletReady',
          message: 'kubelet is posting ready status',
          last_transition_time: TIMESTAMP,
        },
      ],
      capacity: nodeResources,
      allocatable: nodeResources,
      labels: {},
      created_at: TIMESTAMP,
    },
  ],
};

const pod: Pod = {
  cluster_id: 'local',
  name: 'payments-api-abcde',
  namespace: 'payments',
  phase: 'Running',
  status: 'CrashLoopBackOff',
  health: 'unhealthy',
  node_name: 'kubepilot-worker',
  restart_count: 5,
  containers: [
    {
      name: 'payments-api',
      image: 'payments-api:1.2.3',
      ready: false,
      restart_count: 5,
      state: 'waiting',
      state_reason: 'CrashLoopBackOff',
      termination: { exit_code: 137, reason: 'OOMKilled', finished_at: TIMESTAMP },
      resources: {
        requests: { cpu: '250m', memory: '256Mi' },
        limits: { cpu: '500m', memory: '512Mi' },
      },
    },
  ],
  init_containers: [],
  labels: { app: 'payments-api' },
  created_at: TIMESTAMP,
};

const pods: PodListResponse = { ...PAGE, items: [pod] };

const podLogs: PodLogs = {
  cluster_id: 'local',
  namespace: 'payments',
  pod: 'payments-api-abcde',
  container: 'payments-api',
  previous: true,
  logs: 'starting\n',
  truncated: false,
  bytes_returned: 9,
};

const deployment: Deployment = {
  cluster_id: 'local',
  name: 'payments-api',
  namespace: 'payments',
  replicas: 3,
  ready_replicas: 2,
  available_replicas: 2,
  updated_replicas: 3,
  unavailable_replicas: 1,
  health: 'degraded',
  strategy: 'RollingUpdate',
  images: ['payments-api:1.2.3'],
  conditions: [{ type: 'Available', status: 'True' }],
  labels: {},
  created_at: TIMESTAMP,
};

const deployments: DeploymentListResponse = { ...PAGE, items: [deployment] };

const deploymentHistory: DeploymentHistory = {
  cluster_id: 'local',
  deployment: 'payments-api',
  namespace: 'payments',
  current_revision: 3,
  revisions: [
    {
      revision: 3,
      replica_set: 'payments-api-7f9b8c6d5',
      images: ['payments-api:1.2.3'],
      replicas: 3,
      ready_replicas: 2,
      available_replicas: 2,
      is_current: true,
      created_at: TIMESTAMP,
    },
  ],
};

const services: ServiceListResponse = {
  ...PAGE,
  items: [
    {
      cluster_id: 'local',
      name: 'payments-api',
      namespace: 'payments',
      type: 'ClusterIP',
      cluster_ip: '10.96.0.10',
      external_ips: [],
      ports: [{ name: 'http', protocol: 'TCP', port: 80, target_port: '8080' }],
      selector: { app: 'payments-api' },
      labels: {},
      created_at: TIMESTAMP,
    },
  ],
};

const serviceEndpoints: ServiceEndpoints = {
  cluster_id: 'local',
  service_name: 'payments-api',
  namespace: 'payments',
  ready_addresses: 1,
  not_ready_addresses: 0,
  subsets: [
    {
      addresses: [{ ip: '10.244.0.12', node_name: 'kubepilot-worker' }],
      not_ready_addresses: [],
      ports: [{ name: 'http', port: 8080, protocol: 'TCP' }],
    },
  ],
};

const workloadHealth: WorkloadHealthSummary = {
  cluster_id: 'local',
  namespace: 'payments',
  overall_health: 'unhealthy',
  pods: { total: 3, healthy: 2, degraded: 0, unhealthy: 1, unknown: 0 },
  deployments: { total: 1, healthy: 0, degraded: 1, unhealthy: 0 },
};

const events: EventListResponse = {
  ...PAGE,
  items: [
    {
      cluster_id: 'local',
      name: 'payments-api-abcde.17f2a1b3',
      namespace: 'payments',
      type: 'Warning',
      reason: 'BackOff',
      message: 'Back-off restarting failed container',
      count: 5,
      last_timestamp: TIMESTAMP,
      involved_object: { kind: 'Pod', name: 'payments-api-abcde', namespace: 'payments' },
      source: { component: 'kubelet' },
    },
  ],
};

interface EndpointCase {
  name: string;
  /** Calls the endpoint without filters, forwarding only request options. */
  call: (options?: RequestOptions) => Promise<unknown>;
  url: string;
  response: unknown;
}

const ENDPOINTS: EndpointCase[] = [
  { name: 'getHealth', call: getHealth, url: '/api/v1/health', response: health },
  { name: 'getReadiness', call: getReadiness, url: '/api/v1/ready', response: readiness },
  { name: 'getCluster', call: getCluster, url: '/api/v1/cluster', response: cluster },
  { name: 'listClusters', call: listClusters, url: '/api/v1/clusters', response: clusters },
  {
    name: 'listNamespaces',
    call: (options) => listNamespaces(undefined, options),
    url: '/api/v1/namespaces',
    response: namespaces,
  },
  {
    name: 'listNodes',
    call: (options) => listNodes(undefined, options),
    url: '/api/v1/nodes',
    response: nodes,
  },
  {
    name: 'listPods',
    call: (options) => listPods(undefined, options),
    url: '/api/v1/pods',
    response: pods,
  },
  {
    name: 'getPod',
    call: (options) => getPod('payments', 'payments-api-abcde', options),
    url: '/api/v1/pods/payments/payments-api-abcde',
    response: pod,
  },
  {
    name: 'getPodLogs',
    call: (options) => getPodLogs('payments', 'payments-api-abcde', undefined, options),
    url: '/api/v1/pods/payments/payments-api-abcde/logs',
    response: podLogs,
  },
  {
    name: 'listDeployments',
    call: (options) => listDeployments(undefined, options),
    url: '/api/v1/deployments',
    response: deployments,
  },
  {
    name: 'getDeployment',
    call: (options) => getDeployment('payments', 'payments-api', options),
    url: '/api/v1/deployments/payments/payments-api',
    response: deployment,
  },
  {
    name: 'getDeploymentHistory',
    call: (options) => getDeploymentHistory('payments', 'payments-api', options),
    url: '/api/v1/deployments/payments/payments-api/history',
    response: deploymentHistory,
  },
  {
    name: 'listServices',
    call: (options) => listServices(undefined, options),
    url: '/api/v1/services',
    response: services,
  },
  {
    name: 'getServiceEndpoints',
    call: (options) => getServiceEndpoints('payments', 'payments-api', options),
    url: '/api/v1/services/payments/payments-api/endpoints',
    response: serviceEndpoints,
  },
  {
    name: 'getWorkloadHealth',
    call: (options) => getWorkloadHealth(undefined, options),
    url: '/api/v1/workloads/health',
    response: workloadHealth,
  },
  {
    name: 'listEvents',
    call: (options) => listEvents(undefined, options),
    url: '/api/v1/events',
    response: events,
  },
];

const fetchMock = vi.fn<typeof fetch>();

function respondWith(body: unknown, status = 200): void {
  fetchMock.mockResolvedValue(
    new Response(JSON.stringify(body), {
      status,
      headers: { 'Content-Type': 'application/json' },
    }),
  );
}

function requestedUrl(): URL {
  const input = fetchMock.mock.calls[0][0];
  return new URL(input instanceof Request ? input.url : input, 'http://localhost');
}

describe('kubernetesService', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', fetchMock);
  });

  afterEach(() => {
    fetchMock.mockReset();
    vi.unstubAllGlobals();
  });

  describe.each(ENDPOINTS)('$name', ({ call, url, response }) => {
    it('requests its endpoint and returns the response', async () => {
      respondWith(response);

      await expect(call()).resolves.toEqual(response);

      expect(fetchMock).toHaveBeenCalledOnce();
      expect(fetchMock.mock.calls[0][0]).toBe(url);
    });

    it('forwards the request ID', async () => {
      respondWith(response);

      await call({ requestId: REQUEST_ID });

      const headers = new Headers(fetchMock.mock.calls[0][1]?.headers);
      expect(headers.get('X-Request-ID')).toBe(REQUEST_ID);
    });

    it('rejects with the structured API error', async () => {
      const message = 'Access to the requested Kubernetes resource is forbidden.';
      respondWith(
        { error: { code: 'kubernetes_forbidden', message, request_id: REQUEST_ID } },
        403,
      );

      await expect(call()).rejects.toMatchObject({
        status: 403,
        code: 'kubernetes_forbidden',
        message,
        requestId: REQUEST_ID,
      });
    });
  });

  it.each([
    {
      name: 'listNamespaces',
      call: () => listNamespaces({ label_selector: 'team=payments', limit: 10, cursor: 'abc' }),
      query: { label_selector: 'team=payments', limit: '10', cursor: 'abc' },
    },
    {
      name: 'listNodes',
      call: () => listNodes({ label_selector: 'zone=a', limit: 10, cursor: 'abc' }),
      query: { label_selector: 'zone=a', limit: '10', cursor: 'abc' },
    },
    {
      name: 'listPods',
      call: () =>
        listPods({
          namespace: 'payments',
          label_selector: 'app=payments-api',
          status: 'CrashLoopBackOff',
          limit: 500,
          cursor: 'abc',
        }),
      query: {
        namespace: 'payments',
        label_selector: 'app=payments-api',
        status: 'CrashLoopBackOff',
        limit: '500',
        cursor: 'abc',
      },
    },
    {
      name: 'getPodLogs',
      call: () =>
        getPodLogs('payments', 'payments-api-abcde', {
          container: 'payments-api',
          previous: true,
          tail_lines: 100,
          since_seconds: 3600,
        }),
      query: {
        container: 'payments-api',
        previous: 'true',
        tail_lines: '100',
        since_seconds: '3600',
      },
    },
    {
      name: 'listDeployments',
      call: () =>
        listDeployments({
          namespace: 'payments',
          label_selector: 'app=payments-api',
          status: 'unhealthy',
          limit: 10,
          cursor: 'abc',
        }),
      query: {
        namespace: 'payments',
        label_selector: 'app=payments-api',
        status: 'unhealthy',
        limit: '10',
        cursor: 'abc',
      },
    },
    {
      name: 'listServices',
      call: () =>
        listServices({
          namespace: 'payments',
          label_selector: 'app=payments-api',
          limit: 10,
          cursor: 'abc',
        }),
      query: {
        namespace: 'payments',
        label_selector: 'app=payments-api',
        limit: '10',
        cursor: 'abc',
      },
    },
    {
      name: 'getWorkloadHealth',
      call: () => getWorkloadHealth({ namespace: 'payments' }),
      query: { namespace: 'payments' },
    },
    {
      name: 'listEvents',
      call: () =>
        listEvents({
          namespace: 'payments',
          label_selector: 'source=kubelet',
          involved_kind: 'Pod',
          involved_name: 'payments-api-abcde',
          type: 'Warning',
          limit: 10,
          cursor: 'abc',
        }),
      query: {
        namespace: 'payments',
        label_selector: 'source=kubelet',
        involved_kind: 'Pod',
        involved_name: 'payments-api-abcde',
        type: 'Warning',
        limit: '10',
        cursor: 'abc',
      },
    },
  ])('$name sends every supported filter using contract names', async ({ call, query }) => {
    respondWith({});

    await call();

    expect(Object.fromEntries(requestedUrl().searchParams)).toEqual(query);
  });

  it.each([
    { name: 'getPod', call: getPod, prefix: 'pods', suffix: '' },
    {
      name: 'getPodLogs',
      call: (namespace: string, name: string) => getPodLogs(namespace, name),
      prefix: 'pods',
      suffix: '/logs',
    },
    { name: 'getDeployment', call: getDeployment, prefix: 'deployments', suffix: '' },
    {
      name: 'getDeploymentHistory',
      call: getDeploymentHistory,
      prefix: 'deployments',
      suffix: '/history',
    },
    {
      name: 'getServiceEndpoints',
      call: getServiceEndpoints,
      prefix: 'services',
      suffix: '/endpoints',
    },
  ])('$name encodes path parameters', async ({ call, prefix, suffix }) => {
    respondWith({});

    await call('team/a b', 'api?x=1#50%');

    expect(fetchMock.mock.calls[0][0]).toBe(
      `/api/v1/${prefix}/team%2Fa%20b/api%3Fx%3D1%2350%25${suffix}`,
    );
  });

  it.each(['', '.', '..'])('rejects invalid path segment %j', (badSegment) => {
    expect(() => getPod(badSegment, 'payments-api')).toThrow(RangeError);
    expect(() => getPod('payments', badSegment)).toThrow(RangeError);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('forwards the caller signal so requests can be cancelled', async () => {
    fetchMock.mockImplementation(
      (_input, init) =>
        new Promise((_resolve, reject) => {
          init?.signal?.addEventListener('abort', () => {
            reject(new DOMException('The operation was aborted.', 'AbortError'));
          });
        }),
    );
    const controller = new AbortController();
    const assertion = expect(
      listPods({ namespace: 'payments' }, { signal: controller.signal }),
    ).rejects.toMatchObject({ status: 0, code: 'aborted' });

    controller.abort();

    await assertion;
  });
});
