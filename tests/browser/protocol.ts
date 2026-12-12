import assert from 'node:assert/strict';
import { request } from '@playwright/test';
import * as opaque from '@serenity-kit/opaque';

await opaque.ready;
const origin = process.env.TEST_ORIGIN!;
const browser = await request.newContext({ baseURL: origin, ignoreHTTPSErrors: true });
const page = await browser.get('/login');
assert.equal(page.status(), 200, 'login HTML');
const csrf = (await browser.storageState()).cookies.find((cookie) => cookie.name === 'XSRF-TOKEN')!;
const headers = { 'X-XSRF-TOKEN': decodeURIComponent(csrf.value), Accept: 'application/json' };
async function post(path: string, data: object) {
    return browser.post(path, { data, headers });
}

const password = 'correct horse registry staple';
const keyStretching = { 'argon2id-custom': { iterations: 1, memory: 65536, parallelism: 4 } } as const;
const invitation = new URL(process.env.TEST_INVITATION!).hash.slice(1);
// The browser journey already enrolled this account with the same invitation.
const { registrationRequest } = opaque.client.startRegistration({ password });
const replay = await post('/enroll/begin', { invitation, value: registrationRequest });
assert.equal(replay.status(), 422, 'a completed enrollment invitation cannot be replayed');
assert.ok((await replay.json()).errors.invitation);
const malformed = await post('/login/begin', { email: 'admin@example.test', value: 'not-an-opaque-message' });
assert.equal(malformed.status(), 422, 'protocol failures must be rejected');

const wrongPassword = 'incorrect password';
const wrong = opaque.client.startLogin({ password: wrongPassword });
const wrongChallenge = await post('/login/begin', { email: 'admin@example.test', value: wrong.startLoginRequest });
assert.equal(wrongChallenge.status(), 200, 'login responses do not reveal account/password validity');
const wrongLogin = await wrongChallenge.json();
assert.ok(
    !opaque.client.finishLogin({
        password: wrongPassword,
        clientLoginState: wrong.clientLoginState,
        loginResponse: wrongLogin.value,
        keyStretching,
    }),
    'incorrect credentials must not authenticate',
);

const ke1 = opaque.client.startLogin({ password });
const ke2 = await post('/login/begin', { email: 'admin@example.test', value: ke1.startLoginRequest });
assert.equal(ke2.status(), 200, await ke2.text());
const login = await ke2.json();
const ke3 = opaque.client.finishLogin({
    password,
    clientLoginState: ke1.clientLoginState,
    loginResponse: login.value,
    keyStretching,
});
if (!ke3) {
    throw new Error('Serenity must authenticate Go KE2');
}
const loggedIn = await post('/login/finish', { tx: login.tx, value: ke3.finishLoginRequest });
assert.equal(loggedIn.status(), 200, await loggedIn.text());
console.log(
    'PASS Serenity 1.1.0 KE3 verification and incorrect-credential/protocol rejection against Bytemare v0.18.0',
);
await browser.dispose();
