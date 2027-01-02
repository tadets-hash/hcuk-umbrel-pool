(function () {
  'use strict';
  if (!window.HCUK_BOOT_COIN || window.HCUK_BOOT_COIN.coin !== 'scrypt') return;

  const COIN_COLORS = {
    ltc:   { hex: '#345D9D', rgb: '52, 93, 157',   fg: '#FFFFFF' },
    doge:  { hex: '#C2A633', rgb: '194, 166, 51',  fg: '#14110A' },
    soq:   { hex: '#D47E4A', rgb: '212, 126, 74',  fg: '#FFFFFF' },
    pep:   { hex: '#26A17B', rgb: '38, 161, 123',  fg: '#FFFFFF' },
    bells: { hex: '#E5B84B', rgb: '229, 184, 75',  fg: '#14110A' },
    jkc:   { hex: '#9B7EDE', rgb: '155, 126, 222', fg: '#FFFFFF' },
  };

  const THEMES = [
    { id: 'parent_chain',    name: 'Parent chain (Default)', desc: 'Litecoin blue #345D9D accent with per-coin chips', swatches: ['#345D9D', '#C2A633', '#D47E4A'] },
    { id: 'focused_coin',    name: 'Follows focused coin',   desc: 'Dashboard accent dynamically matches the focused coin', swatches: ['#C2A633', '#D47E4A', '#345D9D'] },
    { id: 'silver_graphite', name: 'Silver-graphite',        desc: 'Cool silver #C3CCD8 with tri-coin gradient accents', swatches: ['#C3CCD8', '#5B8AD6', '#C2A633'] },
    { id: 'midnight_gold',   name: 'Midnight gold',          desc: 'Deep midnight navy with warm gold #E0B34A merge trim', swatches: ['#0B1530', '#E0B34A', '#345D9D'] },
  ];

  let state = {
    coins: [],
    mining_mode: 'merged',
    standalone_coin: 'ltc',
    setup_complete: true,
    theme: 'parent_chain',
    focus_coin: 'ltc',
    wallet: null,
    privacyPw: sessionStorage.getItem('hcuk_privacy_pw') || '',
    pendingUntickCoin: null,
  };

  function esc(s) {
    return String(s == null ? '' : s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  }

  function chip(code, label) {
    const c = (code || '').toLowerCase();
    return '<span class="sc-chip ' + esc(c) + '">' + esc(label || c.toUpperCase()) + '</span>';
  }

  function applyTheme(themeId, focusCoin) {
    state.theme = themeId || 'parent_chain';
    state.focus_coin = (focusCoin || 'ltc').toLowerCase();
    const b = document.body;
    b.classList.add('coin-scrypt');
    b.classList.remove('scheme-3', 'scheme-4', 'scheme-2');

    let accent = COIN_COLORS.ltc;
    if (state.theme === 'focused_coin') {
      b.classList.add('scheme-2');
      accent = COIN_COLORS[state.focus_coin] || COIN_COLORS.ltc;
    } else if (state.theme === 'silver_graphite') {
      b.classList.add('scheme-3');
      accent = { hex: '#C3CCD8', rgb: '195, 204, 216', fg: '#0B0E13' };
    } else if (state.theme === 'midnight_gold') {
      b.classList.add('scheme-4');
      accent = { hex: '#E0B34A', rgb: '224, 179, 74', fg: '#14110A' };
    }

    [document.documentElement, document.body].forEach(el => {
      el.style.setProperty('--org', accent.hex);
      el.style.setProperty('--org-rgb', accent.rgb);
      el.style.setProperty('--tab-fg', accent.fg);
    });
    renderFocusBar();
    renderThemePicker();
  }

  function renderFocusBar() {
    let bar = document.getElementById('scFocusBar');
    const dash = document.getElementById('page-dashboard');
    if (!dash) return;
    if (state.theme !== 'focused_coin') {
      if (bar) bar.style.display = 'none';
      return;
    }
    if (!bar) {
      bar = document.createElement('div');
      bar.id = 'scFocusBar';
      bar.className = 'sc-focusbar';
      dash.insertBefore(bar, dash.firstChild);
    }
    bar.style.display = 'flex';
    const active = state.coins.filter(c => c.state === 'active');
    const opts = (active.length ? active : [{ spec: { code: 'ltc', ticker: 'LTC', name: 'Litecoin' } }, { spec: { code: 'doge', ticker: 'DOGE', name: 'Dogecoin' } }])
      .map(c => {
        const code = c.spec.code;
        const on = state.focus_coin === code ? ' style="border-color:var(--org);color:#fff;background:rgba(var(--org-rgb),.18)"' : '';
        return '<button type="button" class="fb-opt ' + esc(code) + '" data-focus="' + esc(code) + '"' + on + '><i></i>' + esc(c.spec.ticker) + '</button>';
      }).join('');
    bar.innerHTML =
      '<div class="fb-lead"><span class="fl">Focused Coin Accent</span><span class="fs">Theme follows the selected coin colour across the dashboard</span></div>' +
      '<div class="fb-opts">' + opts + '</div>';
    bar.querySelectorAll('[data-focus]').forEach(btn => {
      btn.addEventListener('click', () => saveTheme(state.theme, btn.dataset.focus));
    });
  }

  function renderDashboardCoinStrip() {
    const dash = document.getElementById('page-dashboard');
    if (!dash) return;
    let wrap = document.getElementById('scDashMergeWrap');
    if (!wrap) {
      wrap = document.createElement('div');
      wrap.id = 'scDashMergeWrap';
      const kpiGrid = dash.querySelector('.kpi-grid');
      if (kpiGrid && kpiGrid.nextSibling) dash.insertBefore(wrap, kpiGrid.nextSibling);
      else dash.appendChild(wrap);
    }
    const modeLabels = {
      merged: 'Merged Mining · LTC Parent + Active AuxPoW Chains',
      solo_ltc: 'Solo LTC Only · AuxPoW Commitments Disabled',
      solo_standalone: 'Solo Standalone · ' + (state.standalone_coin || 'LTC').toUpperCase(),
    };
    const visible = state.coins.filter(c => c.state === 'active' || c.state === 'paused');
    const cards = visible.map(c => {
      const sp = c.spec;
      const stBadge = c.state === 'paused'
        ? '<span class="muted">⏸ Paused (data kept)</span>'
        : (c.connected ? (c.synced ? '<span class="grn">● Synced</span>' : '<span style="color:#7DD3FC">● Syncing ' + Math.round((c.sync_progress || 0) * 100) + '%</span>') : '<span class="muted">○ Node offline</span>');
      return '<div class="sc-coin-card ' + (c.state === 'paused' ? 'paused' : '') + '" style="--coin-c:' + esc(sp.color_hex) + '">' +
        '<div class="head"><span class="name">' + esc(sp.name) + '</span>' + chip(sp.code, sp.ticker) + '</div>' +
        '<div class="meta"><span>' + (sp.role === 'parent' ? 'Parent chain' : 'AuxPoW · ' + esc(sp.aux_chain_id_hex)) + '</span><span>' + stBadge + '</span></div>' +
        '<div class="val">Height ' + Number(c.height || 0).toLocaleString() + '</div>' +
        '<div class="meta"><span>Blocks found: <b>' + (c.blocks_found || 0) + '</b></span><span>~' + sp.pruned_disk_gb + ' GB pruned</span></div>' +
      '</div>';
    }).join('');

    wrap.innerHTML =
      '<div class="sc-mode-bar">' +
        '<div><span class="muted" style="font-size:11px;text-transform:uppercase;letter-spacing:1px">Scrypt Merge Mode</span><div style="font-weight:700;font-size:13.5px;margin-top:2px">' + esc(modeLabels[state.mining_mode] || modeLabels.merged) + '</div></div>' +
        '<div style="display:flex;gap:8px;flex-wrap:wrap">' +
          '<button type="button" class="btn sm" id="scBtnOpenPicker">Coin Picker</button>' +
          '<button type="button" class="btn sm" id="scBtnManageCoins">Manage Coins &amp; Themes</button>' +
        '</div>' +
      '</div>' +
      '<div class="sc-coin-grid">' + cards + '</div>';

    const b1 = document.getElementById('scBtnOpenPicker');
    if (b1) b1.onclick = () => openCoinPickerModal();
    const b2 = document.getElementById('scBtnManageCoins');
    if (b2) b2.onclick = () => {
      const tab = document.querySelector('#mainTabs .tab[data-page="settings"]');
      if (tab) tab.click();
      setTimeout(() => {
        const el = document.getElementById('scSettingsCard');
        if (el) el.scrollIntoView({ behavior: 'smooth', block: 'start' });
      }, 60);
    };
  }

  function injectWalletTab() {
    const tabs = document.getElementById('mainTabs');
    const main = document.querySelector('main.main');
    if (!tabs || !main || document.getElementById('page-scrypt-wallet')) return;

    const btn = document.createElement('button');
    btn.className = 'tab';
    btn.dataset.page = 'scrypt-wallet';
    btn.textContent = 'Scrypt Wallet';
    const blocksTab = tabs.querySelector('[data-page="blocks"]');
    if (blocksTab && blocksTab.nextSibling) tabs.insertBefore(btn, blocksTab.nextSibling);
    else tabs.appendChild(btn);

    const sec = document.createElement('section');
    sec.className = 'page';
    sec.id = 'page-scrypt-wallet';
    sec.innerHTML = '<div id="scWalletRoot" class="card"><div class="muted">Loading Scrypt Wallet…</div></div>';
    main.appendChild(sec);

    btn.addEventListener('click', () => {
      document.querySelectorAll('#mainTabs .tab').forEach(t => t.classList.remove('on'));
      document.querySelectorAll('main.main .page').forEach(p => p.classList.remove('on'));
      btn.classList.add('on');
      sec.classList.add('on');
      loadWallet();
    });
  }

  async function loadWallet(forceRefresh) {
    const root = document.getElementById('scWalletRoot');
    if (!root) return;
    const headers = {};
    if (state.privacyPw) headers['X-Privacy-Password'] = state.privacyPw;
    try {
      const url = forceRefresh ? '/api/scrypt/wallet/refresh' : '/api/scrypt/wallet';
      const resp = await fetch(url, { method: forceRefresh ? 'POST' : 'GET', headers });
      const data = await resp.json();
      state.wallet = data;
      renderWallet(data);
    } catch (e) {
      root.innerHTML = '<div class="sc-outage-banner"><span>Unable to reach pool backend for Scrypt Wallet status.</span></div>';
    }
  }

  function renderWallet(data) {
    const root = document.getElementById('scWalletRoot');
    if (!root) return;

    if (data && data.locked) {
      root.className = 'card';
      root.innerHTML =
        '<div style="max-width:420px;margin:28px auto;text-align:center">' +
          '<div style="font-size:28px;margin-bottom:8px">🔒</div>' +
          '<h3 style="margin:0 0 6px">Privacy Lock Enabled</h3>' +
          '<p class="muted" style="font-size:12.5px;margin:0 0 14px">Enter your privacy lock password (same as Blocks &amp; Earnings) to view Scrypt Wallet balances &amp; payouts.</p>' +
          '<div style="display:flex;gap:8px;justify-content:center">' +
            '<input type="password" id="scWalletPwInput" placeholder="Privacy password" style="flex:1;padding:8px 10px;border-radius:8px;border:1px solid var(--border);background:rgba(0,0,0,.35);color:var(--text)" />' +
            '<button type="button" class="btn primary" id="scWalletUnlockBtn">Unlock</button>' +
          '</div>' +
          '<div id="scWalletPwErr" style="color:#EF3B4D;font-size:12px;margin-top:8px"></div>' +
        '</div>';
      const inp = document.getElementById('scWalletPwInput');
      const btn = document.getElementById('scWalletUnlockBtn');
      const tryUnlock = async () => {
        const pw = (inp.value || '').trim();
        if (!pw) return;
        const r = await fetch('/api/privacy', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'verify', password: pw }) });
        const j = await r.json();
        if (j.ok || j.valid) {
          state.privacyPw = pw;
          sessionStorage.setItem('hcuk_privacy_pw', pw);
          loadWallet(false);
        } else {
          document.getElementById('scWalletPwErr').textContent = 'Incorrect privacy password.';
        }
      };
      btn.onclick = tryUnlock;
      inp.onkeydown = e => { if (e.key === 'Enter') tryUnlock(); };
      return;
    }

    root.className = '';
    const coins = (data && data.coins) || [];
    const activeCodes = new Set(state.coins.filter(c => c.state === 'active' || c.state === 'paused').map(c => c.spec.code));
    const shown = coins.filter(c => activeCodes.size === 0 || activeCodes.has(c.code) || c.address);

    const outageHtml = (data && data.outage)
      ? '<div class="sc-outage-banner"><span>⚠ ' + esc(data.outage_note || 'Scrypt Explorer temporarily unreachable — showing last cached balances.') + '</span><button type="button" class="btn sm" id="scWalletRetryBtn">Retry now</button></div>'
      : '';

    const ctaHtml =
      '<div class="sc-wallet-cta">' +
        '<div style="display:flex;justify-content:space-between;align-items:center;width:100%;gap:12px;flex-wrap:wrap">' +
          '<div style="display:flex;flex-direction:column;gap:8px">' +
            '<div class="sc-logo-slot" data-logo-slot="scrypt-wallet" aria-label="Scrypt Wallet logo placeholder">Scrypt Wallet logo slot · official asset pending</div>' +
            '<div style="display:flex;gap:10px;align-items:center;flex-wrap:wrap">' +
              '<a class="btn primary" href="' + esc((data && data.wallet_url) || 'https://wallet.scryptwallet.io/') + '" target="_blank" rel="noopener noreferrer">Open Scrypt Wallet ↗</a>' +
              '<button type="button" class="btn sm" id="scWalletRefreshBtn">Refresh balances</button>' +
            '</div>' +
          '</div>' +
          '<div class="muted" style="font-size:12px;max-width:360px">Read-only address lookup via <code>explorer.scryptwallet.io</code> every ~5 min with random jitter &amp; backoff.</div>' +
        '</div>' +
      '</div>';

    const cardsHtml = shown.map(c => {
      const statusTag = c.status === 'ok'
        ? '<span class="grn">● Live</span>'
        : c.status === 'degraded'
        ? '<span style="color:#FCD34D">● Cached (outage)</span>'
        : c.status === 'offline'
        ? '<span style="color:#EF3B4D">● Explorer offline</span>'
        : '<span class="muted">○ No address set</span>';
      return '<div class="card sc-w-coin ' + esc(c.code) + '">' +
        '<div class="top" style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px">' +
          '<div class="ct" style="margin:0">' + esc(c.name) + ' <span class="dim" style="font-weight:400;text-transform:none">· ' + (c.role === 'parent' ? 'parent' : 'merge-mined') + '</span></div>' +
          chip(c.code, c.ticker) +
        '</div>' +
        '<div class="bal" style="font-size:22px;font-weight:800;margin-bottom:4px">' + Number(c.balance || 0).toLocaleString(undefined, { maximumFractionDigits: 8 }) + ' <small>' + esc(c.ticker) + '</small></div>' +
        '<div class="mono muted" style="font-size:11.5px;word-break:break-all;margin-bottom:8px">' + esc(c.address || 'Set payout address in Settings → Scrypt Coins') + '</div>' +
        '<div style="display:flex;justify-content:space-between;font-size:12px;color:var(--muted);gap:8px;flex-wrap:wrap">' +
          '<span>Received <b>' + Number(c.received || 0).toLocaleString(undefined, { maximumFractionDigits: 4 }) + '</b></span>' +
          '<span>TXs <b>' + (c.transaction_count || 0) + '</b></span>' +
          '<span>' + statusTag + '</span>' +
        '</div>' +
      '</div>';
    }).join('');

    const allTxs = [];
    shown.forEach(c => {
      (c.recent_txs || []).forEach(tx => allTxs.push({ coin: c.code, ticker: c.ticker, addr: c.address, ...tx }));
    });
    allTxs.sort((a, b) => (b.time || 0) - (a.time || 0));

    const txRows = allTxs.slice(0, 12).map(tx => {
      const dt = tx.time ? new Date(tx.time * 1000).toUTCString().replace('GMT', 'UTC') : '—';
      return '<tr><td class="mono">' + esc(dt) + '</td><td>' + chip(tx.coin, tx.ticker) + '</td><td class="mono muted">' + esc((tx.txid || '').slice(0, 16)) + '…</td><td class="mono" style="text-align:right">' + (tx.delta >= 0 ? '+' : '') + Number(tx.delta || 0).toLocaleString(undefined, { maximumFractionDigits: 6 }) + ' ' + esc(tx.ticker) + '</td><td class="mono">' + (tx.height || '—') + '</td></tr>';
    }).join('') || '<tr><td colspan="5" class="muted" style="text-align:center;padding:14px">No address transactions fetched yet. Configure payout addresses in Settings → Scrypt Coins.</td></tr>';

    root.innerHTML =
      outageHtml +
      ctaHtml +
      '<div class="sc-coin-grid" style="grid-template-columns:repeat(auto-fill,minmax(270px,1fr))">' + cardsHtml + '</div>' +
      '<div class="card" style="margin-top:12px">' +
        '<div class="ct" style="margin-bottom:10px">Recent Address Activity · Scrypt Explorer</div>' +
        '<div class="table-scroll table-wrap"><table><thead><tr><th>Time</th><th>Coin</th><th>TXID</th><th style="text-align:right">Delta</th><th>Height</th></tr></thead><tbody>' + txRows + '</tbody></table></div>' +
      '</div>' +
      '<div class="sc-privacy-note">' +
        '<span><b>Privacy notice:</b> ' + esc((data && data.privacy_note) || 'Scrypt Explorer sees the payout addresses queried and this node IP. Read-only; no keys are ever held.') + '</span>' +
        '<span>Source: <code>GET ' + esc((data && data.explorer_api_url) || 'https://explorer.scryptwallet.io/api/address/:symbol/:address') + '</code></span>' +
      '</div>';

    const rBtn = document.getElementById('scWalletRefreshBtn') || document.getElementById('scWalletRetryBtn');
    if (rBtn) rBtn.onclick = () => loadWallet(true);
  }

  function injectSettingsPanel() {
    const settingsPage = document.getElementById('page-settings');
    if (!settingsPage || document.getElementById('scSettingsCard')) return;

    const card = document.createElement('div');
    card.className = 'card';
    card.id = 'scSettingsCard';
    card.style.marginBottom = '16px';
    settingsPage.insertBefore(card, settingsPage.firstChild);
    renderSettingsPanel();
  }

  function renderThemePicker() {
    const wrap = document.getElementById('scThemeGrid');
    if (!wrap) return;
    wrap.innerHTML = THEMES.map(t => {
      const on = state.theme === t.id ? ' on' : '';
      return '<button type="button" class="sc-theme-opt' + on + '" data-theme="' + t.id + '">' +
        '<div class="swatches">' + t.swatches.map(s => '<span class="sw" style="background:' + s + '"></span>').join('') + '</div>' +
        '<div class="tl">' + esc(t.name) + '</div>' +
        '<div class="ts">' + esc(t.desc) + '</div>' +
      '</button>';
    }).join('');
    wrap.querySelectorAll('[data-theme]').forEach(btn => {
      btn.onclick = () => saveTheme(btn.dataset.theme, state.focus_coin);
    });
  }

  async function saveTheme(themeId, focusCoin) {
    applyTheme(themeId, focusCoin);
    try {
      await fetch('/api/scrypt/theme', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ theme: themeId, focus_coin: focusCoin }),
      });
    } catch (_) {}
  }

  function renderSettingsPanel() {
    const card = document.getElementById('scSettingsCard');
    if (!card) return;
    const rows = state.coins.map(c => {
      const sp = c.spec;
      const checked = c.state === 'active' ? ' checked' : '';
      const disabled = sp.required ? ' disabled' : '';
      const stTxt = c.state === 'active' ? '<span class="grn">Active</span>' : c.state === 'paused' ? '<span style="color:#FCD34D">Paused (data kept)</span>' : '<span class="muted">Not installed</span>';
      return '<tr>' +
        '<td><input type="checkbox" class="sc-coin-toggle" data-coin="' + esc(sp.code) + '"' + checked + disabled + ' /></td>' +
        '<td>' + chip(sp.code, sp.ticker) + ' <b>' + esc(sp.name) + '</b><div class="muted" style="font-size:11px">' + (sp.role === 'parent' ? 'Parent · required' : 'AuxPoW · ' + esc(sp.aux_chain_id_hex)) + '</div></td>' +
        '<td class="mono">~' + sp.pruned_disk_gb + ' GB</td>' +
        '<td>' + stTxt + '</td>' +
        '<td><input type="text" class="sc-addr-input" data-addr-coin="' + esc(sp.code) + '" value="' + esc(c.payout_address || '') + '" placeholder="' + esc(sp.address_hint) + '" style="width:100%;min-width:220px;padding:6px 8px;border-radius:7px;border:1px solid var(--border);background:rgba(0,0,0,.35);color:var(--text);font-family:monospace;font-size:12px" /></td>' +
      '</tr>';
    }).join('');

    card.innerHTML =
      '<div style="display:flex;justify-content:space-between;align-items:center;gap:10px;flex-wrap:wrap;margin-bottom:12px">' +
        '<div><div class="ct" style="margin:0">Scrypt Merge Pool · Coins, Mode &amp; Themes</div><div class="muted" style="font-size:12px;margin-top:2px">Choose which pruned coin nodes run, set per-chain payout addresses, and pick your colour scheme.</div></div>' +
        '<button type="button" class="btn sm" id="scSettingsOpenPicker">First-Run Coin Picker</button>' +
      '</div>' +
      '<div style="margin-bottom:14px">' +
        '<label class="muted" style="font-size:11.5px;display:block;margin-bottom:6px">MINING MODE</label>' +
        '<div style="display:flex;gap:10px;flex-wrap:wrap;align-items:center">' +
          '<select id="scModeSelect" style="padding:7px 10px;border-radius:8px;border:1px solid var(--border);background:#0b101d;color:var(--text)">' +
            '<option value="merged"' + (state.mining_mode === 'merged' ? ' selected' : '') + '>Merged Mining (LTC parent + selected aux coins)</option>' +
            '<option value="solo_ltc"' + (state.mining_mode === 'solo_ltc' ? ' selected' : '') + '>Solo LTC Only (no aux commitment)</option>' +
            '<option value="solo_standalone"' + (state.mining_mode === 'solo_standalone' ? ' selected' : '') + '>Solo Standalone (Soqucoin SOQ)</option>' +
          '</select>' +
          '<button type="button" class="btn primary sm" id="scSaveCoinsBtn">Save Mode &amp; Payout Addresses</button>' +
          '<span id="scSettingsMsg" style="font-size:12px"></span>' +
        '</div>' +
      '</div>' +
      '<div class="table-scroll table-wrap" style="margin-bottom:16px"><table><thead><tr><th>On</th><th>Coin</th><th>Pruned Disk</th><th>Status</th><th>Payout Address (validated per chain)</th></tr></thead><tbody>' + rows + '</tbody></table></div>' +
      '<div class="ct" style="margin-bottom:4px">Dashboard Colour Theme</div>' +
      '<div id="scThemeGrid" class="sc-theme-grid"></div>';

    renderThemePicker();

    document.getElementById('scSettingsOpenPicker').onclick = () => openCoinPickerModal();
    document.getElementById('scSaveCoinsBtn').onclick = () => saveCoinsFromSettings();
    card.querySelectorAll('.sc-coin-toggle').forEach(cb => {
      cb.addEventListener('change', e => {
        const code = cb.dataset.coin;
        if (!cb.checked) {
          cb.checked = true; // hold until user chooses Pause or Delete in dialog
          openUntickDialog(code);
        } else {
          const inp = card.querySelector('.sc-addr-input[data-addr-coin="' + code + '"]');
          const addr = inp ? inp.value.trim() : '';
          if (!addr) {
            cb.checked = false;
            openEnableCoinDialog(code);
          } else {
            runCoinAction(code, 'enable', addr, cb);
          }
        }
      });
    });
  }

  async function saveCoinsFromSettings() {
    const mode = document.getElementById('scModeSelect').value;
    const addrs = {};
    document.querySelectorAll('#scSettingsCard .sc-addr-input').forEach(inp => {
      addrs[inp.dataset.addrCoin] = inp.value.trim();
    });
    const msg = document.getElementById('scSettingsMsg');
    msg.textContent = 'Validating & saving…';
    msg.style.color = 'var(--muted)';
    const res = await fetch('/api/scrypt/coins', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        mining_mode: mode,
        standalone_coin: mode === 'solo_standalone' ? 'soq' : 'ltc',
        payout_addresses: addrs,
      }),
    });
    const j = await res.json();
    if (!res.ok) {
      msg.textContent = j.error || 'Save failed';
      msg.style.color = '#EF3B4D';
      return;
    }
    state.coins = j.coins || state.coins;
    state.mining_mode = j.mining_mode;
    msg.textContent = 'Saved ✓';
    msg.style.color = '#22C55E';
    renderDashboardCoinStrip();
    renderSettingsPanel();
  }

  async function runCoinAction(code, action, payoutAddr, cbEl) {
    const res = await fetch('/api/scrypt/coins/action', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ coin: code, action, payout_address: payoutAddr || '' }),
    });
    const j = await res.json();
    if (!res.ok) {
      if (cbEl) cbEl.checked = false;
      const msg = document.getElementById('scSettingsMsg');
      if (msg) { msg.textContent = j.error || 'Action failed'; msg.style.color = '#EF3B4D'; }
      return false;
    }
    if (j.coins) {
      state.coins = j.coins;
      state.restart_required = !!j.restart_required;
      state.compose_profiles = j.compose_profiles || [];
      renderDashboardCoinStrip();
      renderSettingsPanel();
      renderFocusBar();
    }
    if (j.restart_required) {
      const msg = document.getElementById('scSettingsMsg');
      if (msg) {
        msg.textContent = 'Saved ✓ · Restart app in Umbrel to apply container profile changes (' + (j.compose_profiles && j.compose_profiles.length ? j.compose_profiles.join(', ') : 'LTC+DOGE default') + ').';
        msg.style.color = '#FCD34D';
      }
    }
    return true;
  }

  function openEnableCoinDialog(code) {
    ensureModals();
    const coin = state.coins.find(c => c.spec.code === code);
    const sp = coin ? coin.spec : { code, ticker: code.toUpperCase(), name: code.toUpperCase(), address_hint: 'Valid payout address', pruned_disk_gb: 3 };
    const modal = document.getElementById('scUntickModal');
    const inner = document.getElementById('scUntickInner');
    inner.innerHTML =
      '<h2>Enable ' + esc(sp.name) + ' (' + esc(sp.ticker) + ')</h2>' +
      '<div class="sub">Enter a valid ' + esc(sp.ticker) + ' payout address before mining. A coin will not mine until its address is validated (~' + sp.pruned_disk_gb + ' GB pruned).</div>' +
      '<input type="text" id="scEnableAddrInput" placeholder="' + esc(sp.address_hint) + '" style="width:100%;padding:9px 11px;border-radius:8px;border:1px solid var(--border);background:rgba(0,0,0,.4);color:var(--text);font-family:monospace;font-size:12.5px;margin-bottom:8px" />' +
      '<div id="scEnableAddrErr" style="color:#EF3B4D;font-size:12px;min-height:16px;margin-bottom:10px"></div>' +
      '<div style="display:flex;justify-content:flex-end;gap:8px">' +
        '<button type="button" class="btn sm" id="scEnableCancel">Cancel</button>' +
        '<button type="button" class="btn primary sm" id="scEnableConfirm">Validate &amp; Enable ' + esc(sp.ticker) + '</button>' +
      '</div>';
    modal.classList.add('open');
    document.getElementById('scEnableCancel').onclick = () => modal.classList.remove('open');
    document.getElementById('scEnableConfirm').onclick = async () => {
      const addr = document.getElementById('scEnableAddrInput').value.trim();
      const errEl = document.getElementById('scEnableAddrErr');
      if (!addr) { errEl.textContent = 'Payout address is required before enabling ' + sp.ticker + '.'; return; }
      const ok = await runCoinAction(code, 'enable', addr);
      if (ok) modal.classList.remove('open');
      else errEl.textContent = (document.getElementById('scSettingsMsg') || {}).textContent || 'Invalid address for ' + sp.ticker;
    };
  }

  function ensureModals() {
    if (document.getElementById('scCoinPickerModal')) return;

    const picker = document.createElement('div');
    picker.id = 'scCoinPickerModal';
    picker.className = 'sc-modal-backdrop';
    picker.innerHTML = '<div class="sc-modal" id="scCoinPickerInner"></div>';
    document.body.appendChild(picker);

    const untick = document.createElement('div');
    untick.id = 'scUntickModal';
    untick.className = 'sc-modal-backdrop';
    untick.innerHTML = '<div class="sc-modal sm" id="scUntickInner"></div>';
    document.body.appendChild(untick);
  }

  function openCoinPickerModal() {
    ensureModals();
    const modal = document.getElementById('scCoinPickerModal');
    const inner = document.getElementById('scCoinPickerInner');
    const rows = state.coins.map(c => {
      const sp = c.spec;
      const checked = (c.state === 'active' || sp.default_enabled) ? ' checked' : '';
      const dis = sp.required ? ' disabled' : '';
      return '<div class="sc-picker-row">' +
        '<input type="checkbox" data-pick-coin="' + esc(sp.code) + '"' + checked + dis + ' />' +
        '<div>' + chip(sp.code, sp.ticker) + ' <b style="margin-left:4px">' + esc(sp.name) + '</b></div>' +
        '<div class="muted" style="font-size:11.5px">' + (sp.role === 'parent' ? 'Parent chain · required' : 'Merge-mined · AuxPoW ' + esc(sp.aux_chain_id_hex)) + '</div>' +
        '<div class="mono" style="font-size:12px">~' + sp.pruned_disk_gb + ' GB</div>' +
        '<input type="text" data-pick-addr="' + esc(sp.code) + '" value="' + esc(c.payout_address || '') + '" placeholder="' + esc(sp.address_hint) + '" />' +
      '</div>';
    }).join('');

    inner.innerHTML =
      '<h2>Choose your Scrypt merge-mined coins &amp; payout addresses</h2>' +
      '<div class="sub">Litecoin (parent) and Dogecoin are ticked by default. <b>Enter your own payout address for each ticked coin</b> — no addresses are baked in, and a coin will not mine until its address is validated. Opt-in coins only download when ticked.</div>' +
      rows +
      '<div id="scPickerErr" style="color:#EF3B4D;font-size:12px;margin:8px 0"></div>' +
      '<div style="display:flex;justify-content:space-between;align-items:center;gap:10px;margin-top:14px;flex-wrap:wrap">' +
        '<span class="muted" style="font-size:12px">Only selected pruned cores download · ~21 GB default (LTC + DOGE)</span>' +
        '<div style="display:flex;gap:8px">' +
          '<button type="button" class="btn" id="scPickerCancel">Close</button>' +
          '<button type="button" class="btn primary" id="scPickerSave">Save Selection &amp; Start</button>' +
        '</div>' +
      '</div>';

    modal.classList.add('open');
    document.getElementById('scPickerCancel').onclick = () => modal.classList.remove('open');
    document.getElementById('scPickerSave').onclick = async () => {
      const coinStates = {};
      const addrs = {};
      const missingTicked = [];
      inner.querySelectorAll('[data-pick-coin]').forEach(cb => {
        coinStates[cb.dataset.pickCoin] = cb.checked ? 'active' : 'disabled';
      });
      inner.querySelectorAll('[data-pick-addr]').forEach(inp => {
        const c = inp.dataset.pickAddr;
        const v = inp.value.trim();
        addrs[c] = v;
        if (coinStates[c] === 'active' && !v) missingTicked.push(c.toUpperCase());
      });
      if (missingTicked.length > 0) {
        document.getElementById('scPickerErr').textContent = 'Payout address required for each ticked coin before mining: ' + missingTicked.join(', ');
        return;
      }
      const res = await fetch('/api/scrypt/coins', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ mining_mode: state.mining_mode, setup_complete: true, coin_states: coinStates, payout_addresses: addrs }),
      });
      const j = await res.json();
      if (!res.ok) {
        document.getElementById('scPickerErr').textContent = j.error || 'Validation error';
        return;
      }
      state.coins = j.coins || state.coins;
      state.setup_complete = true;
      modal.classList.remove('open');
      renderDashboardCoinStrip();
      renderSettingsPanel();
      renderFocusBar();
    };
  }

  function openUntickDialog(code) {
    ensureModals();
    const coin = state.coins.find(c => c.spec.code === code);
    const name = coin ? coin.spec.name + ' (' + coin.spec.ticker + ')' : code.toUpperCase();
    const disk = coin ? '~' + coin.spec.pruned_disk_gb + ' GB' : '';
    const modal = document.getElementById('scUntickModal');
    const inner = document.getElementById('scUntickInner');
    inner.innerHTML =
      '<h2>Stop mining ' + esc(name) + '?</h2>' +
      '<div class="sub">Choose whether to keep the pruned blockchain data on disk so you can re-enable instantly later, or delete it to free ' + esc(disk) + '.</div>' +
      '<button type="button" class="sc-choice-btn" id="scUntickPause"><b>Pause (keep data)</b><div class="muted" style="font-size:12px;margin-top:3px">Stops AuxPoW work for ' + esc(name) + ' and pauses the container, keeping ' + esc(disk) + ' of pruned chain data.</div></button>' +
      '<button type="button" class="sc-choice-btn danger" id="scUntickDelete"><b style="color:#EF3B4D">Delete data</b><div class="muted" style="font-size:12px;margin-top:3px">Disables ' + esc(name) + ' and removes its pruned chain data (' + esc(disk) + ' freed).</div></button>' +
      '<div style="text-align:right;margin-top:8px"><button type="button" class="btn sm" id="scUntickCancel">Cancel</button></div>';

    modal.classList.add('open');
    document.getElementById('scUntickCancel').onclick = () => modal.classList.remove('open');
    document.getElementById('scUntickPause').onclick = async () => {
      modal.classList.remove('open');
      await runCoinAction(code, 'pause');
    };
    document.getElementById('scUntickDelete').onclick = async () => {
      modal.classList.remove('open');
      await runCoinAction(code, 'delete');
    };
  }

  // Expose helper for automated screenshot verification & quick switching
  window.HCUK_SCRYPT = {
    applyTheme,
    openCoinPickerModal,
    openUntickDialog,
    loadWallet,
    getState: () => state,
  };

  async function init() {
    document.body.classList.add('coin-scrypt');
    const kh = document.getElementById('kpiHashrate');
    if (kh && kh.textContent.includes('TH/s') && kh.textContent.trim().startsWith('0.00')) {
      kh.innerHTML = '0.00 <small>GH/s</small>';
    }
    const fh = document.getElementById('fsHud');
    if (fh && fh.textContent.includes('0.00 TH/s')) {
      fh.textContent = fh.textContent.replace('0.00 TH/s', '0.00 GH/s');
    }
    injectWalletTab();
    injectSettingsPanel();

    try {
      const res = await fetch('/api/scrypt/coins');
      const data = await res.json();
      state.coins = data.coins || [];
      state.mining_mode = data.mining_mode || 'merged';
      state.standalone_coin = data.standalone_coin || 'ltc';
      state.setup_complete = !!data.setup_complete;
      applyTheme(data.theme || 'parent_chain', data.focus_coin || 'ltc');
      renderDashboardCoinStrip();
      renderSettingsPanel();
      if (!state.setup_complete && !window.location.search.includes('no_picker=1')) {
        openCoinPickerModal();
      }
    } catch (e) {
      applyTheme('parent_chain', 'ltc');
    }
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
})();
