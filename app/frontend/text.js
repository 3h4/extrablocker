'use strict';
// Text file: every list as one text. What only blocks more is saved at once, what
// loosens needs the padlock. While typing, Go says what saving would do.

function textPage() {
  return {
    fill: true,
    head: `<h1>${t('page.text')}</h1><p class="sub">${t('text.sub')}</p>`,
    body: `<textarea class="text" id="text" readonly spellcheck="false" wrap="off" dir="ltr"></textarea>
    <div class="foot"><span class="grow muted" id="textstatus">${t('text.noChanges')}</span>
      <button class="btn" data-act="importtext" disabled>${t('btn.import')}</button><button class="btn" data-act="exporttext">${t('btn.export')}</button>
      <button class="btn" data-act="copytext">${t('btn.copy')}</button><button class="btn" data-act="resettext" disabled>${t('btn.reset')}</button><button class="btn primary" data-act="savetext" disabled>${t('btn.save')}</button></div>`,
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
  $('#textstatus').textContent = tx('text.noChanges');
  $('#textstatus').style.color = '';
  syncResetText();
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

// Reset and Save only have something to do while the text is edited.
function syncResetText() {
  const busy = $('#text').readOnly;
  $('[data-act="importtext"]').disabled = busy;
  document.querySelectorAll('[data-act="resettext"], [data-act="savetext"]').forEach(b => { b.disabled = busy || !textEdited(); });
}

const checkText = debounce(async () => {
  const el = $('#textstatus');
  if (!el) return;
  const value = $('#text').value;
  const r = await api().CheckText(value);
  if (el !== $('#textstatus') || $('#text')?.value !== value) return;
  const say = (text, color = '') => { el.textContent = text; el.style.color = color; };
  const andMore = (list, key) => (list.length > 1 ? ' ' + tx(key, { n: list.length - 1 }) : '');
  if (!r.Changed) return say(tx('text.noChanges'));
  if (r.Errors && r.Errors.length) return say(r.Errors[0] + andMore(r.Errors, 'text.moreErrors'), 'var(--orange)');
  if (!r.Reasons || !r.Reasons.length) return say(tx('text.onlyMore'), 'var(--green)');
  say(tx(S.state.Unlocked ? 'text.reason' : 'text.reasonLocked', { reason: r.Reasons[0] + andMore(r.Reasons, 'text.moreReasons') }), 'var(--red)');
}, 300);

// Import only fills the box, after a warning. Saving is the usual Save, with its padlock.
async function importText() {
  const editor = $('#text');
  const f = await api().ImportText();
  if (editor !== $('#text') || editor.readOnly) return;
  if (!f.OK) { if (f.Message) toast(f.Message); return; }
  if (!await confirmBox(tx('text.importTitle'), tx('text.importBody', { file: f.Name }), tx('btn.import'))) return;
  $('#text').value = f.Text;
  syncResetText();
  checkText();
  toast(tx('text.imported'));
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
    }
  }
}

Object.assign(ACTIONS, {
  copytext: async () => { try { await navigator.clipboard.writeText($('#text').value); toast(tx('text.copied')); } catch { toast(tx('text.copyFailed')); } },
  resettext: async () => { if (await leaveEditor()) await loadText(); },
  importtext: () => importText(),
  exporttext: () => exportText(),
  savetext: () => saveText(),
});
