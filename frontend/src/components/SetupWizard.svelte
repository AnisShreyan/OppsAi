<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { ArrowRight, Check, KeyRound } from '@lucide/svelte'
  import AccessLayout from './AccessLayout.svelte'
  import Button from './ui/Button.svelte'
  import { api, APIError, type DiscoverySource, type Host, type Session } from '$lib/api'
  import { formatPlatform } from '$lib/format'

  let { session, theme, toggleTheme, onSignIn, onOpenDashboard }: {
    session?: Session; theme: string; toggleTheme: () => void;
    onSignIn: (message: string) => void; onOpenDashboard: () => void
  } = $props()

  const steps = {
    welcome: { number: 1, title: 'Welcome to Opps AI' },
    administrator: { number: 2, title: 'Create your administrator' },
    server: { number: 3, title: 'Review your server' },
    ai: { number: 4, title: 'AI provider' },
    discovery: { number: 5, title: 'Local discovery' },
    security: { number: 6, title: 'Review security and access' },
    complete: { number: 7, title: 'Setup complete' },
  } as const
  const permissionLabels: Record<Session['permissions'][number], string> = {
    'session:read': 'View the current session',
    'session:revoke': 'Sign out of the current session',
    'password:change': 'Change the account password',
    'server:read': 'Read local server information',
    'setup:complete': 'Finish initial setup',
  }
  const discoveryLabels: Record<DiscoverySource, string> = {
    processes: 'Processes', listeners: 'Listening sockets', services: 'Linux services',
  }

  type Step = keyof typeof steps
  let step = $state<Step>()
  const current = $derived(step ?? (session ? 'server' : 'welcome'))
  let heading: HTMLHeadingElement
  let token = $state('')
  let username = $state('')
  let password = $state('')
  let confirmation = $state('')
  let pending = $state(false)
  let error = $state('')
  let host = $state<Host>()
  let hostError = $state('')
  let loadingHost = $state(false)
  let discoverySelection = $state<DiscoverySource[]>([])
  let useDiscoverySelection = $state(false)

  function go(next: Step) {
    error = ''
    step = next
    void tick().then(() => heading?.focus())
  }

  function signedOut(cause: unknown) {
    if (!(cause instanceof APIError) || cause.status !== 401) return false
    onSignIn('Your session ended. Sign in to resume setup.')
    return true
  }

  async function bootstrapError(cause: unknown, fallback: string) {
    if (cause instanceof APIError && cause.code === 'invalid_setup_token') {
      const status = await api.setupStatus().catch(() => undefined)
      if (status?.required === false) {
        token = ''
        onSignIn('Administrator setup is complete. Sign in to continue.')
        return
      }
      if (current === 'administrator') {
        token = ''
        go('welcome')
      }
    }
    error = cause instanceof Error ? cause.message : fallback
  }

  async function validateToken(event: SubmitEvent) {
    event.preventDefault()
    if (pending) return
    pending = true
    error = ''
    try {
      token = token.trim()
      await api.validateSetupToken(token)
      go('administrator')
    } catch (cause) {
      await bootstrapError(cause, 'Token validation failed.')
    } finally {
      pending = false
    }
  }

  async function createAdministrator(event: SubmitEvent) {
    event.preventDefault()
    if (pending) return
    error = ''
    const bytes = new TextEncoder().encode(password).length
    if (bytes < 12 || bytes > 256) {
      error = 'The password must be 12 to 256 bytes.'
      return
    }
    if (password !== confirmation) {
      error = 'The passwords do not match.'
      return
    }
    pending = true
    try {
      await api.setup({ token, username, password })
      token = ''
      onSignIn('Administrator created. Sign in to review your server.')
    } catch (cause) {
      await bootstrapError(cause, 'Administrator setup failed.')
    } finally {
      password = ''
      confirmation = ''
      pending = false
    }
  }

  async function loadHost() {
    loadingHost = true
    hostError = ''
    try {
      host = await api.host()
    } catch (cause) {
      if (!signedOut(cause)) {
        hostError = cause instanceof Error ? cause.message : 'Server information could not be loaded.'
      }
    } finally {
      loadingHost = false
    }
  }

  async function finish() {
    if (pending) return
    pending = true
    error = ''
    try {
      await api.completeSetup(useDiscoverySelection ? discoverySelection : undefined)
      go('complete')
    } catch (cause) {
      if (!signedOut(cause)) {
        error = cause instanceof Error ? cause.message : 'Setup could not be completed.'
      }
    } finally {
      pending = false
    }
  }

  onMount(() => {
    if (session) {
      discoverySelection = [...session.availableDiscoverySources]
      void loadHost()
    }
  })
</script>

<AccessLayout {theme} {toggleTheme}>
  <section class="access-card setup-card" aria-labelledby="setup-title">
    <p class="eyebrow"><KeyRound size={14} aria-hidden="true" /> Setup · Step {steps[current].number} of 7</p>
    <h1 id="setup-title" bind:this={heading} tabindex="-1">{steps[current].title}</h1>
    {#if current === 'welcome'}
      <p class="muted">On the host, run <code>opps setup</code> with the server's data directory. Enter the token it prints within 15 minutes.</p>
      <form onsubmit={validateToken}>
        <label>Setup token<input required bind:value={token} autocomplete="off" spellcheck="false" maxlength="128" /></label>
        {#if error}<p class="alert" role="alert">{error}</p>{/if}
        <Button type="submit" variant="primary" class="submit-button" disabled={pending}>
          {pending ? 'Validating…' : 'Validate token'} <ArrowRight size={16} aria-hidden="true" />
        </Button>
      </form>
    {:else if current === 'administrator'}
      <p class="muted">Create the account you’ll use to sign in and review the local installation.</p>
      <form onsubmit={createAdministrator}>
        <label>Username<input required bind:value={username} pattern={/[A-Za-z0-9_\-]{3,32}/.source} autocomplete="username" autocapitalize="none" maxlength="32" /></label>
        <label>Password<input required bind:value={password} type="password" autocomplete="new-password" maxlength="256" /></label>
        <label>Confirm password<input required bind:value={confirmation} type="password" autocomplete="new-password" maxlength="256" /></label>
        {#if error}<p class="alert" role="alert">{error}</p>{/if}
        <div class="setup-actions">
          <Button disabled={pending} onclick={() => { password = ''; confirmation = ''; go('welcome') }}>Back</Button>
          <Button type="submit" variant="primary" disabled={pending}>{pending ? 'Creating…' : 'Create administrator'}</Button>
        </div>
      </form>
    {:else if current === 'server'}
      {#if loadingHost}
        <p class="muted" role="status">Loading server information…</p>
      {:else if hostError}
        <p class="alert" role="alert">{hostError}</p>
        <Button onclick={loadHost}>Retry server check</Button>
      {:else if host}
        <dl class="setup-details">
          <div><dt>Hostname</dt><dd>{host.hostname || 'Unavailable'}</dd></div>
          <div><dt>Operating system</dt><dd>{formatPlatform(host.os)}</dd></div>
          <div><dt>Architecture</dt><dd>{host.architecture}</dd></div>
          <div><dt>Loopback listener</dt><dd><code>{host.listenAddress}</code></dd></div>
        </dl>
      {/if}
      <p class="setup-note muted">Set the listener and data directory on the host with <code>OPPS_ADDR</code> and <code>OPPS_DATA_DIR</code>.</p>
      <div class="setup-actions"><Button variant="primary" onclick={() => go('ai')}>Continue</Button></div>
    {:else if current === 'ai'}
      <p class="muted">AI providers are unavailable in this build. You can finish setup without an AI connection.</p>
      <div class="setup-actions">
        <Button onclick={() => go('server')}>Back</Button>
        <Button variant="primary" onclick={() => go('discovery')}>Continue without AI</Button>
      </div>
    {:else if current === 'discovery' && session}
      {#if session.availableDiscoverySources.length}
        <fieldset class="discovery-options">
          <legend>Inventories to show on the dashboard</legend>
          {#each session.availableDiscoverySources as source (source)}
            <label><input type="checkbox" value={source} bind:group={discoverySelection} /> {discoveryLabels[source]}</label>
          {/each}
        </fieldset>
      {:else}
        <p class="muted">Local discovery options are unavailable on this host.</p>
      {/if}
      <div class="setup-actions">
        <Button onclick={() => go('ai')}>Back</Button>
        <Button variant={session.availableDiscoverySources.length ? 'secondary' : 'primary'}
          onclick={() => { useDiscoverySelection = false; go('security') }}>Use defaults</Button>
        {#if session.availableDiscoverySources.length}
          <Button variant="primary" onclick={() => { useDiscoverySelection = true; go('security') }}>Use selection</Button>
        {/if}
      </div>
    {:else if current === 'security' && session}
      <dl class="setup-details">
        <div><dt>Signed-in account</dt><dd>{session.username}</dd></div>
        <div><dt>Role</dt><dd class="capitalize">{session.role}</dd></div>
        <div><dt>Browser access</dt><dd>Loopback only</dd></div>
        <div><dt>Authentication audit</dt><dd>Stored locally</dd></div>
      </dl>
      <h2 class="setup-permission-title">Account permissions</h2>
      <ul class="setup-permissions">
        {#each session.permissions as permission}
          <li><Check size={14} aria-hidden="true" /> {permissionLabels[permission]}</li>
        {/each}
      </ul>
      {#if error}<p class="alert" role="alert">{error}</p>{/if}
      <div class="setup-actions">
        <Button disabled={pending} onclick={() => go('discovery')}>Back</Button>
        <Button variant="primary" onclick={finish} disabled={pending}>{pending ? 'Finishing…' : 'Finish setup'}</Button>
      </div>
    {:else if current === 'complete'}
      <p class="muted">Your local dashboard is ready to use.</p>
      <div class="setup-actions"><Button variant="primary" onclick={onOpenDashboard}>Open dashboard</Button></div>
    {/if}
  </section>
</AccessLayout>
