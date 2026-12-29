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

  title() { const f = S.view.filter; return f === 'all' ? 'كل المقاطع' : f === 'fav' ? 'المفضلة' : gameName(f.slice(2)); },

  render() {
    const v = $('#view');
    v.innerHTML = `<div class="tools"><h1></h1>
      <input class="field search" type="search" placeholder="ابحث بالاسم" aria-label="ابحث بالاسم" value="${esc(this.q)}">
      <select class="field" data-kind aria-label="النوع"><option value="">كل الأنواع</option><option value="replay">ريبلاي</option><option value="recording">تسجيل</option><option value="trim">مقصوص</option><option value="export">مضغوط</option><option value="rated">عليه تقييم</option></select>
      <select class="field" data-sort aria-label="الترتيب"><option value="new">الأحدث</option><option value="old">الأقدم</option><option value="rating">الأعلى تقييمًا</option><option value="big">الأكبر حجمًا</option><option value="long">الأطول</option></select>
      <button class="btn icon" data-folder title="افتح مجلد المقاطع" aria-label="افتح مجلد المقاطع">${icon('folder')}</button></div>
      <div class="tools" data-selbar hidden><b data-seln></b><button class="btn" data-selall>حدد الكل</button><button class="btn danger" data-seldel>${icon('trash')} حذف المحدد</button><button class="btn" data-selno>إلغاء التحديد</button></div>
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
    $('.tools h1').innerHTML = `${esc(this.title())}<small>${count(list.length)}${list.length ? ' · <span class="num">' + bytes(total) + '</span>' : ''}</small>`;
    if (!list.length) { box.innerHTML = this.empty(); return this.paint(); }
    let html = '', day = null, open = false;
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

  card(c) {
    const d = new Date(c.created), i = c.info;
    // الاسم التلقائي يكرر اللعبة والتاريخ، فنعرض بداله شيء أوضح.
    const auto = c.title.startsWith(c.game + ' 20');
    const name = auto ? gameName(c.game) : c.title;
    const meta = [timeName(d), auto || S.view.filter.startsWith('g:') ? '' : esc(gameName(c.game)), `<span class="num" dir="ltr">${bytes(c.size)}</span>`].filter(Boolean).join(' · ');
    return `<article class="card" data-id="${c.id}">
      <div class="shot"><img loading="lazy" src="/thumb/${c.id}?v=${c.modTime}" alt="">
        <button class="check" data-check aria-label="تحديد">${icon('check')}</button>
        <button class="fav ${c.fav ? 'on' : ''}" data-fav aria-label="المفضلة" aria-pressed="${!!c.fav}">${icon('star')}</button>
        ${c.kind && c.kind !== 'replay' ? `<span class="badge kind">${KINDS[c.kind] || ''}</span>` : ''}
        <span class="badge">${c.broken ? 'تالف' : i.duration ? clock(i.duration + 0.3) : '…'}</span></div>
      <button class="t" title="${esc(c.title)}">${esc(name)}</button>
      <span class="m">${meta}${c.rating ? `<span class="stars">${'★'.repeat(c.rating)}</span>` : ''}</span></article>`;
  },

  empty() {
    const f = S.view.filter;
    if (this.q || this.kind) return `<div class="empty">${icon('all')}<b>ما فيه نتائج</b><span>جرّب كلمة ثانية أو غيّر الفلتر.</span></div>`;
    if (f === 'fav') return `<div class="empty">${icon('star')}<b>المفضلة فاضية</b><span>اضغط النجمة على أي مقطع يعجبك ويطلع هنا.</span></div>`;
    const k = S.config.hotkeys.save;
    return `<div class="empty">${icon('replay')}<b>ما عندك مقاطع للحين</b><span>العب عادي، ولما تصير لقطة حلوة اضغط ${k ? `<kbd dir="ltr">${esc(k)}</kbd>` : 'زر الحفظ فوق'} وتنحفظ آخر ${length(S.config.replaySeconds)}.</span></div>`;
  },

  paint() {
    const known = new Set(S.clips.map((c) => c.id));
    this.sel.forEach((id) => known.has(id) || this.sel.delete(id));
    const n = this.sel.size, bar = $('[data-selbar]');
    if (!bar) return;
    bar.hidden = !n;
    $('[data-seln]').textContent = 'محدد: ' + count(n);
    $('[data-list]').classList.toggle('selecting', n > 0);
    $$('.card').forEach((el) => el.classList.toggle('sel', this.sel.has(el.dataset.id)));
  },

  click(e) {
    const card = e.target.closest('.card');
    if (!card) return;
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
    if (!card || card === this.hot) return;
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
    if (!await confirmBox({ title: `تحذف ${count(ids.length)}؟`, text: 'تنتقل لسلة المحذوفات، وتقدر ترجعها منها.', yes: 'احذف' })) return;
    $$('.card video').forEach((v) => v.remove());
    let bad = 0;
    for (const id of ids) try { await api('DELETE', 'clips/' + id); } catch { bad++; }
    this.sel.clear();
    await loadClips();
    toast(bad ? `${count(bad)} ما انحذفت` : 'انتقلت لسلة المحذوفات', { bad: bad > 0 });
  },
};
