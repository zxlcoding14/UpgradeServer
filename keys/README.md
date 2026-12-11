# Signing keys

**No private key is committed to this repository.** `*.pem` files under this
directory are git-ignored; only this README is tracked.

## Generate a key (local dev / smoke)

```sh
go run ./cmd/upgrade-keygen > keys/dev-ecdsa.pem
```

The command also prints the matching public key as `PUB_X=…` / `PUB_Y=…` on
stderr — embed those two hex values in the client (`DuilibCommon/Upgrade`
manifest signature verification).

## Production

Generate the private key in your secret manager (KMS / Vault / env secret) and
mount it into the container; never store it in the repo or bake it into the
image. **Signing is mandatory**: if `ECDSA_KEY_FILE` is unset or the file cannot
be read, the service refuses to start (fail closed) rather than serve unsigned
manifests.

Rotating a key is additive: publish a new `ECDSA_KEY_ID`, keep the old key
pinned in the client until all installed versions have a key that verifies the
new one, then remove the old key from the client allow-list.