/*
Copyright (C) 2025 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

import axios from 'axios';
import { getUserIdFromLocalStorage } from './storage';
import { beginGlobalLoading, endGlobalLoading } from './globalLoading';
import { getSiteLanguageSnapshot } from './siteLanguage';
import { isRequestCanceled } from './requestCancel';

const GLOBAL_LOADING_TRACKED_KEY = '__globalLoadingTracked';
const GLOBAL_LOADING_CLEANUP_KEY = '__globalLoadingCleanup';
const REQUEST_LANGUAGE_KEY = '__siteLanguage';

const createAPIHeaders = () => ({
  'New-API-User': getUserIdFromLocalStorage(),
  'Cache-Control': 'no-store',
});

const shouldTrackGlobalLoading = (config = {}) =>
  config.skipGlobalLoading !== true;

const markGlobalLoadingFinished = (config) => {
  if (!config?.[GLOBAL_LOADING_TRACKED_KEY]) {
    return;
  }
  delete config[GLOBAL_LOADING_TRACKED_KEY];
  const cleanup = config[GLOBAL_LOADING_CLEANUP_KEY];
  if (typeof cleanup === 'function') {
    delete config[GLOBAL_LOADING_CLEANUP_KEY];
    cleanup();
  }
  endGlobalLoading();
};

const markGlobalLoadingStarted = (config = {}) => {
  if (
    !shouldTrackGlobalLoading(config) ||
    config.cancelToken?.reason ||
    config.signal?.aborted
  ) {
    return config;
  }
  config[GLOBAL_LOADING_TRACKED_KEY] = true;
  beginGlobalLoading();
  const cleanups = [];
  if (config.cancelToken) {
    const onCancel = () => markGlobalLoadingFinished(config);
    if (
      typeof config.cancelToken.subscribe === 'function' &&
      typeof config.cancelToken.unsubscribe === 'function'
    ) {
      config.cancelToken.subscribe(onCancel);
      cleanups.push(() => config.cancelToken.unsubscribe(onCancel));
    } else if (typeof config.cancelToken.promise?.then === 'function') {
      const sub = config.cancelToken.promise.then(onCancel);
      if (typeof sub?.cancel === 'function') {
        cleanups.push(() => sub.cancel());
      }
    }
  }
  if (config.signal && typeof config.signal.addEventListener === 'function') {
    const onAbort = () => markGlobalLoadingFinished(config);
    config.signal.addEventListener('abort', onAbort, { once: true });
    cleanups.push(() => config.signal.removeEventListener('abort', onAbort));
  }
  if (cleanups.length > 0) {
    config[GLOBAL_LOADING_CLEANUP_KEY] = () => {
      cleanups.forEach((fn) => fn());
    };
  }
  return config;
};

function patchAPIInstance(instance) {
  const originalGet = instance.get.bind(instance);
  const inFlightGetRequests = new Map();

  const genKey = (url, config = {}) => {
    const params = config.params ? JSON.stringify(config.params) : '{}';
    return `${url}?${params}|${config[REQUEST_LANGUAGE_KEY]}`;
  };

  instance.get = (url, config = {}) => {
    config = {
      ...config,
      [REQUEST_LANGUAGE_KEY]: getSiteLanguageSnapshot().language,
    };
    if (config?.disableDuplicate || config?.signal || config?.cancelToken) {
      return originalGet(url, config);
    }

    const key = genKey(url, config);
    if (inFlightGetRequests.has(key)) {
      return inFlightGetRequests.get(key);
    }

    const reqPromise = originalGet(url, config).finally(() => {
      inFlightGetRequests.delete(key);
    });

    inFlightGetRequests.set(key, reqPromise);
    return reqPromise;
  };
}

function attachAPIInterceptors(instance) {
  instance.interceptors.request.use(
    (config) => {
      config.headers = config.headers || {};
      config.headers['Accept-Language'] =
        config[REQUEST_LANGUAGE_KEY] || getSiteLanguageSnapshot().language;
      return markGlobalLoadingStarted(config);
    },
    (error) => {
      markGlobalLoadingFinished(error?.config);
      return Promise.reject(error);
    },
  );

  instance.interceptors.response.use(
    (response) => {
      markGlobalLoadingFinished(response.config);
      if (response.data?.data?.appeal_available === true) {
        localStorage.removeItem('user');
        if (window.location.pathname !== '/appeal')
          window.location.assign('/appeal');
      }
      return response;
    },
    (error) => {
      markGlobalLoadingFinished(error?.config);
      if (
        axios.isCancel(error) ||
        isRequestCanceled(error) ||
        error?.config?.skipErrorHandler
      ) {
        return Promise.reject(error);
      }
      import('./toast')
        .then(({ showError }) => showError(error))
        .catch(() => console.error(error));
      return Promise.reject(error);
    },
  );
}

function createAPIInstance() {
  const instance = axios.create({
    baseURL: import.meta.env.VITE_REACT_APP_SERVER_URL
      ? import.meta.env.VITE_REACT_APP_SERVER_URL
      : '',
    headers: createAPIHeaders(),
  });

  patchAPIInstance(instance);
  attachAPIInterceptors(instance);
  return instance;
}

export let API = createAPIInstance();

export function updateAPI() {
  API = createAPIInstance();
}
