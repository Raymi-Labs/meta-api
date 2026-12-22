let revision = 0;

export function invalidateSiteStatusReads() {
  revision++;
}

export async function readCurrentSiteStatus(read) {
  const started = revision;
  const result = await read();
  return started === revision ? result : null;
}

export function readRawSiteStatus() {
  try {
    if (typeof localStorage === 'undefined' || localStorage === null) {
      return null;
    }
    return localStorage.getItem('status');
  } catch {
    return null;
  }
}

export function parseCachedSiteStatus(raw = readRawSiteStatus()) {
  if (!raw || typeof raw !== 'string') {
    return null;
  }
  try {
    const parsed = JSON.parse(raw);
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      return parsed;
    }
  } catch {
    // Ignore malformed local cache
  }
  return null;
}

export function isCanonicalSiteStatus(data) {
  return Boolean(
    data &&
      typeof data === 'object' &&
      !Array.isArray(data) &&
      (data._qn === 'new-api' || typeof data.system_name === 'string'),
  );
}

// Serialize only the two short storage operations. No network I/O holds the lock.
async function withStatusLock(action) {
  // Some browser policies expose Web Locks but deny this origin access.
  let entered = false;
  try {
    const locks = globalThis.navigator?.locks;
    if (locks) {
      return await locks.request('meta-api:status', () => {
        entered = true;
        return action();
      });
    }
  } catch (error) {
    if (entered || error?.name !== 'SecurityError') throw error;
  }
  return action();
}

// Requests are ordered at start, but only successful publications supersede
// earlier reads. Even identical payloads advance the committed sequence.
let allocated = 0;
let committed = 0;
let memoryStatus = null;
const issuedKey = 'status.requestSequence';
const committedKey = 'status.committedSequence';

function sequence(key) {
  try {
    const n = Number(localStorage.getItem(key));
    return Number.isSafeInteger(n) && n >= 0 ? n : 0;
  } catch {
    return 0;
  }
}

function nextSequence() {
  allocated =
    Math.max(allocated, sequence(issuedKey), sequence(committedKey)) + 1;
  try {
    localStorage.setItem(issuedKey, String(allocated));
  } catch {
    // Private browsing still has the per-tab counters.
  }
  return allocated;
}

function publish(value, id, dispatch, persist) {
  memoryStatus = value;
  committed = id;
  try {
    if (persist && isCanonicalSiteStatus(value)) persist(value);
    else localStorage.setItem('status', JSON.stringify(value));
    localStorage.setItem(committedKey, String(id));
  } catch {
    // Quota or storage access errors must not turn a saved option into a failed save.
  }
  dispatch?.({ type: 'set', payload: value });
  return value;
}

export async function publishSiteStatusPatch(
  patch,
  fallback,
  dispatch,
  persist,
) {
  invalidateSiteStatusReads();
  return withStatusLock(() => {
    const latest =
      committed > sequence(committedKey)
        ? memoryStatus
        : parseCachedSiteStatus() || fallback;
    return publish({ ...latest, ...patch }, nextSequence(), dispatch, persist);
  });
}

export async function captureSiteStatusSnapshot() {
  return withStatusLock(() => ({
    revision,
    id: nextSequence(),
    committed: sequence(committedKey),
    raw: readRawSiteStatus(),
  }));
}

export async function applyFreshSiteStatus(
  data,
  snapshot,
  statusDispatch,
  { persistStatusData, requireCanonical = false, signal } = {},
) {
  return withStatusLock(() => {
    if (signal?.aborted) return { applied: false, stale: true, status: null };
    const shared = sequence(committedKey);
    const raw = readRawSiteStatus();
    const cached = parseCachedSiteStatus(raw);
    // Older clients can still write the unversioned status key. Preserve their
    // changed fields, without treating unrelated metadata as a category update.
    const changedOutsideGuard =
      shared === snapshot.committed && raw !== snapshot.raw && cached;
    const previous = changedOutsideGuard
      ? parseCachedSiteStatus(snapshot.raw)
      : null;
    const optionsChanged =
      changedOutsideGuard &&
      JSON.stringify(cached.invoice_content_options) !==
        JSON.stringify(previous?.invoice_content_options);
    if (
      revision !== snapshot.revision ||
      Math.max(committed, shared) > snapshot.id ||
      optionsChanged
    ) {
      const latest = committed > shared && memoryStatus ? memoryStatus : cached;
      if (latest) statusDispatch?.({ type: 'set', payload: latest });
      return { applied: false, stale: true, status: latest };
    }
    if (
      !data ||
      typeof data !== 'object' ||
      Array.isArray(data) ||
      (requireCanonical && !isCanonicalSiteStatus(data))
    ) {
      return { applied: false, stale: false, status: data || null };
    }
    let value = data;
    if (changedOutsideGuard) {
      value = { ...data };
      for (const [key, field] of Object.entries(cached)) {
        if (JSON.stringify(field) !== JSON.stringify(previous?.[key])) {
          value[key] = field;
        }
      }
    }
    publish(value, snapshot.id, statusDispatch, persistStatusData);
    return { applied: true, stale: false, status: value };
  });
}
