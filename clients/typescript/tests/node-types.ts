import { connect, issueGuestToken, type Options } from '@millsmess/client/node';

const options: Options = { baseURL: 'https://example.invalid' };
void connect('token', options);
void issueGuestToken(options);
// @ts-expect-error Node has no default browser origin.
void connect('token');
// @ts-expect-error Node calls require an explicit base URL.
void issueGuestToken({});
