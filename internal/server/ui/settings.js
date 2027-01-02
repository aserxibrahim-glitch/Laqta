'use strict';
/* الإعدادات: كل تغيير ينحفظ ويتطبق فورًا */
const Settings = {
  async save(patch) {
    const c = await attempt(() => api('PATCH', 'config', patch));
    if (c) {
      S.config = c;
      if (setLang(c.language)) { renderNav(); renderUsage(); }
      renderBar();
    }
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
    return { mbps: k / 1000, clip: ((k * 1000) / 8) * 60, hour: ((k * 1000) / 8) * 3600 };
  },

  render() {
    const v = $('#view'), c = S.config, top = v.scrollTop, st = S.state, e = this.estimate();
    const seg = (key, opts) => `<div class="seg" role="group">${opts.map(([val, t]) => `<button data-seg="${key}" data-val="${val}" class="${String(c[key]) === String(val) ? 'on' : ''}" aria-pressed="${String(c[key]) === String(val)}">${t}</button>`).join('')}</div>`;
    const sw = (key, label) => `<input type="checkbox" class="switch" role="switch" data-sw="${key}" aria-label="${label}" ${c[key] ? 'checked' : ''}>`;
    const set = (t, d, ctl, cls = '') => `<div class="set"><div><b>${t}</b>${d ? `<small class="${cls}">${d}</small>` : ''}</div>${ctl}</div>`;
    const slide = (key, max = 200) => `<div class="slider"><input type="range" min="0" max="${max}" step="5" value="${c[key]}" data-range-key="${key}" aria-label="${tr('المستوى')}"><output>${c[key]}%</output></div>`;
    const keys = [['record', tr('ابدأ وأوقف التسجيل')], ['pause', tr('إيقاف مؤقت للخصوصية'), tr('يوقف الالتقاط بالكامل لين تكمّله.')], ['bookmark', tr('حط علامة على اللحظة'), tr('تطلع على شريط الوقت لما تفتح المقطع.')], ['open', tr('الشريط الجانبي'), tr('يطلع فوق اللعبة ويختفي بنفس الاختصار.')], ['mic', tr('اكتم المايك أو افتحه'), tr('يشتغل فورًا والتسجيل مستمر.')]];
    const keyRow = (k, t, d) =>  { const er = st.keyErrors?.[k]; return set(t, er ? esc(er) : d || '', `<button class="btn icon" data-clear="${k}" title="${tr('بدون اختصار')}" aria-label="${tr('امسح الاختصار')}" ${c.hotkeys[k] ? '' : 'disabled'}>${icon('x')}</button><button class="btn key" data-key="${k}">${esc(c.hotkeys[k]) || tr('بدون')}</button>`, er ? 'err' : ''); };
    const head = (id, t) => `</section><section class="group" id="s-${id}"><h2>${t}</h2>`;
    const parts = [['replay', tr('الريبلاي')], ['auto', tr('الحفظ التلقائي')], ['quality', tr('الجودة')], ['audio', tr('الصوت')], ['keys', tr('الاختصارات')], ['store', tr('التخزين')], ['games', tr('الألعاب')], ['general', tr('عام')]];

    v.innerHTML = `<div class="settings"><h1>${tr('الإعدادات')}</h1>
      <nav class="jump" aria-label="${tr('أقسام الإعدادات')}">${parts.map(([id, t]) => `<button data-jump="${id}">${t}</button>`).join('')}</nav>
      <section class="group" id="s-replay"><h2>${tr('الريبلاي')}</h2>
      ${set(tr('الريبلاي الفوري'), tr('يحتفظ بآخر لحظات طول الوقت، وما يحفظ شيء إلا لما تضغط الاختصار.'), sw('replayEnabled', tr('الريبلاي الفوري')))}
      ${set(tr('متى يشتغل'), c.replayMode === 'games' ? tr('يرتاح تمامًا وأنت على سطح المكتب، ويشتغل أول ما تفتح لعبة.') : tr('يشتغل دايمًا. كليبات سطح المكتب تروح لمجلد لحالها.'), seg('replayMode', [['always', tr('دايمًا')], ['games', tr('مع الألعاب فقط')]]))}

      ${head('auto', tr('الحفظ التلقائي'))}
      ${set(tr('يحفظ اللحظات المهمة لحاله'), tr('اللعبة نفسها تبلّغ البرنامج باللحظة، وما نقرأ ذاكرتها أبدًا.'), sw('autoClip', tr('يحفظ اللحظات المهمة لحاله')))}
      ${c.autoClip ? `${set(tr('قتلات ورا بعض'), tr('ينحفظ لما توصل لهذا العدد، وبين كل قتلة والثانية أقل من 10 ثواني.'), seg('autoClipKills', [[0, tr('بدون')], [1, '1'], [2, '2'], [3, '3'], [4, '4'], [5, '5']]))}
      ${set(tr('لما تموت'), '', sw('autoClipDeaths', tr('لما تموت')))}
      ${set(tr('طول المقطع التلقائي'), tr('ما يتعدى مدة الكليب، ويطول لحاله لو التتابع أطول.'), seg('autoClipSeconds', [[15, tr('15ث')], [30, tr('30ث')], [60, tr('1د')], [120, tr('2د')]]))}` : ''}
      <dl class="support"><dt>League of Legends</dt><dd>${tr('القتلات والموت')}</dd><dt>Counter-Strike 2</dt><dd>${tr('القتلات والموت، ويحتاج تعيد تشغيل اللعبة أول مرة')}</dd><dt>Path of Exile 1 / 2</dt><dd>${tr('الموت فقط، وينحسب موت اللي معك في البارتي')}</dd></dl>

      ${head('quality', tr('الجودة'))}
      ${set(tr('الدقة'), '', seg('resolution', [['native', tr('دقة الشاشة')], ['1440', '1440p'], ['1080', '1080p'], ['720', '720p']]))}
      ${set(tr('الفريمات'), '', seg('fps', [[30, '30'], [60, '60'], [120, '120']]))}
      ${set(tr('الجودة'), `${tr('الدقيقة تقريبًا')} <span class="num" dir="ltr">${bytes(e.clip)}</span>${tr('، وساعة التسجيل')} <span class="num" dir="ltr">${bytes(e.hour)}</span>`, seg('quality', [['low', tr('خفيفة')], ['medium', tr('متوسطة')], ['high', tr('عالية')], ['ultra', tr('فائقة')], ['custom', tr('مخصصة')]]))}
      ${c.quality === 'custom' ? set(tr('البتريت'), tr('كل ما زاد زادت الجودة والحجم.'), `<div class="slider"><input type="range" min="2" max="100" value="${c.bitrateMbps}" data-range-key="bitrateMbps" data-unit=" Mbps" aria-label="${tr('البتريت')}"><output style="min-width:74px">${c.bitrateMbps} Mbps</output></div>`) : ''}
      ${set(tr('الترميز'), { h264: tr('يشتغل في كل مكان، وهو الأنسب للمشاركة.'), hevc: tr('حجم أصغر، لكن بعض البرامج ما تعرضه مباشرة.'), av1: tr('أصغر حجم بنفس الجودة. يحتاج RTX 40 أو أحدث، أو ما يعادلها.') }[c.codec], seg('codec', [['h264', 'H.264'], ['hevc', 'HEVC'], ['av1', 'AV1']]))}
      ${this.encoderRow(set)}
      ${c.fps > 30 ? set(tr('توفير بدون لعبة'), tr('30 فريم على سطح المكتب والتصفح، ويرجع لفريماتك كاملة أول ما تفتح لعبة أو تبدأ تسجيل.'), sw('desktopSaver', tr('توفير بدون لعبة'))) : ''}
      ${this.saver() ? set(tr('توفير كرت الشاشة'), c.quality === 'custom' ? tr('يشتغل مع مستويات الجودة الجاهزة، مو مع البتريت المخصص.') : tr('يقلل حمل الكرت للنص تقريبًا وبنفس الجودة، مقابل حجم ملف أكبر لين 40%.'), sw('gpuSaver', tr('توفير كرت الشاشة'))) : ''}
      ${set(tr('الشاشة'), tr('التلقائي يلحق الشاشة اللي فيها اللعبة.'), `<select class="field" data-sel="monitor" data-num><option value="-1">${tr('تلقائي')}</option>${S.boot.monitors.map((m) => `<option value="${m.index}" ${m.index === c.monitor ? 'selected' : ''}>${tr('شاشة')} ${m.index + 1} (${m.w}×${m.h})</option>`).join('')}</select>`)}
      ${set(tr('إظهار مؤشر الماوس'), '', sw('cursor', tr('إظهار مؤشر الماوس')))}

      ${head('audio', tr('الصوت'))}
      ${set(tr('صوت الجهاز'), tr('اللعبة والمكالمات وكل شيء تسمعه.'), sw('systemAudio', tr('صوت الجهاز')))}
      ${c.systemAudio ? set(tr('مستوى اللعبة'), tr('وباقي البرامج. مستوى التسجيل فقط، وما يغيّر اللي تسمعه.'), slide('systemVolume')) + set(tr('مستوى ديسكورد'), st.engine.voice === 'unsupported' ? tr('نسخة ويندوز عندك ما تدعم فصل صوت ديسكورد، فيمشي مع مستوى اللعبة.') : tr('أصوات أصحابك. حطه 0 لو ما تبيهم في المقطع.'), slide('voiceVolume'), st.engine.voice === 'unsupported' ? 'err' : '') : ''}
      ${set(tr('المايك'), c.mic ? tr('صوتك ينسجل مع المقاطع.') : tr('مقفل، صوتك ما ينسجل.'), (c.mic ? slide('micVolume') : '') + sw('mic', tr('المايك')))}
      ${c.mic ? set(tr('أي مايك'), '', `<select class="field" data-sel="micDevice"><option value="">${tr('الافتراضي في ويندوز')}</option>${(S.boot.mics || []).map((m) => `<option value="${esc(m.id)}" ${m.id === c.micDevice ? 'selected' : ''}>${esc(m.name)}</option>`).join('')}</select>`) : ''}
      ${set(tr('تأخير الصوت'), tr('حرّكه فقط لو لاحظت الصوت سابق الصورة أو متأخر عنها.'), `<div class="slider"><input type="range" min="-300" max="300" step="10" value="${c.audioOffsetMs}" data-range-key="audioOffsetMs" data-unit=" ms" aria-label="${tr('تأخير الصوت')}"><output style="min-width:60px">${c.audioOffsetMs} ms</output></div>`)}

      ${head('keys', tr('الاختصارات'))}
      ${keyRow('save', tr('احفظ آخر لقطة'), replayName(c.replays[0]))}
      ${this.replays(c, st)}
      ${keys.map((x) => keyRow(...x)).join('')}

      ${head('store', tr('التخزين'))}
      <div class="set"><div><b>${tr('مجلد المقاطع')}</b><small class="path">${esc(c.clipsDir)}</small></div><button class="btn" data-pick>${icon('folder')} ${tr('غيّره')}</button></div>
      ${set(tr('حد المساحة'), c.storageLimitGB ? `${tr('المستخدم')} <span class="num" dir="ltr">${bytes(S.clips.reduce((a, x) => a + (x.kind ? x.size : 0), 0))}</span>. ${tr('ننبّهك لما يبقى 10%، ولما يمتلي ينحذف الأقدم نهائيًا. المفضلة واللي عليها تقييم ما تنحذف أبدًا.')}` : `${tr('بدون حد. المتبقي في القرص')} <span class="num" dir="ltr">${bytes(Math.max(st.diskFree, 0))}</span>`, `<select class="field" data-sel="storageLimitGB" data-num>${[0, 20, 50, 100, 200, 500].concat([0, 20, 50, 100, 200, 500].includes(c.storageLimitGB) ? [] : [c.storageLimitGB]).map((g) => `<option value="${g}" ${g === c.storageLimitGB ? 'selected' : ''}>${g ? g + ' GB' : tr('بدون حد')}</option>`).join('')}</select>`)}

      ${head('games', tr('الألعاب'))}
      <p class="set" style="min-height:0"><span><small>${tr('البرنامج يعرف الألعاب لحاله. لو غلط بشيء عدّله هنا. تطلع هنا البرامج اللي فتحتها وهو شغال.')}</small></span></p>
      <div class="apps" data-apps></div>

      ${head('general', tr('عام'))}
      ${set(tr('لغة البرنامج'), '', seg('language', [['ar', 'العربية'], ['en', 'English']]))}
      ${set(tr('يشتغل مع بداية ويندوز'), tr('يبدأ الريبلاي لحاله أول ما يشتغل الجهاز.'), sw('autostart', tr('يشتغل مع بداية ويندوز')))}
      ${c.autostart ? set(tr('يبدأ مصغّر في الدرج'), c.startHidden ? tr('أيقونة جنب الساعة فقط، بدون نافذة.') : tr('تطلع لك نافذة المكتبة مع بداية ويندوز.'), sw('startHidden', tr('يبدأ مصغّر في الدرج'))) : ''}
      ${set(tr('اختصار البرنامج'), tr('يحطه على سطح المكتب وفي قائمة ابدأ.'), `<button class="btn" data-short>${tr('حط اختصار')}</button>`)}
      ${set(tr('إشعار فوق اللعبة'), tr('يطلع لك أنت فقط، وما يظهر في الكليب.'), sw('toast', tr('إشعار فوق اللعبة')))}
      ${set(tr('صوت تأكيد الحفظ'), '', sw('sound', tr('صوت تأكيد الحفظ')))}
      ${set(tr('إغلاق البرنامج بالكامل'), tr('إغلاق النافذة يخليه شغال بالخلفية. هذا يوقف كل شيء.'), `<button class="btn danger" data-quit>${tr('أغلقه')}</button>`)}
      <p style="color:var(--faint);font-size:12px;padding-top:18px">${tr('لقطة')} ${esc(S.boot.version)} · ${esc([...new Set((S.boot.gpus || []).map((g) => g.name))].join(tr('، ')))}</p></section></div>`;

    $$('[data-seg]', v).forEach((b) => { b.onclick = () => this.save({ [b.dataset.seg]: ['fps', 'autoClipKills', 'autoClipSeconds'].includes(b.dataset.seg) ? +b.dataset.val : b.dataset.val }); });
    $$('[data-sw]', v).forEach((b) => { b.onchange = () => this.save({ [b.dataset.sw]: b.checked }); });
    $$('[data-sel]', v).forEach((b) => { b.onchange = () => (b.value === 'custom' ? this.customDuration(b) : this.save({ [b.dataset.sel]: 'num' in b.dataset ? +b.value : b.value })); });
    $$('[data-range-key]', v).forEach((b) => { b.oninput = () => { b.nextElementSibling.textContent = b.value + (b.dataset.unit || '%'); }; b.onchange = () => this.save({ [b.dataset.rangeKey]: +b.value }); });
    $$('[data-key]', v).forEach((b) => { b.onclick = () => this.record(b); });
    this.bindReplays(v);
    $$('[data-clear]', v).forEach((b) => { b.onclick = () => this.save({ hotkeys: { [b.dataset.clear]: '' } }); });
    $('[data-pick]', v).onclick = () => attempt(async () => { const r = await act('pick-folder'); if (r.path) { S.config.clipsDir = r.path; this.render(); loadClips(); } });
    $('[data-short]', v).onclick = () => attempt(async () => { await act('shortcut'); toast(tr('انحط الاختصار على سطح المكتب')); });
    $('[data-quit]', v).onclick = async () => {
      if (!await confirmBox({ title: tr('تقفل البرنامج؟'), text: tr('يوقف الريبلاي، ولو فيه تسجيل شغال ينحفظ أول.'), yes: tr('أغلقه') })) return;
      S.stop();
      await act('quit').catch(() => {});
      document.body.innerHTML = `<div class="empty" style="padding-top:38vh"><b>${tr('انقفل البرنامج')}</b><span>${tr('تقدر تسكّر هذي النافذة.')}</span></div>`;
      setTimeout(() => window.close(), 700);
    };
    fillAll(v);
    v.scrollTop = top;
    const tabs = $$('[data-jump]', v), bar = $('.jump', v);
    const spy = () => {
      const edge = v.getBoundingClientRect().top + bar.offsetHeight + 40;
      let now = tabs[0];
      for (const t of tabs) if ($('#s-' + t.dataset.jump).getBoundingClientRect().top <= edge) now = t;
      if (v.scrollTop + v.clientHeight >= v.scrollHeight - 4) now = tabs.at(-1);
      tabs.forEach((t) => { t.classList.toggle('on', t === now); t.toggleAttribute('aria-current', t === now); });
    };
    tabs.forEach((t) => { t.onclick = () => { v.scrollTop += $('#s-' + t.dataset.jump).getBoundingClientRect().top - v.getBoundingClientRect().top - bar.offsetHeight - 8; }; });
    v.onscroll = () => (S.view.name === 'settings' ? spy() : (v.onscroll = null));
    spy();
    this.apps();
  },

  encoderRow(set) {
    const names = (S.boot.gpus || []).map((g) => g.name.toLowerCase()), has = (x) => names.some((n) => n.includes(x));
    const opts = [['auto', tr('تلقائي (الأخف)')], has('nvidia') && ['nvenc', 'NVIDIA'], has('intel') && ['qsv', 'Intel'], (has('amd') || has('radeon')) && ['amf', 'AMD'], ['cpu', tr('المعالج')]].filter(Boolean);
    const now = S.state.engine.pipeline;
    return set(tr('كرت الترميز'), `${opts.length > 3 ? tr('التلقائي يستخدم الكرت الموصول بالشاشة، فيبقى الثاني للعبة. ') : ''}${now ? `${tr('المستخدم الآن:')} <span dir="ltr">${esc(now)}</span>` : ''}`,
      `<select class="field" data-sel="encoder">${opts.map(([k, t]) => `<option value="${k}" ${k === S.config.encoder ? 'selected' : ''}>${t}</option>`).join('')}</select>`);
  },

  DURS: [15, 30, 60, 120, 300, 600],

  /** إعدادات مصغرة تحت اختصار الحفظ: الأساسي أول سطر، وتحته أي مدد يضيفها المستخدم باختصاراتها */
  replays(c, st) {
    const opt = (v, t, now) => `<option value="${v}" ${v === now ? 'selected' : ''}>${t}</option>`;
    const rows = c.replays.map((r, n) => {
      const er = n && st.keyErrors?.[r.id], durs = !r.seconds || this.DURS.includes(r.seconds) ? this.DURS : [...this.DURS, r.seconds].sort((a, b) => a - b);
      const afters = [0, 5, 10, 15, 30].includes(r.after) ? [0, 5, 10, 15, 30] : [0, 5, 10, 15, 30, r.after].sort((a, b) => a - b);
      return `<li class="rep" data-rep="${n}">${n ? `<button class="btn key" data-key="${r.id}" aria-label="${tr('اختصار')} ${replayName(r)}">${esc(c.hotkeys[r.id]) || tr('اختر اختصار')}</button>` : `<span>${tr('الأساسي')}</span>`}
        <select class="field" data-rs aria-label="${tr('المدة')}">${durs.map((d) => opt(d, cap(tr('آخر ') + length(d)), r.seconds)).join('')}${opt(0, cap(tr('من آخر علامة')), r.seconds)}<option value="custom">${tr('مدة ثانية…')}</option></select>
        <select class="field" data-ra aria-label="${tr('يكمّل بعد الضغطة')}">${afters.map((d) => opt(d, d ? `${tr('ويكمّل')} ${brief(d)}` : tr('بدون تكملة'), r.after)).join('')}</select>
        <label class="tick" title="${tr('بعد الحفظ تلصقه على طول بـ Ctrl+V')}"><input type="checkbox" data-rc ${r.copy ? 'checked' : ''}><span>${tr('انسخه')}</span></label>
        ${n ? `<button class="btn icon" data-rx title="${tr('احذفه')}" aria-label="${tr('احذف')} ${replayName(r)}">${icon('x')}</button>` : '<i></i>'}${er ? `<small class="err">${esc(er)}</small>` : ''}</li>`;
    }).join('');
    return `<div class="reps"><ul>${rows}</ul>${c.replays.length < 50 ? `<button class="add" data-radd>${icon('plus')} ${tr('أضف مدة ثانية باختصار لحالها')}</button>` : ''}</div>`;
  },

  bindReplays(v) {
    const list = () => structuredClone(S.config.replays), put = (n, p) => { const l = list(); Object.assign(l[n], p); return this.save({ replays: l }); };
    $$('.rep', v).forEach((row) => {
      const n = +row.dataset.rep;
      $('[data-rs]', row).onchange = (e) => (e.target.value === 'custom' ? this.customDuration(e.target, S.config.replays[n].seconds, (s) => put(n, { seconds: s })) : put(n, { seconds: +e.target.value }));
      $('[data-ra]', row).onchange = (e) => put(n, { after: +e.target.value });
      $('[data-rc]', row).onchange = (e) => put(n, { copy: e.target.checked });
      if (n) $('[data-rx]', row).onclick = () => { const l = list(); l.splice(n, 1); return this.save({ replays: l }); };
    });
    const add = $('[data-radd]', v);
    if (add) add.onclick = async () => {
      const l = list(), used = l.map((r) => r.seconds), id = Array.from({ length: 49 }, (_, i) => 'save' + (i + 2)).find((x) => !l.some((r) => r.id === x));
      l.push({ id, seconds: this.DURS.find((d) => !used.includes(d)) || 30, after: 0, copy: false });
      await this.save({ replays: l });
      const b = $(`[data-key="${id}"]`);
      if (b && !S.config.hotkeys[id]) this.record(b); else b?.focus();
    };
  },

  keyName(id) {
    const r = S.config.replays.find((x) => x.id === id);
    return r ? `${tr('ريبلاي')} ${replayName(r)}` : $(`[data-key="${id}"]`).closest('.set').querySelector('b').textContent;
  },

  customDuration(sel, now, save) {
    const i = document.createElement('input');
    i.type = 'number'; i.min = 5; i.max = 1200; i.value = now || 45; i.className = 'field'; i.style.width = '110px';
    i.setAttribute('aria-label', tr('المدة بالثواني، من 5 إلى 1200')); i.title = tr('بالثواني، من 5 إلى 1200');
    i.onkeydown = (e) => { if (e.key === 'Enter') i.blur(); };
    i.onblur = () => save(Math.min(Math.max(Math.round(+i.value) || 30, 5), 1200));
    sel.replaceWith(i); i.focus(); i.select();
  },

  /** اختصارات معروفة لبرامج ثانية، ما يبلّغ عنها ويندوز لأنها ما تحجزها عنده */
  taken(combo) {
    if (/^Alt\+(Z|R|F1|F2|F3|F9|F10|F12)$/.test(combo)) return 'NVIDIA App';
    if (/^(Alt\+(F4|Tab|Escape|Space)|Ctrl\+(Shift\+)?Escape|Ctrl\+[ACVXZYSF]|PrintScreen|Alt\+PrintScreen)$/i.test(combo)) return tr('ويندوز');
    return '';
  },

  /** ينتظر المستخدم يضغط الاختصار الجديد */
  record(btn) {
    if (this.recording) return;
    this.recording = true;
    act('keys-off').catch(() => {});
    btn.classList.add('rec');
    btn.textContent = tr('اضغط الأزرار…');
    const stop = async (combo) => {
      document.removeEventListener('keydown', key, true);
      btn.removeEventListener('blur', cancel);
      this.recording = false;
      await act('keys-on').catch(() => {});
      if (!combo) return this.render();
      const mine = btn.dataset.key, old = S.config.hotkeys[mine] || '', keys = { [mine]: combo };
      const other = Object.entries(S.config.hotkeys).find(([k, x]) => x === combo && k !== mine);
      const known = this.taken(combo);
      if (other) {
        const name = this.keyName(other[0]);
        if (!await confirmBox({ title: `${combo} ${tr('مستخدم في لقطة')}`, text: `${tr('الاختصار الآن لـ')} «${name}». ${old ? tr('تبي تبدّل بينهم؟') : tr('تبي تنقله هنا؟')}`, yes: old ? tr('بدّلهم') : tr('انقله'), danger: false })) return this.render();
        keys[other[0]] = old;
      } else if (known && !await confirmBox({ title: `${combo} ${tr('مستخدم في')} ${known}`, text: tr('لو كمّلت يمكن يشتغلون الاثنين مع بعض، أو يوقف الثاني.'), yes: tr('استخدمه بأي حال'), danger: false })) return this.render();
      await this.save({ hotkeys: keys });
      setTimeout(async () => { // ويندوز يرد لو الاختصار محجوز، وقتها نرجّع القديم
        const why = (await api('GET', 'boot').catch(() => null))?.state.keyErrors?.[mine];
        if (why) {
          toast(`${combo}: ${why}. ${tr('رجّعنا اختصارك السابق.')}`, { bad: true });
          await this.save({ hotkeys: other ? { [mine]: old, [other[0]]: combo } : { [mine]: old } });
        }
        if (S.view.name === 'settings') this.render();
      }, 350);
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
    const helper = /^(start_protected_game|eac_launcher|easyanticheat.*|beservice|belauncher|crashreportclient)\.exe$/;
    for (const [exe, r] of Object.entries(rules)) if (!map.has(exe) && !helper.test(exe) && (r.name || r.ignore || r.isGame)) map.set(exe, { exe, name: r.name || exe, isGame: !r.ignore });
    // اللعبة اللي لها أكثر من ملف تشغيل تطلع في سطر واحد، والتعديل ينطبق عليها كلها.
    const groups = new Map();
    for (const a of map.values()) {
      const name = rules[a.exe]?.name || a.name, g = groups.get(name.toLowerCase());
      if (g) { g.exes.push(a.exe); g.isGame ||= a.isGame; } else groups.set(name.toLowerCase(), { name, exes: [a.exe], isGame: a.isGame });
    }
    const list = [...groups.values()].sort((a, b) => b.isGame - a.isGame || a.name.localeCompare(b.name));
    if (!list.length) { box.innerHTML = `<small style="color:var(--faint)">${tr('افتح لعبة وارجع هنا، تلقاها بالقائمة.')}</small>`; return; }
    box.innerHTML = list.map((a) => `<div class="approw"><input class="field" value="${esc(a.name)}" aria-label="${tr('اسم المجلد')}" ${a.isGame ? '' : 'disabled'} maxlength="60"><code title="${esc(a.exes.join('\n'))}">${esc(a.exes[0])}${a.exes.length > 1 ? ' +' + (a.exes.length - 1) : ''}</code>
      <div class="seg"><button data-g="1" class="${a.isGame ? 'on' : ''}">${tr('لعبة')}</button><button data-g="" class="${a.isGame ? '' : 'on'}">${tr('مو لعبة')}</button></div></div>`).join('');
    $$('.approw', box).forEach((row, n) => {
      const put = async (r) => { await this.save({ games: Object.fromEntries(list[n].exes.map((exe) => [exe, { ...rules[exe], ...r }])) }); setTimeout(() => this.apps(), 1300); };
      $('input', row).onchange = (e) => put({ name: e.target.value.trim() });
      $$('[data-g]', row).forEach((b) => { b.onclick = () => put(b.dataset.g ? { isGame: true, ignore: false } : { ignore: true, isGame: false }); });
    });
  },
};
