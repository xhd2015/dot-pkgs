/**
 * Pull an mxGraphModel out of a draw.io mxfile (plain or deflate+base64).
 * Run: bun src/drawio/drawioXml.test.ts
 */
import { inflateSync } from 'fflate'

const MODEL_OPEN = '<mxGraphModel'
const MODEL_CLOSE = '</mxGraphModel>'

export type DrawioPage = {
  id: string
  name: string
  model: string
}

/**
 * Every page of an mxfile, in file order. A plain `<mxGraphModel>` (or a
 * single-diagram wrapper) is one page.
 */
export function extractDrawioPages(xml: string): DrawioPage[] {
  const trimmed = (xml || '').trim()
  if (!trimmed) throw new Error('empty diagram')
  const pages: DrawioPage[] = []
  const diagram = /<diagram\b([^>]*)>([\s\S]*?)<\/diagram>/gi
  let match: RegExpExecArray | null
  while ((match = diagram.exec(trimmed))) {
    const attrs = match[1]
    const id = decodeEntities(readAttribute(attrs, 'id')) || `page-${pages.length + 1}`
    const name = decodeEntities(readAttribute(attrs, 'name')) || `Page ${pages.length + 1}`
    pages.push({ id, name, model: pageModel(match[2].trim()) })
  }
  if (pages.length > 0) return pages
  // A bare <mxGraphModel> (or a single-diagram legacy wrapper) is one page.
  const fromTag = sliceModel(trimmed)
  if (fromTag) return [{ id: 'page-1', name: 'Page 1', model: fromTag }]
  throw new Error('no mxGraphModel in draw.io file')
}

/** Kept for callers that only want the first page. */
export function extractMxGraphModel(xml: string): string {
  return extractDrawioPages(xml)[0].model
}

function readAttribute(attrs: string, name: string): string {
  const match = new RegExp(`(?:^|\\s)${name}\\s*=\\s*(?:"([^"]*)"|'([^']*)')`, 'i').exec(attrs)
  return match ? (match[1] ?? match[2] ?? '') : ''
}

function pageModel(inner: string): string {
  if (!inner) throw new Error('empty diagram page')
  if (inner.startsWith('<')) {
    const nested = sliceModel(inner) || (inner.includes(MODEL_OPEN) ? inner : '')
    if (nested) return nested
  }
  const inflated = inflateDrawioPayload(inner)
  const model = sliceModel(inflated) || inflated
  if (!model.includes(MODEL_OPEN)) throw new Error('inflated diagram is not an mxGraphModel')
  return model
}

function sliceModel(xml: string): string {
  const start = xml.indexOf(MODEL_OPEN)
  if (start < 0) return ''
  const end = xml.indexOf(MODEL_CLOSE, start)
  if (end < start) return ''
  return xml.slice(start, end + MODEL_CLOSE.length)
}

export function inflateDrawioPayload(payload: string): string {
  const compact = payload.replace(/\s+/g, '')
  const binary = Uint8Array.from(atob(compact), (c) => c.charCodeAt(0))
  let text = new TextDecoder().decode(inflateSync(binary))
  if (text.includes('%3C') || text.includes('%3c')) {
    try {
      text = decodeURIComponent(text)
    } catch {
      /* keep raw inflate */
    }
  }
  return text.trim()
}

/**
 * Turn every label into plain text.
 *
 * draw.io stores labels as HTML — `html=1` is the default in its own editor, and
 * Shift+Enter writes `<br>`. A renderer that puts a label into the page as HTML
 * is therefore executing markup from a file anyone can hand the host: a label
 * reading `<img src=x onerror=…>` runs script in the host's origin. Turning HTML
 * labels off makes maxGraph draw SVG text, but it also draws the tags
 * literally, so `<br>` becomes visible in the middle of a label.
 *
 * This is the bridge: keep the line breaks and the text, drop the markup. The
 * result is escaped back into the attribute, so no tag can survive — the worst
 * a missed construct can leave behind is more text.
 */
export function plainLabelModel(modelXml: string): string {
  return modelXml.replace(/(\bvalue=")([^"]*)(")/g, (_all, open: string, raw: string, close: string) =>
    open + encodeAttribute(htmlToText(decodeEntities(raw))) + close,
  )
}

const NAMED_ENTITIES: Record<string, string> = {
  amp: '&',
  lt: '<',
  gt: '>',
  quot: '"',
  apos: "'",
  nbsp: ' ',
}

function decodeEntities(text: string): string {
  return text.replace(/&(#x[0-9a-f]+|#[0-9]+|[a-z]+);/gi, (all, name: string) => {
    if (name[0] === '#') {
      const hex = name[1] === 'x' || name[1] === 'X'
      const code = hex ? Number.parseInt(name.slice(2), 16) : Number.parseInt(name.slice(1), 10)
      if (!Number.isFinite(code) || code <= 0 || code > 0x10ffff) return ''
      return String.fromCodePoint(code)
    }
    return NAMED_ENTITIES[name.toLowerCase()] ?? all
  })
}

function htmlToText(html: string): string {
  return html
    // The content of these is code, not a label: dropping the tags alone would
    // leave the script's own body on screen.
    .replace(/<(script|style)\b[^>]*>[\s\S]*?<\/\1\s*>/gi, '')
    .replace(/<br\s*\/?>/gi, '\n')
    // A block ends the line it holds, the way it does in the browser. draw.io
    // wraps every line of a multi-line label in its own <div>, so a pair of
    // them is one line break, not two: `</div><div>` collapses first.
    .replace(/<\/(div|p|li|tr)\s*>\s*<(div|p|li|tr)\b[^>]*>/gi, '\n')
    .replace(/<\/?(div|p|li|tr)\b[^>]*>/gi, '\n')
    .replace(/<[^>]*>/g, '')
    .replace(/[ \t]+\n/g, '\n')
    .replace(/\n{3,}/g, '\n\n')
    .trim()
}

function encodeAttribute(text: string): string {
  return text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/\n/g, '&#10;')
}
