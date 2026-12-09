import assert from 'node:assert/strict';
import { createInterface } from 'node:readline';
import { request } from '@playwright/test';
import * as opaque from '@serenity-kit/opaque';

await opaque.ready;

const origin = process.env.TEST_ORIGIN!;
const invitation = new URL(process.env.TEST_INVITATION!).hash.slice(1);
const password = 'correct horse registry staple';
const keyStretching = { 'argon2id-custom': { iterations: 1, memory: 65536, parallelism: 4 } } as const;
const browser = await request.newContext({ baseURL: origin, ignoreHTTPSErrors: true });

try {
    await browser.get('/enroll');
    async function headers() {
        const csrfCookie = (await browser.storageState()).cookies.find((cookie) => cookie.name === 'XSRF-TOKEN');
        assert.ok(csrfCookie, 'page sets the CSRF cookie');
        return { 'X-XSRF-TOKEN': decodeURIComponent(csrfCookie.value), Accept: 'application/json' };
    }
    const post = async (path: string, data: object) => browser.post(path, { data, headers: await headers() });

    const registration = opaque.client.startRegistration({ password });
    const challengeResponse = await post('/enroll/begin', { invitation, value: registration.registrationRequest });
    assert.equal(challengeResponse.status(), 200, await challengeResponse.text());
    const challenge = await challengeResponse.json();
    const finish = opaque.client.finishRegistration({
        password,
        clientRegistrationState: registration.clientRegistrationState,
        registrationResponse: challenge.value,
        keyStretching,
    });
    const enrolled = await post('/enroll/finish', { invitation, value: finish.registrationRecord });
    assert.equal(enrolled.status(), 200, await enrolled.text());

    const loginStart = opaque.client.startLogin({ password });
    const loginChallengeResponse = await post('/login/begin', {
        email: 'admin@example.test',
        value: loginStart.startLoginRequest,
    });
    assert.equal(loginChallengeResponse.status(), 200, await loginChallengeResponse.text());
    const loginChallenge = await loginChallengeResponse.json();
    const loginFinish = opaque.client.finishLogin({
        password,
        clientLoginState: loginStart.clientLoginState,
        loginResponse: loginChallenge.value,
        keyStretching,
    });
    assert.ok(loginFinish, 'the provisioned administrator authenticates with OPAQUE');
    const loggedIn = await post('/login/finish', { tx: loginChallenge.tx, value: loginFinish.finishLoginRequest });
    assert.equal(loggedIn.status(), 200, await loggedIn.text());

    const gcResponsePromise = post('/admin/maintenance', { action: 'gc' });
    let draining = false;
    let lastState = '';
    const deadline = Date.now() + 15_000;
    while (Date.now() < deadline) {
        const stateResponse = await browser.get('/admin/maintenance/status');
        lastState = `${stateResponse.status()} ${await stateResponse.text()}`;
        if (stateResponse.ok()) {
            const state = JSON.parse(lastState.slice(lastState.indexOf(' ') + 1));
            if (state.blocked && !state.ready && state.outcome === 'draining') {
                draining = true;
                break;
            }
        }
        await new Promise((resolve) => setTimeout(resolve, 25));
    }
    if (!draining) {
        const result = await gcResponsePromise;
        assert.fail(`GC did not enter draining; status=${result.status()} body=${await result.text()}; \
state=${lastState}`);
    }
    console.log('GC_DRAINING');

    const commands = createInterface({ input: process.stdin });
    await new Promise<void>((resolve) => commands.once('line', resolve));
    const gcResponse = await gcResponsePromise;
    assert.equal(gcResponse.status(), 500, await gcResponse.text());
    const collected = await (await browser.get('/admin/maintenance/status')).json();
    assert.deepEqual(
        { blocked: collected.blocked, ready: collected.ready, outcome: collected.outcome },
        { blocked: true, ready: true, outcome: 'collected' },
        'the new Caddy generation observes the durable GC result after the old request is interrupted',
    );

    const recovered = await post('/admin/maintenance', { action: 'recover' });
    assert.equal(recovered.status(), 200, await recovered.text());
    const state = await (await browser.get('/admin/maintenance/status')).json();
    assert.deepEqual(
        { blocked: state.blocked, ready: state.ready, outcome: state.outcome },
        { blocked: false, ready: true, outcome: 'recovered' },
        'an authorized explicit recovery reopens writes after reload and GC',
    );
    console.log('GC_RELOAD_RECOVERED');
    commands.close();
} finally {
    await browser.dispose();
}
