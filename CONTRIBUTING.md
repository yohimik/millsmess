# Contributing

## Keep modules usable as libraries

Avoid global variables and package initialization side effects. Keep configuration, registrations, clients, caches, clocks and running workers on an instance. Pass dependencies through constructors or explicit parameters. Prefer constants for fixed values.

Read environment variables and command flags at the application boundary. Library callers must be able to supply configuration directly and start two independent instances in the same process. Give each instance its own cancellation and cleanup path. Closing one instance must leave the other running.

When adding state, test two instances with different settings, including concurrent use and shutdown. Tests should use fresh fixtures and avoid mutating shared state.

## Verification

Run `dispat run tests --since all` from the repository root. Keep unit tests beside their packages and place cross-service integration and end-to-end tests in [tests/integration](tests/integration).
