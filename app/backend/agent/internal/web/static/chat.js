import { $, ApiError, announce, button, call, draft, el, failure, message, pages, request, start, statusBadge, when } from './common.js';
import { events } from './sse.js';

const TOOLS = {
  get_my_profile: '查詢個人資料',
  list_my_tickets: '查詢工單',
  get_ticket: '查詢工單內容',
  list_access_items: '查詢可申請的權限',
  list_my_access: '查詢已有的權限',
  request_access: '提出權限申請',
  list_my_access_requests: '查詢申請進度',
  search_docs: '搜尋 IT 文件',
};
const OUTCOMES = { ok: '完成', refused: '未通過檢查', error: '失敗' };

let current = null; // the conversation's ID; null until the first message
let shown = { messages: 1, requests: 1, conversations: 1 }; // pages
let answering = null; // the AbortController of the message being answered
// The messages of this conversation that were sent, but what became of them is
// not known: texts by key. They belong to it alone, as their keys do.
const unsettled = new Map();

// ---- One message with its answer ----

// basis shows what an answer rests on, as the backend has checked it: what the
// model says about that is no proof.
function basis({ sources, looked_up: lookedUp }) {
  if (sources?.length) {
    return [
      el('p', '', sources[0].number ? '出處' : '查到的文件（AI 沒有標明答案用到哪一段）'),
      ...sources.map((s) => el('details', '',
        el('summary', '', `${s.number ? `[${s.number}] ` : ''}${s.document}：${s.section}`), el('p', 'text', s.text))),
    ];
  }
  if (sources) return [el('p', '', '文件裡沒有找到相關的內容。')];
  return lookedUp ? [] : [el('p', '', 'AI 沒有查詢資料就回答了，內容請自行確認。')];
}

class Turn {
  constructor(text) {
    this.text = text;
    this.tools = el('div', 'tools');
    this.answer = el('div', 'text');
    this.sources = el('div', 'sources');
    this.end = el('div', 'error');
    this.end.hidden = true;
    this.node = el('article', 'turn', el('div', 'mine text', text), this.tools, this.answer, this.sources, this.end);
  }

  // reset forgets what an attempt showed: the next one starts again.
  reset() {
    this.calls = new Map();
    this.tools.replaceChildren();
    this.answer.textContent = '';
    this.sources.replaceChildren();
    this.wait('思考中…');
  }

  wait(text) {
    this.waiting?.remove();
    this.waiting = text ? el('p', '', text) : null;
    if (text) this.tools.append(this.waiting);
  }

  tool({ id, tool, outcome }) {
    const label = TOOLS[tool] ?? tool;
    if (outcome) {
      this.calls.get(id)?.replaceChildren(`${label}：${OUTCOMES[outcome] ?? outcome}`);
      if (![...this.calls.values()].some((n) => n.textContent.endsWith('…'))) this.wait('思考中…');
      return;
    }
    this.wait('');
    const node = el('p', '', `${label}…`);
    this.calls.set(id, node);
    this.tools.append(node);
    if (this.answer.textContent) this.answer.append('\n\n');
  }

  write(text) {
    this.wait('');
    this.answer.append(text);
  }

  // finish shows how the run ended. Without an answer, what was written so
  // far stays, and retry, when given, tries again.
  finish(run, retry) {
    this.wait('');
    if (run.status === 'completed') {
      this.answer.textContent = run.answer ?? '';
      this.sources.replaceChildren(...basis(run));
      return;
    }
    this.end.hidden = false;
    this.end.replaceChildren(run.status === 'running' ? '還在回答，請稍後重新整理。' : message(run.error_code));
    if (retry) this.end.append(button('再試一次', retry));
  }
}

const atEnd = () => $('log').scrollHeight - $('log').scrollTop - $('log').clientHeight < 80;
const toEnd = () => { $('log').scrollTop = $('log').scrollHeight; };

// ---- Sending ----

// A key names one message, so that sending it again does not answer it
// twice. Not crypto.randomUUID: it is missing without HTTPS.
const newKey = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('');

const sleep = (ms, signal) => new Promise((resolve, reject) => {
  const timer = setTimeout(resolve, ms);
  signal.addEventListener('abort', () => { clearTimeout(timer); reject(signal.reason); }, { once: true });
});

// Nobody knows yet what became of the message: only the same key can tell.
// A message in progress may be this one, sent before the connection broke.
const unclear = (e) => !(e instanceof ApiError) || e.status === 0 || e.status >= 500 || e.code === 'RunInProgress';

async function again(fn, signal) {
  for (let attempt = 1; ; attempt++) {
    try {
      return await fn();
    } catch (e) {
      if (signal.aborted || attempt === 3 || !unclear(e)) throw e;
      await sleep(attempt * 1000, signal);
    }
  }
}

// stream sends the message and follows its answer to the end.
async function stream(turn, key, signal) {
  turn.reset();
  const res = await request(`/conversations/${current}/messages`, { method: 'POST', key, body: { text: turn.text }, signal });
  for await (const { name, data } of events(res)) {
    const follow = atEnd();
    if (name === 'text') turn.write(data.text);
    else if (name === 'tool_start' || name === 'tool_end') turn.tool(data);
    else if (name === 'error') throw new ApiError(data.code);
    else if (name === 'done') return data;
    if (follow) toEnd();
  }
  throw new ApiError('Network'); // ended without its last event
}

function setAnswering(controller) {
  answering = controller;
  $('send').hidden = Boolean(controller);
  $('stop').hidden = !controller;
  for (const b of document.querySelectorAll('#new, #earlier, #refresh, .conversations button, .examples button, .turn button')) {
    b.disabled = Boolean(controller);
  }
}

// retry is what the button on a message does: it sends it once more: with its key,
// or as a new message without one.
const retry = (turn, key) => () => {
  if (answering || locked) return;
  turn.node.remove();
  ask(turn.text, key);
};

// ask sends text. key is given only to ask again about a message whose
// outcome is not known.
async function ask(text, key = newKey()) {
  if (answering) return;
  const controller = new AbortController();
  const { signal } = controller;
  const turn = new Turn(text);
  unsettled.set(key, text);
  $('chat-error').textContent = '';
  $('welcome').hidden = true;
  $('turns').append(turn.node);
  setAnswering(controller);
  turn.reset();
  toEnd();
  try {
    if (!current) {
      const title = [...text.replace(/\s+/g, ' ')].slice(0, 40).join('');
      const created = await again(() => call('/conversations', { method: 'POST', key, body: { title }, signal }), signal);
      current = created.data.id;
    }
    let run = await again(() => stream(turn, key, signal), signal);
    if (run.status === 'canceled') {
      // an earlier attempt, stopped or cut off: it has ended, so a new one
      // does not answer twice
      unsettled.delete(key);
      key = newKey();
      unsettled.set(key, text);
      run = await again(() => stream(turn, key, signal), signal);
    }
    unsettled.delete(key);
    turn.finish(run, retry(turn)); // it has ended: another try is a new message
    announce(run.status === 'completed' ? '已回答。' : message(run.error_code));
  } catch (e) {
    if (signal.aborted) {
      turn.finish({ status: 'canceled', error_code: 'Canceled' }, retry(turn, key)); // the server may have finished it
    } else if (unclear(e) || e.code === 'TooManyRequests') { // a limit says nothing about an earlier attempt
      turn.finish({ status: 'failed', error_code: e.code }, retry(turn, key));
    } else if (e.status === 401) { // the page loads again and offers it, see draft
      turn.finish({ status: 'failed', error_code: 'Unsettled' });
    } else { // refused before it began: back to the editor
      unsettled.delete(key);
      turn.node.remove();
      $('welcome').hidden = $('turns').childElementCount > 0;
      // in front of what was written meanwhile
      $('text').value = [text, $('text').value].filter(Boolean).join('\n\n');
      $('chat-error').textContent = message(e.code);
    }
  } finally {
    setAnswering(null);
    toEnd();
    await refresh();
  }
}

// ---- The lists ----

async function loadConversations() {
  const { items, more } = await pages('/conversations', shown.conversations);
  $('conversations').replaceChildren(...items.map((c) => {
    const b = button(c.title, () => open(c.id));
    b.title = `${c.title}（${when(c.updated_at)}）`;
    b.disabled = Boolean(answering);
    if (c.id === current) b.setAttribute('aria-current', 'true');
    return el('li', '', b);
  }));
  if (!items.length) $('conversations').append(el('li', 'muted', '還沒有對話'));
  $('more-conversations').hidden = !more;
}

let polling;

async function loadRequests() {
  clearTimeout(polling);
  polling = setTimeout(poll, 15000); // first, so that a failure does not end it
  const { items, more } = await pages('/requests', shown.requests);
  $('requests').replaceChildren(...items.map((r) => el('li', '',
    el('div', 'bar', el('strong', '', r.item_name), statusBadge(r.status)),
    el('p', 'muted', `${r.item_code}，${when(r.created_at)}`),
    r.status === 'pending' ? el('p', 'muted', `由 ${r.approver} 審核，期限 ${when(r.expires_at)}`) : null,
    r.status === 'failed' ? el('p', 'error', failure(r.error_code)) : null,
    r.comment ? el('p', 'text', `主管的意見：${r.comment}`) : null)));
  if (!items.length) $('requests').append(el('li', 'muted', '還沒有申請'));
  $('more-requests').hidden = !more;
  // somebody else moves the open ones on; without any there is nothing to wait for
  if (!items.some((r) => r.status === 'pending' || r.status === 'approved')) clearTimeout(polling);
}

function poll() {
  clearTimeout(polling);
  if (document.hidden) return; // goes on when the page is looked at again
  if (answering) return; // ask goes on with it; an expired sign-in found here would cut the answer off
  loadRequests().catch(() => {}); // tries again by itself
}

const report = (e) => { $('chat-error').textContent = message(e.code); };

const refresh = () => Promise.all([loadConversations(), loadRequests()]).catch(report);

// unsettledTurns offers each of them again, with its key, but for those that
// are on the page already.
const unsettledTurns = (shownKeys = new Set()) => [...unsettled].filter(([key]) => !shownKeys.has(key)).map(([key, text]) => {
  const turn = new Turn(text);
  turn.finish({ status: 'failed', error_code: 'Unsettled' }, retry(turn, key));
  return turn.node;
});

// open shows a conversation from its newest messages on; null is a new one.
// messages are its unsettled ones, as draft kept them.
async function open(id, messages = []) {
  if (answering) return;
  current = id;
  unsettled.clear();
  for (const [key, text] of messages) unsettled.set(key, text);
  shown.messages = 1;
  $('chat-error').textContent = '';
  $('turns').replaceChildren(...(id === null ? unsettledTurns() : [el('p', 'muted', '載入中…')]));
  lock(false);
  loads++;
  $('earlier').hidden = true;
  $('welcome').hidden = id !== null || unsettled.size > 0;
  for (const b of $('conversations').querySelectorAll('button')) b.removeAttribute('aria-current');
  if (id !== null) {
    await loadMessages().catch((e) => {
      if (current !== id) return;
      $('turns').replaceChildren(...unsettledTurns());
      report(e);
    });
    toEnd();
  }
  await loadConversations().catch(report);
  if (id === null) $('text').focus();
}

// lock holds messages back while the page reads the earlier ones, which would
// take the place of the new answer.
let locked = false;
let loads = 0; // only the last one counts
function lock(on) {
  locked = on;
  for (const b of [$('send'), $('earlier'), ...document.querySelectorAll('.turn button')]) b.disabled = on;
}

async function loadMessages() {
  const mine = ++loads;
  lock(true);
  let list;
  try {
    list = await pages(`/conversations/${current}/messages`, shown.messages);
  } finally {
    if (mine === loads) lock(false);
  }
  if (mine !== loads) return; // another one was opened
  const { items, more } = list;
  $('turns').replaceChildren(...items.reverse().map((m) => {
    const turn = new Turn(m.text);
    const key = m.idempotency_key;
    if (m.status === 'completed' || m.status === 'failed') unsettled.delete(key);
    turn.finish(m, unsettled.has(key) && retry(turn, key));
    return turn.node;
  }), ...unsettledTurns(new Set(items.map((m) => m.idempotency_key))));
  $('earlier').hidden = !more;
}

draft.read = () => {
  const text = $('text').value;
  return text.trim() || unsettled.size ? { text, unsettled: [...unsettled], conversation: current } : null;
};

start((unsent) => {
  $('composer').addEventListener('submit', (e) => {
    e.preventDefault();
    const text = $('text').value.trim();
    if (!text || answering || locked) return;
    $('text').value = '';
    ask(text);
  });
  $('text').addEventListener('keydown', (e) => {
    // the Enter that picks a word in an input method sends nothing; Safari
    // ends the composition first and tells only by the key code
    if (e.key !== 'Enter' || e.shiftKey || e.isComposing || e.keyCode === 229) return;
    e.preventDefault();
    $('composer').requestSubmit();
  });
  $('stop').addEventListener('click', () => answering?.abort());
  $('new').addEventListener('click', () => open(null));
  $('refresh').addEventListener('click', refresh);
  for (const b of document.querySelectorAll('.examples button')) b.addEventListener('click', () => ask(b.textContent));
  $('earlier').addEventListener('click', async () => {
    const before = $('log').scrollHeight;
    shown.messages++;
    await loadMessages().catch(report);
    $('log').scrollTop += $('log').scrollHeight - before; // stay at the message being read
  });
  $('more-requests').addEventListener('click', () => { shown.requests++; loadRequests().catch(report); });
  $('more-conversations').addEventListener('click', () => { shown.conversations++; loadConversations().catch(report); });
  document.addEventListener('visibilitychange', poll);
  $('text').focus();
  if (unsent) {
    $('text').value = unsent.text;
    open(unsent.conversation, unsent.unsettled);
  }
  refresh();
});
