/* Design prototype. All files and transfers are samples. Nothing here goes into the product. */
const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
const esc = s => s.replace(/[&<>"]/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]));
const P = {
  folder:'<path d="M3 7.5A1.5 1.5 0 0 1 4.5 6h4.6l2 2.2h8.4A1.5 1.5 0 0 1 21 9.700v8.300a1.500 1.500 0 0 1-1.500 1.500h-15A1.500 1.500 0 0 1 3 18z"/>',
  video:'<rect x="3" y="5" width="18" height="14" rx="2"/><path d="m10 9.300 4.600 2.700-4.600 2.700z"/>',
  audio:'<path d="M9 17.500V6l10-2v11.500"/><circle cx="6.700" cy="17.500" r="2.300"/><circle cx="16.700" cy="15.500" r="2.300"/>',
  pdf:'<path d="M6 3h8l4.500 4.500V21H6z"/><path d="M14 3v4.500h4.500M9 12h6.500M9 15.500h6.500"/>',
  code:'<path d="m8 7-5 5 5 5M16 7l5 5-5 5M13.500 5l-3 14"/>',
  text:'<path d="M5 6h14M5 10h14M5 14h14M5 18h8"/>',
  zip:'<rect x="4" y="4" width="16" height="16" rx="2"/><path d="M12 4v2M12 8v2M12 12v2"/><rect x="10.300" y="14.500" width="3.400" height="3" rx=".6"/>',
  sheet:'<rect x="4" y="4" width="16" height="16" rx="1.500"/><path d="M4 9.300h16M4 14.600h16M10 4v16"/>',
  image:'<rect x="3" y="5" width="18" height="14" rx="2"/><path d="m4 17 5-5 4 4 3-3 4.500 4.500"/><circle cx="15.500" cy="9.300" r="1.300"/>',
  search:'<circle cx="11" cy="11" r="6.500"/><path d="m16 16 4.500 4.500"/>', plus:'<path d="M12 5v14M5 12h14"/>',
  back:'<path d="m14.500 5-7 7 7 7"/>', up:'<path d="M12 19V6M6.500 11.500 12 6l5.500 5.500"/>', down:'<path d="M12 5v13M6.500 12.500 12 18l5.500-5.500"/>',
  more:'<circle cx="12" cy="5.500" r=".9"/><circle cx="12" cy="12" r=".9"/><circle cx="12" cy="18.500" r=".9"/>',
  trash:'<path d="M5 7h14M10 7V4.500h4V7M7 7l.8 12.500h8.400L17 7"/>', move:'<path d="M3 7.500A1.500 1.500 0 0 1 4.500 6h4.600l2 2.200h8.400A1.500 1.500 0 0 1 21 9.700v8.300a1.500 1.500 0 0 1-1.500 1.500h-15A1.500 1.500 0 0 1 3 18zM9 14h6M12.700 11.500l2.500 2.500-2.500 2.500"/>',
  pen:'<path d="m5 19 1-4L16.500 4.500l3 3L9 18z"/>', x:'<path d="m6 6 12 12M18 6 6 18"/>',
  grid:'<rect x="4" y="4" width="6.500" height="6.500" rx="1"/><rect x="13.500" y="4" width="6.500" height="6.500" rx="1"/><rect x="4" y="13.500" width="6.500" height="6.500" rx="1"/><rect x="13.500" y="13.500" width="6.500" height="6.500" rx="1"/>',
  list:'<path d="M4 6.500h16M4 12h16M4 17.500h16"/>', sun:'<circle cx="12" cy="12" r="4"/><path d="M12 3v1.800M12 19.200V21M3 12h1.800M19.200 12H21M5.600 5.600l1.300 1.300M17.100 17.100l1.300 1.300M18.400 5.600l-1.300 1.300M6.900 17.100l-1.300 1.300"/>',
  moon:'<path d="M19.500 14.500A8 8 0 0 1 9.500 4.500a8 8 0 1 0 10 10z"/>', home:'<path d="m4 11 8-7 8 7v9h-5.500v-5.500h-5V20H4z"/>', clock:'<circle cx="12" cy="12" r="8"/><path d="M12 7.500V12l3 2"/>',
  play:'<path d="M7 4.500v15l12.500-7.500z"/>', pause:'<path d="M7 5h3v14H7zM14 5h3v14h-3z"/>', cc:'<rect x="3" y="5.500" width="18" height="13" rx="2"/><path d="M7 14.500h5M14.500 14.500H17M7 11.500h2M11.500 11.500H17"/>',
  b10:'<path d="M5 12a7 7 0 1 0 2.200-5.100L5 9M5 4.500V9h4.500"/>', f10:'<path d="M19 12a7 7 0 1 1-2.200-5.100L19 9M19 4.500V9h-4.500"/>',
};
const I = (n, c = '') => `<svg class="i ${c}" viewBox="0 0 24 24" aria-hidden="true">${P[n]}</svg>`;

const GB = 1e9, MB = 1e6, KB = 1e3;
const f = (name, kind, size, date, x = {}) => ({name, kind, size, date, ...x});
const D = (name, date, kids) => ({name, kind:'folder', date, kids, get size(){return kids.reduce((a, k) => a + k.size, 0)}});
const notes = `# Balcony garden\n\nWater the curry leaf plant every two days.\n\n- Tomato: move to the sunny side\n- Mint: cut it back on Sunday\n- Chilli: first flowers on 2 December\n\n## To buy\n\n- Coir peat, 5 kg\n- Two clay pots, 10 inch`;
const root = D('Home', 'Today', [
  D('Documents', 'Yesterday', [f('House rent agreement 2026.pdf','pdf',2.4*MB,'3 Nov'), f('Monthly budget.xlsx','sheet',84*KB,'1 Dec'), f('Balcony garden.md','text',412,'Yesterday',{body:notes}), f('Passport scan.pdf','pdf',5.1*MB,'14 Aug')]),
  D('Movies', 'Today', [f('Sintel (2010) 4K.mkv','video',5.2*GB,'Today',{pic:8,dur:'14:48'}), f('Tears of Steel (2012) 2160p HDR with commentary and five subtitle languages.mkv','video',6.3*GB,'28 Nov',{pic:12,dur:'12:14'}), f('Big Buck Bunny 60fps.mp4','video',642*MB,'28 Nov',{pic:2,dur:'10:34'}), f('Spring (2019).mp4','video',318*MB,'12 Oct',{pic:5,dur:'7:44'}), f('Cosmos Laundromat.webm','video',780*MB,'12 Oct',{pic:13,dur:'12:10'}), f('Sintel.srt','text',4.1*KB,'12 Oct')]),
  D('Photos', 'Today', Array.from({length:16}, (_, i) => f(`IMG_${4210+i*3}.jpg`, i%7==5?'video':'image', (2.1+i*.37)*MB, i<6?'Today':'9 Dec', {pic:i+1, dur:i%7==5?'0:24':''}))),
  D('Music', '2 Dec', [f('Morning raga practice.flac','audio',48*MB,'2 Dec'), f('Rain on the terrace.mp3','audio',9.2*MB,'17 Sep')]),
  D('Projects', '9 Dec', []),
  f('Balcony garden.md','text',412,'Yesterday',{body:notes}),
  f('Ladakh trip, all photos.zip','zip',3.8*GB,'6 Dec'),
  f('docker-compose.yml','code',1.3*KB,'6 Dec',{body:'services:\n  koppu:\n    image: ghcr.io/iamadhee/koppu\n    ports:\n      - "8080:8080"\n    volumes:\n      - ./files:/files'}),
  f('Electricity bill December.pdf','pdf',312*KB,'5 Dec'),
  f('Skye road, morning.jpg','image',6.8*MB,'4 Dec',{pic:11}),
  f('Monthly budget.xlsx','sheet',84*KB,'1 Dec'),
  f('Voice note 14.m4a','audio',1.9*MB,'30 Nov'),
]);
const size = n => n >= GB ? (n/GB).toFixed(1)+' GB' : n >= MB ? (n/MB).toFixed(n < 10*MB ? 1 : 0)+' MB' : n >= KB ? Math.round(n/KB)+' KB' : Math.round(n)+' B';
const many = (n, w) => `${n} ${w}${n == 1 ? '' : 's'}`;

const S = {path:[root], sel:new Set(), cur:-1, grid:false, sort:'name', dir:1, anchor:-1};
const here = () => S.path.at(-1), desk = () => innerWidth >= 820;
const items = () => {const k = [...here().kids]; const v = {name:a => a.name.toLowerCase(), size:a => a.size, date:a => here().kids.indexOf(a)}[S.sort];
  return k.sort((a, b) => (b.kind == 'folder') - (a.kind == 'folder') || (v(a) > v(b) ? 1 : -1) * S.dir)};
const split = n => {const m = n.match(/^(.*?)(.{0,4}\.[^.]{1,5})$/); return m ? [m[1], m[2]] : [n, '']};
const inside = x => x.kids?.find(k => k.pic)?.pic;
const thumb = x => x.kids ? `<span class="thumb folder">${inside(x) ? `<img src="photos/${inside(x)}.jpg" alt="">` : ''}${I('folder')}</span>` : x.pic ? `<img class="thumb" src="photos/${x.pic}.jpg" alt="">` : `<span class="thumb ${x.kind}">${I(x.kind)}</span>`;

function draw() {
  const L = items(), g = S.grid, H = here();
  $('#title').textContent = H.name;
  const n = L.filter(x => x.kind == 'folder').length, m = L.length - n;
  $('#sum').textContent = L.length ? [n && many(n, 'folder'), m && many(m, 'file')].filter(Boolean).join(', ') + ', ' + size(H.size) : 'Nothing here yet';
  $('#crumbs').innerHTML = S.path.slice(0, -1).map((p, i) => `<button data-up="${i}">${esc(p.name)}</button>`).join('') + `<button class="go" data-find>Search <kbd>⌘K</kbd></button>`;
  $('#viewBtn').innerHTML = I(g ? 'list' : 'grid'); $('#viewBtn').setAttribute('aria-label', g ? 'Show as list' : 'Show as grid');
  const dark = document.documentElement.dataset.theme == 'dark';
  $('#themeBtn').innerHTML = I(dark ? 'sun' : 'moon'); $('#themeBtn').setAttribute('aria-label', dark ? 'Use light colors' : 'Use dark colors');
  $('[data-add]').innerHTML = I('plus') + 'Add';
  $('#colhead').style.display = g || !L.length ? 'none' : '';
  $('#colhead').innerHTML = [['name','Name',''],['size','Size','r'],['date','Changed','']].map(([k, t, c]) => `<button class="${c}" data-sort="${k}">${t}${S.sort == k ? (S.dir > 0 ? ' ↑' : ' ↓') : ''}</button>`).join('');
  $('#list').className = g && L.length ? 'grid' : '';
  $('#list').innerHTML = !L.length ? `<div class="empty"><p>Drop files here, or add them from this device.</p><button class="btn primary" data-add>${I('plus')}Add files</button></div>` : L.map((x, i) => {
    const on = S.sel.has(x), hole = `<button class="hole" data-tie="${i}" role="checkbox" aria-checked="${on}" aria-label="Select ${esc(x.name)}"><i></i></button>`;
    if (g) return `<div class="tile ${on ? 'on' : ''}" role="row">${x.pic ? `<img src="photos/${x.pic}.jpg" alt="${esc(x.name)}">` : `<span class="cap">${I(x.kind)}${esc(x.name)}</span>`}<button class="open" data-open="${i}" aria-label="Open ${esc(x.name)}"></button>${hole}${x.dur ? `<span class="dur">${x.dur}</span>` : ''}</div>`;
    const [a, b] = split(x.name), u = x.up;
    const sub = u ? u.text : x.kind == 'folder' ? (x.kids.length ? `${many(x.kids.length, 'item')}, ${size(x.size)}` : 'Empty') : `${size(x.size)}, ${x.date}`;
    return `<div class="row ${on ? 'on' : ''} ${u ? 'up' : ''} ${i == S.cur && desk() ? 'cursor' : ''}" ${u ? `style="--p:${u.p}"` : ''} role="row" aria-selected="${on}">${hole}${thumb(x)}<button class="name" data-open="${i}"><b><span>${esc(a)}</span><em>${esc(b)}</em></b><small>${sub}</small></button>${desk() ? `<span class="c">${u ? Math.round(u.p*100)+'%' : size(x.size)}</span><span class="c d">${x.date}</span>` : `<button class="more" data-more="${i}" aria-label="Actions for ${esc(x.name)}">${I(u ? 'x' : 'more')}</button>`}</div>`;
  }).join('');
  $('#places').innerHTML = [['Home','home',root],['Recent','clock'],['Movies','video'],['Photos','image'],['Documents','pdf'],['Music','audio'],['Trash','trash']].map(([t, i]) => `<button data-place="${t}" class="${H.name == t ? 'now' : ''}">${I(i)}${t}</button>`).join('');
  $('#disk').innerHTML = `<div><i style="width:36%"></i></div>286 GB free of 468 GB`;
  dock(); peek(); cord();
}
function dock() {
  const d = $('#dock'), n = S.sel.size;
  d.className = 'dock' + (n ? ' sel' : '');
  if (n) {
    const t = [...S.sel].reduce((a, x) => a + x.size, 0);
    d.innerHTML = `<span class="eye"><i></i></span><div class="knot">${many(n, 'item')}<small>${size(t)}</small></div>` + [['down','Download'],['move','Move'],...(n == 1 ? [['pen','Rename']] : []),['trash','Delete'],['x','Clear']].map(([i, t]) => `<button data-act="${t}" aria-label="${t}">${I(i)}<span>${t}</span></button>`).join('');
  } else d.innerHTML = (S.path.length > 1 ? `<button class="ib" data-up="${S.path.length - 2}" aria-label="Back to ${esc(S.path.at(-2).name)}">${I('back')}</button>` : `<span class="ib">${I('home')}</span>`) + `<button class="path" data-ladder><span>${esc(here().name)}</span></button><button class="ib" data-find aria-label="Search">${I('search')}</button><button class="add" data-add aria-label="Add">${I('plus')}</button>`;
}
/* One cord goes through the holes of the selected rows and down to the action bar. */
function cord() {
  const svg = $('#cord'), R = $$('.row'), L = items(); let d = '';
  if (S.sel.size && !S.grid) {
    const box = desk() ? $('#main').getBoundingClientRect() : {top:0}, top = Math.max(box.top, 0);
    const pts = L.map((x, i) => S.sel.has(x) && [i, $('.hole i', R[i]).getBoundingClientRect()]).filter(Boolean).map(([i, r]) => [i, r.left + r.width/2, r.top + r.height/2]);
    const eye = $('#dock .eye i').getBoundingClientRect(), end = [eye.left + eye.width/2, eye.top + eye.height/2];
    /* The cord leaves and enters each hole vertically, and passes the other holes on the left. */
    const run = (x0, y0, x1, y1, near) => {const k = Math.min(34, (y1 - y0) / 2), b = Math.min(x0, x1) - (desk() ? 17 : 16);
      return near ? `L${x1} ${y1}` : `C${x0} ${y0+k*.6} ${b} ${y0+k*.4} ${b} ${y0+k}L${b} ${y1-k}C${b} ${y1-k*.4} ${x1} ${y1-k*.6} ${x1} ${y1}`};
    d = `M${pts[0][1]} ${pts[0][2]}`;
    pts.slice(1).forEach(([i, px, py], k) => {const [pi, x0, y0] = pts[k]; d += run(x0, y0, px, py, i - pi == 1)});
    const [li, lx, ly] = pts.at(-1); if (ly < end[1] - 20) d += run(lx, ly, ...end, li == L.length - 1 && Math.abs(lx - end[0]) < 2);
    svg.style.clipPath = desk() ? `inset(${top}px 0 0 0)` : '';
  }
  $$('path', svg).forEach(p => p.setAttribute('d', d));
}
function pull() {const p = $$('#cord path'); if (matchMedia('(prefers-reduced-motion:reduce)').matches) return;
  p.forEach(e => {const n = e.getTotalLength?.() || 0; if (n) e.animate([{strokeDasharray:`${n} ${n}`, strokeDashoffset:n*.5}, {strokeDasharray:`${n} ${n}`, strokeDashoffset:0}], {duration:260, easing:'cubic-bezier(.2,.8,.2,1)'})})}
function peek() {
  const L = items(), x = L[S.cur], show = desk() && x && x.kind != 'folder';
  document.body.classList.toggle('peeking', !!show); if (!show) return $('#peek').innerHTML = '';
  $('#peek').innerHTML = `<div class="pic">${x.pic ? `<img src="photos/${x.pic}.jpg" alt="">` : x.body ? `<pre>${esc(x.body)}</pre>` : I(x.kind)}</div><h2>${esc(x.name)}</h2><dl><dt>Size</dt><dd>${size(x.size)}</dd><dt>Changed</dt><dd>${x.date}</dd>${x.dur ? `<dt>Length</dt><dd>${x.dur}</dd>` : ''}<dt>Folder</dt><dd>${esc(S.path.map(p => p.name).join(' / '))}</dd></dl><div class="acts"><button class="btn primary" data-open="${S.cur}" data-force>${x.kind == 'video' || x.kind == 'audio' ? 'Play' : 'Open'}</button><button class="btn" data-act="Download">Download</button></div>`;
}
const layer = h => {$('#layer').innerHTML = h}, close = () => layer('');
const sheet = (t, rows) => layer(`<div class="scrim" data-close></div><div class="tray" role="dialog" aria-label="${esc(t)}"><h2>${esc(t)}</h2>${rows}</div>`);
const it = (icon, t, attr) => `<button class="item" ${attr}>${I(icon)}<span class="grow"><span>${t}</span></span></button>`;
let tt; function toast(m, undo) {const t = $('#toast'); t.innerHTML = `<span>${esc(m)}</span>${undo ? '<button>Undo</button>' : '<span style="height:40px"></span>'}`; t.classList.add('show'); clearTimeout(tt); tt = setTimeout(() => t.classList.remove('show'), 6000); if (undo) $('button', t).onclick = () => {undo(); t.classList.remove('show')}}

function go(p) {S.path = p; S.sel.clear(); S.cur = -1; S.grid = here().name == 'Photos'; close(); draw(); (desk() ? $('#main') : window).scrollTo(0, 0)}
const all = (n = root, p = [root]) => n.kids.flatMap(k => [{x:k, p}, ...(k.kids ? all(k, [...p, k]) : [])]);
function open(x) {
  if (x.kind == 'folder') return go([...S.path, x]);
  if (x.kind == 'video') return video(x); if (x.kind == 'image') return photo(x);
  layer(`<div class="view"><div class="bar"><button class="ib" data-close aria-label="Close">${I('back')}</button><b>${esc(x.name)}</b><button class="ib" data-act="Download" aria-label="Download">${I('down')}</button></div><div class="stage">${x.body ? `<pre style="font:500 18px/1.6 Anek;white-space:pre-wrap;padding:20px;max-width:70ch">${esc(x.body)}</pre>` : `<p style="padding:30px;text-align:center">The ${x.kind} viewer is not in this prototype.</p>`}</div><span></span></div>`);
}
function video(x) {
  layer(`<div class="view"><div class="bar"><button class="ib" data-close aria-label="Close">${I('back')}</button><b>${esc(x.name)}</b><button class="ib" aria-label="Subtitles">${I('cc')}</button><button class="ib" data-act="Download" aria-label="Download">${I('down')}</button></div><div class="stage vid"><img src="photos/${x.pic}.jpg" alt=""><p class="sub">I have been alone for as long as I can remember.</p></div><div class="foot"><input type="range" value="38" aria-label="Position"><div class="times"><span>5:37</span><span>${x.dur}</span></div><div class="ctl"><button class="ib" style="font-weight:600" aria-label="Speed">1×</button><button class="ib" aria-label="Back 10 seconds">${I('b10')}</button><button class="play" aria-label="Pause">${I('pause')}</button><button class="ib" aria-label="Forward 10 seconds">${I('f10')}</button><button class="ib" aria-label="More">${I('more')}</button></div></div></div>`);
  let on = true; $('.play').onclick = e => {on = !on; e.currentTarget.innerHTML = I(on ? 'pause' : 'play')};
}
function photo(x) {
  const A = items().filter(k => k.pic);
  layer(`<div class="view"><div class="bar"><button class="ib" data-close aria-label="Close">${I('back')}</button><b>${esc(x.name)}</b><button class="ib" data-act="Download" aria-label="Download">${I('down')}</button></div><div class="stage"><img src="photos/${x.pic}.jpg" alt="${esc(x.name)}"></div><div class="strip">${A.map((k, i) => `<img src="photos/${k.pic}.jpg" data-ph="${i}" class="${k == x ? 'now' : ''}" alt="${esc(k.name)}">`).join('')}</div></div>`);
  $('.strip .now')?.scrollIntoView({inline:'center', block:'nearest'}); $('.strip').onclick = e => {const i = e.target.dataset.ph; if (i) photo(A[i])};
  let sx; const st = $('.stage'), step = d => {const n = A[A.indexOf(x) + d]; n && photo(n)}; st.ontouchstart = e => sx = e.touches[0].clientX; st.ontouchend = e => {const d = e.changedTouches[0].clientX - sx; if (Math.abs(d) > 40) step(d < 0 ? 1 : -1)}; S.step = step;
}
function find() {
  layer(`<div class="scrim" data-close></div><div class="find" role="dialog" aria-label="Search"><div class="in">${I('search')}<input placeholder="Search files, or type a command" aria-label="Search"><button class="ib" data-close aria-label="Close">${I('x')}</button></div><div class="res"></div></div>`);
  const q = $('.find input'), res = $('.find .res'); let hot = 0, R = [];
  const run = () => {
    const s = q.value.trim().toLowerCase();
    const cmd = [['plus','Upload files',add],['folder','New folder',() => toast('New folder is not in this prototype')],['grid','Change between list and grid',() => {S.grid = !S.grid; draw()}],['moon','Change between light and dark',theme]];
    const files = s ? all().filter(o => o.x.name.toLowerCase().includes(s)).slice(0, 7) : [];
    R = [...files.map(o => ({h:thumb(o.x), t:o.x.name, d:o.p.map(p => p.name).join(' / '), r:() => {go(o.x.kids ? [...o.p, o.x] : o.p); if (!o.x.kids) {S.cur = items().indexOf(o.x); draw()}}})), ...cmd.filter(c => !s || c[1].toLowerCase().includes(s)).map(c => ({h:I(c[0]), t:c[1], r:() => {close(); c[2]()}}))];
    if (!desk()) R.reverse(); hot = desk() ? 0 : R.length - 1;
    res.innerHTML = R.length ? R.map((r, i) => {const k = s ? r.t.toLowerCase().indexOf(s) : -1; const t = k < 0 ? esc(r.t) : esc(r.t.slice(0, k)) + '<mark>' + esc(r.t.slice(k, k + s.length)) + '</mark>' + esc(r.t.slice(k + s.length)); return `<button class="item ${i == hot ? 'hot' : ''}" data-r="${i}">${r.h}<span class="grow"><span>${t}</span>${r.d ? `<small>${esc(r.d)}</small>` : ''}</span></button>`}).join('') : `<p>No file has "${esc(q.value)}" in its name.</p>`;
  };
  q.oninput = run; q.onkeydown = e => {const d = {ArrowDown:1, ArrowUp:-1}[e.key]; if (d) {e.preventDefault(); hot = (hot + d + R.length) % R.length; $$('.item', res).forEach((b, i) => b.classList.toggle('hot', i == hot))} if (e.key == 'Enter') R[hot]?.r()};
  res.onclick = e => R[e.target.closest('[data-r]')?.dataset.r]?.r(); run(); q.focus();
}
const add = () => sheet('Add to ' + here().name, it('up','Upload files','data-up-demo') + it('folder','Upload a folder','data-up-demo') + it('plus','New folder','data-close'));
function upload() {
  close(); const x = f('Onam lunch, full video.mov', 'video', 2.6*GB, 'Today', {up:{p:0, text:'Starting'}}); here().kids.push(x); S.grid = false; let p = .02;
  const t = setInterval(() => {p += .008; if (p >= 1) {clearInterval(t); delete x.up; draw(); return toast('Onam lunch, full video.mov is uploaded')} x.up = {p, text:`${size(x.size*p)} of ${size(x.size)}<span class="d">, 38 MB/s</span>, ${Math.ceil((1-p)*68)} s left`}; const i = items().indexOf(x), r = $$('.row')[i]; if (r && here().kids.includes(x)) {r.style.setProperty('--p', p); r.classList.add('up'); $('small', r).innerHTML = x.up.text; const c = $('.c', r); if (c) c.textContent = Math.round(p*100) + '%'} }, 250); draw(); $$('.row')[items().indexOf(x)]?.scrollIntoView({block:'center'});
}
const theme = () => {const r = document.documentElement; r.dataset.theme = r.dataset.theme == 'dark' ? 'light' : 'dark'; draw()};
function act(a) {
  const s = [...S.sel], x = items()[S.cur]; const n = s.length ? s : x ? [x] : [];
  if (a == 'Clear') {S.sel.clear(); return draw()}
  if (a == 'Delete') {const h = here(), was = [...h.kids]; h.kids = h.kids.filter(k => !n.includes(k)); S.sel.clear(); S.cur = -1; close(); draw(); return toast(`${many(n.length, 'item')} moved to trash`, () => {h.kids = was; draw()})}
  if (a == 'Download') return toast(`Downloading ${n.length == 1 ? n[0].name : many(n.length, 'item')}`);
  toast(`${a} is not in this prototype`);
}
function tie(i, range) {const L = items(); if (range && S.anchor >= 0) {const [a, b] = [S.anchor, i].sort((a, b) => a - b); L.slice(a, b + 1).forEach(x => S.sel.add(x))} else {S.sel.has(L[i]) ? S.sel.delete(L[i]) : S.sel.add(L[i]); S.anchor = i} navigator.vibrate?.(8); draw(); pull()}

let hold, held;
document.addEventListener('pointerdown', e => {const b = e.target.closest('[data-open]'); held = false; if (b && e.pointerType == 'touch') hold = setTimeout(() => {held = true; tie(+b.dataset.open)}, 380)});
['pointerup','pointercancel','scroll'].forEach(n => document.addEventListener(n, () => clearTimeout(hold), true));
document.addEventListener('contextmenu', e => {if (e.target.closest('#list')) e.preventDefault()});
document.addEventListener('click', e => {
  const b = e.target.closest('button,a,[data-close]'); if (!b) return; const d = b.dataset;
  if (b.id == 'viewBtn') {S.grid = !S.grid; return draw()} if (b.id == 'themeBtn') return theme();
  if (b.classList.contains('brand')) {e.preventDefault(); return go([root])}
  if ('close' in d) return close(); if ('upDemo' in d) return upload(); if ('add' in d) return add(); if ('find' in d) return find();
  if (d.up) return go(S.path.slice(0, +d.up + 1));
  if (d.tie) return tie(+d.tie, e.shiftKey);
  if (d.open) {if (held) return held = false; const i = +d.open, x = items()[i]; if (x.up) return; if (S.sel.size && !('force' in d) && !desk()) return tie(i); if (e.metaKey || e.ctrlKey || e.shiftKey) return tie(i, e.shiftKey); if (desk() && !S.grid && x.kind != 'folder' && !('force' in d) && S.cur != i) {S.cur = i; return draw()} return open(x)}
  if (d.more) {S.cur = +d.more; const x = items()[S.cur]; return sheet(x.name, it('down','Download','data-act="Download"') + it('move','Move','data-act="Move"') + it('pen','Rename','data-act="Rename"') + it('trash','Delete','data-act="Delete"'))}
  if (d.act) return act(d.act);
  if (d.sort) {S.dir = S.sort == d.sort ? -S.dir : 1; S.sort = d.sort; return draw()}
  if ('ladder' in d) return sheet('Go to', S.path.slice(0, -1).map((p, i) => it('folder', esc(p.name), `data-up="${i}"`)).join('') + root.kids.filter(k => k.kids && !S.path.includes(k)).map(k => it('folder', esc(k.name), `data-place="${esc(k.name)}"`)).join(''));
  if (d.place) {const k = root.kids.find(k => k.name == d.place); if (d.place == 'Home') return go([root]); return k ? go([root, k]) : toast(`${d.place} is not in this prototype`)}
});
document.addEventListener('keydown', e => {
  if ((e.metaKey || e.ctrlKey) && e.key == 'k') {e.preventDefault(); return find()}
  if (e.key == 'Escape') {if ($('#layer').innerHTML) return close(); S.sel.clear(); return draw()}
  if ($('.strip')) {const d = {ArrowRight:1, ArrowLeft:-1}[e.key]; return d && S.step(d)} if ($('#layer').innerHTML || e.target.matches('input')) return;
  const L = items(), d = {ArrowDown:1, j:1, ArrowUp:-1, k:-1}[e.key];
  if (d) {e.preventDefault(); S.cur = Math.max(0, Math.min(L.length - 1, S.cur + d)); draw(); $$('.row')[S.cur]?.scrollIntoView({block:'nearest'}); $('#list').focus({preventScroll:true})}
  if (e.key == '/') {e.preventDefault(); find()}
  if (!e.target.matches('button')) {if (e.key == ' ' && S.cur >= 0) {e.preventDefault(); tie(S.cur)} if (e.key == 'Enter' && S.cur >= 0) open(L[S.cur])}
  if (e.key == 'Backspace' && S.path.length > 1) go(S.path.slice(0, -1)); if (e.key == 'Delete') act('Delete');
});
let dc = 0; addEventListener('dragenter', e => {e.preventDefault(); dc++; $('#drop p').textContent = `Drop to upload to ${here().name}`; $('#drop').classList.add('show')}); addEventListener('dragleave', () => {if (!--dc) $('#drop').classList.remove('show')}); addEventListener('dragover', e => e.preventDefault()); addEventListener('drop', e => {e.preventDefault(); dc = 0; $('#drop').classList.remove('show'); upload()});
addEventListener('scroll', () => requestAnimationFrame(cord), true); addEventListener('resize', draw);
if (matchMedia('(prefers-color-scheme:dark)').matches) document.documentElement.dataset.theme = 'dark';
draw(); document.fonts?.ready.then(cord);
