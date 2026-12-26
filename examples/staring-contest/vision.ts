type Point = { x: number; y: number };
export function measure(faces: Point[][], aspect: number) {
  if (!faces.length) return 0;
  if (faces.length > 1) return 0x100;
  const points = faces[0];
  function distance(a: number, b: number) {
    const dx = points[a].x - points[b].x,
      dy = (points[a].y - points[b].y) * aspect;
    return Math.min(255, Math.round(1024 * Math.hypot(dx, dy)));
  }
  return (
    ((distance(33, 133) << 24) |
      (distance(159, 145) << 16) |
      (distance(362, 263) << 8) |
      distance(386, 374)) >>>
    0
  );
}
export function packet(sequence: number, eyes: number) {
  const buf = new ArrayBuffer(8),
    view = new DataView(buf);
  view.setUint32(0, sequence);
  view.setUint32(4, eyes);
  return buf;
}

type Rules = {
  classify: (eyes: number) => number;
  predict: (state: number, tick: number, status: number) => number;
  _initialize: () => void;
};
export class Prediction {
  rules: Rules;
  progress = 0;
  history: { seq: number; time: number; status: number }[] = [];
  tick = 1;
  offset = 0;
  constructor(rules: Rules) {
    this.rules = rules;
    rules._initialize();
  }
  static async load() {
    const { instance } = await WebAssembly.instantiate(await (await fetch('/blink.wasm')).arrayBuffer());
    return new Prediction(instance.exports as Rules);
  }
  sample(seq: number, time: number, eyes: number) {
    const status = this.rules.classify(eyes);
    this.history.push({ seq, time, status });
    if (this.history.length > 40) this.history.shift();
    this.advance(time, status);
    return status;
  }
  advance(time: number, status: number) {
    this.tick = Math.max(this.tick, Math.round(time * 0.06) + this.offset);
    this.progress = this.rules.predict(this.progress, this.tick, status);
  }
  reconcile(tick: number, ack: number, progress: number) {
    const last = this.history.find((s) => s.seq === ack);
    if (!last) return;
    this.history = this.history.filter((s) => s.seq > ack);
    this.offset = tick - Math.round(last.time * 0.06);
    this.tick = tick;
    this.progress = progress;
    for (const input of this.history) this.advance(input.time, input.status);
  }
}
