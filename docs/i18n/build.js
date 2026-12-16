// Writes the website in every language from the two templates here and one file of
// texts per language: English at the root of docs/, the others in a folder each
// (docs/sv/, docs/de/ and so on). The pages are plain HTML, so GitHub Pages serves
// them as they are. Run it after changing a template or a text:
//   node docs/i18n/build.js          writes the pages
//   node docs/i18n/build.js --check  fails if a language lacks a text, a text lacks
//                                    the markup English has, or a page is not as built
// A text may hold the markup English has (<code>, <b>, links), nothing else. It names a
// button in the app with {{app:key}}, so the website and the app always say the same.
'use strict';
const fs = require('fs');
const path = require('path');

const DOCS = path.join(__dirname, '..');
// Changing a shared asset invalidates the cached copy in every language.
function asset(file) {
  const data = fs.readFileSync(path.join(DOCS, file));
  const hash = require('crypto').createHash('sha256').update(data).digest('hex');
  return file + '?v=' + hash.slice(0, 12);
}
const style = asset('style.css'), script = asset('site.js');
// The front page has its own look and script, with the moving sky.
const homestyle = asset('home.css'), homescript = asset('home.js');
const earth = {
  renderer: asset('earth/earth.js'), shader: asset('earth/earth.frag'), catalog: asset('earth/stars.bin'),
  switches: asset('earth/switches.png'), land: asset('earth/day.webp'), lights: asset('earth/night.webp'), weather: asset('earth/clouds.webp')
};
const SITE = 'https://3h4.github.io/extrablocker/';
// The download buttons fetch this version's packages, so the pages are built again when
// it changes.
const VERSION = fs.readFileSync(path.join(DOCS, '../version/version.go'), 'utf8').match(/Version = "([^"]+)"/)[1];
const PACKAGES = `https://github.com/3h4/extrablocker/releases/download/v${VERSION}/ExtraBlocker-${VERSION}-`;
// Match the app picker in locale/lang/lang.go, with English and Swedish first.
const LANGS = ['en', 'sv', 'de', 'ja', 'fr', 'es', 'pt', 'zh', 'zh-Hant'];
const PAGES = { 'index.html': '', 'documentation.html': 'documentation.html' };
const ISSUES = 'https://github.com/3h4/extrablocker/issues/new?labels=translation&title=';

// The picture of the app on the front page speaks the language too, in the app's own words.
const readApp = (dir, l) => JSON.parse(fs.readFileSync(path.join(DOCS, `../${dir}/${l}.json`), 'utf8'));
const appTexts = l => Object.assign({}, ...['en', l].flatMap(c => ['locale/lang', 'app/frontend/lang'].map(dir => readApp(dir, c))));
const texts = Object.fromEntries(LANGS.map(l => [l, JSON.parse(fs.readFileSync(path.join(__dirname, l + '.json'), 'utf8'))]));
const folder = l => (l === 'en' ? '' : l + '/');
const tags = s => (String(s).match(/<\/?[a-z]+/g) || []).join(' ');

function problems() {
  const out = [];
  const en = texts.en;
  for (const l of LANGS) {
    const t = texts[l];
    for (const k of Object.keys(en)) {
      if (!(k in t)) out.push(`${l}: no text for ${k}`);
      else if (tags(t[k]) !== tags(en[k])) out.push(`${l} ${k}: markup "${tags(t[k])}", English has "${tags(en[k])}"`);
      else if (/[;；–—]/.test(t[k].replace(/&[a-z#0-9]+;/g, ''))) out.push(`${l} ${k}: a semicolon or a dash`);
      else if (!t[k] && k !== 'machine') out.push(`${l} ${k}: empty`);
    }
    for (const k of Object.keys(t)) if (!(k in en)) out.push(`${l}: ${k} is not in English`);
    if ((l === 'en' || l === 'sv') !== !t.machine) out.push(`${l}: only English and Swedish are written by hand, so only they lack "machine"`);
  }
  return out;
}

function page(l, file) {
  const t = texts[l];
  const root = l === 'en' ? '' : '../';
  const url = (lang, f) => SITE + folder(lang) + PAGES[f];
  const alternates = LANGS.map(x => `<link rel="alternate" hreflang="${x === 'zh' ? 'zh-Hans' : x}" href="${url(x, file)}">`)
    .concat(`<link rel="alternate" hreflang="x-default" href="${url('en', file)}">`, `<link rel="canonical" href="${url(l, file)}">`).join('\n');
  // The language menu works without JavaScript. With it, site.js remembers the choice.
  const menu = `<details class="langs"><summary aria-label="${t['lang.label']}"><svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c3 3 3 15 0 18M12 3c-3 3-3 15 0 18"/></svg><span>${t.name}</span></summary><ul>`
    + LANGS.map(x => `<li><a href="${root}${folder(x)}${PAGES[file] || "index.html"}" hreflang="${x}" lang="${x}" data-lang="${x}"${x === l ? ' aria-current="true"' : ''}>${texts[x].name}</a></li>`).join('')
    + '</ul></details>';
  const machine = t.machine ? ` <span class="machine">${t.machine} <a href="${ISSUES}${encodeURIComponent(`Translation (${l}): `)}">${t.report}</a></span>` : '';
  // Show the same lookup wording the desktop app uses, in the visitor's language.
  const app = appTexts(l);
  const escape = v => String(v).replace(/&/g, '&amp;').replace(/</g, '&lt;');
  const blocked = app['why.blocked'].replace('{host}', 'youtube.com').replace('{lists}', t['mock.night']);
  const when = app['time.at'].replace('{time}', '06:00');
  const change = app['status.blockingUntil'].replace('{when}', when);
  const home = file === 'index.html';
  const special = {
    canonical: url(l, file), socialImage: SITE + asset('images/social.jpg'),
    socialTitle: home ? 'Extra Blocker' : t['doc.title'],
    socialDescription: t[home ? 'og.description' : 'doc.description'],
    replay: require('./replay.json')[l], blocked: escape(blocked), change: escape(change),
    // The install lines carry the page's language, which the installer then speaks.
    code: l, lang: l === 'zh' ? 'zh-Hans' : l, root, style, script, homestyle, homescript, page: PAGES[file] || 'index.html',
    ...earth, packages: PACKAGES, home: 'index.html', docs: 'documentation.html', alternates, langmenu: menu, machine,
  };
  let html = fs.readFileSync(path.join(__dirname, file), 'utf8');
  html = html.replace(/\{\{shot:(\w+)\}\}/g, (_, name) => asset(`images/app/${l}-${name}.png`));
  html = html.replace(/\{\{size:(\w+)\}\}/g, (_, name) => {
    const png = fs.readFileSync(path.join(DOCS, `images/app/${l}-${name}.png`)); // its header has the size
    return `width="${png.readUInt32BE(16)}" height="${png.readUInt32BE(20)}"`;
  });
  html = html.replace(/\{\{film:(\w+)\}\}/g, (_, name) => require('./scenes')(name));
  html = html.replace(/\{\{@(\w+)\}\}/g, (m, k) => (k in special ? special[k] : m));
  html = html.replace(/\{\{([\w.]+)\}\}/g, (m, k) => (k in t ? t[k] : m));
  html = html.replace(/\{\{app:([\w.]+)\}\}/g, (m, k) => (typeof app[k] === 'string' ? escape(app[k]) : m));
  const left = html.match(/\{\{[^}]*\}\}/);
  if (left) throw new Error(`${l}/${file}: ${left[0]} is not filled in`);
  return html;
}

const check = process.argv.includes('--check');
const found = problems();
let stale = 0;
for (const l of LANGS) {
  for (const file of Object.keys(PAGES)) {
    const out = path.join(DOCS, folder(l), file);
    const html = page(l, file);
    if (check) {
      if (!fs.existsSync(out) || fs.readFileSync(out, 'utf8') !== html) { stale++; found.push(`${path.relative(DOCS, out)} is not as built: run node docs/i18n/build.js`); }
    } else {
      fs.mkdirSync(path.dirname(out), { recursive: true });
      fs.writeFileSync(out, html);
    }
  }
}
if (found.length) { console.error(found.join('\n')); process.exit(1); }
console.log(check ? `website: ${LANGS.length} languages, every page as built` : `website: wrote ${LANGS.length * Object.keys(PAGES).length} pages`);
