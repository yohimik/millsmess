import test from 'node:test';
import assert from 'node:assert/strict';
import { connect, issueGuestToken } from '@millsmess/client/node';
import { MillsClient } from '@millsmess/client/browser';

test('Node uses an explicit origin and shares the browser protocol', async t => {
  const baseURL = new URL('http://127.0.0.1:8081');
  t.mock.method(globalThis, 'fetch', async (url: URL) => {
    assert.equal(url.href, 'http://127.0.0.1:8081/graphql');
    return Response.json({ data: { issueGuestToken: { token: 't', playerId: 'p', expiresAt: 'later' } } });
  });
  const guest = await issueGuestToken({ baseURL });
  const socket = t.mock.method(MillsClient, 'connect', async () => { throw Error('test connection'); });
  await assert.rejects(connect(guest.token, { baseURL }), /test connection/);
  assert.deepEqual(socket.mock.calls[0].arguments, ['t', { baseURL }]);
});
