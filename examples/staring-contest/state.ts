// The ordered channel preserves the baseline across patches. Decode into a
// copy so a malformed packet never applies only part of a transition.
export class ContestState {
  fields?: Uint8Array;
  apply(packet: Uint8Array) {
    if (packet[0] === 255) {
      if (packet.length !== 8) return false;
      this.fields = packet.slice(1);
      return true;
    }
    if (!this.fields || !packet.length || packet.length % 2) return false;
    const next = this.fields.slice();
    let previous = -1;
    for (let i = 0; i < packet.length; i += 2) {
      const field = packet[i];
      if (field <= previous || field >= next.length) return false;
      next[field] = packet[i + 1];
      previous = field;
    }
    this.fields = next;
    return true;
  }
}
