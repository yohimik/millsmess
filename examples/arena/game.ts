import { LocalShip, Steering, Pickups } from './steering.ts';
import { BinaryView, SessionLink, type WebTransport, MillsClient, listRegions, regionSocket, roomRegion, issueGuestToken, loadGameWasm, WasmSessionRunner } from '@millsmess/client/browser';
import { destination, unpack, type Snapshot } from './wire.ts';
const baseline = new BinaryView();
let pending: {sequence: number; bytes: Uint8Array; sent: number} | undefined;
function $(id: 'camera' | 'invite' | 'mic' | 'play'): HTMLButtonElement;
function $(id: string): HTMLElement;
function $(id: string) {
  return document.getElementById(id)!;
}
const canvas = document.querySelector('canvas')!,
  ctx = canvas.getContext('2d')!;
const palette = ['#93ffbf', '#ff89b9', '#8bb1ff', '#eb9dff', '#ff9e74', '#8ff3ff'];
const labels = ['Lime', 'Rose', 'Cobalt', 'Iris', 'Ember', 'Ice'];
let pickups: Pickups, bonus = 0;
let lastSteering = 0;
let ws: MillsClient, ship: LocalShip, me: string, room: string, state: Snapshot;
let attached = false,
  ticket: string,
  updated = 0,
  target: [number, number] | null = null,
  lastBoard: string;
const ids = () => crypto.randomUUID();
const keys = new Steering();
const positions = new Map<string, { x: number; y: number; a: number }>();
const answers = new Map<number, RTCPeerConnection>();
const setup = $('setup') as HTMLFormElement;
$('network').onclick = () => {
  const open = document.body.classList.toggle('show-network');
  $('network').setAttribute('aria-expanded', String(open));
};
const params = new URL(location.href).searchParams;
const invite = params.get('room');
const protocol = () => setup.querySelector<HTMLInputElement>('input[name=mode]:checked')!.value as WebTransport;
let link: SessionLink, timer: ReturnType<typeof setInterval>;
function display(id: string, value: number) {
  const label = Number.isFinite(value) ? Math.round(value) + ' ms' : 'Offline';
  $(id).textContent = label;
  if (id === link?.protocol) $('network').textContent = label + ' ▾';
}
// Skip slow or hidden lobby probes. The session has its own persistent links.
function monitor(id: string, sample: () => Promise<number>) {
  let busy = false;
  const refresh = async () => {
    if (busy || document.hidden || !$(id).getClientRects().length) return;
    busy = true;
    try { display(id, await sample()); }
    catch { display(id, NaN); }
    finally { busy = false; }
  };
  void refresh();
  const interval = setInterval(refresh, 1000);
  window.addEventListener('pagehide', () => clearInterval(interval), {once:true});
}
// Resource Timing starts at request transmission even on a cold connection.
// Warm once for browsers without detailed resource timings.
function roundTrip(url: URL, method: 'HEAD' | 'GET') {
  let warm = false;
  return async () => {
    const request = async () => {
      const before = performance.now();
      const response = await fetch(url, {method, credentials:'omit', cache:'no-store',
        redirect:'error', signal:AbortSignal.timeout(5000)});
      if (response.status !== 204) throw Error('Probe unavailable');
      const elapsed = performance.now() - before;
      const timing = performance.getEntriesByName(url.href).at(-1) as PerformanceResourceTiming | undefined;
      if (timing && timing.startTime >= before && timing.requestStart && timing.responseStart > timing.requestStart)
        return timing.responseStart - timing.requestStart;
      return elapsed;
    };
    try {
      if (!warm) { await request(); warm = true; }
      return await request();
    } catch (error) {
      warm = false;
      throw error;
    }
  };
}
async function choose() {
  monitor('notary', roundTrip(new URL('/ping', location.href), 'GET'));
  const directory = await listRegions();
  const region = invite ? roomRegion(invite) : params.get('region') || directory.defaultId;
  for (const { regionId: id } of directory.regions) {
    const row = document.createElement('label');
    row.innerHTML = '<input type="radio" name="server"><span></span><output>…</output>';
    const button = row.querySelector('input')!;
    button.value = id;
    button.checked = region === id;
    row.querySelector('span')!.textContent = id === 'us' ? 'US' : 'Europe';
    row.querySelector('output')!.id = 'ping-' + id;
    $('servers').append(row);
    const url = new URL(regionSocket(directory, id), location.href);
    url.protocol = url.protocol.replace('ws','http');
    monitor('ping-'+id, roundTrip(url, 'HEAD'));
  }
  $('region').textContent = invite || 'US + EU';
  if (params.get('mode')) {
    for(const input of setup.querySelectorAll<HTMLInputElement>('input[name=mode]')) if(input.value===params.get('mode')) input.checked=true;
  }
  $('play').disabled = false;
  if (invite || params.get('play')==='1') setup.requestSubmit();
}
let joining = false;
setup.onsubmit = e => {
  e.preventDefault();
  if (attached) {
    const u = new URL(location.href);
    u.searchParams.delete('room');
    u.searchParams.set('region',setup.querySelector<HTMLInputElement>('input[name=server]:checked')!.value);
    u.searchParams.set('mode',protocol()); u.searchParams.set('play','1');
    location.assign(u); return;
  }
  if (joining) {
    ws?.disconnect();
    location.replace('/');
    return;
  }
  joining = true;
  $('play').textContent='Cancel';
  $('status').textContent='Connecting';
  $('overlay').textContent='Connecting to the arena…';
  start().catch(e=>failed(e.message));
};
function snapshot(tick:number,ack:number,next:Snapshot) {
  if(tick<=updated) return;
  updated=tick; state=next;
  if (pending && ack >= pending.sequence) pending = undefined;
  const self = state.Players.find(p=>p.ID===me);
  if (self) ship.reconcile(tick, ack, [self.X, self.Y]);
  predictPickups(performance.now(), true);
}
function predictPickups(now: number, refresh = false) {
  const local = ship.sample(1);
  if (local) pickups.update(state.Stars, [Math.round(local.x), Math.round(local.y)], now);
  const next = pickups.bonus(now);
  if (!refresh && bonus === next) return;
  bonus = next;
  updateBoard();
}
async function wake<T>(call:()=>Promise<T>) {
  const started = Date.now();
  for(;;) {
    try{return await call()}
    catch(e){
      if(!(e instanceof Error)||e.message!=='engine-starting'||Date.now()-started>=300000)throw e;
      $('overlay').textContent='Starting regional server… '+Math.floor((Date.now()-started)/1000)+' s';
      await new Promise(resolve=>setTimeout(resolve,3000));
    }
  }
}
async function start() {
  const mode=protocol(), selected=setup.querySelector<HTMLInputElement>('input[name=server]:checked')!.value;
  const [guest, session, directory] = await Promise.all([
    issueGuestToken(),
    loadGameWasm<{
      step(x: number, y: number, tx: number, ty: number): number;
      hit(x: number, y: number, sx: number, sy: number): number;
    }>('/skiff.wasm', {step: 4, hit: 4}),
    listRegions(),
  ]);
  ship = new LocalShip(new WasmSessionRunner(session.step));
  pickups = new Pickups(session.hit);
  room = params.get('room') ?? '';
  me = guest.playerId;
  ws = await MillsClient.connect(guest.token, {
    socketURL: regionSocket(directory, room ? roomRegion(room) : selected),
    onClose() {
      clearInterval(timer);
      answers.get(65535)?.close();
      stopVideo();
      if (attached || $('status').textContent === 'Connecting') {
        failed(attached && performance.now() - lastSteering >= 120_000
          ? 'Disconnected after 2 minutes without steering.' : 'Connection closed');
      }
    },
    onError: videoError,
    onDescription(description, stream) {
      answers.get(stream)?.setRemoteDescription(description).catch(videoError);
    },
    onCandidates(candidates, stream) {
      for (const candidate of candidates) answers.get(stream)?.addIceCandidate(candidate).catch(videoError);
    },
    onState({tick,data,ack}) {
      const view = baseline.apply(+tick, Uint8Array.from(atob(data.payload), ch => ch.charCodeAt(0)));
      if (view) snapshot(+tick, +ack.ackInputSequence, unpack(view));
    },
  });
  const region = ws.region;
  $('region').textContent = region.toUpperCase() + ' / WASM';
  if (!room) {
    const created = await wake(()=>ws.createRoom({
      gameId: 'skiff',
      regionId: region,
      idempotencyKey: ids(),
      settings: { visibility: 'unlisted', maxPlayers: 6, maxSpectators: 0 },
    }));
    room = created.roomId;
    await ws.startSession({ roomId: room, idempotencyKey: ids() });
  }
  const result = await wake(()=>ws.joinRoom({
    roomId: room,
    role: 'player',
    simulationEncodings: ['binary'],
    idempotencyKey: ids(),
  }));
  ticket = result.ticket;
  $('mic').hidden = $('camera').hidden = !result.video;
  // Engine starts the idle window at attachment, before ICE negotiation.
  lastSteering = performance.now();
  await ws.attach({
    protocol: 1,
    supported: [1],
    schemaHash: result.schemaHash,
    clientBuild: 'web', transport:mode,
    simulationEncodings: ['binary'],
    nextInputSequence: '1',
    ticket,
  });
  link = new SessionLink(mode,ws,(tick,ack,payload)=>snapshot(tick,ack,unpack(payload)),display,true);
  const pc=new RTCPeerConnection({iceServers:[]});
  const probe = async () => {
    if (!ws.connected) return;
    void pc.getStats().then(stats => {
      stats.forEach(report => {
        if (report.type !== 'transport') return;
        const pair = stats.get(report.selectedCandidatePairId);
        if (pair?.currentRoundTripTime == null) return;
        const protocol = stats.get(pair.remoteCandidateId)?.protocol?.toUpperCase();
        $('ice').textContent = 'ICE · ' + protocol + ' ' + Math.round(pair.currentRoundTripTime * 1000) + ' ms';
      });
    }).catch(() => { $('ice').textContent = ''; });
    try { await link.ping(); }
    catch { display('websocket',NaN); }
  };
  answers.set(65535,pc);
  for (const kind of ['webrtc-ordered','webrtc-unordered'] as const) {
    const dc=pc.createDataChannel(kind,kind==='webrtc-ordered'?{ordered:true}:{ordered:false,maxRetransmits:0});
    dc.binaryType='arraybuffer';
    link.bind(kind,dc);
    if (kind === mode) dc.onopen=probe;
    dc.onclose=()=>display(kind,NaN);
  }
  await pc.setLocalDescription(await pc.createOffer());
  ws.offer(pc,ticket,65535);
  timer=setInterval(probe,1000);
  void probe();
  joining = false;
  attached = true;
  document.body.classList.add('playing');
  if (matchMedia('(pointer:coarse)').matches) window.scrollTo(0,0);
  if (state) syncVideo();
  $('hint').textContent = 'Playing via '+mode+' · Apply starts a new room';
  $('play').textContent='Apply →';
  $('play').disabled=false;
  setTimeout(()=>{if(attached&&!state)failed('Game channel unavailable. Try WebSocket.')},15000);
  $('overlay').hidden = true;
  $('status').textContent = 'Room ' + room;
  $('invite').disabled = false;
}
function failed(reason: string) {
  attached = false;
  keys.clear();
  document.body.classList.remove('playing');
  clearInterval(timer);
  $('status').textContent = 'Offline';
  joining = false;
  $('play').disabled = true;
  $('play').textContent = 'Play →';
  ws?.disconnect();
  $('overlay').hidden = false;
  $('overlay').textContent = reason;
  const b = document.createElement('button');
  b.textContent = 'Start a new room';
  b.onclick = () => location.assign('/');
  $('overlay').append(b);
}
$('invite').onclick = async () => {
  const url = new URL(location.href);
  url.searchParams.set('room', room);
  try {
    await navigator.clipboard.writeText(url.href);
    $('invite').lastChild!.textContent = 'Copied!';
    setTimeout(() => ($('invite').lastChild!.textContent = 'Copy invite'), 1500);
  } catch {
    $('notice').textContent = url.href;
  }
};
function updateBoard() {
  const list = state.Players.map(p => p.ID === me ? {...p, Score: p.Score + bonus} : p).toSorted((a, b) => b.Score - a.Score);
  const key = JSON.stringify(list.map((p) => [p.ID, p.Seat, p.Score, p.Camera])) + state.Node;
  if (key === lastBoard) return;
  lastBoard = key;
  $('node').textContent = state.Node.toUpperCase() + '   /   30 HZ';
  $('count').textContent = list.length + ' / 6';
  $('pilots').replaceChildren(
    ...list.map((p) => {
      const li = document.createElement('li'),
        score = document.createElement('span');
      li.style.setProperty('--color', palette[p.Seat]);
      li.textContent = p.ID === me ? 'You' : labels[p.Seat];
      score.textContent = String(p.Score);
      li.append(score);
      return li;
    }),
  );
  syncVideo();
}
function move(e: PointerEvent) {
  const r = canvas.getBoundingClientRect();
  target = [
    Math.round(((e.clientX - r.left) * 960) / r.width),
    Math.round(((e.clientY - r.top) * 540) / r.height),
  ];
}
canvas.onpointerdown = e => {
  if (!e.isPrimary || !attached) return;
  keys.clear();
  canvas.setPointerCapture(e.pointerId);
  move(e);
};
canvas.onpointermove = e => {
  if (e.isPrimary && canvas.hasPointerCapture(e.pointerId)) move(e);
};
window.onkeydown = (e) => {
  if (!attached || e.defaultPrevented || e.altKey || e.ctrlKey || e.metaKey || e.isComposing) return;
  if (e.target instanceof HTMLElement && (e.target.isContentEditable || e.target.matches('input, select, textarea'))) return;
  if (keys.press(e.key.toLowerCase(), e.repeat)) e.preventDefault();
};
window.onkeyup = e => keys.release(e.key.toLowerCase());
window.onblur = () => keys.clear();
document.addEventListener('visibilitychange', () => { if (document.hidden) keys.clear(); });
function simulate() {
  if (!attached || !state || !ws.connected) return;
  const input = ship.advance(keys.sample(), target ?? undefined);
  target = null;
  if (input) {
    lastSteering = performance.now();
    pending = {sequence: ship.sequence, bytes: destination(...input), sent: -Infinity};
  }
  // An isolated tap must still reach the server if one datagram is lost.
  if (!pending || performance.now() - pending.sent < 150) return;
  pending.sent = performance.now();
  try { link.input(pending.sequence, updated, pending.bytes); } catch { failed('Game channel closed'); }
}
const sky = document.createElement('canvas');
sky.width = 1440;
sky.height = 810;
const bg = sky.getContext('2d')!;
bg.scale(1.5, 1.5);
const gradient = bg.createRadialGradient(320, 130, 0, 320, 130, 720);
gradient.addColorStop(0, '#2f315c');
gradient.addColorStop(0.55, '#1c203f');
gradient.addColorStop(1, '#111528');
bg.fillStyle = gradient;
bg.fillRect(0, 0, 960, 540);
for (let i = 0; i < 580; i++) {
  bg.fillStyle = 'rgba(190,205,255,' + Math.random() * 0.6 + ')';
  bg.fillRect(Math.random() * 960, Math.random() * 540, 1 + Math.random(), 1.4);
}
bg.strokeStyle = '#a5ace32a';
bg.lineWidth = 1;
for (let i = 0; i < 6; i++) {
  bg.beginPath();
  bg.ellipse(192, 45, 158 + i * 101, 118 + i * 75, -0.4, 0, Math.PI * 2);
  bg.stroke();
}
function planet(x: number, y: number, r: number, light: string, dark: string) {
  bg.save();
  bg.translate(x, y);
  bg.rotate(-0.43);
  const g = bg.createLinearGradient(-r, -r, r, r);
  g.addColorStop(0, light);
  g.addColorStop(0.7, dark);
  g.addColorStop(1, '#11152b');
  bg.fillStyle = g;
  bg.beginPath();
  bg.arc(0, 0, r, 0, Math.PI * 2);
  bg.fill();
  bg.strokeStyle = light + '80';
  bg.lineWidth = r * 0.11;
  bg.beginPath();
  bg.ellipse(0, 0, r * 1.6, r * 0.34, 0, -0.26, Math.PI + 0.3);
  bg.stroke();
  bg.restore();
}
planet(128, 70, 53, '#796acc', '#393561');
planet(810, 524, 105, '#407992', '#202943');
planet(875, 90, 17, '#724d97', '#32264d');
ctx.scale(1.5, 1.5);
const tickMs = 1000 / 30;
let last = performance.now(), budget = 0;
function draw(t: number) {
  requestAnimationFrame(draw);
  const elapsed = Math.max(0, Math.min(100, t - last));
  last = t;
  budget += elapsed;
  while (budget >= tickMs) {
    budget -= tickMs;
    simulate();
  }
  const blend = 1 - Math.exp(-elapsed / 30);
  ctx.drawImage(sky, 0, 0, 960, 540);
  if (!state) return;
  predictPickups(t);
  for (const [i, [x, y]] of state.Stars.entries()) {
    if (pickups.hidden(i, t)) continue;
    ctx.save();
    ctx.translate(x, y);
    ctx.rotate(0.16 * Math.sin(t * 0.002 + x));
    ctx.shadowColor = '#ffad25';
    ctx.shadowBlur = 21;
    ctx.fillStyle = '#ffcf65';
    ctx.beginPath();
    for (let i = 0; i < 8; i++) {
      const a = (i * Math.PI) / 4,
        r = i % 2 ? 4 : 11 + Math.sin(t * 0.004 + y);
      ctx.lineTo(Math.cos(a) * r, Math.sin(a) * r);
    }
    ctx.closePath();
    ctx.fill();
    ctx.fillStyle = '#fff8c0';
    ctx.fillRect(-2, -2, 4, 4);
    ctx.restore();
  }
  for (const p of state.Players) {
    const pos = positions.get(p.ID) || { x: p.X, y: p.Y, a: -0.7 };
    const local = p.ID === me ? ship.sample(budget / tickMs) : undefined;
    const dx = local ? local.dx : p.X - pos.x;
    const dy = local ? local.dy : p.Y - pos.y;
    if (Math.hypot(dx, dy) > 1) pos.a = Math.atan2(dy, dx);
    pos.x = local ? local.x : pos.x + dx * blend;
    pos.y = local ? local.y : pos.y + dy * blend;
    positions.set(p.ID, pos);
    ctx.save();
    ctx.translate(pos.x, pos.y);
    ctx.fillStyle = palette[p.Seat];
    ctx.textAlign = 'center';
    ctx.font = 'bold 12px monospace';
    ctx.fillText(p.ID === me ? 'YOU' : labels[p.Seat], 0, -26);
    ctx.rotate(pos.a);
    ctx.shadowColor = palette[p.Seat];
    ctx.shadowBlur = 16;
    ctx.beginPath();
    ctx.moveTo(20, 0);
    ctx.lineTo(-14, -13);
    ctx.lineTo(-7, 0);
    ctx.lineTo(-14, 13);
    ctx.closePath();
    ctx.fill();
    ctx.fillStyle = '#141b38';
    ctx.beginPath();
    ctx.arc(2, 0, 4, 0, Math.PI * 2);
    ctx.fill();
    ctx.fillStyle = 'white';
    ctx.fillRect(-15, -2, -5 - Math.min(24, Math.hypot(dx, dy)), 4);
    ctx.restore();
  }
}
requestAnimationFrame(draw);
choose().catch(e=>failed(e.message));
window.onpagehide = () => {
  clearInterval(timer);
  answers.get(65535)?.close();
  stopVideo();
  ws?.disconnect();
};

let camera: MediaStream | null = null,
  streamID = 1;
const receivers = new Map<string, () => void>();
function videoError() {
  $('notice').textContent = 'Camera or microphone unavailable. You can keep playing.';
}
function showVideo(media: MediaStream, muted: boolean) {
  const el = document.createElement('video');
  el.autoplay = true;
  el.playsInline = true;
  el.muted = muted;
  el.srcObject = media;
  if (muted && !media.getVideoTracks().length) el.hidden=true;
  $('videos').append(el);
  return el;
}
async function negotiate(source: string, local?: MediaStream) {
  const pc = new RTCPeerConnection(),
    stream = ++streamID;
  const media = local || new MediaStream();
  const el = showVideo(media, !!local);
  answers.set(stream, pc);
  receivers.set(source, () => {
    pc.close();
    answers.delete(stream);
    el.remove();
    receivers.delete(source);
  });
  pc.ontrack = ({track}) => {
    media.addTrack(track);
    el.play().catch(()=>{el.controls=true; $('notice').textContent='Press play to hear room audio.'});
  };
  for (const kind of ['video', 'audio']) {
    const track = local?.getTracks().find((t) => t.kind === kind);
    const tr = pc.addTransceiver(track || kind, { direction: local ? (track ? 'sendonly' : 'inactive') : 'recvonly' });
    const codec = kind === 'video' ? 'video/vp8' : 'audio/opus';
    const codecs = RTCRtpReceiver.getCapabilities(kind)?.codecs.filter(
      (c) => c.mimeType.toLowerCase() === codec,
    );
    if (codecs?.length) tr.setCodecPreferences(codecs);
  }
  await pc.setLocalDescription(await pc.createOffer());
  if (answers.has(stream)) ws.offer(pc, ticket, stream, source);
}
function syncVideo() {
  if (!attached || $('mic').hidden) return;
  const active = new Set(state.Players.filter((p) => p.Camera && p.ID !== me).map((p) => p.Camera));
  for (const [key, remove] of receivers) if (key && !active.has(key)) remove();
  for (const key of active) if (!receivers.has(key)) negotiate(key).catch(videoError);
}
function stopVideo() {
  camera?.getTracks().forEach(t=>t.stop());
  camera = null;
  for (const close of receivers.values()) close();
  $('mic').textContent='Unmute';
  $('mic').setAttribute('aria-pressed','false');
  $('camera').textContent='Camera';
}
// Listen to the room without capturing anything. Only a deliberate click
// creates a local track. A second click stops and releases the device.
async function toggle(kind:'audio'|'video') {
  $('mic').disabled=$('camera').disabled=true;
  const local=camera??=new MediaStream();
  try {
    const current=local.getTracks().find(track=>track.kind===kind);
    if(current) {
      current.stop(); local.removeTrack(current);
    } else {
      const acquired=await navigator.mediaDevices.getUserMedia(kind==='audio'
        ?{audio:{echoCancellation:true,noiseSuppression:true}}:{video:{width:320,height:180}});
      for(const track of acquired.getTracks()) {
        if(camera===local && ws.connected)local.addTrack(track);
        else track.stop();
      }
    }
    receivers.get('')?.();
    if(local.getTracks().length) {
      await negotiate('',local);
    } else if (ws.connected) {
      ws.stopMedia(ticket,++streamID);
      for(const close of receivers.values())close();
      syncVideo();
    }
  } catch {
    videoError();
  } finally {
    const live=!!camera?.getAudioTracks().length;
    $('mic').textContent=live?'Mute':'Unmute';
    $('mic').setAttribute('aria-pressed',String(live));
    $('camera').textContent=camera?.getVideoTracks().length?'Camera off':'Camera';
    $('mic').disabled=$('camera').disabled=false;
  }
}
$('mic').onclick=()=>toggle('audio');
$('camera').onclick=()=>toggle('video');
