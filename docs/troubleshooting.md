# Troubleshooting

[Back to the README](../README.md)

## The plugin is missing or never called

Check that the Navidrome plugin system is enabled, the package is named `deezer-mbid.ndp`, and **Deezer MBID** is enabled in the Plugins page. Confirm that `deezer-mbid` appears in the active `Agents` or `ND_AGENTS` setting and that external integrations are enabled. In Docker, changes to the service environment take effect when the service is recreated. [Navidrome plugin troubleshooting](https://www.navidrome.org/docs/usage/features/plugins/#troubleshooting)

## The artist has a missing or incorrect portrait

1. Check that the artist’s MusicBrainz ID identifies the person or group you expect. MusicBrainz Picard can show the ID in the file’s tags.
2. Open that artist on MusicBrainz and compare the linked provider profile with the artist’s credits. If the link identifies the right artist but the image on the provider’s page is wrong, report the image to that provider. If the relationship itself is wrong, correct it on MusicBrainz or Wikidata with a source that supports the edit.
3. Check Navidrome’s last artwork attempt before refreshing again. This shows whether the image came from a local file, an upload, or an external agent. It also shows whether another attempt is queued.

For Docker Compose, use this from the Compose directory. Replace `ARTIST_ID` with the Navidrome ID from the artist page URL, and change the service name if yours differs.

```sh
docker compose exec -T navidrome /app/navidrome artwork explain ar ARTIST_ID
```

This command reads the recorded attempt by default. **Refresh Metadata** clears the stored art and queues a new lookup, so the page can show a placeholder until the queue finishes. The CLI’s `artwork refresh` command queues only artwork. If a link was just corrected upstream, the plugin may still use the cached relationship until it expires. [Navidrome artwork CLI](https://www.navidrome.org/docs/usage/admin/cli/artwork/)

## The biography is short or in another language

The default Wikipedia preferences are English, then Japanese. The available languages depend on the artist’s verified article links. An eligible Genius biography is an excerpt of up to 25 words. Follow **Genius artist profile** for the complete text. To change the article order, edit **Wikipedia biography languages**, then select **Refresh Metadata** from the artist’s page. See [provider behavior](configuration.md#how-matching-works) for the Genius fallback rules.

## Read the plugin logs

Enable **Log artist resolution diagnostics** under **Plugins → Deezer MBID → Configure**. Refresh the artist once to reproduce the issue. Navidrome writes the messages to its server log. If you use Docker Compose, run this from the Compose directory.

```sh
docker compose logs --since 10m navidrome | grep -F deezer-mbid
```

Look for the artist’s `mbid` and the affected `field`, such as `artwork` or `biography`. [Navidrome plugin logging](https://www.navidrome.org/docs/usage/features/plugins/)

| Message | What to check |
| --- | --- |
| “Navidrome supplied no MusicBrainz artist ID” | Check the audio tags and confirm Navidrome has scanned them. |
| “Skipped conflicting artist links” | Check the provider relationships on MusicBrainz and its linked Wikidata item. |
| “Genius denied access” | Verify that you copied the client access token into the plugin settings. |
| “The next request slot is busy” | The plugin is pacing its own requests. A later enabled provider can supply a verified portrait. If none can, check the Navidrome artwork queue for the next retry. |
| “MusicBrainz is temporarily unavailable” with HTTP 503 | The upstream request failed. Check whether a retry is queued before refreshing the artist again. |
| “No verified provider supplied an artist portrait” | Check the artist’s provider links and whether those profiles have an eligible image. |
| “Selected a portrait from Deezer” | Compare the displayed photo with the photo on the linked Deezer profile. |

## Report an issue

Include your Navidrome and plugin versions, the artist’s **MusicBrainz URL**, the expected provider profile, and the relevant log lines or recorded artwork attempt. Plugin diagnostics omit tokens, request URLs, and raw provider errors. Review any surrounding server logs for private paths or credentials before sharing them. [GitHub issues](https://github.com/szynszyling/navidrome-deezer-mbid/issues)
