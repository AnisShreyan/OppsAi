<script lang="ts">
	import { onMount } from 'svelte';
	import { ExternalLink, RefreshCw, RotateCcw, Upload } from '@lucide/svelte';
	import { api, errorMessage, safeLiveURL } from '../api';
	import Button from './ui/button.svelte';
	import Dialog from './ui/dialog.svelte';
	import State from './state.svelte';

	let { projectId, publicHosting, onrelease, onfix }: { projectId: string | number; publicHosting: boolean; onfix: (symptom: string) => void; onrelease?: () => void } = $props();
	type Deployment = { active?: string; previous?: string; url?: string; previewUrl?: string };
	type Action = 'deploy' | 'rollback';
	let deployment = $state<Deployment>();
	let loading = $state(true);
	let busy = $state<Action>();
	let confirming = $state<Action>();
	let error = $state('');
	let failedAction = $state<Action>();
	let notice = $state('');
	let originHost = $state('');
	let originHostname = $state('');
	const endpoint = $derived('/projects/' + encodeURIComponent(projectId) + '/deployment');
	const previewURL = $derived(deployment?.previewUrl === '/api' + endpoint + '/preview/' ? deployment.previewUrl : undefined);
	const publishedURL = $derived(trustedURL(deployment?.url, originHost, originHostname, projectId));

	function trustedURL(
		value: string | undefined,
		dashboardHost: string,
		dashboardHostname: string,
		id: string | number
	) {
		const safe = safeLiveURL(value, id, { host: dashboardHost, hostname: dashboardHostname });
		if (!safe) return;
		try {
			const url = new URL(safe);
			if (!url.search && !url.hash && url.pathname === '/p/' + encodeURIComponent(id) + '/') {
				return url.href;
			}
		} catch {
			// Status can be shown without a safe published link.
		}
	}

	async function load() {
		loading = true;
		error = '';
		notice = '';
		try {
			deployment = await api<Deployment>(endpoint);
		} catch (cause) {
			error = errorMessage(cause);
			deployment = undefined;
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		originHost = window.location.host;
		originHostname = window.location.hostname;
		void load();
	});

	async function execute(action: Action) {
		if (busy || loading || !deployment || action !== confirming || (action === 'rollback' && !deployment.previous)) return;
		busy = action;
		error = '';
		failedAction = undefined;
		notice = '';
		confirming = undefined;
		try {
			deployment = await api<Deployment>(endpoint, 'POST', { action });
			if (!deployment.active) throw new Error('The server did not confirm an active deployment.');
			onrelease?.();
			notice = action === 'deploy'
				? (deployment.url ? 'Static snapshot published.' : 'Private snapshot ready.')
				: 'Previous snapshot restored.';
		} catch (cause) {
			error = errorMessage(cause);
			failedAction = action;
			deployment = undefined;
		} finally {
			busy = undefined;
		}
	}
</script>

{#if error && failedAction}<Button onclick={() => onfix('The static snapshot operation failed (' + failedAction + ')')}>Fix with AI</Button>{/if}

{#if !publicHosting}
	<p class="support-note">Snapshots are available as signed-in previews with scripts disabled. Enable HTTPS project hosting on the VPS to publish a live URL. <a href="https://github.com/AnisShreyan/OppsAi/blob/main/docs/install.md#publish-static-projects-through-an-existing-https-proxy" target="_blank" rel="noopener noreferrer">Static hosting setup</a></p>
{/if}

<div class="toolbar">
	<Button class="icon-button" aria-label="Refresh deployment" onclick={load} disabled={loading || !!busy}><RefreshCw size={16} /></Button>
	<div class="actions push">
		<Button onclick={() => confirming = 'rollback'} disabled={loading || !!busy || !deployment?.previous}><RotateCcw size={16} /> Roll back</Button>
		<Button variant="primary" onclick={() => confirming = 'deploy'} disabled={loading || !!busy || !deployment}><Upload size={16} /> Deploy snapshot</Button>
	</div>
</div>
{#if busy}<p class="inline-notice" role="status">{busy === 'deploy' ? 'Publishing a static snapshot…' : 'Restoring the previous snapshot…'}</p>{/if}
{#if notice}<p class="inline-notice" role="status">{notice}</p>{/if}
<State {loading} {error} empty={deployment && !deployment.active ? 'No static snapshot has been published.' : undefined} retry={load} />

{#if !loading && deployment?.active}
	<dl class="detail-list panel detail-panel">
		<div><dt>Active snapshot</dt><dd class="mono">{deployment.active}</dd></div>
		<div><dt>Previous snapshot</dt><dd class="mono">{deployment.previous || '—'}</dd></div>
		{#if previewURL}
			<div>
				<dt>Private preview</dt>
				<dd><a class="button button-outline" href={previewURL} target="_blank" rel="noopener noreferrer">Open preview <ExternalLink size={14} /></a></dd>
			</div>
		{/if}
		{#if publishedURL}
			<div>
				<dt>Published URL</dt>
				<dd><a class="button button-outline" href={publishedURL} target="_blank" rel="noopener noreferrer">Open site <ExternalLink size={14} /></a></dd>
			</div>
		{/if}
	</dl>
{/if}

<Dialog open={!!confirming} title={confirming === 'rollback' ? 'Roll back deployment' : 'Deploy snapshot'} onclose={() => confirming = undefined}>
	<p>{confirming === 'rollback' ? 'Restore the previous active snapshot?' : publicHosting ? 'Publish the current static files to the live site?' : 'Create a private snapshot of the current static files?'}</p>
	<div class="actions">
		<Button class="push" onclick={() => confirming = undefined}>Cancel</Button>
		<Button variant="primary" onclick={() => confirming && execute(confirming)}>{confirming === 'rollback' ? 'Confirm rollback' : 'Start deployment'}</Button>
	</div>
</Dialog>
