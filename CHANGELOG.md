# Changelog

## 0.3.5

- Explain provider failures, skipped matches, cache use, and fallback choices in plain language. Navidrome still receives retry hints for temporary failures.
- Put installation first in the README and add a troubleshooting guide with examples from the plugin logs.

## 0.3.4

- Detect when the Navidrome WebAssembly runtime returns immediately from a timed wait. Keep request spacing and return control to the host without polling against a simulated clock.
- During local rate-limit contention, let a later configured artwork provider return an independently verified portrait. Keep the retry when no verified fallback is available.

## 0.3.3

- Reuse already verified Genius recording and channel matches when selecting biographies. English-first configurations can use these profiles before secondary Wikipedia languages without starting a new discovery lookup.
- If an exact lookup for a Wikidata-only Genius slug misses, allow the existing video-evidence path to establish the profile independently. Direct MusicBrainz links and numeric Genius IDs retain precedence.
- Preserve previously verified MusicBrainz and Wikidata identity snapshots for up to seven extra days during temporary provider failures. A confirmed removal still takes effect immediately.

## 0.3.2

- When English is the first biography preference and English Wikipedia has no verified introduction, try an explicitly linked Genius profile before lower-priority Wikipedia languages. Skip punctuation-only Genius descriptions.

## 0.3.1

- Prefer the Genius profile linked directly to an artist’s MusicBrainz record when Wikidata supplies a different profile. The plugin still verifies the exact linked Genius profile. Existing identity caches remain compatible.

## 0.3.0

- Unified MusicBrainz and Wikidata identity resolution. The plugin shares one Wikidata snapshot across fields, follows verified artist redirects, and rejects conflicting identifiers and unrelated backlinks.
- Added opt-out Wikimedia Commons artwork ahead of the configured profile providers. Eligible files are public domain or CC0. Wikidata-backed files require a sole matching subject in Commons structured data.
- Added configurable Wikipedia language preferences and preserved the default English → Japanese order. Wikipedia articles retain attribution and license links.
- Added shorter negative cache lifetimes, temporary recovery from previously verified provider results, per-identity request reservations, and safe optional diagnostics.
- Added optional MBID-keyed administrator overrides for supported portrait URLs and Deezer or Genius IDs. No overrides are shipped.
- Added mock regression coverage for ambiguous Japanese artist identities, illustrated portraits, group membership, malformed and expired results, artwork eligibility, and host retries.

The plugin ID, existing Genius configuration, and Genius/Deezer order setting remain compatible. The new manifest adds Commons and language-specific Wikipedia access. The resolver loads new identity data on demand and retains compatible older provider caches. No cache cleanup is required.

## 0.2.5

- Added the fallback that confirms a Genius artist against the exact music video in a MusicBrainz-linked YouTube channel feed.

## 0.2.4

- Extended exact Genius profile URL matching to featured and co-primary song credits.

## 0.2.3

- Added shared recording-video verification and caching of completed searches and song requests across retries. Added Genius biography excerpts. Removed bundled artist-specific metadata exceptions.

## 0.2.0

- Added Genius as a configurable artwork provider with a client access token and verified MusicBrainz/Wikidata relationships.
