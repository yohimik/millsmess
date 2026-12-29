// The first 48 bytes hold six ships and ten stars, three bytes per point.
// The roster follows in seat order, including camera changes for room voice.
export interface Pilot {
  ID: string;
  Seat: number;
  X: number;
  Y: number;
  Score: number;
  Camera: string;
}
export interface Snapshot {
  Players: Pilot[];
  Stars: [number, number][];
  Node: string;
}

export function targetPoint(x: number, y: number): [number, number] {
  return [Math.min(940, Math.max(20, x)), Math.min(520, Math.max(20, y))];
}

export function destination(x: number, y: number) {
  [x, y] = targetPoint(x, y);
  return Uint8Array.of(x, y, (x >>> 8) | ((y >>> 8) << 2));
}

export function unpack(bytes: Uint8Array): Snapshot {
  let offset = 48;
  const point = (i: number): [number, number] => [
    bytes[i] | ((bytes[i + 2] & 3) << 8), bytes[i + 1] | ((bytes[i + 2] & 12) << 6),
  ];
  const read = () => {
    if (offset >= bytes.length) throw Error('Truncated board');
    return bytes[offset++];
  };
  const decoder = new TextDecoder();
  const text = () => {
    const size = read(), start = offset;
    offset += size;
    if (offset > bytes.length) throw Error('Truncated roster');
    return decoder.decode(bytes.subarray(start, offset));
  };
  const Node = text(), Players: Pilot[] = [];
  while (offset < bytes.length) {
    const Seat = read();
    if (Seat >= 6) throw Error('Invalid seat');
    const [X,Y] = point(Seat * 3);
    const ID = text(), Camera = text();
    let Score = 0;
    for (let shift = 0; ; shift += 7) {
      const n = read();
      Score += (n & 127) * 2 ** shift;
      if (n < 128) break;
    }
    Players.push({ID, Camera, Seat, X, Y, Score});
  }
  return {Node, Players, Stars: Array.from({length: 10}, (_, i) => point(18 + i * 3))};
}
