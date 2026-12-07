# Real-time directory protection

[简体中文](README.md) · English

This package uses BPF LSM to evaluate policy before files are created, written, deleted, renamed, or have their permissions changed. Userspace compiles exclusions and switches policies. Enforcement happens before the operation.

Open **Security → System hardening** to configure protected paths and exclusions and check rule status and events. Add exclusions for paths that applications must write to. Protection can stay active when the panel stops. Use `sudo ezpanel hardening-recover` for emergency recovery. See [common CLI commands](../../../docs/operations.en.md#common-cli-commands).

## Kernel requirements and behavior

- Linux requires BPF LSM, security path hooks, BTF, and the `bpf_path_d_path` kfunc (introduced in Linux 6.12). Protection becomes active after the program loads and all hooks attach successfully.
- `New` reads kernel capabilities and existing pinned maps. `Sync` atomically switches the complete policy through one map-of-maps pointer.
- BPF links and maps are pinned under `/sys/fs/bpf/ezpanel_hardening_<installation-directory-digest>` and stay active when the panel process exits. `Sync(nil)` clears the policy and unpins the objects. `Close` releases this process's handles.
- The limit is 32 protected directories and existing mount points combined. Each directory supports 16 exclusion patterns of up to 255 bytes each. Directory paths are limited to 1,023 bytes. The access-path buffer uses Linux `PATH_MAX` (4,096). The compiled automaton accepts up to 512 states and reports an error if the limit is exceeded.
- `*` and `?` stay within one directory level. `**` is a complete path segment. A pattern without `/` matches names at any depth. A matching directory excludes its entire subtree. `uploads/**` also matches `uploads` itself and can cover directories created later. `[]` supports ASCII character classes. Patterns accept Unicode text, and `?` matches one UTF-8 character.
- Existing shared writable mappings remain valid. New shared writable mappings and attempts to make existing read-only mappings writable are blocked. Hard-link creation checks both source and destination, and rename checks also protect ancestor directories from being moved. The policy matches resolved paths. Its threat model excludes attackers with full root or BPF administration permissions.

## Build and validation

`bpf/guard.o` is a little-endian CO-RE object independent of CPU architecture and works with the panel's Linux amd64 and arm64 builds. Target servers require no compiler. After editing the C program, run `bash bpf/generate.sh` on a Linux build host with `clang`, `libbpf-dev`, and `bpftool`. The generated `vmlinux.h` stays in a temporary directory.

Run the pure Go matcher checks with `go test ./internal/hardening/dirguard`. On a dedicated Linux host, run `EZPANEL_TEST_DIRECTORY_LSM=1 go test ./internal/hardening/dirguard -run TestNativeDirectoryPolicies -v`. The protected paths used by the test are temporary and are cleaned up automatically.
