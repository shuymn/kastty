<!-- Do not restructure or delete sections. Update inline when behavior changes. -->

## Runtime and Commands

- The host is Go (`cmd/kastty`, `internal/`); the browser view is TypeScript under `web/`, bundled by Bun into `web/dist` and embedded by `web/embed.go`.
- Build, test, and lint through `make`: its targets build libghostty-vt and export the cgo environment (`CGO_CFLAGS`, `CGO_LDFLAGS`) that bare `go build` and `go test` lack.
- libghostty-vt comes from `scripts/libghostty-vt.sh` (the Zig pinned in `mise.toml`, path in `ZIG`); keep its ghostty commit equal to the flake's `ghostty` input, and adapt `internal/vt/ghostty` to C API changes when raising it.
- Use Bun only for web tooling (`bun install`, `bun run build:web`, `bun test web`, biome); keep npm/yarn/pnpm workflows out.
- The Nix package (`flake.nix`, `nix/package.nix`) takes libghostty-vt from the flake's `ghostty` input; after changing `bun.lock`, `go.sum`, or `flake.lock`, run `scripts/update-nix-hashes.sh`.

## APIs

- `docs/adr/0017-host-owned-terminal-state.md` is the host/view protocol contract; change the Go and TypeScript sides together and extend `internal/protocol/testdata/messages.json`, which both test suites read.
- Serve HTTP with `net/http`, WebSockets with `coder/websocket`, and PTYs with `golang.org/x/sys/unix` in `internal/pty` (ADR 0018, 0019).
- Call the libghostty-vt C API only from `internal/vt/ghostty`; it has no Go callbacks.
- Only the host answers terminal queries: when xterm.js gains a sequence that emits data, add it to the reply list in `web/src/xterm-engine.ts` (ADR 0019).
- Keep `@xterm/xterm` at the exact pinned beta until 6.1.0 is stable; only the host resizes the terminal, so never call `FitAddon.fit()`.

## Frontend and Testing

- Format Go with `make fmt` and keep `make lint` (golangci-lint) clean; format and lint TypeScript with biome.
- Write web tests with `bun:test`; run Go tests through `make test` so cgo finds libghostty-vt.
- Cover changes to snapshots or the view's engine in `internal/vt/crossengine_test.go`, which replays output in xterm.js through Bun (needs `bun install`).
- Reference Bun docs in `node_modules/bun-types/docs/**.mdx` when Bun bundler or test runner behavior is unclear.

<!-- Maintenance: Keep this file under 30 instruction lines and remove inferable or stale directives. -->
