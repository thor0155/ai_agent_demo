// Tests when chat.js keeps a message's Idempotency-Key and when it takes a
// new one: a wrong choice answers a message twice. Also who gets a draft.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { browser, json, realTimeout, refused } from './browser.mjs';

const stream = (...events) => () => new Response(events.map(([name, data]) => `event: ${name}\ndata: ${JSON.stringify(data)}\n\n`).join(''));
const cut = stream(['start', {}], ['text', { text: 'half' }]); // ends without done
const done = (run) => stream(['start', {}], ['done', { id: 1, ...run }]);
const answered = done({ status: 'completed', answer: 'the answer' });
const waits = (signal) => new Promise((_, reject) => { signal.addEventListener('abort', () => reject(signal.reason)); });

let loads = 0;
let storage = null; // the tab's sessionStorage for the next open; null is a fresh sign-in

// open loads the page for a signed-in account. The API gives the replies to
// the messages in turn; keys are those the messages came with.
async function open(...replies) {
  storage ??= new Map([['session', JSON.stringify({ token: 't', email: 'e' })]]);
  const store = storage;
  storage = null;
  const keys = [];
  const options = replies[0] && typeof replies[0] === 'object' ? replies.shift() : {};
  const page = { created: 0, reads: 0, slow: null, history: [], offline: false, expired: false, ...options };
  const { $, until } = browser({
    store,
    path: '/',
    fetch: async (url, { method, headers, signal }) => {
      if (page.offline) throw new TypeError('offline');
      if (page.expired) return refused(401, 'Unauthorized')();
      if (method === 'GET' && url.includes('/requests')) page.reads++;
      if (method === 'GET' && url.includes('/messages')) {
        await page.slow;
        return json(200, { data: page.history, page: { total: page.history.length } });
      }
      if (method === 'GET') return json(200, { data: [], page: { total: 0 } });
      if (url.endsWith('/auth/logout')) return new Response(null, { status: 204 });
      if (url.endsWith('/conversations')) return page.created++, json(201, { data: { id: 7 } });
      keys.push(headers['Idempotency-Key']);
      assert.ok(replies.length, 'a message that the test does not expect');
      return replies.shift()(signal);
    },
  });
  await import(`../static/chat.js?load=${++loads}`); // its state starts anew
  const idle = () => until('still answering', () => $('stop').hidden !== false);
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

test('a refused message goes in front of what was written meanwhile', async () => {
  const p = await open(cut, refused(409, 'ConversationFull'));
  await p.send('first');
  p.$('text').value = 'next';
  await p.idle();
  assert.equal(p.$('text').value, 'first\n\nnext');
});

test('a message that meets an expired sign-in is offered again, with its key', async () => {
  const p = await open(answered, cut, refused(401, 'Unauthorized'));
  await p.send('first');
  await p.idle();
  await p.send('unsent');
  await p.idle();
  assert.equal(p.store.has('session'), false);
  signIn(p.store, 'e');
  const later = await open(answered);
  await later.until('not offered', () => later.shows('unsent'));
  assert.equal(p.store.has('draft'), false);
  await later.retry();
  assert.equal(later.keys[0], p.keys[2]);
  assert.equal(later.created, 0, 'it goes on in the same conversation');
  assert.ok(later.shows('the answer'));
});

test('a message that waits for another try outlives the sign-in, next to what is being written', async () => {
  const limit = refused(429, 'TooManyRequests');
  const p = await open(cut, limit);
  await p.send('waiting');
  await p.idle();
  p.$('text').value = 'half written';
  p.expired = true;
  p.$('refresh').fire('click');
  await p.until('still signed in', () => !p.store.has('session'));
  signIn(p.store, 'e');
  const later = await open(answered);
  await later.until('not offered', () => later.shows('waiting'));
  assert.equal(later.$('text').value, 'half written');
  await later.retry();
  assert.equal(later.keys[0], p.keys[0]);
});

test('loading earlier messages keeps the one that waits for another try', async () => {
  const p = await open(cut, refused(429, 'TooManyRequests'), answered);
  await p.send('waiting');
  await p.idle();
  await p.$('earlier').fire('click');
  assert.ok(p.shows('waiting'));
  await p.retry();
  assert.equal(distinct(p.keys), 1);
});

test('an unsettled message does not follow into another conversation', async () => {
  const p = await open(answered, refused(401, 'Unauthorized'));
  await p.send('first');
  await p.idle();
  await p.send('unsent');
  await p.idle();
  signIn(p.store, 'e');
  let arrive;
  const later = await open({ slow: new Promise((r) => { arrive = r; }) });
  await later.$('new').fire('click');
  arrive();
  await new Promise((r) => { realTimeout(r, 30); });
  assert.equal(later.$('turns').childElementCount, 0);
});

test('nothing is sent before the earlier messages are there', async () => {
  const p = await open(answered, refused(401, 'Unauthorized'));
  await p.send('first');
  await p.idle();
  await p.send('unsent');
  await p.idle();
  signIn(p.store, 'e');
  let arrive;
  const history = [{ id: 1, status: 'completed', text: 'first', answer: 'old answer', idempotency_key: p.keys[0] }];
  const later = await open({ slow: new Promise((r) => { arrive = r; }), history }, answered);
  await later.send('too early');
  assert.equal(later.keys.length, 0);
  assert.equal(later.$('text').value, 'too early');
  arrive();
  await later.until('not loaded', () => later.shows('old answer'));
  await later.retry();
  assert.ok(later.shows('old answer') && later.shows('the answer'));
});

test('a message that the server has is shown once', async () => {
  for (const [status, offered] of [['completed', false], ['failed', false], ['canceled', true], ['running', true]]) {
    const p = await open(answered, cut, refused(401, 'Unauthorized'));
    await p.send('first');
    await p.idle();
    await p.send('unsent');
    await p.idle();
    signIn(p.store, 'e');
    const history = [{ id: 2, status, text: 'unsent', answer: 'found', error_code: 'Canceled', idempotency_key: p.keys[1] }];
    const later = await open({ history }, answered);
    await later.until('not loaded', () => later.shows('unsent'));
    assert.equal(later.$('turns').childElementCount, 1, status);
    assert.equal(Boolean(later.$('turns').find('再試一次')), offered, status);
    if (!offered) continue;
    await later.retry();
    assert.equal(later.keys[0], p.keys[1], status);
  }
});

test('an answered message is not offered again', async () => {
  const p = await open(answered);
  await p.send('hi');
  await p.idle();
  p.expired = true;
  p.$('refresh').fire('click');
  await p.until('still signed in', () => !p.store.has('session'));
  assert.equal(p.store.has('draft'), false);
});

test('the requests are read again after a failure', async () => {
  const p = await open();
  p.offline = true;
  p.$('refresh').fire('click');
  await p.until('no failure', () => p.$('chat-error').textContent !== '');
  p.offline = false;
  const before = p.reads;
  await p.until('not read again', () => p.reads > before);
});

test('another account does not get the draft', async () => {
  const p = await open(refused(401, 'Unauthorized'));
  await p.send('unsent');
  await p.idle();
  signIn(p.store, 'other');
  const other = await open();
  assert.equal(other.$('text').value, '');
  assert.ok(!other.shows('unsent'));
  assert.equal(p.store.has('draft'), false);
});

test('signing out keeps nothing', async () => {
  const p = await open();
  p.$('text').value = 'unsent';
  await p.$('logout').fire('click');
  assert.equal(p.store.size, 0);
});

test('signing out with an expired sign-in keeps nothing', async () => {
  const p = await open();
  await p.until('not loaded', () => p.reads > 0);
  p.$('text').value = 'unsent';
  p.expired = true;
  await p.$('logout').fire('click');
  assert.equal(p.store.has('session'), false);
  assert.equal(p.store.has('draft'), false);
});

const passage = { id: 7, document: 'VPN', section: '時間', text: '12 <b>小時</b>' };

test('an answer shows its sources, with their text', async () => {
  const p = await open(done({ status: 'completed', answer: '12 小時 [1]', looked_up: true, sources: [{ ...passage, number: 1 }] }));
  await p.send('hi');
  await p.idle();
  assert.ok(p.shows('出處[1] VPN：時間12 <b>小時</b>'), 'as text');
});

test('passages that the answer does not name are not called its sources', async () => {
  const p = await open(done({ status: 'completed', answer: '12 小時', looked_up: true, sources: [passage] }));
  await p.send('hi');
  await p.idle();
  assert.ok(p.shows('AI 沒有標明') && p.shows('VPN：時間') && !p.shows('出處'));
});

test('an answer without anything behind it says so', async () => {
  const p = await open(done({ status: 'completed', answer: 'a', looked_up: true, sources: [] }),
    done({ status: 'completed', answer: 'b', looked_up: false }), done({ status: 'completed', answer: 'c', looked_up: true }));
  const note = 'AI 沒有查詢資料就回答了';
  for (const [found, looked] of [[true, false], [false, true], [false, false]]) {
    p.$('turns').replaceChildren();
    await p.send('hi');
    await p.idle();
    assert.equal(p.shows('文件裡沒有找到相關的內容'), found);
    assert.equal(p.shows(note), looked);
  }
});

test('past answers keep their sources', async () => {
  const history = [{ id: 1, idempotency_key: 'k', text: 'q', status: 'completed', answer: 'a [1]', looked_up: true, sources: [{ ...passage, number: 1 }] }];
  const p = await open({ history }, answered);
  await p.send('hi'); // makes the conversation
  await p.idle();
  p.$('earlier').fire('click');
  await p.until('no sources', () => p.shows('[1] VPN：時間'));
});
