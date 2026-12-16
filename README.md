# Deezer MBID for Navidrome

`deezer-mbid` is an artist metadata agent for MusicBrainz-tagged libraries. For example, Japanese Eve’s MusicBrainz artist ID `66bdd1c9-d1c5-40b7-a487-5061fffbd87d` leads to Deezer artist `69128312`. The US rapper’s separate MusicBrainz artist ID leads to Deezer artist `837`. [Japanese Eve on MusicBrainz](https://musicbrainz.org/artist/66bdd1c9-d1c5-40b7-a487-5061fffbd87d), [US rapper Eve on MusicBrainz](https://musicbrainz.org/artist/1ac10f5e-2079-4435-b78f-dda6ecdeba15)

| Metadata | Source |
| --- | --- |
| Artist artwork | The first image from a matched artist profile, in the configured provider order. |
| Artist page | A linked Deezer profile, with Genius as a fallback when enabled. |
| Top songs | Deezer’s top tracks for that artist ID. Navidrome maps the results to local tracks credited to the requested library artist. |
| Biography | Wikipedia introduction linked through the artist’s MusicBrainz Wikidata relationship, with an excerpt from a verified Genius profile as a fallback when enabled. The Wikipedia article must point back to the same Wikidata item. English is preferred, with Japanese as a fallback. |

Each lookup starts with the artist MBID Navidrome supplies. Missing, invalid, or conflicting identification yields an empty result for the affected field. Both artist and album-artist MBIDs can come from tags written by MusicBrainz Picard. Deezer and Wikipedia work without credentials. Navidrome downloads artwork from the image URL returned by the plugin. [Artwork resolution](https://www.navidrome.org/docs/usage/artwork/)

## Artwork providers

Open **Plugins → Deezer MBID → Configure** in Navidrome to choose the artwork provider order. The default for an unset preference is **Genius, then Deezer**. You can also choose **Deezer, then Genius** or enable only one provider. Genius is skipped unless you configure its client access token. Navidrome retries a temporary provider error before the plugin considers the next provider.

Generate a client access token in your Genius account and enter it in the plugin's **Genius client access token** field. Navidrome stores the token with the plugin configuration. Keep it out of issue reports and configuration exports. [Genius API clients](https://genius.com/api-clients)

To check a token before saving it in Navidrome, run `python3 scripts/check_genius_token.py` from the repository. The terminal hides the token while you paste it, and the script sends it directly to the Genius API over HTTPS.

Deezer uses a unique, active MusicBrainz artist relationship. Genius first uses a MusicBrainz artist relationship or a Genius identifier from the linked Wikidata item. When only a profile URL is available, the plugin looks for that exact URL in the main, co-primary, and featured artist credits returned by Genius. Without an artist link, Genius can identify a profile when a MusicBrainz recording and Genius song share the same linked YouTube video and both credit the same sole main artist. This fallback checks a bounded sample of recordings, prioritizing music videos, and caches the result. Conflicting or missing evidence produces no match. [Genius API](https://docs.genius.com/), [MusicBrainz API](https://musicbrainz.org/doc/MusicBrainz_API), [Wikidata Genius artist identifiers](https://www.wikidata.org/wiki/Property:P6351)

The plugin verifies the provider profile's identity. Artwork comes from that profile, so its accuracy depends on the provider's catalog.

When recording links are insufficient, Genius can also use recent music videos from a unique YouTube channel linked on the MusicBrainz artist record. The Genius song must link the exact same video and list a sole main artist matching the MusicBrainz or local tagged artist name. The plugin reads the channel's public feed and uses Genius for the portrait.

## Build and test

Install Go **1.26.4**, TinyGo **0.45.0**, Python 3, and Make. Put both compilers on `PATH`. The Go module pins the official Navidrome Go PDK to the exact commit used by Navidrome **0.64.2**. [Go PDK at v0.64.2](https://github.com/navidrome/navidrome/tree/v0.64.2/plugins/pdk/go), [TinyGo 0.45.0](https://github.com/tinygo-org/tinygo/releases/tag/v0.45.0)

```sh
make test
make build
sha256sum dist/deezer-mbid.ndp
```

The build produces `dist/deezer-mbid.ndp`, with stable archive timestamps and entry order. Keep the filename so Navidrome registers the agent ID as `deezer-mbid`.

The live smoke test requires Docker, FFmpeg, working outbound access to the APIs below, and a locally available Navidrome image. It starts containers using temporary data directories and a loopback-only random port. All audio fixtures are generated silence. The test exercises catalog lookups from the actual Navidrome Wasm host, so provider availability can affect the result.

```sh
docker pull deluan/navidrome:0.64.2
python3 scripts/smoke.py --image deluan/navidrome:0.64.2
```

Use `python3 scripts/smoke.py --offline` to exercise WebAssembly in Navidrome with a Japanese fixture that has no MBID. This mode uses FFmpeg from the Navidrome image and checks that the plugin returns empty metadata without contacting a provider.

## Install on Navidrome 0.64.2

1. Download `deezer-mbid.ndp` and `SHA256SUMS` from the [release](https://github.com/szynszyling/navidrome-deezer-mbid/releases), or build the package locally. For a downloaded package, run `sha256sum -c SHA256SUMS` in the download directory.
2. Save a copy of the active Navidrome configuration. For Docker Compose, include the Compose file and any overlays or environment file that supplies `ND_AGENTS`.
3. Copy `deezer-mbid.ndp` to `<DataFolder>/plugins`, or to your configured `Plugins.Folder`. The standard Docker data mount places this at `/data/plugins` inside the container.
4. Enable plugins if needed, rescan in the **Plugins** admin screen, and enable **Deezer MBID**. When using the CLI, verify the plugin is enabled after the server reloads.
5. For strict matching, set `Agents = "deezer-mbid"` in TOML or `ND_AGENTS: "deezer-mbid"` in the Compose service environment. Navidrome tries further agents for missing fields. Built-in `deezer` ranks same-name candidates by popularity and `lastfm` can infer an MBID from a name, so exclude both for strict operation. Applying an environment change requires recreating the Navidrome service.
6. To refresh existing artwork, biography and profile link for a single artist, use **Refresh Metadata** from the artist’s context menu. The CLI’s `artwork refresh` command queues only the artwork. New lookups use the configured agent automatically. Existing local artist image files retain the order specified by `ArtistArtPriority`.

[Plugin installation](https://www.navidrome.org/docs/usage/features/plugins/), [Plugin CLI](https://www.navidrome.org/docs/usage/admin/cli/plugin/), [Upstream Deezer disambiguation change](https://github.com/navidrome/navidrome/pull/5808)

To remove the plugin, disable it in Navidrome, restore the previous agent configuration, and remove `deezer-mbid.ndp` from the plugin folder. Rescan the plugin folder and apply the configuration change. To remove retained plugin state as well, remove the `deezer-mbid/` plugin data directory after disabling it. Navidrome keeps its own metadata and artwork cache independently. A targeted **Refresh Metadata** will fetch current artwork with the restored configuration.

## Navidrome's artist grouping

Navidrome 0.64.2 groups identical artist display names into a single library record. If two artists with the same tag name are in your library, the server supplies the plugin with only the MBID on the combined record. The plugin can disambiguate external catalogs for a supplied MBID. Separate library records require support in Navidrome’s scanner. The upstream draft for `PID.Artist` proposes `musicbrainz_artistid|name` for that use case. [Artist grouping issue](https://github.com/navidrome/navidrome/issues/3964), [Draft scanner change](https://github.com/navidrome/navidrome/pull/5527)

## Cache and rate limits

Navidrome’s persistent plugin KV store holds successful responses and confirmed misses. Deezer artwork and top tracks, Genius profiles, and intermediate Genius search and recording results are cached for 24 hours. MusicBrainz relationships are cached for up to seven days, with a shorter lifetime for incomplete records. Temporary errors and quota responses take the retry path so they can be handled by Navidrome’s backoff. A Genius lookup reuses completed requests on retry. Each provider has its own rate limit and cooldown. The plugin’s private storage coordinates request spacing across concurrent WebAssembly calls. The MusicBrainz cadence is limited to one request per second per installation. MusicBrainz applies its IP-based limits across applications sharing the connection. [MusicBrainz API policy](https://musicbrainz.org/doc/MusicBrainz_API/Rate_Limiting)

The sandbox uses `musicbrainz.org`, `api.deezer.com`, `api.genius.com` and `www.youtube.com` when Genius is configured, `www.wikidata.org`, `en.wikipedia.org`, and `ja.wikipedia.org`. Navidrome fetches images from the provider CDN. Provider content remains subject to each source’s terms. Wikipedia excerpts link to the source article and the CC BY-SA 4.0 licence.

Plugin code and the linked Navidrome Go PDK are distributed under [GPLv3](LICENSE). Dependency notices are included in the package.

## Reporting a match problem

Include your Navidrome and plugin versions, the artist’s MusicBrainz URL, the expected Deezer artist URL if known, and any relevant plugin diagnostics with credentials and private paths removed. [GitHub issues](https://github.com/szynszyling/navidrome-deezer-mbid/issues)
