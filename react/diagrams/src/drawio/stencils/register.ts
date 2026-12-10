/**
 * draw.io's stencil libraries, registered for the cells that name them.
 *
 * A library shape is written as `shape=mxgraph.<pack>.<shape>` (`mxgraph.basic.document`,
 * `mxgraph.bpmn.task`). maxGraph looks that name up in `StencilShapeRegistry`
 * before the built-in shapes and draws the stencil definition found there; its
 * {@link StencilShape} reads the same `<shape>` XML draw.io ships. So loading a
 * pack is the whole fix for a whole library.
 *
 * The packs are a separate, lazily imported chunk: a diagram made of boxes and
 * arrows should not pay 150 KB for the flowchart and BPMN libraries.
 */
import { StencilShapeRegistry, StencilShape } from '@maxgraph/core';
import { DRAWIO_STENCIL_PACKS } from './packs.generated';

const PACK_PREFIX = 'mxgraph.';

/**
 * The registry key for one library shape. draw.io's mxStencilRegistry lower-cases
 * the pack name and turns spaces in a shape name into underscores, so a cell
 * style says `mxgraph.bpmn.business_rule_task`.
 */
export function stencilKey(packName: string, shapeName: string): string {
    return `${packName.replace(/[.\s]+$/, '').toLowerCase()}.${shapeName.replace(/ /g, '_').toLowerCase()}`;
}

let loaded = false;
const shapeCounts = new Map<string, number>();

/**
 * Registers every vendored pack. Returns the number of shapes registered per
 * pack, which is what a caller can report when a diagram still paints boxes.
 */
export function registerDrawioStencils(): Map<string, number> {
    if (loaded) return shapeCounts;
    const parser = new DOMParser();
    for (const pack of DRAWIO_STENCIL_PACKS) {
        const document = parser.parseFromString(pack.xml, 'text/xml');
        const shapes = document.documentElement;
        // draw.io's mxStencilRegistry.parseStencilSet: the pack name and the
        // shape name are both written lower-case, and spaces become
        // underscores. That is the key a cell style names:
        // `mxgraph.basic.4_point_star`, `mxgraph.bpmn.business_rule_task`.
        const prefix = (shapes.getAttribute('name') ?? PACK_PREFIX + pack.name).replace(/[.\s]+$/, '');
        let count = 0;
        for (const shape of Array.from(shapes.querySelectorAll('shape'))) {
            const name = shape.getAttribute('name');
            if (!name) continue;
            StencilShapeRegistry.add(stencilKey(prefix, name), new StencilShape(shape));
            count += 1;
        }
        shapeCounts.set(pack.name, count);
    }
    loaded = true;
    return shapeCounts;
}

/** True when a model asks for a stencil shape, so the packs are worth loading. */
export function modelUsesStencils(modelXml: string): boolean {
    return /shape=mxgraph\./.test(modelXml);
}
