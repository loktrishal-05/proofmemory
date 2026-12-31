# TypeScript and Go timing

Measured on 31 Dec 2026 on Windows 11, on one machine, at commit e08a75e. Times are wall-clock medians for a whole process. `brief show` had no brief to print. Other machines will differ.

```text
12th Gen Intel(R) Core(TM) i5-12450H, 16 GB, Node v24.18.0, 15 runs each, median
--help | ts 169 ms | go 14 ms | exit 0 0 | output bytes 2836 2836
brief show | ts 250 ms | go 108 ms | exit 0 0 | output bytes 0 0
audit | ts 208 ms | go 63 ms | exit 0 0 | output bytes 57 57
recall --meko-answer - --brief --path showcase/src/api/invoices.js | ts 1005 ms | go 858 ms | exit 0 0 | output bytes 465 465
doctor --rules --ref HEAD | ts 1348 ms | go 1152 ms | exit 0 0 | output bytes 517 517
```

Repeat with `go build -o pm ./cmd/proofmemory` and `node benchmark/timing.mjs pm` from the repository root.
