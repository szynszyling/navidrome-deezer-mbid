# Development

[Back to the README](../README.md)

## Build and test

Install **Go 1.26.4**, **TinyGo 0.45.0**, **Python 3**, and **Make**. Put both compilers on your `PATH`. The project pins the Navidrome Go Plugin Development Kit to the commit used by Navidrome 0.64.2. [Navidrome Go PDK](https://github.com/navidrome/navidrome/tree/v0.64.2/plugins/pdk/go) · [TinyGo 0.45.0](https://github.com/tinygo-org/tinygo/releases/tag/v0.45.0)

```sh
make test
make build
```

`make test` runs the Go tests with the race detector and runs `go vet`. Provider responses are mocked. Fetch the Go module dependencies before running the tests offline.

`make build` produces `dist/deezer-mbid.ndp` and the underlying `dist/plugin.wasm`. The package contains the manifest, WebAssembly binary, license, and dependency notices. Keep the package filename when installing it so Navidrome recognizes the agent as `deezer-mbid`.

## Test inside Navidrome

The smoke tests run in disposable Docker containers with temporary data and synthetic silent tracks. The server is bound to an ephemeral loopback port.

```sh
docker pull deluan/navidrome:0.64.2
python3 scripts/smoke.py --offline
```

The offline test uses FFmpeg from the container image. It checks that the package loads, emits diagnostics, and finishes an untagged artist lookup without contacting a provider.

Run `python3 scripts/smoke.py` for the optional live smoke test. It needs FFmpeg on the host and outbound access to the metadata APIs. It checks the stock plugin against separate MusicBrainz identities for the two artists named Eve. Provider changes or outages can affect the live test.

## Prepare a release package

Use a clean checkout of the intended release commit. Check that the version in [the manifest](../manifest.json) matches the [changelog](../CHANGELOG.md). Run the tests and compare two builds.

```sh
make test
make build
rebuild_dir=$(mktemp -d)
make build DIST="$rebuild_dir"
cmp dist/deezer-mbid.ndp "$rebuild_dir/deezer-mbid.ndp"
(cd dist && sha256sum deezer-mbid.ndp > SHA256SUMS)
```

The [GitHub Actions workflow](../.github/workflows/build.yml) repeats these checks, validates the package with Navidrome, runs the offline smoke test, and uploads `deezer-mbid.ndp` and `SHA256SUMS`. Use the artifact from the release commit for the release downloads. Include a short description of the user-visible changes and link to the changelog.
