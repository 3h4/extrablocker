// Renders every page of the interface in Node with real data from the Go side
// (written by app_test.go), using a minimal stand-in for the DOM. Catches the
// JavaScript errors that would otherwise leave the window blank. Every page is drawn
// in English, Swedish and traditional Chinese, and no text may be missing. Then
// the language picker: choosing, and the choice kept by the window.
// Usage: node smoke_test.js fixtures.json
'use strict';
const fs = require('fs');
const vm = require('vm');
const fixtures = fs.readFileSync(process.argv[2], 'utf8');
// A display rule in the stylesheet beats the hidden attribute unless this rule exists.
// Without it, closed dialogs cover the window (found in the browser preview).
if (!/\[hidden\]\s*\{\s*display:\s*none\s*!important/.test(fs.readFileSync(__dirname + '/frontend/style.css', 'utf8'))) {
  console.error('style.css must have [hidden] { display: none !important; }');
  process.exit(1);
}

const LANGS = ['en', 'sv', 'zh-Hant'];
const langJSON = code => ({ ...JSON.parse(fs.readFileSync(`${__dirname}/../locale/lang/${code}.json`, 'utf8')), ...JSON.parse(fs.readFileSync(`${__dirname}/frontend/lang/${code}.json`, 'utf8')) });
// The computer is a Mac in English, whatever the app speaks, so what macOS calls its
// settings is in English, filled in as Go does (withMacNames in locale/lang).
const macNames = langJSON('en');
const langFile = code => Object.fromEntries(Object.entries(langJSON(code)).map(([k, v]) =>
  [k, k.startsWith('mac.') ? macNames[k] : typeof v === 'string' ? v.replace(/\{(mac\.\w+)\}/g, (m, n) => macNames[n]) : v]));
// What App.SetLanguage answers: the language's texts over English's, as Go merges
// them, and what the picker offers (Go's choices, from the fixtures).
const CHOICES = JSON.parse(fixtures).Choices;
const language = (code, computer = code) => ({
  Code: code, Tag: code,
  Hour12: code === 'en' || code === 'zh-Hant', FirstDay: { en: 0, 'zh-Hant': 0 }[code] ?? 1,
  Texts: { ...langFile('en'), ...langFile(code) }, System: computer, Choices: CHOICES,
});
const nameOf = code => CHOICES.find(c => c.Code === code).Name;
const index = fs.readFileSync(__dirname + '/frontend/index.html', 'utf8');
const visible = html => html.replace(/&[a-z#0-9]+;/g, '').replace(/<[^>]*>/g, '');

let failures = 0;
(async () => {
  for (const code of LANGS) await smoke(code);
  await picker();
  await setupOrder();
  await lastStep();
  await dnsFirst();
  await linuxGuide();
  console.log(failures ? `${failures} failures` : `frontend smoke test: all pages render in ${LANGS.join(', ')}, the language picker works, 0 failures`);
  process.exit(failures ? 1 : 0);
})();

// A window: the interface's scripts in a fresh context, in the order index.html loads
// them and sharing one global scope as in a browser, with a minimal stand-in for the
// DOM. App is the Go side and stored the window's localStorage, which a window opened
// again gets back.
function boot(App, stored = {}) {
  App.Installation ||= async () => '';
  const elements = {};
  function el(sel) {
    if (!elements[sel]) elements[sel] = { innerHTML: '', textContent: '', hidden: false, value: '', className: '', style: { setProperty(k, v) { this[k] = v; } }, dataset: {}, scrollTop: 0,
      classList: { toggle() {}, add() {}, remove() {}, contains: () => false },
      on: {}, addEventListener(name, fn) { this.on[name] = fn; }, setAttribute() {}, remove() {},
      querySelector: () => el('inner'), querySelectorAll: () => [], focus() {}, getBoundingClientRect: () => ({ left: 0, right: 0, bottom: 0 }) };
    return elements[sel];
  }
  const w = { el, listeners: {}, tick: null }; // tick is the last function given to setInterval
  const ctx = {
    window: { go: { main: { App } } }, console, Intl, URLSearchParams, setTimeout: (f) => 0, setInterval: f => { w.tick = f; return 1; }, clearInterval() {}, clearTimeout() {},
    navigator: { clipboard: { writeText: async () => {} } },
    localStorage: { getItem: k => (k in stored ? stored[k] : null), setItem: (k, v) => { stored[k] = String(v); }, removeItem: k => { delete stored[k]; } },
    document: { documentElement: { dataset: {}, classList: { toggle(c, on) { this[c] = on; } } }, querySelector: el, querySelectorAll: () => [], addEventListener(name, fn) { w.listeners[name] = fn; }, getElementById: el, createElement: () => el('created'), body: { appendChild() {}, classList: { down: false, toggle(c, on) { if (c === 'down') this.down = !!on; }, contains(c) { return c === 'os-darwin' || (c === 'down' && this.down); } } } },
  };
  ctx.window.document = ctx.document;
  vm.createContext(ctx);
  for (const [, src] of index.matchAll(/<script src="([^"]+)"><\/script>/g)) {
    vm.runInContext(fs.readFileSync(__dirname + '/frontend/' + src, 'utf8'), ctx, { filename: src });
  }
  vm.runInContext('globalThis.__S = S; globalThis.__refresh = refresh; globalThis.__start = start; globalThis.__missing = MISSING; globalThis.__hourText = hourText; globalThis.__tx = tx;', ctx);
  w.ctx = ctx;
  return w;
}

async function smoke(code) {
  const fx = JSON.parse(fixtures);
  const lang = language(code);
  const fail = msg => { failures++; console.log(`FAIL [${code}] ${msg}`); };
  // A key's text as the page shows it: escaped, the first part before anything filled in.
  const T = key => {
    const v = lang.Texts[key];
    const s = typeof v === 'object' ? v.other : v;
    return s.split('{')[0].replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');
  };

  let state = JSON.parse(JSON.stringify(fx.State));
  const themes = []; // what SetTheme was told
  const cancelled = []; // what CancelCask was told
  const App = {
    FitWindow: async () => {}, ForgetPassword: async () => {}, StartLanguage: async () => '', Language: async () => lang, SetLanguage: async () => lang,
    SetTheme: async (choice, dark) => { themes.push(choice + ' ' + dark); },
    State: async () => state, List: async id => (id === fx.DNSList.ID ? fx.DNSList : fx.List), Weeks: async () => fx.Weeks,
    NowMinute: async () => 2 * 1440 + 850, Why: async () => fx.Why, Text: async () => fx.Text, CheckText: async () => ({ Changed: false }),
    InstalledApps: async () => [{ Name: 'Steam', Path: '/x/CrossOver/Steam.app', Kind: 'path', Detail: 'Via sökväg (CrossOver)' }, { Name: 'Signal', TeamID: 'U68MSDN6DR', BundleID: 'org.whispersystems.signal-desktop', Kind: 'signingID', Detail: 'Team U68MSDN6DR' }],
    Hint: async () => ({ OK: true, Message: 'ok' }),
    AppIcon: async () => 'data:image/png;base64,iVBORw0KGgo=',
    ListWeek: async () => fx.ListWeek, SaveWeek: async () => ({ OK: true }),
    WeekPeriods: async () => [{ ID: '', Days: [1, 2, 3, 4, 5], Start: '22:00', End: '06:00' }],
    HomebrewApps: async () => [{ t: 'discord', n: 'Discord', d: 'Voice and text chat software', a: ['Discord.app'], r: 12 }, { t: 'signal', n: 'Signal', d: 'Messaging', a: ['Signal.app'], r: 20 }],
    CaskProgress: async () => '', AddCask: async () => ({ OK: true, Message: 'ok' }),
    KnownCasks: async () => ({ discord: { s: 11561648, b: 'com.hnc.Discord' } }), CaskSize: async () => 576959429,
    CancelCask: async token => { cancelled.push(token); },
    CheckUpdate: async () => ({ OK: true, Current: '0.1.0', Latest: '' }), StartUpdate: async () => ({ OK: true, Stage: 'downloading', Percent: 0, Service: '0.1.0' }),
    UpdateProgress: async () => ({ OK: true, Stage: 'done', Service: '0.2.0' }), Restart: async () => ({ OK: true }), OpenDownloads: async () => {},
    Uninstall: async () => ({ OK: true, Message: 'gone' }), Quit: async () => {},
    PauseList: async () => ({ OK: true, Message: 'Pausad till kl 06:00.' }), ResumeList: async () => ({ OK: true, Message: 'Listan gäller igen.' }),
    Accounts: async () => ({ Available: true, Practice: true, Name: 'Alex', Admin: true, Others: [], All: [{ Name: 'Alex', Admin: true, You: true }] }),
    InstallFirewall: async () => ({ OK: true, Message: 'The firewall is on.' }),
    InstallProfile: async () => ({ OK: true, Message: 'Profilen väntar i Systeminställningar under Integritet och säkerhet, Profiler.' }),
    Protections: async () => [{ Key: 'browser', Title: 'Säker DNS avstängd i webbläsarna', State: 'on', Detail: 'Chrome, Edge, Brave, Firefox' }],
  };
  const w = boot(App), { ctx, el, listeners } = w;
  await ctx.__start(); // asks Go for the language, as the app does
  const root = ctx.document.documentElement;
  if (root.lang !== code) fail(`the page must say lang="${code}", not "${root.lang}"`);
  if (!!root.classList.h12 !== !!lang.Hour12) fail('the page must be marked h12 exactly when the clock has AM and PM, so the hour marks get room');
  // The theme: the system's when nothing is chosen (light here, Node has no system
  // preference), a choice from the View menu, and Go told about it for the window.
  if (root.dataset.theme !== 'light' || themes.at(-1) !== 'system false') fail('without a choice the theme follows the system, and Go is told');
  vm.runInContext("setTheme('dark')", ctx);
  if (root.dataset.theme !== 'dark' || themes.at(-1) !== 'dark true') fail('choosing Dark');
  vm.runInContext("setTheme('nonsense')", ctx);
  if (root.dataset.theme !== 'light' || ctx.__S.theme !== 'system') fail('an unknown theme means the same as the system');
  vm.runInContext('ACTIONS.toggletheme()', ctx);
  if (root.dataset.theme !== 'dark' || !el('#themebtn').innerHTML.includes('<svg')) fail('the button at the foot of the sidebar turns the theme dark');
  if (!el('#brand').innerHTML.endsWith('</svg>Extra Blocker')) fail('only the name at the top of the sidebar');
  // At the foot of the sidebar, the language in use by its two letters, with its own name in the tip.
  await ctx.__refresh();
  if (!el('#language').innerHTML.includes(`title="${lang.Texts['lang.label']}: ${nameOf(code)}" aria-label="${lang.Texts['lang.label']}: ${nameOf(code)}"><svg`) || !el('#language').innerHTML.includes(`<span>${code}</span></button>`)) fail('the language button at the foot of the sidebar');
  vm.runInContext("setTheme('system')", ctx);

  const pages = ['overview', 'sites', 'apps', 'schedule', 'dns', 'text'];
  for (const layout of ['lists', 'pages']) {
    ctx.__S.layout = layout;
    for (const unlocked of [false, true]) {
      state.Unlocked = unlocked;
      for (const p of pages) {
        ctx.__S.page = p;
        try {
          await ctx.__refresh();
          const head = el('#head').innerHTML, html = head + el('#page').innerHTML;
          if (html.includes('data-act="langmenu"') || !el('#language').innerHTML.includes('data-act="langmenu"')) fail('language belongs in the sidebar only');
          const want = { overview: T('why.title'), sites: T('sites.exceptions'), apps: T('btn.add'), schedule: T(unlocked ? 'sched.addTime' : 'week.title'), dns: T('dns.known'), text: T('page.text') }[p];
          if (!html.includes(want)) fail(`${p}: missing "${want}"`);
          // The header stays at the top: a list's tabs live there, never in the scrolling page.
          if (layout === 'lists' && ['sites', 'apps', 'schedule'].includes(p) && (!head.includes('utabs') || el('#page').innerHTML.includes('utabs'))) fail(`${p}: the tabs must be in the fixed header`);
          // Now carries its time on the line itself, so the hour marks stay whole.
          if (p === 'schedule' && (!html.includes('class="nowtag"') || !html.includes(`>${ctx.__hourText(15)}</span>`))) fail('schedule: the time of now belongs on its line');
          if (p === 'schedule' && unlocked !== html.includes('weekedit on')) fail('schedule: the week must be drawable exactly when unlocked');
          // Unlocked, every list page has the switch that pauses the list, in both layouts.
          // Locked, an active list has none, since pausing needs the padlock.
          if (['sites', 'apps', 'schedule'].includes(p) && unlocked !== head.includes('data-act="listswitch"')) fail(`${p}: the list's switch must show exactly when unlocked`);
          if (p === 'dns' && head.includes('data-act="howto"')) fail('dns: the explanation lives in the documentation, not in the app');
          if (p === 'sites' && !html.includes('data-scroll=')) fail('sites: the lists must scroll on their own');
          // Locked: only blocking can be added. The exception field is switched off.
          // The field searches either way, but an exception can only be added unlocked.
          if (p === 'sites' && !unlocked && !/data-act="addrule" data-exc="1"[^>]*disabled/.test(html)) fail('sites: adding an exception must be off while locked');
          if (p === 'sites' && unlocked && /data-act="addrule" data-exc="1"[^>]*disabled/.test(html)) fail('sites: adding an exception must work while unlocked');
          if (p === 'sites' && /data-act="addrule" data-exc="0"[^>]*disabled/.test(html)) fail('sites: adding a block is always allowed');
          if (p === 'sites' && /id="in-[be]"[^>]*disabled/.test(html)) fail('sites: searching must always work');
          if (p === 'schedule' && unlocked && !html.includes('data-act="daychip"')) fail('schedule: the list of times must be there when unlocked');
          if (/[;–—；]/.test(visible(html))) fail(`${p}: semicolon or dash in visible text`);
          if (/undefined|NaN|\[object Object\]/.test(html)) fail(`${p}: ${html.match(/.{40}(undefined|NaN|\[object Object\]).{20}/)}`);
          if (unlocked && p === 'sites' && !html.includes('data-act="rmrule"')) fail('unlocked sites have no delete buttons');
          if (!unlocked && p === 'sites' && html.includes('data-act="rmrule"')) fail('locked sites show delete buttons');
        } catch (e) { fail(`${p} (${layout}, unlocked=${unlocked}): ${e.stack}`); }
      }
    }
    const side = el('#sidebar').innerHTML;
    if (layout === 'lists' && !side.includes(T('side.lists'))) fail('lists layout has no Lists section');
    if (layout === 'pages' && !side.includes(T('page.sites'))) fail('pages layout has no Websites');
  }
  if (!el('#sidebar').innerHTML.includes(T('page.dns'))) fail('sidebar');
  // Every language but the two written by hand says it is machine translated.
  ctx.__S.page = 'overview';
  await ctx.__refresh();
  if (el('#page').innerHTML.includes('data-act="reportlang"') !== !!lang.Texts['lang.machine']) fail('the note that the language is machine translated');
  const mode = state.Mode;
  state.Mode = 'trial';
  await ctx.__refresh();
  const overview = el('#page').innerHTML;
  if (!el('#statuscard').innerHTML.includes(T('card.dev')) || overview.includes(T('card.dev'))) fail('development mode belongs in the sidebar only');
  if ((overview.match(/data-act="inspectday"/g) || []).length !== 7) fail('each day must be inspectable');
  vm.runInContext('ACTIONS.inspectday({ dataset: { day: "2" } })', ctx);
  if (el('#agenda').hidden) fail('day did not expand');
  vm.runInContext('ACTIONS.inspectday({ dataset: { day: "2" } })', ctx);
  if (!el('#agenda').hidden) fail('day did not close');
  // Only the app's own window can be quit from the box, not a browser.
  const box = runtime => { vm.runInContext(`window.runtime = ${runtime}; renderChrome()`, ctx); return el('#statuscard').innerHTML.includes('data-act="quitdev"'); };
  vm.runInContext('var keptRuntime = window.runtime', ctx);
  if (!box('{ Quit() {} }')) fail('the development box must be able to quit the app');
  if (box('{}')) fail('a browser has no app to quit');
  vm.runInContext('window.runtime = keptRuntime', ctx);
  state.Mode = mode;
  // Following one list: the highlight is drawn into the page, so the redraw every 20
  // seconds keeps it while the pointer stands still. Bars show a quick tip, not a title.
  const first = state.Lists[0].ID;
  vm.runInContext(`highlight(${JSON.stringify(first)})`, ctx);
  await ctx.__refresh();
  const lit = el('#page').innerHTML;
  if (!lit.includes(`listrow hl" data-highlight="${first}"`)) fail('the highlighted list must stay highlighted through a redraw');
  if (fx.Weeks.length > 1 && !lit.includes('lane dim')) fail('the other lists must stay faded through a redraw');
  if (/class="seg"[^>]* title=/.test(lit) || !lit.includes('data-tip=')) fail('bars carry their tip text, not a slow title');
  vm.runInContext('highlight(null)', ctx);
  if ((overview.match(/data-act="listshortcut"/g) || []).length !== state.Lists.length * 3) fail('missing list shortcuts');
  await vm.runInContext("ACTIONS.listshortcut({dataset:{page:'sites',id:S.state.Lists[0].ID}})", ctx);
  if (ctx.__S.page !== 'sites' || ctx.__S.list.ID !== state.Lists[0].ID) fail('website shortcut');
  let adds = 0;
  App.AddRule = async () => { adds++; return {OK:false}; };
  el('#modal').hidden = true;
  const input = el('#in-b');
  let focused = false;
  input.focus = () => { focused = true; };
  input.select = () => {};
  ctx.__S.page = 'overview';
  await ctx.shieldNavigate('add', first);
  if (!focused || ctx.__S.page !== 'sites' || ctx.__S.list.ID !== first || adds) fail('shield website shortcut');
  focused = false;
  await ctx.shieldNavigate('add', 'missing');
  if (focused || adds) fail('shield must not fall back to another list');
  input.id = 'in-b';
  input.value = 'new.example';
  const enter = {key:'Enter',target:input,preventDefault(){}};
  // Enter adds, as Block does. A second Enter while the first is saving, or a held
  // key, must not add again.
  listeners.keydown(enter);
  listeners.keydown(enter);
  listeners.keydown({...enter,repeat:true});
  if (adds !== 1) fail('Enter must add once, with duplicate protection');
  ctx.__S.page = 'overview';
  await ctx.__refresh();
  // The legend opens the corresponding schedule, including from the pages layout.
  if (!el('#page').innerHTML.includes('data-act="openschedule"')) fail('missing schedule shortcut');
  await vm.runInContext('ACTIONS.openschedule({ dataset: { id: S.state.Lists[0].ID } })', ctx);
  if (ctx.__S.page !== 'schedule' || ctx.__S.week.id !== state.Lists[0].ID) fail('schedule shortcut');

  // Cancelling a drag restores the draft as it was before the pointer moved.
  el('#weflag').remove = () => {};
  const recovered = vm.runInContext(`(() => {
    const w = S.week, before = w.cov.slice();
    drag = {week:w, base:before.slice(), selection:{d:1,s:30}};
    w.cov.fill(1);
    cancelDrag();
    return drag === null && w.sel.s === 30 && before.every((v,i) => w.cov[i] === v);
  })()`, ctx);
  if (!recovered) fail('cancelled drag changed the schedule');

  state.Unlocked = true;
  await ctx.__refresh();
  const draft = ctx.__S.week;
  const start = draft.periods[0].Start;
  const beforeDays = draft.periods[0].Days.join();
  const run = script => vm.runInContext(script, ctx);
  run("ACTIONS.daygroup({dataset:{i:0,group:'weekends'}})");
  if (draft.periods[0].Days.join() !== '0,6') fail('weekend preset');
  await run('ACTIONS.undoweek()');
  if (draft.periods[0].Days.join() !== beforeDays || draft.dirty) fail('undo preset');
  await ctx.__refresh();
  await run('ACTIONS.redoweek()');
  if (draft.periods[0].Days.join() !== '0,6') fail('redo after refresh');
  await run('ACTIONS.undoweek()');
  run('setAllDay(0,true); setAllDay(0,false)');
  if (draft.periods[0].Start !== start || draft.redo.length) fail('all day restoration or history branch');
  if (!run("scheduledTime(coverageOf([{Days:[6], Start:'22:00',End:'01:00'}, {Days:[0],Start:'00:00',End:'01:30'}])) === t('dur.h',{n:3})+' '+t('dur.min',{n:30})")) fail('weekly duration across Sunday');
  vm.runInContext("setTime(0,'start','')", ctx);
  if (!draft.invalid || !draft.dirty || draft.periods[0].Start !== '') fail('empty time treated as midnight');
  state.Unlocked = false;
  await ctx.__refresh();
  if (ctx.__S.week !== draft || el('#page').innerHTML.includes('weekedit on')) fail('locked draft');
  state.Unlocked = true;
  await ctx.__refresh();
  if (ctx.__S.week !== draft || !draft.invalid) fail('unlock lost the incomplete draft');
  await run('ACTIONS.undoweek()');
  if (draft.invalid || draft.periods[0].Start !== start) fail('undo invalid row after unlock');
  await run('ACTIONS.redoweek()');
  if (!draft.invalid) fail('redo invalid row');
  draft.periods[0].Start = start;
  vm.runInContext('periodsEdited(false); S.week.cov[0] ^= 1; schedState()', ctx);
  let resolveSave;
  App.SaveWeek = () => new Promise(resolve => { resolveSave = resolve; });
  const saving = vm.runInContext('ACTIONS.saveweek()', ctx);
  draft.cov[1] ^= 1;
  resolveSave({OK:true});
  await saving;
  if (ctx.__S.week !== draft || !draft.dirty || draft.orig[1] === draft.cov[1]) fail('lost edit during save');
  ctx.__S.week = null;

  // Refresh after unlocking preserves unsaved changes in the configuration editor.
  ctx.__S.page = 'text';
  state.Unlocked = false;
  await ctx.__refresh();
  const original = el('#text').value;
  el('#text').value += 'example.org';
  state.Unlocked = true;
  await ctx.__refresh();
  if (el('#text').value !== original + 'example.org') fail('unlock discarded the draft');
  let saves = 0;
  App.SaveText = async (value, base) => {
    if (base !== original || value !== original + 'example.org') fail('wrong editor snapshot');
    saves++;
    return {OK:false};
  };
  await vm.runInContext('Promise.all([saveText(), saveText()])', ctx);
  if (saves !== 1 || el('#text').readOnly || el('#text').value !== original + 'example.org') fail('failed save lost draft or sent twice');
  // An error is said above the text with its line, and cannot be saved. Without one the
  // band says that nothing is saved yet.
  const band = r => { ctx.checked = r; vm.runInContext('textBand(checked)', ctx); return el('#textstatus'); };
  if (!band({ Changed: true, Errors: ['Line 3: x', 'Line 5: y'], Line: 3 }).innerHTML.includes('Line 3: x') || !el('[data-act="savetext"]').disabled || el('#text').style['--line'] !== 3) fail('an error must be shown and stop saving');
  if (band({ Changed: true }).hidden || el('[data-act="savetext"]').disabled) fail('an unsaved text must say so and be savable');
  if (!band({ Changed: false }).hidden) fail('nothing to say about an unchanged text');
  // Import: a good file can be saved at once, one with errors or one that needs unlocking cannot.
  const inBox = r => { ctx.checked = r; vm.runInContext("importBox('a.txt', checked)", ctx); const h = el('#sheet').innerHTML; ctx.closeModal(); return h; };
  if (!inBox({ Changed: true, Lists: ['A', 'B'] }).includes('id="yes"')) fail('a good file must be savable at once');
  if (inBox({ Changed: true, Lists: ['A'], Errors: ['Line 3: x'], Line: 3 }).includes('id="yes"')) fail('a file with errors must not be savable');
  if (inBox({ Changed: true, Lists: [] }).includes('id="yes"')) fail('a file without lists must not be savable');
  state.Unlocked = false;
  if (inBox({ Changed: true, Lists: ['A'], Reasons: ['Removes B'] }).includes('id="yes"')) fail('loosening needs the padlock first');
  state.Unlocked = true;
  // Cancel a navigation attempt. The original document and draft must both survive.
  const confirm = vm.runInContext('confirmBox', ctx);
  let asked = false;
  ctx.rejectDiscard = async () => { asked = true; return false; };
  await vm.runInContext("confirmBox = rejectDiscard; ACTIONS.nav({dataset:{page:'overview'}})", ctx);
  if (!asked || ctx.__S.page !== 'text' || el('#text').value !== original + 'example.org') fail('leaving the draft without consent');
  asked = false;
  el('#modal').hidden = true;
  await ctx.shieldNavigate('add', 'missing');
  if (asked) fail('missing menu list must not prompt to discard');
  await ctx.shieldNavigate('add', first);
  if (!asked || ctx.__S.page !== 'text' || el('#text').value !== original + 'example.org') fail('shield discarded the draft');
  ctx.confirmBox = confirm;

  // A domain past the first batch is reachable both by browsing and searching.
  const sample = { ID:'large', BlockRules:Array.from({length:731}, (_,i) => ({Display:'site'+i+'.example', Text:'site'+i+'.example'})) };
  ctx.sample = sample;
  const results = () => vm.runInContext('ruleResults(sample, false)', ctx);
  if (!results().html.includes('data-act="morerules"')) fail('no way to browse the remaining rules');
  vm.runInContext("ruleLimits.set('b:large', 750)", ctx);
  if (!results().html.includes('site730.example')) fail('the last rule cannot be reached');
  ctx.__S.q['b:large'] = ' SITE730 ';
  if (!results().html.includes('<mark>site730</mark>') || !results().count.includes('731')) fail('search must trim and highlight the matching rule');
  ctx.__S.q['b:large'] = 'xn--bcher-kva';
  sample.BlockRules.push({Text:'xn--bcher-kva.example',Display:'bücher.example'});
  if (!results().html.includes('bücher.example')) fail('canonical domain search');

  el('#text').value = original;

  // A stale overview must not overwrite the next page when its week arrives late.
  const weeks = App.Weeks;
  let finish, started;
  const waiting = new Promise(resolve => { started = resolve; });
  App.Weeks = () => new Promise(resolve => { finish = resolve; started(); });
  ctx.__S.page = 'overview';
  const pending = ctx.__refresh();
  await waiting;
  ctx.__S.page = 'text';
  await ctx.__refresh();
  finish(fx.Weeks);
  await pending;
  if (!el('#page').innerHTML.includes('id="text"')) fail('stale page replaced the editor');
  App.Weeks = weeks;

  // A newer version shows at the foot of the sidebar, and is installed while the card
  // says how far it has come. The app starts again only when the service is done.
  await vm.runInContext('checkUpdate()', ctx);
  if (!el('#update').hidden) fail('no card without a newer version');
  const checkUpdate = App.CheckUpdate;
  App.CheckUpdate = async () => ({ OK: true, Current: '0.1.0', Latest: '0.2.0' });
  await vm.runInContext('checkUpdate()', ctx);
  if (el('#update').hidden || !el('#update').innerHTML.includes('0.2.0') || !el('#update').innerHTML.includes('data-act="update"')) fail('the card for a newer version');
  vm.runInContext('globalThis.__pause = pauseFor; pauseFor = async () => {}', ctx);
  const cards = [], restarted = [];
  const steps = [{ OK: true, Stage: 'downloading', Percent: 40 }, { OK: false }, { OK: true, Stage: '' }, { OK: true, Stage: 'done', Service: '0.2.0' }];
  App.UpdateProgress = async () => { cards.push(el('#update').innerHTML); return steps.shift(); };
  App.Restart = async () => { restarted.push(steps.length); return { OK: true }; };
  await vm.runInContext('runUpdate()', ctx);
  if (restarted.join() !== '0' || !cards[1].includes('width:40%') || !cards[2].includes(T('update.installing'))) fail('updating: ' + restarted + cards.join('\n'));
  vm.runInContext('UPDATE.running = null', ctx);
  App.UpdateProgress = async () => ({ OK: true, Stage: 'failed' });
  await vm.runInContext('runUpdate()', ctx);
  if (restarted.length !== 1 || !el('#sheet').innerHTML.includes(T('update.failedTitle')) || vm.runInContext('UPDATE.running', ctx)) fail('a failed update');
  vm.runInContext("closeModal(); UPDATE.latest = ''; drawUpdate(); pauseFor = __pause", ctx);
  App.CheckUpdate = checkUpdate;

  // From Homebrew: names and descriptions, an app already on the computer left out.
  ctx.__S.layout = 'lists'; ctx.__S.page = 'apps'; ctx.__S.src = 'brew';
  ctx.__S.apps = [{ Name: 'Signal', Kind: 'signingID', TeamID: 'U68MSDN6DR', BundleID: 'org.whispersystems.signal-desktop' }];
  // Without a network it says why, and asks again the next time the page is drawn.
  const homebrew = App.HomebrewApps;
  let askedBrew = 0;
  App.HomebrewApps = async () => { askedBrew++; throw new Error('no network'); };
  await vm.runInContext('loadCasks()', ctx);
  if (!vm.runInContext('brewRows(S.list)', ctx).includes('no network')) fail('why there is no list from Homebrew');
  App.HomebrewApps = async () => { askedBrew++; return homebrew(); };
  await vm.runInContext('loadCasks()', ctx);
  if (askedBrew !== 2 || !vm.runInContext('brewRows(S.list)', ctx).includes('Discord')) fail('the network is back, and so must the list from Homebrew be');
  await vm.runInContext('loadCasks()', ctx);
  if (askedBrew !== 2) fail('the list from Homebrew lasts a day');
  ctx.__S.casksAt -= 25 * 3600 * 1000;
  await vm.runInContext('loadCasks()', ctx);
  if (askedBrew !== 3) fail('the list from Homebrew is asked for again after a day');
  App.HomebrewApps = homebrew;
  ctx.__S.caskInfo = {}; // nothing known about them yet
  await ctx.__refresh();
  const brewHTML = el('#page').innerHTML;
  if (!brewHTML.includes(T('apps.brew')) || !brewHTML.includes('Discord') || !brewHTML.includes('data-act="addcask"')) fail('homebrew list');
  if (brewHTML.includes('>Signal<')) fail('homebrew must leave out apps already on the computer');
  // A row has the size and the icon when they are known, and asks for the size when not.
  if (!brewHTML.includes('data-size="discord"')) fail('an unknown size must be asked for');
  await vm.runInContext('loadKnown()', ctx);
  const known = vm.runInContext('brewRows(S.list)', ctx);
  if (known.includes('data-size') || !/class="size">12\sMB</.test(known) || !known.includes('data-icon="com.hnc.Discord"') && !known.includes('class="icon img"')) fail('known size and icon: ' + known);
  vm.runInContext("S.caskInfo = {}; sizeWait.add('discord'); askSizes()", ctx);
  await new Promise(resolve => setImmediate(resolve));
  if (vm.runInContext('S.caskInfo.discord.s', ctx) !== 576959429) fail('the size was not asked for');
  if (vm.runInContext('sizeText(0)', ctx) !== '' || !/^1[.,]2\sGB$/.test(vm.runInContext('sizeText(1.2e9)', ctx))) fail('size text');
  if (el('#page').innerHTML.includes(T('apps.blocksNone')) !== !fx.List.AppItems.length) fail('apps heading');
  ctx.__S.src = 'local';
  // While an app is downloaded its row has a way to cancel, and the plus is back at once.
  ctx.__S.src = 'brew';
  let finishAdding;
  App.AddCask = () => new Promise(resolve => { finishAdding = resolve; });
  const adding = vm.runInContext("addCask('discord')", ctx);
  await ctx.__refresh();
  if (!el('#page').innerHTML.includes('data-act="cancelcask" data-t="discord"')) fail('no way to cancel a download');
  await vm.runInContext("cancelCask('discord')", ctx);
  finishAdding({ OK: false, Message: '' });
  await adding;
  await ctx.__refresh();
  if (cancelled.join() !== 'discord' || !el('#page').innerHTML.includes('data-act="addcask" data-t="discord"')) fail('a cancelled download must have its plus back');
  // Scrolling to the end draws ten more, until there are no more.
  const fewCasks = ctx.__S.casks;
  ctx.__S.casks = Array.from({ length: 172 }, (_, i) => ({ t: 'app' + i, n: 'App ' + i, d: '', a: [], r: i + 1 }));
  const drawn = () => (vm.runInContext('brewRows(S.list)', ctx).match(/data-act="addcask"/g) || []).length;
  const scrollCands = top => { Object.assign(el('#cands'), { scrollHeight: 6000, clientHeight: 400, scrollTop: top, insertAdjacentHTML() {} }); vm.runInContext("moreCasks($('#cands'))", ctx); return drawn(); };
  if (drawn() !== 150 || scrollCands(1000) !== 150) fail('150 rows until the end is near');
  if (scrollCands(5500) !== 160 || scrollCands(5500) !== 170 || scrollCands(5500) !== 172 || scrollCands(5500) !== 172) fail('ten more rows at the end of the list');
  ctx.__S.casks = fewCasks;
  ctx.__S.src = 'local';
  // An icon that is not found, as before the computer's apps have been read, is asked for again.
  const letter = { dataset: { icon: 'com.example.app' }, style: {}, isConnected: true, innerHTML: 'E', classList: { add() {} }, removeAttribute() { delete this.dataset.icon; } };
  const icons = App.AppIcon, everything = ctx.document.querySelectorAll;
  ctx.document.querySelectorAll = s => (s === '[data-icon]' && letter.dataset.icon ? [letter] : []);
  App.AppIcon = async () => '';
  vm.runInContext('loadIcons()', ctx);
  await vm.runInContext('iconQueue', ctx);
  if (letter.innerHTML !== 'E') fail('an app without an icon has its letter');
  App.AppIcon = icons;
  vm.runInContext('loadIcons()', ctx);
  await vm.runInContext('iconQueue', ctx);
  if (!letter.innerHTML.includes('<img') || letter.dataset.icon) fail('an icon that was not found the first time');
  ctx.document.querySelectorAll = everything;
  // An app that is uninstalled leaves the computer's apps when the page is drawn again.
  const installedApps = App.InstalledApps;
  App.InstalledApps = async () => (await installedApps()).filter(a => a.Name !== 'Signal');
  await ctx.__refresh();
  await vm.runInContext('loadApps()', ctx);
  if (vm.runInContext('candidateRows(S.list)', ctx).includes('Signal')) fail('an uninstalled app is still offered');
  App.InstalledApps = installedApps;
  // Where apps are not closed the page says so.
  state.AppsNote = 'Testversion.';
  await ctx.__refresh();
  if (!el('#page').innerHTML.includes('Testversion. <button class="linkbtn" data-act="santa">')) fail('the note on apps');
  state.AppsNote = '';
  // With Santa the apps cannot start, except those that Santa cannot stop.
  const items = fx.List.AppItems;
  fx.List.AppItems = [{ Key: 'a', Name: 'Signal', Robust: true }, { Key: 'b', Name: 'Spel', Detail: 'CrossOver', Late: true }];
  for (const [s, key, late] of [['missing', 'apps.inListIntro', 0], ['waiting', 'santa.waiting', 0], ['running', 'santa.running', 1]]) {
    state.Santa = s;
    await ctx.__refresh();
    const html = el('#page').innerHTML;
    if (!html.includes(T(key)) || html.split(T('santa.late') + '</div>').length - 1 !== late) fail(`the line on apps with Santa ${s}`);
  }
  fx.List.AppItems = items;
  // The guide for Santa: what is left to do, and it notices by itself when it is done.
  const says = (help, ...want) => { vm.runInContext('drawSanta', ctx)({ Command: 'brew install --cask santa', ...help }); const h = el('#sheet').innerHTML; if (/[;–—]/.test(visible(h)) || h.includes('undefined')) fail('santa guide: text'); return want.every(x => h.includes(x)) && h; };
  const install = 'data-act="installsanta"', brew = 'data-act="openbrew"';
  if (!says({ State: 'missing', Brew: true, Admin: true }, install, brew, 'brew install --cask santa')) fail('santa guide: install');
  if ((says({ State: 'missing', Brew: false, Admin: true }, brew, T('santa.needsBrew')) || install).includes(install)) fail('santa guide: Homebrew first');
  const standard = says({ State: 'missing', Brew: true, Admin: false }, T('santa.standard'));
  if (!standard || standard.includes(install) || standard.includes(brew)) fail('santa guide: a standard account cannot install');
  if (!says({ State: 'waiting', Brew: true, Admin: true }, 'data-act="santasettings"', T('santa.approveWhere'))) fail('santa guide: approve');
  if ((says({ State: 'running', Brew: true, Admin: true }, T('santa.doneTitle')) || 'btn primary').includes('btn primary')) fail('santa guide: done');
  let help = { State: 'missing', Brew: true, Admin: true, Command: 'x' };
  App.Santa = async () => help;
  App.InstallSanta = async () => ({ OK: true, Message: 'Terminal.' });
  await vm.runInContext('ACTIONS.santa()', ctx);
  await vm.runInContext('ACTIONS.installsanta()', ctx);
  if (el('#santastate').textContent !== 'Terminal.') fail('santa guide: what Install answered');
  help = { ...help, State: 'waiting' };
  await w.tick();
  if (!el('#sheet').innerHTML.includes('data-act="santasettings"')) fail('the guide must notice Santa by itself');
  vm.runInContext('closeModal()', ctx);
  state.Santa = ''; await ctx.__refresh();
  if (/[;–—]/.test(visible(el('#page').innerHTML))) fail('semicolon or dash in visible text');
  // DNS protection: only a Mac's browser profile has Install. It opens a guide that
  // hands the profile over and then notices by itself when it is in.
  state.Checks = [
    { Key: 'browser', Title: 'Säker DNS avstängd i webbläsarna', State: 'off', Detail: 'inte installerad', Fix: 'profile' },
    { Key: 'firewall', Title: 'Brandvägg: bara Extra Blocker får fråga DNS', State: 'off', Detail: 'inte på än', Fix: '' }];
  ctx.__S.page = 'dns';
  await ctx.__refresh();
  if ((el('#page').innerHTML.match(/data-act="profileguide"/g) || []).length !== 1) fail('dns: exactly the browser profile must have Install');
  const settle = async () => { for (let i = 0; i < 40; i++) await new Promise(r => setImmediate(r)); };
  const protections = App.Protections;
  App.Protections = async () => state.Checks;
  const look = el('#sheet').querySelector;
  el('#sheet').querySelector = el;
  await vm.runInContext('ACTIONS.profileguide()', ctx);
  const guide = el('#sheet').innerHTML;
  if (!guide.includes('<b>Extra Blocker: secure DNS off</b>') || !guide.includes('<b>Install</b>') || !guide.includes('System Settings') || guide.includes('id="skip"') || guide.includes('wizbar')) fail('the profile step on its own');
  if (/[;–—]/.test(visible(guide))) fail('guide: semicolon or dash in visible text');
  el('#yes').disabled = false;
  el('#yes').onclick(); // Open System Settings
  await settle();
  if (!el('#sheet').innerHTML.includes('id="profilewait"')) fail('the guide must say that it waits for the profile');
  await w.tick();
  if (!el('#sheet').innerHTML.includes('id="profilewait"')) fail('the guide waits until the profile is in');
  App.Protections = protections;
  await w.tick();
  el('#sheet').querySelector = look;
  if (!el('#sheet').innerHTML.includes('class="stepdone"') || !el('#sheet').innerHTML.includes(T('guide.done'))) fail('the guide must notice the profile by itself');
  // The sidebar's box shows only when something is wrong.
  const { Mode, Protecting } = state;
  Object.assign(state, { Mode: 'service', Protecting: true });
  await ctx.__refresh();
  if (!el('#statuscard').hidden) fail('no box in the sidebar while everything works');
  state.Protecting = false;
  await ctx.__refresh();
  if (el('#statuscard').hidden || !el('#statuscard').innerHTML.includes(T('card.partly'))) fail('the sidebar must say when the protection is not complete');
  Object.assign(state, { Mode, Protecting });
  // A paused list: grey status, the pause mark in the sidebar and the switch off.
  ctx.__S.layout = 'lists'; ctx.__S.page = 'sites';
  state.Lists = state.Lists.map((l, i) => i === 0 ? { ...l, Paused: true, Active: false, Status: 'Pausad till kl 06:00' } : l);
  fx.List.Paused = true; fx.List.Status = 'Pausad till kl 06:00';
  await ctx.__refresh();
  if (!el('#sidebar').innerHTML.includes('class="paused"') || !el('#head').innerHTML.includes('status paused') || el('#head').innerHTML.includes('switch on')) fail('a paused list must look paused');
  // A simulated time says that blocking follows the real clock, and has a way back.
  Object.assign(state, { Mode: 'service', Simulating: true, Time: 'Tue 01:20' });
  await ctx.__refresh();
  if (el('#simrow').hidden || !el('#simbtn').innerHTML.includes('Tue 01:20') || el('#simnote').hidden || el('#simnote').textContent !== ctx.__tx('sim.note') || el('#simswitch').title !== ctx.__tx('sim.back')) fail('simulated time');
  if (typeof vm.runInContext('ACTIONS.simmenu', ctx) !== 'function') fail('Simulate opens the day and time picker');
  // Locked, neither the time nor Simulate is shown.
  Object.assign(state, { Unlocked: false, Simulating: false });
  ctx.__S.page = 'overview';
  await ctx.__refresh();
  if (!el('#simrow').hidden || !el('#simnote').hidden) fail('Simulate needs the padlock');
  // After installing: Lock without a time, and the two arrows, which locking ends.
  Object.assign(state, { Unlocked: true, Setup: true, UnlockMinutes: 0 });
  ctx.__S.page = 'overview'; ctx.__S.tour = '';
  vm.runInContext('closeModal()', ctx); // the wizard is done
  await ctx.__refresh();
  if (!el('#lock').innerHTML.endsWith(ctx.__tx('lock.first'))) fail('the first lock has no time: ' + el('#lock').innerHTML);
  if (el('#tour').hidden || !el('#tour').innerHTML.includes(ctx.__tx('tour.list.title'))) fail('the first arrow points at the list');
  if (el('#tourshade').hidden || !el('#tourshade').style.clipPath.startsWith('path(evenodd')) fail('everything but the target is grey');
  if (el('#tour').innerHTML.includes('tourend')) fail('the first arrow has only Next');
  // The first lock shows every list with its times.
  const locks = await vm.runInContext('lockedLists()', ctx);
  if (!fx.List.ScheduleText.length || !fx.List.ScheduleText.every(x => locks.includes(x)) || !locks.includes(fx.List.Name) || !locks.includes(fx.List.Status)) fail('the first lock shows what it locks: ' + locks);
  const kept = [fx.List.ScheduleText, fx.List.Blocks, fx.List.Apps];
  Object.assign(fx.List, { ScheduleText: [], Blocks: 0, Apps: 0 });
  const empty = await vm.runInContext('lockedLists()', ctx);
  if (!empty.includes(T('sched.noTimes')) || !empty.includes(T('sites.noBlocks'))) fail('a list that blocks nothing says so: ' + empty);
  [fx.List.ScheduleText, fx.List.Blocks, fx.List.Apps] = kept;
  ctx.__S.page = 'sites';
  await ctx.__refresh();
  if (!el('#tour').innerHTML.includes(ctx.__tx('tour.lock.title'))) fail('opening the list goes on to the padlock');
  vm.runInContext('ACTIONS.tourend()', ctx);
  if (!el('#tour').hidden || !el('#tourshade').hidden) fail('Done ends the arrows');
  Object.assign(state, { Unlocked: false, Setup: false });
  await ctx.__refresh();
  if (ctx.__S.tour) fail('another new installation shows the arrows again');
  // Without the service the app shows only the line that installs it, and no practice
  // mode, whichever page the window showed last.
  state = { NeedsSetup: true };
  ctx.__S.page = 'dns';
  await ctx.__refresh();
  const setup = el('#page').innerHTML;
  if (setup.includes('data-act="langmenu"') || !el('#language').innerHTML.includes('data-act="langmenu"')) fail('language belongs in the sidebar only');
  if (!setup.includes('install.sh | sh') || !setup.includes('data-act="copyinstall"') || /CreateDemo|data-act="setup"/.test(setup)) fail('the page without the service');
  if (!ctx.document.body.classList.contains('down')) fail('without the service the sidebar leads nowhere');
  // On its way up, and stopped with a way to start it, neither asks to install again.
  state = { NeedsSetup: true, Service: 'starting' };
  await ctx.__refresh();
  if (!el('#page').innerHTML.includes(T('down.starting')) || /installcmd|startservice/.test(el('#page').innerHTML)) fail('the page while the service starts');
  state = { NeedsSetup: true, Service: 'stopped' };
  await ctx.__refresh();
  if (!el('#page').innerHTML.includes('data-act="startservice"') || el('#page').innerHTML.includes('installcmd')) fail('the page for a stopped service');
  let during = '';
  App.StartService = async () => { during = el('#page').innerHTML; state = fx.State; return { OK: true, Message: '' }; };
  ctx.__S.page = 'overview';
  await vm.runInContext('ACTIONS.startservice()', ctx);
  if (!during.includes(T('down.starting')) || el('#page').innerHTML.includes('class="setup"') || ctx.document.body.classList.contains('down')) fail('starting the service again brings the lists back');
  // Every key the pages asked for is in the language files.
  if (ctx.__missing.length) fail(`texts missing: ${[...new Set(ctx.__missing)].join(', ')}`);
}

// The language picker: the computer's language first, then the 15 by their own names.
// A choice changes every text at once, and the window keeps it: a
// window opened again asks Go for it before it draws anything.
async function picker() {
  const fx = JSON.parse(fixtures);
  const fail = msg => { failures++; console.log(`FAIL [picker] ${msg}`); };
  const computer = 'sv', stored = {}, asked = [];
  const App = {
    // As Go answers: '' is the computer's language, and a tag it does not know is English.
    FitWindow: async () => {}, ForgetPassword: async () => {}, StartLanguage: async () => '', SetLanguage: async tag => { asked.push(tag); return language(tag === '' ? computer : CHOICES.some(c => c.Code === tag) ? tag : 'en', computer); },
    SetTheme: async () => {}, State: async () => fx.State, List: async () => fx.List, Weeks: async () => fx.Weeks,
    NowMinute: async () => 2 * 1440 + 850, Why: async () => fx.Why, Text: async () => fx.Text, CheckText: async () => ({ Changed: false }),
  };
  const say = (code, key) => language(code).Texts[key];
  const settle = () => new Promise(resolve => setTimeout(resolve, 20)); // what the window started
  let w;
  // A window starts by itself once its scripts are in, as the app does.
  const open = async () => {
    if (w && w.ctx.__missing.length) fail(`texts missing: ${[...new Set(w.ctx.__missing)].join(', ')}`);
    w = boot(App, stored);
    await settle();
  };
  const root = () => w.ctx.document.documentElement;
  const run = script => vm.runInContext(script, w.ctx);
  const openMenu = () => { run('ACTIONS.langmenu($("#langbtn"))'); return w.el('created').innerHTML; };
  // A click in the menu, and what it starts.
  const choose = async code => {
    openMenu();
    w.el('created').on.click({ stopPropagation() {}, target: { closest: () => ({ dataset: { lang: code } }) } });
    await settle();
  };

  await open();
  if (asked.join() !== '' || root().lang !== computer || run('S.language') !== '') fail(`at first the computer's language: asked ${JSON.stringify(asked)}, lang=${root().lang}`);
  // The menu: the computer's language first and ticked, saying which it is, then the
  // 9 in Go's order, each by its own name.
  const menu = openMenu();
  const order = [...menu.matchAll(/data-lang="([\w-]*)"/g)].map(m => m[1]);
  if (order.join() !== ['', ...CHOICES.map(c => c.Code)].join()) fail(`the menu's order: ${order.join()}`);
  if (!/aria-checked="true" class="on" data-lang=""/.test(menu) || (menu.match(/aria-checked="true"/g) || []).length !== 1) fail('the computer\'s language must be the one ticked');
  if (!menu.includes(say(computer, 'lang.system')) || !menu.includes(`<small><span lang="${computer}" dir="auto">${nameOf(computer)}</span></small>`)) fail('the computer\'s language must say which it is');
  for (const c of CHOICES) if (!menu.includes(`<span lang="${c.Code}" dir="auto">${c.Name}</span>`)) fail(`${c.Code} by its own name`);

  // Traditional Chinese: Go and the window are told, and every text changes.
  run("S.apps = [{ Name: 'Steam', Detail: 'Via sökväg (CrossOver)' }]");
  await choose('zh-Hant');
  if (asked.at(-1) !== 'zh-Hant' || stored.language !== 'zh-Hant' || run('S.language') !== 'zh-Hant') fail(`choosing traditional Chinese: asked ${asked.at(-1)}, kept ${stored.language}`);
  if (root().lang !== 'zh-Hant') fail(`the page must follow the language: lang=${root().lang}`);
  if (!w.el('#head').innerHTML.includes(say('zh-Hant', 'page.overview')) || !w.el('#sidebar').innerHTML.includes(say('zh-Hant', 'page.dns'))) fail('every text must change at once');
  if (!w.el('#language').innerHTML.includes(`title="${say('zh-Hant', 'lang.label')}: ${nameOf('zh-Hant')}" aria-label="${say('zh-Hant', 'lang.label')}: ${nameOf('zh-Hant')}"><svg`) || !w.el('#language').innerHTML.includes('<span>zh-Hant</span></button>') || !w.el('#themebtn').title.startsWith(say('zh-Hant', 'menu.theme'))) fail('the language and theme buttons must change too');
  if (run('S.apps') !== null) fail('what Go wrote in the language before must be asked for again');
  if (!/aria-checked="true" class="on" data-lang="zh-Hant"/.test(openMenu())) fail('traditional Chinese must be ticked now');

  // A window opened again asks Go for traditional Chinese before it draws anything.
  let n = asked.length;
  await open();
  if (asked.slice(n).join() !== 'zh-Hant' || root().lang !== 'zh-Hant' || !w.el('#head').innerHTML.includes(say('zh-Hant', 'page.overview'))) fail(`the choice must survive a restart: asked ${asked.slice(n).join()}`);

  // An edited configuration file keeps what is typed while the page around it changes.
  run("S.page = 'text'");
  await w.ctx.__refresh();
  w.el('#text').value += 'example.org';
  const draft = w.el('#text').value;
  await choose('de');
  if (w.el('#text').value !== draft || !w.el('#head').innerHTML.includes(say('de', 'page.text'))) fail('the configuration file must keep its edit while its page changes language');
  w.el('#text').value = run('S.textOriginal');
  run("S.page = 'overview'");

  // Back to the computer's language, which the window keeps as no choice.
  await choose('');
  if (asked.at(-1) !== '' || stored.language !== '' || root().lang !== computer) fail(`back to the computer's language: kept ${JSON.stringify(stored.language)}, lang=${root().lang}`);

  // A kept value that is none of the languages means the computer's.
  stored.language = 'xx';
  n = asked.length;
  await open();
  if (asked.slice(n).join() !== 'xx,' || run('S.language') !== '' || stored.language !== '' || root().lang !== computer) fail(`an unknown language: asked ${JSON.stringify(asked.slice(n))}, kept ${JSON.stringify(stored.language)}`);
  if (w.ctx.__missing.length) fail(`texts missing: ${[...new Set(w.ctx.__missing)].join(', ')}`);
}

// The last step is where everything happens, in order, and only with the right password.
async function lastStep() {
  const fail = msg => { failures++; console.log(`FAIL [last step] ${msg}`); };
  const fx = JSON.parse(fixtures), sv = language('sv').Texts;
  const all = [{ Name: 'Alex', Admin: true, You: true }];
  let calls = [], stuck = false;
  const App = { FitWindow: async () => {}, ForgetPassword: async () => { calls.push('forget'); }, StartLanguage: async () => 'sv', SetLanguage: async () => language('sv'), SetTheme: async () => {}, State: async () => fx.State,
    List: async () => fx.DNSList, Weeks: async () => fx.Weeks, NowMinute: async () => 0, Why: async () => fx.Why,
    CreateAdmin: async (name, pw) => { calls.push(`create ${name} ${pw}`); return { OK: true, Account: { User: name, Name: name } }; },
    ChangePassword: async (user, pw) => { calls.push(`change ${user} ${pw}`); return { OK: true }; },
    MakeStandard: async (user, pw) => { calls.push(`standard ${user} ${pw}`); return stuck ? { OK: false, Message: 'stuck' } : { OK: true }; },
    Accounts: async () => ({ Name: 'Alex', Admin: false, Others: [{ User: 'itadmin', Name: 'itadmin' }], All: all, Session: 's1' }),
    LogOut: async () => { calls.push('logout'); return { OK: true }; }, Protections: async () => [] };
  const stored = { accounts: 'shown', profile: 'shown' }, w = boot(App, stored), run = code => vm.runInContext(code, w.ctx);
  const settle = async () => { for (let i = 0; i < 40; i++) await new Promise(r => setImmediate(r)); };
  // The elements are shared and never cleared, so each step is looked up in the page.
  w.el('#sheet').querySelector = s => w.el(s);
  w.el('#sheet').querySelectorAll = () => [];
  const press = async (password) => { w.el('#accagain').value = password; w.el('#yes').disabled = false; w.el('#yes').onclick(); await settle(); };
  await settle(); // the app starts by itself
  const open = async (admin, others, want) => { calls = []; run(`accountConfirm({ Name: 'Alex', Admin: ${admin}, Others: ${JSON.stringify(others)}, All: [] }, ${JSON.stringify(want)})`); await settle(); };
  const dev = run("devMenu(); $('#sheet').innerHTML");
  if (!dev.includes('data-devmode="several"') || !dev.includes('id="devlang"') || !dev.includes('data-devtheme="dark"')) fail('the development menu picks accounts, language and theme');
  // The guide leaves the window as after a new installation, however it was used.
  stored.layout = 'pages';
  run("Object.assign(S, { page: 'sites', layout: 'pages', tour: 'done', logOut: true, why: 'x', q: { b: 'x' } }); likeNew()");
  if (run("[S.page, S.layout, S.tour, S.logOut, S.why, Object.keys(S.q).length].join()") !== 'overview,lists,,false,,0' || 'layout' in stored) fail('the guide starts the window over');
  await open(true, [], { name: 'itadmin', password: 'paper-paper-1' });
  if (w.el('#sheet').innerHTML.includes('data-devmode')) fail('no development controls inside the wizard');
  if (!w.el('#sheet').innerHTML.includes('class="warnbox"')) fail('the warning is on the last step');
  let stopped = false;
  w.el('#accagain').onpaste({ preventDefault: () => { stopped = true; } });
  if (!stopped || w.el('#accerror').textContent !== sv['acc.confirm.nopaste']) fail('pasting is stopped');
  await press('paper-paper-2');
  if (calls.length || w.el('#accerror').textContent !== sv['acc.confirm.wrong']) fail('the wrong password changes nothing: ' + calls);
  stuck = true;
  await press('paper-paper-1');
  stuck = false;
  await press('paper-paper-1');
  if (calls.join() !== 'create itadmin paper-paper-1,standard itadmin paper-paper-1,standard itadmin paper-paper-1') fail('a second try does not create another administrator: ' + calls);
  if (!w.el('#sheet').innerHTML.includes(sv['acc.logout.btn']) || !w.el('#sheet').innerHTML.includes(sv['acc.logout.later'])) fail('log out now or later');
  w.el('#no').onclick();
  if (stored.logout !== 's1' || !run('logOutNotice()').includes(sv['acc.logout.btn']) || calls.includes('logout')) fail('Later leaves a reminder and does not log out');
  await run('checkLogOut()');
  if (!run('S.logOut')) fail('the reminder stays during the same login');
  App.Accounts = async () => ({ Session: 's2' });
  await run('checkLogOut()');
  if (run('S.logOut') || stored.logout) fail('the reminder goes after the next login');
  App.Accounts = async () => ({ Name: 'Alex', Admin: false, Others: [{ User: 'boss', Name: 'Boss' }], All: all, Session: 's1' });
  await open(false, [{ User: 'boss', Name: 'Boss' }], { admin: { User: 'boss', Name: 'Boss' }, name: 'Boss', password: 'paper-paper-1' });
  await press('paper-paper-1');
  if (calls.join() !== 'change boss paper-paper-1' || w.el('#sheet').innerHTML.includes(sv['acc.logout.btn'])) fail('a standard account changes only the password and need not log out: ' + calls);
  // That step has only Done, and Escape is the same: the password is forgotten and the main window comes.
  calls = [];
  w.el('#sheet').classList.contains = c => c === 'wizard';
  w.ctx.document.querySelector = s => (s === '#sheet #no' ? null : w.el(s));
  w.listeners.keydown({ key: 'Escape', target: {}, preventDefault() {} });
  await settle();
  if (calls.join() !== 'forget' || w.el('#sheet').innerHTML || !w.el('#modal').hidden) fail('Escape on the last step ends the wizard as Done does: ' + calls);
}

// The ways around the blocking come first in the wizard, each can be skipped, and what is
// on already is not asked for again.
async function dnsFirst() {
  const fail = msg => { failures++; console.log(`FAIL [dns first] ${msg}`); };
  const fx = JSON.parse(fixtures), sv = language('sv').Texts;
  const checks = { browser: 'off', firewall: 'off' };
  let calls = [], answer = { OK: true };
  const acc = { Available: true, Practice: false, Name: 'Alex', Admin: true, Others: [], All: [{ Name: 'Alex', Admin: true, You: true }] };
  const App = { FitWindow: async () => {}, ForgetPassword: async () => {}, StartLanguage: async () => 'sv', SetLanguage: async () => language('sv'), SetTheme: async () => {}, State: async () => fx.State,
    List: async () => fx.DNSList, Weeks: async () => fx.Weeks, NowMinute: async () => 0, Why: async () => fx.Why, Accounts: async () => acc,
    Protections: async () => Object.entries(checks).map(([Key, State]) => ({ Key, State })),
    InstallProfile: async () => { calls.push('profile'); return { OK: true }; }, InstallFirewall: async () => { calls.push('firewall'); return answer; } };
  const w = boot(App, { accounts: 'shown' }), html = () => w.el('#sheet').innerHTML;
  const settle = async () => { for (let i = 0; i < 40; i++) await new Promise(r => setImmediate(r)); };
  w.el('#sheet').querySelector = s => w.el(s);
  w.el('#sheet').querySelectorAll = () => [];
  w.ctx.document.querySelector = s => (s === '#profilewait' && !html().includes('id="profilewait"') ? null : w.el(s));
  const press = async id => { w.el('#yes').disabled = false; w.el(id).onclick(); await settle(); };
  const start = async a => { calls = []; w.ctx.__acc = a; vm.runInContext('accountHow(__acc)', w.ctx); await press('#yes'); };
  const on = (key, at) => html().includes(`<h3>${sv[key]}</h3>`) && html().includes(`aria-valuenow="${at}"`);
  await settle();

  await start(acc);
  if (!on('guide.title', 25) || !html().includes('id="skip"') || calls.length) fail('the browsers come first');
  await press('#yes');
  if (calls.join() !== 'profile' || !html().includes('id="profilewait"')) fail('it waits for the profile: ' + calls);
  const tick = w.tick;
  await press('#skip');
  if (!on('firewall.title', 40)) fail('a skipped profile leads to the firewall');
  checks.browser = 'on';
  await tick();
  if (!on('firewall.title', 40)) fail('a step that was left must not come back when the profile is in');
  answer = { OK: false, Message: sv['firewall.cancelled'] };
  await press('#yes');
  if (w.el('#accerror').textContent !== sv['firewall.retry']) fail('a cancelled firewall says that it is not on');
  answer = { OK: false, Message: 'why' };
  await press('#yes');
  if (w.el('#accerror').textContent !== 'why') fail('a firewall that fails says why');
  answer = { OK: true };
  checks.firewall = 'unknown'; // installed, and only an administrator can read its rules
  await press('#yes');
  if (!html().includes('class="stepdone"') || !html().includes(sv['firewall.on'])) fail('an installed firewall is on');
  await press('#yes');
  if (!on('acc.plan.accounts', 55)) fail('then the accounts');
  await press('#skip');
  if (!on('acc.partly', 100) || (html().match(/class="ok"/g) || []).length !== 2 || !html().includes(sv['acc.row'])) fail('skipped accounts are what is left');
  await start(acc);
  if (!on('acc.plan.accounts', 55) || calls.length) fail('what is on already is not asked for again');
  checks.firewall = 'off';
  await start(acc);
  if (!on('firewall.title', 40)) fail('only the firewall is left');

  // Development mode never reaches macOS.
  checks.browser = 'off';
  await start({ ...acc, Practice: true });
  await press('#yes');
  await w.tick(); await w.tick();
  if (calls.length || !html().includes('class="stepdone"')) fail('development mode only pretends: ' + calls);
  // Escape in a field of the dialog that stands in for the system's closes only that.
  const field = {};
  w.el('#sheet').querySelectorAll = s => (s === 'input' ? [field] : []);
  w.el('#sheet #no').click = () => w.el('#no').onclick();
  await press('#yes');
  await press('#yes');
  const escape = { key: 'Escape', target: field, preventDefault() {} };
  field.onkeydown(escape); // the field hears it first, and then the page
  await settle();
  w.listeners.keydown(escape);
  await settle();
  if (!on('firewall.title', 40) || w.el('#accerror').textContent !== sv['firewall.retry']) fail('Escape in the dialog for an administrator leads back to the firewall');
  if (w.ctx.__missing.length) fail(`texts missing: ${[...new Set(w.ctx.__missing)].join(', ')}`);
}

// On Linux the installation sees to the DNS, so the wizard is only about the accounts.
async function linuxGuide() {
  const fail = msg => { failures++; console.log(`FAIL [linux guide] ${msg}`); };
  const fx = JSON.parse(fixtures), sv = language('sv').Texts;
  let admin = true, wall = 'off';
  const calls = [];
  const App = { FitWindow: async () => {}, ForgetPassword: async () => {}, StartLanguage: async () => 'sv', SetLanguage: async () => language('sv'), SetTheme: async () => {}, State: async () => fx.State,
    List: async () => fx.DNSList, Weeks: async () => fx.Weeks, NowMinute: async () => 0, Why: async () => fx.Why,
    Protections: async () => [{ Key: 'browser', State: 'off' }, { Key: 'firewall', State: wall }], InstallFirewall: async () => { calls.push('firewall'); wall = 'on'; return { OK: true }; }, GoodPassword: async () => ({ OK: true }),
    CreateAdmin: async name => { calls.push('create'); return { OK: true, Account: { User: name, Name: name } }; },
    MakeStandard: async () => { calls.push('standard'); admin = false; return { OK: true, Message: '<rule>' }; },
    Accounts: async () => ({ Available: true, Practice: false, Name: 'Alex', Admin: admin, Groups: admin ? ['lxd', 'docker'] : [], Others: admin ? [] : [{ User: 'itadmin', Name: 'itadmin' }], All: [{ Name: 'Alex', Admin: admin, You: true }] }) };
  const w = boot(App, { accounts: 'shown' }), html = () => w.el('#sheet').innerHTML;
  const settle = async () => { for (let i = 0; i < 40; i++) await new Promise(r => setImmediate(r)); };
  await settle();
  w.ctx.document.body.classList.contains = c => c === 'os-linux';
  w.el('#sheet').querySelector = s => w.el(s);
  w.el('#sheet').querySelectorAll = () => [];
  const press = async id => { w.el('#yes').disabled = false; w.el(id).onclick(); await settle(); };
  vm.runInContext('api().Accounts().then(accountHow)', w.ctx);
  await settle();
  if (!html().includes(sv['acc.how.1']) || !html().includes(sv['acc.how.0'])) fail('the first step names the firewall and the accounts');
  await press('#yes');
  if (!html().includes(sv['firewall.intro']) || html().includes(sv['guide.title'])) fail('the firewall comes first, and no browser profile');
  await press('#no');
  if (!html().includes(sv['acc.how.1'])) fail('Back leads to the first step');
  await press('#yes');
  await press('#yes');
  if (!html().includes(sv['firewall.only'])) fail('the step says when the firewall is on');
  await press('#yes');
  if (!html().includes(sv['acc.plan.create'])) fail('the accounts come next');
  await press('#no');
  if (!html().includes(sv['firewall.only'])) fail('Back leads to the firewall');
  await press('#yes');
  await press('#yes');
  w.el('#accname').value = 'itadmin';
  w.el('#accpass').value = w.el('#accagain').value = 'abcd-efgh-jkmn-pqrs';
  await press('#yes');
  if (!html().includes('lxd, docker')) fail('the groups that are left are named before the change');
  await press('#yes');
  if (calls.join() !== 'firewall,create,standard') fail('first the firewall, then the administrator and the own account: ' + calls);
  if (!html().includes('&lt;rule&gt;') || html().includes(sv['guide.title']) || !html().includes(sv['firewall.on'])) fail('the last step names what is left and the firewall, and no profile');
  if (w.ctx.__missing.length) fail(`texts missing: ${[...new Set(w.ctx.__missing)].join(', ')}`);
}

// After installation the wizard opens by itself, once.
async function setupOrder() {
  const fail = msg => { failures++; console.log(`FAIL [setup] ${msg}`); };
  const fx = JSON.parse(fixtures), en = language('en');
  const run = async (admin, stored, installation = 'one') => {
    const state = { ...fx.State, NeedsSetup: false, DevAdmin: false, Checks: [{ Key: 'browser', Title: 'x', State: 'off', Detail: '', Fix: 'profile' }] };
    let changed = 0;
    const sizes = []; // the window's, 0 is the main window's
    const App = { FitWindow: async h => { sizes.push(h); }, ForgetPassword: async () => {}, StartLanguage: async () => 'sv', SetLanguage: async code => language(code || 'en'), SetTheme: async () => {}, State: async () => state,
      List: async () => fx.DNSList, Weeks: async () => fx.Weeks, NowMinute: async () => 0, Why: async () => fx.Why,
      Protections: async () => state.Checks,
      MakeStandard: async () => { changed++; return { OK: true }; }, MakeStandardMyself: async () => { changed++; return { OK: true }; },
      Installation: async () => installation,
      Accounts: async () => ({ Available: true, Practice: false, Name: 'Alex', Admin: admin, Others: admin ? [] : [{ User: 'boss', Name: 'Boss' }], All: [{ Name: 'Alex', Admin: admin, You: true }, ...(admin ? [] : [{ Name: 'Boss', Admin: true, You: false }])] }) };
    const w = boot(App, stored);
    w.el('#modal').hidden = true;
    w.el('#sheet').offsetHeight = 419.5;
    w.ctx.document.querySelector = s => (s.includes(':focus') ? null : w.el(s)); // nobody is typing
    const alone = []; // whether the wizard has the window, over time
    w.ctx.document.body.classList.toggle = (c, on) => { if (c === 'firstrun') alone.push(on); };
    await w.ctx.__start();
    for (let i = 0; i < 40; i++) await new Promise(r => setImmediate(r));
    const titles = [];
    const look = () => { if (!w.el('#modal').hidden) titles.push(w.el('#sheet').innerHTML); };
    look();
    const wizardAlone = alone.at(-1);
    let plan = '';
    if (titles.length) {
      await vm.runInContext('api().Accounts().then(a => accountPlan(a))', w.ctx);
      plan = w.el('#sheet').innerHTML;
    }
    if (titles.length) {
      vm.runInContext('closeAccounts()', w.ctx);
      for (let i = 0; i < 40; i++) await new Promise(r => setImmediate(r));
      look();
    }
    return { titles, plan, stored, changed, sizes: sizes.join(), wizardAlone, after: alone.at(-1) };
  };
  const sv = language('sv').Texts;
  const first = await run(true, {});
  if (first.titles.length !== 1 || !first.titles[0].includes(sv['acc.how.title'])) fail(`an administrator gets the wizard, and nothing after it: ${first.titles.length}`);
  if (!first.titles[0].includes('aria-valuenow="10"') || !first.plan.includes('aria-valuenow="55"')) fail('the green line shows how far the wizard is');
  if (first.stored.language !== 'sv') fail('the installer\'s language is used and kept');
  if (!first.wizardAlone || first.after) fail('the main window shows only when the wizard is done or skipped');
  if (first.changed) fail('nothing changes by itself');
  const standard = await run(false, {});
  const fine = standard.plan, todo = first.plan;
  if ((todo.match(/class="tick"/g) || []).length !== 3 || todo.includes('class="ok') || !todo.includes(sv['acc.plan.title'])) fail('an administrator sees three things to do, none ticked');
if (!first.titles[0].includes(sv['acc.notNow']) || todo.includes(sv['acc.notNow']) || !todo.includes(sv['acc.back'])) fail('Not now is on the first step only, Back on the others');
  if (standard.titles.length !== 1 || !fine.includes(sv['acc.known.title'].replace('{name}', 'Boss')) || !fine.includes(sv['acc.known.yes'])) fail('a standard account is asked whether the password is known by heart');
  if (standard.after) fail('the main window must show afterwards');
  const again = await run(true, first.stored);
  if (again.titles.length) fail('the wizard is offered once');
  // What the window remembers outlives an uninstallation.
  const next = await run(true, { ...first.stored, tour: 'done', language: 'de', layout: 'pages' }, 'two');
  if (next.titles.length !== 1 || 'tour' in next.stored || 'layout' in next.stored || next.stored.language !== 'sv') fail('a new installation gets the wizard, the arrows and its own language: ' + JSON.stringify(next.stored));
  if ((await run(true, next.stored, 'two')).titles.length) fail('and gets the wizard once');
  if (first.sizes !== '420,0' || again.sizes !== '0') fail('the window is as tall as the wizard and then the main window: ' + first.sizes + ' / ' + again.sizes);
  if (again.after) fail('the main window must show when nothing is offered');
}
