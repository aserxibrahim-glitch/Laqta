'use strict';
/* مكتبة المقاطع: الفلاتر، الشبكة، التحديد المتعدد */
const Lib = {
  q: '', sort: 'new', kind: '', date: '', day: '', len: '', sel: new Set(), last: null,

  /** فلتر التاريخ: كم يوم مرّ على المقطع بتوقيت الجهاز */
  inDate(c) {
    if (!this.date) return true;
    const d = new Date(c.created), start = (x) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
    if (this.date === 'day') return !this.day || start(d) === start(new Date(this.day + 'T00:00'));
    const days = Math.round((start(new Date()) - start(d)) / 864e5);
    return { today: days === 0, yesterday: days === 1, week: days < 7, month: days < 30 }[this.date];
  },

  inLength(c) {
    const s = c.info.duration, [a, b] = { short: [0, 30.5], mid: [30.5, 60.5], long: [60.5, 300.5], huge: [300.5, Infinity] }[this.len] || [0, Infinity];
    return !this.len || (s >= a && s < b);
  },

  active() { return !!(this.q || this.kind || this.date || this.len); },
  clear() { Object.assign(this, { q: '', kind: '', date: '', day: '', len: '' }); this.render(); },

  filtered() {
    const f = S.view.filter, q = this.q.trim().toLowerCase();
    const list = S.clips.filter((c) =>
      (f === 'all' || (f === 'fav' ? c.fav : c.game === f.slice(2))) &&
      (!this.kind || (this.kind === 'rated' ? c.rating > 0 : c.kind === this.kind)) &&
      this.inDate(c) && this.inLength(c) &&
      (!q || c.title.toLowerCase().includes(q) || gameName(c.game).toLowerCase().includes(q)));
    const by = { new: null, old: (a, b) => new Date(a.created) - new Date(b.created), rating: (a, b) => (b.rating || 0) - (a.rating || 0), big: (a, b) => b.size - a.size, long: (a, b) => b.info.duration - a.info.duration }[this.sort];
    return by ? [...list].sort(by) : list;
  },

  title() { const f = S.view.filter; return f === 'all' ? tr('كل المقاطع') : f === 'fav' ? tr('المفضلة') : gameName(f.slice(2)); },

  render() {
    const v = $('#view');
    const pick = (name, label, opts) => `<select class="field" data-f="${name}" aria-label="${label}">${opts.map(([k, t]) => `<option value="${esc(k)}">${esc(t)}</option>`).join('')}</select>`;
    const games = [...new Set(S.clips.map((c) => c.game))].sort((x, y) => gameName(x).localeCompare(gameName(y)));
    if (S.view.filter.startsWith('g:') && !games.includes(S.view.filter.slice(2))) games.push(S.view.filter.slice(2));
    v.innerHTML = `<div class="tools"><h1></h1>
      <input class="field search" type="search" placeholder="${tr('ابحث بالاسم أو اللعبة')}" aria-label="${tr('ابحث بالاسم أو اللعبة')}" value="${esc(this.q)}">
      <button class="btn icon" data-folder title="${tr('افتح مجلد المقاطع')}" aria-label="${tr('افتح مجلد المقاطع')}">${icon('folder')}</button></div>
      <div class="filters">
        ${pick('game', tr('اللعبة'), [['all', tr('كل الألعاب')], ...(S.view.filter === 'fav' ? [['fav', tr('المفضلة')]] : []), ...games.map((g) => ['g:' + g, gameName(g)])])}
        ${pick('date', tr('التاريخ'), [['', tr('أي وقت')], ['today', tr('اليوم')], ['yesterday', tr('أمس')], ['week', tr('آخر 7 أيام')], ['month', tr('آخر 30 يوم')], ['day', tr('يوم محدد…')]])}
        <input class="field" type="date" data-day value="${this.day}" aria-label="${tr('اليوم المحدد')}" ${this.date === 'day' ? '' : 'hidden'}>
        ${pick('len', tr('المدة'), [['', tr('أي مدة')], ['short', tr('لين 30 ثانية')], ['mid', tr('30 ثانية إلى دقيقة')], ['long', tr('دقيقة إلى 5')], ['huge', tr('أطول من 5 دقائق')]])}
        ${pick('kind', tr('النوع'), [['', tr('كل الأنواع')], ['replay', tr('ريبلاي')], ['recording', tr('تسجيل')], ['trim', tr('مقصوص')], ['export', tr('مضغوط')], ['rated', tr('عليه تقييم')]])}
        <button class="btn plain" data-clearf hidden>${icon('x')} ${tr('امسح الفلاتر')}</button>
        ${pick('sort', tr('الترتيب'), [['new', tr('الأحدث')], ['old', tr('الأقدم')], ['rating', tr('الأعلى تقييمًا')], ['big', tr('الأكبر حجمًا')], ['long', tr('الأطول')]])}</div>
      <div class="tools" data-selbar hidden><b data-seln></b><button class="btn" data-selall>${tr('حدد الكل')}</button><button class="btn danger" data-seldel>${icon('trash')} ${tr('حذف المحدد')}</button><button class="btn" data-selno>${tr('إلغاء التحديد')}</button></div>
      <div data-list></div>`;
    $('.search', v).oninput = (e) => { this.q = e.target.value; this.list(); };
    $$('[data-f]', v).forEach((el) => {
      const f = el.dataset.f;
      el.value = f === 'game' ? S.view.filter : this[f];
      el.onchange = () => {
        if (f === 'game') return void go('lib', el.value);
        this[f] = el.value;
        if (f === 'date') { const d = $('[data-day]', v); d.hidden = this.date !== 'day'; if (!d.hidden) d.focus(); }
        this.list();
      };
    });
    $('[data-day]', v).onchange = (e) => { this.day = e.target.value; this.list(); };
    $('[data-clearf]', v).onclick = () => this.clear();
    $('[data-folder]', v).onclick = () => attempt(() => act('folder'));
    $('[data-selall]', v).onclick = () => { this.filtered().forEach((c) => this.sel.add(c.id)); this.paint(); };
    $('[data-selno]', v).onclick = () => { this.sel.clear(); this.paint(); };
    $('[data-seldel]', v).onclick = () => this.removeSelected();
    const box = $('[data-list]', v);
    box.onclick = (e) => this.click(e);
    box.addEventListener('error', (e) => e.target.tagName === 'IMG' && e.target.remove(), true);
    box.addEventListener('pointerover', (e) => this.hover(e));
    this.list();
  },

  list() {
    const box = $('[data-list]');
    if (!box) return;
    const list = this.filtered();
    const total = list.reduce((a, c) => a + c.size, 0);
    $('.tools h1').innerHTML = `${esc(this.title())} <small>${count(list.length)}${list.length ? ' · <span class="num">' + bytes(total) + '</span>' : ''}</small>`;
    $('[data-clearf]').hidden = !this.active();
    $$('[data-f]').forEach((el) => el.classList.toggle('on', el.dataset.f !== 'sort' && !['', 'all'].includes(el.value)));
    // المقطع يبان مكانه من لحظة ما تضغط الاختصار
    const soon = S.state.saving && this.sort === 'new' && !this.active() && ['all', 'g:' + S.state.folder].includes(S.view.filter) ? this.pending() : '';
    if (!list.length && !soon) { box.innerHTML = this.empty(); return this.paint(); }
    let html = soon, day = soon ? tr('اليوم') : null, open = !!soon;
    const dated = this.sort === 'new' || this.sort === 'old';
    if (!dated) html += '<div class="grid">';
    for (const c of list) {
      if (dated) {
        const d = dayName(new Date(c.created));
        if (d !== day) { html += (open ? '</div>' : '') + `<h2 class="day">${esc(d)}</h2><div class="grid">`; day = d; open = true; }
      }
      html += this.card(c);
    }
    box.innerHTML = html + '</div>';
    // أحدث مقطع يطلع أكبر من الباقي
    const first = $('.grid', box);
    first.classList.toggle('lead', this.sort === 'new' && first.children.length >= 3);
    this.paint();
  },

  pending() {
    return `<h2 class="day">${tr('اليوم')}</h2><div class="grid"><article class="card soon" aria-busy="true"><div class="shot"><i></i></div>
      <span class="t">${tr('جاري الحفظ')}</span><span class="m">${esc(gameName(S.state.folder))}</span></article>`;
  },

  card(c) {
    const d = new Date(c.created), i = c.info;
    // الاسم التلقائي يكرر اللعبة والتاريخ، فنعرض بداله شيء أوضح.
    const auto = c.title.startsWith(c.game + ' 20');
    const name = auto ? gameName(c.game) : c.title;
    const meta = [timeName(d), auto || S.view.filter.startsWith('g:') ? '' : esc(gameName(c.game)), `<span class="num" dir="ltr">${bytes(c.size)}</span>`].filter(Boolean).join(' · ');
    return `<article class="card" data-id="${c.id}">
      <div class="shot"><img loading="lazy" src="/thumb/${c.id}?s=800&v=${c.modTime}" alt="">
        <button class="check" data-check aria-label="${tr('تحديد')}">${icon('check')}</button>
        <button class="fav ${c.fav ? 'on' : ''}" data-fav aria-label="${tr('المفضلة')}" aria-pressed="${!!c.fav}">${icon('star')}</button>
        ${c.kind && c.kind !== 'replay' ? `<span class="badge kind">${tr(KINDS[c.kind] || '')}</span>` : ''}
        <span class="badge">${c.broken ? tr('تالف') : i.duration ? clock(i.duration + 0.3) : '…'}</span></div>
      <button class="t" title="${esc(c.title)}">${esc(name)}</button>
      <span class="m">${meta}${c.rating ? `<span class="stars">${'★'.repeat(c.rating)}</span>` : ''}</span></article>`;
  },

  empty() {
    const f = S.view.filter;
    if (this.active()) return `<div class="empty">${icon('all')}<b>${tr('ما فيه نتائج')}</b><span>${tr('جرّب كلمة ثانية أو وسّع الفلاتر.')}</span><button class="btn line" data-clearf2>${tr('امسح الفلاتر')}</button></div>`;
    if (f === 'fav') return `<div class="empty">${icon('star')}<b>${tr('المفضلة فاضية')}</b><span>${tr('اضغط النجمة على أي مقطع يعجبك ويطلع هنا.')}</span></div>`;
    const k = S.config.hotkeys.save;
    return `<div class="empty">${icon('replay')}<b>${tr('ما عندك مقاطع للحين')}</b><span>${tr('العب عادي، ولما تصير لقطة حلوة اضغط')} ${k ? `<kbd dir="ltr">${esc(k)}</kbd>` : tr('زر الحفظ فوق')} ${tr('وتنحفظ آخر')} ${length(S.config.replaySeconds)}.</span></div>`;
  },

  paint() {
    const known = new Set(S.clips.map((c) => c.id));
    this.sel.forEach((id) => known.has(id) || this.sel.delete(id));
    const n = this.sel.size, bar = $('[data-selbar]');
    if (!bar) return;
    bar.hidden = !n;
    $('[data-seln]').textContent = tr('محدد: ') + count(n);
    $('[data-list]').classList.toggle('selecting', n > 0);
    $$('.card').forEach((el) => el.classList.toggle('sel', this.sel.has(el.dataset.id)));
  },

  click(e) {
    if (e.target.closest('[data-clearf2]')) return void this.clear();
    const card = e.target.closest('.card');
    if (!card?.dataset.id) return;
    const id = card.dataset.id;
    if (e.target.closest('[data-fav]')) {
      const c = S.clips.find((x) => x.id === id);
      return void attempt(async () => { Object.assign(c, await api('PATCH', 'clips/' + id, { fav: !c.fav })); renderNav(); this.list(); });
    }
    if (e.target.closest('[data-check]') || e.ctrlKey || e.shiftKey || this.sel.size) {
      if (e.shiftKey && this.last) {
        const ids = $$('.card').map((x) => x.dataset.id), a = ids.indexOf(this.last), b = ids.indexOf(id);
        ids.slice(Math.min(a, b), Math.max(a, b) + 1).forEach((x) => this.sel.add(x));
      } else if (!this.sel.delete(id)) this.sel.add(id);
      this.last = id;
      return this.paint();
    }
    go('clip', id);
  },

  /* معاينة سريعة لما توقف بالماوس على المقطع */
  hover(e) {
    const card = e.target.closest('.card');
    if (!card?.dataset.id || card === this.hot) return;
    this.hot = card;
    clearTimeout(this.timer);
    const off = () => { clearTimeout(this.timer); $('video', card)?.remove(); this.hot = null; };
    card.addEventListener('pointerleave', off, { once: true });
    this.timer = setTimeout(() => {
      if (!card.isConnected) return;
      const v = document.createElement('video');
      v.muted = true; v.loop = true; v.src = '/media/' + card.dataset.id;
      v.oncanplay = () => v.play().catch(() => {});
      $('.shot', card).insertBefore(v, $('.check', card));
    }, 450);
  },

  async removeSelected() {
    const ids = [...this.sel];
    if (!await confirmBox({ title: `${tr('تحذف')} ${count(ids.length)}${tr('؟')}`, text: tr('تنتقل لسلة المحذوفات، وتقدر ترجعها منها.'), yes: tr('احذف') })) return;
    $$('.card video').forEach((v) => v.remove());
    let bad = 0;
    for (const id of ids) try { await api('DELETE', 'clips/' + id); } catch { bad++; }
    this.sel.clear();
    await loadClips();
    toast(bad ? `${count(bad)} ${tr('ما انحذفت')}` : tr('انتقلت لسلة المحذوفات'), { bad: bad > 0 });
  },
};
