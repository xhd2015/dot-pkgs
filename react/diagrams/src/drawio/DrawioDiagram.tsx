import { forwardRef, useEffect, useImperativeHandle, useRef, useState } from 'react'
import { Graph, InternalEvent, ModelXmlSerializer, type FitPlugin } from '@maxgraph/core'
import '@maxgraph/core/css/common.css'
import { extractMxGraphModel, plainLabelModel } from './drawioXml'
import type { DrawioFitMode } from './drawioViewport'
import { attachDrawioViewport, type DrawioDiagramHandle } from './drawioViewportController'
import './DrawioDiagram.css'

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
  onReady?: (ready: boolean) => void
}

export const DrawioDiagram = forwardRef<DrawioDiagramHandle, DrawioDiagramProps>(function DrawioDiagram(
  { xml, fitMode = 'legacy', interactive = false, htmlLabels = true, ariaLabel = 'Drawio 图表', onReady }, ref,
) {
  const host = useRef<HTMLDivElement>(null)
  const controls = useRef<DrawioDiagramHandle | null>(null)
  const [error, setError] = useState('')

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
    onReady?.(false)
    setError('')
    el.replaceChildren()
    el.style.minWidth = ''
    el.style.height = ''
    delete el.dataset.drawioScale
    const trimmed = xml.trim()
    if (!trimmed) return
    try {
      const model = extractMxGraphModel(trimmed)
      // HTML labels reach the page as innerHTML, so a host that shows files it
      // did not write turns them into text (and keeps their line breaks).
      const modelXml = htmlLabels ? model : plainLabelModel(model)
      InternalEvent.disableContextMenu(el)
      graph = new Graph(el)
      graph.setEnabled(false)
      graph.setHtmlLabels(htmlLabels)
      // maxGraph keeps mxGraph's legacy defaults — a brown vertex label, a blue
      // edge label — while a draw.io author sees black unless the file chose a
      // color. Paint what the file's author saw.
      const sheet = graph.getStylesheet()
      sheet.getDefaultVertexStyle().fontColor = '#000000'
      sheet.getDefaultEdgeStyle().fontColor = '#000000'
      new ModelXmlSerializer(graph.getDataModel()).import(modelXml)
      if (fitMode === 'legacy') {
        const bounds = graph.getGraphBounds()
        const scale = graph.getView().getScale() || 1
        el.style.minWidth = `${Math.ceil(bounds.width / scale + 24)}px`
        graph.getPlugin<FitPlugin>('fit')?.fitCenter({ margin: 12 })
      } else {
        viewport = attachDrawioViewport(graph, el, fitMode, interactive)
        controls.current = viewport
      }
      onReady?.(true)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err))
    }
    return () => {
      controls.current = null
      viewport?.destroy()
      graph?.destroy()
    }
  }, [xml, fitMode, interactive, htmlLabels, onReady])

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
