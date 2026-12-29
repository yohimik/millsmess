import { connect, issueGuestToken, type Options } from '@millsmess/client/node';

const options: Options = { baseURL: 'https://example.invalid' };
void connect('token', options);
void issueGuestToken(options);
// @ts-expect-error Node has no default browser origin.
void connect('token');
// @ts-expect-error Node calls require an explicit base URL.
void issueGuestToken({});

async function roomTypes() {
  const client = await connect('token', options);
  const guest = await issueGuestToken(options);
  const { roomId } = await client.createRoom({
    gameId: 'arena', regionId: client.region, idempotencyKey: 'key',
    settings: { visibility: 'public', maxPlayers: 2, maxSpectators: 0 },
  });
  const session = await client.startSession({ roomId, idempotencyKey: 'start' });
  // @ts-expect-error A guest player ID cannot be used as a room ID.
  await client.startSession({ roomId: guest.playerId, idempotencyKey: 'start' });
  // @ts-expect-error Session and room IDs stay separate across client responses.
  await client.joinRoom({ roomId: session.sessionId, idempotencyKey: 'join', role: 'player' });
}
