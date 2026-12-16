'use strict';
// Schedule: a list's schedule as a week you edit with the mouse, and the same schedule
// as a list of times. Both change one draft, S.week.
//   The week works per day, like a calendar: drag on free time to add a block, drag a
//   block's top or bottom edge to change when it starts or ends, drag its middle to
//   move it (also to another day), and its cross removes it. Quarter hour steps.
//   The list works per period, several days at once, to the minute.
// The draft is held as minutes of the week (0 is Sunday 00:00), so parts nobody
// touches keep their exact minutes. Saving sends the week, Go turns it into periods
// (core.PeriodsFromWeekIntervals) and checks the padlock.
//
// S.week = { id, orig, cov, periods, dirty, sel }
//   cov      one byte per minute of the week, 1 where the list blocks
//   orig     cov as it was loaded, to tell whether anything changed
//   periods  the list of times, as Go's PeriodDTO
//   sel      the selected block, { d: day, s: its start }

const STEP = 15; // minutes
const WEEK = 10080; // minutes in a week
let drag = null; // the block being drawn, moved or resized, see weekPointerDown

function toMin(t) {
  const m = /^(\d{1,2}):(\d{2})$/.exec(t || '');
  if (!m || +m[2] >= 60) return null;
  const v = +m[1] * 60 + +m[2];
  return v <= 1440 ? v : null;
}

function dayName(d) { return tx('dayIn.' + d); }

// The same rule as core.CoverageOf: an end before the start runs past midnight, and
// an end of 00:00 means midnight at the end of the day.
function coverageOf(periods) {
  const cov = new Uint8Array(WEEK);
  for (const p of periods) {
    const s = toMin(p.Start), e0 = toMin(p.End);
    const days = p.Days || [];
    if (s == null || e0 == null || !days.length || s >= 1440) continue;
    const e = e0 === 0 ? 1440 : e0;
    if (s === e) continue;
    for (const d of days) {
      if (e > s) cov.fill(1, d * 1440 + s, d * 1440 + e);
      else {
        cov.fill(1, d * 1440 + s, d * 1440 + 1440);
        const n = (d + 1) % 7;
        cov.fill(1, n * 1440, n * 1440 + e);
      }
    }
  }
  return cov;
}

// The blocked stretches of cov between from and to, as [start, end) minutes.
function runs(cov, from, to) {
  const out = [];
  for (let m = from; m < to;) {
    if (!cov[m]) { m++; continue; }
    const s = m;
    while (m < to && cov[m]) m++;
    out.push([s, m]);
  }
  return out;
}
const intervalsOf = cov => runs(cov, 0, WEEK);
const daySegs = (cov, d) => runs(cov, d * 1440, d * 1440 + 1440).map(([s, e]) => [s - d * 1440, e - d * 1440]);

// Derive the grid and the editable rows from the same policy snapshot.
function savedWeek(l) {
  const periods = JSON.parse(JSON.stringify(l.Schedule || []));
  const cov = coverageOf(periods);
  const w = { id: l.ID, orig: cov.slice(), cov, periods, dirty: false, sel: null, edit: 0, undo: [], redo: [] };
  w.current = weekSnapshot(w);
  return w;
}

// Keep the original rows too. Two edits can cover the same minutes, and
// an unfinished row cannot be reconstructed from a coverage bitmap.
function weekSnapshot(w, grid = false) {
  return { cov: w.cov.slice(), rows: grid ? null : JSON.stringify(w.periods) };
}

function recordWeek(w, grid = false) {
  const snapshot = weekSnapshot(w, grid);
  if (grid ? w.current.cov.every((v,i) => v === snapshot.cov[i]) : snapshot.rows === w.current.rows) return;
  w.undo.push(w.current);
  if (w.undo.length > 50) w.undo.shift();
  w.redo = [];
  w.current = snapshot;
}

async function stepWeek(direction) {
  const w = S.week;
  if (!w || !S.state.Unlocked || drag || w.saving || !w[direction].length) return;
  w[direction === 'undo' ? 'redo' : 'undo'].push(w.current);
  w.current = w[direction].pop();
  w.cov = w.current.cov.slice();
  w.sel = null;
  w.edit++;
  redrawWeek();
  if (w.current.rows == null) { w.periods = []; return weekEdited(false); }
  w.periods = JSON.parse(w.current.rows);
  redrawPeriods();
  schedState();
}

function scheduledTime(cov) {
  const minutes = cov.reduce((total, bit) => total + bit, 0);
  const h = Math.floor(minutes / 60), m = minutes % 60;
  return [h && t('dur.h', {n:h}), (m || !h) && t('dur.min', {n:m})].filter(Boolean).join(' ');
}

function weekTotal(w) {
  const saved = scheduledTime(w.orig);
  const current = scheduledTime(w.cov);
  const change = !w.invalid && saved !== current
    ? `<span>${saved} <span aria-hidden="true">→</span></span> ` : '';
  return `${t('sched.total')} <b>${change}${w.invalid ? saved : current}</b>`;
}

function historyButtons(w) {
  return ['undo','redo'].map(direction => `<button class="btn" data-act="${direction}week" ${!w[direction].length || w.saving ? 'disabled' : ''}>
    <span aria-hidden="true">${direction === 'undo' ? '↶' : '↷'}</span>${t('sched.' + direction)}</button>`).join('');
}

async function schedulePage(l) {
  const editable = S.state.Unlocked;
  const request = revision;
  const now = await api().NowMinute();
  if (request !== revision) return;
  const draft = S.week?.id === l.ID && (S.week.dirty || S.week.saving);
  // While locked, display only saved times. Unlocking resumes the draft.
  const saved = savedWeek(l);
  const history = S.week?.id === l.ID && (S.week.undo.length || S.week.redo.length) &&
    S.week.orig.every((v,i) => v === saved.cov[i]);
  if (!draft && !history) S.week = saved;
  const w = editable ? S.week : saved;
  S.nowDay = Math.floor(now / 1440);
  S.nowMin = now % 1440;
  const hours = hourMarks([0, 3, 6, 9, 12, 15, 18, 21, 24], 22);
  const days = ORDER.map(d => `<div class="weday ${d === S.nowDay ? 'today' : ''}"><b>${esc(DAYS(d))}</b><div class="wecol" data-day="${d}">${blocksHTML(w, d, editable)}</div></div>`).join('');
  const help = (!editable && draft ? t('sched.dirty') + ' ' : '') + t(editable ? 'sched.help' : 'sched.unlockHelp');
  const week = `<div class="card wecard"><div class="weektools"><h2>${t('week.title')}</h2>${editable ? historyButtons(w) : ''}</div><div class="muted small wehelp">${help}</div>
    <div class="weekedit ${editable ? 'on' : ''}" id="weekedit"><div class="wehours">${hours}</div><div class="wedays">${days}</div></div>
    <div id="weektotal" class="weektotal">${weekTotal(w)}</div></div>`;
  const off = w.dirty ? '' : 'disabled';
  const list = editable
    ? `<div class="card periods"><h2>${t('sched.times')}</h2><div id="periods">${periodRows(w)}</div>
      <button class="btn" data-act="addperiod">＋ ${t('sched.addTime')}</button>
      <p class="muted small">${t('sched.overnight', { from: clockText(23 * 60), to: clockText(5 * 60 + 30) })}</p>
      <div class="foot"><span class="grow muted small" id="schedstate" role="status">${esc(draftText(w))}</span>
        <button class="btn" data-act="resetweek" ${off}>${t('btn.reset')}</button><button class="btn primary" data-act="saveweek" ${w.invalid || w.saving ? 'disabled' : off}>${t('btn.save')}</button></div></div>`
    : `<div class="card periods"><h2>${t('sched.times')}</h2>${(l.ScheduleText || []).map(s => `<div class="pline">${esc(s)}</div>`).join('') || `<div class="muted">${t('sched.empty')}</div>`}</div>`;
  return `<div class="sched">${week}${list}</div>`;
}

// The blocks of a day. A block tall enough for two lines shows its times, start above
// end, so a narrow day never cuts them.
function blocksHTML(w, d, editable) {
  const col = document.querySelector('#weekedit .wecol');
  const labelMin = 30 / ((col && col.clientHeight) || 380) * 1440;
  return daySegs(w.cov, d).map(([s, e]) => {
    const sel = w.sel && w.sel.d === d && w.sel.s === s;
    const label = e - s >= labelMin && !(s === 0 && e === 1440); // a whole day needs no times
    return `<div class="weblk ${sel ? 'sel' : ''}" data-day="${d}" data-s="${s}" data-e="${e}" style="top:${s / 14.4}%;height:${(e - s) / 14.4}%">${label ? `<span>${clockText(s)}<br>${clockText(e)}</span>` : ''}${editable ? `<i class="edge top"></i><i class="edge bot"></i><button class="x" data-act="rmblock" title="${t('btn.remove')}">×</button>` : ''}</div>`;
  }).join('') + (d === S.nowDay ? nowLine(S.nowMin, true) : '');
}

function redrawWeek() {
  const ed = $('#weekedit');
  if (!ed || !S.week) return;
  const editable = ed.classList.contains('on');
  ed.querySelectorAll('.wecol').forEach(c => { c.innerHTML = blocksHTML(S.week, +c.dataset.day, editable); });
}

const dayGroups = { everyDay: [0,1,2,3,4,5,6], weekdays: [1,2,3,4,5], weekends: [0,6] };
function periodRows(w) {
  if (!w.periods.length) return `<p class="muted">${t('sched.noTimes')}</p>`;
  return w.periods.map((p, i) => {
    const days = ORDER.map(d => { const on = (p.Days || []).includes(d); return `<button class="daychip ${on ? 'on' : ''}" data-act="daychip" aria-pressed="${on}" data-i="${i}" data-d="${d}" title="${esc(DAYS(d))}">${t('dayMin.' + d)}</button>`; }).join('');
    const groups = Object.entries(dayGroups).map(([name, days]) => {
      const match = p.Days?.length === days.length && days.every(d => p.Days.includes(d));
      return `<button data-act="daygroup" data-i="${i}" data-group="${name}" aria-pressed="${match}">${t('sched.' + name)}</button>`;
    }).join('');
    const field = which => `<input type="time" value="${esc(which === 'start' ? p.Start : p.End === '24:00' ? '00:00' : p.End)}" data-time="${which}" data-i="${i}">`;
    const times = allDay(p) ? '' : `<span class="times">${t('sched.fromTo', { from: { html: field('start') }, to: { html: field('end') } })}</span>`;
    return `<div class="period" aria-invalid="${invalidPeriod(p)}"><div class="prow"><div class="days">${days}</div><button class="iconbtn" data-act="rmperiod" data-i="${i}" title="${t('sched.removeTime')}">${I.trash}</button></div>
      <div class="daygroups">${groups}</div>
      <div class="prow">${times}<label class="allday"><input type="checkbox" data-allday="${i}" ${allDay(p) ? 'checked' : ''}> ${t('sched.wholeDay')}</label></div></div>`;
  }).join('');
}

function redrawPeriods() {
  const box = $('#periods');
  if (box) { box.inert = false; box.innerHTML = periodRows(S.week); }
}

function allDay(p) { return p.Start === '00:00' && (p.End === '24:00' || p.End === '00:00'); }

function invalidPeriod(p) {
  const start = toMin(p.Start), end = toMin(p.End);
  return !p.Days?.length || start == null || start >= 1440 || end == null || start === (end || 1440);
}

const draftText = w => tx(w.invalid ? 'sched.invalid' : w.dirty ? 'sched.dirty' : 'sched.clean');

// Whether the draft differs from the saved schedule, shown by the foot of the list.
function schedState() {
  const w = S.week;
  w.invalid = w.periods.some(invalidPeriod);
  document.querySelectorAll('#periods .period').forEach((row, i) => {
    if (w.periods[i]) row.setAttribute('aria-invalid', String(invalidPeriod(w.periods[i])));
  });
  w.dirty = w.invalid || w.cov.some((v, i) => v !== w.orig[i]);
  const total = $('#weektotal');
  if (total && S.state.Unlocked) total.innerHTML = weekTotal(w);
  for (const dir of ['undo', 'redo']) {
    const button = $(`[data-act="${dir}week"]`);
    if (button) button.disabled = w.saving || !w[dir].length;
  }
  const st = $('#schedstate');
  if (st) st.textContent = draftText(w);
  document.querySelectorAll('[data-act="resetweek"], [data-act="saveweek"]').forEach(b => { b.disabled = !w.dirty || w.saving || (w.invalid && b.dataset.act === 'saveweek'); });
}

// After an edit in the week: the list of times follows.
async function weekEdited(record = true) {
  const week = S.week;
  if (record) recordWeek(week, true);
  const box = $('#periods');
  if (box) box.inert = true;
  schedState();
  const edit = week.edit = (week.edit || 0) + 1;
  let periods;
  try {
    periods = await api().WeekPeriods(intervalsOf(week.cov));
  } finally {
    if (box && week === S.week && edit === week.edit) box.inert = false;
  }
  if (week !== S.week || edit !== week.edit) return;
  week.periods = periods || [];
  week.current.rows = JSON.stringify(week.periods);
  schedState();
  redrawPeriods();
}

// After an edit in the list: the week follows. The list stays as typed.
function periodsEdited(redrawList) {
  S.week.edit = (S.week.edit || 0) + 1;
  S.week.cov = coverageOf(S.week.periods);
  recordWeek(S.week);
  S.week.sel = null;
  schedState();
  redrawWeek();
  if (redrawList) redrawPeriods();
}

function setAllDay(i, on) {
  const p = S.week.periods[i];
  if (on) p.previousHours = [p.Start, p.End];
  [p.Start, p.End] = on ? ['00:00', '24:00'] : p.previousHours || ['09:00', '17:00'];
  periodsEdited(true);
}

// A time typed in the list. An end of 00:00 is midnight at the end of the day.
function setTime(i, which, value) {
  const p = S.week.periods[i];
  let v = value;
  if (which === 'end' && v === '00:00') v = '24:00';
  p[which === 'start' ? 'Start' : 'End'] = v;
  periodsEdited(false);
}

// Drawing in the week

function minuteAt(col, y) {
  const r = col.getBoundingClientRect();
  return Math.max(0, Math.min(1440, (y - r.top) / r.height * 1440));
}
const snapTo = m => Math.max(0, Math.min(1440, Math.round(m / STEP) * STEP));

// The flag beside the pointer says what the drag will make.
function showFlag(e, text) {
  let f = $('#weflag');
  if (!f) { f = document.createElement('div'); f.id = 'weflag'; f.className = 'weflag'; document.body.appendChild(f); }
  f.textContent = text;
  f.style.left = e.clientX + 14 + 'px';
  f.style.top = e.clientY + 14 + 'px';
}
function hideFlag() {
  const f = $('#weflag');
  if (f) f.remove();
}

// A press in the editable week starts a drag: a new block on free time, or a block's
// top edge, bottom edge or middle.
function weekPointerDown(e) {
  if (e.button !== 0 || !S.week || S.week.invalid || !e.target.closest) return;
  const ed = e.target.closest('#weekedit.on');
  const col = e.target.closest('.wecol');
  if (!ed || !col || e.target.closest('.x')) return;
  e.preventDefault();
  const blk = e.target.closest('.weblk');
  const mode = !blk ? 'new' : e.target.closest('.edge.top') ? 'top' : e.target.closest('.edge.bot') ? 'bot' : 'move';
  drag = { week: S.week, selection: S.week.sel, mode, d: +col.dataset.day, s: blk ? +blk.dataset.s : 0, e: blk ? +blk.dataset.e : 0,
    m0: minuteAt(col, e.clientY), x0: e.clientX, y0: e.clientY, moved: false, base: S.week.cov.slice() };
}

function dragTo(e) {
  if (drag.week !== S.week) return cancelDrag();
  if (!drag.moved && Math.abs(e.clientX - drag.x0) + Math.abs(e.clientY - drag.y0) < 4) return;
  drag.moved = true;
  $('#weekedit')?.classList.add('dragging'); // grips and cross wait until it ends
  const cols = [...document.querySelectorAll('#weekedit .wecol')];
  if (!cols.length) return;
  // The column under the pointer.
  let i1 = cols.findIndex(c => e.clientX < c.getBoundingClientRect().right + 3);
  if (i1 < 0) i1 = cols.length - 1;
  const d1 = +cols[i1].dataset.day, m = minuteAt(cols[i1], e.clientY);
  const cov = drag.base.slice();
  const put = (d, a, b, v) => cov.fill(v, d * 1440 + a, d * 1440 + b);
  let text;
  if (drag.mode === 'top') {
    const ns = Math.max(0, Math.min(snapTo(m), drag.e - STEP));
    put(drag.d, drag.s, drag.e, 0);
    put(drag.d, ns, drag.e, 1);
    text = tx('sched.flag', { day: dayName(drag.d), from: clockText(ns), to: clockText(drag.e) });
  } else if (drag.mode === 'bot') {
    const ne = Math.min(1440, Math.max(snapTo(m), drag.s + STEP));
    put(drag.d, drag.s, drag.e, 0);
    put(drag.d, drag.s, ne, 1);
    text = tx('sched.flag', { day: dayName(drag.d), from: clockText(drag.s), to: clockText(ne) });
  } else if (drag.mode === 'move') {
    const len = drag.e - drag.s;
    const ns = Math.max(0, Math.min(1440 - len, drag.s + Math.round((m - drag.m0) / STEP) * STEP));
    put(drag.d, drag.s, drag.e, 0);
    put(d1, ns, ns + len, 1);
    text = tx('sched.flag', { day: dayName(d1), from: clockText(ns), to: clockText(ns + len) });
  } else {
    const i0 = ORDER.indexOf(drag.d);
    const [ia, ib] = i0 <= i1 ? [i0, i1] : [i1, i0];
    const a = Math.min(1440 - STEP, Math.floor(Math.min(drag.m0, m) / STEP) * STEP);
    const b = Math.max(a + STEP, snapTo(Math.max(drag.m0, m)));
    for (let i = ia; i <= ib; i++) put(ORDER[i], a, b, 1);
    const days = ia === ib ? dayName(ORDER[ia]) : tx('sched.dayRangeIn', { from: dayName(ORDER[ia]), to: dayName(ORDER[ib]) });
    text = tx('sched.flagNew', { days, from: clockText(a), to: clockText(b) });
  }
  S.week.cov = cov;
  S.week.sel = null;
  redrawWeek();
  showFlag(e, text);
}

async function endDrag() {
  if (drag.week !== S.week) return cancelDrag();
  $('#weekedit')?.classList.remove('dragging');
  const d = drag;
  drag = null;
  hideFlag();
  if (!d.moved) {
    if (d.mode !== 'new') { // a click on a block selects it: its cross shows, Delete removes it
      S.week.sel = { d: d.d, s: d.s };
      redrawWeek();
      return;
    }
    const a = Math.min(1440 - STEP, Math.floor(d.m0 / STEP) * STEP); // a click on free time adds an hour
    S.week.cov.fill(1, d.d * 1440 + a, d.d * 1440 + Math.min(1440, a + 60));
    redrawWeek();
  }
  await weekEdited();
}

function cancelDrag() {
  if (drag && drag.week === S.week) {
    S.week.cov = drag.base;
    S.week.sel = drag.selection;
    redrawWeek();
  }
  $('#weekedit')?.classList.remove('dragging');
  drag = null;
  hideFlag();
}

async function removeBlock(d, s) {
  if (S.week.invalid) return;
  const seg = daySegs(S.week.cov, d).find(([a]) => a === s);
  if (!seg) return;
  S.week.cov.fill(0, d * 1440 + seg[0], d * 1440 + seg[1]);
  S.week.sel = null;
  redrawWeek();
  await weekEdited();
}

Object.assign(ACTIONS, {
  undoweek: () => stepWeek('undo'),
  redoweek: () => stepWeek('redo'),
  resetweek: async () => { if (await leaveEditor()) return refresh(); },
  saveweek: async () => {
    const w = S.week;
    if (!S.state.Unlocked || !w?.dirty || w.invalid || w.saving || drag) return;
    const submitted = w.cov.slice();
    w.saving = true;
    schedState();
    try {
      const r = await api().SaveWeek(w.id, intervalsOf(submitted), intervalsOf(w.orig));
      toast(r.Message);
      if (w !== S.week) return;
      if (r.OK) {
        w.orig = submitted;
        w.undo = [];
        w.redo = [];
        if (w.cov.some((v,i) => v !== submitted[i])) w.undo.push({cov:submitted, rows:null});
      }
    } finally {
      w.saving = false;
      if (w === S.week) schedState();
    }
    if (!drag) await refresh();
  },
  rmblock: b => { const blk = b.closest('.weblk'); return removeBlock(+blk.dataset.day, +blk.dataset.s); },
  daygroup: b => {
    S.week.periods[+b.dataset.i].Days = dayGroups[b.dataset.group].slice();
    periodsEdited(true);
    $(`[data-act="daygroup"][data-i="${b.dataset.i}"][data-group="${b.dataset.group}"]`)?.focus();
  },
  daychip: b => { const p = S.week.periods[+b.dataset.i], d = +b.dataset.d; p.Days = p.Days.includes(d) ? p.Days.filter(x => x !== d) : [...p.Days, d].sort(); return periodsEdited(true); },
  addperiod: () => { S.week.periods.push({ ID: '', Days: [0, 1, 2, 3, 4, 5, 6], Start: '22:00', End: '06:00' }); return periodsEdited(true); },
  rmperiod: b => { S.week.periods.splice(+b.dataset.i, 1); return periodsEdited(true); },
});
