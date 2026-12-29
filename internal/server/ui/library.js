'use strict';
/* مكتبة المقاطع: الفلاتر، الشبكة، التحديد المتعدد */
const Lib = {
  q: '', sort: 'new', kind: '', sel: new Set(), last: null,

  filtered() {
    const f = S.view.filter, q = this.q.trim().toLowerCase();
    const list = S.clips.filter((c) =>
      (f === 'all' || (f === 'fav' ? c.fav : c.game === f.slice(2))) &&
      (!this.kind || (this.kind === 'rated' ? c.rating > 0 : c.kind === this.kind)) &&
      (!q || c.title.toLowerCase().includes(q) || gameName(c.game).toLowerCase().includes(q)));
    const by = { new: null, old: (a, b) => new Date(a.created) - new Date(b.created), rating: (a, b) => (b.rating || 0) - (a.rating || 0), big: (a, b) => b.size - a.size, long: (a, b) => b.info.duration - a.info.duration }[this.sort];
    return by ? [...list].sort(by) : list;
  },

  title() { const f = S.view.filter; return f === 'all' ? tr('كل المقاطع') : f === 'fav' ? tr('المفضلة') : gameName(f.slice(2)); },

  render() {
    const v = $('#view');
    v.innerHTML = `<div class="tools"><h1></h1>
      <input class="field search" type="search" placeholder="${tr('ابحث بالاسم')}" aria-label="${tr('ابحث بالاسم')}" value="${esc(this.q)}">
      <select class="field" data-kind aria-label="${tr('النوع')}"><option value="">${tr('كل الأنواع')}</option><option value="replay">${tr('ريبلاي')}</option><option value="recording">${tr('تسجيل')}</option><option value="trim">${tr('مقصوص')}</option><option value="export">${tr('مضغوط')}</option><option value="rated">${tr('عليه تقييم')}</option></select>
      <select class="field" data-sort aria-label="${tr('الترتيب')}"><option value="new">${tr('الأحدث')}</option><option value="old">${tr('الأقدم')}</option><option value="rating">${tr('الأعلى تقييمًا')}</option><option value="big">${tr('الأكبر حجمًا')}</option><option value="long">${tr('الأطول')}</option></select>
      <button class="btn icon" data-folder title="${tr('افتح مجلد المقاطع')}" aria-label="${tr('افتح مجلد المقاطع')}">${icon('folder')}</button></div>
      <div class="tools" data-selbar hidden><b data-seln></b><button class="btn" data-selall>${tr('حدد الكل')}</button><button class="btn danger" data-seldel>${icon('trash')} ${tr('حذف المحدد')}</button><button class="btn" data-selno>${tr('إلغاء التحديد')}</button></div>
      <div data-list></div>`;
    $('.search', v).oninput = (e) => { this.q = e.target.value; this.list(); };
    const k = $('[data-kind]', v), s = $('[data-sort]', v);
    k.value = this.kind; s.value = this.sort;
    k.onchange = () => { this.kind = k.value; this.list(); };
    s.onchange = () => { this.sort = s.value; this.list(); };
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
    // المقطع يبان مكانه من لحظة ما تضغط الاختصار
    const soon = S.state.saving && this.sort === 'new' && !this.q && !this.kind && ['all', 'g:' + S.state.folder].includes(S.view.filter) ? this.pending() : '';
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
      <div class="shot"><img loading="lazy" src="/thumb/${c.id}?v=${c.modTime}" alt="">
        <button class="check" data-check aria-label="${tr('تحديد')}">${icon('check')}</button>
        <button class="fav ${c.fav ? 'on' : ''}" data-fav aria-label="${tr('المفضلة')}" aria-pressed="${!!c.fav}">${icon('star')}</button>
        ${c.kind && c.kind !== 'replay' ? `<span class="badge kind">${tr(KINDS[c.kind] || '')}</span>` : ''}
        <span class="badge">${c.broken ? tr('تالف') : i.duration ? clock(i.duration + 0.3) : '…'}</span></div>
      <button class="t" title="${esc(c.title)}">${esc(name)}</button>
      <span class="m">${meta}${c.rating ? `<span class="stars">${'★'.repeat(c.rating)}</span>` : ''}</span></article>`;
  },

  empty() {
    const f = S.view.filter;
    if (this.q || this.kind) return `<div class="empty">${icon('all')}<b>${tr('ما فيه نتائج')}</b><span>${tr('جرّب كلمة ثانية أو غيّر الفلتر.')}</span></div>`;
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
