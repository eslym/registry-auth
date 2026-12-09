import assert from 'node:assert/strict';
import { request } from '@playwright/test';
import * as opaque from '@serenity-kit/opaque';

await opaque.ready;
const browser = await request.newContext({ baseURL: process.env.TEST_ORIGIN!, ignoreHTTPSErrors: true });
try {
    await browser.get('/enroll');
    const csrf = (await browser.storageState()).cookies.find((cookie) => cookie.name === 'XSRF-TOKEN')!;
    const headers = { 'X-XSRF-TOKEN': decodeURIComponent(csrf.value), Accept: 'application/json' };
    const invitation = process.env.TEST_INVITATION!;
    const password = 'correct horse registry staple';
    const keyStretching = { 'argon2id-custom': { iterations: 1, memory: 65536, parallelism: 4 } } as const;

    const prepared = await Promise.all(
        [1, 2].map(async () => {
            const start = opaque.client.startRegistration({ password });
            const response = await browser.post('/enroll/begin', {
                data: { invitation, value: start.registrationRequest },
                headers,
            });
            assert.equal(response.status(), 200, 'both clients begin while the invitation remains unused');
            const challenge = await response.json();
            const finish = opaque.client.finishRegistration({
                password,
                clientRegistrationState: start.clientRegistrationState,
                registrationResponse: challenge.value,
                keyStretching,
            });
            return finish.registrationRecord;
        }),
    );

    // Keep both valid registration records ready before either consumes the invitation.
    const outcomes = await Promise.all(
        prepared.map((registrationRecord) =>
            browser.post('/enroll/finish', { data: { invitation, value: registrationRecord }, headers }),
        ),
    );
    const statuses = outcomes.map((outcome) => outcome.status()).sort((left, right) => left - right);
    assert.deepEqual(statuses, [200, 422], 'only one competing enrollment can consume the invitation');

    const loginStart = opaque.client.startLogin({ password });
    const challenge = await browser.post('/login/begin', {
        data: { email: 'admin@example.test', value: loginStart.startLoginRequest },
        headers,
    });
    assert.equal(challenge.status(), 200, 'the accepted enrollment creates a usable credential');
    const loginResponse = await challenge.json();
    const login = opaque.client.finishLogin({
        password,
        clientLoginState: loginStart.clientLoginState,
        loginResponse: loginResponse.value,
        keyStretching,
    });
    assert.ok(login, 'the winning enrollment can complete OPAQUE login');
    const loggedIn = await browser.post('/login/finish', {
        data: { tx: loginResponse.tx, value: login.finishLoginRequest },
        headers,
    });
    assert.equal(loggedIn.status(), 200, 'the winning enrollment establishes a browser session');
    console.log('PASS synchronized competing OPAQUE enrollment admits one client, rejects one, and winner logs in');
} finally {
    await browser.dispose();
}
