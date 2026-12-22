import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const toastSuccess = vi.fn()
const toastError = vi.fn()

vi.mock('vue-sonner', () => ({
  toast: {
    success: (...args: unknown[]) => toastSuccess(...args),
    error: (...args: unknown[]) => toastError(...args),
  },
}))

import { copyTextWithToast } from './useCopyTag'

describe('copyTextWithToast', () => {
  beforeEach(() => {
    toastSuccess.mockClear()
    toastError.mockClear()
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('returns true and shows success toast when navigator.clipboard.writeText resolves', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })

    const ok = await copyTextWithToast('pool:abc123', 'Copied pool:abc123')
    expect(ok).toBe(true)
    expect(writeText).toHaveBeenCalledWith('pool:abc123')
    expect(toastSuccess).toHaveBeenCalledTimes(1)
    expect(toastError).not.toHaveBeenCalled()
  })

  it('returns false and shows error toast when clipboard write rejects and execCommand returns false', async () => {
    vi.stubGlobal('navigator', {
      clipboard: { writeText: vi.fn().mockRejectedValue(new Error('denied')) },
    })
    const fakeEl = {
      value: '',
      style: {} as Record<string, string>,
      setAttribute: vi.fn(),
      select: vi.fn(),
    }
    vi.stubGlobal('document', {
      createElement: vi.fn(() => fakeEl),
      body: { appendChild: vi.fn(), removeChild: vi.fn() },
      execCommand: vi.fn(() => false),
    })

    const ok = await copyTextWithToast('pool:fail', 'Copied')
    expect(ok).toBe(false)
    expect(toastError).toHaveBeenCalledTimes(1)
    expect(toastSuccess).not.toHaveBeenCalled()
  })

  it('falls back to execCommand and returns true when it succeeds', async () => {
    vi.stubGlobal('navigator', {
      clipboard: { writeText: vi.fn().mockRejectedValue(new Error('denied')) },
    })
    const fakeEl = {
      value: '',
      style: {} as Record<string, string>,
      setAttribute: vi.fn(),
      select: vi.fn(),
    }
    const execCommand = vi.fn(() => true)
    vi.stubGlobal('document', {
      createElement: vi.fn(() => fakeEl),
      body: { appendChild: vi.fn(), removeChild: vi.fn() },
      execCommand,
    })

    const ok = await copyTextWithToast('pool:ok', 'Copied pool:ok')
    expect(ok).toBe(true)
    expect(execCommand).toHaveBeenCalledWith('copy')
    expect(toastSuccess).toHaveBeenCalledTimes(1)
    expect(toastError).not.toHaveBeenCalled()
  })
})
