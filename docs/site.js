// The language menu and command copy buttons are shared by both pages.
(function () {
  // The language a visitor chooses is remembered. The English pages, where links and
  // search engines lead by default, then send them on to it. A link straight to
  // another language is a choice too, so those pages stay.
  const root = document.documentElement;
  let chosen = '';
  try { chosen = localStorage.getItem('lang') || ''; } catch (e) { /* storage may be off */ }
  const languages = Array.from(document.querySelectorAll('[data-lang]'));
  if (chosen !== 'en' && root.lang === 'en' && languages.some(a => a.dataset.lang === chosen)) {
    location.replace(root.dataset.root + chosen + '/' + root.dataset.page + location.hash);
    return;
  }
  const menu = document.querySelector('.langs');
  document.addEventListener('keydown', e => {
    if (e.key === 'Escape' && menu?.open) {
      menu.open = false;
      menu.querySelector('summary').focus();
    }
  });
  document.addEventListener('click', e => {
    if (menu?.open && !menu.contains(e.target)) menu.open = false;
  });
  for (const link of languages) {
    const updateAnchor = () => { link.hash = location.hash; };
    updateAnchor();
    window.addEventListener('hashchange', updateAnchor);
    link.addEventListener('click', function () {
      try { localStorage.setItem('lang', link.dataset.lang); } catch (e) { /* storage may be off */ }
    });
  }

  for (const button of document.querySelectorAll('.copy')) {
    const label = button.textContent;
    let timer;
    button.addEventListener('click', function () {
      const code = button.parentElement.querySelector('code');
      const done = function (text) {
        button.textContent = text;
        clearTimeout(timer);
        timer = setTimeout(function () { button.textContent = label; }, 1600);
      };
      const mark = function () {
        const range = document.createRange();
        range.selectNodeContents(code);
        const selection = window.getSelection();
        selection.removeAllRanges();
        selection.addRange(range);
        done(button.dataset.selected);
      };
      if (navigator.clipboard && window.isSecureContext) {
        navigator.clipboard.writeText(code.textContent).then(function () { done(button.dataset.copied); }, mark);
      } else {
        mark();
      }
    });
  }
})();
