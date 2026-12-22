#!/usr/bin/env python3
"""Check a Genius client access token without saving it."""

import getpass
import http.client
import sys
import warnings


def main():
    try:
        with warnings.catch_warnings():
            warnings.simplefilter("error", getpass.GetPassWarning)
            token = getpass.getpass("Genius client access token: ").strip()
    except (getpass.GetPassWarning, EOFError, KeyboardInterrupt):
        print("Token entry cancelled. Run this in an interactive terminal.", file=sys.stderr)
        return 2

    if not token or not token.isascii() or not token.isprintable() or " " in token:
        print("Enter a Genius client access token without spaces.", file=sys.stderr)
        return 2

    connection = http.client.HTTPSConnection("api.genius.com", timeout=10)
    try:
        connection.request("GET", "/search?q=SAMURAI", headers={
            "Authorization": f"Bearer {token}",
            "Accept": "application/json",
        })
        status = connection.getresponse().status
    except (OSError, http.client.HTTPException):
        print("Could not reach Genius. Try again later.", file=sys.stderr)
        return 2
    finally:
        connection.close()

    if status == 200:
        print("Genius accepted the token.")
        return 0
    if status in (401, 403):
        print(f"Genius denied access (HTTP {status}). Check that you copied the client access token.", file=sys.stderr)
        return 1
    if status == 429:
        print("Genius asked the checker to slow down (HTTP 429). Try again later.", file=sys.stderr)
    elif status == 503:
        print("Genius is temporarily unavailable (HTTP 503). Try again later.", file=sys.stderr)
    else:
        print(f"Genius returned HTTP {status}. Token could not be verified.", file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main())
