// HashChaser Cosmos Active Pool link resolver (v1.0.0-beta.15)
// Shared by the Cosmos quick-link popover. Custom overrides come from Settings.
(function (root) {
  function stripWorker(user) {
    const u = String(user || '').trim();
    const i = u.lastIndexOf('.');
    return i > 0 ? u.slice(0, i) : u;
  }

  function poolHostOf(url) {
    let u = String(url || '').trim().replace(/^[a-z0-9+]+:\/\//i, '');
    u = u.split('/')[0];
    return u;
  }

  function poolHostName(url) {
    return poolHostOf(url).replace(/:\d+$/, '').replace(/^\[|\]$/g, '');
  }

  function poolPortOf(url) {
    const m = poolHostOf(url).match(/:(\d+)$/);
    return m ? parseInt(m[1], 10) : 0;
  }

  function isPrivateHost(h) {
    return /^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|127\.|localhost$|.*\.local$)/i.test(h) || /^100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\./.test(h);
  }

  function isCashAddr(addr) {
    const a = String(addr || '').trim().toLowerCase();
    if (!a) return false;
    if (a.indexOf('bitcoincash:') === 0) return true;
    // Bare CashAddr (q... / p...), prefix optional. Bitcoin addresses do not use this form.
    return /^[qp][a-z0-9]{25,}$/.test(a);
  }

  function normalizeOverrideKey(raw) {
    let u = String(raw || '').trim().replace(/^[a-z0-9+]+:\/\//i, '');
    u = u.split('/')[0].toLowerCase();
    return u.replace(/^\[|\]$/g, '');
  }

  function overrideHostName(key) {
    return normalizeOverrideKey(key).replace(/:\d+$/, '');
  }

  function safeHttpUrl(url) {
    const u = String(url || '').trim();
    return /^https?:\/\//i.test(u) ? u : '';
  }

  function applyTemplate(template, addrRaw) {
    const tpl = String(template || '');
    const encoded = encodeURIComponent(addrRaw || '');
    return tpl.split('{address}').join(encoded);
  }

  // Exact host:port match first, then hostname match (override may be host or host:port).
  function matchOverride(poolURL, overrides) {
    if (!overrides || !overrides.length) return null;
    const hostPort = normalizeOverrideKey(poolHostOf(poolURL));
    const host = poolHostName(poolURL).toLowerCase();
    if (!host) return null;
    let hostMatch = null;
    let hostOnlyMatch = null;
    for (let i = 0; i < overrides.length; i++) {
      const ov = overrides[i] || {};
      const key = normalizeOverrideKey(ov.pool_host || ov.poolHost || '');
      const tpl = safeHttpUrl(ov.url_template || ov.urlTemplate || '');
      if (!key || !tpl) continue;
      if (key === hostPort) return ov;
      if (overrideHostName(key) === host) {
        if (!hostMatch) hostMatch = ov;
        if (key === overrideHostName(key) && !hostOnlyMatch) hostOnlyMatch = ov;
      }
    }
    return hostOnlyMatch || hostMatch;
  }

  function resolveActivePoolLink(poolURL, wallet, onThisPool, overrides, loc) {
    const locationLike = loc || (typeof location !== 'undefined' ? location : { protocol: 'http:', hostname: 'localhost', port: '4330' });
    const hostPort = poolHostOf(poolURL);
    const host = poolHostName(poolURL).toLowerCase();
    const rawAddr = stripWorker(wallet || '');
    const addr = encodeURIComponent(rawAddr);
    const webPort = locationLike.port || '4330';

    if (!onThisPool) {
      const ov = matchOverride(poolURL, overrides);
      if (ov) {
        const tpl = safeHttpUrl(ov.url_template || ov.urlTemplate || '');
        const url = applyTemplate(tpl, rawAddr);
        if (safeHttpUrl(url)) {
          const label = String(ov.label || '').trim() || 'Custom pool';
          return { url: url, label: label };
        }
      }
    }

    if (onThisPool) return { url: locationLike.protocol + '//' + locationLike.hostname + ':' + (webPort || '4330') + '/', label: 'HashChaser Pool' };
    if (!host) return null;
    if (host.indexOf('directpool') >= 0) return addr ? { url: 'https://directpool.io/address/' + addr + '/', label: 'DirectPool' } : { url: 'https://directpool.io/', label: 'DirectPool' };
    if (host.indexOf('public-pool') >= 0) return addr ? { url: 'https://web.public-pool.io/#/app/' + addr, label: 'Public Pool' } : { url: 'https://web.public-pool.io/', label: 'Public Pool' };
    if (host.indexOf('ckpool') >= 0) {
      const eu = host.indexOf('eu') >= 0;
      const base = eu ? 'https://eusolo.ckpool.org' : 'https://solo.ckpool.org';
      return addr ? { url: base + '/users/' + addr, label: eu ? 'EU CKPool' : 'Solo CKPool' } : { url: base + '/', label: eu ? 'EU CKPool' : 'Solo CKPool' };
    }
    if (host.indexOf('mineshop') >= 0) {
      // beta.10: Mineshop's /miner/ page is BTC-only and rejects CashAddr.
      // bch.solo.mineshop.eu, or any Mineshop host paid to a CashAddr, opens the BCH miner page.
      // Strip a leading bitcoincash: prefix (case-insensitive). .worker is already stripped.
      const bchHost = host.indexOf('bch') >= 0;
      if (bchHost || isCashAddr(rawAddr)) {
        let bchAddr = String(rawAddr || '').trim();
        if (bchAddr.toLowerCase().indexOf('bitcoincash:') === 0) bchAddr = bchAddr.slice('bitcoincash:'.length);
        if (!bchAddr) return { url: 'https://solo.mineshop.eu/?coin=bch', label: 'Mineshop BCH' };
        return { url: 'https://solo.mineshop.eu/miner/bch/?wallet=' + encodeURIComponent(bchAddr), label: 'Mineshop BCH' };
      }
      return addr ? { url: 'https://solo.mineshop.eu/miner/?wallet=' + addr, label: 'Mineshop' } : { url: 'https://solo.mineshop.eu/', label: 'Mineshop' };
    }
    if (host.indexOf('paperclip') >= 0) {
      return addr
        ? { url: 'https://pool.paperclip-xbt.xyz/address/#address=' + addr, label: 'Paperclip Pool' }
        : { url: 'https://pool.paperclip-xbt.xyz/address/', label: 'Paperclip Pool' };
    }
    if (host.indexOf('ocean.xyz') >= 0) return addr ? { url: 'https://ocean.xyz/stats/' + addr, label: 'Ocean' } : { url: 'https://ocean.xyz/', label: 'Ocean' };
    if (host.indexOf('braiins') >= 0) return { url: 'https://braiins.com/pool', label: 'Braiins Pool' };
    if (host.indexOf('atlaspool') >= 0) return { url: 'https://atlaspool.io/', label: 'AtlasPool' };
    if (host.indexOf('harlolabs') >= 0) return { url: 'https://pool.harlolabs.com/myaccount/workers', label: 'HarloLabs Pool' };
    if (host === 'rabidmining.com' || host.endsWith('.rabidmining.com')) {
      const sub = host.endsWith('.rabidmining.com') ? host.slice(0, -'.rabidmining.com'.length) : '';
      const coin = (sub && sub.indexOf('.') === -1 && sub !== 'pool' && sub !== 'www' && sub !== 'stratum') ? sub : '';
      if (coin) {
        return { url: 'https://pool.rabidmining.com/' + encodeURIComponent(coin) + '#mystats', label: 'Rabid Pool (' + coin.toUpperCase() + ')' };
      }
      return { url: 'https://pool.rabidmining.com/', label: 'Rabid Pool' };
    }
    if (isPrivateHost(host)) {
      const port = poolPortOf(poolURL);
      if (port >= 4331 && port <= 4337) return { url: 'http://' + host + ':4330/', label: 'HashChaser Pool' };
      if (String(webPort) === '4340' && port >= 4341 && port <= 4347) return { url: 'http://' + host + ':4340/', label: 'HashChaser Pool' };
      // Local DATUM Gateway dashboards. 23334 = Umbrel DATUM SHA-256 (:7152).
      // 23335 = DATUM BLAKE2b alternate, 23336 = Umbrel DATUM BLAKE2b used by Goldshell/CGMiner.
      // 28915 is Paperclip's upstream stratum port; a LAN gateway listening there still has the DATUM stats page on :7153.
      if (port === 23334) return { url: 'http://' + host + ':7152/', label: 'DATUM Gateway' };
      if (port === 23335 || port === 23336 || port === 28915) return { url: 'http://' + host + ':7153/', label: 'DATUM Gateway' };
      // Other LAN pool hosts (5tratumOS web UI lives on the node itself)
      return { url: 'http://' + host + '/', label: 'Local pool' };
    }
    // Never turn an unmapped stratum host (e.g. stratum.example.com) into a dead browser link.
    return { url: '', label: host, unmapped: true };
  }

  function resolveOverride(poolURL, wallet, overrides) {
    const ov = matchOverride(poolURL, overrides);
    if (!ov) return null;
    const url = applyTemplate(safeHttpUrl(ov.url_template || ov.urlTemplate || ''), stripWorker(wallet || ''));
    return safeHttpUrl(url) ? { url: url, label: String(ov.label || '').trim() || 'Custom pool' } : null;
  }

  root.HCUK_PoolLinks = {
    resolveOverride: resolveOverride,
    stripWorker: stripWorker,
    poolHostOf: poolHostOf,
    poolHostName: poolHostName,
    isPrivateHost: isPrivateHost,
    isCashAddr: isCashAddr,
    resolveActivePoolLink: resolveActivePoolLink
  };
})(typeof window !== 'undefined' ? window : globalThis);
