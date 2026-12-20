<script lang="ts">
	import { api, errorMessage, request } from '../api';
	import Button from './ui/button.svelte';

	type Configuration = { runtime: string; port: number; healthPath: string };
	type Release = { active: string; previous: string; running: boolean; verified: boolean; port?: number };
	type Action = 'deploy' | 'rollback' | 'start' | 'stop' | 'restart';

	let { projectId }: { projectId: string | number } = $props();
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
	const unsavedConfiguration = $derived(configuration?.runtime !== savedConfiguration?.runtime ||
		configuration?.port !== savedConfiguration?.port || configuration?.healthPath !== savedConfiguration?.healthPath);
	let release = $state<Release>();
	let names = $state<string[]>([]);
	let key = $state('');
	let value = $state('');
	let logs = $state<string>();
	let loading = $state(false);
	let busy = $state<Action>();
	let pending = $state<Action>();
	let cancelRequested = $state(false);
	let message = $state('');
	let error = $state('');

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
		error = '';
		message = '';
		try {
			configuration = await api<Configuration>(root + '/configuration', 'PUT', configuration);
			savedConfiguration = { ...configuration };
			message = 'Deployment configuration saved.';
		} catch (cause) {
			error = errorMessage(cause);
		}
	}

	async function changeEnvironment(event?: SubmitEvent, remove?: string) {
		event?.preventDefault();
		error = '';
		message = '';
		try {
			const result = await api<{ names: string[] }>(root + '/environment', 'PATCH',
				remove ? { remove: [remove] } : { set: { [key]: value } });
			names = result.names;
			if (!remove) {
				key = '';
				value = '';
			}
			message = 'Environment saved for the next deployment.';
		} catch (cause) {
			error = errorMessage(cause);
		}
	}

	async function run(action: Action) {
		busy = action;
		pending = undefined;
		cancelRequested = false;
		message = '';
		error = '';
		try {
			release = await api<Release>(endpoint, 'POST', { action });
		} catch (cause) {
			error = errorMessage(cause);
			release = await api<Release>(endpoint).catch(() => release);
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

{#if error}<p class="inline-error" role="alert">{error}</p>{/if}
{#if message}<p role="status">{message}</p>{/if}
{#if loading}<p role="status">Loading deployment…</p>{/if}

{#if configuration}
	<form class="panel workload-form" onsubmit={configure}>
		<label>Runtime
			<select bind:value={configuration.runtime} required>
				<option value="">Select runtime</option>
				<option value="node">Node.js</option>
				<option value="go">Go</option>
				<option value="python">Python</option>
				<option value="docker">Dockerfile</option>
				<option value="stack">Multi-service stack</option>
			</select>
		</label>
		{#if configuration.runtime === 'stack'}
			<p class="muted">Deploys the main app and companion services in one pod. Services share localhost and release data is ephemeral.</p>
		{/if}
		<label>Container port <input type="number" min="1024" max="65535" bind:value={configuration.port} required /></label>
		<label>HTTP health path <input bind:value={configuration.healthPath} required /></label>
		<Button type="submit" disabled={!!busy}>Save configuration</Button>
	</form>

	<form class="panel workload-form" onsubmit={changeEnvironment}>
		<label>Variable name <input bind:value={key} pattern={`[A-Za-z_][A-Za-z0-9_]{0,63}`} required /></label>
		<label>Value <input type="password" bind:value={value} autocomplete="off" /></label>
		<Button type="submit" disabled={!!busy}>Save variable</Button>
		{#each names as name (name)}
			<div class="variable"><code>{name}</code><Button disabled={!!busy} onclick={() => changeEnvironment(undefined, name)}>Remove</Button></div>
		{/each}
	</form>
{/if}

{#if release}
	<dl class="panel detail-list">
		<div><dt>Active release</dt><dd>{release.active || 'None'}</dd></div>
		<div><dt>Previous release</dt><dd>{release.previous || 'None'}</dd></div>
		<div><dt>Health</dt><dd>{release.verified ? 'Verified' : release.running ? 'Unverified' : 'Stopped'}</dd></div>
	</dl>
	<div class="workload-actions">
		<Button variant="primary" onclick={() => pending = 'deploy'} disabled={!!busy || !configuration?.runtime || unsavedConfiguration}>Deploy</Button>
		<Button onclick={() => pending = 'rollback'} disabled={!!busy || !release.previous}>Roll back</Button>
		<Button onclick={() => pending = 'start'} disabled={!!busy || !release.active || release.running}>Start</Button>
		<Button onclick={() => pending = 'stop'} disabled={!!busy || !release.running}>Stop</Button>
		<Button onclick={() => pending = 'restart'} disabled={!!busy || !release.running}>Restart</Button>
		<Button onclick={() => load(root)} disabled={!!busy || loading}>Refresh</Button>
		<Button onclick={loadLogs}>Load logs</Button>
		{#if busy}<Button onclick={cancel} disabled={cancelRequested}>{cancelRequested ? 'Cancellation requested' : 'Cancel operation'}</Button>{/if}
	</div>
	{#if pending}
		<div role="group" aria-label="Confirm deployment operation">
			<p>{confirmation[pending]}</p>
			<Button onclick={() => pending = undefined}>Go back</Button>
			<Button variant="primary" onclick={() => pending && run(pending)}>Confirm</Button>
		</div>
	{/if}
{/if}
{#if logs !== undefined}
	<pre class="panel">{logs || 'No build or application logs yet.'}</pre>
{/if}

<style>
	.workload-form { display: grid; gap: .75rem; padding: 1rem; margin-block: .75rem; }
	.workload-form label { display: grid; gap: .25rem; }
	.workload-actions, .variable { display: flex; flex-wrap: wrap; gap: .5rem; align-items: center; }
	pre { overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; padding: 1rem; max-height: 24rem; }
</style>
