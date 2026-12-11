import { describe, expect, it } from 'vitest'
import { formatBytes, formatUptime } from './format'

describe('host metric formatting', () => {
  it('uses binary byte units, including zero', () => {
    expect(formatBytes(0)).toBe('0 B')
    expect(formatBytes(1024)).toBe('1 KiB')
    expect(formatBytes(8 * 1024 ** 3)).toBe('8 GiB')
  })

  it('formats uptime at display boundaries', () => {
    expect(formatUptime(59)).toBe('< 1 min')
    expect(formatUptime(3599)).toBe('59 min')
    expect(formatUptime(3600)).toBe('1h 0m')
    expect(formatUptime(90000)).toBe('1d 1h')
  })
})
