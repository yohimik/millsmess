import type { Position as Point, WasmSessionRunner } from '@millsmess/client/browser';
import { targetPoint } from './wire.ts';

const directions: Record<string, [number, number]> = {
  arrowleft: [-1,0], a: [-1,0], arrowright: [1,0], d: [1,0],
  arrowup: [0,-1], w: [0,-1], arrowdown: [0,1], s: [0,1],
};

// Key repeat never changes precedence. Remember a short tap even if both
// events arrive between two simulation ticks.
export class Steering {
  private held = new Set<string>();
  private tap?: [number, number];

  press(key: string, repeat: boolean) {
    if (!Object.hasOwn(directions, key)) return false;
    if (!repeat && !this.held.has(key)) {
      this.held.add(key);
      this.tap = this.direction();
    }
    return true;
  }
  release(key: string) {
    this.held.delete(key);
  }
  clear() {
    this.held.clear();
    this.tap = undefined;
  }
  direction(): [number, number] {
    let x = 0, y = 0;
    for (const key of this.held) {
      const [dx,dy] = directions[key];
      x = dx || x;
      y = dy || y;
    }
    return [x,y];
  }
  sample() {
    const dir = this.held.size ? this.direction() : this.tap;
    this.tap = undefined;
    return dir;
  }
}

const same = (a: Point, b: Point) => a[0] === b[0] && a[1] === b[1];

// Only local simulation steps move the two endpoints used by the renderer.
// A packet arriving between frames can correct the simulation, never the
// segment currently being drawn.
export class LocalShip {
  private readonly runner: WasmSessionRunner;
  private from?: Point;
  private to?: Point;
  private goal?: Point;
  private arrival = 0;
  private tick = -1;
  private cruising = false;
  sequence = 0;

  constructor(runner: WasmSessionRunner) {
    this.runner = runner;
  }

  reconcile(tick: number, ack: number, position: Point) {
    if (tick <= this.tick) return;
    this.tick = tick;
    this.from ??= position;
    this.to ??= position;
    if (this.goal) {
      // Skiff has no collisions. An older course cannot change the path to
      // our new absolute target. Scores and other pilots still update.
      if (ack < this.sequence) return;
      if (same(position, this.goal)) {
        this.goal = undefined;
        this.cruising = false;
      } else {
        // Allow a coalesced input to finish on Engine without replaying the
        // approach after we stopped. A full step advances at least 7 units.
        this.arrival ||= tick + Math.ceil(Math.hypot(
          position[0] - this.goal[0], position[1] - this.goal[1]) / 7);
        if (tick < this.arrival && same(this.runner.position!, this.goal)) return;
        if (tick >= this.arrival) this.goal = undefined;
      }
    }
    this.runner.reconcile(tick, ack, position);
  }

  // Return a destination only when the input changes. The caller handles
  // retransmission of the original sequence until Engine acknowledges it.
  advance(direction?: Point, pointer?: Point): Point | undefined {
    const before = this.runner.position;
    if (!before || !this.to) return;
    let input: Point | undefined;
    if (direction) {
      const next = targetPoint(before[0] + direction[0] * 8, before[1] + direction[1] * 8);
      if (this.cruising || !same(before, next)) {
        this.runner.predict(++this.sequence, next);
        input = this.runner.position;
        this.cruising = false;
      }
    } else {
      const next = pointer && targetPoint(...pointer);
      if (next && !same(next, this.goal ?? before)) {
        this.runner.predict(++this.sequence, next);
        input = next;
        this.cruising = true;
      } else if (this.cruising) {
        this.runner.predict(this.sequence);
      }
    }
    if (input) {
      this.goal = input;
      this.arrival = 0;
    }
    const after = this.runner.position!;
    this.from = this.to;
    // Keep the Wasm step intact. Spread a server correction over subsequent
    // ticks, independently of screen refresh rate and packet arrival time.
    const dx = before[0] - this.from[0], dy = before[1] - this.from[1];
    const error = Math.hypot(dx, dy);
    const limit = same(before, after) ? 8 : 1;
    const remainder = error > limit ? (error - limit) / error : 0;
    const x = after[0] - dx * remainder, y = after[1] - dy * remainder;
    // A delayed correction can leave the display ahead of the simulation.
    // Stop at the requested destination instead of passing it and returning.
    this.to = this.goal
      ? [between(this.from[0], this.goal[0], x), between(this.from[1], this.goal[1], y)]
      : [x, y];
    return input;
  }

  sample(fraction: number) {
    if (!this.from || !this.to) return;
    const dx = this.to[0] - this.from[0], dy = this.to[1] - this.from[1];
    return { x: this.from[0] + dx * fraction, y: this.from[1] + dy * fraction, dx, dy };
  }
}

function between(start: number, end: number, value: number) {
  return Math.max(Math.min(start, end), Math.min(Math.max(start, end), value));
}

// Hide a collected star on the predicted step. Keep server state immutable
// so a rival winning the race or a missed input can undo the preview.
export class Pickups {
  private contacts = new Map<number, {star: Point; until: number}>();
  private readonly hit: (x: number, y: number, sx: number, sy: number) => number;
  constructor(hit: Pickups['hit']) { this.hit = hit; }

  update(stars: readonly Point[], position: Point, now: number) {
    for (const [i, contact] of this.contacts) {
      if (!stars[i] || !same(contact.star, stars[i])) this.contacts.delete(i);
    }
    for (let i = 0; i < stars.length; i++) {
      const star = stars[i], contact = this.contacts.get(i);
      if (this.hit(...position, ...star)) {
        if (!contact) this.contacts.set(i, {star, until: now + 1000});
      } else if (contact && contact.until <= now) this.contacts.delete(i);
    }
  }

  hidden(index: number, now: number) {
    return (this.contacts.get(index)?.until ?? 0) > now;
  }

  bonus(now: number) {
    let count = 0;
    for (const contact of this.contacts.values()) if (contact.until > now) count++;
    return count;
  }
}
