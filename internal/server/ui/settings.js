'use strict';
/* الإعدادات: كل تغيير ينحفظ ويتطبق فورًا */
const Settings = {
  async save(patch) {
    const c = await attempt(() => api('PATCH', 'config', patch));
    if (c) { S.config = c; renderBar(); }
    this.render();
  },

  /** خيار التوفير يخص مرمّز Intel مع H.264 فقط */
  saver() { return S.config.codec === 'h264' && (S.state.engine.pipeline || '').startsWith('Intel'); },

  /** نفس حسبة المحرك (capture.Bitrate) لعرض الحجم التقريبي */
  estimate() {
    const c = S.config, m = S.boot.monitors[c.monitor] || S.boot.monitors.find((x) => x.primary) || { w: 1920, h: 1080 };
    let { w, h } = m;
    const t = +c.resolution || 0;
    if (t && h > t) { w = (w * t) / h; h = t; }
    let k;
    if (c.quality === 'custom') k = c.bitrateMbps * 1000;
    else k = (w * h * (c.fps > 60 ? 60 + (c.fps - 60) / 2 : c.fps) * { low: 0.045, medium: 0.07, high: 0.1, ultra: 0.16 }[c.quality] * { h264: 1, hevc: 0.7, av1: 0.6 }[c.codec]) / 1000;
    if (this.saver() && c.gpuSaver && c.quality !== 'custom') k *= 1.4;
    return { mbps: k / 1000, clip: ((k * 1000) / 8) * c.replaySeconds, hour: ((k * 1000) / 8) * 3600 };
  },

  render() {
    const v = $('#view'), c = S.config, top = v.scrollTop, st = S.state, e = this.estimate();
    const seg = (key, opts) => `<div class="seg" role="group">${opts.map(([val, t]) => `<button data-seg="${key}" data-val="${val}" class="${String(c[key]) === String(val) ? 'on' : ''}" aria-pressed="${String(c[key]) === String(val)}">${t}</button>`).join('')}</div>`;
    const sw = (key, label) => `<input type="checkbox" class="switch" role="switch" data-sw="${key}" aria-label="${label}" ${c[key] ? 'checked' : ''}>`;
    const set = (t, d, ctl, cls = '') => `<div class="set"><div><b>${t}</b>${d ? `<small class="${cls}">${d}</small>` : ''}</div>${ctl}</div>`;
    const slide = (key, max = 200) => `<div class="slider"><input type="range" min="0" max="${max}" step="5" value="${c[key]}" data-range-key="${key}" aria-label="المستوى"><output>${c[key]}%</output></div>`;
    const durs = [15, 30, 60, 120, 300, 600];
    const keys = [['save', 'احفظ آخر لقطة'], ['record', 'ابدأ وأوقف التسجيل'], ['pause', 'إيقاف مؤقت للخصوصية', 'يوقف الالتقاط بالكامل لين تكمّله.'], ['bookmark', 'حط علامة على اللحظة', 'تطلع على شريط الوقت لما تفتح المقطع.'], ['open', 'الشريط الجانبي', 'يطلع فوق اللعبة ويختفي بنفس الاختصار.']];

    v.innerHTML = `<div class="settings"><h1>الإعدادات</h1>
      <h2>الريبلاي</h2>
      ${set('الريبلاي الفوري', 'يحتفظ بآخر لحظات طول الوقت، وما يحفظ شيء إلا لما تضغط الاختصار.', sw('replayEnabled', 'الريبلاي الفوري'))}
      ${set('مدة الكليب', '', `<select class="field" data-sel="replaySeconds" data-num>${(durs.includes(c.replaySeconds) ? durs : [...durs, c.replaySeconds].sort((a, b) => a - b)).map((d) => `<option value="${d}" ${d === c.replaySeconds ? 'selected' : ''}>${length(d)}</option>`).join('')}<option value="custom">مدة ثانية…</option></select>`)}
      ${set('متى يشتغل', c.replayMode === 'games' ? 'يرتاح تمامًا وأنت على سطح المكتب، ويشتغل أول ما تفتح لعبة.' : 'يشتغل دايمًا. كليبات سطح المكتب تروح لمجلد لحالها.', seg('replayMode', [['always', 'دايمًا'], ['games', 'مع الألعاب فقط']]))}

      <h2>الجودة</h2>
      ${set('الدقة', '', seg('resolution', [['native', 'دقة الشاشة'], ['1440', '1440p'], ['1080', '1080p'], ['720', '720p']]))}
      ${set('الفريمات', '', seg('fps', [[30, '30'], [60, '60'], [120, '120']]))}
      ${set('الجودة', `الكليب الواحد تقريبًا <span class="num" dir="ltr">${bytes(e.clip)}</span>، وساعة التسجيل <span class="num" dir="ltr">${bytes(e.hour)}</span>`, seg('quality', [['low', 'خفيفة'], ['medium', 'متوسطة'], ['high', 'عالية'], ['ultra', 'فائقة'], ['custom', 'مخصصة']]))}
      ${c.quality === 'custom' ? set('البتريت', 'كل ما زاد زادت الجودة والحجم.', `<div class="slider"><input type="range" min="2" max="100" value="${c.bitrateMbps}" data-range-key="bitrateMbps" data-unit=" Mbps" aria-label="البتريت"><output style="min-width:74px">${c.bitrateMbps} Mbps</output></div>`) : ''}
      ${set('الترميز', { h264: 'يشتغل في كل مكان، وهو الأنسب للمشاركة.', hevc: 'حجم أصغر، لكن بعض البرامج ما تعرضه مباشرة.', av1: 'أصغر حجم بنفس الجودة. يحتاج RTX 40 أو أحدث، أو ما يعادلها.' }[c.codec], seg('codec', [['h264', 'H.264'], ['hevc', 'HEVC'], ['av1', 'AV1']]))}
      ${this.encoderRow(set)}
      ${this.saver() ? set('توفير كرت الشاشة', c.quality === 'custom' ? 'يشتغل مع مستويات الجودة الجاهزة، مو مع البتريت المخصص.' : 'يقلل حمل الكرت للنص تقريبًا وبنفس الجودة، مقابل حجم ملف أكبر لين 40%.', sw('gpuSaver', 'توفير كرت الشاشة')) : ''}
      ${set('الشاشة', 'التلقائي يلحق الشاشة اللي فيها اللعبة.', `<select class="field" data-sel="monitor" data-num><option value="-1">تلقائي</option>${S.boot.monitors.map((m) => `<option value="${m.index}" ${m.index === c.monitor ? 'selected' : ''}>شاشة ${m.index + 1} (${m.w}×${m.h})</option>`).join('')}</select>`)}
      ${set('إظهار مؤشر الماوس', '', sw('cursor', 'إظهار مؤشر الماوس'))}

      <h2>الصوت</h2>
      ${set('صوت الجهاز', 'اللعبة والمكالمات وكل شيء تسمعه.', (c.systemAudio ? slide('systemVolume') : '') + sw('systemAudio', 'صوت الجهاز'))}
      ${set('المايك', c.mic ? 'صوتك ينسجل مع المقاطع.' : 'مقفل، صوتك ما ينسجل.', (c.mic ? slide('micVolume') : '') + sw('mic', 'المايك'))}
      ${c.mic ? set('أي مايك', '', `<select class="field" data-sel="micDevice"><option value="">الافتراضي في ويندوز</option>${(S.boot.mics || []).map((m) => `<option value="${esc(m.id)}" ${m.id === c.micDevice ? 'selected' : ''}>${esc(m.name)}</option>`).join('')}</select>`) : ''}
      ${set('تأخير الصوت', 'حرّكه فقط لو لاحظت الصوت سابق الصورة أو متأخر عنها.', `<div class="slider"><input type="range" min="-300" max="300" step="10" value="${c.audioOffsetMs}" data-range-key="audioOffsetMs" data-unit=" ms" aria-label="تأخير الصوت"><output style="min-width:60px">${c.audioOffsetMs} ms</output></div>`)}

      <h2>الاختصارات</h2>
      ${keys.map(([k, t, d]) => { const er = st.keyErrors?.[k]; return set(t, er ? esc(er) : d || '', `<button class="btn icon" data-clear="${k}" title="بدون اختصار" aria-label="امسح الاختصار" ${c.hotkeys[k] ? '' : 'disabled'}>${icon('x')}</button><button class="btn key" data-key="${k}">${esc(c.hotkeys[k]) || 'بدون'}</button>`, er ? 'err' : ''); }).join('')}

      <h2>الحفظ</h2>
      <div class="set"><div><b>مجلد المقاطع</b><small class="path">${esc(c.clipsDir)}</small></div><button class="btn" data-pick>${icon('folder')} غيّره</button></div>
      ${set('حد المساحة', c.storageLimitGB ? 'لما يمتلي ينحذف الأقدم نهائيًا. المفضلة واللي عليها تقييم ما تنحذف أبدًا.' : `بدون حد. المتبقي في القرص <span class="num" dir="ltr">${bytes(Math.max(st.diskFree, 0))}</span>`, `<select class="field" data-sel="storageLimitGB" data-num>${[0, 20, 50, 100, 200, 500].concat([0, 20, 50, 100, 200, 500].includes(c.storageLimitGB) ? [] : [c.storageLimitGB]).map((g) => `<option value="${g}" ${g === c.storageLimitGB ? 'selected' : ''}>${g ? g + ' GB' : 'بدون حد'}</option>`).join('')}</select>`)}

      <h2>الألعاب</h2>
      <p class="set" style="min-height:0"><span><small>البرنامج يعرف الألعاب لحاله. لو غلط بشيء عدّله هنا. تطلع هنا البرامج اللي فتحتها وهو شغال.</small></span></p>
      <div class="apps" data-apps></div>

      <h2>عام</h2>
      ${set('يشتغل مع بداية ويندوز', 'يفتح بالخلفية بدون نافذة.', sw('autostart', 'يشتغل مع بداية ويندوز'))}
      ${set('اختصار البرنامج', 'يحطه على سطح المكتب وفي قائمة ابدأ.', '<button class="btn" data-short>حط اختصار</button>')}
      ${set('إشعار فوق اللعبة', 'يطلع لك أنت فقط، وما يظهر في الكليب.', sw('toast', 'إشعار فوق اللعبة'))}
      ${set('صوت تأكيد الحفظ', '', sw('sound', 'صوت تأكيد الحفظ'))}
      ${set('إغلاق البرنامج بالكامل', 'إغلاق النافذة يخليه شغال بالخلفية. هذا يوقف كل شيء.', '<button class="btn danger" data-quit>أغلقه</button>')}
      <p style="color:var(--faint);font-size:12px;padding-top:18px">لقطة ${esc(S.boot.version)} · ${esc([...new Set((S.boot.gpus || []).map((g) => g.name))].join('، '))}</p></div>`;

    $$('[data-seg]', v).forEach((b) => { b.onclick = () => this.save({ [b.dataset.seg]: b.dataset.seg === 'fps' ? +b.dataset.val : b.dataset.val }); });
    $$('[data-sw]', v).forEach((b) => { b.onchange = () => this.save({ [b.dataset.sw]: b.checked }); });
    $$('[data-sel]', v).forEach((b) => { b.onchange = () => (b.value === 'custom' ? this.customDuration(b) : this.save({ [b.dataset.sel]: 'num' in b.dataset ? +b.value : b.value })); });
    $$('[data-range-key]', v).forEach((b) => { b.oninput = () => { b.nextElementSibling.textContent = b.value + (b.dataset.unit || '%'); }; b.onchange = () => this.save({ [b.dataset.rangeKey]: +b.value }); });
    $$('[data-key]', v).forEach((b) => { b.onclick = () => this.record(b); });
    $$('[data-clear]', v).forEach((b) => { b.onclick = () => this.save({ hotkeys: { [b.dataset.clear]: '' } }); });
    $('[data-pick]', v).onclick = () => attempt(async () => { const r = await act('pick-folder'); if (r.path) { S.config.clipsDir = r.path; this.render(); loadClips(); } });
    $('[data-short]', v).onclick = () => attempt(async () => { await act('shortcut'); toast('انحط الاختصار على سطح المكتب'); });
    $('[data-quit]', v).onclick = async () => {
      if (!await confirmBox({ title: 'تقفل البرنامج؟', text: 'يوقف الريبلاي، ولو فيه تسجيل شغال ينحفظ أول.', yes: 'أغلقه' })) return;
      S.stop();
      await act('quit').catch(() => {});
      document.body.innerHTML = '<div class="empty" style="padding-top:38vh"><b>انقفل البرنامج</b><span>تقدر تسكّر هذي النافذة.</span></div>';
      setTimeout(() => window.close(), 700);
    };
    v.scrollTop = top;
    this.apps();
  },

  encoderRow(set) {
    const names = (S.boot.gpus || []).map((g) => g.name.toLowerCase()), has = (x) => names.some((n) => n.includes(x));
    const opts = [['auto', 'تلقائي (الأخف)'], has('nvidia') && ['nvenc', 'NVIDIA'], has('intel') && ['qsv', 'Intel'], (has('amd') || has('radeon')) && ['amf', 'AMD'], ['cpu', 'المعالج']].filter(Boolean);
    const now = S.state.engine.pipeline;
    return set('كرت الترميز', `${opts.length > 3 ? 'التلقائي يستخدم الكرت الموصول بالشاشة، فيبقى الثاني للعبة. ' : ''}${now ? `المستخدم الآن: <span dir="ltr">${esc(now)}</span>` : ''}`,
      `<select class="field" data-sel="encoder">${opts.map(([k, t]) => `<option value="${k}" ${k === S.config.encoder ? 'selected' : ''}>${t}</option>`).join('')}</select>`);
  },

  customDuration(sel) {
    const i = document.createElement('input');
    i.type = 'number'; i.min = 5; i.max = 1200; i.value = S.config.replaySeconds; i.className = 'field'; i.style.width = '110px';
    i.setAttribute('aria-label', 'المدة بالثواني، من 5 إلى 1200'); i.title = 'بالثواني، من 5 إلى 1200';
    const done = () => this.save({ replaySeconds: Math.min(Math.max(Math.round(+i.value) || 30, 5), 1200) });
    i.onkeydown = (e) => { if (e.key === 'Enter') i.blur(); };
    i.onblur = done;
    sel.replaceWith(i); i.focus(); i.select();
  },

  /** ينتظر المستخدم يضغط الاختصار الجديد */
  record(btn) {
    if (this.recording) return;
    this.recording = true;
    act('keys-off').catch(() => {});
    btn.classList.add('rec');
    btn.textContent = 'اضغط الأزرار…';
    const stop = async (combo) => {
      document.removeEventListener('keydown', key, true);
      btn.removeEventListener('blur', cancel);
      this.recording = false;
      await act('keys-on').catch(() => {});
      if (!combo) return this.render();
      const other = Object.entries(S.config.hotkeys).find(([k, x]) => x === combo && k !== btn.dataset.key);
      if (other) { toast('هذا الاختصار مستخدم لشيء ثاني في البرنامج', { bad: true }); return this.render(); }
      await this.save({ hotkeys: { [btn.dataset.key]: combo } });
      setTimeout(() => S.view.name === 'settings' && this.render(), 350);
    };
    const cancel = () => stop();
    const key = (e) => {
      e.preventDefault(); e.stopPropagation();
      if (e.code === 'Escape') return stop();
      if (/^(Control|Alt|Shift|Meta|OS)/.test(e.code)) return undefined;
      const name = e.code.replace(/^Key|^Digit/, '').replace(/^Arrow/, '').replace(/^NumpadEnter$|^Enter$/, '');
      if (!name) return undefined;
      return stop([e.ctrlKey && 'Ctrl', e.altKey && 'Alt', e.shiftKey && 'Shift', name].filter(Boolean).join('+'));
    };
    document.addEventListener('keydown', key, true);
    btn.addEventListener('blur', cancel);
    btn.focus();
  },

  async apps() {
    const box = $('[data-apps]');
    const seen = await api('GET', 'apps').catch(() => []);
    if (!box?.isConnected) return;
    const rules = S.config.games, map = new Map(seen.map((a) => [a.exe, a]));
    for (const [exe, r] of Object.entries(rules)) if (!map.has(exe) && (r.name || r.ignore || r.isGame)) map.set(exe, { exe, name: r.name || exe, isGame: !r.ignore });
    const list = [...map.values()].sort((a, b) => b.isGame - a.isGame || a.exe.localeCompare(b.exe));
    if (!list.length) { box.innerHTML = '<small style="color:var(--faint)">افتح لعبة وارجع هنا، تلقاها بالقائمة.</small>'; return; }
    box.innerHTML = list.map((a) => `<div class="approw" data-exe="${esc(a.exe)}"><input class="field" value="${esc(rules[a.exe]?.name || a.name)}" aria-label="اسم المجلد" ${a.isGame ? '' : 'disabled'} maxlength="60"><code title="${esc(a.exe)}">${esc(a.exe)}</code>
      <div class="seg"><button data-g="1" class="${a.isGame ? 'on' : ''}">لعبة</button><button data-g="" class="${a.isGame ? '' : 'on'}">مو لعبة</button></div></div>`).join('');
    $$('.approw', box).forEach((row) => {
      const exe = row.dataset.exe, put = async (r) => { await this.save({ games: { [exe]: { ...rules[exe], ...r } } }); setTimeout(() => this.apps(), 1300); };
      $('input', row).onchange = (e) => put({ name: e.target.value.trim() });
      $$('[data-g]', row).forEach((b) => { b.onclick = () => put(b.dataset.g ? { isGame: true, ignore: false } : { ignore: true, isGame: false }); });
    });
  },
};
