# Shop API style guide

- Each file in `src/api/` holds one endpoint and exports one function named `handler`.
- A handler returns a plain object with `status` and `body`. It never throws for bad input.
- Use plain JavaScript modules with no packages.
- Tests use `node:test` and sit in `test/`, named after the endpoint.
