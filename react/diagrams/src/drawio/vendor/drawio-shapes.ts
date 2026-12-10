// @ts-nocheck
/**
 * draw.io's own shape classes, vendored.
 *
 * GENERATED — do not edit. Regenerate with:
 *   python3 script/gen-drawio-shapes.py <path to drawio Shapes.js> src/drawio/vendor/drawio-shapes.ts
 *
 * Source: jgraph/drawio @ 9d42d1c, src/main/webapp/js/grapheditor/Shapes.js
 * (Apache-2.0; see NOTICE at the repository root).
 *
 * What changed in the port:
 *  - `function C() { Base.call(this); }; mxUtils.extend(C, Base)` became
 *    `class C extends Base { constructor() { super(); } }`, because an ES6 class
 *    constructor cannot be invoked with `.call(this)`.
 *  - `C.prototype.m = function () {}` became `m() {}` inside the class.
 *  - `mxCellRenderer.registerShape('name', C)` became the DRAWIO_SHAPES entry
 *    below, which `registerDrawioShapes()` applies to the shape registry.
 * The drawing code itself — geometry, comments, style keys — is untouched.
 */
import {
    mxActor, mxArrowConnector, mxCellRenderer, mxClient, mxConnector, mxConstants,
    mxCylinder, mxDoubleEllipse, mxEllipse, mxHexagon, mxObjectIdentity, mxPoint,
    mxRectangle, mxRectangleShape, mxRhombus, mxShape, mxSwimlane, mxUtils,
} from '../mx-compat';

	function addCurvedPath(c, x0, y0, segs, rounded, arcSize)
	{
		if (!rounded || !(arcSize > 0))
		{
			c.moveTo(x0, y0);

			for (var i = 0; i < segs.length; i++)
			{
				var s = segs[i];

				if (s.length == 2)
				{
					c.lineTo(s[0], s[1]);
				}
				else
				{
					c.quadTo(s[0], s[1], s[2], s[3]);
				}
			}

			c.close();
		}
		else
		{
			var last = segs[segs.length - 1];

			if (last[last.length - 2] != x0 || last[last.length - 1] != y0)
			{
				segs = segs.concat([[x0, y0]]);
			}

			// Quadratic curves where lines have the control point in the middle
			var curves = [];
			var p = new mxPoint(x0, y0);

			for (var i = 0; i < segs.length; i++)
			{
				var s = segs[i];
				var pe = new mxPoint(s[s.length - 2], s[s.length - 1]);
				var line = s.length == 2;

				curves.push({p0: p, p1: pe, line: line, corner: false, t0: 0, t1: 0, c: (line) ?
					new mxPoint((p.x + pe.x) / 2, (p.y + pe.y) / 2) :
					new mxPoint(s[0], s[1])});
				p = pe;
			}

			// Finds the corners and the parameters where they are cut off
			for (var i = 0; i < curves.length; i++)
			{
				var q0 = curves[i];
				var q1 = curves[(i + 1) % curves.length];
				var dx0 = q0.p1.x - q0.c.x;
				var dy0 = q0.p1.y - q0.c.y;
				var dx1 = q1.c.x - q1.p0.x;
				var dy1 = q1.c.y - q1.p0.y;
				var d0 = Math.sqrt(dx0 * dx0 + dy0 * dy0);
				var d1 = Math.sqrt(dx1 * dx1 + dy1 * dy1);

				if (Math.abs(dx0 * dy1 - dy0 * dx1) > 1e-6 * d0 * d1)
				{
					q0.corner = true;
					q0.t1 = Math.min(0.5, arcSize / Math.max(1, 2 * d0));
					q1.t0 = Math.min(0.5, arcSize / Math.max(1, 2 * d1));
				}
			}

			p = getQuadPolar(curves[0], curves[0].t0, curves[0].t0);
			c.moveTo(p.x, p.y);

			for (var i = 0; i < curves.length; i++)
			{
				var q0 = curves[i];
				var t = 1 - q0.t1;
				var pe = getQuadPolar(q0, t, t);

				if (q0.line)
				{
					c.lineTo(pe.x, pe.y);
				}
				else
				{
					var pc = getQuadPolar(q0, q0.t0, t);
					c.quadTo(pc.x, pc.y, pe.x, pe.y);
				}

				// Replaces the parts that were cut off with a cubic curve
				// along the tangents of the remaining parts, which is the
				// quadratic curve to the corner point for two lines
				if (q0.corner)
				{
					var q1 = curves[(i + 1) % curves.length];
					var pn = getQuadPolar(q1, q1.t0, q1.t0);
					var c0 = getQuadPolar(q0, t, 1);
					var c1 = getQuadPolar(q1, 0, q1.t0);

					c.curveTo(pe.x + (c0.x - pe.x) * 4 / 3, pe.y + (c0.y - pe.y) * 4 / 3,
						pn.x + (c1.x - pn.x) * 4 / 3, pn.y + (c1.y - pn.y) * 4 / 3, pn.x, pn.y);
				}
			}

			c.close();
		}
	}
	const tan30 = Math.tan(mxUtils.toRadians(30));
	const tan30Dx = (0.5 - tan30) / 2;

	class CubeShape extends mxCylinder {
		constructor() {
			super();
		}
	size = 20;
	darkOpacity = 0;
	darkOpacity2 = 0;
	paintVertexShape(c, x, y, w, h) {
		var s = Math.max(0, Math.min(w, Math.min(h, parseFloat(mxUtils.getValue(this.style, 'size', this.size)))));
		var op = Math.max(-1, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'darkOpacity', this.darkOpacity))));
		var op2 = Math.max(-1, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'darkOpacity2', this.darkOpacity2))));
		c.translate(x, y);

		c.begin();
		c.moveTo(0, 0);
		c.lineTo(w - s, 0);
		c.lineTo(w, s);
		c.lineTo(w, h);
		c.lineTo(s, h);
		c.lineTo(0, h - s);
		c.lineTo(0, 0);
		c.close();
		c.end();
		c.fillAndStroke();

		if (!this.outline)
		{
			c.setShadow(false);

			if (op != 0)
			{
				c.setFillAlpha(Math.abs(op));
				c.setFillColor((op < 0) ? '#FFFFFF' : '#000000');
				c.begin();
				c.moveTo(0, 0);
				c.lineTo(w - s, 0);
				c.lineTo(w, s);
				c.lineTo(s, s);
				c.close();
				c.fill();
			}

			if (op2 != 0)
			{
				c.setFillAlpha(Math.abs(op2));
				c.setFillColor((op2 < 0) ? '#FFFFFF' : '#000000');
				c.begin();
				c.moveTo(0, 0);
				c.lineTo(s, s);
				c.lineTo(s, h);
				c.lineTo(0, h - s);
				c.close();
				c.fill();
			}

			c.begin();
			c.moveTo(s, h);
			c.lineTo(s, s);
			c.lineTo(0, 0);
			c.moveTo(s, s);
			c.lineTo(w, s);
			c.end();
			c.stroke();
		}

	}
	getLabelMargins(rect) {
		if (mxUtils.getValue(this.style, 'boundedLbl', false))
		{
			var s = parseFloat(mxUtils.getValue(this.style, 'size', this.size)) * this.scale;

			return new mxRectangle(s, s, 0, 0);
		}

		return null;

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	CubeShape.prototype.size = 20;
	CubeShape.prototype.darkOpacity = 0;
	CubeShape.prototype.darkOpacity2 = 0;

	class WireShape extends mxConnector {
		constructor() {
			super();
		}
	/**
	* The wire draws a line along its path, as wide as its stroke, so the
	* rubberband of Fusion selects it where it crosses that line
	* (Graph.getRegionIntersectionPath).
	*/
	pathIsLine = true;
	paintEdgeShape(c, pts) {
		// The indirection via functions for markers is needed in
		// order to apply the offsets before painting the line and
		// paint the markers after painting the line.
		var sourceMarker = this.createMarker(c, pts, true);
		var targetMarker = this.createMarker(c, pts, false);

		// Paints base line without dash pattern
		c.setDashed(false);
		mxPolyline.prototype.paintEdgeShape.apply(this, arguments);

		// Paints dashed line with dash pattern and fill color
		if (this.isDashed != null)
		{
			c.setDashed(this.isDashed, (this.style != null) ?
				mxUtils.getValue(this.style, mxConstants.STYLE_FIX_DASH, false) == 1 : false);
		}

		c.setShadow(false);
		c.setStrokeColor(this.fill);
		mxPolyline.prototype.paintEdgeShape.apply(this, arguments);

		// Paints markers with stroke color
		c.setStrokeColor(this.stroke);
		c.setFillColor(this.stroke);
		c.setDashed(false);

		if (sourceMarker != null)
		{
			sourceMarker();
		}

		if (targetMarker != null)
		{
			targetMarker();
		}

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	WireShape.prototype.pathIsLine = true;

	class WaypointShape extends mxCylinder {
		constructor() {
			super();
		}
	size = 6;
	paintVertexShape(c, x, y, w, h) {
		c.setFillColor(this.stroke);
		var s = Math.max(0, parseFloat(mxUtils.getValue(this.style, 'size', this.size)) - 2) + 2 * this.strokewidth;
		c.ellipse(x + (w - s) * 0.5, y + (h - s) * 0.5, s, s);
		c.fill();

		c.setFillColor(mxConstants.NONE);
		c.rect(x, y, w, h);
		c.fill();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	WaypointShape.prototype.size = 6;

	class TieShape extends mxShape {
		constructor() {
			super();
		}
	paintVertexShape(c, x, y, w, h) {
		var layout = (this.state != null) ? this.state.tieLayout : null;
		var length = (layout != null) ? layout.length : 12;
		var sw = Math.max(0, Math.min(100, this.strokewidth));
		var cx = x + w / 2;
		var cy = y + h / 2;

		if (layout != null)
		{
			c.rotate(Math.atan2(layout.direction.y, layout.direction.x) * 180 / Math.PI,
				false, false, cx, cy);
		}

		c.setLineCap('round');
		c.begin();
		c.moveTo(cx, cy - length / 2);
		c.lineTo(cx, cy + length / 2);
		c.stroke();

		c.setFillColor(this.stroke);
		c.rect(cx - sw, cy + length / 2, 2 * sw, 1.5 * sw);
		c.fill();

	}
	}

	class IsoRectangleShape extends mxActor {
		constructor() {
			super();
		}
	size = 20;
	redrawPath(path, x, y, w, h) {
		var m = Math.min(w, h / tan30);

		path.translate((w - m) / 2, (h - m) / 2 + m / 4);
		path.moveTo(0, 0.25 * m);
		path.lineTo(0.5 * m, m * tan30Dx);
		path.lineTo(m, 0.25 * m);
		path.lineTo(0.5 * m, (0.5 - tan30Dx) * m);
		path.lineTo(0, 0.25 * m);
		path.close();
		path.end();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	IsoRectangleShape.prototype.size = 20;

	class IsoCubeShape extends mxCylinder {
		constructor() {
			super();
		}
	size = 20;
	redrawPath(path, x, y, w, h, isForeground) {
		var m = Math.min(w, h / (0.5 + tan30));

		if (isForeground)
		{
			path.moveTo(0, 0.25 * m);
			path.lineTo(0.5 * m, (0.5 - tan30Dx) * m);
			path.lineTo(m, 0.25 * m);
			path.moveTo(0.5 * m, (0.5 - tan30Dx) * m);
			path.lineTo(0.5 * m, (1 - tan30Dx) * m);
			path.end();
		}
		else
		{
			path.translate((w - m) / 2, (h - m) / 2);
			path.moveTo(0, 0.25 * m);
			path.lineTo(0.5 * m, m * tan30Dx);
			path.lineTo(m, 0.25 * m);
			path.lineTo(m, 0.75 * m);
			path.lineTo(0.5 * m, (1 - tan30Dx) * m);
			path.lineTo(0, 0.75 * m);
			path.close();
			path.end();
		}

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	IsoCubeShape.prototype.size = 20;

	class DataStoreShape extends mxCylinder {
		constructor() {
			super();
		}
	redrawPath(c, x, y, w, h, isForeground) {
		var dy = Math.min(h / 2, Math.round(h / 8) + this.strokewidth - 1);

		if ((isForeground && this.fill != null) || (!isForeground && this.fill == null))
		{
			c.moveTo(0, dy);
			c.curveTo(0, 2 * dy, w, 2 * dy, w, dy);

			// Needs separate shapes for correct hit-detection
			if (!isForeground)
			{
				c.stroke();
				c.begin();
			}

			c.translate(0, dy / 2);
			c.moveTo(0, dy);
			c.curveTo(0, 2 * dy, w, 2 * dy, w, dy);

			// Needs separate shapes for correct hit-detection
			if (!isForeground)
			{
				c.stroke();
				c.begin();
			}

			c.translate(0, dy / 2);
			c.moveTo(0, dy);
			c.curveTo(0, 2 * dy, w, 2 * dy, w, dy);

			// Needs separate shapes for correct hit-detection
			if (!isForeground)
			{
				c.stroke();
				c.begin();
			}

			c.translate(0, -dy);
		}

		if (!isForeground)
		{
			c.moveTo(0, dy);
			c.curveTo(0, -dy / 3, w, -dy / 3, w, dy);
			c.lineTo(w, h - dy);
			c.curveTo(w, h + dy / 3, 0, h + dy / 3, 0, h - dy);
			c.close();
		}

	}
	getLabelMargins(rect) {
		return new mxRectangle(0, 2.5 * Math.min(rect.height / 2,
			Math.round(rect.height / 8) + this.strokewidth - 1), 0, 0);

	}
	}

	class NoteShape extends mxCylinder {
		constructor() {
			super();
		}
	size = 30;
	darkOpacity = 0;
	paintVertexShape(c, x, y, w, h) {
		var s = Math.max(0, Math.min(w, Math.min(h, parseFloat(mxUtils.getValue(this.style, 'size', this.size)))));
		var op = Math.max(-1, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'darkOpacity', this.darkOpacity))));
		c.translate(x, y);

		c.begin();
		c.moveTo(0, 0);
		c.lineTo(w - s, 0);
		c.lineTo(w, s);
		c.lineTo(w, h);
		c.lineTo(0, h);
		c.lineTo(0, 0);
		c.close();
		c.end();
		c.fillAndStroke();

		if (!this.outline)
		{
			c.setShadow(false);

			if (op != 0)
			{
				c.setFillAlpha(Math.abs(op));
				c.setFillColor((op < 0) ? '#FFFFFF' : '#000000');
				c.begin();
				c.moveTo(w - s, 0);
				c.lineTo(w - s, s);
				c.lineTo(w, s);
				c.close();
				c.fill();
			}

			c.begin();
			c.moveTo(w - s, 0);
			c.lineTo(w - s, s);
			c.lineTo(w, s);
			c.end();
			c.stroke();
		}

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	NoteShape.prototype.size = 30;
	NoteShape.prototype.darkOpacity = 0;

	class NoteShape2 extends NoteShape {
		constructor() {
			super();
		}
	}

	class IsoCubeShape2 extends mxShape {
		constructor() {
			super();
		}
	isoAngle = 15;
	paintVertexShape(c, x, y, w, h) {
		var isoAngle = Math.max(0.01, Math.min(94, parseFloat(mxUtils.getValue(this.style, 'isoAngle', this.isoAngle)))) * Math.PI / 200 ;
		var isoH = Math.min(w * Math.tan(isoAngle), h * 0.5);

		c.translate(x,y);

		c.begin();
		c.moveTo(w * 0.5, 0);
		c.lineTo(w, isoH);
		c.lineTo(w, h - isoH);
		c.lineTo(w * 0.5, h);
		c.lineTo(0, h - isoH);
		c.lineTo(0, isoH);
		c.close();
		c.fillAndStroke();

		c.setShadow(false);

		c.begin();
		c.moveTo(0, isoH);
		c.lineTo(w * 0.5, 2 * isoH);
		c.lineTo(w, isoH);
		c.moveTo(w * 0.5, 2 * isoH);
		c.lineTo(w * 0.5, h);
		c.stroke();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	IsoCubeShape2.prototype.isoAngle = 15;

	class CylinderShape extends mxShape {
		constructor() {
			super();
		}
	size = 15;
	paintVertexShape(c, x, y, w, h) {
		var size = Math.max(0, Math.min(h * 0.5, parseFloat(mxUtils.getValue(this.style, 'size', this.size))));

		c.translate(x,y);

		if (size == 0)
		{
			c.rect(0, 0, w, h);
			c.fillAndStroke();
		}
		else
		{
			c.begin();
			c.moveTo(0, size);
			c.arcTo(w * 0.5, size, 0, 0, 1, w * 0.5, 0);
			c.arcTo(w * 0.5, size, 0, 0, 1, w, size);
			c.lineTo(w, h - size);
			c.arcTo(w * 0.5, size, 0, 0, 1, w * 0.5, h);
			c.arcTo(w * 0.5, size, 0, 0, 1, 0, h - size);
			c.close();
			c.fillAndStroke();

			c.setShadow(false);

			c.begin();
			c.moveTo(w, size);
			c.arcTo(w * 0.5, size, 0, 0, 1, w * 0.5, 2 * size);
			c.arcTo(w * 0.5, size, 0, 0, 1, 0, size);
			c.stroke();
		}

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	CylinderShape.prototype.size = 15;

	class CylinderShape3 extends mxCylinder {
		constructor(bounds, fill, stroke, strokewidth) {
			super();
					this.bounds = bounds;
			this.fill = fill;
			this.stroke = stroke;
			this.strokewidth = (strokewidth != null) ? strokewidth : 1;

		}
	size = 15;
	paintVertexShape(c, x, y, w, h) {
		var size = Math.max(0, Math.min(h * 0.5, parseFloat(mxUtils.getValue(this.style, 'size', this.size))));
		var lid = mxUtils.getValue(this.style, 'lid', true);

		c.translate(x,y);

		if (size == 0)
		{
			c.rect(0, 0, w, h);
			c.fillAndStroke();
		}
		else
		{
			c.begin();

			if (lid)
			{
				c.moveTo(0, size);
				c.arcTo(w * 0.5, size, 0, 0, 1, w * 0.5, 0);
				c.arcTo(w * 0.5, size, 0, 0, 1, w, size);
			}
			else
			{
				c.moveTo(0, 0);
				c.arcTo(w * 0.5, size, 0, 0, 0, w * 0.5, size);
				c.arcTo(w * 0.5, size, 0, 0, 0, w, 0);
			}

			c.lineTo(w, h - size);
			c.arcTo(w * 0.5, size, 0, 0, 1, w * 0.5, h);
			c.arcTo(w * 0.5, size, 0, 0, 1, 0, h - size);
			c.close();
			c.fillAndStroke();

			c.setShadow(false);

			if (lid)
			{
				c.begin();
				c.moveTo(w, size);
				c.arcTo(w * 0.5, size, 0, 0, 1, w * 0.5, 2 * size);
				c.arcTo(w * 0.5, size, 0, 0, 1, 0, size);
				c.stroke();
			}
		}

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	CylinderShape3.prototype.size = 15;

	class SwitchShape extends mxActor {
		constructor() {
			super();
		}
	redrawPath(c, x, y, w, h) {
		var curve = 0.5;
		c.moveTo(0, 0);
		c.quadTo(w / 2, h * curve,  w, 0);
		c.quadTo(w * (1 - curve), h / 2, w, h);
		c.quadTo(w / 2, h * (1 - curve), 0, h);
		c.quadTo(w * curve, h / 2, 0, 0);
		c.end();

	}
	}

	class FolderShape extends mxCylinder {
		constructor() {
			super();
		}
	tabWidth = 60;
	tabHeight = 20;
	tabPosition = 'right';
	arcSize = 0.1;
	isRoundable() {
		return true;

	}
	paintVertexShape(c, x, y, w, h) {
		c.translate(x, y);

		var dx = Math.max(0, Math.min(w, parseFloat(mxUtils.getValue(this.style, 'tabWidth', this.tabWidth))));
		var dy = Math.max(0, Math.min(h, parseFloat(mxUtils.getValue(this.style, 'tabHeight', this.tabHeight))));
		var tp = mxUtils.getValue(this.style, 'tabPosition', this.tabPosition);
		var rounded = mxUtils.getValue(this.style, 'rounded', false);
		var absArcSize = mxUtils.getValue(this.style, 'absoluteArcSize', false);
		var arcSize = parseFloat(mxUtils.getValue(this.style, 'arcSize', this.arcSize));

		if (!absArcSize)
		{
			arcSize = Math.min(w, h) * arcSize;
		}

		arcSize = Math.min(arcSize, w * 0.5, (h - dy) * 0.5);

		dx = Math.max(dx, arcSize);
		dx = Math.min(w - arcSize, dx);

		if (!rounded)
		{
			arcSize = 0;
		}

		c.begin();

		if (tp == 'left')
		{
			c.moveTo(Math.max(arcSize, 0), dy);
			c.lineTo(Math.max(arcSize, 0), 0);
			c.lineTo(dx, 0);
			c.lineTo(dx, dy);
		}
		// Right is default
		else
		{
			c.moveTo(w - dx, dy);
			c.lineTo(w - dx, 0);
			c.lineTo(w - Math.max(arcSize, 0), 0);
			c.lineTo(w - Math.max(arcSize, 0), dy);
		}

		if (rounded)
		{
			c.moveTo(0, arcSize + dy);
			c.arcTo(arcSize, arcSize, 0, 0, 1, arcSize, dy);
			c.lineTo(w - arcSize, dy);
			c.arcTo(arcSize, arcSize, 0, 0, 1, w, arcSize + dy);
			c.lineTo(w, h - arcSize);
			c.arcTo(arcSize, arcSize, 0, 0, 1, w - arcSize, h);
			c.lineTo(arcSize, h);
			c.arcTo(arcSize, arcSize, 0, 0, 1, 0, h - arcSize);
		}
		else
		{
			c.moveTo(0, dy);
			c.lineTo(w, dy);
			c.lineTo(w, h);
			c.lineTo(0, h);
		}

		c.close();
		c.fillAndStroke();

		c.setShadow(false);

		var sym = mxUtils.getValue(this.style, 'folderSymbol', null);

		if (sym == 'triangle')
		{
			c.begin();
			c.moveTo(w - 30, dy + 20);
			c.lineTo(w - 20, dy + 10);
			c.lineTo(w - 10, dy + 20);
			c.close();
			c.stroke();
		}

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	FolderShape.prototype.tabWidth = 60;
	FolderShape.prototype.tabHeight = 20;
	FolderShape.prototype.tabPosition = 'right';
	FolderShape.prototype.arcSize = 0.1;

	class UMLStateShape extends mxCylinder {
		constructor() {
			super();
		}
	arcSize = 0.1;
	paintVertexShape(c, x, y, w, h) {
		c.translate(x, y);

		var rounded = mxUtils.getValue(this.style, 'rounded', false);
		var absArcSize = mxUtils.getValue(this.style, 'absoluteArcSize', false);
		var arcSize = parseFloat(mxUtils.getValue(this.style, 'arcSize', this.arcSize));
		var connPoint = mxUtils.getValue(this.style, 'umlStateConnection', null);

		if (!absArcSize)
		{
			arcSize = Math.min(w, h) * arcSize;
		}

		arcSize = Math.min(arcSize, w * 0.5, h * 0.5);

		if (!rounded)
		{
			arcSize = 0;
		}

		var dx = 0;

		if (connPoint != null)
		{
			dx = 10;
		}

		c.begin();
		c.moveTo(dx, arcSize);
		c.arcTo(arcSize, arcSize, 0, 0, 1, dx + arcSize, 0);
		c.lineTo(w - arcSize, 0);
		c.arcTo(arcSize, arcSize, 0, 0, 1, w, arcSize);
		c.lineTo(w, h - arcSize);
		c.arcTo(arcSize, arcSize, 0, 0, 1, w - arcSize, h);
		c.lineTo(dx + arcSize, h);
		c.arcTo(arcSize, arcSize, 0, 0, 1, dx, h - arcSize);
		c.close();
		c.fillAndStroke();

		c.setShadow(false);

		var sym = mxUtils.getValue(this.style, 'umlStateSymbol', null);

		if (sym == 'collapseState')
		{
			c.roundrect(w - 40, h - 20, 10, 10, 3, 3);
			c.stroke();
			c.roundrect(w - 20, h - 20, 10, 10, 3, 3);
			c.stroke();
			c.begin();
			c.moveTo(w - 30, h - 15);
			c.lineTo(w - 20, h - 15);
			c.stroke();
		}

		if (connPoint == 'connPointRefEntry')
		{
			c.ellipse(0, h * 0.5 - 10, 20, 20);
			c.fillAndStroke();
		}
		else if (connPoint == 'connPointRefExit')
		{
			c.ellipse(0, h * 0.5 - 10, 20, 20);
			c.fillAndStroke();

			c.begin();
			c.moveTo(5, h * 0.5 - 5);
			c.lineTo(15, h * 0.5 + 5);
			c.moveTo(15, h * 0.5 - 5);
			c.lineTo(5, h * 0.5 + 5);
			c.stroke();
		}

	}
	getLabelMargins(rect) {
		if (mxUtils.getValue(this.style, 'boundedLbl', false))
		{
			var connPoint = mxUtils.getValue(this.style, 'umlStateConnection', null);

			if (connPoint != null)
			{
				return new mxRectangle(10 * this.scale, 0, 0, 0);
			}
		}

		return null;

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	UMLStateShape.prototype.arcSize = 0.1;

	class CardShape extends mxActor {
		constructor() {
			super();
		}
	size = 30;
	isRoundable() {
		return true;

	}
	redrawPath(c, x, y, w, h) {
		var s = Math.max(0, Math.min(w, Math.min(h, parseFloat(mxUtils.getValue(this.style, 'size', this.size)))));
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		this.addPoints(c, [new mxPoint(s, 0), new mxPoint(w, 0), new mxPoint(w, h), new mxPoint(0, h), new mxPoint(0, s)],
				this.isRounded, arcSize, true);
		c.end();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	CardShape.prototype.size = 30;

	class TapeShape extends mxActor {
		constructor() {
			super();
		}
	size = 0.4;
	isRoundable() {
		return true;

	}
	redrawPath(c, x, y, w, h) {
		var dy = h * Math.max(0, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'size', this.size))));
		var fy = 1.4;
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;

		addCurvedPath(c, 0, dy / 2, [[w / 4, dy * fy, w / 2, dy / 2],
			[w * 3 / 4, dy * (1 - fy), w, dy / 2], [w, h - dy / 2],
			[w * 3 / 4, h - dy * fy, w / 2, h - dy / 2],
			[w / 4, h - dy * (1 - fy), 0, h - dy / 2], [0, dy / 2]],
			this.isRounded, arcSize);
		c.end();

	}
	getLabelBounds(rect) {
		if (mxUtils.getValue(this.style, 'boundedLbl', false))
		{
			var size = mxUtils.getValue(this.style, 'size', this.size);			
			var w = rect.width;
			var h = rect.height;

			if (this.direction == null ||
					this.direction == mxConstants.DIRECTION_EAST ||
					this.direction == mxConstants.DIRECTION_WEST)
			{
				var dy = h * size;

				return new mxRectangle(rect.x, rect.y + dy, w, h - 2 * dy);
			}
			else
			{
				var dx = w * size;

				return new mxRectangle(rect.x + dx, rect.y, w - 2 * dx, h);
			}
		}

		return rect;

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	TapeShape.prototype.size = 0.4;

	class DocumentShape extends mxActor {
		constructor() {
			super();
		}
	size = 0.3;
	isRoundable() {
		return true;

	}
	getLabelMargins(rect) {
		if (mxUtils.getValue(this.style, 'boundedLbl', false))
		{
			return new mxRectangle(0, 0, 0, parseFloat(mxUtils.getValue(
				this.style, 'size', this.size)) * rect.height);
		}

		return null;

	}
	redrawPath(c, x, y, w, h) {
		var dy = h * Math.max(0, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'size', this.size))));
		var fy = 1.4;
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;

		// Left side ends at the corner if rounded and at dy / 2 as before otherwise
		addCurvedPath(c, 0, 0, [[w, 0], [w, h - dy / 2],
			[w * 3 / 4, h - dy * fy, w / 2, h - dy / 2],
			[w / 4, h - dy * (1 - fy), 0, h - dy / 2],
			[0, (this.isRounded) ? 0 : dy / 2]],
			this.isRounded, arcSize);
		c.end();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	DocumentShape.prototype.size = 0.3;

	class ParallelogramShape extends mxActor {
		constructor() {
			super();
		}
	size = 0.2;
	fixedSize = 20;
	isRoundable() {
		return true;

	}
	redrawPath(c, x, y, w, h) {
		var fixed = mxUtils.getValue(this.style, 'fixedSize', '0') != '0';

		var dx = (fixed) ? Math.max(0, Math.min(w, parseFloat(mxUtils.getValue(this.style, 'size', this.fixedSize)))) : w * Math.max(0, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'size', this.size))));
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		this.addPoints(c, [new mxPoint(0, h), new mxPoint(dx, 0), new mxPoint(w, 0), new mxPoint(w - dx, h)],
				this.isRounded, arcSize, true);
		c.end();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	ParallelogramShape.prototype.size = 0.2;
	ParallelogramShape.prototype.fixedSize = 20;

	class TrapezoidShape extends mxActor {
		constructor() {
			super();
		}
	size = 0.2;
	fixedSize = 20;
	isRoundable() {
		return true;

	}
	redrawPath(c, x, y, w, h) {
		var fixed = mxUtils.getValue(this.style, 'fixedSize', '0') != '0';

		var dx = (fixed) ? Math.max(0, Math.min(w * 0.5, parseFloat(mxUtils.getValue(this.style, 'size', this.fixedSize)))) : w * Math.max(0, Math.min(0.5, parseFloat(mxUtils.getValue(this.style, 'size', this.size))));
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		this.addPoints(c, [new mxPoint(0, h), new mxPoint(dx, 0), new mxPoint(w - dx, 0), new mxPoint(w, h)],
				this.isRounded, arcSize, true);

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	TrapezoidShape.prototype.size = 0.2;
	TrapezoidShape.prototype.fixedSize = 20;

	class CurlyBracketShape extends mxActor {
		constructor() {
			super();
		}
	size = 0.5;
	redrawPath(c, x, y, w, h) {
		c.setFillColor(null);
		var s = w * Math.max(0, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'size', this.size))));
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		this.addPoints(c, [new mxPoint(w, 0), new mxPoint(s, 0), new mxPoint(s, h / 2),
		                   new mxPoint(0, h / 2), new mxPoint(s, h / 2), new mxPoint(s, h),
		                   new mxPoint(w, h)], this.isRounded, arcSize, false);
		c.end();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	CurlyBracketShape.prototype.size = 0.5;

	class ParallelMarkerShape extends mxActor {
		constructor() {
			super();
		}
	redrawPath(c, x, y, w, h) {
		c.setStrokeWidth(1);
		c.setFillColor(this.stroke);
		var w2 = w / 5;
		c.rect(0, 0, w2, h);
		c.fillAndStroke();
		c.rect(2 * w2, 0, w2, h);
		c.fillAndStroke();
		c.rect(4 * w2, 0, w2, h);
		c.fillAndStroke();

	}
	}

	class ProcessShape extends mxRectangleShape {
		constructor() {
			super();
		}
	size = 0.1;
	fixedSize = false;
	isHtmlAllowed() {
		return false;

	}
	getLabelBounds(rect) {
		if (mxUtils.getValue(this.state.style, mxConstants.STYLE_HORIZONTAL, true) ==
			(this.direction == null ||
			this.direction == mxConstants.DIRECTION_EAST ||
			this.direction == mxConstants.DIRECTION_WEST))
		{
			var w = rect.width;
			var h = rect.height;
			var r = new mxRectangle(rect.x, rect.y, w, h);

			var isFixedSize = mxUtils.getValue(this.style, 'fixedSize', this.fixedSize);
			var inset = parseFloat(mxUtils.getValue(this.style, 'size', this.size));

			if (isFixedSize)
			{
				inset = Math.max(0, Math.min(w, inset * this.scale));
			}
			else
			{
				inset = w * Math.max(0, Math.min(1, inset));

				if (this.isRounded)
				{
					var f = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE,
						mxConstants.RECTANGLE_ROUNDING_FACTOR * 100) / 100;
					inset = Math.max(inset, Math.min(w * f, h * f));
				}
			}

			r.x += Math.round(inset);
			r.width -= Math.round(2 * inset);

			return r;
		}

		return rect;

	}
	paintForeground(c, x, y, w, h) {
		var isFixedSize = mxUtils.getValue(this.style, 'fixedSize', this.fixedSize);
		var inset = parseFloat(mxUtils.getValue(this.style, 'size', this.size));

		if (isFixedSize)
		{
			inset = Math.max(0, Math.min(w, inset));
		}
		else
		{
			inset = w * Math.max(0, Math.min(1, inset));
		}

		if (this.isRounded)
		{
			var f = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE,
				mxConstants.RECTANGLE_ROUNDING_FACTOR * 100) / 100;
			inset = Math.max(inset, Math.min(w * f, h * f));
		}

		// Crisp rendering of inner lines
		inset = Math.round(inset);

		c.begin();
		c.moveTo(x + inset, y);
		c.lineTo(x + inset, y + h);
		c.moveTo(x + w - inset, y);
		c.lineTo(x + w - inset, y + h);
		c.end();
		c.stroke();
		mxRectangleShape.prototype.paintForeground.apply(this, arguments);

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	ProcessShape.prototype.size = 0.1;
	ProcessShape.prototype.fixedSize = false;

	class TransparentShape extends mxRectangleShape {
		constructor() {
			super();
		}
	paintBackground(c, x, y, w, h) {
		c.setFillColor(mxConstants.NONE);
		c.rect(x, y, w, h);
		c.fill();

	}
	paintForeground(c, x, y, w, h) {


	}
	isGlassable() {
		return false;

	}
	}

	class CalloutShape extends mxHexagon {
		constructor() {
			super();
		}
	size = 30;
	position = 0.5;
	position2 = 0.5;
	base = 20;
	getLabelMargins() {
		return new mxRectangle(0, 0, 0, parseFloat(mxUtils.getValue(
			this.style, 'size', this.size)) * this.scale);

	}
	isRoundable() {
		return true;

	}
	redrawPath(c, x, y, w, h) {
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		var s = Math.max(0, Math.min(h, parseFloat(mxUtils.getValue(this.style, 'size', this.size))));
		var dx = w * Math.max(0, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'position', this.position))));
		var dx2 = w * Math.max(0, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'position2', this.position2))));
		var base = Math.max(0, Math.min(w, parseFloat(mxUtils.getValue(this.style, 'base', this.base))));

		this.addPoints(c, [new mxPoint(0, 0), new mxPoint(w, 0), new mxPoint(w, h - s),
			new mxPoint(Math.min(w, dx + base), h - s), new mxPoint(dx2, h),
			new mxPoint(Math.max(0, dx), h - s), new mxPoint(0, h - s)],
			this.isRounded, arcSize, true, [4]);

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	CalloutShape.prototype.size = 30;
	CalloutShape.prototype.position = 0.5;
	CalloutShape.prototype.position2 = 0.5;
	CalloutShape.prototype.base = 20;

	class WedgeCalloutShape extends mxActor {
		constructor() {
			super();
		}
	tipX = -0.25;
	tipY = 1;
	base = 20;
	// Limits the tip offset relative to width and height to keep
	// bounding boxes finite for untrusted styles
	maxTipOffset = 100;
	isRoundable() {
		return true;

	}
	// Returns the clamped tip offset relative to width and height
	// as seen from the center of the bubble
	getTipOffset() {
		var max = this.maxTipOffset;
		var tx = parseFloat(mxUtils.getValue(this.style, 'tipX', this.tipX));
		var ty = parseFloat(mxUtils.getValue(this.style, 'tipY', this.tipY));

		return new mxPoint(Math.max(-max, Math.min(max, (isFinite(tx)) ? tx : this.tipX)),
			Math.max(-max, Math.min(max, (isFinite(ty)) ? ty : this.tipY)));

	}
	// Returns the tail as {points: [base1, tip, base2], index: insertion
	// index in the clockwise bubble path} in local coordinates, or null
	// if the tip is inside of the bubble
	getTailPoints(w, h) {
		var tip = this.getTipOffset();
		var dx = tip.x * w;
		var dy = tip.y * h;

		if (Math.abs(dx) <= w / 2 && Math.abs(dy) <= h / 2)
		{
			return null;
		}

		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		var base = parseFloat(mxUtils.getValue(this.style, 'base', this.base));
		base = (isFinite(base)) ? Math.max(0, base) : this.base;
		var inset = (this.isRounded) ? arcSize : 0;
		var tp = new mxPoint(w / 2 + dx, h / 2 + dy);

		if (Math.abs(dx) * h >= Math.abs(dy) * w && dx != 0)
		{
			// Tail exits through the left or right side
			inset = Math.min(inset, h / 2);
			var hb = Math.max(0, Math.min(base, h - 2 * inset)) / 2;
			var ey = h / 2 + dy * (w / 2) / Math.abs(dx);
			ey = Math.max(inset + hb, Math.min(h - inset - hb, ey));

			return (dx > 0) ?
				{points: [new mxPoint(w, ey - hb), tp, new mxPoint(w, ey + hb)], index: 2} :
				{points: [new mxPoint(0, ey + hb), tp, new mxPoint(0, ey - hb)], index: 4};
		}
		else
		{
			// Tail exits through the top or bottom side
			inset = Math.min(inset, w / 2);
			var hb = Math.max(0, Math.min(base, w - 2 * inset)) / 2;
			var ex = w / 2 + dx * (h / 2) / Math.abs(dy);
			ex = Math.max(inset + hb, Math.min(w - inset - hb, ex));

			return (dy > 0) ?
				{points: [new mxPoint(ex + hb, h), tp, new mxPoint(ex - hb, h)], index: 3} :
				{points: [new mxPoint(ex - hb, 0), tp, new mxPoint(ex + hb, 0)], index: 1};
		}

	}
	redrawPath(c, x, y, w, h) {
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		var pts = [new mxPoint(0, 0), new mxPoint(w, 0), new mxPoint(w, h), new mxPoint(0, h)];
		var tail = this.getTailPoints(w, h);
		var exclude = null;

		if (tail != null)
		{
			pts.splice.apply(pts, [tail.index, 0].concat(tail.points));
			exclude = [tail.index, tail.index + 1, tail.index + 2];
		}

		this.addPoints(c, pts, this.isRounded, arcSize, true, exclude);

	}
	// Adds the tail tip to the bounding box so that exports and fit
	// include the tail. Must apply the same transform as
	// mxShape.updateTransform: mirror at the center of the unrotated
	// paint bounds, then rotation by getShapeRotation around that center.
	getShapeBoundingBox() {
		var bbox = mxShape.prototype.getShapeBoundingBox.apply(this, arguments);

		if (bbox != null && this.bounds != null)
		{
			// Tail points use unscaled coordinates like in redrawPath
			var b = this.createBoundingBox();
			var s = this.scale;
			var w = b.width / s;
			var h = b.height / s;
			var tail = this.getTailPoints(w, h);

			if (tail != null)
			{
				var tp = tail.points[1];
				var cx = b.x + b.width / 2;
				var cy = b.y + b.height / 2;
				var rect = new mxRectangle(
					cx + (tp.x - w / 2) * s * ((this.flipH) ? -1 : 1),
					cy + (tp.y - h / 2) * s * ((this.flipV) ? -1 : 1), 0, 0);
				this.augmentBoundingBox(rect);

				// The miter join at an acute tip extends up to
				// min(miterlimit, 1 / sin(a / 2)) * strokewidth / 2
				// beyond the tip where a is the tip angle (the canvas
				// miterlimit is 10, see mxAbstractCanvas2D.createState)
				var v1x = tail.points[0].x - tp.x;
				var v1y = tail.points[0].y - tp.y;
				var v2x = tail.points[2].x - tp.x;
				var v2y = tail.points[2].y - tp.y;
				var n1 = Math.sqrt(v1x * v1x + v1y * v1y);
				var n2 = Math.sqrt(v2x * v2x + v2y * v2y);

				if (n1 > 0 && n2 > 0)
				{
					var cos = Math.max(-1, Math.min(1, (v1x * v2x + v1y * v2y) / (n1 * n2)));
					var sinHalf = Math.sqrt((1 - cos) / 2);
					var miter = (sinHalf > 0) ? Math.min(10, 1 / sinHalf) : 10;
					rect.grow((miter - 1) * this.strokewidth * this.scale / 2);
				}

				var rot = this.getShapeRotation();

				if (rot != 0)
				{
					rect = mxUtils.getBoundingBox(rect, rot, new mxPoint(cx, cy));
				}

				bbox.add(rect);
			}
		}

		return bbox;

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	WedgeCalloutShape.prototype.tipX = -0.25;
	WedgeCalloutShape.prototype.tipY = 1;
	WedgeCalloutShape.prototype.base = 20;
	WedgeCalloutShape.prototype.maxTipOffset = 100;

	class StepShape extends mxActor {
		constructor() {
			super();
		}
	size = 0.2;
	fixedSize = 20;
	isRoundable() {
		return true;

	}
	redrawPath(c, x, y, w, h) {
		var fixed = mxUtils.getValue(this.style, 'fixedSize', '0') != '0';
		var s = (fixed) ? Math.max(0, Math.min(w, parseFloat(mxUtils.getValue(this.style, 'size', this.fixedSize)))) :
			w * Math.max(0, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'size', this.size))));
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		this.addPoints(c, [new mxPoint(0, 0), new mxPoint(w - s, 0), new mxPoint(w, h / 2), new mxPoint(w - s, h),
		                   new mxPoint(0, h), new mxPoint(s, h / 2)], this.isRounded, arcSize, true);
		c.end();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	StepShape.prototype.size = 0.2;
	StepShape.prototype.fixedSize = 20;

	class HexagonShape extends mxHexagon {
		constructor() {
			super();
		}
	size = 0.25;
	fixedSize = 20;
	isRoundable() {
		return true;

	}
	redrawPath(c, x, y, w, h) {
		var fixed = mxUtils.getValue(this.style, 'fixedSize', '0') != '0';
		var s = (fixed) ? Math.max(0, Math.min(w * 0.5, parseFloat(mxUtils.getValue(this.style, 'size', this.fixedSize)))) :
			w * Math.max(0, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'size', this.size))));
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		this.addPoints(c, [new mxPoint(s, 0), new mxPoint(w - s, 0), new mxPoint(w, 0.5 * h), new mxPoint(w - s, h),
		                   new mxPoint(s, h), new mxPoint(0, 0.5 * h)], this.isRounded, arcSize, true);

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	HexagonShape.prototype.size = 0.25;
	HexagonShape.prototype.fixedSize = 20;

	class PlusShape extends mxRectangleShape {
		constructor() {
			super();
		}
	isHtmlAllowed() {
		return false;

	}
	paintForeground(c, x, y, w, h) {
		var border = Math.min(w / 5, h / 5) + 1;

		c.begin();
		c.moveTo(x + w / 2, y + border);
		c.lineTo(x + w / 2, y + h - border);
		c.moveTo(x + border, y + h / 2);
		c.lineTo(x + w - border, y + h / 2);
		c.end();
		c.stroke();
		mxRectangleShape.prototype.paintForeground.apply(this, arguments);

	}
	}

	class ExtendedShape extends mxRectangleShape {
		constructor() {
			super();
		}
	isHtmlAllowed() {
		return false;

	}
	getLabelBounds(rect) {
		if (this.style['double'] == 1)
		{
			var margin = (Math.max(2, this.strokewidth + 1) + parseFloat(
				this.style[mxConstants.STYLE_MARGIN] || 0)) * this.scale;

			return new mxRectangle(rect.x + margin, rect.y + margin,
				rect.width - 2 * margin, rect.height - 2 * margin);
		}

		return rect;

	}
	paintForeground(c, x, y, w, h) {
		if (this.style != null)
		{
			if (!this.outline && this.style['double'] == 1)
			{
				var margin = Math.max(2, this.strokewidth + 1) + parseFloat(this.style[mxConstants.STYLE_MARGIN] || 0);
				x += margin;
				y += margin;
				w -= 2 * margin;
				h -= 2 * margin;

				if (w > 0 && h > 0)
				{
					mxRectangleShape.prototype.paintBackground.apply(this, arguments);
				}
			}

			c.setDashed(false);

			// Draws the symbols defined in the style. The symbols are
			// numbered from 1...n. Possible postfixes are align,
			// verticalAlign, spacing, arcSpacing, width, height
			var counter = 0;
			var shape = null;

			do
			{
				shape = mxCellRenderer.defaultShapes[this.style['symbol' + counter]];

				if (shape != null)
				{
					var align = this.style['symbol' + counter + 'Align'];
					var valign = this.style['symbol' + counter + 'VerticalAlign'];
					var width = this.style['symbol' + counter + 'Width'];
					var height = this.style['symbol' + counter + 'Height'];
					var spacing = this.style['symbol' + counter + 'Spacing'] || 0;
					var vspacing = this.style['symbol' + counter + 'VSpacing'] || spacing;
					var arcspacing = this.style['symbol' + counter + 'ArcSpacing'];

					if (arcspacing != null)
					{
						var arcSize = this.getArcSize(w + this.strokewidth, h + this.strokewidth) * arcspacing;
						spacing += arcSize;
						vspacing += arcSize;
					}

					var x2 = x;
					var y2 = y;

					if (align == mxConstants.ALIGN_CENTER)
					{
						x2 += (w - width) / 2;
					}
					else if (align == mxConstants.ALIGN_RIGHT)
					{
						x2 += w - width - spacing;
					}
					else
					{
						x2 += spacing;
					}

					if (valign == mxConstants.ALIGN_MIDDLE)
					{
						y2 += (h - height) / 2;
					}
					else if (valign == mxConstants.ALIGN_BOTTOM)
					{
						y2 += h - height - vspacing;
					}
					else
					{
						y2 += vspacing;
					}

					c.save();

					// Small hack to pass style along into subshape
					var tmp = new shape();
					// TODO: Clone style and override settings (eg. strokewidth)
					tmp.style = this.style;
					shape.prototype.paintVertexShape.call(tmp, c, x2, y2, width, height);
					c.restore();
				}

				counter++;
			}
			while (shape != null);
		}

		// Paints glass effect
		mxRectangleShape.prototype.paintForeground.apply(this, arguments);

	}
	}

	class MessageShape extends mxCylinder {
		constructor() {
			super();
		}
	redrawPath(path, x, y, w, h, isForeground) {
		if (isForeground)
		{
			path.moveTo(0, 0);
			path.lineTo(w / 2, h / 2);
			path.lineTo(w, 0);
			path.end();
		}
		else
		{
			path.moveTo(0, 0);
			path.lineTo(w, 0);
			path.lineTo(w, h);
			path.lineTo(0, h);
			path.close();
		}

	}
	}

	class UmlActorShape extends mxShape {
		constructor() {
			super();
		}
	paintBackground(c, x, y, w, h) {
		c.translate(x, y);

		// Head
		c.ellipse(w / 4, 0, w / 2, h / 4);
		c.fillAndStroke();

		c.begin();
		c.moveTo(w / 2, h / 4);
		c.lineTo(w / 2, 2 * h / 3);

		// Arms
		c.moveTo(w / 2, h / 3);
		c.lineTo(0, h / 3);
		c.moveTo(w / 2, h / 3);
		c.lineTo(w, h / 3);

		// Legs
		c.moveTo(w / 2, 2 * h / 3);
		c.lineTo(0, h);
		c.moveTo(w / 2, 2 * h / 3);
		c.lineTo(w, h);
		c.end();

		c.stroke();

	}
	}

	class UmlBoundaryShape extends mxShape {
		constructor() {
			super();
		}
	getLabelMargins(rect) {
		return new mxRectangle(rect.width / 6, 0, 0, 0);

	}
	paintBackground(c, x, y, w, h) {
		c.translate(x, y);

		// Base line
		c.begin();
		c.moveTo(0, h / 4);
		c.lineTo(0, h * 3 / 4);
		c.end();
		c.stroke();

		// Horizontal line
		c.begin();
		c.moveTo(0, h / 2);
		c.lineTo(w / 6, h / 2);
		c.end();
		c.stroke();

		// Circle
		c.ellipse(w / 6, 0, w * 5 / 6, h);
		c.fillAndStroke();

	}
	}

	class UmlEntityShape extends mxEllipse {
		constructor() {
			super();
		}
	paintVertexShape(c, x, y, w, h) {
		mxEllipse.prototype.paintVertexShape.apply(this, arguments);

		c.begin();
		c.moveTo(x + w / 8, y + h);
		c.lineTo(x + w * 7 / 8, y + h);
		c.end();
		c.stroke();

	}
	}

	class UmlDestroyShape extends mxShape {
		constructor() {
			super();
		}
	paintVertexShape(c, x, y, w, h) {
		c.translate(x, y);

		c.begin();
		c.moveTo(w, 0);
		c.lineTo(0, h);
		c.moveTo(0, 0);
		c.lineTo(w, h);
		c.end();
		c.stroke();

	}
	}

	class UmlControlShape extends mxShape {
		constructor() {
			super();
		}
	getLabelBounds(rect) {
		return new mxRectangle(rect.x, rect.y + rect.height / 8, rect.width, rect.height * 7 / 8);

	}
	paintBackground(c, x, y, w, h) {
		c.translate(x, y);

		// Upper line
		c.begin();
		c.moveTo(w * 3 / 8, h / 8 * 1.1);
		c.lineTo(w * 5 / 8, 0);
		c.end();
		c.stroke();

		// Circle
		c.ellipse(0, h / 8, w, h * 7 / 8);
		c.fillAndStroke();

	}
	paintForeground(c, x, y, w, h) {
		// Lower line
		c.begin();
		c.moveTo(w * 3 / 8, h / 8 * 1.1);
		c.lineTo(w * 5 / 8, h / 4);
		c.end();
		c.stroke();

	}
	}

	class SeqBoundaryShape extends mxShape {
		constructor() {
			super();
		}
	iconSize = 44;
	paintBackground(c, x, y, w, h) {
		var size = Math.min(this.iconSize, w, h);
		var circleR = size / 2;
		// Handler ~ size*0.9 — close to mermaid's 40 px on a 44 px icon.
		var handlerW = size * 0.9;
		// Bar ~ size*0.45 (mermaid: 20 on 44).
		var barH = size * 0.45;
		// Mermaid centers the CIRCLE on the lifeline (cx = actor.centerX).
		// The bar+handler extend to the LEFT of the circle. Anchor the
		// circle's center on the cell's horizontal center so the lifeline
		// — drawn at x+w/2 by UmlLifeline — passes through the circle's
		// midpoint. Previously the whole shape (bar+handler+circle) was
		// centered on the cell, putting the circle ~handlerW/2 right of
		// the lifeline, which read as misaligned.
		var circleCx = x + w / 2;
		var circleX = circleCx - circleR;
		var cy = y + size / 2;
		// Handler ends just inside the circle's left edge so the line
		// visually meets the circle (mermaid: handler 40 wide, circle r=22,
		// handler-end is ~7 px past circle's left edge).
		var handlerEndX = circleX + handlerW * 0.175;
		var leftX = handlerEndX - handlerW;

		// Vertical bar at the left
		c.begin();
		c.moveTo(leftX, cy - barH / 2);
		c.lineTo(leftX, cy + barH / 2);
		c.end();
		c.stroke();

		// Horizontal handler from bar to circle
		c.begin();
		c.moveTo(leftX, cy);
		c.lineTo(handlerEndX, cy);
		c.end();
		c.stroke();

		// Circle centered on the cell's horizontal center
		c.ellipse(circleX, y, size, size);
		c.fillAndStroke();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	SeqBoundaryShape.prototype.iconSize = 44;

	class SeqQueueShape extends mxShape {
		constructor() {
			super();
		}
	paintBackground(c, x, y, w, h) {
		var ry = h / 2;
		var rx = ry / (2.5 + h / 50);
		c.save();
		c.translate(x, y);

		c.begin();
		c.moveTo(rx, 0);
		c.lineTo(w - rx, 0);
		c.arcTo(rx, ry, 0, 0, 1, w - rx, h);
		c.lineTo(rx, h);
		c.arcTo(rx, ry, 0, 0, 1, rx, 0);
		c.close();
		c.fillAndStroke();
		c.restore();

	}
	paintForeground(c, x, y, w, h) {
		// Wrap in save/restore: paintBackground already accumulated a
		// translate(x, y) on the canvas and mxShape.paintVertexShape does
		// NOT save/restore between bg/fg, so without this guard the
		// foreground curve was committed at (2x, 2y) — visible in
		// docs-sequence-32 where the bottom queue's depth indicator
		// landed at y≈355 instead of inside the y=182–247 bottom box.
		var ry = h / 2;
		var rx = ry / (2.5 + h / 50);
		c.save();
		c.translate(x, y);

		c.begin();
		c.moveTo(w - rx, 0);
		c.arcTo(rx, ry, 0, 0, 0, w - rx, h);
		c.stroke();
		c.restore();

	}
	}

	class SeqCollectionsShape extends mxShape {
		constructor() {
			super();
		}
	paintBackground(c, x, y, w, h) {
		var off = 6;
		c.rect(x + off, y - off, w, h);
		c.fillAndStroke();
		c.rect(x, y, w, h);
		c.fillAndStroke();

	}
	}

	class SeqDatabaseShape extends mxShape {
		constructor() {
			super();
		}
	paintBackground(c, x, y, w, h) {
		var iconW = w / 3;
		var iconH = w / 3;
		var rx = iconW / 2;
		var ry = rx / (2.5 + iconW / 50);
		var cx = x + (w - iconW) / 2;

		// Mermaid path: M(0,ry) a(rx,ry,...,w,0) a(rx,ry,...,-w,0) l(0,h-2ry)
		// a(rx,ry,...,w,0) l(0,-(h-2ry)). First two arcs draw the top "lid"
		// (full ellipse), sides + bottom arc complete the cylinder.
		c.translate(cx, y);

		c.begin();
		c.moveTo(0, ry);
		c.arcTo(rx, ry, 0, 0, 0, iconW, ry);
		c.arcTo(rx, ry, 0, 0, 0, 0, ry);
		c.lineTo(0, iconH - ry);
		c.arcTo(rx, ry, 0, 0, 0, iconW, iconH - ry);
		c.lineTo(iconW, ry);
		c.fillAndStroke();

	}
	}

	class SeqActorStickShape extends mxShape {
		constructor() {
			super();
		}
	paintBackground(c, x, y, w, h) {
		var headR = 15;
		var torsoH = 20;
		var armsW = 36;
		var legsH = 15;
		var legsW = 32;
		var iconH = headR * 2 + torsoH + legsH;
		var cx = x + w / 2;
		// Mermaid's stick figure starts ~5 px above the actor cell top
		// (head overflows upward) and ends well above the cell bottom,
		// leaving the bottom band free for the label. Anchor to the top
		// of the cell so callers can size cell.height = iconH + labelH
		// and put the label in the empty bottom — this matches the ref
		// instead of centering the figure (which makes the label
		// overlap the legs when cell.h == iconH).
		var topY = y;
		var headCY = topY + headR;
		var torsoTop = headCY + headR;
		var torsoBot = torsoTop + torsoH;
		var armsY = torsoTop + torsoH / 2;
		var legsBot = torsoBot + legsH;

		c.ellipse(cx - headR, headCY - headR, headR * 2, headR * 2);
		c.fillAndStroke();

		c.begin();
		c.moveTo(cx, torsoTop);
		c.lineTo(cx, torsoBot);
		c.moveTo(cx - armsW / 2, armsY);
		c.lineTo(cx + armsW / 2, armsY);
		c.moveTo(cx, torsoBot);
		c.lineTo(cx - legsW / 2, legsBot);
		c.moveTo(cx, torsoBot);
		c.lineTo(cx + legsW / 2, legsBot);
		c.stroke();

	}
	}

	class UmlLifeline extends mxRectangleShape {
		constructor() {
			super();
		}
	size = 40;
	isHtmlAllowed() {
		return false;

	}
	// lifelineMirror=1 repeats the head (participant box or icon plus a
	// painted copy of the label) at the foot of the cell, so a single
	// lifeline cell renders both participant ends of a UML sequence
	// column. Off by default for backward compatibility.
	isMirrored() {
		return mxUtils.getValue(this.style, 'lifelineMirror', '0') == '1';

	}
	// Head (and mirrored foot) height. With lifelineMirror=1 the head is
	// clamped to half the cell height so head and foot never overlap.
	getHeadSize(h) {
		return Math.max(0, Math.min(this.isMirrored() ? h / 2 : h,
			parseFloat(mxUtils.getValue(this.style, 'size', this.size))));

	}
	getLabelBounds(rect) {
		var size = Math.max(0, Math.min(this.isMirrored() ? rect.height / 2 : rect.height,
			parseFloat(mxUtils.getValue(this.style, 'size', this.size)) * this.scale));

		return new mxRectangle(rect.x, rect.y, rect.width, size);

	}
	paintBackground(c, x, y, w, h) {
		var size = this.getHeadSize(h);
		var mirror = this.isMirrored();
		var participant = mxUtils.getValue(this.style, 'participant');

		if (participant == null || this.state == null)
		{
			mxRectangleShape.prototype.paintBackground.call(this, c, x, y, w, size);

			if (mirror)
			{
				mxRectangleShape.prototype.paintBackground.call(this, c, x, y + h - size, w, size);
			}
		}
		else
		{
			var ctor = this.state.view.graph.cellRenderer.getShape(participant);

			if (ctor != null && ctor != UmlLifeline)
			{
				var shape = new ctor();
				shape.apply(this.state);
				c.save();
				shape.paintVertexShape(c, x, y, w, size);
				c.restore();

				if (mirror)
				{
					c.save();
					shape.paintVertexShape(c, x, y + h - size, w, size);
					c.restore();
				}
			}
		}

		var lineEnd = mirror ? h - size : h;

		if (size < lineEnd)
		{
			c.setDashed(mxUtils.getValue(this.style, 'lifelineDashed', '1') == '1');

			// Optional color of the line, eg. Mermaid 12's redux themes draw a
			// palette-colored head over a line in the ink color
			var lifelineColor = mxUtils.getValue(this.style, 'lifelineColor', null);

			if (lifelineColor != null)
			{
				c.setStrokeColor(lifelineColor);
			}

			c.begin();
			c.moveTo(x + w / 2, y + size);
			c.lineTo(x + w / 2, y + lineEnd);
			c.end();
			c.stroke();
		}

	}
	paintForeground(c, x, y, w, h) {
		// When a custom participant shape (seqQueue, seqCollections,
		// seqDatabase, …) is rendering inside the head area, IT owns
		// the outline — overlaying the default rectangle stroke leaves
		// a stray rect around the icon (visible on docs-sequence-32's
		// queue-typed Alice top vs the matching bottom box).
		var participant = mxUtils.getValue(this.style, 'participant');
		var size = this.getHeadSize(h);
		var mirror = this.isMirrored();

		if (participant == null)
		{
			mxRectangleShape.prototype.paintForeground.call(this, c, x, y, w, Math.min(h, size));

			if (mirror)
			{
				mxRectangleShape.prototype.paintForeground.call(this, c, x, y + h - size, w, size);
			}
		}

		if (mirror)
		{
			this.paintMirrorLabel(c, x, y + h - size, w, size);
		}

	}
	// Paints a copy of the cell's label into the mirrored foot box. The
	// regular (editable) label stays in the head via getLabelBounds; the
	// copy follows the style's align/verticalAlign/spacing keys so the
	// foot text lands exactly like the head text (e.g. typed sequence
	// actors use verticalAlign=bottom;spacingBottom=4 to sit below the
	// icon, capsule types center it).
	paintMirrorLabel(c, x, y, w, h) {
		var label = (this.state != null) ?
			this.state.view.graph.getLabel(this.state.cell) : null;

		// Remember what was painted so the renderer invalidates the shape
		// when only the value changes (see isShapeInvalid override below).
		this.mirrorLabelValue = label;

		if (label == null || label == '')
		{
			return;
		}

		c.setFontColor(mxUtils.getValue(this.style, mxConstants.STYLE_FONTCOLOR, 'black'));
		c.setFontBackgroundColor(mxUtils.getValue(this.style, mxConstants.STYLE_LABEL_BACKGROUNDCOLOR, null));
		var borderWidth = parseFloat(mxUtils.getValue(this.style, mxConstants.STYLE_LABEL_BORDER_WIDTH, 1));
		c.setFontBorderColor((isNaN(borderWidth) || borderWidth > 0) ? mxUtils.getValue(this.style,
			mxConstants.STYLE_LABEL_BORDERCOLOR, null) : null);
		c.setFontBorderWidth(borderWidth);
		c.setFontFamily(mxUtils.getValue(this.style, mxConstants.STYLE_FONTFAMILY, mxConstants.DEFAULT_FONTFAMILY));
		c.setFontSize(parseFloat(mxUtils.getValue(this.style, mxConstants.STYLE_FONTSIZE, mxConstants.DEFAULT_FONTSIZE)));
		c.setFontStyle(parseInt(mxUtils.getValue(this.style, mxConstants.STYLE_FONTSTYLE, 0)));

		var align = mxUtils.getValue(this.style, mxConstants.STYLE_ALIGN, mxConstants.ALIGN_CENTER);
		var valign = mxUtils.getValue(this.style, mxConstants.STYLE_VERTICAL_ALIGN, mxConstants.ALIGN_MIDDLE);
		var spacing = parseInt(mxUtils.getValue(this.style, mxConstants.STYLE_SPACING, 2));
		var spacingTop = parseFloat(mxUtils.getValue(this.style, mxConstants.STYLE_SPACING_TOP, 0)) + spacing;
		var spacingBottom = parseFloat(mxUtils.getValue(this.style, mxConstants.STYLE_SPACING_BOTTOM, 0)) + spacing;
		var spacingLeft = parseFloat(mxUtils.getValue(this.style, mxConstants.STYLE_SPACING_LEFT, 0)) + spacing;
		var spacingRight = parseFloat(mxUtils.getValue(this.style, mxConstants.STYLE_SPACING_RIGHT, 0)) + spacing;

		// Top/bottom anchors carry the same 1 px inset mxText applies to
		// its label bounds, so the copy lines up with a real cell label.
		var tx = (align == mxConstants.ALIGN_LEFT) ? x + spacingLeft :
			((align == mxConstants.ALIGN_RIGHT) ? x + w - spacingRight : x + w / 2);
		var ty = (valign == mxConstants.ALIGN_TOP) ? y + spacingTop + 1 :
			((valign == mxConstants.ALIGN_BOTTOM) ? y + h - spacingBottom - 1 : y + h / 2);

		var wrap = mxUtils.getValue(this.style, mxConstants.STYLE_WHITE_SPACE, null) == 'wrap';
		var format = mxUtils.getValue(this.style, 'html', '0') == '1' ? 'html' : '';

		// Painting the raw label straight onto the canvas bypasses the HTML
		// sanitization the normal label path applies in getLabelValue, so a
		// crafted html=1 label would inject script into the foot copy (XSS).
		// Sanitize here to match the head label; plain text is escaped by
		// the canvas and needs no extra handling. Style elements are scoped
		// as in getLabelValue, as they would apply to the whole document.
		if (format == 'html')
		{
			label = Graph.scopeHtmlStyles(Graph.sanitizeHtml(label));
		}

		c.text(tx, ty, wrap ? w - spacingLeft - spacingRight : 0, 0, label,
			align, valign, wrap, format, null, false, 0, null);

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	UmlLifeline.prototype.size = 40;

	class UmlFrame extends mxShape {
		constructor() {
			super();
		}
	width = 60;
	height = 30;
	corner = 10;
	configurePointerEvents(c) {
		var bg = mxUtils.getValue(this.style, mxConstants.STYLE_SWIMLANE_FILLCOLOR, mxConstants.NONE);

		if (this.style != null && (bg == null ||
			bg == mxConstants.NONE || this.opacity == 0 ||
			this.fillOpacity == 0) && mxUtils.getValue(this.style,
			mxConstants.STYLE_POINTER_EVENTS, '1') == '0')
		{
			c.pointerEvents = false;
		}

	}
	getLabelMargins(rect) {
		return new mxRectangle(0, 0,
			rect.width - (parseFloat(mxUtils.getValue(this.style, 'width', this.width) * this.scale)),
			rect.height - (parseFloat(mxUtils.getValue(this.style, 'height', this.height) * this.scale)));

	}
	paintBackground(c, x, y, w, h) {
		var co = this.corner;
		var w0 = Math.min(w, Math.max(co, parseFloat(mxUtils.getValue(this.style, 'width', this.width))));
		var h0 = Math.min(h, Math.max(co * 1.5, parseFloat(mxUtils.getValue(this.style, 'height', this.height))));
		var bg = mxUtils.getValue(this.style, mxConstants.STYLE_SWIMLANE_FILLCOLOR, mxConstants.NONE);

		if (bg != mxConstants.NONE)
		{
			c.setFillColor(bg);
			c.rect(x, y, w, h);
			c.fill();
		}

		if (this.fill != null && this.fill != mxConstants.NONE && this.gradient && this.gradient != mxConstants.NONE)
		{
			var b = this.getGradientBounds(c, x, y, w, h);
			c.setGradient(this.fill, this.gradient, x, y, w, h, this.gradientDirection);
		}
		else
		{
			c.setFillColor(this.fill);
		}

		// Label part handles events
		c.pointerEvents = true;

		c.begin();
		c.moveTo(x, y);
		c.lineTo(x + w0, y);
		c.lineTo(x + w0, y + Math.max(0, h0 - co * 1.5));
		c.lineTo(x + Math.max(0, w0 - co), y + h0);
		c.lineTo(x, y + h0);
		c.close();
		c.fillAndStroke();

		this.configurePointerEvents(c);

		c.begin();
		c.moveTo(x + w0, y);
		c.lineTo(x + w, y);
		c.lineTo(x + w, y + h);
		c.lineTo(x, y + h);
		c.lineTo(x, y + h0);
		c.stroke();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	UmlFrame.prototype.width = 60;
	UmlFrame.prototype.height = 30;
	UmlFrame.prototype.corner = 10;

	class LollipopShape extends mxShape {
		constructor() {
			super();
		}
	size = 10;
	paintBackground(c, x, y, w, h) {
		var sz = parseFloat(mxUtils.getValue(this.style, 'size', this.size));
		c.translate(x, y);

		c.ellipse((w - sz) / 2, 0, sz, sz);
		c.fillAndStroke();

		c.begin();
		c.moveTo(w / 2, sz);
		c.lineTo(w / 2, h);
		c.end();
		c.stroke();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	LollipopShape.prototype.size = 10;

	class RequiresShape extends mxShape {
		constructor() {
			super();
		}
	size = 10;
	inset = 2;
	paintBackground(c, x, y, w, h) {
		var sz = parseFloat(mxUtils.getValue(this.style, 'size', this.size));
		var inset = parseFloat(mxUtils.getValue(this.style, 'inset', this.inset)) + this.strokewidth;
		c.translate(x, y);

		c.begin();
		c.moveTo(w / 2, sz + inset);
		c.lineTo(w / 2, h);
		c.end();
		c.stroke();

		c.begin();
		c.moveTo((w - sz) / 2 - inset, sz / 2);
		c.quadTo((w - sz) / 2 - inset, sz + inset, w / 2, sz + inset);
		c.quadTo((w + sz) / 2 + inset, sz + inset, (w + sz) / 2 + inset, sz / 2);
		c.end();
		c.stroke();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	RequiresShape.prototype.size = 10;
	RequiresShape.prototype.inset = 2;

	class RequiredInterfaceShape extends mxShape {
		constructor() {
			super();
		}
	paintBackground(c, x, y, w, h) {
		c.translate(x, y);

		c.begin();
		c.moveTo(0, 0);
		c.quadTo(w, 0, w, h / 2);
		c.quadTo(w, h, 0, h);
		c.end();
		c.stroke();

	}
	}

	class ProvidedRequiredInterfaceShape extends mxShape {
		constructor() {
			super();
		}
	inset = 2;
	paintBackground(c, x, y, w, h) {
		var inset = parseFloat(mxUtils.getValue(this.style, 'inset', this.inset)) + this.strokewidth;
		c.translate(x, y);

		c.ellipse(0, inset, w - 2 * inset, h - 2 * inset);
		c.fillAndStroke();

		c.begin();
		c.moveTo(w / 2, 0);
		c.quadTo(w, 0, w, h / 2);
		c.quadTo(w, h, w / 2, h);
		c.end();
		c.stroke();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	ProvidedRequiredInterfaceShape.prototype.inset = 2;

	class ModuleShape extends mxCylinder {
		constructor() {
			super();
		}
	jettyWidth = 20;
	jettyHeight = 10;
	redrawPath(path, x, y, w, h, isForeground) {
		var dx = parseFloat(mxUtils.getValue(this.style, 'jettyWidth', this.jettyWidth));
		var dy = parseFloat(mxUtils.getValue(this.style, 'jettyHeight', this.jettyHeight));
		var x0 = dx / 2;
		var x1 = x0 + dx / 2;
		var y0 = Math.min(dy, h - dy);
		var y1 = Math.min(y0 + 2 * dy, h - dy);

		if (isForeground)
		{
			path.moveTo(x0, y0);
			path.lineTo(x1, y0);
			path.lineTo(x1, y0 + dy);
			path.lineTo(x0, y0 + dy);
			path.moveTo(x0, y1);
			path.lineTo(x1, y1);
			path.lineTo(x1, y1 + dy);
			path.lineTo(x0, y1 + dy);
			path.end();
		}
		else
		{
			path.moveTo(x0, 0);
			path.lineTo(w, 0);
			path.lineTo(w, h);
			path.lineTo(x0, h);
			path.lineTo(x0, y1 + dy);
			path.lineTo(0, y1 + dy);
			path.lineTo(0, y1);
			path.lineTo(x0, y1);
			path.lineTo(x0, y0 + dy);
			path.lineTo(0, y0 + dy);
			path.lineTo(0, y0);
			path.lineTo(x0, y0);
			path.close();
			path.end();
		}

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	ModuleShape.prototype.jettyWidth = 20;
	ModuleShape.prototype.jettyHeight = 10;

	class ComponentShape extends mxCylinder {
		constructor() {
			super();
		}
	jettyWidth = 32;
	jettyHeight = 12;
	redrawPath(path, x, y, w, h, isForeground) {
		var dx = parseFloat(mxUtils.getValue(this.style, 'jettyWidth', this.jettyWidth));
		var dy = parseFloat(mxUtils.getValue(this.style, 'jettyHeight', this.jettyHeight));
		var x0 = dx / 2;
		var x1 = x0 + dx / 2;
		var y0 = 0.3 * h - dy / 2;
		var y1 = 0.7 * h - dy / 2;

		if (isForeground)
		{
			path.moveTo(x0, y0);
			path.lineTo(x1, y0);
			path.lineTo(x1, y0 + dy);
			path.lineTo(x0, y0 + dy);
			path.moveTo(x0, y1);
			path.lineTo(x1, y1);
			path.lineTo(x1, y1 + dy);
			path.lineTo(x0, y1 + dy);
			path.end();
		}
		else
		{
			path.moveTo(x0, 0);
			path.lineTo(w, 0);
			path.lineTo(w, h);
			path.lineTo(x0, h);
			path.lineTo(x0, y1 + dy);
			path.lineTo(0, y1 + dy);
			path.lineTo(0, y1);
			path.lineTo(x0, y1);
			path.lineTo(x0, y0 + dy);
			path.lineTo(0, y0 + dy);
			path.lineTo(0, y0);
			path.lineTo(x0, y0);
			path.close();
			path.end();
		}

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	ComponentShape.prototype.jettyWidth = 32;
	ComponentShape.prototype.jettyHeight = 12;

	class AssociativeEntity extends mxRectangleShape {
		constructor() {
			super();
		}
	paintForeground(c, x, y, w, h) {
		var hw = w / 2;
		var hh = h / 2;

		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		c.begin();
		this.addPoints(c, [new mxPoint(x + hw, y), new mxPoint(x + w, y + hh), new mxPoint(x + hw, y + h),
		     new mxPoint(x, y + hh)], this.isRounded, arcSize, true);
		c.stroke();

		mxRectangleShape.prototype.paintForeground.apply(this, arguments);

	}
	}

	class StateShape extends mxDoubleEllipse {
		constructor() {
			super();
		}
	outerStroke = true;
	paintVertexShape(c, x, y, w, h) {
		var inset = Math.min(4, Math.min(w / 5, h / 5));

		if (w > 0 && h > 0)
		{
			c.ellipse(x + inset, y + inset, w - 2 * inset, h - 2 * inset);
			c.fillAndStroke();
		}

		c.setShadow(false);

		if (this.outerStroke)
		{
			c.ellipse(x, y, w, h);
			c.stroke();			
		}

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	StateShape.prototype.outerStroke = true;

	class StartStateShape extends StateShape {
		constructor() {
			super();
		}
	outerStroke = false;
	}

	// Prototype defaults: the values mxGraph shared across classes.
	StartStateShape.prototype.outerStroke = false;

	class LinkShape extends mxArrowConnector {
		constructor() {
			super();
			this.spacing = 0;

		}
	defaultWidth = 4;
	isOpenEnded() {
		return true;

	}
	getEdgeWidth() {
		return mxUtils.getNumber(this.style, 'width', this.defaultWidth) + Math.max(0, this.strokewidth - 1);

	}
	isArrowRounded() {
		return this.isRounded;

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	LinkShape.prototype.defaultWidth = 4;

	class FlexArrowShape extends mxArrowConnector {
		constructor() {
			super();
			this.spacing = 0;

		}
	defaultWidth = 10;
	defaultArrowWidth = 20;
	getStartArrowWidth() {
		return this.getEdgeWidth() + mxUtils.getNumber(this.style, 'startWidth', this.defaultArrowWidth);

	}
	getEndArrowWidth() {
		return this.getEdgeWidth() + mxUtils.getNumber(this.style, 'endWidth', this.defaultArrowWidth);;

	}
	getEdgeWidth() {
		return mxUtils.getNumber(this.style, 'width', this.defaultWidth) + Math.max(0, this.strokewidth - 1);

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	FlexArrowShape.prototype.defaultWidth = 10;
	FlexArrowShape.prototype.defaultArrowWidth = 20;

	class ManualInputShape extends mxActor {
		constructor() {
			super();
		}
	size = 30;
	isRoundable() {
		return true;

	}
	getLabelMargins(rect) {
		if (mxUtils.getValue(this.style, 'boundedLbl', false))
		{
			var s = parseFloat(mxUtils.getValue(this.style, 'size', this.size)) * this.scale;

			return new mxRectangle(0, s, 0, 0);
		}

		return null;

	}
	redrawPath(c, x, y, w, h) {
		var s = Math.min(h, parseFloat(mxUtils.getValue(this.style, 'size', this.size)));
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		this.addPoints(c, [new mxPoint(0, h), new mxPoint(0, s), new mxPoint(w, 0), new mxPoint(w, h)],
				this.isRounded, arcSize, true);
		c.end();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	ManualInputShape.prototype.size = 30;

	class InternalStorageShape extends mxRectangleShape {
		constructor() {
			super();
		}
	dx = 20;
	dy = 20;
	isHtmlAllowed() {
		return false;

	}
	paintForeground(c, x, y, w, h) {
		mxRectangleShape.prototype.paintForeground.apply(this, arguments);
		var inset = 0;

		if (this.isRounded)
		{
			var f = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE,
				mxConstants.RECTANGLE_ROUNDING_FACTOR * 100) / 100;
			inset = Math.max(inset, Math.min(w * f, h * f));
		}

		var dx = Math.max(inset, Math.min(w, parseFloat(mxUtils.getValue(this.style, 'dx', this.dx))));
		var dy = Math.max(inset, Math.min(h, parseFloat(mxUtils.getValue(this.style, 'dy', this.dy))));

		c.begin();
		c.moveTo(x, y + dy);
		c.lineTo(x + w, y + dy);
		c.end();
		c.stroke();

		c.begin();
		c.moveTo(x + dx, y);
		c.lineTo(x + dx, y + h);
		c.end();
		c.stroke();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	InternalStorageShape.prototype.dx = 20;
	InternalStorageShape.prototype.dy = 20;

	class CornerShape extends mxActor {
		constructor() {
			super();
		}
	dx = 20;
	dy = 20;
	isRoundable() {
		return true;

	}
	// Corner
	redrawPath(c, x, y, w, h) {
		var dx = Math.max(0, Math.min(w, parseFloat(mxUtils.getValue(this.style, 'dx', this.dx))));
		var dy = Math.max(0, Math.min(h, parseFloat(mxUtils.getValue(this.style, 'dy', this.dy))));

		var s = Math.min(w / 2, Math.min(h, parseFloat(mxUtils.getValue(this.style, 'size', this.size))));
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		this.addPoints(c, [new mxPoint(0, 0), new mxPoint(w, 0), new mxPoint(w, dy), new mxPoint(dx, dy),
		                   new mxPoint(dx, h), new mxPoint(0, h)], this.isRounded, arcSize, true);
		c.end();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	CornerShape.prototype.dx = 20;
	CornerShape.prototype.dy = 20;

	class CrossbarShape extends mxActor {
		constructor() {
			super();
		}
	redrawPath(c, x, y, w, h) {
		c.moveTo(0, 0);
		c.lineTo(0, h);
		c.end();

		c.moveTo(w, 0);
		c.lineTo(w, h);
		c.end();

		c.moveTo(0, h / 2);
		c.lineTo(w, h / 2);
		c.end();

	}
	}

	class TeeShape extends mxActor {
		constructor() {
			super();
		}
	dx = 20;
	dy = 20;
	isRoundable() {
		return true;

	}
	// Corner
	redrawPath(c, x, y, w, h) {
		var dx = Math.max(0, Math.min(w, parseFloat(mxUtils.getValue(this.style, 'dx', this.dx))));
		var dy = Math.max(0, Math.min(h, parseFloat(mxUtils.getValue(this.style, 'dy', this.dy))));
		var w2 = Math.abs(w - dx) / 2;

		var s = Math.min(w / 2, Math.min(h, parseFloat(mxUtils.getValue(this.style, 'size', this.size))));
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		this.addPoints(c, [new mxPoint(0, 0), new mxPoint(w, 0), new mxPoint(w, dy), new mxPoint((w + dx) / 2, dy),
		                   new mxPoint((w + dx) / 2, h), new mxPoint((w - dx) / 2, h), new mxPoint((w - dx) / 2, dy),
		                   new mxPoint(0, dy)], this.isRounded, arcSize, true);
		c.end();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	TeeShape.prototype.dx = 20;
	TeeShape.prototype.dy = 20;

	class SingleArrowShape extends mxActor {
		constructor() {
			super();
		}
	arrowWidth = 0.3;
	arrowSize = 0.2;
	isRoundable() {
		return true;

	}
	redrawPath(c, x, y, w, h) {
		var aw = h * Math.max(0, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'arrowWidth', this.arrowWidth))));
		var as = w * Math.max(0, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'arrowSize', this.arrowSize))));
		var at = (h - aw) / 2;
		var ab = at + aw;

		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		this.addPoints(c, [new mxPoint(0, at), new mxPoint(w - as, at), new mxPoint(w - as, 0), new mxPoint(w, h / 2),
		                   new mxPoint(w - as, h), new mxPoint(w - as, ab), new mxPoint(0, ab)],
		                   this.isRounded, arcSize, true);
		c.end();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	SingleArrowShape.prototype.arrowWidth = 0.3;
	SingleArrowShape.prototype.arrowSize = 0.2;

	class DoubleArrowShape extends mxActor {
		constructor() {
			super();
		}
	isRoundable() {
		return true;

	}
	redrawPath(c, x, y, w, h) {
		var aw = h * Math.max(0, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'arrowWidth', SingleArrowShape.prototype.arrowWidth))));
		var as = w * Math.max(0, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'arrowSize', SingleArrowShape.prototype.arrowSize))));
		var at = (h - aw) / 2;
		var ab = at + aw;

		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		this.addPoints(c, [new mxPoint(0, h / 2), new mxPoint(as, 0), new mxPoint(as, at), new mxPoint(w - as, at),
		                   new mxPoint(w - as, 0), new mxPoint(w, h / 2), new mxPoint(w - as, h),
		                   new mxPoint(w - as, ab), new mxPoint(as, ab), new mxPoint(as, h)],
		                   this.isRounded, arcSize, true);
		c.end();

	}
	}

	class DataStorageShape extends mxActor {
		constructor() {
			super();
		}
	size = 0.1;
	fixedSize = 20;
	isRoundable() {
		return true;

	}
	redrawPath(c, x, y, w, h) {
		var fixed = mxUtils.getValue(this.style, 'fixedSize', '0') != '0';
		var s = (fixed) ? Math.max(0, Math.min(w, parseFloat(mxUtils.getValue(this.style, 'size', this.fixedSize)))) :
			w * Math.max(0, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'size', this.size))));
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;

		addCurvedPath(c, s, 0, [[w, 0], [w - s * 2, h / 2, w, h], [s, h],
			[s - s * 2, h / 2, s, 0]], this.isRounded, arcSize);
		c.end();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	DataStorageShape.prototype.size = 0.1;
	DataStorageShape.prototype.fixedSize = 20;

	class OrShape extends mxActor {
		constructor() {
			super();
		}
	isRoundable() {
		return true;

	}
	redrawPath(c, x, y, w, h) {
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;

		addCurvedPath(c, 0, 0, [[w, 0, w, h / 2], [w, h, 0, h]],
			this.isRounded, arcSize);
		c.end();

	}
	}

	class XorShape extends mxActor {
		constructor() {
			super();
		}
	isRoundable() {
		return true;

	}
	redrawPath(c, x, y, w, h) {
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;

		addCurvedPath(c, 0, 0, [[w, 0, w, h / 2], [w, h, 0, h],
			[w / 2, h / 2, 0, 0]], this.isRounded, arcSize);
		c.end();

	}
	}

	class LoopLimitShape extends mxActor {
		constructor() {
			super();
		}
	size = 20;
	isRoundable() {
		return true;

	}
	redrawPath(c, x, y, w, h) {
		var s = Math.min(w / 2, Math.min(h, parseFloat(mxUtils.getValue(this.style, 'size', this.size))));
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		this.addPoints(c, [new mxPoint(s, 0), new mxPoint(w - s, 0), new mxPoint(w, s * 0.8), new mxPoint(w, h),
		                   new mxPoint(0, h), new mxPoint(0, s * 0.8)], this.isRounded, arcSize, true);
		c.end();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	LoopLimitShape.prototype.size = 20;

	class OffPageConnectorShape extends mxActor {
		constructor() {
			super();
		}
	size = 3 / 8;
	isRoundable() {
		return true;

	}
	redrawPath(c, x, y, w, h) {
		var s = h * Math.max(0, Math.min(1, parseFloat(mxUtils.getValue(this.style, 'size', this.size))));
		var arcSize = mxUtils.getValue(this.style, mxConstants.STYLE_ARCSIZE, mxConstants.LINE_ARCSIZE) / 2;
		this.addPoints(c, [new mxPoint(0, 0), new mxPoint(w, 0), new mxPoint(w, h - s), new mxPoint(w / 2, h),
		                   new mxPoint(0, h - s)], this.isRounded, arcSize, true);
		c.end();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	OffPageConnectorShape.prototype.size = 3 / 8;

	class TapeDataShape extends mxEllipse {
		constructor() {
			super();
		}
	paintVertexShape(c, x, y, w, h) {
		mxEllipse.prototype.paintVertexShape.apply(this, arguments);

		c.begin();
		c.moveTo(x + w / 2, y + h);
		c.lineTo(x + w, y + h);
		c.end();
		c.stroke();

	}
	}

	class OrEllipseShape extends mxEllipse {
		constructor() {
			super();
		}
	paintVertexShape(c, x, y, w, h) {
		mxEllipse.prototype.paintVertexShape.apply(this, arguments);

		c.setShadow(false);
		c.begin();
		c.moveTo(x, y + h / 2);
		c.lineTo(x + w, y + h / 2);
		c.end();
		c.stroke();

		c.begin();
		c.moveTo(x + w / 2, y);
		c.lineTo(x + w / 2, y + h);
		c.end();
		c.stroke();

	}
	}

	class SumEllipseShape extends mxEllipse {
		constructor() {
			super();
		}
	paintVertexShape(c, x, y, w, h) {
		mxEllipse.prototype.paintVertexShape.apply(this, arguments);
		var s2 = 0.145;

		c.setShadow(false);
		c.begin();
		c.moveTo(x + w * s2, y + h * s2);
		c.lineTo(x + w * (1 - s2), y + h * (1 - s2));
		c.end();
		c.stroke();

		c.begin();
		c.moveTo(x + w * (1 - s2), y + h * s2);
		c.lineTo(x + w * s2, y + h * (1 - s2));
		c.end();
		c.stroke();

	}
	}

	class SortShape extends mxRhombus {
		constructor() {
			super();
		}
	paintVertexShape(c, x, y, w, h) {
		mxRhombus.prototype.paintVertexShape.apply(this, arguments);

		c.setShadow(false);
		c.begin();
		c.moveTo(x, y + h / 2);
		c.lineTo(x + w, y + h / 2);
		c.end();
		c.stroke();

	}
	}

	class CollateShape extends mxEllipse {
		constructor() {
			super();
		}
	paintVertexShape(c, x, y, w, h) {
		c.begin();
		c.moveTo(x, y);
		c.lineTo(x + w, y);
		c.lineTo(x + w / 2, y + h / 2);
		c.close();
		c.fillAndStroke();

		c.begin();
		c.moveTo(x, y + h);
		c.lineTo(x + w, y + h);
		c.lineTo(x + w / 2, y + h / 2);
		c.close();
		c.fillAndStroke();

	}
	isGlassable() {
		return false;

	}
	}

	class DimensionShape extends mxEllipse {
		constructor() {
			super();
		}
	paintVertexShape(c, x, y, w, h) {
		var sw = c.state.strokeWidth / 2;
		// Arrow size
		var al = 10 + 2 * sw;
		var cy = y + h - al / 2;

		c.begin();
		c.moveTo(x, y);
		c.lineTo(x, y + h);
		c.moveTo(x + sw, cy);
		c.lineTo(x + sw + al, cy - al / 2);
		c.moveTo(x + sw, cy);
		c.lineTo(x + sw + al, cy + al / 2);
		c.moveTo(x + sw, cy);
		c.lineTo(x + w - sw, cy);

		// Opposite side
		c.moveTo(x + w, y);
		c.lineTo(x + w, y + h);
		c.moveTo(x + w - sw, cy);
		c.lineTo(x + w - al - sw, cy - al / 2);
		c.moveTo(x + w - sw, cy);
		c.lineTo(x + w - al - sw, cy + al / 2);
		c.end();
		c.stroke();

	}
	isGlassable() {
		return false;

	}
	}

	class PartialRectangleShape extends mxEllipse {
		constructor() {
			super();
		}
	drawHidden = true;
	isGlassable() {
		return false;

	}
	paintVertexShape(c, x, y, w, h) {
		if (!this.outline)
		{
			c.setStrokeColor(null);
		}

		if (this.style != null)
		{
			var pointerEvents = c.pointerEvents;
			var filled = this.fill != null && this.fill != mxConstants.NONE;
			var events = mxUtils.getValue(this.style, mxConstants.STYLE_POINTER_EVENTS, '1') == '1';

			if (!events && !filled)
			{
				c.pointerEvents = false;
			}

			var top = mxUtils.getValue(this.style, 'top', '1') == '1';
			var left = mxUtils.getValue(this.style, 'left', '1') == '1';
			var right = mxUtils.getValue(this.style, 'right', '1') == '1';
			var bottom = mxUtils.getValue(this.style, 'bottom', '1') == '1';

			if (this.drawHidden || filled || this.outline || top || right || bottom || left)
			{
				c.rect(x, y, w, h);
				c.fill();

				c.pointerEvents = pointerEvents;
				c.setStrokeColor(this.stroke);
				c.setLineCap('square');
				c.begin();
				c.moveTo(x, y);

				if (this.outline || top)
				{
					c.lineTo(x + w, y);
				}
				else
				{
					c.moveTo(x + w, y);
				}

				if (this.outline || right)
				{
					c.lineTo(x + w, y + h);
				}
				else
				{
					c.moveTo(x + w, y + h);
				}

				if (this.outline || bottom)
				{
					c.lineTo(x, y + h);
				}
				else
				{
					c.moveTo(x, y + h);
				}

				if (this.outline || left)
				{
					c.lineTo(x, y);
				}

				c.end();
				c.stroke();
				c.setLineCap('flat');
			}
			else
			{
				c.setStrokeColor(this.stroke);
			}
		}

		// Repaints the table grid lines hidden by the cell fill (see
		// Graph.paintTableCellLines). No-op unless this is a filled table cell.
		if (this.state != null && !this.outline &&
			this.fill != null && this.fill != mxConstants.NONE)
		{
			var graph = this.state.view.graph;

			if (graph.paintTableCellLines != null)
			{
				graph.paintTableCellLines(c, this.state.cell, x, y, w, h,
					this.stroke, this.strokewidth);
			}
		}

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	PartialRectangleShape.prototype.drawHidden = true;

	class LineEllipseShape extends mxEllipse {
		constructor() {
			super();
		}
	paintVertexShape(c, x, y, w, h) {
		mxEllipse.prototype.paintVertexShape.apply(this, arguments);

		c.setShadow(false);
		c.begin();

		if (mxUtils.getValue(this.style, 'line') == 'vertical')
		{
			c.moveTo(x + w / 2, y);
			c.lineTo(x + w / 2, y + h);
		}
		else
		{
			c.moveTo(x, y + h / 2);
			c.lineTo(x + w, y + h / 2);
		}

		c.end();			
		c.stroke();

	}
	}

	class DelayShape extends mxActor {
		constructor() {
			super();
		}
	redrawPath(c, x, y, w, h) {
		var dx = Math.min(w, h / 2);
		c.moveTo(0, 0);
		c.lineTo(w - dx, 0);
		c.quadTo(w, 0, w, h / 2);
		c.quadTo(w, h, w - dx, h);
		c.lineTo(0, h);
		c.close();
		c.end();

	}
	}

	class CrossShape extends mxActor {
		constructor() {
			super();
		}
	size = 0.2;
	redrawPath(c, x, y, w, h) {
		var m = Math.min(h, w);
		var size = Math.max(0, Math.min(m, m * parseFloat(mxUtils.getValue(this.style, 'size', this.size))));
		var t = (h - size) / 2;
		var b = t + size;
		var l = (w - size) / 2;
		var r = l + size;

		c.moveTo(0, t);
		c.lineTo(l, t);
		c.lineTo(l, 0);
		c.lineTo(r, 0);
		c.lineTo(r, t);
		c.lineTo(w, t);
		c.lineTo(w, b);
		c.lineTo(r, b);
		c.lineTo(r, h);
		c.lineTo(l, h);
		c.lineTo(l, b);
		c.lineTo(0, b);
		c.close();
		c.end();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	CrossShape.prototype.size = 0.2;

	class DisplayShape extends mxActor {
		constructor() {
			super();
		}
	size = 0.25;
	redrawPath(c, x, y, w, h) {
		var dx = Math.min(w, h / 2);
		var s = Math.min(w - dx, Math.max(0, parseFloat(mxUtils.getValue(this.style, 'size', this.size))) * w);

		c.moveTo(0, h / 2);
		c.lineTo(s, 0);
		c.lineTo(w - dx, 0);
		c.quadTo(w, 0, w, h / 2);
		c.quadTo(w, h, w - dx, h);
		c.lineTo(s, h);
		c.close();
		c.end();

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	DisplayShape.prototype.size = 0.25;

	class FilledEdge extends mxConnector {
		constructor() {
			super();
		}
	/**
	* The filled edge draws a line along its path, as wide as its stroke, so
	* the rubberband of Fusion selects it where it crosses that line
	* (Graph.getRegionIntersectionPath).
	*/
	pathIsLine = true;
	origPaintEdgeShape = FilledEdge.prototype.paintEdgeShape;
	paintEdgeShape(c, pts) {
		// Markers modify incoming points array
		var temp = [];

		for (var i = 0; i < pts.length; i++)
		{
			temp.push(mxUtils.clone(pts[i]));
		}

		// paintEdgeShape resets dashed to false
		var dashed = c.state.dashed;
		var fixDash = c.state.fixDash;
		FilledEdge.prototype.origPaintEdgeShape.apply(this, [c, temp]);

		if (c.state.strokeWidth >= 3)
		{
			var fillClr = mxUtils.getValue(this.style, 'fillColor', null);

			if (fillClr != null)
			{
				c.setStrokeColor(fillClr);
				c.setStrokeWidth(c.state.strokeWidth - 2);
				c.setDashed(dashed, fixDash);

				FilledEdge.prototype.origPaintEdgeShape.apply(this, [c, pts]);
			}
		}

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	FilledEdge.prototype.pathIsLine = true;
	FilledEdge.prototype.origPaintEdgeShape = FilledEdge.prototype.paintEdgeShape;

	class PipeShape extends mxConnector {
		constructor() {
			super();
		}
	defaultWidth = 4;
	getEdgeWidth() {
		return  Math.max(0, mxUtils.getNumber(this.style, 'width', this.defaultWidth));

	}
	getFlowAnimationPath() {
		// The second line stroke (inner pipe) only exists when a fillColor
		// is set - fall back to the casing stroke for hollow pipes.
		return mxShape.prototype.getFlowAnimationPath.call(this, 2) ||
			mxShape.prototype.getFlowAnimationPath.call(this);

	}
	origPaintEdgeShape = PipeShape.prototype.paintEdgeShape;
	paintEdgeShape(c, pts) {
		// Markers modify incoming points array
		var temp = [];

		for (var i = 0; i < pts.length; i++)
		{
			temp.push(mxUtils.clone(pts[i]));
		}

		// paintEdgeShape resets dashed to false
		var dashed = c.state.dashed;
		var fixDash = c.state.fixDash;
		var width = this.getEdgeWidth();
		c.setStrokeWidth(width + 2 * this.strokewidth);
		c.setDashed(false);

		PipeShape.prototype.origPaintEdgeShape.apply(this, [c, temp]);

		var fillClr = mxUtils.getValue(this.style, 'fillColor', null);

		if (fillClr != null)
		{
			c.setStrokeWidth(width);
			c.setStrokeColor(fillClr);
			c.setDashed(dashed, fixDash);

			PipeShape.prototype.origPaintEdgeShape.apply(this, [c, pts]);
		}

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	PipeShape.prototype.defaultWidth = 4;
	PipeShape.prototype.origPaintEdgeShape = PipeShape.prototype.paintEdgeShape;

	class ZigzagShape extends mxRectangleShape {
		constructor() {
			super();
		}
	size = 10;
	// Maximum number of full segments
	maxSegments = 10000;
	isRoundable() {
		return true;

	}
	paintVertexShape(c, x, y, w, h) {
		c.translate(x, y);

		// Background fill
		var fillClr = mxUtils.getValue(this.style, mxConstants.STYLE_FILLCOLOR, null);

		if (fillClr != null && fillClr != mxConstants.NONE)
		{
			c.setStrokeColor('none');
			c.begin();
			c.rect(0, 0, w, h);
			c.fillAndStroke();
			c.setStrokeColor(this.stroke);
		}

		var size = Math.max(5, parseFloat(
			mxUtils.getValue(this.style, 'size', this.size)));
		var centerY = h / 2;

		// Inset peaks so stroke stays within bounds
		// Zigzag needs more margin due to miter joins at sharp peaks
		var sw = this.strokewidth;
		var inset = this.isRounded ? sw / 2 : sw;
		var topY = inset;
		var bottomY = h - inset;

		// Number of full peak-to-peak segments, adjusted to fit width and limited for huge widths
		var numFull = Math.min(Math.max(1, Math.round(w / size) - 1), this.maxSegments);
		var halfWave = w / (numFull + 1);
		// End segments are half-width so angle matches middle segments
		var halfEnd = halfWave / 2;

		c.begin();
		c.moveTo(0, centerY);

		if (this.isRounded)
		{
			var k = 0.4;

			// Start half-segment: (0, centerY) to (halfEnd, topY)
			c.curveTo(
				k * halfEnd, centerY - (centerY - topY) * k,
				(1 - k) * halfEnd, topY,
				halfEnd, topY);

			// Full peak-to-peak segments
			for (var j = 0; j < numFull; j++)
			{
				var sx = halfEnd + j * halfWave;
				var ex = sx + halfWave;
				var sy = (j % 2 == 0) ? topY : bottomY;
				var ey = (j % 2 == 0) ? bottomY : topY;

				c.curveTo(
					sx + k * halfWave, sy,
					ex - k * halfWave, ey,
					ex, ey);
			}

			// End half-segment: last peak to (w, centerY)
			var lastX = halfEnd + numFull * halfWave;
			var lastY = (numFull % 2 == 0) ? topY : bottomY;
			var dirSign = (lastY == topY) ? 1 : -1;

			c.curveTo(
				lastX + k * halfEnd, lastY,
				w - k * halfEnd, centerY - dirSign * (centerY - topY) * k,
				w, centerY);
		}
		else
		{
			// Start half-segment
			c.lineTo(halfEnd, topY);

			// Full peak-to-peak segments
			for (var j = 0; j < numFull; j++)
			{
				var ex = halfEnd + (j + 1) * halfWave;
				var ey = (j % 2 == 0) ? bottomY : topY;
				c.lineTo(ex, ey);
			}

			// End half-segment
			c.lineTo(w, centerY);
		}

		c.stroke();

		if (this.glass && !this.outline && this.fill != null && this.fill != mxConstants.NONE)
		{
			c.setShadow(false);
			this.paintGlassEffect(c, 0, 0, w, h, 0);
		}

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	ZigzagShape.prototype.size = 10;
	ZigzagShape.prototype.maxSegments = 10000;

	class CurvedTextShape extends mxRectangleShape {
		constructor() {
			super();
		}
	arcStartY = 25;
	arcMidY = -25;
	arcEndY = 25;
	paintForeground(c, x, y, w, h) {
		mxRectangleShape.prototype.paintForeground.apply(this, arguments);

		if (this.state == null)
		{
			return;
		}

		var graph = this.state.view.graph;

		// Hide curved text while editing
		if (graph.cellEditor != null &&
			graph.cellEditor.editingCell == this.state.cell)
		{
			return;
		}

		var label = graph.convertValueToString(this.state.cell);

		if (label == null || label.length == 0)
		{
			return;
		}

		var startY = parseFloat(mxUtils.getValue(this.style,
			'arcStartY', this.arcStartY));
		var midYOffset = parseFloat(mxUtils.getValue(this.style,
			'arcMidY', this.arcMidY));
		var endY = parseFloat(mxUtils.getValue(this.style,
			'arcEndY', this.arcEndY));
		var curveType = mxUtils.getValue(this.style, 'curveType', 'round');

		// SVG textPath rendering (requires mxSvgCanvas2D)
		if (c.root != null && typeof c.getBaseUrl === 'function')
		{
			// Remove previous custom group from prior repaint
			if (this._curvedTextGroup != null && this._curvedTextGroup.parentNode != null)
			{
				this._curvedTextGroup.parentNode.removeChild(this._curvedTextGroup);
			}

			this._curvedTextGroup = null;

			c.translate(x, y);
			var s = c.state;

			var fontSize = parseFloat(mxUtils.getValue(this.style,
				mxConstants.STYLE_FONTSIZE, mxConstants.DEFAULT_FONTSIZE));

			// Inset path by half font size to keep text inside bounds
			var inset = fontSize / 2;

			// Natural curve geometry (independent of cell height)
			var chordMidY = (startY + endY) / 2;

			// Clamp mid symmetrically: at least the default range,
			// minor increase when height allows in both directions
			var defaultMid = Math.abs(CurvedTextShape.prototype.arcMidY);
			var maxMid = Math.max(defaultMid,
				Math.min(chordMidY, h - chordMidY));
			midYOffset = Math.max(-maxMid, Math.min(maxMid, midYOffset));

			var naturalMidY = chordMidY + midYOffset;

			// Curve's natural bounding box
			var curveTopY = Math.min(startY, endY, naturalMidY);
			var curveBottomY = Math.max(startY, endY, naturalMidY);
			var curveNaturalHeight = curveBottomY - curveTopY;

			// Vertical alignment positions curve within cell
			var verticalAlign = mxUtils.getValue(this.style,
				mxConstants.STYLE_VERTICAL_ALIGN, mxConstants.ALIGN_MIDDLE);
			var padding = inset;
			var yOffset;

			if (verticalAlign == mxConstants.ALIGN_TOP)
			{
				yOffset = padding - curveTopY;
			}
			else if (verticalAlign == mxConstants.ALIGN_BOTTOM)
			{
				yOffset = (h - padding) - curveBottomY;
			}
			else // middle
			{
				yOffset = (h - curveNaturalHeight) / 2 - curveTopY;
			}

			// Store for handle synchronization
			this._curveYOffset = yOffset;

			// Control points with vertical offset (NOT clamped - curve
			// shape is independent of cell height)
			var lx0 = inset;
			var ly0 = startY + yOffset;
			var lx2 = w - inset;
			var ly2 = endY + yOffset;
			var lx1 = (lx0 + lx2) / 2;
			var ly1 = naturalMidY + yOffset;



			// Convert to screen coordinates
			var sx0 = (lx0 + s.dx) * s.scale;
			var sy0 = (ly0 + s.dy) * s.scale;
			var sx1 = (lx1 + s.dx) * s.scale;
			var sy1 = (ly1 + s.dy) * s.scale;
			var sx2 = (lx2 + s.dx) * s.scale;
			var sy2 = (ly2 + s.dy) * s.scale;

			var pathD;
			var pathLen;

			if (curveType == 'round')
			{
				// Circular arc mode
				var chord = Math.sqrt((sx2 - sx0) * (sx2 - sx0) + (sy2 - sy0) * (sy2 - sy0));
				// Sagitta: perpendicular distance from chord midpoint to arc
				var chordMidX = (sx0 + sx2) / 2;
				var chordMidY = (sy0 + sy2) / 2;
				var sag = Math.sqrt((sx1 - chordMidX) * (sx1 - chordMidX) +
					(sy1 - chordMidY) * (sy1 - chordMidY));

				if (sag < 0.5)
				{
					// Nearly straight - use a line
					pathD = 'M ' + c.format(sx0) + ' ' + c.format(sy0) +
						' L ' + c.format(sx2) + ' ' + c.format(sy2);
					pathLen = chord;
				}
				else
				{
					var halfChord = chord / 2;
					var radius = (halfChord * halfChord) / (2 * sag) + sag / 2;

					// Sweep direction: arc must curve toward the control point
					// Use cross product of chord vector and control offset to determine side
					var cdx = sx2 - sx0, cdy = sy2 - sy0;
					var pdx = sx1 - sx0, pdy = sy1 - sy0;
					var cross = cdx * pdy - cdy * pdx;
					var sweep = (cross > 0) ? 0 : 1;

					// When sagitta exceeds half-chord, the arc spans > 180°
					// and we need the major arc (large-arc-flag=1)
					var largeArc = (sag > halfChord) ? 1 : 0;

					pathD = 'M ' + c.format(sx0) + ' ' + c.format(sy0) +
						' A ' + c.format(radius) + ' ' + c.format(radius) +
						' 0 ' + largeArc + ' ' + sweep +
						' ' + c.format(sx2) + ' ' + c.format(sy2);

					// Arc length: R * theta
					var sinVal = Math.min(1, halfChord / radius);
					var theta = 2 * Math.asin(sinVal);

					if (largeArc)
					{
						theta = 2 * Math.PI - theta;
					}

					pathLen = radius * theta;
				}
			}
			else
			{
				// Quadratic Bezier mode
				pathD = 'M ' + c.format(sx0) + ' ' + c.format(sy0) +
					' Q ' + c.format(sx1) + ' ' + c.format(sy1) +
					' ' + c.format(sx2) + ' ' + c.format(sy2);

				var dx01 = sx1 - sx0, dy01 = sy1 - sy0;
				var dx12 = sx2 - sx1, dy12 = sy2 - sy1;
				var dx02 = sx2 - sx0, dy02 = sy2 - sy0;
				pathLen = (Math.sqrt(dx01 * dx01 + dy01 * dy01) +
					Math.sqrt(dx12 * dx12 + dy12 * dy12) +
					Math.sqrt(dx02 * dx02 + dy02 * dy02)) / 2;
			}

			// Unique path ID (use object identity to avoid collisions across graphs)
			var pathId = (c.idPrefix || '') + 'ctp-' + mxObjectIdentity.get(this);
			var useBaseUrl = !mxClient.IS_CHROMEAPP && c.root.ownerDocument == document;
			var base = useBaseUrl ? c.getBaseUrl().replace(/([\(\)])/g, '\\$1') : '';

			// Create group with rotation/flip transform
			var group = c.createElement('g');
			var tr = s.transform || '';

			if (tr.length > 0)
			{
				group.setAttribute('transform', tr);
			}

			if (s.alpha < 1)
			{
				group.setAttribute('opacity', s.alpha);
			}

			// Path definition in local defs
			var defs = c.createElement('defs');
			var path = c.createElement('path');
			path.setAttribute('id', pathId);
			path.setAttribute('d', pathD);
			defs.appendChild(path);
			group.appendChild(defs);

			// Text element
			var text = c.createElement('text');
			var fontFamily = mxUtils.getValue(this.style,
				mxConstants.STYLE_FONTFAMILY, mxConstants.DEFAULT_FONTFAMILY);
			var fontColor = mxUtils.getValue(this.style,
				mxConstants.STYLE_FONTCOLOR, '#000000');
			var fontStyle = mxUtils.getValue(this.style,
				mxConstants.STYLE_FONTSTYLE, 0);

			text.setAttribute('font-size', (fontSize * s.scale) + 'px');
			text.setAttribute('font-family', mxUtils.parseCssFontFamily(fontFamily));

			// Ignores colors that load resources (see mxAbstractCanvas2D.setFontColor)
			text.setAttribute('fill', (mxUtils.hasResourceReference(fontColor)) ?
				'#000000' : fontColor);

			if ((fontStyle & mxConstants.FONT_BOLD) == mxConstants.FONT_BOLD)
			{
				text.setAttribute('font-weight', 'bold');
			}

			if ((fontStyle & mxConstants.FONT_ITALIC) == mxConstants.FONT_ITALIC)
			{
				text.setAttribute('font-style', 'italic');
			}

			var txtDecor = [];

			if ((fontStyle & mxConstants.FONT_UNDERLINE) == mxConstants.FONT_UNDERLINE)
			{
				txtDecor.push('underline');
			}

			if ((fontStyle & mxConstants.FONT_STRIKETHROUGH) == mxConstants.FONT_STRIKETHROUGH)
			{
				txtDecor.push('line-through');
			}

			if (txtDecor.length > 0)
			{
				text.setAttribute('text-decoration', txtDecor.join(' '));

				if ((fontStyle & mxConstants.FONT_UNDERLINE_DOTTED) == mxConstants.FONT_UNDERLINE_DOTTED)
				{
					text.style.textDecorationStyle = 'dotted';
				}
			}

			// Alignment
			var align = mxUtils.getValue(this.style,
				mxConstants.STYLE_ALIGN, mxConstants.ALIGN_CENTER);
			var anchor = 'middle';
			var offset = '50%';

			if (align == mxConstants.ALIGN_LEFT)
			{
				anchor = 'start';
				offset = '0%';
			}
			else if (align == mxConstants.ALIGN_RIGHT)
			{
				anchor = 'end';
				offset = '100%';
			}

			text.setAttribute('text-anchor', anchor);
			text.setAttribute('dominant-baseline', 'central');

			// textPath element
			var textPath = c.createElement('textPath');
			textPath.setAttribute('startOffset', offset);

			var hrefVal = (useBaseUrl ? base : '') + '#' + pathId;
			textPath.setAttribute('href', hrefVal);

			if (useBaseUrl)
			{
				textPath.setAttributeNS('http://www.w3.org/1999/xlink',
					'xlink:href', hrefVal);
			}

			// Always set textLength so spacing adjusts smoothly with path length
			textPath.setAttribute('textLength', pathLen);
			textPath.setAttribute('lengthAdjust', 'spacing');

			mxUtils.write(textPath, label);
			text.appendChild(textPath);
			group.appendChild(text);
			c.root.appendChild(group);
			this._curvedTextGroup = group;
		}
		else
		{
			// Fallback for non-SVG canvas: render as plain centered text
			c.text(x + w / 2, y + h / 2, 0, 0, label, mxConstants.ALIGN_CENTER,
				mxConstants.ALIGN_MIDDLE, false, '', null, false, 0);
		}

	}
	destroy() {
		if (this._curvedTextGroup != null && this._curvedTextGroup.parentNode != null)
		{
			this._curvedTextGroup.parentNode.removeChild(this._curvedTextGroup);
		}

		this._curvedTextGroup = null;
		mxRectangleShape.prototype.destroy.apply(this, arguments);

	}
	}

	// Prototype defaults: the values mxGraph shared across classes.
	CurvedTextShape.prototype.arcStartY = 25;
	CurvedTextShape.prototype.arcMidY = -25;
	CurvedTextShape.prototype.arcEndY = 25;
export const DRAWIO_SHAPES: [string, any][] = [
    ['cube', CubeShape],
    ['isoRectangle', CubeShape],
    ['wire', WireShape],
    ['waypoint', WaypointShape],
    ['tie', TieShape],
    ['isoRectangle', IsoRectangleShape],
    ['isoCube', IsoCubeShape],
    ['datastore', DataStoreShape],
    ['note', NoteShape],
    ['note2', NoteShape2],
    ['isoCube2', IsoCubeShape2],
    ['cylinder2', CylinderShape],
    ['cylinder3', CylinderShape3],
    ['switch', SwitchShape],
    ['folder', FolderShape],
    ['umlState', UMLStateShape],
    ['card', CardShape],
    ['tape', TapeShape],
    ['document', DocumentShape],
    ['parallelogram', ParallelogramShape],
    ['trapezoid', TrapezoidShape],
    ['curlyBracket', CurlyBracketShape],
    ['parallelMarker', ParallelMarkerShape],
    ['process', ProcessShape],
    ['process2', ProcessShape],
    ['transparent', TransparentShape],
    ['callout', CalloutShape],
    ['wedgeCallout', WedgeCalloutShape],
    ['step', StepShape],
    ['hexagon', HexagonShape],
    ['plus', PlusShape],
    ['ext', ExtendedShape],
    ['message', MessageShape],
    ['umlActor', UmlActorShape],
    ['umlBoundary', UmlBoundaryShape],
    ['umlEntity', UmlEntityShape],
    ['umlDestroy', UmlDestroyShape],
    ['umlControl', UmlControlShape],
    ['seqBoundary', SeqBoundaryShape],
    ['seqControl', SeqBoundaryShape],
    ['seqEntity', SeqBoundaryShape],
    ['seqQueue', SeqQueueShape],
    ['seqCollections', SeqCollectionsShape],
    ['seqDatabase', SeqDatabaseShape],
    ['seqActorStick', SeqActorStickShape],
    ['umlLifeline', UmlLifeline],
    ['umlFrame', UmlFrame],
    ['lollipop', LollipopShape],
    ['requires', RequiresShape],
    ['requiredInterface', RequiredInterfaceShape],
    ['providedRequiredInterface', ProvidedRequiredInterfaceShape],
    ['module', ModuleShape],
    ['component', ComponentShape],
    ['associativeEntity', AssociativeEntity],
    ['endState', StateShape],
    ['startState', StartStateShape],
    ['link', LinkShape],
    ['flexArrow', FlexArrowShape],
    ['manualInput', ManualInputShape],
    ['internalStorage', InternalStorageShape],
    ['corner', CornerShape],
    ['crossbar', CrossbarShape],
    ['tee', TeeShape],
    ['singleArrow', SingleArrowShape],
    ['doubleArrow', DoubleArrowShape],
    ['dataStorage', DataStorageShape],
    ['or', OrShape],
    ['xor', XorShape],
    ['loopLimit', LoopLimitShape],
    ['offPageConnector', OffPageConnectorShape],
    ['tapeData', TapeDataShape],
    ['orEllipse', OrEllipseShape],
    ['sumEllipse', SumEllipseShape],
    ['sortShape', SortShape],
    ['collate', CollateShape],
    ['dimension', DimensionShape],
    ['partialRectangle', PartialRectangleShape],
    ['lineEllipse', LineEllipseShape],
    ['delay', DelayShape],
    ['cross', CrossShape],
    ['display', DisplayShape],
    ['filledEdge', FilledEdge],
    ['pipe', PipeShape],
    ['zigzag', ZigzagShape],
    ['curvedText', CurvedTextShape],
];
