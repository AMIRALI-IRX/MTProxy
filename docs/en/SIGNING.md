# Package integrity & optional signing

Every release package ships `docs/SHA256SUMS` with the SHA-256 of every file.
Verify after extracting:

```bash
sha256sum -c docs/SHA256SUMS
```

The owner may additionally sign the checksum file so users can verify the
package really came from the owner. This is optional and does not lock the
source in any way — anyone can still read and modify the code; the
signature only proves origin.

With GPG:

```bash
gpg --armor --detach-sign docs/SHA256SUMS      # creates docs/SHA256SUMS.asc
gpg --verify docs/SHA256SUMS.asc docs/SHA256SUMS   # user side
```

With minisign:

```bash
minisign -Sm docs/SHA256SUMS                  # creates docs/SHA256SUMS.minisig
minisign -Vm docs/SHA256SUMS -P <public-key>  # user side
```

Publish the public key fingerprint in the GitHub profile/README so users
can compare it out of band.
