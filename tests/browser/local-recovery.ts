import assert from 'node:assert/strict';
import { createInterface } from 'node:readline';
import { request } from '@playwright/test';
import * as opaque from '@serenity-kit/opaque';

await opaque.ready;
const browser = await request.newContext({ baseURL: process.env.TEST_ORIGIN!, ignoreHTTPSErrors: true });
const commands = createInterface({ input: process.stdin });
const keyStretching = { 'argon2id-custom': { iterations: 1, memory: 65536, parallelism: 4 } } as const;

async function readLine() {
    return new Promise<string>((resolve) => commands.once('line', resolve));
}

try {
    await browser.get('/enroll');
    let csrf = (await browser.storageState()).cookies.find((cookie) => cookie.name === 'XSRF-TOKEN')!;
    let headers = { 'X-XSRF-TOKEN': decodeURIComponent(csrf.value), Accept: 'application/json' };
    const enroll = async (url: string, password: string) => {
        await browser.get('/enroll');
        csrf = (await browser.storageState()).cookies.find((cookie) => cookie.name === 'XSRF-TOKEN')!;
        headers = { 'X-XSRF-TOKEN': decodeURIComponent(csrf.value), Accept: 'application/json' };
        const invitation = new URL(url).hash.slice(1);
        const start = opaque.client.startRegistration({ password });
        const challengeResponse = await browser.post('/enroll/begin', {
            data: { invitation, value: start.registrationRequest },
            headers,
        });
        assert.equal(challengeResponse.status(), 200, await challengeResponse.text());
        const challenge = await challengeResponse.json();
        const finish = opaque.client.finishRegistration({
            password,
            clientRegistrationState: start.clientRegistrationState,
            registrationResponse: challenge.value,
            keyStretching,
        });
        const failedEnrollment = await browser.post('/enroll/finish', {
            data: { invitation, value: 'not-an-opaque-record' },
            headers,
        });
        assert.equal(failedEnrollment.status(), 422, 'an invalid OPAQUE proof cannot enroll the account');
        const response = await browser.post('/enroll/finish', {
            data: { invitation, value: finish.registrationRecord },
            headers,
        });
        assert.ok(response.status() < 400, await response.text());
    };
    const signIn = async (password: string) => {
        csrf = (await browser.storageState()).cookies.find((cookie) => cookie.name === 'XSRF-TOKEN')!;
        headers = { 'X-XSRF-TOKEN': decodeURIComponent(csrf.value), Accept: 'application/json' };
        const start = opaque.client.startLogin({ password });
        const challenge = await browser.post('/login/begin', {
            data: { email: 'admin@example.test', value: start.startLoginRequest },
            headers,
        });
        assert.equal(challenge.status(), 200, await challenge.text());
        const login = await challenge.json();
        const finish = opaque.client.finishLogin({
            password,
            clientLoginState: start.clientLoginState,
            loginResponse: login.value,
            keyStretching,
        });
        assert.ok(finish, 'OPAQUE proof matches the registered password');
        const response = await browser.post('/login/finish', {
            data: { tx: login.tx, value: finish.finishLoginRequest },
            headers,
        });
        assert.ok(response.status() < 400, await response.text());
    };

    const initialInvitation = process.env.TEST_INVITATION!;
    await enroll(initialInvitation, 'first administrator password');
    await signIn('first administrator password');
    const dashboard = await browser.get('/dashboard');
    assert.equal(dashboard.status(), 200, 'the initial administrator session is active');
    console.log('OLD_SESSION_READY');

    const recoveryURL = await readLine();
    const recoveryInvitation = new URL(recoveryURL).hash.slice(1);
    const staleSession = await browser.get('/dashboard');
    assert.equal(staleSession.url().endsWith('/login'), true, 'local recovery revokes the old web session');

    await enroll(recoveryURL, 'recovered administrator password');
    const oldStart = opaque.client.startLogin({ password: 'first administrator password' });
    const oldChallenge = await browser.post('/login/begin', {
        data: { email: 'admin@example.test', value: oldStart.startLoginRequest },
        headers,
    });
    assert.equal(oldChallenge.status(), 200);
    const oldLogin = await oldChallenge.json();
    assert.ok(
        !opaque.client.finishLogin({
            password: 'first administrator password',
            clientLoginState: oldStart.clientLoginState,
            loginResponse: oldLogin.value,
            keyStretching,
        }),
        'the pre-recovery OPAQUE credential no longer authenticates',
    );
    const replay = await browser.post('/enroll/begin', {
        data: { invitation: recoveryInvitation, value: 'not-an-opaque-message' },
        headers,
    });
    assert.equal(replay.status(), 422, 'a consumed recovery invitation cannot be replayed');
    await signIn('recovered administrator password');
    assert.equal(
        (await browser.get('/dashboard')).status(),
        200,
        'fresh recovery credential establishes a new session',
    );
    console.log('PASS local administrator break-glass recovery, old-session revocation, and fresh OPAQUE enrollment');
} finally {
    commands.close();
    await browser.dispose();
}
