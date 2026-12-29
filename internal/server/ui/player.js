'use strict';
/* صفحة المقطع: التشغيل، القص، التقييم، والمشاركة */
const Player = {
  open(id) {
    this.close();
    const c = S.clips.find((x) => x.id === id);
    if (!c) return go('lib');
    Object.assign(this, { c, a: 0, b: c.info.duration || 0, wave: null, raf: 0 });
    const i = c.info, v = $('#view');
    v.innerHTML = `<div class="clip-head">
        <button class="btn icon" data-back title="${tr('رجوع')}" aria-label="${tr('رجوع')}">${icon(lang === 'en' ? 'left' : 'back')}</button>
        <input data-title value="${esc(c.title)}" aria-label="${tr('اسم المقطع')}" spellcheck="false" maxlength="60">
        <button class="btn icon" data-fav title="${tr('المفضلة')}" aria-label="${tr('المفضلة')}">${icon('star')}</button>
        <button class="btn danger" data-del>${icon('trash')} ${tr('حذف')}</button></div>
      <div class="clip"><div>
        <div class="stage"><video src="/media/${c.id}" preload="auto"></video></div>
        <div class="controls">
          <button class="btn icon" data-play title="${tr('تشغيل (مسافة)')}" aria-label="${tr('تشغيل')}">${icon('play')}</button>
          <span class="time num"><b data-now>0:00.0</b> <span>/ ${clockMs(i.duration)}</span></span>
          <select class="field" data-speed aria-label="${tr('السرعة')}"><option value="0.25">0.25x</option><option value="0.5">0.5x</option><option value="1" selected>1x</option><option value="2">2x</option></select>
          <button class="btn icon" data-mute aria-label="${tr('كتم الصوت')}">${icon('vol')}</button>
          <input type="range" min="0" max="1" step="0.02" data-vol aria-label="${tr('مستوى الصوت')}">
          <button class="btn icon" data-full title="${tr('ملء الشاشة (F)')}" aria-label="${tr('ملء الشاشة')}">${icon('full')}</button></div>
        <div class="tl-wrap"><div class="timeline" data-tl>
          <canvas></canvas><div class="cut" data-ca></div><div class="cut" data-cb></div><div class="keep" data-keep></div>
          <div class="grip a" data-ga tabindex="0" role="slider" aria-label="${tr('بداية القص')}"></div>
          <div class="grip b" data-gb tabindex="0" role="slider" aria-label="${tr('نهاية القص')}"></div>
          <div data-marks></div><div class="head" data-head></div></div></div>
        <div class="hint" data-hint></div>
      </div>
      <aside>
        <div class="panel"><h3>${tr('قص المقطع')}</h3><p data-range></p>
          <label class="tick"><input type="checkbox" data-precise><span>${tr('قص دقيق بالفريم')}<small>${tr('أبطأ شوي لأنه يعيد الترميز. بدونه القص فوري وبنفس الجودة.')}</small></span></label>
          <button class="btn main" data-cutnew>${icon('cut')} ${tr('احفظ كمقطع جديد')}</button>
          <button class="btn line" data-cutrep>${tr('قص واستبدل الأصل')}</button></div>
        <div class="panel"><h3>${tr('مشاركة بحجم محدد')}</h3><p>${tr('يضغط الجزء المختار ويحطه بالحافظة، بعدها Ctrl+V في ديسكورد.')}</p>
          <div class="row"><button class="btn" data-mb="10"><span dir="ltr">10 MB</span></button><button class="btn" data-mb="25"><span dir="ltr">25 MB</span></button><button class="btn" data-mb="50"><span dir="ltr">50 MB</span></button></div>
          <div class="row"><button class="btn" data-copy>${icon('copy')} ${tr('انسخ الملف')}</button><button class="btn" data-reveal>${icon('folder')} ${tr('مكانه')}</button></div></div>
        <div class="panel"><h3>${tr('التقييم')}</h3><div class="rate" data-rate role="group" aria-label="${tr('التقييم')}"></div>
          <dl class="facts"><dt>${tr('اللعبة')}</dt><dd><button class="chip" data-move title="${tr('انقل لمجلد ثاني')}">${esc(gameName(c.game))}</button></dd>
            <dt>${tr('التاريخ')}</dt><dd>${esc(dayName(new Date(c.created)))}${tr('،')} ${timeName(new Date(c.created))}</dd>
            <dt>${tr('الجودة')}</dt><dd dir="ltr">${i.width}×${i.height} · ${Math.round(i.fps)} fps</dd>
            <dt>${tr('الترميز')}</dt><dd dir="ltr">${esc({ h264: 'H.264', hevc: 'HEVC', av1: 'AV1' }[i.codec] || i.codec)}</dd>
            <dt>${tr('الحجم')}</dt><dd dir="ltr">${bytes(c.size)}</dd></dl></div>
      </aside></div>`;
    this.bind();
    this.paint();
    this.rate();
    v.scrollTop = 0;
    this.loadWave();
  },

  get video() { return $('.stage video'); },

  /** يفصل الفيديو حتى ويندوز يسمح بحذف الملف أو تغيير اسمه */
  close() {
    cancelAnimationFrame(this.raf);
    this.ro?.disconnect();
    const v = this.video;
    if (v) { v.pause(); v.removeAttribute('src'); v.load(); }
    this.c = null;
  },

  bind() {
    const v = this.video, on = (s, fn, ev = 'click') => { $(s).addEventListener(ev, fn); }, c = this.c;
    on('[data-back]', () => go('lib'));
    on('[data-play]', () => this.toggle());
    v.onclick = () => this.toggle();
    v.ondblclick = () => this.full();
    v.onplay = v.onpause = () => { $('[data-play]').innerHTML = icon(v.paused ? 'play' : 'pause'); };
    v.onerror = () => { if (this.c) toast(tr('ما قدرت أشغّل المقطع هنا، جرّب تفتحه من مكانه'), { bad: true }); };
    v.onloadedmetadata = () => { if (!this.c) return; if (Math.abs(v.duration - this.c.info.duration) < 1 && this.b === this.c.info.duration) { this.b = v.duration; } this.dur = v.duration; this.paint(); };
    let vol = 0.8;
    try { vol = +(localStorage.getItem('vol') ?? 0.8); } catch { /* غير متاح */ }
    v.volume = vol; $('[data-vol]').value = vol; fill($('[data-vol]'));
    on('[data-vol]', (e) => { v.volume = +e.target.value; v.muted = false; this.mute(); try { localStorage.setItem('vol', v.volume); } catch { /* غير متاح */ } }, 'input');
    on('[data-mute]', () => { v.muted = !v.muted; this.mute(); });
    on('[data-speed]', (e) => { v.playbackRate = +e.target.value; e.target.blur(); }, 'change');
    on('[data-full]', () => this.full());
    on('[data-title]', (e) => { if (e.key === 'Enter') e.target.blur(); if (e.key === 'Escape') { e.target.value = c.title; e.target.blur(); } e.stopPropagation(); }, 'keydown');
    on('[data-title]', (e) => { const t = e.target.value.trim(); if (t && t !== c.title) this.edit({ title: t }); else e.target.value = c.title; }, 'change');
    on('[data-fav]', () => this.edit({ fav: !this.c.fav }));
    on('[data-del]', () => this.remove());
    on('[data-cutnew]', () => this.trim(false));
    on('[data-cutrep]', () => this.trim(true));
    on('[data-copy]', () => attempt(async () => { await api('POST', `clips/${this.c.id}/copy`); toast(tr('انتسخ الملف، الصقه وين تبي')); }));
    on('[data-reveal]', () => attempt(() => api('POST', `clips/${this.c.id}/reveal`)));
    on('[data-move]', () => this.move());
    $$('[data-mb]').forEach((b) => { b.onclick = () => this.export(+b.dataset.mb); });

    const tl = $('[data-tl]');
    const at = (e) => { const r = tl.getBoundingClientRect(); return Math.min(Math.max((e.clientX - r.left) / r.width, 0), 1) * this.dur0(); };
    tl.onpointerdown = (e) => {
      if (e.target.closest('.mark')) return;
      const grip = e.target.closest('.grip');
      const mode = grip ? (grip.dataset.ga !== undefined ? 'a' : 'b') : 'seek';
      const wasPlaying = !v.paused;
      if (mode !== 'seek') v.pause();
      tl.setPointerCapture(e.pointerId);
      const move = (ev) => (mode === 'seek' ? this.seek(at(ev)) : this.setTrim(mode, at(ev)));
      move(e);
      tl.onpointermove = move;
      tl.onpointerup = tl.onpointercancel = () => { tl.onpointermove = tl.onpointerup = tl.onpointercancel = null; if (wasPlaying && mode !== 'seek') { this.seek(this.a); v.play().catch(() => {}); } };
    };
    for (const k of ['a', 'b']) on(`[data-g${k}]`, (e) => {
      const d = { ArrowLeft: -0.1, ArrowRight: 0.1 }[e.key];
      if (d) { e.preventDefault(); e.stopPropagation(); this.setTrim(k, this[k] + d * (e.shiftKey ? 10 : 1)); }
    }, 'keydown');
    this.ro = new ResizeObserver(() => this.draw());
    this.ro.observe(tl);
    const loop = () => {
      if (!this.c) return;
      if (!v.paused && this.trimmed() && v.currentTime >= this.b) v.currentTime = this.a;
      $('[data-head]').style.left = (v.currentTime / this.dur0()) * 100 + '%';
      $('[data-now]').textContent = clockMs(v.currentTime);
      this.raf = requestAnimationFrame(loop);
    };
    loop();
  },

  dur0() { return this.dur || this.c.info.duration || 1; },
  trimmed() { return this.a > 0.05 || this.b < this.dur0() - 0.05; },
  toggle() { const v = this.video; if (v.paused) { if (v.currentTime >= this.b - 0.05 || v.currentTime < this.a - 0.05) v.currentTime = this.a; v.play().catch(() => {}); } else v.pause(); },
  seek(t) { this.video.currentTime = Math.min(Math.max(t, 0), this.dur0()); },
  mute() { const v = this.video; $('[data-mute]').innerHTML = icon(v.muted || !v.volume ? 'mute' : 'vol'); },
  full() { if (document.fullscreenElement) document.exitFullscreen(); else $('.stage').requestFullscreen?.(); },

  setTrim(k, t) {
    const gap = 0.5, d = this.dur0();
    if (k === 'a') this.a = Math.min(Math.max(t, 0), this.b - gap); else this.b = Math.max(Math.min(t, d), this.a + gap);
    this.a = Math.max(this.a, 0); this.b = Math.min(this.b, d);
    this.seek(this[k]);
    this.paint();
  },
  setRange(a, b, at) { this.a = Math.max(a, 0); this.b = Math.min(b, this.dur0()); this.seek(at ?? this.a); this.paint(); this.video.play().catch(() => {}); },

  paint() {
    const d = this.dur0(), A = (this.a / d) * 100, B = (this.b / d) * 100;
    $('[data-ca]').style.cssText = `left:0;width:${A}%`;
    $('[data-cb]').style.cssText = `left:${B}%;right:0`;
    $('[data-keep]').style.cssText = `left:${A}%;width:${B - A}%`;
    $('[data-ga]').style.left = A + '%'; $('[data-gb]').style.left = B + '%';
    for (const k of ['a', 'b']) { const g = $(`[data-g${k}]`); g.setAttribute('aria-valuemin', 0); g.setAttribute('aria-valuemax', d.toFixed(1)); g.setAttribute('aria-valuenow', this[k].toFixed(1)); }
    const t = this.trimmed();
    $('[data-range]').innerHTML = t ? `${tr('من')} <span class="num">${clockMs(this.a)}</span> ${tr('إلى')} <span class="num">${clockMs(this.b)}</span>${tr('، المدة')} <span class="num">${clockMs(this.b - this.a)}</span>` : tr('اسحب الطرفين الأزرق على شريط الوقت، أو اضغط I للبداية و O للنهاية.');
    $('[data-cutnew]').disabled = $('[data-cutrep]').disabled = !t;
    $('[data-fav]').style.color = this.c.fav ? 'var(--blue)' : '';
    $('[data-fav] svg').style.fill = this.c.fav ? 'currentColor' : 'none';
    $('[data-marks]').innerHTML = (this.c.markers || []).map((m) => `<button class="mark" style="left:${(m / d) * 100}%" data-m="${m}" title="${tr('علامة')} ${clock(m)}" aria-label="${tr('علامة')} ${clock(m)}">${icon('flag')}</button>`).join('');
    $$('.mark').forEach((b) => { b.onclick = () => this.seek(Math.max(+b.dataset.m - 1, 0)); });
    this.hint();
    this.draw();
  },

  hint() {
    const h = this.wave?.highlights || [], el = $('[data-hint]');
    let html = '';
    if (h.length) html += `<span>${tr('لحظات حماسية من الصوت:')}</span>` + h.map((x, n) => `<button class="chip" data-h="${n}">${icon('bolt')}<span class="num">${clock(x.at)}</span></button>`).join('');
    if (this.trimmed()) html += `<button class="chip" data-reset>${tr('رجّع المقطع كامل')}</button>`;
    el.innerHTML = html;
    $$('[data-h]', el).forEach((b) => { b.onclick = () => { const x = h[+b.dataset.h]; this.setRange(x.start, x.end); }; });
    const r = $('[data-reset]', el);
    if (r) r.onclick = () => { this.a = 0; this.b = this.dur0(); this.paint(); };
  },

  async loadWave() {
    const id = this.c.id;
    try { const w = await api('GET', `clips/${id}/wave`); if (this.c?.id === id) { this.wave = w; this.hint(); this.draw(); } } catch { /* بدون صوت */ }
  },

  draw() {
    const cv = $('[data-tl] canvas');
    if (!cv) return;
    const r = cv.getBoundingClientRect(), k = devicePixelRatio || 1, g = cv.getContext('2d');
    cv.width = r.width * k; cv.height = r.height * k;
    const p = this.wave?.peaks || [];
    g.fillStyle = '#3d6483';
    const n = Math.max(1, Math.floor(r.width / 4));
    for (let x = 0; x < n; x++) {
      let m = 0;
      const s = Math.floor((x / n) * p.length), e = Math.max(s + 1, Math.floor(((x + 1) / n) * p.length));
      for (let j = s; j < e && j < p.length; j++) m = Math.max(m, p[j]);
      const h = Math.max(2, Math.sqrt(m) * (r.height - 18)) * k;
      g.fillRect(x * 4 * k, (cv.height - h) / 2, 2.4 * k, h);
    }
  },

  rate() {
    const el = $('[data-rate]');
    el.innerHTML = [1, 2, 3, 4, 5].map((n) => `<button data-r="${n}" class="${n <= (this.c.rating || 0) ? 'on' : ''}" aria-label="${n} ${tr('من 5')}">${icon('star')}</button>`).join('');
    $$('button', el).forEach((b) => { b.onclick = () => this.edit({ rating: +b.dataset.r === this.c.rating ? 0 : +b.dataset.r }); });
  },

  edit(patch) {
    return attempt(async () => {
      const old = this.c, n = await api('PATCH', 'clips/' + old.id, patch);
      Object.assign(S.clips.find((x) => x.id === old.id) || {}, n);
      if (n.id !== old.id) { S.view.id = n.id; await loadClips(); go('clip', n.id); toast(patch.game ? tr('انتقل المقطع') : tr('تغيّر الاسم')); return; }
      this.c = S.clips.find((x) => x.id === n.id);
      this.rate(); this.paint(); renderNav();
    });
  },

  move() {
    const b = $('[data-move]'), s = document.createElement('select');
    s.className = 'field';
    s.innerHTML = [...new Set([...S.clips.map((c) => c.game), 'Desktop'])].filter(Boolean).map((g) => `<option value="${esc(g)}" ${g === this.c.game ? 'selected' : ''}>${esc(gameName(g))}</option>`).join('');
    s.onchange = () => this.edit({ game: s.value });
    s.onblur = () => { if (s.isConnected) s.replaceWith(b); };
    b.replaceWith(s); s.focus();
  },

  async remove() {
    const c = this.c;
    if (!await confirmBox({ title: tr('تحذف المقطع؟'), text: `${c.title} ${tr('ينتقل لسلة المحذوفات، وتقدر ترجعه منها.')}`, yes: tr('احذف') })) return;
    this.close();
    await attempt(async () => { await api('DELETE', 'clips/' + c.id); toast(tr('انتقل لسلة المحذوفات')); });
    await loadClips();
    go('lib');
  },

  async trim(replace) {
    const { c, a, b } = this;
    if (replace && !await confirmBox({ title: tr('تستبدل الأصل؟'), text: `${tr('يبقى الجزء المختار فقط (')}${clockMs(b - a)}${tr(')، والأصل ينتقل لسلة المحذوفات.')}`, yes: tr('استبدل') })) return;
    const precise = $('[data-precise]').checked;
    if (replace) this.close();
    const r = await attempt(() => api('POST', `clips/${c.id}/trim`, { Start: a, End: b, Precise: precise, Replace: replace }));
    if (r) S.waiting.set(r.job, replace ? 'open' : 'offer');
    if (replace) go('lib');
  },

  async export(mb) {
    const r = await attempt(() => api('POST', `clips/${this.c.id}/export`, { Start: this.a, End: this.b, SizeMB: mb }));
    if (r) S.waiting.set(r.job, 'export');
  },

  key(e) {
    const v = this.video;
    if (!v) return;
    const step = e.shiftKey ? 1 / (this.c.info.fps || 60) : 5;
    const map = {
      Space: () => this.toggle(), ArrowRight: () => this.seek(v.currentTime + step), ArrowLeft: () => this.seek(v.currentTime - step),
      KeyI: () => this.setTrim('a', v.currentTime), KeyO: () => this.setTrim('b', v.currentTime), KeyF: () => this.full(),
      KeyM: () => { v.muted = !v.muted; this.mute(); }, Delete: () => this.remove(), Escape: () => { if (!document.fullscreenElement) go('lib'); },
    };
    if (map[e.code]) { e.preventDefault(); map[e.code](); }
  },
};
