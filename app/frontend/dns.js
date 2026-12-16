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

// One protection: on, off or unknown. The browser profile on a Mac and the firewall
// have a button: the person approves the profile, an administrator the firewall.
function check(state, title, detail, fix, label = 'btn.install') {
  const mark = state === 'on' ? '✓' : state === 'unknown' ? '?' : '';
  const action = { profile: 'profileguide', firewall: 'installfirewall', accounts: 'accountguide' }[fix];
  const button = action ? `<button class="btn" data-act="${action}">${t(label)}</button>` : '';
  return `<div class="check"><span class="mark ${esc(state)}">${mark}</span><span class="grow">${esc(title)}</span><span class="meta">${esc(detail)}</span>${button}</div>`;
}

// Whether the browser profile and the firewall are on. Reading the firewall's rules takes
// an administrator, so one that is installed is 'unknown' and counts as on. The wizard
// only pretends in development mode, as with the accounts.
const PRETEND = { profile: false, firewall: false };
async function dnsState(acc) {
  if (acc && acc.Practice) return PRETEND;
  const checks = await api().Protections() || [];
  const on = key => !checks.some(c => c.Key === key && c.State === 'off');
  return { profile: on('browser'), firewall: on('firewall') };
}

const stepDone = (title, text) => `<div class="stepdone" role="status"><i>${I.check}</i><span><strong>${t(title)}</strong><small>${t(text)}</small></span></div>`;

// The browser profile, which only the person can install. The step says what to do, opens
// the right place in System Settings and notices by itself when the profile is in. acc is
// the wizard's, and without it the step stands alone. waiting: System Settings is open.
async function profileStep(acc, waiting) {
  const at = acc && 25, left = acc ? ['acc.back', () => accountHow(acc)] : ['btn.close', closeModal];
  if ((await dnsState(acc)).profile) {
    return accountStep(at, 'guide.title', stepDone('guide.done', 'guide.doneText'), acc ? left : null, acc ? 'acc.next' : 'btn.done', () => (acc ? firewallStep(acc) : closeModal()));
  }
  const bold = text => ({ html: `<b>${esc(text)}</b>`, text });
  const place = S.state.ProfilesPlace || `${tx('mac.general')}, ${tx('mac.deviceManagement')}`;
  accountStep(at, 'guide.title', `<p class="muted">${t('guide.intro')}</p>
    <ol class="plan">${waiting ? planItem(1, t('guide.opened'), '', true) : planItem(1, t('btn.openSettings'), t('guide.open'))}
      ${planItem(2, t('guide.install'), t('guide.step2', { profile: bold('Extra Blocker: secure DNS off'), button: bold(tx('mac.install')) }), false, waiting)}
      ${planItem(3, t('guide.approve'), '')}</ol>
    ${waiting ? `<div class="stepwait" id="profilewait" role="status"><span><strong>${t('guide.wait')}</strong><small>${t('guide.waitText', { place: bold(place) })}</small></span></div>` : ''}
    ${!acc && S.state.DevAdmin ? `<p class="muted small later">${t('guide.dev')}</p>` : ''}`,
  left, waiting ? 'guide.openAgain' : 'btn.openSettings', async () => {
    const r = acc && acc.Practice ? { OK: true } : await api().InstallProfile();
    if (!r.OK) return accountError(r.Message);
    await profileStep(acc, true);
    waitForProfile(acc);
  }, acc && (() => firewallStep(acc)));
}

// Asks every other second while the step waits. When the profile is in, the step says so
// and the page behind it shows the new state. Pretending, it is in after a moment.
let profileTimer = 0;
function waitForProfile(acc) {
  clearInterval(profileTimer);
  let asked = 0;
  const waits = () => !$('#modal').hidden && $('#profilewait');
  profileTimer = setInterval(async () => {
    if (!waits()) return clearInterval(profileTimer);
    if (acc && acc.Practice) PRETEND.profile = ++asked > 1;
    if (!(await dnsState(acc)).profile || !waits()) return;
    clearInterval(profileTimer);
    await profileStep(acc);
    if (!acc) await refresh();
  }, 2000);
}

// The firewall, which an administrator turns on in the system's own dialog.
async function firewallStep(acc) {
  const back = ['acc.back', () => (isLinux() ? accountHow : profileStep)(acc)]; // the installation saw to the browsers on Linux
  if ((await dnsState(acc)).firewall) return accountStep(40, 'firewall.title', stepDone('firewall.on', 'firewall.only'), back, 'acc.next', () => accountPlan(acc));
  accountStep(40, 'firewall.title', `<p class="muted">${t('firewall.intro')}</p><p class="muted small later">${t('firewall.ask')}</p>`, back, 'firewall.btn', async () => {
    if (acc.Practice) {
      PRETEND.firewall = await adminBox(tx('firewall.prompt'), true);
      await firewallStep(acc);
      return PRETEND.firewall || accountError(tx('firewall.retry'));
    }
    const r = await api().InstallFirewall();
    if (!r.OK) return accountError(r.Message === tx('firewall.cancelled') ? tx('firewall.retry') : r.Message);
    return firewallStep(acc);
  }, () => accountPlan(acc));
}

ACTIONS.profileguide = () => profileStep();
ACTIONS.installfirewall = async () => {
  if (S.state.DevAdmin && !await adminBox(tx('firewall.prompt'))) return;
  act(api().InstallFirewall());
};
