import { forwardRef, useEffect, useImperativeHandle, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from 'react'
import { DrawioDiagram } from './DrawioDiagram'
import type { DrawioViewportState } from './drawioGeometry'
import type { DrawioDiagramHandle } from './drawioViewportController'
import { extractDrawioPages } from './drawioXml'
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
  const [selectedPageId, setSelectedPageId] = useState<string | null>(null)
  const pages = useMemo(() => {
    try {
      return extractDrawioPages(xml).map((page) => ({ id: page.id, name: page.name }))
    } catch {
      return []
    }
  }, [xml])
  const found = pages.findIndex((page) => page.id === selectedPageId)
  const active = found >= 0 ? found : 0
  const activePageId = pages[active]?.id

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

  function selectPage(index: number) {
    const page = pages[index]
    if (!page) return
    if (page.id === activePageId) {
      diagram.current?.fit()
      return
    }
    setSelectedPageId(page.id)
    setViewport(null)
  }

  function onPageKey(event: ReactKeyboardEvent<HTMLButtonElement>, index: number) {
    if (event.key !== 'ArrowRight' && event.key !== 'ArrowLeft') return
    event.preventDefault()
    const next = (index + (event.key === 'ArrowRight' ? 1 : pages.length - 1)) % pages.length
    const sibling = event.currentTarget.parentElement?.children[next] as HTMLElement | undefined
    sibling?.focus()
    selectPage(next)
  }

  return (
    <div className={className ? `dpd-drawio-viewport ${className}` : 'dpd-drawio-viewport'}>
      {pages.length > 1 ? (
        <div className="dpd-drawio-pages">
          <div className="dpd-drawio-pages-strip" role="tablist" aria-label="Pages">
            {pages.map((page, index) => {
              const on = index === active
              return (
                <button
                  key={`${page.id}-${index}`}
                  type="button"
                  role="tab"
                  aria-selected={on}
                  tabIndex={on ? 0 : -1}
                  className={on ? 'dpd-drawio-page is-on' : 'dpd-drawio-page'}
                  onClick={() => selectPage(index)}
                  onKeyDown={(event) => onPageKey(event, index)}
                >{page.name}</button>
              )
            })}
          </div>
          <span className="dpd-drawio-pages-count" aria-live="polite">{active + 1} / {pages.length}</span>
        </div>
      ) : null}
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
        pageId={activePageId}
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
