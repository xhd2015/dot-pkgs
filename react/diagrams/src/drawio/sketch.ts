/**
 * draw.io's hand-drawn look, ported from its Shapes.js.
 *
 * A `comic=1` cell is painted with its straight lines broken into jittered
 * segments, a little like a sketch. draw.io does it by swapping the canvas
 * methods for a `HandJiggle` wrapper before the shape paints and restoring them
 * afterwards; maxGraph calls `beforePaint`/`afterPaint` around every paint, so
 * the same hook works here.
 *
 * `sketch=1` (the rought.js-backed style) is a different renderer in draw.io and
 * is not covered by this port: the diagram falls back to clean lines.
 */
import { RectangleShape, Shape, type AbstractCanvas2D } from '@maxgraph/core';
import { mxConstants, mxUtils } from './mx-compat';
import { RoughCanvas } from './rough';

type Point = { x: number; y: number };

/** draw.io's `Editor.sketchDefaultJiggle`. */
const DEFAULT_JIGGLE = 1.5;

class HandJiggle {
    private canvas: AbstractCanvas2D;
    private readonly variation: number;
    private readonly maxSegments = 10000;
    private lastX: number | null = null;
    private lastY: number | null = null;
    private firstX: number | null = null;
    private firstY: number | null = null;

    private readonly original: {
        lineTo: AbstractCanvas2D['lineTo'];
        moveTo: AbstractCanvas2D['moveTo'];
        close: AbstractCanvas2D['close'];
        quadTo: AbstractCanvas2D['quadTo'];
        curveTo: AbstractCanvas2D['curveTo'];
        arcTo: AbstractCanvas2D['arcTo'];
    };

    constructor(canvas: AbstractCanvas2D, variation: number) {
        this.canvas = canvas;
        this.variation = Number.isFinite(variation) ? variation : DEFAULT_JIGGLE;
        // Avoids "spikes" in the output.
        canvas.setLineJoin('round');
        canvas.setLineCap('round');
        this.original = {
            lineTo: canvas.lineTo,
            moveTo: canvas.moveTo,
            close: canvas.close,
            quadTo: canvas.quadTo,
            curveTo: canvas.curveTo,
            arcTo: canvas.arcTo,
        };
        canvas.lineTo = this.lineTo.bind(this) as AbstractCanvas2D['lineTo'];
        canvas.moveTo = this.moveTo.bind(this) as AbstractCanvas2D['moveTo'];
        canvas.close = this.close.bind(this) as AbstractCanvas2D['close'];
        canvas.quadTo = this.quadTo.bind(this) as AbstractCanvas2D['quadTo'];
        canvas.curveTo = this.curveTo.bind(this) as AbstractCanvas2D['curveTo'];
        canvas.arcTo = this.arcTo.bind(this);
    }

    moveTo(endX: number, endY: number): void {
        this.original.moveTo.call(this.canvas, endX, endY);
        this.lastX = this.firstX = endX;
        this.lastY = this.firstY = endY;
    }

    close(): void {
        if (this.firstX != null && this.firstY != null) this.lineTo(this.firstX, this.firstY);
        this.original.close.call(this.canvas);
    }

    quadTo(x1: number, y1: number, x2: number, y2: number): void {
        this.original.quadTo.call(this.canvas, x1, y1, x2, y2);
        this.lastX = x2;
        this.lastY = y2;
    }

    curveTo(x1: number, y1: number, x2: number, y2: number, x3: number, y3: number): void {
        this.original.curveTo.call(this.canvas, x1, y1, x2, y2, x3, y3);
        this.lastX = x3;
        this.lastY = y3;
    }

    arcTo(rx: number, ry: number, angle: number, largeArcFlag: boolean, sweepFlag: boolean, x: number, y: number): void {
        this.original.arcTo.call(this.canvas, rx, ry, angle, largeArcFlag, sweepFlag, x, y);
        this.lastX = x;
        this.lastY = y;
    }

    lineTo(endX: number, endY: number): void {
        if (this.lastX == null || this.lastY == null) {
            this.original.lineTo.call(this.canvas, endX, endY);
            this.lastX = endX;
            this.lastY = endY;
            return;
        }
        const dx = Math.abs(endX - this.lastX);
        const dy = Math.abs(endY - this.lastY);
        const dist = Math.sqrt(dx * dx + dy * dy);
        if (dist < 2) {
            this.original.lineTo.call(this.canvas, endX, endY);
            this.lastX = endX;
            this.lastY = endY;
            return;
        }
        // Limits the number of segments for huge sizes.
        let segments = Math.min(Math.round(dist / 10), this.maxSegments);
        let variation = this.variation;
        if (segments < 5) {
            segments = 5;
            variation /= 3;
        }
        const sign = (value: number) => (value ? (value < 0 ? -1 : 1) : 0);
        const stepX = (sign(endX - this.lastX) * dx) / segments;
        const stepY = (sign(endY - this.lastY) * dy) / segments;
        const fx = dx / dist;
        const fy = dy / dist;
        for (let segment = 0; segment < segments; segment++) {
            const x = stepX * segment + this.lastX;
            const y = stepY * segment + this.lastY;
            const offset = (Math.random() - 0.5) * variation;
            this.original.lineTo.call(this.canvas, x - offset * fy, y - offset * fx);
        }
        this.original.lineTo.call(this.canvas, endX, endY);
        this.lastX = endX;
        this.lastY = endY;
    }

    destroy(): void {
        this.canvas.lineTo = this.original.lineTo;
        this.canvas.moveTo = this.original.moveTo;
        this.canvas.close = this.original.close;
        this.canvas.quadTo = this.original.quadTo;
        this.canvas.curveTo = this.original.curveTo;
        this.canvas.arcTo = this.original.arcTo;
    }
}

/** draw.io's `createComicCanvas`: the jiggle amount a cell asks for. */
function jiggleAmount(style: unknown): number {
    const amount = Number(styleValue(style, 'jiggle') ?? DEFAULT_JIGGLE);
    return Number.isFinite(amount) ? amount : DEFAULT_JIGGLE;
}

type Jiggle = HandJiggle | RoughCanvas;
type JiggleCanvas = AbstractCanvas2D & { handJiggle?: Jiggle };

function styleValue(style: unknown, key: string): string | null {
    if (!style || typeof style !== 'object') return null;
    const value = (style as Record<string, unknown>)[key];
    return value == null ? null : String(value);
}

/**
 * draw.io also re-paints plain rectangles for the comic style: a rectangle drawn
 * with the canvas' `rect()` helper would keep clean edges, so it is emitted as an
 * explicit path, which the jiggling lineTo then roughens.
 */
const rectanglePaint = RectangleShape.prototype.paintBackground;
RectangleShape.prototype.paintBackground = function paintBackground(
    this: RectangleShape,
    c: AbstractCanvas2D,
    x: number,
    y: number,
    w: number,
    h: number,
): void {
    const jiggle = (c as JiggleCanvas).handJiggle;
    // The rough canvas records `rect()` itself, so a sketch keeps the plain
    // rectangle path; only the comic jiggle needs an explicit polygon.
    if (!(jiggle instanceof HandJiggle)) {
        rectanglePaint.call(this, c, x, y, w, h);
        return;
    }
    const style = this.style as Record<string, unknown> | null;
    const events = mxUtils.getValue(style, mxConstants.STYLE_POINTER_EVENTS, '1') === '1';
    if (!events && (this.fill == null || this.fill === mxConstants.NONE) && (this.stroke == null || this.stroke === mxConstants.NONE)) {
        return;
    }
    if (!events && (this.fill == null || this.fill === mxConstants.NONE)) c.pointerEvents = false;
    c.begin();
    if (this.isRounded) {
        const absolute = mxUtils.getValue(style, 'absoluteArcSize', '0') === '1';
        const radius = absolute
            ? Math.min(w / 2, Math.min(h / 2, Number(mxUtils.getValue(style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE)) / 2))
            : Math.min(w, h) * (Number(mxUtils.getValue(style, mxConstants.STYLE_ARCSIZE, mxConstants.RECTANGLE_ROUNDING_FACTOR * 100)) / 100);
        c.moveTo(x + radius, y);
        c.lineTo(x + w - radius, y);
        c.quadTo(x + w, y, x + w, y + radius);
        c.lineTo(x + w, y + h - radius);
        c.quadTo(x + w, y + h, x + w - radius, y + h);
        c.lineTo(x + radius, y + h);
        c.quadTo(x, y + h, x, y + h - radius);
        c.lineTo(x, y + radius);
        c.quadTo(x, y, x + radius, y);
    } else {
        c.moveTo(x, y);
        c.lineTo(x + w, y);
        c.lineTo(x + w, y + h);
        c.lineTo(x, y + h);
        c.lineTo(x, y);
    }
    c.close();
    c.end();
    c.fillAndStroke();
};

let installed = false;

/**
 * Patches the shape lifecycle once, the way draw.io patches mxShape: a style
 * with `sketch` or `comic` paints through a different canvas, and the canvas is
 * restored after the shape is done.
 *
 * `sketch=1` uses rough.js (`RoughCanvas`); `sketchStyle=comic` and the older
 * `comic=1` use the jittering `HandJiggle`.
 */
export function installDrawioSketch(): void {
    if (installed) return;
    installed = true;

    const shapeBeforePaint = Shape.prototype.beforePaint;
    Shape.prototype.beforePaint = function beforePaint(c: AbstractCanvas2D): void {
        shapeBeforePaint.call(this, c);
        const canvas = c as JiggleCanvas;
        if (canvas.handJiggle != null) return;
        if (this.outline || this.style == null) return;
        const sketch = styleValue(this.style, 'sketch') ?? '0';
        if (sketch !== '0') {
            const sketchStyle = styleValue(this.style, 'sketchStyle') ?? 'rough';
            canvas.handJiggle = sketchStyle === 'comic'
                ? new HandJiggle(c, jiggleAmount(this.style))
                : new RoughCanvas(c as never, this as never);
            return;
        }
        const comic = styleValue(this.style, 'comic') ?? '0';
        if (comic !== '0') canvas.handJiggle = new HandJiggle(c, jiggleAmount(this.style));
    };

    const shapeAfterPaint = Shape.prototype.afterPaint;
    Shape.prototype.afterPaint = function afterPaint(c: AbstractCanvas2D): void {
        shapeAfterPaint.call(this, c);
        const canvas = c as JiggleCanvas;
        if (canvas.handJiggle == null) return;
        canvas.handJiggle.destroy();
        delete canvas.handJiggle;
    };
}

/** True when the model asks for either hand-drawn style. */
export function modelUsesSketch(modelXml: string): boolean {
    return /(?:^|[;"'\s])sketch=[^;"'\s]*(?:[1-9])/.test(modelXml) || modelUsesComic(modelXml);
}

/** True when the model asks for the comic style this port covers. */
export function modelUsesComic(modelXml: string): boolean {
    return /comic=[^;"']*[1-9]/.test(modelXml);
}

export type { Point };
