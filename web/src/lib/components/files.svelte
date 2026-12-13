<script lang="ts">
	import { onMount } from 'svelte';
	import { ArrowUp, Download, File, Folder, FolderPlus, Plus, RefreshCw, Sparkles, Upload } from '@lucide/svelte';
	import { APIError, api, errorMessage, formatBytes, formatDate, pathParam, request, type Entry } from '../api';
	import State from './state.svelte';
	import Button from './ui/button.svelte';
	import Dialog from './ui/dialog.svelte';

	let { initialPath = '.', onassist, ondirty }: {
		initialPath?: string;
		onassist: (prompt: string) => void;
		ondirty: (dirty: boolean) => void;
	} = $props();
	let path = $state('.');
	let listed = $state(false);
	let directoryInput = $state('.');
	let entries = $state<Entry[]>([]);
	let loading = $state(true);
	let error = $state('');
	let notice = $state('');
	let showHidden = $state(false);
	let fileInput = $state<HTMLInputElement>();
	let operation = $state<{ action: string; entry?: Entry }>();
	let destination = $state('');
	let mode = $state('');
	let opError = $state('');
	let operationUnavailable = $state('');
	let writeUnavailable = $state('');
	let busy = $state(false);
	let requestID = 0;
	let edited = $state<{ entry: Entry; original: string; text: string }>();
	let visibleEntries = $derived(entries.filter((entry) => showHidden || !entry.name.startsWith('.')));
	const directoryReady = $derived(listed && !loading);
	const dirty = $derived(edited !== undefined && edited.text !== edited.original);
	const maxEditorBytes = 1024 * 1024;

	$effect(() => { ondirty(dirty); });

	function join(name: string) {
		return path === '.' ? name : path + '/' + name;
	}

	async function load(next = path, clearNotice = true) {
		const id = ++requestID;
		path = next || '.';
		directoryInput = path;
		listed = false;
		loading = true;
		error = '';
		if (clearNotice) notice = '';
		try {
			const result = await api<Entry[]>('/files' + pathParam(path));
			if (id !== requestID) return;
			entries = result ?? [];
			listed = true;
		} catch (cause) {
			if (id === requestID) error = errorMessage(cause);
		} finally {
			if (id === requestID) loading = false;
		}
	}

	onMount(() => { void load(initialPath); });

	async function open(entry: Entry) {
		if (!directoryReady || busy) return;
		if (entry.type === 'directory') return load(entry.path);
		if (entry.type !== 'file' || entry.size > maxEditorBytes) {
			error = 'The editor supports regular text files up to 1 MiB.';
			return;
		}
		error = '';
		notice = '';
		busy = true;
		try {
			const response = await request('/files/content' + pathParam(entry.path));
			const reader = response.body?.getReader();
			if (!reader) throw new Error('No file content was returned.');
			const decoder = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true });
			let bytes = 0;
			let content = '';
			try {
				while (true) {
					const { value, done } = await reader.read();
					if (done) break;
					bytes += value.byteLength;
					if (bytes > maxEditorBytes) throw new Error('The file exceeds the 1 MiB editor limit.');
					content += decoder.decode(value, { stream: true });
				}
				content += decoder.decode();
			} finally {
				await reader.cancel().catch(() => {});
			}
			if (content.includes('\0')) throw new Error('This file contains binary data.');
			edited = { entry, original: content, text: content };
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			busy = false;
		}
	}

	async function save() {
		if (!edited || !dirty || busy || writeUnavailable) return;
		const current = edited;
		const content = current.text;
		if (new Blob([content]).size > maxEditorBytes) {
			error = 'The file exceeds the 1 MiB editor limit.';
			return;
		}
		busy = true;
		error = '';
		notice = '';
		try {
			await request('/files/content' + pathParam(current.entry.path), {
				method: 'PUT', headers: { 'Content-Type': 'application/octet-stream' }, body: content
			});
			current.original = content;
			notice = 'File saved.';
		} catch (cause) {
			error = errorMessage(cause);
			if (cause instanceof APIError && cause.status === 501) writeUnavailable = error;
		} finally {
			busy = false;
		}
	}

	function closeEditor() {
		if (dirty && !window.confirm('Discard unsaved changes?')) return;
		edited = undefined;
		error = '';
		notice = '';
		void load();
	}

	async function upload(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		if (!file || !directoryReady || busy || writeUnavailable) return;
		error = '';
		notice = '';
		busy = true;
		try {
			if (entries.some((entry) => entry.name === file.name) && !window.confirm('Replace ' + file.name + '?')) return;
			await request('/files/content' + pathParam(join(file.name)), {
				method: 'PUT', headers: { 'Content-Type': 'application/octet-stream' }, body: file
			});
			notice = 'Upload complete.';
			await load(path, false);
		} catch (cause) {
			error = errorMessage(cause);
			if (cause instanceof APIError && cause.status === 501) writeUnavailable = error;
		} finally {
			busy = false;
			input.value = '';
		}
	}

	const operations: Record<string, string> = { mkdir: 'New folder', create: 'New file', rename: 'Rename', move: 'Move', copy: 'Copy', delete: 'Delete', chmod: 'Change permissions' };
	const completed: Record<string, string> = { mkdir: 'Folder created.', create: 'File created.', rename: 'Renamed.', move: 'Moved.', copy: 'Copied.', delete: 'Deleted.', chmod: 'Permissions updated.' };

	function select(action: string, entry?: Entry) {
		if (!directoryReady || busy || operationUnavailable) return;
		operation = { action, entry };
		destination = action === 'rename' ? entry?.name ?? '' : '';
		mode = '';
		opError = '';
	}

	async function execute() {
		if (!operation || !directoryReady || busy || operationUnavailable) return;
		const { action, entry } = operation;
		busy = true;
		opError = '';
		try {
			const name = destination;
			if (['mkdir', 'create', 'rename'].includes(action) && (!name || name.includes('/') || name === '.' || name === '..')) {
				throw new Error('Enter a single file or folder name.');
			}
			await api('/files/operations', 'POST', {
				action,
				path: entry?.path ?? join(name),
				...(action === 'rename' ? { destination: join(name) } : {}),
				...(['copy', 'move'].includes(action) ? { destination: name } : {}),
				...(action === 'chmod' ? { mode } : {})
			});
			operation = undefined;
			notice = completed[action];
			await load(path, false);
		} catch (cause) {
			opError = errorMessage(cause);
			if (cause instanceof APIError && cause.status === 501) operationUnavailable = opError;
		} finally {
			busy = false;
		}
	}
</script>

{#if edited}
	<div class="toolbar">
		<Button variant="ghost" onclick={closeEditor} disabled={busy}>Back to files</Button>
		<strong class="mono path-label">{edited.entry.path}</strong>
		<div class="actions push">
			<Button onclick={() => onassist('Help me review and edit the file at ' + edited?.entry.path + '. Ask me for any required file contents.')}>
				<Sparkles size={15} /> Edit with AI
			</Button>
			<Button variant="primary" onclick={save} disabled={busy || !dirty || !!writeUnavailable}>{busy ? 'Saving…' : 'Save file'}</Button>
		</div>
	</div>
	{#if error || writeUnavailable}<p class="inline-error" role="alert">{error || writeUnavailable}</p>{/if}
	{#if notice}<p class="inline-notice" role="status">{notice}</p>{/if}
	{#key edited.entry.path}
		{#await import('./editor.svelte')}
			<State loading />
		{:then { default: Editor }}
			<Editor value={edited.text} filename={edited.entry.name} onedit={(text) => { if (edited) edited.text = text; }} />
		{:catch}
			<State error="The editor could not be loaded. Reload the dashboard to try again." />
		{/await}
	{/key}
{:else}
	<div class="toolbar">
		<Button class="icon-button" aria-label="Parent directory" onclick={() => load(path.includes('/') ? path.slice(0, path.lastIndexOf('/')) : '.')} disabled={path === '.' || busy}>
			<ArrowUp size={17} />
		</Button>
		<form class="path-form" onsubmit={(event) => { event.preventDefault(); void load(directoryInput); }}>
			<input aria-label="Workspace-relative directory" class="mono" bind:value={directoryInput} disabled={busy} />
		</form>
		<Button class="icon-button" aria-label="Refresh directory" onclick={() => load()} disabled={loading || busy}><RefreshCw size={16} /></Button>
		<div class="actions push">
			<Button onclick={() => select('mkdir')} disabled={busy || !directoryReady || !!operationUnavailable}><FolderPlus size={16} /> New folder</Button>
			<Button onclick={() => select('create')} disabled={busy || !directoryReady || !!operationUnavailable}><Plus size={16} /> New file</Button>
			<Button variant="primary" onclick={() => fileInput?.click()} disabled={busy || !directoryReady || !!writeUnavailable}><Upload size={16} /> Upload</Button>
			<input bind:this={fileInput} type="file" onchange={upload} hidden />
		</div>
	</div>
	<div class="toolbar"><label class="inline-label"><input type="checkbox" bind:checked={showHidden} /> Show hidden files</label></div>
	{#if notice}<p class="inline-notice" role="status">{notice}</p>{/if}
	{#if operationUnavailable}<p class="support-note" role="status">{operationUnavailable}</p>{/if}
	{#if writeUnavailable}<p class="support-note" role="status">{writeUnavailable}</p>{/if}
	<State {loading} error={listed ? undefined : error} empty={!visibleEntries.length ? (entries.length ? 'No visible files. Enable Show hidden files to see them.' : 'No files in this directory.') : undefined} retry={() => load()} />
	{#if listed && error}<p class="inline-error" role="alert">{error}</p>{/if}
	{#if directoryReady && visibleEntries.length}
		<div class="table-panel">
			<table>
				<thead><tr><th>Name</th><th>Size</th><th>Permissions</th><th>Owner (UID:GID)</th><th>Modified</th><th><span class="sr-only">Actions</span></th></tr></thead>
				<tbody>
					{#each visibleEntries as entry (entry.path)}
						<tr>
							<td>
								<Button variant="ghost" class="table-link" onclick={() => open(entry)} disabled={busy || !['directory', 'file'].includes(entry.type)}>
									{#if entry.type === 'directory'}<Folder size={17} />{:else}<File size={17} />{/if}{entry.name}
								</Button>
							</td>
							<td>{entry.type === 'directory' ? '—' : formatBytes(entry.size)}</td>
							<td class="mono">{entry.mode}</td>
							<td class="mono">{entry.uid == null || entry.gid == null ? '—' : entry.uid + ':' + entry.gid}</td>
							<td>{formatDate(entry.modifiedAt)}</td>
							<td>
								<div class="actions nowrap">
									{#if entry.type === 'file'}
										<a class="button button-ghost icon-button" aria-label={'Download ' + entry.name} href={'/api/files/content' + pathParam(entry.path) + '&download=1'} download={entry.name}><Download size={16} /></a>
									{/if}
									<select aria-label={'Actions for ' + entry.name} disabled={busy || !!operationUnavailable || !['file', 'directory'].includes(entry.type)} onchange={(event) => {
										const input = event.currentTarget;
										if (input.value) select(input.value, entry);
										input.value = '';
									}}>
										<option value="">Actions</option>
										{#each ['rename', 'move', 'copy', 'chmod', 'delete'] as action (action)}
											<option value={action} disabled={action === 'copy' && entry.type !== 'file'}>{operations[action]}</option>
										{/each}
									</select>
								</div>
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
{/if}

<Dialog open={operation !== undefined} title={operation ? operations[operation.action] : ''} onclose={() => { operation = undefined; }} locked={busy}>
	{#if operation}
		<form class="form" onsubmit={(event) => { event.preventDefault(); void execute(); }}>
			{#if operation.action === 'delete'}
				<p>Delete <strong class="mono">{operation.entry?.path}</strong>?</p>
			{:else if operation.action === 'chmod'}
				<label>Octal permissions <input bind:value={mode} required pattern={'[0-7]{3,4}'} placeholder="0644" /></label>
			{:else}
				<label>{['move', 'copy'].includes(operation.action) ? 'Workspace-relative destination' : 'Name'} <input bind:value={destination} required /></label>
			{/if}
			{#if opError}<p class="inline-error" role="alert">{opError}</p>{/if}
			<div class="actions">
				<Button onclick={() => operation = undefined} disabled={busy}>Cancel</Button>
				<Button type="submit" variant={operation.action === 'delete' ? 'danger' : 'primary'} disabled={busy || !!operationUnavailable}>{operations[operation.action]}</Button>
			</div>
		</form>
	{/if}
</Dialog>
