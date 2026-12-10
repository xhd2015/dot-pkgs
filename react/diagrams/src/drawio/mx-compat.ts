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
    STYLE_DIRECTION: 'direction',
    STYLE_FLIPH: 'flipH',
    STYLE_FLIPV: 'flipV',
    DIRECTION_NORTH: 'north',
    DIRECTION_SOUTH: 'south',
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
    /** A view coordinate scaled for a terminal (draw.io's perimeters read it). */
    unscale: (value: number, scale: number): number => value / scale,

    /**
     * The intersection of two segments, or null. mxGraph's helper; draw.io's
     * outline perimeter probes a polygon with it.
     */
    intersection: function intersection(
        x0: number, y0: number, x1: number, y1: number,
        x2: number, y2: number, x3: number, y3: number,
    ): Point | null {
        const denom = (y3 - y2) * (x1 - x0) - (x3 - x2) * (y1 - y0);
        if (denom === 0) return null;
        const ua = ((x3 - x2) * (y0 - y2) - (y3 - y2) * (x0 - x2)) / denom;
        const ub = ((x1 - x0) * (y0 - y2) - (y1 - y0) * (x0 - x2)) / denom;
        if (ua < 0 || ua > 1 || ub < 0 || ub > 1) return null;
        return new Point(x0 + ua * (x1 - x0), y0 + ua * (y1 - y0));
    },

    /** The first point where the ray center→point leaves the polygon. */
    getPerimeterPoint: function getPerimeterPoint(pts: Point[], center: Point, point: Point): Point | null {
        let best: { point: Point; distance: number } | null = null;
        for (let index = 0; index < pts.length - 1; index++) {
            const hit = mxUtils.intersection(
                pts[index].x, pts[index].y, pts[index + 1].x, pts[index + 1].y,
                center.x, center.y, point.x, point.y,
            );
            if (!hit) continue;
            const distance = (point.x - hit.x) ** 2 + (point.y - hit.y) ** 2;
            if (!best || distance < best.distance) best = { point: hit, distance };
        }
        return best ? best.point : null;
    },

    /** Adds margins to a rectangle and rotates them for the cell's direction. */
    getDirectedBounds: function getDirectedBounds(
        rect: Rectangle,
        margin: Rectangle,
        style: Record<string, unknown> | null,
        flipH?: boolean,
        flipV?: boolean,
    ): Rectangle {
        const direction = String(getValue(style, mxConstants.STYLE_DIRECTION, mxConstants.DIRECTION_EAST));
        const horizontalFlip = flipH ?? Boolean(getValue(style, mxConstants.STYLE_FLIPH, false));
        const verticalFlip = flipV ?? Boolean(getValue(style, mxConstants.STYLE_FLIPV, false));
        const m = new Rectangle(
            Math.round(Math.max(0, Math.min(rect.width, margin.x))),
            Math.round(Math.max(0, Math.min(rect.height, margin.y))),
            Math.round(Math.max(0, Math.min(rect.width, margin.width))),
            Math.round(Math.max(0, Math.min(rect.height, margin.height))),
        );
        if ((verticalFlip && (direction === mxConstants.DIRECTION_SOUTH || direction === mxConstants.DIRECTION_NORTH)) ||
            (horizontalFlip && (direction === mxConstants.DIRECTION_EAST || direction === mxConstants.DIRECTION_WEST))) {
            const temporary = m.x;
            m.x = m.width;
            m.width = temporary;
        }
        if ((horizontalFlip && (direction === mxConstants.DIRECTION_SOUTH || direction === mxConstants.DIRECTION_NORTH)) ||
            (verticalFlip && (direction === mxConstants.DIRECTION_EAST || direction === mxConstants.DIRECTION_WEST))) {
            const temporary = m.y;
            m.y = m.height;
            m.height = temporary;
        }
        let directed = new Rectangle(m.x, m.y, m.width, m.height);
        if (direction === mxConstants.DIRECTION_SOUTH) {
            directed = new Rectangle(m.height, m.x, m.y, m.width);
        } else if (direction === mxConstants.DIRECTION_WEST) {
            directed = new Rectangle(m.width, m.height, m.x, m.y);
        } else if (direction === mxConstants.DIRECTION_NORTH) {
            directed = new Rectangle(m.y, m.width, m.height, m.x);
        }
        return new Rectangle(
            rect.x + directed.x,
            rect.y + directed.y,
            rect.width - directed.width - directed.x,
            rect.height - directed.height - directed.y,
        );
    },
};

/** The subset of mxPerimeter the ported draw.io perimeters call into. */
export const mxPerimeter = {
    RectanglePerimeter: function rectanglePerimeter(
        bounds: Rectangle,
        _vertex: unknown,
        next: Point,
        orthogonal: boolean,
    ): Point {
        const cx = bounds.getCenterX();
        const cy = bounds.getCenterY();
        const dx = next.x - cx;
        const dy = next.y - cy;
        const alpha = Math.atan2(dy, dx);
        const pi = Math.PI;
        const pi2 = Math.PI / 2;
        const beta = pi2 - alpha;
        const t = Math.atan2(bounds.height, bounds.width);
        const point = new Point(0, 0);
        if (alpha < -pi + t || alpha > pi - t) {
            point.x = bounds.x;
            point.y = cy - (bounds.width * Math.tan(alpha)) / 2;
        } else if (alpha < -t) {
            point.y = bounds.y;
            point.x = cx - (bounds.height * Math.tan(beta)) / 2;
        } else if (alpha < t) {
            point.x = bounds.x + bounds.width;
            point.y = cy + (bounds.width * Math.tan(alpha)) / 2;
        } else {
            point.y = bounds.y + bounds.height;
            point.x = cx + (bounds.height * Math.tan(beta)) / 2;
        }
        if (orthogonal) {
            if (next.x >= bounds.x && next.x <= bounds.x + bounds.width) point.x = next.x;
            else if (next.y >= bounds.y && next.y <= bounds.y + bounds.height) point.y = next.y;
            if (next.x < bounds.x) point.x = bounds.x;
            else if (next.x > bounds.x + bounds.width) point.x = bounds.x + bounds.width;
            if (next.y < bounds.y) point.y = bounds.y;
            else if (next.y > bounds.y + bounds.height) point.y = bounds.y + bounds.height;
        }
        return point;
    },
};
