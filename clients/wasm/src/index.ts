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
