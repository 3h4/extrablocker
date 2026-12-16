'use strict';
// DNS protection: what keeps browsers and apps from going around ExtraBlocker, and the list
// of DNS services, which is blocked around the clock.

async function dnsPage() {
  const st = S.state, dns = st.DNS, asked = revision;
  const acc = await api().Accounts();
  if (asked !== revision) return;
  const head = `<h1>${t('page.dns')}</h1><p class="sub">${t('dns.sub')}</p>`;
  let body = `<div class="card dnscard">
      ${check(st.Protecting ? 'on' : 'off', tx('dns.system'), st.Mode === 'practice' ? tx('card.dev') : st.Detail)}
      ${(st.Problems || []).map(p => check('off', p, '')).join('')}
      ${check(dns && dns.Active && dns.Blocks ? 'on' : 'off', tx('dns.known'), dns ? tx('dns.services', { n: dns.Blocks }) : tx('dns.noList'))}
      ${(st.Checks || []).map(c => check(c.State, c.Title, c.Detail, c.Fix)).join('')}
      ${acc.Available ? check(acc.Admin ? 'off' : 'on', tx('acc.row'), tx(acc.Admin ? 'acc.rowOff' : 'acc.rowOn'), 'accounts', acc.Admin ? 'acc.setup' : 'acc.guide') : ''}</div>`;
  if (dns) {
    const request = revision;
    const list = await api().List(dns.ID);
    if (request !== revision) return;
    S.list = list;
    body += `<div class="dnswrap">${rulesColumn(S.list, false)}</div>`;
  }
  return { head, body, fill: !!dns };
}

// One protection: on, off or unknown. On a Mac the browser profile and the firewall
// have a button: the person approves the profile, an administrator the firewall.
function check(state, title, detail, fix, label = 'btn.install') {
  const mark = state === 'on' ? '✓' : state === 'unknown' ? '?' : '';
  const action = { profile: 'profileguide', firewall: 'installfirewall', accounts: 'accountguide' }[fix];
  const button = action ? `<button class="btn" data-act="${action}">${t(label)}</button>` : '';
  return `<div class="check"><span class="mark ${esc(state)}">${mark}</span><span class="grow">${esc(title)}</span><span class="meta">${esc(detail)}</span>${button}</div>`;
}

// The guide for the browser profile works like the permission guides in other Mac
// apps: it says why, opens the right place in System Settings, lists the clicks
// that are left and notices by itself when the profile is in.
function profileGuide() {
  const practice = S.state.Mode === 'practice';
  const b = key => ({ html: `<b>${t(key)}</b>`, text: tx(key) });
  const s = modal(`<h3>${t('guide.title')}</h3>
    <p class="muted">${t('guide.intro')}</p>
    <ol class="steps">
      <li>${t('guide.step1', { button: b('btn.openSettings') })}</li>
      <li>${S.state.ProfilesPlace ? t('guide.goto', { place: { html: `<b>${esc(S.state.ProfilesPlace)}</b>`, text: S.state.ProfilesPlace } }) + ' ' : ''}${t('guide.step2', { profile: { html: '<b>Extra Blocker: secure DNS off</b>' }, button: b('btn.install') })}</li>
      <li>${t('guide.step3')}</li>
    </ol>
    ${practice ? `<p class="muted">${t('guide.dev')}</p>` : ''}
    <p class="guidestate" id="guidestate">${t('guide.watching')}</p>
    <div class="actions" id="guideactions"><button class="btn" id="guideclose">${t('btn.close')}</button><button class="btn primary" id="guidego" data-act="installprofile">${t('btn.openSettings')}</button></div>`, true);
  s.querySelector('#guideclose').onclick = closeModal;
}

// Hands the profile to macOS and opens System Settings, then waits for the person.
async function installProfile() {
  const r = await api().InstallProfile();
  const line = $('#guidestate');
  if (!line) return;
  line.textContent = r.OK ? `${r.Message} ${tx('guide.notShowing')}` : r.Message;
  if (!r.OK) return;
  $('#guidego').textContent = tx('guide.openAgain');
  waitForProfile();
}

// Asks every other second while the guide is open. When the profile is in, the guide
// says so and the page behind it shows the new state.
let profileTimer = 0;
function waitForProfile() {
  clearInterval(profileTimer);
  profileTimer = setInterval(async () => {
    if ($('#modal').hidden || !$('#guidestate')) return clearInterval(profileTimer);
    const browser = (await api().Protections() || []).find(c => c.Key === 'browser');
    if (!browser || browser.State !== 'on') return;
    clearInterval(profileTimer);
    $('#guidestate').textContent = tx('guide.done');
    $('#guideactions').innerHTML = `<button class="btn primary" id="guidedone">${t('btn.done')}</button>`;
    $('#guidedone').onclick = closeModal;
    await refresh();
  }, 2000);
}

ACTIONS.profileguide = () => profileGuide();
ACTIONS.installprofile = () => installProfile();
ACTIONS.installfirewall = async () => {
  if (S.state.DevAdmin && !await adminBox(tx('firewall.prompt'))) return;
  act(api().InstallFirewall());
};
