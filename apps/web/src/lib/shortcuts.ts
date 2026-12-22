export const IS_APPLE_PLATFORM =
  typeof navigator !== 'undefined' &&
  /mac|iphone|ipad|ipod/i.test(navigator.platform || navigator.userAgent)

export const SEARCH_SHORTCUT = IS_APPLE_PLATFORM ? '⌘K' : 'Ctrl+K'
export const PASTE_SHORTCUT = IS_APPLE_PLATFORM ? '⌘V' : 'Ctrl+V'
