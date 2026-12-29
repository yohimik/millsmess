/** A game's prediction entry points use numeric WebAssembly arguments and results. */
type Rules = Record<string, (...args: number[]) => number>;
/** Load one independent instance for a client session. Bind only the requested functions. */
export declare function loadGameWasm<T extends Rules>(source: string | URL | ArrayBuffer, signatures: {
    [K in keyof T]: Parameters<T[K]>['length'];
}): Promise<T>;
export type Position = readonly [number, number];
type Step = (x: number, y: number, tx: number, ty: number) => number;
/** Fixed-step client prediction for modules with the packed XY step ABI.
 * The server owns the tick, roster and score. Only local movement is replayed.
 */
export declare class WasmSessionRunner {
    private readonly step;
    private history;
    private target?;
    private sequence;
    private tick;
    private acknowledged;
    private current?;
    constructor(step: Step);
    static load(url: string | URL): Promise<WasmSessionRunner>;
    /** Create a predicted state for a collection of fixed-size game records. */
    static collection(size: number, step: (input: DataView, record: DataView) => boolean, render: (committed: DataView[], predicted: DataView[], reset: boolean) => void): PredictedCollection;
    get position(): Position | undefined;
    private advance;
    /** Call once per simulation tick. A held destination persists between inputs. */
    predict(sequence: number, target?: Position): void;
    reconcile(tick: number, acknowledged: number, authoritative: Position): void;
}
/** Ordered deltas confirm a prefix. A team delta can arrive first on the
 * unordered lane. The renderer receives only new confirmed records and the
 * remaining provisional tail, so a replay never doubles a confirmed input.
 */
declare class PredictedCollection {
    private readonly size;
    private readonly step;
    private readonly render;
    private epoch;
    private first;
    private cursor;
    private pending;
    private early;
    constructor(size: number, step: (input: DataView, record: DataView) => boolean, render: (committed: DataView[], predicted: DataView[], reset: boolean) => void);
    reset(epoch: number): void;
    predict(input: Uint8Array): boolean;
    /** Resend the oldest unacknowledged window until the server advances it. */
    inputFrame(): Uint8Array<ArrayBuffer> | undefined;
    reconcile(frame: DataView, ordered: boolean): void;
    private display;
}
export {};
