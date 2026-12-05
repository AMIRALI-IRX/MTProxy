const http = require('http'); const fs = require('fs');
const get = (p) => new Promise((res, rej) => http.get('http://127.0.0.1:9333' + p, r => { let d = ''; r.on('data', c => d += c); r.on('end', () => res(d)); }).on('error', rej));
const sleep = (ms) => new Promise(r => setTimeout(r, ms));
(async () => {
  const list = JSON.parse(await get('/json/list'));
  const t = list.filter(x => x.type === 'page').pop();
  const ws = new WebSocket(t.webSocketDebuggerUrl);
  await new Promise(r => ws.addEventListener('open', r, { once: true }));
  let id = 0; const pending = new Map();
  ws.addEventListener('message', ev2 => { const o = JSON.parse(ev2.data); if (o.id && pending.has(o.id)) { pending.get(o.id)(o); pending.delete(o.id); } });
  const send = (m, p = {}) => new Promise(res => { const i = ++id; pending.set(i, res); ws.send(JSON.stringify({ id: i, method: m, params: p })); });
  const ev = async (e) => { const r = await send('Runtime.evaluate', { expression: e, returnByValue: true, awaitPromise: true }); return r.result?.result?.value; };
  const shot = async (n) => { const s = await send('Page.captureScreenshot', { format: 'png' }); fs.writeFileSync('/home/hatch/workspace/' + n, Buffer.from(s.result.data, 'base64')); };
  await send('Runtime.enable'); await send('Page.enable'); await send('Network.enable');
  await send('Emulation.setDeviceMetricsOverride', { width: 360, height: 780, deviceScaleFactor: 2, mobile: true });
  await send('Network.clearBrowserCookies');
  await send('Page.navigate', { url: 'http://127.0.0.1:18085/login' }); await sleep(2000);
  await ev(`(()=>{document.querySelector('input[name=username]').value='testadmin';document.querySelector('input[name=password]').value='test-password-123';document.querySelector('form').submit()})()`); await sleep(2800);
  const views = ['subs','sponsored','traffic','admins','settings','backups','audit','ports','health','account'];
  for (const v of views) {
    await ev(`showView('${v}')`); await sleep(650);
    const g = await ev(`(() => { const sec = document.querySelector('[data-page="${v}"]'); if (!sec) return 'no-sec'; const tb = sec.querySelector('.toolbar'); if (!tb) return 'no-toolbar'; let n = tb.nextElementSibling; while (n && n.getBoundingClientRect().height === 0) n = n.nextElementSibling; if (!n) return 'no-next'; return Math.round(n.getBoundingClientRect().top - tb.getBoundingClientRect().bottom); })()`);
    console.log(v, 'gap:', g);
  }
  await ev(`showView('admins')`); await sleep(600);
  await shot('MTProxy-v051-admins.png');
  process.exit(0);
})().catch(e => { console.error('FATAL', e.message); process.exit(1); });
