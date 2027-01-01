// Tests when chat.js keeps a message's Idempotency-Key and when it takes a
// new one: a wrong choice answers a message twice. Also who gets a draft. The page runs on a small
// stand-in for the browser, so no packages are needed: node --test.
// This folder is next to static/, not in it: everything in there is served.
import assert from 'node:assert/strict';
import { test } from 'node:test';

class Element {
  constructor() {
    this.children = [];
    this.listeners = {};
    this.dataset = {};
    this.value = '';
    this.scrollTop = this.scrollHeight = this.clientHeight = 0;
  }
  append(...nodes) {
    for (const n of nodes) {
      if (n instanceof Element) n.parent = this;
      this.children.push(n);
    }
  }
  replaceChildren(...nodes) { this.children = []; this.append(...nodes); }
  remove() { if (this.parent) this.parent.children = this.parent.children.filter((c) => c !== this); }
  get childElementCount() { return this.children.length; }
  get textContent() { return this.children.map((c) => c.textContent ?? c).join(''); }
  set textContent(text) { this.children = text ? [text] : []; }
  addEventListener(type, fn) { this.listeners[type] = fn; }
  setAttribute() {}
  removeAttribute() {}
  querySelectorAll() { return []; }
  focus() {}
  fire(type) { return this.listeners[type]({ preventDefault() {} }); }
  find(text) {
    for (const c of this.children) {
      if (!(c instanceof Element)) continue;
      const found = c.listeners.click && c.textContent === text ? c : c.find(text);
      if (found) return found;
    }
    return null;
  }
}

const json = (status, body) => new Response(JSON.stringify(body), { status });
const refused = (status, code) => () => json(status, { error: { code } });
const stream = (...events) => () => new Response(events.map(([name, data]) => `event: ${name}\ndata: ${JSON.stringify(data)}\n\n`).join(''));
const cut = stream(['start', {}], ['text', { text: 'half' }]); // ends without done
const done = (run) => stream(['start', {}], ['done', { id: 1, ...run }]);
const answered = done({ status: 'completed', answer: 'the answer' });
const waits = (signal) => new Promise((_, reject) => { signal.addEventListener('abort', () => reject(signal.reason)); });

const realTimeout = globalThis.setTimeout;
let loads = 0;
let storage = null; // the tab's sessionStorage for the next open; null is a fresh sign-in

// open loads the page for a signed-in account. The API gives the replies to
// the messages in turn; keys are those the messages came with.
async function open(...replies) {
  storage ??= new Map([['session', JSON.stringify({ token: 't', email: 'e' })]]);
  const store = storage;
  storage = null;
  const elements = new Map();
  const $ = (id) => elements.get(id) ?? elements.set(id, new Element()).get(id);
  const keys = [];
  const page = { created: 0 };
  Object.assign(globalThis, {
    document: { getElementById: $, createElement: () => new Element(), querySelectorAll: () => [], addEventListener() {}, hidden: false },
    sessionStorage: { getItem: (k) => store.get(k) ?? null, setItem: (k, v) => store.set(k, v), removeItem: (k) => store.delete(k) },
    location: { pathname: '/', reload() {} },
    addEventListener() {},
    setTimeout: (fn, ms) => realTimeout(fn, ms / 500), // the waits between attempts
    fetch: async (url, { method, headers, signal }) => {
      if (method === 'GET') return json(200, { data: [], page: { total: 0 } });
      if (url.endsWith('/auth/logout')) return new Response(null, { status: 204 });
      if (url.endsWith('/conversations')) return page.created++, json(201, { data: { id: 7 } });
      keys.push(headers['Idempotency-Key']);
      assert.ok(replies.length, 'a message that the test does not expect');
      return replies.shift()(signal);
    },
  });
  await import(`../static/chat.js?load=${++loads}`); // its state starts anew
  const until = async (what, check) => {
    for (let i = 0; i < 400; i++) {
      if (check()) return;
      await new Promise((r) => { realTimeout(r, 5); });
    }
    assert.fail(`${what}; the page shows: ${$('turns').textContent}`);
  };
  const idle = () => until('still answering', () => $('stop').hidden === true);
  return Object.assign(page, {
    $, keys, store, until, idle,
    shows: (text) => $('turns').textContent.includes(text),
    async send(text) { $('text').value = text; $('composer').fire('submit'); },
    async retry() { await idle(); $('turns').find('再試一次').fire('click'); await idle(); },
  });
}

const distinct = (keys) => new Set(keys).size;

test('a stream that is cut is asked about with the same key', async () => {
  const p = await open(cut, answered);
  await p.send('hi');
  await p.idle();
  assert.equal(p.keys.length, 2);
  assert.equal(distinct(p.keys), 1);
  assert.ok(p.shows('the answer') && !p.shows('half'));
});

test('a rate limit after a cut keeps the message and its key', async () => {
  const p = await open(cut, refused(429, 'TooManyRequests'), answered);
  await p.send('hi');
  await p.idle();
  assert.equal(p.$('text').value, '');
  await p.retry();
  assert.equal(p.keys.length, 3);
  assert.equal(distinct(p.keys), 1);
  assert.ok(p.shows('the answer'));
});

test('a message still in progress keeps its key', async () => {
  const busy = refused(409, 'RunInProgress');
  const p = await open(cut, busy, busy, answered);
  await p.send('hi');
  await p.retry();
  assert.equal(p.keys.length, 4);
  assert.equal(distinct(p.keys), 1);
});

test('after stop, the answer that the server had finished is shown', async () => {
  const p = await open(waits, answered);
  await p.send('hi');
  await p.until('not sent', () => p.keys.length === 1);
  p.$('stop').fire('click');
  await p.retry();
  assert.equal(p.keys.length, 2);
  assert.equal(distinct(p.keys), 1);
  assert.ok(p.shows('the answer'));
});

test('after stop, a run that was canceled is answered anew, with one click', async () => {
  const p = await open(waits, done({ status: 'canceled', error_code: 'Canceled' }), answered);
  await p.send('hi');
  await p.until('not sent', () => p.keys.length === 1);
  p.$('stop').fire('click');
  await p.retry();
  assert.equal(p.keys[0], p.keys[1]);
  assert.notEqual(p.keys[1], p.keys[2]);
  assert.ok(p.shows('the answer'));
});

test('a run that failed is tried again with a new key', async () => {
  const p = await open(done({ status: 'failed', error_code: 'Timeout' }), answered);
  await p.send('hi');
  await p.retry();
  assert.equal(distinct(p.keys), 2);
  assert.ok(p.shows('the answer'));
});

test('a message that is refused goes back to the editor', async () => {
  const p = await open(refused(409, 'ConversationFull'));
  await p.send('hi');
  await p.idle();
  assert.equal(p.$('text').value, 'hi');
  assert.equal(p.$('turns').childElementCount, 0);
  assert.equal(p.keys.length, 1);
});

// signIn is the tab after its page loaded again and email signed in.
const signIn = (store, email) => {
  store.set('session', JSON.stringify({ token: 't2', email }));
  storage = store;
};

test('a message that meets an expired sign-in waits for the same account', async () => {
  const p = await open(answered, refused(401, 'Unauthorized'));
  await p.send('first');
  await p.idle();
  await p.send('unsent');
  await p.idle();
  assert.equal(p.store.has('session'), false);
  signIn(p.store, 'e');
  const again = await open(answered);
  assert.equal(again.$('text').value, 'unsent');
  assert.equal(p.store.has('draft'), false);
  await again.send('unsent');
  await again.idle();
  assert.equal(again.created, 0, 'it goes on in the same conversation');
});

test('another account does not get the draft', async () => {
  const p = await open(refused(401, 'Unauthorized'));
  await p.send('unsent');
  await p.idle();
  signIn(p.store, 'other');
  const other = await open();
  assert.equal(other.$('text').value, '');
  assert.equal(p.store.has('draft'), false);
});

test('signing out keeps nothing', async () => {
  const p = await open();
  p.$('text').value = 'unsent';
  await p.$('logout').fire('click');
  assert.equal(p.store.size, 0);
});
