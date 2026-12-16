'use strict';
// Apps: the apps in a list (Blocks 3 apps), and where to add them from (Add): the apps
// on this computer, or Homebrew's.

// Homebrew rows drawn at first, and how many more each time the end is reached.
const FIRST_CASKS = 150, MORE_CASKS = 10;

// The same key as AppRule.Key in Go, to leave out the apps already in the list.
function appKey(c) {
  switch (c.Kind) {
    case 'signingID': return `signing:${c.TeamID || '?'}:${c.BundleID || '?'}`;
    case 'teamID': return `team:${c.TeamID || '?'}`;
    case 'path': return `path:${c.Path || c.Name}`;
    case 'platform': return `platform:${c.BundleID || '?'}`;
    default: return `unsigned:${c.Path || c.BundleID || c.Name}`;
  }
}

const fromBrew = () => S.src === 'brew' && isMac();

function appsColumns(l) {
  return `<div class="cols appcols">${appsInList(l)}${appsToAdd(l)}</div>`;
}

function appsInList(l) {
  const st = S.state;
  const note = esc(st.AppsNote) || t({ running: 'santa.running', waiting: 'santa.waiting' }[st.Santa] || 'apps.inListIntro');
  const more = isMac() ? ` <button class="linkbtn" data-act="santa">${t('btn.readMore')}</button>` : '';
  // What is worth knowing about an app: with Santa, that this one is closed and not stopped.
  const meta = a => {
    const text = st.Santa === 'running' && a.Late ? tx('santa.late') : a.Robust ? '' : a.Detail;
    return text && `<div class="meta" style="color:var(--orange)" title="${esc(a.Detail)}">${esc(text)}</div>`;
  };
  const rows = l.AppItems.map(a => `<div class="row tall">${appIcon(a.Name, a.Icon)}
      <div class="grow">${esc(a.Name)}${meta(a)}</div>
      ${st.Unlocked ? `<button class="iconbtn" data-act="rmapp" data-key="${esc(a.Key)}" title="${t('apps.unblock')}">${I.trash}</button>` : ''}</div>`).join('');
  return `<div class="col"><div class="colhead"><h2>${l.AppItems.length ? t('apps.blocks', { n: l.AppItems.length }) : t('apps.blocksNone')}</h2></div><div class="muted small intro colintro">${note}${more}</div>
    <div class="rows" data-scroll="apps-in:${esc(l.ID)}">${rows || emptyRow(t('apps.noneYet'))}</div></div>`;
}

function appsToAdd(l) {
  const brew = fromBrew();
  const seg = isMac() ? `<div class="srcswitch"><button data-act="src" data-src="local" class="${brew ? '' : 'on'}">${t('apps.local')}</button><button data-act="src" data-src="brew" class="${brew ? 'on' : ''}">${t('apps.brew')}</button></div>` : '';
  return `<div class="col"><div class="colhead"><h2>${t('btn.add')}</h2>${seg}</div>
    <div class="muted small intro colintro">${t(brew ? 'apps.brewIntro' : 'apps.localIntro')}</div>
    <input class="field search" data-search="${brew ? 'brew' : 'apps'}" placeholder="${t(brew ? 'apps.brewSearch' : 'apps.search')}" value="${esc(S.q[brew ? 'brew' : 'apps'] || '')}">
    <div class="rows" id="cands" data-scroll="apps-cands-${brew ? 'brew' : 'local'}">${brew ? brewRows(l) : candidateRows(l)}</div></div>`;
}

// The apps on this computer that are not in the list yet.
function candidateRows(l) {
  if (!S.apps) return emptyRow(t('apps.loading'));
  const taken = new Set((l.AppItems || []).map(a => a.Key));
  const q = (S.q.apps || '').toLowerCase();
  const list = S.apps.map((c, i) => [c, i]).filter(([c]) => !taken.has(appKey(c)) && (!q || c.Name.toLowerCase().includes(q)));
  if (!list.length) return emptyRow(t(S.apps.length ? 'apps.noMore' : 'apps.noneFound'));
  return list.map(([c, i]) => `<div class="row tall">${appIcon(c.Name, c.Path)}
    <div class="grow">${esc(c.Name)}${c.Kind === 'signingID' || c.Kind === 'teamID' ? '' : `<div class="meta">${esc(c.Detail)}</div>`}</div>
    <button class="iconbtn add" data-act="addapp" data-i="${i}" title="${t('btn.block')}">${I.plus}</button></div>`).join('');
}

// Homebrew's apps. Nothing is downloaded until one is added, so only an app that has
// been added before has its icon, and the others a letter. Apps already on the computer
// are left out.
function brewHits(l) {
  const installed = new Set((S.apps || []).map(c => c.Name.toLowerCase() + '.app'));
  const taken = new Set((l.AppItems || []).map(a => a.Cask).filter(Boolean));
  const q = (S.q.brew || '').toLowerCase().trim();
  return S.casks.filter(c => !taken.has(c.t) && !(c.a || []).some(a => installed.has(a.toLowerCase()))
    && (!q || c.n.toLowerCase().includes(q) || c.t.includes(q)));
}

function brewRows(l) {
  if (S.brewError) return emptyRow(esc(S.brewError));
  if (!S.casks) return emptyRow(t('apps.brewLoading'));
  const hits = brewHits(l);
  if (!hits.length) return emptyRow(t((S.q.brew || '').trim() ? 'rows.noMatch' : 'apps.none'));
  return hits.slice(0, S.casksShown).map(brewRow).join('');
}

function brewRow(c) {
  const job = S.adding[c.t];
  const known = S.caskInfo[c.t] || {};
  const size = known.s == null ? `<span class="size" data-size="${esc(c.t)}"></span>` : `<span class="size">${sizeText(known.s)}</span>`;
  return `<div class="row tall" title="${esc(c.d || '')}">${appIcon(c.n, known.b)}
      <div class="grow"><div class="nameline"><span class="name">${esc(c.n)}</span>${size}</div><div class="meta">${esc(c.d || c.t)}</div></div>
      ${job ? `<span class="busy" data-busy="${esc(c.t)}">${esc(job.text)}</span><button class="iconbtn" data-act="cancelcask" data-t="${esc(c.t)}" title="${t('btn.cancel')}" aria-label="${t('btn.cancel')}">${I.close}</button>`
    : `<button class="iconbtn add" data-act="addcask" data-t="${esc(c.t)}" title="${t('btn.block')}">${I.plus}</button>`}</div>`;
}

// A download's size as the language writes it, 577 MB or 1.2 GB. Nothing when unknown.
function sizeText(bytes) {
  if (!bytes) return '';
  const big = bytes >= 999.5e6;
  const n = big ? bytes / 1e9 : Math.max(1, Math.round(bytes / 1e6));
  try {
    return new Intl.NumberFormat(L.Tag + '-u-nu-latn', { style: 'unit', unit: big ? 'gigabyte' : 'megabyte', maximumFractionDigits: 1 }).format(n);
  } catch { return `${Math.round(n * 10) / 10} ${big ? 'GB' : 'MB'}`; }
}

// Sizes are asked for only for rows that stay on screen a moment, a few at a time:
// every question goes to the server that has that app's file.
const SIZES_AT_ONCE = 4;
const sizeWait = new Set();
let sizesAsked = 0;
const sizeWatch = typeof IntersectionObserver === 'undefined' ? null : new IntersectionObserver(entries => {
  for (const e of entries) sizeWait[e.isIntersecting ? 'add' : 'delete'](e.target.dataset.size);
  askSizesSoon();
});
const askSizesSoon = debounce(askSizes, 300);

function loadSizes() {
  if (!sizeWatch) return;
  sizeWatch.disconnect();
  sizeWait.clear();
  document.querySelectorAll('[data-size]').forEach(el => sizeWatch.observe(el));
}

function askSizes() {
  for (const token of sizeWait) {
    if (sizesAsked >= SIZES_AT_ONCE) return;
    sizeWait.delete(token);
    const known = S.caskInfo[token] = S.caskInfo[token] || {};
    if (known.asking || known.s != null) continue;
    known.asking = true;
    sizesAsked++;
    api().CaskSize(token).catch(() => 0).then(bytes => {
      sizesAsked--;
      S.caskInfo[token] = { ...S.caskInfo[token], s: bytes, asking: false };
      const el = document.querySelector(`[data-size="${token}"]`);
      if (el) { el.textContent = sizeText(bytes); if (sizeWatch) sizeWatch.unobserve(el); }
      askSizes();
    });
  }
}

// More of Homebrew's apps when the end of the list is near.
function moreCasks(c) {
  if (c !== $('#cands') || !S.list || !S.casks || !fromBrew()) return;
  if (c.scrollHeight - c.scrollTop - c.clientHeight > 200) return;
  const next = brewHits(S.list).slice(S.casksShown, S.casksShown + MORE_CASKS);
  S.casksShown += next.length;
  if (!next.length) return;
  c.insertAdjacentHTML('beforeend', next.map(brewRow).join(''));
  loadIcons();
  loadSizes();
}
document.addEventListener('scroll', e => moreCasks(e.target), true); // scrolling does not bubble

// Draws the apps to add from again, from the source that is chosen.
function redrawCandidates() {
  const c = $('#cands');
  if (!c || !S.list) return;
  const top = c.scrollTop;
  c.innerHTML = fromBrew() ? brewRows(S.list) : candidateRows(S.list);
  c.scrollTop = top;
  loadIcons();
  loadSizes();
}

// The apps on the computer, read again every time the page is drawn, so that one that
// has been uninstalled leaves the list.
async function loadApps() {
  const apps = await api().InstalledApps();
  if (JSON.stringify(apps) === JSON.stringify(S.apps)) return;
  S.apps = apps;
  redrawCandidates();
}

// Homebrew's list, asked for again when it is a day old, and while there is none each time
// the page is drawn: the network may be back.
let casksAsked = false;
async function loadCasks() {
  if (casksAsked || (S.casks && Date.now() - S.casksAt < DAY)) return;
  casksAsked = true;
  try {
    const casks = await api().HomebrewApps();
    await loadKnown();
    Object.assign(S, { casks, casksAt: Date.now(), brewError: '' });
  } catch (e) { S.brewError = String(e && e.message || e); }
  casksAsked = false;
  redrawCandidates();
}

// The sizes and icons that are known already.
async function loadKnown() {
  try { S.caskInfo = { ...S.caskInfo, ...await api().KnownCasks() }; } catch { /* the rows do without */ }
}

// Adding a Homebrew app downloads it, so the row shows how far it has come.
async function addCask(token) {
  const job = S.adding[token] = { text: tx('apps.downloading') };
  redrawCandidates();
  const poll = setInterval(async () => {
    const p = await api().CaskProgress(token);
    if (!p || S.adding[token] !== job) return;
    job.text = p;
    const el = document.querySelector(`[data-busy="${token}"]`);
    if (el) el.textContent = p;
  }, 500);
  // A cancelled app has no message.
  try { const r = await api().AddCask(S.list.ID, token); if (r.Message) toast(r.Message); } catch (e) { toast(String(e)); }
  clearInterval(poll);
  if (S.adding[token] === job) delete S.adding[token];
  await loadKnown();
  await refresh();
}

// The row has its plus back at once, also while Go cleans up after the download.
async function cancelCask(token) {
  delete S.adding[token];
  redrawCandidates();
  await api().CancelCask(token);
}

// App icons: a letter in the app's colour at once, the real icon when it has loaded.
const iconCache = new Map();
function appIcon(name, ref) {
  const url = ref && iconCache.get(ref);
  if (url) return `<span class="icon img"><img src="${url}" alt=""></span>`;
  return `<span class="icon" ${ref ? `data-icon="${esc(ref)}"` : ''} style="background:${tint(name)}">${esc((name || '?')[0])}</span>`;
}

function tint(name) {
  const p = ['#c75c33', '#3373cc', '#734db3', '#268c73', '#b38c26', '#40404d'];
  let h = 0;
  for (const ch of name) h = (h * 31 + ch.codePointAt(0)) & 0xffff;
  return p[h % p.length];
}

// Icons load one at a time, so a long list never floods Go. One that is not found is asked
// for again the next time, when the apps on the computer may have been read.
let iconQueue = Promise.resolve();
function loadIcons() {
  if (!isMac()) return; // there are none elsewhere, see icons.go
  document.querySelectorAll('[data-icon]').forEach(el => {
    const ref = el.dataset.icon;
    el.removeAttribute('data-icon');
    iconQueue = iconQueue.then(async () => {
      const url = iconCache.get(ref) || await api().AppIcon(ref);
      if (!url) { el.dataset.icon = ref; return; }
      iconCache.set(ref, url);
      if (el.isConnected) { el.classList.add('img'); el.style.background = ''; el.innerHTML = `<img src="${url}" alt="">`; }
    }).catch(() => {});
  });
}

Object.assign(ACTIONS, {
  addapp: b => act(api().AddApp(S.list.ID, S.apps[Number(b.dataset.i)])),
  rmapp: b => act(api().RemoveApp(S.list.ID, b.dataset.key)),
  src: b => { S.src = b.dataset.src; S.casksShown = FIRST_CASKS; return refresh(); }, // drawing the page loads Homebrew's list
  addcask: b => addCask(b.dataset.t),
  cancelcask: b => cancelCask(b.dataset.t),
});
