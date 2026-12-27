import { MillsClient, issueGuestToken } from '@millsmess/client/browser';
import { measure, packet, Prediction } from './vision.ts';
import profile from './profile.json' with { type: 'json' };
import { ContestState } from './state.ts';

const el = (id: string) => document.getElementById(id)!;
const button = (id: string) => el(id) as HTMLButtonElement;
const video = (id: string) => el(id) as HTMLVideoElement;
const dialog = document.querySelector('dialog')!;
const delay = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));
const id = () => crypto.randomUUID();
const local = video('self'),
  remote = video('remote');
const route = /^\/(us|eu)-([A-Z2-7]{8})$/.exec(location.pathname);
const labels = ['Eyes open', 'Blink', 'Face missing', 'Move closer', 'One face only', 'Right blink', 'Left blink'];
const reasons: Record<string, string> = {
  left: 'Opponent left',
  blink: 'Blink detected',
  lost: 'Face lost',
  distance: 'Too far away',
  multiple: 'Multiple faces',
  draw: 'Same tick',
};
const seconds = (ticks: number) => (ticks / 60).toFixed(2) + ' s';
const say = (title: string, detail: string) => {
  if (el('message').textContent !== title) el('message').textContent = title;
  if (el('detail').textContent !== detail) el('detail').textContent = detail;
};
button('help').onclick = () => dialog.showModal();
button('invite').onclick = async () => {
  try {
    await navigator.clipboard.writeText(location.href);
    el('invite').textContent = 'Link copied';
  } catch {
    window.prompt('Copy the room link', location.href);
  }
  setTimeout(() => (el('invite').textContent = 'Copy room link'), 1500);
};
remote.onclick = () => void remote.play().then(() => (el('audio').hidden = true));
button('audio').onclick = () => remote.click();
type Directory = { defaultId: 'us' | 'eu'; regions: { regionId: string; socketAddresses: string[] }[] };
let selected = false;
document.querySelector('fieldset')!.onchange = () => { selected = true; };
const directory = fetch('/regions')
  .then(async (response): Promise<Directory> => response.json())
  .then((data) => {
    if (!selected && !route && !document.querySelector('fieldset')!.disabled) {
      document.querySelector<HTMLInputElement>('input[value="' + data.defaultId + '"]')!.checked = true;
    }
    return data;
  })
  .catch(() => undefined);
document.querySelector('form')!.onsubmit = (event) => {
  event.preventDefault();
  const region = document.querySelector<HTMLInputElement>('input:checked')!.value;
  void join(region === 'eu' ? 'eu' : 'us');
};
window.onpopstate = () => location.reload();
if (route) void join(route[1] === 'eu' ? 'eu' : 'us', route[2]);

async function join(region: 'us' | 'eu', roomId?: string) {
  const peers = new Map<number, RTCPeerConnection>();
  let ws: MillsClient | undefined,
    media: MediaStream | undefined,
    detector: import('@mediapipe/tasks-vision').FaceLandmarker | undefined;
  let ticket = '',
    seat = -1,
    subscribed = false,
    next = 1,
    seq = 0,
    stopped = false,
    clock = 0,
    started = false;
  let predictor: Prediction | undefined, channel: RTCDataChannel | undefined;
  let timer = 0,
    callback = 0;
  const dots = Array.from(el('progress').children);
  const close = () => {
    if (stopped) return;
    stopped = true;
    clearTimeout(timer);
    clearInterval(clock);
    local.cancelVideoFrameCallback?.(callback);
    detector?.close();
    media?.getTracks().forEach((t) => t.stop());
    peers.forEach((p) => p.close());
    ws?.disconnect();
    button('mic').disabled = true;
  };
  window.onpagehide = close;
  const again = () => {
    history.replaceState({ rematch: region }, '', '/');
    location.reload();
  };
  button('again').onclick = again;
  function fail(err: unknown) {
    if (stopped) return;
    close();
    const reason = err instanceof Error ? err.message : 'Connection unavailable';
    if (el('room').hidden) {
      el('notice').textContent = reason + '. Try again.';
      button('join').disabled = false;
      el('cancel').hidden = true;
      document.querySelector('fieldset')!.disabled = false;
      return;
    }
    say('Can’t join', reason + '. Check camera, microphone and network access.');
    el('again').hidden = false;
    el('again').textContent = 'Try again';
  }
  async function negotiate(source: string) {
    const stream = ++next;
    const pc = new RTCPeerConnection({ iceServers: [] });
    peers.set(stream, pc);
    let disconnected = false;
    let state: RTCDataChannel | undefined;
    const requestBaseline = () => {
      if (state?.readyState === 'open') state.send(new Uint8Array([255]));
    };
    pc.onconnectionstatechange = () => {
      if (pc.connectionState === 'disconnected') disconnected = true;
      if (pc.connectionState === 'connected' && disconnected) {
        disconnected = false;
        requestBaseline();
      }
      if (pc.connectionState === 'failed') fail(Error('WebRTC connection failed'));
    };
    if (!source) {
      state = pc.createDataChannel('state', { ordered: true });
      state.binaryType = 'arraybuffer';
      state.onopen = requestBaseline;
      state.onmessage = ({ data }) => {
        if (stopped) return;
        const before = view.fields;
        if (!(data instanceof ArrayBuffer) || !view.apply(new Uint8Array(data))) {
          view.fields = undefined;
          requestBaseline();
          return;
        }
        update(view.fields!, before);
      };
      state.onclose = () => fail(Error('State channel closed'));
      channel = pc.createDataChannel('input', { ordered: false, maxRetransmits: 0 });
      channel.onopen = () => {
        clearTimeout(timer);
        callback = local.requestVideoFrameCallback(sample);
      };
      channel.onclose = () => fail(Error('Eye tracking channel closed'));
    } else {
      const received = new MediaStream();
      remote.onplaying = () => (el('waiting').hidden = true);
      remote.srcObject = received;
      pc.ontrack = ({ track }) => {
        received.addTrack(track);
        remote
          .play()
          .then(() => {
            el('audio').hidden = true;
          })
          .catch(() => {
            el('audio').hidden = false;
          });
      };
    }
    for (const kind of ['video', 'audio']) {
      const track = media!.getTracks().find((t) => t.kind === kind)!;
      const tr = pc.addTransceiver(source ? kind : track, { direction: source ? 'recvonly' : 'sendonly' });
      const mime = kind === 'video' ? 'video/vp8' : 'audio/opus';
      const codecs = RTCRtpReceiver.getCapabilities(kind)?.codecs.filter(
        (c) => c.mimeType.toLowerCase() === mime,
      );
      if (codecs?.length) tr.setCodecPreferences(codecs);
    }
    await pc.setLocalDescription(await pc.createOffer());
    if (pc.iceGatheringState !== 'complete')
      await new Promise<void>((resolve) => {
        pc.onicegatheringstatechange = () => {
          if (pc.iceGatheringState === 'complete') resolve();
        };
        setTimeout(resolve, 1500);
      });
    if (!stopped)
      ws!.signal(
        {
          action: 'description',
          ticket,
          description: JSON.stringify({ source, sdp: pc.localDescription!.sdp }),
        },
        stream,
      );
  }
  function sample(now: number) {
    if (stopped) return;
    try {
      const result = detector!.detectForVideo(local, now);
      const eyes = measure(result.faceLandmarks, local.videoHeight / local.videoWidth);
      const status = predictor!.sample(now, eyes);
      const progress = predictor!.progress;
      el('status').textContent = status
        ? labels[status]
        : started
          ? 'Eyes open'
          : progress === 4
            ? 'Ready'
            : 'Unverified';
      dots.forEach((dot, i) => dot.classList.toggle('done', i < (progress & 7)));
      if (channel?.readyState === 'open' && channel.bufferedAmount < 128) channel.send(packet(++seq, eyes));
      callback = local.requestVideoFrameCallback(sample);
    } catch (error) {
      fail(error);
    }
  }
  const view = new ContestState();
  function update(fields: Uint8Array, previous?: Uint8Array) {
    const own = fields[seat], rival = fields[1 - seat];
    const phase = fields[2] & 127;
    if (phase >= 2) {
      const reason = ['', '', 'blink', 'lost', 'distance', 'multiple', 'draw', 'left'][phase];
      const won = (fields[2] >> 7) === seat && reason !== 'draw';
      const auto = won && reason === 'left';
      const elapsed = new DataView(fields.buffer, fields.byteOffset).getUint32(3);
      close();
      el('message').setAttribute('aria-live', 'polite');
      say(
        reason === 'draw' ? 'Draw!' : won ? 'You win!' : 'You lost',
        reasons[reason] + (elapsed ? ' · ' + seconds(elapsed) : '') +
          (auto ? ' · Finding another opponent…' : ''),
      );
      el('again').hidden = auto;
      if (auto) setTimeout(again, 2000);
      return;
    }
    if ((rival & 32) && !subscribed) {
      subscribed = true;
      void negotiate('opponent').catch(fail);
    }
    el('waiting').hidden = !!remote.videoWidth;
    el('other').textContent = rival ? ((rival & 15) === 4 ? 'Ready' : 'Unverified') : 'Waiting';
    if (previous?.[seat] !== own) predictor?.correct(own & 15);
    el('progress').hidden = phase === 1;
    el('message').setAttribute('aria-live', phase === 1 ? 'off' : 'polite');
    if (phase === 1) {
      if (started) return;
      started = true;
      const start = performance.now();
      const display = () => say(seconds((performance.now() - start) * 0.06), 'Keep both eyes open and stay in frame.');
      display();
      clock = window.setInterval(display, 33);
    } else if ((own & 15) === 4) {
      say('Ready!', rival ? 'Waiting for your opponent to verify.' : 'Looking for an opponent in your region.');
    } else say('Blink 3 times', 'Either eye counts. Blink at most 750 ms apart, then hold for 750 ms.');
  }
  try {
    button('join').disabled = true;
    el('cancel').hidden = false;
    document.querySelector('fieldset')!.disabled = true;
    document.querySelector<HTMLInputElement>('input[value="' + region + '"]')!.checked = true;
    el('notice').textContent = 'Connecting to ' + (region === 'eu' ? 'Europe' : 'the United States') + '…';
    const config = await directory;
    const address = config?.regions.find((r) => r.regionId === region)?.socketAddresses[0];
    if (!address) throw Error('Region unavailable. Reload to refresh the list.');
    const remoteSocket = address.startsWith('wss://');
    const options = remoteSocket
      ? { baseURL: address.replace('wss:', 'https:'), timeoutMs: 45000 }
      : { region, timeoutMs: 45000 };
    const guest = await issueGuestToken(remoteSocket ? {} : options);
    ws = await MillsClient.connect(guest.token, {
      ...options,
      onClose: () => fail(Error('Connection closed')),
      onError: fail,
      onSignal: (signal, stream) => {
        const pc = peers.get(stream);
        if (pc && signal.data.action === 'description' && signal.data.description)
          void pc.setRemoteDescription(JSON.parse(signal.data.description)).catch(fail);
      },
    });
    const deadline = Date.now() + 180000;
    const createKey = id();
    const joinKey = id();
    while (!stopped) {
      try {
        if (!roomId)
          roomId = (
            await ws.createRoom({
              gameId: 'stare',
              regionId: region,
              idempotencyKey: createKey,
              settings: { visibility: 'public', maxPlayers: 2, maxSpectators: 0 },
            })
          ).roomId;
        const result = await ws.joinRoom({
          roomId,
          role: 'player',
          simulationEncodings: ['binary'],
          idempotencyKey: joinKey,
        });
        if (result.schemaHash !== profile.schemaHash) throw Error('Game version changed. Reload to reconnect.');
        ticket = result.ticket;
        const ack = await ws.attach({
          protocol: 1,
          supported: [1],
          schemaHash: profile.schemaHash,
          clientBuild: 'web',
          simulationEncodings: ['binary'],
          nextInputSequence: '1',
          ticket,
        });
        seat = ack.roster.find((p) => p.playerId === guest.playerId)?.seat ?? -1;
        if (ack.simulationEncoding !== 'binary' || (seat !== 0 && seat !== 1))
          throw Error('Incompatible game session');
        break;
      } catch (err) {
        if (!(err instanceof Error) || err.message !== 'engine-starting' || Date.now() > deadline) throw err;
        el('notice').textContent = 'Starting your regional server. This can take a minute…';
        await delay(1800);
      }
    }
    if (stopped) return;
    history.replaceState(null, '', '/' + region + '-' + roomId);
    el('home').hidden = true;
    el('room').hidden = false;
    el('region').textContent = (region === 'us' ? 'US' : 'Europe') + ' / ' + roomId;
    media = await navigator.mediaDevices.getUserMedia({
      video: { facingMode: 'user', width: { ideal: 640 }, height: { ideal: 480 }, frameRate: { ideal: 30 } },
      audio: { echoCancellation: true },
    });
    if (stopped) {
      media.getTracks().forEach((t) => t.stop());
      return;
    }
    local.srcObject = media;
    await local.play();
    button('mic').disabled = false;
    button('mic').onclick = () => {
      const mic = media!.getAudioTracks()[0];
      mic.enabled = !mic.enabled;
      el('mic').textContent = mic.enabled ? 'Mute mic' : 'Unmute mic';
    };
    say('Unverified', 'Loading face tracking on this device…');
    const { FaceLandmarker, FilesetResolver } = await import('@mediapipe/tasks-vision');
    predictor = await Prediction.load();
    detector = await FaceLandmarker.createFromOptions(await FilesetResolver.forVisionTasks('/vision'), {
      baseOptions: { modelAssetPath: '/vision/face.task' },
      runningMode: 'VIDEO',
      numFaces: 2,
    });
    if (stopped) {
      detector.close();
      return;
    }
    timer = window.setTimeout(() => fail(Error('Media connection timed out')), 20000);
    await negotiate('');
  } catch (err) {
    fail(err);
  }
}
const play = history.state?.rematch;
if (!route && (play === 'us' || play === 'eu')) {
  history.replaceState(null, '', '/');
  void join(play);
}
