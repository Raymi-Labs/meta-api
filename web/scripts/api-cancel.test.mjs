import assert from 'node:assert/strict';
import { test, mock } from 'bun:test';
import axios from 'axios';

const toastErrors = [];
const toastInfos = [];
const storageMap = new Map();

if (typeof globalThis.window === 'undefined') {
  globalThis.window = {
    matchMedia: () => ({ matches: false }),
    setTimeout,
    clearTimeout,
    setInterval,
    clearInterval,
    location: { href: 'http://localhost/console/overview' },
  };
}
globalThis.localStorage = {
  getItem: (k) => (storageMap.has(k) ? storageMap.get(k) : null),
  setItem: (k, v) => storageMap.set(k, String(v)),
  removeItem: (k) => storageMap.delete(k),
};

mock.module('@douyinfe/semi-ui', () => ({
  Toast: {
    error: (msg) => toastErrors.push(msg),
    info: (msg) => toastInfos.push(msg),
    warning: () => {},
    success: () => {},
  },
  Pagination: () => null,
}));

mock.module('../src/i18n/i18n', () => ({
  default: {
    t: (key, vars = {}) =>
      key.replace(/\{\{(\w+)\}\}/g, (_, k) => String(vars[k] ?? '')),
  },
}));

mock.module('../src/components/common/RichContent', () => ({
  default: () => null,
}));

const { isRequestCanceled } = await import('../src/helpers/requestCancel.js');
const { API } = await import('../src/helpers/apiCore.js');
const { getGlobalLoadingSnapshot } = await import(
  '../src/helpers/globalLoading.js'
);
const { showError: showToastError } = await import('../src/helpers/toast.jsx');
const { showError: showUtilsError } = await import('../src/helpers/utils.jsx');

test('isRequestCanceled identifies Axios and Fetch cancellations without matching normal errors', () => {
  assert.equal(isRequestCanceled(new axios.CanceledError()), true);
  assert.equal(
    isRequestCanceled({ code: 'ERR_CANCELED', message: 'canceled' }),
    true,
  );
  assert.equal(
    isRequestCanceled({ name: 'CanceledError', message: 'canceled' }),
    true,
  );
  assert.equal(
    isRequestCanceled({
      name: 'AbortError',
      message: 'The operation was aborted.',
    }),
    true,
  );
  assert.equal(isRequestCanceled({ __CANCEL__: true }), true);

  assert.equal(
    isRequestCanceled(new axios.AxiosError('Network Error', 'ERR_NETWORK')),
    false,
  );
  assert.equal(isRequestCanceled(new Error('canceled')), false);
  assert.equal(isRequestCanceled('canceled'), false);
  assert.equal(isRequestCanceled(null), false);
  assert.equal(isRequestCanceled(undefined), false);
});

test('API interceptor ignores AbortController cancellations (in-flight and pre-aborted) and clears global loading', async () => {
  toastErrors.length = 0;
  const originalAdapter = API.defaults.adapter;
  API.defaults.adapter = (config) =>
    new Promise((resolve, reject) => {
      const onAbort = () => reject(new axios.CanceledError(null, config));
      if (config.signal?.aborted) {
        onAbort();
        return;
      }
      config.signal?.addEventListener('abort', onAbort, { once: true });
    });

  try {
    const pendingBefore = getGlobalLoadingSnapshot().pending;

    // In-flight abort
    const controller = new AbortController();
    const req = API.get('/api/cancel-test', {
      signal: controller.signal,
    });
    await new Promise((r) => setTimeout(r, 0));
    controller.abort();
    await assert.rejects(req, (err) => axios.isCancel(err));
    await new Promise((r) => setTimeout(r, 20));
    assert.equal(getGlobalLoadingSnapshot().pending, pendingBefore);
    assert.deepEqual(toastErrors, []);

    // Pre-aborted signal
    const preAborted = new AbortController();
    preAborted.abort();
    const preReq = API.get('/api/cancel-test-pre', {
      signal: preAborted.signal,
    });
    await assert.rejects(preReq, (err) => axios.isCancel(err));
    await new Promise((r) => setTimeout(r, 20));
    assert.equal(getGlobalLoadingSnapshot().pending, pendingBefore);
    assert.deepEqual(toastErrors, []);
  } finally {
    API.defaults.adapter = originalAdapter;
  }
});

test('API interceptor ignores CancelToken cancellations (pre-canceled and in-flight) without leaking global loading', async () => {
  toastErrors.length = 0;
  const originalAdapter = API.defaults.adapter;
  API.defaults.adapter = (config) =>
    new Promise((resolve, reject) => {
      if (config.cancelToken) {
        config.cancelToken.promise.then((cancel) => reject(cancel));
      }
    });

  try {
    const pendingBefore = getGlobalLoadingSnapshot().pending;

    // 1. Pre-canceled CancelToken (reason has config === undefined)
    const preSource = axios.CancelToken.source();
    preSource.cancel('pre-canceled');
    const preReq = API.get('/api/cancel-token-pre', {
      cancelToken: preSource.token,
    });
    await assert.rejects(preReq, (err) => axios.isCancel(err));
    await new Promise((r) => setTimeout(r, 20));
    assert.equal(getGlobalLoadingSnapshot().pending, pendingBefore);
    assert.deepEqual(toastErrors, []);

    // 2. In-flight CancelToken (Axios rejects with reason lacking config)
    const liveSource = axios.CancelToken.source();
    const liveReq = API.get('/api/cancel-token-live', {
      cancelToken: liveSource.token,
    });
    await new Promise((r) => setTimeout(r, 0));
    assert.equal(getGlobalLoadingSnapshot().pending, pendingBefore + 1);
    liveSource.cancel('live-canceled');
    await assert.rejects(liveReq, (err) => axios.isCancel(err));
    await new Promise((r) => setTimeout(r, 20));
    assert.equal(getGlobalLoadingSnapshot().pending, pendingBefore);
    assert.deepEqual(toastErrors, []);
  } finally {
    API.defaults.adapter = originalAdapter;
  }
});

test('CancelToken and AbortSignal global loading listeners are released on success, HTTP failure, and dual cancellation', async () => {
  const originalAdapter = API.defaults.adapter;
  const originalConsoleError = console.error;
  console.error = () => {};

  try {
    const pendingBefore = getGlobalLoadingSnapshot().pending;
    const sharedSource = axios.CancelToken.source();

    // 1. Reusing a shared CancelToken across successful requests leaves zero residual listeners.
    API.defaults.adapter = async (config) => ({
      config,
      status: 200,
      statusText: 'OK',
      headers: {},
      data: { success: true },
    });
    for (let i = 0; i < 20; i++) {
      await API.get('/api/shared-token-ok', {
        cancelToken: sharedSource.token,
      });
    }
    assert.equal(getGlobalLoadingSnapshot().pending, pendingBefore);
    assert.equal(sharedSource.token._listeners?.length ?? 0, 0);

    // 2. HTTP failure also releases the CancelToken listener.
    API.defaults.adapter = async (config) => {
      throw new axios.AxiosError(
        'Server Error',
        'ERR_BAD_RESPONSE',
        config,
        null,
        {
          status: 500,
          data: {},
        },
      );
    };
    await assert.rejects(
      API.get('/api/shared-token-fail', {
        cancelToken: sharedSource.token,
        skipErrorHandler: true,
      }),
    );
    assert.equal(getGlobalLoadingSnapshot().pending, pendingBefore);
    assert.equal(sharedSource.token._listeners?.length ?? 0, 0);

    // 3. Dual cancellation source (signal + shared CancelToken): aborting signal releases CancelToken listener too.
    API.defaults.adapter = (config) =>
      new Promise((resolve, reject) => {
        const onAbort = () => reject(new axios.CanceledError(null, config));
        if (config.signal?.aborted) {
          onAbort();
          return;
        }
        config.signal?.addEventListener('abort', onAbort, { once: true });
      });
    const controller = new AbortController();
    const dualReq = API.get('/api/shared-token-dual', {
      signal: controller.signal,
      cancelToken: sharedSource.token,
    });
    await new Promise((r) => setTimeout(r, 0));
    assert.equal(getGlobalLoadingSnapshot().pending, pendingBefore + 1);
    assert.equal(sharedSource.token._listeners?.length ?? 0, 1);
    controller.abort();
    await assert.rejects(dualReq, (err) => axios.isCancel(err));
    await new Promise((r) => setTimeout(r, 10));
    assert.equal(getGlobalLoadingSnapshot().pending, pendingBefore);
    assert.equal(sharedSource.token._listeners?.length ?? 0, 0);

    // 4. Canceling the shared token afterward must not affect another live request's count.
    let finishOther;
    API.defaults.adapter = (config) =>
      new Promise((resolve) => {
        finishOther = () =>
          resolve({
            config,
            status: 200,
            statusText: 'OK',
            headers: {},
            data: { ok: true },
          });
      });
    const otherReq = API.get('/api/other-live-request');
    await new Promise((r) => setTimeout(r, 0));
    assert.equal(getGlobalLoadingSnapshot().pending, pendingBefore + 1);
    sharedSource.cancel('late-cancel');
    await new Promise((r) => setTimeout(r, 10));
    assert.equal(getGlobalLoadingSnapshot().pending, pendingBefore + 1);
    finishOther();
    await otherReq;
    assert.equal(getGlobalLoadingSnapshot().pending, pendingBefore);
  } finally {
    console.error = originalConsoleError;
    API.defaults.adapter = originalAdapter;
  }
});

test('API interceptor still reports real HTTP errors and redirects on 401 when skipErrorHandler is unset', async () => {
  toastErrors.length = 0;
  const originalAdapter = API.defaults.adapter;
  const originalConsoleError = console.error;
  console.error = () => {};

  try {
    // 500 error
    API.defaults.adapter = async (config) => {
      throw new axios.AxiosError(
        'Request failed with status code 500',
        'ERR_BAD_RESPONSE',
        config,
        null,
        { status: 500, data: {} },
      );
    };
    await assert.rejects(
      API.get('/api/real-error-test', { skipGlobalLoading: true }),
    );
    await new Promise((r) => setTimeout(r, 20));
    assert.deepEqual(toastErrors, ['错误：服务器内部错误，请联系管理员！']);

    // 401 session expired must clear user and redirect to /login?expired=true
    toastErrors.length = 0;
    storageMap.set('user', JSON.stringify({ id: 1, role: 1 }));
    window.location.href = 'http://localhost/console/overview';
    API.defaults.adapter = async (config) => {
      throw new axios.AxiosError(
        'Request failed with status code 401',
        'ERR_BAD_REQUEST',
        config,
        null,
        { status: 401, data: {} },
      );
    };
    await assert.rejects(
      API.get('/api/data/self/month', {
        disableDuplicate: true,
        skipGlobalLoading: true,
      }),
    );
    await new Promise((r) => setTimeout(r, 20));
    assert.equal(storageMap.has('user'), false);
    assert.equal(window.location.href, '/login?expired=true');
  } finally {
    console.error = originalConsoleError;
    API.defaults.adapter = originalAdapter;
  }
});

test('API.get bypasses in-flight deduplication when signal or cancelToken is present', async () => {
  const originalAdapter = API.defaults.adapter;
  const calls = [];
  API.defaults.adapter = (config) =>
    new Promise((resolve, reject) => {
      const entry = { config, resolve, reject };
      calls.push(entry);
      const onAbort = () => reject(new axios.CanceledError(null, config));
      if (config.signal?.aborted) {
        onAbort();
        return;
      }
      config.signal?.addEventListener('abort', onAbort, { once: true });
      if (config.cancelToken) {
        config.cancelToken.promise.then((cancel) => reject(cancel));
      }
    });

  try {
    // 1. Synchronous abort + immediate retry with a new signal must NOT reuse the aborted promise.
    const ctrl1 = new AbortController();
    const ctrl2 = new AbortController();
    const first = API.get('/api/upstream_accounts/2/openrouter/finance', {
      signal: ctrl1.signal,
      skipGlobalLoading: true,
      skipErrorHandler: true,
    });
    ctrl1.abort();
    const second = API.get('/api/upstream_accounts/2/openrouter/finance', {
      signal: ctrl2.signal,
      skipGlobalLoading: true,
      skipErrorHandler: true,
    });
    assert.notEqual(first, second);
    await assert.rejects(first, (err) => axios.isCancel(err));
    await new Promise((r) => setTimeout(r, 0));
    const latestCall = calls.find((c) => c.config.signal === ctrl2.signal);
    assert.ok(latestCall, 'second request should dispatch independently');
    latestCall.resolve({
      config: latestCall.config,
      status: 200,
      statusText: 'OK',
      headers: {},
      data: { success: true, data: { ok: true } },
    });
    const res2 = await second;
    assert.deepEqual(res2.data, { success: true, data: { ok: true } });

    // 2. Concurrent plain GET without signal must NOT be killed by a signal GET to the same URL.
    const ctrl3 = new AbortController();
    const withSignal = API.get('/api/shared-endpoint', {
      signal: ctrl3.signal,
      skipGlobalLoading: true,
      skipErrorHandler: true,
    });
    const plain = API.get('/api/shared-endpoint', {
      skipGlobalLoading: true,
      skipErrorHandler: true,
    });
    const plainDup = API.get('/api/shared-endpoint', {
      skipGlobalLoading: true,
      skipErrorHandler: true,
    });
    assert.equal(
      plain,
      plainDup,
      'plain GET requests should still deduplicate',
    );
    assert.notEqual(withSignal, plain);
    ctrl3.abort();
    await assert.rejects(withSignal, (err) => axios.isCancel(err));
    await new Promise((r) => setTimeout(r, 0));
    const plainCall = calls.find(
      (c) =>
        c.config.url === '/api/shared-endpoint' &&
        !c.config.signal &&
        !c.config.cancelToken,
    );
    assert.ok(plainCall);
    plainCall.resolve({
      config: plainCall.config,
      status: 200,
      statusText: 'OK',
      headers: {},
      data: { ok: 'plain' },
    });
    assert.deepEqual((await plain).data, { ok: 'plain' });

    // 3. CancelToken GET also bypasses deduplication and cannot poison a retry or plain GET.
    const token1 = axios.CancelToken.source();
    const token2 = axios.CancelToken.source();
    const ctFirst = API.get('/api/cancel-token-dedup', {
      cancelToken: token1.token,
      skipGlobalLoading: true,
      skipErrorHandler: true,
    });
    token1.cancel('cancel first');
    const ctSecond = API.get('/api/cancel-token-dedup', {
      cancelToken: token2.token,
      skipGlobalLoading: true,
      skipErrorHandler: true,
    });
    assert.notEqual(ctFirst, ctSecond);
    await assert.rejects(ctFirst, (err) => axios.isCancel(err));
    await new Promise((r) => setTimeout(r, 0));
    const ctCall = calls.find((c) => c.config.cancelToken === token2.token);
    assert.ok(ctCall);
    ctCall.resolve({
      config: ctCall.config,
      status: 200,
      statusText: 'OK',
      headers: {},
      data: { ok: 'token2' },
    });
    assert.deepEqual((await ctSecond).data, { ok: 'token2' });
  } finally {
    API.defaults.adapter = originalAdapter;
  }
});

test('showError in toast.jsx and utils.jsx ignores canceled errors and handles AxiosError without response', () => {
  const originalConsoleError = console.error;
  console.error = () => {};
  try {
    for (const showError of [showToastError, showUtilsError]) {
      toastErrors.length = 0;
      showError(new axios.CanceledError());
      showError(Object.assign(new Error('Aborted'), { name: 'AbortError' }));
      assert.deepEqual(toastErrors, []);

      // Network AxiosError has response === undefined; must not throw TypeError.
      showError(new axios.AxiosError('Network Error', 'ERR_NETWORK'));
      assert.deepEqual(toastErrors, ['错误：Network Error']);

      toastErrors.length = 0;
      showError(
        new axios.AxiosError(
          'Too Many Requests',
          'ERR_BAD_REQUEST',
          null,
          null,
          {
            status: 429,
            data: {},
          },
        ),
      );
      assert.deepEqual(toastErrors, ['错误：请求次数过多，请稍后再试！']);
    }
  } finally {
    console.error = originalConsoleError;
  }
});
