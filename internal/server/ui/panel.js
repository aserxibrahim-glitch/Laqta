'use strict';
/* الشريط الجانبي: كل الأوامر السريعة بدون ما تطلع من اللعبة */
const P = { config: null, state: null, clips: [], page: 0, open: '', notice: 0, drag: false, before: {} };
const PER = 4;

const row = (id, ic, title, sub, end, { cls = '', off = false, expands = false } = {}) =>
  `<button class="line ${cls}" data-row="${id}" ${off ? 'disabled' : ''} ${expands ? `aria-expanded="${P.open === id}"` : ''}>${icon(ic)}<span><b>${title}</b><small>${sub}</small></span>${end ? icon(end === 'left' && lang === 'en' ? 'right' : end).replace('<svg', '<svg class="end"') : ''}</button>`;
const key = (n) => (P.config.hotkeys[n] ? `<kbd>${esc(P.config.hotkeys[n])}</kbd> - ` : '');
const seg = (name, opts) => `<div class="seg" role="group">${opts.map(([v, t]) => `<button data-set="${name}" data-val="${v}" class="${String(P.config[name]) === String(v) ? 'on' : ''}" aria-pressed="${String(P.config[name]) === String(v)}">${t}</button>`).join('')}</div>`;
/** سطر في الخلّاط: الأيقونة تكتم، والشريط للمستوى */
const MIX = { system: ['vol', 'mute', 'systemVolume'], voice: ['chat', 'chatoff', 'voiceVolume'], mic: ['mic', 'micoff', 'micVolume'] };
const level = (id) => { const c = P.config; return (id === 'mic' ? c.mic : c.systemAudio) ? c[MIX[id][2]] : 0; };
const mix = (id, title) => {
  const n = level(id), [on, off, k] = MIX[id];
  return `<div class="mix ${n ? '' : 'off'}"><button class="btn icon" data-mute="${id}" aria-pressed="${!n}" title="${n ? tr('اكتمه') : tr('شغّله')}" aria-label="${title}: ${n ? tr('اكتمه') : tr('شغّله')}">${icon(n ? on : off)}</button>
    <label><b>${title}</b><input type="range" min="0" max="200" step="5" value="${n}" data-level="${id}" aria-label="${tr('المستوى')} ${title}"></label><output class="num">${n ? n + '%' : tr('مكتوم')}</output></div>`;
};
function setLevel(id, n) {
  const k = MIX[id][2], sw = id === 'mic' ? 'mic' : 'systemAudio', patch = {};
  if (n > 0) { patch[k] = n; if (!P.config[sw]) { patch[sw] = true; if (id === 'voice') patch.systemVolume = 0; if (id === 'system') patch.voiceVolume = 0; } }
  else if (id === 'mic') patch.mic = false; // المايك المكتوم ما ينفتح أصلًا
  else { P.before[id] = P.config[k]; patch[k] = 0; }
  return save(patch);
}

function render() {
  const { config: c, state: s } = P, e = s.engine, rec = e.recording, on = e.state === 'running';
  const first = c.replays[0], last = `${tr('يحفظ')} ${replayName(first)}`;
  const status = e.paused ? tr('الالتقاط موقف مؤقتًا') : e.state === 'error' ? tr('الالتقاط ما اشتغل، نحاول من جديد') : e.state === 'waiting' ? tr('ينتظر تفتح لعبة') : e.state === 'starting' ? tr('يجهّز…') : '';
  const html = `
    <header class="p-head"><img src="icon.png" alt=""><b>${tr('لقطة')}</b>
      <button class="btn icon" data-go="settings" title="${tr('الإعدادات')}" aria-label="${tr('الإعدادات')}">${icon('gear')}</button>
      <button class="btn icon" data-close title="${tr('إغلاق')}" aria-label="${tr('إغلاق')}">${icon('x')}</button></header>
    <div class="reel ${rec ? 'rec' : ''}" title="${tr('المحفوظ من آخر لحظات')}"><i></i></div>
    <div class="p-body">
      ${row('library', 'all', tr('المكتبة'), P.clips.length ? count(P.clips.length) : tr('المقاطع تطلع هنا'), 'left')}
      ${strip()}
      <div class="p-sep"></div>
      ${row('record', rec ? 'stop' : 'rec', rec ? `${tr('يسجّل الآن')} <span class="num" data-clock></span>` : tr('التسجيل'), key('record') + (rec ? tr('أوقف واحفظ') : tr('ابدأ')), rec ? '' : 'play', { cls: rec ? 'rec' : '', off: e.paused && !rec })}
      ${row('replay', 'replay', tr('الريبلاي الفوري'), c.replayEnabled ? status || key('save') + last : tr('مقفل'), 'left', { cls: on && c.replayEnabled ? 'live' : '', expands: true })}
      ${P.open === 'replay' ? `<div class="more"><div class="picks">${c.replays.map((r) => `<button class="btn main" data-act="save" data-slot="${r.id}" ${on && c.replayEnabled && !s.saving ? '' : 'disabled'}><span>${s.saving ? tr('يحفظ…') : cap(replayName(r))}</span>${c.hotkeys[r.id] ? `<kbd>${esc(c.hotkeys[r.id])}</kbd>` : ''}</button>`).join('')}</div>
        <div class="opt"><span>${tr('الريبلاي شغال')}</span><input type="checkbox" class="switch" role="switch" data-check="replayEnabled" aria-label="${tr('الريبلاي شغال')}" ${c.replayEnabled ? 'checked' : ''}></div>
        <button class="btn line" data-go="settings:keys">${tr('عدّل المدد والاختصارات')}</button></div>` : ''}
      ${row('bookmark', 'mark', tr('علامة على اللحظة'), key('bookmark') + tr('تلقاها على شريط الوقت'), '', { off: !on })}
      ${row('pause', e.paused ? 'play' : 'pause', e.paused ? tr('كمّل الالتقاط') : tr('إيقاف مؤقت'), key('pause') + (e.paused ? tr('يرجع يسجّل') : tr('ما ينسجل شيء لين تكمّله')), '')}
      ${row('quality', 'quality', tr('الجودة'), quality(), 'left', { expands: true })}
      ${P.open === 'quality' ? `<div class="more"><label>${tr('الدقة')} ${seg('resolution', [['native', tr('الشاشة')], ['1440', '1440p'], ['1080', '1080p'], ['720', '720p']])}</label>
        <label>${tr('الفريمات')} ${seg('fps', [[30, '30'], [60, '60'], [120, '120']])}</label>
        <label>${tr('الجودة')} ${seg('quality', [['low', tr('خفيفة')], ['medium', tr('متوسطة')], ['high', tr('عالية')], ['ultra', tr('فائقة')]])}</label></div>` : ''}
      <div class="p-sep"></div>
      <h2 class="p-title">${tr('الصوت في المقطع')}</h2>
      ${mix('system', tr('اللعبة'))}
      ${mix('voice', tr('ديسكورد'))}
      ${mix('mic', tr('المايك'))}
      ${e.voice === 'unsupported' ? `<p class="p-note">${tr('نسخة ويندوز عندك ما تدعم فصل صوت ديسكورد، فيمشي مع مستوى اللعبة.')}</p>` : ''}
    </div>
    <footer class="p-foot" data-foot></footer>`;
  if (html !== render.last && !P.drag) {
    const el = $('#panel'), f = document.activeElement, sel = f?.dataset?.row ? `[data-row="${f.dataset.row}"]` : f?.dataset?.set ? `[data-set="${f.dataset.set}"][data-val="${f.dataset.val}"]` : f?.dataset?.mute ? `[data-mute="${f.dataset.mute}"]` : f?.dataset?.level ? `[data-level="${f.dataset.level}"]` : null;
    const top = $('.p-body')?.scrollTop || 0;
    el.innerHTML = html;
    fillAll(el);
    $('.p-body').scrollTop = top;
    if (sel) $(sel)?.focus();
    render.last = html;
  }
  const u = s.usage, t = $('[data-clock]');
  if (t) t.textContent = clock(e.recSeconds); // لحاله، حتى ما نرسم الشريط كله كل ثانية
  const foot = `${meter(storage(P.clips, c, s))}<div class="stat"><span>${tr('الذاكرة')}</span><b>${Math.round(u.appRam / 1048576)} MB</b><span>${tr('المعالج')}</span><b>${u.appCpu.toFixed(1)}%</b>${u.appGpu >= 0 ? `<span>${tr('الكرت')}</span><b>${Math.round(u.appGpu)}%</b>` : ''}</div>`;
  if (foot !== $('[data-foot]').dataset.last) { $('[data-foot]').innerHTML = foot; $('[data-foot]').dataset.last = foot; }
  const reel = $('.reel i');
  if (reel) reel.style.width = Math.min(100, (e.buffered / c.replaySeconds) * 100) + '%';
}

function quality() {
  const c = P.config, e = P.state.engine;
  const res = c.resolution === 'native' ? (e.height ? e.height + 'p' : tr('دقة الشاشة')) : c.resolution + 'p';
  return `<span class="num">${res} · ${e.lite ? e.fps : c.fps} fps</span> · ${{ low: tr('خفيفة'), medium: tr('متوسطة'), high: tr('عالية'), ultra: tr('فائقة'), custom: tr('مخصصة') }[c.quality]}`;
}

function strip() {
  const pages = Math.max(1, Math.ceil(P.clips.length / PER));
  P.page = Math.min(P.page, pages - 1);
  const list = P.clips.slice(P.page * PER, P.page * PER + PER - (P.state.saving && !P.page ? 1 : 0));
  return `<div class="strip"><button class="btn" data-page="-1" aria-label="${tr('الأحدث')}" ${P.page ? '' : 'disabled'}>${icon('left')}</button><div class="shots">${P.state.saving && !P.page ? `<span class="shot soon" role="status" aria-label="${tr('جاري الحفظ')}"><i></i></span>` : ''}${list.length ? list.map((c) => `<button class="shot" data-clip="${c.id}" title="${esc(c.title)}" aria-label="${esc(gameName(c.game))} ${clock(c.info.duration)}"><img src="/thumb/${c.id}?s=800&v=${c.modTime}" alt=""><span class="num">${clock(c.info.duration + 0.3)}</span></button>`).join('') : `<p>${tr('أول كليب تحفظه يطلع هنا')}</p>`}</div>
    <button class="btn" data-page="1" aria-label="${tr('الأقدم')}" ${P.page < pages - 1 ? '' : 'disabled'}>${icon('right')}</button></div>`;
}

const loadClips = async () => { const l = await attempt(() => api('GET', 'clips')); if (l) { P.clips = l; render(); } };
const save = async (patch) => { const c = await attempt(() => api('PATCH', 'config', patch)); if (c) P.config = c; render.last = ''; render(); };
const open = (view) => attempt(() => act('open', { View: view }));
const close = () => act('panel-close').catch(() => {});

document.addEventListener('click', (e) => {
  const b = e.target.closest('button, input');
  if (!b || b.type === 'range') return;
  const d = b.dataset;
  if ('close' in d) close();
  else if (d.go) open(d.go);
  else if (d.clip) open('clip:' + d.clip);
  else if (d.page) { P.page += +d.page; render(); }
  else if (d.set) save({ [d.set]: d.set === 'fps' ? +d.val : d.val });
  else if (d.check) save({ [d.check]: b.checked });
  else if (d.mute) setLevel(d.mute, level(d.mute) ? 0 : P.config[MIX[d.mute][2]] || P.before[d.mute] || 100);
  else if (d.act) act(d.act, d.slot && { Slot: d.slot }).catch(() => {});
  else if (d.row === 'library') open('lib');
  else if (d.row === 'replay' || d.row === 'quality') { P.open = P.open === d.row ? '' : d.row; render(); }
  else if (d.row) act(d.row).catch(() => {});
});
document.addEventListener('input', (e) => { const d = e.target.dataset; if (d.level) { P.drag = true; e.target.closest('.mix').querySelector('output').textContent = +e.target.value ? e.target.value + '%' : tr('مكتوم'); } });
document.addEventListener('change', (e) => { const d = e.target.dataset; if (d.level) { P.drag = false; setLevel(d.level, +e.target.value); } });
document.addEventListener('error', (e) => e.target.tagName === 'IMG' && e.target.remove(), true);

document.addEventListener('keydown', (e) => {
  if (e.key === 'Escape') { e.preventDefault(); if (P.open) { P.open = ''; render(); } else close(); }
  if (e.target.type === 'range') return; // الأسهم تغيّر المستوى
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    const rows = $$('.line:not(:disabled), .mix').map((x) => (x.matches('button') ? x : $('button', x))).filter(Boolean);
    const i = rows.findIndex((x) => x === document.activeElement || x.parentElement.contains(document.activeElement) && x.closest('.mix'));
    rows[(i + (e.key === 'ArrowDown' ? 1 : -1) + rows.length) % rows.length]?.focus();
  }
});

document.addEventListener('visibilitychange', () => {
  if (document.hidden) return;
  P.open = ''; P.page = 0; render.last = '';
  enter();
  loadClips();
  api('GET', 'boot').then((b) => { P.config = b.config; setLang(b.config.language); render(); }).catch(() => {}); // يمكن تغيّرت من النافذة الكبيرة
});

function enter() { const p = $('#panel'); p.classList.remove('in'); void p.offsetWidth; p.classList.add('in'); }

(async () => {
  let b;
  try { b = await api('GET', 'boot'); } catch { document.body.innerHTML = `<div class="empty"><b>${tr('ما قدرت أتصل بالبرنامج')}</b></div>`; return; }
  P.config = b.config; setLang(b.config.language); P.state = b.state; P.notice = b.state.notice?.seq || 0;
  render(); enter();
  $('[data-row="library"]')?.focus();
  loadClips();
  live((st) => {
    const old = P.state;
    P.state = st;
    if (P.config.mic !== st.mic) P.config.mic = st.mic;
    render();
    if (old.libRev !== st.libRev) loadClips();
    if (st.notice && st.notice.seq > P.notice) { P.notice = st.notice.seq; if (st.notice.kind !== 3) toast(st.notice.title, { sub: st.notice.body, bad: st.notice.kind === 2 && !st.engine.paused }); }
  });
})();
