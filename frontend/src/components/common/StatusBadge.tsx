import type { ResourceHealth } from '../../types/kubernetes';

export type StatusVariant = ResourceHealth;

export interface StatusBadgeProps {
  status: StatusVariant;
  label?: string;
}

const STATUS_STYLES: Record<
  StatusVariant,
  { badgeClass: string; dotClass: string; defaultLabel: string }
> = {
  healthy: {
    badgeClass: 'border-emerald-500/40 bg-emerald-950/50 text-emerald-300',
    dotClass: 'bg-emerald-400',
    defaultLabel: 'Healthy',
  },
  degraded: {
    badgeClass: 'border-amber-500/40 bg-amber-950/50 text-amber-300',
    dotClass: 'bg-amber-400',
    defaultLabel: 'Degraded',
  },
  unhealthy: {
    badgeClass: 'border-rose-500/40 bg-rose-950/50 text-rose-300',
    dotClass: 'bg-rose-400',
    defaultLabel: 'Unhealthy',
  },
  unknown: {
    badgeClass: 'border-slate-600/60 bg-slate-800/70 text-slate-300',
    dotClass: 'bg-slate-400',
    defaultLabel: 'Unknown',
  },
};

/**
 * Accessible status badge that always pairs a decorative colour indicator with
 * visible text so status is never conveyed by colour alone.
 */
export function StatusBadge({ status, label }: StatusBadgeProps) {
  const style = STATUS_STYLES[status];
  const trimmedLabel = label?.trim();
  const displayText =
    trimmedLabel && trimmedLabel.toLowerCase() !== style.defaultLabel.toLowerCase()
      ? `${trimmedLabel} (${style.defaultLabel})`
      : style.defaultLabel;

  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium ${style.badgeClass}`}
    >
      <span aria-hidden="true" className={`h-1.5 w-1.5 rounded-full ${style.dotClass}`} />
      <span>{displayText}</span>
    </span>
  );
}
