# 25. macOS releases signed with a Developer ID, on the maintainer's Mac

Date: 2026-12-28

## Status

Accepted

Amends ADR 0021, which left the macOS binaries ad-hoc signed and had CI build
what it published.

## Context

macOS ties the permission to type for the CN001 (ADR 0017) to a binary's code
signature. An ad-hoc signature identifies one exact build, so every update lost
the permission, and left an entry in System Settings that looked switched on
and matched nothing.

A Developer ID signature is matched by its identifier and team instead, which
stay the same from one release to the next. But it includes a timestamp from
Apple and needs a private key, so nobody else can reproduce it, and ADR 0021
rests on CI reproducing the committed sums before it publishes.

## Decision

- **Both macOS binaries are signed** with a Developer ID Application
  certificate, the fixed identifier `dev.herdrkeys`, the hardened runtime and a
  secure timestamp. No entitlements are needed. Changing the identifier or the
  team would lose the permission once more.
- **Signing happens on the maintainer's Mac**, by `go run ./tools/release
  -sign`, before the sums are committed. `checksums.txt` still lists exactly the
  bytes people download.
- **The signed binaries reach CI in a draft release.** On the tag, CI checks
  them against `checksums.txt`, builds the source itself, and compares the two
  with signatures removed. It publishes only if both agree. Windows binaries
  must still match byte for byte.

## Considered Options

- **Sign in CI, and publish sums made there.** 0.3.1's `update` checks a
  download against the sums in the tagged commit, which would be of the unsigned
  binaries, so it would refuse the signed ones. It would also put the private
  key in a public repository's secrets.
- **Notarize as well.** The permission does not depend on it. Gatekeeper asks
  for it on files a browser downloaded, which the one-line install and `update`
  are not. It can be added later, though a bare binary cannot have the ticket
  stapled to it.

## Consequences

- The permission has to be given once more, for the first signed release, and
  then survives updates.
- A macOS release can be cut only from a Mac holding the certificate.
- The certificate's owner is named in every macOS binary.
- CI does not check who signed a binary, only that the program under the
  signature is this source and the file is the one whose sum was committed.
  `-sign` checks the signature before it writes the sums.
- When the certificate expires, signatures already made stay valid because they
  are timestamped. A new one from the same team keeps the permission.
