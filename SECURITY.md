# Security

## Reporting a problem

Please do not open a public issue. Use [Report a vulnerability](https://github.com/iagobragadasilva/capivaraflow/security/advisories/new): only the maintainer sees it.

Tell us the version (`capi version`), what happens and how to repeat it. Use made-up data, never real passwords or keys.

capivaraflow is maintained by one person, so there is no fixed deadline. Security problems come before other work, and you are credited in the release notes if you want to be.

## Versions that get fixes

Only the latest release. Until 1.0 there are no fixes for older versions: update with `capi admin update`.

## Checking a release

From v0.1.72 on, releases are signed with a key kept outside GitHub. A server that runs v0.1.72 or later checks the signature by itself before it installs an update, and so does the installer (`deploy/install.sh`).

To check a download by hand, use [minisign](https://jedisct1.github.io/minisign/) in the folder with the release's files:

```sh
minisign -Vm SHA256SUMS -P RWRH0Eni+ZDSEqqxHVeIroK9xtEjSWrQAhrn5Y8QIsWYdCJcASfAj2Rw
sha256sum --check --ignore-missing SHA256SUMS
```

The first command must show `capivaraflow` and the version you downloaded.

How capivaraflow protects a server is in [docs/security.md](docs/security.md).
