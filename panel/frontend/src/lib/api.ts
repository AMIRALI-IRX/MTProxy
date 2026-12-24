const BASE = '/api/v1';

let csrfToken = '';
let onUnauthorized: (() => void) | null = null;

export function setCsrf(token: string | undefined | null) { csrfToken = token ?? ''; }
export function getCsrf() { return csrfToken; }
export function setUnauthorizedHandler(fn: (() => void) | null) { onUnauthorized = fn; }

export class ApiError extends Error {
  status: number; code: string;
  constructor(status: number, code: string, message: string) {
    super(message); this.status = status; this.code = code;
  }
}

const ERROR_KEYS: Record<string, string> = {
  network: 'networkError', invalid_credentials: 'invalidCredentials',
  unauthorized: 'sessionExpired', session_expired: 'sessionExpired',
  invalid_token: 'sessionExpired', session_required: 'sessionExpired',
  forbidden: 'forbiddenError', permission_ceiling: 'forbiddenError',
  not_found: 'notFoundError', quota_exceeded: 'quotaExceeded',
  secret_limit: 'secretLimit', port_conflict: 'portConflict',
  node_unavailable: 'nodeUnavailable', username_taken: 'usernameTaken',
  csrf_failed: 'csrfFailed', rate_limited: 'rateLimited',
  locked_out: 'lockedOut', node_has_proxies: 'nodeHasProxies',
  local_node: 'localNodeError', ssh_failed: 'sshFailed',
  bad_request: 'badRequest', expired: 'proxyExpired',
  last_super_admin: 'lastSuperAdmin', download: 'downloadFailed',
};
// Server-internal failures: never surface raw DB/driver text in the UI.
const INTERNAL_CODES = new Set([
  'db_error', 'hash_failed', 'random_failed', 'session_failed',
  'backup_failed', 'restore_failed', 'agent_bundle_missing', 'error',
]);

function localized(code: string, fallback: string): string {
  // api.ts has no React context; the document language is the source of truth.
  const fa = document.documentElement.lang !== 'en';
  const dict: Record<string, [string, string]> = {
    networkError: ['خطای شبکه — اتصال به سرور برقرار نشد.', 'Network error — cannot reach the server.'],
    genericError: ['خطای داخلی سرور رخ داد؛ دوباره تلاش کنید.', 'An internal server error occurred; please retry.'],
    invalidCredentials: ['نام کاربری یا رمز عبور نادرست است.', 'Invalid username or password.'],
    sessionExpired: ['نشست شما منقضی شده است؛ دوباره وارد شوید.', 'Your session has expired; sign in again.'],
    forbiddenError: ['دسترسی لازم برای این عملیات را ندارید.', 'You do not have permission for this action.'],
    notFoundError: ['مورد خواسته‌شده پیدا نشد.', 'The requested item was not found.'],
    quotaExceeded: ['سهمیه حجم شما کافی نیست.', 'Your volume quota is not enough.'],
    secretLimit: ['سقف ۱۶ سکرت فعال روی این پورت نود پر شده است.', 'The 16 active-secret limit on this node port is reached.'],
    portConflict: ['این پورت روی سرور اصلی درگیر است.', 'This port is already in use on the master host.'],
    nodeUnavailable: ['نود انتخاب‌شده قابل تخصیص نیست.', 'The selected node is not assignable.'],
    usernameTaken: ['این نام کاربری قبلاً استفاده شده است.', 'This username is already taken.'],
    csrfFailed: ['اعتبار نشست تغییر کرده است؛ صفحه را دوباره بارگذاری کنید.', 'Session credentials changed; reload the page.'],
    rateLimited: ['درخواست‌های زیادی ارسال شده است؛ کمی صبر کنید.', 'Too many requests; wait a moment.'],
    lockedOut: ['ورود موقتاً قفل شده است؛ کمی بعد تلاش کنید.', 'Sign-in is temporarily locked; try again later.'],
    nodeHasProxies: ['این نود پروکسی اختصاص‌یافته دارد؛ اول آن‌ها را جابه‌جا کنید.', 'This node has assigned proxies; move them first.'],
    localNodeError: ['سرور اصلی قابل حذف نیست.', 'The master server cannot be deleted.'],
    sshFailed: ['اتصال SSH به سرور ناموفق بود.', 'The SSH connection failed.'],
    badRequest: ['داده واردشده معتبر نیست.', 'The entered data is not valid.'],
    proxyExpired: ['این پروکسی منقضی شده است؛ آن را تمدید کنید.', 'This proxy is expired; renew it.'],
    lastSuperAdmin: ['آخرین مدیر ارشد را نمی‌توان حذف، غیرفعال یا تنزل داد.', 'The last super admin cannot be deleted, disabled or demoted.'],
    downloadFailed: ['دانلود ناموفق بود.', 'Download failed.'],
    requestFailed: ['درخواست ناموفق بود.', 'Request failed.'],
  };
  const key = ERROR_KEYS[code];
  if (INTERNAL_CODES.has(code)) return dict.genericError[fa ? 0 : 1];
  if (!key) return fallback;
  const base = dict[key][fa ? 0 : 1];
  // Keep the server detail (port numbers, counts) after the localized text,
  // except for credential/session errors where it adds nothing.
  const keepDetail = !['invalid_credentials', 'unauthorized', 'session_expired', 'csrf_failed'].includes(code);
  return keepDetail && fallback && fallback !== base ? `${base} (${fallback})` : base;
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' };
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  if (method !== 'GET' && csrfToken) headers['X-CSRF-Token'] = csrfToken;
  let res: Response;
  try {
    res = await fetch(BASE + path, {
      method, headers, credentials: 'include',
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch {
    throw new ApiError(0, 'network', localized('network', 'Network error'));
  }
  const text = await res.text();
  let data: unknown = null;
  if (text) { try { data = JSON.parse(text); } catch { data = text; } }
  if (!res.ok) {
    const err = (data as { error?: { code?: string; message?: string } } | null)?.error;
    const code = err?.code ?? 'error';
    // Only a dead session signs the user out. A 401 for a wrong current
    // password (invalid_credentials) must stay on the account page.
    if (res.status === 401 && (code === 'unauthorized' || code === 'session_expired')
      && !path.startsWith('/auth/login') && onUnauthorized) onUnauthorized();
    throw new ApiError(res.status, code,
      localized(code, err?.message ?? `Request failed (${res.status})`));
  }
  return data as T;
}

export const api = {
  get: <T>(path: string) => request<T>('GET', path),
  post: <T>(path: string, body?: unknown) => request<T>('POST', path, body ?? {}),
  put: <T>(path: string, body?: unknown) => request<T>('PUT', path, body ?? {}),
  del: <T>(path: string) => request<T>('DELETE', path),
};

export function wsUrl(path: string): string {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${proto}//${window.location.host}${path}`;
}

/** Authenticated file download (backup zip / CSV) via fetch so cookies+errors are handled. */
export async function downloadFile(path: string, filename: string): Promise<void> {
  let res: Response;
  try {
    res = await fetch(BASE + path, { credentials: 'include' });
  } catch {
    throw new ApiError(0, 'network', localized('network', 'Network error'));
  }
  if (!res.ok) {
    let code = 'download'; let msg = `Download failed (${res.status})`;
    try {
      const d = await res.json();
      code = d?.error?.code ?? code; msg = d?.error?.message ?? msg;
    } catch { /* keep */ }
    if (res.status === 401 && (code === 'unauthorized' || code === 'session_expired') && onUnauthorized) {
      onUnauthorized();
    }
    throw new ApiError(res.status, code, localized(code, msg));
  }
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url; a.download = filename.replace(/[\\/:*?"<>|]/g, '_');
  document.body.appendChild(a); a.click(); a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 4000);
}

export function errMsg(e: unknown): string {
  if (e instanceof ApiError) return e.message;
  if (e instanceof Error) return e.message;
  return String(e);
}
