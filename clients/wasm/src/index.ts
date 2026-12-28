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
  private history: { sequence: number; target: Position }[] = [];
  private target?: Position;
  private sequence = 0;
  private tick = -1;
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
    this.history.push({ sequence: this.sequence, target: this.target });
    if (this.history.length > 32) this.history.shift();
    this.advance(this.target);
  }

  reconcile(tick: number, acknowledged: number, authoritative: Position) {
    if (tick <= this.tick) return;
    this.tick = tick;
    this.current = authoritative;
    this.history = this.history.filter(input => input.sequence > acknowledged);
    for (const input of this.history) this.advance(input.target);
  }
}
