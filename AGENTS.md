# Agent Guidelines

## Go Packages

- Put shared Go packages under `go-pkgs/<domain>/<capability>/`; the module
  path is `github.com/xhd2015/dot-pkgs/go-pkgs/...`.
- **Default: keep a small package as one package.** Do not create empty or
  placeholder layer directories just to copy a template.
- **Choose layout by complexity.** A capability that grows may split into
  optional layers:
  - `types/` — enums and constants; leaf with no dependency on other layers.
  - `models/` — DTOs and data types; may depend on `types/`; no business logic
    or I/O.
  - `core/` — core capability and transport-agnostic logic; optional, not
    every library needs it.
  - `http/` — HTTP/SSE/client access layer; add only when an external transport
    exists.
  - `cli/` — command-line access layer; add only when the package has a real
    CLI surface.
- Dependency direction is one-way: `http/`/`cli/` → `core/` → `models/` →
  `types/`. Omit layers that are not needed; never import upward or between
  siblings (`types/` never imports `models/`/`core/`/`http/`/`cli/`; `core/`
  never imports `http/` or `cli/`).
- Keep access layers thin: they translate external input/output and call
  `core/` or `models/`; they do not hold domain decisions. Keep private
  support code unexported or under `internal/`.
- Avoid generic dump packages (`util`, `common`, `base`) and repeated names in
  exported identifiers (`models.Frame`, not `models.FrameModel`). Name packages
  for the capability they provide and keep the exported API minimal.

## React Packages

- Put React/TS packages under `react/<name>/src`; publish/export from
  `src/index.ts` with package name `@xhd2015/dot-pkgs-react-<name>`.
- Follow the existing package's `package.json` conventions and share React /
  React DOM as peer dependencies rather than adding a local `file:` dependency.

## Checks

- Run the relevant Go tests from `go-pkgs/` (for example `go test ./...` in
  `go-pkgs`) after changing Go packages.
- Do not add empty layer directories or create a multi-package split for a
  small single-purpose package.
