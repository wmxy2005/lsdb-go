import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { existsSync } from 'node:fs';
import { mkdtemp, readFile, rm } from 'node:fs/promises';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import { basename, join, resolve } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { gzipSync } from 'node:zlib';

const dist = fileURLToPath(new URL('../dist/', import.meta.url));
const zh = JSON.parse(await readFile(new URL('../src/locales/zh-CN.json', import.meta.url), 'utf8'));
const en = JSON.parse(await readFile(new URL('../src/locales/en-US.json', import.meta.url), 'utf8'));
const browserPath = [
  process.env.LSDB_TEST_BROWSER,
  'C:/Program Files/Google/Chrome/Application/chrome.exe',
  'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
  '/usr/bin/chromium', '/usr/bin/chromium-browser', '/usr/bin/google-chrome',
].find((path) => path && existsSync(path));

test('production entry stays below 500 KB and defers motion and English', async () => {
  const html = await readFile(join(dist, 'index.html'), 'utf8');
  const entry = html.match(/<script[^>]+src="([^"]+)"/)[1];
  const preloads = [...html.matchAll(/<link rel="modulepreload"[^>]+href="([^"]+)"/g)].map((match) => match[1]);
  assert(!preloads.some((path) => /motion-vendor|chart-vendor|player-vendor|photoswipe-vendor|en-US/.test(path)));
  const code = await readFile(join(dist, entry));
  assert(code.length < 500_000, `entry grew to ${code.length} bytes`);
  const initialScripts = await Promise.all([entry, ...preloads].map((path) => readFile(join(dist, path))));
  const compressedSize = initialScripts.reduce((size, script) => size + gzipSync(script).length, 0);
  assert(compressedSize < 240_000, `initial JS grew to ${compressedSize} gzip bytes`);
});

// Use an isolated browser profile and a local fixture server; no live backend,
// installed browser automation package, or personal browser data is needed.
test('priority interactions in a production browser', { skip: !browserPath, timeout: 60_000 }, async (t) => {
  const state = { authenticated: true, failItems: true, failFavorite: false, favorite: false, delayFavorite: false, overlapFavorite: null, holdCover: null, holdReferenceSave: false, releaseReferenceSave: null, detailVideo: false, requests: [], aborted: 0, abortedPaths: [] };
  const timers = new Set();
  const item = (id) => ({ id, name: 'ABC-123', title: id === 1 ? 'Preview fixture' : `Fresh page ${id}`,
    base: 'video', category: 'example', thumbnail: 'preview.svg', thumbnailW: 320, thumbnailH: 180,
    roll: 'preview.mp4', isFavi: state.favorite, tagList: [{ type: 'tag', name: 'tag-fixture', tagIndex: 0 }],
  });
  const server = createServer(async (req, res) => {
    const url = new URL(req.url, 'http://localhost');
    state.requests.push(url.pathname + url.search);
    res.setHeader('Cache-Control', 'no-store');
    const json = (data) => {
      res.setHeader('Content-Type', 'application/json');
      res.end(JSON.stringify({ success: true, data }));
    };
    if (url.pathname === '/api/auth/current') return json(state.authenticated ? { id: 1, username: 'browser-test' } : {});
    if (url.pathname === '/api/config') return json({ cmdSkipAuth: false });
    if (url.pathname === '/api/stats/visits') return json({ kinds: { keyword: [], base: [], category: [], subcategory: [], tag: [], item: [] }, users: [] });
    if (url.pathname === '/api/stats/logs') return json({ list: [], total: 0, page: 1, pageSize: 20, pages: 0 });
    if (/^\/api\/items\/\d+\/favorite$/.test(url.pathname)) {
      if (state.failFavorite) return res.destroy();
      const respond = () => { state.favorite = req.method === 'POST'; json('ok'); };
      if (!state.delayFavorite) return respond();
      const timer = setTimeout(() => { timers.delete(timer); respond(); }, 250);
      timers.add(timer);
      return;
    }
    if (/^\/api\/items\/\d+$/.test(url.pathname)) {
      const detail = item(Number(url.pathname.split('/').at(-1)));
      if (state.detailVideo) detail.trailer = 'preview.mp4';
      return json(detail);
    }
    if (url.pathname === '/api/items-match/folder-stats') {
      let body = '';
      for await (const chunk of req) body += chunk;
      return json({ folder: JSON.parse(body).folder, filesInside: 1, modifiedAt: null, warnings: [] });
    }
    if (/^\/api\/items-reference\/\d+$/.test(url.pathname) && req.method === 'PUT' && state.holdReferenceSave) {
      state.releaseReferenceSave = () => {
        state.releaseReferenceSave = null;
        res.setHeader('Content-Type', 'application/json');
        res.end(JSON.stringify({ success: false, message: 'api unreachable' }));
      };
      return;
    }
    if (url.pathname === '/api/settings/items-match') return json({ paths: ['D:/media'] });
    if (url.pathname === '/api/items-match' || url.pathname === '/api/items-reference') {
      const page = Number(url.searchParams.get('page') || 1);
      const matching = url.pathname === '/api/items-match';
      const label = `${matching ? 'match' : 'reference'}-page-${page}`;
      const record = matching ? { id: page, itemId: page, folder: label, filesInside: 1, modifiedAt: null, item: { ...item(page), title: label, thumbnail: page === 3 ? 'slow-cover.svg' : 'preview.svg' } }
        : { item_id: page, reference_id: 100 + page, item: { ...item(page), title: label, thumbnail: page === 3 ? 'slow-cover.svg' : 'preview.svg' }, reference_item: { ...item(100 + page), title: 'Target' } };
      const respond = () => json({ list: [record], total: 60, page, pageSize: 20 });
      if (page !== 2) return respond();
      res.on('close', () => { if (!res.writableEnded) state.abortedPaths.push(url.pathname); });
      const timer = setTimeout(() => { timers.delete(timer); if (!res.destroyed) respond(); }, 1500);
      timers.add(timer);
      return;
    }
    if (url.pathname === '/api/items') {
      if (state.failItems) return res.destroy();
      const page = Number(url.searchParams.get('page') || 1);
      const favoritesOnly = url.searchParams.get('favi') === 'true';
      const empty = favoritesOnly && !state.favorite;
      const overlap = url.searchParams.get('keyword') === 'overlap';
      const snapshot = overlap ? item(page) : null;
      if (overlap) state.overlapFavorite = snapshot.isFavi;
      const respond = () => json({
        current: page, page, pageSize: 20, pages: empty ? 0 : 3, total: empty ? 0 : 3, favi: favoritesOnly,
        tag: url.searchParams.get('tag') ? [url.searchParams.get('tag')] : [],
        list: empty ? [] : [snapshot ?? item(page)],
      });
      if (overlap) {
        const timer = setTimeout(() => { timers.delete(timer); if (!res.destroyed) respond(); }, 500);
        timers.add(timer);
        return;
      }
      if (page !== 2) return respond();
      res.on('close', () => { if (!res.writableEnded) state.aborted++; });
      const timer = setTimeout(() => { timers.delete(timer); if (!res.destroyed) respond(); }, 1500);
      timers.add(timer);
      return;
    }
    if (url.pathname === '/api/resource') {
      if (url.searchParams.get('filename') === 'preview.mp4') { res.statusCode = 404; return res.end(); }
      const sendSvg = () => {
        if (res.destroyed || res.writableEnded) return;
        res.setHeader('Content-Type', 'image/svg+xml');
        res.end('<svg xmlns="http://www.w3.org/2000/svg" width="320" height="180"><rect width="320" height="180" fill="#aaa"/></svg>');
      };
      if (url.searchParams.get('filename') === 'slow-cover.svg' && state.holdCover) {
        state.holdCover.push(sendSvg);
        return;
      }
      return sendSvg();
    }
    if (url.pathname.startsWith('/api/')) return json({});
    const path = url.pathname.startsWith('/assets/') ? join(dist, 'assets', basename(url.pathname)) : join(dist, 'index.html');
    try {
      const body = await readFile(path);
      res.setHeader('Content-Type', path.endsWith('.js') ? 'text/javascript' : path.endsWith('.css') ? 'text/css' : 'text/html');
      res.end(body);
    } catch { res.statusCode = 404; res.end(); }
  });
  await new Promise((done) => server.listen(0, '127.0.0.1', done));
  const origin = `http://127.0.0.1:${server.address().port}`;
  const profile = await mkdtemp(join(tmpdir(), 'lsdb-frontend-test-'));
  const browser = spawn(browserPath, [
    '--headless=new', '--no-sandbox', '--no-first-run', '--no-default-browser-check', '--disable-background-networking',
    '--disable-extensions', '--remote-debugging-port=0', `--user-data-dir=${profile}`, '--window-size=1280,900', 'about:blank',
  ], { windowsHide: true, stdio: ['ignore', 'ignore', 'pipe'] });
  let socket;
  let client;
  try {
    const endpoint = await new Promise((done, reject) => {
      const timeout = setTimeout(() => reject(new Error('browser debugging endpoint did not start')), 15_000);
      let output = '';
      browser.on('error', (error) => { clearTimeout(timeout); reject(error); });
      browser.stderr.on('data', (chunk) => {
        output += chunk;
        const match = output.match(/DevTools listening on (ws:\/\/\S+)/);
        if (match) { clearTimeout(timeout); done(match[1]); }
      });
    });
    socket = new WebSocket(endpoint);
    await new Promise((done, reject) => { socket.addEventListener('open', done, { once: true }); socket.addEventListener('error', reject, { once: true }); });
    let nextId = 0;
    const pending = new Map();
    const exceptions = [];
    socket.addEventListener('message', ({ data }) => {
      const message = JSON.parse(data);
      if (message.method === 'Runtime.exceptionThrown') exceptions.push(message.params.exceptionDetails);
      const task = pending.get(message.id);
      if (!task) return;
      pending.delete(message.id);
      clearTimeout(task.timeout);
      if (message.error) task.reject(new Error(message.error.message)); else task.done(message.result);
    });
    client = (method, params = {}, sessionId) => new Promise((done, reject) => {
      const id = ++nextId;
      const timeout = setTimeout(() => { pending.delete(id); reject(new Error(`${method} timed out`)); }, 8000);
      pending.set(id, { done, reject, timeout });
      socket.send(JSON.stringify({ id, method, params, sessionId }));
    });
    const { targetId } = await client('Target.createTarget', { url: 'about:blank' });
    const { sessionId } = await client('Target.attachToTarget', { targetId, flatten: true });
    const send = (method, params) => client(method, params, sessionId);
    await send('Runtime.enable');
    await send('Page.enable');
    const { identifier: localeScript } = await send('Page.addScriptToEvaluateOnNewDocument', { source: "localStorage.setItem('lsdb-locale','zh-CN');" });
    await send('Network.setCookie', { name: 'lsdb_token', value: 'test', url: origin });
    const evaluate = async (expression) => {
      const result = await send('Runtime.evaluate', { expression, returnByValue: true, awaitPromise: true });
      assert(!result.exceptionDetails, JSON.stringify(result.exceptionDetails));
      return result.result.value;
    };
    const waitFor = async (expression) => {
      for (let i = 0; i < 100; i++) { if (await evaluate(`Boolean(${expression})`)) return; await delay(50); }
      throw new Error(`timed out waiting for ${expression}\n${await evaluate('document.body.innerText')}`);
    };
    const click = async (selector) => {
      await waitFor(`document.querySelector(${JSON.stringify(selector)})?.getBoundingClientRect().width > 0`);
      const point = await evaluate(`(() => { const e=document.querySelector(${JSON.stringify(selector)}); e.scrollIntoView({block:'center'}); const r=e.getBoundingClientRect(); return {x:r.x+r.width/2,y:r.y+r.height/2}; })()`);
      await send('Input.dispatchMouseEvent', { type: 'mouseMoved', ...point });
      await send('Input.dispatchMouseEvent', { type: 'mousePressed', button: 'left', clickCount: 1, ...point });
      await send('Input.dispatchMouseEvent', { type: 'mouseReleased', button: 'left', clickCount: 1, ...point });
    };
    const favorite = 'button[aria-pressed]';
    const move = async (preview) => {
      const point = preview ? await evaluate("(() => { const r = document.querySelector('.thumbnail__link').getBoundingClientRect(); return {x:r.x+r.width/2,y:r.y+20}; })()") : { x: 1, y: 1 };
      await send('Input.dispatchMouseEvent', { type: 'mouseMoved', ...point });
    };
    await send('Page.navigate', { url: `${origin}/items` });

    await t.test('a network error exits loading and retry restores the list without tracking again', async () => {
      await waitFor(`document.body.innerText.includes(${JSON.stringify(zh.toast.apiUnreachable)})`);
      const count = state.requests.length;
      await evaluate(`[...document.querySelectorAll('button')].find(b=>b.textContent===${JSON.stringify(zh.common.retry)}).click()`);
      await waitFor(`document.body.innerText.includes(${JSON.stringify(zh.toast.apiUnreachable)})`);
      assert(state.requests.slice(count).some((path) => path.startsWith('/api/items?')));
      state.failItems = false;
      await evaluate(`[...document.querySelectorAll('button')].find(b=>b.textContent===${JSON.stringify(zh.common.retry)}).click()`);
      await waitFor("document.body.innerText.includes('Preview fixture')");
      const lastRequest = state.requests.filter((path) => path.startsWith('/api/items?')).at(-1);
      assert(new URL(lastRequest, origin).searchParams.get('noTrack') === '1');
    });
    await t.test('Chinese first load defers the English and motion chunks', async () => {
      assert(!state.requests.some((path) => /\/assets\/(en-US|motion-vendor)-/.test(path)));
      assert.equal(await evaluate('document.documentElement.lang'), 'zh-CN');
    });
    await t.test('card and list favorites recover after network failures and can be retried', async () => {
      for (const list of [false, true]) {
        if (list) {
          await click('button[role=tab]:has(svg.lucide-list)');
          await waitFor("!document.querySelector('.thumbnail__link')");
        }
        state.failFavorite = true;
        const count = state.requests.length;
        await click(favorite);
        await waitFor(`document.querySelector(${JSON.stringify(favorite)}) && !document.querySelector(${JSON.stringify(favorite)}).disabled`);
        assert(state.requests.slice(count).some((path) => path.endsWith('/favorite')));
        state.failFavorite = false;
        await click(favorite);
        await waitFor(`document.querySelector(${JSON.stringify(favorite)}).getAttribute('aria-pressed') === '${!list}'`);
        assert.equal(state.favorite, !list);
      }
    });
    const viewTab = (view) => `button[role=tab]:has(svg.lucide-${view === 'card' ? 'layout-grid' : 'list'})`;
    const indicatorAligned = (selector) => `(() => { const tab=document.querySelector(${JSON.stringify(selector)}); if (!tab || tab.dataset.state!=='active') return false; const indicator=tab.closest('[role=tablist]').querySelector('[data-slot=tabs-indicator]'); if (!indicator || getComputedStyle(indicator).opacity!=='1') return false; const a=tab.getBoundingClientRect(),b=indicator.getBoundingClientRect(); return Math.abs(a.x-b.x)<0.5 && Math.abs(a.y-b.y)<0.5 && Math.abs(a.width-b.width)<0.5 && Math.abs(a.height-b.height)<0.5; })()`;
    await t.test('tabs preserve keyboard navigation and slide the selected background through intermediate positions', async () => {
      await waitFor(indicatorAligned(viewTab('list')));
      const from = await evaluate("document.querySelector('button[role=tab]:has(svg.lucide-list)').getBoundingClientRect().x");
      await evaluate("window.tabSamples=[]; window.captureTabs=true; const capture=()=>{if(!window.captureTabs)return;window.tabSamples.push(document.querySelector('button[role=tab]:has(svg.lucide-list)').closest('[role=tablist]').querySelector('[data-slot=tabs-indicator]').getBoundingClientRect().x);requestAnimationFrame(capture)}; requestAnimationFrame(capture)");
      await evaluate("document.querySelector('button[role=tab]:has(svg.lucide-list)').focus()");
      await send('Input.dispatchKeyEvent', { type: 'keyDown', key: 'ArrowLeft', code: 'ArrowLeft', windowsVirtualKeyCode: 37 });
      await send('Input.dispatchKeyEvent', { type: 'keyUp', key: 'ArrowLeft', code: 'ArrowLeft', windowsVirtualKeyCode: 37 });
      await waitFor("document.querySelector('.thumbnail__link') && document.querySelector('button[role=tab]:has(svg.lucide-layout-grid)').dataset.state==='active'");
      await waitFor(indicatorAligned(viewTab('card')));
      await evaluate('window.captureTabs=false');
      const to = await evaluate("document.querySelector('button[role=tab]:has(svg.lucide-layout-grid)').getBoundingClientRect().x");
      const samples = await evaluate('window.tabSamples');
      assert(samples.some((x) => x > Math.min(from, to) + 1 && x < Math.max(from, to) - 1), `no sliding positions between ${from} and ${to}: ${samples}`);
      assert.notEqual(await evaluate("getComputedStyle(document.querySelector('button[role=tab]:has(svg.lucide-layout-grid)').closest('[role=tablist]').querySelector('[data-slot=tabs-indicator]')).backgroundColor"), 'rgba(0, 0, 0, 0)');
    });
    await t.test('preview stays unloaded until hover and preserves the image when play rejects', async () => {
      assert.equal(await evaluate("document.querySelector('video').getAttribute('src')"), null);
      assert(!state.requests.some((path) => path.includes('preview.mp4')));
      await evaluate("window.nativePlay = HTMLMediaElement.prototype.play; HTMLMediaElement.prototype.play = function(){return Promise.reject(new DOMException('blocked','NotAllowedError'));}");
      await move(true);
      await waitFor("document.querySelector('video').getAttribute('src')?.includes('preview.mp4')");
      assert.equal(await evaluate("document.querySelector('.thumbnail__image-hovered') !== null"), false);
      await move(false);
    });
    await t.test('hover exit ignores late playback completion and a later hover still works', async () => {
      await evaluate("HTMLMediaElement.prototype.play = function(){return new Promise(resolve=>window.finishPlay=resolve);}");
      await move(true);
      await waitFor("typeof window.finishPlay === 'function'");
      await move(false);
      await evaluate('window.finishPlay()');
      assert.equal(await evaluate("document.querySelector('.thumbnail__image-hovered') !== null"), false);
      await evaluate('HTMLMediaElement.prototype.play = function(){return Promise.resolve();}');
      await move(true);
      await waitFor("document.querySelector('.thumbnail__image-hovered') !== null");
      await move(false);
      await waitFor("!document.querySelector('.thumbnail__image-hovered')");
      await evaluate('HTMLMediaElement.prototype.play = window.nativePlay');
    });
    await t.test('touch can cancel pending playback and toggle preview without opening the detail page', async () => {
      await send('Emulation.setDeviceMetricsOverride', { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
      await send('Emulation.setTouchEmulationEnabled', { enabled: true });
      await waitFor("matchMedia('(hover: none)').matches");
      await evaluate("window.touchStarts=0; HTMLMediaElement.prototype.play = function(){ window.touchStarts++; return new Promise(resolve=>window.finishTouch=resolve); }");
      const touch = async () => {
        const point = await evaluate("(() => { const e=document.querySelector('.thumbnail__link'); e.scrollIntoView({block:'center'}); const r=e.getBoundingClientRect(); return {x:r.x+r.width/2,y:r.y+20}; })()");
        await send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [point] });
        await send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
      };
      await touch();
      await waitFor('window.touchStarts === 1');
      await touch();
      await evaluate('window.finishTouch()');
      assert.equal(await evaluate("document.querySelector('.thumbnail__image-hovered') !== null"), false);
      assert.equal(await evaluate('location.pathname'), '/items');
      await evaluate('HTMLMediaElement.prototype.play = function(){return Promise.resolve();}');
      await touch();
      await waitFor("document.querySelector('.thumbnail__image-hovered') !== null");
      await touch();
      await waitFor("!document.querySelector('.thumbnail__image-hovered')");
      await evaluate('HTMLMediaElement.prototype.play = window.nativePlay');
      await send('Emulation.setTouchEmulationEnabled', { enabled: false });
      await send('Emulation.clearDeviceMetricsOverride');
    });
    await t.test('English loads on selection and switching back keeps Chinese available', async () => {
      for (const [label, language] of [[zh.layout.language.en, 'en-US'], [en.layout.language.zh, 'zh-CN']]) {
        const toggleLabel = language === 'en-US' ? zh.layout.language.toggle : en.layout.language.toggle;
        await click(`button[aria-label="${toggleLabel}"]`);
        await waitFor("document.querySelector('[role=menuitem]') !== null");
        await evaluate(`[...document.querySelectorAll('[role=menuitem]')].find(e=>e.textContent.includes(${JSON.stringify(label)})).click()`);
        await waitFor(`document.documentElement.lang === ${JSON.stringify(language)}`);
      }
      assert(state.requests.some((path) => /\/assets\/en-US-/.test(path)));
    });
    await t.test('navigating past a slow list cancels it and keeps the latest result', async () => {
      const navigate = (page) => evaluate(`history.pushState({key:'test-${page}',idx:${page}},'','/items?page=${page}'); dispatchEvent(new PopStateEvent('popstate',{state:history.state}));`);
      await navigate(2);
      for (let i = 0; i < 100 && !state.requests.some((path) => /[?&]page=2(?:&|$)/.test(path)); i++) await delay(20);
      assert(state.requests.some((path) => /[?&]page=2(?:&|$)/.test(path)));
      await navigate(3);
      await waitFor("document.body.innerText.includes('Fresh page 3')");
      for (let i = 0; i < 100 && !state.aborted; i++) await delay(20);
      assert(state.aborted > 0, 'slow request was not cancelled');
      await delay(1600);
      assert.equal(await evaluate("document.body.innerText.includes('Fresh page 2')"), false);
      assert.equal(await evaluate("document.body.innerText.includes('Fresh page 3')"), true);
    });
    await t.test('browser back restores cached results without fetching or preloading preview video', async () => {
      const count = state.requests.filter((path) => path.startsWith('/api/items?')).length;
      await evaluate('history.go(-2)');
      await waitFor("document.body.innerText.includes('Preview fixture')");
      assert.equal(state.requests.filter((path) => path.startsWith('/api/items?')).length, count,
        JSON.stringify({ requests: state.requests.filter((path) => path.startsWith('/api/items?')), cache: await evaluate("Object.fromEntries(Object.entries(sessionStorage).filter(([key])=>key.startsWith('lsdb-items-search:')))") }));
      assert.equal(await evaluate("document.querySelector('video').getAttribute('src')"), null);
    });
    await t.test('a persisted English preference is translated on the first render after reload', async () => {
      await send('Page.removeScriptToEvaluateOnNewDocument', { identifier: localeScript });
      await evaluate("localStorage.setItem('lsdb-locale','en-US')");
      await send('Page.reload');
      await waitFor(`document.documentElement.lang === 'en-US' && document.body.innerText.includes(${JSON.stringify(en.nav.items)}) && document.body.innerText.includes('Preview fixture')`);
      assert.equal(await evaluate("document.body.innerText.includes('items.resultCount')"), false);
    });
    await t.test('favorites follow refreshed data and detail changes update the restored list', async () => {
      state.favorite = false;
      await send('Page.navigate', { url: `${origin}/items?keyword=medium-start` });
      await waitFor(`document.body.innerText.includes('Preview fixture') && document.querySelector(${JSON.stringify(favorite)})?.getAttribute('aria-pressed') === 'false'`);
      await click(favorite);
      await waitFor(`document.querySelector(${JSON.stringify(favorite)})?.getAttribute('aria-pressed') === 'true'`);
      await evaluate("document.querySelector('a[href=\"/items/1\"]').click()");
      await waitFor(`location.pathname === '/items/1' && document.querySelector(${JSON.stringify(favorite)})?.getAttribute('aria-pressed') === 'true'`);
      await click(favorite);
      await waitFor(`document.querySelector(${JSON.stringify(favorite)})?.getAttribute('aria-pressed') === 'false'`);
      const count = state.requests.filter((path) => path.startsWith('/api/items?')).length;
      await evaluate('history.back()');
      await waitFor(`location.pathname === '/items' && document.querySelector('.thumbnail__link') && document.querySelector(${JSON.stringify(favorite)})?.getAttribute('aria-pressed') === 'false'`);
      assert.equal(state.requests.filter((path) => path.startsWith('/api/items?')).length, count);
      state.favorite = true;
      await evaluate("history.pushState({key:'favorite-refresh',idx:1},'','/items?keyword=refresh'); dispatchEvent(new PopStateEvent('popstate',{state:history.state}));");
      await waitFor(`location.search.includes('refresh') && document.querySelector(${JSON.stringify(favorite)})?.getAttribute('aria-pressed') === 'true'`);
    });
    await t.test('removing a favorite refreshes favorites-only membership and totals', async () => {
      state.favorite = true;
      await send('Page.navigate', { url: `${origin}/items?favi=true` });
      await waitFor(`document.querySelector(${JSON.stringify(favorite)})?.getAttribute('aria-pressed') === 'true'`);
      await click(favorite);
      await waitFor(`document.body.innerText.includes(${JSON.stringify(en.items.empty.title)}) && !document.querySelector(${JSON.stringify(favorite)})`);
      assert.equal(state.favorite, false);
    });
    await t.test('tags are keyboard links and pagination shows the summary, card and row skeletons', async () => {
      await send('Page.navigate', { url: `${origin}/items` });
      await waitFor("document.querySelector('.thumbnail__link') && document.querySelector('a[href*=\"tag=tag-fixture\"]')");
      await evaluate("document.querySelector('a[href*=\"tag=tag-fixture\"]').focus()");
      assert.equal(await evaluate('document.activeElement.tagName'), 'A');
      await send('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13 });
      await send('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13 });
      await waitFor("new URLSearchParams(location.search).get('tag') === 'tag-fixture' && document.querySelector('.thumbnail__link') && !document.querySelector('[aria-busy=true]')");
      const pageButton = (page) => `button[aria-label="${en.items.pagination.gotoPage.replace('{{page}}', String(page))}"]`;
      const paginationStyle = () => evaluate(`(() => { const r=document.querySelector(${JSON.stringify(pageButton(2))}).getBoundingClientRect(); const s=getComputedStyle(document.querySelector(${JSON.stringify(pageButton(2))})); return {width:Math.round(r.width*100)/100,height:Math.round(r.height*100)/100,fontSize:s.fontSize,borderRadius:s.borderRadius}; })()`);
      for (const list of [false, true]) {
        if (list) await click('button[role=tab]:has(svg.lucide-list)');
        const style = await paginationStyle();
        const aborted = state.aborted;
        const requests = state.requests.filter((path) => path.startsWith('/api/items?') && /[?&]page=2(?:&|$)/.test(path)).length;
        await click(pageButton(2));
        await waitFor("new URLSearchParams(location.search).get('page') === '2' && document.querySelector('[aria-busy=true]') !== null");
        assert.equal(await evaluate("document.querySelector('.thumbnail__link') !== null"), false);
        assert.equal(await evaluate("document.querySelector('[aria-busy=true]').firstElementChild.children.length"), 20);
        assert.equal(await evaluate("document.querySelector('[aria-busy=true]').firstElementChild.classList.contains('grid')"), !list);
        assert.equal(await evaluate("document.querySelector('[aria-busy=true]').previousElementSibling.querySelector('.animate-pulse') !== null"), true);
        assert.equal(await evaluate("getComputedStyle(document.querySelector('[aria-busy=true]')).opacity"), '1');
        assert.equal(await evaluate(`document.body.innerText.includes(${JSON.stringify(en.common.loading)})`), false);
        assert.equal(await evaluate(`document.querySelector(${JSON.stringify(pageButton(2))}).getAttribute('aria-current')`), 'page');
        assert.deepEqual(await paginationStyle(), style);
        for (let i = 0; i < 100 && state.requests.filter((path) => path.startsWith('/api/items?') && /[?&]page=2(?:&|$)/.test(path)).length === requests; i++) await delay(20);
        assert(state.requests.filter((path) => path.startsWith('/api/items?') && /[?&]page=2(?:&|$)/.test(path)).length > requests);
        await click(pageButton(3));
        await waitFor("document.body.innerText.includes('Fresh page 3') && !document.querySelector('[aria-busy=true]')");
        assert.equal(await evaluate("document.querySelector('[aria-busy=false]').previousElementSibling.querySelector('.animate-pulse') !== null"), false);
        for (let i = 0; i < 100 && state.aborted === aborted; i++) await delay(20);
        assert(state.aborted > aborted);
      }
      await click('button[role=tab]:has(svg.lucide-layout-grid)');
      await waitFor("document.querySelector('.thumbnail__link') !== null");
      assert.equal(await evaluate("document.querySelector('.thumbnail__link').getAttribute('href')"), '/items/3');
    });
    await t.test('touch edit actions are visible and open the editor in both list layouts', async () => {
      await send('Emulation.setDeviceMetricsOverride', { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
      await send('Emulation.setTouchEmulationEnabled', { enabled: true });
      await waitFor("matchMedia('(hover: none)').matches");
      const edit = `button[aria-label="${en.action.edit}"]`;
      for (const list of [false, true]) {
        if (list) await click('button[role=tab]:has(svg.lucide-list)');
        await waitFor(`getComputedStyle(document.querySelector(${JSON.stringify(edit)})).opacity === '1'`);
        const point = await evaluate(`(() => { const e=document.querySelector(${JSON.stringify(edit)}); e.scrollIntoView({block:'center'}); const r=e.getBoundingClientRect(); return {x:r.x+r.width/2,y:r.y+r.height/2}; })()`);
        await send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [point] });
        await send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
        await waitFor("document.querySelector('[role=dialog]') !== null");
        await waitFor("document.querySelector('[role=dialog] input') !== null");
        await evaluate("document.querySelector('[role=dialog] input').focus()");
        await send('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Escape', code: 'Escape', windowsVirtualKeyCode: 27 });
        await send('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Escape', code: 'Escape', windowsVirtualKeyCode: 27 });
        await waitFor("document.querySelector('[role=dialog]') === null");
      }
      await send('Emulation.setTouchEmulationEnabled', { enabled: false });
      await send('Emulation.clearDeviceMetricsOverride');
    });
    for (const [route, endpoint, prefix] of [
      ['/settings/items-match?tab=existing', '/api/items-match', 'match'],
      ['/settings/items-reference', '/api/items-reference', 'reference'],
    ]) {
      await t.test(`${prefix} pagination shows row skeletons, cover placeholders and cancels superseded requests`, async () => {
        state.holdCover = [];
        await send('Page.navigate', { url: origin + route });
        await waitFor(`document.body.innerText.includes('${prefix}-page-1') && document.querySelector('table')`);
        const pageButton = (page) => `button[aria-label="${en.items.pagination.gotoPage.replace('{{page}}', String(page))}"]`;
        const aborted = state.abortedPaths.filter((path) => path === endpoint).length;
        await click(pageButton(2));
        await waitFor("document.querySelector('table')?.closest('[inert]') !== null && document.querySelector('[aria-busy=true]') !== null");
        assert.equal(await evaluate(`document.querySelector('table').innerText.includes('${prefix}-page-1')`), false);
        assert.equal(await evaluate("document.querySelectorAll('table tbody tr').length"), 20);
        assert.equal(await evaluate("document.querySelector('table tbody .animate-pulse') !== null"), true);
        assert.equal(await evaluate("document.querySelector('table tbody .thumbnail__skeleton') !== null"), true);
        assert.equal(await evaluate("getComputedStyle(document.querySelector('table').parentElement).opacity"), '1');
        assert.equal(await evaluate(`document.body.innerText.includes(${JSON.stringify(en.common.loading)})`), false);
        for (let i = 0; i < 100 && !state.requests.some((path) => path.startsWith(endpoint + '?') && /[?&]page=2(?:&|$)/.test(path)); i++) await delay(20);
        await click(pageButton(3));
        await waitFor(`document.querySelector('table').innerText.includes('${prefix}-page-3') && !document.querySelector('[aria-busy=true]')`);
        await waitFor("document.querySelector('table tbody .thumbnail__skeleton') !== null");
        assert.equal(await evaluate("document.querySelector('table tbody img[src*=\"slow-cover.svg\"]')?.classList.contains('opacity-0')"), true);
        const releaseCovers = state.holdCover;
        state.holdCover = null;
        for (const release of releaseCovers) release();
        await waitFor("document.querySelector('table tbody .thumbnail__skeleton') === null");
        assert.equal(await evaluate("document.querySelector('table tbody img[src*=\"slow-cover.svg\"]')?.classList.contains('opacity-0')"), false);
        for (let i = 0; i < 100 && state.abortedPaths.filter((path) => path === endpoint).length === aborted; i++) await delay(20);
        assert(state.abortedPaths.filter((path) => path === endpoint).length > aborted);
      });
    }
    await t.test('a list response started before a favorite save cannot undo the saved value', async () => {
      state.favorite = false;
      state.delayFavorite = true;
      await send('Page.navigate', { url: `${origin}/items?keyword=before-overlap` });
      await waitFor(`document.querySelector(${JSON.stringify(favorite)})?.getAttribute('aria-pressed') === 'false' && !document.querySelector('[aria-busy=true]')`);
      await click(favorite);
      await evaluate("history.pushState({key:'overlap',idx:1},'','/items?keyword=overlap'); dispatchEvent(new PopStateEvent('popstate',{state:history.state}));");
      await waitFor(`new URLSearchParams(location.search).get('keyword') === 'overlap' && document.querySelector(${JSON.stringify(favorite)}) && !document.querySelector('[aria-busy=true]')`);
      assert.equal(state.overlapFavorite, false, 'the list fixture must capture the value before the save');
      assert.equal(state.favorite, true);
      assert.equal(await evaluate(`document.querySelector(${JSON.stringify(favorite)}).getAttribute('aria-pressed')`), 'true');
      state.delayFavorite = false;
    });
    await t.test('tab groups stay independent and reposition after resize, wrapping and vertical layout', async () => {
      await send('Page.navigate', { url: `${origin}/items` });
      await waitFor("document.querySelector('button[role=tab]:has(svg.lucide-list)') && !document.querySelector('[aria-busy=true]')");
      await evaluate("(() => { const types=[...document.querySelectorAll('[role=tablist]')].find(list=>!list.querySelector('svg')); types.setAttribute('data-test-types',''); })()");
      const selectedType = '[data-test-types] [role=tab][data-state=active]';
      await waitFor(indicatorAligned(selectedType));
      const otherIndicatorStyle = () => evaluate("(() => { const s=document.querySelector('[data-test-types] [data-slot=tabs-indicator]').style; return [s.transform,s.width,s.height]; })()");
      const previous = await otherIndicatorStyle();
      await click(viewTab('card'));
      await waitFor(indicatorAligned(viewTab('card')));
      assert.deepEqual(await otherIndicatorStyle(), previous);
      await send('Emulation.setDeviceMetricsOverride', { width: 500, height: 844, deviceScaleFactor: 1, mobile: false });
      await waitFor(indicatorAligned(selectedType));
      await waitFor(indicatorAligned(viewTab('card')));
      await evaluate("document.querySelector('[data-test-types]').style.width='110px'");
      await click('[data-test-types] [role=tab]:last-child');
      await waitFor(indicatorAligned(selectedType));
      assert.equal(await evaluate("(() => { const tabs=document.querySelectorAll('[data-test-types] [role=tab]'); return tabs[tabs.length-1].offsetTop>tabs[0].offsetTop; })()"), true);
      await evaluate("(() => { const types=document.querySelector('[data-test-types]'); Object.assign(types.style,{width:'200px',height:'auto',flexWrap:'nowrap',flexDirection:'column'}); types.dataset.orientation='vertical'; types.querySelectorAll('[role=tab]').forEach(tab=>tab.style.alignSelf='stretch'); })()");
      await waitFor(indicatorAligned(selectedType));
      await click('[data-test-types] [role=tab]');
      await waitFor(indicatorAligned(selectedType));
      const selection = await evaluate("document.querySelector('[data-test-types] [role=tab][data-state=active]').textContent");
      await evaluate("document.querySelector('[data-test-types] [role=tab]:last-child').disabled=true");
      await click('[data-test-types] [role=tab]:last-child');
      assert.equal(await evaluate("document.querySelector('[data-test-types] [role=tab][data-state=active]').textContent"), selection);
      await evaluate("document.querySelector('[data-test-types] [role=tab]:last-child').disabled=false; document.querySelectorAll('[data-test-types] [role=tab]').forEach(tab=>tab.dataset.state='inactive');");
      await waitFor("document.querySelector('[data-test-types] [data-slot=tabs-indicator]').style.opacity==='0'");
      await evaluate("document.querySelector('[data-test-types] [role=tab]').dataset.state='active'");
      await waitFor(indicatorAligned(selectedType));
      assert.equal(await evaluate("document.querySelector('[data-test-types] [data-slot=tabs-indicator]').style.transition"), 'none');
      await evaluate("(() => { const types=document.querySelector('[data-test-types]'); const extra=document.createElement('button'); extra.className=types.querySelector('[role=tab]').className; extra.setAttribute('role','tab'); extra.dataset.state='inactive'; extra.dataset.testExtra=''; extra.textContent='Added'; extra.disabled=true; types.prepend(extra); })()");
      await waitFor(indicatorAligned(selectedType));
      await evaluate("document.querySelector('[data-test-extra]').remove()");
      await waitFor(indicatorAligned(selectedType));
      await evaluate("(() => { const types=document.querySelector('[data-test-types]'); types.removeAttribute('style'); types.querySelectorAll('[role=tab]').forEach(tab=>tab.removeAttribute('style')); types.dataset.orientation='horizontal'; })()");
      await send('Emulation.clearDeviceMetricsOverride');
      await waitFor(indicatorAligned(selectedType));
    });
    await t.test('tab indicators follow language changes and reduced motion switches immediately', async () => {
      const selectedType = '[data-test-types] [role=tab][data-state=active]';
      await click(`button[aria-label="${en.layout.language.toggle}"]`);
      await waitFor("document.querySelector('[role=menuitem]') !== null");
      await evaluate(`[...document.querySelectorAll('[role=menuitem]')].find(e=>e.textContent.includes(${JSON.stringify(en.layout.language.zh)})).click()`);
      await waitFor("document.documentElement.lang==='zh-CN'");
      await waitFor(indicatorAligned(selectedType));
      await click(`button[aria-label="${zh.layout.language.toggle}"]`);
      await waitFor("document.querySelector('[role=menuitem]') !== null");
      await evaluate(`[...document.querySelectorAll('[role=menuitem]')].find(e=>e.textContent.includes(${JSON.stringify(zh.layout.language.en)})).click()`);
      await waitFor("document.documentElement.lang==='en-US'");
      await waitFor(indicatorAligned(selectedType));
      await send('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-reduced-motion', value: 'reduce' }] });
      await waitFor("matchMedia('(prefers-reduced-motion: reduce)').matches");
      await click(viewTab('list'));
      await waitFor(indicatorAligned(viewTab('list')));
      assert.equal(await evaluate("getComputedStyle(document.querySelector('button[role=tab]:has(svg.lucide-list)').closest('[role=tablist]').querySelector('[data-slot=tabs-indicator]')).transitionDuration"), '0s');
      await send('Emulation.setEmulatedMedia', { features: [] });
      await click(viewTab('card'));
      await waitFor(indicatorAligned(viewTab('card')));
    });
    for (const [route, label] of [
      ['/settings/items-match?tab=existing', en.matchSettings.paths],
      ['/stats', en.stats.mode.logs],
      ['/login', en.auth.accountRegister],
    ]) {
      await t.test(`${route} uses the same sliding tab indicator`, async () => {
        state.authenticated = route !== '/login';
        await send('Page.navigate', { url: origin + route });
        await waitFor(`[...document.querySelectorAll('button[role=tab]')].some(tab=>tab.textContent===${JSON.stringify(label)})`);
        await evaluate(`const target=[...document.querySelectorAll('button[role=tab]')].find(tab=>tab.textContent===${JSON.stringify(label)}); target.dataset.testTarget='';`);
        await click('[data-test-target]');
        try { await waitFor(indicatorAligned('[data-test-target]')); }
        catch (error) {
          error.message += await evaluate("JSON.stringify((()=>{const t=document.querySelector('[data-test-target]'),i=t.closest('[role=tablist]').querySelector('[data-slot=tabs-indicator]');return {tab:t.getBoundingClientRect().toJSON(),indicator:i.getBoundingClientRect().toJSON(),style:i.getAttribute('style'),parent:t.offsetParent.className};})())");
          throw error;
        }
        assert.equal(await evaluate("document.querySelector('[data-test-target]').closest('[role=tablist]').querySelectorAll('[data-slot=tabs-indicator]').length"), 1);
        if (route !== '/login') assert(await evaluate("getComputedStyle(document.querySelector('[data-test-target]').closest('[role=tablist]').querySelector('[data-slot=tabs-indicator]')).transitionDuration.split(',').every(value=>value.trim()==='0.3s')"));
      });
    }
    await t.test('Back closes a match sheet while preserving the current page and cached records', async () => {
      state.authenticated = true;
      await send('Page.navigate', { url: `${origin}/settings/items-match?tab=existing&page=3&keyword=history-back` });
      const opener = `button[aria-label="${en.matchSettings.editRow.replace('{{id}}', '3')}"]`;
      await waitFor(`document.querySelector(${JSON.stringify(opener)}) && !document.querySelector(${JSON.stringify(opener)}).disabled`);
      const before = await evaluate('({ href: location.href, key: history.state.key })');
      const requests = state.requests.filter((path) => path.startsWith('/api/items-match?')).length;
      await click(opener);
      await waitFor('document.querySelector("[role=dialog]") && history.state.__historyGuard === true');
      await evaluate('history.back()');
      await waitFor('!document.querySelector("[role=dialog]")');
      assert.deepEqual(await evaluate('({ href: location.href, key: history.state.key })'), before);
      assert.equal(state.requests.filter((path) => path.startsWith('/api/items-match?')).length, requests);
    });
    await t.test('Back closes a nested project picker before its reference sheet', async () => {
      await send('Page.navigate', { url: `${origin}/settings/items-reference?page=3&keyword=nested-back` });
      const opener = `button[aria-label="${en.referenceSettings.editRow.replace('{{id}}', '3')}"]`;
      await waitFor(`document.querySelector(${JSON.stringify(opener)}) && !document.querySelector(${JSON.stringify(opener)}).disabled`);
      const before = await evaluate('({ href: location.href, key: history.state.key })');
      await click(opener);
      await click('#reference-target');
      await waitFor('document.querySelector("[cmdk-input]")');
      await delay(100);
      await evaluate('history.back()');
      await waitFor('!document.querySelector("[cmdk-input]")');
      assert(await evaluate('!!document.querySelector("[role=dialog]")'));
      assert.equal(await evaluate('location.href'), before.href);
      await evaluate('history.back()');
      await waitFor('!document.querySelector("[role=dialog]")');
      assert.deepEqual(await evaluate('({ href: location.href, key: history.state.key })'), before);
    });
    await t.test('Back dismisses a confirmation dialog without leaving its reference page', async () => {
      await send('Page.navigate', { url: `${origin}/settings/items-reference?keyword=dialog-back` });
      const opener = `button[aria-label="${en.referenceSettings.deleteRow.replace('{{id}}', '1')}"]`;
      await waitFor(`document.querySelector(${JSON.stringify(opener)}) && !document.querySelector(${JSON.stringify(opener)}).disabled`);
      const before = await evaluate('({ href: location.href, key: history.state.key })');
      await click(opener);
      await waitFor('document.querySelector("[role=dialog]") && history.state.__historyGuard === true');
      await evaluate('history.back()');
      await waitFor('!document.querySelector("[role=dialog]")');
      assert.deepEqual(await evaluate('({ href: location.href, key: history.state.key })'), before);
    });
    await t.test('blocked Back re-arms a saving sheet and UI dismissal leaves normal navigation intact', async () => {
      const previous = await evaluate('location.href');
      await send('Page.navigate', { url: `${origin}/settings/items-reference?keyword=saving-back` });
      const opener = `button[aria-label="${en.referenceSettings.editRow.replace('{{id}}', '1')}"]`;
      await waitFor(`document.querySelector(${JSON.stringify(opener)}) && !document.querySelector(${JSON.stringify(opener)}).disabled`);
      const current = await evaluate('location.href');
      await click(opener);
      await waitFor('document.querySelector("#reference-target").innerText.includes("#101")');
      state.holdReferenceSave = true;
      await evaluate(`[...document.querySelectorAll('[role=dialog] button')].find(button => button.textContent === ${JSON.stringify(en.matchSettings.saveRecord)}).click()`);
      for (let i = 0; i < 100 && !state.releaseReferenceSave; i++) await delay(50);
      assert(state.releaseReferenceSave);
      for (let i = 0; i < 2; i++) {
        await evaluate('history.back()');
        await waitFor('history.state.__historyGuard === true');
        assert(await evaluate('!!document.querySelector("[role=dialog]")'));
        assert.equal(await evaluate('location.href'), current);
      }
      state.releaseReferenceSave();
      state.holdReferenceSave = false;
      await waitFor(`document.querySelector('[role=dialog]')?.innerText.includes(${JSON.stringify(en.toast.apiUnreachable)})`);
      await click(`[role=dialog] button[aria-label="${en.common.close}"]`);
      await waitFor('!document.querySelector("[role=dialog]") && !history.state.__historyGuard');
      assert.equal(await evaluate('location.href'), current);
      await evaluate('history.back()');
      await waitFor(`location.href === ${JSON.stringify(previous)}`);
    });
    await t.test('Back exits video CSS fullscreen and preserves the detail page and player', async () => {
      state.detailVideo = true;
      await send('Page.navigate', { url: `${origin}/items?keyword=css-fullscreen-back` });
      await click('a[href="/items/1"]');
      await waitFor('location.pathname === "/items/1" && document.querySelector(".item-detail-player .xgplayer-cssfullscreen")');
      await evaluate('window.fullscreenMount = document.querySelector(".item-detail-player"); window.fullscreenParent = fullscreenMount.parentNode; window.fullscreenVideo = fullscreenMount.querySelector("video"); fullscreenVideo.volume = 0.47; fullscreenVideo.playbackRate = 1.25;');
      const before = await evaluate('({ href: location.href, key: history.state.key, src: fullscreenVideo.currentSrc || fullscreenVideo.src, volume: fullscreenVideo.volume, rate: fullscreenVideo.playbackRate, time: fullscreenVideo.currentTime })');
      const requests = state.requests.filter((path) => path.startsWith('/api/items/1?')).length;
      await evaluate('document.querySelector(".item-detail-player .xgplayer-cssfullscreen").click()');
      await waitFor('document.body.classList.contains("item-detail-player-fs") && history.state.__historyGuard === true');
      assert(await evaluate('fullscreenMount.parentNode === document.body && document.fullscreenElement === null'));
      await evaluate('history.back()');
      await waitFor('!document.body.classList.contains("item-detail-player-fs")');
      assert.deepEqual(await evaluate('({ href: location.href, key: history.state.key, src: fullscreenVideo.currentSrc || fullscreenVideo.src, volume: fullscreenVideo.volume, rate: fullscreenVideo.playbackRate, time: fullscreenVideo.currentTime })'), before);
      assert(await evaluate('document.querySelector(".item-detail-player") === fullscreenMount && fullscreenMount.parentNode === fullscreenParent && fullscreenMount.querySelector("video") === fullscreenVideo'));
      assert.equal(state.requests.filter((path) => path.startsWith('/api/items/1?')).length, requests);
      await evaluate('history.back()');
      await waitFor('location.pathname === "/items" && location.search.includes("css-fullscreen-back")');
    });
    await t.test('manually exiting CSS fullscreen balances history across repeated entries', async () => {
      await click('a[href="/items/1"]');
      await waitFor('location.pathname === "/items/1" && document.querySelector(".item-detail-player .xgplayer-cssfullscreen")');
      const before = await evaluate('({ href: location.href, key: history.state.key })');
      for (let i = 0; i < 2; i++) {
        await evaluate('document.querySelector(".item-detail-player .xgplayer-cssfullscreen").click()');
        await waitFor('document.body.classList.contains("item-detail-player-fs") && history.state.__historyGuard === true');
        await evaluate('document.querySelector(".item-detail-player .xgplayer-cssfullscreen").click()');
        await waitFor('!document.body.classList.contains("item-detail-player-fs") && !history.state.__historyGuard');
        assert.deepEqual(await evaluate('({ href: location.href, key: history.state.key })'), before);
      }
      await evaluate('history.back()');
      await waitFor('location.pathname === "/items" && location.search.includes("css-fullscreen-back")');
      state.detailVideo = false;
    });
    assert.deepEqual(exceptions, [], 'browser raised unhandled exceptions');
  } finally {
    if (client) await client('Browser.close').catch(() => {});
    socket?.close();
    if (browser.exitCode === null) {
      await Promise.race([new Promise((done) => browser.once('exit', done)), delay(2000)]);
      if (browser.exitCode === null) browser.kill();
    }
    for (const timer of timers) clearTimeout(timer);
    server.closeAllConnections();
    await new Promise((done) => server.close(done));
    assert(resolve(profile).startsWith(resolve(join(tmpdir(), 'lsdb-frontend-test-'))));
    await rm(profile, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
  }
});
