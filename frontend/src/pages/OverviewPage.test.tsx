import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { useLayoutEffect } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { ClusterScopeContext, type ClusterScopeContextValue } from '../hooks/useClusterScope';
import { ApiError } from '../services/apiClient';
import { getWorkloadHealth, listEvents, listNodes } from '../services/kubernetesService';
import type {
  ClusterInfo,
  EventListResponse,
  KubernetesEvent,
  KubernetesNode,
  Namespace,
  NodeHealth,
  NodeListResponse,
  WorkloadHealthSummary,
} from '../types/kubernetes';
import { OverviewPage } from './OverviewPage';

vi.mock('../services/kubernetesService', () => ({
  getWorkloadHealth: vi.fn(),
  listEvents: vi.fn(),
  listNodes: vi.fn(),
}));

const CLUSTER_ID = 'cluster-local';
const TIMESTAMP = '2026-01-01T10:15:00Z';
const EVENT_LIMIT = 20;
const MAX_NODE_PAGES = 10;

const CLUSTER_SUMMARY = 'Cluster summary';
const WORKLOAD_SUMMARY = 'Workload summary';
const RECENT_ACTIVITY = 'Recent activity';
const LIVE_SECTIONS = [CLUSTER_SUMMARY, WORKLOAD_SUMMARY, RECENT_ACTIVITY] as const;
type LiveSection = (typeof LIVE_SECTIONS)[number];

const CLUSTER: ClusterInfo = {
  cluster_id: CLUSTER_ID,
  name: 'Local',
  kubernetes_version: 'v1.32.0',
  status: 'connected',
  timestamp: TIMESTAMP,
};

const WORKLOADS: WorkloadHealthSummary = {
  cluster_id: CLUSTER_ID,
  overall_health: 'degraded',
  pods: { total: 29, healthy: 17, degraded: 6, unhealthy: 4, unknown: 2 },
  deployments: { total: 16, healthy: 8, degraded: 5, unhealthy: 3 },
};

const UPSTREAM_ERROR = new ApiError({
  status: 503,
  code: 'kubernetes_unavailable',
  message: 'The Kubernetes API is unavailable.',
  requestId: '0b6f6c1e-6f0e-4e0a-9f43-0d8f3c6d2a11',
});

function buildNamespace(name: string): Namespace {
  return { cluster_id: CLUSTER_ID, name, status: 'Active', labels: {}, created_at: TIMESTAMP };
}

function buildNode(name: string, health: NodeHealth = 'healthy'): KubernetesNode {
  const resources = { cpu: '4', memory: '8Gi', pods: '110', ephemeral_storage: '100Gi' };
  return {
    cluster_id: CLUSTER_ID,
    name,
    health,
    status: health === 'unhealthy' ? 'NotReady' : 'Ready',
    schedulable: true,
    roles: [],
    kubelet_version: 'v1.32.0',
    conditions: [],
    capacity: resources,
    allocatable: resources,
    labels: {},
    created_at: TIMESTAMP,
  };
}

function buildNodePage(items: KubernetesNode[], nextCursor?: string): NodeListResponse {
  return { items, limit: 500, next_cursor: nextCursor, cluster_id: CLUSTER_ID };
}

function buildEvent(overrides: Partial<KubernetesEvent> = {}): KubernetesEvent {
  return {
    cluster_id: CLUSTER_ID,
    name: 'payments-api.1',
    namespace: 'payments',
    type: 'Warning',
    reason: 'BackOff',
    message: 'Back-off restarting failed container',
    count: 42,
    first_timestamp: '2026-01-01T09:00:00Z',
    last_timestamp: TIMESTAMP,
    involved_object: { kind: 'Pod', name: 'payments-api-abc', namespace: 'payments' },
    source: { component: 'kubelet' },
    ...overrides,
  };
}

function buildEventList(items: KubernetesEvent[]): EventListResponse {
  return { items, limit: EVENT_LIMIT, cluster_id: CLUSTER_ID };
}

const NODES = buildNodePage([
  buildNode('node-a'),
  buildNode('node-b'),
  buildNode('node-c', 'degraded'),
  buildNode('node-d', 'unhealthy'),
  buildNode('node-e', 'unknown'),
]);

const EVENTS = buildEventList([
  buildEvent(),
  buildEvent({
    name: 'web.1',
    type: 'Normal',
    reason: 'ScalingReplicaSet',
    message: 'Scaled up replica set',
    count: 1,
    involved_object: { kind: 'Deployment', name: 'web' },
  }),
]);

function buildScope(overrides: Partial<ClusterScopeContextValue> = {}): ClusterScopeContextValue {
  return {
    clusters: [CLUSTER],
    selectedClusterId: CLUSTER_ID,
    selectedCluster: CLUSTER,
    setSelectedClusterId: vi.fn(),
    isLoadingClusters: false,
    clustersError: null,
    retryClusters: vi.fn(),
    namespaces: ['default', 'payments', 'monitoring'].map(buildNamespace),
    isNamespacesTruncated: false,
    selectedNamespace: '',
    setSelectedNamespace: vi.fn(),
    isLoadingNamespaces: false,
    namespacesError: null,
    retryNamespaces: vi.fn(),
    connectionStatus: 'connected',
    ...overrides,
  };
}

const NO_CLUSTER_SCOPE: Partial<ClusterScopeContextValue> = {
  clusters: [],
  selectedClusterId: '',
  selectedCluster: null,
  namespaces: [],
  connectionStatus: 'disconnected',
};

function createDeferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

/** Renders the page in a controlled scope and returns a function that changes the scope. */
async function renderOverview(overrides: Partial<ClusterScopeContextValue> = {}) {
  const baseScope = buildScope(overrides);
  const buildTree = (scope: ClusterScopeContextValue) => (
    <MemoryRouter>
      <ClusterScopeContext.Provider value={scope}>
        <OverviewPage />
      </ClusterScopeContext.Provider>
    </MemoryRouter>
  );
  const { rerender } = render(buildTree(baseScope));
  await act(() => Promise.resolve());

  return async (changes: Partial<ClusterScopeContextValue>) => {
    rerender(buildTree({ ...baseScope, ...changes }));
    await act(() => Promise.resolve());
  };
}

function getSection(name: string): HTMLElement {
  return screen.getByRole('region', { name });
}

function getWorkloadGroup(name: 'Pods' | 'Deployments'): HTMLElement {
  return within(getSection(WORKLOAD_SUMMARY)).getByRole('group', { name });
}

/** Reads the value paired with a label in a description list. */
function getMetric(container: HTMLElement, label: string): Element | null {
  return within(container).getByText(label, { selector: 'dt' }).nextElementSibling;
}

async function expectMetric(
  getContainer: () => HTMLElement,
  label: string,
  value: string | RegExp,
): Promise<void> {
  await waitFor(() => {
    const metric = getMetric(getContainer(), label);
    if (typeof value === 'string') {
      expect(metric?.textContent.trim()).toBe(value);
    } else {
      expect(metric).toHaveTextContent(value);
    }
  });
}

/** Asserts that a section shows the live data from the default fixtures. */
async function expectLiveData(section: LiveSection): Promise<void> {
  switch (section) {
    case CLUSTER_SUMMARY:
      await expectMetric(() => getSection(CLUSTER_SUMMARY), 'Total nodes', '5');
      await expectMetric(() => getSection(CLUSTER_SUMMARY), 'Healthy nodes', '2');
      break;
    case WORKLOAD_SUMMARY:
      await expectMetric(() => getWorkloadGroup('Pods'), 'Total', '29');
      await expectMetric(() => getWorkloadGroup('Deployments'), 'Total', '16');
      break;
    case RECENT_ACTIVITY:
      expect(
        await within(getSection(RECENT_ACTIVITY)).findByText('BackOff', { exact: false }),
      ).toBeInTheDocument();
      break;
  }
  expect(within(getSection(section)).queryByRole('alert')).not.toBeInTheDocument();
}

function expectNoLiveData(section: LiveSection): void {
  const queries = within(getSection(section));
  switch (section) {
    case CLUSTER_SUMMARY: {
      const label = queries.queryByText('Total nodes', { selector: 'dt' });
      expect(label?.nextElementSibling?.textContent ?? '').not.toMatch(/\d/);
      break;
    }
    case WORKLOAD_SUMMARY:
      expect(queries.queryByRole('group', { name: 'Pods' })).not.toBeInTheDocument();
      break;
    case RECENT_ACTIVITY:
      expect(queries.queryByRole('listitem')).not.toBeInTheDocument();
      break;
  }
}

function getRequestMock(section: LiveSection) {
  switch (section) {
    case CLUSTER_SUMMARY:
      return vi.mocked(listNodes);
    case WORKLOAD_SUMMARY:
      return vi.mocked(getWorkloadHealth);
    case RECENT_ACTIVITY:
      return vi.mocked(listEvents);
  }
}

function mockSuccess(): void {
  vi.mocked(listNodes).mockResolvedValue(NODES);
  vi.mocked(getWorkloadHealth).mockResolvedValue(WORKLOADS);
  vi.mocked(listEvents).mockResolvedValue(EVENTS);
}

/** Records the rendered text after every committed render, including single-render flashes. */
function CommitProbe({ snapshots }: { snapshots: string[] }) {
  useLayoutEffect(() => {
    snapshots.push(document.body.textContent);
  });
  return null;
}

describe('OverviewPage', () => {
  beforeEach(() => {
    vi.resetAllMocks();
    mockSuccess();
  });

  it('shows the Overview heading and document title', async () => {
    await renderOverview();

    expect(screen.getByRole('heading', { level: 1, name: 'Overview' })).toBeInTheDocument();
    expect(document.title).toBe('Overview · KubePilot');
  });

  describe('cluster summary', () => {
    it('shows cluster identity, connection, node counts and namespace count', async () => {
      await renderOverview();

      await expectLiveData(CLUSTER_SUMMARY);
      const section = within(getSection(CLUSTER_SUMMARY));
      expect(section.getByText('Local')).toBeInTheDocument();
      expect(section.getByText('v1.32.0')).toBeInTheDocument();
      expect(section.getByText('Connected')).toBeInTheDocument();
      await expectMetric(() => getSection(CLUSTER_SUMMARY), 'Total namespaces', '3');
      expect(section.queryByText(/truncated/i)).not.toBeInTheDocument();
    });

    it.each([
      { connectionStatus: 'connecting', label: 'Connecting' },
      { connectionStatus: 'connected', label: 'Connected' },
      { connectionStatus: 'disconnected', label: 'Disconnected' },
    ] as const)('shows $label connection status', async ({ connectionStatus, label }) => {
      await renderOverview({ connectionStatus });

      expect(await within(getSection(CLUSTER_SUMMARY)).findByText(label)).toBeInTheDocument();
    });

    it('counts nodes across every page', async () => {
      vi.mocked(listNodes)
        .mockResolvedValueOnce(
          buildNodePage([buildNode('node-a'), buildNode('node-b', 'unhealthy')], 'page-2'),
        )
        .mockResolvedValueOnce(buildNodePage([buildNode('node-c')]));

      await renderOverview();

      await expectMetric(() => getSection(CLUSTER_SUMMARY), 'Total nodes', '3');
      await expectMetric(() => getSection(CLUSTER_SUMMARY), 'Healthy nodes', '2');
      expect(listNodes).toHaveBeenCalledTimes(2);
      expect(vi.mocked(listNodes).mock.calls[0][0]?.cursor).toBeUndefined();
      expect(vi.mocked(listNodes).mock.calls[1][0]?.cursor).toBe('page-2');
    });

    it('stops at the page cap and notes that the node count is truncated', async () => {
      let page = 0;
      vi.mocked(listNodes).mockImplementation(() => {
        page += 1;
        // Ends eventually so an unbounded implementation fails instead of hanging.
        const nextCursor = page < MAX_NODE_PAGES * 2 ? `cursor-${String(page)}` : undefined;
        return Promise.resolve(buildNodePage([buildNode(`node-${String(page)}`)], nextCursor));
      });

      await renderOverview();

      expect(
        await within(getSection(CLUSTER_SUMMARY)).findByText(/truncated/i),
      ).toBeInTheDocument();
      expect(listNodes).toHaveBeenCalledTimes(MAX_NODE_PAGES);
    });

    it('stops and notes truncation when the node cursor repeats', async () => {
      vi.mocked(listNodes)
        .mockResolvedValueOnce(buildNodePage([buildNode('node-a')], 'stuck'))
        .mockResolvedValueOnce(buildNodePage([buildNode('node-b')], 'stuck'));

      await renderOverview();

      expect(
        await within(getSection(CLUSTER_SUMMARY)).findByText(/truncated/i),
      ).toBeInTheDocument();
      expect(listNodes).toHaveBeenCalledTimes(2);
    });

    it('reports an error instead of partial counts when a later node page fails', async () => {
      vi.mocked(listNodes)
        .mockResolvedValueOnce(buildNodePage([buildNode('node-a')], 'page-2'))
        .mockRejectedValueOnce(UPSTREAM_ERROR);

      await renderOverview();

      expect(await within(getSection(CLUSTER_SUMMARY)).findByRole('alert')).toBeInTheDocument();
      expectNoLiveData(CLUSTER_SUMMARY);
    });

    it('notes when the namespace count is truncated', async () => {
      await renderOverview({ isNamespacesTruncated: true });

      await expectMetric(() => getSection(CLUSTER_SUMMARY), 'Total namespaces', /3/);
      expect(within(getSection(CLUSTER_SUMMARY)).getByText(/truncated/i)).toBeInTheDocument();
    });

    it.each([
      { state: 'are loading', scope: { isLoadingNamespaces: true } },
      { state: 'failed to load', scope: { namespacesError: { message: 'Unavailable.' } } },
    ])('does not report zero namespaces when they $state', async ({ scope }) => {
      await renderOverview({ namespaces: [], ...scope });

      await expectMetric(() => getSection(CLUSTER_SUMMARY), 'Total nodes', '5');
      const label = within(getSection(CLUSTER_SUMMARY)).queryByText('Total namespaces', {
        selector: 'dt',
      });
      expect(label?.nextElementSibling?.textContent ?? '').not.toMatch(/\d/);
    });
  });

  describe('workload summary', () => {
    it('shows overall health and every pod and deployment health count', async () => {
      await renderOverview();

      await expectLiveData(WORKLOAD_SUMMARY);
      await expectMetric(() => getSection(WORKLOAD_SUMMARY), 'Overall health', 'Degraded');
      const pods = () => getWorkloadGroup('Pods');
      await expectMetric(pods, 'Healthy', '17');
      await expectMetric(pods, 'Degraded', '6');
      await expectMetric(pods, 'Unhealthy', '4');
      await expectMetric(pods, 'Unknown', '2');
      const deployments = () => getWorkloadGroup('Deployments');
      await expectMetric(deployments, 'Healthy', '8');
      await expectMetric(deployments, 'Degraded', '5');
      await expectMetric(deployments, 'Unhealthy', '3');
    });
  });

  describe('recent activity', () => {
    it('shows the details of each event', async () => {
      await renderOverview();

      const items = await within(getSection(RECENT_ACTIVITY)).findAllByRole('listitem');
      expect(items).toHaveLength(2);
      const [warning, normal] = items;
      for (const text of [
        'Warning',
        'BackOff',
        'Pod',
        'payments-api-abc',
        'Back-off restarting failed container',
      ]) {
        expect(warning).toHaveTextContent(text);
      }
      expect(within(warning).getByText(/\b42\b/)).toBeInTheDocument();
      expect(warning.querySelector('time')).toHaveAttribute('datetime', TIMESTAMP);
      for (const text of [
        'Normal',
        'ScalingReplicaSet',
        'Deployment',
        'web',
        'Scaled up replica set',
      ]) {
        expect(normal).toHaveTextContent(text);
      }
    });

    it('falls back to the first timestamp when the last is missing', async () => {
      vi.mocked(listEvents).mockResolvedValue(
        buildEventList([buildEvent({ last_timestamp: undefined })]),
      );

      await renderOverview();

      const item = await within(getSection(RECENT_ACTIVITY)).findByRole('listitem');
      expect(item.querySelector('time')).toHaveAttribute('datetime', '2026-01-01T09:00:00Z');
    });

    it('renders an event that has no timestamps without an invalid date', async () => {
      vi.mocked(listEvents).mockResolvedValue(
        buildEventList([buildEvent({ first_timestamp: undefined, last_timestamp: undefined })]),
      );

      await renderOverview();

      const item = await within(getSection(RECENT_ACTIVITY)).findByRole('listitem');
      expect(item).toHaveTextContent('BackOff');
      expect(item).not.toHaveTextContent(/invalid date|undefined|1970/i);
    });

    it('does not attribute a cluster-scoped event to a namespace', async () => {
      vi.mocked(listEvents).mockResolvedValue(
        buildEventList([
          buildEvent({
            namespace: 'default',
            name: 'node-a.1',
            reason: 'NodeNotReady',
            involved_object: { kind: 'Node', name: 'node-a' },
          }),
        ]),
      );

      await renderOverview();

      const item = await within(getSection(RECENT_ACTIVITY)).findByRole('listitem');
      expect(item).toHaveTextContent('Node/node-a');
      expect(item).not.toHaveTextContent('(default)');
    });
  });

  describe('future phases', () => {
    it.each([
      { name: 'Resource utilisation', phase: /phase 4/i },
      { name: 'Incident summary', phase: /phase 5/i },
    ])('marks $name as pending without inventing metrics', async ({ name, phase }) => {
      await renderOverview();

      const section = getSection(name);
      expect(section).toHaveTextContent(phase);
      expect(section.textContent.replace(new RegExp(phase, 'gi'), '')).not.toMatch(/\d/);
      expect(within(section).queryByRole('meter')).not.toBeInTheDocument();
      expect(within(section).queryByRole('progressbar')).not.toBeInTheDocument();
    });
  });

  describe('namespace scope', () => {
    it('requests all namespaces when none is selected', async () => {
      await renderOverview();

      await waitFor(() => {
        expect(getWorkloadHealth).toHaveBeenCalled();
        expect(listEvents).toHaveBeenCalled();
      });
      expect(vi.mocked(getWorkloadHealth).mock.lastCall?.[0]?.namespace).toBeUndefined();
      expect(vi.mocked(listEvents).mock.lastCall?.[0]).toEqual({ limit: EVENT_LIMIT });
    });

    it('requests only the selected namespace', async () => {
      await renderOverview({ selectedNamespace: 'payments' });

      await waitFor(() => {
        expect(getWorkloadHealth).toHaveBeenCalled();
        expect(listEvents).toHaveBeenCalled();
      });
      expect(vi.mocked(getWorkloadHealth).mock.lastCall?.[0]).toEqual({ namespace: 'payments' });
      expect(vi.mocked(listEvents).mock.lastCall?.[0]).toEqual({
        namespace: 'payments',
        limit: EVENT_LIMIT,
      });
    });

    it('refetches workloads and events when the namespace changes', async () => {
      const changeScope = await renderOverview();
      await expectLiveData(WORKLOAD_SUMMARY);
      vi.mocked(getWorkloadHealth).mockResolvedValue({
        ...WORKLOADS,
        namespace: 'payments',
        pods: { total: 7, healthy: 7, degraded: 0, unhealthy: 0, unknown: 0 },
      });
      vi.mocked(listEvents).mockResolvedValue(
        buildEventList([buildEvent({ reason: 'FailedScheduling' })]),
      );

      await changeScope({ selectedNamespace: 'payments' });

      await expectMetric(() => getWorkloadGroup('Pods'), 'Total', '7');
      const items = await within(getSection(RECENT_ACTIVITY)).findAllByRole('listitem');
      expect(items).toHaveLength(1);
      expect(items[0]).toHaveTextContent('FailedScheduling');
      expect(vi.mocked(getWorkloadHealth).mock.lastCall?.[0]).toEqual({ namespace: 'payments' });
      expect(vi.mocked(listEvents).mock.lastCall?.[0]).toEqual({
        namespace: 'payments',
        limit: EVENT_LIMIT,
      });
    });

    it('shows loading instead of stale data on every committed render after a namespace change', async () => {
      const snapshots: string[] = [];
      const baseScope = buildScope();
      const buildTree = (scope: ClusterScopeContextValue) => (
        <MemoryRouter>
          <ClusterScopeContext.Provider value={scope}>
            <OverviewPage />
            <CommitProbe snapshots={snapshots} />
          </ClusterScopeContext.Provider>
        </MemoryRouter>
      );
      const { rerender } = render(buildTree(baseScope));
      await act(() => Promise.resolve());
      await expectMetric(() => getWorkloadGroup('Pods'), 'Total', '29');
      expect(
        await within(getSection(RECENT_ACTIVITY)).findByText('BackOff', { exact: false }),
      ).toBeInTheDocument();

      const pendingWorkloads = createDeferred<WorkloadHealthSummary>();
      const pendingEvents = createDeferred<EventListResponse>();
      vi.mocked(getWorkloadHealth).mockReturnValue(pendingWorkloads.promise);
      vi.mocked(listEvents).mockReturnValue(pendingEvents.promise);
      snapshots.length = 0;

      rerender(buildTree({ ...baseScope, selectedNamespace: 'payments' }));

      expect(snapshots.length).toBeGreaterThan(0);
      for (const snapshot of snapshots) {
        expect(snapshot).not.toContain('BackOff');
        expect(snapshot).toContain('Loading workload health...');
        expect(snapshot).toContain('Loading recent Kubernetes events...');
      }

      await act(async () => {
        pendingWorkloads.resolve({
          ...WORKLOADS,
          namespace: 'payments',
          pods: { total: 7, healthy: 7, degraded: 0, unhealthy: 0, unknown: 0 },
        });
        pendingEvents.resolve(buildEventList([buildEvent({ reason: 'FailedScheduling' })]));
        await Promise.resolve();
      });

      await expectMetric(() => getWorkloadGroup('Pods'), 'Total', '7');
      expect(
        await within(getSection(RECENT_ACTIVITY)).findByText('FailedScheduling', {
          exact: false,
        }),
      ).toBeInTheDocument();
    });

    it('ignores a late response for the previously selected namespace', async () => {
      const staleWorkloads = createDeferred<WorkloadHealthSummary>();
      const staleEvents = createDeferred<EventListResponse>();
      vi.mocked(getWorkloadHealth).mockReturnValue(staleWorkloads.promise);
      vi.mocked(listEvents).mockReturnValue(staleEvents.promise);
      const changeScope = await renderOverview({ selectedNamespace: 'default' });
      mockSuccess();

      await changeScope({ selectedNamespace: 'payments' });
      await expectLiveData(WORKLOAD_SUMMARY);
      await expectLiveData(RECENT_ACTIVITY);
      await act(async () => {
        staleWorkloads.resolve({ ...WORKLOADS, pods: { ...WORKLOADS.pods, total: 999 } });
        staleEvents.resolve(buildEventList([buildEvent({ reason: 'StaleReason' })]));
        await Promise.resolve();
      });

      await expectLiveData(WORKLOAD_SUMMARY);
      await expectLiveData(RECENT_ACTIVITY);
      expect(screen.queryByText(/StaleReason/)).not.toBeInTheDocument();
    });
  });

  describe('empty states', () => {
    it('explains that no clusters are configured without requesting live data', async () => {
      await renderOverview(NO_CLUSTER_SCOPE);

      expect(screen.getByText(/no clusters configured/i)).toBeInTheDocument();
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
      expect(screen.queryByRole('status')).not.toBeInTheDocument();
      expect(listNodes).not.toHaveBeenCalled();
      expect(getWorkloadHealth).not.toHaveBeenCalled();
      expect(listEvents).not.toHaveBeenCalled();
    });

    it('does not claim that no clusters are configured when loading them failed', async () => {
      await renderOverview({
        ...NO_CLUSTER_SCOPE,
        clustersError: { message: 'The Kubernetes API is unavailable.' },
      });

      expect(getSection(CLUSTER_SUMMARY)).toBeInTheDocument();
      expect(screen.queryByText(/no clusters configured/i)).not.toBeInTheDocument();
    });

    it('explains that the cluster has no nodes', async () => {
      vi.mocked(listNodes).mockResolvedValue(buildNodePage([]));

      await renderOverview();

      const section = within(getSection(CLUSTER_SUMMARY));
      expect(await section.findByText(/no nodes/i)).toBeInTheDocument();
      expect(section.queryByRole('alert')).not.toBeInTheDocument();
      await expectLiveData(WORKLOAD_SUMMARY);
    });

    it('explains that there are no workloads', async () => {
      vi.mocked(getWorkloadHealth).mockResolvedValue({
        cluster_id: CLUSTER_ID,
        overall_health: 'healthy',
        pods: { total: 0, healthy: 0, degraded: 0, unhealthy: 0, unknown: 0 },
        deployments: { total: 0, healthy: 0, degraded: 0, unhealthy: 0 },
      });

      await renderOverview();

      const section = within(getSection(WORKLOAD_SUMMARY));
      expect(await section.findByText(/no workloads/i)).toBeInTheDocument();
      expect(section.queryByRole('alert')).not.toBeInTheDocument();
    });

    it('still shows deployment counts when there are no pods', async () => {
      vi.mocked(getWorkloadHealth).mockResolvedValue({
        ...WORKLOADS,
        pods: { total: 0, healthy: 0, degraded: 0, unhealthy: 0, unknown: 0 },
      });

      await renderOverview();

      await expectMetric(() => getWorkloadGroup('Deployments'), 'Total', '16');
      await expectMetric(() => getWorkloadGroup('Pods'), 'Total', '0');
    });

    it('explains that there are no recent events', async () => {
      vi.mocked(listEvents).mockResolvedValue(buildEventList([]));

      await renderOverview();

      const section = within(getSection(RECENT_ACTIVITY));
      expect(await section.findByText(/no recent events/i)).toBeInTheDocument();
      expect(section.queryByRole('alert')).not.toBeInTheDocument();
    });
  });

  describe('loading states', () => {
    it('announces that the cluster summary is loading while clusters load', async () => {
      await renderOverview({
        ...NO_CLUSTER_SCOPE,
        isLoadingClusters: true,
        connectionStatus: 'connecting',
      });

      expect(within(getSection(CLUSTER_SUMMARY)).getByRole('status')).toBeInTheDocument();
      expect(screen.queryByText(/no clusters configured/i)).not.toBeInTheDocument();
    });

    it.each(LIVE_SECTIONS)('loads %s without blocking the other sections', async (pending) => {
      getRequestMock(pending).mockReturnValue(createDeferred<never>().promise);

      await renderOverview();

      for (const section of LIVE_SECTIONS.filter((name) => name !== pending)) {
        await expectLiveData(section);
        expect(within(getSection(section)).queryByRole('status')).not.toBeInTheDocument();
      }
      expect(within(getSection(pending)).getByRole('status')).toBeInTheDocument();
      expectNoLiveData(pending);
    });
  });

  describe('failures', () => {
    it.each(LIVE_SECTIONS)(
      'isolates a %s failure and recovers only that section on retry',
      async (failed) => {
        getRequestMock(failed).mockRejectedValue(UPSTREAM_ERROR);
        const healthySections = LIVE_SECTIONS.filter((name) => name !== failed);

        await renderOverview();

        const alert = await within(getSection(failed)).findByRole('alert');
        expect(alert).toHaveTextContent(UPSTREAM_ERROR.message);
        expect(alert).toHaveTextContent('kubernetes_unavailable');
        expect(alert).toHaveTextContent('0b6f6c1e-6f0e-4e0a-9f43-0d8f3c6d2a11');
        expectNoLiveData(failed);
        for (const section of healthySections) {
          await expectLiveData(section);
        }

        const callsBeforeRetry = healthySections.map(
          (section) => getRequestMock(section).mock.calls.length,
        );
        mockSuccess();
        fireEvent.click(within(alert).getByRole('button', { name: /retry/i }));

        await expectLiveData(failed);
        expect(healthySections.map((section) => getRequestMock(section).mock.calls.length)).toEqual(
          callsBeforeRetry,
        );
      },
    );

    it('shows a separate alert and Retry for every failed section', async () => {
      for (const section of LIVE_SECTIONS) {
        getRequestMock(section).mockRejectedValue(UPSTREAM_ERROR);
      }

      await renderOverview();

      for (const section of LIVE_SECTIONS) {
        const alert = await within(getSection(section)).findByRole('alert');
        expect(within(alert).getByRole('button', { name: /retry/i })).toBeEnabled();
      }
      expect(screen.getAllByRole('alert')).toHaveLength(LIVE_SECTIONS.length);

      mockSuccess();
      fireEvent.click(within(getSection(WORKLOAD_SUMMARY)).getByRole('button', { name: /retry/i }));

      await expectLiveData(WORKLOAD_SUMMARY);
      expect(within(getSection(CLUSTER_SUMMARY)).getByRole('alert')).toBeInTheDocument();
      expect(within(getSection(RECENT_ACTIVITY)).getByRole('alert')).toBeInTheDocument();
    });

    it.each(LIVE_SECTIONS)('keeps reporting the %s failure when retry fails', async (failed) => {
      getRequestMock(failed).mockRejectedValue(UPSTREAM_ERROR);
      await renderOverview();
      const alert = await within(getSection(failed)).findByRole('alert');
      const callsBeforeRetry = getRequestMock(failed).mock.calls.length;

      fireEvent.click(within(alert).getByRole('button', { name: /retry/i }));

      await waitFor(() => {
        expect(getRequestMock(failed).mock.calls.length).toBeGreaterThan(callsBeforeRetry);
      });
      expect(await within(getSection(failed)).findByRole('alert')).toBeInTheDocument();
    });

    it.each(LIVE_SECTIONS)('hides unexpected error details in %s', async (failed) => {
      getRequestMock(failed).mockRejectedValue(new Error('internal stack detail'));

      await renderOverview();

      const alert = await within(getSection(failed)).findByRole('alert');
      expect(alert).not.toHaveTextContent('internal stack detail');
    });
  });

  describe('initial render', () => {
    it('shows loading states instead of false empty states on the initial render before effects run', () => {
      const html = renderToStaticMarkup(
        <MemoryRouter>
          <ClusterScopeContext.Provider value={buildScope()}>
            <OverviewPage />
          </ClusterScopeContext.Provider>
        </MemoryRouter>,
      );

      expect(html).not.toContain('No nodes');
      expect(html).not.toContain('No workloads');
      expect(html).not.toContain('No recent events');
      expect(html).toContain('Loading cluster nodes...');
      expect(html).toContain('Loading workload health...');
      expect(html).toContain('Loading recent Kubernetes events...');
    });
  });
});
