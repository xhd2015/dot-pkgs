/**
 * draw.io's `<object>` wrappers.
 *
 * A cell that carries data — an object id, a link, a tooltip — is not written as
 * a plain `<mxCell>`. draw.io wraps it:
 *
 * ```xml
 * <object label="PM 需求" link="https://example.com/spec" id="cell-7">
 *   <mxCell style="rounded=0;whiteSpace=wrap;html=1;" vertex="1" parent="1">…</mxCell>
 * </object>
 * ```
 *
 * The label lives on the wrapper, and so does the link; the `<mxCell>` inside
 * carries the geometry and the style. maxGraph's model reader has no case for
 * that wrapper, so the cell's value came out as the tag name and the link was
 * lost. This module folds the wrapper back into its `<mxCell>` before import:
 * `label` becomes the cell value, the wrapper's `id` the cell id, and `link`
 * becomes the `link` style entry the click handler reads.
 */

/** The wrapper attributes the renderer understands. */
export type DrawioObjectAttributes = {
    id: string;
    label: string | null;
    link: string;
    style: Record<string, string>;
};

/** Reads the attributes of one `<object>` wrapper, ignoring the rest. */
export function drawioObjectAttributes(attributes: Record<string, string>): DrawioObjectAttributes {
    return {
        id: (attributes.id ?? '').trim(),
        label: attributes.label ?? null,
        link: (attributes.link ?? '').trim(),
        style: {},
    };
}

/**
 * `link=…` is one style entry, and a style is split on `;`, so a semicolon in
 * the URL would cut it in half. It is written percent-encoded and decoded again
 * when the link is read — the same URL either way.
 */
export function linkStyleValue(link: string): string {
    return link.replace(/;/g, '%3B').replace(/"/g, '%22');
}

export function decodeLinkStyleValue(value: string): string {
    return value.replace(/%3B/gi, ';').replace(/%22/g, '"');
}

function appendStyleToken(style: string, token: string): string {
    const trimmed = style.trim();
    if (!trimmed) return token;
    return trimmed.endsWith(';') ? trimmed + token : trimmed + ';' + token;
}

const WRAPPER_TAGS = ['object', 'UserObject', 'userObject'];

/**
 * Replaces every `<object>` / `<UserObject>` wrapper with its `<mxCell>`.
 * Platforms without a DOM parser get the input unchanged.
 */
export function normalizeDrawioObjects(modelXml: string): string {
    if (typeof DOMParser === 'undefined') return modelXml;
    if (!/<(object|UserObject|userObject)\b/.test(modelXml)) return modelXml;
    const document = new DOMParser().parseFromString(modelXml, 'text/xml');
    let replaced = 0;
    for (const tag of WRAPPER_TAGS) {
        for (const wrapper of Array.from(document.getElementsByTagName(tag))) {
            const cell = Array.from(wrapper.children).find((child) => child.tagName === 'mxCell');
            if (!cell) continue;
            const attributes = drawioObjectAttributes(
                Object.fromEntries(Array.from(wrapper.attributes).map((attribute) => [attribute.name, attribute.value])),
            );
            if (attributes.label != null) cell.setAttribute('value', attributes.label);
            if (!cell.getAttribute('id') && attributes.id) cell.setAttribute('id', attributes.id);
            if (attributes.link) {
                cell.setAttribute('style', appendStyleToken(cell.getAttribute('style') ?? '', `link=${linkStyleValue(attributes.link)}`));
            }
            wrapper.parentNode?.replaceChild(cell, wrapper);
            replaced += 1;
        }
    }
    if (replaced === 0) return modelXml;
    return new XMLSerializer().serializeToString(document.documentElement);
}
