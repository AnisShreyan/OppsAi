<script lang="ts">
	import { Plus, Terminal as TerminalIcon, X } from '@lucide/svelte';
	import State from './state.svelte';
	import Button from './ui/button.svelte';
	import Dialog from './ui/dialog.svelte';

	let { initialPath = '.' }: { initialPath?: string } = $props();
	type Tab = { id: number; path: string };
	let tabs = $state<Tab[]>([]);
	let active = $state<number>();
	let next = 1;
	let opening = $state(false);
	let path = $state('.');
	let initialized = false;

	$effect(() => {
		const startingPath = initialPath;
		if (!initialized) {
			initialized = true;
			add(startingPath);
		}
	});

	function add(directory: string) {
		const id = next++;
		tabs = [...tabs, { id, path: directory.trim() || '.' }];
		active = id;
		opening = false;
	}

	function remove(id: number) {
		const index = tabs.findIndex((tab) => tab.id === id);
		tabs = tabs.filter((tab) => tab.id !== id);
		if (active === id) active = tabs[Math.max(0, index - 1)]?.id;
	}
</script>

<div class="terminal panel">
	<div class="terminal-tabs" aria-label="Terminal sessions">
		{#each tabs as tab (tab.id)}
			<div class:active={tab.id === active} class="terminal-tab">
				<Button variant="ghost" aria-pressed={tab.id === active} onclick={() => active = tab.id}>
					<TerminalIcon size={14} /> Shell {tab.id}
				</Button>
				<Button variant="ghost" class="icon-button" aria-label={'Close shell ' + tab.id} onclick={() => remove(tab.id)}><X size={14} /></Button>
			</div>
		{/each}
		<Button variant="ghost" onclick={() => { path = initialPath; opening = true; }}><Plus size={16} /> New terminal</Button>
	</div>
	{#if tabs.length}
		{#await import('./terminal-pane.svelte')}
			<State loading />
		{:then { default: TerminalPane }}
			{#each tabs as tab (tab.id)}
				<TerminalPane active={tab.id === active} path={tab.path} />
			{/each}
		{:catch}
			<State error="The terminal could not be loaded. Reload the dashboard to try again." />
		{/await}
	{:else}
		<div class="state">No open terminal sessions.</div>
	{/if}
</div>

<Dialog open={opening} title="New terminal" onclose={() => opening = false}>
	<form class="form" onsubmit={(event) => { event.preventDefault(); add(path); }}>
		<label>Working directory <input bind:value={path} placeholder="." /></label>
		<div class="actions"><Button type="submit" variant="primary">Open terminal</Button></div>
	</form>
</Dialog>
