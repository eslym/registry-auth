import assert from 'node:assert/strict';
import { createInterface } from 'node:readline';
import { chromium } from '@playwright/test';

const browser = await chromium.launch({
    headless: true,
    ...(process.env.PLAYWRIGHT_EXECUTABLE_PATH ? { executablePath: process.env.PLAYWRIGHT_EXECUTABLE_PATH } : {}),
});
const page = await browser.newPage({ ignoreHTTPSErrors: true });
page.setDefaultTimeout(10_000);
const origin = process.env.TEST_ORIGIN!;
const password = 'correct horse registry staple';
const commands = createInterface({ input: process.stdin });
page.on('pageerror', (error) => console.error(`PAGE_ERROR: ${error.message}`));

try {
    await page.goto(`${origin}/enroll#${process.env.TEST_INVITATION!}`);
    await page.getByLabel('Password', { exact: true }).fill(password);
    await page.getByLabel('Confirm password').fill(password);
    await page.getByRole('button', { name: 'Create account' }).click();
    await page.waitForURL('**/login');
    await page.getByLabel('Email').fill('admin@example.test');
    await page.getByLabel('Password').fill(password);
    await page.getByRole('button', { name: 'Sign in' }).click();
    await page.waitForURL('**/dashboard');
    await page.getByRole('link', { name: 'Personal access tokens', exact: true }).click();
    await page.getByRole('heading', { name: 'Personal access tokens', exact: true }).waitFor();
    const creationPanel = page.getByRole('region', { name: 'Create a token', exact: true });
    const lightPanel = await creationPanel.evaluate((element) => getComputedStyle(element).backgroundColor);
    const lightInput = await page
        .getByLabel('Token name')
        .evaluate((element) => getComputedStyle(element).backgroundColor);
    await page.getByRole('button', { name: 'Use dark theme', exact: true }).click();
    await page.getByRole('button', { name: 'Use light theme', exact: true }).waitFor();
    assert.notEqual(
        await creationPanel.evaluate((element) => getComputedStyle(element).backgroundColor),
        lightPanel,
        'token creation panel follows the dark theme',
    );
    assert.notEqual(
        await page.getByLabel('Token name').evaluate((element) => getComputedStyle(element).backgroundColor),
        lightInput,
        'token controls follow the dark theme',
    );
    const defaultExpiry = await page.getByLabel('Expires at', { exact: true }).inputValue();
    const days = (new Date(defaultExpiry).getTime() - Date.now()) / 86400000;
    assert.ok(days > 89 && days <= 90, 'visible default expiry is 90 days');
    await page.getByLabel('Token name').fill('browser automation');
    await page.getByLabel('Permissions', { exact: true }).selectOption('inherit');
    await page.getByRole('button', { name: 'Create token', exact: true }).click();
    const secretField = page.getByRole('textbox', { name: 'Token secret', exact: true });
    await secretField.waitFor();
    const secret = await secretField.inputValue();
    assert.equal(secret.length, 43);
    const id = await page.getByRole('textbox', { name: 'Token ID', exact: true }).inputValue();
    await page.getByRole('button', { name: 'Done', exact: true }).click();
    assert.equal(await secretField.count(), 0, 'issuance secret is dismissed');
    await page.reload();
    assert.ok(!(await page.content()).includes(secret), 'reload does not redisplay secret');
    await page.getByRole('button', { name: 'Inspect browser automation', exact: true }).click();
    assert.ok(!(await page.content()).includes(secret), 'inspection does not redisplay secret');
    await page
        .getByRole('article', { name: 'browser automation', exact: true })
        .getByText('Inherit current account permissions', { exact: true })
        .waitFor();
    const automation = page.getByRole('article', { name: 'browser automation', exact: true });
    page.once('dialog', (dialog) => dialog.accept());
    const paused = page.waitForResponse(
        (response) =>
            response.request().method() === 'POST' &&
            new URL(response.url()).pathname === `/personal-access-tokens/${id}/pause`,
    );
    await automation.getByRole('button', { name: 'Pause browser automation', exact: true }).click();
    assert.equal((await paused).status(), 200, 'pause updates the PAT');
    await automation.getByText('Paused — registry access is stopped', { exact: true }).waitFor();
    const inactive = await page.request.get(`${origin}/api/token?service=registry`, {
        headers: { Authorization: `Basic ${Buffer.from(`${id}:${secret}`).toString('base64')}` },
    });
    assert.equal(inactive.status(), 401, 'paused PAT secret cannot issue registry access tokens');
    const resumed = page.waitForResponse(
        (response) =>
            response.request().method() === 'POST' &&
            new URL(response.url()).pathname === `/personal-access-tokens/${id}/resume`,
    );
    await automation.getByRole('button', { name: 'Resume browser automation', exact: true }).click();
    assert.equal((await resumed).status(), 200, 'freshly confirmed owner resumes the PAT');
    await automation.getByText('Active', { exact: true }).waitFor();
    const activeAgain = await page.request.get(`${origin}/api/token?service=registry`, {
        headers: { Authorization: `Basic ${Buffer.from(`${id}:${secret}`).toString('base64')}` },
    });
    assert.equal(activeAgain.status(), 200, 'resume preserves the original PAT secret');

    const continued = new Promise<void>((resolve) => commands.once('line', resolve));
    console.log('PAT_READY');
    await continued;
    await page.getByLabel('Token name').fill('after unattended session');
    await page.getByLabel('Permissions', { exact: true }).selectOption('inherit');
    await page.getByRole('button', { name: 'Create token', exact: true }).click();
    await page.getByRole('button', { name: 'Confirm password', exact: true }).waitFor();
    await page.getByLabel('Password', { exact: true }).fill('wrong password');
    await page.getByRole('button', { name: 'Confirm password', exact: true }).click();
    await page
        .getByRole('alert')
        .filter({ hasText: /confirm|password/i })
        .waitFor();
    await page.getByLabel('Password', { exact: true }).fill(password);
    await page.getByRole('button', { name: 'Confirm password', exact: true }).click();
    await page.getByRole('button', { name: 'Confirm password', exact: true }).waitFor({ state: 'hidden' });
    await page.getByRole('button', { name: 'Create token', exact: true }).click();
    await secretField.waitFor();
    const secondSecret = await secretField.inputValue();
    await page.getByRole('link', { name: 'Home', exact: true }).click();
    await page.waitForURL('**/dashboard');
    await page.goBack();
    await page.getByRole('heading', { name: 'Personal access tokens', exact: true }).waitFor();
    assert.ok(!(await page.content()).includes(secondSecret), 'browser history cannot recover an issuance secret');
    page.once('dialog', (dialog) => dialog.accept());
    const revoked = page.waitForResponse(
        (response) =>
            response.request().method() === 'DELETE' &&
            new URL(response.url()).pathname === `/personal-access-tokens/${id}`,
    );
    await page.getByRole('button', { name: 'Revoke browser automation', exact: true }).click();
    assert.ok((await revoked).status() < 400, 'revocation completes before checking persisted state');
    const inspected = await page.request.get(`${origin}/personal-access-tokens/${id}`, {
        headers: { Accept: 'application/json' },
    });
    assert.equal(inspected.status(), 200);
    assert.ok((await inspected.json()).revoked_at, 'revocation persists');
    const registry = await page.request.get(`${origin}/api/token?service=registry`, {
        headers: { Authorization: `Basic ${Buffer.from(`${id}:${secret}`).toString('base64')}` },
    });
    assert.equal(registry.status(), 401, 'revoked PAT cannot obtain registry credentials');
    await page.goto(`${origin}/users`);
    const userForm = page.locator('form').first();
    await userForm.getByLabel('Name').fill('PAT owner');
    await userForm.getByLabel('Email').fill('owner@example.test');
    await userForm.getByRole('button', { name: 'Create user' }).click();
    const invitation = page.getByRole('textbox', { name: 'One-time invitation URL' });
    await invitation.waitFor();
    const ownerPage = await browser.newPage({ ignoreHTTPSErrors: true });
    ownerPage.setDefaultTimeout(10_000);
    await ownerPage.goto(await invitation.inputValue());
    await ownerPage.getByLabel('Password', { exact: true }).fill(password);
    await ownerPage.getByLabel('Confirm password').fill(password);
    await ownerPage.getByRole('button', { name: 'Create account' }).click();
    await ownerPage.waitForURL('**/login');
    await ownerPage.getByLabel('Email').fill('owner@example.test');
    await ownerPage.getByLabel('Password').fill(password);
    await ownerPage.getByRole('button', { name: 'Sign in' }).click();
    await ownerPage.waitForURL('**/dashboard');
    await ownerPage.getByRole('link', { name: 'Personal access tokens', exact: true }).click();
    assert.equal(await ownerPage.getByRole('button', { name: 'Inspect browser automation', exact: true }).count(), 0);
    const crossOwner = await ownerPage.request.get(`${origin}/personal-access-tokens/${id}`, {
        headers: { Accept: 'application/json' },
    });
    assert.equal(crossOwner.status(), 404, 'ordinary owner cannot inspect another account token');
    const csrf = (await ownerPage.context().cookies()).find((cookie) => cookie.name === 'XSRF-TOKEN')!;
    const crossRevoke = await ownerPage.request.delete(`${origin}/personal-access-tokens/${id}`, {
        headers: { Accept: 'application/json', 'X-XSRF-TOKEN': decodeURIComponent(csrf.value) },
    });
    assert.equal(crossRevoke.status(), 404, 'ordinary owner cannot revoke another account token');
    await ownerPage.getByLabel('Token name').fill('restricted automation');
    await ownerPage.getByLabel('Permissions', { exact: true }).selectOption('restricted');
    const expiryField = ownerPage.getByLabel('Expires at', { exact: true });
    const visibleDefault = await expiryField.inputValue();
    const maximum = await expiryField.getAttribute('max');
    assert.ok(maximum, 'maximum expiry is visible on the expiry control');
    await expiryField.fill('2099-01-01T00:00');
    assert.equal(
        await expiryField.evaluate((input) => (input as HTMLInputElement).validity.rangeOverflow),
        true,
        'browser enforces the one-year maximum',
    );
    await expiryField.fill(visibleDefault);
    await ownerPage.getByRole('button', { name: 'Add rule', exact: true }).click();
    await ownerPage.getByLabel('CEL expression').nth(0).fill('resource_type ==');
    await ownerPage.getByLabel('Actions', { exact: true }).nth(0).fill('pull');
    const invalidRestriction = ownerPage.waitForResponse(
        (response) =>
            response.request().method() === 'POST' && new URL(response.url()).pathname === '/personal-access-tokens',
    );
    await ownerPage.getByRole('button', { name: 'Create token', exact: true }).click();
    assert.equal((await invalidRestriction).status(), 422, 'server validates CEL restrictions from the form');
    await ownerPage
        .getByRole('alert')
        .filter({ hasText: /restriction|rule/i })
        .waitFor();
    await ownerPage.getByLabel('CEL expression').nth(0).fill('resource_name == "team/private"');
    await ownerPage.getByLabel('Actions', { exact: true }).nth(0).fill('');
    await ownerPage.getByRole('button', { name: 'Add rule', exact: true }).click();
    await ownerPage.getByLabel('CEL expression').nth(1).fill('true');
    const restrictionActions = ownerPage.getByLabel('Actions', { exact: true }).nth(1);
    await restrictionActions.pressSequentially('pull', { delay: 40 });
    await restrictionActions.press('Enter');
    assert.equal(await restrictionActions.inputValue(), 'pull\n', 'Enter preserves a new action line while editing');
    await restrictionActions.pressSequentially('delete', { delay: 40 });
    await restrictionActions.press('Home');
    await restrictionActions.press('Enter');
    await restrictionActions.press('ArrowUp');
    await restrictionActions.pressSequentially('  push', { delay: 40 });
    assert.equal(
        await restrictionActions.inputValue(),
        'pull\n  push\ndelete',
        'editing a middle action preserves raw whitespace and caret position',
    );
    await ownerPage.getByRole('button', { name: 'Move rule 2 up', exact: true }).click();
    assert.equal(await ownerPage.getByLabel('CEL expression').nth(0).inputValue(), 'true');
    assert.equal(await ownerPage.getByLabel('Actions', { exact: true }).nth(0).inputValue(), 'pull\npush\ndelete');
    await ownerPage.getByRole('button', { name: 'Move rule 1 down', exact: true }).click();
    const restrictedCreated = ownerPage.waitForResponse(
        (response) =>
            response.request().method() === 'POST' && new URL(response.url()).pathname === '/personal-access-tokens',
    );
    await ownerPage.getByRole('button', { name: 'Create token', exact: true }).click();
    assert.equal((await restrictedCreated).status(), 201, 'valid ordered restrictions create a token');
    const ownerSecret = ownerPage.getByRole('textbox', { name: 'Token secret', exact: true });
    await ownerSecret.waitFor();
    const restrictedSecret = await ownerSecret.inputValue();
    const restrictedID = await ownerPage.getByRole('textbox', { name: 'Token ID', exact: true }).inputValue();
    await ownerPage.getByRole('button', { name: 'Done', exact: true }).click();
    await ownerPage.getByRole('button', { name: 'Inspect restricted automation', exact: true }).click();
    const restrictionList = ownerPage.getByRole('list', { name: 'Token restrictions' });
    await restrictionList.waitFor();
    assert.match(await restrictionList.innerText(), /team\/private/);
    assert.match(await restrictionList.innerText(), /pull[\s\S]*push[\s\S]*delete/);
    const savedRestrictions = await ownerPage.request.get(`${origin}/personal-access-tokens/${restrictedID}`, {
        headers: { Accept: 'application/json' },
    });
    assert.equal(savedRestrictions.status(), 200);
    assert.deepEqual(
        (await savedRestrictions.json()).rules,
        [
            { expression: 'resource_name == "team/private"', actions: [] },
            { expression: 'true', actions: ['pull', 'push', 'delete'] },
        ],
        'typed actions normalize on blur and persist with their reordered restriction',
    );
    const escalation = await ownerPage.request.get(
        `${origin}/api/token?service=registry&scope=repository:team/app:pull,push,delete`,
        {
            headers: {
                Authorization: `Basic ${Buffer.from(`${restrictedID}:${restrictedSecret}`).toString('base64')}`,
            },
        },
    );
    assert.equal(escalation.status(), 401, 'broad PAT restrictions cannot grant an ordinary owner account authority');
    const adminInspection = await page.request.get(`${origin}/personal-access-tokens/${restrictedID}`, {
        headers: { Accept: 'application/json' },
    });
    assert.equal(adminInspection.status(), 404, 'administrators cannot inspect another owner token');
    await ownerPage.close();
    console.log(
        'PASS Chromium PAT navigation, expiry bounds, one-time secret, ownership, pause/resume, CEL validation/order, fresh OPAQUE and revocation',
    );
} finally {
    commands.close();
    await browser.close();
}
