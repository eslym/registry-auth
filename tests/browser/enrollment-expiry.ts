import assert from 'node:assert/strict';
import { createInterface } from 'node:readline';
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
    const start = opaque.client.startRegistration({ password });
    const response = await browser.post('/enroll/begin', {
        data: { invitation, value: start.registrationRequest },
        headers,
    });
    assert.equal(response.status(), 200, 'a current invitation accepts a real OPAQUE registration request');
    const challenge = await response.json();
    const finish = opaque.client.finishRegistration({
        password,
        clientRegistrationState: start.clientRegistrationState,
        registrationResponse: challenge.value,
        keyStretching: { 'argon2id-custom': { iterations: 1, memory: 65536, parallelism: 4 } },
    });

    const commands = createInterface({ input: process.stdin });
    const ready = new Promise<void>((resolve) => commands.once('line', resolve));
    console.log('PREPARED');
    await ready;

    const enrolled = await browser.post('/enroll/finish', {
        data: { invitation, value: finish.registrationRecord },
        headers,
    });
    const expected = Number(process.env.TEST_EXPECTED_STATUS);
    assert.equal(enrolled.status(), expected, `enrollment after invitation lifetime: ${await enrolled.text()}`);
    console.log(`PASS invitation accepted before expiry and returned ${expected} after time travel`);
    commands.close();
} finally {
    await browser.dispose();
}
