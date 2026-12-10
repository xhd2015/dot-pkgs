/**
 * The mxGraph surface that the vendored draw.io shape classes were written
 * against, mapped onto maxGraph.
 *
 * The shapes in `vendor/drawio-shapes.ts` are draw.io's own drawing code
 * (Apache-2.0, see NOTICE). Porting them class by class — turning prototype
 * assignments into class methods, renaming the canvas calls — would be a rewrite
 * of 3,800 lines that no reviewer could check against the original. Instead the
 * classes keep their mxGraph spelling and this module supplies the names they
 * expect: the base shape classes, `mxConstants`, `mxUtils` and the shape
 * registry. Everything here is either maxGraph's own export under another name
 * or a helper mxGraph used to provide.
 */
import {
    ShapeRegistry,
    Shape,
    RectangleShape,
    EllipseShape,
    RhombusShape,
    TriangleShape,
    HexagonShape,
    CylinderShape,
    DoubleEllipseShape,
    SwimlaneShape,
    ActorShape,
    LabelShape,
    ImageShape,
    ConnectorShape,
    ArrowConnectorShape,
    PolylineShape,
    Point,
    Rectangle,
} from '@maxgraph/core';

/**
 * mxShape's constructor defaults (its `initStyles`), which maxGraph's `Shape`
 * does not set. The vendored drawing code reads these before the renderer has
 * applied a style — `getEdgeWidth()` adds `this.strokewidth` while computing the
 * bounding box — and an undefined stroke width there turns every coordinate into
 * NaN, which maxGraph's stricter `Point`/`Rectangle` then reject.
 */
for (const [key, value] of Object.entries({
    strokewidth: 1,
    rotation: 0,
    opacity: 100,
    fillOpacity: 100,
    strokeOpacity: 100,
    flipH: false,
    flipV: false,
    spacing: 0,
} as Record<string, unknown>)) {
    if (Shape.prototype[key as keyof Shape] === undefined) {
        Object.defineProperty(Shape.prototype, key, { value, writable: true, configurable: true });
    }
}

export {
    Shape as mxShape,
    RectangleShape as mxRectangleShape,
    EllipseShape as mxEllipse,
    RhombusShape as mxRhombus,
    TriangleShape as mxTriangle,
    HexagonShape as mxHexagon,
    CylinderShape as mxCylinder,
    DoubleEllipseShape as mxDoubleEllipse,
    SwimlaneShape as mxSwimlane,
    ActorShape as mxActor,
    LabelShape as mxLabel,
    ImageShape as mxImageShape,
    ConnectorShape as mxConnector,
    ArrowConnectorShape as mxArrowConnector,
    PolylineShape as mxPolyline,
    Point as mxPoint,
    Rectangle as mxRectangle,
};

/** The style keys and values the vendored shapes read (mxGraph's mxConstants). */
export const mxConstants = {
    NONE: 'none',
    ALIGN_LEFT: 'left',
    ALIGN_CENTER: 'center',
    ALIGN_RIGHT: 'right',
    ALIGN_TOP: 'top',
    ALIGN_MIDDLE: 'middle',
    ALIGN_BOTTOM: 'bottom',
    DIRECTION_EAST: 'east',
    DIRECTION_WEST: 'west',
    DEFAULT_FONTFAMILY: 'Arial,Helvetica',
    DEFAULT_FONTSIZE: 11,
    FONT_BOLD: 1,
    FONT_ITALIC: 2,
    FONT_UNDERLINE: 4,
    FONT_STRIKETHROUGH: 8,
    /** draw.io's extra font-style bit: a dotted underline. */
    FONT_UNDERLINE_DOTTED: 16,
    LINE_ARCSIZE: 20,
    RECTANGLE_ROUNDING_FACTOR: 0.15,
    STYLE_ALIGN: 'align',
    STYLE_ARCSIZE: 'arcSize',
    STYLE_FILLCOLOR: 'fillColor',
    STYLE_FIX_DASH: 'fixDash',
    STYLE_FONTCOLOR: 'fontColor',
    STYLE_FONTFAMILY: 'fontFamily',
    STYLE_FONTSIZE: 'fontSize',
    STYLE_FONTSTYLE: 'fontStyle',
    STYLE_HORIZONTAL: 'horizontal',
    STYLE_LABEL_BACKGROUNDCOLOR: 'labelBackgroundColor',
    STYLE_LABEL_BORDERCOLOR: 'labelBorderColor',
    STYLE_LABEL_BORDER_WIDTH: 'labelBorderWidth',
    STYLE_MARGIN: 'margin',
    STYLE_POINTER_EVENTS: 'pointerEvents',
    STYLE_SPACING: 'spacing',
    STYLE_SPACING_BOTTOM: 'spacingBottom',
    STYLE_SPACING_LEFT: 'spacingLeft',
    STYLE_SPACING_RIGHT: 'spacingRight',
    STYLE_SPACING_TOP: 'spacingTop',
    STYLE_SWIMLANE_FILLCOLOR: 'swimlaneFillColor',
    STYLE_VERTICAL_ALIGN: 'verticalAlign',
    STYLE_WHITE_SPACE: 'whiteSpace',
};

const ids = new WeakMap<object, string>();
let nextId = 0;

export const mxObjectIdentity = {
    get(object: object): string {
        let id = ids.get(object);
        if (!id) {
            id = `drawio-shape-${++nextId}`;
            ids.set(object, id);
        }
        return id;
    },
};

export const mxClient = { IS_CHROMEAPP: false };

/**
 * The shape registry, under the name the vendored classes call when they
 * register themselves at the bottom of each class.
 */
export const mxCellRenderer = {
    registerShape(name: string, ctor: unknown): void {
        ShapeRegistry.add(name, ctor as never);
    },
    /** `mxCellRenderer.defaultShapes[name]` — the registry draw.io indexes into. */
    get defaultShapes(): Record<string, unknown> {
        return new Proxy({} as Record<string, unknown>, {
            get: (_target, name) => ShapeRegistry.get(String(name)),
            has: (_target, name) => ShapeRegistry.get(String(name)) != null,
        });
    },
};

function getValue(array: Record<string, unknown> | null, key: string, defaultValue?: unknown): unknown {
    const value = array ? array[key] : null;
    return value == null ? defaultValue : value;
}

function getNumber(array: Record<string, unknown> | null, key: string, defaultValue?: unknown): number {
    const value = array ? array[key] : null;
    return Number(value == null ? defaultValue || 0 : value);
}

/** The rotated bounding box of a rectangle (mxGraph's mxUtils.getBoundingBox). */
function getBoundingBox(rect: Rectangle, rotation = 0, rotater?: Point): Rectangle {
    const result = new Rectangle(rect.x, rect.y, rect.width, rect.height);
    if (!rotation) return result;
    const rad = (rotation * Math.PI) / 180;
    const cx = rotater ? rotater.x : rect.getCenterX();
    const cy = rotater ? rotater.y : rect.getCenterY();
    const cos = Math.cos(rad);
    const sin = Math.sin(rad);
    const points = [
        [rect.x, rect.y],
        [rect.x + rect.width, rect.y],
        [rect.x + rect.width, rect.y + rect.height],
        [rect.x, rect.y + rect.height],
    ].map(([x, y]) => [cx + (x - cx) * cos - (y - cy) * sin, cy + (x - cx) * sin + (y - cy) * cos]);
    const xs = points.map((point) => point[0]);
    const ys = points.map((point) => point[1]);
    const minX = Math.min(...xs);
    const minY = Math.min(...ys);
    result.x = minX;
    result.y = minY;
    result.width = Math.max(...xs) - minX;
    result.height = Math.max(...ys) - minY;
    return result;
}

function clone(value: unknown): unknown {
    if (Array.isArray(value)) return value.map(clone);
    if (value && typeof value === 'object') {
        if ('x' in value && 'y' in value) {
            const point = value as { x: number; y: number };
            return new Point(point.x, point.y);
        }
        return { ...(value as Record<string, unknown>) };
    }
    return value;
}

/** The mxGraph helpers the vendored drawing code calls. */
export const mxUtils = {
    getValue,
    getNumber,
    getBoundingBox,
    clone,
    /** Sets up prototype inheritance for a function-style class (draw.io code). */
    extend: function extend(ctor: { prototype: object }, base: { prototype: object }): void {
        Object.setPrototypeOf(ctor.prototype, base.prototype);
    },
    toRadians: (degrees: number): number => (degrees * Math.PI) / 180,
    /** Text is written into a parent node rather than parsed. */
    write: (parent: Element, text: string): Text => {
        const node = parent.ownerDocument.createTextNode(text);
        parent.appendChild(node);
        return node;
    },
    /** draw.io checks whether a colour is a resource reference such as `${color}`. */
    hasResourceReference: (value: unknown): boolean => typeof value === 'string' && value.indexOf('${') >= 0,
    parseCssFontFamily: (fontFamily: unknown): string =>
        typeof fontFamily === 'string' && fontFamily ? fontFamily : mxConstants.DEFAULT_FONTFAMILY,
};
