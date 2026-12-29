import { unpack } from './wire.ts';
import { BinaryView, MillsClient, listRegions, regionSocket, issueGuestToken } from '@millsmess/client/browser';
function get(id: 'start' | 'leave'): HTMLButtonElement;
function get(id: 'open'): HTMLAnchorElement;
function get(id: 'status'): HTMLOutputElement;
function get(id: string) {
  return document.getElementById(id)!;
}
const key = () => crypto.randomUUID();
let client: MillsClient | undefined;
get('start').onclick = async () => {
  get('start').disabled = true;
  get('status').textContent = 'Connecting…';
  let roomId: string;
  const baseline = new BinaryView();
  try {
    const { token } = await issueGuestToken();
    client = await MillsClient.connect(token, {
      socketURL: regionSocket(await listRegions(), new URL(location.href).searchParams.get('region') ?? undefined),
      onState({ tick, data }) {
        const view = baseline.apply(+tick, Uint8Array.from(atob(data.payload), c => c.charCodeAt(0)));
        if (!view) return;
        const { Node, Players } = unpack(view);
        get('status').textContent =
          'Room  ' + roomId + '\nEngine  ' + Node + '\nPlayers  ' + Players.length + '\nTick  ' + tick;
      },
      onClose() {
        get('start').disabled = false;
        get('leave').disabled = true;
        get('open').hidden = true;
        get('status').textContent = 'Disconnected';
      },
    });
    ({ roomId } = await client.createRoom({
      gameId: 'skiff',
      regionId: client.region,
      idempotencyKey: key(),
      settings: { visibility: 'unlisted', maxPlayers: 6, maxSpectators: 0 },
    }));
    await client.startSession({ roomId, idempotencyKey: key() });
    const { ticket, schemaHash } = await client.joinRoom({
      roomId,
      idempotencyKey: key(),
      role: 'player',
      simulationEncodings: ['binary'],
    });
    await client.attach({
      ticket,
      schemaHash,
      protocol: 1,
      supported: [1],
      clientBuild: 'web', transport: 'websocket',
      simulationEncodings: ['binary'],
      nextInputSequence: '1',
    });
    get('leave').disabled = false;
    get('open').href = '/?room=' + encodeURIComponent(roomId);
    get('open').hidden = false;
  } catch (error) {
    get('status').textContent = error instanceof Error ? error.message : String(error);
    get('start').disabled = false;
    client?.disconnect();
  }
};
get('leave').onclick = () => client?.disconnect();
window.onpagehide = () => client?.disconnect();
