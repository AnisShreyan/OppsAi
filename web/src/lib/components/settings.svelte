<script lang="ts">
	import { onMount } from 'svelte';
	import { KeyRound, RefreshCw, Sparkles, UserRound } from '@lucide/svelte';
	import { api, errorMessage, formatDate, type AIStatus, type Audit, type Session, type SessionRecord, type Settings } from '../api';
	import Button from './ui/button.svelte';
	import State from './state.svelte';
	import CodexUsage from './codex-usage.svelte';

	let { session, onsession, onname, ai, aiError, checkingAI, refreshauth, onassist }: {
		session: Session;
		onsession: (value: Session) => void;
		onname: (value: string) => void;
		ai?: AIStatus;
		aiError: string;
		checkingAI: boolean;
		refreshauth: () => Promise<AIStatus | undefined>;
		onassist: () => void;
	} = $props();
	let settings = $state<Settings>();
	let sessions = $state<SessionRecord[]>([]);
	let audit = $state<Audit[]>([]);
	let dashboardName = $state('');
	let currentPassword = $state('');
	let newPassword = $state('');
	let repeat = $state('');
	let settingsLoading = $state(true);
	let sessionsLoading = $state(true);
	let auditLoading = $state(true);
	let settingsError = $state('');
	let passwordError = $state('');
	let renameError = $state('');
	let newUsername = $state('');
	let renamePassword = $state('');
	let sessionsError = $state('');
	let auditError = $state('');
	let disconnectError = $state('');
	let notice = $state('');
	let busy = $state('');

	async function loadSettings() {
		settingsLoading = true;
		settingsError = '';
		try {
			settings = await api<Settings>('/settings');
			dashboardName = settings.dashboardName;
		} catch (cause) {
			settingsError = errorMessage(cause);
		} finally {
			settingsLoading = false;
		}
	}

	async function loadSessions() {
		sessionsLoading = true;
		sessionsError = '';
		try {
			sessions = await api<SessionRecord[]>('/sessions') ?? [];
		} catch (cause) {
			sessionsError = errorMessage(cause);
		} finally {
			sessionsLoading = false;
		}
	}

	async function loadAudit() {
		auditLoading = true;
		auditError = '';
		try {
			audit = await api<Audit[]>('/audit') ?? [];
		} catch (cause) {
			auditError = errorMessage(cause);
		} finally {
			auditLoading = false;
		}
	}

	onMount(() => {
		void Promise.all([loadSettings(), loadSessions(), loadAudit()]);
	});

	async function saveSettings() {
		settingsError = '';
		notice = '';
		busy = 'settings';
		try {
			settings = await api<Settings>('/settings', 'PUT', { dashboardName: dashboardName.trim() });
			dashboardName = settings.dashboardName;
			onname(settings.dashboardName);
			notice = 'Dashboard name saved.';
			await loadAudit();
		} catch (cause) {
			settingsError = errorMessage(cause);
		} finally {
			busy = '';
		}
	}

	async function changePassword() {
		passwordError = '';
		notice = '';
		if (newPassword !== repeat) {
			passwordError = 'The new passwords do not match.';
			return;
		}
		busy = 'password';
		try {
			const newSession = await api<Session>('/password', 'PUT', { currentPassword, newPassword });
			onsession(newSession);
			currentPassword = '';
			newPassword = '';
			repeat = '';
			notice = 'Password changed.';
			await Promise.all([loadSessions(), loadAudit()]);
		} catch (cause) {
			passwordError = errorMessage(cause);
		} finally {
			busy = '';
		}
	}


	async function changeUsername() {
		renameError = '';
		notice = '';
		busy = 'username';
		try {
			const newSession = await api<Session>('/username', 'PUT', { currentPassword: renamePassword, username: newUsername.trim() });
			onsession(newSession);
			newUsername = '';
			notice = 'Username changed.';
			await Promise.all([loadSessions(), loadAudit()]);
		} catch (cause) {
			renameError = errorMessage(cause);
		} finally {
			renamePassword = '';
			busy = '';
		}
	}

	async function revoke(item: SessionRecord) {
		if (!window.confirm('Revoke this session?')) return;
		notice = '';
		sessionsError = '';
		busy = 'sessions';
		try {
			await api('/sessions/' + encodeURIComponent(item.id), 'DELETE');
			notice = 'Session revoked.';
			await Promise.all([loadSessions(), loadAudit()]);
		} catch (cause) {
			sessionsError = errorMessage(cause);
		} finally {
			busy = '';
		}
	}

	async function disconnect() {
		notice = '';
		disconnectError = '';
		busy = 'ai';
		try {
			await api('/ai/disconnect', 'POST');
			const result = await refreshauth();
			if (result?.connected === false) notice = 'AI disconnected.';
			await loadAudit();
		} catch (cause) {
			disconnectError = errorMessage(cause);
		} finally {
			busy = '';
		}
	}
</script>

{#if notice}<p class="inline-notice" role="status">{notice}</p>{/if}
<div class="settings-grid">
	<section class="panel info-panel" aria-labelledby="dashboard-settings">
		<h2 id="dashboard-settings"><UserRound size={17} /> Dashboard</h2>
		{#if settings}
			<form class="form" onsubmit={(event) => { event.preventDefault(); void saveSettings(); }}>
				<label>Dashboard name <input bind:value={dashboardName} required maxlength="80" /></label>
				<dl class="detail-list">
					<div><dt>Hostname</dt><dd>{settings.hostname}</dd></div>
					<div><dt>Signed in as</dt><dd>{session.username}</dd></div>
					<div><dt>Version</dt><dd>{settings.version}</dd></div>
				</dl>
				{#if settingsError}<p class="inline-error" role="alert">{settingsError}</p>{/if}
				<div class="actions"><Button type="submit" variant="primary" disabled={!!busy || dashboardName.trim() === settings.dashboardName}>Save name</Button></div>
			</form>
		{:else}
			<State loading={settingsLoading} error={settingsError} retry={loadSettings} />
		{/if}
	</section>
	<section class="panel info-panel" aria-labelledby="password-settings">
		<h2 id="password-settings"><KeyRound size={17} /> Change password</h2>
		<form class="form" onsubmit={(event) => { event.preventDefault(); void changePassword(); }}>
			<label>Current password <input type="password" autocomplete="current-password" bind:value={currentPassword} required /></label>
			<label>New password <input type="password" autocomplete="new-password" bind:value={newPassword} required minlength="12" /></label>
			<label>Confirm new password <input type="password" autocomplete="new-password" bind:value={repeat} required minlength="12" /></label>
			{#if passwordError}<p class="inline-error" role="alert">{passwordError}</p>{/if}
			<div class="actions"><Button type="submit" variant="primary" disabled={!!busy}>Change password</Button></div>
		</form>
	</section>
	<section class="panel info-panel" aria-labelledby="username-settings">
		<h2 id="username-settings"><UserRound size={17} /> Change username</h2>
		<form class="form" onsubmit={(event) => { event.preventDefault(); void changeUsername(); }}>
			<label>New username <input bind:value={newUsername} autocomplete="username" required minlength="3" maxlength="64" /></label>
			<label>Current password <input type="password" autocomplete="current-password" bind:value={renamePassword} required /></label>
			{#if renameError}<p class="inline-error" role="alert">{renameError}</p>{/if}
			<div class="actions"><Button type="submit" variant="primary" disabled={!!busy || newUsername.trim() === session.username}>Change username</Button></div>
		</form>
	</section>
	<section class="panel info-panel" aria-labelledby="ai-settings">
		<h2 id="ai-settings"><Sparkles size={17} /> AI connection</h2>
		{#if (!ai && checkingAI) || aiError}
			<State loading={checkingAI} error={aiError} retry={refreshauth} />
		{:else if ai?.connected}
			<p>{ai.accountType === 'chatgpt' ? 'A ChatGPT account is connected.' : 'An OpenAI API key is connected.'}</p>
		{:else if ai?.pendingLogin}
			<p>Waiting for ChatGPT authorization.</p>
		{:else}
			<p>{ai?.personalAccountAvailable ? 'Sign in with ChatGPT or connect an OpenAI API key.' : ai?.available ? 'Connect an OpenAI API key to enable AI.' : ai?.reason || 'Codex App Server is unavailable.'}</p>
		{/if}
		{#if ai?.loginError}<p class="inline-error" role="alert">{ai.loginError}</p>{/if}
		{#if disconnectError}<p class="inline-error" role="alert">{disconnectError}</p>{/if}
		<div class="actions">
			{#if ai?.connected}<Button onclick={disconnect} disabled={!!busy || checkingAI}>Disconnect</Button>
			{:else if ai?.available}<Button onclick={() => onassist()} disabled={checkingAI && !ai.pendingLogin}>{ai.pendingLogin ? 'Continue sign-in' : 'Connect'}</Button>
			{:else if !aiError}<Button onclick={refreshauth} disabled={checkingAI}>Check connection</Button>{/if}
		</div>
		{#if ai?.connected}<CodexUsage accountType={ai.accountType} />{/if}
	</section>
</div>

<section class="section" aria-labelledby="session-settings">
	<div class="section-heading"><h2 id="session-settings">Sessions</h2><Button onclick={loadSessions} disabled={sessionsLoading}><RefreshCw size={15} /> Refresh</Button></div>
	<State loading={sessionsLoading} error={sessionsError} empty={!sessions.length ? 'No active sessions.' : undefined} retry={loadSessions} />
	{#if !sessionsLoading && !sessionsError && sessions.length}
		<div class="table-panel">
			<table>
				<thead><tr><th>Session</th><th>Created</th><th>Expires</th><th><span class="sr-only">Action</span></th></tr></thead>
				<tbody>
					{#each sessions as item (item.id)}
						<tr>
							<td>{item.current ? 'This session' : 'Other session'}</td>
							<td>{formatDate(item.createdAt)}</td>
							<td>{formatDate(item.expiresAt)}</td>
							<td>{#if !item.current}<Button onclick={() => revoke(item)} disabled={!!busy}>Revoke</Button>{/if}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
</section>

<section class="section" aria-labelledby="audit-settings">
	<div class="section-heading"><h2 id="audit-settings">Audit log</h2><Button onclick={loadAudit} disabled={auditLoading}><RefreshCw size={15} /> Refresh</Button></div>
	<State loading={auditLoading} error={auditError} empty={!audit.length ? 'No audit entries.' : undefined} retry={loadAudit} />
	{#if !auditLoading && !auditError && audit.length}
		<div class="table-panel">
			<table>
				<thead><tr><th>Action</th><th>Target</th><th>Outcome</th><th>Time</th></tr></thead>
				<tbody>
					{#each audit as item}
						<tr><td>{item.action}</td><td>{item.target || '—'}</td><td>{item.outcome}</td><td>{formatDate(item.at)}</td></tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
</section>
