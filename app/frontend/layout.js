'use strict';
// The window around the pages: the sidebar, the status card, the padlock and the
// simulated time, the fixed header, and which page is drawn.

function navButton(act, attrs, icon, label, on, extra = '') {
  return `<button data-act="${act}" ${attrs} aria-current="${on ? 'page' : 'false'}" class="${on ? 'on' : ''}">${icon}<span class="name">${label}</span>${extra}</button>`;
}

function renderSidebar() {
  const st = S.state;
  let side = '<div class="nav">';
  if (S.layout === 'lists') {
    side += navButton('nav', 'data-page="overview"', I.home, t('page.overview'), S.page === 'overview');
    side += navButton('nav', 'data-page="dns"', I.shield, t('page.dns'), S.page === 'dns');
    side += navButton('nav', 'data-page="text"', I.doc, t('page.text'), S.page === 'text');
    side += '</div>';
    if (st && !st.NeedsSetup) {
      side += `<div class="section"><span>${t('side.lists')}</span></div><div class="nav">`;
      const id = currentID();
      for (const l of st.Lists || []) {
        side += navButton('openlist', `data-id="${esc(l.ID)}" title="${esc(l.Name + ': ' + l.Status)}"`,
          `<i class="dot ${l.Active ? '' : 'idle'}" style="color:${esc(l.Color)}"></i>`, esc(l.Name),
          LIST_PAGES.includes(S.page) && l.ID === id,
          l.Paused ? I.pause.replace('<svg', '<svg class="paused"') : '');
      }
      side += `<button data-act="newlist" class="newlist">${I.plus}<span class="name">${t('list.new')}</span></button></div>`;
    }
  } else {
    const pages = [['overview', I.home], ['sites', I.globe], ['apps', I.grid], ['schedule', I.calendar], ['dns', I.shield], ['text', I.doc]];
    side += pages.map(([id, icon]) => navButton('nav', `data-page="${id}"`, icon, t('page.' + id), S.page === id)).join('') + '</div>';
  }
  $('#sidebar').innerHTML = side;
  drawUpdate();
  $('#language').innerHTML = languageButton();
}

function statusCard(color, title, detail) {
  const card = $('#statuscard');
  card.className = 'statuscard';
  card.title = '';
  card.innerHTML = `<i class="dotlive" style="color:${color};background:${color}"></i><div><b>${esc(title)}</b><span>${esc(detail)}</span></div>`;
}

// A local run, in practice mode or on the development resolver: a small box at the
// foot of the sidebar instead of the card, with the detail on hover. It alone can quit
// the app, since Cmd+Q only closes the window (menu.go). A browser has nothing to quit.
function devNote(text, detail) {
  const card = $('#statuscard');
  const quit = window.runtime && window.runtime.Quit ? `<button class="btn" data-act="quitdev">${t('tray.quit')}</button>` : '';
  card.className = 'devbox';
  card.innerHTML = `<b>${esc(text)}</b>${guideLink()}${quit}`;
  card.title = detail || '';
}

ACTIONS.quitdev = async () => { if (await leaveEditor()) api().Quit(); };

// The header's title, the line under it, a list's name and the chips keep clear of
// the tools at the top right, whose width follows the language and the padlock. When
// that leaves the title and a list's own buttons too little, the tools get tight, and
// then tighter (style.css).
function reserveTools() {
  const tools = document.querySelector('.headtools'), head = $('#pagehead'), room = $('#head');
  if (!tools || !tools.offsetWidth || !head || !head.style || !room) return;
  head.classList.remove('tight', 'tighter');
  const left = () => room.clientWidth - tools.offsetWidth - 20;
  if (left() < 230) head.classList.add('tight');
  if (left() < 200) head.classList.add('tighter');
  head.style.setProperty('--tools', tools.offsetWidth + 20 + 'px');
}
if (window.addEventListener) window.addEventListener('resize', reserveTools);

// The sidebar, the status card, the padlock and the simulated time.
function renderChrome() {
  renderSidebar();
  const st = S.state;
  if (!st || st.NeedsSetup) {
    statusCard('var(--orange)', tx('card.notRunning'), '');
    $('#lock').hidden = true;
    $('#simrow').hidden = true;
    $('#simnote').hidden = true;
    reserveTools();
    return;
  }
  const practice = st.Mode === 'practice', trial = st.Mode === 'trial';
  const ok = st.Protecting;
  // While changes are locked the blocking icons pulse slowly (style.css).
  if (document.body.classList) document.body.classList.toggle('locked', !st.Unlocked);
  // Practice mode and the development resolver are both development, and say so.
  if (practice || trial) devNote(tx('card.dev'), st.Detail);
  else statusCard(ok ? '#3fc27a' : 'var(--orange)', tx(ok ? 'card.protecting' : 'card.partly'), st.Detail);
  const lock = $('#lock');
  lock.hidden = false;
  lock.className = 'lock' + (st.Unlocked ? ' open' : '');
  lock.innerHTML = st.Unlocked ? `${I.unlock}${t(st.Setup ? 'lock.first' : 'lock.lock')}${st.UnlockMinutes ? ` <small>${t('lock.minutesLeft', { n: st.UnlockMinutes })}</small>` : ''}` : `${I.lock}${t('lock.unlock')}`;
  lock.title = st.Unlocked && st.UnlockMinutes ? tx('lock.minutesLeft', { n: st.UnlockMinutes }) : '';
  renderSim(st);
  const pop = document.querySelector('.simpop');
  if (pop && st.Unlocked) drawSimMenu(pop);
  else if (pop) pop.remove();
  reserveTools();
}

const simulating = () => !!S.state.Sim && S.state.Sim !== 'now';

// The time the app shows: now, with a way to simulate another time, or the simulated
// one, with the way back. While locked it is not shown (simulate.go).
function renderSim(st) {
  const on = simulating();
  $('#simrow').hidden = !st.Unlocked;
  $('#simrow').className = 'simrow' + (on ? ' on' : '');
  $('#simbtn').innerHTML = `${I.clock}<span class="full">${on ? t('sim.on', { time: st.Time }) : t('sim.real', { time: st.Time })}</span><span class="short">${esc(st.Time)}</span>`;
  $('#simbtn').title = tx(on ? 'sim.note' : 'sim.other');
  const label = on ? 'sim.back' : 'sim.other';
  $('#simswitch').innerHTML = `<span>${t(label)}</span><i aria-hidden="true">✕</i>`;
  $('#simswitch').title = tx(label);
  $('#simswitch').ariaLabel = tx(label);
  $('#simnote').hidden = !on;
  $('#pagehead').classList.toggle('simulating', on);
  $('#simnote').textContent = on ? tx('sim.note') : '';
}

// A slower response from a previous selection must never replace a newer page.
let revision = 0;
async function refresh() {
  const request = ++revision;
  const state = await api().State();
  if (request !== revision) return;
  S.state = state;
  renderChrome();
  await renderPage(request);
  renderTour();
  awaitService();
}

// Pages. Each page returns its header (pinned at the top: title, status, tabs) and its
// body. A page with fill set takes the window's height, and its lists scroll on their
// own. The scroll position of every list survives the refresh every 20 seconds.
async function renderPage(request) {
  // Opening the padlock to save a change must leave the unsaved editor intact.
  if (S.pageKey?.endsWith(':text:') && textEdited()) {
    checkText();
    return;
  }
  if (document.body.classList) document.body.classList.toggle('down', S.state.NeedsSetup); // only the page (style.css)
  const page = $('#page');
  const key = [S.layout, S.page, ['overview', 'text', 'dns'].includes(S.page) ? '' : currentID()].join(':');
  const kept = {};
  page.querySelectorAll('[data-scroll]').forEach(el => { kept[el.dataset.scroll] = el.scrollTop; });
  const top = S.pageKey === key ? page.scrollTop : 0;
  let parts;
  if (S.state.NeedsSetup) parts = { head: '', body: setupPage() };
  else if (S.page === 'overview') parts = await overviewPage();
  else if (S.page === 'dns') parts = await dnsPage();
  else if (S.page === 'text') parts = textPage();
  else {
    const id = currentID();
    const list = id ? await api().List(id) : null;
    if (request !== revision) return;
    S.list = list;
    parts = await listPage();
  }
  if (request !== revision) return;
  $('#head').innerHTML = parts.head;
  page.innerHTML = parts.body;
  page.classList.toggle('fill', !!parts.fill);
  page.classList.toggle('twocol', !!parts.twocol);
  page.querySelectorAll('[data-scroll]').forEach(el => { if (kept[el.dataset.scroll]) el.scrollTop = kept[el.dataset.scroll]; });
  page.scrollTop = top;
  S.pageKey = key;
  // The page is kept, so the app opens where it was after a restart.
  try { localStorage.setItem('place', JSON.stringify({ page: S.page, listID: S.listID })); } catch { /* storage may be unavailable */ }
  if (S.page === 'text' && !S.state.NeedsSetup) await loadText();
  if (S.page === 'apps') { loadIcons(); loadSizes(); loadApps(); if (S.src === 'brew') loadCasks(); }
}

// The list pages (Websites, Apps, Schedule). In the lists layout the header has the
// list's name, status and tabs, in the pages layout the page's name and the lists as
// chips.
async function listPage() {
  const l = S.list;
  if (S.layout === 'lists') {
    if (!l || !l.ID) return { head: `<h1>${t('side.lists')}</h1>`, body: `<p class="muted">${t('list.noneYetHelp')}</p>` };
    return { head: listHeader(l), ...await listBody(l) };
  }
  let head = `<h1>${t('page.' + S.page)}</h1>` + chipsBar();
  if (!l || !l.ID) return { head, body: `<p class="muted">${t('list.noneYet')}</p>` };
  head += `<div class="pagestatus">${listSwitch(l)}${statusLine(l)}</div>`;
  return { head, ...await listBody(l) };
}

async function listBody(l) {
  if (S.page === 'sites') return { fill: true, twocol: true, body: `<div class="cols">${rulesColumn(l, false)}${rulesColumn(l, true)}</div>` };
  if (S.page === 'apps') return { fill: true, twocol: true, body: appsColumns(l) };
  return { body: await schedulePage(l) };
}

const statusLine = l => `<p class="status ${l.Paused ? 'paused' : l.Active ? 'on' : 'off'}">${esc(l.Status)}</p>`;

// On or paused. Turning a list on is always allowed, since it blocks more, so a paused
// list always has the switch. Pausing needs the padlock, so while it is locked an
// active list shows no switch at all.
function listSwitch(l) {
  const on = !l.Paused;
  if (on && !S.state.Unlocked) return '';
  return `<button class="switch ${on ? 'on' : ''}" data-act="listswitch" role="switch" aria-checked="${on}" title="${t(on ? 'list.pause' : 'list.resume')}"><span></span></button>`;
}

// A menu opens under its button, from its left edge.
function placeMenu(m, r) {
  m.style.left = r.left + 'px';
  m.style.top = r.bottom + 4 + 'px';
}

function pauseMenu(anchor) {
  const id = currentID();
  const m = document.createElement('div');
  m.className = 'menu';
  m.innerHTML = `<button data-m="hour">${t('pause.hour')}</button><button data-m="morning">${t('pause.morning', { time: clockText(360) })}</button><div class="menusep"></div><button data-m="off">${t('pause.off')}</button>`;
  const r = anchor.getBoundingClientRect();
  placeMenu(m, r);
  document.body.appendChild(m);
  m.addEventListener('click', e => {
    e.stopPropagation();
    const b = e.target.closest('button');
    if (!b) return;
    m.remove();
    act(api().PauseList(id, b.dataset.m));
  });
}

function listHeader(l) {
  const tab = (page, icon, label, count = '') =>
    `<button data-act="nav" data-page="${page}" class="${S.page === page ? 'on' : ''}">${icon}${label}${count}</button>`;
  return `<div class="listhead"><i class="dot" style="background:${esc(l.Color)}"></i><h1>${esc(l.Name)}</h1>
    ${listSwitch(l)}<button class="iconbtn" data-act="listmenu" title="${t('list.menu')}">${I.dots}</button></div>
    ${statusLine(l)}
    <div class="utabs">
      ${tab('sites', I.globe, t('page.sites'), ` <em>${num(l.BlockRules.length + l.ExceptionRules.length)}</em>`)}
      ${tab('apps', I.grid, t('page.apps'), ` <em>${num(l.AppItems.length)}</em>`)}
      ${tab('schedule', I.calendar, t('page.schedule'))}
    </div>`;
}

function chipsBar() {
  const lists = S.state.Lists || [], id = currentID();
  return `<div class="chipsbar">${lists.map(l => `<button class="lchip ${l.ID === id ? 'on' : ''}" data-act="openlist" data-id="${esc(l.ID)}" title="${esc(l.Status)}"><i style="background:${esc(l.Color)}"></i>${esc(l.Name)}</button>`).join('')}
    <button class="lchip plain" data-act="newlist" title="${t('list.new')}">＋ ${t('list.new')}</button>
    ${id ? `<button class="lchip plain" data-act="listmenu" title="${t('list.menu')}">⋯</button>` : ''}</div>`;
}

function setLayout(layout) {
  S.layout = layout;
  try { localStorage.setItem('layout', layout); } catch { /* ignore */ }
  if (layout === 'lists' && !['overview', 'dns', 'text', ...LIST_PAGES].includes(S.page)) S.page = 'overview';
  refresh();
}

// Appearance: light, dark or the same as the system, chosen in the View menu and kept
// like the layout. The page always carries the outcome in data-theme, so the
// stylesheet has its dark colours once. The first lines of index.html do the same
// before the first paint.
const THEMES = ['system', 'light', 'dark'];
const systemDark = window.matchMedia ? window.matchMedia('(prefers-color-scheme: dark)') : null;

function applyTheme() {
  if (!THEMES.includes(S.theme)) S.theme = 'system';
  const dark = S.theme === 'dark' || (S.theme === 'system' && !!(systemDark && systemDark.matches));
  const root = document.documentElement;
  if (root.dataset) root.dataset.theme = dark ? 'dark' : 'light';
  // The button at the very top right shows where a click goes: the moon to dark, the sun to light.
  const button = $('#themebtn');
  if (button) {
    const label = tx('menu.theme') + ': ' + tx(dark ? 'menu.theme.light' : 'menu.theme.dark');
    button.innerHTML = dark ? I.sun : I.moon;
    button.title = label;
    button.ariaLabel = label;
  }
  // The check in the View menu, the window's own background and, on Windows, its
  // title bar follow.
  const app = window.go && window.go.main && window.go.main.App;
  if (app && typeof app.SetTheme === 'function') Promise.resolve(app.SetTheme(S.theme, dark)).catch(() => {});
}

ACTIONS.toggletheme = () => setTheme(document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark');

function setTheme(theme) {
  S.theme = THEMES.includes(theme) ? theme : 'system';
  try { localStorage.setItem('theme', S.theme); } catch { /* ignore */ }
  applyTheme();
}

if (systemDark && systemDark.addEventListener) systemDark.addEventListener('change', () => { if (S.theme === 'system') applyTheme(); });

// Language: the computer's, or one of the others by their own names, chosen with the two
// letters of the language in use at the bottom left of Overview, since it is seldom
// changed. The window keeps the choice like the theme, and Go follows with its own texts,
// in the pages and in the View menu. Every text changes at once, and nothing being edited
// is lost.
const languageName = code => (L.Choices.find(c => c.Code === code) || {}).Name || code;

// The sidebar shows the language code in capitals.
function languageButton() {
  const label = esc(tx('lang.label') + ': ' + languageName(L.Code));
  return `<button class="langbtn" data-act="langmenu" aria-haspopup="menu" title="${label}" aria-label="${label}">${I.globe}<span>${esc(L.Code)}</span></button>`;
}

function languageMenu(anchor) {
  const m = document.createElement('div');
  m.className = 'menu langmenu';
  m.setAttribute('role', 'menu');
  m.anchor = anchor; // a second click on the button only closes the menu, see main.js
  const item = (code, label) => {
    const on = S.language === code;
    return `<button role="menuitemradio" aria-checked="${on}" class="${on ? 'on' : ''}" data-lang="${esc(code)}">${label}${on ? I.check : ''}</button>`;
  };
  const name = code => `<span lang="${esc(code)}" dir="auto">${esc(languageName(code))}</span>`;
  m.innerHTML = item('', `<span>${t('lang.system')}</span><small>${name(L.System)}</small>`)
    + '<div class="menusep" role="separator"></div>'
    + L.Choices.map(c => item(c.Code, name(c.Code))).join('');
  document.body.appendChild(m);
  // From the button's start edge, and above it when it is low in the window.
  const r = anchor.getBoundingClientRect(), high = window.innerHeight || 0;
  placeMenu(m, r);
  if (high && r.top > high / 2) {
    m.style.top = '';
    m.style.bottom = high - r.top + 6 + 'px';
    m.style.maxHeight = r.top - 12 + 'px';
  } else {
    m.style.top = r.bottom + 6 + 'px';
    m.style.maxHeight = `calc(100vh - ${r.bottom + 12}px)`;
  }
  m.addEventListener('click', e => {
    e.stopPropagation();
    const b = e.target.closest('button');
    if (!b) return;
    m.remove();
    setLanguage(b.dataset.lang);
  });
  // The arrow keys go through the choices, from the one in use.
  m.addEventListener('keydown', e => {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
    e.preventDefault();
    const items = [...m.querySelectorAll('button')], down = e.key === 'ArrowDown';
    const i = items.indexOf(document.activeElement);
    const next = i < 0 ? (down ? 0 : items.length - 1) : (i + (down ? 1 : items.length - 1)) % items.length;
    if (items[next]) items[next].focus();
  });
  const chosen = m.querySelector('[aria-checked="true"]');
  if (chosen) chosen.focus();
}
ACTIONS.langmenu = b => languageMenu(b);

// code is one of L.Choices, or '' for the computer's language.
async function setLanguage(code) {
  S.language = L.Choices.some(c => c.Code === code) ? code : '';
  try { localStorage.setItem('language', S.language); } catch { /* ignore */ }
  useLanguage(await api().SetLanguage(S.language));
  // What Go said in the language before is asked for again.
  whyHTML = '';
  S.apps = null;
  S.brewError = '';
  applyTheme(); // the label of the theme button
  await refresh();
  // An edited configuration file is drawn around what is typed, which stays as it is.
  if (textEdited()) redrawText();
}

async function newList() {
  const s = modal(`<h3>${t('list.new')}</h3><input class="field" id="nl" placeholder="${t('list.namePlaceholder')}">
    <div class="swatches">${swatches(COLORS[4][0])}</div>
    <p class="muted small">${t('list.newHelp')}</p>
    <div class="actions"><button class="btn" id="no">${t('btn.cancel')}</button><button class="btn primary" id="yes">${t('btn.create')}</button></div>`);
  let color = COLORS[4][0];
  s.querySelectorAll('.swatches button').forEach(btn => btn.onclick = () => { color = btn.dataset.c; s.querySelectorAll('.swatches button').forEach(x => x.classList.toggle('on', x === btn)); });
  s.querySelector('#no').onclick = closeModal;
  s.querySelector('#yes').onclick = async () => {
    const name = s.querySelector('#nl').value.trim();
    if (!name) return;
    closeModal();
    const before = new Set((S.state.Lists || []).map(l => l.ID));
    await act(api().NewList(name, color));
    const created = (S.state.Lists || []).find(l => !before.has(l.ID));
    if (created) { S.listID = created.ID; S.page = 'sites'; refresh(); }
  };
}

// The list's menu: rename, colour and delete.
function listMenu(anchor) {
  const id = currentID(), l = (S.state.Lists || []).find(x => x.ID === id);
  if (!l) return;
  const m = document.createElement('div');
  m.className = 'menu';
  m.innerHTML = `<button data-m="rename">${t('list.rename')}</button>
    <div class="menucolors">${swatches(l.Color, 'data-m="color"')}</div>
    <div class="menusep"></div><button data-m="delete" class="danger">${t('list.delete')}</button>`;
  placeMenu(m, anchor.getBoundingClientRect());
  document.body.appendChild(m);
  m.addEventListener('click', async e => {
    e.stopPropagation();
    const b = e.target.closest('button');
    if (!b) return;
    m.remove();
    if (b.dataset.m === 'rename') { const name = await ask(tx('list.renameTitle'), l.Name); if (name) act(api().RenameList(id, name)); }
    if (b.dataset.m === 'color') act(api().RecolorList(id, b.dataset.c));
    if (b.dataset.m === 'delete' && await confirmBox(tx('list.deleteTitle', { name: l.Name }), tx('list.deleteText'), tx('btn.delete'))) act(api().DeleteList(id));
  });
}

// Simulate: pick a day and a time to see the lists at, while unlocked. It only
// changes what the app shows. The panel stays open while the time is changed.
function drawSimMenu(p) {
  const st = S.state, m = st.SimMinute || 0, day = Math.floor(m / 1440), min = m % 1440;
  const simming = simulating();
  const hhmm = `${String(Math.floor(min / 60)).padStart(2, '0')}:${String(min % 60).padStart(2, '0')}`;
  p.innerHTML = `<div class="simdays">${ORDER.map(d => `<button class="daychip ${simming && d === day ? 'on' : ''}" data-d="${d}" title="${esc(DAYS(d))}">${t('dayMin.' + d)}</button>`).join('')}</div>
    <input type="time" class="simtime" value="${hhmm}">
    <p class="muted small">${t('sim.note')}</p>`;
  p.dataset.day = day;
}

function simMenu(anchor) {
  document.querySelectorAll('.menu').forEach(x => x.remove());
  const p = document.createElement('div');
  p.className = 'menu simpop';
  p.anchor = anchor; // a second click on the button only closes the panel, see main.js
  drawSimMenu(p);
  const r = $('#simrow').getBoundingClientRect();
  document.body.appendChild(p);
  // Under the button, its right edge lined up with the button's.
  p.style.right = (document.documentElement.clientWidth || 0) - r.right + 'px';
  p.style.top = r.bottom + 6 + 'px';
  const at = async (day, min) => { await api().SetSimAt(day * 1440 + min); await refresh(); };
  const timeOf = () => { const v = /^(\d{1,2}):(\d{2})$/.exec(p.querySelector('.simtime').value); return v ? +v[1] * 60 + +v[2] : 0; };
  p.addEventListener('click', async e => {
    e.stopPropagation();
    const b = e.target.closest('button');
    if (!b) return;
    if (b.dataset.d != null) return at(+b.dataset.d, timeOf());
  });
  p.addEventListener('change', e => { if (e.target.classList.contains('simtime')) at(+p.dataset.day, timeOf()); });
}
ACTIONS.simmenu = b => simMenu(b);
ACTIONS.simswitch = async b => {
  if (!simulating()) return simMenu(b);
  await api().SetSim('now');
  await refresh();
};

// Only prompt for navigation that would replace an edited page. Changes to
// lock state, time or layout can refresh the same page without losing a draft.
async function leaveEditor() {
  const schedule = S.page === 'schedule' && S.week?.dirty;
  if (!schedule && !textEdited()) return true;
  const discard = await confirmBox(tx(schedule ? 'page.schedule' : 'page.text'), tx('draft.leave'), tx('btn.discard'));
  if (discard && schedule) S.week = null;
  return discard;
}

Object.assign(ACTIONS, {
  nav: async b => {
    if (S.page !== b.dataset.page && !await leaveEditor()) return;
    S.page = b.dataset.page;
    return refresh();
  },
  openlist: async b => {
    if ((!LIST_PAGES.includes(S.page) || b.dataset.id !== currentID()) && !await leaveEditor()) return;
    S.listID = b.dataset.id;
    if (!LIST_PAGES.includes(S.page)) S.page = 'sites';
    return refresh();
  },
  newlist: async () => { if (await leaveEditor()) newList(); },
  listmenu: b => listMenu(b),
  listswitch: b => {
    const l = (S.state.Lists || []).find(x => x.ID === currentID());
    if (!l) return;
    if (l.Paused) return act(api().ResumeList(l.ID));
    if (!S.state.Unlocked) return toast(tx('list.unlockToPause'));
    pauseMenu(b);
  },
});
