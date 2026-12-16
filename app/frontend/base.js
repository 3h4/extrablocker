'use strict';
// ExtraBlocker's interface: plain JavaScript, no build step. index.html loads these
// scripts in this order and they share one global scope:
//   base.js      helpers, icons, dialogs and the state S
//   layout.js    the window: sidebar, status, padlock, header, and which page shows
//   overview.js  Overview, and the page shown before there is a policy
//   sites.js     Websites, a list's domain rules
//   apps.js      Apps, a list's apps, from the computer or from Homebrew
//   santa.js     the guide for Santa, which stops the apps from starting
//   schedule.js  Schedule, the week editor and the list of times
//   dns.js       DNS protection
//   accounts.js  the wizard for a separate administrator, on a Mac
//   text.js      Configuration file, every list as one text
//   tour.js      the two arrows after a new installation
//   updates.js   newer versions, and uninstalling
//   main.js      the events, and the start
// Every text is in lang/<code>.json, which Go reads too. t() and tx() look them up.
// Every change goes through Go (window.go.main.App), which applies the padlock rules.
// Two layouts (the View menu, Ctrl/Cmd 1 and 2):
//   lists: the lists in the sidebar, each with Websites, Apps and Schedule tabs
//   pages: a fixed sidebar (Websites, Apps, Schedule...) with the lists as chips

const api = () => window.go.main.App;
const $ = (s, r = document) => r.querySelector(s);
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

// The language, from Go (App.SetLanguage): its texts merged with English, its clock
// and the day its week starts on, the computer's language and the languages the
// picker offers. MISSING collects keys no file has, for the tests.
const L = { Code: 'en', Tag: 'en', Hour12: false, FirstDay: 1, Texts: {}, System: 'en', Choices: [] };
const MISSING = [];
let plurals = new Intl.PluralRules('en');

function useLanguage(lang) {
  Object.assign(L, lang);
  try { plurals = new Intl.PluralRules(L.Code); } catch { plurals = new Intl.PluralRules('en'); }
  ORDER = [0, 1, 2, 3, 4, 5, 6].map(i => (L.FirstDay + i) % 7);
  const root = document.documentElement;
  if (root) { root.lang = L.Code; root.classList.toggle('h12', !!L.Hour12); }
}

// The text for a key, in the plural form for vars.n when it has forms.
function template(key, vars) {
  let s = L.Texts[key];
  if (s && typeof s === 'object') s = s[plurals.select(Math.abs(Number(vars.n) || 0))] ?? s.other;
  if (typeof s === 'string') return s;
  MISSING.push(key);
  return key;
}
const fill = (v, plain) => (v && typeof v === 'object' && 'html' in v ? (plain ? v.text ?? '' : v.html) : typeof v === 'number' ? num(v) : plain ? String(v ?? '') : esc(v));
// tx is a text with its {name} filled in from vars, as plain text: for textContent,
// titles set from code and toasts. t is the same escaped for HTML. A var given as
// { html } goes into t unescaped.
function tx(key, vars = {}) { return template(key, vars).replace(/\{(\w+)\}/g, (m, k) => (k in vars ? fill(vars[k], true) : m)); }
function t(key, vars = {}) { return esc(template(key, vars)).replace(/\{(\w+)\}/g, (m, k) => (k in vars ? fill(vars[k], false) : m)); }

// Days are numbered from Sunday, as in Go, and shown in the order the language's week
// runs (ORDER, set by useLanguage).
const DAYS = d => tx('day.' + d);
let ORDER = [1, 2, 3, 4, 5, 6, 0];
// The lists' colours, the same as core.Palette, with their names.
const COLORS = [['#D23A2A', 'red'], ['#A86400', 'brown'], ['#5B4BD6', 'indigo'], ['#0E8A8F', 'teal'], ['#1F8A4C', 'green'], ['#2563D6', 'blue'], ['#C2185B', 'pink'], ['#4A4F55', 'grey']];

const I = {
  home: '<svg viewBox="0 0 24 24"><path d="M3 11l9-7 9 7v9a1 1 0 01-1 1h-5v-6H9v6H4a1 1 0 01-1-1z"/></svg>',
  globe: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c3 3 3 15 0 18M12 3c-3 3-3 15 0 18"/></svg>',
  grid: '<svg viewBox="0 0 24 24"><rect x="4" y="4" width="7" height="7" rx="2"/><rect x="13" y="4" width="7" height="7" rx="2"/><rect x="4" y="13" width="7" height="7" rx="2"/><rect x="13" y="13" width="7" height="7" rx="2"/></svg>',
  calendar: '<svg viewBox="0 0 24 24"><rect x="3.5" y="5" width="17" height="15" rx="2"/><path d="M3.5 10h17M8 3v4M16 3v4"/></svg>',
  shield: '<svg viewBox="0 0 24 24"><path d="M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z"/><path d="M9 12l2 2 4-4"/></svg>',
  doc: '<svg viewBox="0 0 24 24"><path d="M7 3h7l4 4v14H7z"/><path d="M14 3v4h4M9.5 12h5M9.5 15h5M9.5 18h3"/></svg>',
  trash: '<svg viewBox="0 0 24 24"><path d="M5 7h14M9 7V5h6v2M7 7l1 13h8l1-13"/></svg>',
  moon: '<svg viewBox="0 0 24 24"><path d="M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5z"/></svg>',
  sun: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="4"/><path d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M5.3 18.7l1.4-1.4M17.3 6.7l1.4-1.4"/></svg>',
  clock: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="8.5"/><path d="M12 7.5V12l3 2"/></svg>',
  plus: '<svg viewBox="0 0 24 24"><path d="M12 5v14M5 12h14"/></svg>',
  close: '<svg viewBox="0 0 24 24"><path d="M6 6l12 12M18 6L6 18"/></svg>',
  pause: '<svg viewBox="0 0 24 24" fill="none" stroke-width="2.4"><path d="M9 6v12M15 6v12"/></svg>',
  dots: '<svg viewBox="0 0 24 24"><circle cx="5" cy="12" r="1.3"/><circle cx="12" cy="12" r="1.3"/><circle cx="19" cy="12" r="1.3"/></svg>',
  check: '<svg viewBox="0 0 24 24"><path d="M5 12.5l4.5 4.5L19 7.5"/></svg>',
  warn: '<svg viewBox="0 0 24 24"><path d="M12 4L2.8 20h18.4z"/><path d="M12 10v4.5M12 17.3v.1"/></svg>',
  dice: '<svg viewBox="0 0 24 24"><path d="M4 7h3.5l9 10H20M4 17h3.5l2.5-2.8M14 9.8L16.5 7H20M17.5 4.5L20 7l-2.5 2.5M17.5 14.5L20 17l-2.5 2.5"/></svg>',
  user: '<svg viewBox="0 0 24 24"><circle cx="12" cy="8" r="4"/><path d="M4.5 20c.8-4 3.8-6 7.5-6s6.7 2 7.5 6"/></svg>',
  lock: '<svg viewBox="0 0 24 24"><path d="M7 10V8a5 5 0 0110 0v2h1v11H6V10zm2 0h6V8a3 3 0 00-6 0z"/></svg>',
  unlock: '<svg viewBox="0 0 24 24"><path d="M7 10V8a5 5 0 019.6-2l-1.8.9A3 3 0 009 8v2h9v11H6V10z"/></svg>',
};

// The shield of the logo and of the status on Overview: its outline, and its right
// half for a shade.
const SHIELD = 'M24 1l22 8v15c0 14-9 23-22 29C11 47 2 38 2 24V9z', SHIELD_HALF = 'M24 1l22 8v15c0 14-9 23-22 29z';
// The moon shield: a crescent cut with a mask, so the offset disc never shows (no double moon).
const LOGO = `<svg viewBox="0 0 48 54"><defs><mask id="crescent"><circle cx="23" cy="27" r="11" fill="#fff"/><circle cx="29.5" cy="22.5" r="10" fill="#000"/></mask></defs>
  <path d="${SHIELD}" fill="#1F8A4C"/><path d="${SHIELD_HALF}" fill="#000" opacity=".14"/>
  <circle cx="23" cy="27" r="11" fill="#F2C94C" mask="url(#crescent)"/></svg>`;

// Everything the interface remembers between refreshes.
const S = {
  layout: 'lists', // 'lists' or 'pages', see above
  page: 'overview', // overview, sites, apps, schedule, dns or text
  listID: '', // the list the list pages show
  state: null, // App.State()
  list: null, // App.List() of the list shown
  pageKey: '', // the page drawn last, so its scroll position is kept
  q: {}, // what is typed in each search field, by its data-search
  logOut: false, // remind the person to log out, see accounts.js
  why: '', // the address in Why is it blocked
  apps: null, // the apps on the computer (App.InstalledApps)
  src: 'local', // where Add takes apps from: 'local' or 'brew'
  casks: null, // Homebrew's apps (App.HomebrewApps)
  casksAt: 0, // when they were asked for
  caskInfo: {}, // what is known about them: token to { s: bytes, b: bundle id } (App.KnownCasks)
  casksShown: 150, // how many of them are drawn, more when scrolling
  brewError: '',
  adding: {}, // Homebrew apps being added: token to { text }, what is happening
  week: null, // the schedule draft, see schedule.js
  nowDay: 0, nowMin: 0, // now, for the week editor
  textOriginal: '', // the text as saved, to tell whether it is edited
};
try { S.layout = localStorage.getItem('layout') || 'lists'; } catch { /* storage may be unavailable */ }
try {
  const place = JSON.parse(localStorage.getItem('place') || 'null');
  if (place && place.page) Object.assign(S, { page: place.page, listID: place.listID || '' });
} catch { /* storage may be unavailable */ }
S.theme = 'system'; // light, dark or the same as the system, see applyTheme in layout.js
try { S.theme = localStorage.getItem('theme') || 'system'; } catch { /* storage may be unavailable */ }
S.language = ''; // the computer's, or a language from the picker, see setLanguage in layout.js
try { S.language = localStorage.getItem('language') || ''; } catch { /* storage may be unavailable */ }
const LIST_PAGES = ['sites', 'apps', 'schedule'];

// What the buttons do, by their data-act. Each page adds its own (main.js calls them).
const ACTIONS = {};

// Helpers

let toastTimer;
function toast(msg) {
  if (!msg) return;
  const t = $('#toast');
  t.textContent = msg;
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (t.hidden = true), 4500);
}

// Opens a page in the person's own browser.
function openURL(url) {
  if (window.runtime && window.runtime.BrowserOpenURL) window.runtime.BrowserOpenURL(url);
  else window.open(url, '_blank', 'noopener');
}

function debounce(fn, ms) {
  let t;
  return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); };
}

function modal(html, wide) {
  const s = $('#sheet');
  s.className = 'sheet' + (wide ? ' wide' : '');
  s.innerHTML = html;
  $('#app').inert = true;
  $('#modal').hidden = false;
  renderTour(); // hidden meanwhile
  const first = s.querySelector('input');
  if (first) first.focus();
  fitWindow();
  return s;
}
// Right after installation the wizard is the whole window, which has one size for the
// steps, see .sheet.wizard in style.css. The main window comes when the wizard is done or
// skipped. Until either is decided, the window is hidden.
let wizardAlone = null, fitted = 0;
function firstRun(on) {
  if (on === wizardAlone) return;
  wizardAlone = on;
  document.body.classList.toggle('firstrun', on);
  document.body.classList.toggle('titlebar', on && isLinux());
  fitted = 0;
  if (on) fitWindow(); else api().FitWindow(0);
  renderTour();
}
function fitWindow() {
  if (!wizardAlone || $('#modal').hidden) return;
  const height = Math.min(Math.ceil($('#sheet').offsetHeight), (window.screen?.availHeight || 900) - 40);
  if (height > 0 && height !== fitted) api().FitWindow(fitted = height);
}
// Also when a step needs more than that, such as with an error.
if (typeof ResizeObserver !== 'undefined') new ResizeObserver(fitWindow).observe($('#sheet'));
function closeModal() {
  firstRun(false);
  $('#modal').hidden = true;
  $('#app').inert = false;
  renderTour();
}

function ask(title, value = '') {
  return new Promise(resolve => {
    const s = modal(`<h3>${esc(title)}</h3><input class="field" id="ask" value="${esc(value)}">
      <div class="actions"><button class="btn" id="no">${t('btn.cancel')}</button><button class="btn primary" id="yes">${t('btn.ok')}</button></div>`);
    const done = v => { closeModal(); resolve(v); };
    s.querySelector('#no').onclick = () => done(null);
    s.querySelector('#yes').onclick = () => done(s.querySelector('#ask').value.trim());
    s.querySelector('#ask').onkeydown = e => { if (e.key === 'Enter') done(e.target.value.trim()); };
  });
}

// adminBox asks for an administrator's name and password, laid out like the system's
// dialog but with Extra Blocker's own look, for development mode, where nothing on the
// computer is at stake. Any answer is taken, even an empty one, and neither field is
// read or kept. Resolves true on OK.
function adminBox(prompt, stay) { // stay: the wizard draws its next step in the same window
  return new Promise(resolve => {
    const s = modal(`<div class="adminbox">${LOGO}<h3>Extra Blocker</h3><p>${esc(prompt)}</p><p>${t('dev.enter')}</p>
      <input class="field" type="text" placeholder="${t('dev.user')}" autocomplete="off" spellcheck="false">
      <input class="field" type="password" placeholder="${t('dev.password')}" autocomplete="off">
      <div class="actions"><button class="btn" id="no">${t('btn.cancel')}</button><button class="btn primary" id="yes">${t('btn.ok')}</button></div>
      <p class="devnote">${t('dev.noPassword')}</p></div>`);
    s.classList.add('narrow');
    const done = v => { if (!stay) closeModal(); resolve(v); };
    s.querySelector('#no').onclick = () => done(false);
    s.querySelector('#yes').onclick = () => done(true);
    s.querySelectorAll('input').forEach(i => { i.onkeydown = e => { if (e.key === 'Enter') done(true); }; });
  });
}

// more is HTML between the title and the text.
function confirmBox(title, text, action, more = '') {
  return new Promise(resolve => {
    const s = modal(`<h3>${esc(title)}</h3>${more}<p class="muted">${esc(text)}</p>
      <div class="actions"><button class="btn" id="no">${t('btn.cancel')}</button><button class="btn primary" id="yes">${esc(action)}</button></div>`);
    s.querySelector('#no').focus();
    s.querySelector('#no').onclick = () => { closeModal(); resolve(false); };
    s.querySelector('#yes').onclick = () => { closeModal(); resolve(true); };
  });
}

// act shows what a change answered and draws everything again.
async function act(promise) {
  const r = await promise;
  toast(r.Message);
  await refresh();
  return r.OK;
}

// Someone is typing in a field.
const typing = () => !!document.querySelector('input:focus, textarea:focus');

function isLinux() { return document.body.classList && document.body.classList.contains('os-linux'); }
function isMac() { return document.body.classList && document.body.classList.contains('os-darwin'); }

// The list the list pages show: the chosen one, or the first.
function currentID() {
  const lists = S.state.Lists || [];
  return lists.some(l => l.ID === S.listID) ? S.listID : (lists[0] ? lists[0].ID : '');
}

// 1234567 as the language writes it, "1,234,567" or "1 234 567", in Western digits.
function num(n) {
  try { return new Intl.NumberFormat(L.Tag + '-u-nu-latn').format(n || 0); } catch { return String(n || 0); }
}

// A minute of the day as the language writes it, 21:05 or 9:05 PM. 1440 is midnight
// at the end of the day.
function clockText(m) {
  const h = Math.floor(m / 60), mm = String(m % 60).padStart(2, '0');
  if (!L.Hour12) return `${String(h).padStart(2, '0')}:${mm}`;
  return tx('time.12h', { h: String(h % 12 || 12), mm, ap: tx(h % 24 < 12 ? 'time.am' : 'time.pm') });
}
// An hour mark beside the week: 06, or 6 AM.
function hourText(h) {
  if (!L.Hour12) return String(h).padStart(2, '0');
  return tx('time.hour12', { h: String(h % 12 || 12), ap: tx(h % 24 < 12 ? 'time.am' : 'time.pm') });
}

// A quiet line in a list without rows.
const emptyRow = text => `<div class="empty">${text}</div>`;

// The colour buttons for a list, the chosen one marked. attrs goes on every button.
function swatches(chosen, attrs = '') {
  return COLORS.map(([c, name]) => `<button ${attrs ? attrs + ' ' : ''}data-c="${c}" class="${c.toLowerCase() === (chosen || '').toLowerCase() ? 'on' : ''}" style="background:${c}" title="${t('color.' + name)}"></button>`).join('');
}

// The week charts: hour marks beside the days, below the day names (top pixels high),
// and now as a line across a day. In the week editor the line carries the time.
const below = (top, fraction) => `calc(${top}px + ${fraction} * (100% - ${top}px))`;
const hourMarks = (hours, top) => hours.map(h => `<span style="top:${below(top, h / 24)}">${esc(hourText(h))}</span>`).join('');
const nowLine = (min, withTime = false) => `<div class="nowline" style="top:${min / 14.4}%" title="${t('week.now', { time: clockText(min) })}">${withTime ? `<span class="nowtag">${esc(clockText(min))}</span>` : ''}</div>`;
