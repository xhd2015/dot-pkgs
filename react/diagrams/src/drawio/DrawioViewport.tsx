import { forwardRef, useEffect, useImperativeHandle, useRef, useState } from 'react'
import { DrawioDiagram } from './DrawioDiagram'
import type { DrawioViewportState } from './drawioGeometry'
import type { DrawioDiagramHandle } from './drawioViewportController'
import './DrawioViewport.css'

export type DrawioViewportHandle = {
  fit: () => void
  zoomIn: () => void
  zoomOut: () => void
}

export type DrawioViewportProps = {
  xml: string
  htmlLabels?: boolean
  ariaLabel?: string
  onLink?: (url: string) => void
  onReady?: (ready: boolean) => void
  /** Fired when the zoomed state or scale changes; panning does not fire it. */
  onViewportChange?: (state: DrawioViewportState) => void
  /** Extra class on the root, so a host can override the `--dpd-drawio-fit-*` tokens. */
  className?: string
  /** The word on the Fit pill; defaults to "Fit". */
  fitLabel?: string
}

/**
 * A pane-filling draw.io viewport: the fitted drawing is the minimum scale, a
 * pinch zooms about the fingers, a drag pans once zoomed, and the Fit pill
 * returns to the fitted scale.
 *
 * The host gives the root a bounded height; the shell and canvas fill it. The
 * pill is rendered here, not by each host, so every caller gets the same
 * visibility and hit target.
 */
export const DrawioViewport = forwardRef<DrawioViewportHandle, DrawioViewportProps>(function DrawioViewport(
  { xml, htmlLabels = true, ariaLabel = 'Drawio 图表', onLink, onReady, onViewportChange, className, fitLabel = 'Fit' }, ref,
) {
  const diagram = useRef<DrawioDiagramHandle | null>(null)
  const change = useRef(onViewportChange)
  const [viewport, setViewport] = useState<DrawioViewportState | null>(null)

  useEffect(() => {
    change.current = onViewportChange
  }, [onViewportChange])

  useImperativeHandle(ref, () => ({
    fit: () => diagram.current?.fit(),
    zoomIn: () => diagram.current?.zoomIn(),
    zoomOut: () => diagram.current?.zoomOut(),
  }), [])

  function handleViewportChange(state: DrawioViewportState) {
    setViewport(state)
    change.current?.(state)
  }

  return (
    <div className={className ? `dpd-drawio-viewport ${className}` : 'dpd-drawio-viewport'}>
      <DrawioDiagram
        ref={diagram}
        xml={xml}
        fitMode="contain"
        interactive
        htmlLabels={htmlLabels}
        ariaLabel={ariaLabel}
        onLink={onLink}
        onReady={onReady}
        onViewportChange={handleViewportChange}
      />
      {viewport?.zoomed ? (
        <button
          type="button"
          className="dpd-drawio-fit"
          onClick={() => diagram.current?.fit()}
          onPointerDown={(event) => event.stopPropagation()}
        >
          <span className="dpd-drawio-zoom">{viewport.zoom.toFixed(1)}×</span> · {fitLabel}
        </button>
      ) : null}
    </div>
  )
})
