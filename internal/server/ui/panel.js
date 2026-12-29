'use strict';
/* الشريط الجانبي: كل الأوامر السريعة بدون ما تطلع من اللعبة */
const P = { config: null, state: null, clips: [], page: 0, open: '', notice: 0 };
const PER = 4;

const row = (id, ic, title, sub, end, { cls = '', off = false, expands = false } = {}) =>
  `<button class="line ${cls}" data-row="${id}" ${off ? 'disabled' : ''} ${expands ? `aria-expanded="${P.open === id}"` : ''}>${icon(ic)}<span><b>${title}</b><small>${sub}</small></span>${end ? icon(end).replace('<svg', '<svg class="end"') : ''}</button>`;
const key = (n) => (P.config.hotkeys[n] ? `<kbd>${esc(P.config.hotkeys[n])}</kbd> - ` : '');
const seg = (name, opts) => `<div class="seg" role="group">${opts.map(([v, t]) => `<button data-set="${name}" data-val="${v}" class="${String(P.config[name]) === String(v) ? 'on' : ''}" aria-pressed="${String(P.config[name]) === String(v)}">${t}</button>`).join('')}</div>`;
const pick = (id, ic, title, sub, value) => `<div class="line ${value ? 'live' : ''}">${icon(ic)}<span><b>${title}</b><small>${sub}</small></span>
  <div class="pick" role="group" aria-label="${title}"><button class="btn icon" data-flip="${id}" aria-label="السابق">${icon('left')}</button><output>${value ? 'شغال' : 'مقفل'}</output><button class="btn icon" data-flip="${id}" aria-label="التالي">${icon('right')}</button></div></div>`;

function render() {
  const { config: c, state: s } = P, e = s.engine, rec = e.recording, on = e.state === 'running';
  const last = 'يحفظ آخر ' + length(c.replaySeconds);
  const status = e.paused ? 'الالتقاط موقف مؤقتًا' : e.state === 'error' ? 'الالتقاط ما اشتغل، نحاول من جديد' : e.state === 'waiting' ? 'ينتظر تفتح لعبة' : e.state === 'starting' ? 'يجهّز…' : '';
  const html = `
    <header class="p-head"><img src="icon.png" alt=""><b>لقطة</b>
      <button class="btn icon" data-go="settings" title="الإعدادات" aria-label="الإعدادات">${icon('gear')}</button>
      <button class="btn icon" data-close title="إغلاق" aria-label="إغلاق">${icon('x')}</button></header>
    <div class="p-body">
      ${row('library', 'all', 'المكتبة', P.clips.length ? count(P.clips.length) : 'المقاطع تطلع هنا', 'left')}
      ${strip()}
      <div class="p-sep"></div>
      ${row('record', rec ? 'stop' : 'rec', rec ? `يسجّل الآن <span class="num" data-clock>${clock(e.recSeconds)}</span>` : 'التسجيل', key('record') + (rec ? 'أوقف واحفظ' : 'ابدأ'), rec ? '' : 'play', { cls: rec ? 'rec' : '', off: e.paused && !rec })}
      ${row('replay', 'replay', 'الريبلاي الفوري', c.replayEnabled ? status || key('save') + last : 'مقفل', 'left', { cls: on && c.replayEnabled ? 'live' : '', expands: true })}
      ${P.open === 'replay' ? `<div class="more"><button class="btn main" data-act="save" ${on && c.replayEnabled && !s.saving ? '' : 'disabled'}>${icon('replay')} ${s.saving ? 'يحفظ…' : 'احفظ الآن'}</button>
        <div class="opt"><span>الريبلاي شغال</span><input type="checkbox" class="switch" role="switch" data-check="replayEnabled" aria-label="الريبلاي شغال" ${c.replayEnabled ? 'checked' : ''}></div>
        <label>مدة الكليب ${seg('replaySeconds', [[15, '15ث'], [30, '30ث'], [60, '1د'], [120, '2د'], [300, '5د'], [600, '10د']])}</label></div>` : ''}
      ${row('bookmark', 'mark', 'علامة على اللحظة', key('bookmark') + 'تلقاها على شريط الوقت', '', { off: !on })}
      ${row('pause', e.paused ? 'play' : 'pause', e.paused ? 'كمّل الالتقاط' : 'إيقاف مؤقت', key('pause') + (e.paused ? 'يرجع يسجّل' : 'ما ينسجل شيء لين تكمّله'), '')}
      ${row('quality', 'quality', 'الجودة', quality(), 'left', { expands: true })}
      ${P.open === 'quality' ? `<div class="more"><label>الدقة ${seg('resolution', [['native', 'الشاشة'], ['1440', '1440p'], ['1080', '1080p'], ['720', '720p']])}</label>
        <label>الفريمات ${seg('fps', [[30, '30'], [60, '60'], [120, '120']])}</label>
        <label>الجودة ${seg('quality', [['low', 'خفيفة'], ['medium', 'متوسطة'], ['high', 'عالية'], ['ultra', 'فائقة']])}</label></div>` : ''}
      <div class="p-sep"></div>
      ${pick('mic', 'mic', 'المايك', c.mic ? 'صوتك ينسجل' : 'صوتك ما ينسجل', c.mic)}
      ${pick('systemAudio', c.systemAudio ? 'vol' : 'mute', 'صوت الجهاز', 'اللعبة والمكالمات', c.systemAudio)}
    </div>
    <footer class="p-foot"><div class="p-sep"></div><div class="line">${icon('stats')}<span><b>استهلاك البرنامج</b><small data-usage></small></span></div></footer>`;
  if (html !== render.last) {
    const el = $('#panel'), f = document.activeElement, sel = f?.dataset?.row ? `[data-row="${f.dataset.row}"]` : f?.dataset?.set ? `[data-set="${f.dataset.set}"][data-val="${f.dataset.val}"]` : f?.dataset?.flip ? `[data-flip="${f.dataset.flip}"][aria-label="${f.getAttribute('aria-label')}"]` : null;
    const top = $('.p-body')?.scrollTop || 0;
    el.innerHTML = html;
    $('.p-body').scrollTop = top;
    if (sel) $(sel)?.focus();
    render.last = html;
  }
  const u = s.usage;
  $('[data-usage]').innerHTML = `المعالج <span class="nums">${u.appCpu.toFixed(1)}%</span> · الذاكرة <span class="nums">${Math.round(u.appRam / 1048576)} MB</span>${u.appGpu >= 0 ? ` · الكرت <span class="nums">${Math.round(u.appGpu)}%</span>` : ''}`;
}

function quality() {
  const c = P.config, e = P.state.engine;
  const res = c.resolution === 'native' ? (e.height ? e.height + 'p' : 'دقة الشاشة') : c.resolution + 'p';
  return `<span class="num">${res} · ${c.fps} fps</span> · ${{ low: 'خفيفة', medium: 'متوسطة', high: 'عالية', ultra: 'فائقة', custom: 'مخصصة' }[c.quality]}`;
}

function strip() {
  const pages = Math.max(1, Math.ceil(P.clips.length / PER));
  P.page = Math.min(P.page, pages - 1);
  const list = P.clips.slice(P.page * PER, P.page * PER + PER);
  return `<div class="strip"><button class="btn" data-page="-1" aria-label="الأحدث" ${P.page ? '' : 'disabled'}>${icon('left')}</button><div class="shots">${list.length ? list.map((c) => `<button class="shot" data-clip="${c.id}" title="${esc(c.title)}" aria-label="${esc(gameName(c.game))} ${clock(c.info.duration)}"><img src="/thumb/${c.id}?v=${c.modTime}" alt=""><span class="num">${clock(c.info.duration + 0.3)}</span></button>`).join('') : '<p>أول كليب تحفظه يطلع هنا</p>'}</div>
    <button class="btn" data-page="1" aria-label="الأقدم" ${P.page < pages - 1 ? '' : 'disabled'}>${icon('right')}</button></div>`;
}

const loadClips = async () => { const l = await attempt(() => api('GET', 'clips')); if (l) { P.clips = l; render(); } };
const save = async (patch) => { const c = await attempt(() => api('PATCH', 'config', patch)); if (c) P.config = c; render.last = ''; render(); };
const open = (view) => attempt(() => act('open', { View: view }));
const close = () => act('panel-close').catch(() => {});

document.addEventListener('click', (e) => {
  const b = e.target.closest('button, input');
  if (!b) return;
  const d = b.dataset;
  if ('close' in d) close();
  else if (d.go) open(d.go);
  else if (d.clip) open('clip:' + d.clip);
  else if (d.page) { P.page += +d.page; render(); }
  else if (d.set) save({ [d.set]: ['fps', 'replaySeconds'].includes(d.set) ? +d.val : d.val });
  else if (d.check) save({ [d.check]: b.checked });
  else if (d.flip) save({ [d.flip]: !P.config[d.flip] });
  else if (d.act) act(d.act).catch(() => {});
  else if (d.row === 'library') open('lib');
  else if (d.row === 'replay' || d.row === 'quality') { P.open = P.open === d.row ? '' : d.row; render(); }
  else if (d.row) act(d.row).catch(() => {});
});
document.addEventListener('error', (e) => e.target.tagName === 'IMG' && e.target.remove(), true);

document.addEventListener('keydown', (e) => {
  if (e.key === 'Escape') { e.preventDefault(); if (P.open) { P.open = ''; render(); } else close(); }
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    const rows = $$('.line:not(:disabled)').map((x) => (x.matches('button') ? x : $('button', x))).filter(Boolean);
    const i = rows.findIndex((x) => x === document.activeElement || x.parentElement.contains(document.activeElement) && x.closest('.pick'));
    rows[(i + (e.key === 'ArrowDown' ? 1 : -1) + rows.length) % rows.length]?.focus();
  }
});

document.addEventListener('visibilitychange', () => {
  if (document.hidden) return;
  P.open = ''; P.page = 0; render.last = '';
  enter();
  loadClips();
  api('GET', 'boot').then((b) => { P.config = b.config; render(); }).catch(() => {}); // يمكن تغيّرت من النافذة الكبيرة
});

function enter() { const p = $('#panel'); p.classList.remove('in'); void p.offsetWidth; p.classList.add('in'); }

(async () => {
  let b;
  try { b = await api('GET', 'boot'); } catch { document.body.innerHTML = '<div class="empty"><b>ما قدرت أتصل بالبرنامج</b></div>'; return; }
  P.config = b.config; P.state = b.state; P.notice = b.state.notice?.seq || 0;
  render(); enter();
  $('[data-row="library"]')?.focus();
  loadClips();
  live((st) => {
    const old = P.state;
    P.state = st;
    render();
    if (old.libRev !== st.libRev) loadClips();
    if (st.notice && st.notice.seq > P.notice) { P.notice = st.notice.seq; toast(st.notice.title, { sub: st.notice.body, bad: st.notice.kind === 2 && !st.engine.paused }); }
  });
})();
