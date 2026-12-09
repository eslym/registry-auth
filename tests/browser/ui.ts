import assert from 'node:assert/strict';
import { chromium } from '@playwright/test';
import { createInterface } from 'node:readline';

const executablePath = process.env.PLAYWRIGHT_EXECUTABLE_PATH;
const browser = await chromium.launch({
    headless: true,
    ...(executablePath ? { executablePath } : {}),
});
const page = await browser.newPage({ ignoreHTTPSErrors: true });
const origin = process.env.TEST_ORIGIN!;
const authResponses: string[] = [];
const opaqueSecrets: string[] = [];
const isOpaqueRequest = (url: string) =>
    /\/(enroll\/begin|enroll\/finish|login\/begin|login\/finish|login|profile\/password\/confirm\/begin|profile\/password\/confirm\/finish|profile\/password\/begin|profile\/password\/registration\/begin|profile\/password\/finish)$/.test(
        new URL(url).pathname,
    );
page.on('pageerror', (error) => console.error(`PAGE_ERROR: ${error.stack}`));
page.on('request', (request) => {
    if (!isOpaqueRequest(request.url())) return;
    try {
        const body = request.postDataJSON();
        for (const value of [body?.value, body?.registration_record]) {
            if (typeof value === 'string') opaqueSecrets.push(value);
        }
    } catch {
        // Some malformed requests intentionally have no JSON body.
    }
});
page.on('response', (response) => {
    if (
        /\/(enroll\/begin|enroll\/finish)$/.test(new URL(response.url()).pathname) ||
        new URL(response.url()).pathname.startsWith('/profile/password/')
    ) {
        authResponses.push(`${new URL(response.url()).pathname}:${response.status()}`);
        void response
            .json()
            .then((body: { value?: unknown }) => {
                if (typeof body.value === 'string') opaqueSecrets.push(body.value);
            })
            .catch(() => {});
    }
});

try {
    async function signIn() {
        await page.getByLabel('Email').fill('admin@example.test');
        await page.getByLabel('Password').fill('correct horse registry staple');
        await page.getByRole('button', { name: 'Sign in' }).click();
        await page.waitForURL('**/dashboard');
        await page.getByRole('heading', { name: 'Welcome back, Administrator' }).waitFor();
    }

    const inviteUrl = new URL(process.env.TEST_INVITATION!);
    const enrollmentURL = `${origin}/enroll#${inviteUrl.hash.slice(1)}`;
    await page.goto(`${origin}/enroll#%ZZ`);
    await page.getByLabel('Password', { exact: true }).fill('correct horse registry staple');
    await page.getByLabel('Confirm password').fill('correct horse registry staple');
    await page.getByRole('button', { name: 'Create account' }).click();
    await page.getByRole('alert').waitFor();
    assert.match(await page.getByRole('alert').innerText(), /invitation link is malformed/);
    await page.goto(`${origin}/login`);

    const response = await page.goto(enrollmentURL);
    assert.equal(response?.status(), 200, 'initial enrollment HTML');
    assert.ok(await page.locator('#app').count(), 'Inertia root element');

    await page.getByLabel('Password', { exact: true }).fill('correct horse registry staple');
    await page.getByLabel('Confirm password').fill('different password');
    await page.getByRole('button', { name: 'Create account' }).click();
    await page.getByRole('alert').waitFor();
    assert.match(await page.getByRole('alert').innerText(), /passwords do not match/);
    await page.getByLabel('Confirm password').fill('correct horse registry staple');
    await page.getByRole('button', { name: 'Create account' }).click();
    await Promise.race([page.getByRole('status').waitFor(), page.getByRole('alert').waitFor()]);
    const enrollmentErrorCount = await page.getByRole('alert').count();
    if (enrollmentErrorCount > 0) {
        assert.fail(`${await page.getByRole('alert').innerText()} (${authResponses.join(', ')})`);
    }
    assert.match(await page.getByRole('status').innerText(), /account is ready/);
    await page.waitForURL('**/login');

    await page.getByLabel('Email').fill('admin@example.test');
    await page.getByLabel('Password').fill('incorrect password');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await page.getByRole('alert').waitFor();
    assert.match(await page.getByRole('alert').innerText(), /Unable to sign in/);

    await signIn();
    assert.equal(await page.getByRole('link', { name: 'Home' }).count(), 1);
    assert.equal(await page.getByRole('link', { name: 'Groups', exact: true }).count(), 1);
    assert.equal(await page.getByRole('link', { name: 'Anonymous access', exact: true }).count(), 1);
    assert.equal(
        await page.evaluate(async () => (await fetch('/v2/')).status),
        401,
        'administrator audit access does not grant registry content access',
    );
    await page.getByRole('button', { name: 'Use dark theme' }).click();
    await page.getByRole('button', { name: 'Use light theme' }).waitFor();
    await page.getByRole('button', { name: 'Use light theme' }).click();
    assert.equal(await page.getByRole('status').innerText(), 'Signed in successfully.');
    await page.locator('header').getByText('Administrator').waitFor();
    assert.equal(await page.getByRole('link', { name: 'Security audit', exact: true }).count(), 1);
    assert.equal((await page.goto(`${origin}/repositories`))?.status(), 403, 'administrator needs catalog permission');
    assert.equal(
        (await page.goto(`${origin}/repositories/private/browser`))?.status(),
        404,
        'administrator cannot discover repository content without pull permission',
    );
    await page.goto(`${origin}/dashboard`);

    await page.getByRole('link', { name: 'Anonymous access', exact: true }).click();
    await page.getByRole('heading', { name: 'Anonymous access policy' }).waitFor();
    await page.getByRole('button', { name: 'Add rule' }).click();
    const anonymousRule = page.locator('article').first();
    await anonymousRule.locator('textarea').fill('resource_type == "repository" && glob("public/**", resource_name)');
    await anonymousRule.getByLabel('Pull repository content').check();
    await page.getByLabel('Resource name').fill('public/browser');
    const publicPreview = page.waitForResponse(
        (response) => new URL(response.url()).pathname === '/admin/anonymous-access/preview',
    );
    await page.getByRole('button', { name: 'Run preview' }).click();
    assert.equal((await publicPreview).status(), 200, 'anonymous public repository preview runs');
    await page.getByRole('status').filter({ hasText: 'First match: rule 1' }).waitFor();
    assert.match(await page.getByRole('status').innerText(), /pull$/);
    await page.getByLabel('Resource name').fill('private/browser');
    await page.getByRole('button', { name: 'Run preview' }).click();
    await page.getByRole('status').filter({ hasText: 'No match — denied' }).waitFor();
    assert.match(await page.getByRole('status').innerText(), /none \(deny\)/);
    await page.getByLabel('Allow anonymous catalog access').check();
    const anonymousPolicySaved = page.waitForResponse(
        (response) =>
            response.request().method() === 'PUT' && new URL(response.url()).pathname === '/admin/anonymous-access',
    );
    await page.getByRole('button', { name: 'Save policy' }).click();
    assert.ok((await anonymousPolicySaved).status() < 400, 'anonymous rules and separate catalog permission save');
    await page.reload();
    assert.equal(await page.locator('article').count(), 1, 'anonymous rule persists after reload');
    assert.equal(await page.getByLabel('Allow anonymous catalog access').isChecked(), true);

    const commands = createInterface({ input: process.stdin });
    async function waitForContinue(marker: string) {
        const resume = new Promise<void>((resolve) => commands.once('line', () => resolve()));
        console.log(marker);
        await resume;
    }

    const usersPage = await page.goto(`${origin}/admin/users`);
    if (usersPage?.status() !== 200) {
        throw new Error(`users page returned ${usersPage?.status()}: ${await page.locator('body').innerText()}`);
    }
    if ((await page.getByRole('heading', { name: 'Users', exact: true }).count()) === 0) {
        throw new Error(`users page did not render at ${page.url()}: ${await page.content()}`);
    }
    const adminRow = page.locator('tbody tr').first();
    await adminRow.getByLabel('Disable Administrator').check();
    const safeguardResponse = page.waitForResponse(
        (response) =>
            response.request().method() === 'PUT' && new URL(response.url()).pathname.startsWith('/admin/users/'),
    );
    await adminRow.getByRole('button', { name: 'Save changes' }).click();
    await safeguardResponse;
    const safeguardAlert = adminRow.getByRole('alert');
    await safeguardAlert.waitFor();
    assert.match(await safeguardAlert.innerText(), /last enabled administrator/i);
    assert.equal(await page.getByRole('button', { name: 'Delete user' }).first().isDisabled(), true);

    const createForm = page.locator('form').first();
    await createForm.getByLabel('Name').fill('Ordinary User');
    await createForm.getByLabel('Email').fill('admin@example.test');
    await createForm.getByRole('button', { name: 'Create user' }).click();
    await createForm.getByText(/already been taken|already has been taken/i).waitFor();

    await createForm.getByLabel('Name').fill('Ordinary User');
    await createForm.getByLabel('Email').fill('ordinary@example.test');
    await createForm.getByRole('button', { name: 'Create user' }).click();
    const invitationField = page.getByRole('textbox', { name: 'One-time invitation URL' });
    await invitationField.waitFor();
    const ordinaryInvitation = await invitationField.inputValue();
    try {
        await page.waitForFunction(
            () =>
                Array.from(document.querySelectorAll<HTMLInputElement>('tbody tr input[name="email"]')).some(
                    (input) => input.value === 'ordinary@example.test',
                ),
            { timeout: 5000 },
        );
    } catch {
        const emails = await page
            .locator('tbody tr input[name="email"]')
            .evaluateAll((inputs) => inputs.map((input) => (input as HTMLInputElement).value));
        throw new Error(`provisioned user row missing, inputs=${JSON.stringify(emails)}: ${await page.content()}`);
    }
    const ordinaryRowIndex = await page
        .locator('tbody tr input[name="email"]')
        .evaluateAll((inputs) =>
            inputs.findIndex((input) => (input as HTMLInputElement).value === 'ordinary@example.test'),
        );
    assert.notEqual(ordinaryRowIndex, -1, 'newly provisioned user appears in the administration list');
    const ordinaryRulesHref = await page
        .locator('tbody tr')
        .nth(ordinaryRowIndex)
        .getByRole('link', { name: 'Authorization rules' })
        .getAttribute('href');
    assert.ok(ordinaryRulesHref, "ordinary user's rule editor route");
    const adminRulesLink = page.locator('tbody tr').first().getByRole('link', { name: 'Authorization rules' });
    const adminRulesHref = await adminRulesLink.getAttribute('href');
    assert.ok(adminRulesHref, 'administrator rule editor link');
    await adminRulesLink.click();
    await page.getByRole('heading', { name: 'Authorization rules' }).waitFor();
    await page.getByRole('button', { name: 'Add rule' }).click();
    await page.getByRole('button', { name: 'Add rule' }).click();
    const ruleCards = page.locator('article');
    const globRule = 'glob("private/**/{repo,{image,source}}", resource_name)';
    await ruleCards.nth(0).locator('textarea').nth(0).fill(globRule);
    await ruleCards.nth(1).locator('textarea').nth(0).fill('resource_type == "repository"');
    const accountActions = ruleCards.nth(1).locator('textarea').nth(1);
    await accountActions.pressSequentially('pull', { delay: 40 });
    await accountActions.press('Enter');
    await accountActions.pressSequentially('push', { delay: 40 });
    assert.equal(await accountActions.inputValue(), 'pull\npush', 'account actions accept multiline typing');
    await accountActions.press('Home');
    await accountActions.press('Enter');
    await accountActions.press('ArrowUp');
    await accountActions.pressSequentially('  delete', { delay: 40 });
    assert.equal(
        await accountActions.inputValue(),
        'pull\n  delete\npush',
        'account middle-line editing preserves text and caret position',
    );
    const previewResponse = page.waitForResponse((response) =>
        new URL(response.url()).pathname.endsWith('/rules/preview'),
    );
    await page.getByRole('button', { name: 'Run preview' }).click();
    const previewResult = await previewResponse;
    if (!previewResult.ok())
        throw new Error(`authorization preview returned ${previewResult.status()}: ${await previewResult.text()}`);
    await page.getByRole('status').filter({ hasText: 'First match: rule 2' }).waitFor();
    await page.getByLabel('Resource name').fill('private/repo');
    await page.getByRole('button', { name: 'Run preview' }).click();
    await page.getByRole('status').filter({ hasText: 'First match: rule 1' }).waitFor();
    assert.match(await page.getByRole('status').innerText(), /none \(deny\)/);
    await ruleCards.nth(0).locator('textarea').nth(0).fill('glob("private/{broken", resource_name)');
    const invalidGlobPreview = page.waitForResponse((response) =>
        new URL(response.url()).pathname.endsWith('/rules/preview'),
    );
    await page.getByRole('button', { name: 'Run preview' }).click();
    assert.equal((await invalidGlobPreview).status(), 422, 'malformed literal glob is rejected by preview');
    await page.getByRole('alert').filter({ hasText: 'Check the rule expressions' }).waitFor();

    await ruleCards.nth(0).locator('textarea').nth(0).fill('glob(resource_name, "private/repo")');
    await page.getByLabel('Resource name').fill('private/{broken');
    const invalidDynamicGlob = page.waitForResponse((response) =>
        new URL(response.url()).pathname.endsWith('/rules/preview'),
    );
    await page.getByRole('button', { name: 'Run preview' }).click();
    assert.equal((await invalidDynamicGlob).status(), 422, 'malformed dynamic glob fails closed during preview');

    await ruleCards.nth(0).locator('textarea').nth(0).fill(globRule);
    await page.getByLabel('Resource name').fill('private/repo');
    const rulesSaved = page.waitForResponse(
        (response) => response.request().method() === 'PUT' && new URL(response.url()).pathname.endsWith('/rules'),
    );
    await page.getByRole('button', { name: 'Save rules' }).click();
    assert.ok((await rulesSaved).status() < 400, 'ordered authorization rules save');
    await page.reload();
    assert.equal(await page.locator('article').count(), 2, 'ordered rules persist after reload');
    assert.equal(await page.locator('article textarea').nth(0).inputValue(), globRule);
    assert.equal(await page.getByLabel('Actions', { exact: true }).nth(1).inputValue(), 'pull\ndelete\npush');
    await page.goto(`${origin}/admin/users`);
    const ordinaryPage = await browser.newPage({ ignoreHTTPSErrors: true });
    await ordinaryPage.goto(ordinaryInvitation);
    await ordinaryPage.getByLabel('Password', { exact: true }).fill('ordinary user password');
    await ordinaryPage.getByLabel('Confirm password').fill('ordinary user password');
    await ordinaryPage.getByRole('button', { name: 'Create account' }).click();
    await ordinaryPage
        .getByRole('status')
        .filter({ hasText: /account is ready/ })
        .waitFor();
    await ordinaryPage.waitForURL('**/login');
    await ordinaryPage.getByLabel('Email').fill('ordinary@example.test');
    await ordinaryPage.getByLabel('Password').fill('ordinary user password');
    await ordinaryPage.getByRole('button', { name: 'Sign in' }).click();
    await ordinaryPage.waitForURL('**/dashboard');
    ordinaryPage.on('request', (request) => {
        if (!isOpaqueRequest(request.url())) return;
        try {
            const body = request.postDataJSON();
            for (const value of [body?.value, body?.registration_record]) {
                if (typeof value === 'string') opaqueSecrets.push(value);
            }
        } catch {
            // Non-JSON requests carry no OPAQUE protocol values.
        }
    });
    ordinaryPage.on('response', (response) => {
        if (
            !/\/(profile\/password\/begin|profile\/password\/registration\/begin)$/.test(
                new URL(response.url()).pathname,
            )
        )
            return;
        void response
            .json()
            .then((body: { value?: unknown }) => {
                if (typeof body.value === 'string') opaqueSecrets.push(body.value);
            })
            .catch(() => {});
    });
    await ordinaryPage.goto(`${origin}/profile/password`);
    await ordinaryPage.getByRole('heading', { name: 'Change password' }).waitFor();
    await ordinaryPage.getByLabel('Current password').fill('incorrect ordinary password');
    await ordinaryPage.locator('#new-password').fill('ordinary user password changed');
    await ordinaryPage.locator('#confirmation').fill('ordinary user password changed');
    await ordinaryPage.getByRole('button', { name: 'Change password' }).click();
    await ordinaryPage.getByRole('alert').filter({ hasText: 'Unable to change your password.' }).waitFor();
    await ordinaryPage.getByLabel('Current password').fill('ordinary user password');
    await ordinaryPage.locator('#new-password').fill('ordinary user password changed');
    await ordinaryPage.locator('#confirmation').fill('ordinary user password changed');
    await ordinaryPage.getByRole('button', { name: 'Change password' }).click();
    await ordinaryPage.getByRole('status').filter({ hasText: 'Password changed.' }).waitFor();
    await ordinaryPage.goto(`${origin}/dashboard`);
    await ordinaryPage.getByRole('heading', { name: 'Welcome back, Ordinary User' }).waitFor();
    assert.equal(await ordinaryPage.getByRole('link', { name: 'Groups', exact: true }).count(), 0);
    assert.equal(await ordinaryPage.getByRole('link', { name: 'Security audit', exact: true }).count(), 0);
    assert.equal(await ordinaryPage.getByRole('link', { name: 'Anonymous access', exact: true }).count(), 0);
    const deniedAdminPage = await ordinaryPage.goto(`${origin}/admin/users`);
    assert.equal(deniedAdminPage?.status(), 403, 'ordinary users cannot view account administration');
    const deniedRuleEditor = await ordinaryPage.goto(ordinaryRulesHref);
    assert.equal(deniedRuleEditor?.status(), 403, 'ordinary users cannot open another account rule editor');
    const deniedRulePreview = await ordinaryPage.evaluate(async (path) => {
        const response = await fetch(`${path}/preview`, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                Accept: 'application/json',
                'X-Requested-With': 'XMLHttpRequest',
            },
            body: JSON.stringify({
                rules: [],
                resource_type: 'repository',
                resource_name: 'library/example',
                credential_kind: 'pat',
            }),
        });
        return response.status;
    }, ordinaryRulesHref);
    assert.equal(deniedRulePreview, 403, 'ordinary users cannot preview account authorization rules');
    const deniedAuditPage = await ordinaryPage.goto(`${origin}/admin/audit`);
    assert.equal(deniedAuditPage?.status(), 403, 'ordinary users cannot inspect security audit history directly');
    const deniedAnonymousPolicy = await ordinaryPage.goto(`${origin}/admin/anonymous-access`);
    assert.equal(deniedAnonymousPolicy?.status(), 403, 'ordinary users cannot open anonymous policy administration');

    const ordinaryUserId = Number(ordinaryRulesHref.match(/\/admin\/users\/(\d+)\/rules$/)?.[1]);
    assert.ok(
        Number.isInteger(ordinaryUserId) && ordinaryUserId > 0,
        'ordinary account id is present in its rule-editor URL',
    );
    const groupsPage = await page.goto(`${origin}/admin/groups`);
    assert.equal(groupsPage?.status(), 200, 'administrator can open group administration');
    const groupPageData = async () => {
        const raw = await page.locator('script[data-page]').textContent();
        assert.ok(raw, 'Inertia group page data is available');
        return JSON.parse(raw) as {
            component: string;
            props: {
                groups: Array<{ id: number; name: string; rules: Array<{ expression: string; actions: string[] }> }>;
                users: Array<{ id: number; group_ids: number[] }>;
            };
        };
    };
    const groupRequest = async (method: string, path: string, body?: unknown) =>
        page.evaluate(
            async ({ method, path, body }) => {
                const response = await fetch(path, {
                    method,
                    headers: {
                        Accept: 'text/html, application/xhtml+xml',
                        'Content-Type': 'application/json',
                        'X-Requested-With': 'XMLHttpRequest',
                        'X-Inertia': 'true',
                        'X-Inertia-Version':
                            JSON.parse(document.querySelector('script[data-page]')?.textContent ?? '{}').version ?? '',
                    },
                    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
                });
                return {
                    method,
                    path,
                    status: response.status,
                    text: await response.text(),
                    url: response.url,
                    redirected: response.redirected,
                    allow: response.headers.get('Allow'),
                };
            },
            { method, path, body },
        );
    const createGroup = async (name: string) => {
        const response = await groupRequest('POST', '/admin/groups', { name });
        assert.ok(response.status < 400, `create group ${name}: ${response.status} ${response.text}`);
        await page.goto(`${origin}/admin/groups`);
        const data = await groupPageData();
        const group = data.props.groups.find((item) => item.name === name);
        assert.ok(group, `created group ${name} appears in persisted group list`);
        return group.id;
    };
    const firstGroupId = await createGroup('browser-first');
    const secondGroupId = await createGroup('browser-second');
    const groupRules = new Map<number, Array<{ expression: string; actions: string[] }>>();
    let savedUserRules: Array<{ expression: string; actions: string[] }> = [];
    const saveGroupRules = async (groupId: number, rules: Array<{ expression: string; actions: string[] }>) => {
        const response = await groupRequest('PUT', `/admin/groups/${groupId}/rules`, { rules });
        assert.ok(
            response.status < 400,
            `save group rules: request=${response.method} ${response.path}, response=${response.status} ${response.text}, final=${response.url}, redirected=${response.redirected}, allow=${response.allow}`,
        );
        groupRules.set(groupId, rules);
    };
    const setMemberships = async (groupIds: number[]) => {
        const response = await groupRequest('PUT', `/admin/users/${ordinaryUserId}/groups`, { group_ids: groupIds });
        assert.ok(response.status < 400, `replace ordered memberships: ${response.status} ${response.text}`);
    };
    const setUserRules = async (rules: Array<{ expression: string; actions: string[] }>) => {
        const response = await groupRequest('PUT', `/admin/users/${ordinaryUserId}/rules`, { rules });
        assert.ok(response.status < 400, `save user rules: ${response.status} ${response.text}`);
        savedUserRules = rules;
    };
    const previewGroup = async (groupId: number) => {
        const rules = groupRules.get(groupId);
        assert.ok(rules, `group ${groupId} has a known saved draft`);
        const response = await groupRequest('POST', `/admin/groups/${groupId}/rules/preview`, {
            user_id: ordinaryUserId,
            rules,
            resource_type: 'repository',
            resource_name: 'team/app',
            credential_kind: 'pat',
        });
        assert.equal(response.status, 200, `effective preview: ${response.text}`);
        return JSON.parse(response.text) as { matched: boolean; actions: string[]; index: number };
    };
    const previewAccount = async () => {
        const response = await groupRequest('POST', `/admin/users/${ordinaryUserId}/rules/preview`, {
            rules: savedUserRules,
            resource_type: 'repository',
            resource_name: 'team/app',
            credential_kind: 'pat',
        });
        assert.equal(response.status, 200, `account preview: ${response.text}`);
        return JSON.parse(response.text) as { matched: boolean; actions: string[]; index: number };
    };
    await saveGroupRules(firstGroupId, [{ expression: 'true', actions: [] }]);
    await saveGroupRules(secondGroupId, [{ expression: 'true', actions: ['push'] }]);
    await setMemberships([firstGroupId, secondGroupId]);
    await setUserRules([{ expression: 'principal_groups[0] == "browser-first"', actions: ['pull'] }]);
    let effective = await previewGroup(firstGroupId);
    assert.deepEqual(
        effective.actions,
        ['pull'],
        'saved user rule sees the ordered group names and precedes every group rule',
    );
    await setUserRules([{ expression: 'true', actions: [] }]);
    effective = await previewGroup(firstGroupId);
    assert.equal(effective.matched, true);
    assert.deepEqual(effective.actions, [], 'empty user grant explicitly denies group grants');
    await setUserRules([{ expression: 'resource_name == "elsewhere"', actions: ['delete'] }]);
    effective = await previewGroup(firstGroupId);
    assert.equal(effective.matched, true);
    assert.deepEqual(effective.actions, [], 'first group empty grant denies later group grant');
    await setMemberships([secondGroupId, firstGroupId]);
    effective = await previewGroup(secondGroupId);
    assert.deepEqual(effective.actions, ['push'], 'membership reorder changes the first effective group immediately');
    await saveGroupRules(secondGroupId, [{ expression: 'true', actions: ['pull'] }]);
    effective = await previewGroup(secondGroupId);
    assert.deepEqual(effective.actions, ['pull'], 'saved group rule changes apply to the next preview');
    await setMemberships([firstGroupId]);
    effective = await previewGroup(firstGroupId);
    assert.deepEqual(effective.actions, [], 'removing the granting group immediately changes effective access');
    await setMemberships([]);
    effective = await previewAccount();
    assert.equal(effective.matched, false, 'account preview after removing every membership contains no group grant');
    effective = await previewGroup(firstGroupId);
    assert.equal(effective.matched, false, 'group preview only evaluates groups in the account’s saved memberships');
    await setMemberships([secondGroupId, firstGroupId]);

    await page.goto(`${origin}/admin/groups`);
    const ordinaryMembershipCard = page
        .locator('article')
        .filter({ has: page.getByRole('heading', { name: 'Ordinary User', exact: true }) });
    await ordinaryMembershipCard
        .getByRole('button', { name: 'Move browser-first membership up for Ordinary User' })
        .click();
    const reorderedMemberships = page.waitForResponse(
        (response) =>
            response.request().method() === 'PUT' &&
            new URL(response.url()).pathname === `/admin/users/${ordinaryUserId}/groups`,
    );
    await ordinaryMembershipCard.getByRole('button', { name: 'Save order' }).click();
    assert.ok((await reorderedMemberships).status() < 400, 'membership order is saved from the browser UI');
    const runPagePreview = async (groupName: string) => {
        const groupCard = page
            .locator('article')
            .filter({ has: page.locator('button[aria-expanded]').filter({ hasText: groupName }) });
        const disclosure = groupCard.locator('button[aria-expanded]');
        if ((await disclosure.getAttribute('aria-expanded')) !== 'true') await disclosure.click();
        await groupCard.getByLabel('Account').selectOption(String(ordinaryUserId));
        const response = page.waitForResponse((item) => new URL(item.url()).pathname.endsWith('/rules/preview'));
        await groupCard.getByRole('button', { name: 'Run preview' }).click();
        assert.equal((await response).status(), 200, `${groupName} account preview is available`);
        return groupCard.getByRole('status').innerText();
    };
    assert.match(
        await runPagePreview('browser-first'),
        /none \(deny\)/,
        'browser preview observes the reordered first group deny',
    );
    const removeFirstMembership = ordinaryMembershipCard.getByRole('button', {
        name: 'Remove browser-first from Ordinary User',
    });
    await removeFirstMembership.click();
    const removedMembership = page.waitForResponse(
        (response) =>
            response.request().method() === 'PUT' &&
            new URL(response.url()).pathname === `/admin/users/${ordinaryUserId}/groups`,
    );
    await ordinaryMembershipCard.getByRole('button', { name: 'Save order' }).click();
    assert.ok((await removedMembership).status() < 400, 'membership removal is saved from the browser UI');
    assert.match(
        await runPagePreview('browser-second'),
        /Actions: pull/,
        'preview reflects the remaining membership immediately',
    );
    await ordinaryMembershipCard.getByLabel('Add group').selectOption(String(firstGroupId));
    await ordinaryMembershipCard.getByRole('button', { name: 'Add membership' }).click();
    const restoreMembership = page.waitForResponse(
        (response) =>
            response.request().method() === 'PUT' &&
            new URL(response.url()).pathname === `/admin/users/${ordinaryUserId}/groups`,
    );
    await ordinaryMembershipCard.getByRole('button', { name: 'Save order' }).click();
    assert.ok(
        (await restoreMembership).status() < 400,
        'ordered memberships are restored for restart persistence coverage',
    );

    await setUserRules([]);
    await setMemberships([firstGroupId, secondGroupId]);
    await page.goto(`${origin}/admin/groups`);
    const firstGroupCard = page
        .locator('article')
        .filter({ has: page.locator('button[aria-expanded]').filter({ hasText: 'browser-first' }) });
    await firstGroupCard.locator('button[aria-expanded]').click();
    const groupRuleEditor = firstGroupCard.getByRole('region', { name: 'Authorization rules for browser-first' });
    await groupRuleEditor.getByRole('button', { name: 'Add rule' }).click();
    assert.equal(await groupRuleEditor.getByRole('heading', { name: 'Priority 2' }).count(), 1);
    await groupRuleEditor.locator('textarea').nth(2).fill('true');
    const groupActions = groupRuleEditor.locator('textarea').nth(3);
    await groupActions.pressSequentially('pull', { delay: 40 });
    await groupActions.press('Enter');
    await groupActions.pressSequentially('push', { delay: 40 });
    assert.equal(await groupActions.inputValue(), 'pull\npush', 'group actions accept multiline typing');
    await groupActions.press('Home');
    await groupActions.press('Enter');
    await groupActions.press('ArrowUp');
    await groupActions.pressSequentially('  delete', { delay: 40 });
    assert.equal(
        await groupActions.inputValue(),
        'pull\n  delete\npush',
        'group middle-line editing preserves text and caret position',
    );
    await firstGroupCard.getByLabel('Account').selectOption(String(ordinaryUserId));
    await firstGroupCard.getByLabel('Resource name').fill('team/app');
    await firstGroupCard.getByRole('button', { name: 'Run preview' }).click();
    await firstGroupCard.getByRole('status').filter({ hasText: 'First match: rule 1' }).waitFor();
    assert.match(await firstGroupCard.getByRole('status').innerText(), /none \(deny\)/);
    await firstGroupCard.getByLabel('Resource name').fill('team/edited');
    assert.equal(await firstGroupCard.getByRole('status').count(), 0, 'changing preview input clears the old result');
    await firstGroupCard.getByLabel('Resource name').fill('team/app');

    let releaseStalePreview!: () => void;
    let stalePreviewIntercepted!: () => void;
    const stalePreviewGate = new Promise<void>((resolve) => (releaseStalePreview = resolve));
    const stalePreviewRequest = new Promise<void>((resolve) => (stalePreviewIntercepted = resolve));
    await page.route('**/rules/preview', async (route) => {
        stalePreviewIntercepted();
        await stalePreviewGate;
        await route.fulfill({
            status: 200,
            contentType: 'application/json',
            body: JSON.stringify({ matched: true, actions: ['push'], index: 0 }),
        });
    });
    await firstGroupCard.getByRole('button', { name: 'Run preview' }).click();
    await stalePreviewRequest;
    await firstGroupCard.getByLabel('Resource name').fill('team/changed-during-preview');
    releaseStalePreview();
    await page.waitForResponse((response) => new URL(response.url()).pathname.endsWith('/rules/preview'));
    assert.equal(
        await firstGroupCard.getByRole('status').count(),
        0,
        'stale preview response cannot restore old results',
    );
    await page.unroute('**/rules/preview');
    await firstGroupCard.getByLabel('Resource name').fill('team/app');

    await groupRuleEditor.locator('textarea').nth(0).fill('resource_type ==');
    await groupRuleEditor.getByRole('button', { name: 'Save rules' }).click();
    await groupRuleEditor.getByRole('alert').waitFor();
    assert.notEqual(
        (await groupRuleEditor.getByRole('alert').innerText()).trim(),
        '',
        'CEL validation failure is visible',
    );
    await groupRuleEditor.locator('textarea').nth(0).fill('resource_name == "elsewhere"');
    await firstGroupCard.getByRole('button', { name: 'Run preview' }).click();
    await firstGroupCard.getByRole('status').filter({ hasText: 'First match: rule 2' }).waitFor();
    assert.match(await firstGroupCard.getByRole('status').innerText(), /Actions: pull, delete, push/);

    await groupRuleEditor.getByRole('button', { name: 'Move rule 2 up' }).click();
    await firstGroupCard.getByRole('button', { name: 'Run preview' }).click();
    await firstGroupCard.getByRole('status').filter({ hasText: 'First match: rule 1' }).waitFor();
    assert.match(await firstGroupCard.getByRole('status').innerText(), /Actions: pull, delete, push/);
    await groupRuleEditor.getByRole('button', { name: 'Remove rule 2' }).click();
    const groupRulesSavedFromUI = page.waitForResponse(
        (response) =>
            response.request().method() === 'PUT' &&
            new URL(response.url()).pathname === `/admin/groups/${firstGroupId}/rules`,
    );
    await groupRuleEditor.getByRole('button', { name: 'Save rules' }).click();
    assert.ok(
        (await groupRulesSavedFromUI).status() < 400,
        'group rule edits, order and removal save from browser controls',
    );
    assert.equal(await groupRuleEditor.locator('article').count(), 0);
    await page.reload();
    const persistedGroupCard = page
        .locator('article')
        .filter({ has: page.locator('button[aria-expanded]').filter({ hasText: 'browser-first' }) });
    await persistedGroupCard.locator('button[aria-expanded]').click();
    assert.equal(
        await persistedGroupCard
            .getByRole('region', { name: 'Authorization rules for browser-first' })
            .locator('textarea')
            .count(),
        2,
        'saved group rule expression and actions persist after reload',
    );
    assert.equal(
        await persistedGroupCard
            .getByRole('region', { name: 'Authorization rules for browser-first' })
            .locator('textarea')
            .nth(0)
            .inputValue(),
        'true',
    );
    assert.equal(
        await persistedGroupCard
            .getByRole('region', { name: 'Authorization rules for browser-first' })
            .locator('textarea')
            .nth(1)
            .inputValue(),
        'pull\ndelete\npush',
        'typed group actions persist with the reordered rule',
    );
    await setUserRules([{ expression: 'resource_name == "elsewhere"', actions: ['delete'] }]);
    await setMemberships([secondGroupId, firstGroupId]);

    await page.getByLabel('Group name').first().fill('browser-temporary');
    const createdGroup = page.waitForResponse(
        (response) => response.request().method() === 'POST' && new URL(response.url()).pathname === '/admin/groups',
    );
    await page.getByRole('button', { name: 'Create group' }).click();
    assert.ok((await createdGroup).status() < 400, 'group creation works from the browser form');
    const temporaryGroupCard = page
        .locator('article')
        .filter({ has: page.locator('button[aria-expanded]').filter({ hasText: 'browser-temporary' }) });
    await temporaryGroupCard.waitFor();
    await temporaryGroupCard.locator('button[aria-expanded]').click();
    await temporaryGroupCard.getByLabel('Group name').fill('browser-renamed');
    const renamedGroup = page.waitForResponse(
        (response) =>
            response.request().method() === 'PUT' && /\/admin\/groups\/\d+$/.test(new URL(response.url()).pathname),
    );
    await temporaryGroupCard.getByRole('button', { name: 'Save name' }).click();
    assert.ok((await renamedGroup).status() < 400, 'group rename works from the browser form');
    await page.getByRole('button', { name: /browser-renamed/ }).waitFor();
    const renamedGroupCard = page
        .locator('article')
        .filter({ has: page.locator('button[aria-expanded]').filter({ hasText: 'browser-renamed' }) });
    page.once('dialog', (dialog) => dialog.accept());
    const deletedGroup = page.waitForResponse(
        (response) =>
            response.request().method() === 'DELETE' && /\/admin\/groups\/\d+$/.test(new URL(response.url()).pathname),
    );
    await renamedGroupCard.getByRole('button', { name: 'Delete group' }).click();
    assert.ok((await deletedGroup).status() < 400, 'group deletion works from the browser form');

    const forbiddenGroupsPage = await ordinaryPage.goto(`${origin}/admin/groups`);
    assert.equal(forbiddenGroupsPage?.status(), 403, 'ordinary users cannot open group administration');
    for (const [label, method, path, body] of [
        ['group edit', 'PUT', `/admin/groups/${firstGroupId}`, { name: 'changed' }],
        ['group rule edit', 'PUT', `/admin/groups/${firstGroupId}/rules`, { rules: [] }],
        [
            'group preview',
            'POST',
            `/admin/groups/${firstGroupId}/rules/preview`,
            {
                user_id: ordinaryUserId,
                rules: [],
                resource_type: 'repository',
                resource_name: 'team/app',
                credential_kind: 'pat',
            },
        ],
        ['membership edit', 'PUT', `/admin/users/${ordinaryUserId}/groups`, { group_ids: [firstGroupId] }],
    ] as const) {
        const status = await ordinaryPage.evaluate(
            async ({ method, path, body }) => {
                const response = await fetch(path, {
                    method,
                    headers: {
                        Accept: 'application/json',
                        'Content-Type': 'application/json',
                        'X-Requested-With': 'XMLHttpRequest',
                    },
                    body: JSON.stringify(body),
                });
                return response.status;
            },
            { method, path, body },
        );
        assert.equal(status, 403, `ordinary users cannot use direct ${label} requests`);
    }

    await page.goto(`${origin}/dashboard`);
    await waitForContinue('SESSION_READY');
    await page.reload();
    if ((await page.getByRole('heading', { name: 'Welcome back, Administrator' }).count()) === 0) {
        throw new Error(
            `administrator session did not survive reload at ${page.url()}: ${await page.locator('body').innerText()}`,
        );
    }
    await page.goto(adminRulesHref);
    assert.equal(await page.locator('article').count(), 2, 'ordered rules persist across an application restart');
    await page.goto(`${origin}/admin/groups`);
    const persistedGroups = await groupPageData();
    assert.equal(persistedGroups.component, 'Groups/Index');
    assert.deepEqual(
        persistedGroups.props.users.find((user) => user.id === ordinaryUserId)?.group_ids,
        [secondGroupId, firstGroupId],
        'ordered memberships persist across an application restart',
    );
    effective = await previewGroup(secondGroupId);
    assert.deepEqual(effective.actions, ['pull'], 'group rules and effective preview survive an application restart');
    const auditPage = await page.goto(`${origin}/admin/audit`);
    assert.equal(auditPage?.status(), 200, 'administrator can inspect security audit history after a restart');
    await page.getByRole('heading', { name: 'Security audit', exact: true }).waitFor();
    await page.getByRole('cell', { name: 'groups.updated', exact: true }).first().waitFor();
    await page.getByRole('cell', { name: 'rejected', exact: true }).first().waitFor();
    const rejectedUpdateRow = page
        .locator('tbody tr')
        .filter({ has: page.getByRole('cell', { name: 'groups.updated', exact: true }) })
        .filter({ has: page.getByRole('cell', { name: 'rejected', exact: true }) })
        .first();
    assert.equal(
        await rejectedUpdateRow.locator('td').count(),
        5,
        'audit events show time, actor, target, event, and outcome',
    );
    assert.ok(await rejectedUpdateRow.locator('time').getAttribute('datetime'), 'audit event time is available');
    const auditText = await page.locator('tbody').innerText();
    for (const secret of [
        'correct horse registry staple',
        'ordinary user password',
        'ordinary user password changed',
        inviteUrl.hash.slice(1),
        ...opaqueSecrets,
    ]) {
        assert.ok(
            !auditText.includes(secret),
            'audit history does not expose passwords, enrollment invitations, or OPAQUE protocol secrets',
        );
    }
    for (const event of [
        'user.created',
        'authorization_rules.updated',
        'groups.created',
        'group_authorization_rules.updated',
        'group_memberships.updated',
        'password.changed',
    ]) {
        assert.ok(auditText.includes(event), `audit history includes ${event} after the process restart`);
    }
    await page.goto(`${origin}/dashboard`);

    await page.goto(`${origin}/admin/users`);
    const ordinaryAdminRow = page.locator('tbody tr').nth(ordinaryRowIndex);
    await ordinaryAdminRow.getByRole('button', { name: 'Issue recovery invitation' }).click();
    const recoveryInvitationField = page.getByRole('textbox', { name: 'One-time recovery invitation URL' });
    await recoveryInvitationField.waitFor();
    const recoveryInvitation = await recoveryInvitationField.inputValue();
    const revokedSession = await ordinaryPage.goto(`${origin}/dashboard`);
    assert.equal(
        revokedSession?.url().endsWith('/login'),
        true,
        'administrator recovery revokes the owner web session',
    );
    const recoveryPage = await ordinaryPage.goto(recoveryInvitation);
    assert.equal(recoveryPage?.status(), 200, 'the one-time recovery invitation opens enrollment');
    await ordinaryPage.getByLabel('Password', { exact: true }).fill('recovered ordinary password');
    await ordinaryPage.getByLabel('Confirm password').fill('recovered ordinary password');
    await ordinaryPage.getByRole('button', { name: 'Create account' }).click();
    await ordinaryPage
        .getByRole('status')
        .filter({ hasText: /account is ready/ })
        .waitFor();
    await ordinaryPage.waitForURL('**/login');
    await ordinaryPage.getByLabel('Email').fill('ordinary@example.test');
    await ordinaryPage.getByLabel('Password').fill('ordinary user password changed');
    await ordinaryPage.getByRole('button', { name: 'Sign in' }).click();
    await ordinaryPage.getByRole('alert').filter({ hasText: 'Unable to sign in' }).waitFor();
    await ordinaryPage.getByLabel('Password').fill('recovered ordinary password');
    await ordinaryPage.getByRole('button', { name: 'Sign in' }).click();
    await ordinaryPage.waitForURL('**/dashboard');
    await ordinaryPage.getByRole('heading', { name: 'Welcome back, Ordinary User' }).waitFor();

    await waitForContinue('DELETE_USER_READY');
    page.once('dialog', (dialog) => dialog.accept());
    const deleteResponse = page.waitForResponse(
        (response) =>
            response.request().method() === 'DELETE' && new URL(response.url()).pathname.startsWith('/admin/users/'),
    );
    await page.locator('tbody tr').nth(ordinaryRowIndex).getByRole('button', { name: 'Delete user' }).click();
    const deleted = await deleteResponse;
    if (deleted.status() >= 400) {
        throw new Error(`delete user returned ${deleted.status()}: ${await page.content()}`);
    }
    await page.getByRole('status').filter({ hasText: 'User deleted.' }).waitFor();
    await ordinaryPage.reload();
    await ordinaryPage.waitForURL('**/login');
    await ordinaryPage.close();

    const mismatch = await page.evaluate(async () => {
        const result = await fetch('/dashboard', {
            headers: { 'X-Inertia': 'true', 'X-Inertia-Version': 'stale', Accept: 'text/html, application/xhtml+xml' },
        });
        return result.status;
    });
    assert.equal(mismatch, 409, 'stale Inertia version requests trigger a full-page reload');

    await page.getByRole('button', { name: 'Sign out' }).click();
    await page.waitForURL('**/login');
    await page.goBack();
    await page.waitForURL('**/login');
    assert.equal(await page.getByRole('heading', { name: 'Welcome back, Administrator' }).count(), 0);
    await signIn();
    await waitForContinue('DISABLED_READY');
    await page.reload();
    await page.waitForURL('**/login');
    commands.close();
    console.log(
        'PASS Chromium enrollment/login/errors, shared props, notifications, version mismatch, restart, disabled accounts, logout and history',
    );
} finally {
    await browser.close();
}
