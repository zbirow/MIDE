'use strict';
/* MIDE – interfejs */

const $ = (s, r = document) => r.querySelector(s);
const $$ = (s, r = document) => [...r.querySelectorAll(s)];
const token = new URLSearchParams(location.search).get('t') || '';

async function api(name, params, body) {
  let url = '/api/' + name;
  if (params) url += '?' + new URLSearchParams(params);
  const r = await fetch(url, {
    method: body ? 'POST' : 'GET',
    headers: { 'X-Token': token, 'Content-Type': 'application/json' },
    body: body ? JSON.stringify(body) : undefined,
  });
  let j = null;
  try { j = await r.json(); } catch { /* */ }
  if (!r.ok) throw new Error((j && j.error) || r.statusText);
  return j;
}

// ---------------------------------------------------------------- języki
// Słownik wybranego języka (uzupełniony angielskim) wpisuje w stronę serwer (#i18nData).
const I18N = (() => {
  try { return JSON.parse($('#i18nData')?.textContent || '{}') || {}; } catch { return {}; }
})();
const LANG = I18N.lang || 'en';
const DICT = I18N.dict || {};
// t('klucz', {nazwa: wartość}) – wartości wstawiane w miejsce {nazwa}
function t(key, p) {
  let s = DICT[key] ?? key;
  if (p) s = s.replace(/\{(\w+)\}/g, (m, k) => (k in p ? p[k] : m));
  return s;
}
const plurals = new Intl.PluralRules(LANG);
// tp('n.files', 5) – odmiana: klucze n.files.one / .few / .many / .other wg zasad języka
function tp(key, n, p) {
  const k = key + '.' + plurals.select(n);
  return t(DICT[k] != null ? k : key + '.other', { n: fmtNum(n), ...p });
}

// ---------------------------------------------------------------- formatowanie
const nf = new Intl.NumberFormat(LANG);
const fmtNum = n => nf.format(n);
const UNITS = t('units').split(','); // B,KB,MB,GB,TB,PB (np. po francusku o,Ko,Mo…)
function fmtSize(b) {
  if (b == null) return '–';
  if (b < 1024) return fmtNum(b) + ' ' + UNITS[0];
  let i = 0;
  do { b /= 1024; i++; } while (b >= 1024 && i < UNITS.length - 1);
  const d = b < 10 ? 2 : b < 100 ? 1 : 0;
  return b.toLocaleString(LANG, { minimumFractionDigits: d === 2 ? 1 : 0, maximumFractionDigits: d }) + ' ' + UNITS[i];
}
const nFiles = n => tp('n.files', n);
const nFolders = n => tp('n.folders', n);
const sizeTip = it => t('tip.onDisk', { size: fmtSize(it.size), alloc: fmtSize(it.alloc) });
const pct0 = new Intl.NumberFormat(LANG, { style: 'percent', maximumFractionDigits: 0 });
const pct1 = new Intl.NumberFormat(LANG, { style: 'percent', minimumFractionDigits: 1, maximumFractionDigits: 1 });
function fmtPct(f) {
  if (!isFinite(f) || f <= 0) return pct0.format(0);
  if (f < 0.001) return '<' + pct1.format(0.001);
  return (f >= 0.1 ? pct0 : pct1).format(f);
}
const rtf = new Intl.RelativeTimeFormat(LANG, { numeric: 'auto', style: 'short' });
function ago(sec) {
  if (!sec) return '–';
  const s = Date.now() / 1000 - sec;
  if (s < 90) return t('time.justNow');
  const m = s / 60, h = m / 60, d = h / 24;
  if (m < 60) return rtf.format(-Math.round(m), 'minute');
  if (h < 24) return rtf.format(-Math.round(h), 'hour');
  if (d < 31) return rtf.format(-Math.round(d), 'day');
  const mo = Math.round(d / 30.4);
  if (mo < 12) return rtf.format(-mo, 'month');
  return rtf.format(-Math.max(1, Math.floor(d / 365.25)), 'year');
}
const fmtDate = sec => (sec ? new Date(sec * 1000).toLocaleString(LANG) : '');
const unitFmt = (unit, frac) => new Intl.NumberFormat(LANG, { style: 'unit', unit, unitDisplay: 'narrow', minimumFractionDigits: frac, maximumFractionDigits: frac });
const secF = unitFmt('second', 1), secI = unitFmt('second', 0), minI = unitFmt('minute', 0);
function fmtDur(ms) {
  const s = ms / 1000;
  if (s < 60) return secF.format(s);
  return minI.format(Math.floor(s / 60)) + ' ' + secI.format(Math.floor(s % 60));
}
const esc = s => String(s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
function baseName(p) {
  const t = p.replace(/\\+$/, '');
  const i = t.lastIndexOf('\\');
  return i < 0 ? p : (t.slice(i + 1) || p);
}
function dirName(p) {
  const t = p.replace(/\\+$/, '');
  const i = t.lastIndexOf('\\');
  if (i < 0) return p;
  const d = t.slice(0, i);
  return /^[A-Za-z]:$/.test(d) ? d + '\\' : d;
}
const lower = s => (s || '').toLowerCase();
function isUnder(p, base) {
  const a = lower(p), b = lower(base).replace(/\\+$/, '');
  return a === b || a === b + '\\' || a.startsWith(b + '\\');
}
function relPath(p, base) {
  const b = base.replace(/\\+$/, '') + '\\';
  return lower(p).startsWith(lower(b)) ? p.slice(b.length) : p;
}
const icon = (id, cls = '') => `<svg class="ic ${cls}"><use href="#i-${id}"/></svg>`;
// Ustawienia trzyma program (settings.json) – serwer wpisuje je w stronę (#prefsData),
// a zmiany odsyła /api/prefs. localStorage odpada: port serwera jest za każdym razem inny.
const PREFS = (() => {
  try { return JSON.parse($('#prefsData')?.textContent || '{}') || {}; } catch { return {}; }
})();
let prefsPending = null, prefsTimer = 0;
function ls(k, v) {
  if (v === undefined) return k in PREFS ? PREFS[k] : null;
  v = String(v);
  if (PREFS[k] === v) return;
  PREFS[k] = v;
  (prefsPending ||= {})[k] = v;
  clearTimeout(prefsTimer);
  prefsTimer = setTimeout(flushPrefs, 300);
}
function flushPrefs() {
  clearTimeout(prefsTimer);
  const p = prefsPending;
  prefsPending = null;
  return p ? api('prefs', null, p).catch(() => {}) : Promise.resolve();
}
addEventListener('pagehide', flushPrefs);

// ---------------------------------------------------------------- motyw
const darkMQ = matchMedia('(prefers-color-scheme: dark)');
function themePref() {
  const t = ls('theme');
  return t === 'light' || t === 'dark' ? t : 'system';
}
function isDark() { return document.documentElement.dataset.theme === 'dark'; }
function applyTheme(redraw = true) {
  const p = themePref();
  const t = p === 'system' ? (darkMQ.matches ? 'dark' : 'light') : p;
  document.documentElement.dataset.theme = t;
  if (window.mideSetDark) window.mideSetDark(t === 'dark');
  if (redraw) drawTreemap();
}

// ---------------------------------------------------------------- stan
const S = {
  st: null,            // /api/state
  cwd: null,           // bieżący folder
  back: [],            // historia
  metric: ls('metric') === 'size' ? 'size' : 'alloc',
  list: null,          // /api/list
  rows: [],            // aktualnie wyrenderowane wiersze
  sort: { k: 'v', dir: -1 },
  sel: null,           // ścieżka zaznaczonego elementu
  showFiles: ls('showFiles') !== '0',
  filter: '',
  tab: ls('tab') || 'map',
  tree: null,
  scanning: false,
  colorMap: new Map(), // ścieżka -> slot koloru (0..7)
  tools: {},           // wyniki zakładek: {scope, data}
  cleanupCat: null,
  culprit: null,
};
const val = o => (S.metric === 'alloc' ? o.alloc : o.size);
const ownVal = o => (S.metric === 'alloc' ? o.ownAlloc : o.ownSize);
const restVal = o => (S.metric === 'alloc' ? o.restAlloc || 0 : o.restSize || 0);

// ---------------------------------------------------------------- start
async function init() {
  bindUI();
  applyMetric();
  setTab(S.tab, true);
  restoreSplit();
  try {
    S.st = await api('state');
  } catch (e) {
    toast(t('err.connection', { msg: e.message }), 'err');
    return;
  }
  // po zmianie języka strona się przeładowuje – wróć do tego samego folderu i ustawień
  const back = sessionStorage.getItem('mide.cwd');
  const reopen = sessionStorage.getItem('mide.settings');
  sessionStorage.removeItem('mide.cwd');
  sessionStorage.removeItem('mide.settings');
  if (reopen) openSettings();
  if (S.st.hasScan) {
    S.cwd = back && isUnder(back, S.st.root) ? back : S.st.root;
    S.scanning = !S.st.finished;
    addRecent(S.st.root);
    showScan();
    await loadList();
    refreshTab();
    ensurePolling();
  } else {
    showStart();
  }
}

function showStart() {
  $('#startView').hidden = false;
  $('#scanView').hidden = true;
  setTitle('MIDE');
  const resume = $('#startResume');
  resume.hidden = !(S.st && S.st.hasScan && S.cwd);
  if (!resume.hidden) resume.querySelector('span').textContent = t('start.resumeTo', { name: baseName(S.st.root) });
  loadDrives();
  renderRecent();
  integrationHint();
  setStatus(t('status.pick'));
}
function showScan() {
  $('#startView').hidden = true;
  $('#scanView').hidden = false;
}
function setTitle(t) {
  document.title = t;
  if (window.mideSetTitle) window.mideSetTitle(t);
}
function setStatus(t) { $('#status').textContent = t; }

// ---------------------------------------------------------------- ekran startowy
async function loadDrives() {
  const box = $('#drives');
  try {
    const { drives } = await api('drives');
    box.innerHTML = (drives || []).map((d, i) => {
      const used = d.total ? (d.total - d.free) / d.total : 0;
      const name = d.label ? `${esc(d.label)} (${esc(d.path.replace(/\\$/, ''))})` : esc(t('drive.name', { d: d.path.replace(/\\$/, '') }));
      return `<button class="drive" data-i="${i}" title="${esc(t('scan.title', { path: d.path }))}">
        <div class="drive-top">${icon('drive')}<div><div class="drive-name">${name}</div>
        <div class="drive-meta">${d.fs ? esc(d.fs) + ' · ' : ''}${esc(t('drive.type.' + d.type))}</div></div></div>
        <div class="meter ${used > 0.9 ? 'full' : ''}"><i style="width:${(used * 100).toFixed(1)}%"></i></div>
        <div class="drive-meta">${t('drive.usage', { used: fmtSize(d.total - d.free), total: fmtSize(d.total), free: `<b>${fmtSize(d.free)}</b>` })}</div>
      </button>`;
    }).join('');
    $$('.drive', box).forEach(b => b.addEventListener('click', () => startScan(drives[+b.dataset.i].path)));
  } catch (e) {
    box.innerHTML = `<div class="muted">${esc(t('drive.readErr', { msg: e.message }))}</div>`;
  }
}

function recentList() {
  try { return JSON.parse(ls('recent') || '[]'); } catch { return []; }
}
function addRecent(p) {
  const r = recentList().filter(x => lower(x.p) !== lower(p));
  r.unshift({ p, t: Math.floor(Date.now() / 1000) });
  ls('recent', JSON.stringify(r.slice(0, 10)));
}
function renderRecent() {
  const r = recentList();
  $('#recentBox').hidden = !r.length;
  $('#recent').innerHTML = r.map((x, i) => `<li data-i="${i}" title="${esc(t('scan.title', { path: x.p }))}">${icon('folder')}
    <span class="p">${esc(x.p)}</span><span class="when">${ago(x.t)}</span>
    <button class="icon-btn" data-del="${i}" title="${esc(t('recent.remove'))}">${icon('x')}</button></li>`).join('');
  $$('#recent li').forEach(li => li.addEventListener('click', e => {
    const del = e.target.closest('[data-del]');
    if (del) {
      e.stopPropagation();
      const list = recentList();
      list.splice(+del.dataset.del, 1);
      ls('recent', JSON.stringify(list));
      renderRecent();
      return;
    }
    startScan(r[+li.dataset.i].p);
  }));
}
async function integrationHint() {
  const box = $('#integrationHint');
  try {
    const st = await api('integration');
    if (st.modern || st.classic) { box.hidden = true; return; }
    box.innerHTML = `${icon('gear')}<div class="txt"><b>${esc(t('hint.title'))}</b><br>
      ${esc(t('hint.text'))}</div>
      <button class="btn primary" id="hintInstall">${esc(t('hint.btn'))}</button>`;
    box.hidden = false;
    $('#hintInstall').addEventListener('click', openSettings);
  } catch { box.hidden = true; }
}

// ---------------------------------------------------------------- skanowanie
async function startScan(path) {
  path = (path || '').trim().replace(/^"|"$/g, '');
  if (!path) { toast(t('scan.needPath'), 'err'); return; }
  try {
    await api('scan', null, { path });
  } catch (e) {
    toast(e.message, 'err');
    return;
  }
  S.st = await api('state');
  S.cwd = S.st.root;
  S.back = [];
  S.sel = null;
  S.tools = {};
  S.tree = null;
  S.scanning = true;
  hideCulprit();
  addRecent(S.st.root);
  showScan();
  renderProgress();
  await loadList();
  refreshTab();
  ensurePolling();
}

let pollTimer = null, lastList = 0, lastTree = 0;
function ensurePolling() {
  if (!pollTimer) pollTimer = setTimeout(poll, 300);
}
async function poll() {
  pollTimer = null;
  let st;
  try { st = await api('state'); } catch { pollTimer = setTimeout(poll, 1500); return; }
  const was = S.scanning;
  S.st = st;
  S.scanning = st.hasScan && !st.finished;
  renderProgress();
  if (S.scanning) {
    const now = Date.now();
    if (now - lastList > 900) { lastList = now; await loadList(true); }
    if (now - lastTree > 2200 && S.tab === 'map') { lastTree = now; await loadTree(); }
    pollTimer = setTimeout(poll, 400);
  } else if (was) {
    S.tools = {};
    await refreshAll();
    const msg = st.cancelled ? t('scan.cancelled') :
      t('scan.done', { files: nFiles(st.files), time: fmtDur(st.elapsedMs) });
    toast(msg, st.cancelled ? '' : 'ok');
  }
}

function renderProgress() {
  const st = S.st;
  const box = $('#progressBox');
  $('#scanBtn').hidden = S.scanning;
  $('#stopBtn').hidden = !S.scanning;
  if (!st || !st.hasScan) return;
  if (S.scanning) {
    box.hidden = false;
    $('#progTitle').textContent = t('prog.scanning');
    $('#progLine').textContent = `${nFiles(st.files)} · ${fmtSize(S.metric === 'alloc' ? st.alloc : st.bytes)} · ${fmtDur(st.elapsedMs)}`;
    $('#progPath').textContent = st.currentDir || '';
    setStatus(t('status.scanning', { root: st.root, dirs: nFolders(st.dirs), files: nFiles(st.files) }));
  } else {
    box.hidden = true;
    let s = `${st.root} · ${nFiles(st.files)} · ${nFolders(st.dirs)} · ${t(st.cancelled ? 'status.stoppedAfter' : 'status.scannedIn', { time: fmtDur(st.elapsedMs) })}`;
    if (st.errors) s += ' · ' + tp('n.denied', st.errors);
    if (st.cancelled) s += ' · ' + t('status.partial');
    setStatus(s);
  }
  renderSummary();
}

async function refreshAll() {
  // bieżący folder mógł zniknąć (np. po usunięciu) – cofnij się do istniejącego
  await loadList();
  refreshTab();
}

// ---------------------------------------------------------------- lista
async function loadList(live) {
  const cwd = S.cwd;
  if (!cwd) return;
  let res;
  try {
    res = await api('list', { path: cwd, files: S.showFiles ? 1 : 0 });
  } catch (e) {
    if (live) return;
    // folder zniknął – idź w górę
    if (S.st && S.st.root && lower(cwd) !== lower(S.st.root)) {
      S.cwd = dirName(cwd);
      return loadList();
    }
    toast(e.message, 'err');
    return;
  }
  if (cwd !== S.cwd) return;
  S.list = res;
  computeColors();
  renderCrumbs();
  renderSummary();
  renderList();
  setTitle(`${baseName(cwd)} – MIDE`);
  if (document.activeElement !== $('#pathInput')) $('#pathInput').value = cwd;
  $('#upBtn').disabled = !res.parent;
  $('#backBtn').disabled = !S.back.length;
}

function computeColors() {
  S.colorMap = new Map();
  const kids = [...(S.list?.children || [])].filter(c => val(c) > 0).sort((a, b) => val(b) - val(a));
  kids.slice(0, 8).forEach((c, i) => S.colorMap.set(lower(c.path), i));
}

function listItems() {
  const L = S.list;
  if (!L) return [];
  let arr = L.children.map(c => ({ ...c, kind: 'dir' }));
  if (S.showFiles) arr = arr.concat((L.files || []).map(f => ({ ...f, kind: 'file', files: null })));
  const q = lower(S.filter.trim());
  if (q) arr = arr.filter(i => lower(i.name).includes(q));
  const { k, dir } = S.sort;
  const coll = new Intl.Collator(LANG, { numeric: true, sensitivity: 'base' });
  arr.sort((a, b) => {
    let r;
    if (k === 'name') r = coll.compare(a.name, b.name);
    else if (k === 'files') r = (a.files ?? -1) - (b.files ?? -1);
    else if (k === 'mtime') r = (a.mtime || 0) - (b.mtime || 0);
    else r = val(a) - val(b);
    if (r === 0) r = coll.compare(a.name, b.name) * -dir;
    return r * dir;
  });
  if (!q && S.showFiles && L.restCount > 0) {
    arr.push({ kind: 'rest', name: tp('list.rest', L.restCount), size: L.restSize, alloc: L.restAlloc, path: '' });
  }
  return arr;
}

function renderList() {
  const L = S.list;
  const total = val(L.node) || 1;
  const items = listItems();
  S.rows = items;
  const tb = $('#rows');
  tb.innerHTML = items.map((it, i) => {
    const v = val(it);
    const share = v / total;
    const slot = it.kind === 'dir' ? S.colorMap.get(lower(it.path)) : undefined;
    const dot = slot !== undefined ? `<span class="dot" style="background:var(--s${slot + 1})"></span>` : '<span class="dot"></span>';
    const ic = it.kind === 'dir' ? icon(it.denied ? 'lock' : 'folder', it.denied ? 'ico-lock' : 'ico-dir') : it.kind === 'file' ? icon('file', 'ico-file') : icon('files', 'ico-file');
    const cls = [it.kind, lower(it.path) === lower(S.sel) && it.path ? 'sel' : '', it.denied ? 'denied' : '', it.kind === 'dir' && !it.done ? 'pending' : ''].join(' ');
    const files = it.kind === 'dir' ? fmtNum(it.files) : '';
    const tip = it.kind === 'dir'
      ? `${it.name}\n${sizeTip(it)}\n${nFiles(it.files)}, ${nFolders(it.dirs)}`
      : `${it.name}\n${sizeTip(it)}`;
    return `<tr class="${cls}" data-i="${i}">
      <td class="c-name" title="${esc(tip)}"><div class="nmw">${dot}${ic}<span class="nm">${esc(it.name)}</span></div></td>
      <td class="c-bar"><div class="bar"><div class="track"><div class="fill" style="width:${Math.min(100, share * 100).toFixed(2)}%"></div></div><span class="pct">${fmtPct(share)}</span></div></td>
      <td class="c-size num">${fmtSize(v)}</td>
      <td class="c-files num">${files}</td>
      <td class="c-date" title="${esc(fmtDate(it.mtime))}">${it.mtime ? ago(it.mtime) : ''}</td>
      <td class="c-act">${it.kind !== 'rest' ? `<button class="icon-btn row-more" title="${esc(t('row.actions'))}">${icon('more')}</button>` : ''}</td>
    </tr>`;
  }).join('');

  const empty = $('#emptyList');
  if (!items.length) {
    empty.hidden = false;
    empty.textContent = S.filter ? t('list.emptyFilter') :
      L.node.denied ? t('list.denied') :
      !L.node.done ? t('list.loading') : t('list.empty');
  } else empty.hidden = true;

  const nd = L.children.length, nfi = (L.files || []).length + (L.restCount || 0);
  $('#listCount').textContent = `${nFolders(nd)}, ${nFiles(L.node.ownCount)}`;
  void nfi;
  $$('#list thead th').forEach(th => {
    const on = th.dataset.k && th.dataset.k === S.sort.k && (th.dataset.k !== 'v' || th.classList.contains('c-size'));
    th.classList.toggle('sorted', !!on);
    th.classList.toggle('asc', !!on && S.sort.dir === 1);
  });
}

function rowItem(tr) { return tr ? S.rows[+tr.dataset.i] : null; }

function select(path, scroll) {
  S.sel = path;
  $$('#rows tr').forEach(tr => {
    const it = rowItem(tr);
    tr.classList.toggle('sel', !!it && !!it.path && lower(it.path) === lower(path));
  });
  if (scroll) {
    const tr = $('#rows tr.sel');
    if (tr) tr.scrollIntoView({ block: 'nearest' });
  }
}

function openItem(it) {
  if (!it || it.kind === 'rest') return;
  if (it.kind === 'dir') go(it.path);
  else reveal(it.path, true);
}

async function go(path, opts = {}) {
  if (!path) return;
  if (lower(path) !== lower(S.cwd)) {
    if (opts.push !== false && S.cwd) S.back.push(S.cwd);
    S.cwd = path;
    S.filter = '';
    $('#filter').value = '';
  }
  S.sel = opts.select || null;
  await loadList();
  if (opts.select) select(opts.select, true);
  refreshTab(true);
}
function goUp() {
  if (S.list && S.list.parent) go(S.list.parent, { select: S.cwd });
}
function goBack() {
  if (!S.back.length) return;
  const p = S.back.pop();
  go(p, { push: false });
}

// ---------------------------------------------------------------- okruszki / podsumowanie
function segments(p) {
  const out = [];
  let rest;
  if (p.startsWith('\\\\')) {
    const m = p.slice(2).split('\\');
    const pre = '\\\\' + m[0] + '\\' + (m[1] || '');
    out.push({ name: pre, path: pre });
    rest = m.slice(2);
  } else {
    const m = p.split('\\').filter(Boolean);
    out.push({ name: m[0], path: m[0] + '\\' });
    rest = m.slice(1);
  }
  let acc = out[0].path;
  for (const r of rest) {
    if (!r) continue;
    acc = acc.endsWith('\\') ? acc + r : acc + '\\' + r;
    out.push({ name: r, path: acc });
  }
  return out;
}
function renderCrumbs() {
  const root = S.st?.root || S.cwd;
  const segs = segments(S.cwd);
  const nav = $('#crumbs');
  nav.innerHTML = segs.map((s, i) => {
    const inside = isUnder(s.path, root);
    const cur = i === segs.length - 1;
    const title = inside ? t('crumb.go', { path: s.path }) : t('crumb.out', { path: s.path });
    return (i ? icon('chev', 'sep') : '') +
      `<button class="crumb ${inside ? '' : 'out'} ${cur ? 'cur' : ''}" data-p="${esc(s.path)}" data-in="${inside ? 1 : 0}" title="${esc(title)}">${esc(s.name)}</button>`;
  }).join('');
  // przewiń do końca, gdy ścieżka długa
  nav.scrollLeft = nav.scrollWidth;
}
function renderSummary() {
  const L = S.list, st = S.st;
  if (!L || !st) return;
  const n = L.node;
  const v = val(n);
  $('#sumLabel').textContent = lower(S.cwd) === lower(st.root) ? t('sum.wholeScan') : t('sum.thisFolder');
  $('#sumSize').textContent = fmtSize(v);
  $('#sumSub').textContent = `${nFiles(n.files)} · ${nFolders(n.dirs)}`;
  const rootV = S.metric === 'alloc' ? st.alloc : st.bytes;
  $('#sumShare').textContent = fmtPct(rootV ? v / rootV : 0);
  $('#sumShareSub').textContent = t('sum.shareSub', { total: fmtSize(rootV), name: baseName(st.root) });
  const vol = (st.volume || '').replace(/\\$/, '');
  $('#diskLabel').textContent = t('drive.name', { d: vol });
  if (st.volTotal) {
    const used = st.volTotal - st.volFree;
    $('#diskBar .used').style.width = (used / st.volTotal * 100).toFixed(2) + '%';
    $('#diskBar .this').style.width = Math.min(100, v / st.volTotal * 100).toFixed(2) + '%';
    $('#diskSub').innerHTML = t('disk.sub', { pct: `<b>${fmtPct(v / st.volTotal)}</b>`, used: fmtSize(used), total: fmtSize(st.volTotal), free: `<b>${fmtSize(st.volFree)}</b>` });
    $('#diskBar').title = t('disk.tip', { size: fmtSize(v), free: fmtSize(st.volFree) });
  }
}

// ---------------------------------------------------------------- zakładki
function setTab(t, silent) {
  if (!$('#tab-' + t)) t = 'map';
  S.tab = t;
  ls('tab', t);
  $$('.tabs button').forEach(b => b.classList.toggle('on', b.dataset.tab === t));
  $$('.tab-body').forEach(b => (b.hidden = b.id !== 'tab-' + t));
  if (!silent) refreshTab();
}
async function refreshTab(navigated) {
  if (!S.cwd || $('#scanView').hidden) return;
  switch (S.tab) {
    case 'map': return loadTree();
    case 'biggest': return toolLoad('biggest', navigated);
    case 'files': return toolLoad('files', navigated);
    case 'cleanup': return toolLoad('cleanup', navigated);
    case 'types': return loadTypes();
  }
}
// Wyniki narzędzi są liczone dla wybranego folderu ("zakres") i nie znikają przy nawigacji.
async function toolLoad(kind, navigated, forceScope) {
  const cur = S.tools[kind];
  let scope = forceScope || (cur && cur.scope) || S.cwd;
  if (navigated && cur && !forceScope) { renderScope(kind); return; }
  if (S.st && !isUnder(scope, S.st.root)) scope = S.cwd;
  const box = $({ biggest: '#bgList', files: '#fList', cleanup: '#cList' }[kind]);
  if (!cur) box.innerHTML = '<div class="empty"><span class="spinner"></span></div>';
  try {
    let data;
    if (kind === 'biggest') data = await api('biggest', { path: scope, depth: $('#bgDepth').value, older: $('#bgOlder').value, limit: 150, metric: S.metric });
    if (kind === 'files') data = await api('topfiles', { path: scope, limit: 300 });
    if (kind === 'cleanup') data = await api('cleanup', { path: scope });
    S.tools[kind] = { scope, data };
  } catch (e) {
    box.innerHTML = `<div class="empty">${esc(e.message)}</div>`;
    return;
  }
  renderTool(kind);
}
function renderScope(kind) {
  const tl = S.tools[kind];
  const el = $({ biggest: '#bgScope', files: '#fScope', cleanup: '#cScope' }[kind]);
  if (!tl) { el.innerHTML = ''; return; }
  const differs = lower(tl.scope) !== lower(S.cwd);
  el.innerHTML = t('scope.in', { path: `<b title="${esc(tl.scope)}">${esc(tl.scope)}</b>` }) +
    (S.scanning ? ` <span class="tag">${esc(t('scope.partial'))}</span>` : '') +
    (differs ? `<button class="btn subtle" data-scope="cwd">${esc(t('scope.searchIn', { name: baseName(S.cwd) }))}</button>` : '') +
    `<button class="btn subtle" data-scope="refresh" title="${esc(t('common.refresh'))}">${icon('refresh')}</button>`;
  $$('[data-scope]', el).forEach(b => b.addEventListener('click', () =>
    toolLoad(kind, false, b.dataset.scope === 'cwd' ? S.cwd : tl.scope)));
}
function resRow(it, i, opts) {
  const rel = relPath(it.path, opts.scope);
  const slash = rel.lastIndexOf('\\');
  const pre = slash >= 0 ? rel.slice(0, slash + 1) : '';
  const last = slash >= 0 ? rel.slice(slash + 1) : rel;
  const isDir = opts.kind !== 'file';
  const v = val(it);
  const share = opts.total ? v / opts.total : 0;
  const sub = [opts.total ? fmtPct(share) : '', it.mtime ? ago(it.mtime) : ''].filter(Boolean).join(' · ');
  return `<div class="res" data-i="${i}" title="${esc(it.path)}\n${esc(sizeTip(it))}${isDir && it.files != null ? '\n' + nFiles(it.files) : ''}">
    <div class="rp">${icon(isDir ? 'folder' : 'file', isDir ? 'ico-dir' : 'ico-file')}
      ${it.category ? `<span class="tag">${esc(it.category)}</span>` : ''}
      <span class="path"><bdi dir="ltr"><span class="pre">${esc(pre)}</span><b>${esc(last || it.path)}</b></bdi></span></div>
    <div class="rs">${fmtSize(v)}<small>${esc(sub)}</small></div>
    <div class="ra">
      ${isDir ? `<button class="icon-btn" data-a="open" title="${esc(t('res.open'))}">${icon('open')}</button>` : ''}
      <button class="icon-btn" data-a="explorer" title="${esc(t('menu.explorer'))}">${icon('external')}</button>
      <button class="icon-btn" data-a="trash" title="${esc(t('res.trash'))}">${icon('trash')}</button>
    </div>
    <div class="rbar ${opts.total ? '' : 'none'}"><i style="width:${Math.min(100, share * 100).toFixed(2)}%"></i></div>
  </div>`;
}
function bindResults(box, items, kind) {
  box.onclick = e => {
    const row = e.target.closest('.res');
    if (!row) return;
    const it = items[+row.dataset.i];
    $$('.res', box).forEach(r => r.classList.toggle('sel', r === row));
    const a = e.target.closest('[data-a]')?.dataset.a;
    const asItem = { ...it, kind: kind === 'file' ? 'file' : 'dir', name: baseName(it.path) };
    if (a === 'open') return go(it.path);
    if (a === 'explorer') return reveal(it.path, true);
    if (a === 'trash') return trash(asItem);
    // zwykłe kliknięcie: pokaż element na liście (w folderze nadrzędnym)
    go(dirName(it.path), { select: it.path });
  };
  box.ondblclick = e => {
    const row = e.target.closest('.res');
    if (!row || e.target.closest('[data-a]')) return;
    const it = items[+row.dataset.i];
    if (kind === 'file') reveal(it.path, true); else go(it.path);
  };
  box.oncontextmenu = e => {
    const row = e.target.closest('.res');
    if (!row) return;
    e.preventDefault();
    const it = items[+row.dataset.i];
    itemMenu({ ...it, kind: kind === 'file' ? 'file' : 'dir', name: baseName(it.path) }, e.clientX, e.clientY);
  };
}
function renderTool(kind) {
  const tl = S.tools[kind];
  if (!tl) return;
  renderScope(kind);
  const scopeNode = tl.scope;
  if (kind === 'biggest') {
    const items = tl.data.items || [];
    const totalV = S.metric === 'alloc' ? tl.data.totalAlloc : tl.data.totalSize;
    const box = $('#bgList');
    box.innerHTML = items.length ? items.map((it, i) => resRow(it, i, { scope: scopeNode, kind: 'dir', total: totalV })).join('') :
      `<div class="empty">${esc(t($('#bgOlder').value !== '0' ? 'biggest.noneOlder' : 'biggest.none'))}</div>`;
    bindResults(box, items, 'dir');
  }
  if (kind === 'files') {
    const items = [...(tl.data.items || [])].sort((a, b) => val(b) - val(a));
    const box = $('#fList');
    const total = S.metric === 'alloc' ? tl.data.totalAlloc : tl.data.totalSize;
    box.innerHTML = items.length ? items.map((it, i) => resRow(it, i, { scope: scopeNode, kind: 'file', total })).join('') :
      `<div class="empty">${esc(t('files.none'))}</div>`;
    bindResults(box, items, 'file');
  }
  if (kind === 'cleanup') {
    const all = tl.data.items || [];
    const cats = Object.entries(tl.data.categories || {}).sort((a, b) => b[1] - a[1]);
    const sum = cats.reduce((s, c) => s + c[1], 0);
    if (S.cleanupCat && !cats.some(c => c[0] === S.cleanupCat)) S.cleanupCat = null;
    $('#cCats').innerHTML = cats.length ? `<button class="chip ${!S.cleanupCat ? 'on' : ''}" data-c="">${esc(t('cleanup.all'))}<b>${fmtSize(sum)}</b></button>` +
      cats.map(([c, v]) => `<button class="chip ${S.cleanupCat === c ? 'on' : ''}" data-c="${esc(c)}">${esc(c)}<b>${fmtSize(v)}</b></button>`).join('') : '';
    $$('#cCats .chip').forEach(ch => ch.addEventListener('click', () => { S.cleanupCat = ch.dataset.c || null; renderTool('cleanup'); }));
    const items = S.cleanupCat ? all.filter(i => i.category === S.cleanupCat) : all;
    const box = $('#cList');
    box.innerHTML = items.length ? items.map((it, i) => resRow(it, i, { scope: scopeNode, kind: 'dir', total: 0 })).join('') :
      `<div class="empty">${esc(t('cleanup.none'))}</div>`;
    bindResults(box, items, 'dir');
  }
}
function findTotal(path) {
  if (S.list && lower(S.list.node.path) === lower(path)) return val(S.list.node);
  if (S.st && lower(S.st.root) === lower(path)) return S.metric === 'alloc' ? S.st.alloc : S.st.bytes;
  return 0;
}

async function loadTypes() {
  const box = $('#tList');
  let data;
  try { data = await api('exts'); } catch (e) { box.innerHTML = `<div class="empty">${esc(e.message)}</div>`; return; }
  const items = (data.items || []).map(x => ({ ...x, v: val(x) })).sort((a, b) => b.v - a.v).slice(0, 40);
  const total = (data.items || []).reduce((s, x) => s + val(x), 0) || 1;
  const max = items.length ? items[0].v : 1;
  $('#typesDesc').innerHTML = t('types.descFor', { root: `<b>${esc(data.root)}</b>` }) + (S.scanning ? ' ' + esc(t('types.inProgress')) : '');
  box.innerHTML = `<div class="types">` + items.map(x => `<div class="row" title="${esc(t('types.rowTip', { ext: x.ext, size: fmtSize(x.v), pct: fmtPct(x.v / total), files: nFiles(x.count) }))}">
      <span class="ext">${esc(x.ext)}</span>
      <div><div class="tb" style="width:${(x.v / max * 100).toFixed(2)}%"></div></div>
      <span class="tv">${fmtSize(x.v)}</span>
      <span class="tc">${fmtPct(x.v / total)} · ${fmtNum(x.count)}</span>
    </div>`).join('') + `</div>`;
}

// ---------------------------------------------------------------- mapa (treemap)
const TM = { rects: [], hover: null, base: null, W: 0, H: 0 };

async function loadTree() {
  const cwd = S.cwd;
  try {
    const t = await api('tree', { path: cwd, metric: S.metric });
    if (cwd !== S.cwd) return;
    S.tree = t;
  } catch { return; }
  drawTreemap();
}

function cssVar(n) { return getComputedStyle(document.documentElement).getPropertyValue(n).trim(); }
function palette() {
  const dark = isDark();
  return {
    dark,
    surface: cssVar('--surface'), text: cssVar('--text'), text2: cssVar('--text-2'),
    s: [1, 2, 3, 4, 5, 6, 7, 8].map(i => cssVar('--s' + i)),
    other: cssVar('--s-other'), files: cssVar('--s-files'),
    // tekst na wypełnieniu: biały, poza żółtym (jasny motyw) i jasnoszarymi polami
    ink: (slot, kind) => {
      if (kind === 'files' || kind === 'rest' || slot === undefined) return dark ? '#efefef' : '#191919';
      if (slot === 3 && !dark) return '#0b0b0b';
      return '#ffffff';
    },
  };
}

function squarify(items, x, y, w, h) {
  const out = [];
  const total = items.reduce((s, i) => s + i.v, 0);
  if (total <= 0 || w <= 0 || h <= 0) return out;
  const areas = items.map(i => (i.v * w * h) / total);
  const worst = (row, side) => {
    const s = row.reduce((a, b) => a + b, 0);
    const mx = Math.max(...row), mn = Math.min(...row);
    return Math.max((side * side * mx) / (s * s), (s * s) / (side * side * mn));
  };
  let i = 0;
  while (i < items.length) {
    const side = Math.min(w, h);
    let row = [areas[i]], j = i + 1, wr = worst(row, side);
    while (j < items.length) {
      const nr = row.concat(areas[j]);
      const nw = worst(nr, side);
      if (nw > wr) break;
      row = nr; wr = nw; j++;
    }
    const rs = row.reduce((a, b) => a + b, 0);
    if (w >= h) {
      const cw = rs / h;
      let cy = y;
      row.forEach((a, k) => { const ch = a / cw; out.push({ item: items[i + k], x, y: cy, w: cw, h: ch }); cy += ch; });
      x += cw; w -= cw;
    } else {
      const rh = rs / w;
      let cx = x;
      row.forEach((a, k) => { const cw = a / rh; out.push({ item: items[i + k], x: cx, y, w: cw, h: rh }); cx += cw; });
      y += rh; h -= rh;
    }
    i = j;
  }
  return out;
}

function fitText(ctx, s, maxW) {
  if (ctx.measureText(s).width <= maxW) return s;
  let lo = 0, hi = s.length;
  while (lo < hi) {
    const m = (lo + hi + 1) >> 1;
    if (ctx.measureText(s.slice(0, m) + '…').width <= maxW) lo = m; else hi = m - 1;
  }
  return lo > 0 ? s.slice(0, lo) + '…' : '';
}

function drawTreemap() {
  const wrap = $('#tmWrap'), cv = $('#treemap');
  const W = wrap.clientWidth, H = wrap.clientHeight;
  if (!W || !H) return;
  const dpr = window.devicePixelRatio || 1;
  cv.width = Math.round(W * dpr);
  cv.height = Math.round(H * dpr);
  TM.W = W; TM.H = H;
  const base = TM.base || (TM.base = document.createElement('canvas'));
  base.width = cv.width; base.height = cv.height;
  const ctx = base.getContext('2d');
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  const C = palette();
  ctx.fillStyle = C.surface;
  ctx.fillRect(0, 0, W, H);
  TM.rects = [];
  TM.hover = null;
  const tree = S.tree;
  const legend = $('#tmLegend');
  if (!tree) { blit(); legend.innerHTML = ''; return; }

  const level = (node) => {
    let items = (node.children || []).map(c => ({ kind: 'dir', node: c, v: val(c) }));
    if (ownVal(node) > 0) items.push({ kind: 'files', node, v: ownVal(node) });
    if (restVal(node) > 0) items.push({ kind: 'rest', node, v: restVal(node) });
    return items.filter(i => i.v > 0).sort((a, b) => b.v - a.v);
  };
  const items = level(tree);
  if (!items.length) {
    ctx.fillStyle = C.text2;
    ctx.font = '13px "Segoe UI Variable Text", "Segoe UI", sans-serif';
    ctx.textAlign = 'center';
    ctx.fillText(S.list && !S.list.node.done ? t('list.loading') : t('map.empty'), W / 2, H / 2);
    ctx.textAlign = 'left';
    blit(); legend.innerHTML = '';
    return;
  }
  const font = (sz, wgt = 400) => `${wgt} ${sz}px "Segoe UI Variable Text", "Segoe UI", sans-serif`;
  const HEAD = 20;
  const colorOf = (it) => {
    if (it.kind === 'files') return C.files;
    if (it.kind === 'rest') return C.other;
    const slot = S.colorMap.get(lower(it.node.path));
    return slot === undefined ? C.other : C.s[slot];
  };
  const slotOf = it => (it.kind === 'dir' ? S.colorMap.get(lower(it.node.path)) : undefined);
  const label = (it) => it.kind === 'files' ? t('map.filesLabel', { n: fmtNum(it.node.ownCount) }) : it.kind === 'rest' ? t('map.restLabel', { n: fmtNum(it.node.restCount) }) : it.node.name;

  const drawLabel = (it, x, y, w, h, ink, withSize) => {
    if (w < 34 || h < 15) return;
    ctx.fillStyle = ink;
    ctx.font = font(12, 600);
    const name = fitText(ctx, label(it), w - 10);
    if (!name) return;
    ctx.fillText(name, x + 5, y + 14);
    if (withSize && h >= 32) {
      ctx.font = font(11.5);
      ctx.globalAlpha = 0.85;
      ctx.fillText(fitText(ctx, fmtSize(it.v), w - 10), x + 5, y + 29);
      ctx.globalAlpha = 1;
    }
  };

  for (const r of squarify(items, 0, 0, W, H)) {
    const it = r.item;
    const x = r.x + 1, y = r.y + 1, w = r.w - 2, h = r.h - 2;
    if (w < 1 || h < 1) continue;
    const col = colorOf(it), slot = slotOf(it);
    const sub = it.kind === 'dir' ? level(it.node) : [];
    if (it.kind === 'dir' && sub.length && w > 70 && h > 50) {
      // ramka z nagłówkiem + zawartość (drugi poziom)
      ctx.fillStyle = col;
      ctx.globalAlpha = C.dark ? 0.30 : 0.20;
      ctx.fillRect(x, y, w, h);
      ctx.globalAlpha = 1;
      ctx.fillStyle = C.text;
      ctx.font = font(12, 600);
      const sizeTxt = fmtSize(it.v);
      ctx.font = font(11.5);
      const sw = ctx.measureText(sizeTxt).width;
      ctx.font = font(12, 600);
      const nm = fitText(ctx, it.node.name, w - sw - 18);
      ctx.fillText(nm, x + 6, y + 14);
      ctx.font = font(11.5);
      ctx.fillStyle = C.text2;
      if (nm) ctx.fillText(sizeTxt, x + w - sw - 6, y + 14);
      TM.rects.push({ x, y, w, h, it, depth: 1 });
      const ix = x + 2, iy = y + HEAD, iw = w - 4, ih = h - HEAD - 2;
      for (const s of squarify(sub, ix, iy, iw, ih)) {
        const sx = s.x + 0.5, sy = s.y + 0.5, sw2 = s.w - 1, sh = s.h - 1;
        if (sw2 < 0.5 || sh < 0.5) continue;
        ctx.fillStyle = col;
        ctx.globalAlpha = s.item.kind === 'dir' ? 1 : 0.55;
        ctx.fillRect(sx, sy, sw2, sh);
        ctx.globalAlpha = 1;
        const ink = s.item.kind === 'dir' ? C.ink(slot, 'dir') : C.ink(undefined, 'files');
        drawLabel(s.item, sx, sy, sw2, sh, ink, true);
        TM.rects.push({ x: sx, y: sy, w: sw2, h: sh, it: s.item, depth: 2, parent: it });
      }
    } else {
      ctx.fillStyle = col;
      ctx.fillRect(x, y, w, h);
      drawLabel(it, x, y, w, h, C.ink(slot, it.kind), true);
      TM.rects.push({ x, y, w, h, it, depth: 1 });
    }
  }
  blit();

  // legenda – kolory to 8 największych podfolderów
  const leg = items.filter(i => i.kind === 'dir' && slotOf(i) !== undefined).slice(0, 8);
  const hasOther = items.some(i => (i.kind === 'dir' && slotOf(i) === undefined) || i.kind === 'rest');
  legend.innerHTML = leg.map(i => `<span title="${esc(i.node.path)}"><i class="sw" style="background:var(--s${slotOf(i) + 1})"></i><em>${esc(i.node.name)}</em></span>`).join('') +
    (hasOther ? `<span><i class="sw" style="background:var(--s-other)"></i>${esc(t('map.legendOther'))}</span>` : '') +
    (items.some(i => i.kind === 'files') ? `<span><i class="sw" style="background:var(--s-files)"></i>${esc(t('map.legendFiles'))}</span>` : '');
}

function blit(hover) {
  const cv = $('#treemap');
  const ctx = cv.getContext('2d');
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  ctx.clearRect(0, 0, cv.width, cv.height);
  if (TM.base) ctx.drawImage(TM.base, 0, 0);
  if (hover) {
    const dpr = window.devicePixelRatio || 1;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.strokeStyle = palette().text;
    ctx.lineWidth = 2;
    ctx.strokeRect(hover.x + 1, hover.y + 1, Math.max(0, hover.w - 2), Math.max(0, hover.h - 2));
  }
}

function tmHit(e) {
  const r = $('#treemap').getBoundingClientRect();
  const x = e.clientX - r.left, y = e.clientY - r.top;
  for (let i = TM.rects.length - 1; i >= 0; i--) {
    const q = TM.rects[i];
    if (x >= q.x && x <= q.x + q.w && y >= q.y && y <= q.y + q.h) return { q, x, y };
  }
  return null;
}
function tmTarget(q) {
  // folder, do którego prowadzi kliknięcie w kafelek
  const it = q.it;
  if (it.kind === 'dir') return it.node;
  if (q.depth === 2) return q.parent.node; // pliki/pozostałe w podfolderze
  return null;
}
function tmMove(e) {
  const h = tmHit(e);
  const tip = $('#tmTip');
  if (!h) { tip.hidden = true; if (TM.hover) { TM.hover = null; blit(); } return; }
  if (TM.hover !== h.q) { TM.hover = h.q; blit(h.q); }
  const it = h.q.it;
  const total = val(S.tree) || 1;
  const pathTxt = it.kind === 'dir' ? it.node.path : it.node.path + ' ' + t(it.kind === 'files' ? 'tip.pathFiles' : 'tip.pathRest');
  const name = it.kind === 'files' ? t('tip.filesIn', { name: it.node.name }) : it.kind === 'rest' ? t('tip.restIn', { name: it.node.name }) : it.node.name;
  const sub = it.kind === 'files' ? nFiles(it.node.ownCount) : it.kind === 'rest' ? nFolders(it.node.restCount) : '';
  tip.innerHTML = `<div class="t-name">${icon(it.kind === 'dir' ? 'folder' : 'files', it.kind === 'dir' ? 'ico-dir' : 'ico-file')}${esc(name)}</div>
    <div class="t-size">${fmtSize(it.v)}</div>
    <div class="t-sub">${esc(t('tip.ofCurrent', { pct: fmtPct(it.v / total) }))}${sub ? ' · ' + sub : ''}</div>
    <div class="t-path">${esc(pathTxt)}</div>`;
  tip.hidden = false;
  const tw = tip.offsetWidth, th = tip.offsetHeight;
  let lx = h.x + 14, ly = h.y + 14;
  if (lx + tw > TM.W) lx = Math.max(0, h.x - tw - 10);
  if (ly + th > TM.H) ly = Math.max(0, h.y - th - 10);
  tip.style.left = lx + 'px';
  tip.style.top = ly + 'px';
}

// ---------------------------------------------------------------- akcje
function reveal(path, sel) {
  api('reveal', null, { path, select: !!sel }).catch(e => toast(e.message, 'err'));
}
async function copyPath(path) {
  try {
    await navigator.clipboard.writeText(path);
    toast(t('toast.copied'), 'ok');
  } catch {
    const ta = document.createElement('textarea');
    ta.value = path; document.body.appendChild(ta); ta.select();
    document.execCommand('copy'); ta.remove();
    toast(t('toast.copied'), 'ok');
  }
}
async function rescan(path) {
  if (S.scanning) return toast(t('err.waitScan'), 'err');
  setStatus(t('status.rescanning', { path }));
  try {
    await api('rescan', null, { path });
  } catch (e) { return toast(e.message, 'err'); }
  const st = await api('state');
  S.st = st;
  if (!st.finished) { S.scanning = true; renderProgress(); ensurePolling(); }
  S.tools = {};
  await refreshAll();
  renderProgress();
  toast(t('toast.refreshed', { name: baseName(path) }), 'ok');
}
async function trash(it) {
  if (!it || !it.path) return;
  if (S.scanning) return toast(t('err.waitScan'), 'err');
  if (S.st && lower(it.path) === lower(S.st.root)) return toast(t('err.rootDelete'), 'err');
  const v = val(it);
  const what = it.kind === 'dir'
    ? t(it.files != null ? 'trash.dirInfoFiles' : 'trash.dirInfo', { size: `<b>${fmtSize(v)}</b>`, files: it.files != null ? nFiles(it.files) : '' })
    : t('trash.fileInfo', { size: `<b>${fmtSize(v)}</b>` });
  const ok = await confirmModal({
    title: t(it.kind === 'dir' ? 'trash.titleDir' : 'trash.titleFile'),
    html: `<div class="pathbig">${esc(it.path)}</div><div>${what}</div>
      <div class="muted small">${esc(t('trash.note'))}</div>`,
    ok: t('res.trash'), danger: true,
  });
  if (!ok) return;
  setStatus(t('status.trashing', { path: it.path }));
  try {
    await api('trash', null, { path: it.path, isDir: it.kind === 'dir' });
    toast(t('toast.trashed', { name: it.name || baseName(it.path), size: fmtSize(v) }), 'ok');
  } catch (e) {
    toast(e.message, 'err');
  }
  S.tools = {};
  if (lower(S.sel) === lower(it.path)) S.sel = null;
  await refreshAll();
  renderProgress();
}

async function culprit() {
  if (!S.cwd) return;
  let r;
  try { r = await api('hotpath', { path: S.cwd, metric: S.metric }); } catch (e) { return toast(e.message, 'err'); }
  const chain = r.chain || [];
  if (chain.length < 2) {
    toast(t('culprit.none'));
    setTab('biggest');
    return;
  }
  S.culprit = chain;
  showCulprit();
  const last = chain[chain.length - 1];
  await go(last.path);
}
function showCulprit() {
  const chain = S.culprit;
  const bar = $('#culpritBar');
  const last = chain[chain.length - 1];
  bar.innerHTML = `<span class="lbl">${icon('target')}${esc(t('culprit.label'))}</span>` +
    chain.map((c, i) => (i ? icon('chev', 'sep') : '') +
      `<button class="step ${i === chain.length - 1 ? 'last' : ''}" data-p="${esc(c.path)}" title="${esc(c.path)}\n${fmtSize(val(c))}">
        <b>${esc(i === 0 ? c.path : c.name)}</b>${i ? `<span class="pct">${fmtPct(c.share)}</span>` : ''}</button>`).join('') +
    `<span class="muted small" style="margin-left:8px">${esc(t('culprit.summary', { size: fmtSize(val(last)), pct: fmtPct(val(last) / (val(chain[0]) || 1)), name: chain[0].name }))}</span>
     <button class="icon-btn close" title="${esc(t('common.close'))}">${icon('x')}</button>`;
  bar.hidden = false;
  $$('.step', bar).forEach(b => b.addEventListener('click', () => go(b.dataset.p)));
  $('.close', bar).addEventListener('click', hideCulprit);
}
function hideCulprit() { S.culprit = null; $('#culpritBar').hidden = true; }

// ---------------------------------------------------------------- menu kontekstowe
function openMenu(x, y, entries) {
  const m = $('#ctxMenu');
  m.innerHTML = entries.map((e, i) => e === '-' ? '<hr>' :
    `<button data-i="${i}" class="${e.danger ? 'danger' : ''}" role="menuitem">${icon(e.icon)}<span>${esc(e.label)}</span>${e.kbd ? `<span class="kbd">${e.kbd}</span>` : ''}</button>`).join('');
  m.hidden = false;
  const r = m.getBoundingClientRect();
  m.style.left = Math.min(x, innerWidth - r.width - 6) + 'px';
  m.style.top = Math.min(y, innerHeight - r.height - 6) + 'px';
  m.onclick = ev => {
    const b = ev.target.closest('button');
    if (!b) return;
    closeMenu();
    entries[+b.dataset.i].action();
  };
  const first = $('button', m);
  if (first) first.focus();
}
function closeMenu() { $('#ctxMenu').hidden = true; }
function itemMenu(it, x, y) {
  if (!it || it.kind === 'rest') return;
  const e = [];
  if (it.kind === 'dir') {
    e.push({ icon: 'open', label: t('menu.open'), kbd: 'Enter', action: () => go(it.path) });
    e.push({ icon: 'target', label: t('menu.culprit'), action: async () => { await go(it.path); culprit(); } });
    e.push({ icon: 'external', label: t('menu.explorer'), action: () => reveal(it.path, false) });
  } else {
    e.push({ icon: 'external', label: t('menu.explorer'), kbd: 'Enter', action: () => reveal(it.path, true) });
    e.push({ icon: 'file', label: t('menu.openFile'), action: () => api('open', null, { path: it.path }).catch(er => toast(er.message, 'err')) });
  }
  e.push({ icon: 'copy', label: t('menu.copyPath'), kbd: 'Ctrl+C', action: () => copyPath(it.path) });
  if (it.kind === 'dir') e.push({ icon: 'refresh', label: t('menu.rescan'), action: () => rescan(it.path) });
  e.push('-');
  e.push({ icon: 'trash', label: t('menu.trash'), kbd: 'Del', danger: true, action: () => trash(it) });
  openMenu(x, y, e);
}

// ---------------------------------------------------------------- modale i powiadomienia
let modalResolve = null;
function openModal(html) {
  $('#modal').innerHTML = html;
  $('#modalBack').hidden = false;
}
function closeModal(v) {
  $('#modalBack').hidden = true;
  if (modalResolve) { const r = modalResolve; modalResolve = null; r(v); }
}
function confirmModal({ title, html, ok, danger }) {
  openModal(`<h3>${esc(title)}</h3><div class="body">${html}</div>
    <div class="foot"><button class="btn" data-v="0">${esc(t('common.cancel'))}</button><button class="btn ${danger ? 'danger' : 'primary'}" data-v="1">${esc(ok)}</button></div>`);
  $$('#modal [data-v]').forEach(b => b.addEventListener('click', () => closeModal(b.dataset.v === '1')));
  setTimeout(() => $('#modal [data-v="1"]').focus(), 0);
  return new Promise(res => (modalResolve = res));
}
function toast(msg, kind = '') {
  const t = document.createElement('div');
  t.className = 'toast ' + kind;
  t.textContent = msg;
  $('#toasts').appendChild(t);
  setTimeout(() => t.remove(), kind === 'err' ? 7000 : 4500);
}

const THEMES = ['system', 'light', 'dark'];
async function openSettings() {
  const langs = I18N.langs || [];
  const sysName = (langs.find(l => l.code === I18N.sys) || { name: 'English' }).name;
  const pref = langs.some(l => l.code === I18N.pref) ? I18N.pref : 'system';
  openModal(`<h3>${esc(t('set.title'))}</h3><div class="body">
    <section class="set-sec"><h4>${esc(t('set.appearance'))}</h4>
      <div class="set-row">
        <div>${esc(t('set.language'))}<small class="muted" style="display:block">${esc(t('set.langNote'))}</small></div>
        <select id="langSel" aria-label="${esc(t('set.language'))}">
          <option value="system">${esc(t('set.langSystem', { name: sysName }))}</option>
          ${langs.map(l => `<option value="${esc(l.code)}" lang="${esc(l.code)}">${esc(l.name)}</option>`).join('')}
        </select>
      </div>
      <div class="set-row">
        <div>${esc(t('set.theme'))}<small class="muted" id="themeNote" style="display:block"></small></div>
        <div class="seg" id="themeSeg" role="group" aria-label="${esc(t('set.theme'))}">${THEMES.map(v => `<button data-t="${v}">${esc(t('theme.' + v))}</button>`).join('')}</div>
      </div>
    </section>
    <section class="set-sec"><h4>${esc(t('set.integration'))}</h4>
      <div class="set-stack" id="intBody"><div><span class="spinner"></span> ${esc(t('common.checking'))}</div></div>
      <div class="set-actions" id="intActions"></div>
    </section></div>
    <div class="foot"><button class="btn" data-close>${esc(t('common.close'))}</button></div>`);
  $('#modal [data-close]').addEventListener('click', () => closeModal());
  const sel = $('#langSel');
  sel.value = pref;
  sel.addEventListener('change', async () => {
    // cały interfejs jest renderowany w wybranym języku – przeładuj stronę (skan trwa dalej w programie)
    sel.disabled = true;
    ls('lang', sel.value);
    await flushPrefs();
    if (S.cwd) sessionStorage.setItem('mide.cwd', S.cwd);
    sessionStorage.setItem('mide.settings', '1');
    location.reload();
  });
  const seg = $('#themeSeg');
  const mark = () => {
    $$('button', seg).forEach(b => b.classList.toggle('on', b.dataset.t === themePref()));
    $('#themeNote').textContent = t(darkMQ.matches ? 'set.themeNoteDark' : 'set.themeNoteLight');
  };
  mark();
  seg.addEventListener('click', e => {
    const b = e.target.closest('button');
    if (!b) return;
    ls('theme', b.dataset.t);
    applyTheme();
    mark();
  });
  let st;
  try { st = await api('integration'); } catch (e) { $('#intBody').textContent = e.message; return; }
  renderIntegration(st);
}
function renderIntegration(st, result) {
  const li = (ok, title, sub) => `<li>${icon(ok ? 'check' : 'x', ok ? 'ok' : 'no')}<div>${title}${sub ? `<small>${sub}</small>` : ''}</div></li>`;
  const signedOK = st.signed && st.certTrusted;
  const signSub = !st.signed
    ? esc(t('int.unsignedSub'))
    : st.selfSigned
      ? esc(t(st.certTrusted ? 'int.selfTrusted' : 'int.selfUntrusted', { pub: st.publisher }))
      : esc(t('int.publisher', { pub: st.publisher }));
  let html = '<ul class="status-list">' +
    li(st.modern, esc(t('int.modern')), esc(t(st.modern ? 'int.modernOn' : 'int.modernOff'))) +
    li(st.modern || st.classic, esc(t('int.classic')),
      esc(t(st.modern ? 'int.classicSame' : st.classic ? 'int.classicReg' : 'int.classicNone')) +
      (st.classicDrive ? ' ' + esc(t('int.classicDrives')) : '')) +
    li(st.installed, esc(t('int.installed')), esc(st.installDir) + (st.version ? ' · ' + esc(t('int.version', { v: st.version })) : '')) +
    li(st.startMenu, esc(t('int.startMenu')), '') +
    li(signedOK, esc(t(st.signed ? 'int.signed' : 'int.unsigned')), signSub) +
    (signedOK ? '' : li(st.devMode, esc(t('int.devMode')),
      esc(t(st.devMode ? 'int.devOn' : st.signed ? 'int.devOffSigned' : 'int.devOff')))) +
    '</ul>';
  if (result) {
    html += `<div class="warnbox">${(result.steps || []).map(s => '✓ ' + esc(s)).join('<br>')}${result.warning ? `<br><b>${esc(t('int.warning'))}</b> ${esc(result.warning)}` : ''}</div>`;
  } else if (st.needsTrust) {
    html += `<div class="warnbox"><b>${esc(t('int.trustTitle'))}</b> ${esc(t(st.devMode ? 'int.trustTextDev' : 'int.trustText', { pub: st.publisher }))}<br>
      ${esc(t(st.devMode ? 'int.trustDevOn' : 'int.trustDevOff'))}</div>`;
  }
  if (st.modern) html += `<div class="muted small">${esc(t('int.reopenExplorer'))}</div>`;
  $('#intBody').innerHTML = html;
  const again = st.modern || st.classic;
  $('#intActions').innerHTML = (st.installed || st.modern || st.classic ? `<button class="btn" data-act="uninstall">${esc(t('int.uninstall'))}</button>` : '') +
    '<span style="flex:1"></span>' +
    (st.needsTrust
      ? `<button class="btn" data-act="install" data-trust="0" title="${esc(t('int.noTrust.title'))}">${esc(t('int.noTrust'))}</button>` +
        `<button class="btn primary" data-act="install" data-trust="1" title="${esc(t('int.trust.title'))}">${esc(t(again ? 'int.trustRepair' : 'int.trustInstall'))}</button>`
      : `<button class="btn primary" data-act="install">${esc(t(again ? 'int.reinstall' : 'int.install'))}</button>`);
  $$('#intActions [data-act]').forEach(b => b.addEventListener('click', async () => {
    const act = b.dataset.act;
    const trust = b.dataset.trust === '1';
    if (act === 'uninstall' && !confirm(t('int.confirmUninstall'))) return;
    const msg = act === 'install'
      ? t(trust ? 'int.busyTrust' : 'int.busyInstall')
      : t(st.selfSigned && st.certTrusted ? 'int.busyUninstallCert' : 'int.busyUninstall');
    $('#intBody').innerHTML = `<div><span class="spinner"></span> ${esc(msg)}</div>`;
    $$('#intActions button').forEach(x => (x.disabled = true));
    let res;
    try { res = await api('integrate', null, { action: act, trust }); } catch (e) { res = { steps: [], warning: e.message }; }
    const st2 = await api('integration');
    renderIntegration(st2, res);
  }));
}

// ---------------------------------------------------------------- zdarzenia
function applyMetric() {
  $$('#metricSeg button').forEach(b => b.classList.toggle('on', b.dataset.m === S.metric));
}
function restoreSplit() {
  const w = parseFloat(ls('listw'));
  if (w > 20 && w < 85) $('#mainSplit').style.setProperty('--listw', w + '%');
}

function bindUI() {
  $('#pathForm').addEventListener('submit', e => { e.preventDefault(); startScan($('#pathInput').value); });
  $('#scanBtn').addEventListener('click', () => startScan($('#pathInput').value || S.cwd));
  $('#stopBtn').addEventListener('click', () => api('stop', null, {}).catch(() => {}));
  const browse = async () => {
    try {
      const r = await api('pick', null, {});
      if (r.path) startScan(r.path);
    } catch (e) { toast(e.message, 'err'); }
  };
  $('#browseBtn').addEventListener('click', browse);
  $('#startBrowse').addEventListener('click', browse);
  $('#homeBtn').addEventListener('click', showStart);
  $('#startResume').addEventListener('click', () => { showScan(); renderProgress(); loadList(); refreshTab(); });
  $('#settingsBtn').addEventListener('click', openSettings);
  $('#backBtn').addEventListener('click', goBack);
  $('#upBtn').addEventListener('click', goUp);
  $('#refreshBtn').addEventListener('click', () => S.cwd && rescan(S.cwd));
  $('#culpritBtn').addEventListener('click', culprit);

  $('#crumbs').addEventListener('click', async e => {
    const b = e.target.closest('.crumb');
    if (!b) return;
    if (b.dataset.in === '1') go(b.dataset.p);
    else if (await confirmModal({ title: t('crumb.confirmTitle'), html: `<div class="pathbig">${esc(b.dataset.p)}</div><div>${esc(t('crumb.confirmText'))}</div>`, ok: t('top.scan') })) startScan(b.dataset.p);
  });

  $$('#metricSeg button').forEach(b => b.addEventListener('click', () => {
    S.metric = b.dataset.m;
    ls('metric', S.metric);
    applyMetric();
    if (!S.list) return;
    computeColors();
    renderList();
    renderSummary();
    renderProgress();
    S.tools.biggest = null;
    refreshTab();
    if (S.culprit) showCulprit();
  }));

  $('#filter').addEventListener('input', e => { S.filter = e.target.value; renderList(); });
  $('#showFiles').checked = S.showFiles;
  $('#showFiles').addEventListener('change', e => { S.showFiles = e.target.checked; ls('showFiles', S.showFiles ? '1' : '0'); loadList(); });

  $$('#list thead th[data-k]').forEach(th => th.addEventListener('click', () => {
    const k = th.dataset.k;
    if (S.sort.k === k) S.sort.dir *= -1;
    else S.sort = { k, dir: k === 'name' ? 1 : -1 };
    renderList();
  }));

  const tb = $('#rows');
  tb.addEventListener('click', e => {
    const tr = e.target.closest('tr');
    const it = rowItem(tr);
    if (!it) return;
    if (it.path) select(it.path);
    if (e.target.closest('.row-more')) {
      const r = e.target.closest('.row-more').getBoundingClientRect();
      itemMenu(it, r.left - 180, r.bottom + 2);
    }
  });
  tb.addEventListener('dblclick', e => {
    if (e.target.closest('.row-more')) return;
    openItem(rowItem(e.target.closest('tr')));
  });
  tb.addEventListener('contextmenu', e => {
    const it = rowItem(e.target.closest('tr'));
    if (!it) return;
    e.preventDefault();
    if (it.path) select(it.path);
    itemMenu(it, e.clientX, e.clientY);
  });

  $$('.tabs button').forEach(b => b.addEventListener('click', () => setTab(b.dataset.tab)));
  $('#bgDepth').addEventListener('change', () => toolLoad('biggest', false));
  $('#bgOlder').addEventListener('change', () => toolLoad('biggest', false));

  const cv = $('#treemap');
  cv.addEventListener('mousemove', tmMove);
  cv.addEventListener('mouseleave', () => { $('#tmTip').hidden = true; TM.hover = null; blit(); });
  cv.addEventListener('click', e => {
    const h = tmHit(e);
    if (!h) return;
    const n = tmTarget(h.q);
    if (n) go(n.path);
  });
  cv.addEventListener('contextmenu', e => {
    e.preventDefault();
    const h = tmHit(e);
    if (!h) return;
    const n = tmTarget(h.q);
    if (n) itemMenu({ ...n, kind: 'dir' }, e.clientX, e.clientY);
  });
  let raf = 0;
  new ResizeObserver(() => { cancelAnimationFrame(raf); raf = requestAnimationFrame(drawTreemap); }).observe($('#tmWrap'));

  // splitter
  const sp = $('#splitter'), main = $('#mainSplit');
  sp.addEventListener('mousedown', e => {
    e.preventDefault();
    sp.classList.add('drag');
    const r = main.getBoundingClientRect();
    const mv = ev => {
      const pct = Math.max(30, Math.min(78, ((ev.clientX - r.left) / r.width) * 100));
      main.style.setProperty('--listw', pct + '%');
      ls('listw', pct.toFixed(1));
    };
    const up = () => { sp.classList.remove('drag'); removeEventListener('mousemove', mv); removeEventListener('mouseup', up); };
    addEventListener('mousemove', mv);
    addEventListener('mouseup', up);
  });

  document.addEventListener('mousedown', e => { if (!e.target.closest('#ctxMenu')) closeMenu(); });
  window.addEventListener('blur', closeMenu);
  $('#modalBack').addEventListener('mousedown', e => { if (e.target.id === 'modalBack') closeModal(false); });
  document.addEventListener('keydown', onKey);
  $('.table-wrap').addEventListener('scroll', closeMenu);

  darkMQ.addEventListener('change', () => { if (themePref() === 'system') applyTheme(); });
  applyTheme(false);
}

function onKey(e) {
  const inInput = e.target.matches('input, select, textarea');
  if (e.key === 'Escape') {
    if (!$('#ctxMenu').hidden) return closeMenu();
    if (!$('#modalBack').hidden) return closeModal(false);
    if (inInput && e.target.id === 'filter') { e.target.value = ''; S.filter = ''; renderList(); e.target.blur(); }
    return;
  }
  if (!$('#modalBack').hidden) {
    if (e.key === 'Enter' && $('#modal [data-v="1"]')) { e.preventDefault(); closeModal(true); }
    return;
  }
  if (!$('#ctxMenu').hidden) {
    const btns = $$('#ctxMenu button');
    const i = btns.indexOf(document.activeElement);
    if (e.key === 'ArrowDown') { e.preventDefault(); btns[(i + 1) % btns.length].focus(); }
    if (e.key === 'ArrowUp') { e.preventDefault(); btns[(i - 1 + btns.length) % btns.length].focus(); }
    return;
  }
  if (e.ctrlKey && e.key.toLowerCase() === 'o') { e.preventDefault(); $('#browseBtn').click(); return; }
  if ($('#scanView').hidden) return;
  if (e.ctrlKey && e.key.toLowerCase() === 'f') { e.preventDefault(); $('#filter').focus(); $('#filter').select(); return; }
  if (e.ctrlKey && e.key.toLowerCase() === 'g') { e.preventDefault(); culprit(); return; }
  if (e.key === 'F5') { e.preventDefault(); if (S.cwd) rescan(S.cwd); return; }
  if (e.altKey && e.key === 'ArrowLeft') { e.preventDefault(); goBack(); return; }
  if (inInput) return;
  if (e.key === 'Backspace') { e.preventDefault(); goUp(); return; }
  const rows = S.rows.filter(r => r.path);
  const idx = rows.findIndex(r => lower(r.path) === lower(S.sel));
  const cur = idx >= 0 ? rows[idx] : null;
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    const n = e.key === 'ArrowDown' ? Math.min(rows.length - 1, idx + 1) : Math.max(0, idx - 1);
    if (rows[n]) select(rows[n].path, true);
  } else if (e.key === 'Home' && rows.length) { e.preventDefault(); select(rows[0].path, true); }
  else if (e.key === 'End' && rows.length) { e.preventDefault(); select(rows[rows.length - 1].path, true); }
  else if (e.key === 'Enter' && cur) { e.preventDefault(); openItem(cur); }
  else if (e.key === 'Delete' && cur) { e.preventDefault(); trash(cur); }
  else if (e.ctrlKey && e.key.toLowerCase() === 'c' && cur && !getSelection().toString()) { copyPath(cur.path); }
  else if ((e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')) && cur) {
    e.preventDefault();
    const tr = $('#rows tr.sel');
    const r = tr ? tr.getBoundingClientRect() : { left: 100, bottom: 100 };
    itemMenu(cur, r.left + 40, r.bottom);
  }
}

init();
