# Deezer MBID for Navidrome

`deezer-mbid` looks up artist artwork and biographies in Navidrome using the MusicBrainz artist ID in your tags. That ID lets it distinguish artists with the same name, including the Japanese singer Eve and the US rapper Eve. [Japanese Eve on MusicBrainz](https://musicbrainz.org/artist/66bdd1c9-d1c5-40b7-a487-5061fffbd87d) · [US rapper Eve on MusicBrainz](https://musicbrainz.org/artist/1ac10f5e-2079-4435-b78f-dda6ecdeba15)

| Metadata | Source |
| --- | --- |
| Artist artwork | An eligible Wikimedia Commons portrait, followed by Genius and Deezer in the configured order. |
| Artist page | A linked Deezer profile, then a verified Genius profile, then a unique official website. |
| Top songs | Deezer’s top tracks for that artist ID. Navidrome maps the results to local tracks credited to the requested library artist. |
| Biography | Wikipedia in your chosen language order, with a short Genius excerpt as a fallback. When English is first, a verified Genius profile can supply the excerpt before other Wikipedia languages. Genius does not label the language of its descriptions. |

MBID is short for MusicBrainz ID. MusicBrainz Picard can write artist and album-artist MBIDs into your tags. If the plugin cannot verify a match, it leaves that field blank. Deezer and Wikipedia work without credentials. [Navidrome artwork resolution](https://www.navidrome.org/docs/usage/artwork/)

## Install on Navidrome 0.64.2

1. Download `deezer-mbid.ndp` and `SHA256SUMS` from the [release](https://github.com/szynszyling/navidrome-deezer-mbid/releases), or build the package locally. For a downloaded package, run `sha256sum -c SHA256SUMS` in the download directory.
2. Save a copy of the active Navidrome configuration. For Docker Compose, include the Compose file and any overlays or environment file that supplies `ND_AGENTS`.
3. Copy `deezer-mbid.ndp` to `<DataFolder>/plugins`, or to your configured `Plugins.Folder`. The standard Docker data mount places this at `/data/plugins` inside the container.
4. Enable plugins if needed, rescan in the **Plugins** admin screen, and enable **Deezer MBID**. When using the CLI, verify the plugin is enabled after the server reloads.
5. For strict matching, set `Agents = "deezer-mbid"` in TOML or `ND_AGENTS: "deezer-mbid"` in the Compose service environment. Navidrome tries further agents for missing fields. Built-in `deezer` ranks same-name candidates by popularity and `lastfm` can infer an MBID from a name, so exclude both for strict operation. Applying an environment change requires recreating the Navidrome service.
6. To refresh existing artwork, biography and profile link for a single artist, use **Refresh Metadata** from the artist’s context menu. The CLI’s `artwork refresh` command queues only the artwork. New lookups use the configured agent automatically. Existing local artist image files retain the order specified by `ArtistArtPriority`.

[Plugin installation](https://www.navidrome.org/docs/usage/features/plugins/), [Plugin CLI](https://www.navidrome.org/docs/usage/admin/cli/plugin/), [Upstream Deezer disambiguation change](https://github.com/navidrome/navidrome/pull/5808)

To remove the plugin, disable it in Navidrome, restore the previous agent configuration, and remove `deezer-mbid.ndp` from the plugin folder. Rescan the plugin folder and apply the configuration change. To remove retained plugin state as well, remove the `deezer-mbid/` plugin data directory after disabling it. Navidrome keeps its own metadata and artwork cache independently. A targeted **Refresh Metadata** will fetch current artwork with the restored configuration.

## Artwork providers

Open **Plugins → Deezer MBID → Configure**. When enabled, Wikimedia Commons is checked first. By default, the plugin then tries **Genius, then Deezer**. A single-provider configuration uses that provider and adds Commons only if you explicitly enable it.

The next configured provider can supply a verified portrait if the first has no usable image, rejects the Genius token, or is waiting for a request slot. With no verified fallback, Navidrome can retry. If a provider asks the plugin to slow down, the plugin honors its retry interval.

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

Wikipedia uses article links from MusicBrainz and linked Wikidata items. Wikipedia excerpts include the article and license links. A Genius biography shows up to 25 words and links to the full description on Genius.

Optional overrides are local administrator assertions. A validated `deezerId` or `geniusId` supersedes automatic identifiers for that provider on the specified MBID. A `portraitUrl` takes priority over automatic artwork and accepts HTTPS JPG, PNG, or WebP portrait URLs from the supported Genius and Deezer CDNs. Duplicate overrides for a single normalized MBID are rejected. The project ships without artist overrides.

## Navidrome's artist grouping

Navidrome 0.64.2 groups identical artist display names into a single library record. If two artists with the same tag name are in your library, the server supplies the plugin with only the MBID on the combined record. The plugin can disambiguate external catalogs for a supplied MBID. Separate library records require support in Navidrome’s scanner. The upstream draft for `PID.Artist` proposes `musicbrainz_artistid|name` for that use case. [Artist grouping issue](https://github.com/navidrome/navidrome/issues/3964), [Draft scanner change](https://github.com/navidrome/navidrome/pull/5527)

## Cache and rate limits

The persistent KV store separates identity snapshots, provider results, and Wikipedia articles. Positive identities and articles typically last seven days. Portraits, profiles, and most search intermediates last one day. Confirmed misses in the new paths typically expire after two hours. Verified identities, portraits, profiles, top tracks, and biography entries have a bounded previous-result slot that can serve during transient failures for up to seven additional days. Existing identity entries gain this protection as they refresh. Provider and subject checks still apply before using cached results.

Navidrome owns retries. The plugin honors `Retry-After`, persists short per-provider cooldowns, and reuses completed requests. The private WebAssembly storage mount coordinates rate limits and prevents duplicate in-flight MusicBrainz and Wikidata identity loads for the same key. Other concurrent cache misses may still repeat work. The runtime has no independent refresh loop. [MusicBrainz API policy](https://musicbrainz.org/doc/MusicBrainz_API/Rate_Limiting)

The sandbox uses `musicbrainz.org`, `api.deezer.com`, `api.genius.com` and `www.youtube.com` when Genius is configured, `www.wikidata.org`, `commons.wikimedia.org`, and the selected `*.wikipedia.org` editions. Navidrome downloads artwork from the provider CDN using the URLs returned by the plugin.

### Upgrade from v0.2.5

Back up the active package and Navidrome configuration. Replace the package using the same `deezer-mbid.ndp` filename, rescan or restart Navidrome, and verify that the plugin is enabled. Keep the existing Genius token and provider order. Disable **Use verified Wikimedia Commons portraits** if you prefer the previous artwork sources.

Keep the plugin data directory and Navidrome’s caches. The new MusicBrainz identity keys and shared Wikidata snapshots fill on demand. Prior raw identity records did not distinguish missing identifiers from conflicts, so the new resolver retrieves these relationships afresh. Compatible Deezer, Genius, and intermediate caches remain available. Unexpired Wikipedia entries from older versions are reused when their recorded source matches the requested language and current article. New entries are keyed by identity, language, and article. To verify an upgrade, refresh one artist from the signed-in Navidrome UI.

### Provider and runtime boundaries

- Commons files with an attribution obligation are skipped because Navidrome’s artwork response carries a URL and size only. Commons images influenced by weak category or text matches, album cover art, and unrelated group depictions are not used. [Navidrome metadata API](https://github.com/navidrome/navidrome/blob/v0.64.2/plugins/capabilities/metadata_agent.yaml)
- Spotify (`P1902`), Apple Music (`P2850`), and Discogs (`P1953`) have structured artist IDs. Spotify requires branding and a link back with artist images, Apple Music’s catalog API requires a signed developer token, and Discogs has item-specific image-use terms. These providers are outside the current image chain. [Spotify artwork policy](https://developer.spotify.com/documentation/web-api/reference/get-an-artist), [Apple Music tokens](https://developer.apple.com/documentation/applemusicapi/generating-developer-tokens), [Discogs API terms](https://support.discogs.com/hc/en-us/articles/360009334593-API-Terms-of-Use)
- The public YouTube feed is identity evidence. Channel avatars require a separate supported API integration, and video thumbnails often represent a release, video scene, or collaborator. Neither is used as an artist portrait. Official sites provide verified links and are never scraped. [YouTube API access](https://developers.google.com/youtube/data/guides/authentication), [YouTube channel resources](https://developers.google.com/youtube/data/reference/rest/v3/channels)

Plugin code and the linked Navidrome Go PDK are distributed under [GPLv3](LICENSE). Dependency notices are included in the package.

## Troubleshooting

1. In **Plugins → Deezer MBID → Configure**, enable **Log artist resolution diagnostics**.
2. Open the affected artist and choose **Refresh Metadata** once. Navidrome may show a placeholder while it queues new artwork. The plugin can still use its cached provider links. If a link was just corrected upstream, the lookup may need to wait for the plugin’s cached artist record to expire. The CLI’s `artwork refresh` command refreshes artwork only.
3. Read Navidrome’s logs. From the directory with your Compose file, run the following command and substitute your service name if it differs.

   ```sh
   docker compose logs --since 10m navidrome | grep -F deezer-mbid
   ```

Look for the artist’s `mbid` and the affected `field`, such as `artwork` or `biography`. The plugin includes provider names, HTTP status codes when a provider responds, and the source it selected. Plugin diagnostics exclude access tokens, request URLs, and raw provider error text. [Navidrome plugin logging](https://www.navidrome.org/docs/usage/features/plugins/)

To see which source supplied the current portrait or when a retry is due, run `navidrome artwork explain ar ARTIST_ID` with the artist’s Navidrome ID from the artist page URL. In Docker, run it inside the Navidrome service. By default, the command reads the last attempt without contacting any provider. [Navidrome artwork CLI](https://www.navidrome.org/docs/usage/admin/cli/artwork/#artwork-explain)

| What the log says | What it means |
| --- | --- |
| Navidrome supplied no MusicBrainz artist ID. | Check that the artist tags contain a MusicBrainz artist ID and that Navidrome has scanned them. |
| Skipped conflicting artist links. | The artist record points to different profiles for the same provider. Check the relationships on the MusicBrainz artist page. |
| Genius denied access. | Check your Genius client access token in the plugin settings. |
| The next request slot is busy. | The plugin is pacing its own requests. An available verified fallback can provide the portrait. |
| MusicBrainz is temporarily unavailable. HTTP 503. | MusicBrainz could not serve the lookup. Navidrome schedules artwork retries, and a previous verified result may be available. |
| No verified provider supplied an artist portrait. | The lookup finished without eligible artwork. Check the artist’s provider links first. |
| Selected a portrait from Deezer. | The plugin used the linked Deezer profile. If its portrait is wrong, compare it with the image on that profile. |

If you report a problem, include your Navidrome and plugin versions, the artist’s MusicBrainz URL, the expected provider profile, and the relevant log lines. Remove private paths and credentials from any surrounding server logs. [GitHub issues](https://github.com/szynszyling/navidrome-deezer-mbid/issues)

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
