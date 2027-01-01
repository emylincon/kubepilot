import { useEffect } from 'react';

import { useClusterScope } from '../hooks/useClusterScope';

export interface SectionPlaceholderPageProps {
  title: string;
  description: string;
  isComingSoon: boolean;
}

/**
 * Placeholder view for sections without a dedicated page.
 */
export function SectionPlaceholderPage({
  title,
  description,
  isComingSoon,
}: SectionPlaceholderPageProps) {
  const { selectedCluster, selectedNamespace } = useClusterScope();

  useEffect(() => {
    document.title = `${title} · KubePilot`;
  }, [title]);

  return (
    <section className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-2xl font-semibold tracking-tight text-slate-50">{title}</h1>
        {isComingSoon ? (
          <span className="rounded-full border border-slate-700 bg-slate-800 px-2.5 py-0.5 text-xs font-medium text-slate-300">
            Coming soon
          </span>
        ) : null}
      </div>

      <p className="max-w-2xl text-sm text-slate-400">{description}</p>

      {isComingSoon ? (
        <p className="max-w-2xl text-sm text-slate-400">
          This section is coming soon in an upcoming phase.
        </p>
      ) : (
        <dl className="flex flex-wrap gap-6 rounded-lg border border-slate-800 bg-slate-900/50 p-4 text-xs text-slate-400">
          <div>
            <dt className="font-medium text-slate-500">Active cluster</dt>
            <dd className="mt-1 font-mono text-slate-200">
              {selectedCluster ? selectedCluster.name : 'None'}
            </dd>
          </div>
          <div>
            <dt className="font-medium text-slate-500">Active namespace</dt>
            <dd className="mt-1 font-mono text-slate-200">
              {selectedNamespace || 'All namespaces'}
            </dd>
          </div>
        </dl>
      )}
    </section>
  );
}
