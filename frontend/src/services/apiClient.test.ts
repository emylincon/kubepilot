import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { API_BASE_PATH, ApiError, DEFAULT_TIMEOUT_MS, apiGet, isApiError } from './apiClient';

const REQUEST_ID = '0b6f6c1e-6f0e-4e0a-9f43-0d8f3c6d2a11';

const fetchMock = vi.fn<typeof fetch>();

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

function abortError(): DOMException {
  return new DOMException('The operation was aborted.', 'AbortError');
}

/** Mimics a server that never responds: like real fetch, it only settles when aborted. */
const hangingFetch: typeof fetch = (_input, init) =>
  new Promise((_resolve, reject) => {
    const signal = init?.signal;
    if (signal?.aborted) {
      reject(abortError());
      return;
    }
    signal?.addEventListener('abort', () => {
      reject(abortError());
    });
  });

/** Mimics a server that sends headers and then stalls while streaming the body. */
function stalledBodyFetch(status = 200): typeof fetch {
  return (_input, init) => {
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        init?.signal?.addEventListener('abort', () => {
          controller.error(abortError());
        });
      },
    });
    return Promise.resolve(new Response(body, { status }));
  };
}

function requestedUrl(): URL {
  const input = fetchMock.mock.calls[0][0];
  return new URL(input instanceof Request ? input.url : input, 'http://localhost');
}

function requestedHeaders(): Headers {
  return new Headers(fetchMock.mock.calls[0][1]?.headers);
}

async function captureApiError(request: Promise<unknown>): Promise<ApiError> {
  try {
    await request;
  } catch (error: unknown) {
    if (isApiError(error)) {
      return error;
    }
    throw error;
  }
  throw new Error('Expected the request to fail with an ApiError');
}

describe('apiClient', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', fetchMock);
  });

  afterEach(() => {
    fetchMock.mockReset();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('exposes the proxy base path and default timeout', () => {
    expect(API_BASE_PATH).toBe('/api/v1');
    expect(DEFAULT_TIMEOUT_MS).toBe(15_000);
  });

  describe('request construction', () => {
    it('requests the path under the API base path on the current origin', async () => {
      fetchMock.mockResolvedValue(jsonResponse({}));

      await apiGet('/pods');

      expect(fetchMock).toHaveBeenCalledOnce();
      expect(fetchMock.mock.calls[0][0]).toBe('/api/v1/pods');
    });

    it('uses the GET method', async () => {
      fetchMock.mockResolvedValue(jsonResponse({}));

      await apiGet('/pods');

      expect(fetchMock.mock.calls[0][1]?.method ?? 'GET').toBe('GET');
    });

    it('serialises string, number and boolean query parameters', async () => {
      fetchMock.mockResolvedValue(jsonResponse({}));

      await apiGet('/pods', { namespace: 'payments', limit: 25, previous: true });

      expect(requestedUrl().pathname).toBe('/api/v1/pods');
      expect(Object.fromEntries(requestedUrl().searchParams)).toEqual({
        namespace: 'payments',
        limit: '25',
        previous: 'true',
      });
    });

    it('omits undefined parameters but keeps falsy values', async () => {
      fetchMock.mockResolvedValue(jsonResponse({}));

      await apiGet('/pods', { namespace: undefined, limit: 0, previous: false, status: '' });

      expect(Object.fromEntries(requestedUrl().searchParams)).toEqual({
        limit: '0',
        previous: 'false',
        status: '',
      });
    });

    it('omits the query string when every parameter is undefined', async () => {
      fetchMock.mockResolvedValue(jsonResponse({}));

      await apiGet('/pods', { namespace: undefined });

      expect(fetchMock.mock.calls[0][0]).toBe('/api/v1/pods');
    });

    it('escapes reserved characters in query values', async () => {
      fetchMock.mockResolvedValue(jsonResponse({}));
      const selector = 'app=payments&env in (prod,staging)#1';

      await apiGet('/pods', { label_selector: selector });

      expect([...requestedUrl().searchParams]).toEqual([['label_selector', selector]]);
      expect(requestedUrl().hash).toBe('');
    });

    it('accepts JSON and omits the request ID header by default', async () => {
      fetchMock.mockResolvedValue(jsonResponse({}));

      await apiGet('/pods');

      expect(requestedHeaders().get('Accept')).toBe('application/json');
      expect(requestedHeaders().has('X-Request-ID')).toBe(false);
    });

    it('sends the caller-provided request ID', async () => {
      fetchMock.mockResolvedValue(jsonResponse({}));

      await apiGet('/pods', undefined, { requestId: REQUEST_ID });

      expect(requestedHeaders().get('X-Request-ID')).toBe(REQUEST_ID);
    });
  });

  it('resolves with the parsed JSON body', async () => {
    const body = { items: [], limit: 50, cluster_id: 'local' };
    fetchMock.mockResolvedValue(jsonResponse(body));

    await expect(apiGet<typeof body>('/pods')).resolves.toEqual(body);
  });

  describe('HTTP errors', () => {
    it.each([
      { status: 400, code: 'invalid_limit', message: "Query parameter 'limit' is invalid." },
      { status: 403, code: 'kubernetes_forbidden', message: 'Access is forbidden.' },
      { status: 404, code: 'pod_not_found', message: 'Pod payments/api was not found.' },
      { status: 503, code: 'service_unavailable', message: 'Service is not ready.' },
    ])('preserves the structured $status $code error', async ({ status, code, message }) => {
      fetchMock.mockResolvedValue(
        jsonResponse({ error: { code, message, request_id: REQUEST_ID } }, status),
      );

      const error = await captureApiError(apiGet('/pods'));

      expect(error).toMatchObject({ status, code, message, requestId: REQUEST_ID });
    });

    it.each([
      { name: 'HTML', body: '<html>secret-upstream-detail</html>' },
      { name: 'empty', body: '' },
      { name: 'truncated JSON', body: '{"error": {"code": "secret-upstream-detail"' },
      { name: 'null JSON', body: 'null' },
      { name: 'JSON without an error', body: '{"detail": "secret-upstream-detail"}' },
      { name: 'JSON with a null error', body: '{"error": null}' },
      {
        name: 'JSON with mistyped error fields',
        body: '{"error": {"code": 42, "message": {"text": "secret-upstream-detail"}}}',
      },
    ])('maps a $name error body to a safe http_error', async ({ body }) => {
      fetchMock.mockResolvedValue(new Response(body, { status: 502 }));

      const error = await captureApiError(apiGet('/pods'));

      expect(error).toMatchObject({ status: 502, code: 'http_error' });
      expect(error.message).not.toBe('');
      expect(error.message).not.toContain('secret-upstream-detail');
    });

    it('preserves X-Request-ID header on unstructured HTTP errors', async () => {
      fetchMock.mockResolvedValue(
        new Response('Bad Gateway', {
          status: 502,
          headers: { 'X-Request-ID': REQUEST_ID },
        }),
      );

      const error = await captureApiError(apiGet('/pods'));

      expect(error).toMatchObject({
        status: 502,
        code: 'http_error',
        requestId: REQUEST_ID,
      });
    });

    it('preserves HTTP status and X-Request-ID if a non-2xx error body drops mid-stream', async () => {
      const body = new ReadableStream<Uint8Array>({
        start(controller) {
          controller.error(new TypeError('network connection lost'));
        },
      });
      fetchMock.mockResolvedValue(
        new Response(body, {
          status: 503,
          headers: { 'X-Request-ID': REQUEST_ID },
        }),
      );

      const error = await captureApiError(apiGet('/pods'));

      expect(error).toMatchObject({
        status: 503,
        code: 'http_error',
        requestId: REQUEST_ID,
      });
    });

    it('fails with invalid_response and preserves X-Request-ID on malformed 200 JSON', async () => {
      fetchMock.mockResolvedValue(
        new Response('not-json', {
          status: 200,
          headers: { 'Content-Type': 'application/json', 'X-Request-ID': REQUEST_ID },
        }),
      );

      const error = await captureApiError(apiGet('/pods'));

      expect(error).toMatchObject({
        status: 200,
        code: 'invalid_response',
        requestId: REQUEST_ID,
      });
    });
  });

  it('maps a network failure to network_error', async () => {
    fetchMock.mockRejectedValue(new TypeError('Failed to fetch'));

    const error = await captureApiError(apiGet('/pods'));

    expect(error).toMatchObject({ status: 0, code: 'network_error' });
    expect(error.message).not.toBe('');
  });

  describe('timeouts', () => {
    beforeEach(() => {
      vi.useFakeTimers();
    });

    it.each([
      { name: 'the default timeout', options: undefined, timeoutMs: 15_000 },
      { name: 'a custom timeout', options: { timeoutMs: 500 }, timeoutMs: 500 },
    ])('fails with timeout only once $name elapses', async ({ options, timeoutMs }) => {
      fetchMock.mockImplementation(hangingFetch);
      const onSettled = vi.fn();
      const pendingError = captureApiError(apiGet('/pods', undefined, options)).finally(onSettled);

      await vi.advanceTimersByTimeAsync(timeoutMs - 1);
      expect(onSettled).not.toHaveBeenCalled();

      await vi.advanceTimersByTimeAsync(1);
      expect(await pendingError).toMatchObject({ status: 0, code: 'timeout' });
    });

    it('still applies the timeout when the caller provides a signal', async () => {
      fetchMock.mockImplementation(hangingFetch);
      const { signal } = new AbortController();
      const pendingError = captureApiError(apiGet('/pods', undefined, { signal, timeoutMs: 500 }));

      await vi.advanceTimersByTimeAsync(500);

      expect(await pendingError).toMatchObject({ status: 0, code: 'timeout' });
    });

    it('applies the timeout while the response body is stalled', async () => {
      fetchMock.mockImplementation(stalledBodyFetch(200));
      const pendingError = captureApiError(apiGet('/pods', undefined, { timeoutMs: 500 }));

      await vi.advanceTimersByTimeAsync(500);

      expect(await pendingError).toMatchObject({ status: 0, code: 'timeout' });
    });

    it('fails with timeout when a non-2xx error body stalls past the timeout', async () => {
      fetchMock.mockImplementation(stalledBodyFetch(503));
      const pendingError = captureApiError(apiGet('/pods', undefined, { timeoutMs: 100 }));

      await vi.advanceTimersByTimeAsync(100);

      expect(await pendingError).toMatchObject({ status: 0, code: 'timeout' });
    });

    it('leaves no timer running after a successful request', async () => {
      fetchMock.mockResolvedValue(jsonResponse({}));

      await apiGet('/pods');

      expect(vi.getTimerCount()).toBe(0);
    });

    it('leaves no timer running after a failed request', async () => {
      fetchMock.mockRejectedValue(new TypeError('Failed to fetch'));

      await captureApiError(apiGet('/pods'));

      expect(vi.getTimerCount()).toBe(0);
    });
  });

  describe('caller cancellation', () => {
    it('fails with aborted when the caller aborts an in-flight request', async () => {
      fetchMock.mockImplementation(hangingFetch);
      const controller = new AbortController();
      const pendingError = captureApiError(
        apiGet('/pods', undefined, { signal: controller.signal }),
      );

      controller.abort();

      expect(await pendingError).toMatchObject({ status: 0, code: 'aborted' });
    });

    it('fails with aborted when the signal is already aborted', async () => {
      fetchMock.mockImplementation(hangingFetch);
      const controller = new AbortController();
      controller.abort();

      const error = await captureApiError(
        apiGet('/pods', undefined, { signal: controller.signal }),
      );

      expect(error).toMatchObject({ status: 0, code: 'aborted' });
    });

    it('fails with aborted when the caller aborts while reading a non-2xx error body', async () => {
      fetchMock.mockImplementation(stalledBodyFetch(503));

      const controller = new AbortController();
      const pendingError = captureApiError(
        apiGet('/pods', undefined, { signal: controller.signal }),
      );
      await Promise.resolve();
      controller.abort();

      expect(await pendingError).toMatchObject({ status: 0, code: 'aborted' });
    });
  });

  describe('isApiError', () => {
    it('recognises errors thrown by the client', async () => {
      fetchMock.mockRejectedValue(new TypeError('Failed to fetch'));

      const error: unknown = await apiGet('/pods').catch((reason: unknown) => reason);

      expect(isApiError(error)).toBe(true);
      expect(error).toBeInstanceOf(ApiError);
      expect(error).toBeInstanceOf(Error);
    });

    it.each([
      { name: 'a generic Error', value: new Error('boom') },
      { name: 'null', value: null },
      { name: 'undefined', value: undefined },
      { name: 'a string', value: 'timeout' },
      { name: 'an empty object', value: {} },
    ])('rejects $name', ({ value }) => {
      expect(isApiError(value)).toBe(false);
    });
  });
});
