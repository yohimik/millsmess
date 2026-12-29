/** A game's prediction entry points use numeric WebAssembly arguments and results. */
type Rules = Record<string, (...args: number[]) => number>;

/** Load one independent instance for a client session. Bind only the requested functions. */
export async function loadGameWasm<T extends Rules>(
  source: string | URL | ArrayBuffer,
  signatures: { [K in keyof T]: Parameters<T[K]>['length'] },
): Promise<T> {
  let bytes: ArrayBuffer;
  if (source instanceof ArrayBuffer) {
    bytes = source;
  } else {
    const response = await fetch(source);
    if (!response.ok) throw Error('Game module unavailable');
    bytes = await response.arrayBuffer();
  }

  const module = await WebAssembly.compile(bytes);
  if (WebAssembly.Module.imports(module).length) throw Error('Game module must be standalone');
  const instance = await WebAssembly.instantiate(module);
  const functions = Object.create(null);
  for (const [name, arity] of Object.entries(signatures)) {
    const fn = instance.exports[name];
    if (name === '_initialize' || typeof fn !== 'function' || fn.length !== arity) {
      throw Error('Invalid game export ' + name);
    }
    functions[name] = fn;
  }
  const initialize = instance.exports._initialize;
  if (typeof initialize === 'function') initialize();
  return functions as T;
}

export type Position = readonly [number, number];
type Step = (x: number, y: number, tx: number, ty: number) => number;

/** Fixed-step client prediction for modules with the packed XY step ABI.
 * The server owns the tick, roster and score. Only local movement is replayed.
 */
export class WasmSessionRunner {
  private history: { sequence: number; target: Position; position: Position }[] = [];
  private target?: Position;
  private sequence = 0;
  private tick = -1;
  private acknowledged = 0;
  private current?: Position;

  constructor(private readonly step: Step) {}

  static async load(url: string | URL): Promise<WasmSessionRunner> {
    const { step } = await loadGameWasm<{ step: Step }>(url, { step: 4 });
    return new WasmSessionRunner(step);
  }

  /** Create a predicted state for a collection of fixed-size game records. */
  static collection(size: number, step: (input: DataView, record: DataView) => boolean,
    render: (committed: DataView[], predicted: DataView[], reset: boolean) => void) {
    return new PredictedCollection(size, step, render);
  }

  get position() { return this.current; }

  private advance(target: Position) {
    const xy = this.step(...this.current!, ...target);
    this.current = [xy >>> 16, xy & 65535];
  }

  /** Call once per simulation tick. A held destination persists between inputs. */
  predict(sequence: number, target?: Position) {
    if (!this.current || sequence < this.sequence) return;
    if (target) {
      this.sequence = sequence;
      this.target = target;
    }
    if (!this.target) return;
    const before = this.current;
    this.advance(this.target);
    if (!target && before[0] === this.current[0] && before[1] === this.current[1]) return;
    this.history.push({ sequence: this.sequence, target: this.target, position: this.current });
    if (this.history.length > 96) this.history.shift();
  }

  reconcile(tick: number, acknowledged: number, authoritative: Position) {
    if (tick <= this.tick || acknowledged < this.acknowledged) return;
    this.tick = tick;
    this.acknowledged = acknowledged;
    // A destination can drive many ticks. An ack confirms the command,
    // while the matching position identifies the last confirmed step.
    while (this.history.length && this.history[0].sequence <= acknowledged) {
      const confirmed = this.history.shift()!;
      if (confirmed.sequence === acknowledged && confirmed.position[0] === authoritative[0] &&
          confirmed.position[1] === authoritative[1]) return;
    }
    this.current = authoritative;
    for (const input of this.history) {
      this.advance(input.target);
      input.position = this.current;
    }
  }
}

/** Ordered deltas confirm a prefix. A team delta can arrive first on the
 * unordered lane. The renderer receives only new confirmed records and the
 * remaining provisional tail, so a replay never doubles a confirmed input.
 */
class PredictedCollection {
  private epoch = 0;
  private first = 1;
  private cursor = 0;
  private pending: {input: Uint8Array; record: DataView}[] = [];
  private early = new Map<number,DataView>();

  constructor(private readonly size: number,
    private readonly step: (input: DataView, record: DataView) => boolean,
    private readonly render: (committed: DataView[], predicted: DataView[], reset: boolean) => void) {
    if (!Number.isInteger(size) || size < 1 || size > 1120) throw Error('Invalid record size');
  }

  reset(epoch: number) {
    this.epoch = epoch;
    this.first = 1;
    this.cursor = 0;
    this.pending = [];
    this.early.clear();
    this.render([],[],true);
  }

  predict(input: Uint8Array) {
    if (!this.epoch || input.length !== this.size || this.pending.length >= 1024) return false;
    const record = new DataView(new ArrayBuffer(this.size));
    if (!this.step(new DataView(input.buffer,input.byteOffset,input.byteLength),record)) return false;
    this.pending.push({input:input.slice(),record});
    this.display([]);
    return true;
  }

  /** Resend the oldest unacknowledged window until the server advances it. */
  inputFrame() {
    if (!this.pending.length) return;
    const count = Math.min(this.pending.length,Math.floor(1120/this.size));
    const data = new Uint8Array(9+count*this.size);
    const header = new DataView(data.buffer);
    data[0] = 4;
    header.setUint32(1,this.epoch);
    header.setUint32(5,this.first);
    for(let i=0;i<count;i++) data.set(this.pending[i].input,9+i*this.size);
    return data;
  }

  reconcile(frame: DataView, ordered: boolean) {
    if (frame.byteLength < 13 || (frame.byteLength-13)%this.size ||
        frame.getUint8(0)!==3 || frame.getUint32(1)!==this.epoch) return;
    let index = frame.getUint32(5);
    const ack = frame.getUint32(9);
    if (ordered) {
      if (index!==this.cursor || ack < this.first-1 || ack >= this.first+this.pending.length) return;
      this.pending.splice(0,ack+1-this.first);
      this.first = ack+1;
    }
    const committed: DataView[] = [];
    for(let i=13;i<frame.byteLength;i+=this.size,index++) {
      const record = new DataView(frame.buffer,frame.byteOffset+i,this.size);
      if (ordered) {
        this.early.delete(index);
        committed.push(record);
      } else if (index>=this.cursor && index<this.cursor+1024) this.early.set(index,record);
    }
    if (ordered) this.cursor=index;
    this.display(committed);
  }

  private display(committed: DataView[]) {
    const tail: DataView[] = [];
    // A provisional group update can include our own unconfirmed records.
    // Keep local predictions until an ordered update identifies their ack.
    if (!this.pending.length) {
      for (let i=this.cursor;this.early.has(i);i++) tail.push(this.early.get(i)!);
    } else for (const p of this.pending) tail.push(p.record);
    this.render(committed,tail,false);
  }
}
