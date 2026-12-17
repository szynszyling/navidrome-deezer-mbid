# Deezer MBID for Navidrome

`deezer-mbid` is an artist metadata agent for MusicBrainz-tagged libraries. For example, Japanese Eve’s MusicBrainz artist ID `66bdd1c9-d1c5-40b7-a487-5061fffbd87d` leads to Deezer artist `69128312`. The US rapper’s separate MusicBrainz artist ID leads to Deezer artist `837`. [Japanese Eve on MusicBrainz](https://musicbrainz.org/artist/66bdd1c9-d1c5-40b7-a487-5061fffbd87d), [US rapper Eve on MusicBrainz](https://musicbrainz.org/artist/1ac10f5e-2079-4435-b78f-dda6ecdeba15)

| Metadata | Source |
| --- | --- |
| Artist artwork | An eligible Wikimedia Commons portrait, followed by Genius and Deezer in the configured order. |
| Artist page | A linked Deezer profile, then a verified Genius profile, then a unique official website. |
| Top songs | Deezer’s top tracks for that artist ID. Navidrome maps the results to local tracks credited to the requested library artist. |
| Biography | Wikipedia in the configured language order, with an excerpt from Genius as a fallback. When English is first, a linked Genius profile or an already verified Genius video match can supply an excerpt before other Wikipedia languages. Genius descriptions do not carry a language label. |

Each lookup starts with the artist MBID Navidrome supplies. Missing, invalid, or conflicting identification yields an empty result for the affected field. Both artist and album-artist MBIDs can come from tags written by MusicBrainz Picard. Deezer and Wikipedia work without credentials. Navidrome downloads artwork from the image URL returned by the plugin. [Artwork resolution](https://www.navidrome.org/docs/usage/artwork/)

## Artwork providers

Open **Plugins → Deezer MBID → Configure** in Navidrome. Commons is independently switchable and takes precedence when enabled. The default profile-provider order is **Genius, then Deezer**. An existing single-provider configuration keeps using only that provider until Commons is explicitly enabled. Genius requires a client access token. A confirmed absence, permanent credential rejection, or local rate-limit contention lets the next configured provider supply independently verified artwork. A local stall requests a Navidrome retry if no verified fallback is available. Remote throttling still honors the provider’s retry interval.

Generate a client access token in your Genius account and enter it in the plugin's **Genius client access token** field. Navidrome stores the token with the plugin configuration. Keep it out of issue reports and configuration exports. [Genius API clients](https://genius.com/api-clients)

To check a token before saving it in Navidrome, run `python3 scripts/check_genius_token.py` from the repository. The terminal hides the token while you paste it, and the script sends it directly to the Genius API over HTTPS.

### Identity and fallback order

- MusicBrainz supplies the canonical artist record. The plugin follows validated MusicBrainz artist redirects and explicit Wikidata entity redirects. One cached Wikidata response supplies identifiers, portraits, and Wikipedia sitelinks across metadata fields.
- The resolver reconciles active MusicBrainz and linked Wikidata identifiers for Deezer (`P2722`) and YouTube (`P2397`), rejecting conflicting IDs. For Genius, a direct MusicBrainz profile link takes priority, and Wikidata (`P2373`/`P6351`) supplies the profile when MusicBrainz has no Genius reference. Conflicting direct Genius links remain unresolved. A Wikidata backlink to a different MBID disqualifies that entity. When a linked item has several MBIDs, provider identifiers stay scoped to the direct MusicBrainz relationships.
- Commons accepts a unique linked MusicBrainz file or Wikidata image (`P18`). When a Wikidata subject is available, the file must identify that subject as its sole structured depicts (`P180`) claim. The image must be a suitably sized JPEG, PNG, or WebP with machine-readable public-domain or CC0 status. Illustrations and logos are eligible. [Commons image metadata](https://www.mediawiki.org/wiki/API:Imageinfo), [Commons depicts statements](https://commons.wikimedia.org/wiki/Commons:Depicts), [Commons reuse guidance](https://commons.wikimedia.org/wiki/Commons:Reuse)
- Genius checks the exact linked artist URL against main, co-primary, and featured credits. If the artist lacks a Genius link or a Wikidata-only profile slug cannot be verified, the plugin samples MusicBrainz recordings, then marked music videos from a uniquely linked YouTube channel. These paths require the exact same video ID and a sole main artist credit consistent with the identified artist. [Genius API](https://docs.genius.com/), [MusicBrainz API](https://musicbrainz.org/doc/MusicBrainz_API), [Wikidata music identifiers](https://www.wikidata.org/wiki/Wikidata:WikiProject_Music/Identifiers)

The plugin verifies the provider profile's identity. Artwork comes from that profile, so its accuracy depends on the provider's catalog.

### Configuration example

These are plugin configuration fields. The artist and provider IDs in the override example are illustrative. Leave `artistOverrides` empty for automatic resolution.

```json
{
  "artworkProviders": "genius,deezer",
  "commonsArtwork": true,
  "biographyLanguages": ["en", "ja", "pl"],
  "diagnostics": false,
  "artistOverrides": [
    { "mbid": "11111111-2222-4333-8444-555555555555", "deezerId": "12345" }
  ]
}
```

Wikipedia uses the linked Wikidata sitelinks or explicit MusicBrainz article links. The plugin checks the article’s Wikidata item when available and tries the requested languages in order. With an explicit article link alone it requires the returned title to match and rejects disambiguation pages. Wikipedia excerpts carry article and license links. Genius excerpts link to the verified profile.

Optional overrides are local administrator assertions. A validated `deezerId` or `geniusId` supersedes automatic identifiers for that provider on the specified MBID. A `portraitUrl` takes priority over automatic artwork and accepts HTTPS JPG, PNG, or WebP portrait URLs from the supported Genius and Deezer CDNs. Duplicate overrides for a single normalized MBID are rejected. The project ships without artist overrides.

## Build and test

Install Go **1.26.4**, TinyGo **0.45.0**, Python 3, and Make. Put both compilers on `PATH`. The Go module pins the official Navidrome Go PDK to the exact commit used by Navidrome **0.64.2**. [Go PDK at v0.64.2](https://github.com/navidrome/navidrome/tree/v0.64.2/plugins/pdk/go), [TinyGo 0.45.0](https://github.com/tinygo-org/tinygo/releases/tag/v0.45.0)

```sh
make test
make build
sha256sum dist/deezer-mbid.ndp
```

The build produces `dist/deezer-mbid.ndp`, with stable archive timestamps and entry order. Keep the filename so Navidrome registers the agent ID as `deezer-mbid`.

The regression suite uses mocked provider responses and runs without network access. The optional live smoke test requires Docker, FFmpeg, working outbound access to the APIs below, and a locally available Navidrome image. It starts containers using temporary data directories and a loopback-only random port. All audio fixtures are generated silence.

```sh
docker pull deluan/navidrome:0.64.2
python3 scripts/smoke.py --image deluan/navidrome:0.64.2
```

Use `python3 scripts/smoke.py --offline` to exercise the WebAssembly package, configuration schema, and diagnostics with a Japanese fixture that has no MBID. This mode uses FFmpeg from the Navidrome image and checks that the plugin returns empty metadata without contacting a provider.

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

The persistent KV store separates identity snapshots, provider results, and Wikipedia articles. Positive identities and articles typically last seven days. Portraits, profiles, and most search intermediates last one day. Confirmed misses in the new paths typically expire after two hours. Verified identities, portraits, profiles, top tracks, and biography entries have a bounded previous-result slot that can serve during transient failures for up to seven additional days. Existing identity entries gain this protection as they refresh. Provider and subject checks still apply before using cached results.

Navidrome owns retries. The plugin honors `Retry-After`, persists short per-provider cooldowns, and reuses completed requests. The private WebAssembly storage mount coordinates rate limits and prevents duplicate in-flight MusicBrainz and Wikidata identity loads for the same key. Other concurrent cache misses may still repeat work. The runtime has no independent refresh loop. [MusicBrainz API policy](https://musicbrainz.org/doc/MusicBrainz_API/Rate_Limiting)

Set `diagnostics` to `true` for concise Navidrome info logs with the artist MBID, provider, resolved IDs, cache outcome, request duration, and failure classification. These messages omit credentials, full request URLs, and raw provider errors.

The sandbox uses `musicbrainz.org`, `api.deezer.com`, `api.genius.com` and `www.youtube.com` when Genius is configured, `www.wikidata.org`, `commons.wikimedia.org`, and the selected `*.wikipedia.org` editions. Navidrome downloads artwork from the provider CDN using the URLs returned by the plugin.

### Upgrade from v0.2.5

Back up the active package and Navidrome configuration. Replace the package using the same `deezer-mbid.ndp` filename, rescan or restart Navidrome, and verify that the plugin is enabled. Keep the existing Genius token and provider order. Disable **Use verified Wikimedia Commons portraits** if you prefer the previous artwork sources.

Keep the plugin data directory and Navidrome’s caches. The new MusicBrainz identity keys and shared Wikidata snapshots fill on demand. Prior raw identity records did not distinguish missing identifiers from conflicts, so the new resolver retrieves these relationships afresh. Compatible Deezer, Genius, and intermediate caches remain available. Unexpired Wikipedia entries from older versions are reused when their recorded source matches the requested language and current article. New entries are keyed by identity, language, and article. To verify an upgrade, refresh one artist from the signed-in Navidrome UI.

### Provider and runtime boundaries

- Commons files with an attribution obligation are skipped because Navidrome’s artwork response carries a URL and size only. Commons images influenced by weak category or text matches, album cover art, and unrelated group depictions are not used. [Navidrome metadata API](https://github.com/navidrome/navidrome/blob/v0.64.2/plugins/capabilities/metadata_agent.yaml)
- Spotify (`P1902`), Apple Music (`P2850`), and Discogs (`P1953`) have structured artist IDs. Spotify requires branding and a link back with artist images, Apple Music’s catalog API requires a signed developer token, and Discogs has item-specific image-use terms. These providers are outside the current image chain. [Spotify artwork policy](https://developer.spotify.com/documentation/web-api/reference/get-an-artist), [Apple Music tokens](https://developer.apple.com/documentation/applemusicapi/generating-developer-tokens), [Discogs API terms](https://support.discogs.com/hc/en-us/articles/360009334593-API-Terms-of-Use)
- The public YouTube feed is identity evidence. Channel avatars require a separate supported API integration, and video thumbnails often represent a release, video scene, or collaborator. Neither is used as an artist portrait. Official sites provide verified links and are never scraped. [YouTube API access](https://developers.google.com/youtube/data/guides/authentication), [YouTube channel resources](https://developers.google.com/youtube/data/reference/rest/v3/channels)

Plugin code and the linked Navidrome Go PDK are distributed under [GPLv3](LICENSE). Dependency notices are included in the package.

## Reporting a match problem

Include your Navidrome and plugin versions, the artist’s MusicBrainz URL, the expected Deezer artist URL if known, and any relevant plugin diagnostics with credentials and private paths removed. [GitHub issues](https://github.com/szynszyling/navidrome-deezer-mbid/issues)
