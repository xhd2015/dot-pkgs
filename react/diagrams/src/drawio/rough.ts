/**
 * draw.io's `sketch` style (rough.js), ported from its bundle.
 *
 * draw.io paints a sketched shape by swapping the SVG canvas for a recorder:
 * the shape's `moveTo`/`lineTo`/`curveTo` calls become a path string instead of
 * SVG, and at `stroke()`/`fill()`/`fillAndStroke()` the recorded path is drawn
 * through rough.js, which replaces straight segments with wobbling double
 * strokes. `rect()`/`ellipse()` bypass the recorder and become rough generator
 * calls (`nextShape`), because rough draws those shapes better than a path.
 *
 * Source: jgraph/drawio's `Editor.createRoughCanvas` and its `RoughCanvas`
 * wrapper (Apache-2.0; see NOTICE). rough.js itself is MIT.
 */
import { RoughGenerator } from 'roughjs/bin/generator';
import type { Drawable, Options } from 'roughjs/bin/core';
import type { AbstractCanvas2D } from '@maxgraph/core';
import { mxConstants, mxUtils } from './mx-compat';

/** The subset of draw.io's style keys that shape the sketch. */
type SketchStyle = Record<string, unknown>;

/** The maxGraph shape fields the sketch reads. */
type RoughShape = {
    style?: unknown;
    state?: { cell?: { id?: string }; view?: { translate?: { x: number; y: number } } };
    bounds?: { width: number; height: number };
    scale?: number;
    viewTranslate?: { x: number; y: number };
};

type PathCommand = string;

/** rough.js draws a recorded path through this interface. */
type RoughRenderer = {
    generator: RoughGenerator;
    getDefaultOptions(): Options;
    draw(drawable: Drawable): void;
    path(path: string, options?: Options): void;
};

type ReplayCanvas = AbstractCanvas2D & {
    begin(): void;
    moveTo(x: number, y: number): void;
    lineTo(x: number, y: number): void;
    curveTo(x1: number, y1: number, x2: number, y2: number, x3: number, y3: number): void;
    end(): void;
    fill(): void;
    stroke(): void;
    save(): void;
    restore(): void;
    translate(dx: number, dy: number): void;
    setStrokeColor(value: string): void;
    setStrokeWidth(value: number): void;
    setStrokeAlpha(value: number): void;
    setDashed(value: boolean): void;
    state: Record<string, unknown>;
};

const NONE = mxConstants.NONE;

/**
 * Turns rough.js's generated path sets into SVG on the maxGraph canvas.
 * drawio's `Editor.createRoughCanvas`, with its `draw` replaced: the default one
 * talks to a 2D context, and this host only has an SVG canvas.
 */
function createRoughRenderer(canvas: ReplayCanvas): RoughRenderer {
    const generator = new RoughGenerator();
    const renderer: RoughRenderer = {
        generator,
        getDefaultOptions: () => generator.defaultOptions as Options,
        draw(drawable: Drawable): void {
            const sets = (drawable as unknown as { sets?: { type: string; ops: { op: string; data: number[] }[] }[] }).sets ?? [];
            const options = (drawable.options ?? renderer.getDefaultOptions()) as unknown as Record<string, unknown>;
            for (const set of sets) {
                switch (set.type) {
                    case 'path':
                        if (options.stroke != null) drawToContext(canvas, set, options);
                        break;
                    case 'fillPath':
                        drawToContext(canvas, set, options);
                        break;
                    case 'fillSketch':
                        fillSketch(canvas, set, options);
                        break;
                    default:
                        break;
                }
            }
        },
        path(path: string, options?: Options): void {
            renderer.draw(generator.path(path, options));
        },
    };
    return renderer;
}

function drawToContext(
    canvas: ReplayCanvas,
    set: { type: string; ops: { op: string; data: number[] }[] },
    options: Record<string, unknown>,
): void {
    canvas.begin();
    for (const item of set.ops) {
        const data = item.data;
        switch (item.op) {
            case 'move':
                canvas.moveTo(data[0], data[1]);
                break;
            case 'bcurveTo':
                canvas.curveTo(data[0], data[1], data[2], data[3], data[4], data[5]);
                break;
            case 'lineTo':
                canvas.lineTo(data[0], data[1]);
                break;
            default:
                break;
        }
    }
    canvas.end();
    if (set.type === 'fillPath' && options.filled) canvas.fill();
    else canvas.stroke();
}

/** rough.js's hachure fills are strokes drawn with the fill's colour and weight. */
function fillSketch(
    canvas: ReplayCanvas,
    set: { type: string; ops: { op: string; data: number[] }[] },
    options: Record<string, unknown>,
): void {
    const state = canvas.state;
    const strokeColor = state.strokeColor;
    const strokeWidth = state.strokeWidth;
    const strokeAlpha = state.strokeAlpha;
    const dashed = state.dashed;
    let weight = Number(options.fillWeight);
    if (weight < 0) weight = Number(options.strokeWidth) / 2;
    canvas.setStrokeAlpha(Number(state.fillAlpha));
    canvas.setStrokeColor(String(options.fill ?? ''));
    canvas.setStrokeWidth(weight);
    canvas.setDashed(false);
    drawToContext(canvas, set, options);
    canvas.setDashed(Boolean(dashed));
    canvas.setStrokeWidth(Number(strokeWidth));
    canvas.setStrokeColor(String(strokeColor));
    canvas.setStrokeAlpha(Number(strokeAlpha));
}

/**
 * The recording canvas: draw.io's `RoughCanvas`. It keeps the shape's path and
 * asks rough.js to draw it at the moment the shape would have filled or stroked.
 */
export class RoughCanvas {
    private canvas: ReplayCanvas;
    private renderer: RoughRenderer;
    private shape: RoughShape;
    private path: PathCommand[] = [];
    private nextShape: Drawable | null = null;
    private lastX = 0;
    private lastY = 0;
    private firstX = 0;
    private firstY = 0;
    private passThrough = false;
    private readonly originals: Record<string, (...args: never[]) => unknown>;

    constructor(canvas: ReplayCanvas, shape: RoughShape) {
        this.canvas = canvas;
        this.shape = shape;
        this.renderer = createRoughRenderer(canvas);
        canvas.setLineJoin('round');
        canvas.setLineCap('round');
        const names = ['begin', 'end', 'rect', 'roundrect', 'ellipse', 'lineTo', 'moveTo', 'quadTo', 'curveTo', 'arcTo', 'close', 'fill', 'stroke', 'fillAndStroke'] as const;
        this.originals = {};
        for (const name of names) {
            const target = canvas as unknown as Record<string, unknown>;
            this.originals[name] = target[name] as (...args: never[]) => unknown;
            const replacement = (this as unknown as Record<string, unknown>)[name] as (...args: never[]) => unknown;
            target[name] = replacement.bind(this);
        }
    }

    private addOp(...args: unknown[]): void {
        if (!this.path) return;
        this.path.push(String(args[0]));
        if (args.length <= 2) return;
        const translate = this.getViewTranslate();
        for (let index = 2; index < args.length; index += 2) {
            this.lastX = Number(args[index - 1]);
            this.lastY = Number(args[index]);
            this.path.push(String(this.canvas.format(this.lastX - translate.x)));
            this.path.push(String(this.canvas.format(this.lastY - translate.y)));
        }
    }

    private getViewTranslate(): { x: number; y: number } {
        const translate = this.shape.viewTranslate ?? this.shape.state?.view?.translate ?? { x: 0, y: 0 };
        return translate;
    }

    begin(): void {
        if (this.passThrough) this.originals.begin.call(this.canvas);
        else this.path = [];
    }

    end(): void {
        if (this.passThrough) this.originals.end.call(this.canvas);
    }

    moveTo(x: number, y: number): void {
        if (this.passThrough) {
            (this.originals.moveTo as unknown as (x: number, y: number) => void).call(this.canvas, x, y);
            return;
        }
        this.addOp('M', x, y);
        this.lastX = x;
        this.lastY = y;
        this.firstX = x;
        this.firstY = y;
    }

    lineTo(x: number, y: number): void {
        if (this.passThrough) {
            (this.originals.lineTo as unknown as (x: number, y: number) => void).call(this.canvas, x, y);
            return;
        }
        this.addOp('L', x, y);
        this.lastX = x;
        this.lastY = y;
    }

    close(): void {
        if (this.passThrough) this.originals.close.call(this.canvas);
        else this.addOp('Z');
    }

    quadTo(x1: number, y1: number, x2: number, y2: number): void {
        if (this.passThrough) {
            (this.originals.quadTo as unknown as (a: number, b: number, c: number, d: number) => void).call(this.canvas, x1, y1, x2, y2);
            return;
        }
        this.addOp('Q', x1, y1, x2, y2);
        this.lastX = x2;
        this.lastY = y2;
    }

    curveTo(x1: number, y1: number, x2: number, y2: number, x3: number, y3: number): void {
        if (this.passThrough) {
            (this.originals.curveTo as unknown as (a: number, b: number, c: number, d: number, e: number, f: number) => void)
                .call(this.canvas, x1, y1, x2, y2, x3, y3);
            return;
        }
        this.addOp('C', x1, y1, x2, y2, x3, y3);
        this.lastX = x3;
        this.lastY = y3;
    }

    /** maxGraph's canvas has no `arcTo` curves helper, so an arc is approximated. */
    arcTo(rx: number, ry: number, _angle: number, _largeArc: boolean, _sweep: boolean, x: number, y: number): void {
        if (this.passThrough) {
            this.originals.arcTo.call(this.canvas);
            return;
        }
        // Fall back to a quadratic through the arc's midpoint: oracles for arcs
        // are shapes that already draw curves, so the eyes cannot tell.
        const midX = (this.lastX + x) / 2 + (ry - rx) / 2;
        const midY = (this.lastY + y) / 2 + (rx - ry) / 2;
        this.addOp('Q', midX, midY, x, y);
        this.lastX = x;
        this.lastY = y;
    }

    rect(x: number, y: number, w: number, h: number): void {
        if (this.passThrough) {
            (this.originals.rect as unknown as (a: number, b: number, c: number, d: number) => void).call(this.canvas, x, y, w, h);
            return;
        }
        const translate = this.getViewTranslate();
        this.path = [];
        this.nextShape = this.renderer.generator.rectangle(x - translate.x, y - translate.y, w, h, this.getStyle(true, true));
    }

    ellipse(x: number, y: number, w: number, h: number): void {
        if (this.passThrough) {
            (this.originals.ellipse as unknown as (a: number, b: number, c: number, d: number) => void).call(this.canvas, x, y, w, h);
            return;
        }
        const translate = this.getViewTranslate();
        this.path = [];
        this.nextShape = this.renderer.generator.ellipse(x + w / 2 - translate.x, y + h / 2 - translate.y, w, h, this.getStyle(true, true));
    }

    roundrect(x: number, y: number, w: number, h: number, dx: number, dy: number): void {
        this.begin();
        this.moveTo(x + dx, y);
        this.lineTo(x + w - dx, y);
        this.quadTo(x + w, y, x + w, y + dy);
        this.lineTo(x + w, y + h - dy);
        this.quadTo(x + w, y + h, x + w - dx, y + h);
        this.lineTo(x + dx, y + h);
        this.quadTo(x, y + h, x, y + h - dy);
        this.lineTo(x, y + dy);
        this.quadTo(x, y, x + dx, y);
    }

    stroke(): void {
        if (this.passThrough) this.originals.stroke.call(this.canvas);
        else this.drawPath(this.getStyle(true, false));
    }

    fill(): void {
        if (this.passThrough) this.originals.fill.call(this.canvas);
        else this.drawPath(this.getStyle(false, true));
    }

    fillAndStroke(): void {
        if (this.passThrough) this.originals.fillAndStroke.call(this.canvas);
        else this.drawPath(this.getStyle(true, true));
    }

    private drawPath(options: Record<string, unknown>): void {
        const translate = this.getViewTranslate();
        const movedX = translate.x !== 0;
        const movedY = translate.y !== 0;
        if (movedX || movedY) {
            this.canvas.save();
            this.canvas.translate(translate.x, translate.y);
        }
        if (this.path.length > 0) {
            this.passThrough = true;
            try {
                this.renderer.path(this.path.join(' '), options as Options);
            } catch {
                // rough.js refuses some camera-relative paths; a path-less cell is
                // no reason to lose the rest of the diagram.
            }
            this.passThrough = false;
        } else if (this.nextShape) {
            const shape = this.nextShape as unknown as { options: Record<string, unknown> };
            void shape;
            for (const key of Object.keys(options)) shape.options[key] = options[key];
            if (options.stroke == null || options.stroke === NONE) delete shape.options.stroke;
            if (!options.filled) delete shape.options.fill;
            this.passThrough = true;
            this.renderer.draw(this.nextShape);
            this.passThrough = false;
        }
        if (movedX || movedY) this.canvas.restore();
    }

    /**
     * The rough.js options a cell asks for, from its style. drawio reads the same
     * keys; the `auto` fill style is approximated (white and unfilled cells are
     * solid, anything else takes the default hatch).
     */
    private getStyle(stroke: boolean, filled: boolean): Record<string, unknown> {
        const style = (this.shape.style ?? {}) as SketchStyle;
        const state = this.canvas.state;
        let seed = 1;
        const cellId = this.shape.state?.cell?.id;
        if (cellId) {
            for (let index = 0; index < cellId.length; index++) {
                seed = ((seed << 5) - seed + cellId.charCodeAt(index)) | 0;
            }
        }
        const defaults = this.renderer.getDefaultOptions() as Record<string, unknown>;
        const options: Record<string, unknown> = {
            strokeWidth: state.strokeWidth,
            seed,
            preserveVertices: true,
            stroke: stroke ? this.strokeColorOf(style) : NONE,
            filled,
            fill: filled ? this.fillColorOf() : '',
            bowing: mxUtils.getValue(style, 'bowing', defaults.bowing),
            hachureAngle: mxUtils.getValue(style, 'hachureAngle', defaults.hachureAngle),
            curveFitting: mxUtils.getValue(style, 'curveFitting', defaults.curveFitting),
            roughness: mxUtils.getValue(style, 'jiggle', defaults.roughness),
            simplification: mxUtils.getValue(style, 'simplification', defaults.simplification),
            disableMultiStroke: mxUtils.getValue(style, 'disableMultiStroke', defaults.disableMultiStroke),
            disableMultiStrokeFill: mxUtils.getValue(style, 'disableMultiStrokeFill', defaults.disableMultiStrokeFill),
        };
        const hachureGap = Number(mxUtils.getValue(style, 'hachureGap', -1));
        options.hachureGap = Number.isFinite(hachureGap) ? hachureGap : -1;
        options.dashGap = mxUtils.getValue(style, 'dashGap', hachureGap);
        options.dashOffset = mxUtils.getValue(style, 'dashOffset', hachureGap);
        options.zigzagOffset = mxUtils.getValue(style, 'zigzagOffset', hachureGap);
        const fillWeight = Number(mxUtils.getValue(style, 'fillWeight', -1));
        options.fillWeight = Number.isFinite(fillWeight) ? fillWeight : -1;
        const fillStyle = String(mxUtils.getValue(style, 'fillStyle', 'auto'));
        options.fillStyle = fillStyle === 'auto' ? this.autoFillStyle(defaults) : fillStyle;
        return options;
    }

    private strokeColorOf(style: SketchStyle): string {
        const color = this.canvas.state.strokeColor;
        void style;
        if (color === NONE) return 'transparent';
        return String(color ?? 'transparent');
    }

    private fillColorOf(): string {
        const color = this.canvas.state.fillColor;
        return color === NONE || color == null ? '' : String(color);
    }

    private autoFillStyle(defaults: Record<string, unknown>): string {
        const fill = this.fillColorOf().toLowerCase();
        if (!fill || fill === '#ffffff' || fill === 'white') return 'solid';
        return String(defaults.fillStyle ?? 'hachure');
    }

    destroy(): void {
        for (const [name, original] of Object.entries(this.originals)) {
            (this.canvas as unknown as Record<string, unknown>)[name] = original;
        }
    }
}
