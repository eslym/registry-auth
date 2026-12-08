import assert from 'node:assert/strict';
import { createInterface } from 'node:readline';
import { request } from '@playwright/test';
import * as opaque from '@serenity-kit/opaque';

await opaque.ready;
const browser = await request.newContext({ baseURL: process.env.TEST_ORIGIN!, ignoreHTTPSErrors: true });
const keyStretching = { 'argon2id-custom': { iterations: 1, memory: 65536, parallelism: 4 } } as const;
const originalPassword = 'correct horse registry staple';
let password = originalPassword;
const commands = createInterface({ input: process.stdin });
async function checkpoint(label: string) {
    const continued = new Promise<void>((resolve) => commands.once('line', resolve));
    console.log(label);
    await continued;
}
async function headers() {
    const csrf = (await browser.storageState()).cookies.find((cookie) => cookie.name === 'XSRF-TOKEN')!;
    return { 'X-XSRF-TOKEN': decodeURIComponent(csrf.value), Accept: 'application/json' };
}
async function post(path: string, data: object) {
    return browser.post(path, { data, headers: await headers() });
}
async function proveCredential(startPath: string, finishPath: string) {
    const start = opaque.client.startLogin({ password });
    const response = await post(startPath, { email: 'admin@example.test', value: start.startLoginRequest });
    assert.equal(response.status(), 200, await response.text());
    const challenge = await response.json();
    const finish = opaque.client.finishLogin({
        password,
        clientLoginState: start.clientLoginState,
        loginResponse: challenge.value,
        keyStretching,
    });
    assert.ok(finish);
    return post(finishPath, { tx: challenge.tx, value: finish.finishLoginRequest });
}
async function passwordChange(currentPassword: string, newPassword: string, registrationRecord = '') {
    const start = opaque.client.startLogin({ password: currentPassword });
    const response = await post('/password-change-requests', { value: start.startLoginRequest });
    assert.equal(response.status(), 200, await response.text());
    const challenge = await response.json();
    const finish = opaque.client.finishLogin({
        password: currentPassword,
        clientLoginState: start.clientLoginState,
        loginResponse: challenge.value,
        keyStretching,
    });
    assert.ok(finish, 'current password must complete OPAQUE verification');
    const result = await post('/password-change', {
        tx: challenge.tx,
        value: finish.finishLoginRequest,
        registration_record: registrationRecord,
    });
    return result;
}
async function login(password: string) {
    const start = opaque.client.startLogin({ password });
    const response = await post('/login-requests', { email: 'admin@example.test', value: start.startLoginRequest });
    assert.equal(response.status(), 200, await response.text());
    const challenge = await response.json();
    const finish = opaque.client.finishLogin({
        password,
        clientLoginState: start.clientLoginState,
        loginResponse: challenge.value,
        keyStretching,
    });
    return finish ? post('/login', { tx: challenge.tx, value: finish.finishLoginRequest }) : null;
}
try {
    await browser.get('/enroll');
    const start = opaque.client.startRegistration({ password });
    const response = await post('/enrollment-requests', {
        invitation: process.env.TEST_INVITATION!,
        value: start.registrationRequest,
    });
    assert.equal(response.status(), 200, await response.text());
    const challenge = await response.json();
    const finish = opaque.client.finishRegistration({
        password,
        clientRegistrationState: start.clientRegistrationState,
        registrationResponse: challenge.value,
        keyStretching,
    });
    const enrolled = await post('/enroll', {
        invitation: process.env.TEST_INVITATION!,
        value: finish.registrationRecord,
    });
    assert.equal(enrolled.status(), 200, await enrolled.text());
    const loggedIn = await proveCredential('/login-requests', '/login');
    assert.equal(loggedIn.status(), 200, await loggedIn.text());
    const issued = await post('/personal-access-tokens', { name: 'durable automation', mode: 'inherit' });
    assert.equal(issued.status(), 201, await issued.text());
    const credential = await issued.json();
    assert.equal(credential.secret.length, 43);
    const inspectionPath = `/personal-access-tokens/${credential.token.id}`;
    const restrictions = [
        { expression: 'resource_name == "team/private"', actions: [] },
        { expression: 'true', actions: ['pull'] },
    ];
    const restrictedIssued = await post('/personal-access-tokens', {
        name: 'durable restrictions',
        mode: 'restricted',
        rules: restrictions,
    });
    assert.equal(restrictedIssued.status(), 201, await restrictedIssued.text());
    const restrictedCredential = await restrictedIssued.json();
    const restrictedInspection = await browser.get(`/personal-access-tokens/${restrictedCredential.token.id}`, {
        headers: await headers(),
    });
    assert.equal(restrictedInspection.status(), 200);
    const durableRestrictions = await restrictedInspection.json();
    assert.equal(durableRestrictions.mode, 'restricted');
    assert.deepEqual(
        durableRestrictions.rules,
        restrictions,
        'restriction order and deny grants persist across restart',
    );
    assert.ok(!(await restrictedInspection.text()).includes(restrictedCredential.secret));
    const inspected = await browser.get(inspectionPath, { headers: await headers() });
    assert.equal(inspected.status(), 200, await inspected.text());
    const safe = await inspected.json();
    assert.equal(safe.name, 'durable automation');
    assert.ok(safe.expires_at > Math.floor(Date.now() / 1000));
    assert.ok(!(await inspected.text()).includes(credential.secret), 'inspection never redisplays secret');
    const authHeaders = {
        Authorization: `Basic ${Buffer.from(`${credential.token.id}:${credential.secret}`).toString('base64')}`,
    };
    const active = await browser.get('/api/token?service=registry', { headers: authHeaders });
    assert.equal(active.status(), 200, await active.text());
    const oldBearer = (await active.json()).token as string;
    const oldRegistryAccess = await browser.get('/v2/', {
        headers: { Authorization: `Bearer ${oldBearer}` },
    });
    assert.equal(oldRegistryAccess.status(), 200, 'fresh registry access token authorizes the public protocol');
    const wrongPassword = 'incorrect routine password';
    const wrongStart = opaque.client.startLogin({ password: wrongPassword });
    const wrongChallenge = await post('/password-change-requests', { value: wrongStart.startLoginRequest });
    assert.equal(wrongChallenge.status(), 200, 'the current-credential challenge does not reveal password validity');
    const wrongLoginChallenge = await wrongChallenge.json();
    assert.ok(
        !opaque.client.finishLogin({
            password: wrongPassword,
            clientLoginState: wrongStart.clientLoginState,
            loginResponse: wrongLoginChallenge.value,
            keyStretching,
        }),
        'an incorrect current password cannot complete the password-change proof',
    );
    const rejectedReplacement = opaque.client.startRegistration({ password: 'rejected replacement password' });
    const rejectedRegistrationChallenge = await post('/password-change-registration-requests', {
        value: rejectedReplacement.registrationRequest,
    });
    assert.equal(rejectedRegistrationChallenge.status(), 200, await rejectedRegistrationChallenge.text());
    const rejectedRegistrationRecord = opaque.client.finishRegistration({
        password: 'rejected replacement password',
        clientRegistrationState: rejectedReplacement.clientRegistrationState,
        registrationResponse: (await rejectedRegistrationChallenge.json()).value,
        keyStretching,
    }).registrationRecord;
    const auditEvents = async () => {
        const response = await browser.get('/audit');
        assert.equal(response.status(), 200, 'password-change outcomes are visible in the audit');
        const text = await response.text();
        const page = JSON.parse(text.match(/<script data-page="app" type="application\/json">(.*?)<\/script>/s)![1]);
        return { events: page.props.events, text, userID: String(page.props.auth.user.id) };
    };
    const beforeRejectedChange = await auditEvents();
    const rejectedChangeCount = beforeRejectedChange.events.filter(
        (event: { actor: string; target: string; event: string; outcome: string }) =>
            event.actor === 'browser' &&
            event.target === beforeRejectedChange.userID &&
            event.event === 'password.changed' &&
            event.outcome === 'rejected',
    ).length;
    const rejectedChange = await post('/password-change', {
        tx: wrongLoginChallenge.tx,
        value: 'invalid-current-credential-proof',
        registration_record: rejectedRegistrationRecord,
    });
    assert.equal(rejectedChange.status(), 422, 'the server rejects a failed current-credential proof');
    const afterRejectedChange = await auditEvents();
    assert.equal(
        afterRejectedChange.events.filter(
            (event: { actor: string; target: string; event: string; outcome: string }) =>
                event.actor === 'browser' &&
                event.target === afterRejectedChange.userID &&
                event.event === 'password.changed' &&
                event.outcome === 'rejected',
        ).length,
        rejectedChangeCount + 1,
        'the failed current-credential proof adds a new audit row for browser actor, account target, password-change event, and rejected outcome',
    );
    for (const secret of [
        wrongPassword,
        wrongStart.clientLoginState,
        wrongLoginChallenge.tx,
        'rejected replacement password',
        rejectedRegistrationRecord,
        'invalid-current-credential-proof',
    ]) {
        assert.ok(
            !afterRejectedChange.text.includes(secret),
            'the failed password-change audit contains no credentials or protocol messages',
        );
    }
    assert.equal((await login(password))?.status(), 200, 'failed verification leaves the existing credential usable');
    const otherSession = await request.newContext({
        baseURL: process.env.TEST_ORIGIN!,
        ignoreHTTPSErrors: true,
        storageState: await browser.storageState(),
    });
    const failedChange = await passwordChange(password, 'next registry password', 'invalid-registration-record');
    assert.equal(failedChange.status(), 422, 'malformed replacement records do not change enrollment');
    const afterFailedChange = await login(password);
    assert.equal(afterFailedChange?.status(), 200, 'the original credential still works after a rejected change');
    const newPassword = 'new routine registry password';
    const replacement = opaque.client.startRegistration({ password: newPassword });
    const loginStart = opaque.client.startLogin({ password });
    const currentChallenge = await post('/password-change-requests', { value: loginStart.startLoginRequest });
    assert.equal(currentChallenge.status(), 200, await currentChallenge.text());
    const currentLogin = await currentChallenge.json();
    const registration = await post('/password-change-registration-requests', {
        value: replacement.registrationRequest,
    });
    assert.equal(registration.status(), 200, await registration.text());
    const registrationChallenge = await registration.json();
    const currentKE3 = opaque.client.finishLogin({
        password,
        clientLoginState: loginStart.clientLoginState,
        loginResponse: currentLogin.value,
        keyStretching,
    });
    assert.ok(currentKE3);
    const newRecord = opaque.client.finishRegistration({
        password: newPassword,
        clientRegistrationState: replacement.clientRegistrationState,
        registrationResponse: registrationChallenge.value,
        keyStretching,
    }).registrationRecord;
    const savedChange = await post('/password-change', {
        tx: currentLogin.tx,
        value: currentKE3.finishLoginRequest,
        registration_record: newRecord,
    });
    assert.equal(savedChange.status(), 200, await savedChange.text());
    await checkpoint('PASSWORD_CHANGED');
    assert.equal(
        (await browser.get('/dashboard', { maxRedirects: 0 })).status(),
        200,
        'the current web session remains active',
    );
    assert.equal(
        (await otherSession.get('/dashboard', { maxRedirects: 0 })).status(),
        302,
        'other web sessions are revoked',
    );
    const retainedPAT = await browser.get('/api/token?service=registry', { headers: authHeaders });
    assert.equal(retainedPAT.status(), 200, 'routine password change preserves active PATs');
    if (process.env.TEST_ADVANCE_CLOCK !== 'true') {
        assert.equal(
            (await browser.get('/v2/', { headers: { Authorization: `Bearer ${oldBearer}` } })).status(),
            200,
            'routine password change preserves issued registry access-token authority',
        );
    } else {
        console.log('SKIP bearer-survival assertion: this scenario advances beyond the configured bearer lifetime');
    }
    assert.equal(await login(password), null, 'old password cannot authenticate after change');
    assert.equal((await login(newPassword))?.status(), 200, 'new password authenticates through OPAQUE');
    password = newPassword;
    const audit = await browser.get('/audit');
    assert.equal(audit.status(), 200, 'password-change outcomes are visible in the security audit');
    const auditText = await audit.text();
    assert.ok(auditText.includes('password.changed'), 'the audit records the successful credential change');
    assert.ok(auditText.includes('rejected'), 'the audit records failed password-change attempts');
    for (const secret of [
        originalPassword,
        newPassword,
        credential.secret,
        oldBearer,
        newRecord,
        currentLogin.value,
        currentKE3.finishLoginRequest,
    ]) {
        assert.ok(
            !auditText.includes(secret),
            'the security audit never stores OPAQUE messages or reusable credentials',
        );
    }
    await otherSession.dispose();
    const paused = await post(`/personal-access-tokens/${credential.token.id}/pause`, {});
    assert.equal(paused.status(), 200, await paused.text());
    assert.ok((await paused.json()).token.paused_at, 'pause state is visible over the public browser protocol');
    const pausedIssue = await browser.get('/api/token?service=registry', { headers: authHeaders });
    assert.equal(pausedIssue.status(), 401, 'paused PAT cannot issue registry access tokens');
    await checkpoint('PAT_PAUSED');
    const persistedPause = await browser.get(`/personal-access-tokens/${credential.token.id}`, {
        headers: await headers(),
    });
    assert.equal(persistedPause.status(), 200);
    assert.ok((await persistedPause.json()).paused_at, 'pause survives an application process restart');
    const oldAfterRestart = await browser.get('/v2/', {
        headers: { Authorization: `Bearer ${oldBearer}` },
    });
    assert.equal(oldAfterRestart.status(), 401, 'pre-pause registry access token stays invalid after restart');
    if (process.env.TEST_ADVANCE_CLOCK === 'true') {
        const stale = await post('/personal-access-tokens', { name: 'unattended', mode: 'inherit' });
        assert.equal(stale.status(), 403, 'unattended web session cannot mint PATs');
    }
    const confirmedForResume = await proveCredential('/credential-confirmation-requests', '/credential-confirmation');
    assert.equal(confirmedForResume.status(), 200, await confirmedForResume.text());
    const resumed = await post(`/personal-access-tokens/${credential.token.id}/resume`, {});
    assert.equal(resumed.status(), 200, await resumed.text());
    assert.equal((await resumed.json()).token.paused_at, null, 'resume keeps the same PAT active');
    const afterResume = await browser.get('/api/token?service=registry', { headers: authHeaders });
    assert.equal(afterResume.status(), 200, 'resume preserves the original PAT secret');
    const oldAfterResume = await browser.get('/v2/', {
        headers: { Authorization: `Bearer ${oldBearer}` },
    });
    assert.equal(oldAfterResume.status(), 401, 'resume never revives the pre-pause registry access token');
    const wrong = opaque.client.startLogin({ password: 'wrong password' });
    const wrongResponse = await post('/credential-confirmation-requests', { value: wrong.startLoginRequest });
    assert.equal(wrongResponse.status(), 200);
    assert.ok(
        !opaque.client.finishLogin({
            password: 'wrong password',
            clientLoginState: wrong.clientLoginState,
            loginResponse: (await wrongResponse.json()).value,
            keyStretching,
        }),
    );
    const confirmed = await proveCredential('/credential-confirmation-requests', '/credential-confirmation');
    assert.equal(confirmed.status(), 200, await confirmed.text());
    assert.equal((await confirmed.json()).confirmed, true);
    const restricted = await post('/personal-access-tokens', { name: 'deny all', mode: 'restricted', rules: [] });
    assert.equal(restricted.status(), 201, await restricted.text());
    const revoked = await browser.delete(inspectionPath, { headers: await headers(), maxRedirects: 0 });
    assert.equal(revoked.status(), 302);
    const rejected = await browser.get('/api/token?service=registry', { headers: authHeaders });
    assert.equal(rejected.status(), 401, 'revoked secret rejected');
    console.log('PASS OPAQUE freshness, verifier-backed issuance, durable owner inspection and revocation');
} finally {
    commands.close();
    await browser.dispose();
}
