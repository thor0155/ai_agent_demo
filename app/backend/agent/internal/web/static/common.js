// What both pages share: the sign-in, the calls to the API, and words.

const API = '/api/agent/v1';
const SESSION = 'session';
const FLASH = 'flash';
const DRAFT = 'draft';

export const $ = (id) => document.getElementById(id);

// el makes an element. Its children are elements or text, never HTML: what
// the model or a person wrote is shown as it is.
export function el(tag, className, ...children) {
  const e = document.createElement(tag);
  if (className) e.className = className;
  e.append(...children.filter((c) => c !== null && c !== undefined && c !== ''));
  return e;
}

export function button(label, onClick, className) {
  const b = el('button', className, label);
  b.type = 'button';
  b.addEventListener('click', onClick);
  return b;
}

export const when = (t) => new Date(t).toLocaleString('zh-TW', { dateStyle: 'short', timeStyle: 'short' });

export const announce = (text) => { $('live').textContent = text; };

// ---- Calls ----

// ApiError carries the API's error code, or Network when no answer came.
export class ApiError extends Error {
  constructor(code, status = 0) {
    super(code);
    this.code = code;
    this.status = status;
  }
}

const MESSAGES = {
  InvalidCredentials: '電子郵件或密碼不正確。',
  InvalidRequest: '內容不符合格式，請檢查後再試一次。',
  TooManyRequests: '次數太頻繁，請稍後再試。',
  NotFound: '找不到資料，或你沒有權限。',
  ConversationFull: '這個對話已經太長，請開新對話。',
  RunInProgress: '這個對話的上一則訊息還在回答。',
  AlreadyDecided: '這筆申請已經有決定了，以下是最新的狀態。',
  RequestExpired: '這筆申請已經過期，員工需要重新申請。',
  Network: '連線中斷，還不能確定結果。',
  // why a message has no answer
  Canceled: '已停止回答。',
  Timeout: '回答逾時。',
  StepLimit: '步驟太多，沒有得到答案。請把問題拆小一點。',
  OutputLimit: '答案太長，沒有完成。請縮小範圍。',
  Refused: 'AI 拒絕回答這個問題。',
  ModelFailed: '目前無法使用 AI 服務，請稍後再試。',
  Unsettled: '這則訊息還沒有收到結果。',
  Interrupted: '回答途中服務中斷。',
};

export const message = (code) => MESSAGES[code] ?? '系統發生錯誤，請稍後再試。';

const session = () => JSON.parse(sessionStorage.getItem(SESSION) ?? 'null');

// draft.read returns what the page's user wrote and did not send, or null.
// Each page sets its own.
export const draft = { read: () => null };

// expire asks for a new sign-in and keeps the draft for the same account.
function expire(s) {
  const unsent = draft.read();
  if (unsent) sessionStorage.setItem(DRAFT, JSON.stringify({ email: s.email, path: location.pathname, unsent }));
  leave('登入已失效，請重新登入。');
}

// takeDraft returns the draft of s's account on this page, once.
function takeDraft(s) {
  const d = JSON.parse(sessionStorage.getItem(DRAFT) ?? 'null');
  sessionStorage.removeItem(DRAFT);
  return d?.email === s.email && d.path === location.pathname ? d.unsent : null;
}

// leave forgets the account. The page loads again, so that nothing of it is
// left for the next one; Firefox keeps what fields hold over a reload, unless
// they say autocomplete="off".
function leave(flash = '') {
  sessionStorage.removeItem(SESSION);
  if (flash) sessionStorage.setItem(FLASH, flash);
  location.reload();
}

// request answers with the response, or throws an ApiError, or the
// AbortError of signal.
export async function request(path, { method = 'GET', body, key, signal } = {}) {
  const headers = {};
  const s = session();
  if (s) headers.Authorization = `Bearer ${s.token}`;
  if (body) headers['Content-Type'] = 'application/json';
  if (key) headers['Idempotency-Key'] = key;
  let res;
  try {
    res = await fetch(API + path, { method, headers, signal, body: body && JSON.stringify(body) });
  } catch (e) {
    throw e.name === 'AbortError' ? e : new ApiError('Network');
  }
  if (res.ok) return res;
  const { error } = await res.json().catch(() => ({}));
  if (res.status === 401 && s) expire(s);
  throw new ApiError(error?.code ?? 'Failure', res.status);
}

// call answers with the JSON body: {data, page}.
export async function call(path, options) {
  const res = await request(path, options);
  if (res.status === 204) return null;
  try {
    return await res.json();
  } catch (e) {
    throw e.name === 'AbortError' ? e : new ApiError('Network');
  }
}

// pages reads the first n pages of a list, as one list.
export async function pages(path, n, size = 20) {
  const items = new Map(); // by ID: an item may move to the next page meanwhile
  let total = 0;
  for (let page = 1; page <= n; page++) {
    const r = await call(`${path}${path.includes('?') ? '&' : '?'}page=${page}&size=${size}`);
    for (const item of r.data) items.set(item.id, item);
    total = r.page.total;
    if (page * size >= total) break;
  }
  return { items: [...items.values()], more: n * size < total };
}

// ---- Requests for access ----

const STATUS = {
  pending: '等待主管審核',
  approved: '已核准，開通中',
  executed: '已開通',
  failed: '無法開通',
  rejected: '主管已駁回',
  expired: '已過期',
};

export const statusBadge = (status) => el('span', `badge ${status}`, STATUS[status] ?? status);

const FAILURES = {
  InvalidApprover: '主管已經換人，需要重新申請。',
  AlreadyGranted: '員工已經有這項權限。',
};

export const failure = (code) => FAILURES[code] ?? `ITSM 拒絕開通（${code}）。`;

// ---- Sign-in ----

// start shows the sign-in, or runs the page for the account that signed in,
// with the draft it left when its sign-in expired, or null.
export function start(run) {
  // a page that the browser kept and shows again may be of another account
  addEventListener('pageshow', (e) => { if (e.persisted) location.reload(); });
  const s = session();
  if (!s) {
    showLogin();
    return;
  }
  $('nav').hidden = $('user').hidden = $('app').hidden = false;
  $('user-email').textContent = s.email;
  $('logout').addEventListener('click', async () => {
    $('logout').disabled = true;
    draft.read = () => null; // also when the sign-in turns out to have expired
    try {
      await call('/auth/logout', { method: 'POST' });
      leave();
    } catch (e) {
      // this tab forgets the token, but the server still takes it
      if (e.status !== 401) leave(`已在這個分頁登出，但伺服器沒有回應，原本的登入到 ${when(s.expires)} 才失效。`);
    }
  });
  run(takeDraft(s));
}

function showLogin() {
  $('login').hidden = false;
  $('login-error').textContent = sessionStorage.getItem(FLASH) ?? '';
  sessionStorage.removeItem(FLASH);
  for (const b of document.querySelectorAll('[data-email]')) {
    b.addEventListener('click', () => {
      $('email').value = b.dataset.email;
      $('password').focus();
    });
  }
  $('login-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    const submit = e.submitter ?? $('login-form').querySelector('[type=submit]');
    submit.disabled = true;
    $('login-error').textContent = '';
    const email = $('email').value.trim().toLowerCase();
    try {
      const { data } = await call('/auth/login', { method: 'POST', body: { email, password: $('password').value } });
      // kept for this tab only, until it closes
      sessionStorage.setItem(SESSION, JSON.stringify({ token: data.access_token, expires: data.expires_at, email }));
      location.reload();
    } catch (err) {
      $('login-error').textContent = message(err.code);
      submit.disabled = false;
    }
  });
}
