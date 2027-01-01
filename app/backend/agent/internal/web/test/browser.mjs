// A small stand-in for the browser, so that the pages' scripts are tested with
// node --test and no packages. This folder is next to static/, not in it:
// everything in there is served.
import assert from 'node:assert/strict';

class Element {
  constructor(tag = '') {
    this.tag = tag;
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
  replaceWith(node) {
    this.parent.children = this.parent.children.map((c) => (c === this ? node : c));
    node.parent = this.parent;
  }
  get childElementCount() { return this.children.length; }
  get textContent() { return this.children.map((c) => c.textContent ?? c).join(''); }
  set textContent(text) { this.children = text ? [text] : []; }
  addEventListener(type, fn) { this.listeners[type] = fn; }
  setAttribute() {}
  removeAttribute() {}
  querySelectorAll() { return []; }
  focus() {}
  fire(type) { return this.listeners[type]({ preventDefault() {} }); }
  // find returns the button with this text.
  find(text) {
    for (const c of this.children) {
      if (!(c instanceof Element)) continue;
      const found = c.listeners.click && c.textContent === text ? c : c.find(text);
      if (found) return found;
    }
    return null;
  }
  all(tag) {
    const nested = this.children.filter((c) => c instanceof Element);
    return nested.flatMap((c) => [...(c.tag === tag ? [c] : []), ...c.all(tag)]);
  }
}

export const json = (status, body) => new Response(JSON.stringify(body), { status });
export const refused = (status, code) => () => json(status, { error: { code } });

export const realTimeout = globalThis.setTimeout;

// browser sets up a new page at path. store is the tab's sessionStorage and
// outlives the page.
export function browser({ store, path, fetch, confirm }) {
  const elements = new Map();
  const $ = (id) => elements.get(id) ?? elements.set(id, new Element()).get(id);
  let left = false; // a reload ends the page's scripts, or its polling keeps the test run alive
  Object.assign(globalThis, {
    document: {
      getElementById: $,
      createElement: (tag) => new Element(tag),
      querySelectorAll: (selector) => (selector === '.decide textarea' ? $('list').all('textarea') : []),
      addEventListener() {},
      hidden: false,
    },
    sessionStorage: { getItem: (k) => store.get(k) ?? null, setItem: (k, v) => store.set(k, v), removeItem: (k) => store.delete(k) },
    location: { pathname: path, reload() { left = true; } },
    addEventListener() {},
    setTimeout: (fn, ms) => realTimeout(() => { if (!left) fn(); }, ms / 500), // the waits between attempts
    fetch,
    confirm,
  });
  const until = async (what, check) => {
    for (let i = 0; i < 400; i++) {
      if (check()) return;
      await new Promise((r) => { realTimeout(r, 5); });
    }
    assert.fail(`${what}; the page shows: ${$('turns').textContent}${$('list').textContent}`);
  };
  return { $, until };
}
