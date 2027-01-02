'use strict';
/* الحالة العامة، التنقل، شريط الالتقاط، والتحديث المباشر */
const S = { boot: null, config: null, state: null, clips: [], view: { name: 'lib', filter: 'all' }, waiting: new Map(), notice: 0, nav: 0 };

function go(name, arg) {
  const from = S.view.name;
  if (from === 'clip') Player.close();
  if (name === 'lib') S.view = { name, filter: arg ?? S.view.filter ?? 'all' };
  else S.view = { ...S.view, name, id: arg };
  if (S.state.engine.state === 'setup') return Setup.render();
  if (name === 'lib') { if (from !== 'clip') Lib.sel.clear(); Lib.render(); if (from === 'clip') $('#view').scrollTop = S.scroll || 0; else $('#view').scrollTop = 0; }
  else if (name === 'clip') { if (from === 'lib') S.scroll = $('#view').scrollTop; Player.open(arg); }
  else { Settings.render(); if (from !== 'settings') $('#view').scrollTop = 0; }
  return renderNav();
}

async function loadClips() {
  const list = await attempt(() => api('GET', 'clips'));
  if (!list) return;
  S.clips = list;
  renderNav(); renderUsage();
  if (S.view.name === 'lib' && S.state.engine.state !== 'setup') Lib.list();
}

function renderNav() {
  const games = new Map();
  for (const c of S.clips) games.set(c.game, (games.get(c.game) || 0) + 1);
  const live = S.state.folder;
  const item = (id, ic, label, n, isLive) => {
    const on = id === 'settings' ? S.view.name === 'settings' : S.view.name !== 'settings' && S.view.filter === id;
    return `<button class="nav ${on ? 'on' : ''} ${isLive ? 'live' : ''}" data-nav="${esc(id)}" ${on ? 'aria-current="page"' : ''} ${isLive ? tr('title="مفتوحة الآن"') : ''}>${icon(ic)}<span>${esc(label)}</span>${n === undefined ? '' : `<span class="num">${n}</span>`}</button>`;
  };
  const list = [...games].filter(([g]) => g && g !== 'Desktop').sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));
  $('#nav').innerHTML = item('all', 'all', tr('كل المقاطع'), S.clips.length) + item('fav', 'star', tr('المفضلة'), S.clips.filter((c) => c.fav).length) + item('settings', 'gear', tr('الإعدادات')) +
    `<h2>${tr('المجلدات')}</h2>` + item('g:Desktop', 'desktop', tr('سطح المكتب'), games.get('Desktop') || 0, live === 'Desktop') + list.map(([g, n]) => item('g:' + g, 'game', g, n, live === g)).join('') +
    (games.has('') ? item('g:', 'folder', tr('بدون تصنيف'), games.get('')) : '');
  $$('[data-nav]').forEach((b) => { b.onclick = () => (b.dataset.nav === 'settings' ? go('settings') : go('lib', b.dataset.nav)); });
}

function renderBar() {
  const e = S.state.engine, c = S.config, rec = e.recording, k = (n) => (c.hotkeys[n] ? `<kbd>${esc(c.hotkeys[n])}</kbd>` : '');
  const where = gameName(S.state.folder);
  const q = e.width ? `<span dir="ltr">${e.height}p ${e.fps}fps</span> · ${esc(e.pipeline)}` : '';
  let dot = '', title = '', sub = '';
  if (e.state === 'setup') { title = tr('باقي خطوة'); sub = tr('حمّل محرك الفيديو عشان يبدأ الالتقاط'); }
  else if (e.paused) { dot = 'warn'; title = rec ? tr('التسجيل موقف مؤقتًا') : tr('الالتقاط موقف مؤقتًا'); sub = tr('ما ينسجل شيء لين تكمّله'); }
  else if (e.state === 'error') { dot = 'warn'; title = tr('الالتقاط ما اشتغل، نحاول من جديد'); sub = esc(e.error); }
  else if (rec) { dot = 'rec'; title = `${tr('يسجّل الآن')} <span class="num">${clock(e.recSeconds)}</span>`; sub = `${esc(where)} · ${q}`; }
  else if (e.state === 'running') { dot = 'ok'; title = tr('الريبلاي شغال'); sub = `${esc(where)} · ${e.lite ? `<span dir="ltr">${e.height}p ${e.fps}fps</span> · ${tr('توفير لين تفتح لعبة')}` : q}`; }
  else if (e.state === 'locked') { title = tr('الشاشة مقفلة أو مطفية'); sub = tr('يرجع الالتقاط لحاله أول ما تشتغل'); }
  else if (e.state === 'waiting') { title = tr('ينتظر تفتح لعبة'); sub = tr('الريبلاي يبدأ لحاله مع أول لعبة'); }
  else if (e.state === 'off') { title = tr('الريبلاي مقفل'); sub = tr('تقدر تسجّل يدويًا، أو شغّله من الإعدادات'); }
  else { title = tr('يجهّز الالتقاط…'); sub = tr('يختار أخف طريقة لجهازك'); }
  const can = e.state === 'running' && c.replayEnabled && e.buffered > 0;
  const html = `<div class="status"><b><i class="dot ${dot}"></i><span>${title}</span></b><small title="${e.state === 'error' ? sub : ''}">${sub}</small></div>
    <button class="btn icon" data-a="bookmark" title="${tr('حط علامة')} ${esc(c.hotkeys.bookmark)}" aria-label="${tr('حط علامة')}" ${e.state === 'running' ? '' : 'disabled'}>${icon('mark')}</button>
    <button class="btn icon" data-a="pause" title="${e.paused ? tr('كمّل') : tr('إيقاف مؤقت')} ${esc(c.hotkeys.pause)}" aria-label="${e.paused ? tr('كمّل الالتقاط') : tr('إيقاف مؤقت')}" ${e.state === 'setup' ? 'disabled' : ''}>${icon(e.paused ? 'play' : 'pause')}</button>
    <button class="btn ${rec ? 'danger main' : 'line'}" data-a="record" ${e.state === 'setup' || (e.paused && !rec) ? 'disabled' : ''}>${icon(rec ? 'stop' : 'rec')} ${rec ? tr('أوقف واحفظ') : tr('ابدأ التسجيل')} ${k('record')}</button>
    <div class="saves" role="group" aria-label="${tr('احفظ ريبلاي')}">${c.replays.slice(0, 5).map((r, i) => `<button class="btn main" data-a="save" data-slot="${r.id}" title="${tr('احفظ')} ${replayName(r)}${c.hotkeys[r.id] ? ` (${esc(c.hotkeys[r.id])})` : ''}" aria-label="${tr('احفظ')} ${replayName(r)}" ${can && !S.state.saving ? '' : 'disabled'}>${i ? brief(r.seconds) : `${icon('replay')} ${S.state.saving ? tr('يحفظ…') : `${tr('احفظ')} ${r.seconds ? tr('آخر ') + length(r.seconds) : tr('من آخر علامة')}`}`}</button>`).join('')}</div>
    <div id="buffer" class="reel ${rec ? 'rec' : ''}"><i></i></div>`;
  const key = html.replace(/<span class="num">.*?<\/span>/, '');
  if (key !== renderBar.key) {
    const focus = document.activeElement?.closest?.('#bar [data-a]') && `[data-a="${document.activeElement.dataset.a}"]${document.activeElement.dataset.slot ? `[data-slot="${document.activeElement.dataset.slot}"]` : ''}`, w = $('#buffer i')?.style.width;
    $('#bar').innerHTML = html;
    if (w) $('#buffer i').style.width = w;
    renderBar.key = key;
    $$('#bar [data-a]').forEach((b) => { b.onclick = () => { b.disabled = b.dataset.a === 'save'; act(b.dataset.a, b.dataset.slot && { Slot: b.dataset.slot }).catch(() => {}).finally(() => { renderBar.key = ''; renderBar(); }); }; });
    if (focus) $(`#bar ${focus}`)?.focus();
  } else if (rec) { const n = $('#bar .status .num'); if (n) n.textContent = clock(e.recSeconds); }
  $('#buffer').title = tr('المحفوظ مؤقتًا: ') + Math.round(e.buffered) + tr(' من ') + c.replaySeconds + tr(' ثانية');
  requestAnimationFrame(() => { const i = $('#buffer i'); if (i) i.style.width = Math.min(100, (e.buffered / c.replaySeconds) * 100) + '%'; });
}

function renderUsage() {
  const u = S.state.usage, on = S.state.engine.state === 'running', p = (x) => (x < 0 ? tr('غير متاح') : Math.round(x) + '%');
  const full = storage(S.clips, S.config, S.state);
  $('#usage').innerHTML = `${meter(full)}
    <div class="stat"><span>${tr('الذاكرة')}</span><b>${Math.round(u.appRam / 1048576)} MB</b><span>${tr('المعالج')}</span><b>${on || u.appCpu ? u.appCpu.toFixed(1) + '%' : '0%'}</b><span>${tr('كرت الشاشة')}</span><b>${p(u.appGpu)}</b><span>${tr('مرمّز الفيديو')}</span><b>${p(u.encoder)}</b></div>`;
}

function renderJobs() {
  const jobs = S.state.jobs || [];
  $('#jobs').innerHTML = jobs.filter((j) => j.state === 'running').map((j) => `<div class="job"><div><b>${j.kind === 'export' ? tr('يضغط') : tr('يقص')}: ${esc(j.title)}</b><span class="num">${Math.round(j.progress * 100)}%</span><button data-c="${j.id}" aria-label="${tr('إلغاء')}">${icon('x')}</button></div><div class="meter"><i style="width:${j.progress * 100}%"></i></div></div>`).join('');
  $$('[data-c]').forEach((b) => { b.onclick = () => { S.waiting.delete(b.dataset.c); attempt(() => api('POST', `jobs/${b.dataset.c}/cancel`)); }; });
  for (const j of jobs) {
    if (j.state === 'running' || !S.waiting.has(j.id)) continue;
    const mode = S.waiting.get(j.id);
    S.waiting.delete(j.id);
    if (j.state === 'error') { toast(j.error, { bad: true }); continue; }
    loadClips().then(() => {
      if (mode === 'open') return go('clip', j.result);
      const show = { action: tr('افتحه'), run: () => go('clip', j.result) };
      return mode === 'export' ? toast(j.note === 'copied' ? tr('جاهز وبالحافظة، الصقه في ديسكورد') : tr('انضغط المقطع'), show) : toast(tr('انحفظ المقطع المقصوص'), show);
    });
  }
}

const Setup = {
  render() {
    const d = S.state.download, v = $('#view');
    v.innerHTML = `<div class="setup"><img src="icon.png" width="84" height="84" alt=""><h1>${tr('أهلًا بك في لقطة')}</h1>
      <p>${tr('باقي تحميل محرك الفيديو FFmpeg مرة وحدة، حجمه حوالي 110 ميجا. ينحمل من مصدره الرسمي ونتأكد من سلامته قبل ما يشتغل.')}</p>
      ${d.active ? `<div class="meter"><i style="width:${d.total > 0 ? (d.done / d.total) * 100 : 0}%"></i></div><p class="num" dir="ltr">${bytes(d.done)}${d.total > 0 ? ' / ' + bytes(d.total) : ''}</p>` : `${d.error ? `<p style="color:var(--red)">${esc(d.error)}</p>` : ''}<button class="btn main" data-dl>${d.error ? tr('جرّب مرة ثانية') : tr('حمّل وابدأ')}</button>`}
      <label class="tick"><input type="checkbox" data-auto ${S.config.autostart ? 'checked' : ''}><span>${tr('خله يشتغل مع بداية ويندوز')}</span></label></div>`;
    const b = $('[data-dl]', v);
    if (b) b.onclick = () => attempt(() => act('download'));
    $('[data-auto]', v).onchange = (e) => attempt(async () => { S.config = await api('PATCH', 'config', { autostart: e.target.checked }); });
  },
};

/** الشريط الجانبي طلب صفحة معيّنة */
function navigate(n) {
  if (!n || n.seq === S.nav || S.state.engine.state === 'setup') return;
  S.nav = n.seq;
  if (n.to.startsWith('settings')) { go('settings'); $(`[data-jump="${n.to.slice(9)}"]`)?.click(); }
  else if (n.to.startsWith('clip:')) loadClips().then(() => go('clip', n.to.slice(5)));
  else go('lib', 'all');
}

function onState(st) {
  const old = S.state;
  S.state = st;
  const setup = st.engine.state === 'setup';
  if (setup && JSON.stringify(old.download) !== JSON.stringify(st.download)) Setup.render();
  if (!setup && old.engine.state === 'setup') { S.view = { name: 'lib', filter: 'all' }; go('lib', 'all'); loadClips(); }
  if (st.mic !== S.config.mic) { S.config.mic = st.mic; if (S.view.name === 'settings') Settings.render(); } // انكتم بالاختصار
  renderBar(); renderUsage(); renderJobs();
  if (old.folder !== st.folder) renderNav();
  if (old.libRev !== st.libRev) loadClips();
  else if (old.saving !== st.saving && S.view.name === 'lib' && !Lib.sel.size) Lib.list();
  navigate(st.nav);
  const n = st.notice;
  if (n && n.seq > S.notice) { S.notice = n.seq; if (n.kind !== 3) toast(n.title, { sub: n.body, bad: n.kind === 2 && !st.engine.paused, ...(n.clip ? { action: tr('افتحه'), run: () => loadClips().then(() => go('clip', n.clip)) } : {}) }); }
}

document.addEventListener('keydown', (e) => {
  if (e.target.matches?.('input:not([type=range]):not([type=checkbox]), select, textarea') || !$('#modal').hidden) return;
  if (S.view.name === 'clip') { if (e.target.matches('button') && e.code === 'Space') e.target.blur(); return Player.key(e); }
  if (S.view.name === 'lib') {
    if (e.key === 'Delete' && Lib.sel.size) Lib.removeSelected();
    if (e.key === 'Escape' && Lib.sel.size) { Lib.sel.clear(); Lib.paint(); }
    if (e.ctrlKey && e.code === 'KeyA') { e.preventDefault(); Lib.filtered().forEach((c) => Lib.sel.add(c.id)); Lib.paint(); }
  }
});

(async () => {
  try {
    S.boot = await api('GET', 'boot');
  } catch { document.body.innerHTML = `<div class="empty"><b>${tr('ما قدرت أتصل بالبرنامج')}</b><span>${tr('سكّر النافذة وافتحها من أيقونة شريط المهام.')}</span></div>`; return; }
  S.config = S.boot.config; setLang(S.config.language); S.state = S.boot.state; S.notice = S.state.notice?.seq || 0;
  renderBar(); renderUsage(); go('lib', 'all');
  if (S.state.engine.state !== 'setup') await loadClips();
  navigate(S.state.nav);
  S.stop = live(onState);
})();
