export const cmdFieldLine = 22;
export const cmdFieldMax = 132;

/** Empty iOS textareas report ~2 rows of scrollHeight; ignore that until there is text. */
export function fitCmdField(el: { value: string; scrollHeight: number; style: { height: string } } | null, line = cmdFieldLine, max = cmdFieldMax) {
    if (!el) return;
    if (!el.value) {
        el.style.height = `${line}px`;
        return;
    }
    el.style.height = `${line}px`;
    el.style.height = `${Math.min(max, Math.max(line, el.scrollHeight))}px`;
}
