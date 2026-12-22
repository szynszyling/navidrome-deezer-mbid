"""Live smoke test against an isolated Navidrome container and synthetic FLACs."""

import argparse
import hashlib
import json
import os
import secrets
import shutil
import sqlite3
import subprocess
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

JAPANESE_EVE = "66bdd1c9-d1c5-40b7-a487-5061fffbd87d"
AMERICAN_EVE = "1ac10f5e-2079-4435-b78f-dda6ecdeba15"


def run(*args, capture=True):
    return subprocess.run(
        args, check=True, text=True, capture_output=capture, timeout=90
    ).stdout


def container_logs(name):
    result = subprocess.run(("docker", "logs", name), text=True, capture_output=True, timeout=10)
    return result.stdout + result.stderr


def wait_for(check, description, timeout=120):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        try:
            if result := check():
                return result
        except (OSError, TimeoutError):
            pass
        time.sleep(2)
    raise RuntimeError(f"Timed out waiting for {description}")


def track(root, album, artist, title, duration, mbid="", ffmpeg_image=None):
    tracks = root / album
    tracks.mkdir(parents=True)
    tags = ["artist=" + artist, "album_artist=" + artist, "album=" + album, "title=" + title]
    if mbid:
        tags.extend(["MUSICBRAINZ_ARTISTID=" + mbid, "MUSICBRAINZ_ALBUMARTISTID=" + mbid])
    args = [argument for tag in tags for argument in ("-metadata", tag)]
    encoding = ("-v", "error", "-f", "lavfi", "-i", "anullsrc=r=8000:cl=mono", "-t", str(duration), *args)
    if ffmpeg_image:
        run("docker", "run", "--rm", "--network", "none", "--pull", "never",
            "--user", f"{os.getuid()}:{os.getgid()}", "--volume", f"{tracks}:/fixture",
            "--entrypoint", "ffmpeg", ffmpeg_image, *encoding, "/fixture/01.flac")
    else:
        run("ffmpeg", *encoding, str(tracks / "01.flac"))


def smoke(root, image, package, offline=False):
    data = root / "data"
    music = root / "music"
    plugins = data / "plugins"
    plugins.mkdir(parents=True)
    artifact = plugins / "deezer-mbid.ndp"
    shutil.copyfile(package, artifact)
    if not offline:
        track(music, "Japanese fixture", "Eve", "Kaikai Kitan", 219, JAPANESE_EVE)
        track(music, "American fixture", "Eve (US test fixture)", "Tambourine", 193, AMERICAN_EVE)
    untagged_artist = "未識別のアーティスト"
    track(music, "Untagged fixture", untagged_artist, "Silent", 1, ffmpeg_image=image if offline else None)
    name = ""
    password = secrets.token_urlsafe(24)
    auth = {"u": "smoke", "c": "deezer-mbid-smoke", "v": "1.16.1", "f": "json"}
    salt = secrets.token_hex(12)
    auth.update(s=salt, t=hashlib.md5((password + salt).encode()).hexdigest())

    def start():
        nonlocal name
        name = "deezer-mbid-smoke-" + secrets.token_hex(4)
        run("docker", "run", "--rm", "-d", "--name", name,
            "--pull", "never", "--user", f"{os.getuid()}:{os.getgid()}", "--publish", "127.0.0.1::4533",
            "--volume", f"{data}:/data", "--volume", f"{music}:/music:ro",
            "--env", "ND_AGENTS=deezer-mbid", "--env", "ND_PLUGINS_ENABLED=true",
            "--env", "ND_TELEMETRY_ENABLED=false",
            "--env", "ND_ARTISTARTPRIORITY=external",
            "--env", "ND_LOGLEVEL=trace", image)
        return "http://" + run("docker", "port", name, "4533/tcp").strip()

    def cli(*args):
        return run("docker", "exec", name, "/app/navidrome", *args)

    def json_request(path, body=None, token=None):
        headers = {"Content-Type": "application/json"}
        if token:
            headers["X-ND-Authorization"] = f"Bearer {token}"
        req = urllib.request.Request(
            base + path, data=None if body is None else json.dumps(body).encode(),
            headers=headers,
        )
        with urllib.request.urlopen(req, timeout=10) as response:
            payload = response.read()
            return json.loads(payload) if payload else None

    def rest(method, **params):
        query = urllib.parse.urlencode({**auth, **params})
        return json_request(f"/rest/{method}.view?{query}")["subsonic-response"]

    def wait_for_server():
        wait_for(lambda: rest("ping"), "Navidrome HTTP")

    def fixture_artists():
        artists = rest("getArtists").get("artists", {})
        result = {(a.get("musicBrainzId") or a["name"]): a["id"]
                  for index in artists.get("index", []) for a in index["artist"]}
        expected = {untagged_artist} if offline else {JAPANESE_EVE, AMERICAN_EVE, untagged_artist}
        if expected <= result.keys():
            return result
        return None

    def info(artist_id):
        return rest("getArtistInfo2", id=artist_id).get("artistInfo2", {})

    try:
        base = start()
        wait_for_server()
        json_request("/auth/createAdmin", {"username": "smoke", "password": password})
        print(cli("--version").strip(), flush=True)
        cli("plugin", "validate", "/data/plugins/deezer-mbid.ndp")
        cli("plugin", "rescan")
        if offline:
            config = json.dumps({"biographyLanguages": ["en", "ja", "pl"], "diagnostics": True})
            cli("plugin", "edit", "deezer-mbid", "--config", config)
        cli("plugin", "enable", "deezer-mbid")
        # CLI updates the isolated database. Boot again to load the enabled plugin.
        run("docker", "stop", name)
        base = start()
        wait_for_server()
        artists = wait_for(fixture_artists, "fixture artists")
        untagged = info(artists[untagged_artist])
        assert all(not untagged.get(key) for key in ("musicBrainzId", "lastFmUrl", "biography"))
        if offline:
            log = container_logs(name)
            calls = [line for line in log.splitlines() if "plugin=deezer-mbid" in line]
            assert any('msg="Plugin call succeeded"' in line and "function=nd_get_artist_biography" in line
                       for line in calls), "The WASM biography function did not complete"
            assert all('msg="HTTP request"' not in line for line in calls), "Untagged artist reached a provider"
            assert any("Navidrome supplied no MusicBrainz artist ID" in line for line in calls), "Plugin diagnostics did not reach Navidrome"
            print("The plugin ran under Navidrome and declined a Japanese artist without an MBID before any HTTP request.", flush=True)
            return
        print("Scanner preserved the MBIDs of both fixture records and kept the untagged artist.", flush=True)

        def verify_eve(mbid, deezer_id):
            def check():
                result = info(artists[mbid])
                if result.get("lastFmUrl") == f"https://www.deezer.com/artist/{deezer_id}" and result.get("largeImageUrl") and result.get("biography"):
                    return result
                return None
            return wait_for(check, f"artwork, link and bio for Deezer artist {deezer_id}")

        with ThreadPoolExecutor(max_workers=2) as pool:
            japanese_future = pool.submit(verify_eve, JAPANESE_EVE, 69128312)
            american_future = pool.submit(verify_eve, AMERICAN_EVE, 837)
            japanese = japanese_future.result()
            american = american_future.result()
        with sqlite3.connect(f"file:{data / 'navidrome.db'}?mode=ro", uri=True) as db:
            pictures = dict(db.execute(
                "SELECT mbz_artist_id, large_image_url FROM artist WHERE mbz_artist_id IN (?, ?)",
                (JAPANESE_EVE, AMERICAN_EVE),
            ))
        assert len(pictures) == 2 and pictures[JAPANESE_EVE] != pictures[AMERICAN_EVE]
        assert all("/images/artist/" in image and "/images/artist//" not in image for image in pictures.values())
        assert "Japanese" in japanese["biography"]
        assert "rapper" in american["biography"]
        def verify_japanese_cover():
            with sqlite3.connect(f"file:{data / 'navidrome.db'}?mode=ro", uri=True) as db:
                status = db.execute(
                    "SELECT source, hash, trace FROM item_artwork WHERE item_kind='ar' AND item_id=?",
                    (artists[JAPANESE_EVE],),
                ).fetchone()
            if not status or status[0] != "external:deezer-mbid" or not status[1]:
                return False
            assert pictures[JAPANESE_EVE] in status[2]
            jp_cover = urllib.parse.urlencode({**auth, "id": "ar-" + artists[JAPANESE_EVE]})
            with urllib.request.urlopen(base+"/rest/getCoverArt.view?"+jp_cover, timeout=15) as cover:
                return cover.headers.get_content_type().startswith("image/") and len(cover.read()) > 1024

        wait_for(verify_japanese_cover, "the fetched Japanese Eve artwork to be served")
        print("Both Eve profiles resolved to distinct Deezer images and biographies.", flush=True)

        # Seed the scratch database to simulate artwork and metadata cached by the old agent.
        with sqlite3.connect(data / "navidrome.db") as db:
            db.execute(
                "UPDATE artist SET biography=?, external_url=?, large_image_url=? WHERE id=?",
                ("Stale biography test marker", "https://www.deezer.com/artist/837",
                 pictures[AMERICAN_EVE], artists[JAPANESE_EVE]),
            )
        assert info(artists[JAPANESE_EVE])["biography"] == "Stale biography test marker"
        token = json_request("/auth/login", {"username": "smoke", "password": password})["token"]
        json_request(f"/api/metadata/ar/{artists[JAPANESE_EVE]}/refresh", {}, token=token)
        refreshed = verify_eve(JAPANESE_EVE, 69128312)
        assert "Japanese" in refreshed["biography"]
        print("The authenticated metadata refresh replaced a stale artist biography and link.", flush=True)

        def top_song():
            songs = rest("getTopSongs", id=artists[JAPANESE_EVE], count=10).get("topSongs", {})
            return [song for song in songs.get("song", []) if song["title"] == "Kaikai Kitan"]
        wait_for(top_song, "Kaikai Kitan in the Japanese Eve top songs")
        assert "https://api.deezer.com/artist/69128312/top?limit=50" in container_logs(name)
        print("Untagged artist received no external metadata. Top songs matched the tagged fixture.", flush=True)

        run("docker", "stop", name)
        base = start()
        wait_for_server()
        assert top_song()
        log = container_logs(name)
        assert "/top?limit=50" not in log, "top tracks cache was refetched after restart"
        print("Plugin top tracks cache survived the server restart.", flush=True)

        cli("plugin", "disable", "deezer-mbid")
        artifact.unlink()
        cli("plugin", "rescan")
        assert "deezer-mbid" not in cli("plugin", "list")
        print("Plugin disabled and package removed; rescan confirmed removal.", flush=True)
    except Exception as error:
        if isinstance(error, subprocess.CalledProcessError) and error.stderr:
            print(error.stderr)
        details = [line for line in container_logs(name).splitlines()
                   if 'plugin=deezer-mbid' in line or "level=fatal" in line]
        for line in details[-35:]:
            print(line[:800])
        raise
    finally:
        subprocess.run(("docker", "stop", name), text=True, capture_output=True, timeout=20)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--image", default="deluan/navidrome:0.64.2")
    parser.add_argument("--package", type=Path, default=Path("dist/deezer-mbid.ndp"))
    parser.add_argument("--offline", action="store_true", help="Exercise Wasm with a Japanese fixture that has no MBID")
    options = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="deezer-mbid-smoke-") as directory:
        smoke(Path(directory), options.image, options.package, options.offline)
