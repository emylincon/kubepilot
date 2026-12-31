export interface LoadingStateProps {
  message?: string;
}

/**
 * Accessible loading indicator that politely announces progress to assistive
 * technology.
 */
export function LoadingState({ message = 'Loading...' }: LoadingStateProps) {
  return (
    <div
      role="status"
      aria-live="polite"
      className="flex items-center gap-3 rounded-lg border border-slate-800 bg-slate-900/60 px-4 py-6 text-sm text-slate-300"
    >
      <span
        aria-hidden="true"
        className="h-4 w-4 animate-spin rounded-full border-2 border-slate-600 border-t-sky-400 motion-reduce:animate-none"
      />
      <span>{message}</span>
    </div>
  );
}
