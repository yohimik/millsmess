import { MillsClient, loadGameWasm, issueGuestToken, listRegions, regionSocket, roomRegion } from '@millsmess/client/browser';
import { Media, type Person } from './media.ts';
import { whiteboard, type Rules } from './board.ts';

interface State {
  self: string; teacher: string; people: Person[]; rooms: string[];
  page: number; board: number; ended: boolean;
}
const el = (id: string) => document.getElementById(id)!;
const input = (id: string) => el(id) as HTMLInputElement;
const button = (id: string) => el(id) as HTMLButtonElement;
const visit = el('visit') as HTMLSelectElement;
const dialog = el('newRoom') as HTMLDialogElement;
const url = new URL(location.href);
if (url.hostname === 'classroom.millsmess.dev' || url.hostname.startsWith('classroom-notary-')) {
  el('recording').hidden = el('recordingStatus').hidden = false;
  input('acceptRecording').required = true;
}
const invite = url.searchParams.get('room');
const servers = el('servers') as HTMLFieldSetElement;
const discovery = listRegions().catch(() => undefined);
const preset = url.searchParams.get('region');
const regionName = (region: string) => region === 'eu' ? 'Europe' : 'US';
function choose(region: string) {
  input(region === 'eu' ? 'eu' : 'us').checked = true;
}
if (invite) {
  servers.disabled = true;
  choose(invite.startsWith('01') ? 'eu' : 'us');
} else {
  let selected = preset === 'us' || preset === 'eu';
  if (selected) choose(preset!);
  servers.onchange = () => { selected = true; };
  void discovery.then(directory => {
    if (!directory) return;
    if (!selected) choose(directory.defaultId);
    for (const key of ['us','eu']) input(key).disabled = !directory.regions.some(r => r.regionId === key);
  });
}
const id = () => crypto.randomUUID();
let timeout = 0;
function notify(message: string) {
  el('notice').textContent = message;
  el('notice').hidden = false;
  clearTimeout(timeout);
  timeout = window.setTimeout(() => el('notice').hidden = true, 4300);
}
function options(select: HTMLSelectElement, rooms: string[], room: number) {
  select.replaceChildren(...rooms.map((name,i) => new Option(name,String(i),false,i === room)));
}

function render(state: State, media: Media, send: (op: string, data?: object) => void) {
  const me = state.people.find(p => p.id === state.self)!;
  const teacher = me.id === state.teacher;
  const others = state.people.filter(p => p.room === me.room && p !== me);
  const pages = Math.ceil(others.length/10);
  el('roomTitle').textContent = state.rooms[me.room];
  el('identity').textContent = me.name + (teacher ? ' · Teacher' : ' · Student');
  for (const key of ['copy','create','visit','clear']) el(key).hidden = !teacher;
  if (teacher) {
    options(visit,state.rooms,me.room);
    visit.onchange = () => send('move',{target:me.id,room:Number(visit.value)});
    el('clear').onclick = () => send('clear');
    el('roomForm').onsubmit = e => {
      e.preventDefault();
      const name = input('roomName').value.trim();
      if (!name || state.rooms.some(room => room.toLowerCase() === name.toLowerCase())) {
        input('roomName').setCustomValidity('Choose a unique room name.');
        input('roomName').reportValidity();
        return;
      }
      send('room',{name});
      dialog.close();
      input('roomName').value = '';
    };
  }
  el('count').textContent = 'In this room · ' + (others.length+1);
  el('pager').hidden = pages <= 1;
  el('page').textContent = (state.page+1)+' / '+pages;
  button('prev').disabled = state.page === 0;
  button('next').disabled = state.page+1 >= pages;
  el('prev').onclick = () => send('page',{page:state.page-1});
  el('next').onclick = () => send('page',{page:state.page+1});
  media.sync(me,others,others.slice(10*state.page,10*state.page+10));
  el('peopleTitle').textContent = (teacher ? 'All participants' : 'People') + ' · ' + state.people.length;
  const list = document.createDocumentFragment();
  for (const p of state.people) {
    const row = document.createElement('div');
    row.className = 'person';
    const title = document.createElement('div');
    title.className = 'row';
    const name = document.createElement('strong');
    name.textContent = p.name + (p === me ? ' (you)' : '') + (p.id === state.teacher ? ' · Teacher' : '');
    title.append(name);
    row.append(title);
    if (teacher && p !== me) {
      const room = document.createElement('select');
      room.setAttribute('aria-label','Move '+p.name);
      options(room,state.rooms,p.room);
      room.onchange = () => send('move',{target:p.id,room:Number(room.value)});
      title.append(room);
      const buttons = document.createElement('div');
      buttons.className = 'buttons';
      for (const [op,label] of [['micLock','mic'],['videoLock','camera'],['draw','drawing']] as const) {
        const control = document.createElement('button');
        const prefix = op === 'draw' ? (p[op] ? 'Disable ' : 'Allow ') : (p[op] ? 'Unlock ' : 'Lock ');
        control.textContent = prefix+label;
        control.className = p[op] ? op === 'draw' ? 'active' : 'locked' : '';
        control.onclick = () => send(op,{target:p.id,value:!p[op]});
        buttons.append(control);
      }
      row.append(buttons);
    }
    list.append(row);
  }
  el('people').replaceChildren(list);
  return me;
}

async function enter(name: string) {
  let media: Media | undefined, ws: MillsClient | undefined;
  let board: ReturnType<typeof whiteboard> | undefined;
  let timer = 0, deadline = 0, closed = false;
  function close(reason: string) {
    if (closed) return;
    closed = true;
    clearTimeout(deadline);
    clearInterval(timer);

    media?.close();
    ws?.disconnect();
    document.body.classList.remove('live');
    el('actions').hidden = el('lesson').hidden = true;
    el('help').hidden = el('home').hidden = false;
    el('hint').textContent = reason;
    if (invite) el('verb').textContent = 'Go to homepage';
    else el('verb').textContent = 'Create classroom';
    button('submit').disabled = false;
    servers.disabled = !!invite;
    if (invite) el('enter').onsubmit = e => { e.preventDefault(); location.assign(location.pathname); };
  }
  try {
    const [guest,directory,rules] = await Promise.all([
      issueGuestToken(), discovery.then(d => d ?? listRegions()),
      loadGameWasm<Rules>('/classroom.wasm',{step:2}),
    ]);
    const region = invite ? roomRegion(invite) : input('eu').checked ? 'eu' : 'us';
    el('region').textContent = regionName(region);
    ws = await MillsClient.connect(guest.token,{
      socketURL: regionSocket(directory, region),
      onDescription(description,stream) {
        media?.peers.get(stream)?.setRemoteDescription(description).catch(e => notify(e.message));
      },
      onCandidates(candidates,stream) {
        for(const candidate of candidates) media?.peers.get(stream)?.addIceCandidate(candidate).catch(e => notify(e.message));
      },
      onError: e => notify(e.message),
      onClose: () => close('The classroom connection closed.'),
    });
    const client = ws;
    window.addEventListener('pagehide',() => close('You left the classroom.'),{once:true});
    const started = Date.now();
    async function wake<T>(request: () => Promise<T>) {
      for (;;) {
        if (closed) throw Error('Disconnected');
        try { return await request(); }
        catch(e) {
          const seconds = Math.floor((Date.now()-started)/1000);
          if (!(e instanceof Error) || e.message !== 'engine-starting' || seconds >= 300) throw e;
          el('hint').textContent = 'Starting the ' + regionName(region) + ' server… ' + seconds + ' s';
          await new Promise(resolve => setTimeout(resolve,3000));
        }
      }
    }
    let roomId = invite;
    if (!roomId) {
      const creationId = id();
      const created = await wake(() => client.createRoom({gameId:'classroom',regionId:client.region,idempotencyKey:creationId,
        settings:{visibility:'unlisted',maxPlayers:0,maxSpectators:0}}));
      roomId = created.roomId;
      await ws.startSession({roomId,idempotencyKey:id()});
    }
    const joinId = id(), room = roomId;
    const result = await wake(() => client.joinRoom({roomId:room,role:'player',simulationEncodings:['binary'],idempotencyKey:joinId}));
    const ticket = result.ticket;
    await ws.attach({protocol:1,supported:[1],schemaHash:result.schemaHash,clientBuild:'classroom',
      transport:'webrtc-unordered',simulationEncodings:['binary'],nextInputSequence:'1',ticket});
    url.searchParams.delete('region');
    url.searchParams.set('room',roomId);
    el('copy').onclick = async () => {
      try { await navigator.clipboard.writeText(url.href); notify('Invite link copied'); }
      catch { window.prompt('Copy this link to invite students',url.href); }
    };
    el('leave').onclick = () => { close('You left the classroom.'); location.assign(location.pathname); };
    const pc = new RTCPeerConnection({iceServers:[]});
    const ordered = pc.createDataChannel('webrtc-ordered');
    const fast = pc.createDataChannel('webrtc-unordered',{ordered:false,maxRetransmits:0});
    const send = (op:string,data:object={}) => {
      if (ordered.readyState === 'open') ordered.send(new TextEncoder().encode(JSON.stringify({op,...data})));
    };
    media = new Media(ws,ticket,send,notify);
    for (const device of ['mic','video'] as const) {
      const control = button(device);
      control.onclick = async () => {
        if (control.ariaBusy === 'true') return;
        control.ariaBusy = 'true';
        await media!.toggle(device);
        control.ariaBusy = 'false';
      };
    }
    board = whiteboard(document.querySelector('canvas')!,rules);
    let decoder = new TextDecoder(), partial = '';
    ordered.binaryType = fast.binaryType = 'arraybuffer';
    ordered.onmessage = ({data}) => {
      const view = new DataView(data);
      const kind = view.getUint8(0);
      if (kind === 3) return board!.state.reconcile(view,true);
      if (kind & 4) { partial = ''; decoder = new TextDecoder(); }
      partial += decoder.decode(new Uint8Array(data,1),{stream:(kind & 2) === 0});
      if (!(kind & 2)) return;
      const state: State = JSON.parse(partial);
      partial = '';
      if (state.ended) return close('Your teacher ended this lesson.');
      const me = render(state,media!,send);
      board!.update(state.board,me.draw);
      clearTimeout(deadline);
      document.body.classList.add('live');
      el('home').hidden = el('help').hidden = true;
      el('lesson').hidden = el('actions').hidden = false;
    };
    fast.onmessage = ({data}) => board!.state.reconcile(new DataView(data),false);
    ordered.onopen = () => send('join',{name});
    ordered.onclose = () => close('The classroom connection closed.');
    const ready = () => { if (fast.readyState === 'open') fast.send(Uint8Array.of(0)); };
    fast.onopen = ready;
    timer = window.setInterval(() => {
      if (fast.readyState !== 'open' || fast.bufferedAmount >= 8192) return;
      const frame = board!.state.inputFrame();
      if (frame) fast.send(frame);
    }, 20);
    deadline = window.setTimeout(() => close('Could not connect to the classroom over WebRTC.'),20000);
    await media.offer(65535,pc);
  } catch(e) {
    close(invite ? 'This classroom is unavailable. Ask your teacher for a new link.' :
      'Unable to create classroom. ' + (e instanceof Error ? e.message : 'Try again.'));
  }
}

if (invite) {
  el('headline').innerHTML = 'Join your<br><em>classroom.</em>';
  el('intro').textContent = 'Enter your name to join the lesson. Your camera and microphone will start off.';
  el('verb').textContent = 'Join classroom';
  el('hint').textContent = 'You’ll join as a student.';
}
el('help').onclick = () => (el('guide') as HTMLDialogElement).showModal();
el('create').onclick = () => dialog.showModal();
el('cancel').onclick = () => dialog.close();
input('roomName').oninput = () => input('roomName').setCustomValidity('');
el('enter').onsubmit = e => {
  e.preventDefault();
  const name = input('name').value.trim();
  if (!name) { input('name').focus(); return; }
  button('submit').disabled = true;
  servers.disabled = true;
  el('verb').textContent = 'Connecting…';
  void enter(name);
};
