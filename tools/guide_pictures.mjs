// Takes the pictures for the guide: node tools/guide_pictures.mjs ADDRESS DATA_FOLDER OUT_FOLDER
// ADDRESS is a running program with made-up examples in DATA_FOLDER, and a copy
// of them in its folder "Put exports here". VAULT names a made-up vault. Needs
// Playwright; CHROMIUM may name the browser to use. The folder names on the
// screen are changed to how they look on Windows.
import { createRequire } from 'node:module';
const { chromium } = createRequire(process.env.PLAYWRIGHT_FROM || import.meta.url)('playwright');
const [address, data, out] = process.argv.slice(2);
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM, args: ['--no-sandbox'] });
const p = await (await browser.newContext({ viewport: { width: 1120, height: 700 }, deviceScaleFactor: 1.5 })).newPage();
p.setDefaultTimeout(8000);
await p.goto(address);
await p.waitForFunction(() => document.querySelector('#exports').value);
const windows = () => p.evaluate(data => {
  const here = 'C:\\Users\\you\\Documents\\Life Archive Importer', vault = 'C:\\Users\\you\\Documents\\My vault';
  const change = s => s.replace(/\/[^,“”]*/g, all => all.startsWith(data) ? here + all.slice(data.length).replaceAll('/', '\\') : all.startsWith('/tmp/') ? vault + all.replace(/^\/tmp\/[^/]*\/[^/.]*/, '').replaceAll('/', '\\') : all);
  const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  while (walk.nextNode()) if (walk.currentNode.data.includes('/tmp/')) walk.currentNode.data = change(walk.currentNode.data);
  for (const e of document.querySelectorAll('input')) if (e.value.includes('/tmp/')) { e.dataset.was = e.value; e.value = change(e.value); }
}, data);
const back = () => p.evaluate(() => { for (const e of document.querySelectorAll('input')) if (e.dataset.was) { e.value = e.dataset.was; delete e.dataset.was; } });
async function picture(name, where) {
  await windows();
  await p.mouse.move(0, 0);
  await p.waitForTimeout(400);
  await (where ? p.locator(where) : p).screenshot({ path: `${out}/${name}.png` });
  await back();
}
const preview = () => p.waitForSelector('#preview:not([hidden])');
const pick = async name => { await p.click(`.item:has-text("${name}") button`); await p.waitForFunction(n => document.querySelector('#chat h2')?.textContent.includes(n), name); };

await picture('start', '#start');
await p.click('#start summary');
await picture('choices', '#start details');
await p.check('#copy');
await p.click('#example');
await preview();
await pick('Study plan');
await picture('preview');
await p.click('.tabs button:nth-child(2)');
await picture('note');
await p.fill('#find', 'bao cao');
await p.waitForFunction(() => document.querySelector('.found'));
await p.click('.item button');
await p.waitForSelector('.said');
await picture('search');
await p.fill('#find', '');
await p.waitForFunction(() => !document.querySelector('.found'));
await pick('Photos 2026-12');
await p.waitForSelector('img.photo');
await picture('photos');
await p.click('#write');
await p.waitForSelector('#done:not([hidden])');
await picture('done', '#done');
await p.click('#again');
await p.waitForSelector('#last:not([hidden])').catch(() => { });
await p.check('input[value=vault]');
await p.fill('#vault', process.env.VAULT);
await p.click('#look');
await preview();
await p.click('#write');
await p.waitForSelector('#sure[open]');
await picture('vault', '#sure');
await browser.close();
