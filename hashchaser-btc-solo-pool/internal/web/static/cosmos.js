// HashChaser Cosmos 3D Block & Orbit Renderer (v1.0.0-beta.14)
(function () {
  const stars = Array.from({ length: 150 }, () => ({
    x: Math.random(),
    y: Math.random(),
    r: Math.random() * 1.35 + 0.3,
    a: Math.random() * 0.65 + 0.2,
    sp: Math.random() * 0.015 + 0.004
  }));

  // Live share-pulse beams & outer forcefield impacts
  const shareBeams = [];
  const shieldRipples = [];
  const blockCelebrations = [];
  const newBlockPulses = [];
  const ambientMeteors = [];
  const nearMissMeteors = [];
  let ambientMeteorTimer = 1.8;


  function coinAccent(coin) {
    const c = String(coin || '').toLowerCase();
    if (c === 'dgb') return '#0088FF';
    if (c === 'bch') return '#0AC18E';
    return '#F7931A';
  }
  function activeAccentHex(st) {
    const coin = (st && st.coin_profile && st.coin_profile.coin) || 'btc';
    if (st && st.coin_profile && st.coin_profile.accent_hex) return st.coin_profile.accent_hex;
    if (coin === 'dgb') return '#0088FF';
    if (coin === 'bch') return '#0AC18E';
    return '#F7931A';
  }
  function hexToRgbTuple(hex) {
    const m = String(hex || '#F7931A').replace('#', '');
    if (m.length !== 6) return [247, 147, 26];
    return [parseInt(m.slice(0, 2), 16), parseInt(m.slice(2, 4), 16), parseInt(m.slice(4, 6), 16)];
  }

  // Trigger a Near-Miss Meteor (>1% of network diff) in the coin colour
  window.HCUK_TriggerNearMiss = function (payload) {
    const p = payload || {};
    const ang = -0.35 + (Math.random() - 0.5) * 0.45;
    nearMissMeteors.push({
      t: 0,
      duration: 2.4,
      worker: p.worker || 'Miner',
      pct: Number(p.pct_of_diff || 0),
      diff: Number(p.share_diff || 0),
      sx: 0.08 + Math.random() * 0.16,
      sy: 0.12 + Math.random() * 0.25,
      ang: ang,
      color: activeAccentHex(window.HCUK_CosmosState)
    });
    if (nearMissMeteors.length > 6) nearMissMeteors.shift();
    if (window.HCUK_Sound) window.HCUK_Sound.play('meteor');
  };
  const shieldShards = [];
  const workerPositions = new Map(); // workerName -> { x, y, nx, ny, ringIdx, ang, port }
  const workerOrbitState = new Map(); // workerName -> { phase, speed, tilt, normR, lastBest }
  const minerPBCelebrations = new Map(); // workerName -> { diff, startedAt, expiresAt }
  // beta.7: pixel-coordinate particles are scoped per canvas (dash vs fs) so Dashboard
  // coordinates never leak a ghost sparkle cluster onto Fullscreen Cosmos.
  const forgeSparksByCanvas = { dash: [], fs: [] }; // { x, y, vx, vy, life, maxLife, color, size }
  const shootingCometsByCanvas = { dash: [], fs: [] }; // { x, y, vx, vy, life, maxLife, len, width }
  const hitTargets = { dash: [], fs: [] }; // clickable distant systems / orbiting miners

  // ---------- Cosmos BTC<->BCH Focus-Swap State ----------
  const focusState = {
    mode: 'home', // 'home' | 'sibling' | 'external'
    extTarget: null, // { label, devs, color }
    animStart: 0,
    animDur: 650,
    expiresAt: 0, // ms epoch, 0 = manual
    lastBannerTick: 0
  };

  function parseTimeoutMs(v) {
    switch (String(v || '30m').toLowerCase()) {
      case '15m': return 15 * 60 * 1000;
      case '30m': return 30 * 60 * 1000;
      case '1h':  return 60 * 60 * 1000;
      case 'manual': return 0;
      default: return 30 * 60 * 1000;
    }
  }

  function emitFocusChange() {
    window.dispatchEvent(new CustomEvent('hcuk:focus-changed', { detail: getFocusSnapshot() }));
  }

  function getAvailableSiblings(st) {
    if (!st) return [];
    if (Array.isArray(st.siblings) && st.siblings.length) {
      return st.siblings.filter(s => s && s.available);
    }
    return (st.sibling && st.sibling.available) ? [st.sibling] : [];
  }

  function getActiveSibling(st) {
    const list = getAvailableSiblings(st);
    if (!list.length) return null;
    if (focusState.siblingCoin) {
      const match = list.find(s => s.coin === focusState.siblingCoin);
      if (match) return match;
    }
    return list[0];
  }

  function getFocusSnapshot() {
    const st = window.HCUK_CosmosState || {};
    const homeProf = st.coin_profile || { coin: 'btc', ticker: 'BTC', accent_hex: '#F7931A', app_name: 'HashChaserUK BTC Pool' };
    const sib = getActiveSibling(st);
    const remMs = focusState.expiresAt > 0 ? Math.max(0, focusState.expiresAt - Date.now()) : 0;
    return {
      mode: focusState.mode,
      home: homeProf,
      sibling: sib,
      external: focusState.extTarget,
      expiresAt: focusState.expiresAt,
      remainingSec: Math.ceil(remMs / 1000)
    };
  }

  function focusSibling(coin) {
    const st = window.HCUK_CosmosState || {};
    const list = getAvailableSiblings(st);
    if (!list.length) return false;
    const target = coin ? list.find(s => s.coin === coin) : list[0];
    if (!target) return false;
    const timeoutStr = (st.visuals && st.visuals.cosmos_focus_timeout) || '30m';
    const ms = parseTimeoutMs(timeoutStr);
    focusState.mode = 'sibling';
    focusState.siblingCoin = target.coin || '';
    focusState.extTarget = null;
    focusState.animStart = performance.now();
    focusState.expiresAt = ms > 0 ? (Date.now() + ms) : 0;
    closeCosmosPopover();
    emitFocusChange();
    return true;
  }

  function focusExternal(label, devs, color) {
    const st = window.HCUK_CosmosState || {};
    const timeoutStr = (st.visuals && st.visuals.cosmos_focus_timeout) || '30m';
    const ms = parseTimeoutMs(timeoutStr);
    focusState.mode = 'external';
    focusState.extTarget = { label: label || 'External Pool', devs: devs || [], color: color || '#38BDF8' };
    focusState.animStart = performance.now();
    focusState.expiresAt = ms > 0 ? (Date.now() + ms) : 0;
    closeCosmosPopover();
    emitFocusChange();
    return true;
  }

  function returnHome() {
    if (focusState.mode === 'home') return false;
    focusState.mode = 'home';
    focusState.extTarget = null;
    focusState.animStart = performance.now();
    focusState.expiresAt = 0;
    closeCosmosPopover();
    emitFocusChange();
    return true;
  }

  window.HCUK_FocusSwap = { focusSibling, focusExternal, returnHome, getState: getFocusSnapshot };

  function fmtHashShort(hps) {
    const n = Number(hps || 0);
    if (n >= 1e15) return (n / 1e15).toFixed(2) + ' PH/s';
    if (n >= 1e12) return (n / 1e12).toFixed(2) + ' TH/s';
    if (n >= 1e9)  return (n / 1e9).toFixed(2) + ' GH/s';
    if (n >= 1e6)  return (n / 1e6).toFixed(1) + ' MH/s';
    if (n >= 1e3)  return (n / 1e3).toFixed(1) + ' kH/s';
    return n.toFixed(0) + ' H/s';
  }

  // Draws the native sibling (or distant home when swapped) hcukPOOL cluster in upper-right space
  function drawNativeCluster(ctx, W, H, clusterInfo, hitKind, hits, ptr, fullscreen, isPure, fsLabelsOff, driftX, driftY, slotIdx) {
    if (!clusterInfo) return;
    const slot = slotIdx || 0;
    const x = (slot === 0 ? Math.max(84, W - (fullscreen ? 128 : 88)) : Math.min(W - 84, fullscreen ? 128 : 88)) + driftX * 0.45;
    const y = (fullscreen ? 132 : 76) + driftY * 0.45;
    const accent = clusterInfo.accent || coinAccent(clusterInfo.coin);
    const baseR = fullscreen ? 26 : 19;
    const hovered = ptr && Math.hypot(ptr.x - x, ptr.y - y) <= baseR + 22;

    ctx.save();
    // Soft coin-tinted nebula glow
    const g = ctx.createRadialGradient(x, y, 2, x, y, baseR * 2.5);
    g.addColorStop(0, accent + (hovered ? '66' : '44'));
    g.addColorStop(0.55, accent + '18');
    g.addColorStop(1, 'rgba(0,0,0,0)');
    ctx.fillStyle = g;
    ctx.beginPath();
    ctx.arc(x, y, baseR * 2.5, 0, Math.PI * 2);
    ctx.fill();

    // Native hcukPOOL double ring
    ctx.strokeStyle = accent + (hovered ? 'EE' : '99');
    ctx.lineWidth = hovered ? 2.0 : 1.3;
    ctx.setLineDash([4, 3]);
    ctx.beginPath();
    ctx.arc(x, y, baseR + 7, 0, Math.PI * 2);
    ctx.stroke();
    ctx.setLineDash([]);

    // Mini spinning block inside the cluster
    ctx.save();
    ctx.translate(x, y);
    ctx.rotate(cubeSpinTime * 0.7);
    const bs = baseR * 0.62;
    ctx.fillStyle = accent + '33';
    ctx.strokeStyle = accent;
    ctx.lineWidth = 1.6;
    ctx.fillRect(-bs / 2, -bs / 2, bs, bs);
    ctx.strokeRect(-bs / 2, -bs / 2, bs, bs);
    ctx.restore();

    // Orbiting miner dots around the cluster
    const count = Math.min(8, Math.max(0, clusterInfo.minerCount || 0));
    for (let i = 0; i < count; i++) {
      const ang = simTime * 0.9 + (i / Math.max(1, count)) * Math.PI * 2;
      const mx = x + Math.cos(ang) * (baseR + 11);
      const my = y + Math.sin(ang) * (baseR * 0.62 + 7);
      ctx.fillStyle = '#2DD4BF';
      ctx.beginPath();
      ctx.arc(mx, my, fullscreen ? 3.2 : 2.5, 0, Math.PI * 2);
      ctx.fill();
    }

    if (!isPure && !fsLabelsOff) {
      ctx.textAlign = 'center';
      ctx.font = '700 ' + (fullscreen ? 12 : 10.5) + 'px Orb, sans-serif';
      ctx.fillStyle = '#FFFFFF';
      ctx.fillText('hcukPOOL ' + clusterInfo.ticker, x, y + baseR + 22);
      ctx.font = '500 ' + (fullscreen ? 10.5 : 9.5) + 'px ui-monospace, monospace';
      ctx.fillStyle = accent;
      ctx.fillText((clusterInfo.minerCount || 0) + ' rigs · ' + fmtHashShort(clusterInfo.hashrateHPS), x, y + baseR + 35);
      ctx.font = '500 9.5px sans-serif';
      ctx.fillStyle = hovered ? '#FFFFFF' : 'rgba(148,163,184,0.85)';
      ctx.fillText(hitKind === 'home-cluster' ? '⇄ Tap to return' : '⇄ Tap to focus', x, y + baseR + 47);
    }
    ctx.restore();

    if (hits) {
      hits.push({ kind: hitKind, coin: clusterInfo.coin || '', x, y, r: baseR + 24, label: 'hcukPOOL ' + clusterInfo.ticker });
    }
  }
  let poolPBCelebration = null; // { worker, diff, startedAt, expiresAt, nextCometAt }
  let lastKnownPoolBest = 0;
  let poolBestInitialized = false;
  const hoverState = { dash: { x: -999, y: -999 }, fs: { x: -999, y: -999 } };

  function workerHash(name) {
    let h = 2166136261 >>> 0;
    const s = String(name || '');
    for (let i = 0; i < s.length; i++) {
      h ^= s.charCodeAt(i);
      h = Math.imul(h, 16777619) >>> 0;
    }
    return h >>> 0;
  }

  function durationToMs(key) {
    switch (key) {
      case '15m': return 15 * 60 * 1000;
      case '1h': return 60 * 60 * 1000;
      case '4h': return 4 * 60 * 60 * 1000;
      case '12h': return 12 * 60 * 60 * 1000;
      case '24h': return 24 * 60 * 60 * 1000;
      case 'dismiss': return Infinity;
      default: return 60 * 60 * 1000;
    }
  }

  // Distinct tilted 3D orbital planes per port type, capped at 4 unique axes per port
  // so larger fleets stay clean and legible.
  const PORT_AXES = {
    Spark: [
      { inc: 0.92, asc: -0.25 },
      { inc: 1.18, asc: 0.48 },
      { inc: 0.72, asc: -0.82 },
      { inc: 1.30, asc: 1.12 }
    ],
    Orbit: [
      { inc: 0.85, asc: 0.15 },
      { inc: 1.12, asc: -0.58 },
      { inc: 0.65, asc: 0.88 },
      { inc: 1.26, asc: -1.18 }
    ],
    Supernova: [
      { inc: 0.98, asc: -0.42 },
      { inc: 1.22, asc: 0.65 },
      { inc: 0.76, asc: 1.28 },
      { inc: 1.34, asc: -1.02 }
    ],
    SV2: [
      { inc: 0.88, asc: 0.34 },
      { inc: 1.16, asc: -0.74 },
      { inc: 0.68, asc: -0.14 },
      { inc: 1.28, asc: 0.96 }
    ],
    Family: [
      { inc: 0.94, asc: -0.52 },
      { inc: 1.14, asc: 0.56 },
      { inc: 0.74, asc: 1.08 },
      { inc: 1.24, asc: -1.08 }
    ]
  };

  function getPortAxes(portName) {
    return PORT_AXES[portName] || PORT_AXES.Orbit;
  }

  function isHcukOS(ua) {
    return /hcukos/i.test(String(ua || ''));
  }

  // Smooth log10(hashrate) angular speed factor with gentle soft clamp:
  // ~0.35x for kH/s-MH/s, ~0.85x at 1 TH/s, ~1.15x at 6 TH/s, softly capped around ~1.55x for 125+ TH/s.
  function hashrateSpeedFactor(hps) {
    if (!hps || hps <= 0) return 0.55;
    const logH = Math.log10(Math.max(1e3, hps));
    if (logH <= 12.0) {
      return 0.35 + ((logH - 3.0) / 9.0) * 0.50;
    }
    return 0.85 + 0.70 * Math.tanh((logH - 12.0) * 0.62);
  }

  // Project a 3D orbital point (radius R, angle ang, inclination inc, ascending node asc)
  // into canvas (x, y) plus depth z and subtle perspective scale.
  function projectOrbit3D(cx, cy, rx, ry, ang, inc, asc) {
    const ox = Math.cos(ang) * rx;
    const oy = Math.sin(ang) * rx;
    const x1 = ox;
    const y1 = oy * Math.cos(inc);
    const z1 = oy * Math.sin(inc);
    const cosA = Math.cos(asc), sinA = Math.sin(asc);
    const x2 = x1 * cosA - y1 * sinA;
    const y2 = (x1 * sinA + y1 * cosA) * Math.min(1, (ry / Math.max(1, rx)) * 1.45);
    const z2 = z1;
    const depthNorm = Math.max(-1, Math.min(1, z2 / Math.max(1, rx)));
    const persp = 1 + depthNorm * 0.14;
    return {
      x: cx + x2 * persp,
      y: cy + y2 * persp,
      z: z2,
      depthNorm: depthNorm,
      scale: 0.84 + (depthNorm + 1) * 0.15
    };
  }

  // Map hashrate (H/s) to normalized orbit radius [0..1] on a log10 scale:
  // kH/s..GH/s rigs orbit closer in, multi-TH/s rigs orbit further out.
  function hashrateToNormR(hps, fallbackHash) {
    if (!hps || hps <= 0) {
      return 0.15 + ((fallbackHash % 100) / 100) * 0.55;
    }
    const logH = Math.log10(Math.max(1e3, hps)); // 1 kH/s = 3, 1 TH/s = 12, 30 TH/s = 13.48
    const norm = (logH - 3.0) / 10.5;
    return Math.max(0.04, Math.min(0.98, norm));
  }

  function getOrCreateOrbitState(workerName, hps, portName) {
    let st = workerOrbitState.get(workerName);
    const h = workerHash(workerName);
    const targetR = hashrateToNormR(hps, h);
    const axes = getPortAxes(portName);
    const axisIdx = (h >>> 4) % axes.length;
    if (!st) {
      const phase = ((h % 3600) / 3600) * Math.PI * 2;
      const tilt = (((h >>> 8) % 200) / 200 - 0.5) * 0.44; // flat-mode subtle tilt
      const speed = 0.34 * hashrateSpeedFactor(hps);
      st = { phase, ang: phase, speed, tilt, axisIdx, normR: targetR, lastBest: 0, lastFrameStamp: -1 };
      workerOrbitState.set(workerName, st);
    }
    return st;
  }

  let lastFrameT = performance.now() / 1000;
  let simTime = 0;
  let cubeSpinTime = 0;

  function portColor(name) {
    switch (name) {
      case 'Spark': return '#38BDF8';
      case 'Orbit': return '#F7931A';
      case 'Supernova': return '#A855F7';
      case 'SV2': return '#22C55E';
      case 'Family': return '#F472B6';
      default: return '#F7931A';
    }
  }

  function distantColor(key) {
    const k = String(key || '').toUpperCase();
    if (k === 'BCH') return '#22C55E';
    if (k === 'DGB') return '#0088FF';
    if (k === 'DGB') return '#38BDF8';
    if (k === 'XEC') return '#06B6D4';
    if (k === 'LTC/DOGE') return '#EAB308';
    if (k === 'XBT') return '#F472B6';
    if (k === 'BTC') return '#F7931A';
    // Stable deterministic accent for pool hostnames
    let h = 0;
    for (let i = 0; i < k.length; i++) h = (h * 31 + k.charCodeAt(i)) >>> 0;
    const palette = ['#38BDF8', '#22C55E', '#A855F7', '#F472B6', '#14B8A6', '#EAB308'];
    return palette[h % palette.length];
  }

  function fmtDiff(d) {
    if (!d || d <= 0) return '0';
    if (d >= 1e12) return (d / 1e12).toFixed(2) + ' T';
    if (d >= 1e9) return (d / 1e9).toFixed(2) + ' G';
    if (d >= 1e6) return (d / 1e6).toFixed(2) + ' M';
    if (d >= 1e3) return (d / 1e3).toFixed(1) + ' K';
    return d.toFixed(2);
  }

  function fmtHashShort(hps) {
    if (!hps || hps <= 0) return '0 H/s';
    if (hps >= 1e15) return (hps / 1e15).toFixed(2) + ' PH/s';
    if (hps >= 1e12) return (hps / 1e12).toFixed(2) + ' TH/s';
    if (hps >= 1e9) return (hps / 1e9).toFixed(1) + ' GH/s';
    if (hps >= 1e6) return (hps / 1e6).toFixed(1) + ' MH/s';
    return (hps / 1e3).toFixed(0) + ' KH/s';
  }

  function getVisuals(state) {
    const v = (state && state.visuals) || {};
    return {
      objectStyle: v.cosmos_object_style || 'auto',
      workerLabels: v.cosmos_worker_labels || 'always',
      sharePulses: v.cosmos_share_pulses !== false,
      orbitSpeed: v.cosmos_orbit_speed || 'normal',
      orbitStyle: v.cosmos_orbit_style || (function(){ try { return localStorage.getItem('hcuk_cosmos_orbit_style'); } catch(_) { return null; } })() || 'multi3d',
      blockStyle: v.cosmos_block_style || 'gold',
      cubeMotion: v.cosmos_cube_motion || 'rotating',
      distantGroup: v.cosmos_distant_group || 'pool',
      burnInDrift: v.cosmos_burn_in_drift !== false,
      minerPBDuration: v.cosmos_miner_pb_duration || '1h',
      poolPBDuration: v.cosmos_pool_pb_duration || '4h'
    };
  }

  function speedMultiplier(speed) {
    switch (speed) {
      case 'still': return 0;
      case 'slow': return 0.42;
      case 'fast': return 2.15;
      default: return 1.0;
    }
  }

  // Trigger a normal accepted share beam: strikes the OUTER forcefield shield ring (or open aura if shield is down)
  window.HCUK_TriggerShareSpark = function (portName, workerName, shareDiff) {
    const visuals = getVisuals(window.HCUK_CosmosState);
    if (!visuals.sharePulses) return;
    const pos = workerName ? workerPositions.get(workerName) : null;
    // Only animate share beams for miners visible in the active port filter (no ghost beams from hidden ports).
    const st = window.HCUK_CosmosState || {};
    const filt = st.port_filter || 'all';
    if (filt !== 'all') {
      const visible = (st.miners || []).some(m => m.worker === workerName && m.port_name === filt);
      if (!visible || (portName && portName !== filt)) return;
    }
    shareBeams.push({
      worker: workerName || '',
      port: portName || 'Orbit',
      color: portColor(portName),
      hasPos: !!pos,
      ox: pos ? pos.nx : Math.cos(Math.random() * Math.PI * 2) * 2.8,
      oy: pos ? pos.ny : Math.sin(Math.random() * Math.PI * 2) * 1.5,
      t: 0,
      impacted: false,
      diff: shareDiff || 0
    });
    if (shareBeams.length > 60) shareBeams.shift();
  };

  // Trigger Individual Miner Personal Best celebration: burnt-orange & gold Forge Sparks off that miner's dot
  window.HCUK_TriggerMinerPB = function (workerName, shareDiff) {
    if (!workerName) return;
    const visuals = getVisuals(window.HCUK_CosmosState);
    const durMs = durationToMs(visuals.minerPBDuration);
    const now = Date.now();
    minerPBCelebrations.set(workerName, {
      diff: shareDiff || 0,
      startedAt: now,
      expiresAt: isFinite(durMs) ? (now + durMs) : Infinity
    });
  };

  // Trigger Global Pool All-Time Best celebration: Shooting Star / Comet streak + forcefield pulse
  window.HCUK_TriggerPoolPB = function (workerName, shareDiff) {
    const visuals = getVisuals(window.HCUK_CosmosState);
    const durMs = durationToMs(visuals.poolPBDuration);
    const now = Date.now();
    poolPBCelebration = {
      worker: workerName || 'Pool',
      diff: shareDiff || 0,
      startedAt: now,
      expiresAt: isFinite(durMs) ? (now + durMs) : Infinity,
      nextCometAt: 0
    };
    shieldRipples.push({ angle: Math.random() * Math.PI * 2, color: '#FEF08A', t: 0 });
  };

  // One-click manual Dismiss for all active Cosmos celebrations
  window.HCUK_DismissCosmosCelebrations = function () {
    minerPBCelebrations.clear();
    poolPBCelebration = null;
    forgeSparksByCanvas.dash.length = 0;
    forgeSparksByCanvas.fs.length = 0;
    shootingCometsByCanvas.dash.length = 0;
    shootingCometsByCanvas.fs.length = 0;
    blockCelebrations.length = 0;
    shieldShards.length = 0;
    // The persistent maturity state still controls the shield after dismissal.
  };

  window.HCUK_HasActiveCelebrations = function () {
    const now = Date.now();
    if (blockCelebrations.length > 0) return true;
    if (poolPBCelebration && now < poolPBCelebration.expiresAt) return true;
    for (const c of minerPBCelebrations.values()) {
      if (now < c.expiresAt) return true;
    }
    return false;
  };

  // POOL-07 Option A: New-block delivery pulse from central cube outward + "N miners notified" HUD pill
  window.HCUK_TriggerNewBlockPulse = function (payload) {
    const p = payload || {};
    newBlockPulses.push({
      t: 0,
      duration: 2.6,
      height: Number(p.height || 0),
      notified: Number(p.clients_notified != null ? p.clients_notified : (p.notified || 0))
    });
    if (newBlockPulses.length > 4) newBlockPulses.shift();
  };

  // Trigger Block Found celebration: winning beam shatters/drops the outer forcefield and penetrates the block cube!
  window.HCUK_TriggerBlockFound = function (payload) {
    const p = payload || {};
    const port = p.port_name || 'Orbit';
    const worker = p.finder_worker || '';
    const pos = worker ? workerPositions.get(worker) : null;
    const col = portColor(port);

    blockCelebrations.push({
      t: 0,
      duration: 6.5,
      height: p.height || (window.HCUK_CosmosState && window.HCUK_CosmosState.height) || 0,
      worker: worker || 'Winner',
      port: port,
      color: col,
      isTest: !!p.is_test,
      ox: pos ? pos.nx : -2.6,
      oy: pos ? pos.ny : -1.2,
      shattered: false
    });
  };

  function spawnShieldShatter(color) {
    const count = 18;
    for (let i = 0; i < count; i++) {
      const a0 = (i / count) * Math.PI * 2;
      const a1 = a0 + (Math.PI * 2 / count) * 0.72;
      const mid = (a0 + a1) * 0.5;
      shieldShards.push({
        a0, a1, mid,
        dist: 0,
        vel: 0.45 + Math.random() * 0.75,
        rot: 0,
        rotVel: (Math.random() - 0.5) * 2.2,
        alpha: 1.0,
        color: i % 3 === 0 ? color : '#F7931A'
      });
    }
  }

  // Draw text onto a 3D projected face quad (p00=top-left, p10=top-right, p01=bottom-left) via 2D affine transform
  function drawFaceText(ctx, p00, p10, p01, drawFn) {
    const S = 200;
    const a = (p10.x - p00.x) / S;
    const b = (p10.y - p00.y) / S;
    const c = (p01.x - p00.x) / S;
    const d = (p01.y - p00.y) / S;
    ctx.save();
    ctx.transform(a, b, c, d, p00.x, p00.y);
    drawFn(ctx, S);
    ctx.restore();
  }

  function shadeRGB(rgb, factor) {
    const r = Math.max(0, Math.min(255, Math.round(rgb[0] * factor)));
    const g = Math.max(0, Math.min(255, Math.round(rgb[1] * factor)));
    const b = Math.max(0, Math.min(255, Math.round(rgb[2] * factor)));
    return 'rgb(' + r + ',' + g + ',' + b + ')';
  }

  // 3D Rotating (or Static Isometric) Bitcoin Block Cube + Forcefield Shield
  function drawBlockCube(ctx, cx, cy, sz, state, visuals, shieldIntegrity, nowT, isOpenMaturity) {
    const style = visuals.blockStyle || 'gold';
    const isHcuk = style === 'hcuk';
    const isWire = style === 'wireframe';
    const bchCube = !!(state && state.coin_profile && state.coin_profile.coin === 'bch');
    const dgbCube = !!(state && state.coin_profile && state.coin_profile.coin === 'dgb');

    const shieldR = sz * 1.48;
    const glowRGB = dgbCube ? '0, 136, 255' : (bchCube ? '10, 193, 142' : (isHcuk ? '234, 88, 12' : '247, 147, 26'));

    // Forcefield shield ring when intact, OR open pulsing amber-gold aura during 100-confirmation maturity window!
    if (shieldIntegrity > 0.02) {
      const grad = ctx.createRadialGradient(cx, cy, sz * 0.35, cx, cy, sz * 1.88);
      grad.addColorStop(0, 'rgba(' + glowRGB + ', ' + (0.26 * shieldIntegrity).toFixed(3) + ')');
      grad.addColorStop(0.58, 'rgba(' + glowRGB + ', ' + (0.10 * shieldIntegrity).toFixed(3) + ')');
      grad.addColorStop(1, 'rgba(' + glowRGB + ', 0)');
      ctx.fillStyle = grad;
      ctx.beginPath();
      ctx.arc(cx, cy, sz * 1.88, 0, Math.PI * 2);
      ctx.fill();

      ctx.save();
      ctx.strokeStyle = 'rgba(' + glowRGB + ', ' + (0.55 * shieldIntegrity).toFixed(3) + ')';
      ctx.lineWidth = 1.8;
      ctx.beginPath();
      ctx.arc(cx, cy, shieldR, 0, Math.PI * 2);
      ctx.stroke();

      ctx.strokeStyle = 'rgba(' + glowRGB + ', ' + (0.22 * shieldIntegrity).toFixed(3) + ')';
      ctx.lineWidth = 1;
      ctx.setLineDash([5, 6]);
      ctx.beginPath();
      ctx.arc(cx, cy, sz * 1.66, 0, Math.PI * 2);
      ctx.stroke();
      ctx.restore();
    } else if (isOpenMaturity) {
      // Shield is OPEN / DROPPED for the 100-confirmation maturity window: warm open golden aura, no solid barrier
      const pulse = 0.75 + 0.25 * Math.sin(nowT * 2.2);
      const grad = ctx.createRadialGradient(cx, cy, sz * 0.35, cx, cy, sz * 1.95);
      grad.addColorStop(0, 'rgba(254, 240, 138, ' + (0.28 * pulse).toFixed(3) + ')');
      grad.addColorStop(0.55, 'rgba(247, 147, 26, ' + (0.14 * pulse).toFixed(3) + ')');
      grad.addColorStop(1, 'rgba(247, 147, 26, 0)');
      ctx.fillStyle = grad;
      ctx.beginPath();
      ctx.arc(cx, cy, sz * 1.95, 0, Math.PI * 2);
      ctx.fill();

      // Continuous shimmering force-field arcs while counting through all 100 maturity confirmations
      ctx.save();
      const shimmerA = 0.45 + 0.35 * Math.sin(nowT * 4.2);
      ctx.strokeStyle = 'rgba(254, 240, 138, ' + shimmerA.toFixed(3) + ')';
      ctx.lineWidth = 2.0;
      ctx.setLineDash([14, 14]);
      ctx.lineDashOffset = -nowT * 26;
      ctx.beginPath();
      ctx.arc(cx, cy, shieldR * 1.02, 0, Math.PI * 2);
      ctx.stroke();

      const shimmerB = 0.35 + 0.30 * Math.cos(nowT * 3.1);
      ctx.strokeStyle = 'rgba(247, 147, 26, ' + shimmerB.toFixed(3) + ')';
      ctx.lineWidth = 1.5;
      ctx.setLineDash([8, 16]);
      ctx.lineDashOffset = nowT * 20;
      ctx.beginPath();
      ctx.arc(cx, cy, shieldR * 1.14, 0, Math.PI * 2);
      ctx.stroke();

      // Travelling shimmer wave pulse
      const waveProg = (nowT * 0.45) % 1;
      ctx.strokeStyle = 'rgba(254, 240, 138, ' + ((1 - waveProg) * 0.42).toFixed(3) + ')';
      ctx.setLineDash([]);
      ctx.lineWidth = 1.6;
      ctx.beginPath();
      ctx.arc(cx, cy, shieldR * (0.95 + waveProg * 0.32), 0, Math.PI * 2);
      ctx.stroke();
      ctx.restore();
    }

    // Real 3D cube vertices in [-1, 1]^3
    const rotY = visuals.cubeMotion === 'static' ? (Math.PI / 4) : (Math.PI / 4 + cubeSpinTime * 0.38);
    const tiltX = 0.56; // classic isometric-like pitch (~32 deg)
    const cosY = Math.cos(rotY), sinY = Math.sin(rotY);
    const cosX = Math.cos(tiltX), sinX = Math.sin(tiltX);
    const scale = sz * 0.72;
    const camDist = 6.2;

    const rawVerts = [
      [-1, -1, -1], [1, -1, -1], [1, 1, -1], [-1, 1, -1], // 0..3 (z = -1)
      [-1, -1,  1], [1, -1,  1], [1, 1,  1], [-1, 1,  1]  // 4..7 (z = +1)
    ];

    const proj = rawVerts.map(([vx, vy, vz]) => {
      // Rotate around Y
      const x1 = vx * cosY + vz * sinY;
      const z1 = -vx * sinY + vz * cosY;
      const y1 = vy;
      // Tilt around X (positive y = up in 3D, mapped to -y on screen)
      const y2 = y1 * cosX - z1 * sinX;
      const z2 = y1 * sinX + z1 * cosX;
      // Orthographic projection: planar faces map affinely, so affine-mapped face text stays pixel-locked.
      const persp = 1;
      return {
        x: cx + x1 * scale * persp,
        y: cy - y2 * scale * persp,
        z: z2
      };
    });

    const rotNormal = ([nx, ny, nz]) => {
      const x1 = nx * cosY + nz * sinY;
      const z1 = -nx * sinY + nz * cosY;
      const y2 = ny * cosX - z1 * sinX;
      const z2 = ny * sinX + z1 * cosX;
      return [x1, y2, z2];
    };

    // Faces ordered [top-left, top-right, bottom-right, bottom-left] when viewing from outside
    const faces = [
      { id: 'top',   idx: [3, 2, 6, 7], n: [ 0,  1,  0] },
      { id: 'bot',   idx: [4, 5, 1, 0], n: [ 0, -1,  0] },
      { id: 'front', idx: [7, 6, 5, 4], n: [ 0,  0,  1] },
      { id: 'back',  idx: [2, 3, 0, 1], n: [ 0,  0, -1] },
      { id: 'right', idx: [6, 2, 1, 5], n: [ 1,  0,  0] },
      { id: 'left',  idx: [3, 7, 4, 0], n: [-1,  0,  0] }
    ];

    const heightStr = state.height ? Number(state.height).toLocaleString() : 'SYNCING';
    const cubeTicker = (state.coin_profile && state.coin_profile.ticker) || 'BTC';
    const rawSub = Number(state.subsidy_sats || 0);
    const subsidyStr = rawSub > 0 ? (rawSub / 1e8).toFixed(3) + ' ' + cubeTicker : '—';
    const feesStr = (Number(state.fees_sats || 0) / 1e8).toFixed(6) + ' ' + cubeTicker;
    const diffStr = fmtDiff(state.difficulty || 0);
    const bestStr = fmtDiff(state.best_share || 0);

    const baseTopRGB = dgbCube ? [96, 180, 255] : (bchCube ? [94, 234, 212] : (isHcuk ? [251, 146, 60] : [253, 186, 77]));
    const baseSideRGB = dgbCube ? [0, 136, 255] : (bchCube ? [10, 193, 142] : (isHcuk ? [210, 74, 15] : [247, 147, 26]));
    const light = [-0.38, 0.78, 0.50];

    const visible = [];
    for (const f of faces) {
      const p00 = proj[f.idx[0]], p10 = proj[f.idx[1]], p11 = proj[f.idx[2]], p01 = proj[f.idx[3]];
      // Screen-space 2D cross product (Y-down): positive means front-facing!
      const cross = (p10.x - p00.x) * (p01.y - p00.y) - (p10.y - p00.y) * (p01.x - p00.x);
      if (cross <= 0.5) continue;
      const avgZ = (p00.z + p10.z + p11.z + p01.z) * 0.25;
      const rn = rotNormal(f.n);
      const dot = Math.max(0, rn[0] * light[0] + rn[1] * light[1] + rn[2] * light[2]);
      visible.push({ f, p00, p10, p11, p01, avgZ, dot });
    }
    visible.sort((a, b) => a.avgZ - b.avgZ);

    for (const v of visible) {
      const { f, p00, p10, p11, p01, dot } = v;
      ctx.beginPath();
      ctx.moveTo(p00.x, p00.y);
      ctx.lineTo(p10.x, p10.y);
      ctx.lineTo(p11.x, p11.y);
      ctx.lineTo(p01.x, p01.y);
      ctx.closePath();

      if (isWire) {
        ctx.fillStyle = dgbCube ? (f.id === 'top' ? 'rgba(0, 136, 255, 0.16)' : 'rgba(0, 136, 255, 0.08)') : (bchCube ? (f.id === 'top' ? 'rgba(10, 193, 142, 0.14)' : 'rgba(10, 193, 142, 0.07)') : (f.id === 'top' ? 'rgba(247, 147, 26, 0.14)' : 'rgba(247, 147, 26, 0.07)'));
        ctx.fill();
        ctx.strokeStyle = dgbCube ? (f.id === 'top' ? '#60B4FF' : '#0088FF') : (bchCube ? (f.id === 'top' ? '#5EEAD4' : '#0AC18E') : (f.id === 'top' ? '#FDBA4D' : '#F7931A'));
        ctx.lineWidth = 1.7;
        ctx.stroke();
      } else {
        const shade = 0.48 + dot * 0.58;
        ctx.fillStyle = shadeRGB(f.id === 'top' ? baseTopRGB : baseSideRGB, shade);
        ctx.fill();
        ctx.strokeStyle = 'rgba(11, 15, 24, 0.35)';
        ctx.lineWidth = 1.1;
        ctx.stroke();
      }

      // Project crisp live stats onto each visible face
      const isDarkFace = !isWire && (0.48 + dot * 0.58) < 0.76;
      const txtPrimary = isWire ? '#FEF3C7' : (isDarkFace ? '#FEF3C7' : '#0B0F18');
      const txtLabel = isWire ? '#FDBA4D' : (isDarkFace ? '#FDE68A' : 'rgba(11, 15, 24, 0.78)');

      if (f.id === 'top') {
        // POOL-04: Draw BLOCK HEIGHT upright in screen space at the projected centre of the top face
        const topCx = (p00.x + p10.x + p11.x + p01.x) * 0.25;
        const topCy = (p00.y + p10.y + p11.y + p01.y) * 0.25;
        const faceSpan = Math.max(24, Math.hypot(p10.x - p00.x, p10.y - p00.y));
        const lblPx = Math.max(8, Math.min(13, faceSpan * 0.125));
        const valPx = Math.max(12, Math.min(23, faceSpan * 0.22));
        ctx.save();
        ctx.textAlign = 'center';
        ctx.textBaseline = 'middle';
        ctx.fillStyle = txtLabel;
        ctx.font = '700 ' + lblPx.toFixed(1) + 'px Inter, sans-serif';
        ctx.fillText('BLOCK HEIGHT', topCx, topCy - valPx * 0.52);
        ctx.fillStyle = txtPrimary;
        ctx.font = '700 ' + valPx.toFixed(1) + 'px Orb, sans-serif';
        ctx.fillText(heightStr, topCx, topCy + lblPx * 0.55);
        ctx.restore();
      } else if (f.id === 'front' || f.id === 'back') {
        drawFaceText(ctx, p00, p10, p01, (c, S) => {
          c.textAlign = 'center';
          c.textBaseline = 'middle';
          c.fillStyle = txtLabel;
          c.font = '700 18px Inter, sans-serif';
          c.fillText('REWARD', S * 0.5, S * 0.24);
          c.fillStyle = txtPrimary;
          c.font = '700 24px Orb, sans-serif';
          c.fillText(subsidyStr, S * 0.5, S * 0.41);
          c.fillStyle = txtLabel;
          c.font = '700 17px Inter, sans-serif';
          c.fillText('FEES', S * 0.5, S * 0.64);
          c.fillStyle = txtPrimary;
          c.font = '700 22px Orb, sans-serif';
          c.fillText(feesStr, S * 0.5, S * 0.80);
        });
      } else if (f.id === 'right' || f.id === 'left') {
        drawFaceText(ctx, p00, p10, p01, (c, S) => {
          c.textAlign = 'center';
          c.textBaseline = 'middle';
          c.fillStyle = txtLabel;
          c.font = '700 17px Inter, sans-serif';
          c.fillText('NETWORK DIFF', S * 0.5, S * 0.24);
          c.fillStyle = txtPrimary;
          c.font = '700 24px Orb, sans-serif';
          c.fillText(diffStr, S * 0.5, S * 0.41);
          c.fillStyle = txtLabel;
          c.font = '700 16px Inter, sans-serif';
          c.fillText('POOL BEST SHARE', S * 0.5, S * 0.64);
          c.fillStyle = txtPrimary;
          c.font = '700 23px Orb, sans-serif';
          c.fillText(bestStr, S * 0.5, S * 0.80);
        });
      }
    }
  }

  // Draw distant LAN network pools & their live orbiting miners in Fullscreen deep space
  function drawDistantLanPools(ctx, W, H, state, visuals, isPure, fsLabelsOff, ptr, driftX, driftY) {
    const peers = (state && state.lan_peers) || [];
    if (!peers.length) return;

    const groupByTicker = visuals.distantGroup === 'ticker';
    const groupsMap = new Map();
    for (const p of peers) {
      const key = groupByTicker ? (p.ticker || 'OTHER') : (p.pool_label || 'external');
      if (!groupsMap.has(key)) groupsMap.set(key, []);
      groupsMap.get(key).push(p);
    }
    const groups = Array.from(groupsMap.entries());
    if (!groups.length) return;

    // Dynamic perimeter anchors: keep classic 8 deep-space spots for <=8 groups,
    // and smoothly distribute 9..16+ groups around an outer perimeter ellipse without overlap.
    const baseAnchors = [
      [0.12, 0.22], [0.88, 0.22], [0.12, 0.74], [0.88, 0.80],
      [0.24, 0.14], [0.76, 0.14], [0.26, 0.79], [0.76, 0.86]
    ];
    let anchors;
    if (groups.length <= baseAnchors.length) {
      anchors = baseAnchors;
    } else {
      anchors = [];
      const n = groups.length;
      for (let i = 0; i < n; i++) {
        const ang = -Math.PI * 0.78 + (i / n) * Math.PI * 2;
        const stagger = n > 12 ? ((i % 2 === 0) ? 1.0 : 0.88) : 1.0;
        const rx = 0.415 * stagger;
        const ry = 0.385 * stagger;
        const ax = Math.max(0.075, Math.min(0.925, 0.5 + Math.cos(ang) * rx));
        const ay = Math.max(0.11, Math.min(0.89, 0.51 + Math.sin(ang) * ry));
        anchors.push([ax, ay]);
      }
    }

    const densityScale = groups.length > 12 ? 0.78 : (groups.length > 8 ? 0.88 : 1.0);
    const hitList = (ptr && ptr.hits) ? ptr.hits : null;
    groups.forEach(([label, devices], gIdx) => {
      const [ax, ay] = anchors[gIdx];
      const sphereR = Math.max(10, Math.min(20, Math.min(W, H) * 0.02 * densityScale));
      const pad = sphereR * 2.4 + 12;
      const gx = Math.max(pad, Math.min(W - pad, W * ax + driftX * 0.75));
      const bottomPad = (gx < W * 0.46) ? Math.max(pad, 92) : pad;
      const gy = Math.max(pad, Math.min(H - bottomPad, H * ay + driftY * 0.75));
      const col = distantColor(label);
      const orbitR = sphereR * 2.25;
      if (hitList) hitList.push({ kind: 'system', label: label, devices: devices, x: gx, y: gy, r: orbitR + 8 });

      // Soft distant nebula glow
      const ng = ctx.createRadialGradient(gx, gy, 2, gx, gy, sphereR * 2.6);
      ng.addColorStop(0, col + '55');
      ng.addColorStop(0.5, col + '18');
      ng.addColorStop(1, col + '00');
      ctx.fillStyle = ng;
      ctx.beginPath();
      ctx.arc(gx, gy, sphereR * 2.6, 0, Math.PI * 2);
      ctx.fill();

      // Subtle distant orbit ring
      ctx.save();
      ctx.strokeStyle = col + '44';
      ctx.lineWidth = 1;
      ctx.beginPath();
      ctx.ellipse(gx, gy, orbitR, orbitR * 0.62, -0.18, 0, Math.PI * 2);
      ctx.stroke();
      ctx.restore();

      // Distant sphere core
      const sg = ctx.createRadialGradient(gx - sphereR * 0.3, gy - sphereR * 0.3, 1, gx, gy, sphereR);
      sg.addColorStop(0, '#FFFFFF');
      sg.addColorStop(0.35, col);
      sg.addColorStop(1, '#0B0F18');
      ctx.fillStyle = sg;
      ctx.beginPath();
      ctx.arc(gx, gy, sphereR, 0, Math.PI * 2);
      ctx.fill();

      // Actual live LAN miners orbiting this distant pool/ticker sphere (unified clockwise direction)
      devices.forEach((dev, dIdx) => {
        const ang = simTime * (0.48 + (dIdx % 3) * 0.12) + dIdx * ((Math.PI * 2) / devices.length) + gIdx * 0.9;
        const lx = Math.cos(ang) * orbitR;
        const ly = Math.sin(ang) * (orbitR * 0.62);
        const cosR = Math.cos(-0.18), sinR = Math.sin(-0.18);
        const dx = gx + lx * cosR - ly * sinR;
        const dy = gy + lx * sinR + ly * cosR;
        if (hitList) hitList.push({ kind: 'distant-miner', label: label, dev: dev, x: dx, y: dy, r: 12 });

        if (isHcukOS(dev.model || dev.user_agent)) {
          ctx.save();
          ctx.strokeStyle = 'rgba(45, 212, 191, 0.75)';
          ctx.lineWidth = 1.25;
          ctx.beginPath();
          ctx.arc(dx, dy, 6.8, 0, Math.PI * 2);
          ctx.stroke();
          ctx.restore();
        }
        ctx.fillStyle = col + '40';
        ctx.beginPath();
        ctx.arc(dx, dy, 6.5, 0, Math.PI * 2);
        ctx.fill();

        ctx.fillStyle = '#E2E8F0';
        ctx.beginPath();
        ctx.arc(dx, dy, 2.8, 0, Math.PI * 2);
        ctx.fill();

        // Optional device label on hover (kept clean — no heavy stats)
        if (!isPure && !fsLabelsOff) {
          const hovered = Math.hypot(ptr.x - dx, ptr.y - dy) < 18;
          if (hovered) {
            ctx.textAlign = 'center';
            ctx.fillStyle = '#FFFFFF';
            ctx.font = '600 10.5px Inter, sans-serif';
            ctx.fillText(dev.name || dev.ip, dx, dy - 10);
          }
        }
      });

      // Distant pool / ticker label beneath sphere
      if (!isPure && !fsLabelsOff) {
        ctx.textAlign = 'center';
        ctx.fillStyle = col;
        ctx.font = '700 10.5px Orb, sans-serif';
        ctx.fillText(label.length > 22 ? label.slice(0, 21) + '…' : label, gx, gy + orbitR * 0.68 + 16);
        ctx.fillStyle = 'rgba(148, 163, 184, 0.85)';
        ctx.font = '600 9.5px Inter, sans-serif';
        ctx.fillText(devices.length + (devices.length === 1 ? ' LAN miner' : ' LAN miners'), gx, gy + orbitR * 0.68 + 29);
      }
    });
  }

  function drawMinerObject(ctx, x, y, col, style, portName, ang) {
    let shape = style;
    if (shape === 'auto') {
      if (portName === 'Orbit' || portName === 'SV2') shape = 'satellites';
      else if (portName === 'Supernova') shape = 'comets';
      else if (portName === 'Spark') shape = 'asteroids';
      else shape = 'satellites';
    }

    // Soft halo
    ctx.fillStyle = col + '2E';
    ctx.beginPath();
    ctx.arc(x, y, 13, 0, Math.PI * 2);
    ctx.fill();

    ctx.save();
    ctx.translate(x, y);
    if (shape === 'satellites') {
      ctx.fillStyle = col;
      ctx.fillRect(-11, -3, 7, 6);
      ctx.fillRect(4, -3, 7, 6);
      ctx.fillStyle = '#E5E7EB';
      ctx.fillRect(-3, -4, 6, 8);
    } else if (shape === 'asteroids') {
      ctx.rotate(ang * 0.7);
      ctx.fillStyle = col;
      ctx.beginPath();
      ctx.moveTo(6, -1);
      ctx.lineTo(3, 5);
      ctx.lineTo(-4, 6);
      ctx.lineTo(-6, 0);
      ctx.lineTo(-3, -6);
      ctx.lineTo(4, -5);
      ctx.closePath();
      ctx.fill();
      ctx.strokeStyle = '#FFFFFF55';
      ctx.lineWidth = 1;
      ctx.stroke();
    } else if (shape === 'comets') {
      const tailAng = ang + Math.PI * 0.5;
      const tx = Math.cos(tailAng) * 18;
      const ty = Math.sin(tailAng) * 10;
      const cg = ctx.createLinearGradient(0, 0, tx, ty);
      cg.addColorStop(0, col);
      cg.addColorStop(1, col + '00');
      ctx.strokeStyle = cg;
      ctx.lineWidth = 4;
      ctx.lineCap = 'round';
      ctx.beginPath();
      ctx.moveTo(0, 0);
      ctx.lineTo(tx, ty);
      ctx.stroke();
      ctx.fillStyle = '#FFFFFF';
      ctx.beginPath();
      ctx.arc(0, 0, 4.5, 0, Math.PI * 2);
      ctx.fill();
    } else if (shape === 'rings') {
      ctx.strokeStyle = col;
      ctx.lineWidth = 2.2;
      ctx.beginPath();
      ctx.arc(0, 0, 6, 0, Math.PI * 2);
      ctx.stroke();
      ctx.fillStyle = '#FFFFFF';
      ctx.beginPath();
      ctx.arc(0, 0, 2, 0, Math.PI * 2);
      ctx.fill();
    } else {
      // 'dots'
      ctx.fillStyle = col;
      ctx.beginPath();
      ctx.arc(0, 0, 5.2, 0, Math.PI * 2);
      ctx.fill();
      ctx.fillStyle = '#FFFFFFBB';
      ctx.beginPath();
      ctx.arc(-1.5, -1.5, 1.8, 0, Math.PI * 2);
      ctx.fill();
    }
    ctx.restore();
  }

  function applyHudBurnInDrift(fullscreen, enabled, dx, dy) {
    if (!fullscreen) return;
    const hudShift = enabled ? ('translate(' + (dx * 0.5).toFixed(1) + 'px, ' + (dy * 0.5).toFixed(1) + 'px)') : '';
    const banner = document.getElementById('fsPortsBanner');
    const hud = document.getElementById('fsHud');
    const topBar = document.querySelector('#fsOverlay .fs-top');
    const pureExit = document.getElementById('fsPureExit');
    if (banner) banner.style.transform = hudShift;
    if (hud) hud.style.transform = hudShift ? ('translateX(-50%) ' + hudShift) : '';
    if (topBar) topBar.style.transform = hudShift;
    if (pureExit) pureExit.style.transform = hudShift;
  }

  function renderCanvas(canvas, state, fullscreen, dt) {
    if (!canvas) return;
    const canvasKey = fullscreen ? 'fs' : 'dash';
    const forgeSparks = forgeSparksByCanvas[canvasKey];
    const shootingComets = shootingCometsByCanvas[canvasKey];
    const hits = hitTargets[canvasKey];
    hits.length = 0;
    const dpr = window.devicePixelRatio || 1;
    const rect = canvas.getBoundingClientRect();
    if (rect.width < 20 || rect.height < 20) return;
    if (canvas.width !== Math.round(rect.width * dpr) || canvas.height !== Math.round(rect.height * dpr)) {
      canvas.width = Math.round(rect.width * dpr);
      canvas.height = Math.round(rect.height * dpr);
    }
    const ctx = canvas.getContext('2d');
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    const W = rect.width;
    const H = rect.height;
    const nowT = performance.now() / 1000;
    const visuals = getVisuals(state);

    ctx.clearRect(0, 0, W, H);

    // Gentle OLED/LCD anti-burn-in Lissajous drift in Fullscreen / Screensaver mode (~92s x ~118s)
    let driftX = 0, driftY = 0;
    if (fullscreen && visuals.burnInDrift) {
      const ampX = Math.min(36, W * 0.04);
      const ampY = Math.min(28, H * 0.04);
      driftX = Math.sin(nowT * 0.068) * ampX;
      driftY = Math.cos(nowT * 0.053) * ampY;
    }
    applyHudBurnInDrift(fullscreen, visuals.burnInDrift, driftX, driftY);

    // Stars (subtle parallax drift in fullscreen so no background pixel stays static)
    for (const s of stars) {
      const alpha = s.a * (0.65 + 0.35 * Math.sin(nowT * 2.2 * s.sp * 60 + s.x * 20));
      const sx = ((s.x * W + driftX * 0.25) % W + W) % W;
      const sy = ((s.y * H + driftY * 0.25) % H + H) % H;
      ctx.fillStyle = 'rgba(226, 232, 240, ' + alpha.toFixed(2) + ')';
      ctx.beginPath();
      ctx.arc(sx, sy, s.r, 0, Math.PI * 2);
      ctx.fill();
    }

    const fsOverlay = document.getElementById('fsOverlay');
    const isPure = fullscreen && fsOverlay && fsOverlay.classList.contains('pure');
    const fsGuide = document.getElementById('fsCosmosGuide');
    if (fsGuide) fsGuide.style.display = isPure ? 'none' : '';
    const fsLabelsOff = fullscreen && fsOverlay && fsOverlay.classList.contains('no-labels');
    const ptr = fullscreen ? hoverState.fs : hoverState.dash;

    // Auto-return check for focus-swap timeout + 1s banner countdown tick
    if (focusState.mode !== 'home') {
      if (focusState.expiresAt > 0 && Date.now() >= focusState.expiresAt) {
        returnHome();
      } else if (focusState.mode === 'sibling' && !getActiveSibling(state)) {
        returnHome();
      } else if (Date.now() - focusState.lastBannerTick >= 1000) {
        focusState.lastBannerTick = Date.now();
        emitFocusChange();
      }
    }

    // Build effectiveState based on focus-swap mode
    const homeProf = (state && state.coin_profile) || { coin: 'btc', ticker: 'BTC', accent_hex: '#F7931A' };
    const availSibs = getAvailableSiblings(state);
    const sibData = getActiveSibling(state);
    let effectiveState = state;
    if (focusState.mode === 'sibling' && sibData) {
      const sibSub = (sibData.node && sibData.node.subsidy_sats) ? sibData.node.subsidy_sats : ((sibData.node && sibData.node.reward_sats) || 0);
      const sibFees = (sibData.node && sibData.node.fees_sats) || 0;
      effectiveState = Object.assign({}, state, {
        miners: sibData.miners || [],
        height: (sibData.node && sibData.node.height) || 0,
        subsidy_sats: sibSub,
        fees_sats: sibFees,
        difficulty: (sibData.node && sibData.node.difficulty) || 0,
        best_share: (sibData.kpis && sibData.kpis.pool_best_share) || 0,
        port_filter: 'all',
        coin_profile: { coin: sibData.coin, ticker: sibData.ticker, accent_hex: sibData.accent_hex || coinAccent(sibData.coin) }
      });
    } else if (focusState.mode === 'external' && focusState.extTarget) {
      const extMiners = (focusState.extTarget.devs || []).map((d, i) => ({
        worker: d.name || d.ip || ('LAN-' + (i + 1)),
        port_name: 'Orbit',
        hashrate_hps: (d.hashrate_ghs || 0) * 1e9,
        user_agent: d.model || d.device_type || 'LAN Rig',
        short_address: d.ip || ''
      }));
      effectiveState = Object.assign({}, state, {
        miners: extMiners,
        height: 0,
        port_filter: 'all',
        external_focus_label: focusState.extTarget.label,
        external_focus_color: focusState.extTarget.color
      });
    }

    // Draw distant native hcukPOOL clusters (three-way BTC / BCH / DGB)
    if (focusState.mode === 'home' && availSibs.length > 0) {
      availSibs.slice(0, 2).forEach((s, idx) => {
        drawNativeCluster(ctx, W, H, {
          coin: s.coin,
          ticker: s.ticker || 'BCH',
          accent: s.accent_hex || coinAccent(s.coin),
          minerCount: (s.kpis && s.kpis.active_miners) || (s.miners || []).length,
          hashrateHPS: (s.kpis && s.kpis.total_hashrate_hps) || 0
        }, 'sibling-cluster', hits, ptr, fullscreen, isPure, fsLabelsOff, driftX, driftY, idx);
      });
    } else if (focusState.mode !== 'home') {
      const homeMiners = (state && state.miners) || [];
      const homeHPS = homeMiners.reduce((acc, m) => acc + (m.hashrate_hps || 0), 0);
      drawNativeCluster(ctx, W, H, {
        coin: homeProf.coin || 'btc',
        ticker: homeProf.ticker || 'BTC',
        accent: homeProf.accent_hex || '#F7931A',
        minerCount: homeMiners.length,
        hashrateHPS: homeHPS
      }, 'home-cluster', hits, ptr, fullscreen, isPure, fsLabelsOff, driftX, driftY, 0);
      const otherSib = availSibs.find(s => focusState.mode !== 'sibling' || s.coin !== (sibData && sibData.coin));
      if (otherSib) {
        drawNativeCluster(ctx, W, H, {
          coin: otherSib.coin,
          ticker: otherSib.ticker,
          accent: otherSib.accent_hex || coinAccent(otherSib.coin),
          minerCount: (otherSib.kpis && otherSib.kpis.active_miners) || (otherSib.miners || []).length,
          hashrateHPS: (otherSib.kpis && otherSib.kpis.total_hashrate_hps) || 0
        }, 'sibling-cluster', hits, ptr, fullscreen, isPure, fsLabelsOff, driftX, driftY, 1);
      }
    }

    // Smooth cubic ease-out glide transform on focus-swap transition
    const glideRaw = focusState.animStart > 0 ? Math.min(1, (performance.now() - focusState.animStart) / focusState.animDur) : 1;
    const glideEase = 1 - Math.pow(1 - glideRaw, 3);
    const savedState = state;
    state = effectiveState;
    ctx.save();
    if (glideRaw < 1) {
      const startOffX = (W * 0.34) * (1 - glideEase);
      const startOffY = (-H * 0.28) * (1 - glideEase);
      const sc = 0.62 + 0.38 * glideEase;
      ctx.translate(W * 0.5 + startOffX, H * 0.52 + startOffY);
      ctx.scale(sc, sc);
      ctx.translate(-W * 0.5, -H * 0.52);
    }

    // Distant live LAN network pools in Fullscreen deep space
    if (fullscreen) {
      ptr.hits = hits;
      drawDistantLanPools(ctx, W, H, state, visuals, isPure, fsLabelsOff, ptr, driftX, driftY);
      ptr.hits = null;
    }

    const cx = W * 0.5 + driftX;
    const cy = H * 0.52 + driftY;
    // POOL-03 Option B: Block 20% smaller in BOTH fullscreen and dashboard; keep orbitBase unchanged so orbits stay spacious
    const orbitBase = Math.min(W, H) * (fullscreen ? 0.145 : 0.175);
    const sz = orbitBase * 0.8;
    const shieldR = sz * 1.48;

    // Determine shield integrity:
    // 1. If any block is within its 100-confirmation maturity window, keep forcefield OPEN (0)!
    // 2. Otherwise drop during active 6.5s block-found celebration, then re-arm smoothly.
    const maturity = state && state.active_maturity && state.active_maturity.active ? state.active_maturity : null;
    let shieldIntegrity = maturity ? 0 : 1.0;
    if (!maturity) {
      for (const cel of blockCelebrations) {
        if (cel.t >= 0.45 && cel.t < 4.5) {
          shieldIntegrity = 0;
        } else if (cel.t >= 4.5 && cel.t < cel.duration) {
          shieldIntegrity = Math.min(shieldIntegrity, (cel.t - 4.5) / (cel.duration - 4.5));
        }
      }
    }

    // Wider orbit guide rings (inner kH/s-GH/s -> outer multi-TH/s) so miners never crowd the central block
    const minRx = orbitBase * 2.55, maxRx = Math.min(W * 0.45, orbitBase * 3.92);
    const minRy = orbitBase * 1.38, maxRy = Math.min(H * 0.41, orbitBase * 2.12);
    // POOL-02 Option B: Supernova orbit ~35% further out in fullscreen (clamped safely inside viewport)
    const novaOuterRx = fullscreen ? Math.min(W * 0.47, maxRx * 1.35) : maxRx;
    const novaOuterRy = fullscreen ? Math.min(H * 0.44, maxRy * 1.35) : maxRy;
    const isMulti3D = visuals.orbitStyle !== 'flat';

    // Orbiting miners (prepare projected positions BEFORE drawing central cube for true front/back depth sorting)
    const portFiltered = !!(state.port_filter && state.port_filter !== 'all');
    const haveMiners = !!(state.miners && state.miners.length > 0);
    // POOL-19: Never draw fake placeholder orbiting objects when no miners are connected or loading.
    const miners = haveMiners ? state.miners : [];

    // Forget positions of miners no longer drawn, so old beams cannot start from hidden miners.
    const drawnWorkers = new Set(miners.filter(m => !m.ambient && m.worker).map(m => m.worker));
    for (const k of Array.from(workerPositions.keys())) {
      if (!drawnWorkers.has(k)) workerPositions.delete(k);
    }

    const nowMs = Date.now();
    const spMult = speedMultiplier(visuals.orbitSpeed);
    const projectedMiners = [];
    const activePlanes = new Map();

    miners.forEach((m, idx) => {
      const key = m.worker || ('ambient-' + idx);
      const ost = getOrCreateOrbitState(key, m.hashrate_hps || 0, m.port_name);
      const targetR = m.ambient
        ? (idx / Math.max(1, miners.length - 1))
        : hashrateToNormR(m.hashrate_hps || 0, workerHash(key));
      const targetSpeed = 0.34 * hashrateSpeedFactor(m.hashrate_hps || 0);

      // Advance angle & lerp radius/speed once per animation frame (avoid double-stepping when dash + fs both render)
      if (ost.lastFrameStamp !== nowT) {
        ost.normR += (targetR - ost.normR) * Math.min(1, dt * 1.8);
        ost.speed += (targetSpeed - ost.speed) * Math.min(1, dt * 1.5);
        ost.ang += dt * ost.speed * spMult;
        ost.lastFrameStamp = nowT;
      }

      // Detect live individual miner personal best increase
      if (!m.ambient && m.worker && m.best_share > 0) {
        if (ost.lastBest > 0 && m.best_share > ost.lastBest * 1.0001) {
          window.HCUK_TriggerMinerPB(m.worker, m.best_share);
        }
        ost.lastBest = m.best_share;
      }

      let rx = minRx + (maxRx - minRx) * ost.normR;
      let ry = minRy + (maxRy - minRy) * ost.normR;
      if (fullscreen && m.port_name === 'Supernova') {
        rx = Math.min(W * 0.47, rx * 1.35);
        ry = Math.min(H * 0.44, ry * 1.35);
      }
      const ang = ost.ang;
      const col = portColor(m.port_name);

      let x, y, z, depthNorm, scale;
      if (isMulti3D) {
        const axes = getPortAxes(m.port_name);
        const ax = axes[ost.axisIdx % axes.length];
        const p = projectOrbit3D(cx, cy, rx, ry, ang, ax.inc, ax.asc);
        x = p.x; y = p.y; z = p.z; depthNorm = p.depthNorm; scale = p.scale;
        const planeKey = (m.port_name || 'Orbit') + ':' + (ost.axisIdx % axes.length);
        if (!activePlanes.has(planeKey)) {
          activePlanes.set(planeKey, { rx, ry, inc: ax.inc, asc: ax.asc, color: col });
        }
      } else {
        const lx = Math.cos(ang) * rx;
        const ly = Math.sin(ang) * ry;
        const cosR = Math.cos(ost.tilt), sinR = Math.sin(ost.tilt);
        x = cx + lx * cosR - ly * sinR;
        y = cy + lx * sinR + ly * cosR;
        z = Math.sin(ang) * ry;
        depthNorm = Math.sin(ang);
        scale = 1.0;
      }

      if (!m.ambient && m.worker) {
        hits.push({ kind: 'miner', miner: m, x: x, y: y, r: 18 });
        workerPositions.set(m.worker, {
          x, y,
          nx: (x - cx) / sz,
          ny: (y - cy) / sz,
          ringIdx: ost.normR < 0.33 ? 0 : (ost.normR < 0.66 ? 1 : 2),
          ang,
          port: m.port_name
        });
      }

      projectedMiners.push({ m, ost, x, y, z, depthNorm, scale, ang, col });
    });

    function drawOrbitGuides(half) {
      if (isMulti3D) {
        const planes = activePlanes.size > 0
          ? Array.from(activePlanes.values())
          : [
              { rx: minRx, ry: minRy, inc: 0.92, asc: -0.25, color: '#38BDF8' },
              { rx: (minRx + maxRx) * 0.5, ry: (minRy + maxRy) * 0.5, inc: 0.85, asc: 0.15, color: '#F7931A' },
              { rx: maxRx, ry: maxRy, inc: 1.16, asc: -0.74, color: '#22C55E' }
            ];
        const steps = 48;
        for (const pl of planes) {
          ctx.save();
          ctx.strokeStyle = pl.color + (half === 'back' ? '22' : '38');
          ctx.lineWidth = half === 'back' ? 0.9 : 1.1;
          ctx.beginPath();
          let started = false;
          for (let i = 0; i <= steps; i++) {
            const a = (i / steps) * Math.PI * 2;
            const p = projectOrbit3D(cx, cy, pl.rx, pl.ry, a, pl.inc, pl.asc);
            const inHalf = (half === 'back') ? (p.z < 0) : (p.z >= 0);
            if (inHalf) {
              if (!started) { ctx.moveTo(p.x, p.y); started = true; }
              else ctx.lineTo(p.x, p.y);
            } else {
              started = false;
            }
          }
          ctx.stroke();
          ctx.restore();
        }
      } else if (half === 'back') {
        const rings = [
          { rx: minRx, ry: minRy, rot: -0.16, color: 'rgba(56,189,248,0.24)' },
          { rx: (minRx + maxRx) * 0.5, ry: (minRy + maxRy) * 0.5, rot: 0.12, color: 'rgba(247,147,26,0.28)' },
          { rx: novaOuterRx, ry: novaOuterRy, rot: -0.06, color: 'rgba(168,85,247,0.28)' },
        ];
        for (const r of rings) {
          ctx.save();
          ctx.translate(cx, cy);
          ctx.rotate(r.rot);
          ctx.strokeStyle = r.color;
          ctx.lineWidth = 1.05;
          ctx.beginPath();
          ctx.ellipse(0, 0, r.rx, r.ry, 0, 0, Math.PI * 2);
          ctx.stroke();
          ctx.restore();
        }
      }
    }

    function drawSingleMiner(pm) {
      const { m, x, y, depthNorm, scale, ang, col } = pm;
      const depthAlpha = isMulti3D ? (0.72 + (depthNorm + 1) * 0.14) : 1.0;

      // Check active individual miner Personal Best celebration (Forge Sparks)
      const pbCel = (!m.ambient && m.worker) ? minerPBCelebrations.get(m.worker) : null;
      if (pbCel && nowMs >= pbCel.expiresAt) {
        minerPBCelebrations.delete(m.worker);
      } else if (pbCel) {
        const pGlow = 0.65 + 0.35 * Math.sin(nowT * 6.5);
        ctx.save();
        ctx.strokeStyle = 'rgba(253, 186, 77, ' + (0.85 * pGlow).toFixed(3) + ')';
        ctx.lineWidth = 2.0;
        ctx.beginPath();
        ctx.arc(x, y, (13 + pGlow * 5) * scale, 0, Math.PI * 2);
        ctx.stroke();
        ctx.restore();
        if (Math.random() < 0.55) {
          const sa = Math.random() * Math.PI * 2;
          const sp = 24 + Math.random() * 52;
          forgeSparks.push({
            x, y,
            vx: Math.cos(sa) * sp,
            vy: Math.sin(sa) * sp,
            life: 0,
            maxLife: 0.45 + Math.random() * 0.45,
            color: Math.random() > 0.45 ? '#F7931A' : '#FEF08A',
            size: 1.5 + Math.random() * 1.8
          });
          if (forgeSparks.length > 140) forgeSparks.shift();
        }
      }

      // Cyber Teal (#2DD4BF) Ecosystem Aura for hcukOS rigs
      if (!m.ambient && isHcukOS(m.user_agent)) {
        const auraPulse = 0.72 + 0.28 * Math.sin(nowT * 2.8 + ang);
        const auraR = 13.5 * scale;
        ctx.save();
        ctx.globalAlpha = depthAlpha;
        const ag = ctx.createRadialGradient(x, y, 4 * scale, x, y, auraR * 1.35);
        ag.addColorStop(0, 'rgba(45, 212, 191, ' + (0.28 * auraPulse).toFixed(3) + ')');
        ag.addColorStop(0.65, 'rgba(45, 212, 191, ' + (0.12 * auraPulse).toFixed(3) + ')');
        ag.addColorStop(1, 'rgba(45, 212, 191, 0)');
        ctx.fillStyle = ag;
        ctx.beginPath();
        ctx.arc(x, y, auraR * 1.35, 0, Math.PI * 2);
        ctx.fill();
        ctx.strokeStyle = 'rgba(45, 212, 191, ' + (0.78 * auraPulse).toFixed(3) + ')';
        ctx.lineWidth = 1.45;
        ctx.beginPath();
        ctx.arc(x, y, auraR, 0, Math.PI * 2);
        ctx.stroke();
        ctx.restore();
      }

      ctx.save();
      ctx.globalAlpha = depthAlpha;
      if (isMulti3D && Math.abs(scale - 1) > 0.01) {
        ctx.translate(x, y);
        ctx.scale(scale, scale);
        drawMinerObject(ctx, 0, 0, col, visuals.objectStyle, m.port_name, ang);
      } else {
        drawMinerObject(ctx, x, y, col, visuals.objectStyle, m.port_name, ang);
      }
      ctx.restore();

      // Worker labels (+ PB badge when celebrating)
      if (!m.ambient && !isPure && !fsLabelsOff) {
        const distPtr = Math.hypot(ptr.x - x, ptr.y - y);
        const hovered = distPtr < 28;
        const showLabel = visuals.workerLabels === 'always' || (visuals.workerLabels === 'hover' && hovered) || !!pbCel;
        if (showLabel) {
          ctx.save();
          ctx.globalAlpha = hovered ? 1.0 : depthAlpha;
          ctx.textAlign = 'center';
          ctx.fillStyle = hovered ? '#FFFFFF' : '#E2E8F0';
          ctx.font = (fullscreen ? '700 12px' : '600 10.5px') + ' Inter, sans-serif';
          ctx.fillText(m.worker, x, y + (fullscreen ? 21 : 18) * scale);
          if (pbCel) {
            ctx.fillStyle = '#FDBA4D';
            ctx.font = '700 9.5px "JetBrains Mono", monospace';
            ctx.fillText('★ PB ' + fmtDiff(pbCel.diff), x, y - 16 * scale);
          }
          if (fullscreen && m.hashrate_hps > 0) {
            ctx.fillStyle = col;
            ctx.font = '600 10.5px "JetBrains Mono", monospace';
            ctx.fillText(fmtHashShort(m.hashrate_hps), x, y + 34 * scale);
          }
          ctx.restore();
        }
      }
    }

    // Global Pool Best-Share Shooting Star / Comet celebration across Cosmos backdrop
    if (state && state.best_share > 0) {
      if (!poolBestInitialized) {
        lastKnownPoolBest = state.best_share;
        poolBestInitialized = true;
      } else if (state.best_share > lastKnownPoolBest * 1.0001) {
        lastKnownPoolBest = state.best_share;
        window.HCUK_TriggerPoolPB(state.best_worker || 'Pool', state.best_share);
      }
    }
    if (poolPBCelebration && nowMs >= poolPBCelebration.expiresAt) {
      poolPBCelebration = null;
    }
    if (poolPBCelebration) {
      if (nowMs >= (poolPBCelebration.nextCometAt || 0)) {
        poolPBCelebration.nextCometAt = nowMs + 3400;
        const fromLeft = Math.random() > 0.3;
        const startX = fromLeft ? -40 : W + 40;
        const startY = H * (0.08 + Math.random() * 0.35);
        const vx = (fromLeft ? 1 : -1) * (W * 0.55 + Math.random() * 140);
        const vy = H * (0.14 + Math.random() * 0.22);
        shootingComets.push({ x: startX, y: startY, vx, vy, life: 0, maxLife: 1.65, len: 88, width: 3.2 });
        shieldRipples.push({ angle: Math.random() * Math.PI * 2, color: '#FEF08A', t: 0 });
      }
    }
    for (let i = shootingComets.length - 1; i >= 0; i--) {
      const cm = shootingComets[i];
      cm.life += dt;
      if (cm.life >= cm.maxLife) { shootingComets.splice(i, 1); continue; }
      cm.x += cm.vx * dt;
      cm.y += cm.vy * dt;
      const spd = Math.hypot(cm.vx, cm.vy) || 1;
      const tx = cm.x - (cm.vx / spd) * cm.len;
      const ty = cm.y - (cm.vy / spd) * cm.len;
      const fade = Math.sin(Math.min(1, cm.life / cm.maxLife) * Math.PI);
      ctx.save();
      const cg = ctx.createLinearGradient(tx, ty, cm.x, cm.y);
      cg.addColorStop(0, 'rgba(247,147,26,0)');
      cg.addColorStop(0.55, 'rgba(253,186,77,' + (0.65 * fade).toFixed(3) + ')');
      cg.addColorStop(1, 'rgba(255,255,255,' + (0.98 * fade).toFixed(3) + ')');
      ctx.strokeStyle = cg;
      ctx.lineWidth = cm.width;
      ctx.lineCap = 'round';
      ctx.beginPath();
      ctx.moveTo(tx, ty);
      ctx.lineTo(cm.x, cm.y);
      ctx.stroke();
      ctx.fillStyle = 'rgba(255,255,255,' + fade.toFixed(3) + ')';
      ctx.beginPath();
      ctx.arc(cm.x, cm.y, 3.6, 0, Math.PI * 2);
      ctx.fill();
      ctx.restore();
    }

    // 1) Back-half orbit guides + miners passing BEHIND the central BTC block cube
    drawOrbitGuides('back');
    const backMiners = projectedMiners.filter(pm => isMulti3D && pm.z < 0).sort((a, b) => a.z - b.z);
    const frontMiners = projectedMiners.filter(pm => !isMulti3D || pm.z >= 0).sort((a, b) => a.z - b.z);
    for (const pm of backMiners) drawSingleMiner(pm);

    // 2) Central 3D rotating (or static) Bitcoin block + force field
    drawBlockCube(ctx, cx, cy, sz, state, visuals, shieldIntegrity, nowT, !!maturity);

    // Draw outer shield impact ripples (port-coloured glowing arcs on the outer forcefield ring!)
    for (let i = shieldRipples.length - 1; i >= 0; i--) {
      const rp = shieldRipples[i];
      rp.t += dt * 1.55;
      if (rp.t >= 1) {
        shieldRipples.splice(i, 1);
        continue;
      }
      const alpha = (1 - rp.t);
      const spread = 0.14 + rp.t * 0.62;
      const ix = cx + Math.cos(rp.angle) * shieldR;
      const iy = cy + Math.sin(rp.angle) * shieldR;

      ctx.save();
      ctx.strokeStyle = rp.color;
      ctx.globalAlpha = alpha * 0.95;
      ctx.lineWidth = 3.6 - rp.t * 1.8;
      ctx.beginPath();
      ctx.arc(cx, cy, shieldR + rp.t * 5, rp.angle - spread, rp.angle + spread);
      ctx.stroke();

      const ig = ctx.createRadialGradient(ix, iy, 1, ix, iy, 14 * (1 - rp.t * 0.4));
      ig.addColorStop(0, '#FFFFFF');
      ig.addColorStop(0.45, rp.color);
      ig.addColorStop(1, 'rgba(0,0,0,0)');
      ctx.globalAlpha = alpha * 0.95;
      ctx.fillStyle = ig;
      ctx.beginPath();
      ctx.arc(ix, iy, 14 * (1 - rp.t * 0.4), 0, Math.PI * 2);
      ctx.fill();
      ctx.restore();
    }

    // Draw shattered forcefield shards during block-found celebration
    for (let i = shieldShards.length - 1; i >= 0; i--) {
      const sh = shieldShards[i];
      sh.dist += sh.vel * sz * dt;
      sh.rot += sh.rotVel * dt;
      sh.alpha -= dt * 0.55;
      if (sh.alpha <= 0) {
        shieldShards.splice(i, 1);
        continue;
      }
      ctx.save();
      ctx.translate(cx + Math.cos(sh.mid) * sh.dist, cy + Math.sin(sh.mid) * sh.dist);
      ctx.rotate(sh.rot);
      ctx.strokeStyle = sh.color;
      ctx.globalAlpha = Math.max(0, sh.alpha);
      ctx.lineWidth = 2.6;
      ctx.beginPath();
      ctx.arc(0, 0, shieldR, sh.a0, sh.a1);
      ctx.stroke();
      ctx.restore();
    }

    if (!haveMiners && portFiltered && !isPure) {
      ctx.save();
      ctx.textAlign = 'center';
      ctx.fillStyle = 'rgba(148, 163, 184, 0.85)';
      ctx.font = '600 ' + (fullscreen ? 13 : 11) + 'px Inter, sans-serif';
      ctx.fillText('No miners online on ' + state.port_filter, cx, cy + sz * 2.75);
      ctx.restore();
    }

    // 3) Front-half orbit guides + miners passing IN FRONT of the central BTC block cube
    drawOrbitGuides('front');
    for (const pm of frontMiners) drawSingleMiner(pm);

    // Update & render Forge Sparks particles
    for (let i = forgeSparks.length - 1; i >= 0; i--) {
      const sp = forgeSparks[i];
      sp.life += dt;
      if (sp.life >= sp.maxLife) { forgeSparks.splice(i, 1); continue; }
      sp.x += sp.vx * dt;
      sp.y += sp.vy * dt;
      sp.vx *= 0.96;
      sp.vy *= 0.96;
      const a = 1 - sp.life / sp.maxLife;
      ctx.save();
      ctx.globalAlpha = a;
      ctx.fillStyle = sp.color;
      ctx.beginPath();
      ctx.arc(sp.x, sp.y, sp.size * (0.5 + 0.5 * a), 0, Math.PI * 2);
      ctx.fill();
      ctx.restore();
    }

    // Subtle corner callout during Global Pool PB Comet celebration
    if (poolPBCelebration && !isPure) {
      ctx.save();
      ctx.fillStyle = 'rgba(11, 15, 24, 0.78)';
      ctx.strokeStyle = 'rgba(253, 186, 77, 0.65)';
      ctx.lineWidth = 1.1;
      const txt = '☄ NEW POOL BEST · ' + fmtDiff(poolPBCelebration.diff) + ' (' + poolPBCelebration.worker + ')';
      ctx.font = '700 11px "JetBrains Mono", monospace';
      const tw = ctx.measureText(txt).width + 20;
      const bx = Math.max(12, W - tw - 12);
      const by = 12;
      ctx.beginPath();
      if (ctx.roundRect) ctx.roundRect(bx, by, tw, 24, 12);
      else ctx.rect(bx, by, tw, 24);
      ctx.fill();
      ctx.stroke();
      ctx.fillStyle = '#FEF08A';
      ctx.textAlign = 'left';
      ctx.textBaseline = 'middle';
      ctx.fillText(txt, bx + 10, by + 12);
      ctx.restore();
    }

    // Normal share-pulse beams: strike outer shield ring when armed, or reach the open aura when shield is down
    for (let i = shareBeams.length - 1; i >= 0; i--) {
      const bm = shareBeams[i];
      bm.t += dt * 2.15;
      if (bm.t >= 1) {
        shareBeams.splice(i, 1);
        continue;
      }
      const livePos = bm.worker ? workerPositions.get(bm.worker) : null;
      if (portFiltered && !livePos) {
        shareBeams.splice(i, 1);
        continue;
      }
      const sx0 = cx + (livePos ? livePos.nx : bm.ox) * sz;
      const sy0 = cy + (livePos ? livePos.ny : bm.oy) * sz;
      const angleToCenter = Math.atan2(sy0 - cy, sx0 - cx);
      const targetR = shieldIntegrity > 0.02 ? shieldR : (sz * 1.05);
      const tx = cx + Math.cos(angleToCenter) * targetR;
      const ty = cy + Math.sin(angleToCenter) * targetR;

      const prog = Math.min(1, bm.t / 0.85);
      const tailProg = Math.max(0, prog - 0.32);
      const hx = sx0 + (tx - sx0) * prog;
      const hy = sy0 + (ty - sy0) * prog;
      const bx = sx0 + (tx - sx0) * tailProg;
      const by = sy0 + (ty - sy0) * tailProg;

      if (prog >= 1 && !bm.impacted) {
        bm.impacted = true;
        if (shieldIntegrity > 0.02) {
          shieldRipples.push({ angle: angleToCenter, color: bm.color, t: 0 });
        }
      }

      if (prog < 1) {
        ctx.save();
        const lg = ctx.createLinearGradient(bx, by, hx, hy);
        lg.addColorStop(0, bm.color + '00');
        lg.addColorStop(0.65, bm.color);
        lg.addColorStop(1, '#FFFFFF');
        ctx.strokeStyle = lg;
        ctx.lineWidth = 2.6;
        ctx.lineCap = 'round';
        ctx.beginPath();
        ctx.moveTo(bx, by);
        ctx.lineTo(hx, hy);
        ctx.stroke();

        ctx.fillStyle = '#FFFFFF';
        ctx.beginPath();
        ctx.arc(hx, hy, 2.8, 0, Math.PI * 2);
        ctx.fill();
        ctx.restore();
      }
    }

    // Ambient random meteors (rendered in EVERY mode including Pure Space; Settings toggle + frequency)
    const ambOn = !(state.visuals && state.visuals.cosmos_ambient_meteors === false);
    if (ambOn) {
      const freq = (state.visuals && state.visuals.cosmos_meteor_freq) || 'normal';
      const interval = freq === 'high' ? 3.0 : (freq === 'low' ? 14.0 : 6.5);
      ambientMeteorTimer -= dt;
      if (ambientMeteorTimer <= 0) {
        ambientMeteorTimer = interval * (0.55 + Math.random() * 0.9);
        const fromLeft = Math.random() < 0.72;
        ambientMeteors.push({
          t: 0,
          dur: 0.85 + Math.random() * 0.65,
          x0: fromLeft ? (Math.random() * 0.45 * W) : (W * (0.55 + Math.random() * 0.4)),
          y0: Math.random() * 0.42 * H,
          vx: (fromLeft ? 1 : -1) * (W * (0.35 + Math.random() * 0.35)),
          vy: H * (0.18 + Math.random() * 0.22),
          len: 55 + Math.random() * 65,
          tint: Math.random() < 0.35 ? activeAccentHex(state) : '#E2E8F0'
        });
        if (ambientMeteors.length > 8) ambientMeteors.shift();
      }
      for (let i = ambientMeteors.length - 1; i >= 0; i--) {
        const am = ambientMeteors[i];
        am.t += dt;
        if (am.t >= am.dur) { ambientMeteors.splice(i, 1); continue; }
        const p = am.t / am.dur;
        const alpha = Math.sin(Math.PI * p) * 0.85;
        const mx = am.x0 + am.vx * p, my = am.y0 + am.vy * p;
        const mag = Math.hypot(am.vx, am.vy) || 1;
        const tx = mx - (am.vx / mag) * am.len, ty = my - (am.vy / mag) * am.len;
        const [ar, ag, ab] = hexToRgbTuple(am.tint);
        ctx.save();
        const grad = ctx.createLinearGradient(mx, my, tx, ty);
        grad.addColorStop(0, 'rgba(' + ar + ',' + ag + ',' + ab + ',' + alpha.toFixed(3) + ')');
        grad.addColorStop(1, 'rgba(' + ar + ',' + ag + ',' + ab + ',0)');
        ctx.strokeStyle = grad;
        ctx.lineWidth = 1.8;
        ctx.beginPath();
        ctx.moveTo(mx, my);
        ctx.lineTo(tx, ty);
        ctx.stroke();
        ctx.fillStyle = 'rgba(255,255,255,' + Math.min(1, alpha * 1.2).toFixed(3) + ')';
        ctx.beginPath();
        ctx.arc(mx, my, 1.8, 0, Math.PI * 2);
        ctx.fill();
        ctx.restore();
      }
    }

    // beta.23: Near-Miss impact marks ON the forcefield surface (shares >1% of network diff).
    // Replaces the old rings that floated on the orbit paths. Style setting: tear (default), crater, dust.
    const nm24 = Array.isArray(state.near_misses_24h) ? state.near_misses_24h : [];
    if (nm24.length > 0 && focusState.mode === 'home') {
      const nowSec = Date.now() / 1000;
      const [nr, ng, nb] = hexToRgbTuple(activeAccentHex(state));
      const vset = (state && state.visuals) || {};
      const impactStyle = ['crater', 'dust'].includes(vset.cosmos_impact_style) ? vset.cosmos_impact_style : 'tear';
      const markR = shieldIntegrity > 0.02 ? shieldR : shieldR * 1.02;
      const base = Math.max(5, sz * 0.16);
      const nmShown = nm24.slice(0, 8);
      // Evenly spaced slots around the shield (ordered by id) so marks and labels do not pile up.
      const nmOrder = nmShown.map((n, k) => k).sort((a, b) => ((nmShown[a].id || a + 1) - (nmShown[b].id || b + 1)));
      const nmSlot = {};
      nmOrder.forEach((k, rank) => { nmSlot[k] = rank; });
      const nmStart = -Math.PI / 2 + 0.35;
      for (let i = 0; i < nmShown.length; i++) {
        const nm = nmShown[i];
        const ageSec = Math.max(0, nowSec - (nm.ts || nowSec));
        const fade24 = Math.max(0.10, 1 - ageSec / 86400);
        // Stable pseudo-random impact angle per near-miss id, spread around the shield.
        const ang = nmShown.length === 1 ? ((((nm.id || 1) * 2.399963) % (Math.PI * 2))) : (nmStart + (nmSlot[i] / nmShown.length) * Math.PI * 2);
        const ix = cx + Math.cos(ang) * markR;
        const iy = cy + Math.sin(ang) * markR;
        const pct = Number(nm.pct_of_diff || 0);
        const size = base * (0.8 + Math.min(1.2, pct / 50));
        ctx.save();
        ctx.translate(ix, iy);
        ctx.rotate(ang); // local +x points outward from the block centre; tangent is local y
        if (impactStyle === 'crater') {
          const g = ctx.createRadialGradient(0, 0, 0, 0, 0, size);
          g.addColorStop(0, 'rgba(2,6,23,' + (0.85 * fade24).toFixed(3) + ')');
          g.addColorStop(0.65, 'rgba(' + nr + ',' + ng + ',' + nb + ',' + (0.35 * fade24).toFixed(3) + ')');
          g.addColorStop(1, 'rgba(' + nr + ',' + ng + ',' + nb + ',0)');
          ctx.fillStyle = g;
          ctx.beginPath();
          ctx.arc(0, 0, size, 0, Math.PI * 2);
          ctx.fill();
          ctx.strokeStyle = 'rgba(' + nr + ',' + ng + ',' + nb + ',' + (0.85 * fade24).toFixed(3) + ')';
          ctx.lineWidth = 1.4;
          ctx.shadowColor = 'rgba(' + nr + ',' + ng + ',' + nb + ',' + (0.6 * fade24).toFixed(3) + ')';
          ctx.shadowBlur = 6;
          ctx.beginPath();
          ctx.arc(0, 0, size * 0.62, 0, Math.PI * 2);
          ctx.stroke();
          // small ejecta cracks
          ctx.shadowBlur = 0;
          ctx.lineWidth = 0.9;
          for (let k = 0; k < 5; k++) {
            const a = (k / 5) * Math.PI * 2 + 0.4;
            ctx.beginPath();
            ctx.moveTo(Math.cos(a) * size * 0.65, Math.sin(a) * size * 0.65);
            ctx.lineTo(Math.cos(a) * size * (0.95 + 0.15 * ((k * 7) % 3)), Math.sin(a) * size * (0.95 + 0.15 * ((k * 7) % 3)));
            ctx.stroke();
          }
        } else if (impactStyle === 'dust') {
          // whisper of dust/smoke drifting off the impact point
          for (let k = 0; k < 7; k++) {
            const t = k / 6;
            const px = size * (0.2 + t * 1.6);
            const py = Math.sin(k * 1.7 + (nm.id || 1)) * size * 0.45;
            const pr = size * (0.35 + t * 0.55);
            const g = ctx.createRadialGradient(px, py, 0, px, py, pr);
            g.addColorStop(0, 'rgba(' + nr + ',' + ng + ',' + nb + ',' + (0.38 * (1 - t * 0.7) * fade24).toFixed(3) + ')');
            g.addColorStop(1, 'rgba(' + nr + ',' + ng + ',' + nb + ',0)');
            ctx.fillStyle = g;
            ctx.beginPath();
            ctx.arc(px, py, pr, 0, Math.PI * 2);
            ctx.fill();
          }
          ctx.fillStyle = 'rgba(255,255,255,' + (0.55 * fade24).toFixed(3) + ')';
          ctx.beginPath();
          ctx.arc(0, 0, Math.max(1.2, size * 0.16), 0, Math.PI * 2);
          ctx.fill();
        } else {
          // tear: a jagged split along the shield surface (tangent), glowing at the edges
          const len = size * 2.2;
          const wdt = size * 0.42;
          ctx.shadowColor = 'rgba(' + nr + ',' + ng + ',' + nb + ',' + (0.8 * fade24).toFixed(3) + ')';
          ctx.shadowBlur = 8;
          ctx.fillStyle = 'rgba(2,6,23,' + (0.8 * fade24).toFixed(3) + ')';
          ctx.beginPath();
          ctx.moveTo(0, -len / 2);
          ctx.lineTo(wdt * 0.9, -len * 0.18);
          ctx.lineTo(wdt * 0.45, len * 0.05);
          ctx.lineTo(wdt * 0.8, len * 0.28);
          ctx.lineTo(0, len / 2);
          ctx.lineTo(-wdt * 0.7, len * 0.2);
          ctx.lineTo(-wdt * 0.35, -len * 0.02);
          ctx.lineTo(-wdt * 0.85, -len * 0.25);
          ctx.closePath();
          ctx.fill();
          ctx.strokeStyle = 'rgba(' + nr + ',' + ng + ',' + nb + ',' + (0.95 * fade24).toFixed(3) + ')';
          ctx.lineWidth = 1.5;
          ctx.stroke();
          ctx.shadowBlur = 4;
          ctx.strokeStyle = 'rgba(255,255,255,' + (0.55 * fade24).toFixed(3) + ')';
          ctx.lineWidth = 0.7;
          ctx.beginPath();
          ctx.moveTo(0, -len * 0.42);
          ctx.lineTo(0, len * 0.42);
          ctx.stroke();
        }
        ctx.restore();

        if (!isPure && !fsLabelsOff) {
          // label just outside the shield at the impact point
          const lx = cx + Math.cos(ang) * (markR + size + 9);
          const ly = cy + Math.sin(ang) * (markR + size + 9);
          ctx.save();
          ctx.fillStyle = 'rgba(226,232,240,' + (0.9 * fade24).toFixed(3) + ')';
          ctx.font = '600 10px Inter, sans-serif';
          ctx.textAlign = Math.cos(ang) < -0.2 ? 'right' : (Math.cos(ang) > 0.2 ? 'left' : 'center');
          ctx.textBaseline = 'middle';
          ctx.fillText(pct.toFixed(1) + '% — ' + (nm.worker || 'Miner'), lx, ly);
          ctx.restore();
        }
      }
    }

    // Active Near-Miss Meteors streaking across Cosmos
    for (let i = nearMissMeteors.length - 1; i >= 0; i--) {
      const nm = nearMissMeteors[i];
      nm.t += dt;
      if (nm.t >= nm.duration) { nearMissMeteors.splice(i, 1); continue; }
      const p = nm.t / nm.duration;
      const [mr, mg, mb] = hexToRgbTuple(nm.color || activeAccentHex(state));
      const mx = W * nm.sx + (W * 0.78) * p;
      const my = H * nm.sy + (H * 0.36) * p;
      const tx = mx - 120, ty = my - 55;
      ctx.save();
      const grad = ctx.createLinearGradient(mx, my, tx, ty);
      grad.addColorStop(0, 'rgba(' + mr + ',' + mg + ',' + mb + ',' + (1 - p * 0.4).toFixed(3) + ')');
      grad.addColorStop(1, 'rgba(' + mr + ',' + mg + ',' + mb + ',0)');
      ctx.strokeStyle = grad;
      ctx.lineWidth = 4.5;
      ctx.shadowColor = 'rgba(' + mr + ',' + mg + ',' + mb + ',0.95)';
      ctx.shadowBlur = 16;
      ctx.beginPath();
      ctx.moveTo(mx, my);
      ctx.lineTo(tx, ty);
      ctx.stroke();
      ctx.fillStyle = '#FFFFFF';
      ctx.beginPath();
      ctx.arc(mx, my, 4, 0, Math.PI * 2);
      ctx.fill();
      if (!isPure) {
        ctx.shadowBlur = 0;
        ctx.font = '700 11.5px Inter, sans-serif';
        ctx.fillStyle = nm.color || activeAccentHex(state);
        ctx.textAlign = 'left';
        ctx.fillText('☄ NEAR MISS ' + nm.pct.toFixed(1) + '% — ' + nm.worker, mx + 10, my - 6);
      }
      ctx.restore();
    }

    // POOL-07 Option A: Expanding new-block delivery pulse + "N miners notified" banner
    for (let i = newBlockPulses.length - 1; i >= 0; i--) {
      const np = newBlockPulses[i];
      np.t += dt;
      if (np.t >= np.duration) {
        newBlockPulses.splice(i, 1);
        continue;
      }
      const prog = Math.min(1, np.t / 1.45);
      const fade = np.t < 1.6 ? 1 : Math.max(0, 1 - (np.t - 1.6) / (np.duration - 1.6));
      const pulseR = shieldR + prog * (Math.max(maxRx, maxRy) * 1.05 - shieldR);
      ctx.save();
      const pulseHex = activeAccentHex(state);
      const [pr, pg, pb] = hexToRgbTuple(pulseHex);
      ctx.strokeStyle = 'rgba(' + pr + ',' + pg + ',' + pb + ',' + (0.95 * (1 - prog * 0.72) * fade).toFixed(3) + ')';
      ctx.lineWidth = 5.5 * (1 - prog * 0.45);
      ctx.shadowColor = 'rgba(' + pr + ',' + pg + ',' + pb + ',0.85)';
      ctx.shadowBlur = 16 * (1 - prog);
      ctx.beginPath();
      ctx.ellipse(cx, cy, pulseR, pulseR * 0.56, 0, 0, Math.PI * 2);
      ctx.stroke();
      if (!isPure) {
        const txt = '⚡ NEW BLOCK' + (np.height ? ' #' + np.height.toLocaleString() : '') + ' · ' + np.notified + ' miner' + (np.notified === 1 ? '' : 's') + ' notified';
        ctx.font = '700 11.5px Inter, sans-serif';
        const tw = ctx.measureText(txt).width + 22;
        const bx = cx - tw / 2, by = Math.max(12, cy - maxRy - 26);
        ctx.globalAlpha = fade;
        ctx.fillStyle = 'rgba(11, 15, 24, 0.88)';
        ctx.strokeStyle = 'rgba(' + pr + ',' + pg + ',' + pb + ',0.72)';
        ctx.lineWidth = 1.2;
        ctx.beginPath();
        ctx.roundRect(bx, by, tw, 24, 12);
        ctx.fill();
        ctx.stroke();
        ctx.fillStyle = pulseHex;
        ctx.textAlign = 'center';
        ctx.textBaseline = 'middle';
        ctx.fillText(txt, cx, by + 12);
      }
      ctx.restore();

    }

    // Block Found Celebrations: winning beam shatters shield & penetrates straight into the centre block cube!
    let showingCelBanner = false;
    for (let i = blockCelebrations.length - 1; i >= 0; i--) {
      const cel = blockCelebrations[i];
      cel.t += dt;
      if (cel.t >= cel.duration) {
        blockCelebrations.splice(i, 1);
        continue;
      }
      const sx0 = cx + cel.ox * sz;
      const sy0 = cy + cel.oy * sz;
      const ang = Math.atan2(sy0 - cy, sx0 - cx);

      if (cel.t < 1.1) {
        const p = Math.min(1, cel.t / 0.85);
        const hx = sx0 + (cx - sx0) * p;
        const hy = sy0 + (cy - sy0) * p;
        if (cel.t >= 0.45 && !cel.shattered) {
          cel.shattered = true;
          spawnShieldShatter(cel.color);
          shieldRipples.push({ angle: ang, color: '#FEF08A', t: 0 });
        }
        ctx.save();
        const lg = ctx.createLinearGradient(sx0, sy0, hx, hy);
        lg.addColorStop(0, cel.color + '00');
        lg.addColorStop(0.5, cel.color);
        lg.addColorStop(1, '#FEF08A');
        ctx.strokeStyle = lg;
        ctx.lineWidth = 5;
        ctx.lineCap = 'round';
        ctx.beginPath();
        ctx.moveTo(sx0, sy0);
        ctx.lineTo(hx, hy);
        ctx.stroke();
        ctx.restore();
      }

      if (cel.t >= 0.65) {
        const waveT = (cel.t - 0.65) / 2.2;
        if (waveT < 1) {
          ctx.save();
          ctx.strokeStyle = '#FEF08A';
          ctx.globalAlpha = (1 - waveT) * 0.9;
          ctx.lineWidth = 4 * (1 - waveT);
          ctx.beginPath();
          ctx.arc(cx, cy, sz * (0.6 + waveT * 3.2), 0, Math.PI * 2);
          ctx.stroke();
          ctx.restore();
        }
        if (!isPure) {
          showingCelBanner = true;
          const fade = cel.t > cel.duration - 1.2 ? (cel.duration - cel.t) / 1.2 : 1;
          ctx.save();
          ctx.globalAlpha = Math.max(0, Math.min(1, fade));
          ctx.textAlign = 'center';
          ctx.fillStyle = '#FEF08A';
          ctx.font = '700 ' + Math.round(sz * 0.24) + 'px Orb, sans-serif';
          const title = (cel.isTest ? '[TEST] ' : '') + 'BLOCK FOUND!';
          ctx.fillText(title, cx, cy - sz * 1.95);
          ctx.fillStyle = '#F8FAFC';
          ctx.font = '600 ' + Math.round(sz * 0.14) + 'px Inter, sans-serif';
          ctx.fillText('#' + Number(cel.height).toLocaleString() + ' · Found by ' + cel.worker + ' (' + cel.port + ')', cx, cy - sz * 1.65);
          ctx.restore();
        }
      }
    }

    // Persistent 100-Confirmation Maturity HUD badge while forcefield is OPEN
    if (maturity && !isPure && !showingCelBanner) {
      ctx.save();
      ctx.textAlign = 'center';
      ctx.fillStyle = '#FEF08A';
      ctx.font = '700 ' + Math.max(11, Math.round(sz * 0.155)) + 'px Orb, sans-serif';
      const label = (maturity.is_test ? '[TEST] ' : '') + 'BLOCK FOUND · ' + (maturity.confirmations || 0) + '/100 CONFIRMING';
      // Nudged higher so the banner clears the top orbiting miners.
      ctx.fillText(label, cx, cy - sz * 2.62);
      ctx.fillStyle = '#CBD5E1';
      ctx.font = '600 ' + Math.max(10, Math.round(sz * 0.115)) + 'px Inter, sans-serif';
      ctx.fillText('#' + Number(maturity.height || 0).toLocaleString() + ' · ' + (maturity.finder_worker || 'Miner') + ' · Shield Open Until Mature', cx, cy - sz * 2.36);
      ctx.restore();
    }
    ctx.restore();
    state = savedState;
  }

  window.HCUK_CosmosState = {
    height: 0,
    coin_profile: (window.HCUK_BOOT_COIN && window.HCUK_BOOT_COIN.coin) ? window.HCUK_BOOT_COIN : undefined,
    subsidy_sats: 0,
    fees_sats: 0,
    difficulty: 0,
    best_share: 0,
    miners: [],
    active_maturity: { active: false, count: 0 },
    lan_peers: [],
    visuals: {
      cosmos_object_style: 'auto',
      cosmos_worker_labels: 'always',
      cosmos_share_pulses: true,
      cosmos_orbit_speed: 'normal',
      cosmos_orbit_style: 'multi3d',
      cosmos_block_style: 'gold',
      cosmos_cube_motion: 'rotating',
      cosmos_distant_group: 'pool',
      cosmos_burn_in_drift: true,
      cosmos_ambient_meteors: true,
      cosmos_meteor_freq: 'normal'
    }
  };


  // ---------- beta.7: clickable Cosmos quick links (canvas stays clean at rest) ----------
  function stripWorker(user) {
    return window.HCUK_PoolLinks.stripWorker(user);
  }

  function poolHostOf(url) {
    return window.HCUK_PoolLinks.poolHostOf(url);
  }

  function poolHostName(url) {
    return window.HCUK_PoolLinks.poolHostName(url);
  }

  function isPrivateHost(h) {
    return window.HCUK_PoolLinks.isPrivateHost(h);
  }

  // Map a miner's pool URL + wallet to that pool's live wallet/stats page.
  function activePoolLink(poolURL, wallet, onThisPool) {
    const st = window.HCUK_CosmosState || {};
    return window.HCUK_PoolLinks.resolveActivePoolLink(poolURL, wallet, onThisPool, st.pool_link_overrides || [], location);
  }

  let popoverEl = null;
  let bchPrivatePopover = false;
  let bchPopupSeq = 0;
  function closeCosmosPopover() {
    if (popoverEl) { popoverEl.remove(); popoverEl = null; }
    bchPrivatePopover = false;
  }

  function escHtml(s) {
    return String(s == null ? '' : s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  }

  function minerRowHtml(row) {
    const dash = row.ip ? ('<a href="http://' + escHtml(row.ip) + '/" target="_blank" rel="noopener">Miner Dashboard</a>') : '';
    let poolHtml = '';
    if (Array.isArray(row.pools) && row.pools.length > 1) {
      poolHtml = row.pools.map(p => {
        const pct = p.percent > 0 ? (' · ' + Math.round(p.percent) + '%') : '';
        const text = (p.link && p.link.label ? p.link.label : (p.label || 'Pool')) + pct;
        if (p.link && p.link.url) {
          const isLocal = Boolean(p.isLocal || p.link.url.startsWith('#'));
          const targetAttr = isLocal ? '' : ' target="_blank" rel="noopener"';
          return '<a class="cp-pool" href="' + escHtml(p.link.url) + '"' + targetAttr + '>' + escHtml(text) + '</a>';
        }
        return '<span class="cp-none" title="Stratum host — set a custom web URL in Settings → Pool Link Overrides">' + escHtml(text) + ' (set link in Settings)</span>';
      }).join('');
    } else {
      if (row.pool && row.pool.url) {
        poolHtml = '<a class="cp-pool" href="' + escHtml(row.pool.url) + '" target="_blank" rel="noopener">Active Pool · ' + escHtml(row.pool.label) + '</a>';
      } else if (row.pool && row.pool.label) {
        poolHtml = '<span class="cp-none" title="Stratum host — set a custom web URL in Settings → Pool Link Overrides">Pool · ' + escHtml(row.pool.label) + ' (set link in Settings)</span>';
      } else {
        poolHtml = '<span class="cp-none">Pool unknown</span>';
      }
    }
    return '<div class="cp-miner"><div class="cp-name">' + escHtml(row.name || row.ip || 'Miner') + '</div>' +
      '<div class="cp-meta">' + escHtml([row.ip, row.model, row.hashrate].filter(Boolean).join(' · ')) + '</div>' +
      '<div class="cp-links">' + dash + poolHtml + '</div></div>';
  }

  function openCosmosPopover(title, rows, clientX, clientY) {
    closeCosmosPopover();
    const el = document.createElement('div');
    el.className = 'cosmos-popover';
    el.setAttribute('role', 'dialog');
    el.innerHTML = '<div class="cp-head"><span class="cp-title">' + escHtml(title) + '</span><button class="cp-close" aria-label="Close">×</button></div>' +
      (rows.length ? rows.map(minerRowHtml).join('') : '<div class="cp-meta">No miners listed</div>');
    (document.fullscreenElement || document.webkitFullscreenElement || document.body).appendChild(el);
    const w = el.offsetWidth, h = el.offsetHeight;
    let left = clientX + 12, top = clientY + 12;
    if (left + w > window.innerWidth - 8) left = clientX - w - 12;
    if (top + h > window.innerHeight - 8) top = clientY - h - 12;
    el.style.left = Math.max(8, left) + 'px';
    el.style.top = Math.max(8, top) + 'px';
    el.querySelector('.cp-close').addEventListener('click', (e) => { e.stopPropagation(); closeCosmosPopover(); });
    popoverEl = el;
  }

  function bchHomeMiner(hit) {
    const st = window.HCUK_CosmosState || {};
    return !!(hit && hit.kind === 'miner' && focusState.mode === 'home');
  }

  function bchHomePoolLink(m, matchedPeers) {
    const st = window.HCUK_CosmosState || {};
    const candidates = [];
    for (const dv of matchedPeers) {
      if (Array.isArray(dv.all_pools)) {
        for (const ap of dv.all_pools) if (ap && ap.is_local_pool) candidates.push(ap.url || ap.host || '');
      } else if (dv.is_local_pool) candidates.push(dv.pool_url || '');
    }
    const role = (st.port_roles || []).find(p => p && p.name === m.port_name);
    const stratumPort = m.port || (role && role.port);
    const host = location.hostname.includes(':') ? '[' + location.hostname + ']' : location.hostname;
    if (stratumPort) candidates.push('stratum+tcp://' + host + ':' + stratumPort);
    candidates.push(host + (location.port ? ':' + location.port : ''));
    candidates.push(host);
    for (const c of candidates) {
      if (!c) continue;
      const ov = window.HCUK_PoolLinks.resolveOverride(c, m.address || m.worker || '', st.pool_link_overrides || []);
      if (ov) return ov;
    }
    return activePoolLink('', m.address, true);
  }

  function rowsForHit(hit) {
    if (hit.kind === 'miner') {
      const m = hit.miner || {};
      const homeBCH = bchHomeMiner(hit);
      // POOL-13: Match local miner IP against LAN scan peers to list all active pools on dual/multi-pool devices.
      const localEntry = {
        label: 'This Pool',
        percent: 0,
        isLocal: true,
        link: activePoolLink('', m.address, true)
      };
      const pools = [localEntry];
      const seenKeys = new Set(['local']);
      const matchedPeers = (homeBCH ? ((window.HCUK_CosmosState || {}).lan_peers || []) : (state.lan_peers || [])).filter(p => p && m.remote_ip && p.ip === m.remote_ip);
      if (homeBCH) localEntry.link = bchHomePoolLink(m, matchedPeers);
      for (const dv of matchedPeers) {
        if (Array.isArray(dv.all_pools) && dv.all_pools.length > 0) {
          for (const ap of dv.all_pools) {
            if (ap.is_local_pool) {
              if (Number(ap.percent) > 0 && localEntry.percent === 0) localEntry.percent = Number(ap.percent);
              continue;
            }
            const k = String(ap.url || ap.host || ap.pool_label || '').toLowerCase();
            if (!k || seenKeys.has(k)) continue;
            seenKeys.add(k);
            pools.push({
              label: ap.pool_label || ap.host || 'Pool',
              percent: Number(ap.percent) || 0,
              isLocal: false,
              link: activePoolLink(ap.url || '', ap.wallet || '', false)
            });
          }
        } else if (dv.pool_url) {
          const k = String(dv.pool_url).toLowerCase();
          if (!seenKeys.has(k)) {
            seenKeys.add(k);
            pools.push({
              label: dv.pool_label || dv.pool_url,
              percent: 0,
              isLocal: false,
              link: activePoolLink(dv.pool_url, dv.wallet || '', false)
            });
          }
        }
      }
      return [{
        name: m.worker,
        ip: m.remote_ip,
        model: m.user_agent || m.port_name,
        hcukOS: isHcukOS(m.user_agent),
        hashrate: m.hashrate_hps > 0 ? fmtHashShort(m.hashrate_hps) : '',
        pool: homeBCH ? localEntry.link : activePoolLink('', m.address, true),
        pools: pools.length > 1 ? pools : null
      }];
    }
    const devs = hit.kind === 'system' ? (hit.devices || []) : [hit.dev];
    return devs.filter(Boolean).map(dv => {
      const multi = Array.isArray(dv.all_pools) && dv.all_pools.length > 1
        ? dv.all_pools.map(ap => ({
            label: ap.is_local_pool ? 'This Pool' : (ap.pool_label || ap.host || 'Pool'),
            percent: Number(ap.percent) || 0,
            isLocal: Boolean(ap.is_local_pool),
            link: activePoolLink(ap.url || '', ap.wallet || '', Boolean(ap.is_local_pool))
          }))
        : null;
      return {
        name: dv.name || dv.ip,
        ip: dv.ip,
        model: dv.model,
        hashrate: '',
        pool: activePoolLink(dv.pool_url, dv.wallet || '', false),
        pools: multi
      };
    });
  }

  function hitAt(key, x, y) {
    const list = hitTargets[key] || [];
    let best = null, bestD = Infinity;
    // Prefer specific miner dots over the system sphere when both overlap.
    for (const h of list) {
      const d = Math.hypot(h.x - x, h.y - y);
      if (d <= h.r) {
        const score = (h.kind === 'system' ? d + 1000 : d);
        if (score < bestD) { bestD = score; best = h; }
      }
    }
    return best;
  }

  function bindClicks(id, key) {
    const el = document.getElementById(id);
    if (!el) return;
    el.addEventListener('mousemove', (e) => {
      const r = el.getBoundingClientRect();
      el.style.cursor = hitAt(key, e.clientX - r.left, e.clientY - r.top) ? 'pointer' : '';
    });
    el.addEventListener('click', (e) => {
      const r = el.getBoundingClientRect();
      const hit = hitAt(key, e.clientX - r.left, e.clientY - r.top);
      if (bchPopupSeq) bchPopupSeq++;
      if (!hit) { closeCosmosPopover(); return; }
      e.stopPropagation();
      if (hit.kind === 'sibling-cluster') {
        focusSibling(hit.coin);
        return;
      }
      if (hit.kind === 'home-cluster') {
        returnHome();
        return;
      }
      const focusScope = (window.HCUK_CosmosState && window.HCUK_CosmosState.visuals && window.HCUK_CosmosState.visuals.cosmos_focus_scope) || 'native';
      if (hit.kind === 'system' && focusScope === 'all') {
        focusExternal(hit.label, hit.devs || [], hit.color || '#38BDF8');
        return;
      }
      if (bchHomeMiner(hit)) {
        const cx = e.clientX, cy = e.clientY;
        const seq = ++bchPopupSeq;
        fetch('/api/settings', { cache: 'no-store' })
          .then(resp => { if (!resp.ok) throw new Error('privacy status unavailable'); return resp.json(); })
          .then(d => {
            if (seq !== bchPopupSeq) return;

            const locked = !!d.privacy_locked;
            const unlocked = typeof unlockedPassword !== 'undefined' && !!unlockedPassword;
            const m = hit.miner || {};
            if (locked && !unlocked) {
              closeCosmosPopover();
              openCosmosPopover('Miner', [], cx, cy);
              const body = popoverEl.querySelector('.cp-meta');
              if (body) body.textContent = 'Privacy Lock is on. Unlock to view miner links.';
              return;
            }
            openCosmosPopover(m.worker || 'Miner', rowsForHit(hit), cx, cy);
            bchPrivatePopover = true;
          })
          .catch(() => {
            if (seq !== bchPopupSeq) return;
            closeCosmosPopover();
            openCosmosPopover('Miner', [], cx, cy);
            const body = popoverEl.querySelector('.cp-meta');
            if (body) body.textContent = 'Unable to check Privacy Lock. Try again.';
          });
        return;
      }
      const title = hit.kind === 'system' ? (hit.label + ' · distant miners') : (hit.kind === 'distant-miner' ? (hit.dev && (hit.dev.name || hit.dev.ip)) : (hit.miner && hit.miner.worker));
      openCosmosPopover(title || 'Miner', rowsForHit(hit), e.clientX, e.clientY);
    });
  }

  document.addEventListener('click', (e) => {
    if (bchPopupSeq && !(popoverEl && popoverEl.contains(e.target))) bchPopupSeq++;
    if (popoverEl && !popoverEl.contains(e.target)) closeCosmosPopover();
  });
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') closeCosmosPopover();
  });

  function bindHover(id, key) {
    const el = document.getElementById(id);
    if (!el) return;
    el.addEventListener('mousemove', (e) => {
      const r = el.getBoundingClientRect();
      hoverState[key].x = e.clientX - r.left;
      hoverState[key].y = e.clientY - r.top;
    });
    el.addEventListener('mouseleave', () => {
      hoverState[key].x = -999;
      hoverState[key].y = -999;
    });
  }
  window.addEventListener('DOMContentLoaded', () => {
    bindHover('dashCosmos', 'dash');
    bindHover('fsCosmos', 'fs');
    bindClicks('dashCosmos', 'dash');
    bindClicks('fsCosmos', 'fs');
  });

  let lastCelebrationsActive = null;
  function loop() {
    const nowT = performance.now() / 1000;
    const dt = Math.min(0.05, Math.max(0.001, nowT - lastFrameT));
    lastFrameT = nowT;
    if (bchPrivatePopover && popoverEl) {
      const st = window.HCUK_CosmosState || {};
      if (st.privacy_locked && !(typeof unlockedPassword !== 'undefined' && unlockedPassword)) closeCosmosPopover();
    }
    const visuals = getVisuals(window.HCUK_CosmosState);
    const mult = speedMultiplier(visuals.orbitSpeed);
    simTime += dt * mult;
    if (visuals.cubeMotion !== 'static') {
      cubeSpinTime += dt * (mult === 0 ? 0.35 : Math.min(1.5, mult));
    }

    const celebrationsActive = window.HCUK_HasActiveCelebrations();
    if (celebrationsActive !== lastCelebrationsActive) {
      lastCelebrationsActive = celebrationsActive;
      window.dispatchEvent(new Event('hcuk:celebrations-changed'));
    }
    const dashCanvas = document.getElementById('dashCosmos');
    if (dashCanvas && dashCanvas.offsetParent !== null) {
      renderCanvas(dashCanvas, window.HCUK_CosmosState, false, dt);
    }
    const fsOverlay = document.getElementById('fsOverlay');
    if (fsOverlay && fsOverlay.classList.contains('on')) {
      renderCanvas(document.getElementById('fsCosmos'), window.HCUK_CosmosState, true, dt);
    }
    requestAnimationFrame(loop);
  }
  requestAnimationFrame(loop);
})();
