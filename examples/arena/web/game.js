// Generated from examples/arena/browser/game.ts. Edit the TypeScript source.
import { MillsClient, issueGuestToken, WasmSessionRunner } from '/client.js';
function $(id) {
    return document.getElementById(id);
}
const canvas = document.querySelector('canvas'), ctx = canvas.getContext('2d');
const palette = ['#93ffbf', '#ff89b9', '#8bb1ff', '#eb9dff', '#ff9e74', '#8ff3ff'];
const labels = ['Lime', 'Rose', 'Cobalt', 'Iris', 'Ember', 'Ice'];
let ws, runner, me, room, state;
let attached = false, ticket, seq = 0, updated = 0, target = null, lastBoard;
const ids = () => crypto.randomUUID();
const keys = new Set();
const positions = new Map();
const answers = new Map();
async function start() {
    const [guest, region, session] = await Promise.all([
        issueGuestToken(),
        fetch('/region').then((r) => r.text()),
        WasmSessionRunner.load('/skiff.wasm'),
    ]);
    runner = session;
    $('region').textContent = region.toUpperCase() + ' / WASM';
    me = guest.playerId;
    ws = await MillsClient.connect(guest.token, {
        onClose() {
            stopVideo();
            if (attached || $('status').textContent === 'Connecting')
                failed('Connection closed');
        },
        onError: videoError,
        onSignal({ data }, stream) {
            if (data.action === 'description')
                answers.get(stream)?.setRemoteDescription(JSON.parse(data.description)).catch(videoError);
        },
        onState({ tick, data, ack }) {
            if (+tick <= updated)
                return;
            updated = +tick;
            state = JSON.parse(atob(data.payload));
            const self = state.Players.find((p) => p.ID === me);
            if (self)
                runner.reconcile(updated, +ack.ackInputSequence, [self.X, self.Y]);
            updateBoard();
        },
    });
    room = new URL(location.href).searchParams.get('room') ?? '';
    if (!room) {
        const created = await ws.createRoom({
            gameId: 'skiff',
            regionId: region,
            idempotencyKey: ids(),
            settings: { visibility: 'unlisted', maxPlayers: 6, maxSpectators: 0 },
        });
        room = created.roomId;
        await ws.startSession({ roomId: room, idempotencyKey: ids() });
    }
    const result = await ws.joinRoom({
        roomId: room,
        role: 'player',
        simulationEncodings: ['json'],
        idempotencyKey: ids(),
    });
    ticket = result.ticket;
    $('camera').hidden = !result.video;
    await ws.attach({
        protocol: 1,
        supported: [1],
        schemaHash: result.schemaHash,
        clientBuild: 'web',
        simulationEncodings: ['json'],
        nextInputSequence: '1',
        ticket,
    });
    attached = true;
    $('overlay').hidden = true;
    $('status').textContent = 'Room ' + room;
    $('invite').disabled = false;
}
function failed(reason) {
    attached = false;
    $('status').textContent = 'Offline';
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
        $('invite').lastChild.textContent = 'Copied!';
        setTimeout(() => ($('invite').lastChild.textContent = 'Copy invite'), 1500);
    }
    catch {
        $('notice').textContent = url.href;
    }
};
function updateBoard() {
    const list = state.Players.toSorted((a, b) => b.Score - a.Score);
    const key = JSON.stringify(list.map((p) => [p.ID, p.Seat, p.Score, p.Camera])) + state.Node;
    if (key === lastBoard)
        return;
    lastBoard = key;
    $('node').textContent = state.Node.toUpperCase() + '   /   30 HZ';
    $('count').textContent = list.length + ' / 6';
    $('pilots').replaceChildren(...list.map((p) => {
        const li = document.createElement('li'), score = document.createElement('span');
        li.style.setProperty('--color', palette[p.Seat]);
        li.textContent = p.ID === me ? 'You' : labels[p.Seat];
        score.textContent = String(p.Score);
        li.append(score);
        return li;
    }));
    syncVideo();
}
function move(e) {
    const r = canvas.getBoundingClientRect();
    target = [
        Math.round(((e.clientX - r.left) * 960) / r.width),
        Math.round(((e.clientY - r.top) * 540) / r.height),
    ];
}
canvas.onpointerdown = move;
canvas.onpointermove = (e) => {
    if (e.buttons)
        move(e);
};
window.onkeydown = (e) => keys.add(e.key.toLowerCase());
window.onkeyup = (e) => keys.delete(e.key.toLowerCase());
window.onblur = () => keys.clear();
setInterval(() => {
    if (!attached || !state || !ws.connected)
        return;
    const self = state.Players.find((p) => p.ID === me);
    if (!self)
        return;
    const axis = (a, b) => Number(keys.has(a)) - Number(keys.has(b));
    const x = axis('d', 'a') || axis('arrowright', 'arrowleft'), y = axis('s', 'w') || axis('arrowdown', 'arrowup');
    const [px, py] = runner.position || [self.X, self.Y];
    if (x || y)
        target = [px + x * 24, py + y * 24];
    if (!target) {
        runner.predict(seq);
        return;
    }
    runner.predict(++seq, target);
    const bytes = new Uint8Array(4), view = new DataView(bytes.buffer);
    target.forEach((v, i) => view.setUint16(i * 2, Math.max(0, v)));
    ws.input({
        lane: 'unreliable-sequenced',
        kind: 'InputFrame',
        generation: '1',
        sequence: String(seq),
        tick: String(updated),
        ack: { ackSequence: String(updated), ackBits: 0 },
        data: { entries: [{ tickBack: 0, payload: btoa(String.fromCharCode(...bytes)) }], resync: false },
    });
    target = null;
}, 1000 / 30);
const sky = document.createElement('canvas');
sky.width = 1440;
sky.height = 810;
const bg = sky.getContext('2d');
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
function planet(x, y, r, light, dark) {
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
function draw(t) {
    requestAnimationFrame(draw);
    ctx.drawImage(sky, 0, 0, 960, 540);
    if (!state)
        return;
    for (const [x, y] of state.Stars) {
        ctx.save();
        ctx.translate(x, y);
        ctx.rotate(0.16 * Math.sin(t * 0.002 + x));
        ctx.shadowColor = '#ffad25';
        ctx.shadowBlur = 21;
        ctx.fillStyle = '#ffcf65';
        ctx.beginPath();
        for (let i = 0; i < 8; i++) {
            const a = (i * Math.PI) / 4, r = i % 2 ? 4 : 11 + Math.sin(t * 0.004 + y);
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
        const [x, y] = p.ID === me && runner.position ? runner.position : [p.X, p.Y];
        const dx = x - pos.x, dy = y - pos.y;
        if (Math.hypot(dx, dy) > 1)
            pos.a = Math.atan2(dy, dx);
        pos.x += dx * 0.36;
        pos.y += dy * 0.36;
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
start().catch((e) => failed(e.message));
window.onpagehide = () => {
    stopVideo();
    ws?.disconnect();
};
let camera = null, streamID = 1;
const receivers = new Map();
function videoError() {
    $('notice').textContent = 'Camera or microphone unavailable. You can keep playing.';
}
function showVideo(media, muted) {
    const el = document.createElement('video');
    el.autoplay = true;
    el.playsInline = true;
    el.muted = muted;
    el.srcObject = media;
    $('videos').append(el);
    return el;
}
async function negotiate(source, local) {
    const pc = new RTCPeerConnection(), stream = ++streamID;
    const media = local || new MediaStream();
    const el = showVideo(media, !!local);
    answers.set(stream, pc);
    receivers.set(source, () => {
        pc.close();
        answers.delete(stream);
        el.remove();
        receivers.delete(source);
    });
    pc.ontrack = ({ track }) => media.addTrack(track);
    for (const kind of ['video', 'audio']) {
        const track = local?.getTracks().find((t) => t.kind === kind);
        const tr = pc.addTransceiver(track || kind, { direction: local ? 'sendonly' : 'recvonly' });
        const codec = kind === 'video' ? 'video/vp8' : 'audio/opus';
        const codecs = RTCRtpReceiver.getCapabilities(kind)?.codecs.filter((c) => c.mimeType.toLowerCase() === codec);
        if (codecs?.length)
            tr.setCodecPreferences(codecs);
    }
    await pc.setLocalDescription(await pc.createOffer());
    if (pc.iceGatheringState !== 'complete')
        await new Promise((resolve) => {
            pc.onicegatheringstatechange = () => {
                if (pc.iceGatheringState === 'complete')
                    resolve();
            };
            setTimeout(resolve, 2000);
        });
    if (!answers.has(stream) || !pc.localDescription)
        return;
    ws.signal({ action: 'description', ticket, description: JSON.stringify({ source, sdp: pc.localDescription.sdp }) }, stream);
}
function syncVideo() {
    if (!camera)
        return;
    const active = new Set(state.Players.filter((p) => p.Camera && p.ID !== me).map((p) => p.Camera));
    for (const [key, remove] of receivers)
        if (key && !active.has(key))
            remove();
    for (const key of active)
        if (!receivers.has(key))
            negotiate(key).catch(videoError);
}
function stopVideo() {
    if (camera && ws.connected)
        ws.signal({ action: 'description', ticket, description: JSON.stringify({ source: 'off' }) }, ++streamID);
    camera?.getTracks().forEach((t) => t.stop());
    camera = null;
    for (const close of receivers.values())
        close();
    $('camera').textContent = 'Start video chat';
}
$('camera').onclick = async () => {
    if (camera) {
        stopVideo();
        return;
    }
    $('camera').disabled = true;
    try {
        camera = await navigator.mediaDevices.getUserMedia({ video: { width: 320, height: 180 }, audio: true });
        $('camera').textContent = 'Leave video chat';
        await negotiate('', camera);
        syncVideo();
    }
    catch {
        stopVideo();
        videoError();
    }
    finally {
        $('camera').disabled = false;
    }
};
