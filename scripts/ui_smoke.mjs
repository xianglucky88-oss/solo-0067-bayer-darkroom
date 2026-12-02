// UI smoke test: loads the real index.html in jsdom, imports the real
// mosaic-app controller, stubs fetch to the live server, and drives the
// operator workflow by clicking the actual buttons. Run:
//   node scripts/ui_smoke.mjs [base-url]
// Requires `npm install jsdom` in /tmp/uismoke (see task notes); the harness
// imports jsdom by absolute path so the project itself stays dependency-free.
import { pathToFileURL } from 'node:url';
import { readFile } from 'node:fs/promises';

const BASE = process.argv[2] || 'http://127.0.0.1:8167';
const JSDOM_PATH = '/tmp/uismoke/node_modules/jsdom/lib/api.js';

const jsdomPkg = await import(JSDOM_PATH);
const { JSDOM } = jsdomPkg.default || jsdomPkg;

const html = await readFile(new URL('../internal/workbench/ui/index.html', import.meta.url), 'utf8');
const dom = new JSDOM(html, { url: BASE + '/', pretendToBeVisual: true });
const { window } = dom;

// jsdom lacks a 2D canvas; the histogram renderer only draws in real browsers.
window.HTMLCanvasElement.prototype.getContext = function () {
  return new Proxy({}, {
    get(_t, prop) {
      if (prop === 'canvas') return this;
      return () => {};
    },
    set() { return true; },
  });
};

globalThis.window = window;
globalThis.document = window.document;
globalThis.HTMLElement = window.HTMLElement;
globalThis.Node = window.Node;

const realFetch = globalThis.fetch.bind(globalThis);
globalThis.fetch = (input, init) => {
  const url = typeof input === 'string' ? new URL(input, BASE).href : input;
  return realFetch(url, init);
};

const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));
async function waitFor(label, predicate, timeout = 20000) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    try {
      if (predicate()) return true;
    } catch { /* DOM mid-render */ }
    await sleep(100);
  }
  console.error(`TIMEOUT waiting for: ${label}`);
  return false;
}

const results = [];
function check(name, ok, detail = '') {
  results.push({ name, ok, detail });
  console.log(`${ok ? 'PASS' : 'FAIL'}  ${name}${detail ? `  -- ${detail}` : ''}`);
}

// Import the controller after globals are in place.
await import(pathToFileURL('/workspace/internal/workbench/ui/mosaic/mosaic-app.js').href);
await sleep(200);

const $ = id => window.document.getElementById(id);
const click = id => $(id).click();
const text = id => $(id)?.textContent || '';

// 1. Switch to the mosaic tab -> auto-creates a session.
click('tab-mosaic');
check('tab switch reveals mosaic panel', !$('mode-mosaic').hidden);
check('auto-create session renders', await waitFor('empty session render', () => text('m-output').includes('尚未创建') === false && $('m-strip-count').textContent === '0'));
await sleep(300);

// 2. Load acceptance scenario round 1 -> ambiguous C with candidate actions.
click('m-demo1');
check('round1 ambiguous banner', await waitFor('ambiguous banner', () => text('m-output').includes('多种落位')));
check('strip table lists C', text('m-strip-table').includes('strip-c'));
check('C shows two plausible candidates', await waitFor('candidate y=412 controls', () => text('m-strip-table').includes('y=412')));
check('issue card offers manual pin', text('m-output').includes('人工采用 y=400'));
check('demo2 button enabled after round1', !$('m-demo2').disabled);

// 3. Supplement round 2 -> ready.
click('m-demo2');
check('round2 ready banner', await waitFor('ready banner', () => text('m-output').includes('落位全部唯一')));
check('demo2 disabled after supplement', await waitFor('demo2 disabled', () => $('m-demo2').disabled));
check('all strips shown', ['strip-a', 'strip-b', 'strip-c', 'strip-d', 'strip-e'].every(s => text('m-strip-table').includes(s)));

// 4. Build via the UI button (async + polling) -> delivery card + preview URL.
click('m-build');
check('build completes and delivery card renders',
  await waitFor('delivery card', () => text('m-output').includes('第 1 版交付') && text('m-output').includes('下载线性 16 位 PNG'), 60000));
await sleep(500);
const img = $('m-output').querySelector('img.delivery-preview img, .delivery-preview img');
check('preview image element has server URL', !!img && img.src.includes('/deliveries/1/preview.png'), img?.src);
if (img?.src) {
  const r = await realFetch(img.src);
  const buf = Buffer.from(await r.arrayBuffer());
  check('preview URL serves PNG', r.ok && buf.slice(0, 8).equals(Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])));
}
const linearLink = [...$('m-output').querySelectorAll('a')].find(a => a.download.includes('linear16'));
check('linear download link present with download name', !!linearLink && linearLink.href.includes('/linear.png'), linearLink?.href);

// 5. Point provenance query.
$('m-point-x').value = '500';
$('m-point-y').value = '210';
click('m-point-query');
check('point query shows two sources', await waitFor('provenance result', () => text('m-point-result').includes('strip-a') && text('m-point-result').includes('strip-b')));
check('point query reports agreement', text('m-point-result').includes('码值一致'));

// 6. Settings form values were synced from the delivered session.
check('settings synced (RGGB/bilinear)', $('m-pattern').value === 'RGGB' && $('m-method').value === 'bilinear');

const failed = results.filter(r => !r.ok);
console.log(`\nUI SMOKE: ${results.length - failed.length}/${results.length} passed`);
process.exit(failed.length ? 1 : 0);
