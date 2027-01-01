// Tests that each button of the approval page sends its own decision: the
// server cannot tell a wrong one, an approval from the manager is valid.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { browser, json, refused } from './browser.mjs';

const pending = {
  id: 5, status: 'pending', item_name: 'Payroll', item_code: 'payroll', requester: 'brian', reason: 'why', earlier_messages: 0,
  created_at: '2027-01-01T00:00:00Z', expires_at: '2027-01-08T00:00:00Z',
  messages: [{ text: 'the words', created_at: '2027-01-01T00:00:00Z' }],
};

let loads = 0;

// open shows one pending request. decided answers the decisions; confirmed is
// what the manager says when asked.
async function open({ decided, confirmed = true } = {}) {
  const page = { sent: [], asked: [], list: [pending], lists: [] };
  const { $, until } = browser({
    store: new Map([['session', JSON.stringify({ token: 't', email: 'susan' })]]),
    path: '/approvals',
    confirm: (text) => { page.asked.push(text); return confirmed; },
    fetch: async (url, { method, body }) => {
      if (method === 'GET') {
        page.lists.push(url);
        return json(200, { data: page.list, page: { total: page.list.length } });
      }
      page.sent.push([url.replace('/api/agent/v1', ''), JSON.parse(body)]);
      return decided();
    },
  });
  $('status').value = 'pending';
  await import(`../static/approvals.js?load=${++loads}`);
  await until('no request', () => $('list').find('核准'));
  return Object.assign(page, {
    $, until,
    shows: (text) => $('list').textContent.includes(text),
    comment: (text) => { $('list').all('textarea')[0].value = text; },
    click: (label) => $('list').find(label).fire('click'),
  });
}

const as = (status, comment) => () => json(200, { data: { ...pending, status, comment, decided_at: pending.created_at } });

test('approve asks first, then approves with the comment', async () => {
  const p = await open({ decided: as('executed', 'fine') });
  p.comment(' fine ');
  await p.click('核准');
  assert.equal(p.asked.length, 1);
  assert.ok(p.asked[0].includes('brian') && p.asked[0].includes('Payroll'));
  assert.deepEqual(p.sent, [['/approvals/5/approve', { comment: 'fine' }]]);
  assert.ok(p.shows('已開通') && !p.$('list').find('核准'));
});

test('approve sends nothing when the manager says no', async () => {
  const p = await open({ confirmed: false });
  await p.click('核准');
  assert.deepEqual([p.asked.length, p.sent], [1, []]);
  assert.ok(p.$('list').find('核准'), 'still to be decided');
});

test('reject rejects', async () => {
  const p = await open({ decided: as('rejected', 'no') });
  p.comment('no');
  await p.click('駁回');
  assert.deepEqual(p.sent, [['/approvals/5/reject', { comment: 'no' }]]);
  assert.ok(p.shows('主管已駁回'));
});

test('a request that was decided or expired meanwhile is shown as it is now', async () => {
  for (const [code, status, words] of [['AlreadyDecided', 'rejected', '已經有決定'], ['RequestExpired', 'expired', '已經過期']]) {
    const p = await open({ decided: refused(409, code) });
    p.list = [{ ...pending, status }];
    await p.click('核准');
    assert.ok(p.$('approvals-error').textContent.includes(words));
    assert.ok(!p.lists.at(-1).includes('status='), 'all requests, not only the pending ones');
    assert.ok(!p.$('list').find('核准'));
  }
});

test('a decision that did not arrive can be made again, with its comment', async () => {
  const p = await open({ decided: () => { throw new TypeError('offline'); } });
  p.comment('no');
  await p.click('駁回');
  assert.ok(p.shows('連線中斷'));
  assert.equal(p.$('list').find('駁回').disabled, false);
  assert.equal(p.$('list').all('textarea')[0].value, 'no');
});

test("the manager sees the employee's words, and that earlier ones are missing", async () => {
  const p = await open();
  assert.ok(p.shows('the words') && p.shows('why') && !p.shows('更早還有'));
  p.list = [{ ...pending, earlier_messages: 3 }];
  p.comment('draft');
  await p.$('refresh').fire('click');
  assert.ok(p.shows('更早還有 3 則'));
  assert.equal(p.$('list').all('textarea')[0].value, 'draft', 'a refresh keeps the comment');
});
