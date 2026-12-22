'use strict';
const $ = s => document.querySelector(s), $$ = s => [...document.querySelectorAll(s)];
const body = document.body;
const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text) e.textContent = text; return e; };

const ICON = {
  keyboard:'<rect x="2.5" y="6" width="19" height="12" rx="2"/><path d="M6 10h.01M10 10h.01M14 10h.01M18 10h.01M8 14h8"/>',
  keys:'<rect x="3" y="3" width="7.5" height="7.5" rx="1.5"/><rect x="13.5" y="3" width="7.5" height="7.5" rx="1.5"/><rect x="3" y="13.5" width="7.5" height="7.5" rx="1.5"/><rect x="13.5" y="13.5" width="7.5" height="7.5" rx="1.5"/>',
  pad:'<rect x="4" y="3.5" width="16" height="17" rx="3.5"/><path d="M4 15.5h16M12 15.5v5"/>',
  apps:'<rect x="3" y="4.5" width="18" height="15" rx="3"/><path d="M3 9h18M6.5 6.8h.01M9.5 6.8h.01"/>',
  chevron:'<path d="m7 10 5 5 5-5"/>',
  close:'<path d="m6 6 12 12M18 6 6 18"/>',
  play:'<path d="M7 4.5v15l12-7.5z"/>', pause:'<path d="M8 5v14M16 5v14"/>',
  media:'<circle cx="12" cy="12" r="9"/><path d="m10 8.5 5.5 3.5-5.5 3.5z"/>',
  more:'<circle cx="5" cy="12" r="1.2"/><circle cx="12" cy="12" r="1.2"/><circle cx="19" cy="12" r="1.2"/>',
  aim:'<circle cx="12" cy="12" r="6"/><path d="M12 2.5v5M12 16.5v5M2.5 12h5M16.5 12h5"/>',
  copy:'<rect x="8.5" y="8.5" width="12" height="12" rx="2.5"/><path d="M15.5 5.5A2.5 2.5 0 0 0 13 3H6a2.5 2.5 0 0 0-2.5 2.5v7A2.5 2.5 0 0 0 6 15"/>',
  paste:'<rect x="5" y="4.5" width="14" height="16.5" rx="2.5"/><rect x="9" y="2.5" width="6" height="4" rx="1.2"/><path d="M9 11.5h6M9 15.5h4"/>',
  gear:'<path d="M4 7h9M19 7h1M4 17h1M11 17h9"/><circle cx="16" cy="7" r="2.5"/><circle cx="8" cy="17" r="2.5"/>',
  left:'<path d="M19 12H5M11 6l-6 6 6 6"/>', right:'<path d="M5 12h14M13 6l6 6-6 6"/>',
  up:'<path d="M12 19V5M6 11l6-6 6 6"/>', down:'<path d="M12 5v14M6 13l6 6 6-6"/>',
  backspace:'<path d="M9 5h11a1.5 1.5 0 0 1 1.5 1.5v11A1.5 1.5 0 0 1 20 19H9l-6.5-7zM12 9.5l5 5M17 9.5l-5 5"/>',
  previous:'<path d="M19 6l-9 6 9 6zM6 6v12"/>', next:'<path d="m5 6 9 6-9 6zM18 6v12"/>',
  mute:'<path d="M4 9.5v5h3.5L12 18.5v-13L7.5 9.5zM16 9.5l5 5M21 9.5l-5 5"/>',
  volumedown:'<path d="M4 9.5v5h3.5L12 18.5v-13L7.5 9.5zM16 12h5"/>',
  volumeup:'<path d="M4 9.5v5h3.5L12 18.5v-13L7.5 9.5zM16 12h5M18.5 9.5v5"/>',
};
const icon = n => `<svg class="i" viewBox="0 0 24 24" aria-hidden="true">${ICON[n]}</svg>`;

// ---- Saved settings ----
const store = {
  get(k, d) { try { const v = localStorage.getItem('pp.' + k); return v === null ? d : JSON.parse(v); } catch { return d; } },
  set(k, v) { try { localStorage.setItem('pp.' + k, JSON.stringify(v)); } catch {} },
  del(k) { try { localStorage.removeItem('pp.' + k); } catch {} },
};
const cfg = Object.assign({ speed: 1, aim: 1, steady: 1, scroll: 1, natural: true, strip: 'right', tap: true, buzz: true, ticks: true }, store.get('cfg', {}));
if ('stripLeft' in cfg) { if (cfg.stripLeft) cfg.strip = 'left'; delete cfg.stripLeft; } // saved before there was a middle
const buzz = (ms = 8) => { if (cfg.buzz && navigator.vibrate) navigator.vibrate(ms); };

// The key stays in the address so "Add to Home Screen" keeps the phone paired.
const cameToPoint = location.hash.startsWith('#point'); // read before saveKey tidies the address
// The PC being controlled: '' is the paired one. The secure page has its own
// storage, so the choice travels there in the address.
let target = cameToPoint ? location.hash.slice(7) : store.get('pc', ''), pcs = store.get('pcs', { me: '', list: [] }), mainPrefs = null;
if (cameToPoint) store.set('pc', target);
let key = new URLSearchParams(location.search).get('k') || store.get('key', '');
const saveKey = k => { key = k; store.set('key', k); history.replaceState(null, '', '/?k=' + k); };
if (key) saveKey(key);

// ---- Connection ----
let ws = null, live = false, tries = 0, retryTimer = 0, lastPong = 0, downSince = Date.now(), warnedDown = false;
// The certificate was accepted for this address only, so a secure page stays on it.
const SECURE = location.protocol === 'https:';
const hosts = () => [location.host, SECURE ? '' : store.get('alt', '')].filter((h, i, a) => h && a.indexOf(h) === i);

// Stands in for a WebSocket using ordinary requests. iPhones refuse secure
// sockets to a PC whose certificate was only accepted on the warning page.
class RequestSocket {
  constructor() { this.readyState = 0; this.queue = []; this.id = ''; setTimeout(() => { if (this.readyState) return; this.readyState = 1; this.onopen && this.onopen(); }); }
  send(text) { this.queue.push(text); this.pump(); }
  close(code = 1000, reason = '') { if (this.readyState === 3) return; this.readyState = 3; this.onclose && this.onclose({ code, reason }); }
  async pump() {
    if (this.busy || this.readyState !== 1 || !this.queue.length) return;
    this.busy = true; // one batch at a time, so commands can't overtake each other
    const stop = new AbortController(), timer = setTimeout(() => stop.abort(), 5000);
    try {
      const r = await fetch('/api/link', { method: 'POST', headers: this.id ? { 'X-Link': this.id } : {}, body: '[' + this.queue.splice(0).join(',') + ']', signal: stop.signal });
      if (r.status === 502) return this.close(4002, (await r.text()).trim());
      if (!r.ok) return this.close(r.status === 401 ? 4001 : 1006);
      this.id = r.headers.get('X-Link');
      for (const m of await r.json()) if (this.readyState === 1 && this.onmessage) this.onmessage({ data: JSON.stringify(m) });
    } catch { return this.close(1006); } finally { clearTimeout(timer); this.busy = false; }
    this.pump();
  }
}
let serverPrefs = null;
let byRequest = SECURE && store.get('byRequest', false), pcWidth = 1920;

function send(...msg) { if (live && ws.readyState === 1) { ws.send(JSON.stringify(msg)); return true; } return false; }

function setLive(on, text) {
  if (live && !on) { downSince = Date.now(); warnedDown = false; }
  live = on;
  body.classList.toggle('on', on);
  $('#status').textContent = text;
}

function connect() {
  clearTimeout(retryTimer);
  if (!key) return askPair();
  if (ws) { ws.onclose = ws.onmessage = ws.onopen = null; ws.close(); }
  live = false; for (const w in waiting) answer(w, false, 'Lost the connection to the PC.');
  const list = hosts(), sock = ws = byRequest ? new RequestSocket() : new WebSocket(`${SECURE ? 'wss' : 'ws'}://${list[tries % list.length]}/ws`);
  let met = false;
  const giveUp = setTimeout(() => sock.close(), target ? 4800 : 3500); // the PC needs time to reach the other one
  sock.onopen = () => sock.send(JSON.stringify({ k: key, pc: target }));
  sock.onmessage = e => {
    const m = JSON.parse(e.data);
    if (Array.isArray(m)) { if (!m[1]) return; lastPong = performance.now(); $('#status').textContent = Math.max(1, Math.round(lastPong - pingAt)) + ' ms'; return; }
    if (m.type === 'pcs') gotPCs(m);
    else if (m.type === 'hello') {
      clearTimeout(giveUp); tries = 0; lastPong = performance.now(); met = true;
      pcWidth = m.width || 1920; if (SECURE) store.set('byRequest', byRequest);
      if (m.shortcuts) showQuick(m.shortcuts);
      serverPrefs = target ? mainPrefs : m.prefs; // the page looks the same whichever PC it controls
      $('#pcname').textContent = m.name; document.title = m.name; if (!target) store.set('alt', m.alt);
      pcTrouble = '';
      setLive(true, 'Connected'); syncPrefs(serverPrefs); hideToast('down'); ping(); refreshPage(); showPCs();
    } else if (m.type === 'note') { if (!['slot', 'favs', 'output'].some(w => answer(w, false, m.text))) toast(m.text); }
    else if (m.type === 'prefs') answer('prefs', m.ok, m.text)
    else if (m.type === 'found') showFound(m.list);
    else if (m.type === 'pcerr') answer('pc', false, m.text)
    else if (m.type === 'clip') gotClip(m.text);
    else if (m.type === 'windows') showWindows(m.list);
    else if (m.type === 'apps') { apps = m.list; gotApps = true; showLibrary(); showPick(); }
    else if (m.type === 'audio') gotOutputs(m);
    else if (m.type === 'shortcuts') { showQuick(m.list); answer('slot', true); }
    else if (m.type === 'favs') { favs = m.list; showFavs(); answer('favs', true); }
    else if (m.type === 'icons') { Object.assign(icons, m.icons); paintIcons(); }
    else if (m.type === 'media') showMedia(m);
  };
  sock.onclose = e => {
    clearTimeout(giveUp);
    if (sock !== ws) return;
    for (const w in waiting) answer(w, false, 'Lost the connection to the PC.');
    if (e.code === 4001) { setLive(false, 'Not paired'); store.del('key'); key = ''; history.replaceState(null, '', '/?'); return askPair(); }
    if (e.code === 4002) { cantReach(e.reason); retryTimer = setTimeout(connect, 2500); return; }
    if (SECURE && !met) byRequest = !byRequest; // try the other way next
    setLive(false, 'Reconnecting…');
    if (!warnedDown && Date.now() - downSince > 7000) {
      warnedDown = true;
      toast("Can't reach the PC. Check that it's awake, PhonePad is running and both are on the same Wi-Fi.", { id: 'down', stay: true });
    }
    retryTimer = setTimeout(connect, Math.min(1000, 200 * 2 ** tries++));
  };
}
let pingAt = 0;
function ping() { pingAt = performance.now(); send('p', 1); }
setInterval(() => {
  if (!live) return;
  if (performance.now() - lastPong > 5500) { setLive(false, 'Reconnecting…'); connect(); } else ping();
}, 2000);
// Without a socket the PC can only answer the next request, so ask again soon.
const nudge = () => { if (byRequest) for (const ms of [150, 450, 1000]) setTimeout(() => send('p', 0), ms); };
// Coming back to the page should feel instant, not wait for a timer.
const wake = () => { if (document.visibilityState === 'visible' && key && (!live || performance.now() - lastPong > 3000)) { tries = 0; downSince = Date.now(); warnedDown = false; connect(); } };
addEventListener('visibilitychange', wake); addEventListener('online', wake); addEventListener('pageshow', e => { if (e.persisted) wake(); });

function askPair() { $('#pair').hidden = false; }
$('#pair form').onsubmit = async e => {
  e.preventDefault();
  const out = $('#pair [role=alert]'), pin = $('#pair input').value.trim();
  out.textContent = '';
  if (!/^\d{6}$/.test(pin)) { out.textContent = 'Enter all six digits.'; return; }
  try {
    const r = await fetch('/api/pair', { method: 'POST', body: new URLSearchParams({ pin }) });
    const t = await r.text();
    if (!r.ok) { out.textContent = t; return; }
    saveKey(t); $('#pair').hidden = true; $('#pair input').value = ''; $('#pair input').blur(); connect();
  } catch { out.textContent = "Can't reach the PC. Check that PhonePad is running."; }
};

// ---- Messages ----
let toastTimer = 0, toastId = '';
function toast(text, { action, run, stay, id = '', kind = '' } = {}) {
  const t = $('#toast'), b = t.querySelector('button');
  t.querySelector('span').textContent = text; toastId = id;
  b.hidden = !action; b.textContent = action || ''; b.onclick = () => { hideToast(); run && run(); };
  t.dataset.kind = kind; ($$('dialog[open]').pop() || body).append(t); // a pop-up would cover it
  t.hidden = false; clearTimeout(toastTimer);
  if (!stay) toastTimer = setTimeout(hideToast, action ? 7500 : 3500);
}
function hideToast(id) { if (typeof id !== 'string' || id === toastId) $('#toast').hidden = true; }
let sayTimer = 0;
function say(text) { const s = $('#said'); s.textContent = text; s.classList.add('show'); clearTimeout(sayTimer); sayTimer = setTimeout(() => s.classList.remove('show'), 900); }

// ---- Pop-ups: a bar that stays at the top, with a way out and what happened to a change ----
for (const d of $$('dialog')) {
  const bar = el('div', 'bar'), said = el('span', 'state'), x = el('button', 'exit'), why = el('p', 'why');
  said.setAttribute('role', 'status'); why.hidden = true;
  x.innerHTML = icon('close'); x.setAttribute('aria-label', 'Close'); x.onclick = () => { buzz(); d.close(); };
  bar.append(d.querySelector('h1'), said, x, why); d.prepend(bar);
  d.addEventListener('close', () => { if (d.open) return; mark(d); ($$('dialog[open]').pop() || body).append($('#toast')); }); // it can come late, after the next opening
}
const markTimers = new Map();
// kind is busy, ok or bad; with none, the sign goes away.
function mark(d, kind = '', text = '', why = '') {
  const s = d.querySelector('.state'), w = d.querySelector('.why');
  s.dataset.kind = kind; s.textContent = text; w.textContent = why; w.hidden = !why;
  clearTimeout(markTimers.get(d)); if (kind === 'ok') markTimers.set(d, setTimeout(() => mark(d), 5000));
}
// A change waits here for the PC's answer, so "saved" is only said when it is true.
const waiting = {};
function waitFor(what, done, ms = 6000) {
  if (waiting[what]) clearTimeout(waiting[what].timer);
  waiting[what] = { done, timer: setTimeout(() => answer(what, false, 'No answer from the PC. Try again.'), ms) };
  nudge();
}
function answer(what, ok, why = '') {
  const w = waiting[what]; if (!w) return false;
  clearTimeout(w.timer); delete waiting[what]; w.done(ok, why); return true;
}
const OFFLINE = 'Not connected to the PC.';

// ---- Modifiers: tap for the next key, tap twice to lock ----
const mods = {}; // name -> 'armed' | 'locked'
function cycleMod(m) {
  mods[m] = !mods[m] ? 'armed' : mods[m] === 'armed' ? 'locked' : undefined;
  if (!mods[m]) delete mods[m];
  showMods();
}
function showMods() {
  for (const b of $$('.key.mod')) {
    const s = mods[b.dataset.mod];
    b.classList.toggle('armed', s === 'armed'); b.classList.toggle('locked', s === 'locked');
    b.setAttribute('aria-pressed', !!s);
  }
}
const heldMods = () => Object.keys(mods);
function useMods() {
  const m = heldMods();
  for (const k of m) if (mods[k] === 'armed') delete mods[k];
  if (m.length) showMods();
  return m;
}
function press(combo) {
  const parts = combo.split('+'), k = parts.pop();
  send('k', k, [...new Set([...useMods(), ...parts])]);
}

// ---- The field of light under the trackpad ----
const light = (() => {
  const cv = $('#field canvas'), ctx = cv.getContext('2d'), GAP = 27, calm = matchMedia('(prefers-reduced-motion:reduce)').matches;
  let w = 0, h = 0, raf = 0, last = 0, spots = [], waves = [], fingers = [];
  const box = () => cv.getBoundingClientRect();
  function size() {
    const b = box(), d = Math.min(devicePixelRatio || 1, 2.5);
    if (!b.width) return;
    w = b.width; h = b.height; cv.width = w * d; cv.height = h * d; ctx.setTransform(d, 0, 0, d, 0, 0); draw();
  }
  function draw() {
    ctx.clearRect(0, 0, w, h);
    const ox = (w % GAP) / 2 || GAP / 2, oy = (h % GAP) / 2 || GAP / 2;
    for (const f of fingers) {
      const g = ctx.createRadialGradient(f.x, f.y, 0, f.x, f.y, 120);
      g.addColorStop(0, 'rgb(123 156 255 / .34)'); g.addColorStop(1, 'rgb(123 156 255 / 0)');
      ctx.fillStyle = g; ctx.fillRect(f.x - 120, f.y - 120, 240, 240);
    }
    for (let y = oy; y < h; y += GAP) for (let x = ox; x < w; x += GAP) {
      let e = 0;
      for (const s of spots) { const q = ((x - s.x) ** 2 + (y - s.y) ** 2) / 5200; if (q < 4) e = Math.max(e, s.e * Math.exp(-q)); }
      for (const v of waves) { const q = (Math.hypot(x - v.x, y - v.y) - v.r) / 22; if (q > -3 && q < 3) e = Math.max(e, v.e * Math.exp(-q * q)); }
      ctx.fillStyle = e > .04 ? `rgb(${123 + 32 * e | 0} ${156 + 76 * e | 0} 255 / ${.2 + .8 * e})` : 'rgb(148 165 192 / .34)';
      ctx.beginPath(); ctx.arc(x, y, 1.15 + 2.5 * e, 0, 7); ctx.fill();
    }
  }
  function tick(t) {
    const dt = Math.min(t - last, 50); last = t;
    for (const s of spots) s.e *= Math.exp(-dt / 190);
    for (const v of waves) { v.r += dt * .55; v.e *= Math.exp(-dt / 260); }
    for (const f of fingers) spots.push({ x: f.x, y: f.y, e: 1 });
    spots = spots.filter(s => s.e > .05).slice(-40); waves = waves.filter(v => v.e > .04);
    draw();
    raf = spots.length || waves.length || fingers.length ? requestAnimationFrame(tick) : 0;
  }
  const run = () => { if (!raf) { last = performance.now(); raf = requestAnimationFrame(tick); } };
  new ResizeObserver(size).observe(cv);
  return {
    touch(ts) { const b = box(); fingers = [...ts].map(t => ({ x: t.clientX - b.left, y: t.clientY - b.top })); run(); },
    wave() { if (!calm) for (const s of spots.slice(-1)) waves.push({ x: s.x, y: s.y, r: 6, e: 1 }); run(); },
  };
})();

// ---- Trackpad ----
const pad = $('#pad');
let hinted = store.get('hinted', false);
$('#hint').hidden = hinted;
let g = null, tapTimer = 0, tapHeld = false, momentum = 0;
const now = () => performance.now();
const sgn = v => v < 0 ? -1 : 1;

function carry() { // keeps the fractions that whole-pixel messages would lose
  let x = 0, y = 0;
  return (dx, dy) => { x += dx; y += dy; const ix = Math.trunc(x), iy = Math.trunc(y); x -= ix; y -= iy; return [ix, iy]; };
}
const moveCarry = carry(), wheelCarry = carry();

function movePointer(dx, dy, dt) {
  const v = Math.hypot(dx, dy) / Math.max(dt, 1), gain = cfg.speed * (0.85 + 1.7 * Math.min(v, 1.7));
  const [x, y] = moveCarry(dx * gain, dy * gain);
  if (x || y) send('m', x, y);
}
function scrollBy(dx, dy) {
  const f = 2.4 * cfg.scroll * (cfg.natural ? 1 : -1);
  const [x, y] = wheelCarry(-dx * f, dy * f);
  if (x || y) send('s', x, y);
  scrollTick(Math.abs(dx) > Math.abs(dy) ? dx : dy);
}
// A tick for every bit scrolled. iPhones have no vibration for web pages; they
// only tick when a finger drags across a switch. So an invisible switch covers
// the strip, and hopping it to the other side of the finger makes one tick on
// the finger's next move. Clicking it from here does nothing since iOS 26.5.
const TICK_PX = 24, TICK_MS = 45, SWITCH_READY = 260; // iOS starts following the finger after 200 ms
const flick = !navigator.vibrate && 'switch' in HTMLInputElement.prototype ? el('input') : null;
let ticked = 0, tickTime = 0, flickAt = 0, flickOn = false, flickAway = false;
const hopFlick = () => { flickAway = true; flick.style.transform = `translateX(${flickOn ? -9999 : 9999}px)`; };
function scrollTick(px) {
  if (!cfg.ticks) return;
  ticked += px;
  const t = now();
  if (Math.abs(ticked) < TICK_PX || t - tickTime < TICK_MS) return;
  if (flick) { if (!flickAt || t < flickAt) return; flickOn = !flickOn; hopFlick(); }
  else if (navigator.vibrate) navigator.vibrate(8);
  ticked %= TICK_PX; tickTime = t;
}
function glide(vx, vy) {
  let last = now();
  const step = () => {
    const t = now(), dt = Math.min(t - last, 40); last = t;
    scrollBy(vx * dt, vy * dt);
    const k = Math.exp(-dt / 325); vx *= k; vy *= k;
    momentum = Math.hypot(vx, vy) > 0.03 ? requestAnimationFrame(step) : 0;
  };
  momentum = requestAnimationFrame(step);
}
const stopGlide = () => { cancelAnimationFrame(momentum); momentum = 0; };

const press1 = (b = 'left') => { send('d', b, useMods()); buzz(); };
const release = (b = 'left') => send('u', b);
const clickOnce = b => { press1(b); release(b); };
const letGoTap = () => { clearTimeout(tapTimer); if (tapHeld) { tapHeld = false; release(); } };

function measure(ts) {
  let x = 0, y = 0;
  for (const t of ts) { x += t.clientX; y += t.clientY; }
  x /= ts.length; y /= ts.length;
  return { x, y, d: ts.length > 1 ? Math.hypot(ts[0].clientX - ts[1].clientX, ts[0].clientY - ts[1].clientY) : 0, t: now() };
}

pad.addEventListener('touchstart', e => {
  e.preventDefault(); stopGlide();
  const ts = e.targetTouches;
  light.touch(ts);
  if (!hinted) { hinted = true; store.set('hinted', true); $('#hint').classList.add('gone'); }
  if (!g) {
    g = { t0: now(), max: 0, mode: '', vx: 0, vy: 0 };
    // The button from the last tap is still down: sliding now drags.
    if (tapHeld) { clearTimeout(tapTimer); g.grab = true; }
  }
  g.max = Math.max(g.max, ts.length);
  if (g.mode === 'drag') { g.last = measure([ts[0]]); return; }
  if (g.grab && ts.length > 1) { g.grab = false; letGoTap(); }
  if (g.mode === 'move' || g.mode === '') { g.mode = ''; g.base = g.last = measure(ts); }
}, { passive: false });

pad.addEventListener('touchmove', e => {
  e.preventDefault();
  light.touch(e.targetTouches);
  if (!g) return;
  const ts = e.targetTouches, n = ts.length;
  const c = measure(g.mode === 'drag' ? [ts[0]] : ts), dt = c.t - g.last.t;
  const dx = c.x - g.last.x, dy = c.y - g.last.y;

  if (g.mode === '') {
    if (n < g.max) return;
    const tx = c.x - g.base.x, ty = c.y - g.base.y, far = Math.hypot(tx, ty);
    if (n === 1) {
      if (far < 6 && !(c.t - g.t0 > 180 && far > 1.5)) return;
      if (g.grab) { g.mode = 'drag'; say('Dragging'); buzz(15); } else g.mode = 'move';
    } else if (n === 2) {
      const spread = Math.abs(c.d - g.base.d);
      if (spread > 22 && spread > far * 1.4) { g.mode = 'zoom'; g.zoomAt = c.d; say('Zoom'); }
      else if (far > 7) g.mode = 'scroll';
      else return;
    } else {
      if (far < 34) return;
      g.mode = 'swipe'; const side = Math.abs(tx) > Math.abs(ty); buzz(12);
      if (n > 3) { if (side) { press(tx < 0 ? 'ctrl+win+right' : 'ctrl+win+left'); say(tx < 0 ? 'Next desktop' : 'Previous desktop'); } }
      else if (side) { g.mode = 'switch'; g.at = c.x; send('kd', 'alt'); send('k', 'tab', tx < 0 ? ['shift'] : []); say('Switch app'); }
      else if (ty < 0) { press('win+tab'); say('All windows'); }
      else { press('win+d'); say('Desktop'); }
    }
    g.last = c; return;
  }

  if ((g.mode === 'move' && n === 1) || g.mode === 'drag') movePointer(dx, dy, dt);
  else if (g.mode === 'scroll' && n === 2) {
    const side = Math.abs(dx) > Math.abs(dy) * 2, sx = side ? dx : 0, sy = side ? 0 : dy;
    scrollBy(sx, sy);
    if (dt > 0) { g.vx = g.vx * .6 + sx / dt * .4; g.vy = g.vy * .6 + sy / dt * .4; }
  } else if (g.mode === 'zoom' && n === 2) {
    const steps = Math.trunc((c.d - g.zoomAt) / 34);
    if (steps) { g.zoomAt += steps * 34; send('z', steps * 120); }
  } else if (g.mode === 'switch' && n === 3) {
    const steps = Math.trunc((c.x - g.at) / 55);
    if (steps) { g.at += steps * 55; for (let i = 0; i < Math.abs(steps); i++) send('k', 'tab', steps < 0 ? ['shift'] : []); buzz(); }
  } else return;
  g.last = c;
}, { passive: false });

function endTouch(e, cancelled) {
  e.preventDefault();
  light.touch(e.targetTouches);
  if (!g) return;
  const left = e.targetTouches;
  if (g.mode === 'drag' && left.length) { g.last = measure([left[0]]); return; }
  if (left.length) {
    if (g.mode === 'scroll') { if (now() - g.last.t < 45 && Math.hypot(g.vx, g.vy) > .25) glide(g.vx, g.vy); g.mode = 'done'; }
    if (g.mode === 'zoom') g.mode = 'done';
    if (g.mode === 'move') g.last = measure(left);
    return;
  }
  const t = g; g = null;
  if (t.mode === 'switch') send('ku', 'alt');
  if (t.mode === 'scroll' && now() - t.last.t < 45 && Math.hypot(t.vx, t.vy) > .25) glide(t.vx, t.vy);
  if (t.mode === 'drag' || cancelled) { letGoTap(); return; }
  const tapped = t.mode === '' && now() - t.t0 < 320;
  if (t.grab) letGoTap();
  if (!tapped || !cfg.tap) return;
  light.wave();
  if (t.max === 1) {
    // Hold the button briefly so a second touch can turn the tap into a drag.
    press1(); tapHeld = true; tapTimer = setTimeout(letGoTap, 170);
  } else if (t.max === 2) { clickOnce('right'); say('Right-click'); }
  else if (t.max === 3) { clickOnce('middle'); say('Middle click'); }
}
pad.addEventListener('touchend', e => endTouch(e, false), { passive: false });
pad.addEventListener('touchcancel', e => endTouch(e, true), { passive: false });

// ---- Pointing: the cursor follows the phone until it is paused or turned off ----
let pointing = false, paused = false, stillUntil = 0, awake = null, waking = false, sensor = null, heard = 0, aimLast = null, aimT = 0;
const DEG = 180 / Math.PI, glideCarry = carry();

// One Euro filter: steady when the hand is still, quick when it moves. These
// numbers halve hand shake for about 50 ms of lag on small moves.
function steady() {
  let x = null, v = 0;
  const a = (hz, dt) => 1 / (1 + 1 / (2 * Math.PI * hz * dt));
  return (to, dt) => {
    if (x === null) return x = to;
    v += a(2, dt) * ((to - x) / dt - v);
    return x += a((.6 + .08 * Math.abs(v)) / cfg.steady, dt) * (to - x);
  };
}
let smoothX = steady(), smoothY = steady(), rawTurn = null, turned = 0;

// ax and ay are the phone's right and top edges as directions in the room.
// Following the edge that is up on screen makes twisting the phone harmless.
function aimed(ax, ay) {
  if (!pointing) return;
  heard = now();
  const s = ((screen.orientation && screen.orientation.angle) ?? window.orientation ?? 0) / DEG;
  const [x, y, z] = ax.map((v, i) => v * Math.sin(s) + ay[i] * Math.cos(s));
  if (Math.hypot(x, y) < .2) { aimLast = null; return; } // straight up or down has no left or right
  const turn = Math.atan2(y, x) * DEG, tilt = Math.asin(Math.max(-1, Math.min(1, z))) * DEG;
  if (heard - aimT > 300) { smoothX = steady(); smoothY = steady(); rawTurn = aimLast = null; }
  const dt = Math.max(.004, Math.min(.1, (heard - aimT) / 1000)); aimT = heard;
  if (rawTurn !== null) turned += (turn - rawTurn + 540) % 360 - 180;
  rawTurn = turn;
  const at = [smoothX(turned, dt), smoothY(tilt, dt)], from = aimLast; aimLast = at;
  if (!from || paused || heard < stillUntil || page !== 'pad' || body.classList.contains('typing') || body.classList.contains('sending') || $('dialog[open]')) return;
  // Slower than any hand: the sensor drifting while the phone lies on a table.
  if (Math.hypot(at[0] - from[0], at[1] - from[1]) / dt < .12) return;
  const scale = pcWidth / 35 * cfg.aim; // a 35 degree turn crosses the main screen
  const [px, py] = glideCarry((from[0] - at[0]) * scale, (from[1] - at[1]) * scale);
  if (px || py) send('g', px, py);
}
function onTilt(e) {
  if (e.alpha === null || e.beta === null || e.gamma === null) return;
  const [a, b, c] = [e.alpha, e.beta, e.gamma].map(v => v / DEG), { sin, cos } = Math;
  aimed([cos(a) * cos(c) - sin(a) * sin(b) * sin(c), sin(a) * cos(c) + cos(a) * sin(b) * sin(c), -cos(b) * sin(c)],
    [-sin(a) * cos(b), cos(a) * cos(b), sin(b)]);
}
function onTurn() {
  const [x, y, z, w] = sensor.quaternion;
  aimed([1 - 2 * (y * y + z * z), 2 * (x * y + w * z), 2 * (x * z - w * y)], [2 * (x * y - w * z), 1 - 2 * (x * x + z * z), 2 * (y * z + w * x)]);
}
function listen() {
  const plain = () => addEventListener('deviceorientation', onTilt);
  if (!window.RelativeOrientationSensor) return plain();
  // Finer steps than deviceorientation, which Android rounds to a tenth of a degree.
  try {
    sensor = new RelativeOrientationSensor({ frequency: 60 });
    sensor.onreading = onTurn; sensor.onerror = () => { sensor = null; if (pointing) plain(); }; sensor.start();
  } catch { sensor = null; plain(); }
}
function setPointing(on) {
  if (on === pointing) return;
  pointing = on; heard = 0; aimLast = null; setPaused(false); keepStill(400);
  $('#aim').setAttribute('aria-pressed', on); body.classList.toggle('pointing', on);
  for (const b of $$('[data-b].down')) { b.classList.remove('down'); release(b.dataset.b); }
  if (!on) { removeEventListener('deviceorientation', onTilt); if (sensor) { sensor.stop(); sensor = null; } return; }
  listen();
  setTimeout(() => { if (pointing && !heard) { setPointing(false); toast("This phone isn't sharing its motion sensors with the browser."); } }, 1500);
}
// The jolt of a tap must not move the cursor off its target.
function keepStill(ms) { stillUntil = now() + ms; }
function setPaused(on) {
  paused = on;
  $('#pause').setAttribute('aria-pressed', on); $('#pause').textContent = on ? 'Paused. Tap to carry on' : 'Pause';
  keepAwake();
}
// With nothing touching the screen, the phone would lock while pointing.
async function keepAwake() {
  const want = () => pointing && !paused && page === 'pad' && document.visibilityState === 'visible';
  if (!want()) { if (awake) { awake.release().catch(() => {}); awake = null; } return; }
  if (awake || waking || !navigator.wakeLock) return;
  waking = true; // so two calls can't take two locks and leave one behind
  try {
    const lock = awake = await navigator.wakeLock.request('screen');
    lock.addEventListener('release', () => { if (awake === lock) awake = null; });
  } catch { awake = null; }
  waking = false;
  if (awake && !want()) keepAwake();
}
addEventListener('visibilitychange', keepAwake);
{
  // A tap pauses until the next tap; holding pauses only while held.
  const b = $('#pause'); let at = 0, was = false;
  const up = e => { e.preventDefault(); if (!at) return; const held = now() - at > 350; at = 0; setPaused(held ? false : !was); keepStill(150); };
  b.addEventListener('touchstart', e => { e.preventDefault(); buzz(); at = now(); was = paused; setPaused(true); }, { passive: false });
  b.addEventListener('touchend', up); b.addEventListener('touchcancel', up);
  b.addEventListener('click', () => setPaused(!paused)); // mouse and screen readers
}
async function startPointing() {
  if (!window.isSecureContext) { $('#addr').textContent = 'https://' + location.host; $('#secure').showModal(); return; }
  const D = window.DeviceOrientationEvent;
  if (D && D.requestPermission) { // iPhones ask, and only in answer to a tap
    let ok = ''; try { ok = await D.requestPermission(); } catch {}
    if (ok !== 'granted') return toast('Pointing needs motion access. Close this page, open it again and choose Allow.');
  }
  go('pad'); setPointing(true);
}
$('#aim').innerHTML = icon('aim') + 'Point';
$('#aim').onclick = () => { buzz(); pointing ? setPointing(false) : startPointing(); };
$('#nosecure').onclick = () => $('#secure').close();
$('#gosecure').onclick = () => { savePrefs(); location.href = 'https://' + location.host + '/?k=' + key + '#point' + target; };
if (cameToPoint) toast('Secure page ready.', { action: 'Start pointing', run: startPointing, stay: true });

const strip = $('#rail');
let sy = 0, st = 0, sv = 0, sOff = 0;
if (flick) {
  flick.type = 'checkbox'; flick.setAttribute('switch', ''); flick.setAttribute('aria-hidden', 'true'); flick.tabIndex = -1;
  strip.append(flick);
  const rest = () => { flickAt = 0; flickAway = false; flick.style.transform = ''; };
  strip.addEventListener('touchend', rest); strip.addEventListener('touchcancel', rest);
}
strip.addEventListener('touchstart', e => {
  ticked = 0;
  // Cancelling the touch would stop the switch from following it.
  if (e.target === flick) { flickAt = now() + SWITCH_READY; flickOn = flick.checked; } else e.preventDefault();
  stopGlide(); sy = e.targetTouches[0].clientY; st = now(); sv = 0;
}, { passive: false });
strip.addEventListener('touchmove', e => {
  if (e.target !== flick) e.preventDefault();
  else if (flickAt && !flickAway && now() >= flickAt) hopFlick(); // out of the way until a tick is due
  const y = e.targetTouches[0].clientY, t = now(), d = y - sy;
  scrollBy(0, d); sv = sv * .6 + d / Math.max(t - st, 1) * .4; sy = y; st = t;
  sOff = (sOff + d) % 14; strip.firstChild.style.transform = `translateY(${sOff}px)`;
}, { passive: false });
strip.addEventListener('touchend', () => { if (now() - st < 45 && Math.abs(sv) > .25) glide(0, sv); });

for (const b of $$('[data-b]')) {
  const name = b.dataset.b, up = e => { e.preventDefault(); if (b.classList.contains('down')) { b.classList.remove('down'); release(name); keepStill(200); light.touch([]); } };
  b.addEventListener('touchstart', e => { e.preventDefault(); stopGlide(); letGoTap(); keepStill(180); b.classList.add('down'); press1(name); if (b.closest('#zones')) light.touch(e.targetTouches); }, { passive: false });
  b.addEventListener('touchend', up); b.addEventListener('touchcancel', up);
  b.addEventListener('click', () => clickOnce(name)); // mouse and screen readers
}

// ---- Keys ----
// Keys that repeat act on touch; anything inside a scrolling list acts on tap,
// so scrolling past a key never presses it.
const REPEATS = new Set(['left', 'right', 'up', 'down', 'backspace', 'delete', 'pageup', 'pagedown', 'tab', 'space', 'volumeup', 'volumedown', 'enter']);
function makeKey(label, combo, { glyph, cls = '', mod, scrolls } = {}) {
  const b = el('button', 'key ' + cls);
  if (glyph) { b.innerHTML = icon(glyph); b.setAttribute('aria-label', label); } else b.textContent = label;
  if (mod) { b.classList.add('mod'); b.dataset.mod = mod; b.onclick = () => { buzz(); cycleMod(mod); }; return b; }
  const fire = () => { press(combo); if (combo !== 'esc') resetLive(); };
  if (combo === 'middle') { b.onclick = () => clickOnce('middle'); return b; }
  if (scrolls || !REPEATS.has(combo)) { b.onclick = () => { buzz(); fire(); }; return b; }
  b.classList.add('hold');
  let wait = 0, loop = 0;
  const stop = () => { clearTimeout(wait); clearInterval(loop); b.classList.remove('down'); };
  b.addEventListener('pointerdown', () => { stop(); b.classList.add('down'); buzz(); fire(); wait = setTimeout(() => { loop = setInterval(fire, 50); }, 380); });
  for (const ev of ['pointerup', 'pointercancel', 'pointerleave']) b.addEventListener(ev, stop);
  addEventListener('blur', stop); addEventListener('visibilitychange', stop);
  b.addEventListener('click', e => { if (e.detail === 0) fire(); }); // keyboards and screen readers
  return b;
}
const modKey = (m, label) => makeKey(label, '', { mod: m });

const [sideA, sideB] = $$('#nav-keys .side');
sideA.append(makeKey('Esc', 'esc'), makeKey('Tab', 'tab'), makeKey('Space', 'space'));
sideB.append(makeKey('Backspace', 'backspace', { glyph: 'backspace' }), makeKey('Delete', 'delete'), makeKey('Menu', 'menu'));
const ring = el('div', 'ring');
ring.append(...['up', 'right', 'left', 'down'].map(k => makeKey(k[0].toUpperCase() + k.slice(1), k, { glyph: k })));
$('#dpad').append(ring, makeKey('Enter', 'enter'));
$('#mod-keys').append(modKey('ctrl', 'Ctrl'), modKey('shift', 'Shift'), modKey('alt', 'Alt'), modKey('win', 'Win'));
$('#jump-keys').append(...[['Home', 'home'], ['End', 'end'], ['Page up', 'pageup'], ['Page down', 'pagedown'], ['Insert', 'insert'], ['Print', 'printscreen'], ['Caps', 'capslock'], ['Pause', 'pause']].map(([t, c]) => makeKey(t, c, { scrolls: true })));
for (let i = 1; i <= 12; i++) $('#f-keys').append(makeKey('F' + i, 'f' + i, { scrolls: true }));

$('#mods').append(makeKey('Esc', 'esc', { scrolls: true }), makeKey('Tab', 'tab', { scrolls: true }), modKey('ctrl', 'Ctrl'), modKey('shift', 'Shift'), modKey('alt', 'Alt'), modKey('win', 'Win'),
  ...['left', 'up', 'down', 'right'].map(k => makeKey(k, k, { glyph: k, scrolls: true })));

// ---- Shortcuts and media ----
const SHORTCUTS = {
  Windows: [['Last app', 'alt+tab'], ['All windows', 'win+tab'], ['Desktop', 'win+d'], ['Close', 'alt+f4'],
    ['Snap left', 'win+left'], ['Snap right', 'win+right'], ['Maximize', 'win+up'], ['Minimize', 'win+down'], ['Next desktop', 'ctrl+win+right']],
  Browser: [['Back', 'alt+left'], ['Forward', 'alt+right'], ['Refresh', 'f5'], ['Address bar', 'ctrl+l'],
    ['New tab', 'ctrl+t'], ['Close tab', 'ctrl+w'], ['Reopen tab', 'ctrl+shift+t'], ['Next tab', 'ctrl+tab'], ['Middle click', 'middle']],
  Editing: [['Copy', 'ctrl+c'], ['Paste', 'ctrl+v'], ['Cut', 'ctrl+x'], ['Select all', 'ctrl+a'],
    ['Undo', 'ctrl+z'], ['Redo', 'ctrl+y'], ['Find', 'ctrl+f'], ['Save', 'ctrl+s'], ['Print', 'ctrl+p']],
  System: [['Start', 'win'], ['Search', 'win+s'], ['Files', 'win+e'], ['Settings', 'win+i'],
    ['Quick settings', 'win+a'], ['Screenshot', 'win+shift+s'], ['Task Manager', 'ctrl+shift+esc'], ['Clipboard', 'win+v'], ['Emoji', 'win+.']],
};
function fill(box, groups) {
  for (const [name, list] of Object.entries(groups)) {
    const part = el('div'), grid = el('div', 'grid three');
    grid.append(...list.map(([t, c]) => makeKey(t, c, { scrolls: true })));
    part.append(el('h2', '', name), grid); box.append(part);
  }
}
fill($('#shortcuts'), SHORTCUTS);
fill($('#extras'), {
  Video: [['Skip back', 'left'], ['Full screen', 'f'], ['Skip ahead', 'right'], ['Space', 'space'], ['Captions', 'c'], ['Exit', 'esc']],
  Slides: [['Previous', 'pageup'], ['Start', 'f5'], ['Next', 'pagedown'], ['Black screen', 'b'], ['From here', 'shift+f5'], ['End', 'esc']],
});

// ---- Media ----
$('#transport').append(makeKey('Previous', 'previous', { glyph: 'previous' }), makeKey('Play or pause', 'playpause', { glyph: 'play' }), makeKey('Next', 'next', { glyph: 'next' }));
$('#steps').append(makeKey('Volume down', 'volumedown', { glyph: 'volumedown' }), makeKey('Mute', 'mute', { glyph: 'mute' }), makeKey('Volume up', 'volumeup', { glyph: 'volumeup' }));
$('#mute').innerHTML = icon('mute'); $('#mute').setAttribute('aria-label', 'Mute');
const slider = $('#slider');
let volume = 0, muted = false, volTouched = -1e9, volLater = 0;
function showVolume() {
  slider.style.setProperty('--v', volume + '%'); slider.classList.toggle('high', volume > 14);
  slider.querySelector('b').textContent = muted ? 'Muted' : volume + '%';
  slider.setAttribute('aria-valuenow', volume); $('#mute').setAttribute('aria-pressed', muted); body.classList.toggle('muted', muted);
}
function showMedia(m) {
  const box = $('#now'), known = m.volume >= 0;
  box.classList.toggle('idle', !m.title);
  box.querySelector('h1').textContent = m.title || 'Play something on your PC and it shows up here.';
  box.querySelector('p').textContent = m.title ? m.artist || (m.playing ? 'Playing' : 'Paused') : '';
  body.classList.toggle('playing', m.playing);
  $('#transport .key:nth-child(2)').innerHTML = icon(m.playing ? 'pause' : 'play');
  $('#volume').hidden = !known; $('#steps').hidden = known;
  // While a finger is on the slider, the PC's echo would fight it.
  clearTimeout(volLater);
  if (known && now() - volTouched < 900) volLater = setTimeout(() => showMedia(m), 950);
  else if (known) { volume = m.volume; muted = m.muted; showVolume(); }
}
function setVolume(v) {
  v = Math.max(0, Math.min(100, Math.round(v))); volTouched = now();
  if (v === volume && !muted) return;
  if (muted) { muted = false; send('mute', 0); }
  volume = v; send('vol', v); showVolume();
}
// Dragging moves the level from where it is, so a stray touch can't blast the speakers.
let grab = null;
// Otherwise a quick swipe counts as a page fling, which swallows the next tap.
slider.addEventListener('touchstart', e => e.preventDefault(), { passive: false });
slider.addEventListener('pointerdown', e => { slider.setPointerCapture(e.pointerId); grab = { x: e.clientX, v: volume }; slider.classList.add('drag'); });
slider.addEventListener('pointermove', e => { if (grab) setVolume(grab.v + (e.clientX - grab.x) / slider.clientWidth * 100); });
for (const ev of ['pointerup', 'pointercancel']) slider.addEventListener(ev, () => { grab = null; slider.classList.remove('drag'); });
slider.addEventListener('keydown', e => { const d = { ArrowUp: 5, ArrowRight: 5, ArrowDown: -5, ArrowLeft: -5 }[e.key]; if (d) { e.preventDefault(); setVolume(volume + d); } });
$('#mute').onclick = () => { buzz(); muted = !muted; volTouched = now(); send('mute', muted ? 1 : 0); showVolume(); };

// ---- Where the PC's sound plays ----
let outputs = null;
const askOutputs = () => { nudge(); return send('a', 'audio-get'); };
const outButton = $('#output');
function showOutputs() {
  const on = outputs && outputs.find(o => o.on);
  outButton.innerHTML = icon('volumeup');
  outButton.append(el('span', '', on ? on.name : outputs ? 'None connected' : 'Choose an output'));
  $('#outs').replaceChildren(...(outputs || []).map(o => {
    const b = el('button', '', o.name); b.setAttribute('aria-pressed', o.on);
    b.onclick = () => {
      buzz(); if (o.on) return $('#sound').close();
      const d = $('#sound'), bad = why => d.open ? mark(d, 'bad', 'Not changed', why) : toast('Sound output not changed. ' + why, { kind: 'bad' });
      if (!send('a', 'audio-set', o.id)) return bad(OFFLINE);
      mark(d, 'busy', 'Switching…');
      waitFor('output', (ok, why) => { if (!ok) return bad(why); d.close(); toast('Sound now plays through ' + o.name, { kind: 'ok' }); }, 12000);
    };
    return b;
  }));
  if (!on && !(outputs || []).length) $('#outs').append(el('p', '', outputs ? 'The PC has no sound output connected.' : 'Getting the list from the PC…'));
}
function gotOutputs(m) {
  outputs = m.list; showOutputs();
  if (m.changed) answer('output', true);
}
outButton.onclick = () => {
  buzz(); mark($('#sound')); if (!$('#sound').open) $('#sound').showModal();
  if (!askOutputs()) mark($('#sound'), 'bad', 'Offline', OFFLINE);
};
$('#nosound').onclick = () => $('#sound').close();
showOutputs();

// ---- Apps ----
const icons = {};
let favs = [], apps = [], gotApps = false, adding = false;
function tile(name, key) {
  const t = el('div', 'tile'); t.dataset.icon = key || ''; t.dataset.letter = (name.match(/[\p{L}\p{N}]/u) || ['•'])[0].toUpperCase();
  return paintIcon(t);
}
function paintIcon(t) {
  const src = icons[t.dataset.icon];
  if (!src) t.textContent = t.dataset.letter;
  else if (!t.firstElementChild) { const i = new Image(); i.src = src; i.alt = ''; t.replaceChildren(i); }
  return t;
}
const paintIcons = () => $$('.tile[data-icon]:not([data-icon=""])').forEach(paintIcon);
function appRow(name, sub, key, run) {
  const b = el('button', 'app'), text = el('div'); text.append(el('b', '', name)); if (sub) text.append(el('small', '', sub));
  b.append(tile(name, key), text); b.onclick = () => { buzz(); run(); };
  return b;
}
let winsWas = '', sure = '';
function showWindows(list) {
  const now = JSON.stringify([list, sure]);
  if (now === winsWas) return; // redrawing would interrupt a tap
  winsWas = now;
  $('#wins').replaceChildren(...list.map(w => {
    const li = el('li', w.active ? 'active' : ''), x = el('button', 'shut' + (sure === w.id ? ' sure' : ''));
    if (sure === w.id) x.textContent = 'Close'; else x.innerHTML = icon('close');
    x.setAttribute('aria-label', 'Close ' + w.title);
    x.onclick = () => {
      buzz();
      if (sure !== w.id) { sure = w.id; setTimeout(() => { if (sure === w.id) { sure = ''; showWindows(list); } }, 2500); showWindows(list); return; }
      sure = ''; send('close', w.id); setTimeout(() => send('wins'), 350);
    };
    // Windows usually ends a title with the app's name; the line below already says it.
    const short = w.app && w.title.endsWith(' - ' + w.app) ? w.title.slice(0, -w.app.length - 3) : w.title;
    li.append(appRow(short, w.app, w.icon, () => { send('focus', w.id); go('pad'); say(w.app || w.title); }), x);
    return li;
  }));
  if (!list.length) $('#wins').append(el('li', 'empty', 'No windows are open.'));
}
const launch = f => { if (f.url ? send('a', 'open', f.url) : send('launch', f.app)) { go('pad'); say('Opening ' + f.name); } else toast(OFFLINE, { kind: 'bad' }); };
function showFavs() {
  const add = el('button', 'add'); const plus = el('div', 'tile', '+'); add.append(plus, el('span', '', 'Add')); add.onclick = () => openLibrary(true);
  $('#favs').replaceChildren(...favs.map((f, i) => {
    const b = el('button'); b.append(tile(f.name, f.icon), el('span', '', f.name));
    b.onclick = () => { buzz(); if (body.classList.contains('editing')) { b.disabled = true; saveFavs(favs.filter((_, j) => j !== i), 'Removed ' + f.name); } else launch(f); };
    return b;
  }), add);
  $('#edit').hidden = !favs.length; if (!favs.length) setEditing(false);
}
function saveFavs(list, said) {
  const done = (ok, why) => { if (!ok) showFavs(); toast(ok ? said : 'Favourites not changed. ' + why, { kind: ok ? 'ok' : 'bad' }); };
  if (send('favs', list.map(({ name, app, url }) => ({ name, app, url })))) waitFor('favs', done); else done(false, OFFLINE);
}
function setEditing(on) { body.classList.toggle('editing', on); $('#edit').textContent = on ? 'Done' : 'Edit'; }
$('#edit').onclick = () => setEditing(!body.classList.contains('editing'));

function openLibrary(add) {
  adding = add; setEditing(false);
  $('#library h1').textContent = add ? 'Add a favourite' : 'All apps';
  $('#site').hidden = !add; $('#find').value = ''; $('#site').reset(); showLibrary();
  $('#library').showModal(); $('#library').scrollTop = 0;
}
function showLibrary() {
  const q = $('#find').value.trim().toLowerCase(), list = apps.filter(a => a.name.toLowerCase().includes(q));
  $('#applist').replaceChildren(...list.map(a => {
    const li = el('li');
    li.append(appRow(a.name, '', a.icon, () => { $('#library').close(); if (adding) saveFavs([...favs, { name: a.name, app: a.id }], 'Added ' + a.name); else launch({ name: a.name, app: a.id }); }));
    return li;
  }));
  if (!list.length) $('#applist').append(el('li', 'empty', gotApps ? 'No app matches that.' : 'Getting the list from your PC…'));
}
$('#find').oninput = showLibrary;
$('#all').onclick = () => openLibrary(false);
$('#closelib').onclick = () => $('#library').close();
$('#site').onsubmit = e => {
  e.preventDefault();
  const f = e.target.elements, url = f.url.value.trim(); if (!url) { f.url.focus(); return; }
  const name = f.name.value.trim() || url.replace(/^\w+:\/\//, '').replace(/^www\./, '').split(/[/.]/)[0];
  $('#library').close(); saveFavs([...favs, { name: name[0].toUpperCase() + name.slice(1), url }], 'Added ' + name[0].toUpperCase() + name.slice(1));
};
function refreshPage() {
  if (!live) return;
  if (page === 'apps') { send('wins'); send('apps'); nudge(); }
  if (page === 'media') askOutputs(); // it may have changed on the PC
}
setInterval(() => { if (page === 'apps' && live && document.visibilityState === 'visible') send('wins'); }, 1500);

// ---- Live typing ----
// The phone keyboard edits this field; each change is sent as "delete n, type s".
// Invisible characters at the front give Backspace something to delete.
const ZW = '\u200b', FILL = ZW.repeat(8), field = $('#live');
let was = FILL, composing = false;
function resetLive() { field.value = FILL; was = FILL; field.setSelectionRange(FILL.length, FILL.length); hintLive(); }
const hintLive = () => { field.nextElementSibling.hidden = field.value !== FILL; };
field.addEventListener('compositionstart', () => composing = true);
field.addEventListener('compositionend', () => composing = false);
field.addEventListener('input', () => {
  const a = Array.from(was), b = Array.from(field.value);
  let p = 0; while (p < a.length && p < b.length && a[p] === b[p]) p++;
  const gone = a.slice(p), added = b.slice(p).join('').replaceAll(ZW, '');
  let del = gone.length; const fillers = gone.filter(c => c === ZW).length;
  if (fillers > 1) del -= fillers - 1; // one swipe can clear all the fillers
  was = field.value;
  if (heldMods().length && added) {
    for (const ch of added) send('k', ch === '\n' ? 'enter' : ch === ' ' ? 'space' : ch.toLowerCase(), heldMods());
    useMods(); resetLive(); return;
  }
  if (del) send('b', del);
  if (added) send('t', added);
  if (added.includes('\n') || fillers || (was.length > 400 && !composing)) resetLive();
  field.scrollLeft = field.scrollWidth; hintLive();
});
field.addEventListener('focus', () => setTimeout(() => field.setSelectionRange(field.value.length, field.value.length)));
// Edits always happen at the end, where the PC's cursor is.
document.addEventListener('selectionchange', () => {
  if (document.activeElement === field && !composing && field.selectionStart === field.selectionEnd && field.selectionEnd < field.value.length) field.setSelectionRange(field.value.length, field.value.length);
});
resetLive();

// ---- Pages ----
const PAGES = [['pad', 'Trackpad', 'pad'], ['keys', 'Keys', 'keys'], ['apps', 'Apps', 'apps'], ['media', 'Media', 'media'], ['more', 'More', 'more']];
let page = '';
function go(id) {
  if (!PAGES.some(p => p[0] === id)) id = 'pad';
  page = id; store.set('page', id); setEditing(false);
  PAGES.forEach(([p], i) => { $('#' + p + '-page').hidden = p !== id; const b = $$('nav button')[i]; p === id ? b.setAttribute('aria-current', 'page') : b.removeAttribute('aria-current'); });
  refreshPage(); keepAwake();
}
for (const [id, label, ic] of PAGES) {
  const b = el('button'); b.innerHTML = icon(ic) + label;
  b.onclick = () => { buzz(); go(id); };
  $('nav').append(b);
}
function view(v) {
  if (v !== 'keyboard') v = 'shortcuts';
  store.set('view', v);
  for (const b of $$('.switch button')) { b.setAttribute('aria-selected', b.dataset.view === v); $('#' + b.dataset.view).hidden = b.dataset.view !== v; }
}
for (const b of $$('.switch button')) b.onclick = () => { buzz(); view(b.dataset.view); };
view(store.get('view', ''));

const setTyping = on => { body.classList.toggle('typing', on); $('#typing').hidden = !on; $('#type').setAttribute('aria-pressed', on); };
$('#type').innerHTML = icon('keyboard') + 'Keyboard';
$('#type').onclick = () => { buzz(); if (body.classList.contains('typing')) { field.blur(); setTyping(false); return; } setTyping(true); resetLive(); field.focus(); };
for (const [id, name, k] of [['copy', 'Copy', 'c'], ['paste', 'Paste', 'v']]) {
  const b = $('#' + id); b.innerHTML = icon(id) + name;
  b.onclick = () => { buzz(); if (!send('k', k, ['ctrl'])) return toast(OFFLINE, { kind: 'bad' }); say(name); if (k === 'v') resetLive(); };
}
// Pressing a button must not knock the aim off.
for (const b of $$('#actions button,#quick')) b.addEventListener('touchstart', () => keepStill(350), { passive: true });
field.addEventListener('blur', () => setTimeout(() => { if (document.activeElement !== field && document.hasFocus()) setTyping(false); }, 150));
$('#done').onclick = () => { field.blur(); setTyping(false); };
// Pressing a key must not close the phone keyboard.
document.addEventListener('mousedown', e => { if (!e.target.closest('input:not([switch]),textarea,dialog,#pair,#done')) e.preventDefault(); });
document.addEventListener('contextmenu', e => { if (!e.target.closest('input,textarea')) e.preventDefault(); });
document.addEventListener('gesturestart', e => e.preventDefault());
go(store.get('page', 'pad'));

// Fit above the phone keyboard; iOS shrinks only the visual viewport.
const vv = window.visualViewport;
if (vv) {
  const inset = el('div'); inset.style.cssText = 'position:fixed;top:0;width:1px;height:env(safe-area-inset-top);visibility:hidden'; body.append(inset);
  const fit = () => {
    body.classList.toggle('kb', innerHeight - vv.height > 140);
    // Added to the home screen with a see-through status bar, the page starts
    // under that bar but is still shortened by it. iOS draws nothing in the
    // strip this leaves at the bottom, which already clears the home indicator.
    // Icons added since the status bar style changed don't have it (WebKit bug 313800).
    body.classList.toggle('short', !!navigator.standalone && inset.offsetHeight > 0 && matchMedia('(orientation:portrait)').matches && screen.height - vv.height >= inset.offsetHeight - 2);
    const a = $('#app'); a.style.height = vv.height + 'px'; a.style.top = vv.offsetTop + 'px';
    document.documentElement.style.setProperty('--see', vv.height + 'px');
  };
  vv.addEventListener('resize', fit); vv.addEventListener('scroll', fit); addEventListener('resize', fit); addEventListener('pageshow', fit);
  // iOS can report the status bar's height only after the page has started.
  new ResizeObserver(fit).observe(inset); fit();
}

// ---- Your own shortcuts, kept on the PC ----
let quick = [], slot = 0, kind = 'app', pickedApp = '';
const pickedMods = new Set();
function showQuick(list) {
  quick = list; store.set('quick', list);
  $('#quick').replaceChildren(...list.map((s, i) => {
    const b = el('button', 'key' + (s.kind ? '' : ' empty')); b.append(el('span', '', s.kind ? s.label : '+ Add'));
    if (!s.kind) b.setAttribute('aria-label', 'Add shortcut ' + (i + 1));
    let hold = 0, held = false;
    const stop = () => clearTimeout(hold);
    b.addEventListener('pointerdown', () => { held = false; stop(); hold = setTimeout(() => { held = true; buzz(20); editSlot(i); }, 550); });
    for (const ev of ['pointerup', 'pointercancel', 'pointerleave']) b.addEventListener(ev, stop);
    b.onclick = () => { stop(); if (held) { held = false; return; } buzz(); s.kind ? runQuick(i) : editSlot(i); };
    return b;
  }));
  $('#editlist').replaceChildren(...list.map((s, i) => { const b = el('button', 'key', s.kind ? s.label : 'Empty'); b.onclick = () => { $('#settings').close(); editSlot(i); }; return b; }));
}
function runQuick(i) {
  const s = quick[i];
  if (!live) return toast(OFFLINE, { kind: 'bad' });
  if (s.kind === 'app') { send('a', 'shortcut-open', String(i)); toast('Opening ' + s.label); return; }
  if (s.kind === 'text') send('t', s.value); else press(s.value);
  resetLive();
}

const COMBO_KEYS = [['Letters', [...'abcdefghijklmnopqrstuvwxyz'].map(c => [c.toUpperCase(), c])], ['Numbers', [...'1234567890'].map(c => [c, c])],
  ['Keys', [['Enter', 'enter'], ['Esc', 'esc'], ['Tab', 'tab'], ['Space', 'space'], ['Backspace', 'backspace'], ['Delete', 'delete'], ['Insert', 'insert'], ['Home', 'home'], ['End', 'end'], ['Page up', 'pageup'], ['Page down', 'pagedown'],
    ['Up', 'up'], ['Down', 'down'], ['Left', 'left'], ['Right', 'right'], ['Print Screen', 'printscreen'], ['Windows key', 'win']]],
  ['Function', Array.from({ length: 12 }, (_, i) => ['F' + (i + 1), 'f' + (i + 1)])], ['Symbols', [...",./;'[]-=`"].map(c => [c, c])]];
$('#combokey').append(...COMBO_KEYS.map(([name, list]) => { const g = el('optgroup'); g.label = name; g.append(...list.map(([t, v]) => { const o = el('option', '', t); o.value = v; return o; })); return g; }));
$('#combo').append(...[['ctrl', 'Ctrl'], ['shift', 'Shift'], ['alt', 'Alt'], ['win', 'Win']].map(([m, t]) => { const b = el('button', 'key', t); b.dataset.m = m; b.onclick = () => { pickedMods.has(m) ? pickedMods.delete(m) : pickedMods.add(m); showCombo(); }; return b; }));
const comboName = () => [...$$('#combo .key').filter(b => pickedMods.has(b.dataset.m)).map(b => b.textContent), $('#combokey').selectedOptions[0].textContent].join('+');
function showCombo() { for (const b of $$('#combo .key')) b.setAttribute('aria-pressed', pickedMods.has(b.dataset.m)); $('#label').placeholder = comboName(); }
$('#combokey').onchange = showCombo;

function setKind(k) {
  kind = k;
  for (const b of $$('#slot .kinds button')) b.setAttribute('aria-pressed', b.dataset.kind === k);
  for (const d of $$('#slot [data-for]')) d.hidden = d.dataset.for !== k;
  $('#label').placeholder = k === 'text' ? 'My email' : k === 'app' ? "The app's name" : '';
  if (k === 'keys') showCombo();
  if (k === 'app') { showPick(); nudge(); if (!send('apps') && !gotApps) $('#pick').replaceChildren(el('p', '', 'Not connected to the PC.')); }
}
for (const b of $$('#slot .kinds button')) b.onclick = () => setKind(b.dataset.kind);
function showPick() {
  const box = $('#pick'), want = $('#appfind').value.trim().toLowerCase();
  if (!gotApps) return box.replaceChildren(el('p', '', 'Getting the list from the PC…'));
  const hits = apps.filter(a => a.name.toLowerCase().includes(want));
  box.replaceChildren(...hits.map(a => {
    const b = el('button'); b.append(tile(a.name, a.icon), el('span', '', a.name)); b.setAttribute('aria-pressed', a.id === pickedApp);
    b.onclick = () => {
      const old = apps.find(x => x.id === pickedApp), name = $('#label');
      if (!name.value || (old && name.value === old.name.slice(0, 24))) name.value = a.name.slice(0, 24);
      pickedApp = a.id; for (const o of box.children) o.setAttribute('aria-pressed', o === b);
    };
    return b;
  }));
  if (!hits.length) box.append(el('p', '', apps.length ? 'No app by that name.' : 'No apps found.'));
}
$('#appfind').oninput = showPick;
function editSlot(i) {
  slot = i; const s = quick[i] || {};
  $('#slot h1').textContent = (s.kind ? 'Change shortcut ' : 'New shortcut ') + (i + 1);
  mark($('#slot')); $('#appfind').value = ''; $('#label').value = s.label || '';
  pickedApp = s.kind === 'app' ? s.value : '';
  const text = s.kind === 'text' ? s.value : ''; $('#thenenter').checked = text.endsWith('\n'); $('#snippet').value = text.replace(/\n$/, '');
  pickedMods.clear(); $('#combokey').value = 'a';
  if (s.kind === 'keys') { const p = s.value.split('+'); $('#combokey').value = p.pop(); p.forEach(m => pickedMods.add(m)); }
  $('#clearslot').hidden = !s.kind;
  setKind(s.kind || 'app');
  if (document.activeElement) document.activeElement.blur();
  if (!$('#slot').open) $('#slot').showModal();
}
$('#noedit').onclick = () => $('#slot').close();
function saveSlot(v) {
  const d = $('#slot'), bad = why => d.open ? mark(d, 'bad', 'Not saved', why) : toast('Shortcut not saved. ' + why, { kind: 'bad' });
  if (!send('a', 'shortcut-set', JSON.stringify({ slot, ...v }))) return bad(OFFLINE);
  mark(d, 'busy', 'Saving…');
  waitFor('slot', (ok, why) => { if (!ok) return bad(why); d.close(); toast(v.kind ? 'Shortcut saved. Hold it to change it.' : 'Shortcut removed', { kind: 'ok' }); });
}
$('#clearslot').onclick = () => saveSlot({ kind: '' });
$('#saveslot').onclick = () => {
  const bad = t => mark($('#slot'), 'bad', 'Not saved', t);
  let label = $('#label').value.trim(), value = '';
  if (kind === 'app') { value = pickedApp; if (!value) return bad('Pick an app from the list.'); if (!label) label = (apps.find(a => a.id === value) || { name: 'App' }).name.slice(0, 24); }
  if (kind === 'text') { value = $('#snippet').value; if (!value) return bad('Write the text to type.'); if ($('#thenenter').checked) value += '\n'; if (!label) label = $('#snippet').value.trim().slice(0, 24) || 'Text'; }
  if (kind === 'keys') { value = [...pickedMods, $('#combokey').value].join('+'); if (!label) label = comboName().slice(0, 24); }
  saveSlot({ kind, label, value });
};
showQuick(store.get('quick', Array.from({ length: 4 }, () => ({ kind: '' }))));

// ---- Send text, clipboard, power ----
const clip = $('#clip');
clip.addEventListener('focus', () => body.classList.add('sending'));
clip.addEventListener('blur', () => setTimeout(() => body.classList.remove('sending'), 120));
for (const b of $$('[data-clip]')) b.onclick = () => {
  buzz();
  const what = b.dataset.clip, text = clip.value;
  if (what === 'get') { if (!send('a', 'clip-get')) toast(OFFLINE, { kind: 'bad' }); return; }
  if (!text) { clip.focus(); return; }
  if (text.length > 20000) { toast('That text is too long. Send up to 20,000 characters at a time.'); return; }
  const ok = what === 'type' ? send('t', text) : send('a', what === 'copy' ? 'clip-set' : 'open', text);
  if (!ok) { toast(OFFLINE, { kind: 'bad' }); return; }
  if (what === 'type') { clip.value = ''; toast('Typed on the PC'); }
};
function gotClip(text) {
  clip.value = text;
  toast('Got the PC clipboard', { action: 'Copy', run: () => { clip.focus(); clip.select(); clip.setSelectionRange(0, text.length); const ok = document.execCommand('copy'); clip.blur(); toast(ok ? 'Copied on this phone' : 'Hold the text to copy it.'); } });
}
const POWER = [['Lock', 'lock'], ['Screen off', 'screen-off'], ['Sleep', 'sleep', 'Put the PC to sleep?'], ['Restart', 'restart', 'Restart the PC?'], ['Shut down', 'shutdown', 'Shut down the PC?']];
for (const [label, act, ask] of POWER) {
  const b = el('button', 'key' + (act === 'shutdown' || act === 'restart' ? ' danger' : ''), label);
  const go = () => {
    if (!send('a', act)) return toast(OFFLINE, { kind: 'bad' });
    if (act === 'restart' || act === 'shutdown') toast(act === 'restart' ? 'Restarting in 8 seconds' : 'Shutting down in 8 seconds', { action: 'Cancel', run: () => send('a', 'cancel-shutdown') });
  };
  b.onclick = () => {
    buzz(); if (!ask) return go();
    const d = $('#confirm'); d.querySelector('h1').textContent = pcs.list.length ? ask.replace('the PC', nameOf(target)) : ask; d.querySelector('p').hidden = act === 'sleep';
    $('#yes').textContent = label; $('#yes').onclick = () => { d.close(); go(); }; d.showModal();
  };
  $('#power').append(b);
}
$('#no').onclick = () => $('#confirm').close();

// ---- Which PC the phone controls ----
// The paired PC passes everything on to the one chosen here.
const nameOf = id => id ? (pcs.list.find(p => p.id === id) || { name: 'the other PC' }).name : pcs.me || 'the main PC';
let pcTrouble = '', removing = '';
function showPCs() {
  $('#pcs').replaceChildren(...[{ id: '', name: pcs.me || 'Main PC' }, ...pcs.list].map(p => {
    const row = el('div', 'pc'), b = el('button'), on = p.id === target;
    b.append(el('b', '', p.name), el('small', '', on ? (live ? 'Controlling now' : pcTrouble || 'Connecting…') : p.id ? '' : 'Main PC'));
    b.setAttribute('aria-pressed', on);
    b.onclick = () => { buzz(); $('#devices').close(); if (!on || !live) switchPC(p.id); };
    row.append(b);
    if (p.id) {
      const x = el('button', 'shut' + (removing === p.id ? ' sure' : ''));
      if (removing === p.id) x.textContent = 'Remove'; else x.innerHTML = icon('close');
      x.setAttribute('aria-label', 'Remove ' + p.name);
      x.onclick = () => {
        buzz();
        if (removing !== p.id) { removing = p.id; setTimeout(() => { if (removing === p.id) { removing = ''; showPCs(); } }, 2500); return showPCs(); }
        removing = ''; const d = $('#devices'), bad = why => mark(d, 'bad', 'Not removed', why);
        if (!send('pc-remove', p.id)) bad('Not connected. Switch to ' + nameOf('') + ' first.');
        else { mark(d, 'busy', 'Removing…'); waitFor('pc', (ok, why) => ok ? mark(d, 'ok', 'Removed') : bad(why)); }
        showPCs();
      };
      row.append(x);
    }
    return row;
  }));
}
function gotPCs(m) {
  pcs = { me: m.me, list: m.list }; mainPrefs = m.prefs; store.set('pcs', pcs);
  if (m.added) showAdd(false);
  showPCs(); answer('pc', true);
  if (target && !pcs.list.some(p => p.id === target)) switchPC('');
}
function switchPC(id) {
  savePrefs();
  for (const w in waiting) { clearTimeout(waiting[w].timer); delete waiting[w]; } // that PC's answers no longer matter
  target = id; store.set('pc', id); pcTrouble = '';
  // Everything on the page about the last PC would be wrong for this one.
  for (const k in icons) delete icons[k];
  for (const k in mods) delete mods[k];
  apps = []; gotApps = false; favs = []; outputs = null; winsWas = ''; sure = '';
  showMods(); showFavs(); showOutputs(); $('#wins').replaceChildren(); showQuick(quick.map(() => ({})));
  $('#pcname').textContent = nameOf(id); hideToast();
  setLive(false, 'Connecting…'); tries = 0; downSince = Date.now(); warnedDown = false;
  connect();
}
function cantReach(why) {
  pcTrouble = "Can't connect"; setLive(false, pcTrouble); showPCs();
  if (!warnedDown) toast(why || "Can't reach " + nameOf(target) + '.', { id: 'down', stay: true, action: 'Use ' + nameOf(''), run: () => switchPC('') });
  warnedDown = true;
}
function showAdd(on) {
  $('#addpc').hidden = !on; $('#addopen').hidden = on; $('#pcadd').disabled = false;
  if (on) { $('#pcaddr').value = $('#pcpin').value = ''; }
}
function showFound(list) {
  const fresh = (list || []).filter(f => !pcs.list.some(p => p.name === f.name));
  $('#found').replaceChildren(...fresh.map(f => {
    const b = el('button', '', f.name); b.setAttribute('aria-pressed', false);
    b.onclick = () => { buzz(); for (const o of $$('#found button')) o.setAttribute('aria-pressed', o === b); $('#pcaddr').value = f.host; $('#pcpin').focus(); };
    return b;
  }));
  if (!fresh.length) $('#found').append(el('p', '', list ? 'No other PC found. Check that PhonePad is running there, or type its address.' : 'Looking for PCs…'));
}
$('#pc').insertAdjacentHTML('beforeend', icon('chevron'));
$('#pc').onclick = () => { buzz(); showAdd(false); showPCs(); mark($('#devices')); $('#devices').showModal(); };
$('#closedev').onclick = () => $('#devices').close();
$('#addopen').onclick = () => { buzz(); showAdd(true); showFound(null); nudge(); if (send('pc-find')) mark($('#devices')); else mark($('#devices'), 'bad', 'Offline', 'Not connected. Switch to ' + nameOf('') + ' first.'); };
$('#addpc').onsubmit = e => {
  e.preventDefault();
  const addr = $('#pcaddr').value.trim(), pin = $('#pcpin').value.replace(/\s/g, '');
  const d = $('#devices'), bad = why => { $('#pcadd').disabled = false; mark(d, 'bad', 'Not added', why); };
  if (!addr) return bad('Choose a PC or type its address.');
  if (!/^\d{6}$/.test(pin)) return bad('Enter the six digits shown on that PC.');
  if (!send('pc-add', addr, pin)) return bad(OFFLINE);
  mark(d, 'busy', 'Pairing…'); $('#pcadd').disabled = true; $('#pcpin').blur();
  waitFor('pc', (ok, why) => ok ? mark(d, 'ok', 'Added', 'Tap the new PC to control it.') : bad(why), 12000);
};
$('#pcname').textContent = target || pcs.me ? nameOf(target) : 'PhonePad';

// ---- Settings ----
$('#gear').innerHTML = icon('gear');
$('#gear').onclick = () => { mark($('#settings')); $('#settings').showModal(); };
$('#closeset').onclick = () => $('#settings').close();
$('#buzzrow').hidden = !navigator.vibrate; $('#tickrow').hidden = !navigator.vibrate && !flick;
// Not the editor: lifting the finger that held a shortcut would close it.
for (const d of $$('dialog:not(#slot):not(#devices)')) d.addEventListener('click', e => { if (e.target === d) d.close(); });
// The PC keeps the settings, because the phone stores them separately for the
// plain page, the secure page and the home screen.
let unsaved = false, saveTimer = 0;
const repaint = [];
let prefsAt = 0, prefsBad = false;
function savePrefs() {
  clearTimeout(saveTimer); if (!unsaved) return;
  const d = $('#settings'), at = prefsAt;
  const bad = why => { prefsBad = true; d.open ? mark(d, 'bad', 'Not saved', why) : toast('Settings not saved. ' + why, { kind: 'bad' }); };
  // It stays unsaved until the PC says otherwise, so reconnecting tries again.
  if (!send('a', 'prefs-set', JSON.stringify(cfg))) { if (at) bad('Not connected. This will save when the PC is back.'); return; }
  waitFor('prefs', (ok, why) => {
    if (!ok) return at && bad(why);
    if (at !== prefsAt) return; // changed again since; that one is on its way
    unsaved = false;
    if (at && d.open) mark(d, 'ok', 'Saved'); else if (prefsBad) toast('Settings saved', { kind: 'ok' });
    prefsBad = false;
  });
}
function syncPrefs(p) {
  if (unsaved || (!p && store.get('cfg', null))) { unsaved = true; savePrefs(); return; } // changed here while offline, or from before the PC kept them
  if (!p) return;
  for (const k in cfg) if (k in p) cfg[k] = p[k];
  store.set('cfg', cfg); repaint.forEach(f => f());
}
function prefsChanged() { store.set('cfg', cfg); unsaved = true; prefsAt++; mark($('#settings'), 'busy', 'Saving…'); clearTimeout(saveTimer); saveTimer = setTimeout(savePrefs, 250); }
function paintStrip() {
  for (const b of $$('#stripside button')) { const on = b.dataset.side === cfg.strip; b.setAttribute('aria-pressed', on); body.classList.toggle('strip' + b.dataset.side, on); }
}
repaint.push(paintStrip); paintStrip();
for (const b of $$('#stripside button')) b.onclick = () => { buzz(); cfg.strip = b.dataset.side; paintStrip(); prefsChanged(); };
for (const i of $$('[data-set]')) {
  const k = i.dataset.set, box = i.type === 'checkbox', out = i.parentElement.querySelector('output');
  const paint = () => { if (out) out.textContent = Math.round(cfg[k] * 100) + '%'; if (flick) flick.style.display = cfg.ticks ? '' : 'none'; body.classList.toggle('notap', !cfg.tap); };
  const fill = () => { box ? i.checked = cfg[k] : i.value = cfg[k]; paint(); };
  repaint.push(fill); fill();
  i.oninput = () => { cfg[k] = box ? i.checked : +i.value; paint(); prefsChanged(); };
}
$('#forget').onclick = () => { $('#settings').close(); store.del('key'); key = ''; history.replaceState(null, '', '/?'); if (ws) { ws.onclose = null; ws.close(); } setLive(false, 'Not paired'); askPair(); };

connect();
