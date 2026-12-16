// Animated examples, screenshot viewer and platform tabs.
(function () {
  const root = document.documentElement;
  // Keep the link and its high resolution still for the original zoom dialog.
  const films = new IntersectionObserver(entries => {
    for (const entry of entries) {
      if (entry.isIntersecting) entry.target.classList.add('playing');
      else entry.target.classList.remove('playing');
    }
  }, {threshold: .4});
  for (const link of document.querySelectorAll('.screenshot')) {
    const holder = document.createElement('div');
    holder.className = 'film-holder';
    link.before(holder);
    holder.append(link);
    const replay = document.createElement('button');
    replay.type = 'button';
    replay.className = 'film-action';
    replay.textContent = '↻';
    replay.title = link.dataset.replay;
    replay.setAttribute('aria-label', replay.title);
    replay.onclick = () => {
      link.classList.remove('playing');
      void link.offsetWidth;
      link.classList.add('playing');
    };
    holder.append(replay);
    films.observe(link);
  }
  const viewer = document.getElementById('viewer');
  if (viewer.showModal) {
    const frame = viewer.querySelector('.viewer-image');
    const image = frame.querySelector('img');
    const zoom = document.getElementById('zoom');
    const zoomIn = zoom.textContent;
    function setZoom(enlarged, x = .5, y = .5) {
      frame.classList.toggle('zoomed', enlarged);
      zoom.textContent = enlarged ? zoom.dataset.fit : zoomIn;
      frame.scrollLeft = frame.scrollWidth * x - frame.clientWidth / 2;
      frame.scrollTop = frame.scrollHeight * y - frame.clientHeight / 2;
    }
    for (const link of document.querySelectorAll('.screenshot')) {
      link.setAttribute('aria-haspopup', 'dialog');
      link.addEventListener('click', event => {
        if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        image.src = link.href;
        image.alt = link.querySelector('img').alt;
        viewer.showModal();
        setZoom(false);
      });
    }
    zoom.addEventListener('click', () => setZoom(!frame.classList.contains('zoomed')));
    image.addEventListener('click', event => {
      const rect = image.getBoundingClientRect();
      setZoom(!frame.classList.contains('zoomed'),
        (event.clientX - rect.left) / rect.width, (event.clientY - rect.top) / rect.height);
    });
    document.getElementById('dismiss').addEventListener('click', () => viewer.close());
    viewer.addEventListener('click', event => {
      if (event.target === viewer || event.target === frame) viewer.close();
    });
  }

  const tabs = Array.from(document.querySelectorAll('[role="tab"]'));

  // The distributions are tabs inside the Linux tab, so each row is a group of its own.
  const groupOf = tab => tabs.filter(t => t.parentElement === tab.parentElement);

  function select(tab, focus) {
    for (const t of groupOf(tab)) {
      const on = t === tab;
      t.setAttribute('aria-selected', String(on));
      t.tabIndex = on ? 0 : -1;
      document.getElementById(t.getAttribute('aria-controls')).classList.toggle('on', on);
    }
    if (focus) tab.focus();
  }

  tabs.forEach(function (tab) {
    const group = groupOf(tab), i = group.indexOf(tab);
    tab.addEventListener('click', function () { select(tab, false); });
    tab.addEventListener('keydown', function (e) {
      const step = e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0;
      if (!step && e.key !== 'Home' && e.key !== 'End') return;
      e.preventDefault();
      const index = e.key === 'Home' ? 0 : e.key === 'End' ? group.length - 1 : (i + step + group.length) % group.length;
      select(group[index], true);
    });
  });

  const ua = navigator.userAgent;
  // An iPad says it is a Mac, but no Mac has a touch screen.
  const mobile = /Android|iPhone|iPad|iPod/.test(ua) || (/Macintosh/.test(ua) && navigator.maxTouchPoints > 1);
  const system = mobile ? 'mobile' : /Windows/.test(ua) ? 'windows' : /Linux|X11|CrOS/.test(ua) ? 'linux' : 'mac';
  const own = tabs.find(function (t) { return t.getAttribute('aria-controls') === system; });
  // A direct link to a platform should always reveal its command.
  function followPlatform() {
    const linked = tabs.find(t => '#' + t.getAttribute('aria-controls') === location.hash);
    if (!linked) return false;
    const outer = linked.closest('[role="tabpanel"]');
    if (outer) select(document.getElementById(outer.getAttribute('aria-labelledby')), false);
    select(linked, false);
    document.getElementById('install').scrollIntoView();
    return true;
  }
  if (/Fedora/.test(ua)) select(document.getElementById('tab-fedora'), false);
  if (!followPlatform() && own) select(own, false);
  window.addEventListener('hashchange', followPlatform);

})();

// Anchor sunrise, noon and sunset to the content, including after reflow.
const bg = document.querySelector('.space')
const motion = matchMedia('(prefers-reduced-motion: reduce)')
const stats = document.querySelector('.stats')
const night = document.getElementById('a-night')
const eveningStep = night.querySelectorAll('.step')[1]
const chapter = document.getElementById('Catch')
const clamp = x => Math.max(0, Math.min(x, 1))
function smooth(x) {
  const t = clamp(x)
  return t * t * (3 - 2 * t)
}

let drawEarth
let queued = false
function render() {
  queued = false
  if (bg.classList.contains("restoring") && document.readyState !== "complete") return
  const height = document.documentElement.clientHeight
  const end = Math.max(1, document.documentElement.scrollHeight - height)
  document.documentElement.style.setProperty('--progress', clamp(scrollY / end))
  // On phones, let the rays clear the horizon before the heading crosses it.
  const dawn = chapter.getBoundingClientRect().top - height * (innerWidth <= 680 ? 1.17 : .93)
  // Keep the morning pace. Spread the last stretch of the arc over
  // more scroll distance, slowing gently as the sun meets the horizon.
  const nightTop = night.getBoundingClientRect().top
  const span = Math.max(1, nightTop - height * .48 - dawn)
  const linear = -dawn / span
  const sunset = nightTop - height * .08
  const late = clamp((linear - .68) / (.32 + .4 * height / span))
  const travel = linear - .4 * height / span * late ** 2
  const descent = travel * 2 - 1
  const phase = 1 - Math.abs(descent)
  // Let the amber afterglow fade into blue through the first example.
  const before = clamp(scrollY / Math.max(1, scrollY + dawn))
  const evening = eveningStep.getBoundingClientRect().top - .5 * height
  const twilightSpan = Math.max(height, evening - sunset)
  const duskProgress = clamp(-sunset / twilightSpan)
  const dusk = smooth(duskProgress)
  const twilight = before * (1 - dusk)
  const light = .21 * twilight + .79 * smooth(phase / .84)
  const bounds = stats.getBoundingClientRect()
  const morning = (height * .85 - bounds.top) / (height + bounds.height)
  const theme = smooth(morning) * (1 - smooth((descent - .45) / .45))
  document.body.style.setProperty('--morning', theme)
  document.body.classList.toggle('day-mode', theme >= .52)
  bg.style.setProperty('--first-light', smooth((travel + .07) / .16) * (1 - smooth(descent)))
  drawEarth?.(scrollY + dawn, scrollY + sunset, motion.matches)
  const gold = [242 + 13*light, 197 + 33*light, 130 + 41*light]
  document.body.style.setProperty('--sunlight', 'rgb(' + gold.join(' ') + ')')
}

function schedule() {
  if (!queued) {
    queued = true
    requestAnimationFrame(render)
  }
}
addEventListener('scroll', schedule, {passive: true})
addEventListener('resize', schedule)
new ResizeObserver(schedule).observe(document.body)
motion.addEventListener('change', schedule)
// Keep the still image until scroll restoration and the first WebGL frame are ready.
async function startEarth() {
  const renderer = await createEarth(bg)
  if (document.readyState !== 'complete') {
    await new Promise(resolve => addEventListener('load', resolve, {once: true}))
  }
  drawEarth = renderer
  requestAnimationFrame(schedule)
}
startEarth().catch(error => console.warn('Using static Earth image', error))
addEventListener('load', schedule)
render()

// Follow the normal scroll timeline. A second press skips to the destination.
const journeyLinks = 'a[href="#install"], a[href="#a-night"]'
let destination = ''
let journey = 0
function stopJourney() {
  cancelAnimationFrame(journey)
  journey = 0
}
function scrollToSection(event) {
  if (event.ctrlKey || event.metaKey || event.altKey || event.shiftKey) return
  event.preventDefault()
  const hash = event.currentTarget.hash
  const target = document.querySelector(hash)
  const heading = target.querySelector('.eyebrow, h2')
  const offset = document.querySelector('.top').getBoundingClientRect().height + 24
  const start = scrollY
  const maxScroll = document.documentElement.scrollHeight - document.documentElement.clientHeight
  const distance = Math.min(maxScroll - start, heading.getBoundingClientRect().top - offset)
  const duration = motion.matches || (journey && destination === hash) ? 0 : Math.min(2100, 320 + Math.abs(distance) * .22)
  stopJourney()
  destination = hash
  const started = performance.now()
  function advance(now) {
    const t = duration ? clamp((now - started) / duration) : 1
    scrollTo(0, start + distance * smooth(t))
    if (t < 1) {
      journey = requestAnimationFrame(advance)
      return
    }
    journey = 0
    if (location.hash !== hash) history.pushState(null, '', hash)
    target.focus({preventScroll: true})
  }
  advance(started)
}
for (const link of document.querySelectorAll(journeyLinks)) {
  link.addEventListener('click', scrollToSection)
}
for (const type of ['wheel', 'touchstart', 'pointerdown', 'keydown', 'popstate', 'resize']) {
  addEventListener(type, event => {
    if (event.target.closest?.(journeyLinks) && type !== 'wheel') {
      if (type !== 'keydown' || event.key === 'Enter') return
    }
    stopJourney()
  }, {passive: true})
}
motion.addEventListener('change', stopJourney)
