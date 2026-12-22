export interface PinchPoint {
  x: number
  y: number
}

export function pinchDistance(a: PinchPoint, b: PinchPoint): number {
  return Math.hypot(b.x - a.x, b.y - a.y)
}

export function pinchMidpoint(a: PinchPoint, b: PinchPoint): PinchPoint {
  return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }
}

export function safeSetPointerCapture(el: Element | null, pointerId: number) {
  if (!el) return
  try {
    el.setPointerCapture(pointerId)
  } catch {
    // Pointer may already be released or canceled on touch devices.
  }
}

export function safeReleasePointerCapture(el: Element | null, pointerId: number) {
  if (!el) return
  try {
    if (el.hasPointerCapture(pointerId)) {
      el.releasePointerCapture(pointerId)
    }
  } catch {
    // Ignore stale pointer release errors.
  }
}
