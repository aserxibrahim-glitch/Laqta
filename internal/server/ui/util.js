'use strict';
const $ = (s, el = document) => el.querySelector(s);
const $$ = (s, el = document) => [...el.querySelectorAll(s)];
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

/** العربي هو الأصل، والإنجليزي من en.js */
let lang = 'ar';
const tr = (s) => (lang === 'en' ? EN[s] ?? s : s);
const locale = () => (lang === 'en' ? 'en-US' : 'ar-u-ca-gregory-nu-latn');
/** يرجع true لو تغيّرت اللغة، فتنرسم الصفحة من جديد */
function setLang(l) {
  const was = lang;
  lang = l === 'en' ? 'en' : 'ar';
  Object.assign(document.documentElement, { lang, dir: lang === 'en' ? 'ltr' : 'rtl' });
  document.title = tr('لقطة');
  $$('[data-tr]').forEach((e) => { e.textContent = tr(e.dataset.tr); });
  $$('[data-tr-title]').forEach((e) => { e.title = tr(e.dataset.trTitle); });
  $$('[data-tr-label]').forEach((e) => { e.setAttribute('aria-label', tr(e.dataset.trLabel)); });
  return was !== lang;
}

async function api(method, path, body) {
  const r = await fetch('/api/' + path, { method, headers: body ? { 'Content-Type': 'application/json' } : {}, body: body ? JSON.stringify(body) : undefined });
  const j = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(j.error || tr('صار خطأ، جرّب مرة ثانية'));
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
  if (s < 60) return s + tr(' ثانية');
  const m = s / 60;
  if (m === 1) return tr('دقيقة');
  if (m === 2) return tr('دقيقتين');
  return Number.isInteger(m) ? m + (m <= 10 ? tr(' دقائق') : tr(' دقيقة')) : clock(s) + tr(' دقيقة');
};
/** أقصر شكل للمدة، للأزرار الصغيرة */
const brief = (s) => (s === 0 ? tr('علامة') : s % 60 ? s + tr('ث') : s / 60 + tr('د'));
/** وصف الريبلاي: آخر دقيقة و 10ث بعدها */
const cap = (s) => s[0].toUpperCase() + s.slice(1);
const replayName = (r) => (r.seconds ? tr('آخر ') + length(r.seconds) : tr('من آخر علامة')) + (r.after ? ` ${tr('و')} ${brief(r.after)} ${tr('بعدها')}` : '');
const count = (n) => (n === 0 ? tr('ما فيه مقاطع') : n === 1 ? tr('مقطع واحد') : n === 2 ? tr('مقطعين') : n <= 10 ? n + tr(' مقاطع') : n + tr(' مقطع'));
const gameName = (g) => (g === 'Desktop' ? tr('سطح المكتب') : g || tr('بدون تصنيف'));
const KINDS = { replay: 'ريبلاي', recording: 'تسجيل', trim: 'مقصوص', export: 'مضغوط' }; // تُترجم عند العرض
const dayName = (d) => {
  const day = (x) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const diff = Math.round((day(new Date()) - day(d)) / 864e5);
  if (diff === 0) return tr('اليوم');
  if (diff === 1) return tr('أمس');
  const o = { day: 'numeric', month: 'long' };
  if (diff < 7) o.weekday = 'long';
  if (d.getFullYear() !== new Date().getFullYear()) o.year = 'numeric';
  return d.toLocaleDateString(locale(), o);
};
const timeName = (d) => d.toLocaleTimeString(locale(), { hour: 'numeric', minute: '2-digit' });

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
      <div class="row"><button class="btn main ${danger ? 'danger' : ''}" data-y>${esc(yes)}</button><button class="btn" data-n>${tr('إلغاء')}</button></div></div>`;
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

/** المساحة: من الحد اللي حطه المستخدم، أو من القرص لو بدون حد */
function storage(clips, c, st) {
  const used = clips.reduce((a, x) => a + (x.kind || !c.storageLimitGB ? x.size : 0), 0), free = Math.max(st.diskFree || 0, 0), limit = c.storageLimitGB * 1073741824;
  const total = limit || used + free, part = total ? Math.min(used / total, 1) : 0;
  return { part, low: limit ? part >= 0.9 : free < 10 * 1073741824, text: limit ? `<span class="num">${bytes(used)} / ${c.storageLimitGB} GB</span>` : `<span class="num">${bytes(used)}</span>`, free };
}
const meter = (m) => `<div class="gauge ${m.low ? 'low' : ''}"><span>${tr('مساحة المقاطع')}</span><b>${m.text}</b><i><u style="width:${(m.part * 100).toFixed(1)}%"></u></i><small>${tr('فاضي في القرص')} <span class="num">${bytes(m.free)}</span></small></div>`;

/** يلوّن الجزء الممتلي من السلايدر */
const fill = (el) => el.style.setProperty('--p', ((el.value - el.min) / (el.max - el.min)) * 100 + '%');
const fillAll = (root = document) => $$('input[type=range]', root).forEach(fill);
document.addEventListener('input', (e) => e.target.type === 'range' && fill(e.target));
