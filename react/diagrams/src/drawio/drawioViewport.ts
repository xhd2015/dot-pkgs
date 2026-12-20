export type DrawioFitMode = 'legacy' | 'width' | 'contain'
export type DrawioBounds = { x: number; y: number; width: number; height: number }
export type DrawioTransform = { scale: number; x: number; y: number; height: number }
export type DrawioZoomLimits = { min: number; max: number }
export type DrawioViewportState = {
  scale: number
  fitScale: number
  /** Multiplier over the fitted scale: 1 is "the whole drawing fits". */
  zoom: number
  zoomed: boolean
}

export function fitDrawio(
  bounds: DrawioBounds,
  width: number,
  height: number,
  mode: 'width' | 'contain',
  padding = 12,
): DrawioTransform | null {
  if (![bounds.x, bounds.y, bounds.width, bounds.height, width, height, padding].every(Number.isFinite)) return null
  if (bounds.width <= 0 || bounds.height <= 0 || width <= padding * 2 || padding < 0) return null
  if (mode === 'contain' && height <= padding * 2) return null
  const scale = Math.min(1, (width - padding * 2) / bounds.width,
    mode === 'contain' ? (height - padding * 2) / bounds.height : Infinity)
  const fittedHeight = mode === 'width' ? Math.ceil(bounds.height * scale + padding * 2) : height
  return {
    scale,
    x: (width / scale - bounds.width) / 2 - bounds.x,
    y: (fittedHeight / scale - bounds.height) / 2 - bounds.y,
    height: fittedHeight,
  }
}

export function zoomDrawio(
  transform: DrawioTransform,
  factor: number,
  from: { x: number; y: number },
  to = from,
  limits?: Partial<DrawioZoomLimits>,
): DrawioTransform {
  if (!Number.isFinite(factor) || factor <= 0) return transform
  const min = Number.isFinite(limits?.min) ? limits!.min! : 0.005
  const max = Number.isFinite(limits?.max) ? limits!.max! : 8
  const scale = Math.max(min, Math.min(max, transform.scale * factor))
  return {
    ...transform,
    scale,
    x: to.x / scale - (from.x / transform.scale - transform.x),
    y: to.y / scale - (from.y / transform.scale - transform.y),
  }
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value))
}

/**
 * Keep the drawing inside the viewport: a drawing larger than the viewport in
 * either direction may pan, but its edges never come inside; a drawing smaller
 * than the viewport is centred in that direction.
 */
export function clampDrawioPan(
  transform: DrawioTransform,
  bounds: DrawioBounds,
  width: number,
  height: number,
): DrawioTransform {
  if (!(transform.scale > 0) || !(bounds.width > 0) || !(bounds.height > 0)
    || !(width > 0) || !(height > 0)) return transform
  const scaledWidth = bounds.width * transform.scale
  const scaledHeight = bounds.height * transform.scale
  const left = (bounds.x + transform.x) * transform.scale
  const top = (bounds.y + transform.y) * transform.scale
  const nextLeft = scaledWidth <= width
    ? (width - scaledWidth) / 2
    : clamp(left, width - scaledWidth, 0)
  const nextTop = scaledHeight <= height
    ? (height - scaledHeight) / 2
    : clamp(top, height - scaledHeight, 0)
  return {
    ...transform,
    x: nextLeft / transform.scale - bounds.x,
    y: nextTop / transform.scale - bounds.y,
  }
}

/**
 * The scale at which the drawing fills the viewport's height, never below the
 * fitted scale and never above the zoom limit. A drawing whose fit is already
 * height-bound stays at the fitted scale.
 */
export function fillDrawioHeight(
  bounds: DrawioBounds,
  height: number,
  fitScale: number,
  maxScale: number,
  padding = 12,
): number {
  if (!(bounds.height > 0) || !(height > padding * 2) || !(fitScale > 0)) return fitScale
  return clamp((height - padding * 2) / bounds.height, fitScale, Math.max(fitScale, maxScale))
}
