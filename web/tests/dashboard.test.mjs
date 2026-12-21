import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { extname, join } from 'node:path';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { chromium } from 'playwright-core';

const dist = fileURLToPath(new URL('../dist/', import.meta.url));
const types = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.json': 'application/json' };
const stamp = '2026-12-13T10:00:00Z';
const session = { username: 'operator', csrf: 'test-csrf', expiresAt: new Date(Date.now() + 3600000).toISOString(), onboarding: false };
const settings = { dashboardName: 'OppsAi test host', onboarding: false, hostname: 'test-host', version: 'test' };
const disconnected = { available: true, connected: false, personalAccountAvailable: false };
const overview = {
	hostname: 'test-host', distribution: 'Linux', uptimeSeconds: 120,
	cpuPercent: null, ramPercent: 30, diskPercent: 20, networkReceived: 100, networkSent: 200,
	runningServices: 1, projects: 0, activeIncidents: 0
};

let browser, server, origin;

before(async () => {
	await readFile(join(dist, 'index.html'));
	browser = await chromium.launch(process.env.CHROME_BIN ? { executablePath: process.env.CHROME_BIN } : { channel: 'chrome' });
	server = createServer(async (request, response) => {
		const pathname = new URL(request.url, 'http://localhost').pathname;
		const file = join(dist, pathname === '/' ? 'index.html' : pathname);
		try {
			const body = await readFile(file);
			response.writeHead(200, { 'Content-Type': types[extname(file)] ?? 'application/octet-stream' }).end(body);
		} catch {
			response.writeHead(404).end();
		}
	});
	await new Promise((resolve, reject) => server.listen(0, '127.0.0.1', resolve).once('error', reject));
	origin = `http://127.0.0.1:${server.address().port}`;
});

after(async () => {
	await browser?.close();
	if (server?.listening) await new Promise((resolve) => server.close(resolve));
});

async function dashboard(t, handlers = {}, options = {}) {
	const context = await browser.newContext(options);
	t.after(() => context.close());
	const page = await context.newPage();
	page.setDefaultTimeout(5000);
	const errors = [];
	const requests = [];
	page.on('pageerror', (error) => errors.push(error.message));
	t.after(() => assert.deepEqual(errors, []));
	const routes = {
		'GET /api/session': () => ({ json: session }),
		'GET /api/settings': () => ({ json: settings }),
		'GET /api/overview': () => ({ json: overview }),
		'GET /api/services': () => json([]),
		'GET /api/incidents': () => json([]),
		'GET /api/projects/inventory': () => json([]),
		'GET /api/audit': () => json([]),
		'GET /api/ai/status': () => ({ json: disconnected }),
		...handlers
	};
	await page.route('**/api/**', async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		const key = `${request.method()} ${url.pathname}`;
		const input = { url, csrf: request.headers()['x-csrf-token'], body: request.postData() };
		requests.push({ key, ...input });
		const result = await routes[key]?.(input);
		await route.fulfill(result ?? { status: 404, json: { error: `No test fixture for ${key}` } });
	});
	return { page, requests };
}

const button = (page, name) => page.getByRole('button', { name, exact: true });
const heading = (page, name) => page.getByRole('heading', { name, exact: true });
const visible = (locator) => locator.waitFor({ state: 'visible' });
const problem = (message, status = 503) => ({ status, json: { error: message } });
const json = (body) => ({ json: body });
const empty = { status: 204 };

test('recovers session lookup, signs in, completes onboarding, rotates CSRF, and signs out', async (t) => {
	let current, lookups = 0;
	const { page, requests } = await dashboard(t, {
		'GET /api/session': () => ++lookups === 1 ? problem('Session lookup unavailable') : current ? json(current) : problem('Signed out', 401),
		'POST /api/login': ({ body }) => {
			if (JSON.parse(body).password !== 'correct password') return problem('Invalid credentials', 401);
			current = { ...session, onboarding: true };
			return json(current);
		},
		'PUT /api/settings': ({ body }) => {
			current = { ...current, ...JSON.parse(body) };
			return json({ ...settings, ...JSON.parse(body) });
		},
		'PUT /api/username': ({ body }) => {
			current = { ...current, username: JSON.parse(body).username, csrf: 'rotated-csrf' };
			return json(current);
		},
		'GET /api/sessions': () => json([{ id: 'other-session', createdAt: stamp, expiresAt: stamp, current: false }]),
		'GET /api/audit': () => json([]),
		'POST /api/logout': () => { current = undefined; return empty; }
	});
	await page.goto(origin + '/#settings');
	await visible(page.getByText('Session lookup unavailable', { exact: true }));
	await button(page, 'Try again').click();
	await page.getByLabel('Username', { exact: true }).fill('operator');
	await page.getByLabel('Password', { exact: true }).fill('incorrect password');
	await button(page, 'Sign in').click();
	await visible(page.getByText('Invalid credentials', { exact: true }));
	await page.getByLabel('Password', { exact: true }).fill('correct password');
	await button(page, 'Sign in').click();
	await visible(heading(page, 'Set up AI assistance'));
	await button(page, 'Skip for now').click();
	await page.getByRole('dialog').waitFor({ state: 'hidden' });
	await page.reload();
	await visible(heading(page, 'Settings'));
	await visible(page.getByText('No audit entries.', { exact: true }));
	const rename = page.getByRole('region', { name: 'Change username' });
	await rename.getByLabel('New username').fill('new-operator');
	await rename.getByLabel('Current password').fill('correct password');
	await button(rename, 'Change username').click();
	await visible(page.getByText('Username changed.', { exact: true }));
	await button(page, 'new-operator').click();
	await button(page, 'Sign out').click();
	await visible(heading(page, 'Sign in'));
	assert.equal(requests.find(({ key }) => key === 'PUT /api/settings').csrf, session.csrf);
	assert.equal(requests.find(({ key }) => key === 'POST /api/logout').csrf, 'rotated-csrf');
});

test('honors project capabilities, retries the project directory, and preserves edited file bytes', async (t) => {
	let capabilityAttempts = 0, directoryAttempts = 0;
	const project = { id: 'p1', name: 'Example site', path: 'example', runtime: 'static', createdAt: stamp };
	const entry = { name: 'notes.txt', path: 'example/notes.txt', type: 'file', size: 13, mode: '0644', modifiedAt: stamp };
	const { page, requests } = await dashboard(t, {
		'GET /api/projects': () => json([]),
		'GET /api/projects/capabilities': () => ++capabilityAttempts === 1 ? problem('Capabilities unavailable') : json({ empty: false, import: true, clone: false, deploy: true, domains: false }),
		'GET /api/projects/discover': () => json([project]),
		'POST /api/projects': () => json(project),
		'GET /api/projects/p1/health': () => json({ enabled: false, status: 'disabled' }),
		'PUT /api/projects/p1/health': ({ body }) => json({ ...JSON.parse(body), enabled: true, status: 'pending' }),
		'GET /api/projects/p1/deployment': () => json({}),
		'POST /api/projects/p1/deployment': () => json({ active: 'v1', url: 'https://static.example.test/p/p1/' }),
		'GET /api/files': ({ url }) => url.searchParams.get('path') !== 'example' || ++directoryAttempts === 1 ? problem('Workspace path unavailable') : json([entry]),
		'GET /api/files/content': () => ({ contentType: 'application/octet-stream', body: 'first\r\nlast\r\n' }),
		'PUT /api/files/content': () => empty,
		'POST /api/files/operations': ({ body }) => JSON.parse(body).action === 'create' ? empty : problem('File operations unavailable', 501)
	});
	await page.goto(origin + '/#projects');
	await visible(page.getByText('Capabilities unavailable', { exact: true }));
	assert.equal(await button(page, 'New project').isDisabled(), true);
	await button(page, 'Try again').click();
	await button(page, 'Discover').click();
	await button(page, 'Import').click();
	assert.equal(await button(page.getByRole('dialog'), 'Import').getAttribute('aria-pressed'), 'true');
	assert.equal(await button(page.getByRole('dialog'), 'Git clone').isDisabled(), true);
	await button(page.getByRole('dialog'), 'Add project').click();
	await visible(heading(page, project.name));
	await button(page, 'Health').click();
	await page.getByLabel('Local port').fill('3000');
	await button(page, 'Save check').click();
	await visible(page.getByText('Awaiting first check', { exact: true }));
	await button(page, 'Deployment').click();
	await button(page, 'Deploy snapshot').click();
	assert.equal(requests.some(req => req.key === 'POST /api/projects/p1/deployment'),false);
	await button(page, 'Start deployment').click();
	await visible(page.getByText('Static snapshot published.', { exact: true }));
	assert.equal(await page.getByRole('link', { name: 'Open site' }).getAttribute('href'), 'https://static.example.test/p/p1/');
	await button(page, 'Files').click();
	await visible(page.getByText('Workspace path unavailable', { exact: true }));
	assert.equal(await button(page, 'New file').isDisabled(), true);
	await button(page, 'Try again').click();
	await button(page, 'notes.txt').click();
	const editor = page.getByRole('textbox', { name: 'notes.txt editor' });
	await editor.press('Home');
	await editor.press('X');
	page.once('dialog', (dialog) => dialog.dismiss());
	await button(page, 'Overview').click();
	await visible(editor);
	page.once('dialog', (dialog) => dialog.dismiss());
	await page.getByRole('link', { name: 'Dashboard', exact: true }).click();
	await page.waitForURL('**/#projects');
	await visible(editor);
	await button(page, 'Save file').click();
	await visible(page.getByText('File saved.', { exact: true }));
	assert.equal(requests.find(({ key }) => key === 'PUT /api/files/content').body, 'Xfirst\r\nlast\r\n');
	await button(page, 'Back to files').click();
	await button(page, 'New file').click();
	let dialog = page.getByRole('dialog');
	await dialog.getByLabel('Name', { exact: true }).fill(' draft.txt');
	await button(dialog, 'New file').click();
	await visible(page.getByText('File created.', { exact: true }));
	assert.deepEqual(JSON.parse(requests.find(({ key }) => key === 'POST /api/files/operations').body), { action: 'create', path: 'example/ draft.txt' });
	await button(page, 'New folder').click();
	await dialog.getByLabel('Name', { exact: true }).fill('assets');
	await button(dialog, 'New folder').click();
	await visible(dialog.getByRole('alert'));
	assert.equal(await button(dialog, 'New folder').isDisabled(), true);
	await button(dialog, 'Cancel').click();
	assert.equal(await button(page, 'New folder').isDisabled(), true);
	assert.equal(requests.filter(({ key }) => key === 'GET /api/files').every(({ url }) => url.searchParams.get('path') === 'example'), true);
});

test('reports live-metrics disconnection and exchanges binary terminal data after reconnecting', async (t) => {
	const { page } = await dashboard(t, {}, { viewport: { width: 350, height: 760 } });
	let metrics, attempts = 0;
	const terminalInput = [];
	await page.routeWebSocket('**/api/overview/ws', (socket) => {
		metrics = socket;
		socket.send(JSON.stringify(overview));
	});
	await page.routeWebSocket('**/api/terminal/ws?path=*', (socket) => {
		if (++attempts === 1) {
			void socket.close({ code: 1013, reason: 'Linux terminal is unavailable' });
			return;
		}
		socket.onMessage((message) => terminalInput.push(message));
		socket.send(Buffer.from('test shell ready'));
	});
	await page.goto(origin);
	await visible(page.getByText('Online', { exact: true }));
	await metrics.close({ code: 1001 });
	await visible(page.getByText('Live updates disconnected', { exact: true }));
	await page.getByRole('link', { name: 'Open terminal' }).click();
	await visible(page.getByText('Linux terminal is unavailable', { exact: true }));
	await button(page, 'Reconnect').click();
	await visible(page.getByText('Connected', { exact: true }));
	await page.locator('.xterm-helper-textarea').press('a');
	const deadline = Date.now() + 5000;
	while (!terminalInput.some((frame) => Buffer.isBuffer(frame)) && Date.now() < deadline) {
		await new Promise((resolve) => setTimeout(resolve, 20));
	}
	assert.ok(terminalInput.some((frame) => typeof frame === 'string' && JSON.parse(frame).type === 'resize'));
	assert.ok(terminalInput.some((frame) => Buffer.isBuffer(frame) && frame.toString() === 'a'));
});

test('limits service controls to manageable units and requires a fresh verified recovery', async (t) => {
	let approved = 0, reviewed = 0;
	const incident = { id: 'i1', title: 'Service failed', status: 'active', severity: 'high', summary: 'Observed failed unit', service: 'demo.service', firstSeen: stamp, lastSeen: stamp };
	const { page, requests } = await dashboard(t, {
		'GET /api/services': () => json([
			{ name: 'demo.service', status: 'failed', kind: 'systemd', manageable: true },
			{ name: 'restricted.service', status: 'running', kind: 'systemd', manageable: false }
		]),
		'GET /api/services/demo.service/logs': () => json({ logs: 'Observed failed unit' }),
		'GET /api/incidents': () => json([{ ...incident, status: approved >= 2 ? 'resolved' : 'active' }]),
		'POST /api/incidents/i1/recovery': () => json({ id: `plan${++reviewed}`, incidentId: 'i1', service: incident.service, action: 'restart', observedStatus: 'failed', expiresAt: new Date(Date.now() + 60000).toISOString(), evidence: 'Observed failed unit', risk: 'Brief downtime' }),
		'POST /api/incidents/i1/recovery/plan1/approve': () => { approved++; return problem('Restart could not be verified', 502); },
		'POST /api/incidents/i1/recovery/plan2/approve': () => { approved++; return json({ status: 'verified', service: incident.service, observedStatus: 'active', verifiedAt: stamp }); }
	});
	await page.goto(origin + '/#services');
	await visible(page.getByText('restricted.service', { exact: true }));
	const restricted = page.getByRole('row').filter({ hasText: 'restricted.service' });
	assert.equal(await button(restricted, 'Logs').count(), 0);
	assert.equal(await restricted.getByRole('combobox').count(), 0);
	await button(page, 'Inspect restricted.service').click();
	await visible(heading(page, 'restricted.service'));
	assert.equal(await page.getByRole('dialog').count(), 0);
	await page.getByRole('link', { name: 'All processes' }).click();
	await button(page,'Inspect demo.service').click();
	await visible(page.locator('pre.logs').filter({ hasText: 'Observed failed unit' }));
	await page.getByRole('link', { name: 'All processes' }).click();
	await page.getByRole('link', { name: 'Incidents' }).click();
	await button(page, 'Review restart').click();
	await visible(page.getByText('Brief downtime', { exact: false }));
	assert.equal(requests.some(({ key }) => key.endsWith('/approve')), false);
	await button(page, 'Approve restart').click();
	await visible(page.getByText('Restart could not be verified', { exact: true }));
	await button(page, 'Close').click();
	await button(page, 'Review restart').click();
	await button(page, 'Approve restart').click();
	await visible(page.getByText('Restart verified for', { exact: false }));
	await button(page, 'Done').click();
	await visible(page.getByText('resolved', { exact: true }));
	assert.equal(requests.find(({ key }) => key.endsWith('/plan2/approve')).body, '{"confirmed":true}');
});

test('completes onboarding after provider connection and handles a truncated assistant turn', async (t) => {
	let connected = false, turns = 0;
	const { page, requests } = await dashboard(t, {
		'GET /api/session': () => json({ ...session, onboarding: true }),
		'GET /api/ai/status': () => json({ ...disconnected, connected, accountType: connected ? 'apiKey' : undefined }),
		'POST /api/ai/connect': () => { connected = true; return empty; },
		'PUT /api/settings': () => json(settings),
		'POST /api/ai/turn': () => ({
			contentType: 'application/x-ndjson',
			body: ++turns === 1
				? '{"type":"thread","threadId":"test-thread"}\n{"type":"delta","text":"Observed service status"}\n{"type":"done"}\n'
				: '{"type":"delta","text":"Partial answer"}\n'
		})
	});
	await page.goto(origin);
	await button(page, 'Connect AI assistant').click();
	assert.equal(requests.some(({ key }) => key === 'PUT /api/settings'), false);
	await page.getByLabel('OpenAI API key').fill('sk-test-credential-for-fixture');
	await button(page, 'Connect API key').click();
	await visible(page.getByText('API key', { exact: true }));
	const input = page.getByRole('textbox', { name: 'Message to assistant' });
	await input.fill('Check service status');
	await button(page, 'Send').click();
	await visible(page.getByText('Observed service status', { exact: false }));
	await input.fill('Show more detail');
	await button(page, 'Send').click();
	await visible(page.getByText('The connection ended before the provider completed the response.', { exact: true }));
	assert.equal(requests.find(({ key }) => key === 'PUT /api/settings').body, '{"onboarding":false}');
	assert.deepEqual(JSON.parse(requests.filter(({ key }) => key === 'POST /api/ai/turn')[1].body), { prompt: 'Show more detail', threadId: 'test-thread' });
});

test('shows the ChatGPT device code, cancels a login, and completes a second login by polling', async (t) => {
	const challenge = { verificationUrl: 'https://auth.openai.com/codex/device', userCode: 'ABCD-1234' };
	let pendingLogin, connected = false, starts = 0, checks = 0;
	const { page, requests } = await dashboard(t, {
		'GET /api/sessions': () => json([]),
		'GET /api/audit': () => json([]),
		'GET /api/ai/status': () => {
			if (starts === 2 && pendingLogin && ++checks === 2) {
				pendingLogin = undefined;
				connected = true;
			}
			return json({ ...disconnected, personalAccountAvailable: true, pendingLogin, connected, accountType: connected ? 'chatgpt' : undefined });
		},
		'POST /api/ai/personal/start': () => { starts++; pendingLogin = challenge; return json(challenge); },
		'POST /api/ai/personal/cancel': () => { pendingLogin = undefined; return empty; }
	});
	await page.goto(origin + '/#settings');
	await button(page, 'Connect').click();
	await button(page, 'Sign in with ChatGPT').click();
	await visible(page.getByText(challenge.userCode, { exact: true }));
	assert.equal(await page.getByRole('link', { name: 'Open ChatGPT' }).getAttribute('href'), challenge.verificationUrl);
	await visible(page.getByText('Waiting for ChatGPT authorization.', { exact: true }));
	await button(page, 'Check now').click();
	await button(page, 'Cancel').click();
	await button(page, 'Sign in with ChatGPT').click();
	await visible(page.getByText('ChatGPT', { exact: true }));
	await visible(page.getByText('A ChatGPT account is connected.', { exact: true }));
	assert.equal(await page.getByRole('textbox', { name: 'Message to assistant' }).inputValue(), '');
	assert.deepEqual(
		requests.filter(({ key }) => key.startsWith('POST /api/ai/personal/')).map(({ csrf }) => csrf),
		[session.csrf, session.csrf, session.csrf]
	);
});

test('keeps an assistant turn active when cancellation fails and aborts after the backend accepts it', async (t) => {
	const pendingTurn = Promise.withResolvers();
	let cancelAttempts = 0;
	const { page } = await dashboard(t, {
		'GET /api/ai/status': () => json({ ...disconnected, connected: true }),
		'POST /api/ai/turn': () => pendingTurn.promise,
		'POST /api/ai/cancel': () => ++cancelAttempts === 1 ? problem('Could not cancel the turn') : empty
	});
	try {
		await page.goto(origin);
		await page.getByRole('link',{name:'Codex',exact:true}).click();
		await page.getByRole('textbox', { name: 'Message to assistant' }).fill('Check service status');
		await button(page, 'Send').click();
		await button(page, 'Stop').click();
		await visible(page.getByText('Could not cancel the turn', { exact: true }));
		await visible(page.getByText('Response in progress…', { exact: true }));
		await button(page, 'Stop').click();
		await visible(page.getByText('Cancellation requested.', { exact: true }));
		await page.getByText('Response in progress…', { exact: true }).waitFor({ state: 'hidden' });
	} finally {
		pendingTurn.resolve(problem('Test ended', 499));
	}
});

test('configures a managed workload, cancels deployment, and verifies a project domain', async (t) => {
	const project = { id: 'p2', name: 'Example workload', path: 'workload', runtime: 'node', createdAt: stamp };
	const config = { runtime: 'node', port: 8080, healthPath: '/' };
	let finishDeployment, domain;
	const { page, requests } = await dashboard(t, {
		'GET /api/projects': () => json([project]),
		'GET /api/projects/capabilities': () => json({ empty: true, import: true, clone: false, deploy: false, workloads: true, domains: true }),
		'GET /api/projects/p2': () => json(project),
		'GET /api/projects/p2/configuration': () => json(config),
		'PUT /api/projects/p2/configuration': ({ body }) => json(JSON.parse(body)),
		'GET /api/projects/p2/environment': () => json({ names: [] }),
		'PATCH /api/projects/p2/environment': () => json({ names: ['SAMPLE_KEY'] }),
		'GET /api/projects/p2/deployment': () => json({ active: 'release-one', previous: '', running: true, verified: true, port: 4100, url: 'http://p2.localhost:18089/' }),
		'POST /api/projects/p2/deployment': () => new Promise(resolve => { finishDeployment = resolve; }),
		'POST /api/projects/p2/deployment/cancel': () => {
			finishDeployment(problem('project operation canceled', 409));
			return { status: 202 };
		},
		'GET /api/projects/p2/deployment/logs': () => json({ logs: 'Sample application ready' }),
		'GET /api/projects/p2/domain': () => json(domain ?? { proxy: 'caddy', status: 'unconfigured' }),
		'PUT /api/projects/p2/domain': ({ body }) => {
			domain = { ...JSON.parse(body), proxy: 'caddy', status: 'pending' };
			return json(domain);
		}
	});
	await page.goto(origin + '/#projects');
	await button(page, project.name).click();
	await button(page, 'Deployment').click();
	assert.equal(await page.getByRole('link', { name: 'Open site' }).getAttribute('href'), 'http://p2.localhost:18089/');
	await page.getByLabel('HTTP health path').fill('/ready');
	assert.equal(await button(page, 'Deploy').isDisabled(), true);
	await button(page, 'Save configuration').click();
	await visible(page.getByText('Deployment configuration saved.'));
	await button(page,'Environment').click();
	await page.getByLabel('Variable name').fill('SAMPLE_KEY');
	await page.getByLabel('Value', { exact: true }).fill('private-value');
	await button(page, 'Save variable').click();
	await visible(page.getByText('SAMPLE_KEY', { exact: true }));
	assert.equal(await page.getByLabel('Value', { exact: true }).inputValue(), '');
	await button(page,'Deployment').click();
	assert.equal(await page.getByRole('link', { name: 'Open site' }).getAttribute('href'), 'http://p2.localhost:18089/');
	await button(page, 'Deploy').click();
	await button(page, 'Confirm').click();
	await button(page, 'Cancel operation').click();
	await visible(page.getByRole('alert').filter({ hasText: 'project operation canceled' }));
	await button(page, 'Load logs').click();
	await visible(page.getByText('Sample application ready'));
	await button(page, 'Domain').click();
	await visible(page.getByText('No project domain configured.'));
	await page.getByLabel('Hostname').fill('app.projects.example.test');
	await button(page, 'Configure HTTPS').click();
	await visible(page.getByText('Waiting for a trusted certificate and a healthy route.'));
	domain.status = 'verified';
	await button(page, 'Check status').click();
	assert.equal(await page.getByRole('link', { name: domain.host }).getAttribute('href'), 'https://' + domain.host);
	assert.equal(requests.find(({ key }) => key === 'POST /api/projects/p2/deployment/cancel').csrf, session.csrf);
});

test('finds a live project service and requires source review before saving an AI-generated stack', async (t) => {
	let aiConnected = true;
	let draftPolls = 0;
	const files = [
		{ path: 'Dockerfile', content: 'FROM scratch\n' },
		{ path: 'oppsai-stack.json', content: '{"services":["worker"]}' },
		{ path: 'services/worker/Dockerfile', content: 'FROM scratch\n' }
	];
	const { page, requests } = await dashboard(t, {
		'GET /api/ai/status': () => json({ ...disconnected, connected: aiConnected, ...(aiConnected ? { accountType: 'chatgpt' } : {}) }),
		'POST /api/ai/disconnect': () => { aiConnected = false; return empty; },
		'GET /api/ai/usage': () => json([{ limitId: 'codex', primary: { usedPercent: 0, windowDurationMins: 300, resetsAt: 1797242400 } }]),
		'GET /api/projects': () => json([]),
		'GET /api/projects/discover': () => json([]),
		'GET /api/projects/inventory': () => json([{ name: 'worker', kind: 'docker', status: 'running', stack: 'demo', ports: ['127.0.0.1:9000'] }]),
		'GET /api/projects/capabilities': () => json({ ai: true, empty: true, workloads: true }),
		'POST /api/projects/draft/jobs': () => ({ status: 202, json: { id: 'draft-job' } }),
		'GET /api/projects/draft/jobs/draft-job': () => ++draftPolls === 1
			? { status: 202, json: { status: 'generating' } }
			: json({ files }),
		'DELETE /api/projects/draft/jobs/draft-job': () => empty,
		'POST /api/projects/draft/save': () => json({ id: 'stack', name: 'Demo stack', path: 'demo', runtime: 'stack', createdAt: stamp, liveUrl: 'http://localhost:18089/p/stack/' })
	}, { viewport: { width: 390, height: 844 } });

	await page.goto(origin + '/#settings');
	await visible(page.getByText('0% used', { exact: true }));
	await visible(page.getByRole('progressbar', { name: 'codex 5-hour window' }));
	await page.goto(origin + '/#projects');
	await page.getByRole('button', { name: /Running on VPS/ }).click();
	await visible(page.getByRole('cell', { name: '127.0.0.1:9000' }));
	await page.getByLabel('Filter workloads').fill('missing');
	await visible(page.getByText('No workloads match the filter.', { exact: true }));
	await button(page, 'New project').click();
	const methodTabs = await page.getByRole('dialog').locator('[aria-label="Project creation method"] button').allTextContents();
	assert.deepEqual(methodTabs.map((t) => t.trim()), ['Empty', 'Import', 'Git clone', 'Codex']);
	assert.equal(await button(page.getByRole('dialog'), 'Empty').getAttribute('aria-pressed'), 'true');
	await button(page.getByRole('dialog'), 'Codex').click();
	await page.getByLabel('Project type').selectOption('stack');
	await page.getByLabel('What should the project do?').fill('Create a web app with a background worker.');
	await button(page, 'Generate draft').click();
	await visible(heading(page, 'Review project files'));
	assert.equal(await page.getByRole('textbox', { name: 'Dockerfile', exact: true }).inputValue(), files[0].content);
	assert.equal(draftPolls, 2);
	assert.equal(requests.some(({ key }) => key === 'POST /api/projects/draft/save'), false);
	await page.getByLabel('Project name').fill('Demo stack');
	await page.getByLabel('Project directory').fill('demo');
	await button(page, 'Save project').click();
	await visible(heading(page, 'Demo stack'));
	await visible(button(page, 'Deployment'));
	assert.equal(await page.getByRole('link', { name: 'Open live site' }).getAttribute('href'), 'http://localhost:18089/p/stack/');
	const saved = requests.find(({ key }) => key === 'POST /api/projects/draft/save');
	assert.equal(saved.csrf, session.csrf);
	assert.deepEqual(JSON.parse(saved.body).files, files);
	assert.equal(requests.some(({ key }) => key === 'POST /api/projects/stack/deployment'), false);
	await page.evaluate(() => { location.hash = '#settings'; });
	await button(page, 'Disconnect').click();
	await visible(button(page, 'Connect'));
	await page.evaluate(() => { location.hash = '#projects'; });
	await button(page,'New project').click();
	await button(page.getByRole('dialog'), 'Codex').click();
	await visible(button(page, 'Connect Codex'));
});

test('keeps four tabs, remembers the palette, and exposes disconnected and missing usage states', async (t) => {
	let connected = false;
	const { page, requests } = await dashboard(t, {
		'GET /api/ai/status': () => json({ ...disconnected, connected, accountType: connected ? 'chatgpt' : undefined }),
		'GET /api/ai/usage': () => json([{ limitId: 'codex', primary: { usedPercent: null } }])
	}, { viewport: { width: 390, height: 844 } });
	await page.routeWebSocket('**/api/overview/ws', socket => socket.send(JSON.stringify(overview)));
	const violations = [];
	page.on('console', msg => { if (msg.type() === 'error') violations.push(msg.text()); });
	await page.goto(origin);
	await visible(page.getByText('Disconnected', { exact: true }));
	assert.deepEqual(await page.getByRole('navigation').getByRole('link').allTextContents().then(labels => labels.map(s => s.trim())),
		['Dashboard', 'Processes', 'Projects', 'Codex']);
	assert.equal(await page.locator('html').evaluate(el => getComputedStyle(el).colorScheme), 'dark');
	assert.equal(requests.some(req => req.key === 'GET /api/ai/usage'), false);
	await button(page, 'Switch to light theme').click();
	await page.getByRole('link', { name: 'Connect Codex' }).click();
	await visible(heading(page, 'Personal Codex'));
	connected = true;
	await page.reload();
	await visible(page.getByText('Usage unavailable', { exact: true }));
	assert.equal(await page.locator('html').evaluate(el => getComputedStyle(el).colorScheme), 'light');
	assert.equal(await page.getByRole('progressbar').count(), 0);
	assert.equal(await page.getByText(/daily token totals are unavailable/).count(), 1);
	await button(page, session.username).click();
	await page.keyboard.press('Escape');
	await page.getByRole('dialog').waitFor({ state:'hidden' });
	assert.equal(await button(page, session.username).evaluate(el => el === document.activeElement), true);
	assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
	assert.deepEqual(violations, []);
});

test('uses collection times across repeated socket frames and rejects counter resets', async (t) => {
	const now = Date.now();
	const sample = (offset, networkReceived) => ({ ...overview, sampledAt: new Date(now+offset).toISOString(), networkReceived });
	const { page } = await dashboard(t, { 'GET /api/overview': () => json(sample(-15000, 400)) });
	let stream;
	await page.routeWebSocket('**/api/overview/ws', socket => {
		stream = socket;
		socket.send(JSON.stringify(sample(-15000, 400)));
	});
	await page.goto(origin);
	await visible(page.getByText('Online', { exact:true }));
	const network = page.locator('.stats .card').last();
	await visible(network.getByText('—', {exact:true}));
	stream.send(JSON.stringify(sample(0, 15760)));
	await visible(network.getByText('1 KiB/s', {exact:true}));
	stream.send(JSON.stringify(sample(0, 15760)));
	stream.send(JSON.stringify(sample(15000, 5)));
	await visible(network.getByText('—',{ exact:true }));
	assert.equal(await network.locator('svg.graph').count(), 0);
});

test('routes a project brief to review without submitting a chat or creating files', async (t) => {
	const { page,requests } = await dashboard(t,{
		'GET /api/ai/status': () => json({ ...disconnected, connected:true, accountType:'apiKey' }),
		'GET /api/projects': () => json([]),
		'GET /api/projects/capabilities': () => json({ ai:true, empty:true }),
		'GET /api/projects/discover': () => json([])
	});
	await page.routeWebSocket('**/api/overview/ws', socket => socket.send(JSON.stringify(overview)));
	await page.goto(origin);
	const brief = 'Build an app for reviewing status updates.';
	const composer = page.getByLabel('Message to assistant');
	await composer.fill(brief);
	await composer.press('Enter');
	await visible(heading(page, 'New project'));
	assert.equal(await page.getByLabel('What should the project do?').inputValue(), brief);
	assert.equal(requests.some(req => req.key.startsWith('POST ')), false);
});

test('limits managed AI recovery to a matching unit, handles observe-only and expired plans', async (t) => {
	const unit = {kind:'systemd', name:'example.service', status:'failed', manageable:true};
	const other = {...unit, name:'other.service', manageable:false};
	let attempts = 0;
	const {page,requests} = await dashboard(t,{
		'GET /api/ai/status': () => json({...disconnected,connected:true,accountType:'apiKey'}),
		'GET /api/ai/models': () => json([{ id: 'repair', model: 'repair-model', displayName: 'Repair model',
			supportedReasoningEfforts: [{ reasoningEffort: 'low', description: 'Quick diagnosis' }] }]),
		'GET /api/services': () => json([unit,other]),
		'GET /api/projects/inventory': () => json([{...other, manageable:true,ports:['127.0.0.1:7777']}]),
		'GET /api/incidents': () => json([unit,other].map((item,i) => ({id:'i'+i, service:item.name,status:'active'}))),
		'POST /api/incidents/i0/recovery': () => json({incidentId:'i0',service:unit.name,observedStatus:'failed',diagnosis:'Inspect configuration.',
			...(++attempts===1 ? {action:'observe'} : {action:'restart',id:'expired',expiresAt:new Date(Date.now()-5000).toISOString()})})
	});
	await page.goto(origin+'/#processes');
	await button(page.getByRole('row').filter({ hasText: unit.name }), 'Fix with AI').click();
	await page.getByLabel('Codex model').selectOption('repair-model');
	await page.getByLabel('Reasoning effort').selectOption('low');
	await button(page, 'Generate recovery plan').click();
	await visible(page.getByText('Recommended action is to observe the service.'));
	await visible(heading(page, unit.name));
	await visible(heading(page, 'Retrieved service evidence'));
	assert.equal(await button(page,'Approve restart').count(),0);
	await button(page,'Close').click();
	await button(page.getByRole('row').filter({ hasText: unit.name }), 'Fix with AI').click();
	await page.getByLabel('Codex model').selectOption('repair-model');
	await page.getByLabel('Reasoning effort').selectOption('low');
	await button(page, 'Generate recovery plan').click();
	await visible(page.getByText('This restart plan has expired.'));
	assert.equal(await button(page,'Approve restart').count(),0);
	await button(page,'Cancel').click();
	await page.getByRole('link', { name: 'Fix with AI' }).click();
	await visible(heading(page, 'Process repair'));
	await visible(page.getByRole('row').filter({ hasText: 'other.service' }));
	await page.getByLabel('Search processes').fill('7777');
	await visible(page.getByText('Inspection only', { exact: true }));
	assert.equal(await page.getByRole('row').count(),2);
	assert.equal(await button(page,'Fix with AI').count(),0);
	await visible(page.getByText('Inspection only', { exact: true }));
	const posts = requests.filter(req => req.key.startsWith('POST '));
	assert.equal(posts.length,2);
	for (const req of posts) {
		assert.equal(req.key,'POST /api/incidents/i0/recovery');
		assert.equal(req.csrf,session.csrf);
		assert.deepEqual(JSON.parse(req.body),{diagnose:true,model:'repair-model',effort:'low'});
	}
});

test('keeps Compose source-only and switches from the brief to public Git without sending a request', async t => {
	const compose = {id:'source',runtime:'compose',path:'source',name:'Compose source',createdAt:stamp};
	const {page,requests} = await dashboard(t,{
		'GET /api/ai/status': () => json({...disconnected,connected:true,accountType:'apiKey'}),
		'GET /api/projects': () => json([compose]),
		'GET /api/projects/source': () => json(compose),
		'GET /api/projects/discover': () => json([]),
		'GET /api/projects/capabilities': () => json({empty:true,import:true,clone:true,ai:true,workloads:true,domains:true,deploy:true})
	}, {viewport:{width:390,height:844}});
	await page.goto(origin+'/#projects');
	await button(page,'New project').click();
	await button(page,'Git clone').click();
	await visible(page.getByLabel('HTTPS repository'));
	await button(page,'Cancel').click();
	await button(page,compose.name).click();
	await visible(page.getByText(/separate Compose runtime/));
	for(const label of ['Deployment','Environment','Domain']) assert.equal(await button(page,label).count(),0);
	await visible(button(page,'Files'));
	assert.equal(requests.some(req=>req.key.startsWith('POST ')),false);
});

test('builds inside a project with RAG context, model selection, and ChatGPT token limits', async (t) => {
	const project = { id: 'p3', name: 'API service', path: 'api-service', runtime: 'unknown', createdAt: stamp };
	let resolveModels;
	const modelsPending = new Promise((resolve) => { resolveModels = resolve; });
	const { page, requests } = await dashboard(t, {
		'GET /api/ai/status': () => json({ ...disconnected, connected: true, accountType: 'chatgpt' }),
		'GET /api/ai/usage': () => json([{ limitId: 'codex', primary: { usedPercent: 18, windowDurationMins: 300, resetsAt: 1797242400 } }]),
		'GET /api/ai/models': async () => {
			await modelsPending;
			return json([
				{ id: 'gpt-5-codex', model: 'gpt-5-codex', displayName: 'GPT-5 Codex', description: 'Default', isDefault: true, defaultReasoningEffort: 'medium', supportedReasoningEfforts: [{ reasoningEffort: 'medium', description: 'Balanced' }] },
				{ id: 'o4-mini', model: 'o4-mini', displayName: 'o4-mini', description: 'Fast', isDefault: false, defaultReasoningEffort: 'low', supportedReasoningEfforts: [{ reasoningEffort: 'low', description: 'Low' }, { reasoningEffort: 'high', description: 'High' }] }
			]);
		},
		'GET /api/projects': () => json([project]),
		'GET /api/projects/p3': () => json(project),
		'GET /api/projects/discover': () => json([]),
		'GET /api/projects/capabilities': () => json({ empty: true, import: true, ai: true, build: true }),
		'GET /api/projects/p3/rag': ({ url }) => json({
			indexedFiles: 2, totalBytes: 240, totalChunks: 2, truncated: false, query: url.searchParams.get('q') ?? '',
			chunks: [{ path: 'README.md', startLine: 1, endLine: 4, score: 3.1, snippet: '# API service' }]
		}),
		'POST /api/projects/p3/build': () => json({
			summary: 'Added package.json', model: 'o4-mini',
			usage: { inputTokens: 120, cachedInputTokens: 30, outputTokens: 45, reasoningOutputTokens: 10, totalTokens: 165, modelContextWindow: 200000 },
			context: [{ path: 'README.md', startLine: 1, endLine: 4, score: 3.1, snippet: '# API service' }],
			files: [{ path: 'package.json', action: 'upsert', status: 'create', content: '{"name":"api-service"}\n' }]
		}),
		'POST /api/projects/p3/build/apply': () => json({ applied: 1, runtime: 'node', files: ['package.json'], liveUrl: 'http://p3.localhost:18089/' })
	});

	await page.goto(origin + '/#projects');
	await button(page, 'API service').click();
	await button(page, 'Build with Codex').click();
	await visible(page.getByText('Loading Codex models…'));
	assert.equal(await button(page, 'Generate changes').isDisabled(), true);
	resolveModels();
	await visible(page.getByText('2 files indexed · 240 B · 2 chunks'));
	await visible(page.getByText('18% used', { exact: true }));
	await page.getByLabel('Codex model').selectOption('o4-mini');
	await page.getByLabel('Reasoning effort').selectOption('high');
	await page.getByLabel('What should Codex build or modify?').fill('Initialize Node package');
	await button(page, 'Retrieve').click();
	await visible(page.getByText('Query “Initialize Node package”', { exact: true }));
	await page.getByLabel('Search project RAG context').fill('package metadata');
	await visible(page.getByText('Retrieve to preview the current query.'));
	await button(page, 'Retrieve').click();
	await visible(page.getByText('Query “package metadata”', { exact: true }));
	await button(page, 'Generate changes').click();
	await visible(heading(page, 'Proposed changes (1)'));
	const proposal = page.getByRole('region', { name: 'Proposed changes (1)' });
	await visible(proposal.getByRole('heading', { name: 'Sources sent to Codex (1)' }));
	await proposal.getByText('README.md', { exact: true }).click();
	await visible(proposal.getByText('# API service', { exact: true }));
	await visible(page.getByText('165', { exact: true }));
	await button(page, 'Apply 1 file').click();
	await visible(page.getByText('Applied 1 file change (runtime: node).'));
	assert.equal(await page.getByRole('link', { name: 'Open live site' }).first().getAttribute('href'), 'http://p3.localhost:18089/');
	const buildReq = requests.find(({ key }) => key === 'POST /api/projects/p3/build');
	const applyReq = requests.find(({ key }) => key === 'POST /api/projects/p3/build/apply');
	assert.deepEqual(JSON.parse(buildReq.body), { prompt: 'Initialize Node package', model: 'o4-mini', effort: 'high', query: 'package metadata' });
	assert.equal(buildReq.csrf, session.csrf);
	assert.equal(applyReq.csrf, session.csrf);
});

test('retries a transient gateway failure on the assistant status probe', async (t) => {
	let checks = 0;
	const { page, requests } = await dashboard(t, {
		'GET /api/sessions': () => json([]),
		'GET /api/ai/status': () => ++checks === 1
			? { status: 502, body: '<html>Bad Gateway</html>' }
			: json(disconnected)
	});
	await page.goto(origin + '/#settings');
	await button(page, 'Connect').click();
	assert.equal(checks, 2);
	assert.equal(requests.some(({ key }) => key.startsWith('POST /api/ai/')), false);
});

test('opens Deployment and creates a private static snapshot without public hosting', async (t) => {
	const project = { id: 'puppy', name: 'puppy-site', path: 'puppy-site', runtime: 'static', createdAt: stamp };
	const previewUrl = '/api/projects/puppy/deployment/preview/';
	const { page } = await dashboard(t, {
		'GET /api/projects': () => json([project]),
		'GET /api/projects/puppy': () => json(project),
		'GET /api/projects/discover': () => json([]),
		'GET /api/projects/inventory': () => json([]),
		'GET /api/projects/capabilities': () => json({ empty: true, deploy: false }),
		'GET /api/projects/puppy/deployment': () => json({}),
		'POST /api/projects/puppy/deployment': () => json({ active: 'snapshot', previewUrl })
	});
	await page.goto(origin + '/#projects');
	await button(page, project.name).click();
	await button(page, 'Deployment').click();
	await visible(page.getByText(/Snapshots are available as signed-in previews/));
	await button(page, 'Deploy snapshot').click();
	await button(page, 'Start deployment').click();
	await visible(page.getByText('Private snapshot ready.', { exact: true }));
	assert.equal(await page.getByRole('link', { name: 'Open preview' }).getAttribute('href'), previewUrl);
	assert.equal(await page.getByRole('link', { name: 'Open site' }).count(), 0);
});

test('shows a verified same-dashboard deployment URL as soon as its queued build finishes', async (t) => {
	const project = { id: 'public-site', name: 'Public site', path: 'public-site', runtime: 'static', createdAt: stamp };
	const liveURL = 'https://' + new URL(origin).host + '/p/public-site/';
	let state = 'idle';
	const { page } = await dashboard(t, {
		'GET /api/projects': () => json([project]),
		'GET /api/projects/public-site': () => json(project),
		'GET /api/projects/discover': () => json([]),
		'GET /api/projects/capabilities': () => json({ empty: true, deploy: true, deploymentJobs: true }),
		'GET /api/projects/public-site/deployment/job': () => json({ status: state }),
		'GET /api/projects/public-site/deployment': () => json(state === 'ready' ? { active: 'snapshot', url: liveURL } : {}),
		'POST /api/projects/public-site/deployment': () => {
			state = 'ready';
			return json({ active: 'snapshot', url: liveURL });
		}
	});
	await page.goto(origin + '/#projects');
	await button(page, project.name).click();
	await button(page, 'Deployment').click();
	await button(page, 'Deploy snapshot').click();
	await button(page, 'Start deployment').click();
	await visible(page.getByRole('link', { name: 'Open site' }));
	assert.equal(await page.getByRole('link', { name: 'Open site' }).getAttribute('href'), liveURL);
	await visible(page.getByRole('link', { name: 'Open live site' }));
	assert.equal(await page.getByRole('link', { name: 'Open live site' }).getAttribute('href'), liveURL);
});

test('rejects dashboard and other-project paths as shared deployment links', async (t) => {
	const project = { id: 'private', name: 'Private project', path: 'private', runtime: 'static', createdAt: stamp };
	const dashboardHost = 'https://' + new URL(origin).host;
	let url = dashboardHost + '/api/session';
	const { page } = await dashboard(t, {
		'GET /api/projects': () => json([project]),
		'GET /api/projects/private': () => json(project),
		'GET /api/projects/discover': () => json([]),
		'GET /api/projects/capabilities': () => json({ empty: true, deploy: true }),
		'GET /api/projects/private/deployment': () => json({ active: 'snapshot', url })
	});
	await page.goto(origin + '/#projects');
	await button(page, project.name).click();
	await button(page, 'Deployment').click();
	await visible(page.getByText('Active snapshot', { exact: true }));
	assert.equal(await page.getByRole('link', { name: 'Open site' }).count(), 0);
	assert.equal(await page.getByRole('link', { name: 'Open live site' }).count(), 0);
	url = dashboardHost + '/p/another-project/';
	await page.getByRole('button', { name: 'Refresh deployment' }).click();
	await visible(page.getByText('Active snapshot', { exact: true }));
	assert.equal(await page.getByRole('link', { name: 'Open site' }).count(), 0);
});

test('queued Podman deployment publishes a main-domain link without reopening the project', async (t) => {
	const project = { id: 'web-app', name: 'Web app', path: 'web-app', runtime: 'node', createdAt: stamp };
	const liveURL = 'https://' + new URL(origin).host + '/p/web-app/';
	let state = 'queued';
	const { page } = await dashboard(t, {
		'GET /api/projects': () => json([project]),
		'GET /api/projects/web-app': () => json(project),
		'GET /api/projects/discover': () => json([]),
		'GET /api/projects/capabilities': () => json({ empty: true, deploy: true, workloads: true, deploymentJobs: true }),
		'GET /api/projects/web-app/deployment/job': () => json({ status: state }),
		'GET /api/projects/web-app/deployment': () => json(state === 'ready' ? { active: 'release', running: true, verified: true, url: liveURL } : {})
	});
	await page.goto(origin + '/#projects');
	await button(page, project.name).click();
	await visible(page.getByText('Deployment queued…', { exact: true }));
	state = 'ready';
	await visible(page.getByRole('link', { name: 'Open live site' }));
	assert.equal(await page.getByRole('link', { name: 'Open live site' }).getAttribute('href'), liveURL);
});

test('Fix with AI reviews model settings before generating a project repair proposal', async (t) => {
	const project = { id: 'crashed', name: 'Crashed API', path: 'crashed', runtime: 'node', createdAt: stamp };
	let repaired = false;
	let job = { status: 'idle' };
	const { page, requests } = await dashboard(t, {
		'GET /api/projects': () => json([project]),
		'GET /api/projects/crashed': () => json(project),
		'GET /api/projects/crashed/deployment': () => json({ active: 'release', running: repaired, verified: repaired }),
		'GET /api/projects/capabilities': () => json({ ai: true, workloads: true, deploymentJobs: true }),
		'GET /api/projects/crashed/deployment/job': () => json(job),
		'GET /api/ai/status': () => json({ ...disconnected, connected: true, accountType: 'apiKey' }),
		'GET /api/ai/models': () => json([]),
		'POST /api/projects/crashed/build': () => json({
			buildId: 'repair', summary: 'Restore the startup command', context: [],
			files: [{ path: 'package.json', action: 'upsert', status: 'update', content: '{"scripts":{"start":"node server.js"}}' }]
		}),
		'POST /api/projects/crashed/build/apply': ({ body }) => {
			repaired = JSON.parse(body).files[0].content.includes('node server.js');
			job = { status: 'queued' };
			return json({ applied: 1, runtime: 'node', deploymentQueued: true });
		}
	});
	await page.goto(origin + '/#projects');
	await button(page, project.name).click();
	await button(page, 'Fix with AI').click();
	assert.match(await page.getByRole('textbox', { name: 'What should Codex build or modify?' }).inputValue(), /active deployment is stopped/);
	assert.equal(requests.some(({ key }) => key.startsWith('POST ')), false);
	await button(page, 'Generate repair proposal').click();
	await visible(page.getByText('Restore the startup command', { exact: true }));
	assert.deepEqual(requests.filter(({ key }) => key.startsWith('POST ')).map(({ key }) => key),
		['POST /api/projects/crashed/build']);
	await button(page, 'Apply repair').click();
	await visible(page.getByText('Deployment queued…', { exact: true }));
	assert.equal(repaired, true);
	job = { status: 'failed', message: 'The startup command could not find server.js' };
	await button(page, 'Revise repair with AI').click();
	assert.match(await page.getByRole('textbox', { name: 'What should Codex build or modify?' }).inputValue(),
		/startup command could not find server\.js/);
});

test('Diagnose with AI opens inline model selection for a crashed service without an incident', async (t) => {
	const { page, requests } = await dashboard(t, {
		'GET /api/services': () => json([{ name: 'crashed.service', status: 'failed', kind: 'systemd', manageable: false }]),
		'GET /api/ai/status': () => json({ ...disconnected, connected: true, accountType: 'apiKey' })
	});
	await page.goto(origin + '/#processes');
	await button(page, 'Diagnose with AI').click();
	await visible(heading(page, 'crashed.service'));
	await visible(button(page, 'Run diagnosis'));
	assert.equal(requests.some(({ key }) => key.startsWith('POST ')), false);
});

test('process detail filters journal evidence and verifies an approved repair inline', async (t) => {
	let active = false;
	const { page, requests } = await dashboard(t, {
		'GET /api/services': () => json([{ name: 'demo.service', status: active ? 'active' : 'failed', kind: 'systemd', manageable: true }]),
		'GET /api/services/demo.service/logs': () => json({ logs: 'ordinary entry\nERROR connection refused' }),
		'GET /api/ai/status': () => json({ ...disconnected, connected: true, accountType: 'apiKey' }),
		'GET /api/ai/models': () => json([{ id: 'm', model: 'repair-model', displayName: 'Repair',
			supportedReasoningEfforts: [{ reasoningEffort: 'low', description: 'Quick' }] }]),
		'POST /api/services/demo.service/recovery-incident': () => json({ service: 'demo.service', id: 'fresh' }),
		'POST /api/incidents/fresh/recovery': () => json({ id: 'plan', incidentId: 'fresh', service: 'demo.service',
			observedStatus: 'failed', diagnosis: 'Transient failure', logEvidence: 'ERROR connection refused', logStatus: 'retrieved',
			action: 'restart', expiresAt: new Date(Date.now() + 60000).toISOString() }),
		'POST /api/incidents/fresh/recovery/plan/approve': () => {
			active = true;
			return json({ status: 'verified', service: 'demo.service', observedStatus: 'active', verifiedAt: stamp });
		}
	});
	await page.goto(origin + '/#processes');
	await button(page, 'Inspect demo.service').click();
	await visible(heading(page, 'demo.service'));
	await page.reload();
	await page.getByLabel('Search service logs').fill('error');
	await visible(page.getByText('ERROR connection refused', { exact: true }));
	await page.getByLabel('Reasoning effort').selectOption('low');
	await button(page, 'Generate recovery plan').click();
	await visible(button(page, 'Approve restart'));
	assert.equal(active, false);
	assert.deepEqual(JSON.parse(requests.find(r => r.key.endsWith('/fresh/recovery')).body),
		{ diagnose: true, logQuery: 'error', model: 'repair-model', effort: 'low' });
	await button(page, 'Approve restart').click();
	await visible(page.getByText('Restart verified for', { exact: false }));
	assert.equal(active, true);
	assert.equal(await page.getByRole('dialog').count(), 0);
});

test('service detail opens linked project repair with filtered log evidence', async (t) => {
	const project = { id: 'repair-app', name: 'Repair app', path: 'repair-app', runtime: 'node', createdAt: stamp };
	const service = { name: 'demo.service', kind: 'systemd', status: 'failed', manageable: true, projectPath: 'repair-app' };
	const { page, requests } = await dashboard(t, {
		'GET /api/services': () => json([service]),
		'GET /api/services/demo.service/logs': () => json({ logs: 'ordinary entry\nERROR invalid config' }),
		'GET /api/projects': () => json([project]),
		'GET /api/projects/repair-app': () => json(project),
		'GET /api/projects/capabilities': () => json({ ai: true, workloads: true }),
		'GET /api/ai/status': () => json({ ...disconnected, connected: true, accountType: 'apiKey' })
	});
	await page.goto(origin + '/#processes');
	await button(page, 'Inspect demo.service').click();
	await visible(heading(page, 'demo.service'));
	for (const name of ['Fix with AI', 'Incidents', 'Monitoring']) {
		assert.equal(await page.getByRole('link', { name, exact: true }).count(), 0);
	}
	await page.getByLabel('Search service logs').fill('error');
	await visible(page.getByText('ERROR invalid config', { exact: true }));
	await button(page, 'Repair project with AI').click();
	const prompt = await page.getByRole('textbox', { name: 'What should Codex build or modify?' }).inputValue();
	assert.match(prompt, /demo\.service.*ERROR invalid config/);
	assert.doesNotMatch(prompt, /ordinary entry/);
	assert.equal(requests.some(({ key }) => key.startsWith('POST ')), false);
});

test('catalog repair displays both commands and waits for approval', async (t) => {
	const unit = { name: 'demo.service', kind: 'systemd', status: 'failed', manageable: true };
	const incident = { id: 'catalog', service: unit.name, status: 'active' };
	const { page, requests } = await dashboard(t, {
		'GET /api/services': () => json([unit]),
		'GET /api/incidents': () => json([incident]),
		'GET /api/services/demo.service/logs': () => json({ logs: 'invalid cache' }),
		'GET /api/ai/status': () => json({ ...disconnected, connected: true, accountType: 'apiKey' }),
		'GET /api/ai/models': () => json([]),
		'POST /api/incidents/catalog/recovery': () => json({
			id: 'plan', incidentId: 'catalog', service: unit.name, observedStatus: 'failed',
			action: 'repair', diagnosis: 'Invalid cache', expiresAt: new Date(Date.now() + 60000).toISOString(),
			repair: { command: ['/usr/local/bin/rebuild-cache', '--local'], check: ['/usr/local/bin/check-cache', '--local'] }
		}),
		'POST /api/incidents/catalog/recovery/plan/approve': () => json({
			status: 'verified', service: unit.name, observedStatus: 'active', verifiedAt: stamp
		})
	});
	await page.goto(origin + '/#processes');
	await button(page, 'Inspect demo.service').click();
	await button(page, 'Generate recovery plan').click();
	await visible(page.getByText('["/usr/local/bin/rebuild-cache","--local"]', { exact: true }));
	await visible(page.getByText('["/usr/local/bin/check-cache","--local"]', { exact: true }));
	assert.equal(requests.some(({ key }) => key.endsWith('/approve')), false);
	await button(page, 'Approve repair').click();
	await visible(page.getByText('Original fault check passed for', { exact: false }));
});

test('Podman worker repair previews fixed commands and waits for approval', async (t) => {
	const command = ['/usr/bin/systemctl', '--user', 'restart', 'oppsai-podman.service'];
	const check = ['/usr/bin/podman', '--remote', '--url', 'unix:///run/oppsai-deploy-engine/podman.sock', 'info', '--format', '{{.Host.Security.Rootless}}'];
	const { page, requests } = await dashboard(t, {
		'POST /api/recovery/podman-worker': () => json({ status: 'approval_required', id: 'worker-plan',
			expiresAt: new Date(Date.now() + 60000).toISOString(), command, check }),
		'POST /api/recovery/podman-worker/worker-plan/approve': () => json({ status: 'verified' })
	});
	await page.goto(origin + '/#process-repair');
	await button(page, 'Fix Podman worker').click();
	await visible(page.getByText(JSON.stringify(command), { exact: true }));
	await visible(page.getByText(JSON.stringify(check), { exact: true }));
	assert.equal(requests.some(({ key }) => key.endsWith('/approve')), false);
	await button(page, 'Approve worker repair').click();
	await visible(page.getByText('Verified recovery. The rootless Podman API is responding again.', { exact: true }));
	assert.deepEqual(JSON.parse(requests.find(({ key }) => key.endsWith('/approve')).body), { confirmed: true });
});

test('inspection-only Podman page offers worker repair without a conflicting warning', async (t) => {
	const { page, requests } = await dashboard(t, {
		'GET /api/services': () => json([{ name: 'podman-restart.service', kind: 'systemd', status: 'failed', manageable: false }]),
		'GET /api/ai/status': () => json({ ...disconnected, connected: true, accountType: 'apiKey' }),
		'POST /api/recovery/podman-worker': () => json({ status: 'healthy' })
	});
	await page.goto(origin + '/#processes');
	await button(page, 'Inspect podman-restart.service').click();
	await visible(heading(page, 'podman-restart.service'));
	assert.equal(await heading(page, 'Automatic repair unavailable').count(), 0);
	assert.equal(await heading(page, 'Diagnose with Codex').count(), 0);
	await button(page, 'Fix Podman worker').click();
	await visible(page.getByText('The rootless Podman worker passed its API check.', { exact: true }));
	assert.equal(requests.some(({ key }) => key.endsWith('/approve')), false);
});

test('universal Fix with AI runs RAG diagnosis, selects model and effort, and approves typed process recovery', async (t) => {
	let containerStatus = 'exited';
	const { page, requests } = await dashboard(t, {
		'GET /api/services': () => json([]),
		'GET /api/projects/inventory': () => json([
			{ name: 'api-container', kind: 'podman', status: containerStatus, pid: containerStatus === 'running' ? 5120 : 0, projectPath: 'api-app', ports: ['127.0.0.1:4100'] }
		]),
		'GET /api/ai/status': () => json({ ...disconnected, connected: true, accountType: 'apiKey' }),
		'GET /api/ai/models': () => json([{
			id: 'gpt-5-codex', model: 'gpt-5-codex', displayName: 'GPT-5 Codex', isDefault: true,
			defaultReasoningEffort: 'medium',
			supportedReasoningEfforts: [
				{ reasoningEffort: 'low', description: 'Quick' },
				{ reasoningEffort: 'high', description: 'Thorough' }
			]
		}]),
		'GET /api/recovery/process/rag': () => json({
			searchMode: 'hybrid-local', indexedDocs: 4, totalBytes: 2048, totalChunks: 2, truncated: false, query: 'port',
			chunks: [{ path: 'workload-logs.log', startLine: 1, endLine: 4, score: 0.91, snippet: 'ERROR EADDRINUSE port 8080' }],
			capabilities: { manageableSystemd: false, canStart: false, canRestart: false, canCatalog: false, canWorkerRepair: false, canWorkload: true, projectId: 'api-id' }
		}),
		'POST /api/recovery/process/diagnose': () => json({
			id: 'proc-plan-1', service: 'api-container', kind: 'podman', action: 'workload_restart', executable: true,
			observedStatus: 'exited', diagnosis: 'Container exited after port bind conflict.',
			risk: 'Restarts the container and verifies HTTP health.',
			commands: ['oppsai workload restart api-id'], checkCommand: 'HTTP health verification on project container',
			expiresAt: new Date(Date.now() + 60000).toISOString(), searchMode: 'hybrid-local', projectId: 'api-id',
			ragChunks: [{ path: 'workload-logs.log', startLine: 1, endLine: 4, score: 0.91, snippet: 'ERROR EADDRINUSE port 8080' }]
		}),
		'POST /api/recovery/process/proc-plan-1/approve': () => {
			containerStatus = 'running';
			return json({ status: 'verified', service: 'api-container', observedStatus: 'running', verifiedAt: stamp, liveUrl: 'https://static.example.test/p/api-id/' });
		}
	});

	await page.goto(origin + '/#processes');
	await button(page, 'Inspect api-container').click();
	await visible(heading(page, 'api-container'));
	await visible(page.getByText('hybrid-local', { exact: true }));
	await page.getByLabel('Search process RAG evidence').fill('port');
	await button(page, 'Search RAG context').click();
	await page.getByLabel('Reasoning effort').selectOption('high');
	await page.getByLabel('What should Codex diagnose or fix? (optional)').fill('Restart failing API container');
	await button(page, 'Run diagnosis').click();
	await visible(page.getByText('Container exited after port bind conflict.', { exact: true }));
	await visible(page.getByText('oppsai workload restart api-id', { exact: true }));
	const diagReq = JSON.parse(requests.find(({ key }) => key === 'POST /api/recovery/process/diagnose').body);
	assert.equal(diagReq.model, 'gpt-5-codex');
	assert.equal(diagReq.effort, 'high');
	assert.equal(diagReq.query, 'port');
	await button(page, 'Approve & Run Fix').click();
	await visible(page.getByText(/Fix applied and verified for/));
	assert.equal(containerStatus, 'running');
});
