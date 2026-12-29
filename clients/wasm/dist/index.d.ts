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
    get position(): Position | undefined;
    private advance;
    /** Call once per simulation tick. A held destination persists between inputs. */
    predict(sequence: number, target?: Position): void;
    reconcile(tick: number, acknowledged: number, authoritative: Position): void;
}
export {};
