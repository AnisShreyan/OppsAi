<script lang="ts">
	import { onDestroy, untrack, type Snippet } from 'svelte';
	import { FileCode, Sparkles } from '@lucide/svelte';
	import { api, errorMessage, request as fetchAPI, type Project } from '../api';
	import Button from './ui/button.svelte';
	import Dialog from './ui/dialog.svelte';

	let {
		initialBrief,
		methodsBar,
		open,
		onclose,
		oncreated
	}: {
		initialBrief: string;
		methodsBar: Snippet<[boolean]>;
		open: boolean;
		onclose: () => void;
		oncreated: (project: Project) => void;
	} = $props();
	type Kind = 'container' | 'static' | 'stack' | 'compose';
	type File = { path: string; content: string };
	let kind = $state<Kind>('container');
	let brief = $state(untrack(() => initialBrief));
	let name = $state('');
	let path = $state('');
	let result = $state<File[]>();
	let selected = $state(0);
	let error = $state('');
	let busy = $state<'generating' | 'saving'>();
	let request: AbortController | undefined;
	const directoryPattern = /^[a-zA-Z0-9][a-zA-Z0-9._\-]{0,63}$/.source;

	onDestroy(() => request?.abort());

	async function generate() {
		if (busy) return;
		error = '';
		busy = 'generating';
		const controller = new AbortController();
		request = controller;
		let jobPath: string | undefined;
		try {
			const started = await api<{ id: string }>('/projects/draft/jobs', 'POST', { kind, brief }, controller.signal);
			jobPath = '/projects/draft/jobs/' + encodeURIComponent(started.id);
			const signal = controller.signal;
			while (!signal.aborted) {
				const response = await fetchAPI(jobPath, { signal });
				if (response.status !== 202) {
					const draft: { files: File[] } = await response.json();
					if (!draft?.files?.length) throw new Error('Codex returned no files for review.');
					result = draft.files;
					selected = 0;
					break;
				}
				await new Promise<void>((resolve) => {
					function next() {
						clearTimeout(timer);
						signal.removeEventListener('abort', next);
						resolve();
					}
					const timer = setTimeout(next, 1500);
					signal.addEventListener('abort', next, { once: true });
					if (signal.aborted) next();
				});
			}
		} catch (cause) {
			if (!controller.signal.aborted) error = errorMessage(cause);
		} finally {
			if (jobPath) void fetchAPI(jobPath, { method: 'DELETE', keepalive: true }).catch(() => {});
			request = undefined;
			busy = undefined;
		}
	}

	async function save() {
		if (busy || !result) return;
		busy = 'saving';
		error = '';
		try {
			const project = await api<Project>('/projects/draft/save', 'POST', { name, path, kind, files: result });
			oncreated(project);
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			busy = undefined;
		}
	}
</script>

<Dialog {open} title={result ? 'Review project files' : 'New project'} {onclose} locked={!!busy}>
	<form
		class="form"
		onsubmit={(event) => {
			event.preventDefault();
			void (result ? save() : generate());
		}}
	>
		{#if !result}
			{@render methodsBar(!!busy)}
			<label>
				Project type
				<select bind:value={kind} disabled={!!busy}>
					<option value="container">Web app or API</option>
					<option value="static">Static website</option>
					<option value="stack">Managed multi-service app</option>
					<option value="compose">Docker Compose source</option>
				</select>
			</label>
			{#if kind === 'compose'}
				<p class="muted">
					Generate application code and a Compose file for review. Compose startup requires a separate runtime.
				</p>
			{:else if kind === 'stack'}
				<p class="muted">
					Run the app and up to three companion containers together through Deployment. Release data is ephemeral.
				</p>
			{:else}
				<p class="muted">
					Review the generated files before saving. Publish from the Deployment tab when the host supports it.
				</p>
			{/if}
			<label>
				What should the project do?
				<textarea
					bind:value={brief}
					rows="5"
					required
					maxlength="8000"
					disabled={!!busy}
					placeholder="Describe your project and how it should work…"></textarea>
			</label>
		{:else}
			<label>
				Generated files ({result.length})
				<select bind:value={selected}>
					{#each result as file, index (file.path)}
						<option value={index}>{file.path}</option>
					{/each}
				</select>
			</label>
			{#if result[selected]}
				<textarea
					class="project-source mono"
					rows="10"
					readonly
					aria-label={result[selected].path}
					value={result[selected].content}></textarea>
			{/if}
			<label>Project name <input bind:value={name} required maxlength="100" disabled={!!busy} /></label>
			<label>
				Project directory <input
					bind:value={path}
					required
					maxlength="64"
					pattern={directoryPattern}
					placeholder="my-project"
					disabled={!!busy}
				/>
			</label>
		{/if}
		{#if busy === 'generating'}<p class="support-note" role="status">Codex is generating the project files…</p>{/if}
		{#if error}<p class="inline-error" role="alert">{error}</p>{/if}
		<div class="actions">
			{#if busy === 'generating'}
				<Button onclick={() => request?.abort()}>Cancel generation</Button>
			{:else if result}
				<Button
					onclick={() => {
						result = undefined;
						error = '';
					}}
					disabled={!!busy}
				>
					Edit brief
				</Button>
			{:else}
				<Button onclick={onclose}>Cancel</Button>
			{/if}
			<Button type="submit" variant="primary" disabled={!!busy}>
				{#if result}<FileCode size={16} />{busy ? 'Saving…' : 'Save project'}
				{:else}<Sparkles size={16} />{busy ? 'Generating…' : 'Generate draft'}{/if}
			</Button>
		</div>
	</form>
</Dialog>
