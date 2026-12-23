// HashChaser BTC Solo Pool v1.0.0 Frontend
let currentPage = 'dashboard';
let dashPort = 'all';
let bsPort = 'all';
let unlockedPassword = '';
let cachedSettings = null;
let lastDash = null;

function toast(msg) {
  const el = document.getElementById('toast');
  el.textContent = msg;
  el.style.display = 'block';
  clearTimeout(window._toastT);
  window._toastT = setTimeout(() => { el.style.display = 'none'; }, 2800);
}

function copyText(txt) {
  if (navigator.clipboard) navigator.clipboard.writeText(txt).catch(() => {});
  toast('Copied: ' + txt);
}

function fmtHashrate(hps) {
  if (!hps || hps <= 0) return '0.00 <small>TH/s</small>';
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

function portBadge(name) {
  const cls = { Spark: 'b-spark', Orbit: 'b-orbit', Supernova: 'b-supernova', SV2: 'b-sv2', Family: 'b-family' }[name] || 'b-off';
  return '<span class="badge ' + cls + '">' + name + '</span>';
}

function switchPage(page) {
  if (page === 'fullscreen') {
    document.getElementById('fsOverlay').classList.add('on');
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
}

// Nav tab handlers
document.querySelectorAll('#mainTabs .tab').forEach(b => {
  b.addEventListener('click', () => switchPage(b.dataset.page));
});
document.getElementById('btnEnterFs').addEventListener('click', () => switchPage('fullscreen'));
document.getElementById('btnExitFs').addEventListener('click', () => document.getElementById('fsOverlay').classList.remove('on'));
document.getElementById('btnPureSpace').addEventListener('click', () => document.getElementById('fsOverlay').classList.toggle('pure'));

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

// Port filter bars
document.querySelectorAll('#dashPortFilter button').forEach(b => {
  b.addEventListener('click', () => {
    document.querySelectorAll('#dashPortFilter button').forEach(x => x.classList.remove('on'));
    b.classList.add('on');
    dashPort = b.dataset.port;
    loadDashboard();
  });
});
document.querySelectorAll('#bsPortFilter button').forEach(b => {
  b.addEventListener('click', () => {
    document.querySelectorAll('#bsPortFilter button').forEach(x => x.classList.remove('on'));
    b.classList.add('on');
    bsPort = b.dataset.port;
    loadBestShares();
    loadHeatmap();
  });
});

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

// Populate calendar month dropdowns
function initMonthSelectors() {
  const now = new Date();
  const year = now.getUTCFullYear();
  document.getElementById('hmYearLbl').textContent = year;
  document.getElementById('bsYearRange').textContent = '01/01/' + year + ' – 31/12/' + year;
  const names = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
  const bsSel = document.getElementById('bsMonthSelect');
  bsSel.innerHTML = '<option value="">Rolling 31 Days</option>';
  const expSel1 = document.getElementById('bsExportMonth');
  const expSel2 = document.getElementById('blkExportMonth');
  expSel1.innerHTML = '';
  expSel2.innerHTML = '';
  for (let m = 0; m < 12; m++) {
    const ym = year + '-' + String(m + 1).padStart(2, '0');
    const lbl = names[m] + ' ' + year;
    bsSel.innerHTML += '<option value="' + ym + '">' + lbl + '</option>';
    const sel = (m === now.getUTCMonth()) ? ' selected' : '';
    expSel1.innerHTML += '<option value="' + ym + '"' + sel + '>' + lbl + '</option>';
    expSel2.innerHTML += '<option value="' + ym + '"' + sel + '>' + lbl + '</option>';
  }
  bsSel.addEventListener('change', loadBestShares);
}

// ==================== DASHBOARD ====================
async function loadDashboard() {
  try {
    const r = await fetch('/api/dashboard?port=' + encodeURIComponent(dashPort));
    const d = await r.json();
    lastDash = d;

    // Header
    const pill = document.getElementById('nodePill');
    const ptxt = document.getElementById('nodePillText');
    if (d.node.online) {
      pill.classList.remove('warn');
      ptxt.textContent = 'Bitcoin Core · #' + Number(d.node.height).toLocaleString();
    } else {
      pill.classList.add('warn');
      ptxt.textContent = 'Bitcoin Core · Connecting';
    }
    document.getElementById('uptimeVal').textContent = fmtUptime(d.uptime_seconds);
    document.getElementById('cosmosNetBadge').textContent = (d.network || 'mainnet').toUpperCase();

    // 6 KPIs
    const k = d.kpis;
    document.getElementById('kpiHashrate').innerHTML = fmtHashrate(k.pool_hashrate_hps);
    document.getElementById('kpiMinersOnline').textContent = '10m avg · ' + k.online_miners + ' miner' + (k.online_miners === 1 ? '' : 's') + ' online';
    document.getElementById('kpiBestShare').textContent = fmtDiff(k.pool_best_share);
    document.getElementById('kpiBestPct').textContent = (k.best_pct_of_diff || 0).toFixed(4) + '% of diff';
    document.getElementById('kpiBestWorker').textContent = k.pool_best_worker ? ('by ' + k.pool_best_worker) : '';
    document.getElementById('kpiCoinbaseTag').innerHTML = k.locked_tag + ' · <span class="org">' + (k.custom_tag || '') + '</span>';
    document.getElementById('kpiCoinbaseWallet').textContent = k.primary_wallet
      ? ('✓ ' + k.primary_wallet + (k.extra_wallets > 0 ? ' (+' + k.extra_wallets + ' wallets)' : ''))
      : 'Dynamic per-worker payout';

    if (k.odds_per_day > 0) {
      const dStr = k.odds_per_day < 10 ? k.odds_per_day.toFixed(1) : Math.round(k.odds_per_day).toLocaleString();
      const yStr = k.odds_per_year < 10 ? k.odds_per_year.toFixed(1) : Math.round(k.odds_per_year).toLocaleString();
      document.getElementById('kpiOdds').innerHTML = '1 in ' + dStr + ' <small>/d</small> · 1 in ' + yStr + ' <small>/yr</small>';
    } else {
      document.getElementById('kpiOdds').textContent = '—';
    }
    document.getElementById('kpiPower').innerHTML = Math.round(k.fleet_watts) + ' <small>W</small> · £' + (k.daily_cost_gbp || 0).toFixed(2) + '<small>/d</small>';
    document.getElementById('kpiTariff').textContent = 'At £' + (k.electricity_rate || 0.225).toFixed(3) + ' / kWh';

    const sh = k.share_health;
    document.getElementById('kpiShareHealth').innerHTML = (sh.accepted_pct || 100).toFixed(1) + '% <small>accepted</small>';
    document.getElementById('kpiShareMeta').textContent =
      (sh.stale_pct || 0).toFixed(1) + '% stale · ' + (sh.shares_per_min || 0).toFixed(1) + ' sh/m · ' + (sh.avg_latency_ms || 0).toFixed(1) + ' ms';

    document.getElementById('luckCounts').textContent = sh.accepted + ' / ' + sh.rejected + ' / ' + sh.stale;
    document.getElementById('luckLatency').textContent = (sh.avg_latency_ms || 0).toFixed(2) + ' ms';

    // Update Cosmos canvas state
    window.HCUK_CosmosState = {
      height: d.node.height,
      subsidy_sats: d.node.subsidy_sats,
      fees_sats: d.node.fees_sats,
      difficulty: d.node.difficulty,
      best_share: k.pool_best_share,
      miners: d.miners || []
    };
    document.getElementById('fsHud').textContent =
      document.getElementById('kpiHashrate').textContent + ' · Block ' + Number(d.node.height).toLocaleString() + ' · Best ' + fmtDiff(k.pool_best_share);

    // Active Miners table
    const mb = document.getElementById('activeMinersBody');
    if (!d.miners || d.miners.length === 0) {
      mb.innerHTML = '<tr><td colspan="5" class="muted" style="text-align:center;padding:22px">No miners connected on this filter yet</td></tr>';
    } else {
      const nowSec = Math.floor(Date.now() / 1000);
      mb.innerHTML = d.miners.map(m => {
        const up = fmtUptime(nowSec - m.connected_at);
        return '<tr>' +
          '<td><b>' + m.worker + '</b> <span class="mono dim" style="font-size:11px">' + m.short_address + '</span><br><span class="dim" style="font-size:10.5px">' + (m.user_agent || m.address_type) + '</span></td>' +
          '<td>' + portBadge(m.port_name) + '</td>' +
          '<td class="mono">' + fmtHashrate(m.hashrate_hps) + '</td>' +
          '<td class="mono" style="font-size:11.5px"><span class="grn">' + m.accepted + '</span>/<span style="color:var(--red)">' + m.rejected + '</span>/<span class="org">' + m.stale + '</span> · ' + (m.avg_latency_ms || 0).toFixed(1) + 'ms</td>' +
          '<td class="mono muted">' + up + '</td>' +
          '</tr>';
      }).join('');
    }

    // Connection history
    const hb = document.getElementById('connHistoryBody');
    if (d.connection_events && d.connection_events.length > 0) {
      hb.innerHTML = d.connection_events.map(ev => {
        const t = new Date(ev.timestamp * 1000).toISOString().slice(11, 19);
        return '<tr><td class="mono dim">' + t + '</td><td>' + ev.worker + '</td><td>' + portBadge(ev.port_name) + '</td><td>' + ev.event + '</td><td class="mono dim">' + ev.remote_ip + '</td></tr>';
      }).join('');
    }

    // Endpoints mini bar
    const host = window.location.hostname || 'umbrel.local';
    const epWrap = document.getElementById('dashEndpoints');
    epWrap.innerHTML = (d.port_specs || []).map(p => {
      const on = d.ports && d.ports[p.name];
      const proto = p.protocol === 'SV2' ? 'stratum2+tcp://' : 'stratum+tcp://';
      const url = proto + host + ':' + p.port;
      return '<div class="ep-box" data-copy="' + url + '" onclick="copyText(this.dataset.copy)" style="opacity:' + (on ? '1' : '0.45') + '">' +
        '<div class="mono" style="font-size:12px"><b>:' + p.port + '</b> ' + p.name + '</div>' +
        '<div class="dim" style="font-size:10.5px;margin-top:2px">' + (on ? '● ON · copy' : '○ CLOSED') + '</div></div>';
    }).join('');
  } catch (e) {
    console.error('dashboard err', e);
  }
}

// ==================== BEST SHARES ====================
async function loadBestShares() {
  const month = document.getElementById('bsMonthSelect').value;
  const r = await fetch('/api/best-shares?port=' + encodeURIComponent(bsPort) + (month ? '&month=' + month : ''));
  const d = await r.json();

  // 15 Milestone Windows
  const r1 = document.getElementById('msRow1');
  const r2 = document.getElementById('msRow2');
  const renderCard = (w, isAllTime) => {
    const cls = 'ms-card' + (w.filling ? ' filling' : '') + (isAllTime ? ' alltime' : '');
    const fillTag = w.filling ? '<span class="ms-fill">filling &lt; ' + w.days + 'd</span>' : '';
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

  // Bar Chart (log scale)
  document.getElementById('bsChartTitle').textContent = month
    ? ('Daily Best Shares · ' + month + ' · Log Scale')
    : '31-Day Daily Best Shares · Log Scale';
  const pts = d.daily || [];
  const chart = document.getElementById('bsBarChart');
  if (pts.length === 0) {
    chart.innerHTML = '<div class="muted" style="margin:auto">No accepted shares recorded in this period yet</div>';
  } else {
    let maxLog = 0.001;
    let peakVal = 0;
    pts.forEach(p => {
      if (p.best_diff > peakVal) peakVal = p.best_diff;
      const lv = Math.log10(Math.max(p.best_diff, 0.0001) + 1);
      if (lv > maxLog) maxLog = lv;
    });
    chart.innerHTML = pts.map(p => {
      const lv = Math.log10(Math.max(p.best_diff, 0.0001) + 1);
      const pct = Math.max(8, Math.round((lv / maxLog) * 100));
      const peak = p.best_diff === peakVal && peakVal > 0 ? ' peak' : '';
      return '<div class="bar-col" title="' + p.day_utc + ': ' + fmtDiff(p.best_diff) + ' by ' + p.worker + '">' +
        '<div class="bar-fill' + peak + '" style="height:' + pct + '%"></div>' +
        '<div class="bar-lbl">' + p.day_utc.slice(8) + '</div></div>';
    }).join('');
  }

  // Leaderboard
  const lb = document.getElementById('bsLeaderboardBody');
  const rows = d.leaderboard || [];
  lb.innerHTML = rows.length === 0
    ? '<tr><td colspan="6" class="muted" style="text-align:center;padding:18px">No shares recorded yet</td></tr>'
    : rows.map((e, i) => '<tr><td class="dim">' + (i + 1) + '</td><td><b>' + e.worker + '</b></td><td>' + portBadge(e.port_name) + '</td>' +
        '<td class="mono org">' + fmtDiff(e.best_diff) + '</td><td class="mono">' + (e.pct_of_diff || 0).toFixed(4) + '%</td>' +
        '<td class="mono dim">' + new Date(e.timestamp * 1000).toISOString().slice(0, 10) + '</td></tr>').join('');

  // Archive
  const arch = document.getElementById('bsArchiveList');
  arch.innerHTML = (d.archive || []).map(a =>
    '<div class="port-row"><span class="mono"><b>' + a.month + '</b> · ' + a.share_count + ' shares · Best ' + fmtDiff(a.best_diff) + '</span>' +
    '<a class="btn sm" href="/api/export/best-shares.csv?scope=month&month=' + a.month + '">↓ CSV</a></div>'
  ).join('');
}

async function loadHeatmap() {
  const year = new Date().getUTCFullYear();
  const r = await fetch('/api/heatmap?year=' + year + '&port=' + encodeURIComponent(bsPort));
  const d = await r.json();
  const byDay = {};
  let maxD = 0;
  (d.points || []).forEach(p => {
    byDay[p.day_utc] = p;
    if (p.best_diff > maxD) maxD = p.best_diff;
  });
  const grid = document.getElementById('yearHeatmap');
  const cells = [];
  const start = new Date(Date.UTC(year, 0, 1));
  for (let i = 0; i < 365; i++) {
    const dt = new Date(start.getTime() + i * 86400000);
    const key = dt.toISOString().slice(0, 10);
    const p = byDay[key];
    let cls = 'hm-cell';
    let tip = key + ': no shares';
    if (p && maxD > 0) {
      const ratio = p.best_diff / maxD;
      if (ratio > 0.75) cls += ' hm-4';
      else if (ratio > 0.45) cls += ' hm-3';
      else if (ratio > 0.15) cls += ' hm-2';
      else cls += ' hm-1';
      tip = key + ': Best ' + fmtDiff(p.best_diff) + ' (' + p.worker + ', ' + p.share_count + ' shares)';
    }
    cells.push('<div class="' + cls + '" title="' + tip + '"></div>');
  }
  grid.innerHTML = cells.join('');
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
  document.getElementById('blkCount').innerHTML = (d.count || 0) + ' <small>blocks</small>';
  document.getElementById('blkTotalBTC').innerHTML = (d.total_btc || 0).toFixed(4) + ' <small>BTC</small>';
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
  const mempoolBase = (d.mempool_url || 'https://mempool.space').replace(/\/$/, '');

  tb.innerHTML = rows.map(b => {
    const dt = new Date(b.found_at * 1000).toISOString().replace('T', ' ').slice(0, 16) + ' GMT';
    const sub = (b.subsidy_sats / 1e8).toFixed(8);
    const fee = (b.fees_sats / 1e8).toFixed(4);
    const matCls = b.mature ? 'pbar mature' : 'pbar';
    const matTxt = b.mature ? '<span class="grn">100/100 Mature</span>' : '<span class="org">' + b.confirmations + '/100 Confirming</span>';
    return '<tr>' +
      '<td><span class="badge b-orbit">' + b.coin + '</span></td>' +
      '<td class="mono">' + dt + '</td>' +
      '<td class="mono muted" title="' + b.payout_wallet + '">' + b.short_wallet + '</td>' +
      '<td><a class="badge b-orbit mono" style="text-decoration:none" target="_blank" href="' + mempoolBase + '/block/' + b.block_hash + '">' + Number(b.height).toLocaleString() + '</a></td>' +
      '<td class="mono">' + sub + ' + ' + fee + ' BTC</td>' +
      '<td class="mono grn">£' + Number(b.fiat_value_gbp).toLocaleString('en-GB', { minimumFractionDigits: 2 }) + '</td>' +
      '<td><span class="' + matCls + '"><i style="width:' + b.confirmations + '%"></i></span>' + matTxt + '</td>' +
      '<td><b>' + b.finder_worker + '</b> ' + portBadge(b.port_name) + ' <span class="badge b-off">' + b.pool_mode + '</span></td>' +
      '</tr>';
  }).join('');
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
function renderConnectGuide() {
  const host = window.location.hostname || 'umbrel.local';
  const ports = (lastDash && lastDash.ports) || {};
  const cards = [
    { name: 'Spark', port: 4331, proto: 'SV1', cls: 'spark', best: 'ESP32, NerdMiners, CYDs', diff: 'Low VarDiff (KH/s–MH/s)' },
    { name: 'Orbit', port: 4333, proto: 'SV1', cls: 'orbit', best: 'Bitaxe, NerdQX, Nano 3S, Avalons', diff: 'Auto-VarDiff (TH/s home ASICs)' },
    { name: 'Supernova', port: 4335, proto: 'SV1', cls: 'nova', best: 'High-hashrate rentals / PH/s rigs', diff: 'High VarDiff (default OFF)' },
    { name: 'SV2', port: 4336, proto: 'SV2', cls: 'sv2', best: 'Native Stratum V2 miners', diff: 'Auto-VarDiff (KH/s → PH/s)' },
    { name: 'Family', port: 4337, proto: 'SV1', cls: 'family', best: 'Trusted Family & Friends', diff: 'Solo / PROP / PPLNS / Bonus (closed until mode set)' }
  ];
  document.getElementById('connectCards').innerHTML = cards.map(c => {
    const on = ports[c.name];
    const url = (c.proto === 'SV2' ? 'stratum2+tcp://' : 'stratum+tcp://') + host + ':' + c.port;
    return '<div class="c-card ' + c.cls + '">' +
      '<div style="display:flex;justify-content:space-between;align-items:center">' +
        '<span class="orb" style="font-size:16px">' + c.name + '</span>' +
        '<span class="badge ' + (on ? 'b-sv2' : 'b-off') + '">' + (on ? '● ON' : '○ CLOSED') + '</span>' +
      '</div>' +
      '<div class="orb" style="font-size:24px;margin:8px 0">:' + c.port + '</div>' +
      '<div class="muted" style="font-size:12px;margin-bottom:4px"><b>Best for:</b> ' + c.best + '</div>' +
      '<div class="dim" style="font-size:11.5px;margin-bottom:10px">' + c.diff + '</div>' +
      '<div style="display:flex;gap:6px">' +
        '<input type="text" readonly value="' + url + '" class="mono" style="width:100%;font-size:11px;padding:6px 8px" />' +
        '<button class="btn sm" data-copy="' + url + '" onclick="copyText(this.dataset.copy)">Copy</button>' +
      '</div></div>';
  }).join('');

  renderFwTab('hcukos');
}

function renderFwTab(fw) {
  const host = window.location.hostname || 'umbrel.local';
  const map = {
    hcukos: '<p><b>1.</b> Open your miner web UI → <b>Pool Settings</b>.</p>' +
      '<p><b>2.</b> Stratum URL: <code class="mono org">' + host + '</code> · Port: <code class="mono org">4333</code> (Orbit) or <code class="mono org">4331</code> (Spark).</p>' +
      '<p><b>3.</b> Stratum User: <code class="mono org">bc1qYourBitcoinAddress.Tabit</code> (supports 1…, 3…, bc1q…, bc1p…).</p>' +
      '<p><b>4.</b> Password: <code class="mono">x</code> → Save &amp; Restart.</p>',
    avalon: '<p><b>1.</b> Open Avalon / Nano 3S dashboard → <b>Pool Configuration</b>.</p>' +
      '<p><b>2.</b> Pool 1 URL: <code class="mono org">stratum+tcp://' + host + ':4333</code>.</p>' +
      '<p><b>3.</b> Worker: <code class="mono org">bc1qYourBitcoinAddress.ThetaOrionis</code> · Password: <code class="mono">x</code>.</p>',
    antminer: '<p><b>1.</b> Open Antminer / Whatsminer → <b>Miner Configuration</b>.</p>' +
      '<p><b>2.</b> Pool URL: <code class="mono org">stratum+tcp://' + host + ':4333</code> (or <code class="mono">:4335</code> for PH/s rigs).</p>' +
      '<p><b>3.</b> Worker: <code class="mono org">bc1pYourTaprootAddress.Antares</code> · Password: <code class="mono">x</code>.</p>'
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
  document.getElementById('setDonationAddr').value = s.donation_address || '';
  document.getElementById('setDonationLightning').value = s.donation_lightning || 'chasingtheblocks@mannabitcoin.com';

  const pBadge = document.getElementById('privStatusBadge');
  pBadge.textContent = d.privacy_locked ? 'ON' : 'OFF';
  pBadge.className = 'badge ' + (d.privacy_locked ? 'b-sv2' : 'b-off');

  syncFamilyUI();
  updateTagCounter();
}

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
    zmq_enabled: document.getElementById('setZMQ').checked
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
        if (msg.type === 'share' && window.HCUK_TriggerShareSpark) {
          window.HCUK_TriggerShareSpark(msg.payload && msg.payload.port);
        }
        if (msg.type === 'block') {
          toast('🎉 BLOCK FOUND! Height #' + msg.payload.height);
          loadDashboard();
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
  if (currentPage === 'dashboard') loadDashboard();
}, 4000);
