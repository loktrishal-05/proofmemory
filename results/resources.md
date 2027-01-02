# Memory and disk use

Measured once on 2 January 2027, on Windows 11 with a 16 GB laptop, Go 1.27.5 and `proofmemory` built from commit 31706ac. The commands ran in a fresh clone of this repository, with two accepted rules in the ledger.

## Peak committed memory

The figure covers `proofmemory` and the processes it starts, such as Git and Node. It is Windows committed memory, not resident RAM.

| Command | Peak | Time |
|---|---|---|
| `list` | 49 MB | 0.1 s |
| `brief show` | 50 MB | 0.1 s |
| `audit` | 49 MB | 0.1 s |
| `mcp`, idle for 3 seconds | 49 MB | not applicable |
| `doctor --rules` | 80 MB | 2.1 s |
| `resume` | 84 MB | 2.7 s |
| `review --base HEAD~1 --head HEAD` | 83 MB | 4.1 s |

## Disk

| Item | Size |
|---|---|
| `proofmemory.exe` | 14.8 MB |
| `.proofmemory/` | 8 KB |
| Files in one checkout of this repository, as made temporarily during a replay | 2.9 MB |

A larger repository or heavier tests will use more.
