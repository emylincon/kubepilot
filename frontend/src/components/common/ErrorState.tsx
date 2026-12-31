export interface ErrorStateProps {
  title?: string;
  message: string;
  code?: string;
  requestId?: string;
  onRetry?: () => void;
}

/**
 * Accessible error alert displaying a safe user-facing message, optional
 * diagnostic metadata, and an optional retry action.
 */
export function ErrorState({
  title = 'Something went wrong',
  message,
  code,
  requestId,
  onRetry,
}: ErrorStateProps) {
  return (
    <div
      role="alert"
      className="rounded-lg border border-rose-500/40 bg-rose-950/30 px-5 py-4 text-sm text-rose-100"
    >
      <h2 className="font-semibold text-rose-200">{title}</h2>
      <p className="mt-1 wrap-anywhere text-rose-100/90">{message}</p>
      {code !== undefined || requestId !== undefined ? (
        <dl className="mt-3 flex flex-wrap gap-x-4 gap-y-1 text-xs text-rose-200/80">
          {code !== undefined ? (
            <div className="flex min-w-0 items-center gap-1">
              <dt className="shrink-0 font-medium">Code:</dt>
              <dd className="font-mono wrap-anywhere">{code}</dd>
            </div>
          ) : null}
          {requestId !== undefined ? (
            <div className="flex min-w-0 items-center gap-1">
              <dt className="shrink-0 font-medium">Request ID:</dt>
              <dd className="font-mono wrap-anywhere">{requestId}</dd>
            </div>
          ) : null}
        </dl>
      ) : null}
      {onRetry !== undefined ? (
        <div className="mt-4">
          <button
            type="button"
            onClick={onRetry}
            className="rounded-md border border-rose-400/50 bg-rose-900/50 px-3 py-1.5 text-xs font-medium text-rose-100 hover:bg-rose-900 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-sky-400"
          >
            Retry
          </button>
        </div>
      ) : null}
    </div>
  );
}
