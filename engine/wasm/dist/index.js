/** Fixed-step client prediction for modules with the packed XY step ABI.
 * The server owns the tick, roster and score. Only local movement is replayed.
 */
export class WasmSessionRunner {
    step;
    history = [];
    target;
    sequence = 0;
    tick = -1;
    current;
    constructor(step) {
        this.step = step;
    }
    static async load(url) {
        const response = await fetch(url);
        if (!response.ok)
            throw Error('Game module unavailable');
        const { instance } = await WebAssembly.instantiate(await response.arrayBuffer(), {});
        const { _initialize, step } = instance.exports;
        if (typeof step !== 'function')
            throw Error('Invalid game module');
        if (typeof _initialize === 'function')
            _initialize();
        return new WasmSessionRunner(step);
    }
    get position() { return this.current; }
    advance(target) {
        const xy = this.step(...this.current, ...target);
        this.current = [xy >>> 16, xy & 65535];
    }
    /** Call once per simulation tick. A held destination persists between inputs. */
    predict(sequence, target) {
        if (!this.current || sequence < this.sequence)
            return;
        if (target) {
            this.sequence = sequence;
            this.target = target;
        }
        if (!this.target)
            return;
        this.history.push({ sequence: this.sequence, target: this.target });
        if (this.history.length > 32)
            this.history.shift();
        this.advance(this.target);
    }
    reconcile(tick, acknowledged, authoritative) {
        if (tick <= this.tick)
            return;
        this.tick = tick;
        this.current = authoritative;
        this.history = this.history.filter(input => input.sequence > acknowledged);
        for (const input of this.history)
            this.advance(input.target);
    }
}
