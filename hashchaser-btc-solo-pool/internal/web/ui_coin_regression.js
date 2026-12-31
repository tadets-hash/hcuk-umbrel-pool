
const puppeteer = require('/workspace/bitaxe-ui-overhaul/node_modules/puppeteer-core');
const pages = ['dashboard','bestshares','blocks','connect','coinbase','settings'];
const expect = {
  18030: { coin: 'btc', ticker: 'BTC', tab: 'rgb(247, 147, 26)', slider: 'rgb(247, 147, 26)' },
  18040: { coin: 'bch', ticker: 'BCH', tab: 'rgb(10, 193, 142)', slider: 'rgb(10, 193, 142)' },
  18050: { coin: 'dgb', ticker: 'DGB', tab: 'rgb(0, 136, 255)', slider: 'rgb(0, 136, 255)' },
};
(async () => {
  const browser = await puppeteer.launch({ executablePath: '/usr/bin/google-chrome', headless: 'new', args: ['--no-sandbox'] });
  let failed = 0;
  for (const port of [18030, 18040, 18050]) {
    const page = await browser.newPage();
    await page.setViewport({ width: 1500, height: 1000 });
    const logs = [];
    page.on('pageerror', e => logs.push(String(e.stack || e.message)));
    page.on('console', m => { if (m.type() === 'error') logs.push(m.text()); });
    await page.goto('http://127.0.0.1:' + port + '/', { waitUntil: 'networkidle2', timeout: 45000 });
    await new Promise(r => setTimeout(r, 2500));
    const exp = expect[port];
    for (const id of pages) {
      await page.evaluate((n) => window.switchPage(n), id);
      await new Promise(r => setTimeout(r, 500));
    }
    const info = await page.evaluate(() => {
      const tab = document.querySelector('.tab.on');
      const slider = document.querySelector('.switch input:checked + .slider');
      const text = document.body.innerText;
      return {
        body: document.body.className,
        ticker: (document.getElementById('brandCoinTicker') || {}).textContent,
        tab: tab ? getComputedStyle(tab).backgroundColor : null,
        slider: slider ? getComputedStyle(slider).backgroundColor : null,
        cosmosCoin: window.HCUK_CosmosState && window.HCUK_CosmosState.coin_profile && window.HCUK_CosmosState.coin_profile.coin,
        boot: window.HCUK_BOOT_COIN && window.HCUK_BOOT_COIN.coin,
        text,
        miners: (document.getElementById('minersTableBody') || document.querySelector('#activeMinersBody') || {}).innerText || '',
        net: (document.getElementById('netCardBody') || {}).innerText || '',
      };
    });
    const problems = [];
    if (logs.length) problems.push('console: ' + logs.join(' | '));
    if (info.tab !== exp.tab) problems.push('tab ' + info.tab);
    if (info.slider !== exp.slider) problems.push('slider ' + info.slider);
    if ((info.ticker || '').trim() !== exp.ticker) problems.push('ticker ' + info.ticker);
    if (info.boot !== exp.coin) problems.push('boot ' + info.boot);
    if (exp.coin !== 'btc') {
      const main = await page.evaluate(() => {
        window.switchPage('dashboard');
        const cubeBits = document.body.innerText;
        return cubeBits;
      });
      if (/Bitcoin Core/.test(info.net) || /Bitcoin Core/.test(main)) problems.push('Bitcoin Core text on non-BTC pool');
      if (/\bbc1q/.test(main)) problems.push('bc1q on non-BTC pool');
      if (info.cosmosCoin && info.cosmosCoin !== exp.coin) problems.push('cosmos coin ' + info.cosmosCoin);
    }
    if (/Waiting for miners to connect/.test(info.text)) problems.push('miners table stuck waiting');
    console.log(port, exp.coin, problems.length ? 'FAIL ' + problems.join('; ') : 'PASS', 'cosmos=' + info.cosmosCoin, 'slider=' + info.slider, 'tab=' + info.tab);
    if (problems.length) failed++;
    await page.close();
  }
  await browser.close();
  process.exit(failed ? 1 : 0);
})().catch(e => { console.error(e); process.exit(1); });
