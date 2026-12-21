<script lang="ts">
	import { ExternalLink } from '@lucide/svelte';
	import { api, errorMessage, request, safeLiveURL } from '../api';
	import Dialog from './ui/dialog.svelte';
	import Button from './ui/button.svelte';

	type Configuration = { runtime: string; port: number; healthPath: string };
	type Release = { active: string; previous: string; running: boolean; verified: boolean; port?: number; url?: string };
	type Action = 'deploy' | 'rollback' | 'start' | 'stop' | 'restart';

	let { environment, projectId, queueDeployment, deploymentPending = false, onrelease, onfix }: {
		environment: boolean;
		projectId: string | number;
		queueDeployment?: () => Promise<void>;
		deploymentPending?: boolean;
		onfix: (symptom: string) => void; onrelease?: () => void;
	} = $props();
	const root = $derived('/projects/' + encodeURIComponent(projectId));
	const endpoint = $derived(root + '/deployment');
	const confirmation: Record<Action, string> = {
		deploy: 'Build and activate a release from the current project files?',
		rollback: 'Reactivate the previous release and its saved environment?',
		start: 'Start the active release?',
		stop: 'Stop the active release?',
		restart: 'Restart the active release?'
	};
	let configuration = $state<Configuration>();
	let savedConfiguration = $state<Configuration>();
	const unsavedConfiguration = $derived(
		configuration?.runtime !== savedConfiguration?.runtime ||
			configuration?.port !== savedConfiguration?.port ||
			configuration?.healthPath !== savedConfiguration?.healthPath
	);
	let release = $state<Release>();
	const releaseUrl = $derived(
		release?.running
			? safeLiveURL(release.url, projectId)
			: undefined
	);
	let names = $state<string[]>([]);
	let key = $state('');
	let value = $state('');
	let logs = $state<string>();
	let loading = $state(false);
	let busy = $state<Action>();
	let pending = $state<Action>();
	let removing = $state<string>();
	let saving = $state(false);
	let cancelRequested = $state(false);
	let message = $state('');
	let error = $state('');
	let failedAction = $state<Action>();

	$effect(() => {
		const path = root;
		void load(path);
	});

	async function load(path: string) {
		loading = true;
		error = '';
		try {
			const [settings, environment, status] = await Promise.all([
				api<Configuration>(path + '/configuration'),
				api<{ names: string[] }>(path + '/environment'),
				api<Release>(path + '/deployment')
			]);
			if (path !== root) return;
			configuration = settings;
			savedConfiguration = { ...settings };
			names = environment.names;
			release = status;
		} catch (cause) {
			if (path === root) error = errorMessage(cause);
		} finally {
			if (path === root) loading = false;
		}
	}

	async function configure(event: SubmitEvent) {
		event.preventDefault();
		if (saving || busy) return;
		saving = true;
		error = '';
		message = '';
		try {
			configuration = await api<Configuration>(root + '/configuration', 'PUT', configuration);
			savedConfiguration = { ...configuration };
			message = 'Deployment configuration saved.';
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			saving = false;
		}
	}

	async function changeEnvironment(event?: SubmitEvent, remove?: string) {
		event?.preventDefault();
		if (saving || busy) return;
		saving = true;
		error = '';
		message = '';
		try {
			const result = await api<{ names: string[] }>(
				root + '/environment',
				'PATCH',
				remove ? { remove: [remove] } : { set: { [key]: value } }
			);
			names = result.names;
			if (!remove) {
				key = '';
				value = '';
			}
			message = 'Environment saved for the next deployment.';
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			saving = false;
		}
	}

	async function run(action: Action) {
		if (action === 'deploy' && queueDeployment) {
			pending = undefined;
			await queueDeployment();
			return;
		}
		if (busy || saving || loading || (action === 'deploy' && unsavedConfiguration)) return;
		busy = action;
		pending = undefined;
		cancelRequested = false;
		message = '';
		error = '';
		failedAction = undefined;
		try {
			release = await api<Release>(endpoint, 'POST', { action });
			onrelease?.();
		} catch (cause) {
			error = errorMessage(cause);
			failedAction = action;
			release = await api<Release>(endpoint).catch(() => release);
			onrelease?.();
		} finally {
			busy = undefined;
		}
	}

	async function cancel() {
		try {
			await request(endpoint + '/cancel', { method: 'POST' });
			cancelRequested = true;
		} catch (cause) {
			error = errorMessage(cause);
		}
	}

	async function loadLogs() {
		try {
			logs = (await api<{ logs: string }>(endpoint + '/logs')).logs;
		} catch (cause) {
			error = errorMessage(cause);
		}
	}
</script>

{#if error && failedAction}<Button onclick={() => onfix('The workload operation failed (' + failedAction + ')')}>Fix with AI</Button>{/if}

{#if error}<p class="inline-error" role="alert">{error}</p>{/if}
{#if message}<p class="inline-notice" role="status">{message}</p>{/if}
{#if loading}<p role="status">Loading deployment…</p>{/if}

{#if configuration && !environment}
	<div class="layout">
		<form class="card form" onsubmit={configure}>
			<h3>Deployment configuration</h3>
			<label>
				Runtime
				<select disabled={saving || !!busy} bind:value={configuration.runtime} required>
					<option value="">Select runtime</option>
					<option value="node">Node.js</option>
					<option value="go">Go</option>
					<option value="python">Python</option>
					<option value="rust">Rust</option>
					<option value="php">PHP</option>
					<option value="docker">Dockerfile</option>
					<option value="stack">Multi-service stack</option>
				</select>
			</label>
			{#if configuration.runtime === 'stack'}
				<p class="muted">
					Deploys the main app and companion services in one pod. Services share localhost and release data is ephemeral.
				</p>
			{/if}
			<label>
				Container port <input
					type="number"
					min="1024"
					max="65535"
					disabled={saving || !!busy}
					bind:value={configuration.port}
					required
				/>
			</label>
			<label>HTTP health path <input disabled={saving || !!busy} bind:value={configuration.healthPath} required /></label>
			<Button type="submit" disabled={saving || loading || !!busy}>Save configuration</Button>
		</form>

		{#if release}
			<section class="card stack">
				<h3>Releases</h3>
				<dl class="detail-list">
					<div>
						<dt>Active release</dt>
						<dd>{release.active || 'None'}</dd>
					</div>
					<div>
						<dt>Previous release</dt>
						<dd>{release.previous || 'None'}</dd>
					</div>
					<div>
						<dt>Health</dt>
						<dd>{release.verified ? 'Verified' : release.running ? 'Unverified' : 'Stopped'}</dd>
					</div>
					{#if releaseUrl}
						<div>
							<dt>Live URL</dt>
							<dd>
								<a class="button button-outline" href={releaseUrl} target="_blank" rel="noopener noreferrer">
									Open site <ExternalLink size={14} />
								</a>
							</dd>
						</div>
					{/if}
				</dl>
				<div class="actions">
					<Button
						variant="primary"
						onclick={() => (pending = 'deploy')}
						disabled={saving || loading || !!busy || deploymentPending || !configuration?.runtime || unsavedConfiguration}
					>
						Deploy
					</Button>
					<Button onclick={() => (pending = 'rollback')} disabled={saving || loading || !!busy || !release.previous}>
						Roll back
					</Button>
					<Button
						onclick={() => (pending = 'start')}
						disabled={saving || loading || !!busy || !release.active || release.running}
					>
						Start
					</Button>
					<Button onclick={() => (pending = 'stop')} disabled={saving || loading || !!busy || !release.running}>Stop</Button>
					<Button onclick={() => (pending = 'restart')} disabled={saving || loading || !!busy || !release.running}>
						Restart
					</Button>
					<Button onclick={() => load(root)} disabled={saving || loading || !!busy}>Refresh</Button>
					<Button onclick={loadLogs}>Load logs</Button>
					{#if busy}<Button onclick={cancel} disabled={cancelRequested}>
							{cancelRequested ? 'Cancellation requested' : 'Cancel operation'}
						</Button>{/if}
				</div>
			</section>
		{/if}
	</div>
	{#if logs !== undefined}
		<pre class="logs section">{logs || 'No build or application logs yet.'}</pre>
	{/if}
{:else if configuration}
	<form class="card form" onsubmit={(event) => changeEnvironment(event)}>
		<h3>Environment variables</h3>
		<p>Only names are visible after saving. Changes apply to the next deployment. OppsAi assigns PORT.</p>
		<label>
			Variable name <input disabled={saving || !!busy} bind:value={key} pattern={`[A-Za-z_][A-Za-z0-9_]{0,63}`} required />
		</label>
		<label>Value <input type="password" disabled={saving || !!busy} bind:value autocomplete="off" /></label>
		<Button type="submit" variant="primary" disabled={saving || loading || !!busy}>Save variable</Button>
		{#each names as name (name)}
			<div class="bar">
				<code>{name}</code><Button disabled={saving || loading || !!busy} onclick={() => (removing = name)}>Remove</Button>
			</div>
		{/each}
	</form>
{/if}

<Dialog open={!!pending} title="Confirm deployment operation" onclose={() => (pending = undefined)}>
	{#if pending}
		<p>{confirmation[pending]}</p>
		<dl class="detail-list">
			<div>
				<dt>Active release</dt>
				<dd>{release?.active || 'None'}</dd>
			</div>
			{#if pending === 'rollback'}<div>
					<dt>Restore</dt>
					<dd>{release?.previous}</dd>
				</div>{/if}
			{#if pending === 'deploy'}<div>
					<dt>HTTP health path</dt>
					<dd>{configuration?.healthPath}</dd>
				</div>{/if}
		</dl>
		<div class="actions">
			<Button onclick={() => (pending = undefined)}>Go back</Button>
			<Button variant="primary" onclick={() => pending && run(pending)}>Confirm</Button>
		</div>
	{/if}
</Dialog>
<Dialog open={!!removing} title="Remove variable?" onclose={() => (removing = undefined)}>
	<p>Remove {removing} from the next deployment?</p>
	<div class="actions">
		<Button onclick={() => (removing = undefined)}>Cancel</Button>
		<Button
			variant="danger"
			onclick={() => {
				if (removing) void changeEnvironment(undefined, removing);
				removing = undefined;
			}}
		>
			Remove
		</Button>
	</div>
</Dialog>
