# 1. The shop API uses no web framework

Status: accepted by a maintainer. This is an approved decision, not one proven by a test.

Handlers are plain functions from input to `{ status, body }`. This keeps them easy to test without a server.
The cost is that routing and parsing live in one small adapter that we maintain.
