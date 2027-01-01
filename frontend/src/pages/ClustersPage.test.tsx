import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { ClusterScopeContext, type ClusterScopeContextValue } from '../hooks/useClusterScope';
import { ApiError } from '../services/apiClient';
import { listNodes } from '../services/kubernetesService';
import type { ClusterInfo, KubernetesNode, Namespace, NodeListResponse } from '../types/kubernetes';
import { ClustersPage } from './ClustersPage';

vi.mock('../services/kubernetesService', () => ({
  listNodes: vi.fn(),
}));

const TIMESTAMP = '2026-01-01T10:15:00Z';
const NODE_PAGE_LIMIT = 20;

const CLUSTERS = 'Clusters';
const NODES = 'Nodes';
const NAMESPACES = 'Namespaces';
type SectionName = typeof CLUSTERS | typeof NODES | typeof NAMESPACES;

const LOCAL: ClusterInfo = {
  cluster_id: 'cluster-local',
  name: 'Local',
  kubernetes_version: 'v1.32.0',
  status: 'connected',
  timestamp: TIMESTAMP,
};

const STAGING: ClusterInfo = {
  ...LOCAL,
  cluster_id: 'cluster-staging',
  name: 'Staging',
  kubernetes_version: 'v1.31.4',
};

const STAGING_SCOPE: Partial<ClusterScopeContextValue> = {
  selectedClusterId: STAGING.cluster_id,
  selectedCluster: STAGING,
};

const NO_CLUSTER_SCOPE: Partial<ClusterScopeContextValue> = {
  clusters: [],
  selectedClusterId: '',
  selectedCluster: null,
  namespaces: [],
  connectionStatus: 'disconnected',
};

const SCOPE_ERROR = {
  message: 'The Kubernetes API is unavailable.',
  code: 'kubernetes_unavailable',
  requestId: '0b6f6c1e-6f0e-4e0a-9f43-0d8f3c6d2a11',
};

const UPSTREAM_ERROR = new ApiError({ status: 503, ...SCOPE_ERROR });

function buildNamespace(name: string, status = 'Active'): Namespace {
  return { cluster_id: LOCAL.cluster_id, name, status, labels: {}, created_at: TIMESTAMP };
}

function buildNode(name: string, overrides: Partial<KubernetesNode> = {}): KubernetesNode {
  const resources = { cpu: '4', memory: '8Gi', pods: '110', ephemeral_storage: '100Gi' };
  return {
    cluster_id: LOCAL.cluster_id,
    name,
    health: 'healthy',
    status: 'Ready',
    schedulable: true,
    roles: ['worker'],
    kubelet_version: 'v1.32.0',
    conditions: [],
    capacity: resources,
    allocatable: resources,
    labels: {},
    created_at: TIMESTAMP,
    ...overrides,
  };
}

function buildNodePage(items: KubernetesNode[], nextCursor?: string): NodeListResponse {
  return {
    items,
    limit: NODE_PAGE_LIMIT,
    next_cursor: nextCursor,
    cluster_id: LOCAL.cluster_id,
  };
}

function buildScope(overrides: Partial<ClusterScopeContextValue> = {}): ClusterScopeContextValue {
  return {
    clusters: [LOCAL, STAGING],
    selectedClusterId: LOCAL.cluster_id,
    selectedCluster: LOCAL,
    setSelectedClusterId: vi.fn(),
    isLoadingClusters: false,
    clustersError: null,
    retryClusters: vi.fn(),
    namespaces: [buildNamespace('default'), buildNamespace('payments')],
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

function createDeferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

function buildTree(scope: ClusterScopeContextValue) {
  return (
    <MemoryRouter>
      <ClusterScopeContext.Provider value={scope}>
        <ClustersPage />
      </ClusterScopeContext.Provider>
    </MemoryRouter>
  );
}

/** Renders the page in a controlled scope and returns the scope and a function that changes it. */
async function renderClusters(overrides: Partial<ClusterScopeContextValue> = {}) {
  const scope = buildScope(overrides);
  const { rerender } = render(buildTree(scope));
  await act(() => Promise.resolve());

  const changeScope = async (changes: Partial<ClusterScopeContextValue>) => {
    rerender(buildTree({ ...scope, ...changes }));
    await act(() => Promise.resolve());
  };
  return { scope, changeScope };
}

function getSection(name: SectionName): HTMLElement {
  return screen.getByRole('region', { name });
}

/** Finds the list item or table row that contains the exact text. */
function getEntry(section: SectionName, text: string): HTMLElement {
  const entry = within(getSection(section)).getByText(text).closest<HTMLElement>('li, tr');
  if (entry === null) {
    throw new Error(`"${text}" is not inside a list item or table row.`);
  }
  return entry;
}

/** Reads the text of a node's cell in the column whose header matches. */
function getNodeCell(nodeName: string, header: RegExp): string {
  const headers = within(getSection(NODES)).getAllByRole('columnheader');
  const columnIndex = headers.findIndex(({ textContent }) => header.test(textContent));
  expect(columnIndex).toBeGreaterThanOrEqual(0);
  const row = getEntry(NODES, nodeName) as HTMLTableRowElement;
  return row.cells[columnIndex].textContent.trim();
}

function getPageButton(name: 'Next' | 'Previous'): HTMLElement {
  return within(getSection(NODES)).getByRole('button', { name: new RegExp(name, 'i') });
}

async function goToPage(direction: 'Next' | 'Previous', expectedNode: string): Promise<void> {
  fireEvent.click(getPageButton(direction));
  expect(await within(getSection(NODES)).findByText(expectedNode)).toBeInTheDocument();
}

function getRequestedCursors(): (string | undefined)[] {
  return vi.mocked(listNodes).mock.calls.map(([params]) => params?.cursor);
}

/** Serves three node pages, addressed only by their opaque cursors. */
function mockThreeNodePages(): void {
  vi.mocked(listNodes).mockImplementation((params) => {
    switch (params?.cursor) {
      case undefined:
        return Promise.resolve(buildNodePage([buildNode('node-page-1')], 'opaque-b'));
      case 'opaque-b':
        return Promise.resolve(buildNodePage([buildNode('node-page-2')], 'opaque-c'));
      case 'opaque-c':
        return Promise.resolve(buildNodePage([buildNode('node-page-3')]));
      default:
        return Promise.reject(new Error(`Unexpected cursor: ${String(params?.cursor)}`));
    }
  });
}

describe('ClustersPage', () => {
  beforeEach(() => {
    vi.resetAllMocks();
    document.title = '';
    vi.mocked(listNodes).mockResolvedValue(buildNodePage([buildNode('node-a')]));
  });

  it('shows the Clusters heading and document title', async () => {
    await renderClusters();

    expect(screen.getByRole('heading', { level: 1, name: 'Clusters' })).toBeInTheDocument();
    expect(document.title).toBe('Clusters · KubePilot');
  });

  describe('clusters', () => {
    it('shows the name, ID, version and connection status of each cluster', async () => {
      await renderClusters();

      for (const cluster of [LOCAL, STAGING]) {
        const entry = getEntry(CLUSTERS, cluster.cluster_id);
        expect(entry).toHaveTextContent(cluster.name);
        expect(entry).toHaveTextContent(cluster.kubernetes_version);
        expect(within(entry).getByText('Connected')).toBeInTheDocument();
      }
    });

    it.each([
      { connectionStatus: 'connecting', label: 'Connecting' },
      { connectionStatus: 'disconnected', label: 'Disconnected' },
    ] as const)(
      'shows the live $label status on the active cluster',
      async ({ connectionStatus, label }) => {
        await renderClusters({ connectionStatus });

        const entry = within(getEntry(CLUSTERS, LOCAL.cluster_id));
        expect(entry.getByText(label)).toBeInTheDocument();
        expect(entry.queryByText('Connected')).not.toBeInTheDocument();
      },
    );

    it('marks only the active cluster as current', async () => {
      const { changeScope } = await renderClusters();
      expect(getEntry(CLUSTERS, LOCAL.cluster_id)).toHaveAttribute('aria-current', 'true');
      expect(getEntry(CLUSTERS, STAGING.cluster_id)).not.toHaveAttribute('aria-current', 'true');

      await changeScope(STAGING_SCOPE);

      expect(getEntry(CLUSTERS, LOCAL.cluster_id)).not.toHaveAttribute('aria-current', 'true');
      expect(getEntry(CLUSTERS, STAGING.cluster_id)).toHaveAttribute('aria-current', 'true');
    });

    it('switches the active cluster by its ID', async () => {
      const { scope } = await renderClusters();

      fireEvent.click(
        within(getEntry(CLUSTERS, STAGING.cluster_id)).getByRole('button', { name: /staging/i }),
      );

      expect(scope.setSelectedClusterId).toHaveBeenCalledExactlyOnceWith(STAGING.cluster_id);
    });

    it('announces loading without claiming that no clusters exist', async () => {
      await renderClusters({
        ...NO_CLUSTER_SCOPE,
        isLoadingClusters: true,
        connectionStatus: 'connecting',
      });

      expect(within(getSection(CLUSTERS)).getByRole('status')).toBeInTheDocument();
      expect(screen.queryByText(/no clusters/i)).not.toBeInTheDocument();
      expect(screen.queryByText(/no nodes/i)).not.toBeInTheDocument();
      expect(listNodes).not.toHaveBeenCalled();
    });

    it('explains that no clusters are configured without requesting nodes', async () => {
      await renderClusters(NO_CLUSTER_SCOPE);

      expect(within(getSection(CLUSTERS)).getByText(/no clusters/i)).toBeInTheDocument();
      expect(
        within(getSection(NAMESPACES)).getByText(/select a connected cluster/i),
      ).toBeInTheDocument();
      expect(screen.queryByText(/no namespaces/i)).not.toBeInTheDocument();
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
      expect(screen.queryByRole('status')).not.toBeInTheDocument();
      expect(listNodes).not.toHaveBeenCalled();
    });

    it('reports a cluster failure and retries it', async () => {
      const { scope } = await renderClusters({ ...NO_CLUSTER_SCOPE, clustersError: SCOPE_ERROR });

      const alert = within(getSection(CLUSTERS)).getByRole('alert');
      expect(alert).toHaveTextContent(SCOPE_ERROR.message);
      expect(alert).toHaveTextContent(SCOPE_ERROR.code);
      expect(alert).toHaveTextContent(SCOPE_ERROR.requestId);
      expect(screen.queryByText(/no clusters/i)).not.toBeInTheDocument();
      expect(screen.queryByText(/no nodes/i)).not.toBeInTheDocument();

      fireEvent.click(within(alert).getByRole('button', { name: /retry/i }));

      expect(scope.retryClusters).toHaveBeenCalledOnce();
      expect(scope.retryNamespaces).not.toHaveBeenCalled();
    });

    it('keeps the last known clusters visible when a background refresh fails', async () => {
      await renderClusters({ clustersError: SCOPE_ERROR, connectionStatus: 'disconnected' });

      expect(within(getSection(CLUSTERS)).getByRole('alert')).toBeInTheDocument();
      expect(getEntry(CLUSTERS, LOCAL.cluster_id)).toBeInTheDocument();
      expect(getEntry(CLUSTERS, STAGING.cluster_id)).toBeInTheDocument();
    });
  });

  describe('nodes', () => {
    it('shows name, status, roles and kubelet version in a table', async () => {
      vi.mocked(listNodes).mockResolvedValue(
        buildNodePage([
          buildNode('node-a', { roles: ['control-plane', 'worker'], kubelet_version: 'v1.32.1' }),
          buildNode('node-b', { health: 'unhealthy', status: 'NotReady' }),
        ]),
      );

      await renderClusters();

      const table = await within(getSection(NODES)).findByRole('table');
      expect(within(table).getAllByRole('row')).toHaveLength(3);
      expect(getNodeCell('node-a', /name/i)).toBe('node-a');
      expect(getNodeCell('node-a', /roles/i)).toMatch(/control-plane.*worker/);
      expect(getNodeCell('node-a', /version/i)).toBe('v1.32.1');
      expect(getNodeCell('node-b', /roles/i)).toBe('worker');
      expect(getNodeCell('node-b', /version/i)).toBe('v1.32.0');
    });

    it.each([
      { health: 'healthy', status: 'Ready', label: 'Ready (Healthy)' },
      { health: 'degraded', status: 'Ready', label: 'Ready (Degraded)' },
      { health: 'unhealthy', status: 'NotReady', label: 'NotReady (Unhealthy)' },
      { health: 'unknown', status: 'Unknown', label: 'Unknown' },
    ] as const)('labels a $health $status node as $label', async ({ health, status, label }) => {
      vi.mocked(listNodes).mockResolvedValue(
        buildNodePage([buildNode('node-a', { health, status })]),
      );

      await renderClusters();

      await within(getSection(NODES)).findByText('node-a');
      expect(getNodeCell('node-a', /status/i)).toBe(label);
    });

    it('shows a fallback when a node has no roles', async () => {
      vi.mocked(listNodes).mockResolvedValue(buildNodePage([buildNode('node-a', { roles: [] })]));

      await renderClusters();

      await within(getSection(NODES)).findByText('node-a');
      expect(getNodeCell('node-a', /roles/i)).toMatch(/^(—|none)$/i);
    });

    it('requests a bounded first page with an abort signal', async () => {
      await renderClusters();

      expect(listNodes).toHaveBeenCalledExactlyOnceWith(
        { limit: NODE_PAGE_LIMIT },
        expect.objectContaining({ signal: expect.any(AbortSignal) as AbortSignal }),
      );
    });

    it('announces loading without blocking the other sections', async () => {
      vi.mocked(listNodes).mockReturnValue(createDeferred<NodeListResponse>().promise);

      await renderClusters();

      expect(within(getSection(NODES)).getByRole('status')).toBeInTheDocument();
      expect(screen.queryByText(/no nodes/i)).not.toBeInTheDocument();
      expect(getEntry(CLUSTERS, LOCAL.cluster_id)).toBeInTheDocument();
      expect(getEntry(NAMESPACES, 'payments')).toBeInTheDocument();
    });

    it('shows loading instead of a false empty state before effects run', () => {
      const html = renderToStaticMarkup(buildTree(buildScope()));

      expect(html).not.toMatch(/no nodes/i);
      expect(html).toMatch(/loading[^<]*nodes/i);
    });

    it('explains that the cluster has no nodes', async () => {
      vi.mocked(listNodes).mockResolvedValue(buildNodePage([]));

      await renderClusters();

      const section = within(getSection(NODES));
      expect(await section.findByText(/no nodes/i)).toBeInTheDocument();
      expect(section.queryByRole('table')).not.toBeInTheDocument();
      expect(section.queryByRole('alert')).not.toBeInTheDocument();
    });

    it('reports a node failure and recovers when retried', async () => {
      vi.mocked(listNodes).mockRejectedValueOnce(UPSTREAM_ERROR);
      const { scope } = await renderClusters();

      const alert = await within(getSection(NODES)).findByRole('alert');
      expect(alert).toHaveTextContent(SCOPE_ERROR.message);
      expect(alert).toHaveTextContent(SCOPE_ERROR.code);
      expect(alert).toHaveTextContent(SCOPE_ERROR.requestId);
      expect(screen.getAllByRole('alert')).toHaveLength(1);

      fireEvent.click(within(alert).getByRole('button', { name: /retry/i }));

      expect(await within(getSection(NODES)).findByText('node-a')).toBeInTheDocument();
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
      expect(listNodes).toHaveBeenCalledTimes(2);
      expect(scope.retryClusters).not.toHaveBeenCalled();
    });

    it('keeps reporting the failure when a retry also fails', async () => {
      vi.mocked(listNodes).mockRejectedValue(UPSTREAM_ERROR);
      await renderClusters();

      fireEvent.click(await within(getSection(NODES)).findByRole('button', { name: /retry/i }));

      await waitFor(() => {
        expect(listNodes).toHaveBeenCalledTimes(2);
      });
      expect(await within(getSection(NODES)).findByRole('alert')).toBeInTheDocument();
    });

    it('hides unexpected error details', async () => {
      vi.mocked(listNodes).mockRejectedValue(new Error('internal stack detail'));

      await renderClusters();

      expect(await within(getSection(NODES)).findByRole('alert')).not.toHaveTextContent(
        'internal stack detail',
      );
    });
  });

  describe('node pagination', () => {
    it('disables both controls when there is only one page', async () => {
      await renderClusters();
      await within(getSection(NODES)).findByText('node-a');

      expect(getPageButton('Next')).toBeDisabled();
      expect(getPageButton('Previous')).toBeDisabled();
    });

    it('walks forward and backward using the cursor of each page', async () => {
      mockThreeNodePages();
      await renderClusters();
      await within(getSection(NODES)).findByText('node-page-1');
      expect(getPageButton('Next')).toBeEnabled();
      expect(getPageButton('Previous')).toBeDisabled();

      await goToPage('Next', 'node-page-2');
      expect(screen.queryByText('node-page-1')).not.toBeInTheDocument();
      expect(getPageButton('Next')).toBeEnabled();
      expect(getPageButton('Previous')).toBeEnabled();

      await goToPage('Next', 'node-page-3');
      expect(getPageButton('Next')).toBeDisabled();

      await goToPage('Previous', 'node-page-2');
      await goToPage('Previous', 'node-page-1');
      expect(getPageButton('Previous')).toBeDisabled();
      expect(getRequestedCursors()).toEqual([
        undefined,
        'opaque-b',
        'opaque-c',
        'opaque-b',
        undefined,
      ]);
      for (const [params] of vi.mocked(listNodes).mock.calls) {
        expect(params?.limit).toBe(NODE_PAGE_LIMIT);
      }
    });

    it('retries the page that failed instead of the first page', async () => {
      mockThreeNodePages();
      await renderClusters();
      await within(getSection(NODES)).findByText('node-page-1');
      vi.mocked(listNodes).mockRejectedValueOnce(UPSTREAM_ERROR);

      fireEvent.click(getPageButton('Next'));
      const alert = await within(getSection(NODES)).findByRole('alert');
      fireEvent.click(within(alert).getByRole('button', { name: /retry/i }));

      expect(await within(getSection(NODES)).findByText('node-page-2')).toBeInTheDocument();
      expect(getRequestedCursors()).toEqual([undefined, 'opaque-b', 'opaque-b']);
    });

    it('returns to the first page whenever the active cluster changes', async () => {
      mockThreeNodePages();
      const { changeScope } = await renderClusters();
      await within(getSection(NODES)).findByText('node-page-1');
      await goToPage('Next', 'node-page-2');
      vi.mocked(listNodes).mockClear();

      await changeScope(STAGING_SCOPE);

      expect(await within(getSection(NODES)).findByText('node-page-1')).toBeInTheDocument();
      expect(getPageButton('Previous')).toBeDisabled();

      await changeScope({});

      expect(await within(getSection(NODES)).findByText('node-page-1')).toBeInTheDocument();
      expect(getPageButton('Previous')).toBeDisabled();
      // A cursor from one cluster must never be sent for another.
      expect(getRequestedCursors()).toEqual([undefined, undefined]);
    });

    it('ignores a late response for the previously active cluster', async () => {
      const stale = createDeferred<NodeListResponse>();
      vi.mocked(listNodes).mockReturnValueOnce(stale.promise);
      const { changeScope } = await renderClusters();

      await changeScope(STAGING_SCOPE);
      await within(getSection(NODES)).findByText('node-a');
      await act(async () => {
        stale.resolve(buildNodePage([buildNode('node-stale')]));
        await Promise.resolve();
      });

      expect(screen.queryByText('node-stale')).not.toBeInTheDocument();
      expect(within(getSection(NODES)).getByText('node-a')).toBeInTheDocument();
      expect(vi.mocked(listNodes).mock.calls[0][1]?.signal?.aborted).toBe(true);
    });

    it('allows returning to the previous page when a later page is empty', async () => {
      vi.mocked(listNodes)
        .mockResolvedValueOnce(buildNodePage([buildNode('node-page-1')], 'cursor-2'))
        .mockResolvedValueOnce(buildNodePage([]))
        .mockResolvedValueOnce(buildNodePage([buildNode('node-page-1')], 'cursor-2'));

      await renderClusters();
      await within(getSection(NODES)).findByText('node-page-1');

      fireEvent.click(getPageButton('Next'));
      expect(
        await within(getSection(NODES)).findByText(/no nodes on this page/i),
      ).toBeInTheDocument();

      fireEvent.click(getPageButton('Previous'));
      expect(await within(getSection(NODES)).findByText('node-page-1')).toBeInTheDocument();
    });

    it('allows returning to the previous page when a later page fails', async () => {
      vi.mocked(listNodes)
        .mockResolvedValueOnce(buildNodePage([buildNode('node-page-1')], 'cursor-2'))
        .mockRejectedValueOnce(
          new ApiError({
            status: 400,
            code: 'invalid_cursor',
            message: 'Cursor is invalid.',
            requestId: 'req-cur',
          }),
        )
        .mockResolvedValueOnce(buildNodePage([buildNode('node-page-1')], 'cursor-2'));

      await renderClusters();
      await within(getSection(NODES)).findByText('node-page-1');

      fireEvent.click(getPageButton('Next'));
      expect(await within(getSection(NODES)).findByRole('alert')).toHaveTextContent(
        'Cursor is invalid.',
      );
      expect(within(getSection(NODES)).queryByText(/showing 0 nodes/i)).not.toBeInTheDocument();

      fireEvent.click(getPageButton('Previous'));
      expect(await within(getSection(NODES)).findByText('node-page-1')).toBeInTheDocument();
    });

    it('preserves keyboard focus on the pagination button across page transitions', async () => {
      mockThreeNodePages();
      await renderClusters();
      await within(getSection(NODES)).findByText('node-page-1');

      const nextButton = getPageButton('Next');
      nextButton.focus();
      expect(nextButton).toHaveFocus();

      fireEvent.click(nextButton);
      await within(getSection(NODES)).findByText('node-page-2');

      expect(getPageButton('Next')).toHaveFocus();
    });

    it('keeps the current page when only the namespace changes', async () => {
      mockThreeNodePages();
      const { changeScope } = await renderClusters();
      await within(getSection(NODES)).findByText('node-page-1');
      await goToPage('Next', 'node-page-2');

      await changeScope({ selectedNamespace: 'payments' });

      expect(within(getSection(NODES)).getByText('node-page-2')).toBeInTheDocument();
      expect(listNodes).toHaveBeenCalledTimes(2);
    });
  });

  describe('namespaces', () => {
    it('shows the name and status of each namespace', async () => {
      await renderClusters({
        namespaces: [buildNamespace('payments'), buildNamespace('legacy', 'Terminating')],
      });

      expect(getEntry(NAMESPACES, 'payments')).toHaveTextContent('Active');
      expect(getEntry(NAMESPACES, 'legacy')).toHaveTextContent('Terminating');
    });

    it('selects a namespace as the active filter', async () => {
      const { scope } = await renderClusters();

      fireEvent.click(
        within(getEntry(NAMESPACES, 'payments')).getByRole('button', { name: /payments/i }),
      );

      expect(scope.setSelectedNamespace).toHaveBeenCalledExactlyOnceWith('payments');
    });

    it('marks only the selected namespace as current', async () => {
      const { changeScope } = await renderClusters();
      expect(getEntry(NAMESPACES, 'default')).not.toHaveAttribute('aria-current', 'true');
      expect(getEntry(NAMESPACES, 'payments')).not.toHaveAttribute('aria-current', 'true');

      await changeScope({ selectedNamespace: 'payments' });

      expect(getEntry(NAMESPACES, 'default')).not.toHaveAttribute('aria-current', 'true');
      expect(getEntry(NAMESPACES, 'payments')).toHaveAttribute('aria-current', 'true');
    });

    it('clears the filter back to all namespaces', async () => {
      const { scope } = await renderClusters({ selectedNamespace: 'payments' });

      fireEvent.click(
        within(getSection(NAMESPACES)).getByRole('button', { name: /all namespaces/i }),
      );

      expect(scope.setSelectedNamespace).toHaveBeenCalledExactlyOnceWith('');
    });

    it('announces loading without claiming that no namespaces exist', async () => {
      await renderClusters({ namespaces: [], isLoadingNamespaces: true });

      expect(within(getSection(NAMESPACES)).getByRole('status')).toBeInTheDocument();
      expect(screen.queryByText(/no namespaces/i)).not.toBeInTheDocument();
    });

    it('explains that the cluster has no namespaces', async () => {
      await renderClusters({ namespaces: [] });

      const section = within(getSection(NAMESPACES));
      expect(section.getByText(/no namespaces/i)).toBeInTheDocument();
      expect(section.queryByRole('alert')).not.toBeInTheDocument();
    });

    it('reports a namespace failure and retries only namespaces', async () => {
      const { scope } = await renderClusters({ namespaces: [], namespacesError: SCOPE_ERROR });

      const alert = within(getSection(NAMESPACES)).getByRole('alert');
      expect(alert).toHaveTextContent(SCOPE_ERROR.message);
      expect(screen.queryByText(/no namespaces/i)).not.toBeInTheDocument();
      expect(await within(getSection(NODES)).findByText('node-a')).toBeInTheDocument();

      fireEvent.click(within(alert).getByRole('button', { name: /retry/i }));

      expect(scope.retryNamespaces).toHaveBeenCalledOnce();
      expect(scope.retryClusters).not.toHaveBeenCalled();
      expect(listNodes).toHaveBeenCalledOnce();
    });
  });
});
