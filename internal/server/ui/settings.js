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
    return { mbps: k / 1000, clip: ((k * 1000) / 8) * c.replaySeconds, hour: ((k * 1000) / 8) * 3600 };
  },

  render() {
    const v = $('#view'), c = S.config, top = v.scrollTop, st = S.state, e = this.estimate();
    const seg = (key, opts) => `<div class="seg" role="group">${opts.map(([val, t]) => `<button data-seg="${key}" data-val="${val}" class="${String(c[key]) === String(val) ? 'on' : ''}" aria-pressed="${String(c[key]) === String(val)}">${t}</button>`).join('')}</div>`;
    const sw = (key, label) => `<input type="checkbox" class="switch" role="switch" data-sw="${key}" aria-label="${label}" ${c[key] ? 'checked' : ''}>`;
    const set = (t, d, ctl, cls = '') => `<div class="set"><div><b>${t}</b>${d ? `<small class="${cls}">${d}</small>` : ''}</div>${ctl}</div>`;
    const slide = (key, max = 200) => `<div class="slider"><input type="range" min="0" max="${max}" step="5" value="${c[key]}" data-range-key="${key}" aria-label="${tr('المستوى')}"><output>${c[key]}%</output></div>`;
    const durs = [15, 30, 60, 120, 300, 600];
    const keys = [['save', tr('احفظ آخر لقطة')], ['record', tr('ابدأ وأوقف التسجيل')], ['pause', tr('إيقاف مؤقت للخصوصية'), tr('يوقف الالتقاط بالكامل لين تكمّله.')], ['bookmark', tr('حط علامة على اللحظة'), tr('تطلع على شريط الوقت لما تفتح المقطع.')], ['open', tr('الشريط الجانبي'), tr('يطلع فوق اللعبة ويختفي بنفس الاختصار.')]];

    v.innerHTML = `<div class="settings"><h1>${tr('الإعدادات')}</h1>
      ${set(tr('لغة البرنامج'), '', seg('language', [['ar', 'العربية'], ['en', 'English']]))}
      <h2>${tr('الريبلاي')}</h2>
      ${set(tr('الريبلاي الفوري'), tr('يحتفظ بآخر لحظات طول الوقت، وما يحفظ شيء إلا لما تضغط الاختصار.'), sw('replayEnabled', tr('الريبلاي الفوري')))}
      ${set(tr('مدة الكليب'), '', `<select class="field" data-sel="replaySeconds" data-num>${(durs.includes(c.replaySeconds) ? durs : [...durs, c.replaySeconds].sort((a, b) => a - b)).map((d) => `<option value="${d}" ${d === c.replaySeconds ? 'selected' : ''}>${length(d)}</option>`).join('')}<option value="custom">${tr('مدة ثانية…')}</option></select>`)}
      ${set(tr('متى يشتغل'), c.replayMode === 'games' ? tr('يرتاح تمامًا وأنت على سطح المكتب، ويشتغل أول ما تفتح لعبة.') : tr('يشتغل دايمًا. كليبات سطح المكتب تروح لمجلد لحالها.'), seg('replayMode', [['always', tr('دايمًا')], ['games', tr('مع الألعاب فقط')]]))}

      <h2>${tr('الجودة')}</h2>
      ${set(tr('الدقة'), '', seg('resolution', [['native', tr('دقة الشاشة')], ['1440', '1440p'], ['1080', '1080p'], ['720', '720p']]))}
      ${set(tr('الفريمات'), '', seg('fps', [[30, '30'], [60, '60'], [120, '120']]))}
      ${set(tr('الجودة'), `${tr('الكليب الواحد تقريبًا')} <span class="num" dir="ltr">${bytes(e.clip)}</span>${tr('، وساعة التسجيل')} <span class="num" dir="ltr">${bytes(e.hour)}</span>`, seg('quality', [['low', tr('خفيفة')], ['medium', tr('متوسطة')], ['high', tr('عالية')], ['ultra', tr('فائقة')], ['custom', tr('مخصصة')]]))}
      ${c.quality === 'custom' ? set(tr('البتريت'), tr('كل ما زاد زادت الجودة والحجم.'), `<div class="slider"><input type="range" min="2" max="100" value="${c.bitrateMbps}" data-range-key="bitrateMbps" data-unit=" Mbps" aria-label="${tr('البتريت')}"><output style="min-width:74px">${c.bitrateMbps} Mbps</output></div>`) : ''}
      ${set(tr('الترميز'), { h264: tr('يشتغل في كل مكان، وهو الأنسب للمشاركة.'), hevc: tr('حجم أصغر، لكن بعض البرامج ما تعرضه مباشرة.'), av1: tr('أصغر حجم بنفس الجودة. يحتاج RTX 40 أو أحدث، أو ما يعادلها.') }[c.codec], seg('codec', [['h264', 'H.264'], ['hevc', 'HEVC'], ['av1', 'AV1']]))}
      ${this.encoderRow(set)}
      ${this.saver() ? set(tr('توفير كرت الشاشة'), c.quality === 'custom' ? tr('يشتغل مع مستويات الجودة الجاهزة، مو مع البتريت المخصص.') : tr('يقلل حمل الكرت للنص تقريبًا وبنفس الجودة، مقابل حجم ملف أكبر لين 40%.'), sw('gpuSaver', tr('توفير كرت الشاشة'))) : ''}
      ${set(tr('الشاشة'), tr('التلقائي يلحق الشاشة اللي فيها اللعبة.'), `<select class="field" data-sel="monitor" data-num><option value="-1">${tr('تلقائي')}</option>${S.boot.monitors.map((m) => `<option value="${m.index}" ${m.index === c.monitor ? 'selected' : ''}>${tr('شاشة')} ${m.index + 1} (${m.w}×${m.h})</option>`).join('')}</select>`)}
      ${set(tr('إظهار مؤشر الماوس'), '', sw('cursor', tr('إظهار مؤشر الماوس')))}

      <h2>${tr('الصوت')}</h2>
      ${set(tr('صوت الجهاز'), tr('اللعبة والمكالمات وكل شيء تسمعه.'), (c.systemAudio ? slide('systemVolume') : '') + sw('systemAudio', tr('صوت الجهاز')))}
      ${set(tr('المايك'), c.mic ? tr('صوتك ينسجل مع المقاطع.') : tr('مقفل، صوتك ما ينسجل.'), (c.mic ? slide('micVolume') : '') + sw('mic', tr('المايك')))}
      ${c.mic ? set(tr('أي مايك'), '', `<select class="field" data-sel="micDevice"><option value="">${tr('الافتراضي في ويندوز')}</option>${(S.boot.mics || []).map((m) => `<option value="${esc(m.id)}" ${m.id === c.micDevice ? 'selected' : ''}>${esc(m.name)}</option>`).join('')}</select>`) : ''}
      ${set(tr('تأخير الصوت'), tr('حرّكه فقط لو لاحظت الصوت سابق الصورة أو متأخر عنها.'), `<div class="slider"><input type="range" min="-300" max="300" step="10" value="${c.audioOffsetMs}" data-range-key="audioOffsetMs" data-unit=" ms" aria-label="${tr('تأخير الصوت')}"><output style="min-width:60px">${c.audioOffsetMs} ms</output></div>`)}

      <h2>${tr('الاختصارات')}</h2>
      ${keys.map(([k, t, d]) => { const er = st.keyErrors?.[k]; return set(t, er ? esc(er) : d || '', `<button class="btn icon" data-clear="${k}" title="${tr('بدون اختصار')}" aria-label="${tr('امسح الاختصار')}" ${c.hotkeys[k] ? '' : 'disabled'}>${icon('x')}</button><button class="btn key" data-key="${k}">${esc(c.hotkeys[k]) || tr('بدون')}</button>`, er ? 'err' : ''); }).join('')}

      <h2>${tr('الحفظ')}</h2>
      <div class="set"><div><b>${tr('مجلد المقاطع')}</b><small class="path">${esc(c.clipsDir)}</small></div><button class="btn" data-pick>${icon('folder')} ${tr('غيّره')}</button></div>
      ${set(tr('حد المساحة'), c.storageLimitGB ? `${tr('المستخدم')} <span class="num" dir="ltr">${bytes(S.clips.reduce((a, x) => a + x.size, 0))}</span>. ${tr('ننبّهك لما يبقى 10%، ولما يمتلي ينحذف الأقدم نهائيًا. المفضلة واللي عليها تقييم ما تنحذف أبدًا.')}` : `${tr('بدون حد. المتبقي في القرص')} <span class="num" dir="ltr">${bytes(Math.max(st.diskFree, 0))}</span>`, `<select class="field" data-sel="storageLimitGB" data-num>${[0, 20, 50, 100, 200, 500].concat([0, 20, 50, 100, 200, 500].includes(c.storageLimitGB) ? [] : [c.storageLimitGB]).map((g) => `<option value="${g}" ${g === c.storageLimitGB ? 'selected' : ''}>${g ? g + ' GB' : tr('بدون حد')}</option>`).join('')}</select>`)}

      <h2>${tr('الألعاب')}</h2>
      <p class="set" style="min-height:0"><span><small>${tr('البرنامج يعرف الألعاب لحاله. لو غلط بشيء عدّله هنا. تطلع هنا البرامج اللي فتحتها وهو شغال.')}</small></span></p>
      <div class="apps" data-apps></div>

      <h2>${tr('عام')}</h2>
      ${set(tr('يشتغل مع بداية ويندوز'), tr('يفتح بالخلفية بدون نافذة.'), sw('autostart', tr('يشتغل مع بداية ويندوز')))}
      ${set(tr('اختصار البرنامج'), tr('يحطه على سطح المكتب وفي قائمة ابدأ.'), `<button class="btn" data-short>${tr('حط اختصار')}</button>`)}
      ${set(tr('إشعار فوق اللعبة'), tr('يطلع لك أنت فقط، وما يظهر في الكليب.'), sw('toast', tr('إشعار فوق اللعبة')))}
      ${set(tr('صوت تأكيد الحفظ'), '', sw('sound', tr('صوت تأكيد الحفظ')))}
      ${set(tr('إغلاق البرنامج بالكامل'), tr('إغلاق النافذة يخليه شغال بالخلفية. هذا يوقف كل شيء.'), `<button class="btn danger" data-quit>${tr('أغلقه')}</button>`)}
      <p style="color:var(--faint);font-size:12px;padding-top:18px">${tr('لقطة')} ${esc(S.boot.version)} · ${esc([...new Set((S.boot.gpus || []).map((g) => g.name))].join(tr('، ')))}</p></div>`;

    $$('[data-seg]', v).forEach((b) => { b.onclick = () => this.save({ [b.dataset.seg]: b.dataset.seg === 'fps' ? +b.dataset.val : b.dataset.val }); });
    $$('[data-sw]', v).forEach((b) => { b.onchange = () => this.save({ [b.dataset.sw]: b.checked }); });
    $$('[data-sel]', v).forEach((b) => { b.onchange = () => (b.value === 'custom' ? this.customDuration(b) : this.save({ [b.dataset.sel]: 'num' in b.dataset ? +b.value : b.value })); });
    $$('[data-range-key]', v).forEach((b) => { b.oninput = () => { b.nextElementSibling.textContent = b.value + (b.dataset.unit || '%'); }; b.onchange = () => this.save({ [b.dataset.rangeKey]: +b.value }); });
    $$('[data-key]', v).forEach((b) => { b.onclick = () => this.record(b); });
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
    v.scrollTop = top;
    this.apps();
  },

  encoderRow(set) {
    const names = (S.boot.gpus || []).map((g) => g.name.toLowerCase()), has = (x) => names.some((n) => n.includes(x));
    const opts = [['auto', tr('تلقائي (الأخف)')], has('nvidia') && ['nvenc', 'NVIDIA'], has('intel') && ['qsv', 'Intel'], (has('amd') || has('radeon')) && ['amf', 'AMD'], ['cpu', tr('المعالج')]].filter(Boolean);
    const now = S.state.engine.pipeline;
    return set(tr('كرت الترميز'), `${opts.length > 3 ? tr('التلقائي يستخدم الكرت الموصول بالشاشة، فيبقى الثاني للعبة. ') : ''}${now ? `${tr('المستخدم الآن:')} <span dir="ltr">${esc(now)}</span>` : ''}`,
      `<select class="field" data-sel="encoder">${opts.map(([k, t]) => `<option value="${k}" ${k === S.config.encoder ? 'selected' : ''}>${t}</option>`).join('')}</select>`);
  },

  customDuration(sel) {
    const i = document.createElement('input');
    i.type = 'number'; i.min = 5; i.max = 1200; i.value = S.config.replaySeconds; i.className = 'field'; i.style.width = '110px';
    i.setAttribute('aria-label', tr('المدة بالثواني، من 5 إلى 1200')); i.title = tr('بالثواني، من 5 إلى 1200');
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
    btn.textContent = tr('اضغط الأزرار…');
    const stop = async (combo) => {
      document.removeEventListener('keydown', key, true);
      btn.removeEventListener('blur', cancel);
      this.recording = false;
      await act('keys-on').catch(() => {});
      if (!combo) return this.render();
      const other = Object.entries(S.config.hotkeys).find(([k, x]) => x === combo && k !== btn.dataset.key);
      if (other) { toast(tr('هذا الاختصار مستخدم لشيء ثاني في البرنامج'), { bad: true }); return this.render(); }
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
