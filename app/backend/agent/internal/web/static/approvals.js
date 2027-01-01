import { $, announce, button, call, draft, el, failure, message, pages, start, statusBadge, when } from './common.js';

let shown = 1; // pages
let loading = 0;
let comments = {}; // by request: written, but not sent yet

function typed() {
  for (const t of document.querySelectorAll('.decide textarea')) comments[t.dataset.request] = t.value;
  return comments;
}

function facts(a) {
  return [
    `${a.requester} 於 ${when(a.created_at)} 申請`,
    a.status === 'pending' ? `期限 ${when(a.expires_at)}` : '',
    a.decided_at ? `${when(a.decided_at)} 決定` : '',
  ].filter(Boolean).join('，');
}

// card shows what the model wrote next to what the employee wrote: the two
// may differ.
function card(a) {
  const node = el('article', 'card approval',
    el('div', 'bar', el('h2', '', `${a.item_name}（${a.item_code}）`), el('span', 'badge rejected', '高風險'), statusBadge(a.status)),
    el('p', 'muted', facts(a)),
    el('section', '', el('h3', '', 'AI 寫的理由'), el('p', 'text', a.reason)),
    el('section', '', el('h3', '', '員工在對話中的原話'),
      a.earlier_messages ? el('p', 'warning', `更早還有 ${a.earlier_messages} 則訊息沒有列出，請先向員工確認。`) : null,
      el('ul', 'quotes', ...a.messages.map((m) => el('li', '', el('p', 'text', m.text), el('p', 'muted', when(m.created_at)))))));
  if (a.status === 'pending') node.append(decision(a, node));
  if (a.status === 'failed') node.append(el('p', 'error', failure(a.error_code)));
  if (a.status === 'approved') node.append(el('p', 'muted', 'ITSM 還沒有回應，系統會自動重試，不需要再核准一次。'));
  if (a.comment) node.append(el('section', '', el('h3', '', '你的意見'), el('p', 'text', a.comment)));
  return node;
}

function decision(a, node) {
  const id = `comment-${a.id}`;
  const comment = el('textarea');
  comment.id = id;
  comment.rows = 2;
  comment.maxLength = 500;
  comment.autocomplete = 'off';
  comment.dataset.request = a.id;
  comment.value = comments[a.id] ?? '';
  const label = el('label', '', '意見（員工看得到，可以不填）');
  label.htmlFor = id;
  const error = el('p', 'error');
  error.setAttribute('role', 'alert');

  const decide = async (action) => {
    if (action === 'approve' && !confirm(`核准後會立刻為 ${a.requester} 開通「${a.item_name}」。確定核准？`)) return;
    const controls = [comment, yes, no];
    for (const c of controls) c.disabled = true;
    error.textContent = '';
    try {
      const { data } = await call(`/approvals/${a.id}/${action}`, { method: 'POST', body: { comment: comment.value.trim() } });
      node.replaceWith(card(data));
      announce(action === 'approve' ? '已核准。' : '已駁回。');
    } catch (e) {
      if (e.code === 'AlreadyDecided' || e.code === 'RequestExpired') {
        $('status').value = ''; // it is no longer among the pending ones
        shown = 1;
        await load();
        $('approvals-error').textContent = message(e.code);
        return;
      }
      // the same decision again is safe, also when this one did arrive
      error.textContent = message(e.code);
      for (const c of controls) c.disabled = false;
    }
  };
  const yes = button('核准', () => decide('approve'), 'primary');
  const no = button('駁回', () => decide('reject'));
  return el('div', 'decide', label, comment, error, el('div', 'bar', yes, no));
}

async function load() {
  const mine = ++loading;
  $('approvals-error').textContent = '';
  const status = $('status').value;
  try {
    const { items, more } = await pages(`/approvals${status ? `?status=${status}` : ''}`, shown);
    if (mine !== loading) return; // a later one is on its way
    typed(); // the list is made anew
    $('list').replaceChildren(...items.map(card));
    if (!items.length) $('list').append(el('p', 'muted', status ? '目前沒有等你審核的申請。' : '沒有送給你審核的申請。'));
    $('more').hidden = !more;
  } catch (e) {
    if (mine === loading) $('approvals-error').textContent = message(e.code);
  }
}

draft.read = () => (Object.values(typed()).some((c) => c.trim()) ? comments : null);

start((unsent) => {
  comments = unsent ?? {};
  $('status').addEventListener('change', () => { shown = 1; load(); });
  $('refresh').addEventListener('click', load);
  $('more').addEventListener('click', () => { shown++; load(); });
  load();
});
