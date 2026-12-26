# Golden vectors

**The keys here are for tests only. Never use them in an installation.**

- `golden-<pair>.private.pem`: a private key file of each pair.
- `golden-<kind>.json`: one secret per kind, sealed with that key by the first
  version of this code (`sealed`), and its plaintext (`value`). Bytes are base64.

`TestGoldenVectors` opens them. If it fails, the code can no longer open secrets
that are already stored: fix the code, don't make new vectors.
