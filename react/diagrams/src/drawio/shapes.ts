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
import { PerimeterRegistry, ShapeRegistry } from '@maxgraph/core';
import { DRAWIO_PERIMETERS } from './perimeters';
import { DRAWIO_SHAPES } from './vendor/drawio-shapes';

let registered = false;

/**
 * Registers every vendored draw.io shape and its edge perimeters. Runs once per
 * page.
 *
 * The perimeters are what keep an edge on the outline it can see: draw.io's
 * trapezoid, step, parallelogram, callout, lifeline and outline shapes each
 * carry one, and maxGraph only ships the five mxGraph perimeters.
 */
export function registerDrawioShapes(): void {
    if (registered) return;
    for (const [name, ctor] of DRAWIO_SHAPES) ShapeRegistry.add(name, ctor);
    for (const [name, perimeter] of DRAWIO_PERIMETERS) PerimeterRegistry.add(name, perimeter);
    registered = true;
}

/** The perimeter names the renderer knows because draw.io defined them. */
export function drawioPerimeterNames(): string[] {
    return DRAWIO_PERIMETERS.map(([name]) => name);
}

/** The shape names the renderer knows because draw.io defined them. */
export function drawioShapeNames(): string[] {
    return DRAWIO_SHAPES.map(([name]) => name);
}
