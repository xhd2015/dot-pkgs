import { forwardRef, useEffect, useImperativeHandle, useRef, useState } from 'react'
import { Graph, InternalEvent, ModelXmlSerializer, type FitPlugin } from '@maxgraph/core'
import '@maxgraph/core/css/common.css'
import { applyDrawioStyles, registerDrawioShapeAliases } from './drawioStyles'
import { registerDrawioShapes } from './shapes'
import { installDrawioSketch } from './sketch'
import { decodeLinkStyleValue, normalizeDrawioObjects } from './drawioObjects'
import { extractDrawioPages, plainLabelModel } from './drawioXml'
import type { DrawioFitMode, DrawioViewportState } from './drawioGeometry'
import { attachDrawioViewport, type DrawioDiagramHandle } from './drawioViewportController'
import './DrawioDiagram.css'

/** Only http(s) links are offered; a file must not hand the host a `javascript:` URL. */
function safeLink(value: string): string {
  const trimmed = value.trim()
  return /^https?:\/\//i.test(trimmed) ? trimmed : ''
}

export type DrawioDiagramProps = {
  xml: string
  fitMode?: DrawioFitMode
  interactive?: boolean
  /**
   * Draw labels as HTML, the way draw.io stores them. On by default, which is
   * what a diagram file expects.
   *
   * Off turns every label into plain SVG text. A host that shows files it did
   * not write — a viewer for any file in a checkout — must pass `false`: label
   * HTML reaches the page as `innerHTML`, so a label may carry
   * `<img onerror=…>` and run script in the host's origin. The flag is the
   * renderer's only decision about *content*; parsing and drawing are the same
   * either way.
   */
  htmlLabels?: boolean
  ariaLabel?: string
  /** A cell carries `link=https://…`: the host decides how to open it. */
  onLink?: (url: string) => void
  onReady?: (ready: boolean) => void
  /** The interactive viewport changed scale: lets the host show zoom / Fit. */
  onViewportChange?: (state: DrawioViewportState) => void
  /** Which mxfile page to draw; the first page when omitted or no longer present. */
  pageId?: string
}

export const DrawioDiagram = forwardRef<DrawioDiagramHandle, DrawioDiagramProps>(function DrawioDiagram(
  { xml, fitMode = 'legacy', interactive = false, htmlLabels = true, ariaLabel = 'Drawio 图表', onLink, onReady, onViewportChange, pageId }, ref,
) {
  const host = useRef<HTMLDivElement>(null)
  const controls = useRef<DrawioDiagramHandle | null>(null)
  const viewportChange = useRef(onViewportChange)
  const [error, setError] = useState('')

  useEffect(() => {
    viewportChange.current = onViewportChange
  }, [onViewportChange])

  useImperativeHandle(ref, () => ({
    fit: () => controls.current?.fit(),
    zoomIn: () => controls.current?.zoomIn(),
    zoomOut: () => controls.current?.zoomOut(),
  }), [])

  useEffect(() => {
    const el = host.current
    if (!el) return
    let graph: Graph | undefined
    let viewport: ReturnType<typeof attachDrawioViewport> | undefined
    let removeLinkListener: (() => void) | undefined
    let cancelled = false
    const cleanup = () => {
      cancelled = true
      controls.current = null
      removeLinkListener?.()
      viewport?.destroy()
      graph?.destroy()
    }
    onReady?.(false)
    setError('')
    el.replaceChildren()
    el.style.minWidth = ''
    el.style.height = ''
    delete el.dataset.drawioScale
    const trimmed = xml.trim()
    if (!trimmed) return cleanup
    try {
      // `<object>` wrappers carry the label and the link; fold them into the
      // mxCell before anything reads the model.
      const pages = extractDrawioPages(trimmed)
      const page = pageId == null ? pages[0] : pages.find((candidate) => candidate.id === pageId) ?? pages[0]
      const model = normalizeDrawioObjects(page.model)
      // HTML labels reach the page as innerHTML, so a host that shows files it
      // did not write turns them into text (and keeps their line breaks).
      const modelXml = htmlLabels ? model : plainLabelModel(model)
      InternalEvent.disableContextMenu(el)
      graph = new Graph(el)
      graph.setEnabled(false)
      graph.setHtmlLabels(htmlLabels)
      // drawio's own named stylesheet, its shape classes and its two spelling
      // aliases: without them a style that starts with a bare
      // `ellipse`/`swimlane`/`text` token — or names `process`/`umlActor` —
      // paints the cell's bounding rectangle.
      installDrawioSketch()
      registerDrawioShapes()
      registerDrawioShapeAliases()
      applyDrawioStyles(graph)
      // maxGraph keeps mxGraph's legacy defaults — a brown vertex label, a blue
      // edge label — while a draw.io author sees black unless the file chose a
      // color. Paint what the file's author saw.
      const sheet = graph.getStylesheet()
      sheet.getDefaultVertexStyle().fontColor = '#000000'
      sheet.getDefaultEdgeStyle().fontColor = '#000000'

      const draw = () => {
        if (cancelled || !graph) return
        new ModelXmlSerializer(graph.getDataModel()).import(modelXml)
        if (fitMode === 'legacy') {
          const bounds = graph.getGraphBounds()
          const scale = graph.getView().getScale() || 1
          el.style.minWidth = `${Math.ceil(bounds.width / scale + 24)}px`
          graph.getPlugin<FitPlugin>('fit')?.fitCenter({ margin: 12 })
        } else {
          viewport = attachDrawioViewport(graph, el, fitMode, interactive, (state) => viewportChange.current?.(state))
          controls.current = viewport
        }
        onReady?.(true)
      }

      if (onLink) {
        // A link lives in the cell style, not in a DOM anchor: the graph is
        // read-only, so the host maps a click back to the cell under it.
        const openLink = (event: MouseEvent) => {
          if (!graph) return
          const bounds = el.getBoundingClientRect()
          const cell = graph.getCellAt(event.clientX - bounds.left, event.clientY - bounds.top)
          const link = decodeLinkStyleValue(String((cell?.getStyle() as Record<string, unknown> | undefined)?.link ?? ''))
          const url = safeLink(link)
          if (url) onLink(url)
        }
        el.addEventListener('click', openLink)
        removeLinkListener = () => el.removeEventListener('click', openLink)
      }

      // A library shape (`shape=mxgraph.basic.document`) needs its stencil pack,
      // which is a separate chunk: a diagram of plain boxes should not pay for it.
      if (modelXml.includes('shape=mxgraph.')) {
        void import('./stencils/register')
          .then((stencils) => stencils.registerDrawioStencils())
          .catch(() => undefined)
          .then(draw)
      } else {
        draw()
      }
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err))
    }
    return cleanup
  }, [xml, fitMode, interactive, htmlLabels, onLink, onReady, pageId])
  return (
    <div className="dpd-drawio-shell" data-fit={fitMode}>
      {error ? <div className="dpd-drawio-error" role="alert">{error}</div> : null}
      <div className="dpd-drawio-scroll">
        <div ref={host} className={interactive ? 'dpd-drawio is-interactive' : 'dpd-drawio'}
          hidden={Boolean(error)} role="img" aria-label={ariaLabel} />
      </div>
    </div>
  )
})
