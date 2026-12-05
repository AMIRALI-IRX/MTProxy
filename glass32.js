const http = require('http'); const fs = require('fs');
const get = (p) => new Promise((res, rej) => http.get('http://127.0.0.1:9333' + p, r => { let d = ''; r.on('data', c => d += c); r.on('end', () => res(d)); }).on('error', rej));
const sleep = (ms) => new Promise(r => setTimeout(r, ms));
(async () => {
  const list = JSON.parse(await get('/json/list'));
  const t = list.filter(x => x.type === 'page').pop();
  const ws = new WebSocket(t.webSocketDebuggerUrl);
  await new Promise(r => ws.addEventListener('open', r, { once: true }));
  let id = 0; const pending = new Map(); const errors = [];
  ws.addEventListener('message', ev2 => { const o = JSON.parse(ev2.data); if (o.id && pending.has(o.id)) { pending.get(o.id)(o); pending.delete(o.id); }
    if (o.method === 'Runtime.exceptionThrown') errors.push('exc'); });
  const send = (m, p = {}) => new Promise(res => { const i = ++id; pending.set(i, res); ws.send(JSON.stringify({ id: i, method: m, params: p })); });
  const ev = async (e) => { const r = await send('Runtime.evaluate', { expression: e, returnByValue: true, awaitPromise: true }); return r.result?.result?.value; };
  const shot = async (n) => { const s = await send('Page.captureScreenshot', { format: 'png' }); fs.writeFileSync('/home/hatch/workspace/' + n, Buffer.from(s.result.data, 'base64')); };
  await send('Runtime.enable'); await send('Page.enable');
  // typical Android phone viewport: 360 CSS px wide
  await send('Emulation.setDeviceMetricsOverride', { width: 360, height: 780, deviceScaleFactor: 2, mobile: true });
  await send('Page.navigate', { url: 'http://127.0.0.1:18085/' }); await sleep(2400);
  await ev(`(()=>{try{localStorage.setItem('mtp-lang','fa');localStorage.setItem('mtp-theme','dark')}catch(e){} return 1})()`);
  await send('Page.reload', { ignoreCache: true }); await sleep(2600);
  console.log('overflow check (scrollWidth vs innerWidth):', await ev(`document.documentElement.scrollWidth + '/' + window.innerWidth`));
  console.log('card at phone width:', await ev(`(()=>{const c=document.querySelector('.card');const cs=getComputedStyle(c);return cs.backdropFilter+' | '+cs.backgroundColor})()`));
  await shot('MTProxy-v032-dark360.png');
  await ev(`showView('subs')`); await sleep(1500);
  console.log('subs overflow:', await ev(`document.documentElement.scrollWidth + '/' + window.innerWidth`));
  await shot('MTProxy-v032-subs360.png');
  await ev(`(()=>{try{localStorage.setItem('mtp-theme','light')}catch(e){} if(window.toggleTheme)toggleTheme(); return 1})()`); await sleep(600);
  await ev(`showView('home')`); await sleep(900);
  await shot('MTProxy-v032-light360.png');
  console.log('JS errors:', errors.length);
  process.exit(0);
})().catch(e => { console.error('FATAL', e.message); process.exit(1); });
