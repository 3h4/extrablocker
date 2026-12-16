'use strict';
// Overview: whether the protection is on, why an address is blocked, the lists and the
// week of every list. And the page shown when the service does not answer.

// The lines that install Extra Blocker, as the website shows them.
const INSTALL_LINE = {
  unix: 'curl -fsSL https://raw.githubusercontent.com/3h4/extrablocker/main/install.sh | sh',
  windows: 'irm https://raw.githubusercontent.com/3h4/extrablocker/main/install.ps1 | iex',
};

// Without the service there is nothing to show but why (service.go): not installed, and
// then how to install, on its way up, or stopped. The app finds it by itself once it runs.
let startingService = false; // Start again was pressed
function setupPage() {
  const logo = LOGO.replaceAll('crescent', 'crescent-page'); // its own mask, since the sidebar's is hidden
  const page = (title, rest) => `<div class="setup">${logo}<h1 style="margin:12px 0 8px">${title}</h1>${rest}</div>`;
  if (startingService || S.state.Service === 'starting') return page('Extra Blocker', `<p class="muted" role="status">${t('down.starting')}</p>`);
  if (S.state.Service === 'stopped') return page(t('down.title'), `<p class="muted">${t('down.text')}</p><button class="btn primary" data-act="startservice">${t('down.start')}</button>`);
  const win = document.body.classList && document.body.classList.contains('os-windows');
  return page('Extra Blocker', `<p class="muted">${t('setup.text', { app: win ? 'PowerShell' : 'Terminal' })}</p>
    <div class="cmd" id="installcmd">${esc(win ? INSTALL_LINE.windows : INSTALL_LINE.unix)}</div>
    <button class="btn" data-act="copyinstall">${t('btn.copy')}</button>`);
}

ACTIONS.startservice = async () => {
  if (startingService) return;
  startingService = true;
  let r;
  try {
    await renderPage(++revision);
    r = await api().StartService();
  } finally { startingService = false; }
  if (r.Message) toast(r.Message);
  await refresh();
};

// While the service is on its way up the app looks again every second.
let lookAgain = null;
function awaitService() {
  clearTimeout(lookAgain);
  if (S.state.Service === 'starting') lookAgain = setTimeout(refresh, 1000);
}

// The shield on Overview: a tick when the protection is on, an exclamation mark when not.
function shieldSVG(ok) {
  const c = ok ? 'var(--progress)' : 'var(--orange)';
  const mark = ok ? '<path d="M15 26l6 6 12-13" stroke="#fff" stroke-width="4.5" fill="none" stroke-linecap="round" stroke-linejoin="round"/>'
    : '<path d="M24 14v12M24 33v.5" stroke="#fff" stroke-width="4.5" fill="none" stroke-linecap="round"/>';
  return `<svg viewBox="0 0 48 54"><path d="${SHIELD}" fill="${c}"/><path d="${SHIELD_HALF}" fill="#000" opacity=".12"/>${mark}</svg>`;
}

async function overviewPage() {
  const st = S.state, lists = st.Lists || [];
  if (!S.pageKey.includes(':overview:')) highlighted = null; // coming from another page
  const active = lists.filter(l => l.Active).length;
  const ok = st.Protecting, local = st.Mode === 'practice' || st.Mode === 'trial';
  const counts = st.Engine ? ' ' + t('ov.queries', { blocked: num(st.Blocked), n: st.Queries }) : '';
  const problems = (st.Problems || []).map(p => `<p class="small problem">${esc(p)}</p>`).join('');
  const title = t(ok ? 'ov.on' : 'ov.partly');
  const listRows = lists.map(l => {
    const shortcut = (page, icon, n) => {
      const label = t('page.' + page);
      const detail = page === 'sites' ? `${t('sites.blocks')} ${num(l.Blocks)}, ${t('sites.exceptions')} ${num(l.Exceptions || 0)}` : label;
      return `<button data-act="listshortcut" data-id="${esc(l.ID)}" data-page="${page}" title="${esc(detail)}" aria-label="${esc(l.Name)}, ${label}${n == null ? '' : ' ' + num(n)}">${icon}${n == null ? label : num(n)}</button>`;
    };
    return `<div class="listrow${highlighted === l.ID ? ' hl' : ''}" data-highlight="${esc(l.ID)}">
      <button class="listtitle" data-act="openlist" data-id="${esc(l.ID)}"><i style="background:${esc(l.Color)}"></i>
        <span class="grow">${esc(l.Name)}<small>${esc(l.Status)}</small></span><span class="muted chevron" aria-hidden="true">›</span></button>
      <div class="listlinks">${shortcut('sites', I.globe, l.Blocks + (l.Exceptions || 0))}${shortcut('apps', I.grid, l.Apps)}${shortcut('schedule', I.calendar)}</div>
    </div>`;
  }).join('');
  // Local runs have a quiet footer. Actual service failures still need attention.
  const hero = local && !problems ? '' : `<div class="hero ${ok ? '' : 'warn'}">${shieldSVG(ok)}<div><h3>${title}</h3>
      <p>${t('ov.active', { active: num(active), n: lists.length, time: st.Time })}${counts}</p>${problems}</div></div>`;
  const body = `${logOutNotice()}${hero}
    <div class="card whycard">
      <h2><label for="why">${t('why.title')}</label></h2>
      <div class="lookup">${I.globe}<input class="field" type="search" id="why" dir="auto" spellcheck="false" autocomplete="off" placeholder="${t('why.placeholder')}" value="${esc(S.why)}"></div>
      <div id="whyres" role="status">${S.why.trim() ? whyHTML : ''}</div>
    </div>
    <div class="grid2 ov">
      <div class="card listpanel"><div class="weekheading"><h2>${t('side.lists')}</h2><button class="newshortcut" data-act="newlist">${I.plus}${t('list.new')}</button></div>${listRows || `<div class="muted">${t('list.noneYet')}</div>`}</div>
      <div class="card"><div class="weekheading"><h2>${t('week.title')}</h2><span>${esc(st.Time)}</span></div>${await weekChart()}</div>
    </div>${machineNote()}`;
  if (S.why.trim()) whyLookup(); // the answer may have changed since it was drawn
  return { head: `<h1>${t('page.overview')}</h1>`, body };
}

// The week of every list, one lane per list.
async function weekChart() {
  const [weeks, now] = await Promise.all([api().Weeks(), api().NowMinute()]);
  const rows = weeks || [];
  const nowDay = Math.floor(now / 1440), nowMin = now % 1440;
  // Each bar knows its text for the tip that shows when the pointer is on it.
  const seg = (r, d, a, b) => `<span class="seg" data-tip="${esc(r.Name + ', ' + DAYS(d) + ', ' + spanText(a, b))}" style="top:${a / 14.4}%;height:${Math.max(0.8, (b - a) / 14.4)}%;background:${esc(r.Color)}"></span>`;
  const lane = (r, d) => `<span class="lane${highlighted && highlighted !== r.ID ? ' dim' : ''}" data-lane="${esc(r.ID)}">${(r.Days[d] || []).map(([a, b]) => seg(r, d, a, b)).join('')}</span>`;
  const days = ORDER.map(d => `<div class="day${d === nowDay ? ' today' : ''}"><button type="button" data-act="inspectday" data-day="${d}" aria-expanded="${inspectedDay === d}" aria-controls="agenda" aria-label="${esc(DAYS(d))}, ${t('sched.times')}"><b>${esc(DAYS(d))}</b></button><span class="lanes">
    ${rows.map(r => lane(r, d)).join('')}
    ${d === nowDay ? nowLine(nowMin) : ''}</span></div>`).join('');
  const hours = `<div class="hours">${hourMarks([0, 6, 12, 18, 24], 19)}</div>`;
  const legend = `<div class="legend">${rows.map(r => `<button data-act="openschedule" class="${highlighted === r.ID ? 'hl' : ''}" data-highlight="${esc(r.ID)}" data-id="${esc(r.ID)}" title="${t('page.schedule')}"><i style="background:${esc(r.Color)}"></i>${esc(r.Name)}</button>`).join('')}</div>`;
  return `<div class="week">${hours}${days}<div class="charttip" id="charttip" role="tooltip" hidden></div></div>${legend}
    <div id="agenda" ${inspectedDay === null ? 'hidden' : ''}>
      ${ORDER.map(d => agendaDay(rows, d)).join('')}
    </div>`;
}

// Inspect a day without changing either the schedule or the simulated clock.
let inspectedDay = null;
function agendaDay(rows, day) {
  const events = rows.flatMap(row => (row.Days[day] || []).map(([start, end]) => ({ row, start, end })));
  events.sort((a, b) => a.start - b.start || a.end - b.end);
  const items = events.map(({ row, start, end }) => {
    const time = esc(spanText(start, end));
    return `<button data-act="openschedule" data-id="${esc(row.ID)}"><i style="background:${esc(row.Color)}"></i><span>${esc(row.Name)}</span><b>${time}</b></button>`;
  }).join('');
  return `<section data-agenda="${day}" ${inspectedDay === day ? '' : 'hidden'}><h3>${esc(DAYS(day))}, ${t('sched.times')} (${num(events.length)})</h3>${items}</section>`;
}
ACTIONS.inspectday = b => {
  const day = Number(b.dataset.day);
  inspectedDay = inspectedDay === day ? null : day;
  $('#agenda').hidden = inspectedDay === null;
  document.querySelectorAll('[data-agenda]').forEach(el => { el.hidden = Number(el.dataset.agenda) !== inspectedDay; });
  document.querySelectorAll('[data-act="inspectday"]').forEach(el => el.setAttribute('aria-expanded', String(Number(el.dataset.day) === inspectedDay)));
  if (inspectedDay !== null) $('#agenda').scrollIntoView?.({block:'nearest'});
};

// A time range in a day, as the tip and the day's list say it.
function spanText(start, end) {
  return start === 0 && end === 1440 ? tx('sched.wholeDay') : tx('sched.fromTo', { from: clockText(start), to: clockText(end) });
}

// Follow one list across the week without telling colours apart: the pointer or the
// keyboard on a list, its legend label or one of its bars makes the other lists fade.
// The choice is kept in highlighted and drawn into the page, so the redraw every
// 20 seconds does not drop it while the pointer stands still.
let highlighted = null;
function highlight(id) {
  if ((id || null) === highlighted) return;
  highlighted = id || null;
  document.querySelectorAll('[data-lane]').forEach(lane => lane.classList.toggle('dim', !!highlighted && lane.dataset.lane !== highlighted));
  document.querySelectorAll('[data-highlight]').forEach(el => el.classList.toggle('hl', !!highlighted && el.dataset.highlight === highlighted));
}

// The day buttons lie over the lanes, so the bar under the pointer is found by where
// the pointer is. Its list stands out and a tip says its times at once.
function chartPointer(e) {
  const tip = $('#charttip');
  if (!tip || !document.elementsFromPoint) return;
  const under = document.elementsFromPoint(e.clientX, e.clientY);
  const lane = under.find(el => el.dataset && el.dataset.lane);
  const bar = under.find(el => el.classList && el.classList.contains('seg'));
  highlight(lane ? lane.dataset.lane : null);
  tip.hidden = !bar;
  if (!bar) return;
  tip.textContent = bar.dataset.tip;
  const box = tip.parentElement.getBoundingClientRect();
  const x = Math.min(Math.max(e.clientX - box.left, tip.offsetWidth / 2), box.width - tip.offsetWidth / 2);
  tip.style.left = x + 'px';
  tip.style.top = (e.clientY - box.top) + 'px';
}

function chartLeft() {
  const tip = $('#charttip');
  if (tip) tip.hidden = true;
  highlight(null);
}

document.addEventListener('pointermove', e => { if (e.target.closest && e.target.closest('.week')) chartPointer(e); });
document.addEventListener('pointerover', e => {
  const item = e.target.closest && e.target.closest('[data-highlight]');
  if (item) highlight(item.dataset.highlight);
});
document.addEventListener('pointerout', e => {
  const to = e.relatedTarget && e.relatedTarget.closest ? e.relatedTarget : null;
  const from = e.target.closest && e.target.closest('[data-highlight], .week');
  if (from && !(to && to.closest('[data-highlight], .week'))) chartLeft();
});
document.addEventListener('focusin', e => {
  const item = e.target.closest && e.target.closest('[data-highlight]');
  if (item) highlight(item.dataset.highlight);
});
document.addEventListener('focusout', e => {
  if (e.target.closest && e.target.closest('[data-highlight]') && !(e.relatedTarget && e.relatedTarget.closest && e.relatedTarget.closest('[data-highlight]'))) highlight(null);
});
// Leaving the window, or leaving the overview by a click on a list, ends it too.
document.documentElement.addEventListener && document.documentElement.addEventListener('pointerleave', chartLeft);

ACTIONS.listshortcut = b => {
  S.listID = b.dataset.id;
  S.page = b.dataset.page;
  return refresh();
};

ACTIONS.openschedule = b => {
  S.listID = b.dataset.id;
  S.page = 'schedule';
  return refresh();
};

// Why is it blocked: asks Go about the address while it is typed. The answer is kept,
// so the page shows it at once when it is drawn again, and then asks again.
let whyHTML = '';
let lookupVersion = 0;
function whyLookup(changed = false) {
  if (changed) $('#whyres').innerHTML = whyHTML = '';
  lookupLater(++lookupVersion);
}
const lookupLater = debounce(async version => {
  if (!$('#whyres')) return;
  if (!S.why.trim()) { $('#whyres').innerHTML = whyHTML = ''; return; }
  const w = await api().Why(S.why);
  const expanded = $('#whyres details')?.open;
  if (version !== lookupVersion) return;
  whyHTML = w.Valid ? `<div class="verdict ${w.Blocked ? 'blocked' : 'allowed'}"><b>${esc(w.Summary)}</b>${w.Change ? `<p>${esc(w.Change)}</p>` : ''}
      <details${expanded ? ' open' : ''}><summary>${t('side.lists')}</summary>${(w.Lines || []).map(l => `<div>${esc(l)}</div>`).join('')}</details></div>`
    : `<div class="muted small" style="margin-top:8px">${t('why.notDomain')}</div>`;
  if ($('#whyres')) $('#whyres').innerHTML = whyHTML;
}, 150);

// Every language but the two written by hand says it is machine translated, with a
// way to report an error on GitHub.
const REPORT_URL = 'https://github.com/3h4/extrablocker/issues/new';
function machineNote() {
  const note = tx('lang.machine');
  if (!note) return '';
  return `<p class="muted small machine">${esc(note)} <button class="linkbtn" data-act="reportlang">${t('lang.report')}</button></p>`;
}
function reportTranslation() {
  openURL(`${REPORT_URL}?labels=translation&title=${encodeURIComponent(`Translation (${L.Code}): `)}`);
}
ACTIONS.reportlang = () => reportTranslation();

ACTIONS.copyinstall = async () => {
  try { await navigator.clipboard.writeText($('#installcmd').textContent); toast(tx('text.copied')); } catch { toast(tx('text.copyFailed')); }
};
