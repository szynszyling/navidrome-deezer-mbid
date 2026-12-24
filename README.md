# Deezer MBID for Navidrome

Deezer MBID adds artist portraits, biographies, profile links, and Deezer top tracks to Navidrome. It uses the **MusicBrainz artist ID** in your library tags to tell artists with the same name apart. For example, the Japanese singer Eve and the American rapper Eve resolve from separate MusicBrainz records. [Japanese Eve](https://musicbrainz.org/artist/66bdd1c9-d1c5-40b7-a487-5061fffbd87d) · [American Eve](https://musicbrainz.org/artist/1ac10f5e-2079-4435-b78f-dda6ecdeba15)

| Metadata | Sources |
| --- | --- |
| Artist portrait | Eligible Wikimedia Commons images, then Genius and Deezer in your chosen order |
| Biography | Wikipedia in your chosen languages, with short, attributed Genius excerpts when available |
| Artist link | Deezer, Genius, or the artist’s official site |
| Top tracks | Deezer tracks that Navidrome can match to your library |

## Quick start

Tested with **Navidrome 0.64.2**. Your library needs MusicBrainz artist IDs for automatic lookups. [MusicBrainz Picard](https://picard.musicbrainz.org/) can write these tags.

1. Get `deezer-mbid.ndp` and `SHA256SUMS` from [Releases](https://github.com/szynszyling/navidrome-deezer-mbid/releases), or [build from source](docs/development.md#build-and-test). For a release download, run `sha256sum -c SHA256SUMS` beside the package.
2. Copy the package to `<DataFolder>/plugins` or your configured `Plugins.Folder`. For Docker, use the host directory that maps to `/data/plugins`. Keep the filename `deezer-mbid.ndp` so Navidrome registers it as `deezer-mbid`.
3. Navigate to **Plugins**, rescan, and enable **Deezer MBID**. If the Plugins page is unavailable, check that the plugin system is enabled. [Navidrome plugin installation](https://www.navidrome.org/docs/usage/features/plugins/)
4. Add the plugin to Navidrome’s agent list. The example below uses only Deezer MBID for external metadata. [Using multiple agents](docs/configuration.md#navidrome-settings)
5. On one tagged artist’s page, choose **Refresh Metadata**. Artwork updates in the background.

**Docker Compose** — add these entries to the existing Navidrome service’s environment map, then recreate that service to apply the environment change.

```yaml
environment:
  ND_PLUGINS_ENABLED: "true"
  ND_AGENTS: "deezer-mbid"
```

**TOML** — set the agent list at the top level and enable plugins in the `[Plugins]` table, then restart Navidrome.

```toml
Agents = "deezer-mbid"

[Plugins]
Enabled = true
```

Genius is optional. To enable it, enter a **Genius client access token** under **Plugins → Deezer MBID → Configure**. MusicBrainz, Deezer, and Wikimedia lookups work without an API token. [Create a Genius API client](https://genius.com/api-clients) · [Provider settings](docs/configuration.md#plugin-settings)

When a match cannot be verified, the plugin leaves that field blank. Navidrome can still use any other sources you’ve configured.

## Guides

- [Configuration and provider behavior](docs/configuration.md) covers matching, language preferences, caches, upgrades, and removal.
- [Troubleshooting](docs/troubleshooting.md) covers missing or wrong portraits, artwork retries, and Navidrome logs.
- [Development](docs/development.md) covers builds, tests, and preparing a release package.
- [Changelog](CHANGELOG.md) records changes by release.

The source is licensed under [GPL-3.0-only](LICENSE). See [NOTICE](NOTICE) for dependency and build notices.
