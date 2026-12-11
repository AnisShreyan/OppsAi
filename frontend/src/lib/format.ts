export function formatBytes(bytes: number) {
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  const index = Math.min(Math.max(0, Math.floor(Math.log2(bytes) / 10)), units.length - 1)
  return `${(bytes / 1024 ** index).toLocaleString(undefined, { maximumFractionDigits: index ? 1 : 0 })} ${units[index]}`
}

export function formatUptime(seconds: number) {
  const minutes = Math.floor(seconds / 60)
  if (minutes < 1) return '< 1 min'
  if (minutes < 60) return `${minutes} min`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours}h ${minutes % 60}m`
  return `${Math.floor(hours / 24)}d ${hours % 24}h`
}

export function formatPlatform(os: string | undefined) {
  if (os === 'darwin') return 'macOS'
  if (os === 'linux') return 'Linux'
  return os || 'Unavailable'
}
