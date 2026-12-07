# Install EmberKV

Each release archive contains the `emberkv` CLI and `emberkv-studio`, which embeds the complete browser workbench. They run without a Go toolchain, Node, or an external database.

| Platform | `uname -m` | Archive suffix | Native release smoke-test runner |
| --- | --- | --- | --- |
| macOS, Apple Silicon | `arm64` | `darwin-arm64.tar.gz` | macOS 15 arm64 |
| macOS, Intel | `x86_64` | `darwin-amd64.tar.gz` | macOS 15 amd64 |
| Linux, ARM | `aarch64` | `linux-arm64.tar.gz` | Ubuntu 24.04 arm64 |
| Linux, Intel/AMD | `x86_64` | `linux-amd64.tar.gz` | Ubuntu 24.04 amd64 |

Download your archive and `SHA256SUMS` into the same directory. This example uses Apple Silicon. Substitute your archive name. [EmberKV v0.1.0 downloads](https://github.com/abishekp123/emberkv/releases/tag/v0.1.0)

```bash
archive=emberkv-v0.1.0-darwin-arm64.tar.gz
awk -v file="$archive" '$2 == file { print; found = 1 } END { exit !found }' SHA256SUMS > selected.sha256 &&
  shasum -a 256 -c selected.sha256 &&
  tar -xzf "$archive"
```

On Linux, `sha256sum -c selected.sha256` also works. Continue after you see `OK` for your archive. These checksums verify download integrity. macOS binaries lack Developer ID signing and notarization, so macOS may block a browser-downloaded binary. If that happens, use the [source build instructions](../README.md#start-locally).

```bash
cd "${archive%.tar.gz}"
db_dir="$(mktemp -d)"
./emberkv -dir "$db_dir" -cmd set -key hello -value world
./emberkv -dir "$db_dir" -cmd get -key hello
./emberkv-studio -addr 127.0.0.1:8080 -dir "$db_dir"
```

Open **http://127.0.0.1:8080/**. Find `hello` in Key Explorer. Stop Studio with Ctrl-C before running the CLI again on that directory. Keep Studio bound to loopback and store data on a local filesystem. These commands put the example data in a disposable directory.

## Release validation

Run [master CI](https://github.com/abishekp123/emberkv/actions/workflows/ci.yml?query=branch%3Amaster) on the intended commit before tagging it. A pushed `v0.*` version tag triggers [Release](../.github/workflows/release.yml). Each native runner builds with `CGO_ENABLED=0` and tests its extracted binaries. The smoke test verifies CLI set/get across separate invocations, reads that same record through Studio over loopback, and fetches the embedded JavaScript. The publish job assembles the four versioned archives and a SHA-256 manifest into a new GitHub prerelease.

You can build an archive for any listed target using Go cross-compilation. Run the smoke test on a matching host.

```bash
./scripts/package-release.sh v0.1.0 linux arm64 ./dist
# On a Linux arm64 host:
./scripts/smoke-release.sh ./dist/emberkv-v0.1.0-linux-arm64.tar.gz
```

Validation covers the runner environments above. Windows and network filesystems are outside the supported scope. See the [engine failure model](../DESIGN.md#scope-and-filesystem-assumptions).
