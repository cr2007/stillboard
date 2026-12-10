# Performance

Measured on 2026-12-09 and 2026-12-10, on one laptop (i7-1165G7, Linux) and one 800x480 1-bit panel over BLE.

## Method

- CPU: `go test -bench . -count 10` on the same machine, compared with `benchstat`.
- Benchmarks: `board/pass_bench_test.go` (one loop pass), `board/payload_bench_test.go` (bytes per send),
  `loop/event_bench_test.go` (one event through the real `Run` with no display change).
- Each change kept the goldens byte for byte, except the icon fixes, where each changed pixel group fits in one icon.
- Panel: the send times and battery lines of the live log (`sent X frame in N s`, `battery N mV`).

## CPU per pass

| Benchmark | Before | After | Change | Commit |
| --- | --- | --- | --- | --- |
| Event, no change: time | 27.6 ms | 10.4 ms | -62% | e80c0ec, 80fa8ed, 8e7142e |
| Event, no change: memory | 5.85 MiB | 1.64 MiB | -72% | e80c0ec |
| Event, no change: allocations | 1841 | 1317 | -28% | e80c0ec |
| Paint | 22.9 ms | 10.0 ms | -56% | 80fa8ed, 8e7142e |
| Prepare: time | 9.8 ms | 4.1 ms | -58% | 8e7142e |
| Prepare: memory | 4.1 MiB | 0.4 MiB | -90% | 8e7142e |
| Whole pass | 60.4 ms | 30.2 ms | -50% | 80fa8ed, 8e7142e |

All changes have p < 0.01 over 10 runs.

- e80c0ec: the loop compares the painted canvas with the shown frame. A pass with no change stops before `Prepare`.
- 80fa8ed: go-opendisplay v0.9.1 paints text faster.
- 8e7142e: go-opendisplay v0.9.3 has a `Prepare` fast path for a 1-bit frame and fills rounded shapes by row spans.

## Bytes per send

| Case | Changed area | Compressed bytes |
| --- | --- | --- |
| Full frame | 100% | 7.0 KB |
| One minute of the clock | 23.8% | 2.7 KB |
| One agent finishes | 90% | 13.4 KB |
| The NEEDS YOU overlay opens | 100% | 12.9 KB |

A partial send carries the old and the new segment, so a large partial is bigger than a full frame.

## Panel

Old build (219f1d5), 2026-12-09 21:59 to 2026-12-10 08:24:

| Refresh | Sends | Median | 90th percentile | Max |
| --- | --- | --- | --- | --- |
| Full | 34 | 11.7 s | 13.7 s | 17.7 s |
| Partial | 161 | 8.9 s | 11.6 s | 15.0 s |

- From 00:00 to 08:00 the panel got 12 sends per hour (the 5 min tick).
- The battery fell from 3740 mV (49%) at 00:00 to 3500 mV (21%) at 08:15, about 30 mV per hour.

## Result

- A send takes about 9 s. The CPU work of a pass is about 30 ms, less than 1% of the send. The radio and the panel
  refresh set the send time and the battery use, not the layout of the data in memory.
- For this reason no data layout change was made past the commits above.
- To use less battery, send fewer or smaller frames: fewer clock updates at night, or smaller partial regions.

## Open

- The live log gives the bytes of each send since 4c80f4a (`sent X frame in N s, B bytes`).
- Panel numbers for the new build need one night at the same send rate, from the same battery level.
