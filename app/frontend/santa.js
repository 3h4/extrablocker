'use strict';
// The guide for Santa, an optional program that stops the apps in a list from starting.
// It opens from Read more above the list, shows the two steps that are left and
// notices by itself when each one is done.

let santaTimer = 0;

async function santaGuide() {
  clearInterval(santaTimer);
  let shown = JSON.stringify(drawSanta(await api().Santa())), asking = false;
  santaTimer = setInterval(async () => {
    if ($('#modal').hidden || !$('#santaguide')) return clearInterval(santaTimer);
    if (asking) return; // Santa may take a few seconds to answer
    asking = true;
    try {
      const help = await api().Santa();
      if (JSON.stringify(help) === shown || $('#modal').hidden || !$('#santaguide')) return;
      shown = JSON.stringify(drawSanta(help));
      await refresh();
    } finally { asking = false; }
  }, 2000);
}

function drawSanta(h) {
  const running = h.State === 'running', installed = running || h.State === 'waiting';
  const mark = (ok, n) => `<i class="tick">${ok ? I.check : n}</i>`;
  const brewLink = `<button class="linkbtn" data-act="openbrew">${t('santa.getBrew')}</button>`;
  const how = !h.Admin ? t('santa.standard') : h.Brew ? t('santa.how') : t('santa.needsBrew');
  const install = `<small>${how}</small>
      <div class="copyfield"><code class="field" id="santacommand" dir="ltr">${esc(h.Command)}</code><button class="btn" data-act="copysanta">${t('btn.copy')}</button></div>
      ${h.Admin && h.Brew ? `<small>${t('santa.noBrewYet')} ${brewLink}</small>` : ''}`;
  const main = running ? '' : installed ? `<button class="btn primary" data-act="santasettings">${t('btn.openSettings')}</button>`
    : !h.Admin ? '' : h.Brew ? `<button class="btn primary" data-act="installsanta">${t('btn.install')}</button>`
    : `<button class="btn primary" data-act="openbrew">${t('santa.getBrew')}</button>`;
  modal(`<h3 id="santaguide">${t(running ? 'santa.doneTitle' : 'santa.title')}</h3>
    <p class="muted">${t(running ? 'santa.done' : 'santa.intro')}</p>
    <ul class="plan">
      <li class="${installed ? 'ok' : 'next'}">${mark(installed, 1)}<div><strong>${t(installed ? 'santa.installed' : 'santa.install')}</strong>${installed ? '' : install}</div></li>
      <li class="${running ? 'ok' : installed ? 'next' : ''}">${mark(running, 2)}<div><strong>${t(running ? 'santa.approved' : 'santa.approve')}</strong>${running ? '' : `<small>${t(installed ? 'santa.approveWhere' : 'santa.approveHow')}</small>`}</div></li>
    </ul>
    <p class="guidestate" id="santastate"></p>
    <div class="actions"><button class="btn" data-act="closesanta">${t('btn.close')}</button>${main}</div>`, true);
  return h;
}

// What a button answered, in the guide, since a toast would lie behind it.
function santaSays(r) {
  const line = $('#santastate');
  if (line && r.Message) line.textContent = r.Message;
}

Object.assign(ACTIONS, {
  santa: () => santaGuide(),
  closesanta: () => closeModal(),
  installsanta: async () => santaSays(await api().InstallSanta()),
  santasettings: async () => santaSays(await api().OpenSantaSettings()),
  openbrew: () => openURL('https://brew.sh'),
  copysanta: async () => { try { await navigator.clipboard.writeText($('#santacommand').textContent); santaSays({ Message: tx('text.copied') }); } catch { santaSays({ Message: tx('text.copyFailed') }); } },
});
