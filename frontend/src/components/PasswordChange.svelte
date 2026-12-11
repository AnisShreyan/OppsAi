<script lang="ts">
  import { onMount } from 'svelte'
  import { api, APIError } from '$lib/api'
  import Button from './ui/Button.svelte'

  let { username, onClose, onLogout }: {
    username: string; onClose: () => void; onLogout: (notice: string) => void
  } = $props()

  let dialog: HTMLDialogElement
  let currentPassword = $state('')
  let newPassword = $state('')
  let confirmation = $state('')
  let pending = $state(false)
  let error = $state('')

  onMount(() => { dialog.showModal() })

  async function submit(event: SubmitEvent) {
    event.preventDefault()
    if (pending) return
    error = ''
    const bytes = new TextEncoder().encode(newPassword).length
    if (bytes < 12 || bytes > 256) {
      error = 'The new password must be 12 to 256 bytes.'
      return
    }
    if (newPassword !== confirmation) {
      error = 'The new passwords do not match.'
      return
    }

    pending = true
    try {
      await api.changePassword({ currentPassword, newPassword })
      onLogout('Password changed. Sign in with your new password.')
    } catch (cause) {
      if (cause instanceof APIError && cause.status === 401) {
        onLogout('Your session ended. Sign in to continue.')
      } else {
        error = cause instanceof Error ? cause.message : 'Password change failed.'
      }
    } finally {
      currentPassword = ''
      newPassword = ''
      confirmation = ''
      pending = false
    }
  }
</script>

<dialog bind:this={dialog} class="access-card password-dialog" aria-labelledby="password-title"
  aria-describedby="password-description" onclose={onClose} oncancel={(event) => { if (pending) event.preventDefault() }}>
  <h2 id="password-title">Change password</h2>
  <p class="muted" id="password-description">Changing your password signs you out of all sessions.</p>
  <form onsubmit={submit}>
    <input type="hidden" value={username} autocomplete="username" />
    <label>Current password<input type="password" required autocomplete="current-password" bind:value={currentPassword} disabled={pending} /></label>
    <label>New password<input type="password" required autocomplete="new-password" bind:value={newPassword} disabled={pending} /></label>
    <label>Confirm new password<input type="password" required autocomplete="new-password" bind:value={confirmation} disabled={pending} /></label>
    {#if error}<p class="alert" role="alert">{error}</p>{/if}
    <div class="password-actions">
      <Button onclick={() => { dialog.close() }} disabled={pending}>Cancel</Button>
      <Button type="submit" variant="primary" disabled={pending}>{pending ? 'Updating…' : 'Update password'}</Button>
    </div>
  </form>
</dialog>
