// @ts-nocheck
/**
 * draw.io's own edge perimeters, ported from its Shapes.js.
 *
 * A perimeter decides where an edge meets the shape it connects to. maxGraph
 * ships rectangle/ellipse/rhombus/triangle/hexagon; draw.io's trapezoid, step,
 * parallelogram, callout, lifeline and outline shapes each carry one, so without
 * them an edge stops at the bounding box instead of the outline it can see.
 *
 * Source: jgraph/drawio @ 9d42d1c, src/main/webapp/js/grapheditor/Shapes.js
 * (Apache-2.0; see NOTICE). Bodies are verbatim; the wrapper registers them.
 */
import { ShapeRegistry } from '@maxgraph/core';
import { mxConstants, mxPerimeter, mxPoint, mxRectangle, mxUtils } from './mx-compat';

export function centerPerimeter(bounds: any, vertex: any, next: any, orthogonal: boolean): any {

	return new mxPoint(bounds.getCenterX(), bounds.getCenterY());

}

export function lifelinePerimeter(bounds: any, vertex: any, next: any, orthogonal: boolean): any {

	var size = UmlLifeline.prototype.size;
	var max = bounds.y + bounds.height;

	if (vertex != null)
	{
		size = mxUtils.getValue(vertex.style, 'size', size) * vertex.view.scale;

		// Connections stay on the body line, off the mirrored foot box
		if (mxUtils.getValue(vertex.style, 'lifelineMirror', '0') == '1')
		{
			max -= size;
		}
	}

	var px = vertex.view.getPixelSize();
	var sw = (parseFloat(vertex.style[mxConstants.STYLE_STROKEWIDTH] || 1) * vertex.view.scale / 2) - px;

	if (next.x < bounds.getCenterX())
	{
		sw += px;
		sw *= -1;
	}

	return new mxPoint(bounds.getCenterX() + sw, Math.min(max,
			Math.max(bounds.y + size, next.y)));

}

export function orthogonalPerimeter(bounds: any, vertex: any, next: any, orthogonal: boolean): any {

	orthogonal = true;
	
	return mxPerimeter.RectanglePerimeter.apply(this, arguments);

}

export function backbonePerimeter(bounds: any, vertex: any, next: any, orthogonal: boolean): any {

	var px = vertex.view.getPixelSize();
	var sw = (parseFloat(vertex.style[mxConstants.STYLE_STROKEWIDTH] || 1) * vertex.view.scale / 2) - px;
	
	if (vertex.style['backboneSize'] != null)
	{
		sw += (parseFloat(vertex.style['backboneSize']) * vertex.view.scale / 2) - px;
	}
	
	if (vertex.style[mxConstants.STYLE_DIRECTION] == 'south' ||
		vertex.style[mxConstants.STYLE_DIRECTION] == 'north')
	{
		if (next.x < bounds.getCenterX())
		{
			sw += px;
			sw *= -1;
		}
		
		return new mxPoint(bounds.getCenterX() + sw, Math.min(bounds.y + bounds.height,
				Math.max(bounds.y, next.y)));
	}
	else
	{
		if (next.y < bounds.getCenterY())
		{
			sw += px;
			sw *= -1;
		}
		
		return new mxPoint(Math.min(bounds.x + bounds.width, Math.max(bounds.x, next.x)),
			bounds.getCenterY() + sw);
	}

}

export function calloutPerimeter(bounds: any, vertex: any, next: any, orthogonal: boolean): any {

	var outline = bounds;
	var s = vertex.view.scale;
	var size = Math.max(0, Math.min(bounds.height, parseFloat(mxUtils.getValue(vertex.style, 'size',
		shapePrototype('callout').size)) * s));

	// Routes are kept in model units in model coordinates, so the margin,
	// which getDirectedBounds rounds, is rounded in model units instead
	// of screen pixels to not depend on the scale of the validation
	if (vertex.view.modelCoordinates)
	{
		var b = mxUtils.getDirectedBounds(new mxRectangle(0, 0, mxUtils.unscale(bounds.width, s),
			mxUtils.unscale(bounds.height, s)), new mxRectangle(0, 0, 0, mxUtils.unscale(size, s)),
			vertex.style);
		bounds = new mxRectangle(bounds.x + b.x * s, bounds.y + b.y * s, b.width * s, b.height * s);
	}
	else
	{
		bounds = mxUtils.getDirectedBounds(bounds, new mxRectangle(0, 0, 0, size), vertex.style);
	}

	var pt = mxPerimeter.RectanglePerimeter(bounds, vertex, next, orthogonal);

	// Orthogonal ends that are not horizontal or vertical on the body (eg.
	// level with the pointer) or that end in the base of the pointer use the
	// outline with the pointer. Other ends keep the point on the body. Callouts
	// whose body getDirectedBounds moves for a flip are not changed, as the next
	// point is already flipped (see mxGraphView.getPerimeterPoint).
	var direction = mxUtils.getValue(vertex.style, mxConstants.STYLE_DIRECTION, mxConstants.DIRECTION_EAST);
	var flipped = mxUtils.getValue(vertex.style, (direction == mxConstants.DIRECTION_NORTH ||
		direction == mxConstants.DIRECTION_SOUTH) ? mxConstants.STYLE_FLIPH : mxConstants.STYLE_FLIPV, 0) == 1;

	if (orthogonal && pt != null && !flipped)
	{
		var p = getOutlinePerimeterPoint(outline, getCalloutOutline(vertex, outline), next, orthogonal);

		if (p != null && Math.min(Math.abs(p.x - next.x), Math.abs(p.y - next.y)) < 0.01 &&
			Math.max(Math.abs(p.x - pt.x), Math.abs(p.y - pt.y)) > 0.5)
		{
			pt = p;
		}
	}

	return pt;

}

export function parallelogramPerimeter(bounds: any, vertex: any, next: any, orthogonal: boolean): any {

	var fixed = mxUtils.getValue(vertex.style, 'fixedSize', '0') != '0';
	var size = (fixed) ? shapePrototype('parallelogram').fixedSize : shapePrototype('parallelogram').size;
	
	if (vertex != null)
	{
		size = mxUtils.getValue(vertex.style, 'size', size);
	}
	
	if (fixed)
	{
		size *= vertex.view.scale;
	}
	
	var x = bounds.x;
	var y = bounds.y;
	var w = bounds.width;
	var h = bounds.height;

	var direction = (vertex != null) ? mxUtils.getValue(
		vertex.style, mxConstants.STYLE_DIRECTION,
		mxConstants.DIRECTION_EAST) : mxConstants.DIRECTION_EAST;
	var vertical = direction == mxConstants.DIRECTION_NORTH ||
		direction == mxConstants.DIRECTION_SOUTH;
	var points;
	
	if (vertical)
	{
		var dy = (fixed) ? Math.max(0, Math.min(h, size)) : h * Math.max(0, Math.min(1, size));
		points = [new mxPoint(x, y), new mxPoint(x + w, y + dy),
					new mxPoint(x + w, y + h), new mxPoint(x, y + h - dy), new mxPoint(x, y)];
	}
	else
	{
		var dx = (fixed) ? Math.max(0, Math.min(w * 0.5, size)) : w * Math.max(0, Math.min(1, size));
		points = [new mxPoint(x + dx, y), new mxPoint(x + w, y),
						new mxPoint(x + w - dx, y + h), new mxPoint(x, y + h), new mxPoint(x + dx, y)];
	}	
	
	return getOutlinePerimeterPoint(bounds, points, next, orthogonal);

}

export function trapezoidPerimeter(bounds: any, vertex: any, next: any, orthogonal: boolean): any {

	var fixed = mxUtils.getValue(vertex.style, 'fixedSize', '0') != '0';
	var size = (fixed) ? shapePrototype('trapezoid').fixedSize : shapePrototype('trapezoid').size;
	
	if (vertex != null)
	{
		size = mxUtils.getValue(vertex.style, 'size', size);
	}
	
	if (fixed)
	{
		size *= vertex.view.scale;
	}
	
	var x = bounds.x;
	var y = bounds.y;
	var w = bounds.width;
	var h = bounds.height;

	var direction = (vertex != null) ? mxUtils.getValue(
			vertex.style, mxConstants.STYLE_DIRECTION,
			mxConstants.DIRECTION_EAST) : mxConstants.DIRECTION_EAST;
	var points = [];
	
	if (direction == mxConstants.DIRECTION_EAST)
	{
		var dx = (fixed) ? Math.max(0, Math.min(w * 0.5, size)) : w * Math.max(0, Math.min(1, size));
		points = [new mxPoint(x + dx, y), new mxPoint(x + w - dx, y),
					new mxPoint(x + w, y + h), new mxPoint(x, y + h), new mxPoint(x + dx, y)];
	}
	else if (direction == mxConstants.DIRECTION_WEST)
	{
		var dx = (fixed) ? Math.max(0, Math.min(w, size)) : w * Math.max(0, Math.min(1, size));
		points = [new mxPoint(x, y), new mxPoint(x + w, y),
					new mxPoint(x + w - dx, y + h), new mxPoint(x + dx, y + h), new mxPoint(x, y)];
	}
	else if (direction == mxConstants.DIRECTION_NORTH)
	{
		var dy = (fixed) ? Math.max(0, Math.min(h, size)) : h * Math.max(0, Math.min(1, size));
		points = [new mxPoint(x, y + dy), new mxPoint(x + w, y),
					new mxPoint(x + w, y + h), new mxPoint(x, y + h - dy), new mxPoint(x, y + dy)];
	}
	else
	{
		var dy = (fixed) ? Math.max(0, Math.min(h, size)) : h * Math.max(0, Math.min(1, size));
		points = [new mxPoint(x, y), new mxPoint(x + w, y + dy),
					new mxPoint(x + w, y + h - dy), new mxPoint(x, y + h), new mxPoint(x, y)];
	}		

	return getOutlinePerimeterPoint(bounds, points, next, orthogonal);

}

export function stepPerimeter(bounds: any, vertex: any, next: any, orthogonal: boolean): any {

	var fixed = mxUtils.getValue(vertex.style, 'fixedSize', '0') != '0';
	var size = (fixed) ? shapePrototype('step').fixedSize : shapePrototype('step').size;
	
	if (vertex != null)
	{
		size = mxUtils.getValue(vertex.style, 'size', size);
	}
	
	if (fixed)
	{
		size *= vertex.view.scale;
	}
	
	var x = bounds.x;
	var y = bounds.y;
	var w = bounds.width;
	var h = bounds.height;

	var cx = bounds.getCenterX();
	var cy = bounds.getCenterY();
	
	var direction = (vertex != null) ? mxUtils.getValue(
			vertex.style, mxConstants.STYLE_DIRECTION,
			mxConstants.DIRECTION_EAST) : mxConstants.DIRECTION_EAST;
	var points;
	
	if (direction == mxConstants.DIRECTION_EAST)
	{
		var dx = (fixed) ? Math.max(0, Math.min(w, size)) : w * Math.max(0, Math.min(1, size));
		points = [new mxPoint(x, y), new mxPoint(x + w - dx, y), new mxPoint(x + w, cy),
						new mxPoint(x + w - dx, y + h), new mxPoint(x, y + h),
						new mxPoint(x + dx, cy), new mxPoint(x, y)];
	}
	else if (direction == mxConstants.DIRECTION_WEST)
	{
		var dx = (fixed) ? Math.max(0, Math.min(w, size)) : w * Math.max(0, Math.min(1, size));
		points = [new mxPoint(x + dx, y), new mxPoint(x + w, y), new mxPoint(x + w - dx, cy),
						new mxPoint(x + w, y + h), new mxPoint(x + dx, y + h),
						new mxPoint(x, cy), new mxPoint(x + dx, y)];
	}
	else if (direction == mxConstants.DIRECTION_NORTH)
	{
		var dy = (fixed) ? Math.max(0, Math.min(h, size)) : h * Math.max(0, Math.min(1, size));
		points = [new mxPoint(x, y + dy), new mxPoint(cx, y), new mxPoint(x + w, y + dy),
						new mxPoint(x + w, y + h), new mxPoint(cx, y + h - dy),
						new mxPoint(x, y + h), new mxPoint(x, y + dy)];
	}
	else
	{
		var dy = (fixed) ? Math.max(0, Math.min(h, size)) : h * Math.max(0, Math.min(1, size));
		points = [new mxPoint(x, y), new mxPoint(cx, y + dy), new mxPoint(x + w, y),
						new mxPoint(x + w, y + h - dy), new mxPoint(cx, y + h),
						new mxPoint(x, y + h - dy), new mxPoint(x, y)];
	}		
	
	return getOutlinePerimeterPoint(bounds, points, next, orthogonal);

}

export function hexagonPerimeter2(bounds: any, vertex: any, next: any, orthogonal: boolean): any {

	var fixed = mxUtils.getValue(vertex.style, 'fixedSize', '0') != '0';
	var size = (fixed) ? shapePrototype('hexagon').fixedSize : shapePrototype('hexagon').size;
	
	if (vertex != null)
	{
		size = mxUtils.getValue(vertex.style, 'size', size);
	}
	
	if (fixed)
	{
		size *= vertex.view.scale;
	}
	
	var x = bounds.x;
	var y = bounds.y;
	var w = bounds.width;
	var h = bounds.height;

	var cx = bounds.getCenterX();
	var cy = bounds.getCenterY();
	
	var direction = (vertex != null) ? mxUtils.getValue(
		vertex.style, mxConstants.STYLE_DIRECTION,
		mxConstants.DIRECTION_EAST) : mxConstants.DIRECTION_EAST;
	var vertical = direction == mxConstants.DIRECTION_NORTH ||
		direction == mxConstants.DIRECTION_SOUTH;
	var points;
	
	if (vertical)
	{
		var dy = (fixed) ? Math.max(0, Math.min(h, size)) : h * Math.max(0, Math.min(1, size));
		points = [new mxPoint(cx, y), new mxPoint(x + w, y + dy), new mxPoint(x + w, y + h - dy),
						new mxPoint(cx, y + h), new mxPoint(x, y + h - dy),
						new mxPoint(x, y + dy), new mxPoint(cx, y)];
	}
	else
	{
		var dx = (fixed) ? Math.max(0, Math.min(w, size)) : w * Math.max(0, Math.min(1, size));
		points = [new mxPoint(x + dx, y), new mxPoint(x + w - dx, y), new mxPoint(x + w, cy),
					new mxPoint(x + w - dx, y + h), new mxPoint(x + dx, y + h),
					new mxPoint(x, cy), new mxPoint(x + dx, y)];
	}		

	return getOutlinePerimeterPoint(bounds, points, next, orthogonal);

}

export function cloudPerimeter(bounds: any, vertex: any, next: any, orthogonal: boolean): any {

	// Ends on the outline as painted (perimeter=cloudPerimeter), as the ellipse
	// of ellipse;shape=cloud is far from the bumps of the cloud near its bounds.
	// The orthogonal ranges are the extent of the bumps (see getChannelBounds).
	var points = (vertex != null && vertex.shape != null &&
		vertex.view.graph.getRoundedPolygonOutline != null) ?
		vertex.view.graph.getRoundedPolygonOutline(vertex, bounds) : null;
	var pt = (points != null) ? getOutlinePerimeterPoint(bounds, points, next, orthogonal,
		vertex.view.graph.getOutlineBounds(points)) : null;

	return (pt != null) ? pt : mxPerimeter.EllipsePerimeter.apply(this, arguments);

}

export function outlinePerimeter(bounds: any, vertex: any, next: any, orthogonal: boolean): any {

	// Ends on the convex hull of what the shape paints (perimeter=outlinePerimeter,
	// see Graph.getPerimeterOutline), or on the bounds if it paints nothing
	var pts = (vertex != null && vertex.view.graph.getPerimeterOutline != null) ?
		vertex.view.graph.getPerimeterOutline(vertex, bounds) : null;
	var pt = null;

	if (pts != null)
	{
		var c = new mxPoint(bounds.getCenterX(), bounds.getCenterY());
		var b = vertex.view.graph.getOutlineBounds(pts);

		if (orthogonal)
		{
			// Uses the extent of the outline as it may not reach the bounds
			// (see getChannelBounds), and the axis from beyond the far side
			// of the outline as the centre may not be inside it on the axis
			var p1 = null;

			if (next.x < b.x || next.x > b.x + b.width)
			{
				p1 = new mxPoint((next.x < c.x) ? b.x + b.width + 1 : b.x - 1, next.y);
			}
			else
			{
				p1 = new mxPoint(next.x, (next.y < c.y) ? b.y + b.height + 1 : b.y - 1);
			}

			pt = mxUtils.getPerimeterPoint(pts, p1, next);
		}

		// Probes with a point on the ray from the centre beyond the outline,
		// which may reach far beyond the bounds (eg. the tail of a callout),
		// as the next point may be on or inside the outline
		var dx = next.x - c.x;
		var dy = next.y - c.y;
		var d = Math.sqrt(dx * dx + dy * dy);

		if (pt == null && d > 0)
		{
			var f = Math.max(2 * (bounds.width + bounds.height),
				Math.max(Math.abs(b.x - c.x), Math.abs(b.x + b.width - c.x)) +
				Math.max(Math.abs(b.y - c.y), Math.abs(b.y + b.height - c.y)) + 1) / d;
			pt = mxUtils.getPerimeterPoint(pts, c, new mxPoint(c.x + dx * f, c.y + dy * f));
		}
	}

	return (pt != null) ? pt : mxPerimeter.RectanglePerimeter.apply(this, arguments);

}

/** A vendored shape class, looked up by the name draw.io registered it under. */
function shapePrototype(name: string): any {
    const ctor = ShapeRegistry.get(name);
    return (ctor as any)?.prototype ?? {};
}

export function getCalloutOutline(vertex, bounds)
{
	var s = vertex.view.scale;
	var direction = mxUtils.getValue(vertex.style, mxConstants.STYLE_DIRECTION, mxConstants.DIRECTION_EAST);
	var vertical = direction == mxConstants.DIRECTION_NORTH || direction == mxConstants.DIRECTION_SOUTH;
	var w = (vertical) ? bounds.height : bounds.width;
	var h = (vertical) ? bounds.width : bounds.height;
	var size = Math.max(0, Math.min(h, parseFloat(mxUtils.getValue(vertex.style, 'size',
		shapePrototype('callout').size)) * s));
	var dx = w * Math.max(0, Math.min(1, parseFloat(mxUtils.getValue(vertex.style, 'position',
		shapePrototype('callout').position))));
	var dx2 = w * Math.max(0, Math.min(1, parseFloat(mxUtils.getValue(vertex.style, 'position2',
		shapePrototype('callout').position2))));
	var base = Math.max(0, Math.min(w, parseFloat(mxUtils.getValue(vertex.style, 'base',
		shapePrototype('callout').base)) * s));
	var pts = [new mxPoint(0, 0), new mxPoint(w, 0), new mxPoint(w, h - size),
		new mxPoint(Math.min(w, dx + base), h - size), new mxPoint(dx2, h),
		new mxPoint(Math.max(0, dx), h - size), new mxPoint(0, h - size), new mxPoint(0, 0)];
	var rot = (direction == mxConstants.DIRECTION_NORTH) ? 270 :
		((direction == mxConstants.DIRECTION_WEST) ? 180 :
		((direction == mxConstants.DIRECTION_SOUTH) ? 90 : 0));
	var cos = Math.cos(mxUtils.toRadians(rot));
	var sin = Math.sin(mxUtils.toRadians(rot));
	var center = new mxPoint(bounds.getCenterX(), bounds.getCenterY());

	for (var i = 0; i < pts.length; i++)
	{
		pts[i] = mxUtils.getRotatedPoint(new mxPoint(center.x + pts[i].x - w / 2,
			center.y + pts[i].y - h / 2), cos, sin, center);
	}

	return pts;
}

export function getOutlinePerimeterPoint(bounds, points, next, orthogonal, range)
{
	range = (range != null) ? range : bounds;
	var x = range.x;
	var y = range.y;
	var w = range.width;
	var h = range.height;
	var center = new mxPoint(bounds.getCenterX(), bounds.getCenterY());
	var result = null;

	if (orthogonal)
	{
		var p1 = center.clone();

		if (next.x < x || next.x > x + w)
		{
			p1.y = next.y;
			result = mxUtils.getPerimeterPoint(points, p1, next);

			if (result == null)
			{
				p1.x = (next.x > p1.x) ? x - 1 : x + w + 1;
				result = mxUtils.getPerimeterPoint(points, p1, next);
			}
		}
		else
		{
			p1.x = next.x;
			result = mxUtils.getPerimeterPoint(points, p1, next);

			if (result == null && (next.y < y || next.y > y + h))
			{
				p1.y = (next.y > p1.y) ? y - 1 : y + h + 1;
				result = mxUtils.getPerimeterPoint(points, p1, next);
			}
		}
	}

	return (result != null) ? result : mxUtils.getPerimeterPoint(points, center, next);
}

export const DRAWIO_PERIMETERS: [string, any][] = [
    ['centerPerimeter', centerPerimeter],
    ['lifelinePerimeter', lifelinePerimeter],
    ['orthogonalPerimeter', orthogonalPerimeter],
    ['backbonePerimeter', backbonePerimeter],
    ['calloutPerimeter', calloutPerimeter],
    ['parallelogramPerimeter', parallelogramPerimeter],
    ['trapezoidPerimeter', trapezoidPerimeter],
    ['stepPerimeter', stepPerimeter],
    ['hexagonPerimeter2', hexagonPerimeter2],
    ['cloudPerimeter', cloudPerimeter],
    ['outlinePerimeter', outlinePerimeter],
];
