// Unit checks for the Cosmos Active Pool link resolver (beta.10).
const fs = require('fs');
const path = require('path');
const vm = require('vm');

const src = fs.readFileSync(path.join(__dirname, 'static', 'pool-links.js'), 'utf8');
const sandbox = { window: {}, globalThis: {} };
sandbox.globalThis = sandbox;
sandbox.window = sandbox;
vm.createContext(sandbox);
vm.runInContext(src, sandbox);
const resolve = sandbox.HCUK_PoolLinks.resolveActivePoolLink;
const loc = { protocol: 'http:', hostname: 'pool.local', port: '4330' };

let failed = 0;
function eq(name, got, wantUrl, wantLabel) {
  const url = got && got.url;
  const label = got && got.label;
  if (url !== wantUrl || (wantLabel && label !== wantLabel)) {
    failed++;
    console.error('FAIL', name, '\n  got ', JSON.stringify(got), '\n  want', wantUrl, wantLabel || '');
  } else {
    console.log('ok', name);
  }
}

const btc = 'bc1qlrecv5qqpnvqu343l9rl4gcrc3taryjvum3axm';
const cash = 'bitcoincash:qz546qaykxq68u5ysnvma5aza9fglfnnfswrw';
const bare = 'qz546qaykxq68u5ysnvma5aza9fglfnnfswrw';

eq('mineshop btc', resolve('solo.mineshop.eu:3333', btc + '.worker', false, [], loc),
  'https://solo.mineshop.eu/miner/?wallet=' + btc, 'Mineshop');
eq('mineshop bch host', resolve('bch.solo.mineshop.eu:3333', cash + '.Meissa', false, [], loc),
  'https://solo.mineshop.eu/miner/bch/?wallet=' + bare, 'Mineshop BCH');
eq('mineshop cashaddr on btc host', resolve('solo.mineshop.eu:3333', cash, false, [], loc),
  'https://solo.mineshop.eu/miner/bch/?wallet=' + bare, 'Mineshop BCH');
eq('mineshop bare cashaddr', resolve('stratum+tcp://bch.solo.mineshop.eu:3333', bare + '.Saiph', false, [], loc),
  'https://solo.mineshop.eu/miner/bch/?wallet=' + bare, 'Mineshop BCH');
eq('mineshop bch uppercase prefix', resolve('bch.solo.mineshop.eu:3333', 'BITCOINCASH:' + bare + '.Meissa', false, [], loc),
  'https://solo.mineshop.eu/miner/bch/?wallet=' + bare, 'Mineshop BCH');
eq('mineshop bch no address', resolve('bch.solo.mineshop.eu:3333', '', false, [], loc),
  'https://solo.mineshop.eu/?coin=bch', 'Mineshop BCH');

eq('paperclippool', resolve('pool.paperclippool.xyz:28915', btc + '.rig', false, [], loc),
  'https://pool.paperclip-xbt.xyz/address/#address=' + btc, 'Paperclip Pool');
eq('paperclip-xbt', resolve('pool.paperclip-xbt.xyz:28915', btc, false, [], loc),
  'https://pool.paperclip-xbt.xyz/address/#address=' + btc, 'Paperclip Pool');
eq('paperclip no address', resolve('pool.paperclippool.xyz:28915', '', false, [], loc),
  'https://pool.paperclip-xbt.xyz/address/', 'Paperclip Pool');

eq('lan datum 23334', resolve('stratum+tcp://192.168.1.20:23334', btc, false, [], loc),
  'http://192.168.1.20:7152/', 'DATUM Gateway');
eq('lan datum 23335', resolve('192.168.1.20:23335', btc, false, [], loc),
  'http://192.168.1.20:7153/', 'DATUM Gateway');
eq('lan datum 23336', resolve('stratum+tcp://10.0.0.8:23336', btc + '.Baten_Kaitos', false, [], loc),
  'http://10.0.0.8:7153/', 'DATUM Gateway');
eq('lan hashchaser 4333', resolve('192.168.1.20:4333', btc, false, [], loc),
  'http://192.168.1.20:4330/', 'HashChaser Pool');
eq('lan other stays root', resolve('192.168.1.20:3333', btc, false, [], loc),
  'http://192.168.1.20/', 'Local pool');
eq('lan no port stays root', resolve('192.168.1.20', btc, false, [], loc),
  'http://192.168.1.20/', 'Local pool');

const overrides = [
  { pool_host: '192.168.1.20', url_template: 'https://pool.paperclip-xbt.xyz/address/#address={address}', label: 'Paperclip Pool' },
  { pool_host: '192.168.1.20:23334', url_template: 'http://192.168.1.20:7152/', label: 'DATUM SHA' }
];
eq('override host match', resolve('stratum+tcp://192.168.1.20:23336', btc + '.Baten_Kaitos', false, overrides, loc),
  'https://pool.paperclip-xbt.xyz/address/#address=' + btc, 'Paperclip Pool');
eq('override exact host:port wins', resolve('192.168.1.20:23334', btc, false, overrides, loc),
  'http://192.168.1.20:7152/', 'DATUM SHA');

eq('harlolabs eu builtin', resolve('stratum+tcp://eu.harlolabs.com:3334', btc + '.Maia', false, [], loc),
  'https://pool.harlolabs.com/myaccount/workers', 'HarloLabs Pool');
eq('harlolabs custom override wins', resolve('eu.harlolabs.com:3334', btc, false,
  [{ pool_host: 'eu.harlolabs.com', url_template: 'https://custom.harlo.example/{address}', label: 'Custom Harlo' }], loc),
  'https://custom.harlo.example/' + btc, 'Custom Harlo');

eq('directpool unchanged', resolve('stratum.directpool.io:3333', btc, false, [], loc),
  'https://directpool.io/address/' + btc + '/', 'DirectPool');
eq('on this pool unchanged', resolve('', btc, true, overrides, loc),
  'http://pool.local:4330/', 'HashChaser Pool');

eq('rabidmining z0', resolve('stratum+tcp://z0.rabidmining.com:3333', btc + '.CYD01', false, [], loc),
  'https://pool.rabidmining.com/z0#mystats', 'Rabid Pool (Z0)');
eq('rabidmining btc', resolve('btc.rabidmining.com:3333', btc, false, [], loc),
  'https://pool.rabidmining.com/btc#mystats', 'Rabid Pool (BTC)');
eq('rabidmining root', resolve('pool.rabidmining.com:3333', btc, false, [], loc),
  'https://pool.rabidmining.com/', 'Rabid Pool');
const unk = resolve('stratum.unknown-pool.example:3333', btc, false, [], loc);
eq('unknown stratum host not dead link', unk, '', 'stratum.unknown-pool.example');
if (!unk || !unk.unmapped) {
  failed++;
  console.error('FAIL unknown host unmapped flag', unk);
}

if (failed) {
  console.error(failed + ' failed');
  process.exit(1);
}
console.log('all pool link checks passed');
