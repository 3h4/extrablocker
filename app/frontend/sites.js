'use strict';
// Websites: a list's domain rules in two columns, Blocks and Exceptions (the list on
// DNS protection uses the first). One field per column searches it, and Block or Add
// adds what was typed. An exception loosens the blocking, so it can only be
// added while unlocked, but the field still searches.

const RULE_BATCH = 250;
const ruleLimits = new Map(); // Keep expanded lists visible across status refreshes.

const side = exc => (exc ? 'e' : 'b'); // in the ids: in-b, hint-e
const ruleKey = (l, exc) => side(exc) + ':' + l.ID; // the column's search in S.q

function rulesColumn(l, exc) {
  const key = ruleKey(l, exc);
  const result = ruleResults(l, exc);
  const intro = t(exc ? 'sites.excIntro' : l.Purpose === 'dns' ? 'sites.dnsIntro' : 'sites.blockIntro');
  const off = exc && !S.state.Unlocked ? 'disabled' : '';
  const placeholder = t(exc ? (off ? 'sites.excSearch' : 'sites.excAdd') : l.Purpose === 'dns' ? 'sites.dnsAdd' : 'sites.blockAdd');
  let html = `<div class="col"><div class="colhead"><h2>${t(exc ? 'sites.exceptions' : 'sites.blocks')} <span class="rulecount" id="count-${side(exc)}" aria-live="polite">${result.count}</span></h2></div><div class="muted small intro">${intro}</div>
    <div class="addrow"><input class="field" type="search" dir="ltr" spellcheck="false" autocomplete="off" aria-label="${t(exc ? 'sites.exceptions' : 'sites.blocks')}" id="in-${side(exc)}" data-exc="${exc ? 1 : 0}" data-search="${esc(key)}" placeholder="${placeholder}" value="${esc(S.q[key] || '')}">
    <button class="btn ${exc ? '' : 'primary'}" data-act="addrule" data-exc="${exc ? 1 : 0}" ${off} title="${off ? t('sites.unlockForExc') : ''}">${t(exc ? 'btn.add' : 'btn.block')}</button></div>
    <div class="hint" id="hint-${side(exc)}"></div>`;
  html += `<div class="rows" id="rows-${esc(key)}" data-scroll="rows-${esc(key)}">${result.html}</div>`;
  if (!exc && l.ColdTurkeyOnly && l.ColdTurkeyOnly.length) {
    html += `<details><summary>${t('sites.coldTurkeyOnly', { n: l.ColdTurkeyOnly.length })}</summary><pre>${esc(l.ColdTurkeyOnly.join('\n'))}</pre></details>`;
  }
  return html + '</div>';
}

// The rules that match the column's search. Only unlocked can they be removed.
function matchesRule(r, q) {
  return r.Display.toLowerCase().includes(q) || r.Text.toLowerCase().includes(q);
}

function ruleResults(l, exc) {
  const key = ruleKey(l, exc);
  const q = (S.q[key] || '').trim().toLowerCase();
  const all = exc ? l.ExceptionRules : l.BlockRules;
  const rules = q ? all.filter(r => matchesRule(r, q)) : all;
  const count = q ? `${num(rules.length)} / ${num(all.length)}` : num(all.length);
  if (!rules.length) return { count, html: emptyRow(t(q ? 'rows.noMatch' : exc ? 'sites.noExceptions' : 'sites.noBlocks')) };
  const limit = ruleLimits.get(key) || RULE_BATCH;
  const html = rules.slice(0, limit).map(r => {
    const at = q ? r.Display.toLowerCase().indexOf(q) : -1;
    const label = at < 0 ? esc(r.Display) : esc(r.Display.slice(0, at)) +
      `<mark>${esc(r.Display.slice(at, at + q.length))}</mark>` + esc(r.Display.slice(at + q.length));
    return `<div class="row"><span class="grow" title="${esc(r.Text)}"><bdi dir="ltr">${label}</bdi>${r.Broad ? ` <span class="tag">${t(r.Text === '*' ? 'sites.everything' : 'sites.wholeTld')}</span>` : ''}</span>
      ${S.state.Unlocked ? `<button class="iconbtn" data-act="rmrule" data-exc="${exc ? 1 : 0}" data-text="${esc(r.Text)}" aria-label="${t('btn.remove')} ${esc(r.Display)}" title="${t('btn.remove')}">${I.trash}</button>` : ''}</div>`;
  }).join('') + (rules.length > limit ? `<button class="more-rules" data-act="morerules" data-exc="${exc ? 1 : 0}">${t('btn.more')} (${num(limit)} / ${num(rules.length)})</button>` : '');
  return { count, html };
}

function updateRules(exc, expand = false) {
  const key = ruleKey(S.list, exc);
  const box = document.getElementById('rows-' + key);
  if (!box) return;
  const limit = ruleLimits.get(key) || RULE_BATCH;
  if (expand) ruleLimits.set(key, limit + RULE_BATCH);
  else ruleLimits.delete(key);
  const result = ruleResults(S.list, exc);
  document.getElementById('count-' + side(exc)).textContent = result.count;
  box.innerHTML = result.html;
  if (!expand) box.scrollTop = 0;
  else if (box.children[limit]) {
    const next = box.children[limit];
    next.tabIndex = -1;
    next.focus({ preventScroll: true });
    next.scrollIntoView({ block: 'nearest' });
  }
}

// The hint under the field says what the typed text will mean. While the text matches
// rules it is a search: no warning until nothing matches.
const ruleHint = input => hintTimers[side(input.dataset.exc === '1')](input);
const hintTimers = { b: debounce(showRuleHint, 120), e: debounce(showRuleHint, 120) };
async function showRuleHint(input) {
  const exc = input.dataset.exc === '1';
  const el = $('#hint-' + side(exc));
  if (!el || input !== $('#in-' + side(exc))) return;
  const say = (text, kind = '') => { el.textContent = text; el.className = 'hint' + (kind ? ' ' + kind : ''); };
  if (!input.value.trim() || (exc && !S.state.Unlocked)) return say('');
  const v = input.value.trim().toLowerCase();
  const rules = (S.list && (exc ? S.list.ExceptionRules : S.list.BlockRules)) || [];
  if (rules.some(x => x.Display === v || x.Text === v)) return say(tx('sites.already'));
  const r = await api().Hint(input.value, exc);
  if (input.value.trim().toLowerCase() !== v || input !== $('#in-' + side(exc))) return;
  if (!r.OK && rules.some(x => matchesRule(x, v))) return say('');
  say(r.Message || '', r.Message ? (r.OK ? 'ok' : 'warn') : '');
}

const pendingRules = new Set();
async function addRule(exc) {
  const input = $('#in-' + side(exc));
  if (!input || !input.value.trim() || (exc && !S.state.Unlocked)) return;
  const key = ruleKey(S.list, exc);
  const value = input.value;
  if (pendingRules.has(key)) return;
  pendingRules.add(key);
  let r;
  try {
    r = await api().AddRule(S.list.ID, value, exc);
  } finally {
    pendingRules.delete(key);
  }
  toast(r.Message);
  if (r.OK && S.q[key] === value) S.q[key] = '';
  if (!r.OK || input !== $('#in-' + side(exc))) return;
  const position = [input.selectionStart, input.selectionEnd];
  const keepFocus = document.activeElement === input || document.activeElement?.dataset?.act === 'addrule';
  await refresh();
  const again = $('#in-' + side(exc));
  if (again && again.dataset.search === key && keepFocus) {
    again.focus();
    if (again.value) again.setSelectionRange(...position);
  }
}

Object.assign(ACTIONS, {
  morerules: b => updateRules(b.dataset.exc === '1', true),
  addrule: b => addRule(b.dataset.exc === '1'),
  rmrule: b => act(api().RemoveRule(S.list.ID, b.dataset.text, b.dataset.exc === '1')),
});
