# pkg/secrets

1Password-backed shell environment resolution (`op`), manifest management, encrypted cache (`AES-256-GCM`), OS keystore backends, and shell export formatting.

## Commands

- Test: `go test -cover ./pkg/secrets/...`

## Local conventions

- Keep zero plaintext secret values on disk, in `registry.db` (`fs.Untracked`), in CLI `argv` (`ps`), or in logger output (even at verbose/trace levels).
- Route external CLI binaries (`op`, `/usr/bin/security`, `secret-tool`) exclusively through `pkg/exec.CommandRunner` with `SetProcessGroup(true)` and explicit timeouts so unit tests use `MockRunner` and never touch host keyrings or live 1Password vaults.
- Key management backends require zero new external dependencies (`CGO_ENABLED=0`): macOS uses `/usr/bin/security -i` via stdin, Linux uses `secret-tool` when a D-Bus Secret Service session bus and binary are available with fallback to the Linux kernel user keyring (`keyctl` via `golang.org/x/sys/unix`).
- Use `pkg/shell.Quote` and `pkg/shell.QuotePowerShell` for all emitted environment assignments so special characters (`$`, backticks, quotes, newlines) cannot trigger shell expansion or injection.

## Boundaries

- Always: automatically record all new instructions in the most appropriate `AGENTS.md` file immediately upon receipt (check with user if existing instructions conflict)
- Always: write matching unit tests in `pkg/secrets/*_test.go` without accessing host keychains or `op`.
- Never: log, print in `status`, or write unencrypted secret values to disk.

## References

- `pkg/secrets/manifest.go`
- `pkg/secrets/keystore.go`
- `pkg/secrets/cache.go`
- `pkg/secrets/onepassword.go`
- `pkg/secrets/service.go`
