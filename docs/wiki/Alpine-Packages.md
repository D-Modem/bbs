The Packages workflow (`.github/workflows/packages.yml`) makes the Alpine
packages of the BBS for D-PBX and other Alpine systems. It uses the
shared workflow `apk.yml` of D-Modem/.github.

| Package | Contents |
|---|---|
| `dmodem-bbs` | `/usr/bin/bbs` (static), `/etc/bbs/bbs.conf` from `bbs.conf.sample`, and `/var/lib/bbs`. The package makes the user and the group `bbs`. |
| `dmodem-bbs-openrc` | The service `/etc/init.d/dmodem-bbs` and its settings `/etc/conf.d/dmodem-bbs`, with the cgroup limits. |

The packages are for x86_64, x86, aarch64 and armv7. The version is
`0_git<time of the commit, UTC>`, so each commit on `main` has a newer
version. apk keeps `/etc/bbs/bbs.conf` when the sysop changed it.

## Install

The packages are in the shared apk repository of the D-Modem suite
([d-modem.github.io/packages](https://d-modem.github.io/packages/)), with
D-PBX. D-PBX has this repository already. On a different Alpine system,
add the key and the repository of your Alpine branch (for example `v3.23` or
`edge`):

```
wget -O /etc/apk/keys/d-modem-alpine.pub https://d-modem.github.io/apk/keys/d-modem-alpine.pub
echo https://d-modem.github.io/apk/v3.23/d-modem >> /etc/apk/repositories
apk add dmodem-bbs dmodem-bbs-openrc
su -s /bin/sh bbs -c 'bbs -config /etc/bbs/bbs.conf init'
rc-update add dmodem-bbs default
rc-service dmodem-bbs start
```

Then do the first steps of [Running](Running) as the user `bbs`.

## The build

The files are in `packaging/alpine/`:

- `APKBUILD`: the package.
- `dmodem-bbs.pre-install`: makes the user and the group `bbs`.
- `dmodem-bbs.post-install`: gives `bbs.conf` to the group `bbs`, and
  `/var/lib/bbs` to the user `bbs`.
- `dmodem-bbs.initd` and `dmodem-bbs.confd`: the OpenRC service.

The workflow does these steps:

1. It builds `./cmd/bbs` for each arch with no cgo.
2. `abuild` makes the packages in an Alpine container.
3. Each Alpine branch that is not at end of life, and edge, installs the
   packages. Then `bbs check` reads the packaged settings as the user
   `bbs`.
4. On `main`, the workflow signs the packages and the indexes with the
   secret `APK_BUILD_PRIVATE_KEY`. It puts them in the `gh-pages`
   branch. Then the site deploys again with them, at
   `https://d-modem.github.io/bbs/<branch>/bbs/<arch>/`. Each arch keeps
   3 versions of each package.

The shared repository collects the new packages every 30 minutes. The
repository of this project, `https://d-modem.github.io/bbs/<branch>/bbs/`,
also stays available.

A pull request that changes the program or the packaging builds and
tests the packages with a throwaway key. It publishes nothing.
