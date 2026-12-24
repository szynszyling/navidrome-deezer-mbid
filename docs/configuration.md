# Configuration

[Back to the README](../README.md)

## Navidrome settings

`Agents` in TOML and `ND_AGENTS` in Docker Compose control which metadata agents Navidrome tries. Use `deezer-mbid` alone if you want its verified matching rules to govern all external artist metadata. You can keep other agents for features like artist similarity. Put `deezer-mbid` first and review how the added agents handle empty results, since Navidrome may use their results when this plugin has none. Some agents can match by name. [Navidrome external metadata agents](https://www.navidrome.org/docs/usage/external-integrations/)

Navidrome controls where it looks for artist artwork. If local images come before `external` in `ArtistArtPriority`, Navidrome can use those files before asking the plugin. [Navidrome artwork resolution](https://www.navidrome.org/docs/usage/artwork/)

## Plugin settings

Open **Plugins → Deezer MBID → Configure**.

| Setting | What it controls |
| --- | --- |
| **Artist artwork providers** (`artworkProviders`) | Try Genius then Deezer, Deezer then Genius, or either provider alone. The default is Genius then Deezer. This setting also controls whether Genius is available for biographies and artist links. |
| **Use verified Wikimedia Commons portraits** (`commonsArtwork`) | Check Commons before the selected artwork providers. If the field is absent from stored settings, Commons is enabled for a two-provider order and disabled for a single-provider order. |
| **Genius client access token** (`geniusAccessToken`) | Enables Genius lookups when Genius is selected. Use the client access token from your Genius API client settings. |
| **Wikipedia biography languages** (`biographyLanguages`) | List up to eight language codes in preference order. The default is `["en", "ja"]`. |
| **Log artist resolution diagnostics** (`diagnostics`) | Write lookup decisions, cache use, and provider failures to Navidrome’s log. Disabled by default. |
| **Artist overrides** (`artistOverrides`) | Supply a portrait URL or a verified provider ID for a specific MusicBrainz artist ID. Leave the list empty for automatic matching. |

Example plugin settings. Enter your Genius token in the UI when you want to enable Genius.

```json
{
  "artworkProviders": "genius,deezer",
  "commonsArtwork": true,
  "biographyLanguages": ["en", "ja", "pl"],
  "diagnostics": false,
  "artistOverrides": []
}
```

To test a Genius token before saving it, run `python3 scripts/check_genius_token.py` from a checkout. The script hides the token while you type and sends it directly to the Genius API. [Genius API clients](https://genius.com/api-clients)

### Artist overrides

Each entry needs an `mbid` and at least one useful value from `geniusId`, `deezerId`, or `portraitUrl`. The two IDs are strings containing the provider’s numeric artist ID. A portrait URL takes priority over automatic artwork. It accepts HTTPS JPEG, PNG, or WebP images on supported Genius and Deezer CDNs. The URL must omit query parameters and fragments. Multiple overrides for the same normalized MBID are rejected. Set an override only once you’ve verified the provider identity.

## How matching works

The plugin starts with the artist MBID supplied by Navidrome. It follows verified MusicBrainz redirects and uses the artist’s provider links, plus evidence from the linked Wikidata item.

- **Deezer and YouTube.** The plugin reconciles MusicBrainz links with identifiers from Wikidata and skips a provider when those identifiers conflict. A Wikidata backlink to a different MBID rules out that item. If the item describes multiple MusicBrainz artists, the plugin uses direct MusicBrainz relationships for provider IDs. [Wikidata music identifiers](https://www.wikidata.org/wiki/Wikidata:WikiProject_Music/Identifiers)
- **Genius.** A direct MusicBrainz link takes priority over Wikidata. The plugin checks the linked profile against song credits. If the artist has no Genius reference or a Wikidata-only profile slug cannot be verified, it samples linked MusicBrainz recordings and then marked music videos from a single linked YouTube channel. The fallback requires the exact same video ID and a matching sole main artist credit. [Genius API](https://docs.genius.com/) · [MusicBrainz API](https://musicbrainz.org/doc/MusicBrainz_API)
- **Wikimedia Commons.** The plugin requires a linked JPEG, PNG, or WebP with suitable dimensions and machine-readable public-domain or CC0 status. Wikidata-backed images must identify the artist as their sole subject in Commons structured data. Illustrations and logos can qualify. Files requiring attribution are skipped because Navidrome’s artwork response has no attribution field. [Commons structured depicts](https://commons.wikimedia.org/wiki/Commons:Depicts) · [Commons reuse guidance](https://commons.wikimedia.org/wiki/Commons:Reuse) · [Navidrome metadata API](https://github.com/navidrome/navidrome/blob/v0.64.2/plugins/capabilities/metadata_agent.yaml)
- **Wikipedia.** The plugin uses linked articles and checks the article’s Wikidata item when available. With a direct article link alone it checks the returned title. Disambiguation pages are skipped. The excerpt includes links to the article and license.

When English is the first biography preference, the plugin tries English Wikipedia first. A linked or previously verified Genius profile can then supply an excerpt before the remaining Wikipedia languages. Genius descriptions come without a language label. The excerpt is capped at 25 words and links to the full biography.

Provider links verify the account the plugin looks up. An image from a correctly linked profile can still be wrong if the provider put the wrong photo on that profile. A verified official site can supply a profile link. The plugin uses YouTube as identity evidence and gets no portraits from video thumbnails or official site pages. Spotify, Apple Music, and Discogs are outside the artwork provider list.

Navidrome 0.64.2 can group artist tags that have the same display name. The plugin resolves the MBID Navidrome supplies for the resulting record. It cannot split that record into two artists. [Navidrome artist grouping issue](https://github.com/navidrome/navidrome/issues/3964)

## Cache and retries

Navidrome stores the artwork and metadata it displays. The plugin separately caches artist relationships and provider results. **Refresh Metadata** queues new artwork and refreshes the artist’s information through Navidrome, but it can still use the plugin’s cached provider links.

Artist relationships and Wikipedia excerpts usually stay current for seven days. Portraits, profiles, and most search results typically stay current for a day. Many confirmed misses expire after two hours. During a temporary outage, the plugin can reuse a previous verified result for up to seven extra days when one is available.

Navidrome schedules retries. The plugin spaces requests and honors provider retry instructions. During local contention, a later configured provider can supply a verified portrait. With no verified fallback, the lookup can be retried. [MusicBrainz API rate limits](https://musicbrainz.org/doc/MusicBrainz_API/Rate_Limiting)

The plugin requests HTTP access to MusicBrainz, the Deezer API, Genius, YouTube, Wikidata, Commons, and Wikipedia. Genius and YouTube requests are part of the optional Genius lookup. It also requests a key-value cache and private storage to coordinate rate limits. Navidrome downloads the returned artwork from the provider CDN. See the [manifest](../manifest.json) for the permission declarations.

## Upgrade and remove

To upgrade, back up your active plugin package and Navidrome configuration. Replace the package using the same `deezer-mbid.ndp` filename. Rescan or restart Navidrome, check that the plugin is enabled, and refresh a single artist to verify the upgrade. Keep the plugin’s cache and configuration. If upgrading from v0.2.5, the newer artist relationship cache fills on demand and compatible older entries remain usable.

To remove the plugin, disable it, restore your previous agent list, and remove `deezer-mbid.ndp` from the plugin folder. Rescan and apply the configuration change. Navidrome keeps its saved artwork and bios separately. Use **Refresh Metadata** on an artist to fetch metadata using the restored agent list.
