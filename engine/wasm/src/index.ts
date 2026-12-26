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
    const response = await fetch(url);
    if (!response.ok) throw Error('Game module unavailable');
    const { instance } = await WebAssembly.instantiate(await response.arrayBuffer(), {});
    const { _initialize, step } = instance.exports;
    if (typeof step !== 'function') throw Error('Invalid game module');
    if (typeof _initialize === 'function') _initialize();
    return new WasmSessionRunner(step as Step);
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
