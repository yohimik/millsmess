// Generated from examples/arena/browser/demo.ts. Edit the TypeScript source.
import { MillsClient, issueGuestToken } from '/client.js';
function get(id) {
    return document.getElementById(id);
}
const key = () => crypto.randomUUID();
let client;
get('start').onclick = async () => {
    get('start').disabled = true;
    get('status').textContent = 'Connecting…';
    let roomId;
    try {
        const { token } = await issueGuestToken();
        client = await MillsClient.connect(token, {
            onState({ tick, data }) {
                const { Node, Players } = JSON.parse(atob(data.payload));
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
            regionId: await fetch('/region').then((r) => r.text()),
            idempotencyKey: key(),
            settings: { visibility: 'unlisted', maxPlayers: 6, maxSpectators: 0 },
        }));
        await client.startSession({ roomId, idempotencyKey: key() });
        const { ticket, schemaHash } = await client.joinRoom({
            roomId,
            idempotencyKey: key(),
            role: 'player',
            simulationEncodings: ['json'],
        });
        await client.attach({
            ticket,
            schemaHash,
            protocol: 1,
            supported: [1],
            clientBuild: 'web',
            simulationEncodings: ['json'],
            nextInputSequence: '1',
        });
        get('leave').disabled = false;
        get('open').href = '/?room=' + encodeURIComponent(roomId);
        get('open').hidden = false;
    }
    catch (error) {
        get('status').textContent = error instanceof Error ? error.message : String(error);
        get('start').disabled = false;
        client?.disconnect();
    }
};
get('leave').onclick = () => client?.disconnect();
window.onpagehide = () => client?.disconnect();
