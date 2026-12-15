function (op, ...args) {
  // The san_e2e page engine. Go calls one op per Runtime.callFunctionOn; the
  // whole function is sent each time, so nothing has to be installed in the
  // page and a navigation never leaves a stale copy behind.
  const KEY = '__san_e2e';
  let S = window[KEY];
  if (!S) {
    S = { ax: new WeakSet() };
    Object.defineProperty(window, KEY, { value: S, enumerable: false });
  }
  const fatal = (msg) => { throw new Error('san_e2e:fatal:' + msg); };
  const norm = (s) => String(s == null ? '' : s).replace(/\s+/g, ' ').trim();
  const SKIP = new Set(['SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE', 'HEAD', 'TITLE', 'META', 'LINK']);
  const CONTROLS = new Set(['SELECT', 'TEXTAREA', 'OPTION', 'DATALIST']);

  function matcher(m) {
    if (m.k === 're') {
      let r;
      try { r = new RegExp(m.s, m.f || ''); } catch (e) { fatal('invalid regular expression /' + m.s + '/: ' + e.message); }
      return (s) => r.test(norm(s));
    }
    const want = norm(m.s);
    if (m.k === 'contains') return (s) => norm(s).includes(want);
    return (s) => norm(s) === want;
  }

  // textOf is the text of an element for matching: its text nodes, without
  // scripts, styles and (when skipControls) the text of nested form controls.
  function textOf(el, skipControls) {
    if (el.localName === 'input') {
      const t = (el.type || '').toLowerCase();
      return (t === 'button' || t === 'submit' || t === 'reset') ? el.value : '';
    }
    if (!el.querySelector('script,style,noscript,template' + (skipControls ? ',select,textarea' : ''))) return el.textContent;
    let out = '';
    const w = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    for (let n = w.nextNode(); n; n = w.nextNode()) {
      let ok = true;
      for (let p = n.parentElement; p && p !== el.parentElement; p = p.parentElement) {
        if (SKIP.has(p.tagName) || (skipControls && CONTROLS.has(p.tagName))) { ok = false; break; }
      }
      if (ok) out += n.data;
    }
    return out;
  }

  function visible(el) {
    if (!el || !el.isConnected || S.ax.has(el)) return false;
    if (el.checkVisibility && !el.checkVisibility({ visibilityProperty: true })) return false;
    const r = el.getBoundingClientRect();
    return r.width > 0 && r.height > 0;
  }

  function short(el) {
    let s = '<' + el.localName;
    if (el.id) s += '#' + el.id;
    const c = (el.getAttribute('class') || '').trim().split(/\s+/).filter(Boolean);
    if (c.length) s += ' class="' + c.slice(0, 3).join(' ') + (c.length > 3 ? ' ...' : '') + '"';
    return s + '>';
  }

  function desc(el) {
    if (!el || el.nodeType !== 1) return String(el);
    let s = '<' + el.localName;
    if (el.id) s += '#' + el.id;
    const c = (el.getAttribute('class') || '').trim().split(/\s+/).filter(Boolean);
    if (c.length) s += ' class="' + c.slice(0, 3).join(' ') + (c.length > 3 ? ' ...' : '') + '"';
    for (const a of ['role', 'aria-label', 'name', 'type', 'placeholder', 'data-testid']) {
      const v = el.getAttribute(a);
      if (v !== null) s += ' ' + a + '="' + v.slice(0, 30) + '"';
    }
    s += '>';
    const t = norm(el.innerText !== undefined ? el.innerText : el.textContent);
    if (t) s += ' "' + (t.length > 40 ? t.slice(0, 40) + '...' : t) + '"';
    const r = el.getBoundingClientRect();
    s += ' ' + Math.round(r.width) + 'x' + Math.round(r.height);
    return s;
  }

  function hiddenWhy(el) {
    if (!el.isConnected) return 'detached';
    if (S.ax.has(el)) return 'hidden from accessibility: aria-hidden or inert';
    if (el.checkVisibility && !el.checkVisibility()) {
      for (let n = el; n && n.nodeType === 1; n = n.parentElement) {
        if (getComputedStyle(n).display === 'none') return n === el ? 'display:none' : 'display:none on ' + short(n);
      }
      return 'not rendered';
    }
    const cs = getComputedStyle(el);
    if (cs.visibility !== 'visible') return 'visibility:' + cs.visibility;
    const r = el.getBoundingClientRect();
    if (r.width === 0 || r.height === 0) return 'zero size';
    return 'hidden';
  }

  function disabled(el) {
    if (el.matches(':disabled')) return true;
    const a = el.closest('[aria-disabled]');
    return !!a && a.getAttribute('aria-disabled') === 'true';
  }

  function editable(el) {
    if (el.isContentEditable) return true;
    if (el.localName === 'textarea') return !el.readOnly;
    if (el.localName === 'input') return !el.readOnly;
    const role = el.getAttribute('role');
    return role === 'textbox' || role === 'searchbox' || role === 'combobox';
  }

  // fillable fails at once for elements that Fill can never fill.
  function fillable(el) {
    const t = (el.type || '').toLowerCase();
    if (el.localName === 'select') fatal('Fill cannot fill a <select>; use SelectOption: ' + desc(el));
    if (el.localName === 'input') {
      if (t === 'checkbox' || t === 'radio') fatal('Fill cannot fill a ' + t + '; use Check or Uncheck: ' + desc(el));
      if (t === 'file') fatal('Fill cannot fill a file input: ' + desc(el));
    }
  }

  function checkedOf(el) {
    if (el.localName === 'input' && (el.type === 'checkbox' || el.type === 'radio')) {
      return el.indeterminate ? 'mixed' : el.checked;
    }
    const a = el.getAttribute('aria-checked') ?? el.getAttribute('aria-pressed') ?? el.getAttribute('aria-selected');
    if (a === 'true') return true;
    if (a === 'false') return false;
    if (a === 'mixed') return 'mixed';
    return null;
  }

  function all(roots, sel) {
    const out = [];
    const seen = new Set();
    for (const root of roots) {
      for (const el of root.querySelectorAll(sel)) {
        if (!seen.has(el)) { seen.add(el); out.push(el); }
      }
    }
    return out;
  }

  const frame = () => new Promise((resolve) => {
    let done = false;
    const fin = () => { if (!done) { done = true; resolve(); } };
    requestAnimationFrame(fin);
    setTimeout(fin, 100); // rAF does not run in a hidden headful tab
  });

  function hitAt(x, y) {
    let h = document.elementFromPoint(x, y);
    while (h && h.shadowRoot) {
      const inner = h.shadowRoot.elementFromPoint(x, y);
      if (!inner || inner === h) break;
      h = inner;
    }
    return h;
  }

  function inside(el, h) {
    for (let n = h; n; n = n.parentNode || n.host) if (n === el) return true;
    return false;
  }

  function approxName(el) {
    const ids = (el.getAttribute('aria-labelledby') || '').trim();
    if (ids) return ids.split(/\s+/).map((id) => { const n = document.getElementById(id); return n ? textOf(n, true) : ''; }).join(' ');
    const al = el.getAttribute('aria-label');
    if (al) return al;
    if (el.labels && el.labels.length) return [...el.labels].map((l) => textOf(l, true)).join(' ');
    if (el.localName === 'img') return el.getAttribute('alt') || '';
    if (el.localName === 'input') return el.value || el.getAttribute('placeholder') || el.getAttribute('title') || '';
    return textOf(el, false) || el.getAttribute('title') || '';
  }

  function resolveSteps(steps, includeHidden) {
    let cur = [document];
    for (const s of steps) {
      switch (s.k) {
        case 'role': cur = E.role.call(cur, s.a, s.m); break;
        case 'css': case 'testid': cur = E[s.k].call(cur, s.a); break;
        case 'nth': cur = E.nth.call(cur, s.n, includeHidden); break;
        default: cur = E[s.k].call(cur, s.m); // text, label, placeholder, filter
      }
    }
    const els = [], hidden = [];
    for (const el of cur) (includeHidden || visible(el) ? els : hidden).push(el);
    return { els, hidden, steps, includeHidden };
  }

  // one is the element of a strict resolution. When a re-render replaced it
  // since it was resolved, the locator is resolved again in the page and the
  // new element is used when there is exactly one.
  function one(res) {
    const el = res.els[0];
    if (el && el.isConnected) return el;
    const again = resolveSteps(res.steps, res.includeHidden);
    if (again.els.length === 1) {
      res.els = again.els;
      return again.els[0];
    }
    return el;
  }

  const sameRect = (a, b) => a.x === b.x && a.y === b.y && a.width === b.width && a.height === b.height;

  const E = {
    // ---- locating: `this` is an array of roots, the result an array ----
    css(sel) {
      try { return all(this, sel); } catch (e) { fatal('invalid CSS selector ' + JSON.stringify(sel) + ': ' + e.message); }
    },
    testid(id) { return all(this, '[data-testid]').filter((el) => el.getAttribute('data-testid') === id); },
    placeholder(m) {
      const f = matcher(m);
      return all(this, '[placeholder]').filter((el) => f(el.getAttribute('placeholder')));
    },
    text(m) {
      const f = matcher(m);
      const hit = new Set();
      const list = all(this, '*').filter((el) => !SKIP.has(el.tagName) && !el.closest('head'));
      for (const el of list) if (f(textOf(el, false))) hit.add(el);
      // The deepest elements that match: a parent whose child matches too is
      // only a container.
      return list.filter((el) => hit.has(el) && ![...el.children].some((c) => hit.has(c)));
    },
    label(m) {
      const f = matcher(m);
      const sel = 'input:not([type=hidden]),textarea,select,[contenteditable=""],[contenteditable=true],' +
        '[role=textbox],[role=searchbox],[role=combobox],[role=checkbox],[role=radio],[role=switch],' +
        '[role=spinbutton],[role=slider],[role=listbox]';
      return all(this, sel).filter((el) => {
        const names = [];
        const ids = (el.getAttribute('aria-labelledby') || '').trim();
        if (ids) {
          names.push(ids.split(/\s+/).map((id) => {
            const n = document.getElementById(id);
            return n ? textOf(n, true) : '';
          }).join(' '));
        }
        const al = el.getAttribute('aria-label');
        if (al) names.push(al);
        for (const l of (el.labels || [])) names.push(textOf(l, true));
        return names.some(f);
      });
    },
    filter(m) {
      const f = matcher(m);
      return this.filter((el) => f(textOf(el, false)));
    },
    nth(n, includeHidden) {
      const list = includeHidden ? this : this.filter(visible);
      const i = n < 0 ? list.length + n : n;
      return i >= 0 && i < list.length ? [list[i]] : [];
    },
    // role finds the elements with Chrome's computed role and accessible
    // name (Element.computedRole / computedName, the values of Chrome's
    // accessibility tree, the ones DevTools shows). Chrome gives hidden
    // elements (display:none, aria-hidden, inert) their role but no name, so
    // their name is approximated: a failure message lists them and
    // IncludeHidden finds them. `this` is the roots.
    role(role, m) {
      if (!('computedRole' in Element.prototype)) {
        fatal('Role needs Chrome\'s computed accessibility info: start Chrome with ' +
          '--enable-blink-features=ComputedAccessibilityInfo (san_e2e adds it; keep it when you set Flags["enable-blink-features"])');
      }
      const f = m ? matcher(m) : () => true;
      const out = [];
      for (const el of all(this, '*')) {
        if (el.computedRole !== role) continue;
        const axHidden = !!el.closest('[aria-hidden=true],[inert]');
        const rendered = !el.checkVisibility || el.checkVisibility({ visibilityProperty: true });
        if (!f(rendered && !axHidden ? el.computedName : approxName(el))) continue;
        if (axHidden) S.ax.add(el); else S.ax.delete(el);
        out.push(el);
      }
      return out;
    },

    // resolve runs all the steps of a locator in one call (so an element
    // cannot be re-rendered between two steps). `this` is the document.
    resolve(steps, includeHidden) { return resolveSteps(steps, includeHidden); },

    // ---- `this` is the result of resolve ----
    info() {
      return {
        count: this.els.length,
        matches: this.els.slice(0, 10).map(desc),
        hiddenCount: this.hidden.length,
        hidden: this.hidden.slice(0, 10).map((el) => desc(el) + ' hidden (' + hiddenWhy(el) + ')'),
      };
    },
    count() { return this.els.length; },
    async check(kind) {
      let el = one(this);
      if (!el.isConnected) return { why: 'the element was detached from the DOM' };
      if (!visible(el)) return { why: 'the element is not visible: ' + desc(el) + ' (' + hiddenWhy(el) + ')' };
      if (kind !== 'hover' && kind !== 'scroll' && kind !== 'focus' && disabled(el)) {
        return { why: 'the element is disabled: ' + desc(el) };
      }
      if (kind === 'fill') fillable(el);
      if ((kind === 'fill' || kind === 'type') && !editable(el)) {
        return { why: 'the element is not editable (readonly or not a text field): ' + desc(el) };
      }
      if (kind === 'scroll') { el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' }); return { ok: true }; }
      if (kind !== 'click' && kind !== 'hover') return { ok: true };

      let r = el.getBoundingClientRect();
      if (r.top < 0 || r.left < 0 || r.bottom > innerHeight || r.right > innerWidth) {
        if (el.scrollIntoViewIfNeeded) el.scrollIntoViewIfNeeded(true);
        else el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
      }
      await frame();
      const a = el.getBoundingClientRect();
      await frame();
      if (!el.isConnected) {
        // Re-rendered (a framework replaced the node): stable when the
        // single new match has the same box.
        const again = one(this);
        if (again === el || !again.isConnected || !sameRect(a, again.getBoundingClientRect())) {
          return { why: 'the element was detached from the DOM' };
        }
        el = again;
      }
      r = el.getBoundingClientRect();
      if (!sameRect(a, r)) {
        return { why: 'the element is not stable (it moves or resizes): ' + desc(el) };
      }
      const x = r.left + r.width / 2, y = r.top + r.height / 2;
      if (x < 0 || y < 0 || x >= innerWidth || y >= innerHeight) {
        return { why: 'the center of the element is outside the viewport: ' + desc(el) };
      }
      const h = hitAt(x, y);
      if (!h || !inside(el, h)) {
        return { why: 'the element is covered by ' + (h ? desc(h) : 'nothing (outside the page)') + ' at its center' };
      }
      const vv = window.visualViewport;
      const sx = vv ? vv.scale : 1, ox = vv ? vv.offsetLeft : 0, oy = vv ? vv.offsetTop : 0;
      return { ok: true, x: (x - ox) * sx, y: (y - oy) * sx };
    },
    fillPrep() {
      const el = one(this);
      const t = (el.type || '').toLowerCase();
      fillable(el);
      if (el.localName === 'input' && ['date', 'time', 'datetime-local', 'month', 'week', 'color', 'range'].includes(t)) return { mode: 'js' };
      el.focus();
      if (document.activeElement !== el && !el.contains(document.activeElement)) {
        return { why: 'the element did not take the focus: ' + desc(el) };
      }
      if (el.isContentEditable) {
        const range = document.createRange();
        range.selectNodeContents(el);
        const s = getSelection();
        s.removeAllRanges();
        s.addRange(range);
        return { mode: 'text', empty: el.textContent === '' };
      }
      try { el.select(); } catch (e) { /* not selectable */ }
      return { mode: 'text', empty: el.value === '' };
    },
    setValue(v) {
      const el = one(this);
      const proto = el.localName === 'textarea' ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
      Object.getOwnPropertyDescriptor(proto, 'value').set.call(el, v);
      el.dispatchEvent(new Event('input', { bubbles: true }));
      el.dispatchEvent(new Event('change', { bubbles: true }));
      if (el.value !== v) fatal('the ' + el.type + ' input did not accept ' + JSON.stringify(v) + ' (its value is ' + JSON.stringify(el.value) + ')');
      return true;
    },
    focus() {
      const el = one(this);
      el.focus();
      return document.activeElement === el || el.contains(document.activeElement);
    },
    selectOptions(values) {
      const el = one(this);
      if (el.localName !== 'select') fatal('SelectOption needs a <select>, got ' + desc(el));
      const opts = [...el.options];
      const picked = [];
      for (const v of values) {
        const o = opts.find((o) => o.value === v) || opts.find((o) => norm(o.label) === norm(v));
        if (!o) return { why: 'the select has no option ' + JSON.stringify(v) + ' (options: ' + opts.map((o) => JSON.stringify(o.label) + '=' + JSON.stringify(o.value)).join(', ') + ')' };
        if (o.disabled) return { why: 'the option ' + JSON.stringify(v) + ' is disabled' };
        picked.push(o);
      }
      if (!el.multiple && picked.length > 1) fatal('the select is not multiple; give one value');
      for (const o of opts) o.selected = picked.includes(o);
      el.dispatchEvent(new Event('input', { bubbles: true }));
      el.dispatchEvent(new Event('change', { bubbles: true }));
      return { ok: true };
    },
    state(attr) {
      const el = one(this);
      return {
        text: norm(el.innerText !== undefined ? el.innerText : el.textContent),
        value: 'value' in el ? String(el.value) : (el.getAttribute('aria-valuenow') || ''),
        checked: checkedOf(el),
        enabled: !disabled(el),
        visible: visible(el),
        attr: attr ? el.getAttribute(attr) : null,
        desc: desc(el),
      };
    },
    box() {
      const r = one(this).getBoundingClientRect();
      return { x: r.x, y: r.y, width: r.width, height: r.height };
    },
  };
  const f = E[op];
  if (!f) fatal('unknown engine op ' + op);
  return f.apply(this, args);
}
