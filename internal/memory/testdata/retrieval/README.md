# Retrieval test set

Synthetic team rules and queries, plus a few copied from the saved ledger. Written by AI models, not collected from real use. `queries-dev.json` was used for tuning; `queries-heldout.json` and `queries-hard.json` were not. `queries-hard.json` was written by a model that had not seen the ranking code.

Score local discovery, the part that picks rules when Meko's answer holds none:

    go test ./internal/memory -run RetrievalScore -v
