import type { Graph } from '@maxgraph/core'
import {
  clampDrawioPan,
  fillDrawioHeight,
  fitDrawio,
  zoomDrawio,
  type DrawioBounds,
  type DrawioTransform,
  type DrawioViewportState,
} from './drawioGeometry'

export type DrawioDiagramHandle = {
  fit: () => void
  zoomIn: () => void
  zoomOut: () => void
}

type Point = { x: number; y: number }

const MAX_ZOOM = 8
const FIT_EPSILON = 1.02

export function attachDrawioViewport(
  graph: Graph,
  el: HTMLDivElement,
  mode: 'width' | 'contain',
  interactive: boolean,
  onViewportChange?: (state: DrawioViewportState) => void,
): DrawioDiagramHandle & { destroy: () => void } {
  const viewport = el.parentElement!
  let frame = 0
  let destroyed = false
  let size = ''
  let measuredWidth = 0
  let measuredHeight = 0
  let bounds: DrawioBounds = { x: 0, y: 0, width: 0, height: 0 }
  let fitScale = 1
  let transform: DrawioTransform = { scale: 1, x: 0, y: 0, height: 0 }
  let lastState = ''
  const pointers = new Map<number, Point>()
  let tapStart: { x: number; y: number; moved: boolean } | null = null
  let lastTap = { time: 0, x: 0, y: 0 }
  let pointerType = 'mouse'

  function zoomLimits() {
    const min = fitScale > 0 ? fitScale : 0.005
    return { min, max: Math.min(8, min * MAX_ZOOM) }
  }

  function isZoomed(): boolean {
    return transform.scale > fitScale * FIT_EPSILON
  }

  function viewportState(): DrawioViewportState {
    return {
      scale: transform.scale,
      fitScale,
      zoom: fitScale > 0 ? transform.scale / fitScale : 1,
      zoomed: isZoomed(),
    }
  }

  function notify() {
    if (!onViewportChange) return
    const next = viewportState()
    const key = `${next.scale}|${next.fitScale}|${next.zoomed}`
    if (key === lastState) return
    lastState = key
    onViewportChange(next)
  }

  function apply(next: DrawioTransform) {
    const clamped = clampDrawioPan(next, bounds, viewport.clientWidth, viewport.clientHeight)
    transform = clamped
    graph.getView().scaleAndTranslate(clamped.scale, clamped.x, clamped.y)
    el.dataset.drawioScale = String(clamped.scale)
    el.dataset.drawioX = String(clamped.x)
    el.dataset.drawioY = String(clamped.y)
    const zoomed = isZoomed()
    el.classList.toggle('is-zoomed', interactive && zoomed)
    if (!zoomed) el.classList.remove('is-dragging')
    notify()
  }

  function measureBounds(): DrawioBounds {
    const graphBounds = graph.getGraphBounds()
    const view = graph.getView()
    const currentScale = view.getScale() || 1
    return {
      x: graphBounds.x / currentScale - view.translate.x,
      y: graphBounds.y / currentScale - view.translate.y,
      width: graphBounds.width / currentScale,
      height: graphBounds.height / currentScale,
    }
  }

  function fit() {
    if (destroyed) return
    bounds = measureBounds()
    const next = fitDrawio(bounds, viewport.clientWidth, viewport.clientHeight, mode)
    if (!next) return
    if (mode === 'width') el.style.height = `${next.height}px`
    fitScale = next.scale
    el.dataset.drawioFitScale = String(next.scale)
    apply(next)
  }

  function fill() {
    if (destroyed || !interactive) return
    if (isZoomed()) { fit(); return }
    const limits = zoomLimits()
    const target = fillDrawioHeight(bounds, viewport.clientHeight, fitScale, limits.max)
    if (target <= fitScale * FIT_EPSILON) return
    const width = viewport.clientWidth
    const height = viewport.clientHeight
    apply({
      scale: target,
      x: (width - bounds.width * target) / (2 * target) - bounds.x,
      y: (height - bounds.height * target) / (2 * target) - bounds.y,
      height: transform.height,
    })
  }

  function toggleFill() {
    if (isZoomed()) fit()
    else fill()
  }

  function schedule() {
    if (destroyed) return
    const width = viewport.clientWidth
    const height = viewport.clientHeight
    const nextSize = `${width}:${mode === 'contain' ? height : ''}`
    if (nextSize === size) return
    const previousWidth = measuredWidth || width
    const previousHeight = measuredHeight || height
    measuredWidth = width
    measuredHeight = height
    size = nextSize
    cancelAnimationFrame(frame)
    frame = requestAnimationFrame(() => refit(previousWidth, previousHeight))
  }

  function refit(previousWidth: number, previousHeight: number) {
    if (destroyed) return
    if (!isZoomed() || transform.height === 0) {
      fit()
      return
    }
    // Keep the drawing point that was in the middle of the viewport in the
    // middle, and keep the same zoom over the fitted scale.
    const centerX = previousWidth / 2 / transform.scale - transform.x
    const centerY = previousHeight / 2 / transform.scale - transform.y
    const zoom = fitScale > 0 ? transform.scale / fitScale : 1
    bounds = measureBounds()
    const base = fitDrawio(bounds, viewport.clientWidth, viewport.clientHeight, mode)
    if (!base) return
    if (mode === 'width') el.style.height = `${base.height}px`
    fitScale = base.scale
    el.dataset.drawioFitScale = String(base.scale)
    const limits = zoomLimits()
    const scale = Math.max(limits.min, Math.min(limits.max, base.scale * zoom))
    apply({
      scale,
      x: viewport.clientWidth / 2 / scale - centerX,
      y: viewport.clientHeight / 2 / scale - centerY,
      height: base.height,
    })
  }

  function center(): Point {
    return { x: viewport.clientWidth / 2, y: viewport.clientHeight / 2 }
  }

  function zoom(factor: number, from = center(), to = from) {
    if (destroyed) return
    apply(zoomDrawio(transform, factor, from, to, zoomLimits()))
  }

  function local(point: Point): Point {
    const rect = el.getBoundingClientRect()
    return { x: point.x - rect.left, y: point.y - rect.top }
  }

  function capturePointers() {
    if (pointers.size === 0) return
    for (const id of pointers.keys()) {
      try { el.setPointerCapture(id) } catch { /* pointer may already have ended */ }
    }
  }

  function down(event: PointerEvent) {
    if (event.pointerType === 'mouse' && event.button !== 0) return
    pointerType = event.pointerType || 'mouse'
    pointers.set(event.pointerId, { x: event.clientX, y: event.clientY })
    if (pointers.size === 1) {
      tapStart = { x: event.clientX, y: event.clientY, moved: false }
    } else {
      tapStart = null
    }
    if (isZoomed() || pointers.size > 1) {
      capturePointers()
      event.preventDefault()
    }
    if (isZoomed()) el.classList.add('is-dragging')
  }

  function move(event: PointerEvent) {
    if (!pointers.has(event.pointerId)) return
    const before = [...pointers.values()]
    const old = pointers.get(event.pointerId)!
    const point = { x: event.clientX, y: event.clientY }
    pointers.set(event.pointerId, point)
    if (tapStart && Math.hypot(point.x - tapStart.x, point.y - tapStart.y) > 10) tapStart.moved = true
    const after = [...pointers.values()]
    if (before.length >= 2) {
      const midpoint = (a: Point, b: Point): Point => ({ x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 })
      const distance = (a: Point, b: Point) => Math.hypot(a.x - b.x, a.y - b.y)
      const previousDistance = distance(before[0], before[1])
      if (previousDistance > 0) {
        zoom(distance(after[0], after[1]) / previousDistance,
          local(midpoint(before[0], before[1])), local(midpoint(after[0], after[1])))
      }
      event.preventDefault()
      return
    }
    if (isZoomed()) {
      apply({ ...transform,
        x: transform.x + (point.x - old.x) / transform.scale,
        y: transform.y + (point.y - old.y) / transform.scale,
      })
      event.preventDefault()
    }
  }

  function up(event: PointerEvent) {
    if (!pointers.has(event.pointerId)) return
    pointers.delete(event.pointerId)
    if (pointers.size === 0) {
      el.classList.remove('is-dragging')
      if (event.type === 'pointerup' && tapStart && !tapStart.moved && pointerType !== 'mouse') {
        const now = performance.now()
        if (now - lastTap.time < 320 && Math.hypot(event.clientX - lastTap.x, event.clientY - lastTap.y) < 28) {
          lastTap = { time: 0, x: 0, y: 0 }
          toggleFill()
        } else {
          lastTap = { time: now, x: event.clientX, y: event.clientY }
        }
      }
      tapStart = null
    } else if (pointers.size === 1) {
      tapStart = null
    }
  }

  function dblclick(event: MouseEvent) {
    if (pointerType !== 'mouse') return
    event.preventDefault()
    toggleFill()
  }

  function wheel(event: WheelEvent) {
    if (!(event.ctrlKey || event.metaKey)) return
    event.preventDefault()
    const delta = event.deltaY * (event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? viewport.clientHeight : 1)
    zoom(Math.exp(-Math.max(-500, Math.min(500, delta)) * 0.002), local({ x: event.clientX, y: event.clientY }))
  }

  function touchmove(event: TouchEvent) {
    if (event.touches.length > 1 || isZoomed()) event.preventDefault()
  }

  const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(schedule)
  observer?.observe(viewport)
  window.addEventListener('resize', schedule)
  if (interactive) {
    el.addEventListener('pointerdown', down)
    el.addEventListener('pointermove', move)
    el.addEventListener('pointerup', up)
    el.addEventListener('pointercancel', up)
    el.addEventListener('lostpointercapture', up)
    el.addEventListener('wheel', wheel, { passive: false })
    el.addEventListener('dblclick', dblclick)
    el.addEventListener('touchmove', touchmove, { passive: false })
  }
  schedule()

  return {
    fit,
    zoomIn: () => zoom(1.25),
    zoomOut: () => zoom(0.8),
    destroy() {
      destroyed = true
      cancelAnimationFrame(frame)
      observer?.disconnect()
      window.removeEventListener('resize', schedule)
      el.removeEventListener('pointerdown', down)
      el.removeEventListener('pointermove', move)
      el.removeEventListener('pointerup', up)
      el.removeEventListener('pointercancel', up)
      el.removeEventListener('lostpointercapture', up)
      el.removeEventListener('wheel', wheel)
      el.removeEventListener('dblclick', dblclick)
      el.removeEventListener('touchmove', touchmove)
      el.classList.remove('is-dragging', 'is-zoomed')
      pointers.clear()
    },
  }
}
