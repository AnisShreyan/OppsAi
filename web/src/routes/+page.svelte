<script lang="ts">
	import { onMount } from 'svelte';
	import {
		Activity,
		Folder,
		LayoutDashboard,
		LogOut,
		Moon,
		Settings as SettingsIcon,
		Sparkles,
		Sun,
		SquareTerminal,
		History,
		Plus
	} from '@lucide/svelte';
	import { APIError, api, errorMessage, setSessionToken, type AIStatus, type Session, type Settings } from '../lib/api';
	import Brand from '../lib/components/brand.svelte';
	import ActivityLog from '../lib/components/activity-log.svelte';
	import Assistant from '../lib/components/assistant.svelte';
	import Files from '../lib/components/files.svelte';
	import Incidents from '../lib/components/incidents.svelte';
	import Overview from '../lib/components/overview.svelte';
	import Projects from '../lib/components/projects.svelte';
	import Services from '../lib/components/services.svelte';
	import SettingsPage from '../lib/components/settings.svelte';
	import State from '../lib/components/state.svelte';
	import Terminal from '../lib/components/terminal.svelte';
	import Button from '../lib/components/ui/button.svelte';
	import Dialog from '../lib/components/ui/dialog.svelte';
	import '../app.css';

	const nav = [
		{ id: 'overview', label: 'Dashboard', icon: LayoutDashboard },
		{ id: 'processes', label: 'Processes', icon: Activity },
		{ id: 'projects', label: 'Projects', icon: Folder },
		{ id: 'codex', label: 'Codex', icon: SquareTerminal }
	] as const;
	const secondary = {
		terminal: 'Terminal',
		files: 'Files',
		incidents: 'Incidents',
		'process-repair': 'Process repair',
		monitoring: 'Monitoring',
		settings: 'Settings',
		activity: 'Activity'
	};
	type View = (typeof nav)[number]['id'] | keyof typeof secondary;
	let host = $state('');
	let brief = $state<string>();
	let processKey = $state('');
	let projectRepair = $state<{ path: string; evidence: string }>();

	function openProjectRepair(path: string, evidence: string) {
		projectRepair = { path, evidence };
		window.location.hash = 'projects';
	}
	let page = $state<View>('overview');
	let session = $state<Session>();
	let username = $state('');
	let password = $state('');
	let error = $state('');
	let notice = $state('');
	let loading = $state(true);
	let sessionError = $state('');
	let signingIn = $state(false);
	let signingOut = $state(false);
	let name = $state('OppsAi');

	let accountMenu = $state(false);
	let theme = $state('dark');
	let assistant = $state(false);
	let draft = $state('');
	let status = $state<AIStatus>();
	let aiError = $state('');
	let checkingAI = $state(false);
	let onboarding = $state(false);
	let configuringAI = $state(false);
	let onboardingError = $state('');
	let onboardingBusy = $state(false);
	let generation = 0;
	let aiRequest = 0;
	let editorDirty = $state(false);
	const group = $derived(page === 'files' ? 'projects' : page === 'incidents' || page === 'monitoring' || page === 'process-repair' ? 'processes' : page);
	const title = $derived(nav.find((item) => item.id === page)?.label ?? secondary[page as keyof typeof secondary]);
	const initials = $derived(
		(
			session?.username
				.split(/[^\p{L}\p{N}]+/u)
				.filter(Boolean)
				.slice(0, 2)
				.map((part) => Array.from(part)[0])
				.join('') || session?.username.slice(0, 1)
		)?.toUpperCase()
	);

	function newProject(text = '') {
		brief = text;
		location.hash = 'projects';
	}

	function shortcut(event: KeyboardEvent) {
		if (
			!session ||
			event.defaultPrevented ||
			(event.target instanceof Element && !!event.target.closest('.terminal, .cm-editor')) ||
			!(event.ctrlKey || event.metaKey) ||
			event.key.toLowerCase() !== 'k' ||
			document.querySelector('[role=dialog]')
		)
			return;
		event.preventDefault();
		location.hash = 'codex';
		requestAnimationFrame(() => document.getElementById('question')?.focus());
	}

	function syncPage() {
		const hash = window.location.hash.slice(1);
		const detail = hash.startsWith('processes/');
		const id = detail ? 'processes' : hash;
		const next =
			id === 'services'
				? 'processes'
				: Object.hasOwn(secondary, id)
					? (id as keyof typeof secondary)
					: (nav.find((item) => item.id === id)?.id ?? 'overview');
		if (page !== next && !confirmLeavingEditor()) {
			window.location.replace('#' + page);
			return;
		}
		page = next;
		if (assistant) closeAssistant();
		window.scrollTo(0, 0);
		if (page !== 'projects') {
			brief = undefined;
			projectRepair = undefined;
		}
		processKey = detail ? hash.slice('processes/'.length) : '';
		accountMenu = false;
	}

	function confirmLeavingEditor() {
		if (editorDirty && !window.confirm('Discard unsaved changes?')) return false;
		editorDirty = false;
		return true;
	}

	function protectUnsaved(event: BeforeUnloadEvent) {
		if (!editorDirty) return;
		event.preventDefault();
		event.returnValue = true;
	}

	function setTheme(value: string) {
		theme = value;
		document.documentElement.dataset.theme = theme;
		try {
			window.localStorage.setItem('oppsai-theme', theme);
		} catch {
			/* Theme still applies for this tab. */
		}
	}

	function sessionEnded() {
		generation++;
		host = '';
		brief = undefined;
		session = undefined;
		setSessionToken();
		assistant = false;
		draft = '';
		onboarding = false;
		configuringAI = false;
		onboardingError = '';
		onboardingBusy = false;
		status = undefined;
		aiError = '';
		checkingAI = false;
		editorDirty = false;
		accountMenu = false;
		error = '';
		name = 'OppsAi';
	}

	function applySession(value: Session) {
		session = value;
		setSessionToken(value.csrf);
	}

	function expired() {
		sessionEnded();
		notice = 'Your session ended. Sign in again to continue.';
	}

	$effect(() => {
		const deadline = Date.parse(session?.expiresAt ?? '');
		if (!Number.isFinite(deadline)) return;
		const timer = setTimeout(expired, Math.max(0, deadline - Date.now()));
		return () => clearTimeout(timer);
	});

	async function refreshAI() {
		const current = generation;
		const id = ++aiRequest;
		checkingAI = true;
		aiError = '';
		try {
			// Retry only the read-only status probe. Never replay a submitted turn.
			const value = await api<AIStatus>('/ai/status').catch(async (error) => {
				if (!(error instanceof APIError && error.status === 502)) throw error;
				await new Promise((resolve) => setTimeout(resolve, 750));
				if (current !== generation || id !== aiRequest) throw error;
				return api<AIStatus>('/ai/status');
			});
			if (current === generation && id === aiRequest) {
				status = value;
				return value;
			}
		} catch (cause) {
			if (current === generation && id === aiRequest) {
				if (!status?.pendingLogin) status = undefined;
				aiError = errorMessage(cause);
			}
		} finally {
			if (current === generation && id === aiRequest) checkingAI = false;
		}
	}

	async function signedIn(value: Session) {
		generation++;
		applySession(value);
		notice = '';
		onboarding = value.onboarding;
		const current = generation;
		void refreshAI();
		try {
			const settings = await api<Settings>('/settings');
			if (current === generation) {
				host = settings.hostname;
				if (settings.dashboardName) name = settings.dashboardName;
			}
		} catch {
			/* Settings reports its own fetch errors. */
		}
	}

	async function checkSession() {
		loading = true;
		sessionError = '';
		try {
			const value = await api<Session>('/session');
			void signedIn(value);
		} catch (cause) {
			if (!(cause instanceof APIError && cause.status === 401)) sessionError = errorMessage(cause);
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		theme = document.documentElement.dataset.theme ?? 'dark';
		syncPage();
		window.addEventListener('hashchange', syncPage);
		window.addEventListener('oppsai-session-ended', expired);
		void checkSession();
		return () => {
			window.removeEventListener('hashchange', syncPage);
			window.removeEventListener('oppsai-session-ended', expired);
		};
	});

	async function login() {
		if (signingIn) return;
		signingIn = true;
		error = '';
		try {
			const value = await api<Session>('/login', 'POST', { username: username.trim(), password });
			void signedIn(value);
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			password = '';
			signingIn = false;
		}
	}

	async function logout() {
		if (signingOut || (editorDirty && !window.confirm('Discard unsaved changes and sign out?'))) return;
		signingOut = true;
		error = '';
		try {
			await api('/logout', 'POST');
			sessionEnded();
			notice = 'You signed out.';
		} catch (cause) {
			if (session) error = errorMessage(cause);
		} finally {
			signingOut = false;
		}
	}

	function assist(prompt?: string) {
		if (prompt) draft = prompt;
		assistant = true;
	}

	function configureAssistant() {
		configuringAI = true;
		onboarding = false;
		assist();
	}

	function closeAssistant() {
		assistant = false;
		if (configuringAI && session?.onboarding) onboarding = true;
	}

	function assistantConnected() {
		if (configuringAI && !onboarding && session?.onboarding) void finishOnboarding();
	}

	async function finishOnboarding() {
		if (!session || onboardingBusy) return;
		const current = generation;
		onboardingBusy = true;
		onboardingError = '';
		try {
			const result = await api<Settings>('/settings', 'PUT', { onboarding: false });
			if (current !== generation) return;
			if (result.onboarding !== false) throw new Error('The server did not confirm that onboarding was completed.');
			applySession({ ...session, onboarding: false });
			onboarding = false;
			configuringAI = false;
		} catch (cause) {
			if (current === generation) {
				onboardingError = errorMessage(cause);
				onboarding = true;
			}
		} finally {
			if (current === generation) onboardingBusy = false;
		}
	}
</script>

<svelte:head>
	<title>{session ? title + ' · ' + name : 'Sign in · OppsAi'}</title>
	<meta name="description" content="OppsAi VPS management dashboard" />
</svelte:head>

<svelte:window onkeydown={shortcut} onbeforeunload={protectUnsaved} />

{#if loading}
	<main class="auth-page"><State loading /></main>
{:else if !session}
	<main class="auth-page">
		<div class="auth-toolbar">
			<Button
				variant="ghost"
				class="icon-button"
				aria-label={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'}
				onclick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}
			>
				{#if theme === 'dark'}<Sun size={19} />{:else}<Moon size={19} />{/if}
			</Button>
		</div>
		<section class="auth-panel" aria-labelledby="sign-in-heading">
			<Brand />
			<h1 id="sign-in-heading">Sign in</h1>
			<p>Access your VPS dashboard.</p>
			{#if sessionError}
				<State error={sessionError} retry={checkSession} />
			{:else}
				<form
					class="form"
					onsubmit={(event) => {
						event.preventDefault();
						void login();
					}}
				>
					<label>Username <input bind:value={username} autocomplete="username" required /></label>
					<label>Password <input bind:value={password} autocomplete="current-password" type="password" required /></label>
					{#if error}<p class="inline-error" role="alert">{error}</p>{/if}
					{#if notice}<p class="inline-notice" role="status">{notice}</p>{/if}
					<Button type="submit" variant="primary" disabled={signingIn}>{signingIn ? 'Signing in…' : 'Sign in'}</Button>
				</form>
				<details class="sign-in-help">
					<summary>Set up or reset access</summary>
					<p>
						On the VPS, use <code>oppsai setup</code> or <code>oppsai password-reset</code> as the OppsAi service account.
					</p>
				</details>
			{/if}
		</section>
	</main>
{:else}
	<a
		class="skip-link"
		href="#dashboard-content"
		onclick={(event) => {
			event.preventDefault();
			document.getElementById('dashboard-content')?.focus();
		}}
	>
		Skip to content
	</a>
	<header class="topbar">
		<div class="nav">
			<Brand {name} />
			<nav class="navlinks" aria-label="Dashboard navigation">
				{#each nav as item}
					<a href={'#' + item.id} aria-current={group === item.id ? 'page' : undefined}>
						<item.icon size={18} />{item.label}
					</a>
				{/each}
			</nav>
			<div class="row tools">
				<a class="button button-ghost" href="#terminal" title="Open terminal" aria-label="Open terminal">
					<SquareTerminal size={18} />
				</a>
				<Button
					variant="ghost"
					aria-label={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'}
					onclick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}
				>
					{#if theme === 'dark'}<Sun size={18} />{:else}<Moon size={18} />{/if}
				</Button>
				<Button
					class="profile"
					title="Account and settings"
					aria-label={session.username}
					aria-haspopup="dialog"
					onclick={() => (accountMenu = true)}
				>
					{initials}
				</Button>
			</div>
		</div>
	</header>
	<Dialog open={accountMenu} title="Account and settings" onclose={() => (accountMenu = false)}>
		<div class="account-menu">
			<a href="#settings" onclick={() => (accountMenu = false)}>
				<SettingsIcon size={18} />{session.username}<small>Settings</small>
			</a>
			<a href="#codex" onclick={() => (accountMenu = false)}>
				<SquareTerminal size={18} />Personal Codex<small>{status?.connected ? 'Connected' : 'Manage'}</small>
			</a>
			<button onclick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}>
				<Sun size={18} />Appearance<small>{theme === 'dark' ? 'Dark' : 'Light'}</small>
			</button>
			<a href="#activity" onclick={() => (accountMenu = false)}><History size={18} />Activity</a>
			<button
				onclick={() => {
					accountMenu = false;
					void logout();
				}}
				disabled={signingOut}
			>
				<LogOut size={18} />Sign out
			</button>
		</div>
	</Dialog>
	<main id="dashboard-content" class="dashboard" tabindex="-1">
		{#if error}<p class="inline-error" role="alert">{error}</p>{/if}
		{#if page === 'overview'}
			<Overview onnew={newProject} />
		{:else if page !== 'projects' && !processKey}
			<div class="bar hero">
				<div>
					<h1>{page === 'codex' ? 'Personal Codex' : title}</h1>
					{#if page === 'codex'}<small>Your account, usage and conversations on this VPS.</small>
					{:else if page === 'processes'}<small>Services, containers and processes on {host || 'this VPS'}</small>
					{:else if page === 'terminal'}<small>Unprivileged shell · {host || 'Workspace'}</small>
					{:else if page === 'activity'}<small>Recent actions on this VPS</small>{/if}
				</div>
				{#if page === 'codex'}<Button variant="primary" onclick={() => newProject()}><Plus size={17} />New project</Button>
				{:else if page === 'processes'}<Button
						onclick={() => assist('Check VPS health and summarize any active incidents.')}
					>
						<Sparkles size={17} />Check VPS
					</Button>{/if}
			</div>
		{/if}
		{#if group === 'processes' && !processKey}
			<div class="tab-strip">
				{#each [{ id: 'processes', label: 'Processes' }, { id: 'process-repair', label: 'Fix with AI' }, { id: 'incidents', label: 'Incidents' }, { id: 'monitoring', label: 'Monitoring' }] as section}
					<a href={'#' + section.id} aria-current={page === section.id ? 'page' : undefined}>
						{section.label}
					</a>
				{/each}
			</div>
		{/if}
		<div class="layout" class:home={page === 'overview'} hidden={page !== 'overview' && page !== 'codex'}>
			{#if page === 'overview'}
				<div class="stack">
					<Services compact aiConnected={!!status?.connected} /><ActivityLog compact />
				</div>
			{/if}
			<Assistant
				view={page}
				{host}
				onnew={newProject}
				open={assistant}
				bind:draft
				{status}
				{aiError}
				{checkingAI}
				refresh={refreshAI}
				onconnected={assistantConnected}
				onclose={closeAssistant}
			>
				<Services compact issuesOnly aiConnected={!!status?.connected} />
			</Assistant>
		</div>
		{#if page === 'projects'}<Projects
				bind:brief
				initialRepair={projectRepair}
				ai={status}
				onassist={assist}
				ondirty={(dirty) => (editorDirty = dirty)}
				onleave={confirmLeavingEditor}
			/>
		{:else if page === 'terminal'}<Terminal />
		{:else if page === 'files'}<Files onassist={assist} ondirty={(dirty) => (editorDirty = dirty)} />
		{:else if page === 'processes'}{#key processKey}<Services {processKey} onProjectRepair={openProjectRepair} aiConnected={!!status?.connected} />{/key}
		{:else if page === 'process-repair'}<Services workbench issuesOnly aiConnected={!!status?.connected} />
		{:else if page === 'monitoring'}<Overview monitoring />
		{:else if page === 'activity'}<ActivityLog />
		{:else if page === 'incidents'}<Incidents onassist={assist} aiConnected={status?.connected === true} />
		{:else if page === 'settings'}
			<SettingsPage
				{session}
				onsession={applySession}
				onname={(value) => (name = value)}
				ai={status}
				{aiError}
				{checkingAI}
				refreshauth={refreshAI}
				onassist={assist}
			/>
		{/if}
		<footer class="bar">
			<span>OppsAi · {host || 'Single VPS'}</span><a class="button button-ghost" href="#activity">
				<History size={18} />Activity
			</a>
		</footer>
	</main>
	<Dialog open={onboarding} title="Set up AI assistance" onclose={() => {}} locked>
		<p class="muted">You can manage your VPS manually and connect AI later in Settings.</p>
		<div class="onboarding-options">
			{#if status?.connected}
				<Button variant="primary" onclick={finishOnboarding} disabled={onboardingBusy}>Finish setup</Button>
			{:else}
				<Button
					variant="primary"
					onclick={configureAssistant}
					disabled={onboardingBusy || checkingAI || status?.available !== true}
				>
					<Sparkles size={17} /> Connect AI assistant
				</Button>
			{/if}
			{#if checkingAI}<p class="support-note" role="status">Checking assistant availability…</p>{/if}
			{#if aiError}<State error={aiError} retry={refreshAI} />{/if}
			{#if status?.available === false}<p class="support-note">
					{status.reason || 'The Codex runtime is unavailable.'}
				</p>{/if}
			<Button variant="ghost" onclick={() => finishOnboarding()} disabled={onboardingBusy}>Skip for now</Button>
		</div>
		{#if onboardingError}<p class="inline-error" role="alert">{onboardingError}</p>{/if}
	</Dialog>
{/if}
