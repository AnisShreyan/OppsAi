<script lang="ts">
  import { onMount } from 'svelte'
  import { Activity, Archive, BellRing, BookOpen, Boxes, ChevronRight, CircleAlert, Clock3, Container,
    Cpu, Database, FileText, Folder, Globe, HardDrive, KeyRound, LayoutDashboard, LogOut, MemoryStick, Moon,
    Network, RefreshCw, Rocket, Server, Settings, Shield, Sparkles, Sun, Terminal } from '@lucide/svelte'
  import Brand from './Brand.svelte'
  import PasswordChange from './PasswordChange.svelte'
  import Metric from './Metric.svelte'
  import NetworkInterfaces from './NetworkInterfaces.svelte'
  import ProcessInventory from './ProcessInventory.svelte'
  import ListeningSockets from './ListeningSockets.svelte'
  import ServiceInventory from './ServiceInventory.svelte'
  import Button from './ui/Button.svelte'
  import { api, APIError, type DiscoverySource, type Host } from '$lib/api'
  import { formatBytes, formatPlatform, formatUptime } from '$lib/format'

  let { username, canChangePassword, discoverySources, theme, toggleTheme, onLogout }: {
    username: string; canChangePassword: boolean; discoverySources: DiscoverySource[] | null;
    theme: string; toggleTheme: () => void; onLogout: (notice?: string) => void
  } = $props()

  const sections = [
    { label: 'Infrastructure', items: [[Server, 'Servers'], [Folder, 'Projects'], [Rocket, 'Deployments'],
      [Container, 'Containers'], [Database, 'Databases'], [Globe, 'Domains']] },
    { label: 'Operations', items: [[Activity, 'Monitoring'], [FileText, 'Logs'], [CircleAlert, 'Incidents'],
      [BellRing, 'Automations'], [Archive, 'Backups']] },
    { label: 'Workspace', items: [[Sparkles, 'AI Workspace'], [BookOpen, 'Knowledge Base'], [Terminal, 'Terminal'],
      [Boxes, 'File Manager'], [Shield, 'Security'], [Settings, 'Settings']] },
  ] as const

  let host = $state<Host>()
  let version = $state('')
  let health = $state<'checking' | 'ready' | 'unavailable'>('checking')
  let pending = $state(false)
  let loggingOut = $state(false)
  let changingPassword = $state(false)
  let error = $state('')
  let refreshed = $state('')

  async function refresh() {
    if (pending) return
    pending = true
    error = ''
    const [hostResult, readyResult, versionResult] = await Promise.allSettled([api.host(), api.ready(), api.version()])
    health = readyResult.status === 'fulfilled' ? 'ready' : 'unavailable'
    if (versionResult.status === 'fulfilled') version = versionResult.value.version
    if (hostResult.status === 'fulfilled') {
      host = hostResult.value
      refreshed = new Date().toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit', second: '2-digit' })
    } else if (hostResult.reason instanceof APIError && hostResult.reason.status === 401) {
      onLogout()
    } else {
      error = hostResult.reason instanceof Error ? hostResult.reason.message : 'Host information could not be loaded.'
    }
    pending = false
  }

  async function logout() {
    loggingOut = true
    try {
      await api.logout()
      onLogout()
    } catch (cause) {
      error = cause instanceof Error ? cause.message : 'Sign-out failed.'
    } finally {
      loggingOut = false
    }
  }

  onMount(() => { void refresh() })

  const percent = (value: number | null | undefined) => value == null ? '—' : `${Math.round(value)}%`
</script>

{#snippet cpuIcon()}<Cpu size={17} aria-hidden="true" />{/snippet}
{#snippet memoryIcon()}<MemoryStick size={17} aria-hidden="true" />{/snippet}
{#snippet diskIcon()}<HardDrive size={17} aria-hidden="true" />{/snippet}
{#snippet clockIcon()}<Clock3 size={17} aria-hidden="true" />{/snippet}

<div class="dashboard">
  <a class="skip" href="#main-content">Skip to content</a>
  <aside class="sidebar">
    <Brand />
    <nav aria-label="Workspace">
      <a class="nav-link active" href="/overview" aria-current="page"><LayoutDashboard size={17} aria-hidden="true" /> Overview</a>
      {#each sections as section}
        <div class="nav-group">
          <p>{section.label}</p>
          {#each section.items as [Icon, label]}
            <span class="nav-link future" aria-disabled="true" title="Planned"><Icon size={16} aria-hidden="true" /> {label}</span>
          {/each}
        </div>
      {/each}
    </nav>
    <div class="sidebar-footer"><span class="local-dot"></span> Local installation</div>
  </aside>
  <div class="workspace">
    <header class="topbar">
      <div class="breadcrumbs"><span>Workspace</span><ChevronRight size={14} aria-hidden="true" /><span>Overview</span></div>
      <div class="top-actions">
        <span class="top-host"><Server size={15} aria-hidden="true" /> {host?.hostname || 'Local host'}</span>
        <Button variant="ghost" class="icon-button" onclick={toggleTheme} aria-label={theme === 'dark' ? 'Use light theme' : 'Use dark theme'}>
          {#if theme === 'dark'}<Sun size={17} aria-hidden="true" />{:else}<Moon size={17} aria-hidden="true" />{/if}
        </Button>
        <span class="avatar" title={username} aria-label={username}>{username.slice(0, 2).toUpperCase()}</span>
        {#if canChangePassword}
          <Button variant="ghost" class="icon-button" onclick={() => { changingPassword = true }}
            aria-label="Change password" title="Change password"><KeyRound size={16} aria-hidden="true" /></Button>
        {/if}
        <Button variant="ghost" class="icon-button" onclick={logout} disabled={loggingOut} aria-label="Sign out"><LogOut size={16} aria-hidden="true" /></Button>
      </div>
    </header>
    <main id="main-content" class="content">
      <div class="page-heading">
        <div><h1>Overview</h1><p class="muted">Health and resource usage for this host.</p></div>
        <Button onclick={refresh} disabled={pending}><RefreshCw size={15} aria-hidden="true" /> {pending ? 'Refreshing…' : 'Refresh'}</Button>
      </div>
      <div class="status-bar" role="status">
        <span class:status-ok={health === 'ready'} class:status-error={health === 'unavailable'} class="status"><span></span>
          {health === 'ready' ? 'Platform ready' : health === 'checking' ? 'Checking platform' : 'Platform unavailable'}
        </span>
        {#if refreshed}<span class="muted">Updated {refreshed}</span>{/if}
      </div>
      {#if error}<p class="alert" role="alert">{error}</p>{/if}
      <div class="metrics" aria-label="Host resource usage">
        <Metric label="CPU usage" icon={cpuIcon} value={percent(host?.cpuPercent)} percent={host?.cpuPercent ?? null} detail={host?.cpuPercent == null ? 'Sample unavailable' : 'Across all cores'} />
        <Metric label="Memory" icon={memoryIcon} value={percent(host?.memory?.percent)} percent={host?.memory?.percent ?? null} detail={host?.memory ? `${formatBytes(host.memory.usedBytes)} of ${formatBytes(host.memory.totalBytes)}` : 'Sample unavailable'} />
        <Metric label="Data disk" icon={diskIcon} value={percent(host?.dataDisk?.percent)} percent={host?.dataDisk?.percent ?? null} detail={host?.dataDisk ? `${formatBytes(host.dataDisk.usedBytes)} of ${formatBytes(host.dataDisk.totalBytes)}` : 'Sample unavailable'} />
        <Metric label="System uptime" icon={clockIcon} value={host?.uptimeSeconds == null ? '—' : formatUptime(host.uptimeSeconds)} detail="Since the last host boot" />
      </div>
      <div class="details-grid">
        <section class="panel">
          <h2><Server size={17} aria-hidden="true" /> Host details</h2>
          <dl>
            <div><dt>Hostname</dt><dd>{host?.hostname || 'Unavailable'}</dd></div>
            <div><dt>Operating system</dt><dd>{formatPlatform(host?.os)}</dd></div>
            <div><dt>Architecture</dt><dd>{host?.architecture || 'Unavailable'}</dd></div>
            <div><dt>Platform version</dt><dd>{version || 'Unavailable'}</dd></div>
            <div>
              <dt>Load averages</dt>
              <dd class="load-averages">
                {#if host?.loadAverages}
                  {#each [
                    { value: host.loadAverages.oneMinute, label: '1 min' },
                    { value: host.loadAverages.fiveMinutes, label: '5 min' },
                    { value: host.loadAverages.fifteenMinutes, label: '15 min' },
                  ] as { value, label }}
                    <span>{label} <strong>{value.toFixed(2)}</strong></span>
                  {/each}
                {:else}
                  {pending && !host ? 'Loading…' : 'Unavailable'}
                {/if}
              </dd>
            </div>
          </dl>
        </section>
        <section class="panel">
          <h2><Network size={17} aria-hidden="true" /> Workspace services</h2>
          <dl>
            <div><dt>Project discovery</dt><dd>Planned</dd></div>
            <div><dt>Containers</dt><dd>Planned</dd></div>
            <div><dt>Incidents and activity</dt><dd>Planned</dd></div>
            <div><dt>AI connection</dt><dd>Not configured</dd></div>
          </dl>
        </section>
      </div>
      {#if discoverySources == null || discoverySources.includes('processes')}
        <ProcessInventory {onLogout} />
      {/if}
      {#if discoverySources == null || discoverySources.includes('listeners')}
        <ListeningSockets {onLogout} />
      {/if}
      {#if discoverySources == null || discoverySources.includes('services')}
        <ServiceInventory {onLogout} />
      {/if}
      <NetworkInterfaces interfaces={host?.networkInterfaces} loading={pending && !host} />
    </main>
  </div>
</div>

{#if canChangePassword && changingPassword}
  <PasswordChange {username} onClose={() => { changingPassword = false }} {onLogout} />
{/if}
