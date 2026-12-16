---
name: server-pprof
description: >-
  Capture and interpret Go server profiles with the server pprof CLI. Use
  when CPU rises, memory spikes, or you need to compare a performance fix
  against the same workload.
---

# Diagnose Go server spikes

## Define the capture window

- Identify the process that owns the work. If the agent runs embedded in the server, profile that server. If it runs as a separate process, target that process.
- Record the build, PID, connection target, start and end times, and workload such as request count or active sessions. Check the PID again after capture. Compare runs with similar work.
- Use the connection options from `__PPROF_CLI__ --help` on every command that contacts the server. Check `__PPROF_CLI__ status` first. If disabled, run `__PPROF_CLI__ enable` and restore it with `__PPROF_CLI__ disable` on completion or interruption.
- Start capture just before the expected spike. Use 90 seconds as a starting window and adjust it to cover the event. Save the original profile with the workload metadata.

## CPU

```sh
__PPROF_CLI__ cpu --seconds 90 --out cpu.pb.gz
go tool pprof -top cpu.pb.gz
go tool pprof -top -cum cpu.pb.gz
```

- Read **Duration** and **Total samples** first. Two CPU seconds over a 90-second window average about 2.2% of one core. A stack with 25% of those samples used about half a CPU second.
- Use flat time to find where CPU was spent and cumulative time to find the feature that called it. Follow a hot function with `go tool pprof -list 'FunctionName' cpu.pb.gz`. Cumulative rows can overlap.
- When the spike falls outside the capture or samples are sparse, capture a window with representative work. If requests are slow while CPU stays low, inspect waits with a short execution trace.

## Memory

```sh
__PPROF_CLI__ allocs --seconds 90 --out allocs-delta.pb.gz
go tool pprof -top -cum -sample_index=alloc_space allocs-delta.pb.gz

__PPROF_CLI__ heap --seconds 90 --out heap-delta.pb.gz
go tool pprof -top -cum -sample_index=inuse_space heap-delta.pb.gz
```

- Use `alloc_space` to locate allocation churn during the window, including memory freed before it ends. Use `inuse_space` to find which stacks gained or lost live Go heap over that interval.
- Record RSS or physical footprint periodically during capture to see when the process peaked. Heap deltas report net change and can miss peaks within the window. Process memory also reflects stacks, mappings, and native allocations.
- If allocations spike while live heap settles, check whether the window included startup, index rebuilds, or cold sessions. Repeat on the same work after the cache is warm to separate that cost from steady-state work.

## Report the result

Include the build, PID, duration, workload, and links to raw profiles. Report absolute cost and share of samples. For a before-and-after run, include per-request cost when workload counts are available and call out differences in workload.
