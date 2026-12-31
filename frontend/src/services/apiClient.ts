import type { ErrorResponse } from '../types/kubernetes';

export const API_BASE_PATH = '/api/v1';
export const DEFAULT_TIMEOUT_MS = 15_000;

export type QueryParams = Record<string, string | number | boolean | undefined>;

export interface RequestOptions {
  signal?: AbortSignal;
  timeoutMs?: number;
  requestId?: string;
}

/**
 * Normalised error thrown by the frontend HTTP client for API, HTTP, timeout,
 * abort, and network failures.
 */
export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly requestId?: string;

  constructor(options: { status: number; code: string; message: string; requestId?: string }) {
    super(options.message);
    this.name = 'ApiError';
    this.status = options.status;
    this.code = options.code;
    this.requestId = options.requestId;
  }
}

/**
 * Type guard that narrows an unknown caught value to {@link ApiError}.
 */
export function isApiError(value: unknown): value is ApiError {
  return value instanceof ApiError;
}

function buildUrl(path: string, params?: QueryParams): string {
  const normalizedPath = path.startsWith('/') ? path : `/${path}`;
  const baseUrl = `${API_BASE_PATH}${normalizedPath}`;

  if (!params) {
    return baseUrl;
  }

  const searchParams = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined) {
      searchParams.set(key, String(value));
    }
  }

  const query = searchParams.toString();
  return query ? `${baseUrl}?${query}` : baseUrl;
}

function isStructuredErrorResponse(value: unknown): value is ErrorResponse {
  if (typeof value !== 'object' || value === null || !('error' in value)) {
    return false;
  }

  const detail = value.error;
  if (typeof detail !== 'object' || detail === null) {
    return false;
  }

  const record = detail as Record<string, unknown>;
  return (
    typeof record.code === 'string' &&
    record.code.length > 0 &&
    typeof record.message === 'string' &&
    record.message.length > 0 &&
    typeof record.request_id === 'string' &&
    record.request_id.length > 0
  );
}

async function parseErrorResponse(response: Response, signal: AbortSignal): Promise<ApiError> {
  try {
    const body: unknown = await response.json();
    if (isStructuredErrorResponse(body)) {
      return new ApiError({
        status: response.status,
        code: body.error.code,
        message: body.error.message,
        requestId: body.error.request_id,
      });
    }
  } catch (err: unknown) {
    if (signal.aborted) {
      throw err;
    }
  }

  return new ApiError({
    status: response.status,
    code: 'http_error',
    message: `Request failed with status ${String(response.status)}.`,
    requestId: response.headers.get('X-Request-ID') ?? undefined,
  });
}

/**
 * Performs a typed GET request against the single `/api/v1` proxy origin with
 * timeout enforcement, caller `AbortSignal` support, and structured error
 * normalisation.
 */
export async function apiGet<T>(
  path: string,
  params?: QueryParams,
  options?: RequestOptions,
): Promise<T> {
  const timeoutMs = options?.timeoutMs ?? DEFAULT_TIMEOUT_MS;
  const externalSignal = options?.signal;

  if (externalSignal?.aborted) {
    throw new ApiError({
      status: 0,
      code: 'aborted',
      message: 'The request was cancelled.',
    });
  }

  const controller = new AbortController();
  const timeoutState = { expired: false };

  const onExternalAbort = () => {
    controller.abort();
  };

  externalSignal?.addEventListener('abort', onExternalAbort, { once: true });

  const timeoutId = setTimeout(() => {
    timeoutState.expired = true;
    controller.abort();
  }, timeoutMs);

  const headers: Record<string, string> = {
    Accept: 'application/json',
  };
  if (options?.requestId !== undefined) {
    headers['X-Request-ID'] = options.requestId;
  }

  try {
    const response = await fetch(buildUrl(path, params), {
      method: 'GET',
      headers,
      signal: controller.signal,
    });

    if (!response.ok) {
      throw await parseErrorResponse(response, controller.signal);
    }

    try {
      return (await response.json()) as T;
    } catch (err: unknown) {
      if (!(err instanceof SyntaxError)) {
        throw err;
      }
      throw new ApiError({
        status: response.status,
        code: 'invalid_response',
        message: 'Received an invalid JSON response from the server.',
        requestId: response.headers.get('X-Request-ID') ?? undefined,
      });
    }
  } catch (err: unknown) {
    if (isApiError(err)) {
      throw err;
    }
    if (timeoutState.expired) {
      throw new ApiError({
        status: 0,
        code: 'timeout',
        message: `Request timed out after ${String(timeoutMs)} ms.`,
      });
    }
    if (externalSignal?.aborted) {
      throw new ApiError({
        status: 0,
        code: 'aborted',
        message: 'The request was cancelled.',
      });
    }
    throw new ApiError({
      status: 0,
      code: 'network_error',
      message: 'Unable to reach the server. Check your network connection.',
    });
  } finally {
    clearTimeout(timeoutId);
    externalSignal?.removeEventListener('abort', onExternalAbort);
  }
}
