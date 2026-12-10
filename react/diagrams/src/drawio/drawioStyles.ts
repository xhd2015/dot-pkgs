/**
 * drawio's named styles, and the two shape names maxGraph spells differently.
 *
 * A draw.io cell style commonly starts with a bare style name — `ellipse;whiteSpace=wrap;html=1;`,
 * `swimlane;startSize=0;`, `text;html=1;`. draw.io resolves it against the stylesheet it loads
 * from its own `styles/default.xml` (`Graph.loadStylesheet`), and that named style is what sets
 * `shape` and `perimeter`. maxGraph loads no such table, so without the one below every bare name
 * silently becomes a rectangle: the palette's Ellipse, Diamond, Triangle, Swimlane and Text cells
 * all lose their shape.
 */
import type { CellStateStyle } from '@maxgraph/core';
import { ShapeRegistry, type Graph } from '@maxgraph/core';
import { DRAWIO_DEFAULT_STYLES } from './drawio-default-styles';

/**
 * The two default styles drawio puts in the same table are deliberately not
 * applied: they carry drawio's `default` sentinel colors and `shape=label`, and
 * replacing maxGraph's defaults with them paints plain rectangles black and
 * shifts their label by the label shape's image spacing.
 */
const SKIPPED_DEFAULT_STYLES = new Set(['defaultVertex', 'defaultEdge']);

const TAG = /<(\/?)([a-zA-Z]+)((?:\s+[a-zA-Z-]+="[^"]*")*)\s*(\/?)>/g;
const ATTRIBUTE = /([a-zA-Z-]+)="([^"]*)"/g;

type ParsedStyle = { name: string; extend: string; style: Record<string, string> };

/**
 * Reads the `<mxStylesheet><add as=… extend=…><add as= value=/></add></mxStylesheet>`
 * document drawio and mxGraph share.
 *
 * A hand-written scanner rather than DOMParser: the format is a fixed, tiny
 * subset of XML, and the table has to be checkable outside a browser.
 */
export function parseDrawioStyles(xml: string): Map<string, CellStateStyle> {
    const parsed: ParsedStyle[] = [];
    const stack: ParsedStyle[] = [];
    let lastIndex = 0;

    for (let match = TAG.exec(xml); match; match = TAG.exec(xml)) {
        const [, closing, tag, rawAttributes, selfClosing] = match;
        if (!closing) {
            const attributes: Record<string, string> = {};
            for (let attribute = ATTRIBUTE.exec(rawAttributes); attribute; attribute = ATTRIBUTE.exec(rawAttributes)) {
                attributes[attribute[1]] = attribute[2];
            }
            if (tag === 'add') {
                if (stack.length === 0) {
                    // A top-level <add as="name" extend="base">: one named style.
                    if (selfClosing) {
                        parsed.push({ name: attributes.as ?? '', extend: attributes.extend ?? '', style: {} });
                    } else {
                        stack.push({ name: attributes.as ?? '', extend: attributes.extend ?? '', style: {} });
                    }
                    lastIndex = TAG.lastIndex;
                    continue;
                }
                // A nested <add as="key" value="value"/> sets one property.
                const key = attributes.as ?? '';
                if (key) {
                    const parent = stack[stack.length - 1];
                    if (selfClosing) {
                        parent.style[key] = attributes.value ?? '';
                        lastIndex = TAG.lastIndex;
                        continue;
                    }
                    // The long form puts the value in text content: <add as="shape">rectangle</add>.
                    const close = xml.indexOf('</add>', TAG.lastIndex);
                    if (close >= 0) {
                        parent.style[key] = attributes.value ?? xml.slice(TAG.lastIndex, close).trim();
                        TAG.lastIndex = close + '</add>'.length;
                        lastIndex = TAG.lastIndex;
                        continue;
                    }
                }
            }
            lastIndex = TAG.lastIndex;
            continue;
        }
        if (tag === 'add' && stack.length > 0) {
            parsed.push(stack.pop()!);
        }
        lastIndex = TAG.lastIndex;
    }

    const byName = new Map(parsed.map((entry) => [entry.name, entry]));
    const styles = new Map<string, CellStateStyle>();
    const resolving = new Set<string>();
    const resolve = (name: string): CellStateStyle => {
        const cached = styles.get(name);
        if (cached) return cached;
        const entry = byName.get(name);
        if (!entry || resolving.has(name)) return {};
        resolving.add(name);
        const style: CellStateStyle = {
            ...(entry.extend ? resolve(entry.extend) : {}),
            ...entry.style,
        } as CellStateStyle;
        resolving.delete(name);
        styles.set(name, style);
        return style;
    };

    for (const entry of byName.keys()) {
        if (SKIPPED_DEFAULT_STYLES.has(entry)) continue;
        styles.set(entry, resolve(entry));
    }
    return styles;
}

/** Collects drawio's named styles into one graph's stylesheet (drawio's `loadStylesheet`). */
export function applyDrawioStyles(graph: Graph): string[] {
    const styles = parseDrawioStyles(DRAWIO_DEFAULT_STYLES);
    for (const [name, style] of styles) graph.getStylesheet().putCellStyle(name, style);
    return [...styles.keys()];
}

let aliasesRegistered = false;

/**
 * The shape names draw.io writes that maxGraph registers under another name.
 *
 * draw.io's UML palette and its default Cylinder template say `umlActor` and
 * `cylinder3`; maxGraph has the same drawings as `actor` and `cylinder`, and an
 * unknown name is not an error — `CellRenderer` quietly paints the cell's
 * bounding rectangle. Registering the draw.io spelling is the whole fix.
 */
export function registerDrawioShapeAliases(): void {
    if (aliasesRegistered) return;
    const aliases: [string, string][] = [
        ['umlActor', 'actor'],
        ['cylinder3', 'cylinder'],
    ];
    for (const [drawioName, maxgraphName] of aliases) {
        // draw.io's own class wins when it ships one (it does for both); the
        // alias only covers a build where the vendored shapes are not loaded.
        if (ShapeRegistry.get(drawioName)) continue;
        const ctor = ShapeRegistry.get(maxgraphName);
        if (ctor) ShapeRegistry.add(drawioName, ctor);
    }
    aliasesRegistered = true;
}
