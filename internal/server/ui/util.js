'use strict';
const $ = (s, el = document) => el.querySelector(s);
const $$ = (s, el = document) => [...el.querySelectorAll(s)];
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

async function api(method, path, body) {
  const r = await fetch('/api/' + path, { method, headers: body ? { 'Content-Type': 'application/json' } : {}, body: body ? JSON.stringify(body) : undefined });
  const j = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(j.error || 'صار خطأ، جرّب مرة ثانية');
  return j;
}
const act = (name, body) => api('POST', 'action/' + name, body);
/** ينفذ ويعرض الخطأ للمستخدم لو صار */
const attempt = async (fn) => { try { return await fn(); } catch (e) { toast(e.message, { bad: true }); return undefined; } };

const clock = (s) => {
  s = Math.max(0, s || 0);
  const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60, x = String(Math.floor(s % 60)).padStart(2, '0');
  return h ? `${h}:${String(m).padStart(2, '0')}:${x}` : `${m}:${x}`;
};
const clockMs = (s) => clock(s) + '.' + Math.floor((Math.max(0, s) % 1) * 10);
const bytes = (b) => (b >= 1e9 ? (b / 1073741824).toFixed(1) + ' GB' : b >= 1e8 ? Math.round(b / 1048576) + ' MB' : (b / 1048576).toFixed(1) + ' MB');
const length = (s) => {
  if (s < 60) return s + ' ثانية';
  const m = s / 60;
  if (m === 1) return 'دقيقة';
  if (m === 2) return 'دقيقتين';
  return Number.isInteger(m) ? m + (m <= 10 ? ' دقائق' : ' دقيقة') : clock(s) + ' دقيقة';
};
const count = (n) => (n === 0 ? 'ما فيه مقاطع' : n === 1 ? 'مقطع واحد' : n === 2 ? 'مقطعين' : n <= 10 ? n + ' مقاطع' : n + ' مقطع');
const gameName = (g) => (g === 'Desktop' ? 'سطح المكتب' : g || 'بدون تصنيف');
const KINDS = { replay: 'ريبلاي', recording: 'تسجيل', trim: 'مقصوص', export: 'مضغوط' };
const dayName = (d) => {
  const day = (x) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const diff = Math.round((day(new Date()) - day(d)) / 864e5);
  if (diff === 0) return 'اليوم';
  if (diff === 1) return 'أمس';
  const o = { day: 'numeric', month: 'long' };
  if (diff < 7) o.weekday = 'long';
  if (d.getFullYear() !== new Date().getFullYear()) o.year = 'numeric';
  return d.toLocaleDateString('ar-u-ca-gregory-nu-latn', o);
};
const timeName = (d) => d.toLocaleTimeString('ar-u-nu-latn', { hour: 'numeric', minute: '2-digit' });

function toast(text, { bad = false, sub = '', action, run } = {}) {
  const el = document.createElement('div');
  el.className = 'toast' + (bad ? ' bad' : '');
  el.innerHTML = `<span>${esc(text)}${sub ? ` <small>${esc(sub)}</small>` : ''}</span>`;
  if (action) {
    const b = document.createElement('button');
    b.textContent = action;
    b.onclick = () => { el.remove(); run(); };
    el.append(b);
  }
  $('#toasts').append(el);
  while ($('#toasts').children.length > 3) $('#toasts').firstChild.remove();
  setTimeout(() => el.remove(), bad ? 6000 : 4000);
}

function confirmBox({ title, text, yes, danger = true }) {
  return new Promise((done) => {
    const m = $('#modal'), before = document.activeElement;
    m.innerHTML = `<div class="box" role="alertdialog" aria-modal="true" aria-labelledby="mt"><h2 id="mt">${esc(title)}</h2><p>${esc(text)}</p>
      <div class="row"><button class="btn main ${danger ? 'danger' : ''}" data-y>${esc(yes)}</button><button class="btn" data-n>إلغاء</button></div></div>`;
    m.hidden = false;
    const close = (v) => { m.hidden = true; m.innerHTML = ''; document.removeEventListener('keydown', key, true); before?.focus?.(); done(v); };
    const key = (e) => {
      if (e.key === 'Escape') { e.stopPropagation(); close(false); }
      if (e.key === 'Tab') { e.preventDefault(); (document.activeElement === $('[data-y]', m) ? $('[data-n]', m) : $('[data-y]', m)).focus(); }
      else if (e.key !== 'Enter') e.stopPropagation();
    };
    document.addEventListener('keydown', key, true);
    $('[data-y]', m).onclick = () => close(true);
    $('[data-n]', m).onclick = () => close(false);
    m.onclick = (e) => { if (e.target === m) close(false); };
    $('[data-y]', m).focus();
  });
}

/** تحديث مباشر من المحرك. يوقف لحاله والنافذة مخفية أو مصغّرة، فما يستهلك شيء. */
function live(onState) {
  let es = null, retry = 0;
  const stop = () => { clearTimeout(retry); es?.close(); es = null; };
  const start = () => {
    if (es || document.hidden) return;
    es = new EventSource('/api/events');
    es.onmessage = (m) => onState(JSON.parse(m.data));
    es.onerror = () => { if (es?.readyState === EventSource.CLOSED) { stop(); retry = setTimeout(start, 1500); } };
  };
  document.addEventListener('visibilitychange', () => (document.hidden ? stop() : start()));
  start();
  return stop;
}
