const T = {
  en: {
    new: 'Start a new run', settings: 'Port and speed', port: 'Port', speed: 'Speed', connect: 'Connect', demo: 'Try a pretend board', find: 'Find it for me',
    showing: 'Showing', against: 'Compare with', csv: 'Save CSV', all: 'All', follow: 'Back to live', hint: 'Scroll to zoom, click to find the line', send: 'Send',
    free: 'Free the port', take: 'Take the port back', live: 'Live', none: 'nothing', search: 'Search the text', cmd: 'Send a line to the board', unnamed: 'Name this run',
    min: 'low', avg: 'mean', max: 'high', sec: (n) => (n < 60 ? `${n} s` : `${n / 60} min`), found: (n) => `${n} lines`,
    recording: (s) => (s.demo ? 'Recording. Nothing here is real.' : `Recording from ${s.port} at ${s.baud}`), detecting: (s) => `Finding the speed of ${s.port}, trying ${s.baud}`,
    freed: 'The port is free. Upload your code, then take it back.', busy: (s) => `${s.port} is in use by another program`, waiting: 'Waiting for a board',
    t1: 'Plug in your board', x1: 'The port and the speed are found by themselves, and everything the board prints is recorded. Nothing happens? Try another USB cable: some only charge.',
    t2: 'Listening', x2: 'The board is connected but has not printed anything readable yet. Make sure your code prints something, with a line end.',
    t3: 'Another program is using the port', x3: 'Close the serial monitor there. boardlog connects as soon as the port is free.',
    text: 'No numbers in the text yet. Print them as “temp:23.5 hum:40” or “23.5,40” and they show up here as a graph.', lost: 'boardlog has stopped. Start it again and close this window.', cant: 'Cannot save the run: ',
  },
  tr: {
    new: 'Yeni kayıt başlat', settings: 'Port ve hız', port: 'Port', speed: 'Hız', connect: 'Bağlan', demo: 'Sahte kartla dene', find: 'Kendin bul',
    showing: 'Gösterilen', against: 'Karşılaştır', csv: 'CSV kaydet', all: 'Hepsi', follow: 'Canlıya dön', hint: 'Tekerlek yakınlaştırır, tıklama satırı bulur', send: 'Gönder',
    free: 'Portu bırak', take: 'Portu geri al', live: 'Canlı', none: 'yok', search: 'Metinde ara', cmd: 'Karta bir satır gönder', unnamed: 'Kayda ad ver',
    min: 'en az', avg: 'ort.', max: 'en çok', sec: (n) => (n < 60 ? `${n} sn` : `${n / 60} dk`), found: (n) => `${n} satır`,
    recording: (s) => (s.demo ? 'Kaydediyor. Buradaki veriler gerçek değil.' : `${s.port} kaydediliyor, hız ${s.baud}`), detecting: (s) => `${s.port} hızı aranıyor, ${s.baud} deneniyor`,
    freed: 'Port serbest. Kodunu yükle, sonra geri al.', busy: (s) => `${s.port} başka bir programda açık`, waiting: 'Kart bekleniyor',
    t1: 'Kartını tak', x1: 'Port ve hız kendiliğinden bulunur, kartın yazdığı her şey kaydedilir. Bir şey olmuyorsa başka bir USB kablosu dene, bazıları yalnızca şarj eder.',
    t2: 'Dinliyorum', x2: 'Kart bağlı ama henüz okunabilir bir şey yazmadı. Kodunun satır sonuyla birlikte bir şey yazdırdığından emin ol.',
    t3: 'Portu başka bir program kullanıyor', x3: 'Oradaki seri monitörü kapat. Port boşalınca boardlog kendisi bağlanır.',
    text: 'Metinde henüz sayı yok. “temp:23.5 hum:40” ya da “23.5,40” biçiminde yazdırırsan burada grafik olur.', lost: 'boardlog kapandı. Yeniden başlat ve bu pencereyi kapat.', cant: 'Kayıt yazılamıyor: ',
  },
};
const $ = (id) => document.getElementById(id);
const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text !== undefined) e.textContent = text; return e; };
const key = new URLSearchParams(location.search).get('key');
const get = async (path, more = '') => { const r = await fetch(`${path}?key=${key}${more}`); if (!r.ok) throw new Error(await r.text()); return r.json(); };
const post = async (path, body = {}) => { const r = await fetch(`${path}?key=${key}`, { method: 'POST', body: JSON.stringify(body) }); if (!r.ok) throw new Error((await r.text()).trim()); return r.json(); };
const store = { get: (k) => { try { return localStorage.getItem(k); } catch { return null; } }, set: (k, v) => { try { localStorage.setItem(k, v); } catch {} } };
let lang = store.get('lang') || (navigator.language.startsWith('tr') ? 'tr' : 'en');
let t = T[lang];

// ---- a run: its lines, and one series of (time, value) per name
const LIMIT = 300000;
class Run {
  lines = []; series = new Map(); events = []; end = 0;
  add(rows, all) {
    for (const [ms, kind, text, vals, event] of rows) {
      const line = { ms, kind, text, event };
      this.lines.push(line);
      if (event) this.events.push(line);
      this.end = ms;
      for (const [name, v] of vals) {
        let s = this.series.get(name);
        if (!s) this.series.set(name, (s = { name, t: [], v: [], min: Infinity, max: -Infinity, sum: 0, n: 0 }));
        s.t.push(ms); s.v.push(v); s.n++; s.sum += v;
        if (v < s.min) s.min = v;
        if (v > s.max) s.max = v;
      }
    }
    if (all) return;
    if (this.lines.length > LIMIT * 1.2) this.lines.splice(0, this.lines.length - LIMIT);
    for (const s of this.series.values()) if (s.t.length > LIMIT * 1.2) { s.t.splice(0, s.t.length - LIMIT); s.v.splice(0, s.v.length - LIMIT); }
  }
  shown() { return [...this.series.values()].filter((s) => s.n >= 3); } // fewer is a stray number in a message
}

let status = { state: 'waiting' }, live = new Run(), liveName = '', runs = [];
let shown = null, shownName = '', other = null, otherName = ''; // shown = null means live
let view = { span: 30000, end: 0, follow: true }, cursor = null, query = '';
const run = () => shown || live;
const range = () => {
  const r = run();
  if (!view.span) return [0, Math.max(r.end, 1000)];
  if (view.follow) { const end = Math.max(r.end, view.span); return [end - view.span, end]; }
  return [view.end - view.span, view.end];
};

// ---- lanes
const first = (a, x) => { let lo = 0, hi = a.length; while (lo < hi) { const m = (lo + hi) >> 1; if (a[m] < x) lo = m + 1; else hi = m; } return lo; };
const nice = (v, like) => { // as many digits as the value needs, steady while it moves
  if (!Number.isFinite(v)) return '';
  const size = Math.max(Math.abs(like.min), Math.abs(like.max));
  if (size >= 1e7 || (size && size < 1e-3)) return v.toExponential(2);
  const whole = like.whole ??= like.v.slice(0, 200).every(Number.isInteger);
  if (whole && Number.isInteger(v)) return v.toLocaleString(lang === 'tr' ? 'tr-TR' : 'en-US');
  const d = size >= 1000 ? 0 : size >= 100 ? 1 : size >= 1 ? 2 : 4;
  return v.toLocaleString(lang === 'tr' ? 'tr-TR' : 'en-US', { minimumFractionDigits: d, maximumFractionDigits: d });
};
const clock = (ms, fine) => { const s = Math.max(0, ms) / 1000, m = Math.floor(s / 60); return `${m}:${(s - m * 60).toFixed(fine ? 3 : 0).padStart(fine ? 6 : 2, '0')}`; };
let lanes = new Map();
function layout() {
  const box = $('lanes'), list = run().shown(), names = list.map((s) => s.name).join('\n');
  if (box.dataset.names !== names) {
    box.dataset.names = names;
    lanes = new Map();
    box.replaceChildren(...list.map((s) => {
      const e = el('div', 'lane'), who = el('div', 'who2'), out = el('output'), dl = el('dl'), c = el('canvas');
      who.append(el('h2', '', s.name), out, dl); e.append(who, c);
      lanes.set(s.name, { e, out, dl, c });
      return e;
    }));
    if (!list.length) box.append(el('p', 'nothing', t.text));
  }
  if (list.length) box.style.setProperty('--h', Math.floor((box.clientHeight - 1) / list.length) + 'px');
}
function draw() {
  layout();
  const css = getComputedStyle(document.documentElement), color = (n) => css.getPropertyValue(n);
  // canvas cannot read light-dark(), so ask an element for the real colours
  const probe = draw.probe ??= document.body.appendChild(Object.assign(el('i'), { hidden: true }));
  const real = (n) => { probe.style.color = `var(${n})`; return getComputedStyle(probe).color; };
  const ink = { pen: real('--pen'), old: real('--old'), grid: real('--grid'), soft: real('--soft'), alarm: real('--alarm'), ink: real('--ink'), box: color('--box') };
  const [from, to] = range(), r = run();
  let bottom = true;
  for (const s of [...r.shown()].reverse()) {
    const lane = lanes.get(s.name);
    paint(lane, s, other?.series.get(s.name), from, to, ink, r, bottom);
    bottom = false;
  }
}
function paint({ c, out, dl }, s, o, from, to, ink, r, last) {
  const w = c.clientWidth, h = c.clientHeight, dpr = devicePixelRatio || 1;
  if (!w || !h) return;
  if (c.width !== Math.round(w * dpr) || c.height !== Math.round(h * dpr)) { c.width = Math.round(w * dpr); c.height = Math.round(h * dpr); }
  const g = c.getContext('2d');
  g.setTransform(dpr, 0, 0, dpr, 0, 0); g.clearRect(0, 0, w, h);
  const left = 58, x = (ms) => left + ((ms - from) / (to - from)) * (w - left);
  // scale: what is visible in both runs
  let lo = Infinity, hi = -Infinity;
  for (const q of [s, o]) if (q) for (let i = first(q.t, from), n = first(q.t, to + 1); i < n; i++) { if (q.v[i] < lo) lo = q.v[i]; if (q.v[i] > hi) hi = q.v[i]; }
  // high, mean and low of what is on screen; when comparing, only as far as both runs go
  const till = other ? Math.min(to, r.end, other.end) : to;
  const sums = [s, o].map((q) => {
    if (!q) return null;
    let a = Infinity, b = -Infinity, sum = 0;
    const i = first(q.t, from), n = first(q.t, till + 1);
    for (let k = i; k < n; k++) { const v = q.v[k]; if (v < a) a = v; if (v > b) b = v; sum += v; }
    return n > i ? [b, sum / (n - i), a] : [NaN, NaN, NaN];
  });
  if (lo > hi) { lo = s.min; hi = s.max; }
  if (hi - lo < 1e-9 * Math.max(1, Math.abs(hi))) { const pad = Math.abs(hi) * 0.05 || 1; lo -= pad; hi += pad; }
  const top = 14, foot = last ? 26 : 12, y = (v) => top + (1 - (v - lo) / (hi - lo)) * (h - top - foot);
  // paper
  g.font = '500 13px Barlow, sans-serif'; g.lineWidth = 1; g.strokeStyle = ink.grid; g.fillStyle = ink.soft; g.textBaseline = 'middle';
  const rough = (hi - lo) / Math.max(2, Math.floor((h - top - foot) / 34)), mag = 10 ** Math.floor(Math.log10(rough)), step = [1, 2, 5, 10].map((k) => k * mag).find((k) => k >= rough);
  g.textAlign = 'right';
  for (let v = Math.ceil(lo / step) * step; v <= hi + step * 1e-6; v += step) {
    const py = Math.round(y(v)) + 0.5;
    g.beginPath(); g.moveTo(left, py); g.lineTo(w, py); g.stroke();
    const digits = Math.max(0, -Math.floor(Math.log10(step) + 1e-9));
    g.fillText(Math.abs(v) >= 1e6 ? v.toExponential(1) : (Math.abs(v) < step / 1e3 ? 0 : v).toLocaleString(lang === 'tr' ? 'tr-TR' : 'en-US', { minimumFractionDigits: Math.min(digits, 8), maximumFractionDigits: Math.min(digits, 8) }), left - 8, py);
  }
  const tick = [100, 200, 500, 1000, 2000, 5000, 10000, 30000, 60000, 120000, 300000, 600000, 1800000, 3600000, 14400000].find((k) => ((to - from) / k) * 74 < w - left) || 86400000;
  g.textAlign = 'center';
  for (let ms = Math.ceil(Math.max(0, from) / tick) * tick; ms <= to; ms += tick) {
    const px = Math.round(x(ms)) + 0.5;
    g.beginPath(); g.moveTo(px, 0); g.lineTo(px, h - (last ? 20 : 0)); g.stroke();
    if (last && px < w - 16 && px > left + 8) g.fillText(tick < 1000 ? (ms / 1000).toFixed(1) : clock(ms), px, h - 9);
  }
  g.save(); g.beginPath(); g.rect(left, 0, w - left, h); g.clip();
  const trace = (q, stroke, width) => { // lowest and highest per pixel, so spikes never vanish
    g.strokeStyle = stroke; g.lineWidth = width; g.lineJoin = 'round'; g.beginPath();
    let i = Math.max(0, first(q.t, from) - 1);
    const n = Math.min(q.t.length, first(q.t, to) + 1), dense = n - i > (w - left) * 2;
    // a pause much longer than the usual time between values is a gap, not a line
    const pause = Math.max(700, (to - from) / 25, (8 * (q.t.at(-1) - q.t[0])) / q.t.length);
    let pen = false, prev = 0;
    while (i < n) {
      const px = Math.round(x(q.t[i]));
      const gap = pen && q.t[i] - prev > pause;
      if (!dense) { const X = x(q.t[i]), Y = y(q.v[i]); pen && !gap ? g.lineTo(X, Y) : g.moveTo(X, Y); prev = q.t[i++]; pen = true; continue; }
      let a = q.v[i], b = a; const start = q.v[i];
      while (i < n && Math.round(x(q.t[i])) === px) { if (q.v[i] < a) a = q.v[i]; if (q.v[i] > b) b = q.v[i]; prev = q.t[i++]; }
      pen && !gap ? g.lineTo(px, y(start)) : g.moveTo(px, y(start));
      g.lineTo(px, y(a)); g.lineTo(px, y(b)); g.lineTo(px, y(q.v[i - 1])); pen = true;
    }
    g.stroke();
  };
  if (o) trace(o, ink.old, 1.5);
  trace(s, ink.pen, 2);
  g.lineWidth = 2; g.strokeStyle = ink.alarm;
  for (const e of r.events) if (e.ms >= from && e.ms <= to) { g.beginPath(); g.moveTo(x(e.ms), 0); g.lineTo(x(e.ms), h); g.stroke(); }
  let now = s.v.length - 1, then = -1;
  if (cursor !== null) {
    now = Math.min(s.t.length - 1, first(s.t, cursor));
    if (now > 0 && cursor - s.t[now - 1] < s.t[now] - cursor) now--;
    if (o) then = Math.min(o.t.length - 1, first(o.t, cursor));
    g.strokeStyle = ink.ink; g.lineWidth = 1; g.beginPath(); g.moveTo(x(cursor), 0); g.lineTo(x(cursor), h); g.stroke();
    if (then >= 0) { g.fillStyle = ink.old; g.beginPath(); g.arc(x(o.t[then]), y(o.v[then]), 4, 0, 7); g.fill(); }
    g.fillStyle = ink.pen; g.beginPath(); g.arc(x(s.t[now]), y(s.v[now]), 4.5, 0, 7); g.fill();
  }
  g.restore();
  out.textContent = nice(s.v[now], s);
  const rows = [t.max, t.avg, t.min].map((k, i) => [k, sums[0][i], sums[1]?.[i]]);
  dl.replaceChildren(...rows.flatMap(([k, a, b]) => { const dd = el('dd', '', nice(a, s)); if (b !== undefined) dd.append(' ', el('span', 'old', nice(b, s))); return [el('dt', '', k), dd]; }));
}

// ---- text
const log = $('log');
let stick = true, logTop = 0, seen = null;
const SHOW = 400;
function row(line) {
  const e = el('div', line.kind === '<' ? 'sent' : line.kind === '#' ? 'note' : line.event ? 'bad' : '');
  e.append(el('time', '', (line.ms / 1000).toFixed(3)), el('span', '', (line.kind === '<' ? '> ' : '') + line.text));
  e.onclick = () => at(line.ms, false);
  e._ms = line.ms;
  return e;
}
const match = (l) => !query || l.text.toLowerCase().includes(query);
function drawText(around) {
  const all = run().lines;
  if (around === undefined && !stick) return;
  let list;
  if (around !== undefined) { const i = first(all.map((l) => l.ms), around); list = (query ? all.filter(match) : all.slice(Math.max(0, i - SHOW / 2), i + SHOW / 2)).slice(0, 2000); }
  else { list = []; for (let i = all.length - 1; i >= 0 && list.length < SHOW; i--) if (match(all[i])) list.unshift(all[i]); }
  log.replaceChildren(...list.map(row));
  if (around === undefined) log.scrollTop = log.scrollHeight;
  else {
    const near = [...log.children].reduce((a, b) => (!a || Math.abs(b._ms - around) < Math.abs(a._ms - around) ? b : a), null);
    if (near) { near.classList.add('at'); log.scrollTop = near.offsetTop - log.offsetTop - log.clientHeight / 2; }
  }
}
log.addEventListener('scroll', () => { stick = log.scrollHeight - log.scrollTop - log.clientHeight < 30 && (view.follow || !!shown); });
function count() { $('count').textContent = t.found((query ? run().lines.filter(match).length : run().lines.length).toLocaleString(lang === 'tr' ? 'tr-TR' : 'en-US')); }
function at(ms, moveText = true) { // look at one moment
  cursor = ms;
  const [from, to] = range();
  if (view.span && (view.follow || ms < from || ms > to)) hold(ms < from || ms > to ? ms + view.span / 2 : to);
  stick = false;
  if (moveText) drawText(ms); else log.querySelectorAll('div').forEach((d) => d.classList.toggle('at', d._ms === ms));
  dirty = true;
}

// ---- moving through time
function hold(end) { view.follow = false; view.end = end; controls(); }
function follow() { view.follow = true; cursor = null; stick = true; seen = null; controls(); dirty = true; }
function controls() {
  $('follow').hidden = view.follow || !!shown;
  document.querySelectorAll('[data-span]').forEach((b) => { b.setAttribute('aria-pressed', +b.dataset.span * 1000 === view.span); if (!b.dataset.t) b.textContent = t.sec(+b.dataset.span); });
}
document.querySelectorAll('[data-span]').forEach((b) => (b.onclick = () => { const [, end] = range(); view.span = b.dataset.span * 1000; if (!view.follow) view.end = Math.max(end, view.span); store.set('span', view.span); controls(); dirty = true; }));
$('follow').onclick = follow;
const timeAt = (e) => { const c = e.target.closest('canvas'); if (!c) return null; const b = c.getBoundingClientRect(), [from, to] = range(); return from + ((e.clientX - b.left - 58) / (b.width - 58)) * (to - from); };
let drag = null;
$('lanes').addEventListener('pointerdown', (e) => { if (timeAt(e) === null) return; drag = { x: e.clientX, range: range(), w: e.target.clientWidth - 58, moved: false }; e.target.setPointerCapture(e.pointerId); });
$('lanes').addEventListener('pointermove', (e) => {
  if (drag) {
    const d = e.clientX - drag.x;
    if (Math.abs(d) > 4) drag.moved = true;
    if (drag.moved && view.span) { const [a, b] = drag.range; view.follow = false; view.end = b - (d / drag.w) * (b - a); controls(); dirty = true; }
    return;
  }
  const ms = timeAt(e);
  if (ms !== null && (view.follow === false || shown)) { cursor = ms; dirty = true; } else if (ms !== null) { cursor = ms; hover = true; dirty = true; }
});
let hover = false;
$('lanes').addEventListener('pointerleave', () => { if (hover) { cursor = null; hover = false; dirty = true; } });
$('lanes').addEventListener('pointerup', (e) => { const d = drag; drag = null; if (d && !d.moved) { hover = false; at(Math.max(0, timeAt(e))); } });
$('lanes').addEventListener('wheel', (e) => {
  const ms = timeAt(e);
  if (ms === null) return;
  e.preventDefault();
  const [from, to] = range(), k = Math.min(4, Math.max(0.25, Math.exp(e.deltaY * 0.0015))), span = Math.min(Math.max((to - from) * k, 200), Math.max(run().end * 1.2, 30000));
  if (view.follow && !shown) { view.span = span; } else { view.follow = false; view.end = ms + (to - ms) * (span / (to - from)); view.span = span; }
  controls(); dirty = true;
}, { passive: false });

// ---- runs
const title = (r) => { const d = new Date(r.start), same = d.toDateString() === new Date().toDateString(); return (r.label ? r.label + ', ' : '') + d.toLocaleString(lang === 'tr' ? 'tr-TR' : 'en-GB', same ? { hour: '2-digit', minute: '2-digit' } : { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }) + `, ${clock(r.seconds * 1000)}`; };
async function refresh() {
  runs = await get('/api/runs').catch(() => runs);
  const opt = (v, text) => { const o = el('option', '', text); o.value = v; return o; };
  const past = runs.filter((r) => r.name !== liveName);
  $('shown').replaceChildren(opt('', t.live), ...past.map((r) => opt(r.name, title(r))));
  $('other').replaceChildren(opt('', t.none), ...past.filter((r) => r.name !== shownName).map((r) => opt(r.name, title(r))));
  $('shown').value = shownName; $('other').value = otherName;
  const name = shownName || liveName, info = runs.find((r) => r.name === name);
  if (document.activeElement !== $('label')) $('label').value = info?.label || '';
  $('label').disabled = !name;
  $('csv').hidden = !name; $('csv').href = `/api/csv?key=${key}&name=${encodeURIComponent(name)}`;
}
async function load(name) { const r = new Run(); r.add(await get('/api/run', '&name=' + encodeURIComponent(name)), true); return r; }
async function show(name) {
  document.body.classList.add('loading');
  shown = name ? await load(name) : null; shownName = name;
  if (otherName === name) { other = null; otherName = ''; }
  cursor = null; stick = true; seen = null;
  if (shown) { view.span = 0; view.follow = false; } else { view.span = 30000; view.follow = true; }
  controls(); events(); count(); await refresh(); drawText(); dirty = true;
}
async function against(name) { other = name ? await load(name) : null; otherName = name; dirty = true; }
$('shown').onchange = (e) => show(e.target.value).catch(oops).finally(() => document.body.classList.remove('loading'));
$('other').onchange = (e) => against(e.target.value).catch(oops);
$('label').onchange = async (e) => {
  const old = shownName || liveName;
  try { const to = await post('/api/rename', { run: old, label: e.target.value }); if (shownName) shownName = to; else liveName = to; } catch (x) { oops(x); }
  e.target.blur(); refresh();
};
function events() {
  const box = $('events'), list = run().events.slice(-20);
  // one crash prints several lines: keep the first of each burst, unless a later one says more
  const kept = list.filter((e, i) => !(i && e.ms - list[i - 1].ms < 1500 && (e.event.en === list[i - 1].event.en || e.event.en.startsWith('The board restarted') || e.event.en === 'The program crashed.')));
  box.replaceChildren(...kept.reverse().map((e) => { const b = el('button'); b.append(el('time', '', clock(e.ms)), e.event[lang]); b.onclick = () => at(e.ms); return b; }));
}

// ---- status and controls
function oops(e) { const p = $('oops'); p.textContent = e.message || String(e); p.hidden = false; clearTimeout(oops.timer); oops.timer = setTimeout(() => (p.hidden = true), 6000); }
function drawStatus() {
  const s = status, free = s.state === 'free';
  $('board').textContent = s.board && s.state !== 'waiting' ? (s.demo ? { en: 'Pretend board', tr: 'Sahte kart' }[lang] : s.board) : 'boardlog';
  $('state').textContent = s.state === 'free' ? t.freed : typeof t[s.state] === 'function' ? t[s.state](s) : t[s.state] || '';
  $('free').textContent = free ? t.take : t.free;
  $('free').hidden = !(free || s.state === 'recording') || s.demo;
  $('new').hidden = !liveName;
  $('cmd').disabled = s.state !== 'recording';
  $('demo').hidden = s.demo;
  if (s.error) { $('oops').textContent = t.cant + s.error; $('oops').hidden = false; clearTimeout(oops.timer); }
  const empty = !live.lines.length && !shown && !runs.length;
  $('main').hidden = empty; $('empty').hidden = !empty;
  const n = s.state === 'busy' ? 3 : s.state === 'detecting' || s.state === 'recording' ? 2 : 1;
  $('emptyTitle').textContent = t['t' + n]; $('emptyText').textContent = t['x' + n];
  $('demo2').hidden = s.demo;
}
function speak() {
  t = T[lang]; document.documentElement.lang = lang; store.set('lang', lang);
  document.querySelectorAll('[data-t]').forEach((e) => (e.textContent = t[e.dataset.t]));
  $('lang').textContent = lang === 'tr' ? 'English' : 'Türkçe';
  $('find').placeholder = t.search; $('cmd').placeholder = t.cmd; $('label').placeholder = t.unnamed; $('label').ariaLabel = t.unnamed; $('find').ariaLabel = t.search; $('cmd').ariaLabel = t.cmd;
  const n = $('lanes'); if (n.querySelector('.nothing')) n.dataset.names = '?';
  drawStatus(); controls(); events(); count(); refresh(); dirty = true;
}
$('lang').onclick = () => { lang = lang === 'tr' ? 'en' : 'tr'; speak(); };
$('free').onclick = () => post('/api/free', { free: status.state !== 'free' }).catch(oops);
$('new').onclick = () => post('/api/new').catch(oops);
for (const id of ['demo', 'demo2']) $(id).onclick = () => { $('panel').hidden = true; shown = other = null; shownName = otherName = ''; follow(); post('/api/demo').catch(oops); };
$('settings').onclick = async () => {
  const p = $('panel'); p.hidden = !p.hidden; $('settings').setAttribute('aria-expanded', !p.hidden);
  if (p.hidden) return;
  const opt = (v, text) => { const o = el('option', '', text); o.value = v; return o; };
  const ports = await get('/api/ports').catch(() => []);
  $('port').replaceChildren(opt('', t.find), ...ports.map((x) => opt(x.name, [x.name, x.board].filter(Boolean).join(' '))));
  $('baud').replaceChildren(opt(0, t.find), ...[1200, 2400, 4800, 9600, 19200, 38400, 57600, 74880, 115200, 230400, 250000, 460800, 500000, 921600, 1000000, 1500000, 2000000].map((b) => opt(b, b)));
};
$('panel').onsubmit = (e) => { e.preventDefault(); post('/api/connect', { port: $('port').value, baud: +$('baud').value }).catch(oops); $('panel').hidden = true; $('settings').setAttribute('aria-expanded', false); };
$('send').onsubmit = async (e) => { e.preventDefault(); const i = $('cmd'); try { await post('/api/send', { text: i.value }); i.value = ''; } catch (x) { oops(x); } };
$('find').oninput = (e) => { query = e.target.value.trim().toLowerCase(); stick = true; drawText(cursor !== null && !stick ? cursor : undefined); count(); };
addEventListener('keydown', (e) => { if (e.key === 'Escape' && !shown) follow(); });

// ---- the stream
let dirty = true, fails = 0;
const src = new EventSource('/api/live?key=' + key);
src.addEventListener('newrun', () => { fails = 0; live = new Run(); liveName = ''; if (!shown) { cursor = null; seen = null; view.follow = true; events(); } drawStatus(); dirty = true; setTimeout(refresh, 300); });
src.addEventListener('status', (e) => { const old = status; status = JSON.parse(e.data); liveName = status.run; if (!status.error && old.error) $('oops').hidden = true; if (old.run !== status.run || old.demo !== status.demo) refresh().then(drawStatus); drawStatus(); });
src.addEventListener('lines', (e) => {
  const was = live.lines.length, before = live.events.length; live.add(JSON.parse(e.data));
  if (!was) drawStatus();
  if (!shown) { if (live.events.length !== before) events(); dirty = true; }
});
src.onopen = () => { fails = 0; $('oops').hidden = true; };
src.onerror = () => { if (++fails > 2) { $('oops').textContent = t.lost; $('oops').hidden = false; } };
let lastText = 0;
(function frame(now) {
  if (dirty && !$('main').hidden) {
    dirty = false; draw();
    if (now - lastText > 120 && seen !== run().lines.at(-1)) { lastText = now; seen = run().lines.at(-1); drawText(); count(); } else if (seen !== run().lines.at(-1)) dirty = true;
  }
  requestAnimationFrame(frame);
})(0);
new ResizeObserver(() => (dirty = true)).observe($('lanes'));
matchMedia('(prefers-color-scheme:dark)').addEventListener('change', () => (dirty = true));
{ const s = Number(store.get('span')); if (s) view.span = s; }
document.fonts?.ready.then(() => (dirty = true));
speak();
