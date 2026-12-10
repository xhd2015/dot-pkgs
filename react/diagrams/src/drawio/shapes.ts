/**
 * draw.io's own shape classes, registered so `shape=process`, `shape=note`,
 * `shape=umlLifeline` and the rest draw what the author drew.
 *
 * maxGraph registers the sixteen shapes mxGraph itself shipped; draw.io adds
 * about a hundred more on top, and an unregistered name is not an error —
 * `CellRenderer` falls back to the cell's bounding rectangle, which is why a
 * process box, a document and a UML actor all used to render as plain boxes.
 *
 * The classes live in `vendor/drawio-shapes.ts` and are generated from
 * draw.io's own Shapes.js; nothing here restates their drawing.
 */
import { ShapeRegistry } from '@maxgraph/core';
import { DRAWIO_SHAPES } from './vendor/drawio-shapes';

let registered = false;

/** Registers every vendored draw.io shape. Runs once per page. */
export function registerDrawioShapes(): void {
    if (registered) return;
    for (const [name, ctor] of DRAWIO_SHAPES) ShapeRegistry.add(name, ctor);
    registered = true;
}

/** The shape names the renderer knows because draw.io defined them. */
export function drawioShapeNames(): string[] {
    return DRAWIO_SHAPES.map(([name]) => name);
}
