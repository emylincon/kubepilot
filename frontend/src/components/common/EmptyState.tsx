import type { ReactNode } from 'react';

export interface EmptyStateProps {
  title: string;
  description?: string;
  action?: ReactNode;
}

/**
 * Accessible empty state for data views with no matching resources.
 */
export function EmptyState({ title, description, action }: EmptyStateProps) {
  return (
    <div className="rounded-lg border border-slate-800 bg-slate-900/60 px-6 py-8 text-center">
      <h2 className="text-base font-semibold text-slate-100">{title}</h2>
      {description !== undefined ? (
        <p className="mt-2 text-sm text-slate-400">{description}</p>
      ) : null}
      {action !== undefined ? <div className="mt-4">{action}</div> : null}
    </div>
  );
}
