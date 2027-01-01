import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { App } from './App';
import { CLUSTER_POLL_INTERVAL_MS } from './hooks/ClusterScopeProvider';
import { ApiError } from './services/apiClient';
import {
  getWorkloadHealth,
  listClusters,
  listEvents,
  listNamespaces,
  listNodes,
} from './services/kubernetesService';
import type {
  ClusterInfo,
  ClusterListResponse,
  Namespace,
  NamespaceListResponse,
} from './types/kubernetes';

vi.mock('./services/kubernetesService', () => ({
  getWorkloadHealth: vi.fn(),
  listClusters: vi.fn(),
  listEvents: vi.fn(),
  listNamespaces: vi.fn(),
  listNodes: vi.fn(),
}));

const SECTIONS = [
  { label: 'Overview', path: '/', isComingSoon: false },
  { label: 'Clusters', path: '/clusters', isComingSoon: false },
  { label: 'Workloads', path: '/workloads', isComingSoon: false },
  { label: 'AI Assistant', path: '/ai-assistant', isComingSoon: true },
  { label: 'Incidents', path: '/incidents', isComingSoon: true },
  { label: 'Logs and Events', path: '/logs-events', isComingSoon: false },
  { label: 'Knowledge Base', path: '/knowledge-base', isComingSoon: true },
  { label: 'Settings', path: '/settings', isComingSoon: true },
] as const;

const NON_DEFAULT_SECTIONS = SECTIONS.filter(({ path }) => path !== '/');
const COMING_SOON_SECTIONS = SECTIONS.filter(({ isComingSoon }) => isComingSoon);
const AVAILABLE_SECTIONS = SECTIONS.filter(({ isComingSoon }) => !isComingSoon);

const TIMESTAMP = '2026-01-01T00:00:00Z';

const UPSTREAM_ERROR = new ApiError({
  status: 503,
  code: 'kubernetes_unavailable',
  message: 'The Kubernetes API is unavailable.',
  requestId: '0b6f6c1e-6f0e-4e0a-9f43-0d8f3c6d2a11',
});

function buildCluster(clusterId: string, name: string): ClusterInfo {
  return {
    cluster_id: clusterId,
    name,
    kubernetes_version: 'v1.32.0',
    status: 'connected',
    timestamp: TIMESTAMP,
  };
}

function buildNamespace(name: string): Namespace {
  return {
    cluster_id: 'cluster-local',
    name,
    status: 'Active',
    labels: {},
    created_at: TIMESTAMP,
  };
}

const CLUSTERS: ClusterListResponse = {
  clusters: [buildCluster('cluster-local', 'Local'), buildCluster('cluster-staging', 'Staging')],
};

const NAMESPACES: NamespaceListResponse = {
  items: [buildNamespace('default'), buildNamespace('payments')],
  limit: 100,
  cluster_id: 'cluster-local',
};

function createDeferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise;
  });

  return { promise, resolve };
}

/** Exposes the in-memory router location so tests can assert on the URL. */
function LocationProbe() {
  const { pathname, search } = useLocation();

  return <div data-testid="location">{`${pathname}${search}`}</div>;
}

/** Renders the app at a URL and flushes service promises that are already settled. */
async function renderApp(initialEntry = '/'): Promise<void> {
  render(
    <MemoryRouter initialEntries={[initialEntry]}>
      <App />
      <LocationProbe />
    </MemoryRouter>,
  );
  await act(() => Promise.resolve());
}

function getCurrentUrl(): URL {
  return new URL(screen.getByTestId('location').textContent, 'http://localhost');
}

function getBanner(): HTMLElement {
  return screen.getByRole('banner');
}

function getPrimaryNavigation(): HTMLElement {
  return screen.getByRole('navigation', { name: 'Primary' });
}

/** Matches by prefix because coming-soon links carry an additional label. */
function getNavigationLink(label: string): HTMLElement {
  return within(getPrimaryNavigation()).getByRole('link', { name: new RegExp(`^${label}`) });
}

function getClusterSelector(): HTMLElement {
  return within(getBanner()).getByRole('combobox', { name: 'Cluster' });
}

function getNamespaceSelector(): HTMLElement {
  return within(getBanner()).getByRole('combobox', { name: 'Namespace' });
}

async function selectCluster(name: string, clusterId: string): Promise<void> {
  await within(getClusterSelector()).findByRole('option', { name });
  fireEvent.change(getClusterSelector(), { target: { value: clusterId } });
  await waitFor(() => {
    expect(getClusterSelector()).toHaveValue(clusterId);
  });
}

async function selectNamespace(name: string): Promise<void> {
  await within(getNamespaceSelector()).findByRole('option', { name });
  fireEvent.change(getNamespaceSelector(), { target: { value: name } });
  await waitFor(() => {
    expect(getNamespaceSelector()).toHaveValue(name);
  });
}

async function expectSelectedScope(clusterId: string, namespace: string): Promise<void> {
  await waitFor(() => {
    expect(getClusterSelector()).toHaveValue(clusterId);
    expect(getNamespaceSelector()).toHaveValue(namespace);
  });
}

function expectActiveView(label: string): void {
  const currentLinks = within(getPrimaryNavigation())
    .getAllByRole('link')
    .filter((link) => link.hasAttribute('aria-current'));

  expect(currentLinks).toEqual([getNavigationLink(label)]);
  expect(currentLinks[0]).toHaveAttribute('aria-current', 'page');
  expectViewHeading(label);
}

function expectViewHeading(label: string): void {
  expect(
    within(screen.getByRole('main')).getByRole('heading', {
      level: 1,
      name: new RegExp(`^${label}`),
    }),
  ).toBeInTheDocument();
}

describe('App', () => {
  beforeEach(() => {
    vi.resetAllMocks();
    vi.mocked(listClusters).mockResolvedValue(CLUSTERS);
    vi.mocked(listNamespaces).mockResolvedValue(NAMESPACES);
    vi.mocked(listNodes).mockResolvedValue({
      items: [],
      limit: 500,
      cluster_id: 'cluster-local',
    });
    vi.mocked(getWorkloadHealth).mockResolvedValue({
      cluster_id: 'cluster-local',
      overall_health: 'healthy',
      pods: { total: 0, healthy: 0, degraded: 0, unhealthy: 0, unknown: 0 },
      deployments: { total: 0, healthy: 0, degraded: 0, unhealthy: 0 },
    });
    vi.mocked(listEvents).mockResolvedValue({
      items: [],
      limit: 20,
      cluster_id: 'cluster-local',
    });
  });

  describe('layout shell', () => {
    it('renders the banner, sidebar, primary navigation and main landmarks', async () => {
      await renderApp();

      expect(getBanner()).toBeInTheDocument();
      expect(screen.getByRole('main')).toBeInTheDocument();
      expect(screen.getByRole('complementary')).toContainElement(getPrimaryNavigation());
    });

    it('provides a skip-to-main-content link targeting the main landmark', async () => {
      await renderApp();

      const skipLink = screen.getByRole('link', { name: 'Skip to main content' });
      expect(skipLink).toHaveAttribute('href', '#main-content');
      expect(screen.getByRole('main')).toHaveAttribute('id', 'main-content');
      expect(screen.getByRole('main')).toHaveAttribute('tabindex', '-1');
    });

    it('updates document.title when navigating between routes', async () => {
      await renderApp();
      expect(document.title).toBe('Overview · KubePilot');

      fireEvent.click(getNavigationLink('Workloads'));

      await waitFor(() => {
        expect(document.title).toBe('Workloads · KubePilot');
      });
    });

    it('shows the KubePilot brand in the top bar', async () => {
      await renderApp();

      expect(within(getBanner()).getByText('KubePilot')).toBeInTheDocument();
    });
  });

  describe('primary navigation', () => {
    it('links to every section in the planned order', async () => {
      await renderApp();

      const links = within(getPrimaryNavigation()).getAllByRole('link');
      expect(links).toHaveLength(SECTIONS.length);
      SECTIONS.forEach(({ label, path }, index) => {
        const link = links[index] as HTMLAnchorElement;
        expect(link).toHaveAccessibleName(new RegExp(`^${label}`));
        expect(new URL(link.href).pathname).toBe(path);
      });
    });

    it('keeps every link reachable by keyboard', async () => {
      await renderApp();

      for (const link of within(getPrimaryNavigation()).getAllByRole('link')) {
        expect(link.tagName).toBe('A');
        expect(link.tabIndex).toBe(0);
        link.focus();
        expect(link).toHaveFocus();
      }
    });

    it.each(COMING_SOON_SECTIONS)('labels $label as coming soon', async ({ label }) => {
      await renderApp();

      expect(getNavigationLink(label)).toHaveAccessibleName(/coming soon/i);
    });

    it.each(AVAILABLE_SECTIONS)('does not label $label as coming soon', async ({ label }) => {
      await renderApp();

      expect(getNavigationLink(label)).not.toHaveAccessibleName(/coming soon/i);
    });

    it.each(NON_DEFAULT_SECTIONS)(
      'opens $label when its link is clicked',
      async ({ label, path }) => {
        await renderApp();

        fireEvent.click(getNavigationLink(label));

        await waitFor(() => {
          expectActiveView(label);
        });
        expect(getCurrentUrl().pathname).toBe(path);
      },
    );

    it('returns to Overview after visiting another section', async () => {
      await renderApp('/workloads');

      fireEvent.click(getNavigationLink('Overview'));

      await waitFor(() => {
        expectActiveView('Overview');
      });
      expect(getCurrentUrl().pathname).toBe('/');
    });
  });

  describe('routing', () => {
    it.each(SECTIONS)('shows $label when opened directly at $path', async ({ label, path }) => {
      await renderApp(path);

      expectActiveView(label);
    });

    it.each(COMING_SOON_SECTIONS)(
      'explains in the main view that $label is coming soon',
      async ({ path }) => {
        await renderApp(path);

        expect(screen.getByRole('main')).toHaveTextContent(/coming soon/i);
      },
    );

    it('renders the clusters, nodes and namespaces view at /clusters', async () => {
      await renderApp('/clusters');

      const main = within(screen.getByRole('main'));
      for (const name of ['Clusters', 'Nodes', 'Namespaces']) {
        expect(main.getByRole('region', { name })).toBeInTheDocument();
      }
      expect(document.title).toBe('Clusters · KubePilot');
    });

    it('applies a namespace picked on /clusters to the shared scope', async () => {
      await renderApp('/clusters?cluster=cluster-staging');
      const namespaces = within(screen.getByRole('region', { name: 'Namespaces' }));

      fireEvent.click(await namespaces.findByRole('button', { name: /payments/i }));

      await expectSelectedScope('cluster-staging', 'payments');
      expect(getCurrentUrl().pathname).toBe('/clusters');
      expect(getCurrentUrl().searchParams.get('namespace')).toBe('payments');
    });

    it('falls back to Overview for an unknown route', async () => {
      await renderApp('/does-not-exist');

      expectViewHeading('Overview');
      expect(getPrimaryNavigation()).toBeInTheDocument();
    });

    it('keeps the selected scope when falling back from an unknown route', async () => {
      await renderApp('/does-not-exist?cluster=cluster-staging&namespace=payments');

      expectViewHeading('Overview');
      await expectSelectedScope('cluster-staging', 'payments');
    });
  });

  describe('cluster selector', () => {
    it('lists the available clusters and defaults to the first', async () => {
      await renderApp();

      const selector = within(getClusterSelector());
      expect(await selector.findByRole('option', { name: 'Local' })).toHaveValue('cluster-local');
      expect(selector.getByRole('option', { name: 'Staging' })).toHaveValue('cluster-staging');
      expect(getClusterSelector()).toHaveValue('cluster-local');
    });

    it('selects the cluster named in the URL', async () => {
      await renderApp('/?cluster=cluster-staging');

      await expectSelectedScope('cluster-staging', '');
    });

    it('falls back to the first cluster when the URL names an unknown cluster', async () => {
      await renderApp('/?cluster=cluster-unknown');

      await expectSelectedScope('cluster-local', '');
    });

    it('updates the URL when the cluster changes', async () => {
      await renderApp('/workloads');

      await selectCluster('Staging', 'cluster-staging');

      expect(getCurrentUrl().searchParams.get('cluster')).toBe('cluster-staging');
      expect(getCurrentUrl().pathname).toBe('/workloads');
    });

    it('announces that clusters are loading', async () => {
      vi.mocked(listClusters).mockReturnValue(createDeferred<ClusterListResponse>().promise);

      await renderApp();

      expect(getBanner()).toHaveTextContent(/loading clusters/i);
    });
  });

  describe('namespace selector', () => {
    it('lists All namespaces first, followed by the available namespaces', async () => {
      await renderApp();

      const selector = within(getNamespaceSelector());
      await selector.findByRole('option', { name: 'payments' });
      const options = selector.getAllByRole('option');
      expect(options.map((option) => option.textContent)).toEqual([
        'All namespaces',
        'default',
        'payments',
      ]);
      expect(options[0]).toHaveValue('');
      expect(getNamespaceSelector()).toHaveValue('');
    });

    it('selects the namespace named in the URL', async () => {
      await renderApp('/?namespace=payments');

      await expectSelectedScope('cluster-local', 'payments');
    });

    it('updates the URL when the namespace changes', async () => {
      await renderApp('/workloads');

      await selectNamespace('payments');

      expect(getCurrentUrl().searchParams.get('namespace')).toBe('payments');
      expect(getCurrentUrl().pathname).toBe('/workloads');
    });

    it('clears the namespace scope when All namespaces is selected', async () => {
      await renderApp('/?cluster=cluster-staging&namespace=payments');
      await expectSelectedScope('cluster-staging', 'payments');

      fireEvent.change(getNamespaceSelector(), { target: { value: '' } });

      await expectSelectedScope('cluster-staging', '');
      expect(getCurrentUrl().searchParams.get('namespace') ?? '').toBe('');
    });

    it('offers only All namespaces when the cluster returns none', async () => {
      vi.mocked(listNamespaces).mockResolvedValue({ ...NAMESPACES, items: [] });

      await renderApp();

      await waitFor(() => {
        const options = within(getNamespaceSelector()).getAllByRole('option');
        expect(options.map((option) => option.textContent)).toEqual(['All namespaces']);
      });
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    });

    it('announces that namespaces are loading', async () => {
      vi.mocked(listNamespaces).mockReturnValue(createDeferred<NamespaceListResponse>().promise);

      await renderApp();

      await waitFor(() => {
        expect(getBanner()).toHaveTextContent(/loading namespaces/i);
      });
    });

    it('loads namespaces across multiple pages using next_cursor', async () => {
      vi.mocked(listNamespaces)
        .mockResolvedValueOnce({
          items: [buildNamespace('default')],
          limit: 500,
          next_cursor: 'page-2',
          cluster_id: 'cluster-local',
        })
        .mockResolvedValueOnce({
          items: [buildNamespace('payments')],
          limit: 500,
          cluster_id: 'cluster-local',
        });

      await renderApp();

      const selector = within(getNamespaceSelector());
      expect(await selector.findByRole('option', { name: 'payments' })).toBeInTheDocument();
      expect(selector.getByRole('option', { name: 'default' })).toBeInTheDocument();
      expect(listNamespaces).toHaveBeenCalledTimes(2);
      expect(listNamespaces).toHaveBeenNthCalledWith(
        1,
        { limit: 500 },
        expect.objectContaining({ signal: expect.any(AbortSignal) as AbortSignal }),
      );
      expect(listNamespaces).toHaveBeenNthCalledWith(
        2,
        { limit: 500, cursor: 'page-2' },
        expect.objectContaining({ signal: expect.any(AbortSignal) as AbortSignal }),
      );
    });

    it('shows an accessible truncation notice when namespace pagination reaches the page cap', async () => {
      let page = 0;
      vi.mocked(listNamespaces).mockImplementation(() => {
        page += 1;
        return Promise.resolve({
          items: [buildNamespace(`ns-${String(page)}`)],
          limit: 500,
          next_cursor: `cursor-${String(page)}`,
          cluster_id: 'cluster-local',
        });
      });

      await renderApp();

      const notice = await within(getBanner()).findByText('List truncated');
      expect(notice).toHaveAttribute('id', 'namespace-truncation-notice');
      expect(getNamespaceSelector()).toHaveAttribute(
        'aria-describedby',
        'namespace-truncation-notice',
      );
      expect(listNamespaces).toHaveBeenCalledTimes(10);
    });

    it('stops and marks the list truncated when next_cursor repeats', async () => {
      vi.mocked(listNamespaces)
        .mockResolvedValueOnce({
          items: [buildNamespace('default')],
          limit: 500,
          next_cursor: 'stuck-cursor',
          cluster_id: 'cluster-local',
        })
        .mockResolvedValueOnce({
          items: [buildNamespace('payments')],
          limit: 500,
          next_cursor: 'stuck-cursor',
          cluster_id: 'cluster-local',
        });

      await renderApp();

      expect(await within(getBanner()).findByText('List truncated')).toBeInTheDocument();
      expect(listNamespaces).toHaveBeenCalledTimes(2);
    });

    it('displays an unknown URL namespace so the user can see and clear it', async () => {
      await renderApp('/?namespace=ghost');

      await expectSelectedScope('cluster-local', 'ghost');
      expect(within(getNamespaceSelector()).getByRole('option', { name: /ghost/i })).toHaveValue(
        'ghost',
      );

      fireEvent.change(getNamespaceSelector(), { target: { value: '' } });

      await expectSelectedScope('cluster-local', '');
      expect(getCurrentUrl().searchParams.get('namespace')).toBeNull();
    });

    it('keeps a URL namespace visible and clearable when namespace loading fails', async () => {
      vi.mocked(listNamespaces).mockRejectedValue(UPSTREAM_ERROR);

      await renderApp('/?namespace=payments');

      expect(await screen.findByRole('alert')).toHaveTextContent(/namespace/i);
      expect(getNamespaceSelector()).toHaveValue('payments');

      fireEvent.change(getNamespaceSelector(), { target: { value: '' } });

      await expectSelectedScope('cluster-local', '');
    });

    it('fetches namespaces once on initial load', async () => {
      await renderApp();
      await within(getNamespaceSelector()).findByRole('option', { name: 'payments' });

      expect(listNamespaces).toHaveBeenCalledTimes(1);
    });
  });

  describe('shared scope', () => {
    it('preserves the selected cluster and namespace while navigating', async () => {
      await renderApp();
      await selectCluster('Staging', 'cluster-staging');
      await selectNamespace('payments');

      for (const { label, path } of [...NON_DEFAULT_SECTIONS, SECTIONS[0]]) {
        fireEvent.click(getNavigationLink(label));

        await waitFor(() => {
          expectActiveView(label);
        });
        await expectSelectedScope('cluster-staging', 'payments');
        const { pathname, searchParams } = getCurrentUrl();
        expect(pathname).toBe(path);
        expect(searchParams.get('cluster')).toBe('cluster-staging');
        expect(searchParams.get('namespace')).toBe('payments');
      }
    });

    it('restores both selections from a deep link', async () => {
      await renderApp('/logs-events?cluster=cluster-staging&namespace=payments');

      expectActiveView('Logs and Events');
      await expectSelectedScope('cluster-staging', 'payments');
    });
  });

  describe('connection status', () => {
    it('changes from Connecting to Connected once clusters load', async () => {
      const clusters = createDeferred<ClusterListResponse>();
      vi.mocked(listClusters).mockReturnValue(clusters.promise);
      await renderApp();

      expect(within(getBanner()).getByText('Connecting')).toBeInTheDocument();
      expect(within(getBanner()).queryByText('Connected')).not.toBeInTheDocument();
      expect(within(getBanner()).queryByText('Disconnected')).not.toBeInTheDocument();

      clusters.resolve(CLUSTERS);

      expect(await within(getBanner()).findByText('Connected')).toBeInTheDocument();
      expect(within(getBanner()).queryByText('Connecting')).not.toBeInTheDocument();
    });

    it('shows Disconnected when loading clusters fails', async () => {
      vi.mocked(listClusters).mockRejectedValue(UPSTREAM_ERROR);

      await renderApp();

      expect(await within(getBanner()).findByText('Disconnected')).toBeInTheDocument();
      expect(within(getBanner()).queryByText('Connected')).not.toBeInTheDocument();
      expect(listClusters).toHaveBeenCalled();
    });

    it('shows Disconnected without an error when no clusters are returned', async () => {
      vi.mocked(listClusters).mockResolvedValue({ clusters: [] });

      await renderApp();

      expect(await within(getBanner()).findByText('Disconnected')).toBeInTheDocument();
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
      expect(listClusters).toHaveBeenCalled();
    });

    it('updates live connection status when background polling fails and recovers', async () => {
      vi.useFakeTimers();
      try {
        await renderApp();
        expect(within(getBanner()).getByText('Connected')).toBeInTheDocument();

        vi.mocked(listClusters).mockRejectedValueOnce(UPSTREAM_ERROR);
        await act(async () => {
          await vi.advanceTimersByTimeAsync(CLUSTER_POLL_INTERVAL_MS);
        });

        expect(within(getBanner()).getByText('Disconnected')).toBeInTheDocument();
        expect(getClusterSelector()).toHaveValue('cluster-local');

        vi.mocked(listClusters).mockResolvedValueOnce(CLUSTERS);
        await act(async () => {
          await vi.advanceTimersByTimeAsync(CLUSTER_POLL_INTERVAL_MS);
        });

        expect(within(getBanner()).getByText('Connected')).toBeInTheDocument();
      } finally {
        vi.useRealTimers();
      }
    });

    it('pauses background polling while the tab is hidden and refreshes when visible', async () => {
      vi.useFakeTimers();
      const visibilityGetter = vi.spyOn(document, 'visibilityState', 'get');
      try {
        visibilityGetter.mockReturnValue('visible');
        await renderApp();
        const callsAfterMount = vi.mocked(listClusters).mock.calls.length;

        visibilityGetter.mockReturnValue('hidden');
        await act(async () => {
          await vi.advanceTimersByTimeAsync(CLUSTER_POLL_INTERVAL_MS * 2);
        });
        expect(vi.mocked(listClusters).mock.calls.length).toBe(callsAfterMount);

        visibilityGetter.mockReturnValue('visible');
        await act(async () => {
          document.dispatchEvent(new Event('visibilitychange'));
          await Promise.resolve();
        });
        expect(vi.mocked(listClusters).mock.calls.length).toBe(callsAfterMount + 1);
      } finally {
        visibilityGetter.mockRestore();
        vi.useRealTimers();
      }
    });

    it('prevents overlapping background cluster polls while a poll is still pending', async () => {
      vi.useFakeTimers();
      try {
        await renderApp();
        const callsAfterMount = vi.mocked(listClusters).mock.calls.length;

        const pendingPoll = createDeferred<ClusterListResponse>();
        vi.mocked(listClusters).mockReturnValueOnce(pendingPoll.promise);

        await act(async () => {
          await vi.advanceTimersByTimeAsync(CLUSTER_POLL_INTERVAL_MS * 2);
        });

        expect(vi.mocked(listClusters).mock.calls.length).toBe(callsAfterMount + 1);

        pendingPoll.resolve(CLUSTERS);
        await act(() => Promise.resolve());
      } finally {
        vi.useRealTimers();
      }
    });

    it('preserves the last known cluster selection when manual Retry also fails', async () => {
      vi.useFakeTimers();
      try {
        await renderApp();
        expect(getClusterSelector()).toHaveValue('cluster-local');

        vi.mocked(listClusters).mockRejectedValue(UPSTREAM_ERROR);
        await act(async () => {
          await vi.advanceTimersByTimeAsync(CLUSTER_POLL_INTERVAL_MS);
        });

        expect(within(getBanner()).getByText('Disconnected')).toBeInTheDocument();
        expect(getClusterSelector()).toHaveValue('cluster-local');

        fireEvent.click(screen.getByRole('button', { name: /retry/i }));
        await act(() => Promise.resolve());

        expect(within(getBanner()).getByText('Disconnected')).toBeInTheDocument();
        expect(getClusterSelector()).toHaveValue('cluster-local');
      } finally {
        vi.useRealTimers();
      }
    });
  });

  describe('fetch failures', () => {
    it('reports a cluster failure and recovers when retried', async () => {
      vi.mocked(listClusters).mockRejectedValue(UPSTREAM_ERROR);
      await renderApp();
      expect(await screen.findByRole('alert')).toHaveTextContent(/cluster/i);

      vi.mocked(listClusters).mockResolvedValue(CLUSTERS);
      fireEvent.click(screen.getByRole('button', { name: /retry/i }));

      expect(await within(getBanner()).findByText('Connected')).toBeInTheDocument();
      expect(getClusterSelector()).toHaveValue('cluster-local');
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    });

    it('reports a namespace failure and recovers when retried', async () => {
      vi.mocked(listNamespaces).mockRejectedValue(UPSTREAM_ERROR);
      await renderApp();
      expect(await screen.findByRole('alert')).toHaveTextContent(/namespace/i);
      expect(within(getBanner()).getByText('Connected')).toBeInTheDocument();

      vi.mocked(listNamespaces).mockResolvedValue(NAMESPACES);
      fireEvent.click(screen.getByRole('button', { name: /retry/i }));

      expect(
        await within(getNamespaceSelector()).findByRole('option', { name: 'payments' }),
      ).toBeInTheDocument();
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    });

    it('keeps reporting the failure when a retry also fails', async () => {
      vi.mocked(listClusters).mockRejectedValue(UPSTREAM_ERROR);
      await renderApp();
      await screen.findByRole('alert');
      const callsBeforeRetry = vi.mocked(listClusters).mock.calls.length;

      fireEvent.click(screen.getByRole('button', { name: /retry/i }));

      await waitFor(() => {
        expect(vi.mocked(listClusters).mock.calls.length).toBeGreaterThan(callsBeforeRetry);
      });
      expect(await screen.findByRole('alert')).toHaveTextContent(/cluster/i);
      expect(within(getBanner()).getByText('Disconnected')).toBeInTheDocument();
    });

    it('keeps navigation usable when both requests fail', async () => {
      vi.mocked(listClusters).mockRejectedValue(UPSTREAM_ERROR);
      vi.mocked(listNamespaces).mockRejectedValue(UPSTREAM_ERROR);
      await renderApp();

      fireEvent.click(getNavigationLink('Workloads'));

      await waitFor(() => {
        expectActiveView('Workloads');
      });
    });
  });

  it('keeps both selectors reachable by keyboard', async () => {
    await renderApp();
    await within(getNamespaceSelector()).findByRole('option', { name: 'payments' });

    for (const selector of [getClusterSelector(), getNamespaceSelector()]) {
      expect(selector).toBeEnabled();
      expect(selector.tabIndex).toBe(0);
      selector.focus();
      expect(selector).toHaveFocus();
    }
  });
});
