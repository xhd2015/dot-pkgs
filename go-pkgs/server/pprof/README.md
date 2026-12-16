# Server pprof

Mount the diagnostics on an application-owned mux and pass a switch policy.

```go
import "github.com/xhd2015/dot-pkgs/go-pkgs/server/pprof"

err := pprof.Register(mux, pprof.ServerConfig{
    Switch:      pprof.NewMemorySwitch(false),
    CommandLine: os.Args,
})
```

A caller can implement `Switch` with its own concurrent storage. A successful
write commits the new state. Authentication and route access belong to the
application. The package does not register handlers on the default HTTP mux
or change runtime sampling rates.

The default control route is `GET /api/pprof` or `PUT /api/pprof` with
`{"enabled":true}`. Captures live under `/debug/pprof/`. Use `Paths.APIPrefix`
and `Paths.ProfilePrefix` to customize them. Disabled capture requests return
404. Changes apply to new captures, and canceling a timed request stops it.

Named profiles accept `debug=N`, and heap supports `gc=1`. CPU defaults to
30 seconds and trace defaults to 1 second. Go's CPU and execution trace captures
operate at process scope. A host can supply `ServerConfig.MemoryDeltaHandler`
with the standard `net/http/pprof.Handler` factory to enable `seconds` for heap
and allocs. The shared package mounts the supplied handler behind its existing
switch. The host owns the choice to import the standard HTTP profiling package,
which registers on the default mux as a side effect.

CLI entry points parse their flags and supply the resolved base URL, any
credentials, and a `Request` to `Client.Run`. The client publishes captures
at the destination only after the complete download succeeds.

CLI entry points can use `WriteSkill` for their offline `server pprof --skill`
flag. The embedded [profiling guide](SKILL.md) covers CPU and memory spikes.
