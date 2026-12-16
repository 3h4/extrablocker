'use strict';
// Newer versions: a card at the foot of the sidebar when there is one, and Search for
// updates in the menus. Uninstalling, which the menus ask for too, is here as well.

const DAY = 24 * 3600 * 1000;
const UPDATE = {
  latest: '', // a newer version than this one
  running: null, // while one is installed: { text, percent }
};
const stored = key => { try { return localStorage.getItem(key) || ''; } catch { return ''; } };
const store = (key, value) => { try { localStorage.setItem(key, value); } catch { /* storage may be unavailable */ } };
const checksDaily = () => stored('updates') !== 'off';

async function checkUpdate() {
  const info = await api().CheckUpdate();
  if (info.OK) {
    UPDATE.latest = info.Latest;
    store('updatesAt', String(Date.now()));
    store('updatesFound', info.Latest);
    drawUpdate();
  }
  return info;
}

// Once a day, and when the app starts if there was a newer version the last time.
async function checkDaily(starting) {
  if (!checksDaily() || UPDATE.running || !S.state || S.state.NeedsSetup) return;
  const due = Date.now() - Number(stored('updatesAt') || 0) > DAY;
  if (due || (starting && stored('updatesFound'))) await checkUpdate().catch(() => {});
}

function drawUpdate() {
  const card = $('#update'), run = UPDATE.running;
  card.hidden = !run && !UPDATE.latest;
  if (card.hidden) return;
  card.innerHTML = run
    ? `<span role="status">${esc(run.text)}</span><div class="bar"><i style="width:${run.percent}%"></i></div>`
    : `<b>${t('update.available', { version: UPDATE.latest })}</b><button class="btn" data-act="update">${t('update.button')}</button>`;
}

let pauseFor = ms => new Promise(resolve => setTimeout(resolve, ms));

// The service does the work. While it is replaced it does not answer, and then the new
// one says that it is done, or the old one that it is back.
async function runUpdate() {
  if (UPDATE.running) return;
  const show = (text, percent) => { UPDATE.running = { text, percent }; drawUpdate(); };
  show(tx('update.downloading', { n: 0 }), 0);
  try {
    const first = await api().StartUpdate();
    if (!first.OK) return updateFailed(first.Message);
    for (let p = first, heard = Date.now(); ; p = await api().UpdateProgress()) {
      if (p.OK && p.Stage === 'failed') return updateFailed();
      if (p.OK && p.Stage === 'done') break;
      if (p.OK && p.Stage === 'downloading') { heard = Date.now(); show(tx('update.downloading', { n: p.Percent }), p.Percent); }
      else show(tx('update.installing'), 100);
      if (Date.now() - heard > 5 * 60 * 1000) return updateFailed();
      await pauseFor(1000);
    }
    store('updatesFound', '');
    show(tx('update.restarting'), 100);
    const r = await api().Restart();
    if (!r.OK) updateFailed(r.Message);
  } catch (e) { updateFailed(String(e && e.message || e)); }
}

function updateFailed(why) {
  UPDATE.running = null;
  drawUpdate();
  const s = modal(`<h3>${t('update.failedTitle')}</h3><p class="muted">${why ? esc(why) : t('update.failed')}</p>
    <div class="actions"><button class="btn" id="no">${t('btn.close')}</button><button class="btn primary" id="yes">${t('update.page')}</button></div>`);
  s.querySelector('#no').onclick = closeModal;
  s.querySelector('#yes').onclick = () => { closeModal(); api().OpenDownloads(); };
}

// Search for updates in the menus.
async function updatesBox() {
  const s = modal(`<h3>${t('update.title')}</h3><p id="found" role="status">${t('update.checking')}</p>
    <label class="allday"><input type="checkbox" id="daily" ${checksDaily() ? 'checked' : ''}> ${t('update.daily')}</label>
    <div class="actions"><button class="btn" id="no">${t('btn.close')}</button><button class="btn primary" id="yes" hidden>${t('update.button')}</button></div>`);
  s.querySelector('#daily').onchange = e => store('updates', e.target.checked ? '' : 'off');
  s.querySelector('#no').onclick = closeModal;
  s.querySelector('#yes').onclick = () => { closeModal(); runUpdate(); };
  const info = await checkUpdate().catch(() => ({}));
  const found = s.querySelector('#found');
  if (!found) return; // closed meanwhile
  found.textContent = !info.OK ? tx('update.noAnswer') : info.Latest ? tx('update.about', { version: info.Latest, current: info.Current }) : tx('update.none', { version: info.Current });
  s.querySelector('#yes').hidden = !info.OK || !info.Latest;
}

async function uninstall() {
  await refresh();
  if (!S.state.Unlocked) return toast(tx('uninstall.locked'));
  if (!await confirmBox(tx('uninstall.title'), tx('uninstall.text'), tx('uninstall.button'))) return;
  const r = await api().Uninstall();
  if (!r.OK) { if (r.Message) toast(r.Message); return; }
  const s = modal(`<h3>${esc(r.Message)}</h3><p class="muted">${t('uninstall.after')}</p>
    <div class="actions"><button class="btn primary" id="yes">${t('tray.quit')}</button></div>`);
  s.querySelector('#yes').onclick = () => api().Quit();
}

Object.assign(ACTIONS, { update: () => runUpdate() });
