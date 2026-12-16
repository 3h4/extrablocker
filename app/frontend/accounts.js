'use strict';
// The wizard after installation on a Mac or Linux. On a Mac first the ways around the
// blocking, the browser profile and the firewall (dns.js), while the person's own password
// is enough for them. On Linux the installation sees to the browsers, so only the firewall
// is left of those. Then a stronger padlock: a separate administrator, and the person's own
// account made standard. It opens once by itself and is then under DNS protection. Go
// checks everything again, see accounts.go. The accounts are not changed before the last
// step, and the new password is kept only until the wizard closes, never in S or
// localStorage.

const hasGuide = () => isMac() || isLinux();
const fact = (icon, text) => `<li>${I[icon]}<span>${text}</span></li>`;

// The green line at the top, in percent. It is full when there is nothing left.
let progressAt = 0;
function progressBar(at) {
  const from = progressAt;
  progressAt = at;
  return `<div class="wizbar" role="progressbar" aria-label="${t('acc.plan.title')}" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${at}"><i style="--from:${from}%;--to:${at}%"></i></div>`;
}
const setupBrand = () => `<div class="setupbrand">${LOGO.replaceAll('crescent', 'crescent-setup')}Extra Blocker</div>`; // its own mask, since the sidebar's is hidden. seen only when the wizard has the window

// In development mode a menu comes first: the language, the theme and which accounts to
// pretend, which starts the wizard. The wizard is then just as it is for real.
function devMenu() {
  firstRun(true); // also when it is opened again, as after installation
  const modes = { real: 'acc.dev.real', admin: 'acc.isAdmin', standard: 'acc.isStandard', several: 'acc.dev.several' };
  const themes = { system: 'menu.theme.system', light: 'menu.theme.light', dark: 'menu.theme.dark' };
  const buttons = (name, options, on) => Object.keys(options).map(v => `<button class="btn" data-${name}="${v}"${on ? ` aria-pressed="${v === on}"` : ''}>${t(options[v])}</button>`).join('');
  const s = modal(`<h3>${t('card.dev')}</h3><p class="muted">${t('acc.dev')}</p>
    <label class="fieldlabel" for="devlang">${t('lang.label')}</label>
    <select class="field" id="devlang">${(L.Choices || []).map(c => `<option value="${esc(c.Code)}" ${c.Code === L.Code ? 'selected' : ''}>${esc(c.Name)}</option>`).join('')}</select>
    <h4>${t('menu.theme')}</h4><div class="devrow">${buttons('devtheme', themes, S.theme)}</div>
    <h4>${t('acc.dev.run')}</h4><div class="devmodes">${buttons('devmode', modes)}</div>
    <div class="actions"><button class="btn left" id="no">${t('btn.close')}</button></div>`);
  s.classList.add('devmenu');
  s.querySelector('#devlang').onchange = async e => { await setLanguage(e.target.value); devMenu(); };
  s.querySelectorAll('[data-devtheme]').forEach(b => { b.onclick = () => { setTheme(b.dataset.devtheme); devMenu(); }; });
  s.querySelectorAll('[data-devmode]').forEach(b => { b.onclick = () => pretend(b.dataset.devmode); });
  s.querySelector('#no').onclick = closeAccounts;
}
// In the development box in the sidebar, so that the menu is one click away.
const guideLink = () => (S.state && S.state.DevAdmin && hasGuide() ? `<button class="btn" data-act="runguide">${t('acc.dev.run')}</button>` : '');
ACTIONS.runguide = async () => { if (await leaveEditor()) accountGuide(); };
async function pretend(mode) {
  await api().PretendAccounts(mode);
  likeNew();
  Object.assign(PRETEND, { profile: false, firewall: false });
  progressAt = 0;
  accountHow(await api().Accounts());
}

// The window as after a new installation, however it has been used: the arrows from the
// start, Overview in the lists layout, and nothing typed or chosen before. The language
// and the theme were just picked in the menu, and the lists are the person's own.
function likeNew() {
  tourKeep('');
  Object.assign(S, { page: 'overview', layout: 'lists', listID: '', pageKey: '', q: {}, why: '', src: 'local', week: null, logOut: false });
  for (const key of ['layout', 'logout']) {
    try { localStorage.removeItem(key); } catch { /* storage may be unavailable */ }
  }
  $('#sidebar').scrollTop = 0;
}

// One step. left is the button to the left, its text and what it does: Not now on the
// first step and Back on the others. next may leave an error and stay. skip goes on
// without the step. Without at the step stands alone, outside the wizard.
function accountStep(at, title, body, left, action, next, skip) {
  const s = modal(`${at ? progressBar(at) + setupBrand() : ''}<h3>${t(title)}</h3>${body}
    <p class="formerror" id="accerror" role="alert" hidden></p>
    <div class="actions">${left ? `<button class="btn left" id="no">${t(left[0])}</button>` : ''}${skip ? `<button class="btn" id="skip">${t('acc.skip')}</button>` : ''}<button class="btn primary" id="yes">${t(action)}</button></div>`);
  s.classList.toggle('wizard', !!at); // one size for every step, see style.css
  const yes = s.querySelector('#yes'), no = s.querySelector('#no');
  let busy = false;
  const go = async () => {
    if (busy || yes.disabled) return; // macOS may be asking in its own dialog
    busy = true;
    accountError('');
    yes.disabled = true;
    if (no) no.disabled = true;
    if (['acc.confirm.change', 'acc.confirm.new', 'acc.change.btn', 'firewall.btn'].includes(action)) yes.textContent = tx('acc.working');
    try { await next(); } catch (e) { accountError(e.message || String(e)); }
    busy = false;
    yes.disabled = false;
    if (no) no.disabled = false;
    if (yes.isConnected) yes.textContent = tx(action);
  };
  yes.onclick = go;
  if (left) no.onclick = left[1];
  if (skip) s.querySelector('#skip').onclick = () => { if (!busy) skip(); };
  s.querySelectorAll('input').forEach(i => { i.onkeydown = e => { if (e.key === 'Enter' && !e.isComposing) go(); }; });
  return s;
}

function accountError(text) {
  const line = $('#accerror');
  line.textContent = text;
  line.hidden = !text;
}

function closeAccounts() {
  $('#sheet').innerHTML = ''; // the password goes with its fields and the steps
  api().ForgetPassword();
  closeModal();
  return refresh().then(offerSetup);
}

// Every account on the Mac. Green is as it should be, an open padlock is the person's
// own account when it opens the padlock.
function accountList(all) {
  return `<ul class="facts">${all.map(a => {
    const good = a.You ? !a.Admin : a.Admin;
    return `<li class="${good ? 'ok' : ''}">${I[good ? 'check' : a.You ? 'unlock' : 'user']}<span class="grow">${a.You ? t('acc.you', { name: a.Name }) : esc(a.Name)}</span><span class="meta">${t(a.Admin ? 'acc.isAdmin' : 'acc.isStandard')}</span></li>`;
  }).join('')}</ul>`;
}

// Administrators besides the one just used open the padlock too, which the person
// changes in System Settings.
function otherAdminsNote(acc, used) {
  const names = acc.Others.filter(a => a.User !== used.User).map(a => a.Name).join(', ');
  return names ? `<p class="guidestate">${t('acc.still', { names })}<br><button class="linkbtn" data-act="openaccounts">${t('btn.openSettings')}</button></p>` : '';
}

async function accountGuide() {
  try { localStorage.setItem('accounts', S.installation || 'shown'); } catch { /* storage may be unavailable */ }
  const acc = await api().Accounts();
  if (!acc.Available) return refresh();
  if (acc.Practice) return devMenu();
  progressAt = 0;
  accountHow(acc);
}

// First the idea, as steps on a line. What is on already is not asked for again.
function accountHow(acc) {
  const line = (name, text) => `<li><strong>${t(name)}</strong><span>${t(text)}</span></li>`;
  accountStep(10, 'acc.how.title', `<ol class="how">
    ${line('acc.how.0', 'acc.how.0text')}${line('acc.how.1', 'acc.how.1text')}${line('acc.how.2', 'acc.how.2text')}${line('acc.how.3', 'acc.how.3text')}</ol>
    <p class="muted small later">${t('acc.later', { place: tx('page.dns') + ', ' + tx('acc.setup') })}</p>`,
  ['acc.notNow', closeAccounts], 'acc.continue', async () => {
    const dns = await dnsState(acc);
    return (!dns.profile && !isLinux() ? profileStep : !dns.firewall ? firewallStep : accountPlan)(acc);
  });
}

const planItem = (at, title, text, done, next = at === 1) => `<li class="${done ? 'ok' : next ? 'next' : ''}"><i class="tick" role="img" aria-label="${t(done ? 'acc.plan.ticked' : 'acc.plan.open')}">${done ? I.check : at}</i><span><strong>${title}</strong><small>${text}</small></span></li>`;

const accountPlan = (acc, known) => (acc.Others.length ? accountKnown(acc, known) : accountNeeds(acc));

// No other administrator: what this Mac has and what is needed.
function accountNeeds(acc, before) {
  accountStep(55, 'acc.plan.accounts', `${accountList(acc.All)}<h4 class="listhead">${t('acc.plan.title')}</h4>
    <ol class="plan">${planItem(1, t('acc.plan.create'), t('acc.plan.createText'))}${planItem(2, t('acc.confirm.title'), t('acc.plan.testText'))}${planItem(3, t('acc.change.title'), t('acc.plan.changeText'))}</ol>`,
  ['acc.back', () => firewallStep(acc)], 'acc.next', () => accountPassword(acc, { name: tx('acc.defaultName'), password: '', ...before }), () => accountDone(acc));
}

// There is an administrator already. Its password is worth something only when the
// person does not know it. known is the answer when they come back: which
// administrator, yes or no, and the new password.
function accountKnown(acc, known = {}) {
  const admin = known.admin || acc.Others[0];
  const choice = (value, title, text) => `<label class="choice"><input type="radio" name="known" value="${value}" ${known.answer === value ? 'checked' : ''}><span><strong>${t(title)}</strong><small>${t(text, { name: admin.Name })}</small></span></label>`;
  const which = acc.Others.length < 2 ? '' : `<label class="fieldlabel" for="accadmin">${t('acc.isAdmin')}</label>
    <select class="field" id="accadmin">${acc.Others.map((a, i) => `<option value="${i}" ${a.User === admin.User ? 'selected' : ''}>${esc(a.Name)}</option>`).join('')}</select>`;
  const s = accountStep(55, 'acc.plan.accounts', `${accountList(acc.All)}${which}<h4 class="listhead">${t('acc.known.title', { name: admin.Name })}</h4>
    <div class="choices">${choice('yes', 'acc.known.yes', 'acc.known.yesText')}${choice('no', 'acc.known.no', 'acc.known.noText')}</div>`,
  ['acc.back', () => firewallStep(acc)], 'acc.next', () => {
    if (known.answer === 'yes') return accountPassword(acc, { password: '', ...known, admin, name: admin.Name });
    return acc.Admin ? accountOwn(acc, { ...known, admin }) : accountDone(acc, admin, false);
  }, () => accountDone(acc));
  s.querySelector('#yes').disabled = !known.answer;
  s.querySelectorAll('[name=known]').forEach(r => { r.onchange = () => { known = { ...known, answer: r.value }; s.querySelector('#yes').disabled = false; }; });
  if (which) s.querySelector('#accadmin').onchange = e => accountKnown(acc, { admin: acc.Others[e.target.value] });
}

const lostWarning = () => `<p class="warnbox" role="note">${I.warn}<span>${t('acc.lost')}</span></p>`;

// One field. Nothing is changed here: want is only remembered until the password has
// been typed again on the last step. want.admin is the administrator who gets it, or
// nobody when one is to be created.
function accountPassword(acc, want) {
  const admin = want.admin;
  const s = accountStep(70, admin ? 'acc.new.title' : 'acc.create.title', `<p class="muted">${t('acc.new.nothing')}</p>
    ${admin ? '' : `<label class="fieldlabel" for="accname">${t('acc.name')}</label><input class="field" id="accname" maxlength="60" autocomplete="off" autocapitalize="off" spellcheck="false" value="${esc(want.name)}">`}
    <label class="fieldlabel" for="accpass">${admin ? t('acc.new.label', { name: want.name }) : t('dev.password')}</label>
    <button class="btn generate" id="accgen">${I.dice}${t('acc.generate')}</button>
    <div class="copyfield"><input class="field mono" id="accpass" dir="ltr" autocomplete="off" autocapitalize="off" spellcheck="false" value="${esc(want.password)}"><button class="btn" id="acccopy">${t('btn.copy')}</button></div>
    <p class="keep"><strong>${t('acc.keep')}</strong> ${t('acc.keep.text')}</p><p class="muted small">${t('acc.keep.confirm')}</p>`,
  ['acc.back', () => {
    const now = typed();
    return acc.Others.length ? accountKnown(acc, now) : accountNeeds(acc, now);
  }], 'acc.next', async () => {
    want = typed();
    const r = await api().GoodPassword(want.password);
    if (!r.OK) return accountError(r.Message);
    accountConfirm(acc, want);
  });
  const field = s.querySelector('#accpass');
  const typed = () => ({ ...want, name: admin ? want.name : s.querySelector('#accname').value, password: field.value });
  s.querySelector('#accgen').onclick = async () => { field.value = await api().SuggestPassword(); accountError(''); };
  s.querySelector('#acccopy').onclick = async () => {
    if (!field.value) return;
    try {
      if (!await api().CopyPassword(field.value)) await navigator.clipboard.writeText(field.value); // the preview
      toast(tx('text.copied'));
    } catch { toast(tx('text.copyFailed')); }
  };
}

// The last step: the password from where it is kept. Only when it is right does anything
// change, first the administrator and then the person's own account, so nobody is locked
// out by a slip of the pen or by closing the wizard halfway. want.saved is the password
// the administrator has got, so that a second try does not do it again.
function accountConfirm(acc, want) {
  const s = accountStep(85, 'acc.confirm.title', `<label class="fieldlabel" for="accagain">${t('acc.confirm.label', { name: want.name })}</label>
    <input class="field mono" id="accagain" dir="ltr" autocomplete="off" autocapitalize="off" spellcheck="false">
    <p class="muted small byhand">${t('acc.confirm.hand')}</p>
    <h4 class="listhead">${t('acc.confirm.then')}</h4>
    <ul class="facts">${fact('user', t(want.admin ? 'acc.confirm.changes' : 'acc.confirm.creates', { name: want.name }))}${acc.Admin ? fact('lock', t('acc.confirm.own')) + groupsFact(acc) : ''}</ul>
    ${lostWarning()}<p class="muted small later">${t(acc.Admin ? 'acc.own.ask' : 'acc.new.askAdmin', { name: want.name })}${want.admin ? ' ' + t('acc.keychain', { name: want.name }) : ''}</p>`,
  ['acc.back', () => accountPassword(acc, want)], acc.Admin ? 'acc.confirm.change' : 'acc.confirm.new', async () => {
    if (s.querySelector('#accagain').value !== want.password) return accountError(tx('acc.confirm.wrong'));
    if (want.saved !== want.password) {
      const r = want.admin ? await api().ChangePassword(want.admin.User, want.password) : await api().CreateAdmin(want.name, want.password);
      if (!r.OK) return accountError(r.Message);
      const admin = want.admin || r.Account;
      want = { ...want, admin, name: admin.Name, saved: want.password };
    }
    let left = '';
    if (acc.Admin) {
      const r = await api().MakeStandard(want.admin.User, want.password);
      if (!r.OK) return accountError(r.Message);
      left = r.Message;
    }
    return accountDone(await api().Accounts(), want.admin, true, acc.Admin, left);
  });
  const field = s.querySelector('#accagain');
  field.onpaste = field.ondrop = e => { e.preventDefault(); accountError(tx('acc.confirm.nopaste')); };
}

// Other groups on Linux give the same rights, such as docker, and the person leaves them.
const groupsFact = acc => ((acc.Groups || []).length ? fact('user', t('acc.change.groups', { groups: acc.Groups.join(', ') })) : '');

// The administrator's password is out of reach already, so only the own account is left.
function accountOwn(acc, known) {
  accountStep(85, 'acc.change.title', `<p class="muted">${t('acc.own.ask')}</p>
    <ul class="facts">${fact('lock', t('acc.change.sudo'))}${groupsFact(acc)}${fact('grid', t('acc.change.installs'))}${fact('clock', t('acc.change.undo'))}</ul>${lostWarning()}`,
  ['acc.back', () => accountKnown(acc, known)], 'acc.change.btn', async () => {
    const r = await api().MakeStandardMyself(known.admin.User);
    if (!r.OK) return accountError(r.Message);
    return accountDone(await api().Accounts(), known.admin, false, true, r.Message);
  });
}

// Everything the wizard is about, and what is left. Without admin the accounts were
// skipped. changed: the person's own account is standard now, which apps follow after
// logging out. still is what gives the account rights all the same, from Go.
async function accountDone(acc, admin, confirmed, changed, still) {
  const dns = await dnsState(acc), left = t('acc.left', { place: tx('page.dns') });
  const rows = [
    ...(isLinux() ? [] : [dns.profile ? [t('guide.done'), '', true] : [t('guide.title'), left]]),
    dns.firewall ? [t('firewall.on'), '', true] : [t('firewall.title'), left],
    ...(admin ? [[t('acc.plan.has'), esc(admin.Name), true], [t('acc.done.paper'), t(confirmed ? 'acc.done.confirmed' : 'acc.done.kept'), true], [t('acc.rowOn'), esc(acc.Name), true]]
      : [[t('acc.row'), left]])];
  const first = rows.findIndex(r => !r[2]);
  accountStep(100, first < 0 ? 'acc.plan.done' : 'acc.partly', `<ol class="plan">${rows.map(([title, text, done], i) => planItem(i + 1, title, text, done, i === first)).join('')}</ol>
    ${admin ? otherAdminsNote(acc, admin) : ''}${still ? `<p class="guidestate">${esc(still)}</p>` : ''}${changed ? `<p class="guidestate">${t('acc.done.text')}</p>` : ''}`,
  changed ? ['acc.logout.later', () => { logOutLater(acc); return closeAccounts(); }] : null, changed ? 'acc.logout.btn' : 'btn.done', async () => {
    if (!changed) return closeAccounts();
    logOutLater(acc);
    await api().ForgetPassword();
    const r = await logOut();
    if (!r.OK || acc.Practice) return closeAccounts();
  });
}

// The reminder on Overview, until the person has logged out and in. acc.Session is this
// login. Development mode changed nothing, so it is not remembered there.
function logOutLater(acc) {
  S.logOut = true;
  if (acc.Practice) return;
  try { localStorage.setItem('logout', acc.Session); } catch { /* storage may be unavailable */ }
}
async function checkLogOut() {
  try {
    const session = localStorage.getItem('logout');
    if (!session) return;
    S.logOut = (await api().Accounts()).Session === session;
    if (!S.logOut) localStorage.removeItem('logout');
  } catch { /* storage may be unavailable */ }
}
async function logOut() {
  const r = await api().LogOut();
  toast(r.Message);
  if (r.OK && r.Message) { S.logOut = false; await refresh(); } // development mode
  return r;
}
ACTIONS.logout = logOut;
const logOutNotice = () => (S.logOut ? `<div class="hero plain logout"><p class="grow">${t('acc.done.text')}</p><button class="btn" data-act="logout">${t('acc.logout.btn')}</button></div>` : '');

// After each installation the wizard is offered once. What the window remembers outlives
// an uninstallation, so it remembers which installation it was offered for.
const offered = () => { try { return localStorage.getItem('accounts') === (S.installation || 'shown'); } catch { return true; } };
let offering = false;
async function offerSetup() {
  if (offering || !$('#modal').hidden) return;
  if (!hasGuide() || !S.state || S.state.NeedsSetup || typing()) return firstRun(false);
  offering = true;
  try {
    if (!offered()) {
      const acc = await api().Accounts();
      if (acc.Available) { likeNew(); return await accountGuide(); }
    }
  } finally {
    offering = false;
    if ($('#modal').hidden) firstRun(false);
  }
}

ACTIONS.openaccounts = () => api().OpenAccounts();
ACTIONS.accountguide = () => accountGuide();
