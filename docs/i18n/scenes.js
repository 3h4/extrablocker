// The still beneath each illustration is the full app view used by the zoom dialog.
const days = [1,2,3,4,5,6,0].map((n,i) =>
  `<span style="--column:${i}"><small>{{app:day.${n}}}</small><i></i></span>`).join('');
const pages = {
  schedule: `<strong>{{mock.night}}</strong>
    <div class="film-tabs"><span>{{app:page.sites}}</span><span>{{app:page.apps}}</span><b>{{app:page.schedule}}</b></div>
    <div class="film-week" dir="ltr">
      <div><small>20</small><small>22</small><small>00</small><small>02</small><small>04</small><small>06</small><small>08</small></div>
      ${days}
      <svg viewBox="0 0 24 24"><path d="M3 2L22 14L13 15L9 23Z" fill="white" stroke="#142639" stroke-width="1.5"/></svg>
    </div>
    <div class="film-hours" dir="ltr">22:00 → 06:00</div>`,
  padlock: `<strong>Evening scroll</strong>
    <div class="film-tabs"><b>{{app:page.sites}}</b><span>{{app:page.apps}}</span><span>{{app:page.schedule}}</span></div>
    <div class="film-field"><bdi class="film-type">reddit.com</bdi><b>{{app:btn.block}}</b></div>
    <div class="film-row">youtube.com</div><div class="film-row">tiktok.com</div>
    <div class="film-row film-add">reddit.com</div>`,
  evening: `<strong>{{app:page.overview}}</strong>
    <div class="film-field"><bdi class="film-type">youtube.com</bdi><small dir="ltr">⌘ F</small></div>
    <div class="film-result">{{@blocked}}<br><b>{{@change}}</b></div>
    <div class="film-row">{{mock.night}}<b>{{mock.blocking}}</b></div>
    <div class="film-row">Workday<b>{{mock.open}}</b></div>`,
  protection: `<strong>{{app:page.dns}}</strong>
    <div class="film-check"><i>✓</i>{{app:dns.system}}</div>
    <div class="film-hint">{{app:sites.dnsIntro}}</div>
    <div class="film-row">dns.google<i>✓</i></div>
    <div class="film-row">cloudflare-dns.com<i>✓</i></div>
    <div class="film-row">quad9.net<i>✓</i></div>`
};
module.exports = name => `
  <div class="film film-${name}" aria-hidden="true">
    <div class="film-bar"><i></i><i></i><i></i><b>Extra Blocker</b></div>
    <div class="film-side">
      <span>{{app:page.overview}}</span>
      <span>{{app:page.dns}}</span>
      <small>{{app:side.lists}}</small>
      <span>Evening scroll</span><span>Workday</span><span>{{mock.night}}</span>
    </div>
    <div class="film-body">
      <svg class="film-lock" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
        <path d="M7 11V8a5 5 0 0 1 10 0v3"/><rect x="5" y="11" width="14" height="10" rx="2"/>
      </svg>
      ${pages[name]}
    </div>
  </div>`;
