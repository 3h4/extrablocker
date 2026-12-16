'use strict';
// After a new installation the app is unlocked until the first lock (State.Setup). Two
// arrows show what to do meanwhile: set up the list, then lock. Everything but what they
// point at is grey and does nothing. They come once, and again after another new
// installation.

const TOUR = [
  { name: 'list', beside: true, target: () => document.querySelector('#sidebar [data-act="openlist"]') || document.querySelector('#page .listrow') },
  { name: 'lock', target: () => $('#lock') },
];

function tourKeep(step) {
  try { if (step) localStorage.setItem('tour', step); else localStorage.removeItem('tour'); } catch { /* storage may be unavailable */ }
  S.tour = step;
  if (!step) tourFrom = null;
}
S.tour = '';
try { S.tour = localStorage.getItem('tour') || ''; } catch { /* storage may be unavailable */ }

// Which arrow shows: 0, 1 or null. Opening a list is the first step done.
let tourFrom = null; // the page the first arrow was seen on
function tourStep() {
  const st = S.state;
  if (!st || !st.Setup) {
    if (st && !st.NeedsSetup && S.tour) tourKeep('');
    tourFrom = null;
    return null;
  }
  if (S.tour === 'done' || wizardAlone || !$('#modal').hidden) return null;
  if (S.tour === 'lock') return 1;
  if (tourFrom && tourFrom !== S.page && LIST_PAGES.includes(S.page)) { tourKeep('lock'); return 1; }
  tourFrom = tourFrom || S.page;
  return 0;
}

function renderTour() {
  const box = $('#tour'), at = tourStep();
  const target = at === null ? null : TOUR[at].target();
  box.hidden = !target;
  $('#tourshade').hidden = !target;
  if (!target) { box.dataset.shown = ''; return; }
  const shown = TOUR[at].name + ':' + L.Code;
  if (box.dataset.shown !== shown) { // not drawn again, so that its buttons keep the focus
    box.dataset.shown = shown;
    box.innerHTML = `<i class="tourarrow" aria-hidden="true"></i><small>${t('tour.step', { n: at + 1, total: TOUR.length })}</small>
      <h4 id="tourtitle">${t(at ? 'tour.lock.title' : 'tour.list.title')}</h4><p>${t(at ? 'tour.lock.text' : 'tour.list.text')}</p>
      <div class="actions"><button class="btn primary" data-act="${at ? 'tourend' : 'tournext'}">${t(at ? 'btn.done' : 'acc.next')}</button></div>`;
    target.scrollIntoView?.({ block: 'nearest' });
  }
  shadeAround(target);
  if (TOUR[at].beside && target.closest?.('#sidebar')) placeBeside(box, target);
  else placeTour(box, target);
}

// The grey covers the window except for a hole with the target's own corners. A click
// in the hole reaches the target, since what clip-path cuts away takes no clicks.
function shadeAround(target) {
  const r = target.getBoundingClientRect(), pad = 3;
  const x = r.left - pad, y = r.top - pad, w = r.width + 2 * pad, h = r.height + 2 * pad;
  const own = window.getComputedStyle ? parseFloat(getComputedStyle(target).borderTopLeftRadius) || 0 : 0;
  const c = Math.min(own + pad, w / 2, h / 2), arc = (dx, dy) => `a${c} ${c} 0 0 1 ${dx} ${dy}`;
  const hole = `M${x + c} ${y}h${w - 2 * c}${arc(c, c)}v${h - 2 * c}${arc(-c, c)}h${2 * c - w}${arc(-c, -c)}v${2 * c - h}${arc(c, -c)}z`;
  $('#tourshade').style.clipPath = `path(evenodd, "M0 0H${window.innerWidth}V${window.innerHeight}H0z${hole}")`;
}

// Beside a row in the sidebar, towards the page, with the arrow at the row's middle.
function placeBeside(box, target) {
  const r = target.getBoundingClientRect();
  const middle = r.top + r.height / 2;
  const top = Math.max(12, Math.min(middle - 30, window.innerHeight - box.offsetHeight - 12));
  box.classList.add('beside');
  box.style.left = r.right + 14 + 'px';
  box.style.top = top + 'px';
  box.style.setProperty?.('--arrow', middle - top + 'px');
}

// Under what it points at, inside the window, with the arrow at its middle or, for
// something wide, near its start.
function placeTour(box, target) {
  const r = target.getBoundingClientRect(), wide = document.documentElement.clientWidth || 0;
  const middle = r.width < 220 ? r.left + r.width / 2 : r.left + 40;
  const left = Math.max(12, Math.min(middle - 40, wide - box.offsetWidth - 12));
  box.classList.remove('beside');
  box.style.left = left + 'px';
  box.style.top = r.bottom + 12 + 'px';
  box.style.setProperty?.('--arrow', middle - left + 'px');
}

ACTIONS.tournext = () => { tourKeep('lock'); renderTour(); };
ACTIONS.tourend = () => { tourKeep('done'); renderTour(); };
if (window.addEventListener) window.addEventListener('resize', renderTour);
document.addEventListener('scroll', () => { if (!$('#tour').hidden) renderTour(); }, true);
