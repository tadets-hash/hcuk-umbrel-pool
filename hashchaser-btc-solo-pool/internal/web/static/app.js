
// ==================== Coin-profile driven labels (BTC / BCH / DGB) ====================
function isBCH() { return latestCoinProfile && latestCoinProfile.coin === 'bch'; }
function isDGB() { return latestCoinProfile && latestCoinProfile.coin === 'dgb'; }
function isNonBTC() { return isBCH() || isDGB(); }
function coinTicker() { return (latestCoinProfile && latestCoinProfile.ticker) || 'BTC'; }
function coinName() { return (latestCoinProfile && latestCoinProfile.name) || 'Bitcoin'; }
function coinNodeName() { return (latestCoinProfile && latestCoinProfile.node_name) || 'Bitcoin Core'; }
function coinPort(name) {
  const specs = (lastDash && lastDash.port_specs) || [];
  const s = specs.find(p => p.name === name);
  if (s) return s.port;
  const p = latestCoinProfile || {};
  return ({ Spark: p.default_spark_port, Orbit: p.default_orbit_port, Supernova: p.default_supernova_port, SV2: p.default_sv2_port, Family: p.default_family_port })[name] || '';
}
function setText(el, txt) { if (el && el.textContent !== txt) el.textContent = txt; }
function applyCoinLabels(d) {
  if (!isNonBTC()) return;
  const tk = coinTicker();
  const prof = latestCoinProfile;
  document.querySelectorAll('[data-port]').forEach(b => {
    const n = b.getAttribute('data-port');
    if (!n || n === 'all') return;
    b.childNodes.forEach(c => { if (c.nodeType === 3 && /:\d+/.test(c.nodeValue)) c.nodeValue = c.nodeValue.replace(/:\d+/, ':' + coinPort(n)); });
  });
  document.querySelectorAll('.cosmos-legend span').forEach(sp => {
    sp.childNodes.forEach(c => {
      if (c.nodeType !== 3) return;
      const m = c.nodeValue.match(/Trusted Pool :(\d+)/);
      if (m) c.nodeValue = c.nodeValue.replace(/:\d+/, ':' + coinPort('Family'));
    });
  });
  // Settings port rows: each row's badge names the port
  const badgePort = { 'Spark': 'Spark', 'Orbit': 'Orbit', 'Supernova': 'Supernova', 'Stratum V2': 'SV2', 'Trusted Pool': 'Family' };
  document.querySelectorAll('.port-row .mono.org').forEach(el => {
    const badge = el.parentElement && el.parentElement.querySelector('.badge');
    const key = badge && badgePort[badge.textContent.trim()];
    if (key && /^:\d+$/.test(el.textContent.trim())) setText(el, ':' + coinPort(key));
  });
  const orbit = coinPort('Orbit'), spark = coinPort('Spark'), nova = coinPort('Supernova'), fam = coinPort('Family');
  document.querySelectorAll('code').forEach(c => {
    let t = c.textContent;
    t = t.replace(/:4333\b/g, ':' + orbit).replace(/:4331\b/g, ':' + spark).replace(/:4335\b/g, ':' + nova).replace(/:4337\b/g, ':' + fam).replace(/:4336\b/g, ':' + coinPort('SV2'));
    if (t !== c.textContent) c.textContent = t;
  });
  document.querySelectorAll('.dim, .muted, option, p, span, div, b').forEach(el => {
    el.childNodes.forEach(c => {
      if (c.nodeType !== 3) return;
      let t = c.nodeValue;
      const o = t;
      t = t.replace(/Supernova :4335/g, 'Supernova :' + nova).replace(/Port :4337/g, 'Port :' + fam).replace(/Payout \(:4337\)/g, 'Payout (:' + fam + ')').replace(/\(:4337 OFF\)/g, '(:' + fam + ' OFF)');
      if (t !== o) c.nodeValue = t;
    });
  });
  // Address chips
  const chips = document.querySelectorAll('#page-connect .badge');
  const fmts = prof.address_formats || [];
  let ci = 0;
  chips.forEach(ch => {
    const t = ch.textContent.trim();
    if (/^(Legacy 1…|Nested SegWit 3…|Native SegWit bc1q…|Taproot bc1p…|CashAddr.*|Legacy 3…)$/.test(t) && ci < fmts.length) setText(ch, fmts[ci++]);
  });
  document.querySelectorAll('#page-connect .muted').forEach(el => {
    if (el.textContent.includes('4 Bitcoin address formats')) el.textContent = el.textContent.replace('all 4 Bitcoin address formats supported', prof.address_formats_text || '');
  });
  // Units
  document.querySelectorAll('.ct, th, small, .dim').forEach(el => {
    if (el.children.length) return;
    const t = el.textContent.trim();
    if (t === 'Total BTC Won') setText(el, 'Total ' + tk + ' Won');
    else if (t === 'BTC') setText(el, tk);
    else if (t === 'Fee Payout BTC Address') setText(el, 'Fee Payout ' + tk + ' Address');
    else if (t === 'OP_RETURN SegWit witness commitment' && prof.segwit === false) { const box = document.getElementById('cbWitness'); el.style.display = 'none'; if (box) box.style.display = 'none'; }
    else if (t === 'Coinbase Signature & Witness Commitment' && prof.segwit === false) setText(el, 'Coinbase Signature');
    else if (t === 'Bitcoin Core & Mempool') setText(el, coinNodeName() + ' & Mempool');
    else if (t === 'Local Mempool URL') setText(el, 'External Explorer URL (optional)');
    else if (t === 'Bitcoin address (on-chain)') setText(el, 'Bitcoin (BTC) donation address (on-chain)');
  });
  const fee = document.getElementById('setFamFeeAddr');
  if (fee) fee.placeholder = isDGB() ? 'dgb1q… / dgb1p… / D… / S…' : 'bitcoincash:q… / bitcoincash:p… / 1… / 3…';
  const mp = document.getElementById('setMempoolUrl');
  if (mp) mp.placeholder = prof.explorer_url || '';
  document.querySelectorAll('p.muted, .dim, .muted').forEach(el => {
    if (el.children.length > 3) return;
    let h = el.innerHTML;
    const o = h;
    h = h.replace('HashChaserUK BTC Pool is free', (prof.app_name || 'HashChaserUK BCH Pool') + ' is free');
    h = h.replace('full 3.125 BTC subsidy', 'full ' + tk + ' block subsidy');
    h = h.replace('while Bitcoin Core builds', 'while the ' + coinNodeName() + ' builds');
    h = h.replace('or touches Bitcoin Core', 'or touches the ' + coinNodeName());
    h = h.replace('Strict 100-byte Bitcoin consensus', 'Strict 100-byte ' + coinName() + ' consensus');
    if (h !== o) el.innerHTML = h;
  });
  const sub = document.getElementById('cbModalSub');
  if (sub) setText(sub, 'Assembled directly from the ' + coinNodeName() + ' block template');
  const bs = document.querySelector('#setCosmosBlockStyle option[value="gold"]');
  if (bs) setText(bs, prof.block_style_label || 'Bitcoin Cash Green (Default)');
  document.querySelectorAll('#setHcukOSTheme option').forEach(o => { if (o.textContent.includes('Bitcoin orange')) o.textContent = o.textContent.replace('Bitcoin orange', isDGB() ? 'DigiByte blue' : 'Bitcoin Cash green'); });
  const badge = document.querySelector('.qr-card .badge.b-sv2');
  if (badge && badge.textContent.includes('On-Chain BTC')) setText(badge, '₿ On-Chain BTC donation');
  if (isDGB()) {
    const hTab = document.querySelector('[data-nettab="halving"]');
    if (hTab) setText(hTab, 'Reward Reduction');
  }
  renderBCHMempool(d && d.mempool);
}

function blockExplorerHref(base, b) {
  if (isBCH() && /blockchair\.com/i.test(base || '')) {
    return base.replace(/\/$/, '') + '/block/' + encodeURIComponent(b.height);
  }
  return (base || '') + '/block/' + encodeURIComponent(b.block_hash);
}

function renderBCHMempool(mp) {
  const card = document.getElementById('netCardBody');
  if (!card || !isNonBTC()) return;
  let el = document.getElementById('bchMempoolLine');
  if (!el) {
    el = document.createElement('div');
    el.id = 'bchMempoolLine';
    el.className = 'dim';
    el.style.cssText = 'font-size:11px;margin-top:8px';
    card.parentElement.appendChild(el);
  }
  const ex = ((cachedSettings && cachedSettings.mempool_url) || (latestCoinProfile.explorer_url) || '').replace(/\/$/, '');
  const link = ex ? ' · <a class="org" target="_blank" rel="noopener" href="' + escHtml(ex) + '">Explorer ↗</a>' : '';
  if (mp && mp.available) {
    el.innerHTML = 'Mempool (node RPC): <b>' + Number(mp.tx_count || 0).toLocaleString() + '</b> tx · ' + (Number(mp.bytes || 0) / 1e6).toFixed(2) + ' MB · min fee ' + Number(mp.min_fee_coin_kb != null ? mp.min_fee_coin_kb : (mp.min_fee_bch_kb || 0)).toFixed(8) + ' ' + coinTicker() + '/kB' + link;
  } else {
    el.innerHTML = 'Mempool: waiting for ' + coinNodeName() + ' RPC' + link;
  }
}

// ==================== COIN PROFILE, SIBLING POLLING & FOCUS-SWAP ====================
let latestSiblingTelemetry = null;
let latestSiblingsList = [];

function coinAccentFallback(coin) {
  const c = String(coin || '').toLowerCase();
  if (c === 'bch') return '#0AC18E';
  if (c === 'dgb') return '#0088FF';
  if (c === 'btc') return '#F7931A';
  return (latestCoinProfile && latestCoinProfile.accent_hex) || '#F7931A';
}
function siblingAccent(s) {
  if (s && s.accent_hex) return s.accent_hex;
  return coinAccentFallback(s && s.coin);
}

let latestCoinProfile = { coin: 'btc', ticker: 'BTC', name: 'Bitcoin', accent_hex: '#F7931A', daa: '2016-block retarget' };

function applyCoinProfile(prof, version) {
  if (!prof) return;
  latestCoinProfile = prof;
  document.body.classList.toggle('coin-bch', prof.coin === 'bch');
  document.body.classList.toggle('coin-dgb', prof.coin === 'dgb');
  document.title = (prof.app_name || ('HashChaserUK ' + prof.ticker + ' Pool')) + ' · Sortem Venor';
  const tkEl = document.getElementById('brandCoinTicker');
  if (tkEl) tkEl.textContent = prof.ticker || 'BTC';
  const verEl = document.getElementById('brandVersionBadge');
  if (verEl && version) verEl.textContent = 'v' + version;
  const subEl = document.getElementById('cosmosLiveCoinSub');
  if (subEl) subEl.textContent = 'Live ' + (prof.ticker || 'BTC') + ' block template';
  const ftEl = document.getElementById('footerCoinVer');
  if (ftEl) ftEl.textContent = (prof.ticker || 'BTC') + ' v' + (version || '');
}

// beta.22: the server injects this pool's coin profile into index.html, so coin colours,
// tickers and node names are right from the first paint and stay right if a later render fails.
(function applyBootCoin() {
  const boot = window.HCUK_BOOT_COIN;
  if (!boot || !boot.coin) return;
  applyCoinProfile(boot, window.HCUK_BOOT_VERSION || '');
  const pillTxt = document.getElementById('nodePillText');
  if (pillTxt && boot.node_name) pillTxt.textContent = boot.node_name + ' · Connecting';
  const netBody = document.getElementById('netCardBody');
  if (netBody && boot.node_name) netBody.textContent = 'Loading pool dashboard…';
  try { applyCoinLabels(null); } catch (_) {}
})();

function updatePortFilterLabels(portSpecs) {
  if (!Array.isArray(portSpecs)) return;
  const wrap = document.getElementById('dashPortFilter');
  if (!wrap) return;
  const dots = { Spark: '#38BDF8', Orbit: latestCoinProfile.accent_hex || '#F7931A', Supernova: '#A855F7', SV2: '#22C55E', Family: '#F472B6' };
  const names = { Spark: 'Spark', Orbit: 'Orbit', Supernova: 'Supernova', SV2: 'SV2', Family: 'Trusted Pool' };
  portSpecs.forEach(ps => {
    const btn = wrap.querySelector('button[data-port="' + ps.name + '"]');
    if (btn) {
      btn.innerHTML = '<span class="fdot" style="background:' + (dots[ps.name] || '#F7931A') + '"></span>' + (names[ps.name] || ps.name) + ' :' + ps.port;
    }
  });
}

let siblingTelemetryPollPending = false;
async function pollSiblingTelemetry() {
  if (siblingTelemetryPollPending) return;
  siblingTelemetryPollPending = true;
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 10000);
  try {
    const r = await fetch('/api/sibling/telemetry', { cache: 'no-store', signal: controller.signal });
    if (!r.ok) return;
    const data = await r.json();
    const rawList = (data && Array.isArray(data.siblings)) ? data.siblings.filter(s => s && s.available) : ((data && data.available) ? [data] : []);
    latestSiblingsList = rawList;
    latestSiblingTelemetry = rawList.length > 0 ? rawList[0] : null;
    if (window.HCUK_CosmosState) {
      window.HCUK_CosmosState.sibling = latestSiblingTelemetry;
      window.HCUK_CosmosState.siblings = latestSiblingsList;
    }
    renderFocusBanners();
  } catch (_) {
    // Graceful degradation when sibling pool is absent
  } finally {
    clearTimeout(timer);
    siblingTelemetryPollPending = false;
  }
}

function fmtFocusCountdown(sec) {
  const s = Math.max(0, Number(sec || 0));
  const m = Math.floor(s / 60);
  const r = s % 60;
  return m + ':' + String(r).padStart(2, '0');
}

function renderFocusBanners() {
  const dashEl = document.getElementById('dashFocusBanner');
  const fsEl = document.getElementById('fsFocusBanner');
  if (!window.HCUK_FocusSwap) return;
  const snap = window.HCUK_FocusSwap.getState();
  const focusVisuals = (window.HCUK_CosmosState && window.HCUK_CosmosState.visuals) || {};
  const bannerStyle = focusVisuals.cosmos_focus_banner_style || 'pill';
  const availSibs = Array.isArray(latestSiblingsList) ? latestSiblingsList : [];
  const showSwapped = snap.mode !== 'home';
  const showQuickPill = !showSwapped && availSibs.length > 0 && bannerStyle !== 'off';
  [dashEl, fsEl].forEach(el => {
    if (!el) return;
    if (!showSwapped && !showQuickPill) {
      el.style.display = 'none';
      return;
    }
    const homeTicker = (snap.home && snap.home.ticker) || coinTicker();
    const homeAccent = (snap.home && snap.home.accent_hex) || (latestCoinProfile && latestCoinProfile.accent_hex) || '#F7931A';
    el.classList.toggle('variant-bar', bannerStyle === 'bar');
    el.dataset.bannerStyle = bannerStyle === 'bar' ? 'bar' : 'pill';

    if (showQuickPill) {
      el.style.setProperty('--focus-accent', homeAccent);
      el.style.display = 'flex';
      const chips = availSibs.map(s => {
        const acc = escHtml(siblingAccent(s));
        const rigs = (s.kpis && s.kpis.active_miners) || 0;
        return '<button type="button" class="fb-chip" style="border-color:' + acc + '66" onclick="window.HCUK_FocusSwap && window.HCUK_FocusSwap.focusSibling(\'' + escHtml(s.coin) + '\')">' +
          '<span class="fb-chip-dot" style="background:' + acc + '"></span>' +
          '⇄ ' + escHtml(s.ticker) + ' <span class="muted" style="font-weight:500">(' + rigs + ')</span>' +
        '</button>';
      }).join('');
      el.innerHTML =
        '<div class="fb-left">' +
          '<span class="fb-dot"></span>' +
          '<span class="fb-title">hcukPOOL ' + escHtml(homeTicker) + '</span>' +
          '<span class="fb-meta">Switch Cosmos view:</span>' +
        '</div>' +
        '<div class="fb-right"><div class="fb-swap-chips">' + chips + '</div></div>';
      return;
    }

    let accent = (latestCoinProfile && latestCoinProfile.accent_hex) || '#F7931A';
    let title = '';
    let meta = '';
    const activeCoin = (snap.mode === 'sibling' && snap.sibling) ? snap.sibling.coin : '';
    if (snap.mode === 'sibling' && snap.sibling) {
      accent = siblingAccent(snap.sibling);
      title = 'Viewing hcukPOOL ' + escHtml(snap.sibling.ticker) + ' (Live)';
      const h = (snap.sibling.node && snap.sibling.node.height) ? ('Block #' + Number(snap.sibling.node.height).toLocaleString()) : '';
      const rigs = (snap.sibling.kpis && snap.sibling.kpis.active_miners) || 0;
      const hps = fmtHashrate((snap.sibling.kpis && snap.sibling.kpis.total_hashrate_hps) || 0);
      meta = rigs + ' miners · ' + hps + (h ? (' · ' + h) : '');
    } else if (snap.mode === 'external' && snap.external) {
      accent = snap.external.color || '#38BDF8';
      title = 'Viewing ' + escHtml(snap.external.label) + ' (Local Fleet)';
      const devs = snap.external.devs || [];
      meta = devs.length + ' local LAN miner' + (devs.length === 1 ? '' : 's');
    }
    const otherChips = availSibs.filter(s => s.coin !== activeCoin).map(s => {
      const acc = escHtml(siblingAccent(s));
      return '<button type="button" class="fb-chip" style="border-color:' + acc + '66" onclick="window.HCUK_FocusSwap && window.HCUK_FocusSwap.focusSibling(\'' + escHtml(s.coin) + '\')">' +
        '<span class="fb-chip-dot" style="background:' + acc + '"></span>⇄ ' + escHtml(s.ticker) +
      '</button>';
    }).join('');
    const timerTxt = snap.expiresAt > 0 ? ('Auto-return ' + fmtFocusCountdown(snap.remainingSec)) : 'Manual return';
    el.style.setProperty('--focus-accent', accent);
    el.style.display = 'flex';
    el.innerHTML =
      '<div class="fb-left">' +
        '<span class="fb-dot"></span>' +
        '<span class="fb-title">' + title + '</span>' +
        '<span class="fb-meta">' + meta + '</span>' +
      '</div>' +
      '<div class="fb-right">' +
        (otherChips ? '<div class="fb-swap-chips">' + otherChips + '</div>' : '') +
        '<span class="fb-timer">' + timerTxt + '</span>' +
        '<button type="button" class="btn sm" onclick="window.HCUK_FocusSwap && window.HCUK_FocusSwap.returnHome()">↩ Return to ' + escHtml(homeTicker) + '</button>' +
      '</div>';
  });
}

function renderBackupMinersNote(d) {
  const noteEl = document.getElementById('backupMinersNote');
  if (!noteEl) return;
  const distant = d.distant_pools || [];
  const activeWorkers = new Set((d.miners || []).map(m => String(m.worker || '').toLowerCase()));
  const backupDevs = [];
  distant.forEach(p => {
    (p.devices || p.miners || []).forEach(dev => {
      const name = dev.name || dev.hostname || dev.ip || 'LAN miner';
      if (!activeWorkers.has(String(name).toLowerCase())) {
        backupDevs.push({ name, pool: p.pool_label || p.pool || 'external pool' });
      }
    });
  });
  if (backupDevs.length === 0) {
    noteEl.style.display = 'none';
    return;
  }
  const preview = backupDevs.slice(0, 4).map(x => '<b>' + escHtml(x.name) + '</b> → ' + escHtml(x.pool)).join(' · ');
  const more = backupDevs.length > 4 ? (' (+' + (backupDevs.length - 4) + ' more)') : '';
  noteEl.style.display = 'flex';
  noteEl.innerHTML =
    '<div>ℹ <b>' + backupDevs.length + '</b> LAN miner' + (backupDevs.length === 1 ? ' is' : 's are') + ' currently hashing on another / backup pool: <span class="bmn-list">' + preview + more + '</span></div>' +
    '<button type="button" class="btn sm" onclick="document.getElementById(\'btnEnterFs\') && document.getElementById(\'btnEnterFs\').click()">View in Cosmos</button>';
}

window.addEventListener('hcuk:focus-changed', renderFocusBanners);
setInterval(pollSiblingTelemetry, 5000);
setTimeout(pollSiblingTelemetry, 400);

// HashChaserUK BTC Pool v1.0.0-beta.4 Frontend
let currentPage = 'dashboard';
let dashPort = 'all';
let bsPort = 'all';
let unlockedPassword = '';
let cachedSettings = null;
let lastDash = null;
let cachedTopShares = [];
let topSharesLimit = 10;

// POOL-06: hcukOS theme switcher ("subtle" default | "outlined")
function applyHcukOSTheme(mode) {
  const m = (mode === 'outlined') ? 'outlined' : 'subtle';
  document.body.classList.remove('theme-hcuk-subtle', 'theme-hcuk-outlined');
  document.body.classList.add('theme-hcuk-' + m);
  try { localStorage.setItem('hcuk_pool_theme', m); } catch (_) {}
}
applyHcukOSTheme((function(){ try { return localStorage.getItem('hcuk_pool_theme') || 'subtle'; } catch(_) { return 'subtle'; } })());

// POOL-01 Option A: 6-band difficulty colour ladder (<50M, 50M-250M, 250M-1G, 1G-1T, 1T-100T crimson, 100T+ teal)
function diffBandIndex(diff) {
  const d = Number(diff) || 0;
  if (d >= 1e14) return 6;
  if (d >= 1e12) return 5;
  if (d >= 1e9)  return 4;
  if (d >= 250e6) return 3;
  if (d >= 50e6) return 2;
  return 1;
}

function toast(msg) {
  const el = document.getElementById('toast');
  el.textContent = msg;
  el.style.display = 'block';
  clearTimeout(window._toastT);
  window._toastT = setTimeout(() => { el.style.display = 'none'; }, 2800);
}

function fallbackCopyText(txt) {
  const ta = document.createElement('textarea');
  ta.value = txt;
  ta.setAttribute('readonly', '');
  ta.style.position = 'fixed';
  ta.style.left = '-9999px';
  ta.style.top = '0';
  ta.style.opacity = '0';
  document.body.appendChild(ta);
  ta.focus();
  ta.select();
  try { ta.setSelectionRange(0, txt.length); } catch (_) {}
  let ok = false;
  try { ok = document.execCommand('copy'); } catch (_) { ok = false; }
  document.body.removeChild(ta);
  return ok;
}

function flashCopyBtn(btn) {
  if (!btn || !btn.tagName) return;
  if (!btn.dataset.origText) btn.dataset.origText = btn.textContent;
  btn.textContent = 'Copied!';
  btn.classList.add('copied');
  clearTimeout(btn._copyTimer);
  btn._copyTimer = setTimeout(() => {
    btn.textContent = btn.dataset.origText || 'Copy';
    btn.classList.remove('copied');
  }, 1500);
}

function copyText(txt, btn) {
  const str = String(txt == null ? '' : txt);
  const done = (ok) => {
    if (ok) {
      flashCopyBtn(btn);
      toast('Copied: ' + (str.length > 64 ? str.slice(0, 64) + '…' : str));
    } else {
      toast('Copy failed — please select and copy manually');
    }
  };
  if (window.isSecureContext && navigator.clipboard && navigator.clipboard.writeText) {
    navigator.clipboard.writeText(str).then(() => done(true)).catch(() => done(fallbackCopyText(str)));
  } else {
    done(fallbackCopyText(str));
  }
}

function fmtHashrate(hps) {
  const isScrypt = window.HCUK_BOOT_COIN && window.HCUK_BOOT_COIN.coin === 'scrypt';
  if (!hps || hps <= 0) return isScrypt ? '0.00 <small>GH/s</small>' : '0.00 <small>TH/s</small>';
  if (hps >= 1e15) return (hps / 1e15).toFixed(2) + ' <small>PH/s</small>';
  if (hps >= 1e12) return (hps / 1e12).toFixed(2) + ' <small>TH/s</small>';
  if (hps >= 1e9) return (hps / 1e9).toFixed(2) + ' <small>GH/s</small>';
  if (hps >= 1e6) return (hps / 1e6).toFixed(2) + ' <small>MH/s</small>';
  return (hps / 1e3).toFixed(1) + ' <small>KH/s</small>';
}

function fmtDiff(d) {
  if (!d || d <= 0) return '0';
  if (d >= 1e12) return (d / 1e12).toFixed(2) + ' T';
  if (d >= 1e9) return (d / 1e9).toFixed(2) + ' G';
  if (d >= 1e6) return (d / 1e6).toFixed(2) + ' M';
  if (d >= 1e3) return (d / 1e3).toFixed(1) + ' K';
  if (d >= 1) return d.toFixed(2);
  return d.toFixed(4);
}

function fmtUptime(sec) {
  sec = Math.max(0, Math.floor(sec || 0));
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  return d + 'd ' + String(h).padStart(2, '0') + 'h ' + String(m).padStart(2, '0') + 'm';
}

// beta.5: the :4337 port keeps its internal name "Family" (settings/DB keys unchanged) but is shown as "Trusted Pool".
function portLabel(name) {
  return name === 'Family' ? 'Trusted Pool' : name;
}

function portBadge(name) {
  const cls = { Spark: 'b-spark', Orbit: 'b-orbit', Supernova: 'b-supernova', SV2: 'b-sv2', Family: 'b-family' }[name] || 'b-off';
  return '<span class="badge ' + cls + '">' + escHtml(portLabel(name)) + '</span>';
}

function switchPage(page) {
  if (page === 'fullscreen') {
    document.getElementById('fsOverlay').classList.add('on');
    if (typeof syncCosmosDismissButton === 'function') syncCosmosDismissButton();
    return;
  }
  currentPage = page;
  document.querySelectorAll('#mainTabs .tab').forEach(b => b.classList.toggle('on', b.dataset.page === page));
  document.querySelectorAll('.page').forEach(p => p.classList.toggle('on', p.id === 'page-' + page));
  if (page === 'dashboard') loadDashboard();
  if (page === 'best-shares') { loadBestShares(); loadHeatmap(); }
  if (page === 'blocks') loadBlocks();
  if (page === 'connect') renderConnectGuide();
  if (page === 'settings') loadSettings();
  if (page === 'coinbase') loadCoinbaseTab();
}
function escHtml(v) {
  return String(v == null ? '' : v).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}
function roleBadge(role) {
  return role === 'family'
    ? '<span class="badge b-role-family">Trusted Pool</span>'
    : '<span class="badge b-role-solo">Solo</span>';
}

// Nav tab handlers
document.querySelectorAll('#mainTabs .tab').forEach(b => {
  b.addEventListener('click', () => switchPage(b.dataset.page));
});
let fsIdleTimer = null;
function wakeFsControls() {
  const ov = document.getElementById('fsOverlay');
  if (!ov || !ov.classList.contains('on')) return;
  ov.classList.remove('fs-idle');
  if (fsIdleTimer) clearTimeout(fsIdleTimer);
  fsIdleTimer = setTimeout(() => {
    if (ov.classList.contains('on')) ov.classList.add('fs-idle');
  }, 3500);
}
function closeFsOverlay() {
  const ov = document.getElementById('fsOverlay');
  if (ov) {
    ov.classList.remove('on');
    ov.classList.remove('fs-idle');
  }
  if (fsIdleTimer) { clearTimeout(fsIdleTimer); fsIdleTimer = null; }
}
(function () {
  const ov = document.getElementById('fsOverlay');
  if (!ov) return;
  ['mousemove', 'pointermove', 'touchstart', 'click'].forEach(ev => {
    ov.addEventListener(ev, wakeFsControls, { passive: true });
  });
  document.addEventListener('keydown', (e) => {
    if (!ov.classList.contains('on')) return;
    if (e.key === 'Escape') {
      if (ov.classList.contains('fs-idle')) {
        wakeFsControls();
      } else {
        closeFsOverlay();
      }
      return;
    }
    wakeFsControls();
  });
})();
document.getElementById('btnEnterFs').addEventListener('click', () => { switchPage('fullscreen'); wakeFsControls(); });
document.getElementById('btnExitFs').addEventListener('click', closeFsOverlay);
// beta.5: lock page scrolling (and hide the grey right scrollbar) whenever Cosmos Fullscreen is showing.
(function () {
  const ov = document.getElementById('fsOverlay');
  const sync = () => {
    const on = ov.classList.contains('on') || !!document.fullscreenElement;
    document.documentElement.classList.toggle('fs-scroll-lock', on);
    document.body.classList.toggle('fs-scroll-lock', on);
  };
  new MutationObserver(sync).observe(ov, { attributes: true, attributeFilter: ['class'] });
  document.addEventListener('fullscreenchange', sync);
  sync();
})();
document.getElementById('btnPureSpace').addEventListener('click', () => { document.getElementById('fsOverlay').classList.toggle('pure'); wakeFsControls(); });
document.getElementById('btnFsLabels').addEventListener('click', () => {
  const ov = document.getElementById('fsOverlay');
  const off = ov.classList.toggle('no-labels');
  document.getElementById('btnFsLabels').textContent = off ? 'Labels: OFF' : 'Labels: ON';
  wakeFsControls();
});

// Orbit / Minimalist toggle
document.querySelectorAll('#viewToggle button').forEach(b => {
  b.addEventListener('click', () => {
    document.querySelectorAll('#viewToggle button').forEach(x => x.classList.remove('on'));
    b.classList.add('on');
    const wrap = document.getElementById('cosmosCardWrap');
    wrap.style.display = b.dataset.view === 'minimalist' ? 'none' : 'block';
    document.querySelector('.dash-grid').style.gridTemplateColumns = b.dataset.view === 'minimalist' ? '1fr' : '';
  });
});

// POOL-18: Multi-select port filter toggle bars (Cosmos All clears individual selections; any combination of ports works)
function bindMultiPortFilter(containerId, onChange) {
  const btns = Array.from(document.querySelectorAll('#' + containerId + ' button'));
  const allBtn = btns.find(x => x.dataset.port === 'all');
  const portBtns = btns.filter(x => x.dataset.port !== 'all');
  btns.forEach(b => {
    b.addEventListener('click', () => {
      if (b.dataset.port === 'all') {
        portBtns.forEach(x => x.classList.remove('on'));
        if (allBtn) allBtn.classList.add('on');
        onChange('all');
        return;
      }
      b.classList.toggle('on');
      const active = portBtns.filter(x => x.classList.contains('on')).map(x => x.dataset.port);
      if (active.length === 0 || active.length === portBtns.length) {
        portBtns.forEach(x => x.classList.remove('on'));
        if (allBtn) allBtn.classList.add('on');
        onChange('all');
      } else {
        if (allBtn) allBtn.classList.remove('on');
        onChange(active.join(','));
      }
    });
  });
}
bindMultiPortFilter('dashPortFilter', (val) => { dashPort = val; loadDashboard(); });
bindMultiPortFilter('bsPortFilter', (val) => { bsPort = val; loadBestShares(); loadHeatmap(); });

// Miner panel subtabs
document.querySelectorAll('#minerPanelTabs button').forEach(b => {
  b.addEventListener('click', () => {
    document.querySelectorAll('#minerPanelTabs button').forEach(x => x.classList.remove('on'));
    b.classList.add('on');
    ['miners', 'history', 'luck'].forEach(t => {
      document.getElementById('mtab-' + t).style.display = b.dataset.mtab === t ? 'block' : 'none';
    });
  });
});

// POOL-10: Populate calendar month dropdowns from Dec 2026 through the current UTC month
function initMonthSelectors(refDate) {
  const now = refDate instanceof Date ? refDate : new Date();
  const year = now.getUTCFullYear();
  const curMonth = now.getUTCMonth();
  const hmYear = document.getElementById('hmYearLbl');
  if (hmYear) hmYear.textContent = year;
  const yrRange = document.getElementById('bsYearRange');
  if (yrRange) yrRange.textContent = '01/01/' + year + ' – 31/12/' + year;
  const names = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
  const bsSel = document.getElementById('bsMonthSelect');
  if (bsSel) bsSel.innerHTML = '<option value="">Rolling 31 Days</option>';
  const expSel1 = document.getElementById('bsExportMonth');
  const expSel2 = document.getElementById('blkExportMonth');
  if (expSel1) expSel1.innerHTML = '';
  if (expSel2) expSel2.innerHTML = '';

  const months = [];
  let y = 2026, m = 11; // Dec 2026
  const endY = (year > 2026 || (year === 2026 && curMonth >= 11)) ? year : 2026;
  const endM = (year > 2026 || (year === 2026 && curMonth >= 11)) ? curMonth : 11;
  while (y < endY || (y === endY && m <= endM)) {
    months.push({ y, m, ym: y + '-' + String(m + 1).padStart(2, '0'), lbl: names[m] + ' ' + y });
    m++;
    if (m >= 12) { m = 0; y++; }
  }
  months.forEach((it, idx) => {
    const sel = (idx === months.length - 1) ? ' selected' : '';
    if (bsSel) bsSel.innerHTML += '<option value="' + it.ym + '">' + it.lbl + '</option>';
    if (expSel1) expSel1.innerHTML += '<option value="' + it.ym + '"' + sel + '>' + it.lbl + '</option>';
    if (expSel2) expSel2.innerHTML += '<option value="' + it.ym + '"' + sel + '>' + it.lbl + '</option>';
  });
  if (bsSel && !bsSel._hcukBound) {
    bsSel._hcukBound = true;
    bsSel.addEventListener('change', loadBestShares);
  }
}

// ==================== DASHBOARD ====================
let dashboardInFlight = false;
let dashboardReloadQueued = false;
let dashboardLoadedPort = null;
const DASHBOARD_TIMEOUT_MS = 15000;

// One dashboard request at a time. Changes during a request queue a single follow-up.
async function loadDashboard() {
  const background = arguments[0] === true;
  if (dashboardInFlight) {
    if (!background || dashboardLoadedPort !== dashPort) dashboardReloadQueued = true;
    return;
  }
  dashboardInFlight = true;
  try {
    do {
      dashboardReloadQueued = false;
      await loadDashboardOnce();
    } while (dashboardReloadQueued);
  } finally {
    dashboardInFlight = false;
  }
}

async function showDashboardLoadProblem() {
  if (lastDash) return; // keep the last rendered data
  let text = 'The pool dashboard is taking too long to load. Retrying…';
  try {
    const c = new AbortController();
    const t = setTimeout(() => c.abort(), 5000);
    let h;
    try {
      const r = await fetch('/api/health', { cache: 'no-store', signal: c.signal });
      if (r.ok) h = await r.json();
    } finally {
      clearTimeout(t);
    }
    if (h && h.bitcoin_online) {
      text = 'The pool server is running and ' + coinNodeName() + ' is online';
      if (h.block_height) text += ' (block #' + Number(h.block_height).toLocaleString() + ')';
      text += ', but dashboard data is delayed. Retrying…';
    }
  } catch (_) {}
  if (lastDash) return;
  const body = document.getElementById('netCardBody');
  if (body) body.textContent = text;
}

async function loadDashboardOnce() {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), DASHBOARD_TIMEOUT_MS);
  const requestedPort = dashPort;
  dashboardLoadedPort = requestedPort;
  try {
    let d;
    try {
      const r = await fetch('/api/dashboard?port=' + encodeURIComponent(requestedPort), { signal: controller.signal });
      if (!r.ok) throw new Error('dashboard HTTP ' + r.status);
      d = await r.json();
    } catch (e) {
      clearTimeout(timer);
      console.error('dashboard err', e);
      await showDashboardLoadProblem();
      return;
    }
    clearTimeout(timer);
    if (requestedPort !== dashPort) return;
    lastDash = d;
    renderTrustedClosedNotice();
    refreshDigiDollarCard(d.settings || {});
    if (d.coin_profile) applyCoinProfile(d.coin_profile, d.version);

    // Header
    const pill = document.getElementById('nodePill');
    const ptxt = document.getElementById('nodePillText');
    if (d.node.online) {
      pill.classList.remove('warn');
      const sync = d.node.sync || {};
      if (sync.syncing) {
        pill.classList.add('warn');
        ptxt.textContent = coinNodeName() + ' · Syncing ' + Number(sync.progress_pct || 0).toFixed(1) + '%';
      } else {
        pill.classList.remove('warn');
        ptxt.textContent = coinNodeName() + ' · #' + Number(d.node.height).toLocaleString();
      }
    } else {
      pill.classList.add('warn');
      ptxt.textContent = coinNodeName() + ' · Connecting';
    }
    applyCoinLabels(d);
    document.getElementById('uptimeVal').textContent = fmtUptime(d.uptime_seconds);
    document.getElementById('cosmosNetBadge').textContent = (d.network || 'mainnet').toUpperCase();

    // 6 KPIs
    const k = d.kpis;
    const hasStaleOrRej = k.share_health && ((k.share_health.stale || 0) + (k.share_health.rejected || 0) > 0);
    document.getElementById('kpiHashrate').innerHTML = fmtHashrate(k.pool_hashrate_hps);
    document.getElementById('kpiMinersOnline').textContent = '10m avg · ' + k.online_miners + ' miner' + (k.online_miners === 1 ? '' : 's') + ' online' +
      ((k.pool_hashrate_hps <= 0 && k.online_miners > 0 && hasStaleOrRej) ? ' · no accepted shares' : '');
    document.getElementById('kpiBestShare').textContent = fmtDiff(k.pool_best_share);
    document.getElementById('kpiBestPct').textContent = (k.best_pct_of_diff || 0).toFixed(4) + '% of diff';
    document.getElementById('kpiBestWorker').textContent = k.pool_best_worker ? ('by ' + k.pool_best_worker) : '';
    const el24 = document.getElementById('kpiBest24h');
    if (el24) {
      el24.textContent = fmtDiff(k.best_24h_share || 0);
      document.getElementById('kpiBest24hPct').textContent = (k.best_24h_pct_of_diff || 0).toFixed(4) + '% of diff';
      document.getElementById('kpiBest24hWorker').textContent = k.best_24h_worker ? ('by ' + k.best_24h_worker) : '';
      const card24 = document.getElementById('kpi24hCard');
      if (card24) card24.classList.toggle('kpi-dim', !k.best_24h_highlighted);
    }
    document.getElementById('kpiCoinbaseTag').innerHTML = k.locked_tag + ' · <span class="org">' + (k.custom_tag || '') + '</span>';
    document.getElementById('kpiCoinbaseWallet').textContent = k.primary_wallet
      ? ('✓ ' + k.primary_wallet + (k.extra_wallets > 0 ? ' (+' + k.extra_wallets + ' wallets)' : ''))
      : 'Dynamic per-worker payout';

    if (k.odds_per_day > 0) {
      const dStr = k.odds_per_day < 10 ? k.odds_per_day.toFixed(1) : Math.round(k.odds_per_day).toLocaleString();
      const yStr = k.odds_per_year < 10 ? k.odds_per_year.toFixed(1) : Math.round(k.odds_per_year).toLocaleString();
      // beta.23: when more than one block a year is expected, "1 in 0.0 /yr" is meaningless;
      // show the expected number of blocks per year instead (e.g. "~48 /yr").
      let dayPart = '1 in ' + dStr + ' <small>/d</small>';
      if (k.odds_per_day < 1) {
        const perDay = 1 / k.odds_per_day;
        dayPart = '~' + (perDay < 10 ? perDay.toFixed(1) : Math.round(perDay).toLocaleString()) + ' <small>/d</small>';
      }
      let yearPart = '1 in ' + yStr + ' <small>/yr</small>';
      if (k.odds_per_year > 0 && k.odds_per_year < 1) {
        const perYear = 1 / k.odds_per_year;
        yearPart = '~' + (perYear < 10 ? perYear.toFixed(1) : Math.round(perYear).toLocaleString()) + ' <small>/yr</small>';
      }
      document.getElementById('kpiOdds').innerHTML = dayPart + ' · ' + yearPart;
    } else {
      document.getElementById('kpiOdds').textContent = '—';
    }
    document.getElementById('kpiPower').innerHTML = Math.round(k.fleet_watts) + ' <small>W</small> · £' + (k.daily_cost_gbp || 0).toFixed(2) + '<small>/d</small>';
    const fp = k.fleet_power;
    let fpTag = 'At £' + (k.electricity_rate || 0.225).toFixed(3) + ' / kWh';
    if (fp && fp.device_count > 0) {
      const parts = [];
      if (fp.measured_count > 0) parts.push(fp.measured_count + ' live');
      if (fp.manual_count > 0) parts.push(fp.manual_count + ' manual');
      if (fp.estimated_count > 0) parts.push(fp.estimated_count + ' est');
      fpTag = fp.device_count + ' device' + (fp.device_count === 1 ? '' : 's') + ' (' + parts.join(', ') + ') · £' + (k.electricity_rate || 0.225).toFixed(3) + '/kWh';
    }
    document.getElementById('kpiTariff').textContent = fpTag;

    const sh = k.share_health;
    const staleNormalMax = (d.coin_profile && d.coin_profile.stale_normal_max_pct) || (coinTicker() === 'DGB' ? 3.0 : 0.1);
    const staleWarn = (d.coin_profile && d.coin_profile.stale_warn_pct) || (coinTicker() === 'DGB' ? 4.5 : 0.5);
    const stPct = sh.stale_pct || 0;
    const staleStatus = stPct <= staleNormalMax ? 'Normal' : (stPct <= staleWarn ? 'Watch' : 'High');
    document.getElementById('kpiShareHealth').innerHTML = (sh.accepted_pct || 100).toFixed(1) + '% <small>accepted (Session)</small>';
    document.getElementById('kpiShareMeta').textContent =
      stPct.toFixed(1) + '% stale (' + staleStatus + (coinTicker() === 'DGB' ? ' · 15s DGB' : '') + ') · ' + (sh.shares_per_min || 0).toFixed(1) + ' sh/m · ' + (sh.avg_latency_ms || 0).toFixed(1) + ' ms';

    const sessSh = k.session_shares || { accepted: sh.accepted, rejected: sh.rejected, stale: sh.stale };
    const lifeSh = k.lifetime_shares || sessSh;
    document.getElementById('luckCounts').textContent = sessSh.accepted + ' / ' + sessSh.rejected + ' / ' + sessSh.stale;
    const lifeEl = document.getElementById('luckLifetimeCounts');
    if (lifeEl) lifeEl.textContent = 'Lifetime: ' + (lifeSh.accepted || 0).toLocaleString() + ' / ' + (lifeSh.rejected || 0).toLocaleString() + ' / ' + (lifeSh.stale || 0).toLocaleString();
    document.getElementById('luckLatency').textContent = (sh.avg_latency_ms || 0).toFixed(2) + ' ms';

    // Update Near-Miss Hall of Fame, Nixie Odometer & Effort Dial, Roaming, Slow Builds, System Health
    // beta.22: declare settings BEFORE the tier-3 renderers use it (beta.21 hit a temporal-dead-zone ReferenceError here).
    const st = d.settings || {};
    renderNearMissHallOfFame(d.near_misses || []);
    updateNixieAndEffort(k.session_hashes || 0, k.pool_hashrate_hps || 0, k.effort_pct || 0, st);
    renderRoamingAndSlowBuilds(d.roaming_events || [], d.slow_template_builds || []);
    renderSystemHealth(d.system_health, st);

    // Update Cosmos canvas state
    if (st.hcukos_theme) applyHcukOSTheme(st.hcukos_theme);
    window.HCUK_CosmosState = {
      height: d.node.height,
      subsidy_sats: d.node.subsidy_sats,
      fees_sats: d.node.fees_sats,
      difficulty: d.node.difficulty,
      best_share: k.pool_best_share,
      best_worker: k.pool_best_worker || '',
      miners: d.miners || [],
      port_filter: dashPort,
      port_roles: d.port_roles || [],
      active_maturity: d.active_maturity || { active: false, count: 0 },
      lan_peers: d.lan_peers || [],
      pool_link_overrides: st.pool_link_overrides || [],
      privacy_locked: !!d.privacy_locked,
      near_misses_24h: d.near_misses_24h || [],
      visuals: {
        cosmos_object_style: st.cosmos_object_style || 'auto',
        cosmos_worker_labels: st.cosmos_worker_labels || 'always',
        cosmos_share_pulses: st.cosmos_share_pulses !== false,
        cosmos_orbit_speed: st.cosmos_orbit_speed || 'normal',
        cosmos_orbit_style: st.cosmos_orbit_style || localStorage.getItem('hcuk_cosmos_orbit_style') || 'multi3d',
        cosmos_block_style: st.cosmos_block_style || 'gold',
        cosmos_cube_motion: st.cosmos_cube_motion || 'rotating',
        cosmos_distant_group: st.cosmos_distant_group || 'pool',
        cosmos_burn_in_drift: st.cosmos_burn_in_drift !== false,
        cosmos_ambient_meteors: st.cosmos_ambient_meteors !== false,
        cosmos_meteor_freq: st.cosmos_meteor_freq || 'normal',
        cosmos_impact_style: st.cosmos_impact_style || 'tear',
        cosmos_miner_pb_duration: st.cosmos_miner_pb_duration || '1h',
        cosmos_pool_pb_duration: st.cosmos_pool_pb_duration || '4h',
        cosmos_focus_timeout: st.cosmos_focus_timeout || '30m',
        cosmos_focus_scope: st.cosmos_focus_scope || 'native',
        cosmos_focus_banner_style: st.cosmos_focus_banner_style === 'bar' ? 'bar' : 'pill'
      },
      coin_profile: d.coin_profile || latestCoinProfile,
      sibling: latestSiblingTelemetry,
      siblings: latestSiblingsList
    };
    if (d.coin_profile) {
      applyCoinProfile(d.coin_profile, d.version);
      updatePortFilterLabels(d.port_specs);
    }
    renderBackupMinersNote(d);
    renderFocusBanners();
    syncCosmosDismissButton();
    renderNetworkStatsCard(d.network_stats);
    renderSwitchTelemetry(d.switch_telemetry, d.reject_reasons);
    updateLanScanStatusLine(d.lan_scan_status);
    const fsPorts = document.getElementById('fsPortsBanner');
    if (fsPorts) {
      const pColors = { Spark: '#38BDF8', Orbit: (latestCoinProfile && latestCoinProfile.accent_hex) || '#F7931A', Supernova: '#A855F7', SV2: '#22C55E', Family: '#F472B6' };
      const counts = {};
      (d.miners || []).forEach(m => { counts[m.port_name] = (counts[m.port_name] || 0) + 1; });
      fsPorts.innerHTML = (d.port_specs || []).map(ps => {
        const on = d.ports && d.ports[ps.name];
        const cnt = counts[ps.name] || 0;
        const col = on ? (pColors[ps.name] || ((latestCoinProfile && latestCoinProfile.accent_hex) || '#F7931A')) : '#64748B';
        const role = ((d.port_roles || []).find(x => x.name === ps.name) || {}).role;
        return '<span class="fs-port-pill' + (on ? '' : ' off') + '">' +
          '<i class="fs-port-dot" style="background:' + col + '"></i>' +
          (role === 'family' ? '👪 ' : '') +
          portLabel(ps.name) + ' :' + ps.port + (on ? (cnt > 0 ? ' (' + cnt + ')' : ' ON') : ' CLOSED') +
          '</span>';
      }).join('<span class="dim">·</span>');
    }
    document.getElementById('fsHud').textContent =
      document.getElementById('kpiHashrate').textContent + ' · Block ' + Number(d.node.height).toLocaleString() + ' · Best ' + fmtDiff(k.pool_best_share);

    // Active Miners table
    const mb = document.getElementById('activeMinersBody');
    if (!d.miners || d.miners.length === 0) {
      mb.innerHTML = '<tr><td colspan="6" class="muted" style="text-align:center;padding:22px">No miners connected on this filter yet</td></tr>';
    } else {
      const nowSec = Math.floor(Date.now() / 1000);
      mb.innerHTML = d.miners.map(m => {
        const up = fmtUptime(nowSec - m.connected_at);
        return '<tr>' +
          '<td><b>' + m.worker + '</b> <span class="mono dim" style="font-size:11px">' + m.short_address + '</span><br><span class="dim" style="font-size:10.5px">' + (m.user_agent || m.address_type) + '</span></td>' +
          '<td>' + portBadge(m.port_name) + '</td>' +
          '<td class="mono">' + fmtHashrate(m.hashrate_hps) + ((m.hashrate_hps <= 0 && ((m.stale || 0) + (m.rejected || 0) > 0)) ? ' <span class="badge b-off" style="font-size:9.5px" title="Submitting shares, none accepted in last 10m">no accepted</span>' : '') + '</td>' +
          '<td class="mono" style="font-size:11.5px"><span class="ticker-accent">' + m.accepted + '</span>/<span style="color:var(--red)">' + m.rejected + '</span>/<span class="org">' + m.stale + '</span> · ' + (m.avg_latency_ms || 0).toFixed(1) + 'ms</td>' +
          '<td class="mono muted" style="font-size:11.5px" title="Time from new-block broadcast to first share on new job">' + (m.avg_switch_lag_ms > 0 ? Math.round(m.avg_switch_lag_ms) + 'ms' : '—') + '</td>' +
          '<td class="mono muted">' + up + '</td>' +
          '</tr>';
      }).join('');
    }

    // Connection history
    const hb = document.getElementById('connHistoryBody');
    const historyCount = document.getElementById('connectionHistoryCount');
    if (historyCount) historyCount.textContent = d.connection_events && d.connection_events.length ? '(' + d.connection_events.length + ')' : '';
    if (d.connection_events && d.connection_events.length > 0) {
      hb.innerHTML = d.connection_events.map(ev => {
        const t = new Date(ev.timestamp * 1000).toISOString().slice(11, 19);
        const reason = ev.reason || (ev.event === 'connected' ? 'authorized' : 'not recorded');
        return '<tr><td class="mono dim">' + t + '</td><td>' + escHtml(ev.worker) + '</td><td>' + portBadge(ev.port_name) + '</td><td>' + escHtml(ev.event) + '<div class="dim" style="font-size:11px">' + escHtml(reason) + '</div></td><td class="mono dim">' + escHtml(ev.remote_ip) + '</td></tr>';
      }).join('');
    }

    // Endpoints mini bar
    const host = window.location.hostname || 'umbrel.local';
    const epWrap = document.getElementById('dashEndpoints');
    epWrap.innerHTML = (d.port_specs || []).map(p => {
      const on = d.ports && d.ports[p.name];
      const proto = p.protocol === 'SV2' ? 'stratum2+tcp://' : 'stratum+tcp://';
      const url = proto + host + ':' + p.port;
      return '<div class="ep-box" data-copy="' + url + '" onclick="copyText(this.dataset.copy, this)" style="opacity:' + (on ? '1' : '0.45') + '">' +
        '<div class="mono" style="font-size:12px"><b>:' + p.port + '</b> ' + portLabel(p.name) + '</div>' +
        '<div class="dim" style="font-size:10.5px;margin-top:2px">' + (on ? '● ON · copy' : '○ CLOSED') + '</div></div>';
    }).join('');
  } catch (e) {
    console.error('dashboard err', e);
  }
}

// ==================== BEST SHARES ====================
function wins0HasShare(wins) {
  return (wins || []).some(w => (w.days === 0) && w.best_diff > 0);
}

async function loadBestShares() {
  const month = document.getElementById('bsMonthSelect').value;
  const r = await fetch('/api/best-shares?port=' + encodeURIComponent(bsPort) + (month ? '&month=' + month : ''));
  const d = await r.json();

  // 15 Milestone Windows
  const r1 = document.getElementById('msRow1');
  const r2 = document.getElementById('msRow2');
  const historyDays = (typeof d.history_days === 'number') ? d.history_days : 0;
  const hasAnyShare = (d.first_share_ts > 0) || wins0HasShare(d.windows);
  // Locked stepped rule (beta.7): ALL-TIME always; 24H from Day 1 once any share exists;
  // each longer window stays dimmed until history exceeds the PREVIOUS window boundary.
  const steppedActive = (w, isAllTime) => {
    if (typeof w.highlight === 'boolean') return w.highlight;
    if (isAllTime || w.days === 0) return true;
    if (w.days === 1) return hasAnyShare || w.best_diff > 0;
    const order = [1, 7, 30, 60, 90, 120, 150, 180, 210, 240, 270, 300, 330, 365];
    const i = order.indexOf(w.days);
    const prev = i > 0 ? order[i - 1] : 1;
    return historyDays > prev;
  };
  const renderCard = (w, isAllTime) => {
    const active = steppedActive(w, isAllTime);
    const isLive24h = (w.days === 1 && active);
    const isPopulated = (!isAllTime && !isLive24h && active);
    const cls = 'ms-card' + (active ? '' : ' filling stepped-dim') + (isPopulated ? ' populated' : '') + (isLive24h ? ' live24h' : '') + (isAllTime ? ' alltime' : '');
    const fillTag = w.filling
      ? '<span class="ms-fill">filling &lt; ' + w.days + 'd</span>'
      : (isLive24h ? '<span class="ms-live">LIVE</span>' : '');
    const by = w.worker ? ('by <b>' + w.worker + '</b> ' + (w.port_name ? portBadge(w.port_name) : '')) : '<span class="dim">no shares yet</span>';
    return '<div class="' + cls + '">' + fillTag +
      '<div class="ct">' + w.label + '</div>' +
      '<div class="v">' + fmtDiff(w.best_diff) + '</div>' +
      '<div class="b-diff" style="display:inline-block;margin-bottom:5px">' + (w.pct_of_diff || 0).toFixed(4) + '% of diff</div>' +
      '<div style="font-size:11px" class="muted">' + by + '</div></div>';
  };
  const wins = d.windows || [];
  r1.innerHTML = wins.slice(0, 8).map(w => renderCard(w, false)).join('');
  r2.innerHTML = wins.slice(8, 15).map((w, i) => renderCard(w, i === 6)).join('');

  // Bar Chart (log scale, always rendering EVERY calendar day slot in the window)
  document.getElementById('bsChartTitle').textContent = month
    ? ('Daily Best Shares · ' + month + ' (UTC) · Log Scale')
    : '31-Day Daily Best Shares (UTC) · Log Scale';
  const pts = d.daily || [];
  const byDay = {};
  let peakVal = 0;
  pts.forEach(p => {
    byDay[p.day_utc] = p;
    if (p.best_diff > peakVal) peakVal = p.best_diff;
  });

  // Build complete list of calendar days between start_day and end_day (always 31 days for rolling window)
  const daySlots = [];
  const parseUTC = (s) => {
    const parts = String(s || '').split('-').map(Number);
    return parts.length === 3 ? new Date(Date.UTC(parts[0], parts[1] - 1, parts[2])) : null;
  };
  let cur = parseUTC(d.start_day);
  let end = parseUTC(d.end_day);
  if (!cur || !end) {
    end = new Date();
    end = new Date(Date.UTC(end.getUTCFullYear(), end.getUTCMonth(), end.getUTCDate()));
    cur = new Date(end.getTime() - 30 * 86400000);
  }
  while (cur <= end && daySlots.length < 32) {
    daySlots.push(cur.toISOString().slice(0, 10));
    cur = new Date(cur.getTime() + 86400000);
  }

  // Compute clean log10 scale bounds (e.g. 1 .. 10^ceil(log10(peak)))
  const minExp = 0; // 10^0 = 1
  const maxExp = Math.max(3, Math.ceil(Math.log10(Math.max(peakVal, 1000))));
  const yTicks = [];
  const steps = 4;
  for (let i = steps; i >= 0; i--) {
    const exp = minExp + (maxExp - minExp) * (i / steps);
    yTicks.push(fmtDiff(Math.pow(10, exp)));
  }
  const yAxisEl = document.getElementById('bsBarYAxis');
  if (yAxisEl) {
    yAxisEl.innerHTML = yTicks.map(t => '<span>' + t + '</span>').join('');
  }

  const chart = document.getElementById('bsBarChart');
  chart.innerHTML = daySlots.map((day, idx) => {
    const p = byDay[day];
    const showLbl = (daySlots.length <= 16) || (idx % 2 === 0) || (idx === daySlots.length - 1);
    const lbl = showLbl ? day.slice(8) : '';
    if (!p || !p.best_diff || p.best_diff <= 0) {
      return '<div class="bar-col" title="' + day + ' (UTC): No share recorded">' +
        '<div class="bar-fill empty"></div>' +
        '<div class="bar-lbl">' + lbl + '</div></div>';
    }
    const logVal = Math.log10(Math.max(p.best_diff, 1));
    const pct = Math.max(6, Math.min(100, Math.round(((logVal - minExp) / (maxExp - minExp)) * 100)));
    const isPeak = p.best_diff === peakVal && peakVal > 0;
    const band = diffBandIndex(p.best_diff);
    const tip = day + ' (UTC)\nBest Share: ' + fmtDiff(p.best_diff) + '\nWorker: ' + (p.worker || '—') + (p.port_name ? '\nPort: ' + portLabel(p.port_name) : '');
    return '<div class="bar-col" title="' + tip + '">' +
      '<div class="bar-fill band-' + band + (isPeak ? ' peak' : '') + '" style="height:' + pct + '%"></div>' +
      '<div class="bar-lbl">' + lbl + '</div></div>';
  }).join('');

  // Top 100 All-Time Individual Shares Leaderboard (hcukOS style)
  cachedTopShares = d.top_shares || [];
  topSharesLimit = 10;
  renderTopSharesTable();

  // Archive
  const arch = document.getElementById('bsArchiveList');
  arch.innerHTML = (d.archive || []).map(a =>
    '<div class="port-row"><span class="mono"><b>' + a.month + '</b> · ' + a.share_count + ' shares · Best ' + fmtDiff(a.best_diff) + '</span>' +
    '<a class="btn sm" href="/api/export/best-shares.csv?scope=month&month=' + a.month + '">↓ CSV</a></div>'
  ).join('');
}

function fmtGMT(ts) {
  if (!ts) return '—';
  const d = new Date(ts * 1000);
  return d.toISOString().replace('T', ' ').slice(0, 19) + ' GMT';
}

function fmtShortUptime(sec) {
  sec = Math.max(0, Math.floor(sec || 0));
  if (sec <= 0) return '—';
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const sc = sec % 60;
  if (d > 0) return d + 'd ' + h + 'h ' + m + 'm';
  if (h > 0) return h + 'h ' + m + 'm';
  if (m > 0) return m + 'm ' + sc + 's';
  return sc + 's';
}

function renderTopSharesTable() {
  const lb = document.getElementById('bsLeaderboardBody');
  const cntBadge = document.getElementById('bsTopCount');
  const moreWrap = document.getElementById('bsShowMoreWrap');
  const moreBtn = document.getElementById('btnBsShowMore');
  const rows = cachedTopShares || [];
  if (cntBadge) cntBadge.textContent = rows.length + ' STORED';
  if (rows.length === 0) {
    lb.innerHTML = '<tr><td colspan="7" class="muted" style="text-align:center;padding:18px">No shares recorded yet</td></tr>';
    if (moreWrap) moreWrap.style.display = 'none';
    return;
  }
  const visible = rows.slice(0, topSharesLimit);
  lb.innerHTML = visible.map(e =>
    '<tr>' +
      '<td class="mono dim">#' + e.rank + '</td>' +
      '<td class="mono org"><b>' + fmtDiff(e.share_diff) + '</b></td>' +
      '<td class="mono">' + (e.pct_of_diff || 0).toFixed(4) + '%</td>' +
      '<td class="mono dim">' + fmtGMT(e.ts) + '</td>' +
      '<td><b>' + (e.worker || '—') + '</b></td>' +
      '<td>' + portBadge(e.port || '') + '</td>' +
      '<td class="mono dim">' + fmtShortUptime(e.uptime_sec) + '</td>' +
    '</tr>'
  ).join('');
  if (moreWrap && moreBtn) {
    if (rows.length > 10) {
      moreWrap.style.display = 'block';
      const remaining = Math.max(0, rows.length - topSharesLimit);
      moreBtn.textContent = remaining > 0
        ? ('SHOW MORE (+10 · ' + remaining + ' LEFT)')
        : 'SHOW LESS';
    } else {
      moreWrap.style.display = 'none';
    }
  }
}

function toggleTopSharesMore() {
  const total = (cachedTopShares || []).length;
  if (topSharesLimit < total) {
    topSharesLimit = Math.min(total, topSharesLimit + 10);
  } else {
    topSharesLimit = 10;
  }
  renderTopSharesTable();
}

// beta.23 year heatmap scales.
// Option B (default): buckets by the frozen %-of-network-difficulty of the day's best share.
// Option A: the user's fixed absolute difficulty ranges.
function heatmapScaleMode() {
  const st = (typeof cachedSettings !== 'undefined' && cachedSettings) || (lastDash && lastDash.settings) || {};
  return st.heatmap_scale === 'absolute' ? 'absolute' : 'percent';
}

function heatmapPctClass(pct) {
  const p = Number(pct) || 0;
  if (p <= 0) return 'hmp-0';
  if (p < 0.001) return 'hmp-1';
  if (p < 0.01) return 'hmp-2';
  if (p < 0.1) return 'hmp-3';
  if (p < 1) return 'hmp-4';
  if (p < 10) return 'hmp-5';
  if (p < 50) return 'hmp-6';
  return 'hmp-7';
}

function heatmapAbsClass(diff) {
  const d = Number(diff) || 0;
  if (d <= 0) return 'hma-0';
  if (d < 500e6) return 'hma-1';
  if (d < 1e9) return 'hma-2';
  if (d < 500e9) return 'hma-3';
  if (d < 1e12) return 'hma-4';
  if (d < 1.5e12) return 'hma-5';
  return 'hma-6';
}

const HEATMAP_LEGEND_PERCENT = [
  ['', '0'], ['hmp-1', '&lt;0.001%'], ['hmp-2', '0.001–0.01%'], ['hmp-3', '0.01–0.1%'], ['hmp-4', '0.1–1%'],
  ['hmp-5', '1–10%'], ['hmp-6', '10–50%'], ['hmp-7', '50–99%'], ['hm-pb', 'Beat pool best'], ['hm-block', 'Block found']
];
const HEATMAP_LEGEND_ABSOLUTE = [
  ['', '0'], ['hma-1', '0–500M'], ['hma-2', '500M–1G'], ['hma-3', '1G–500G'], ['hma-4', '500G–1T'],
  ['hma-5', '1T–1.5T'], ['hma-6', '1.5T+'], ['hm-pb', 'Beat pool best'], ['hm-block', 'Block found']
];

function renderHeatmapLegend(mode) {
  const el = document.getElementById('yearHeatmapLegend');
  if (!el) return;
  const items = mode === 'absolute' ? HEATMAP_LEGEND_ABSOLUTE : HEATMAP_LEGEND_PERCENT;
  el.innerHTML = items.map(([cls, lbl]) =>
    '<span><i class="hm-cell ' + cls + '" style="width:11px;height:11px;display:inline-block"></i> ' + lbl + '</span>'
  ).join('') + '<span class="dim" style="margin-left:4px">· ' + (mode === 'absolute' ? 'Option A: fixed difficulty ranges' : 'Option B: % of network difficulty') + '</span>';
}

async function loadHeatmap() {
  const year = new Date().getUTCFullYear();
  const lbl = document.getElementById('hmYearLbl');
  if (lbl) lbl.textContent = String(year);
  const mode = heatmapScaleMode();
  renderHeatmapLegend(mode);
  const r = await fetch('/api/heatmap?year=' + year + '&port=' + encodeURIComponent(bsPort));
  const d = await r.json();
  const byDay = {};
  (d.points || []).forEach(p => { byDay[p.day_utc] = p; });

  const isLeap = (year % 4 === 0 && year % 100 !== 0) || (year % 400 === 0);
  const totalDays = isLeap ? 366 : 365;
  const jan1 = new Date(Date.UTC(year, 0, 1));
  const startDow = (jan1.getUTCDay() + 6) % 7;

  const grid = document.getElementById('yearHeatmap');
  const cells = [];
  for (let pad = 0; pad < startDow; pad++) {
    cells.push('<div class="hm-cell hm-pad"></div>');
  }

  let activeDays = 0;
  let pbDays = 0;
  let blockDays = 0;
  let bestYearDiff = 0;
  let bestYearPct = 0;
  const monthNames = ['Jan','Feb','Mar','Apr','May','Jun','Jul','Aug','Sep','Oct','Nov','Dec'];
  const monthStartCol = {};

  for (let i = 0; i < totalDays; i++) {
    const dt = new Date(jan1.getTime() + i * 86400000);
    const key = dt.toISOString().slice(0, 10);
    const colIdx = Math.floor((startDow + i) / 7);
    const mIdx = dt.getUTCMonth();
    if (monthStartCol[mIdx] === undefined && dt.getUTCDate() <= 7) {
      monthStartCol[mIdx] = colIdx;
    }

    const p = byDay[key];
    let cls = 'hm-cell';
    let tip = key + ' (UTC): Offline / 0 shares';
    if (p && p.best_diff > 0) {
      activeDays++;
      if (p.best_diff > bestYearDiff) bestYearDiff = p.best_diff;
      if ((p.pct_of_diff || 0) > bestYearPct) bestYearPct = p.pct_of_diff;
      cls += ' ' + (mode === 'absolute' ? heatmapAbsClass(p.best_diff) : heatmapPctClass(p.pct_of_diff));
      const marks = [];
      if (p.block_found) { cls += ' hm-block'; blockDays++; marks.push('BLOCK FOUND'); }
      else if (p.pool_best) { cls += ' hm-pb'; pbDays++; marks.push('Beat pool best'); }
      tip = key + ' (UTC) · Best ' + fmtDiff(p.best_diff) + ' (' + Number(p.pct_of_diff || 0).toFixed(4) + '% of network diff at find time) by ' + (p.worker || '—') + ' (' + (p.share_count || 0) + ' shares)' + (marks.length ? ' · ' + marks.join(' · ') : '');
    } else if (p && p.block_found) {
      cls += ' hm-block'; blockDays++;
      tip = key + ' (UTC) · BLOCK FOUND';
    }
    cells.push('<div class="' + cls + '" title="' + escHtml(tip) + '"></div>');
  }
  grid.innerHTML = cells.join('');

  const monthsEl = document.getElementById('yearHeatmapMonths');
  if (monthsEl) {
    const totalCols = Math.ceil((startDow + totalDays) / 7);
    const colLabels = new Array(totalCols).fill('');
    for (let m = 0; m < 12; m++) {
      const c = monthStartCol[m];
      if (c !== undefined && c < totalCols) colLabels[c] = monthNames[m];
    }
    monthsEl.innerHTML = '<span></span>' + colLabels.map(lbl => '<span>' + lbl + '</span>').join('');
  }

  const footEl = document.getElementById('yearHeatmapFooter');
  if (footEl) {
    footEl.innerHTML =
      '<span>Active days in ' + year + ': <b class="mono">' + activeDays + ' / ' + totalDays + '</b></span>' +
      '<span>Pool-best days: <b class="mono" style="color:#2DD4BF">' + pbDays + '</b> · Block days: <b class="mono" style="color:#EF3B4D">' + blockDays + '</b>' +
      (bestYearDiff > 0 ? ' · Year Peak: <b class="mono org">' + fmtDiff(bestYearDiff) + '</b> (' + bestYearPct.toFixed(4) + '%)' : '') + '</span>';
  }
}

function exportBestCSV(scope, quarter) {
  const year = new Date().getUTCFullYear();
  let url = '/api/export/best-shares.csv?scope=' + scope + '&year=' + year;
  if (scope === 'month') url += '&month=' + document.getElementById('bsExportMonth').value;
  if (scope === 'quarter') url += '&quarter=' + quarter;
  window.location.href = url;
}

// ==================== BLOCKS & EARNINGS ====================
async function loadBlocks() {
  const headers = unlockedPassword ? { 'X-Privacy-Password': unlockedPassword } : {};
  const r = await fetch('/api/blocks', { headers });
  const d = await r.json();
  if (d.locked) {
    document.getElementById('blocksLockGate').style.display = 'block';
    document.getElementById('blocksContent').style.display = 'none';
    return;
  }
  document.getElementById('blocksLockGate').style.display = 'none';
  document.getElementById('blocksContent').style.display = 'block';
  document.getElementById('blocksLockBadge').textContent = d.privacy_enabled ? '🔒 Privacy Lock: ON (Unlocked)' : '🔓 Optional Lock: OFF (Enable in Settings)';
  const lockBtn = document.getElementById('btnLockBlocksNow');
  if (lockBtn) lockBtn.style.display = d.privacy_enabled ? 'inline-flex' : 'none';
  document.getElementById('blkCount').innerHTML = (d.count || 0) + ' <small>blocks</small>';
  document.getElementById('blkTotalBTC').innerHTML = (d.total_btc || 0).toFixed(6) + ' <small>' + coinTicker() + '</small>';
  document.getElementById('blkTotalGBP').innerHTML = '£' + Number(d.total_gbp || 0).toLocaleString('en-GB', { minimumFractionDigits: 2, maximumFractionDigits: 2 }) + ' <small>GBP</small>';

  const tb = document.getElementById('blocksTableBody');
  const rows = d.blocks || [];
  if (rows.length === 0) {
    document.getElementById('blkLastFound').textContent = 'No blocks found yet';
    tb.innerHTML = '<tr><td colspan="8" class="muted" style="text-align:center;padding:24px">No blocks found yet — keep hashing!</td></tr>';
    return;
  }
  const latest = new Date(rows[0].found_at * 1000).toISOString().replace('T', ' ').slice(0, 16) + ' GMT';
  document.getElementById('blkLastFound').textContent = 'Last found ' + latest;
  const mempoolBase = (d.mempool_url || (isNonBTC() ? (latestCoinProfile.explorer_url || '') : 'https://mempool.space')).replace(/\/$/, '');

  tb.innerHTML = rows.map(b => {
    const dt = new Date(b.found_at * 1000).toISOString().replace('T', ' ').slice(0, 16) + ' GMT';
    const sub = (b.subsidy_sats / 1e8).toFixed(8);
    const fee = (b.fees_sats / 1e8).toFixed(6);
    const matCls = b.mature ? 'pbar mature' : 'pbar';
    const matTxt = b.mature ? '<span class="grn">100/100 Mature</span>' : '<span class="org">' + b.confirmations + '/100 Confirming</span>';
    return '<tr>' +
      '<td><span class="badge b-orbit">' + escHtml(isBCH() ? coinTicker() : b.coin) + '</span>' + (b.is_test ? ' <span class="badge b-test">TEST</span>' : '') + '</td>' +
      '<td class="mono">' + dt + '</td>' +
      '<td class="mono muted" title="' + b.payout_wallet + '">' + b.short_wallet + '</td>' +
      '<td>' + ((b.is_test || !b.block_hash || !(Number(b.height) > 0))
        ? '<span class="badge b-off mono" title="' + (b.is_test ? 'Simulated test block — no on-chain mempool entry' : 'No block height available') + '">' + (Number(b.height) > 0 ? Number(b.height).toLocaleString() : '—') + '</span>'
        : '<a class="badge b-orbit mono" style="text-decoration:none" target="_blank" href="' + blockExplorerHref(mempoolBase, b) + '">' + Number(b.height).toLocaleString() + '</a>') + '</td>' +
      '<td class="mono">' + sub + ' + ' + fee + ' ' + coinTicker() + '</td>' +
      '<td class="mono fiat-accent">£' + Number(b.fiat_value_gbp).toLocaleString('en-GB', { minimumFractionDigits: 2, maximumFractionDigits: 2 }) + '</td>' +
      '<td><span class="' + matCls + '"><i style="width:' + b.confirmations + '%"></i></span>' + matTxt + '</td>' +
      '<td><b>' + b.finder_worker + '</b> ' + portBadge(b.port_name) + ' <span class="badge b-off">' + b.pool_mode + '</span></td>' +
      '</tr>';
  }).join('');
}

function lockBlocksNow() {
  unlockedPassword = '';
  try { sessionStorage.removeItem('hcuk_privacy_pw'); } catch (_) {}
  const inp = document.getElementById('unlockBlocksPw');
  if (inp) inp.value = '';
  toast('Blocks & Earnings locked');
  loadBlocks();
}

async function unlockBlocks() {
  const pw = document.getElementById('unlockBlocksPw').value;
  const r = await fetch('/api/privacy', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ action: 'verify', password: pw })
  });
  const d = await r.json();
  if (d.ok) {
    unlockedPassword = pw;
    loadBlocks();
  } else {
    toast('Incorrect privacy lock password');
  }
}

function exportBlocksCSV(scope, quarter) {
  const year = new Date().getUTCFullYear();
  let url = '/api/export/blocks.csv?scope=' + scope + '&year=' + year;
  if (scope === 'month') url += '&month=' + document.getElementById('blkExportMonth').value;
  if (scope === 'quarter') url += '&quarter=' + quarter;
  window.location.href = url;
}

// ==================== CONNECT GUIDE ====================
let connectMode = 'solo';
document.querySelectorAll('#connectModeToggle button').forEach(b => {
  b.addEventListener('click', () => {
    document.querySelectorAll('#connectModeToggle button').forEach(x => x.classList.remove('on'));
    b.classList.add('on');
    connectMode = b.dataset.cmode;
    renderConnectGuide();
  });
});
function currentPortRoles() {
  const roles = Object.assign({}, defaultPortRoles);
  ((lastDash && lastDash.port_roles) || []).forEach(r => { if (r.role) roles[r.name] = r.role; });
  return roles;
}
function renderConnectGuide() {
  const host = window.location.hostname || 'umbrel.local';
  const ports = (lastDash && lastDash.ports) || {};
  const roles = currentPortRoles();
  const famPorts = ['Spark', 'Orbit', 'Supernova', 'SV2', 'Family'].filter(n => roles[n] === 'family');
  const soloPorts = ['Spark', 'Orbit', 'Supernova', 'SV2', 'Family'].filter(n => roles[n] !== 'family');
  const portNums = { Spark: coinPort('Spark') || 4331, Orbit: coinPort('Orbit') || 4333, Supernova: coinPort('Supernova') || 4335, SV2: coinPort('SV2') || 4336, Family: coinPort('Family') || 4337 };
  const recName = connectMode === 'family'
    ? (famPorts.includes('Family') ? 'Family' : (famPorts[0] || 'Family'))
    : (soloPorts.includes('Orbit') ? 'Orbit' : (soloPorts[0] || 'Orbit'));
  const recPort = portNums[recName];
  const recURL = (recName === 'SV2' ? 'stratum2+tcp://' : 'stratum+tcp://') + host + ':' + recPort;
  const ex = document.getElementById('connectModeExplain');
  if (ex) {
    const sv2Key = (lastDash && lastDash.sv2_authority_pubkey) ? ('<div style="margin-top:8px;max-width:520px"><div class="dim" style="font-size:10.5px;margin-bottom:3px"><b>All ports auto-detect SV1 &amp; SV2</b> · Noise NX Authority Public Key (for SV2 on any port):</div><div style="display:flex;gap:6px"><input type="text" readonly value="' + escHtml(lastDash.sv2_authority_pubkey) + '" class="mono" style="width:100%;font-size:10.5px;padding:5px 8px" /><button class="btn sm" data-copy="' + escHtml(lastDash.sv2_authority_pubkey) + '" onclick="copyText(this.dataset.copy, this)">Copy</button></div></div>') : '';
    const copyRow = '<div style="display:flex;gap:6px;max-width:520px;margin-top:6px"><input type="text" readonly value="' + recURL + '" class="mono" style="width:100%;font-size:11.5px;padding:6px 8px" />' +
      '<button class="btn sm" data-copy="' + recURL + '" onclick="copyText(this.dataset.copy, this)">Copy</button></div>';
    if (connectMode === 'solo') {
      ex.innerHTML = '<b class="org">Solo:</b> if your miner finds a block on a <b>Solo</b> port, <b>100% of the block reward + fees</b> is paid directly to the ' + coinName() + ' address you use as the Stratum username. ' +
        'Recommended Solo port: <b>' + portLabel(recName) + ' :' + recPort + '</b>. Currently Solo: ' + (soloPorts.map(n => portLabel(n) + ' :' + portNums[n]).join(', ') || 'none') + '.' + copyRow + sv2Key;
    } else {
      const mode = ((lastDash && lastDash.settings) || {}).family_mode || '';
      ex.innerHTML = '<b class="pink">Trusted Pool Payout:</b> if any miner on a <b>Trusted Pool</b> port finds a block, the reward is split <b>inside the coinbase transaction</b> between the trusted members, using the Trusted Pool mode chosen in Settings ' +
        '(<b>PROP</b>: by shares since the last Trusted Pool block · <b>PPLNS</b>: by the last N shares · <b>Trusted Pool BONUS</b>: pool fee first, then the finder bonus % of what is left, then the rest split by PPLNS shares across all miners in the window, so the finder gets the bonus plus their own PPLNS share · <b>Solo</b>: finder takes all). ' +
        'Each member mines with <b>their own</b> ' + coinName() + ' address as the username, so everyone is paid to their own wallet. ' +
        'Recommended Trusted Pool port: <b>' + portLabel(recName) + ' :' + recPort + '</b>' + (famPorts.length ? '' : ' <span style="color:var(--red)">(no port is currently set to Trusted Pool — set one in Settings)</span>') +
        '. Currently Trusted Pool: ' + (famPorts.map(n => portLabel(n) + ' :' + portNums[n]).join(', ') || 'none') +
        (mode ? '' : '. <span style="color:var(--red)">Port :' + coinPort('Family') + ' stays closed until a Trusted Pool mode is selected in Settings.</span>') +
        ' Check the exact split any time on the <a href="#" onclick="switchPage(\'coinbase\');return false" class="org">Coinbase</a> tab.' + copyRow + sv2Key;
    }
  }
  const cards = [
    { name: 'Spark', port: coinPort('Spark') || 4331, proto: 'SV1+SV2', cls: 'spark', best: (window.HCUK_BOOT_COIN && window.HCUK_BOOT_COIN.coin === 'scrypt') ? 'LuckyMiner LG07 Pro & compact Scrypt miners (~100–500 MH/s)' : 'ESP32, NerdMiners, CYDs (SV1 & SV2 auto-detect)', diff: (window.HCUK_BOOT_COIN && window.HCUK_BOOT_COIN.coin === 'scrypt') ? 'Scrypt VarDiff (100 MH/s–500 MH/s)' : 'Low VarDiff (KH/s–MH/s)' },
    { name: 'Orbit', port: coinPort('Orbit') || 4333, proto: 'SV1+SV2', cls: 'orbit', best: (window.HCUK_BOOT_COIN && window.HCUK_BOOT_COIN.coin === 'scrypt') ? 'Goldshell Mini Doge 3, Fluminer L2 (~0.5–1.5 GH/s)' : 'Bitaxe, NerdQX, Nano 3S, BitForge (SV1 & SV2 auto-detect)', diff: (window.HCUK_BOOT_COIN && window.HCUK_BOOT_COIN.coin === 'scrypt') ? 'Scrypt VarDiff (MH/s–GH/s home ASICs)' : 'Auto-VarDiff (TH/s home ASICs)' },
    { name: 'Supernova', port: coinPort('Supernova') || 4335, proto: 'SV1+SV2', cls: 'nova', best: 'High-hashrate rentals / PH/s rigs (SV1 & SV2 auto-detect)', diff: 'High VarDiff (default OFF)' },
    { name: 'SV2', port: coinPort('SV2') || 4336, proto: 'SV2', cls: 'sv2', best: 'Dedicated Stratum V2 Solo alias (backwards-compatible)', diff: 'Auto-VarDiff (KH/s → PH/s)' },
    { name: 'Family', port: coinPort('Family') || 4337, proto: 'SV1+SV2', cls: 'family', best: 'Trusted Pool Payout (SV1 & SV2 auto-detect)', diff: 'Solo / PROP / PPLNS / Bonus (closed until mode set)' }
  ];
  document.getElementById('connectCards').innerHTML = cards.map(c => {
    const on = ports[c.name];
    const url = (c.proto === 'SV2' ? 'stratum2+tcp://' : 'stratum+tcp://') + host + ':' + c.port;
    const role = roles[c.name] || (c.name === 'Family' ? 'family' : 'solo');
    return '<div class="c-card ' + c.cls + (c.name === recName ? ' rec' : '') + '">' +
      '<div style="display:flex;justify-content:space-between;align-items:center">' +
        '<span class="orb" style="font-size:16px">' + portLabel(c.name) + '</span>' +
        roleBadge(role) + (c.name === recName ? '<span class="badge b-orbit rec-badge">★ Recommended</span>' : '') +
        '<span class="badge ' + (on ? 'b-on' : 'b-off') + '">' + (on ? '● ON' : '○ CLOSED') + '</span>' +
      '</div>' +
      '<div class="orb" style="font-size:24px;margin:8px 0">:' + c.port + '</div>' +
      '<div class="muted" style="font-size:12px;margin-bottom:4px"><b>Best for:</b> ' + c.best + '</div>' +
      '<div class="dim" style="font-size:11.5px;margin-bottom:10px">' + c.diff + '</div>' +
      '<div style="display:flex;gap:6px">' +
        '<input type="text" readonly value="' + url + '" class="mono" style="width:100%;font-size:11px;padding:6px 8px" />' +
        '<button class="btn sm" data-copy="' + url + '" onclick="copyText(this.dataset.copy, this)">Copy</button>' +
      '</div>' +
      (c.name === 'SV2' && lastDash && lastDash.sv2_authority_pubkey
        ? '<div style="margin-top:8px"><div class="dim" style="font-size:10.5px;margin-bottom:3px;letter-spacing:.3px">Authority Public Key (Noise NX)</div>' +
          '<div style="display:flex;gap:6px">' +
            '<input type="text" readonly value="' + escHtml(lastDash.sv2_authority_pubkey) + '" class="mono" style="width:100%;font-size:10.5px;padding:5px 8px" />' +
            '<button class="btn sm" data-copy="' + escHtml(lastDash.sv2_authority_pubkey) + '" onclick="copyText(this.dataset.copy, this)">Copy</button>' +
          '</div></div>'
        : '') +
      '</div>';
  }).join('');

  renderFwTab('hcukos');
}

function renderFwTab(fw) {
  const host = window.location.hostname || 'umbrel.local';
  const coin = (latestCoinProfile && latestCoinProfile.coin) || 'btc';
  const addrEx = (latestCoinProfile && latestCoinProfile.address_example) || (coin === 'dgb' ? 'dgb1qYourDigiByteAddress' : (coin === 'bch' ? 'bitcoincash:qYourBitcoinCashAddress' : 'bc1qYourBitcoinAddress'));
  const antEx = coin === 'dgb' ? 'dgb1pYourTaprootAddress' : (coin === 'bch' ? 'bitcoincash:qYourBitcoinCashAddress' : 'bc1pYourTaprootAddress');
  const fmtHint = coin === 'dgb'
    ? '(supports D…, S…, dgb1q…, dgb1p…).'
    : (coin === 'bch' ? '(CashAddr bitcoincash:q… / p… or Legacy 1… / 3…).' : '(supports 1…, 3…, bc1q…, bc1p…).');
  const map = {
    hcukos: '<p><b>1.</b> Open your miner web UI → <b>Pool Settings</b>.</p>' +
      '<p><b>2.</b> Stratum URL: <code class="mono org">' + host + '</code> · Port: <code class="mono org">' + (coinPort('Orbit') || 4333) + '</code> (Orbit) or <code class="mono org">' + (coinPort('Spark') || 4331) + '</code> (Spark).</p>' +
      '<p><b>3.</b> Stratum User: <code class="mono org">' + escHtml(addrEx) + '.Tabit</code> ' + fmtHint + '</p>' +
      '<p><b>4.</b> Password: <code class="mono">x</code> → Save &amp; Restart.</p>',
    avalon: '<p><b>1.</b> Open Avalon / Nano 3S dashboard → <b>Pool Configuration</b>.</p>' +
      '<p><b>2.</b> Pool 1 URL: <code class="mono org">stratum+tcp://' + host + ':' + (coinPort('Orbit') || 4333) + '</code>.</p>' +
      '<p><b>3.</b> Worker: <code class="mono org">' + escHtml(addrEx) + '.ThetaOrionis</code> · Password: <code class="mono">x</code>.</p>',
    antminer: '<p><b>1.</b> Open Antminer / Whatsminer → <b>Miner Configuration</b>.</p>' +
      '<p><b>2.</b> Pool URL: <code class="mono org">stratum+tcp://' + host + ':' + (coinPort('Orbit') || 4333) + '</code> (or <code class="mono">:' + (coinPort('Supernova') || 4335) + '</code> for PH/s rigs).</p>' +
      '<p><b>3.</b> Worker: <code class="mono org">' + escHtml(antEx) + '.Antares</code> · Password: <code class="mono">x</code>.</p>'
  };
  document.getElementById('fwGuideContent').innerHTML = map[fw] || map.hcukos;
}
document.querySelectorAll('#fwTabs button').forEach(b => {
  b.addEventListener('click', () => {
    document.querySelectorAll('#fwTabs button').forEach(x => x.classList.remove('on'));
    b.classList.add('on');
    renderFwTab(b.dataset.fw);
  });
});


function renderPoolLinkOverrides(rows) {
  const box = document.getElementById('poolLinkOverrideRows');
  if (!box) return;
  box.innerHTML = '';
  (rows || []).forEach(row => addPoolLinkOverrideRow(row));
}

function addPoolLinkOverrideRow(row) {
  const box = document.getElementById('poolLinkOverrideRows');
  if (!box) return;
  const data = row || {};
  const el = document.createElement('div');
  el.className = 'plo-row';
  el.innerHTML =
    '<div><div class="dim">Pool host</div><input type="text" class="mono plo-host" placeholder="host or host:port" /></div>' +
    '<div><div class="dim">URL template</div><input type="text" class="mono plo-url" placeholder="https://…/{address}" /></div>' +
    '<div><div class="dim">Label (optional)</div><input type="text" class="plo-label" placeholder="Dashboard name" /></div>' +
    '<button class="btn sm" type="button" aria-label="Remove override">Remove</button>';
  el.querySelector('.plo-host').value = data.pool_host || '';
  el.querySelector('.plo-url').value = data.url_template || '';
  el.querySelector('.plo-label').value = data.label || '';
  el.querySelector('button').addEventListener('click', () => el.remove());
  box.appendChild(el);
}

function collectPoolLinkOverrides() {
  const rows = [];
  document.querySelectorAll('#poolLinkOverrideRows .plo-row').forEach(el => {
    const pool_host = (el.querySelector('.plo-host').value || '').trim();
    const url_template = (el.querySelector('.plo-url').value || '').trim();
    const label = (el.querySelector('.plo-label').value || '').trim();
    if (!pool_host && !url_template && !label) return;
    rows.push({ pool_host, url_template, label });
  });
  return rows;
}

// ==================== SETTINGS ====================
async function loadSettings() {
  const r = await fetch('/api/settings');
  const d = await r.json();
  cachedSettings = d.settings;
  const s = d.settings;

  document.getElementById('setSpark').checked = s.spark_enabled;
  document.getElementById('setOrbit').checked = s.orbit_enabled;
  document.getElementById('setSupernova').checked = s.supernova_enabled;
  document.getElementById('setSV2').checked = s.sv2_enabled;
  document.getElementById('setCustomTag').value = s.custom_tag || '';
  document.getElementById('setFamMode').value = s.family_mode || '';
  document.getElementById('setFamExternal').checked = s.family_external_open;
  document.getElementById('setFamFeePct').value = s.family_fee_pct || 0;
  document.getElementById('setFamFeeAddr').value = s.family_fee_address || '';
  document.getElementById('setFamBonus').value = s.family_finder_bonus || 0;
  document.getElementById('setFamPPLNS').value = s.family_pplns_window || 1000;
  document.getElementById('setFamDecay').checked = s.family_decay_enabled;
  document.getElementById('setMempoolUrl').value = s.mempool_url || '';
  document.getElementById('setElecRate').value = s.electricity_rate || 0.225;
  document.getElementById('setZMQ').checked = s.zmq_enabled;
  const fspEl = document.getElementById('setFastSwitchPreview');
  if (fspEl) fspEl.checked = s.fast_switch_empty_preview === true;
  document.getElementById('setCosmosObjectStyle').value = s.cosmos_object_style || 'auto';
  document.getElementById('setCosmosWorkerLabels').value = s.cosmos_worker_labels || 'always';
  const osEl = document.getElementById('setCosmosOrbitStyle'); if (osEl) osEl.value = s.cosmos_orbit_style || localStorage.getItem('hcuk_cosmos_orbit_style') || 'multi3d';
  document.getElementById('setCosmosOrbitSpeed').value = s.cosmos_orbit_speed || 'normal';
  document.getElementById('setCosmosBlockStyle').value = s.cosmos_block_style || 'gold';
  document.getElementById('setCosmosCubeMotion').value = s.cosmos_cube_motion || 'rotating';
  document.getElementById('setCosmosBurnInDrift').value = (s.cosmos_burn_in_drift === false) ? 'off' : 'on';
  document.getElementById('setCosmosSharePulses').checked = s.cosmos_share_pulses !== false;
  const mpbEl = document.getElementById('setCosmosMinerPBDuration');
  if (mpbEl) mpbEl.value = s.cosmos_miner_pb_duration || '1h';
  const ppbEl = document.getElementById('setCosmosPoolPBDuration');
  if (ppbEl) ppbEl.value = s.cosmos_pool_pb_duration || '4h';
  document.getElementById('setLanScanEnabled').checked = s.lan_scan_enabled !== false;
  document.getElementById('setCosmosDistantGroup').value = s.cosmos_distant_group || 'pool';
  const ftEl = document.getElementById('setCosmosFocusTimeout');
  if (ftEl) ftEl.value = s.cosmos_focus_timeout || '30m';
  const fsEl = document.getElementById('setCosmosFocusScope');
  if (fsEl) fsEl.value = s.cosmos_focus_scope || 'native';
  const fbsEl = document.getElementById('setCosmosFocusBannerStyle');
  if (fbsEl) fbsEl.value = s.cosmos_focus_banner_style === 'bar' ? 'bar' : 'pill';
  const ambEl = document.getElementById('setCosmosAmbientMeteors');
  if (ambEl) ambEl.value = s.cosmos_ambient_meteors === false ? 'off' : 'on';
  const mfEl = document.getElementById('setCosmosMeteorFreq');
  if (mfEl) mfEl.value = s.cosmos_meteor_freq || 'normal';
  const hmEl = document.getElementById('setHeatmapScale');
  if (hmEl) hmEl.value = s.heatmap_scale === 'absolute' ? 'absolute' : 'percent';
  const imEl = document.getElementById('setCosmosImpactStyle');
  if (imEl) imEl.value = ['crater', 'dust'].includes(s.cosmos_impact_style) ? s.cosmos_impact_style : 'tear';
  const ddEl = document.getElementById('setShowDigiDollarCard');
  if (ddEl) ddEl.value = s.show_digidollar_card === false ? 'off' : 'on';
  const ddWrap = document.getElementById('ddCardSettingWrap');
  if (ddWrap) ddWrap.style.display = isDGB() ? '' : 'none';
  const nxEl = document.getElementById('setShowNixieOdometer');
  if (nxEl) nxEl.value = s.show_nixie_odometer === false ? 'off' : 'on';
  const shEl = document.getElementById('setShowSystemHealth');
  if (shEl) shEl.value = s.show_system_health === false ? 'off' : 'on';
  renderSoundSettingsUI();
  const suEl = document.getElementById('setSiblingPoolURL');
  if (suEl) suEl.value = s.sibling_pool_url || '';
  const thEl = document.getElementById('setHcukOSTheme');
  if (thEl) thEl.value = s.hcukos_theme || 'subtle';
  applyHcukOSTheme(s.hcukos_theme || 'subtle');
  document.getElementById('setLanScanCIDR').value = s.lan_scan_cidr || '';
  renderPoolLinkOverrides(s.pool_link_overrides || []);
  if (window.HCUK_CosmosState) window.HCUK_CosmosState.pool_link_overrides = s.pool_link_overrides || [];
  const btcAddr = s.donation_address || 'bc1q7n70rumyv6lvu8avpml0c3uggvssfu52egum3q';
  const lnAddr = s.donation_lightning || 'chasingtheblocks@mannabitcoin.com';
  document.getElementById('setDonationAddr').value = btcAddr;
  document.getElementById('setDonationLightning').value = lnAddr;
  if (window.HCUK_QRCodeSVG) {
    const qrLn = document.getElementById('qrLightning');
    const qrBtc = document.getElementById('qrBitcoin');
    if (qrLn) qrLn.innerHTML = window.HCUK_QRCodeSVG('lightning:' + lnAddr, 136);
    if (qrBtc) qrBtc.innerHTML = window.HCUK_QRCodeSVG('bitcoin:' + btcAddr, 136);
  }
  if (lastDash && lastDash.lan_scan_status) {
    updateLanScanStatusLine(lastDash.lan_scan_status);
  }

  const pBadge = document.getElementById('privStatusBadge');
  pBadge.textContent = d.privacy_locked ? 'ON' : 'OFF';
  pBadge.className = 'badge ' + (d.privacy_locked ? 'b-on' : 'b-off');

  syncFamilyUI();
  updateTagCounter();
  renderPortRolePills(s.port_modes || {});
  renderPortEN2Pills(s.port_extranonce2 || {});
}

const defaultPortRoles = { Spark: 'solo', Orbit: 'solo', Supernova: 'solo', SV2: 'solo', Family: 'family' };
let portRoleSelection = Object.assign({}, defaultPortRoles);
function renderPortRolePills(modes) {
  portRoleSelection = Object.assign({}, defaultPortRoles);
  Object.keys(defaultPortRoles).forEach(n => {
    if (modes && (modes[n] === 'solo' || modes[n] === 'family')) portRoleSelection[n] = modes[n];
  });
  document.querySelectorAll('.rolepill[data-roleport]').forEach(p => {
    const cur = portRoleSelection[p.dataset.roleport];
    p.querySelectorAll('button').forEach(b => b.classList.toggle('on', b.dataset.role === cur));
  });
}
document.querySelectorAll('.rolepill[data-roleport] button').forEach(b => {
  b.addEventListener('click', () => {
    const pill = b.parentElement;
    portRoleSelection[pill.dataset.roleport] = b.dataset.role;
    pill.querySelectorAll('button').forEach(x => x.classList.toggle('on', x === b));
  });
});

const defaultPortEN2 = { Spark: 4, Orbit: 4, Supernova: 4, SV2: 4, Family: 4 };
let portEN2Selection = Object.assign({}, defaultPortEN2);
function renderPortEN2Pills(sizes) {
  portEN2Selection = Object.assign({}, defaultPortEN2);
  Object.keys(defaultPortEN2).forEach(n => {
    if (sizes && Number(sizes[n]) === 8) portEN2Selection[n] = 8;
  });
  document.querySelectorAll('.rolepill[data-en2port]').forEach(p => {
    const cur = String(portEN2Selection[p.dataset.en2port] || 4);
    p.querySelectorAll('button').forEach(b => b.classList.toggle('on', b.dataset.en2 === cur));
  });
}
document.querySelectorAll('.rolepill[data-en2port] button').forEach(b => {
  b.addEventListener('click', () => {
    const pill = b.parentElement;
    portEN2Selection[pill.dataset.en2port] = Number(b.dataset.en2) === 8 ? 8 : 4;
    pill.querySelectorAll('button').forEach(x => x.classList.toggle('on', x === b));
  });
});

function syncFamilyUI() {
  const mode = document.getElementById('setFamMode').value;
  const badge = document.getElementById('famPortStatusBadge');
  const ext = document.getElementById('setFamExternal').checked;
  document.getElementById('famExtLabel').textContent = ext ? 'External Allowed' : 'LAN-Only (Hosted miners OK)';
  if (!mode) {
    badge.textContent = 'CLOSED';
    badge.className = 'badge b-off';
  } else {
    badge.textContent = 'OPEN · ' + mode.toUpperCase() + (ext ? ' (EXT)' : ' (LAN)');
    badge.className = 'badge b-family';
  }
  const bonusInput = document.getElementById('setFamBonus');
  bonusInput.disabled = mode !== 'bonus';
  bonusInput.style.opacity = mode === 'bonus' ? '1' : '0.45';
}

function updateTagCounter() {
  const custom = document.getElementById('setCustomTag').value.trim();
  // Overhead: 4 (BIP34 height) + 8 (extranonce1+2) + 12 ("Sortem Venor") + (custom ? 1 + utf8len : 0)
  const enc = new TextEncoder().encode(custom).length;
  const total = 4 + 8 + 12 + (enc > 0 ? 1 + enc : 0);
  const el = document.getElementById('tagByteCounter');
  el.textContent = total + ' / 100 bytes';
  el.style.color = total > 100 ? 'var(--red)' : 'var(--org)';
}

async function saveSettings() {
  const payload = Object.assign({}, cachedSettings || {}, {
    spark_enabled: document.getElementById('setSpark').checked,
    orbit_enabled: document.getElementById('setOrbit').checked,
    supernova_enabled: document.getElementById('setSupernova').checked,
    sv2_enabled: document.getElementById('setSV2').checked,
    custom_tag: document.getElementById('setCustomTag').value,
    family_mode: document.getElementById('setFamMode').value,
    family_external_open: document.getElementById('setFamExternal').checked,
    family_fee_pct: parseFloat(document.getElementById('setFamFeePct').value) || 0,
    family_fee_address: document.getElementById('setFamFeeAddr').value.trim(),
    family_finder_bonus: parseFloat(document.getElementById('setFamBonus').value) || 0,
    family_pplns_window: parseInt(document.getElementById('setFamPPLNS').value, 10) || 1000,
    family_decay_enabled: document.getElementById('setFamDecay').checked,
    mempool_url: document.getElementById('setMempoolUrl').value.trim(),
    electricity_rate: parseFloat(document.getElementById('setElecRate').value) || 0.225,
    zmq_enabled: document.getElementById('setZMQ').checked,
    fast_switch_empty_preview: !!(document.getElementById('setFastSwitchPreview') || {}).checked,
    cosmos_object_style: document.getElementById('setCosmosObjectStyle').value,
    cosmos_worker_labels: document.getElementById('setCosmosWorkerLabels').value,
    cosmos_orbit_style: (function(){ const v = (document.getElementById('setCosmosOrbitStyle') || {}).value || 'multi3d'; try { localStorage.setItem('hcuk_cosmos_orbit_style', v); } catch(_){} return v; })(),
    cosmos_orbit_speed: document.getElementById('setCosmosOrbitSpeed').value,
    cosmos_block_style: document.getElementById('setCosmosBlockStyle').value,
    cosmos_cube_motion: document.getElementById('setCosmosCubeMotion').value,
    cosmos_burn_in_drift: document.getElementById('setCosmosBurnInDrift').value !== 'off',
    cosmos_share_pulses: document.getElementById('setCosmosSharePulses').checked,
    cosmos_miner_pb_duration: (document.getElementById('setCosmosMinerPBDuration') || {}).value || '1h',
    cosmos_pool_pb_duration: (document.getElementById('setCosmosPoolPBDuration') || {}).value || '4h',
    lan_scan_enabled: document.getElementById('setLanScanEnabled').checked,
    cosmos_distant_group: document.getElementById('setCosmosDistantGroup').value,
    cosmos_focus_timeout: (document.getElementById('setCosmosFocusTimeout') || {}).value || '30m',
    cosmos_focus_scope: (document.getElementById('setCosmosFocusScope') || {}).value || 'native',
    cosmos_focus_banner_style: (document.getElementById('setCosmosFocusBannerStyle') || {}).value || 'pill',
    cosmos_ambient_meteors: ((document.getElementById('setCosmosAmbientMeteors') || {}).value || 'on') !== 'off',
    cosmos_meteor_freq: ((document.getElementById('setCosmosMeteorFreq') || {}).value || 'normal'),
    show_nixie_odometer: ((document.getElementById('setShowNixieOdometer') || {}).value || 'on') !== 'off',
    show_system_health: ((document.getElementById('setShowSystemHealth') || {}).value || 'on') !== 'off',
    heatmap_scale: ((document.getElementById('setHeatmapScale') || {}).value === 'absolute') ? 'absolute' : 'percent',
    cosmos_impact_style: (function(){ const v = (document.getElementById('setCosmosImpactStyle') || {}).value || 'tear'; return ['crater', 'dust'].includes(v) ? v : 'tear'; })(),
    show_digidollar_card: ((document.getElementById('setShowDigiDollarCard') || {}).value || 'on') !== 'off',
    sibling_pool_url: ((document.getElementById('setSiblingPoolURL') || {}).value || '').trim(),
    hcukos_theme: (document.getElementById('setHcukOSTheme') || {}).value || 'subtle',
    lan_scan_cidr: document.getElementById('setLanScanCIDR').value.trim(),
    pool_link_overrides: collectPoolLinkOverrides(),
    port_modes: Object.assign({}, portRoleSelection),
    port_extranonce2: Object.assign({}, portEN2Selection)
  });
  const r = await fetch('/api/settings', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  });
  const d = await r.json();
  if (!r.ok) {
    toast('Error: ' + (d.error || 'failed to save'));
    return;
  }
  toast('Settings saved & applied live!');
  loadSettings();
  loadDashboard();
}

function checkPwMatch() {
  const p1 = document.getElementById('privPw1').value;
  const p2 = document.getElementById('privPw2').value;
  const hint = document.getElementById('privMatchHint');
  if (!p1 && !p2) { hint.textContent = 'Not a wallet — hides viewing stats only'; hint.className = 'dim'; return; }
  if (p1 === p2) { hint.textContent = '✓ Passwords match'; hint.className = 'grn'; }
  else { hint.textContent = '✕ Passwords do not match'; hint.style.color = 'var(--red)'; }
}

async function enablePrivacyLock() {
  const p1 = document.getElementById('privPw1').value;
  const p2 = document.getElementById('privPw2').value;
  const r = await fetch('/api/privacy', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ action: 'set', password: p1, verify_password: p2 })
  });
  const d = await r.json();
  if (!r.ok) { toast(d.error || 'Passwords must match'); return; }
  unlockedPassword = '';
  document.getElementById('privPw1').value = '';
  document.getElementById('privPw2').value = '';
  toast('Privacy Lock enabled');
  loadSettings();
}

async function disablePrivacyLock() {
  await fetch('/api/privacy', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ action: 'disable' })
  });
  unlockedPassword = '';
  toast('Privacy Lock disabled');
  loadSettings();
}

// Live WebSocket for instant share sparks & block updates
function connectWS() {
  try {
    const proto = location.protocol === 'https:' ? 'wss://' : 'ws://';
    const ws = new WebSocket(proto + location.host + '/api/ws');
    ws.onmessage = (ev) => {
      try {
        const msg = JSON.parse(ev.data);
        if (msg.type === 'share') {
          const p = msg.payload || {};
          if (window.HCUK_TriggerShareSpark) window.HCUK_TriggerShareSpark(p.port, p.worker, p.share_diff);
          if (p.is_near_miss && window.HCUK_TriggerNearMiss) window.HCUK_TriggerNearMiss(p);
          if (lastDash && lastDash.kpis && p.share_diff > (lastDash.kpis.pool_best_share || 0) && window.HCUK_Sound) {
            window.HCUK_Sound.play('personal_best');
          }
        }
        if (msg.type === 'template') {
          const p = msg.payload || {};
          if (p.clients_notified == null) {
            p.clients_notified = (lastDash && lastDash.switch_telemetry && lastDash.switch_telemetry.clients_notified) || (lastDash && lastDash.kpis && lastDash.kpis.online_miners) || 0;
          }
          if (window.HCUK_TriggerNewBlockPulse) window.HCUK_TriggerNewBlockPulse(p);
          if (window.HCUK_Sound) window.HCUK_Sound.play('new_block');
          if (currentPage === 'dashboard') loadDashboard(true);
        }
        if (msg.type === 'block' || msg.type === 'block_found') {
          const p = msg.payload || {};
          if (window.HCUK_TriggerBlockFound) window.HCUK_TriggerBlockFound(p);
          if (window.HCUK_Sound) window.HCUK_Sound.play('block_found');
          toast((p.is_test ? '⚡ [TEST] BLOCK FOUND! ' : '🎉 BLOCK FOUND! ') + 'Height #' + Number(p.height || 0).toLocaleString());
          loadDashboard();
          if (currentPage === 'blocks') loadBlocks();
        }
        if (msg.type === 'blocks_cleared') {
          loadDashboard();
          if (currentPage === 'blocks') loadBlocks();
        }
      } catch (_) {}
    };
    ws.onclose = () => setTimeout(connectWS, 3000);
  } catch (_) {}
}

initMonthSelectors();
loadDashboard();
connectWS();
setInterval(() => {
  if (currentPage === 'dashboard') loadDashboard(true);
}, 4000);


// beta.5: show the workers behind a payout address as wrapping chips so 6+ workers group neatly.
function renderCbWorkers(workerStr) {
  const ws = String(workerStr || '').split(',').map(w => w.trim()).filter(Boolean);
  if (!ws.length) return '';
  const chips = ws.map(w => '<span class="cb-worker-chip" title="' + escHtml(w) + '">' + escHtml(w) + '</span>').join('');
  const head = ws.length > 1 ? '<span class="cb-worker-count">' + ws.length + ' workers</span>' : '';
  return '<div class="cb-workers">' + head + chips + '</div>';
}

// ==================== LIVE COINBASE INSPECTOR ====================
async function openCoinbaseInspector() {
  const modal = document.getElementById('coinbaseModal');
  const body = document.getElementById('cbModalBody');
  modal.classList.add('on');
  body.innerHTML = '<div class="muted" style="padding:12px 0">Loading live coinbase template…</div>';
  try {
    const r = await fetch('/api/coinbase');
    const d = await r.json();
    const pct = Math.min(100, Math.round((d.script_sig_bytes / (d.script_sig_max_bytes || 100)) * 100));
    document.getElementById('cbModalSub').textContent =
      'Block #' + Number(d.height || 0).toLocaleString() + ' · Mode: ' + String(d.pool_mode || 'solo').toUpperCase() +
      ' · Preview worker: ' + (d.preview_worker || 'preview');

    const outsHtml = (d.outputs || []).map(o =>
      '<tr><td><b>' + (o.label || 'Payout') + '</b></td>' +
      '<td class="mono" style="font-size:11.5px" title="' + o.address + '">' + o.address + '</td>' +
      '<td class="mono">' + Number(o.percentage || 0).toFixed(2) + '%</td>' +
      '<td class="mono org">' + Number(o.btc || 0).toFixed(8) + ' ' + coinTicker() + '</td>' +
      '<td class="mono dim">' + Number(o.sats || 0).toLocaleString() + '</td></tr>'
    ).join('');

    window._lastCoinbaseHex = d.coinbase_hex || '';
    window._lastScriptSigHex = d.script_sig_hex || '';

    body.innerHTML =
      '<div style="display:grid;grid-template-columns:repeat(3,1fr);gap:10px;margin-bottom:14px">' +
        '<div class="card" style="padding:10px 12px"><div class="dim" style="font-size:10.5px">TEMPLATE HEIGHT</div><div class="mono org" style="font-size:16px;font-weight:700">#' + Number(d.height || 0).toLocaleString() + '</div></div>' +
        '<div class="card" style="padding:10px 12px"><div class="dim" style="font-size:10.5px">POOL MODE</div><div class="mono" style="font-size:15px;font-weight:700">' + String(d.pool_mode || 'solo').toUpperCase() + '</div></div>' +
        (isBCH() ? '' : '<div class="card" style="padding:10px 12px"><div class="dim" style="font-size:10.5px">SEGWIT WITNESS</div><div class="mono ' + (d.has_witness_commitment ? 'grn' : 'muted') + '" style="font-size:14px;font-weight:700">' + (d.has_witness_commitment ? '✓ Commitment Active' : 'None in template') + '</div></div>') +
      '</div>' +

      '<div style="margin-bottom:14px">' +
        '<div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:6px">' +
          '<span class="ct">Coinbase scriptSig (' + d.locked_tag + ' ' + (d.custom_tag || '') + ')</span>' +
          '<span class="mono org">' + d.script_sig_bytes + ' / ' + (d.script_sig_max_bytes || 100) + ' bytes (' + pct + '%)</span>' +
        '</div>' +
        '<div class="pbar" style="width:100%;height:8px;margin-bottom:8px"><i style="width:' + pct + '%"></i></div>' +
        '<div class="dim" style="font-size:11px;margin-bottom:4px">ASCII Preview</div>' +
        '<div class="hex-box" style="margin-bottom:8px;color:#FDBA4D">' + (d.script_sig_ascii || '') + '</div>' +
        '<div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:4px">' +
          '<span class="dim" style="font-size:11px">scriptSig Hex</span>' +
          '<button class="btn sm" onclick="copyText(window._lastScriptSigHex, this)">Copy scriptSig</button>' +
        '</div>' +
        '<div class="hex-box">' + (d.script_sig_hex || '') + '</div>' +
      '</div>' +

      '<div style="margin-bottom:14px">' +
        '<div class="ct" style="margin-bottom:6px">Payout Outputs (' + Number(d.total_btc || 0).toFixed(8) + ' ' + coinTicker() + ')</div>' +
        '<div class="table-scroll table-wrap"><table><thead><tr><th>Label</th><th>Address</th><th>Share</th><th>' + coinTicker() + '</th><th>Sats</th></tr></thead><tbody>' +
        (outsHtml || '<tr><td colspan="5" class="muted">No outputs</td></tr>') +
        '</tbody></table></div>' +
      '</div>' +

      '<div>' +
        '<div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:6px">' +
          '<span class="ct">Assembled Preview Coinbase Transaction (Hex)</span>' +
          '<button class="btn sm primary" onclick="copyText(window._lastCoinbaseHex, this)">Copy Raw Hex</button>' +
        '</div>' +
        '<div class="hex-box">' + (d.coinbase_hex || 'Waiting for block template…') + '</div>' +
      '</div>';
  } catch (e) {
    body.innerHTML = '<div style="color:var(--red)">Failed to load coinbase preview: ' + e.message + '</div>';
  }
}

function closeCoinbaseInspector() {
  document.getElementById('coinbaseModal').classList.remove('on');
}

// ==================== BETA TEST BLOCK FOUND ====================
async function simulateTestBlock() {
  try {
    const r = await fetch('/api/test/simulate-block', { method: 'POST' });
    const d = await r.json();
    if (!r.ok) { toast(d.error || 'Failed to simulate block'); return; }
    toast('⚡ [TEST] Block Found simulated at #' + Number(d.block.height).toLocaleString() + ' — check Cosmos or Blocks & Earnings!');
    if (window.HCUK_TriggerBlockFound) {
      window.HCUK_TriggerBlockFound({
        height: d.block.height,
        finder_worker: d.block.finder_worker,
        port_name: d.block.port_name,
        is_test: true
      });
    }
    loadDashboard();
  } catch (e) {
    toast('Error simulating block: ' + e.message);
  }
}

async function clearTestBlocks() {
  try {
    const r = await fetch('/api/test/clear-blocks', { method: 'POST' });
    const d = await r.json();
    if (!r.ok) { toast(d.error || 'Failed to clear test blocks'); return; }
    toast('Cleared ' + (d.deleted || 0) + ' test block' + (d.deleted === 1 ? '' : 's') + ' (real blocks untouched)');
    if (currentPage === 'blocks') loadBlocks();
    loadDashboard();
  } catch (e) {
    toast('Error clearing test blocks: ' + e.message);
  }
}


function updateLanScanStatusLine(st) {
  const el = document.getElementById('lanScanStatusLine');
  if (!el || !st) return;
  if (!st.enabled) {
    el.textContent = 'LAN scan: disabled';
    return;
  }
  if (st.scanning) {
    el.textContent = 'LAN scan: scanning ' + (st.subnet || 'subnet') + '…';
    return;
  }
  if (st.error) {
    el.textContent = 'LAN scan: ' + st.error;
    return;
  }
  const sub = st.subnet || 'auto-detecting';
  const cnt = st.peer_count || 0;
  const when = st.last_scan_ts ? (' · last ' + new Date(st.last_scan_ts * 1000).toISOString().slice(11, 19) + ' GMT') : '';
  el.textContent = 'LAN scan (' + sub + '): ' + cnt + ' external miner' + (cnt === 1 ? '' : 's') + when;
}

async function triggerLanScan() {
  try {
    const r = await fetch('/api/lan/scan', { method: 'POST' });
    const d = await r.json();
    if (!r.ok || !d.ok) { toast(d.error || 'LAN scan unavailable'); return; }
    toast('Background LAN scan started — distant pools will update in Cosmos Fullscreen');
    setTimeout(loadDashboard, 2500);
  } catch (e) {
    toast('LAN scan error: ' + e.message);
  }
}

async function resetShareHealth() {
  if (!confirm('Reset Share Health accepted/rejected/stale counters to 0? Your Best Shares leaderboard and Blocks Found will NOT be affected.')) {
    return;
  }
  try {
    const r = await fetch('/api/settings/reset-share-health', { method: 'POST' });
    const d = await r.json();
    if (!r.ok || !d.ok) { toast(d.error || 'Failed to reset share counters'); return; }
    toast('Share Health counters reset cleanly (Best Shares & Blocks preserved)');
    loadDashboard();
  } catch (e) {
    toast('Error resetting share counters: ' + e.message);
  }
}


// ==================== COINBASE TAB (beta.4) ====================
let cbPreview = 'live';
let cbTarget = '';
let cbLastProof = null;
document.querySelectorAll('#cbPreviewToggle button').forEach(b => {
  b.addEventListener('click', () => {
    document.querySelectorAll('#cbPreviewToggle button').forEach(x => x.classList.remove('on'));
    b.classList.add('on');
    cbPreview = b.dataset.cbprev;
    loadCoinbaseTab();
  });
});
function onCbTargetChange() {
  cbTarget = document.getElementById('cbTargetSelect').value;
  loadCoinbaseTab();
}
function fmtAge(sec) {
  if (sec == null || sec < 0) return '—';
  if (sec < 60) return sec + 's ago';
  if (sec < 3600) return Math.floor(sec / 60) + 'm ' + (sec % 60) + 's ago';
  return Math.floor(sec / 3600) + 'h ' + Math.floor((sec % 3600) / 60) + 'm ago';
}
function fmtVDiff(d) {
  if (!d || d <= 0) return '0';
  if (d < 1) return d.toFixed(4).replace(/0+$/, '').replace(/\.$/, '');
  return fmtDiff(d);
}
async function loadCoinbaseTab() {
  try {
    let url = '/api/coinbase/proof?preview=' + encodeURIComponent(cbPreview);
    if (cbTarget.startsWith('s:')) url += '&session=' + encodeURIComponent(cbTarget.slice(2));
    else if (cbTarget.startsWith('p:')) url += '&port=' + encodeURIComponent(cbTarget.slice(2));
    const r = await fetch(url);
    const d = await r.json();
    cbLastProof = d;
    const clients = d.clients || [];

    // Target selector
    const sel = document.getElementById('cbTargetSelect');
    let opts = '<option value="">Auto (first connected miner)</option>';
    clients.filter(c => c.authorized).forEach(c => {
      opts += '<option value="s:' + escHtml(c.id) + '">' + escHtml(c.worker || '(no worker)') + ' · ' + escHtml(c.short_address) + ' · ' + escHtml(portLabel(c.port_name)) + ' :' + c.port + ' (' + (c.port_role === 'family' ? 'Trusted Pool' : 'Solo') + ')</option>';
    });
    (d.port_roles || []).forEach(p => {
      opts += '<option value="p:' + escHtml(p.name) + '">Port ' + escHtml(portLabel(p.name)) + ' :' + p.port + ' (' + (p.role === 'family' ? 'Trusted Pool' : 'Solo') + (p.listening ? '' : ', closed') + ') · preview address</option>';
    });
    sel.innerHTML = opts;
    if ([...sel.options].some(o => o.value === cbTarget)) sel.value = cbTarget; else { cbTarget = ''; sel.value = ''; }

    const roleLbl = d.preview_role === 'family' ? 'Trusted Pool Payout' : 'Solo';
    document.getElementById('cbKpis').innerHTML =
      '<div class="card"><div class="k">TEMPLATE HEIGHT</div><div class="v mono org">#' + Number(d.height || 0).toLocaleString() + '</div></div>' +
      '<div class="card"><div class="k">NETWORK DIFFICULTY</div><div class="v mono">' + fmtDiff(d.network_difficulty || 0) + '</div></div>' +
      '<div class="card"><div class="k">BLOCK REWARD + FEES</div><div class="v mono org">' + escHtml(d.reward_btc) + ' ' + coinTicker() + '</div><div class="dim" style="font-size:10.5px">subsidy ' + escHtml(d.subsidy_btc) + ' · fees ' + escHtml(d.fees_btc) + '</div></div>' +
      '<div class="card"><div class="k">PREVIEW FINDER</div><div class="v">' + escHtml(d.finder_worker || '—') + '</div><div class="mono dim" style="font-size:10.5px">' + escHtml(d.finder_short_address || '') + '</div></div>' +
      '<div class="card"><div class="k">PORT</div><div class="v">' + escHtml(portLabel(d.port_name || '')) + ' :' + (d.port || '') + ' ' + roleBadge(d.live_port_role) + '</div></div>' +
      '<div class="card"><div class="k">PREVIEW</div><div class="v">' + escHtml(roleLbl) + '</div><div class="dim" style="font-size:10.5px">mode ' + escHtml(String(d.pool_mode || 'solo').toUpperCase()) + (d.preview_role === 'family' && d.family_mode_setting ? ' · setting ' + escHtml(String(d.family_mode_setting).toUpperCase()) : '') + '</div></div>' +
      (d.switch_telemetry ? ('<div class="card"><div class="k">TEMPLATE SWITCH</div><div class="v mono cyan">' + Number(d.switch_telemetry.total_switch_ms || 0).toFixed(1) + ' ms</div><div class="dim" style="font-size:10.5px">' + escHtml(String(d.switch_telemetry.wake_source || 'poll').toUpperCase()) + ' · avg ' + Number(d.switch_telemetry.avg_total_switch_ms || 0).toFixed(1) + ' ms</div></div>') : '');

    const badge = document.getElementById('cbModeBadge');
    badge.textContent = d.preview_role === 'family' ? (String(d.pool_mode || '') === 'bonus' ? 'TRUSTED POOL BONUS' : 'TRUSTED POOL · ' + String(d.pool_mode || '').toUpperCase()) : 'SOLO';
    badge.className = 'badge ' + (d.preview_role === 'family' ? 'b-role-family' : 'b-role-solo');
    const finderName = d.finder_worker || 'the selected miner';
    document.getElementById('cbOutputsTitle').textContent = 'Preview: if ' + finderName + ' finds the next block · ' + roleLbl;

    const sumEl = document.getElementById('cbPlainSummary');
    if (sumEl) {
      const feePct = Number(d.family_fee_pct || 0);
      const bonusPct = Number(d.family_finder_bonus || 0);
      const modeStr = String(d.pool_mode || 'solo').toLowerCase();
      let summary = '';
      if (d.preview_role !== 'family' || modeStr === 'solo') {
        summary = '<b>Preview only (no block found yet):</b> If <b>' + escHtml(finderName) + '</b> finds the next block, <b>100%</b> of the block reward + fees goes directly to its wallet.';
      } else if (modeStr === 'bonus') {
        const restPct = Math.max(0, 100 - feePct - bonusPct);
        summary = '<b>Preview only (no block found yet):</b> If <b>' + escHtml(finderName) + '</b> finds the next block: ' +
          (feePct > 0 ? 'pool fee <b>' + feePct.toFixed(1).replace(/\.0$/, '') + '%</b>, ' : '') +
          'finder bonus <b>' + bonusPct.toFixed(1).replace(/\.0$/, '') + '%</b>, remaining <b>' + restPct.toFixed(1).replace(/\.0$/, '') + '%</b> split by PPLNS shares across wallets below.';
      } else {
        const restPct = Math.max(0, 100 - feePct);
        summary = '<b>Preview only (no block found yet):</b> If <b>' + escHtml(finderName) + '</b> finds the next block: ' +
          (feePct > 0 ? 'pool fee <b>' + feePct.toFixed(1).replace(/\.0$/, '') + '%</b>, ' : '') +
          'remaining <b>' + restPct.toFixed(1).replace(/\.0$/, '') + '%</b> split by ' + escHtml(modeStr.toUpperCase()) + ' shares across wallets below.';
      }
      summary += ' <span class="dim">Miners sharing the same payout wallet (or that mined to it earlier this round) are grouped into one on-chain output.</span>';
      sumEl.innerHTML = summary;
    }

    const outs = d.outputs || [];
    const shortenCb = (a) => (a && a.length > 15 ? a.slice(0, 8) + '…' + a.slice(-5) : (a || ''));
    document.getElementById('cbOutputsBody').innerHTML = outs.length ? outs.map(o =>
      '<tr><td class="mono dim">' + (o.index + 1) + '</td>' +
      '<td><span class="mono" style="font-size:11.5px">' + escHtml(o.short_address || shortenCb(o.address)) + '</span>' + (o.worker ? renderCbWorkers(o.worker) : '') + '</td>' +
      '<td style="font-size:11.5px">' + escHtml(o.label) + '</td>' +
      '<td class="mono org" style="text-align:right">' + escHtml(o.btc) + '</td>' +
      '<td class="mono" style="text-align:right">' + Number(o.share_pct || 0).toFixed(2) + '%</td></tr>').join('')
      : '<tr><td colspan="5" class="muted" style="text-align:center;padding:18px">' + (d.template_available ? 'No payout outputs' : 'Waiting for ' + coinNodeName() + ' block template…') + (d.build_error ? ' · ' + escHtml(d.build_error) : '') + '</td></tr>';
    document.getElementById('cbOutputsFoot').textContent = outs.length
      ? ('Total outputs: ' + d.total_output_btc + ' ' + coinTicker() + ' ' + (d.outputs_match_reward ? '✓ equals template reward + fees' : '⚠ does not match template reward'))
      : '';

    document.getElementById('cbSigText').textContent = d.signature_text || '—';
    document.getElementById('cbScriptAscii').textContent = (d.script_sig_ascii || '—') + '  (' + (d.script_sig_bytes || 0) + ' / 100 bytes)';
    document.getElementById('cbWitness').textContent = d.has_witness_commitment ? (d.witness_commitment_tag + '  ·  full: ' + d.witness_commitment) : 'No witness commitment in template';
    window._cbTabHex = d.coinbase_hex || '';
    document.getElementById('cbHex').textContent = d.coinbase_hex || 'Waiting for block template…';

    renderClientsTable(clients);
  } catch (e) {
    console.error('coinbase tab err', e);
  }
}
function renderClientsTable(clients) {
  const body = document.getElementById('cbClientsBody');
  document.getElementById('cbClientsCount').textContent = clients.length + ' client' + (clients.length === 1 ? '' : 's') + ' connected';
  if (!clients.length) {
    body.innerHTML = '<tr><td colspan="10" class="muted" style="text-align:center;padding:18px">No Stratum clients connected</td></tr>';
    return;
  }
  body.innerHTML = clients.map(c => {
    const rej = (c.rejected || 0) + (c.stale || 0);
    return '<tr>' +
      '<td><b>' + escHtml(c.worker || (c.authorized ? '(no worker)' : 'connecting…')) + '</b><br><span class="mono dim" style="font-size:10.5px">' + escHtml(c.short_address || '') + '</span></td>' +
      '<td class="mono">' + escHtml(c.remote_ip) + '</td>' +
      '<td>' + portBadge(c.port_name) + ' <span class="mono dim">:' + c.port + '</span> ' + roleBadge(c.port_role) + '</td>' +
      '<td class="mono">' + fmtHashrate(c.hashrate_hps) + ((c.hashrate_hps <= 0 && rej > 0) ? ' <span class="badge b-off" style="font-size:9.5px" title="Submitting shares, none accepted in last 10m">no accepted</span>' : '') + '</td>' +
      '<td class="mono">' + fmtVDiff(c.current_diff) + (c.low_hash_profile ? ' <span class="badge b-spark" title="Gentle ESP32/NerdMiner VarDiff profile">ESP32</span>' : '') + '</td>' +
      '<td class="mono muted">' + fmtAge(c.last_share_age_s) + '</td>' +
      '<td class="mono"><span class="grn">' + c.accepted + '</span> / <span style="color:var(--red)">' + rej + '</span> <span class="dim">(' + Number(c.reject_pct || 0).toFixed(1) + '%)</span></td>' +
      '<td class="mono dim">' + escHtml(c.last_reject_reason || '—') + '</td>' +
      '<td class="dim" style="font-size:11px">' + escHtml(c.user_agent || '—') + '</td>' +
      '<td><button class="btn sm danger" data-kick="' + escHtml(c.id) + '" data-kickname="' + escHtml(c.worker || c.remote_ip) + '" onclick="kickClient(this.dataset.kick, this.dataset.kickname)">Kick</button></td>' +
      '</tr>';
  }).join('');
}
async function kickClient(id, name) {
  if (!confirm('Disconnect Stratum client "' + name + '"? The miner will usually reconnect automatically.')) return;
  let pw = '';
  if (cbLastProof && cbLastProof.privacy_locked) {
    pw = prompt('Password lock is enabled. Enter the pool password to kick this client:') || '';
    if (!pw) return;
  }
  try {
    const r = await fetch('/api/clients/kick', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: id, password: pw }) });
    const d = await r.json();
    if (!r.ok || !d.ok) { toast(d.error || 'Kick failed'); return; }
    toast('Disconnected ' + name);
    if (cbTarget === 's:' + id) cbTarget = '';
    loadCoinbaseTab();
  } catch (e) {
    toast('Kick error: ' + e.message);
  }
}
setInterval(() => {
  if (currentPage === 'coinbase') loadCoinbaseTab();
}, 5000);

// ==================== DIFFICULTY ADJUSTMENT & HALVING CARD ====================
let netCardTab = 'diff';
let lastNetStats = null;

function setNetCardTab(tab) {
  netCardTab = tab === 'halving' ? 'halving' : 'diff';
  document.querySelectorAll('#netCardTabs .subtab').forEach(b => {
    b.classList.toggle('on', b.dataset.nettab === netCardTab);
  });
  const t = document.getElementById('netCardTitle');
  if (t) t.textContent = netCardTab === 'halving' ? (isDGB() ? 'Reward Reduction' : 'Halving Countdown') : (isDGB() ? 'SHA256d Difficulty' : 'Difficulty Adjustment');
  renderNetworkStatsCard(lastNetStats);
}

function fmtCountdown(sec) {
  sec = Math.max(0, Math.floor(sec || 0));
  if (sec < 3600) return 'In ~' + Math.max(1, Math.round(sec / 60)) + ' min';
  if (sec < 86400 * 2) return 'In ~' + (sec / 3600).toFixed(1) + ' hours';
  const days = Math.floor(sec / 86400);
  if (days < 365) return 'In ~' + days + ' day' + (days === 1 ? '' : 's');
  const yrs = Math.floor(days / 365);
  const remDays = days % 365;
  return 'In ~' + yrs + ' year' + (yrs === 1 ? '' : 's') + ', ' + remDays + ' days';
}

function fmtDateShortUTC(unixSec) {
  if (!unixSec) return '—';
  const d = new Date(unixSec * 1000);
  return d.toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' }) +
    ' · ' + d.toISOString().slice(11, 16) + ' GMT';
}

function renderNetworkStatsCard(ns) {
  lastNetStats = ns || lastNetStats;
  const body = document.getElementById('netCardBody');
  if (!body) return;
  if (!lastNetStats || !lastNetStats.available) {
    if (isNonBTC()) { renderBCHNetworkCard(lastNetStats || {}, body); return; }
    body.innerHTML = '<div class="muted" style="font-size:12px">Waiting for ' + coinNodeName() + ' epoch headers…</div>';
    return;
  }
  const s = lastNetStats;
  if (isNonBTC()) { renderBCHNetworkCard(s, body); return; }
  if (netCardTab === 'diff') {
    const est = Number(s.estimated_change_pct || 0);
    const estCol = est > 2 ? '#F87171' : (est < -0.5 ? '#4ADE80' : '#FDBA4D');
    const estArrow = est >= 0 ? '▲' : '▼';
    const prev = Number(s.previous_change_pct || 0);
    const prevStr = s.has_previous_change ? ((prev >= 0 ? '+' : '') + prev.toFixed(2) + '%') : '—';
    const avgMin = ((s.avg_block_time_sec || 600) / 60).toFixed(2);
    const isASERT = s.coin === 'bch' || (s.daa && s.daa.indexOf('ASERT') >= 0);
    body.innerHTML =
      '<div style="display:flex;justify-content:space-between;align-items:baseline;font-size:11.5px;margin-top:6px">' +
        (isASERT
          ? '<span class="mono"><b>ASERT DAA</b> · per-block difficulty adjustment (32 MB max)</span><span class="muted mono">Every block</span>'
          : '<span class="mono"><b>' + Number(s.epoch_progress_pct || 0).toFixed(2) + '%</b> of 2,016-block epoch</span><span class="muted mono">' + Number(s.epoch_blocks_remaining || 0).toLocaleString() + ' blocks left</span>') +
      '</div>' +
      '<div class="net-prog-track"><div class="net-prog-fill" style="width:' + Math.min(100, Math.max(1, s.epoch_progress_pct || 0)) + '%"></div></div>' +
      '<div class="net-stat-grid">' +
        '<div class="net-stat-box"><div class="lbl">Est. Adjustment</div><div class="val" style="color:' + estCol + '">' + estArrow + ' ' + (est >= 0 ? '+' : '') + est.toFixed(2) + '%</div><div class="sub">Previous: <span class="mono">' + prevStr + '</span></div></div>' +
        '<div class="net-stat-box"><div class="lbl">Avg Block Time</div><div class="val cyan">' + avgMin + ' min</div><div class="sub">' + Number(s.epoch_blocks_done || 0).toLocaleString() + ' / 2,016 mined</div></div>' +
        '<div class="net-stat-box"><div class="lbl">Est. Retarget</div><div class="val org">' + fmtCountdown(s.estimated_retarget_seconds) + '</div><div class="sub">' + fmtDateShortUTC(s.estimated_retarget_unix) + '</div></div>' +
      '</div>';
  } else {
    const estDate = s.estimated_halving_unix
      ? new Date(s.estimated_halving_unix * 1000).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' })
      : '—';
    body.innerHTML =
      '<div style="display:flex;justify-content:space-between;align-items:baseline;font-size:11.5px;margin-top:6px">' +
        '<span class="mono"><b>' + Number(s.halving_progress_pct || 0).toFixed(2) + '%</b> to block #' + Number(s.next_halving_height || 0).toLocaleString() + '</span>' +
        '<span class="muted mono">' + Number(s.current_subsidy_btc || 3.125) + ' → ' + Number(s.next_subsidy_btc || 1.5625) + ' ' + coinTicker() + '</span>' +
      '</div>' +
      '<div class="net-prog-track"><div class="net-prog-fill halving" style="width:' + Math.min(100, Math.max(1, s.halving_progress_pct || 0)) + '%"></div></div>' +
      '<div class="net-stat-grid">' +
        '<div class="net-stat-box"><div class="lbl">Blocks Remaining</div><div class="val org">' + Number(s.halving_blocks_remaining || 0).toLocaleString() + '</div><div class="sub">' + Number(s.halving_blocks_done || 0).toLocaleString() + ' / 210,000 done</div></div>' +
        '<div class="net-stat-box"><div class="lbl">Est. Halving Date</div><div class="val cyan">' + estDate + '</div><div class="sub">10 min/block baseline</div></div>' +
        '<div class="net-stat-box"><div class="lbl">Countdown</div><div class="val">' + fmtCountdown(s.estimated_halving_seconds) + '</div><div class="sub">100% local node RPC</div></div>' +
      '</div>';
  }
}

// ==================== TEMPLATE SWITCH SPEED TELEMETRY ====================
function renderSwitchTelemetry(tele, rejectReasons) {
  if (!tele) return;
  const badge = document.getElementById('dashWakeBadge');
  if (badge) {
    if (tele.zmq_connected) {
      badge.textContent = '⚡ ZMQ LIVE';
      badge.className = 'badge b-on';
    } else if (tele.longpoll_active) {
      badge.textContent = '↻ LONGPOLL';
      badge.className = 'badge b-spark';
    } else {
      badge.textContent = '⏱ POLL FALLBACK';
      badge.className = 'badge b-orbit';
    }
  }
  const setTxt = (id, v) => { const el = document.getElementById(id); if (el) el.textContent = v; };
  if (tele.last_switch_at > 0) {
    setTxt('teleDetectMs', Number(tele.detect_to_template_ms || 0).toFixed(1) + ' ms');
    setTxt('teleBcastMs', Number(tele.broadcast_ms || 0).toFixed(1) + ' ms');
    setTxt('teleTotalMs', Number(tele.total_switch_ms || 0).toFixed(1) + ' ms');
    setTxt('teleAvgMs', Number(tele.avg_total_switch_ms || 0).toFixed(1) + ' ms');
    const meta = document.getElementById('dashTeleMeta');
    if (meta) {
      meta.textContent = 'Last block #' + Number(tele.last_block_height || 0).toLocaleString() +
        ' via ' + String(tele.wake_source || 'poll').toUpperCase() +
        ' · ' + (tele.clients_notified || 0) + ' client' + (tele.clients_notified === 1 ? '' : 's') + ' notified' +
        ' · ' + (tele.mid_block_refreshes || 0) + ' mid-block fee refresh' + (tele.mid_block_refreshes === 1 ? '' : 'es');
    }
  }
  const pills = document.getElementById('dashRejectPills');
  if (pills) {
    const list = rejectReasons || [];
    pills.innerHTML = list.length
      ? list.map(r => '<span class="reject-pill" style="cursor:pointer" title="Click to explain reject reasons" onclick="toggleRejectExplainer(true)">' + escHtml(r.reason) + ': ' + r.count + '</span>').join('')
      : '';
  }
  renderRejectExplainerContent(rejectReasons || []);
}

function rejectReasonGuide() { return [
  { key: 'duplicate-share', title: 'Duplicate share', desc: 'The miner submitted the exact same job + nonce twice.', tip: 'Usually a miner firmware quirk — check for firmware updates.' },
  { key: 'stale-previous-block', title: 'Stale (previous block)', desc: 'Share arrived just after a new ' + coinName() + ' block was found.', tip: 'Normal in tiny amounts (<0.5%). Keep ZMQ enabled and host CPU low.' },
  { key: 'job-not-found', title: 'Job not found / stale', desc: 'Share referenced a job ID the pool no longer holds.', tip: 'Check WiFi stability, slow ' + coinNodeName() + ' templates, or overloaded host CPU.' },
  { key: 'stale-share', title: 'SV2 stale share', desc: 'Stratum V2 share arrived for an expired or unknown job.', tip: 'Same as job-not-found: keep ZMQ on and local network latency low.' },
  { key: 'difficulty-too-low', title: 'Difficulty too low', desc: 'Share hash did not meet the assigned target difficulty.', tip: 'Occasional during VarDiff step-ups; if persistent, check miner firmware or port MinDiff.' },
  { key: 'invalid-extranonce2', title: 'Invalid extranonce2 / params', desc: 'Extranonce2 byte length, ntime, or nonce did not match the port.', tip: 'Home miners use 4-byte extranonce2 (default); switch a port to 8 bytes only for hashrate rentals.' }
]; }

function renderRejectExplainerContent(activeReasons) {
  const el = document.getElementById('dashRejectExplainer');
  if (!el) return;
  const activeSet = new Set((activeReasons || []).map(r => r.reason));
  el.innerHTML = rejectReasonGuide().map(item => {
    const isHit = activeSet.has(item.key);
    return '<div style="margin-bottom:6px;padding-bottom:6px;border-bottom:1px solid rgba(148,163,184,.12)">' +
      '<span class="mono" style="color:' + (isHit ? '#FCA5A5' : 'var(--org)') + ';font-weight:700">' + escHtml(item.key) + '</span>' +
      ' <span style="color:#E2E8F0">· ' + escHtml(item.title) + '</span><br>' +
      '<span class="muted">' + escHtml(item.desc) + '</span> ' +
      '<span class="dim"><b>Tip:</b> ' + escHtml(item.tip) + '</span>' +
      '</div>';
  }).join('');
}

function toggleRejectExplainer(forceOpen) {
  const el = document.getElementById('dashRejectExplainer');
  const btn = document.getElementById('btnToggleRejectExplain');
  if (!el) return;
  const show = (forceOpen === true) ? true : (el.style.display === 'none');
  el.style.display = show ? 'block' : 'none';
  if (btn) btn.textContent = show ? 'Share Health explained ▴' : 'Share Health explained ▾';
}

// ==================== COSMOS BEST-SHARE CELEBRATION CONTROLS ====================
function syncCosmosDismissButton() {
  if (typeof window.HCUK_HasActiveCelebrations !== 'function') return;
  const active = window.HCUK_HasActiveCelebrations();
  ['btnDismissCosmosCel', 'btnFsDismissCosmosCel'].forEach(id => {
    const btn = document.getElementById(id);
    if (btn) btn.style.display = active ? 'inline-flex' : 'none';
  });
}
window.addEventListener('hcuk:celebrations-changed', syncCosmosDismissButton);
setInterval(syncCosmosDismissButton, 1000);

function previewMinerPB() {
  const miners = (window.HCUK_CosmosState && window.HCUK_CosmosState.miners) || [];
  const target = miners.length ? miners[0].worker : 'Awaiting miners';
  if (typeof window.HCUK_TriggerMinerPB === 'function') {
    window.HCUK_TriggerMinerPB(target, 1.85e9);
  }
  syncCosmosDismissButton();
  switchPage('dashboard');
  toast('Previewing Forge Sparks Miner PB on ' + target + '!');
}

function previewPoolPB() {
  const miners = (window.HCUK_CosmosState && window.HCUK_CosmosState.miners) || [];
  const target = miners.length ? miners[0].worker : 'HashChaser';
  if (typeof window.HCUK_TriggerPoolPB === 'function') {
    window.HCUK_TriggerPoolPB(target, 4.2e9);
  }
  syncCosmosDismissButton();
  switchPage('dashboard');
  toast('Previewing Shooting Star Comet Pool PB!');
}

function dismissCosmosCelebrations() {
  if (typeof window.HCUK_DismissCosmosCelebrations === 'function') {
    window.HCUK_DismissCosmosCelebrations();
  }
  syncCosmosDismissButton();
  toast('Cosmos celebrations dismissed');
}

// beta.16: shortcut to Connection History on the Dashboard.
document.getElementById('btnJumpConnectionHistory').addEventListener('click', () => {
  document.getElementById('btnConnectionHistory').click();
  const card = document.getElementById('activeMinersCard');
  card.scrollIntoView({ behavior: 'smooth', block: 'start' });
  document.getElementById('btnConnectionHistory').focus({ preventScroll: true });
});

// beta.16: remember whether each Cosmos legend is open or collapsed.
['dashCosmosGuide', 'fsCosmosGuide'].forEach(id => {
  const guide = document.getElementById(id);
  if (!guide) return;
  try { guide.open = localStorage.getItem('hcuk_' + id) === 'open'; } catch (_) {}
  guide.addEventListener('toggle', () => {
    try { localStorage.setItem('hcuk_' + id, guide.open ? 'open' : 'closed'); } catch (_) {}
  });
});

function renderBCHNetworkCard(s, body) {
  const sync = (lastDash && lastDash.node && lastDash.node.sync) || {};
  const dgb = isDGB();
  let syncHtml = '';
  if (sync.syncing) {
    const pct = Math.max(0, Math.min(100, Number(sync.progress_pct || 0)));
    syncHtml = '<div style="margin:6px 0 10px"><div style="display:flex;justify-content:space-between;font-size:11.5px"><span class="mono"><b>' + coinNodeName() + ' syncing ' + pct.toFixed(2) + '%</b></span>' +
      '<span class="muted mono">' + Number(sync.blocks || 0).toLocaleString() + ' / ' + Number(sync.headers || 0).toLocaleString() + ' blocks' + (sync.eta_seconds ? ' · ETA ' + fmtCountdown(sync.eta_seconds) : '') + '</span></div>' +
      '<div class="net-prog-track"><div class="net-prog-fill" style="width:' + Math.max(1, pct) + '%"></div></div></div>';
  }
  if (netCardTab === 'diff') {
    if (sync.syncing) {
      body.innerHTML = syncHtml + '<div class="muted" style="font-size:12px">' + (dgb ? 'MultiShield SHA256d' : 'ASERT') + ' difficulty figures appear once ' + coinNodeName() + ' has finished syncing.</div>';
      return;
    }
    const ch = Number(s.difficulty_24h_change_pct || 0);
    const arrow = !s.has_24h_change ? '—' : (ch > 0.05 ? '▲' : (ch < -0.05 ? '▼' : '▶'));
    const col = ch > 0.05 ? '#F87171' : (ch < -0.05 ? '#4ADE80' : '#FDBA4D');
    if (dgb) {
      const avgSec = Number(s.avg_block_time_sec || 15).toFixed(1);
      const trend = s.trend === 'faster' ? '▲ faster than 15s' : (s.trend === 'slower' ? '▼ slower than 15s' : '▶ on target');
      body.innerHTML = syncHtml +
        '<div style="display:flex;justify-content:space-between;align-items:baseline;font-size:11.5px;margin-top:6px"><span class="mono"><b>MultiShield DAA</b> · SHA256d algo (1 of 5 algos)</span><span class="muted mono">15s target · 75s/algo</span></div>' +
        '<div class="net-stat-grid">' +
        '<div class="net-stat-box"><div class="lbl">SHA256d Difficulty</div><div class="val org">' + fmtDiff(s.current_difficulty || 0) + '</div><div class="sub">24h ago: <span class="mono">' + (s.has_24h_change ? fmtDiff(s.difficulty_24h_ago) : '—') + '</span></div></div>' +
        '<div class="net-stat-box"><div class="lbl">Change vs 24h Ago</div><div class="val" style="color:' + col + '">' + arrow + ' ' + (s.has_24h_change ? ((ch >= 0 ? '+' : '') + ch.toFixed(2) + '%') : '—') + '</div><div class="sub">MultiShield per-algo</div></div>' +
        '<div class="net-stat-box"><div class="lbl">Avg Block Time</div><div class="val cyan">' + avgSec + ' s</div><div class="sub">last ' + Number(s.sample_blocks || 240) + ' blocks · ' + trend + '</div></div>' +
        '</div>';
      return;
    }
    const avgMin = ((s.avg_block_time_sec || 600) / 60).toFixed(2);
    const trend = s.trend === 'faster' ? '▲ faster than 10 min' : (s.trend === 'slower' ? '▼ slower than 10 min' : '▶ on target');
    body.innerHTML = syncHtml +
      '<div style="display:flex;justify-content:space-between;align-items:baseline;font-size:11.5px;margin-top:6px"><span class="mono"><b>ASERT DAA</b> · difficulty adjusts every block</span><span class="muted mono">32 MB blocks</span></div>' +
      '<div class="net-stat-grid">' +
      '<div class="net-stat-box"><div class="lbl">Difficulty Now</div><div class="val org">' + fmtDiff(s.current_difficulty || 0) + '</div><div class="sub">24h ago: <span class="mono">' + (s.has_24h_change ? fmtDiff(s.difficulty_24h_ago) : '—') + '</span></div></div>' +
      '<div class="net-stat-box"><div class="lbl">Change vs 24h Ago</div><div class="val" style="color:' + col + '">' + arrow + ' ' + (s.has_24h_change ? ((ch >= 0 ? '+' : '') + ch.toFixed(2) + '%') : '—') + '</div><div class="sub">ASERT per-block</div></div>' +
      '<div class="net-stat-box"><div class="lbl">Avg Block Time</div><div class="val cyan">' + avgMin + ' min</div><div class="sub">last ' + Number(s.sample_blocks || 144) + ' blocks · ' + trend + '</div></div>' +
      '</div>';
  } else {
    const estDate = s.estimated_halving_unix ? new Date(s.estimated_halving_unix * 1000).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' }) : '—';
    const interval = dgb ? '172,800' : '210,000';
    const dateLbl = dgb ? 'Next 1% Reduction' : 'Est. Halving Date';
    body.innerHTML = syncHtml +
      '<div style="display:flex;justify-content:space-between;align-items:baseline;font-size:11.5px;margin-top:6px"><span class="mono"><b>' + Number(s.halving_progress_pct || 0).toFixed(2) + '%</b> to block #' + Number(s.next_halving_height || 0).toLocaleString() + '</span>' +
      '<span class="muted mono">' + Number(s.current_subsidy_btc || 0) + ' → ' + Number(s.next_subsidy_btc || 0) + ' ' + coinTicker() + '</span></div>' +
      '<div class="net-prog-track"><div class="net-prog-fill halving" style="width:' + Math.min(100, Math.max(1, s.halving_progress_pct || 0)) + '%"></div></div>' +
      '<div class="net-stat-grid">' +
      '<div class="net-stat-box"><div class="lbl">Blocks Remaining</div><div class="val org">' + Number(s.halving_blocks_remaining || 0).toLocaleString() + '</div><div class="sub">' + Number(s.halving_blocks_done || 0).toLocaleString() + ' / ' + interval + ' done</div></div>' +
      '<div class="net-stat-box"><div class="lbl">' + dateLbl + '</div><div class="val cyan">' + estDate + '</div><div class="sub">from live ' + coinTicker() + ' block times</div></div>' +
      '<div class="net-stat-box"><div class="lbl">Countdown</div><div class="val">' + fmtCountdown(s.estimated_halving_seconds) + '</div><div class="sub">100% local node RPC</div></div>' +
      '</div>';
  }
}


// ==================== TIER 3 HELPERS: NEAR-MISS, NIXIE, SYSTEM HEALTH, ROAMING, SOUND ====================
function renderNearMissHallOfFame(list) {
  const strip = document.getElementById('nearMissStrip');
  const chips = document.getElementById('nearMissChips');
  if (!strip || !chips) return;
  if (!Array.isArray(list) || list.length === 0) {
    strip.style.display = 'none';
    return;
  }
  strip.style.display = '';
  const sub = document.getElementById('nearMissSub');
  if (sub) sub.textContent = list.length + ' near-miss' + (list.length === 1 ? '' : 'es') + ' recorded';
  chips.innerHTML = list.slice(0, 8).map(nm => {
    const dt = nm.ts ? new Date(nm.ts * 1000).toISOString().slice(5, 16).replace('T', ' ') + ' UTC' : '';
    return '<span class="nearmiss-chip" title="Share ' + fmtDiff(nm.share_diff) + ' at #' + (nm.height || 0) + ' (' + dt + ')">' +
      '<span class="nm-pct">' + Number(nm.pct_of_diff || 0).toFixed(1) + '%</span>' +
      '<span>' + escHtml(nm.worker || 'Miner') + '</span>' +
      '<span class="dim mono" style="font-size:10.5px">' + fmtDiff(nm.share_diff) + '</span>' +
      '</span>';
  }).join('');
}

let nixieBaseHashes = 0;
let nixieBaseTime = Date.now();
let nixieRateHPS = 0;

function formatNixieHashes(h) {
  if (!h || h <= 0) return '000000000';
  if (h >= 1e18) return (h / 1e18).toFixed(3) + 'E';
  if (h >= 1e15) return (h / 1e15).toFixed(3) + 'P';
  if (h >= 1e12) return (h / 1e12).toFixed(3) + 'T';
  if (h >= 1e9)  return (h / 1e9).toFixed(3) + 'G';
  return Math.floor(h).toLocaleString();
}

function drawNixieTubes() {
  const wrap = document.getElementById('nixieTubes');
  if (!wrap) return;
  const dtSec = Math.max(0, (Date.now() - nixieBaseTime) / 1000);
  const est = nixieBaseHashes + nixieRateHPS * dtSec;
  const str = formatNixieHashes(est);
  wrap.innerHTML = str.split('').map(ch => {
    if (ch === '.' || ch === ',') return '<span class="nixie-sep">' + ch + '</span>';
    return '<span class="nixie-tube">' + escHtml(ch) + '</span>';
  }).join('');
}

// Block Effort decimals are coin-based: BTC moves slowly so it shows 3 decimals,
// BCH shows 2, and DGB (fast blocks) keeps 1. Display only; the dial arc is unchanged.
function effortDecimals() {
  const coin = (latestCoinProfile && latestCoinProfile.coin) || 'btc';
  if (coin === 'dgb') return 1;
  if (coin === 'bch') return 2;
  return 3;
}

function updateNixieAndEffort(sessionHashes, hps, effortPct, settings) {
  const card = document.getElementById('nixieCard');
  if (!card) return;
  const show = !(settings && settings.show_nixie_odometer === false);
  card.style.display = show ? '' : 'none';
  if (!show) return;
  nixieBaseHashes = Math.max(nixieBaseHashes, Number(sessionHashes || 0));
  nixieBaseTime = Date.now();
  nixieRateHPS = Number(hps || 0);
  drawNixieTubes();
  const sub = document.getElementById('nixieSub');
  if (sub) sub.textContent = hps > 0 ? ('Rolling live at ' + fmtHashrate(hps).replace(/<[^>]+>/g, '')) : 'Waiting for hashrate…';
  const arc = document.getElementById('effortDialArc');
  const val = document.getElementById('effortDialVal');
  const pct = Math.max(0, Number(effortPct || 0));
  if (val) val.textContent = pct.toFixed(effortDecimals()) + '%';
  if (arc) {
    const clamped = Math.min(100, pct) / 100;
    const totalLen = 144.5;
    arc.setAttribute('stroke-dashoffset', (totalLen * (1 - clamped)).toFixed(1));
  }
}
setInterval(() => {
  if (currentPage === 'dashboard' && nixieRateHPS > 0) drawNixieTubes();
}, 1000);

function renderRoamingAndSlowBuilds(roaming, slowBuilds) {
  const rBox = document.getElementById('dashRoamingBox');
  const rList = document.getElementById('dashRoamingList');
  if (rBox && rList) {
    if (Array.isArray(roaming) && roaming.length > 0) {
      rBox.style.display = '';
      rList.innerHTML = roaming.slice(0, 6).map(ev =>
        '<div class="roam-item"><span>⇄ ' + escHtml(ev.summary) + '</span>' +
        (ev.failover ? '<span class="badge-failover">FAILOVER</span>' : '') + '</div>'
      ).join('');
    } else {
      rBox.style.display = 'none';
    }
  }
  const sBox = document.getElementById('dashSlowBuildsBox');
  const sList = document.getElementById('dashSlowBuildsList');
  if (sBox && sList) {
    if (Array.isArray(slowBuilds) && slowBuilds.length > 0) {
      sBox.style.display = '';
      sList.innerHTML = slowBuilds.slice(0, 6).map(sb => {
        const tm = sb.ts ? new Date(sb.ts * 1000).toISOString().slice(11, 19) + ' UTC' : '';
        return '<div class="slow-build-row"><span class="mono dim">' + tm + ' · ' + escHtml(sb.rpc_call || 'gbt') + '</span><span class="mono org">' + Math.round(sb.duration_ms || 0) + ' ms</span></div>';
      }).join('');
    } else {
      sBox.style.display = 'none';
    }
  }
}

function fmtBytesGB(b) {
  if (!b || b <= 0) return '0 GB';
  const gb = b / (1024 * 1024 * 1024);
  return gb >= 100 ? gb.toFixed(0) + ' GB' : gb.toFixed(1) + ' GB';
}

function renderSparklineSVG(svgId, values, color) {
  const svg = document.getElementById(svgId);
  if (!svg || !Array.isArray(values) || values.length < 2) return;
  const maxV = Math.max(100, ...values);
  const pts = values.map((v, i) => {
    const x = (i / (values.length - 1)) * 120;
    const y = 20 - (Math.max(0, Math.min(maxV, v)) / maxV) * 18;
    return x.toFixed(1) + ',' + y.toFixed(1);
  }).join(' ');
  svg.innerHTML = '<polyline fill="none" stroke="' + color + '" stroke-width="1.6" points="' + pts + '" />';
}

function renderSystemHealth(sh, settings) {
  const card = document.getElementById('sysHealthCard');
  if (!card) return;
  const show = !(settings && settings.show_system_health === false);
  card.style.display = (show && sh && sh.available) ? '' : 'none';
  if (!show || !sh || !sh.available) return;
  const upEl = document.getElementById('sysHealthUptime');
  if (upEl) upEl.textContent = 'Host up ' + fmtUptime(sh.host_uptime_sec || 0);
  const cpuEl = document.getElementById('shCpu');
  if (cpuEl) cpuEl.textContent = (sh.cpu_pct || 0).toFixed(1) + '%';
  const loadEl = document.getElementById('shLoad');
  if (loadEl) loadEl.textContent = 'Load ' + (sh.load_1 || 0).toFixed(2) + ' / ' + (sh.load_5 || 0).toFixed(2) + ' / ' + (sh.load_15 || 0).toFixed(2);
  const memEl = document.getElementById('shMem');
  if (memEl) memEl.textContent = (sh.mem_used_pct || 0).toFixed(0) + '%';
  const memSub = document.getElementById('shMemSub');
  if (memSub) memSub.textContent = fmtBytesGB(sh.mem_used_bytes) + ' used · ' + fmtBytesGB(sh.mem_free_bytes) + ' free';
  const dEl = document.getElementById('shDisk');
  if (dEl) dEl.textContent = (sh.disk_used_pct || 0).toFixed(0) + '%';
  const dSub = document.getElementById('shDiskSub');
  if (dSub) dSub.textContent = fmtBytesGB(sh.disk_used_bytes) + ' / ' + fmtBytesGB(sh.disk_total_bytes);

  const tBox = document.getElementById('shTempBox');
  if (tBox) {
    if (sh.cpu_temp_c != null) {
      tBox.style.display = '';
      document.getElementById('shTemp').textContent = Number(sh.cpu_temp_c).toFixed(1) + ' °C';
    } else {
      tBox.style.display = 'none';
    }
  }
  const gBox = document.getElementById('shGpuBox');
  if (gBox) {
    if (sh.gpu_name) {
      gBox.style.display = '';
      document.getElementById('shGpuName').textContent = sh.gpu_name;
      document.getElementById('shGpuVal').textContent = sh.gpu_busy_pct != null ? (Number(sh.gpu_busy_pct).toFixed(0) + '%') : 'Present';
    } else {
      gBox.style.display = 'none';
    }
  }
  const hist = Array.isArray(sh.history) ? sh.history : [];
  renderSparklineSVG('shCpuSpark', hist.map(x => x.cpu_pct || 0), 'var(--org)');
  renderSparklineSVG('shMemSpark', hist.map(x => x.mem_pct || 0), '#2DD4BF');
}

function renderSoundSettingsUI() {
  if (!window.HCUK_Sound) return;
  const cfg = window.HCUK_Sound.loadConfig();
  const master = document.getElementById('sndMasterEnabled');
  const qEn = document.getElementById('sndQuietEnabled');
  const qSt = document.getElementById('sndQuietStart');
  const qEd = document.getElementById('sndQuietEnd');
  const rows = document.getElementById('soundEventsRows');
  if (!rows) return;
  if (master) master.checked = !!cfg.masterEnabled;
  if (qEn) qEn.checked = !!cfg.quietEnabled;
  if (qSt) qSt.value = cfg.quietStart || '22:00';
  if (qEd) qEd.value = cfg.quietEnd || '07:00';

  const meta = [
    { key: 'meteor', label: '☄ Near-Miss Meteor', desc: 'Whoosh' },
    { key: 'new_block', label: '⚡ New Block Sent', desc: 'Sonar ping (off by default on DGB)' },
    { key: 'personal_best', label: '★ New Personal Best', desc: 'Space-ambient swell' },
    { key: 'block_found', label: '🎉 Block Found', desc: 'Supernova A or B', hasPreset: true }
  ];
  rows.innerHTML = meta.map(m => {
    const ev = (cfg.events && cfg.events[m.key]) || { enabled: true, volume: 0.7 };
    const presetHtml = m.hasPreset
      ? '<select id="sndPreset_' + m.key + '" onchange="saveSoundSettingsUI()" style="font-size:11px;padding:3px 6px">' +
          '<option value="A"' + (ev.preset !== 'B' ? ' selected' : '') + '>Supernova A (Deep Boom)</option>' +
          '<option value="B"' + (ev.preset === 'B' ? ' selected' : '') + '>Supernova B (Implosion → Blast)</option>' +
        '</select>'
      : '';
    return '<div class="sound-row">' +
      '<div><div style="font-size:12px;font-weight:600">' + m.label + '</div><div class="dim" style="font-size:10.5px">' + (ev.customName ? 'Custom: ' + escHtml(ev.customName) : m.desc) + '</div></div>' +
      '<label style="font-size:11.5px;cursor:pointer"><input type="checkbox" id="sndEn_' + m.key + '"' + (ev.enabled ? ' checked' : '') + ' onchange="saveSoundSettingsUI()"> On</label>' +
      '<div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap">' +
        '<input type="range" id="sndVol_' + m.key + '" min="0" max="100" value="' + Math.round((ev.volume != null ? ev.volume : 0.7) * 100) + '" onchange="saveSoundSettingsUI()" style="width:90px" />' +
        presetHtml +
      '</div>' +
      '<div style="display:flex;gap:4px;flex-wrap:wrap">' +
        '<button type="button" class="btn sm" onclick="window.HCUK_Sound.play(\'' + m.key + '\', true)">▶ Test</button>' +
        '<label class="btn sm" style="cursor:pointer;margin:0">Upload<input type="file" accept="audio/*" style="display:none" onchange="uploadCustomSound(\'' + m.key + '\', this)" /></label>' +
        (ev.customDataUrl ? '<button type="button" class="btn sm" onclick="resetCustomSound(\'' + m.key + '\')">Reset</button>' : '') +
      '</div>' +
    '</div>';
  }).join('');
}

window.saveSoundSettingsUI = function () {
  if (!window.HCUK_Sound) return;
  const cfg = window.HCUK_Sound.loadConfig();
  cfg.masterEnabled = !!((document.getElementById('sndMasterEnabled') || {}).checked);
  cfg.quietEnabled = !!((document.getElementById('sndQuietEnabled') || {}).checked);
  cfg.quietStart = (document.getElementById('sndQuietStart') || {}).value || '22:00';
  cfg.quietEnd = (document.getElementById('sndQuietEnd') || {}).value || '07:00';
  for (const k of ['meteor', 'new_block', 'personal_best', 'block_found']) {
    if (!cfg.events[k]) cfg.events[k] = { enabled: true, volume: 0.7 };
    const enEl = document.getElementById('sndEn_' + k);
    const volEl = document.getElementById('sndVol_' + k);
    const preEl = document.getElementById('sndPreset_' + k);
    if (enEl) cfg.events[k].enabled = !!enEl.checked;
    if (volEl) cfg.events[k].volume = Math.max(0, Math.min(1, Number(volEl.value || 70) / 100));
    if (preEl) cfg.events[k].preset = preEl.value || 'A';
  }
  window.HCUK_Sound.saveConfig(cfg);
};

window.uploadCustomSound = function (eventKey, input) {
  const file = input && input.files && input.files[0];
  if (!file || !window.HCUK_Sound) return;
  if (file.size > 2 * 1024 * 1024) {
    toast('Audio file too large (max 2 MB)');
    return;
  }
  const reader = new FileReader();
  reader.onload = () => {
    const cfg = window.HCUK_Sound.loadConfig();
    if (!cfg.events[eventKey]) cfg.events[eventKey] = { enabled: true, volume: 0.7 };
    cfg.events[eventKey].customDataUrl = String(reader.result || '');
    cfg.events[eventKey].customName = file.name;
    window.HCUK_Sound.saveConfig(cfg);
    renderSoundSettingsUI();
    toast('Custom sound saved for ' + eventKey);
  };
  reader.readAsDataURL(file);
};

window.resetCustomSound = function (eventKey) {
  if (!window.HCUK_Sound) return;
  const cfg = window.HCUK_Sound.loadConfig();
  if (cfg.events[eventKey]) {
    cfg.events[eventKey].customDataUrl = '';
    cfg.events[eventKey].customName = '';
  }
  window.HCUK_Sound.saveConfig(cfg);
  renderSoundSettingsUI();
  toast('Reset to built-in sound');
};

// beta.23: make it obvious WHY the Trusted Pool port is closed (no payout mode chosen yet).
function renderTrustedClosedNotice() {
  const st = (lastDash && lastDash.settings) || cachedSettings || {};
  const mode = st.family_mode || '';
  const port = (typeof coinPort === 'function' && coinPort('Family')) || 4337;
  const html = '<b class="pink">Trusted Pool port :' + port + ' is closed.</b> This is intentional: the Trusted Pool port only opens once a payout mode ' +
    '(Solo, PROP, PPLNS or Trusted Pool BONUS) is chosen in <a href="#" class="org" onclick="switchPage(&quot;settings&quot;);return false">Settings → Trusted Pool Payout</a>. ' +
    'Until then miners pointed at :' + port + ' cannot connect. Your Solo ports are unaffected.';
  ['connectTrustedClosedNotice', 'settingsTrustedClosedNotice'].forEach(id => {
    const el = document.getElementById(id);
    if (!el) return;
    el.style.display = mode ? 'none' : '';
    if (!mode) el.innerHTML = html;
  });
}

// beta.23: DigiDollar view-only card (DGB pool only).
let ddLastFetch = 0;
async function refreshDigiDollarCard(settings) {
  const card = document.getElementById('digiDollarCard');
  if (!card) return;
  const show = isDGB() && !(settings && settings.show_digidollar_card === false);
  card.style.display = show ? '' : 'none';
  if (!show) return;
  if (Date.now() - ddLastFetch < 60000 && ddLastFetch > 0) return;
  ddLastFetch = Date.now();
  try {
    const r = await fetch('/api/digidollar', { cache: 'no-store' });
    const d = await r.json();
    const set = (id, txt) => { const el = document.getElementById(id); if (el) el.textContent = txt; };
    if (!d.available) {
      ['ddSupply', 'ddCollateral', 'ddRatio', 'ddPrice'].forEach(id => set(id, '—'));
      if (d.pending) {
        // Background refresh still running: retry on the next dashboard poll (4 s).
        ddLastFetch = 0;
        set('ddHealth', 'Loading DigiDollar stats from the node…');
      } else {
        set('ddHealth', 'DigiDollar stats unavailable from the node');
      }
      set('ddUpdated', '');
      return;
    }
    set('ddSupply', d.dd_supply_usd != null ? ('$' + Number(d.dd_supply_usd).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })) : '—');
    set('ddCollateral', d.collateral_dgb != null ? (Number(d.collateral_dgb).toLocaleString(undefined, { maximumFractionDigits: 0 }) + ' DGB') : '—');
    const ratio = d.collateral_ratio_pct;
    const ratioEl = document.getElementById('ddRatio');
    set('ddRatio', ratio != null ? (Number(ratio).toFixed(0) + '%') : '—');
    if (ratioEl) ratioEl.style.color = ratio == null ? '' : (ratio >= 150 ? '#2DD4BF' : (ratio >= 110 ? '#FBBF24' : '#EF3B4D'));
    set('ddHealth', d.health_status ? String(d.health_status) : '');
    set('ddPrice', d.oracle_price_usd != null ? ('1 DGB = $' + Number(d.oracle_price_usd).toFixed(6)) : (d.oracle_available === false ? 'oracle unavailable' : '—'));
    set('ddUpdated', d.updated_at ? ('updated ' + new Date(d.updated_at * 1000).toISOString().slice(11, 19) + ' UTC' + (d.stale ? ' · last good reading' : '')) : '');
  } catch (e) {
    ddLastFetch = 0;
  }
}
