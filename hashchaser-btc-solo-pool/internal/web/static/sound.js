/* HashChaserUK hcukPOOL — Sound System (Silent by default, per-event controls, custom upload, quiet hours) */
(function () {
  const BUILTINS = {
    meteor: '/sounds/meteor-whoosh.mp3',
    new_block: '/sounds/sonar-ping.mp3',
    personal_best: '/sounds/pb-swell.mp3',
    block_found_A: '/sounds/supernova-A-deep-boom.mp3',
    block_found_B: '/sounds/supernova-B-implosion-blast.mp3'
  };

  function getCoin() {
    try {
      return (window.HCUK_CosmosState && window.HCUK_CosmosState.coin_profile && window.HCUK_CosmosState.coin_profile.coin) || 'btc';
    } catch (_) { return 'btc'; }
  }

  function storageKey() {
    return 'hcuk_sound_cfg_v1_' + getCoin();
  }

  function defaultConfig() {
    const coin = getCoin();
    return {
      masterEnabled: false, // silent by default
      quietEnabled: false,
      quietStart: '22:00',
      quietEnd: '07:00',
      events: {
        meteor:        { enabled: true, volume: 0.70, customDataUrl: '', customName: '' },
        new_block:     { enabled: coin !== 'dgb', volume: 0.55, customDataUrl: '', customName: '' }, // OFF by default on DGB (15s blocks)
        personal_best: { enabled: true, volume: 0.75, customDataUrl: '', customName: '' },
        block_found:   { enabled: true, volume: 0.90, preset: 'A', customDataUrl: '', customName: '' }
      }
    };
  }

  function loadConfig() {
    const def = defaultConfig();
    try {
      const raw = localStorage.getItem(storageKey());
      if (!raw) return def;
      const parsed = JSON.parse(raw);
      const out = Object.assign({}, def, parsed);
      out.events = {};
      for (const k of Object.keys(def.events)) {
        out.events[k] = Object.assign({}, def.events[k], (parsed.events && parsed.events[k]) || {});
      }
      return out;
    } catch (_) {
      return def;
    }
  }

  function saveConfig(cfg) {
    try {
      localStorage.setItem(storageKey(), JSON.stringify(cfg));
    } catch (e) {
      console.warn('Could not persist sound config:', e);
    }
  }

  function inQuietHours(cfg) {
    if (!cfg || !cfg.quietEnabled) return false;
    const now = new Date();
    const curMin = now.getHours() * 60 + now.getMinutes();
    const parseHM = (s, fb) => {
      const m = String(s || '').match(/^(\d{1,2}):(\d{2})$/);
      if (!m) return fb;
      return Math.min(23, Number(m[1])) * 60 + Math.min(59, Number(m[2]));
    };
    const start = parseHM(cfg.quietStart, 22 * 60);
    const end = parseHM(cfg.quietEnd, 7 * 60);
    if (start === end) return false;
    if (start < end) return curMin >= start && curMin < end;
    return curMin >= start || curMin < end; // wraps midnight
  }

  function resolveSource(eventKey, evCfg) {
    if (evCfg && evCfg.customDataUrl) return evCfg.customDataUrl;
    if (eventKey === 'block_found') {
      return (evCfg && evCfg.preset === 'B') ? BUILTINS.block_found_B : BUILTINS.block_found_A;
    }
    return BUILTINS[eventKey] || '';
  }

  const lastPlayedAt = {};

  function play(eventKey, forceTest) {
    const cfg = loadConfig();
    const evCfg = cfg.events && cfg.events[eventKey];
    if (!evCfg) return;
    if (!forceTest) {
      if (!cfg.masterEnabled) return;
      if (!evCfg.enabled) return;
      if (inQuietHours(cfg)) return;
      const now = Date.now();
      const cooldown = eventKey === 'new_block' ? 2500 : 800;
      if (lastPlayedAt[eventKey] && now - lastPlayedAt[eventKey] < cooldown) return;
      lastPlayedAt[eventKey] = now;
    }
    const src = resolveSource(eventKey, evCfg);
    if (!src) return;
    try {
      const audio = new Audio(src);
      audio.volume = Math.max(0, Math.min(1, Number(evCfg.volume != null ? evCfg.volume : 0.7)));
      const p = audio.play();
      if (p && typeof p.catch === 'function') p.catch(() => {});
    } catch (_) {}
  }

  window.HCUK_Sound = {
    loadConfig,
    saveConfig,
    defaultConfig,
    play,
    inQuietHours,
    BUILTINS
  };
})();
