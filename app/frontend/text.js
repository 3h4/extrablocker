'use strict';
// Text file: every list as one text. What only blocks more is saved at once, what
// loosens needs the padlock. While typing, Go says what saving would do, and a band above
// the text says that nothing is saved yet, or what is wrong and on which line.

function textPage() {
  return {
    fill: true,
    head: `<h1>${t('page.text')}</h1><p class="sub">${t('text.sub')}</p>`,
    body: `<div class="textband" id="textstatus" role="status" hidden></div>
    <textarea class="text" id="text" readonly spellcheck="false" wrap="off" dir="ltr"></textarea>
    <div class="foot"><span class="grow"></span>
      <button class="btn" data-act="importtext" disabled>${t('btn.import')}</button><button class="btn" data-act="exporttext">${t('btn.export')}</button>
      <button class="btn" data-act="copytext">${t('btn.copy')}</button><button class="btn" data-act="resettext" disabled>${t('btn.reset')}</button><button class="btn primary" data-act="savetext" disabled>${t('btn.saveUse')}</button></div>`,
  };
}

async function loadText() {
  const editor = $('#text');
  editor.readOnly = true;
  syncResetText();
  let text;
  try {
    text = await api().Text();
  } finally {
    if (editor === $('#text')) {
      editor.readOnly = false;
      syncResetText();
    }
  }
  if (editor !== $('#text')) return;
  if (!text) {
    toast(tx('card.noPolicy'));
    return;
  }
  editor.value = S.textOriginal = text;
  textBand(null);
}

// The text is edited and not saved.
const textEdited = () => S.page === 'text' && $('#text') && $('#text').value !== S.textOriginal;

// Another language draws the page around an edited text again, which the refresh does
// not (renderPage). What is typed, the selection and the scroll stay as they were.
function redrawText() {
  const old = $('#text');
  if (!old || old.readOnly) return; // loading or saving, which draws the page after
  const keep = { value: old.value, start: old.selectionStart, end: old.selectionEnd, top: old.scrollTop, left: old.scrollLeft };
  const parts = textPage();
  $('#head').innerHTML = parts.head;
  $('#page').innerHTML = parts.body;
  const editor = $('#text');
  editor.value = keep.value;
  editor.readOnly = false;
  if (editor.setSelectionRange) editor.setSelectionRange(keep.start, keep.end);
  editor.scrollTop = keep.top;
  editor.scrollLeft = keep.left;
  syncResetText();
  checkText();
}

// Reset and Save only have something to do while the text is edited, and a text with
// errors cannot be saved.
function syncResetText() {
  const busy = $('#text').readOnly;
  $('[data-act="importtext"]').disabled = busy;
  $('[data-act="resettext"]').disabled = busy || !textEdited();
  $('[data-act="savetext"]').disabled = busy || !textEdited() || !!S.textLine;
}

// textBand draws the band for what CheckText answered. Nothing to say hides it.
function textBand(r) {
  const band = $('#textstatus'), editor = $('#text');
  S.textLine = r && r.Changed && r.Errors?.length ? r.Line : 0;
  editor.classList.toggle('wrong', !!S.textLine);
  editor.style.setProperty('--line', S.textLine);
  band.hidden = !r || !r.Changed;
  band.classList.toggle('wrong', !!S.textLine);
  if (S.textLine) {
    band.innerHTML = `<div class="grow"><strong>${t('text.cannot', { n: r.Errors.length })}</strong> ${esc(r.Errors[0])}</div><button class="btn" data-act="showline">${t('text.showLine')}</button>`;
  } else if (!band.hidden) {
    const reasons = r.Reasons || [];
    const lock = S.state.Unlocked ? '' : t(reasons.length ? 'text.needsUnlock' : 'text.onlyMore');
    const more = reasons.length > 4 ? `<li>${t('text.moreReasons', { n: reasons.length - 4 })}</li>` : '';
    band.innerHTML = `<div class="grow"><strong>${t('text.unsaved')}</strong> ${t('text.unsavedBody')} ${lock}${
      reasons.length ? `<ul>${reasons.slice(0, 4).map(x => `<li>${esc(x)}</li>`).join('')}${more}</ul>` : ''}</div>`;
  }
  syncResetText();
}

const checkText = debounce(async () => {
  const el = $('#textstatus');
  if (!el) return;
  const value = $('#text').value;
  const r = await api().CheckText(value);
  if (el !== $('#textstatus') || $('#text')?.value !== value) return;
  textBand(r);
}, 300);

// showLine selects the line with the error and scrolls to it.
function showLine() {
  const editor = $('#text');
  if (!S.textLine) return;
  const lines = editor.value.split('\n');
  const start = lines.slice(0, S.textLine - 1).join('\n').length + (S.textLine > 1 ? 1 : 0);
  editor.focus();
  editor.setSelectionRange(start, start + (lines[S.textLine - 1] || '').length);
  editor.scrollTop = Math.max(0, (S.textLine - 5) * 20); // the line height in style.css
  editor.scrollLeft = 0;
}

// importBox says what is in the file before anything changes. Resolves 'use' to save it
// at once, 'review' to only put it in the box, or null. A file with errors, or one that
// loosens while the padlock is locked, cannot be saved at once.
function importBox(file, r) {
  const wrong = r.Errors?.length ? r.Errors : r.Lists?.length ? [] : [tx('text.importEmpty')];
  const locked = !wrong.length && !S.state.Unlocked && r.Reasons?.length;
  let body;
  if (wrong.length) {
    const more = wrong.length > 5 ? `<li>${t('text.moreErrors', { n: wrong.length - 5 })}</li>` : '';
    body = `<h3>${t('text.importErrorTitle', { file })}</h3><ul class="importerrors">${wrong.slice(0, 5).map(e => `<li>${esc(e)}</li>`).join('')}${more}</ul>
      <p class="muted">${t('text.importError')}</p>`;
  } else {
    body = `<h3>${t('text.importTitle', { file })}</h3><p>${t('text.importLists', { n: r.Lists.length, names: r.Lists.join(', ') })}</p>
      <p class="muted">${t('text.importBody')}</p>${r.Removed?.length ? `<p>${t('text.removed', { names: r.Removed.join(', ') })}</p>` : ''}
      ${locked ? `<p class="muted">${t('text.importLocked', { button: tx('btn.saveUse') })}</p>` : ''}`;
  }
  const direct = !wrong.length && !locked;
  return new Promise(resolve => {
    const s = modal(`${body}<div class="actions"><button class="btn" id="no">${t('btn.cancel')}</button>
      <button class="btn${direct ? '' : ' primary'}" id="review">${t('btn.review')}</button>${direct ? `<button class="btn primary" id="yes">${t('btn.saveUse')}</button>` : ''}</div>`);
    const done = v => { closeModal(); resolve(v); };
    s.querySelector('#no').focus();
    s.querySelector('#no').onclick = () => done(null);
    s.querySelector('#review').onclick = () => done('review');
    if (direct) s.querySelector('#yes').onclick = () => done('use');
  });
}

async function importText() {
  const editor = $('#text');
  const f = await api().ImportText();
  if (editor !== $('#text') || editor.readOnly) return;
  if (!f.OK) { if (f.Message) toast(f.Message); return; }
  const r = await api().CheckText(f.Text);
  if (!r.Changed) return toast(tx('text.importSame', { file: f.Name }));
  const choice = await importBox(f.Name, r);
  if (!choice || editor !== $('#text') || editor.readOnly) return;
  editor.value = f.Text;
  textBand(r);
  if (choice === 'use') await saveText();
  else if (S.textLine) showLine();
}

async function exportText() {
  const r = await api().ExportText($('#text').value);
  if (r.Message) toast(r.Message);
}

async function saveText() {
  const editor = $('#text');
  if (!editor || editor.readOnly || !textEdited()) return;
  editor.readOnly = true;
  syncResetText();
  try {
    const r = await api().SaveText(editor.value, S.textOriginal);
    toast(r.Message);
    if (!r.OK || editor !== $('#text')) return;
    S.textOriginal = editor.value;
    await refresh();
  } finally {
    if (editor === $('#text')) {
      editor.readOnly = false;
      syncResetText();
      checkText();
    }
  }
}

Object.assign(ACTIONS, {
  copytext: async () => { try { await navigator.clipboard.writeText($('#text').value); toast(tx('text.copied')); } catch { toast(tx('text.copyFailed')); } },
  resettext: async () => { if (await leaveEditor()) await loadText(); },
  importtext: () => importText(),
  exporttext: () => exportText(),
  showline: () => showLine(),
  savetext: () => saveText(),
});
