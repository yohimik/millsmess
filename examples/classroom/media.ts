import type { MillsClient } from '@millsmess/client/browser';

export interface Person {
  id: string;
  name: string;
  room: number;
  camera?: string;
  mic: boolean;
  video: boolean;
  micLock: boolean;
  videoLock: boolean;
  draw: boolean;
}

type Device = 'video' | 'mic';
type Feed = { stream: number; audio: HTMLAudioElement; video: boolean; tracks: MediaStream };

export class Media {
  peers = new Map<number, RTCPeerConnection>();
  private feeds = new Map<string, Feed>();
  private senders = new Map<Device, RTCRtpSender>();
  private serial = 2;
  private locked = {mic:false, video:false};
  private preview = new MediaStream();
  private ws: MillsClient;
  private ticket: string;
  private notify: (message: string) => void;
  private send: (op: string, data: object) => void;
  private listen = document.getElementById('listen')!;
  private closed = false;

  constructor(ws: MillsClient, ticket: string, send: Media['send'], notify: Media['notify']) {
    this.ws = ws;
    this.ticket = ticket;
    this.send = send;
    this.notify = notify;
    this.listen.onclick = () => {
      this.listen.hidden = true;
      for (const feed of this.feeds.values()) if (feed.audio.srcObject) this.play(feed.audio);
    };
  }
  private play(audio: HTMLAudioElement) {
    audio.play().catch(e => { if (e.name === 'NotAllowedError') this.listen.hidden = false; });
  }
  async offer(stream: number, pc: RTCPeerConnection, source?: string) {
    this.peers.set(stream,pc);
    await pc.setLocalDescription(await pc.createOffer());
    if (this.peers.get(stream) === pc) this.ws.offer(pc,this.ticket,stream,source);
  }
  private async publish() {
    const pc = new RTCPeerConnection({iceServers:[]});
    // Pion forwards RTP header extensions. Keep the same media IDs on both
    // legs, including audio-only subscriptions and cameras resumed after a lock.
    for (const device of ['mic','video'] as const) {
      const kind = device === 'video' ? 'video' : 'audio';
      const tr = pc.addTransceiver(kind,{direction:'sendonly'});
      const mime = kind === 'video' ? 'video/vp8' : 'audio/opus';
      const codecs = RTCRtpSender.getCapabilities(kind)?.codecs.filter(c => c.mimeType.toLowerCase() === mime);
      if (codecs?.length) tr.setCodecPreferences(codecs);
      this.senders.set(device,tr.sender);
    }
    await this.offer(2,pc);
  }
  private stop(device: Device) {
    const sender = this.senders.get(device);
    if (!sender?.track) return;
    this.preview.removeTrack(sender.track);
    sender.track.stop();
    void sender.replaceTrack(null);
  }
  async toggle(device: Device) {
    if (this.locked[device]) return;
    if (this.senders.get(device)?.track) {
      this.stop(device);
      this.send(device,{value:false});
      return;
    }
    let track: MediaStreamTrack | undefined;
    try {
      const input = await navigator.mediaDevices.getUserMedia(device === 'mic' ? {audio:true} :
        {video:{width:320,height:240,frameRate:15}});
      track = input.getTracks()[0];
      if (!this.closed && !this.senders.size) await this.publish();
      if (this.locked[device] || this.closed) { track.stop(); return; }
      await this.senders.get(device)!.replaceTrack(track);
      if (this.locked[device] || this.closed) { track.stop(); return; }
      if (device === 'video') this.preview.addTrack(track);
      track.onended = () => { this.stop(device); this.send(device,{value:false}); };
      this.send(device,{value:true});
    } catch {
      track?.stop();
      this.notify('Check your camera or microphone permission and try again.');
    }
  }
  private subscribe(source: string, video: boolean) {
    const pc = new RTCPeerConnection({iceServers:[]});
    const stream = this.serial = this.serial === 65534 ? 3 : this.serial+1;
    const tracks = new MediaStream();
    const audio = new Audio();
    pc.addTransceiver('audio',{direction:'recvonly'});
    if (video) pc.addTransceiver('video',{direction:'recvonly'});
    pc.ontrack = ({track}) => {
      if (this.peers.get(stream) !== pc) return;
      if (track.kind === 'video') tracks.addTrack(track);
      else {
        audio.srcObject = new MediaStream([track]);
        this.play(audio);
      }
    };
    this.feeds.set(source,{stream,video,tracks,audio});
    this.offer(stream,pc,source).catch(() => {
      if (this.peers.has(stream)) this.notify('Could not receive a media stream.');
    });
  }
  sync(me: Person, others: Person[], page: Person[]) {
    for (const device of ['mic','video'] as const) {
      this.locked[device] = device === 'mic' ? me.micLock : me.videoLock;
      if (this.locked[device]) this.stop(device);
      const button = document.querySelector<HTMLButtonElement>('#'+device)!;
      button.disabled = this.locked[device];
      button.textContent = (device === 'mic' ? 'Mic' : 'Camera') +
        (button.disabled ? ' locked' : me[device] ? ' on' : ' off');
      button.classList.toggle('active',me[device]);
    }
    // Tear down the old page before negotiating any new video. Off-page
    // speakers keep an audio-only subscription within the same room.
    const wanted = new Map<string,boolean>();
    for (const p of others) {
      const video = p.video && page.includes(p);
      if (p.camera && (p.mic || video)) wanted.set(p.camera,video);
    }
    for (const [source,feed] of this.feeds) {
      if (wanted.get(source) === feed.video) continue;
      feed.audio.srcObject = null;
      this.peers.get(feed.stream)?.close();
      this.peers.delete(feed.stream);
      this.feeds.delete(source);
      if (this.ws.connected) this.ws.stopMedia(this.ticket,feed.stream);
    }
    for (const [key,video] of wanted) if (!this.feeds.has(key)) this.subscribe(key,video);
    const tiles = document.getElementById('tiles')!;
    const keep = new Set<HTMLElement>();
    for (const p of [me,...page]) {
      const id = 'tile-'+p.id;
      let tile = document.getElementById(id);
      if (!tile) {
        tile = document.createElement('div');
        tile.id = id;
        tile.className = 'tile';
        const video = document.createElement('video');
        video.autoplay = video.muted = video.playsInline = true;
        tile.append(document.createTextNode(Array.from(p.name)[0].toUpperCase()),video,document.createElement('span'));
        tiles.append(tile);
      }
      keep.add(tile);
      const video = tile.querySelector('video')!;
      const src = p === me ? this.preview : this.feeds.get(p.camera ?? '')?.tracks;
      if (video.srcObject !== (src ?? null)) video.srcObject = src ?? null;
      video.hidden = !p.video;
      tile.querySelector('span')!.textContent = (p === me ? 'You' : p.name) + (p.mic ? '' : ' · Muted');
    }
    for (const tile of tiles.querySelectorAll<HTMLElement>('.tile')) if (!keep.has(tile)) tile.remove();
  }
  close() {
    this.closed = true;
    this.stop('mic');
    this.stop('video');
    for (const feed of this.feeds.values()) feed.audio.srcObject = null;
    for (const pc of this.peers.values()) pc.close();
    this.peers.clear();
  }
}
