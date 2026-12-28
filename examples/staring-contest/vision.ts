import { loadGameWasm } from '@millsmess/client/browser';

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
};
export class Prediction {
  rules: Rules;
  progress = 0;
  history: { time: number; progress: number }[] = [];
  tick = 1;
  constructor(rules: Rules) {
    this.rules = rules;
  }
  static async load(source: string | URL | ArrayBuffer = '/blink.wasm') {
    const rules = await loadGameWasm<Rules>(source, { classify: 1, predict: 3 });
    return new Prediction(rules);
  }
  sample(time: number, eyes: number) {
    const status = this.rules.classify(eyes);
    this.tick = Math.max(this.tick, Math.round(time * 0.06));
    const last = this.progress & 15;
    this.progress = this.rules.predict(this.progress, this.tick, status);
    if ((this.progress & 15) !== last) this.history.push({ time, progress: this.progress & 15 });
    this.history = this.history.filter((s) => time - s.time < 1500);
    return status;
  }
  // Match a confirmed transition against the local prediction. Preserve
  // newer predicted edges that are still travelling to Engine.
  correct(progress: number) {
    const match = this.history.findIndex((s) => s.progress === progress);
    if (match >= 0) {
      this.history.splice(0, match + 1);
      return;
    }
    this.history = [];
    this.progress = progress === 4 || progress === 0 ? progress : (this.tick << 4) | progress;
  }
}
