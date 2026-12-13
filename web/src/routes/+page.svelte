<script lang="ts">
	import { onMount } from 'svelte';
	import {
		Activity, ChevronDown, CircleAlert, Folder, FolderKanban, LayoutDashboard, LogOut,
		Menu, Moon, Server, Settings as SettingsIcon, Sparkles, Sun, Terminal as TerminalIcon, UserRound
	} from '@lucide/svelte';
	import { APIError, api, errorMessage, setSessionToken, type AIStatus, type Session, type Settings } from '../lib/api';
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
		{ id: 'overview', label: 'Overview', icon: LayoutDashboard },
		{ id: 'projects', label: 'Projects', icon: FolderKanban },
		{ id: 'terminal', label: 'Terminal', icon: TerminalIcon },
		{ id: 'files', label: 'Files', icon: Folder },
		{ id: 'services', label: 'Services', icon: Activity },
		{ id: 'incidents', label: 'Incidents', icon: CircleAlert },
		{ id: 'settings', label: 'Settings', icon: SettingsIcon }
	] as const;
	type View = (typeof nav)[number]['id'];
	let page = $state<View>('overview');
	let session = $state<Session>();
	let username = $state('');
	let password = $state('');
	let error = $state('');
	let notice = $state('');
	let loading = $state(true);
	let signingIn = $state(false);
	let name = $state('OppsAi');
	let navigation = $state(false);
	let accountMenu = $state(false);
	let theme = $state('light');
	let assistant = $state(false);
	let draft = $state('');
	let status = $state<AIStatus>();
	let onboarding = $state(false);
	let onboardingError = $state('');
	let onboardingBusy = $state(false);
	let generation = 0;
	let pageInfo = $derived(nav.find((item) => item.id === page) ?? nav[0]);

	function syncPage() {
		const id = window.location.hash.slice(1);
		page = nav.find((item) => item.id === id)?.id ?? 'overview';
		navigation = false;
		accountMenu = false;
	}

	function setTheme(value: string) {
		theme = value;
		document.documentElement.dataset.theme = theme;
		try { window.localStorage.setItem('oppsai-theme', theme); } catch { /* Theme still applies for this tab. */ }
	}

	function sessionEnded() {
		generation++;
		session = undefined;
		setSessionToken();
		assistant = false;
		draft = '';
		onboarding = false;
		onboardingError = '';
		status = undefined;
		accountMenu = false;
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

	async function refreshAI() {
		const current = generation;
		try {
			const value = await api<AIStatus>('/ai/status');
			if (current === generation) status = value;
		} catch (cause) {
			if (current === generation) {
				status = { available: false, connected: false, personalAccountAvailable: false, reason: errorMessage(cause) };
			}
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
			if (current === generation && settings.dashboardName) name = settings.dashboardName;
		} catch { /* Settings reports its own fetch errors. */ }
	}

	async function checkSession() {
		loading = true;
		error = '';
		try {
			const value = await api<Session>('/session');
			void signedIn(value);
		} catch (cause) {
			if (!(cause instanceof APIError && cause.status === 401)) error = errorMessage(cause);
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		let stored: string | null = null;
		try { stored = window.localStorage.getItem('oppsai-theme'); } catch { /* Browser storage may be disabled. */ }
		setTheme(stored === 'dark' || (!stored && window.matchMedia('(prefers-color-scheme: dark)').matches) ? 'dark' : 'light');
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
		error = '';
		try {
			await api('/logout', 'POST');
			sessionEnded();
			notice = 'You signed out.';
		} catch (cause) {
			error = errorMessage(cause);
		}
	}

	function assist(prompt?: string) {
		if (prompt) draft = prompt;
		assistant = true;
	}

	async function finishOnboarding(openAssistant = false) {
		if (!session) return;
		const current = generation;
		onboardingBusy = true;
		onboardingError = '';
		try {
			await api('/settings', 'PUT', { onboarding: false });
			if (current !== generation) return;
			session.onboarding = false;
			onboarding = false;
			if (openAssistant) assist();
		} catch (cause) {
			onboardingError = errorMessage(cause);
		} finally {
			onboardingBusy = false;
		}
	}
</script>

<svelte:head>
	<title>{session ? pageInfo.label + ' · ' + name : 'Sign in · OppsAi'}</title>
	<meta name="description" content="OppsAi VPS management dashboard" />
</svelte:head>

{#if loading}
	<main class="auth-page"><State loading /></main>
{:else if !session}
	<main class="auth-page">
		<div class="auth-toolbar">
			<Button variant="ghost" class="icon-button" aria-label={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'} onclick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}>
				{#if theme === 'dark'}<Sun size={19} />{:else}<Moon size={19} />{/if}
			</Button>
		</div>
		<section class="auth-panel" aria-labelledby="sign-in-heading">
			<div class="brand auth-brand"><span class="brand-icon"><Server size={20} /></span><strong>OppsAi</strong></div>
			<h1 id="sign-in-heading">Sign in</h1>
			<p>Access your VPS dashboard.</p>
			<form class="form" onsubmit={(event) => { event.preventDefault(); void login(); }}>
				<label>Username <input bind:value={username} autocomplete="username" required /></label>
				<label>Password <input bind:value={password} autocomplete="current-password" type="password" required /></label>
				{#if error}<p class="inline-error" role="alert">{error}</p>{/if}
				{#if notice}<p class="inline-notice" role="status">{notice}</p>{/if}
				<Button type="submit" variant="primary" disabled={signingIn}>{signingIn ? 'Signing in…' : 'Sign in'}</Button>
			</form>
		</section>
	</main>
{:else}
	<a class="skip-link" href="#dashboard-content" onclick={(event) => { event.preventDefault(); document.getElementById("dashboard-content")?.focus(); }}>Skip to content</a>
	<div class="app-shell" class:assistant-open={assistant}>
		<aside class:mobile-open={navigation} class="sidebar">
			<a class="brand" href="#overview" aria-label={name + ' overview'}>
				<span class="brand-icon"><Server size={19} /></span><strong>{name}</strong>
			</a>
			<nav aria-label="Dashboard navigation">
				{#each nav as item (item.id)}
					<a class:current={page === item.id} aria-current={page === item.id ? 'page' : undefined} href={'#' + item.id} onclick={() => navigation = false}>
						<item.icon size={18} strokeWidth={1.8} /><span>{item.label}</span>
					</a>
				{/each}
			</nav>
			<div class="sidebar-account">
				{#if accountMenu}
					<div class="account-menu">
						<Button variant="ghost" onclick={logout}><LogOut size={16} /> Sign out</Button>
					</div>
				{/if}
				<Button variant="ghost" class="account-button" aria-expanded={accountMenu} onclick={() => accountMenu = !accountMenu}>
					<span class="account-icon"><UserRound size={17} /></span>
					<span class="account-name">{session.username}</span>
					<ChevronDown size={15} />
				</Button>
			</div>
		</aside>
		{#if navigation}<button type="button" class="sidebar-overlay" aria-label="Close navigation" onclick={() => navigation = false}></button>{/if}
		<div class="main-shell">
			<header class="topbar">
				<div class="topbar-location">
					<Button class="mobile-menu icon-button" variant="ghost" aria-label="Open navigation" aria-expanded={navigation} onclick={() => navigation = !navigation}><Menu size={20} /></Button>
					<pageInfo.icon size={17} strokeWidth={1.8} />
					<span>{pageInfo.label}</span>
				</div>
				<div class="actions">
					<Button variant="ghost" class="icon-button" aria-label={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'} onclick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}>
						{#if theme === 'dark'}<Sun size={18} />{:else}<Moon size={18} />{/if}
					</Button>
					<Button class="assist-button" aria-expanded={assistant} onclick={() => assistant ? assistant = false : assist()}><Sparkles size={17} /> <span>AI assistant</span></Button>
				</div>
			</header>
			<main id="dashboard-content" class="dashboard" tabindex="-1">
				<div class="page-heading"><h1>{pageInfo.label}</h1></div>
				{#if error}<p class="inline-error" role="alert">{error}</p>{/if}
				{#if page === 'overview'}<Overview />
				{:else if page === 'projects'}<Projects onassist={assist} />
				{:else if page === 'terminal'}<Terminal />
				{:else if page === 'files'}<Files onassist={assist} />
				{:else if page === 'services'}<Services onassist={assist} />
				{:else if page === 'incidents'}<Incidents onassist={assist} />
				{:else if page === 'settings'}
					<SettingsPage {session} onsession={applySession} onname={(value) => name = value} ai={status} refreshauth={refreshAI} onassist={assist} />
				{/if}
			</main>
		</div>
		<Assistant open={assistant} bind:draft {status} refresh={refreshAI} onclose={() => assistant = false} onconnected={() => { if (session?.onboarding) void finishOnboarding(); }} />
	</div>
	<Dialog open={onboarding} title="Set up AI assistance" onclose={() => { onboarding = false; }}>
		<p class="muted">You can manage your VPS manually and connect AI later in Settings.</p>
		<div class="onboarding-options">
			<Button disabled title="Personal account availability has not been verified for remote installations.">Connect ChatGPT / Codex account</Button>
			<p class="support-note">Personal account sign-in is unavailable for this alpha.</p>
			<Button variant="primary" onclick={() => finishOnboarding(true)} disabled={onboardingBusy || status?.available !== true}><Sparkles size={17} /> Configure OpenAI API key</Button>
			{#if status?.available === false}<p class="support-note">{status.reason || 'The Codex runtime is unavailable.'}</p>{/if}
			<Button variant="ghost" onclick={() => finishOnboarding()} disabled={onboardingBusy}>Skip for now</Button>
		</div>
		{#if onboardingError}<p class="inline-error" role="alert">{onboardingError}</p>{/if}
	</Dialog>
{/if}
