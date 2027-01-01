// Run: node dashboard_load_test.js
const assert = require('assert');
const fs = require('fs');
const vm = require('vm');
const path = require('path');

const src = fs.readFileSync(path.join(__dirname, 'static', 'app.js'), 'utf8');
const start = src.indexOf('let dashboardInFlight = false;');
const end = src.indexOf('\n    lastDash = d;', start);
assert(start >= 0 && end > start, 'dashboard loader not found');

// Keep the real loading code and replace only the rendering portion.
const code = src.slice(start, end) + "\n    lastDash = d;\n    rendered.push(d);\n  } catch (e) { throw e; }\n}";

const body = { textContent: '' };
const requests = [];
const rendered = [];
const ctx = {
  console: { error() {} },
  AbortController, encodeURIComponent, Number, setTimeout, clearTimeout,
  rendered,
  lastDash: null,
  dashPort: 'all',
  document: { getElementById: id => id === 'netCardBody' ? body : null },
  coinNodeName: () => 'Bitcoin Core',
  fetch(url, opts) {
    if (url === '/api/health') {
      return Promise.resolve({ ok: true, json: async () => ({ bitcoin_online: true, block_height: 982628 }) });
    }
    return new Promise((resolve, reject) => {
      requests.push({ url, resolve, reject });
      opts.signal.addEventListener('abort', () => reject(new Error('aborted')));
    });
  }
};
vm.createContext(ctx);
vm.runInContext(code, ctx);

const dashboard = (p) => ({ ok: true, json: async () => ({ node: {}, p }) });
const tick = () => new Promise(r => setImmediate(r));

(async () => {
  const first = ctx.loadDashboard();
  for (let i = 0; i < 5; i++) await ctx.loadDashboard(true);
  assert.equal(requests.length, 1, 'polling must not overlap dashboard requests');

  requests[0].reject(new Error('timeout'));
  await first;
  assert.match(body.textContent, /pool server is running/);
  assert.match(body.textContent, /982,628/);
  assert.doesNotMatch(body.textContent, /syncing/i);

  const second = ctx.loadDashboard(true);
  assert.equal(requests.length, 2, 'next poll retries');
  ctx.dashPort = 'Orbit';
  await ctx.loadDashboard();
  await ctx.loadDashboard();
  requests[1].resolve(dashboard('old'));
  await tick(); await tick();
  assert.equal(rendered.length, 0, 'response for a previous filter must not render');
  assert.equal(requests.length, 3, 'filter changes queue one follow-up');
  assert.match(requests[2].url, /port=Orbit/);
  requests[2].resolve(dashboard('new'));
  await second;
  assert.equal(rendered.length, 1);
  assert.equal(rendered[0].p, 'new');

  const html = fs.readFileSync(path.join(__dirname, 'static', 'index.html'), 'utf8');
  assert(!html.includes('Syncing Bitcoin Core epoch headers'));
  assert(!src.includes("'Syncing ' + boot.node_name"));
  assert(src.includes('sync.syncing'), 'actual node sync reporting remains');
  console.log('dashboard load tests passed');
})().catch(e => { console.error(e); process.exit(1); });
