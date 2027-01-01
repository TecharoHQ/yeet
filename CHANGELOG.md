# [0.16.0](https://github.com/TecharoHQ/yeet/compare/v0.15.0...v0.16.0) (2027-01-01)

### Features

- **calver:** generate UTC calendar versions from Yeetfiles ([#112](https://github.com/TecharoHQ/yeet/issues/112)) ([f2aadc5](https://github.com/TecharoHQ/yeet/commit/f2aadc5bcfb4c0bb0a022b1ca5312f17e8f6ef26))
- **file:** merge directory trees into package builds ([#113](https://github.com/TecharoHQ/yeet/issues/113)) ([322a403](https://github.com/TecharoHQ/yeet/commit/322a403c226cc4cc4e98f277fa28e03965000410))
- **file:** read text and JSON, write files and create markers ([#114](https://github.com/TecharoHQ/yeet/issues/114)) ([416805f](https://github.com/TecharoHQ/yeet/commit/416805f28c4bc8f51c757cd5f8a794ad3f6b9a72))
- **sysupdate:** support confext activation and required components ([#116](https://github.com/TecharoHQ/yeet/issues/116)) ([273b4c5](https://github.com/TecharoHQ/yeet/commit/273b4c5c5ff95d3c98ba6e2bd068751285e5a5ef))
- **userdb:** generate systemd account and group records ([#115](https://github.com/TecharoHQ/yeet/issues/115)) ([f9b9d4e](https://github.com/TecharoHQ/yeet/commit/f9b9d4e772f871d65fac3c614145582808d19b02))

# [0.15.0](https://github.com/TecharoHQ/yeet/compare/v0.14.0...v0.15.0) (2026-12-30)

### Features

- **base:** build signed Yeet bootstrap sysexts for amd64 and arm64 ([#111](https://github.com/TecharoHQ/yeet/issues/111)) ([1b14894](https://github.com/TecharoHQ/yeet/commit/1b148946760ac925598cee11cfefc4881c214531))
- build signed dm-verity GPT images for systemd ([#110](https://github.com/TecharoHQ/yeet/issues/110)) ([657d3e8](https://github.com/TecharoHQ/yeet/commit/657d3e8e6136fcfad18b728751a8872607e767a1))

# [0.14.0](https://github.com/TecharoHQ/yeet/compare/v0.13.0...v0.14.0) (2026-12-20)

### Bug Fixes

- **mkportable:** pad the final EROFS block ([#109](https://github.com/TecharoHQ/yeet/issues/109)) ([f8bc2d2](https://github.com/TecharoHQ/yeet/commit/f8bc2d28f22c07bd0e2c5bbec41f5d70032a79a3)), closes [#108](https://github.com/TecharoHQ/yeet/issues/108)
- **sysupdate:** enable timers in component bootstraps ([#106](https://github.com/TecharoHQ/yeet/issues/106)) ([028ab41](https://github.com/TecharoHQ/yeet/commit/028ab41e1daeda50f184a4cec199b1b419d7e4c3))

### Features

- add signed update channels and preserve package configuration ([#105](https://github.com/TecharoHQ/yeet/issues/105)) ([6098bab](https://github.com/TecharoHQ/yeet/commit/6098bab02c22d3461e09975478bfeee9190b1350))
- **sysupdate:** activate sysexts and schedule initial updates ([#107](https://github.com/TecharoHQ/yeet/issues/107)) ([beb56c0](https://github.com/TecharoHQ/yeet/commit/beb56c03fd2bd156b12d95fb375d2b8acd8ee86d))

# [0.13.0](https://github.com/TecharoHQ/yeet/compare/v0.12.1...v0.13.0) (2026-10-09)

### Features

- **yeet:** add --filter flag for CEL build filtering ([#104](https://github.com/TecharoHQ/yeet/issues/104)) ([b8f485c](https://github.com/TecharoHQ/yeet/commit/b8f485c2a73a91a8934d0edf89ac5bf9159570c7))

## [0.12.1](https://github.com/TecharoHQ/yeet/compare/v0.12.0...v0.12.1) (2026-07-10)

### Bug Fixes

- **mkportable:** ensure builds have non-zero byte count ([#103](https://github.com/TecharoHQ/yeet/issues/103)) ([c06fa8a](https://github.com/TecharoHQ/yeet/commit/c06fa8a844ecd9feac134014e73f32bae1a72757))

# [0.12.0](https://github.com/TecharoHQ/yeet/compare/v0.11.0...v0.12.0) (2026-07-10)

### Features

- **file:** add file.glob() to yeetfile JS API ([#87](https://github.com/TecharoHQ/yeet/issues/87)) ([2538bfe](https://github.com/TecharoHQ/yeet/commit/2538bfe98fa19e0fed464c7f31d65e276a5f4646))

# [0.11.0](https://github.com/TecharoHQ/yeet/compare/v0.10.1...v0.11.0) (2026-03-21)

### Features

- build tarballs for windows ([#67](https://github.com/TecharoHQ/yeet/issues/67)) ([95bc6e6](https://github.com/TecharoHQ/yeet/commit/95bc6e6441a6b12a6856d7b56a4f63f27b44f44e))

## [0.10.1](https://github.com/TecharoHQ/yeet/compare/v0.10.0...v0.10.1) (2026-01-16)

### Bug Fixes

- support CI and usage on Windows ([#76](https://github.com/TecharoHQ/yeet/issues/76)) ([6bfbf08](https://github.com/TecharoHQ/yeet/commit/6bfbf0848d4f698ff2d338146f070e671335ec3a)), closes [#75](https://github.com/TecharoHQ/yeet/issues/75) [#77](https://github.com/TecharoHQ/yeet/issues/77)

# [0.10.0](https://github.com/TecharoHQ/yeet/compare/v0.9.0...v0.10.0) (2026-01-13)

### Features

- **erofs:** add seeking support to file handles ([#73](https://github.com/TecharoHQ/yeet/issues/73)) ([e9bc3b6](https://github.com/TecharoHQ/yeet/commit/e9bc3b6d8c76a29852dc77b93a4719c288eb5030))

# [0.9.0](https://github.com/TecharoHQ/yeet/compare/v0.8.1...v0.9.0) (2026-01-08)

### Features

- expose erofs ([#72](https://github.com/TecharoHQ/yeet/issues/72)) ([05676d6](https://github.com/TecharoHQ/yeet/commit/05676d64a0c16157b81a70505d68861b52b6aa24))

## [0.8.1](https://github.com/TecharoHQ/yeet/compare/v0.8.0...v0.8.1) (2025-11-24)

### Bug Fixes

- **mkportable:** copy documentation for sysexts ([#64](https://github.com/TecharoHQ/yeet/issues/64)) ([388ff94](https://github.com/TecharoHQ/yeet/commit/388ff949318d4b0ff841952ef97d82fab09df99d))

# [0.8.0](https://github.com/TecharoHQ/yeet/compare/v0.7.0...v0.8.0) (2025-11-23)

### Bug Fixes

- **mkapk:** rename fields to initd/confd for consistency with alpine-sdk ([#61](https://github.com/TecharoHQ/yeet/issues/61)) ([f194f53](https://github.com/TecharoHQ/yeet/commit/f194f53367b83fd2d5aaf24e68ef510c1701df3e)), closes [TecharoHQ/yeet#58](https://github.com/TecharoHQ/yeet/issues/58)

### Features

- build confexts, portables, and sysexts ([#62](https://github.com/TecharoHQ/yeet/issues/62)) ([9aa3c2a](https://github.com/TecharoHQ/yeet/commit/9aa3c2a06ab5b79f9895e14e5480a4b9247c3c22))
- **mkapk:** expose apk packaging builtin ([#58](https://github.com/TecharoHQ/yeet/issues/58)) ([f08c123](https://github.com/TecharoHQ/yeet/commit/f08c123094f5202fd7b92d1a9ec6fed4de8b00b4))
- **mkapk:** fix potential missing executable mode bits ([#59](https://github.com/TecharoHQ/yeet/issues/59)) ([fd6d23e](https://github.com/TecharoHQ/yeet/commit/fd6d23edfc8de6fc7557ca3cb51ee097b42c6588))

# [0.7.0](https://github.com/TecharoHQ/yeet/compare/v0.6.3...v0.7.0) (2025-11-07)

### Bug Fixes

- fix stray mkdeb log line in mkrpm build ([#54](https://github.com/TecharoHQ/yeet/issues/54)) ([3f600fc](https://github.com/TecharoHQ/yeet/commit/3f600fc7e4b14e1182651e7ea770e889ba6a5ebf))
- **mkdeb:** remove last vestiges of RPM heritage ([d93657e](https://github.com/TecharoHQ/yeet/commit/d93657e27cf300affb654a1ca85f37d5981ed45d))
- remove unnecessary braces from lint-staged Go pattern ([ddcee07](https://github.com/TecharoHQ/yeet/commit/ddcee0764b9d38f3f13e445a29bb3a0dd4afde1b))

### Features

- **mkapk:** add nfpm support for APK packages ([#55](https://github.com/TecharoHQ/yeet/issues/55)) ([070c602](https://github.com/TecharoHQ/yeet/commit/070c602e6d4a8bd2020dc50e4ef65874f97495d6))

## [0.6.3](https://github.com/TecharoHQ/yeet/compare/v0.6.2...v0.6.3) (2025-07-23)

### Bug Fixes

- mkdeb and mktarball don't reference mkrpm ([#47](https://github.com/TecharoHQ/yeet/issues/47)) ([a9b8658](https://github.com/TecharoHQ/yeet/commit/a9b86589103cfc6ef4e23b37775703aff6cf8bf8))

## [0.6.2](https://github.com/TecharoHQ/yeet/compare/v0.6.1...v0.6.2) (2025-06-23)

### Bug Fixes

- **yeet:** make $ fail if the commands fail ([#32](https://github.com/TecharoHQ/yeet/issues/32)) ([063f382](https://github.com/TecharoHQ/yeet/commit/063f382fbf497d9f93821cc0d68b48459e9217bb))

## [0.6.1](https://github.com/TecharoHQ/yeet/compare/v0.6.0...v0.6.1) (2025-06-03)

### Bug Fixes

- **internal/mkrpm:** ensure greater reproduciblity ([f515b41](https://github.com/TecharoHQ/yeet/commit/f515b4130e9727b1acb23701dc26b457e4517949))
- **internal/vfs:** don't give archive/tar Sys data ([b68cbc8](https://github.com/TecharoHQ/yeet/commit/b68cbc825e7597509e0b8f595f6bc743a2b2ea5b))
- **internal/vfs:** implement gname and uname for modtimefileinfo ([18f16f2](https://github.com/TecharoHQ/yeet/commit/18f16f2d0e1b9f924097733eb799c9d8e278e28a))

# [0.6.0](https://github.com/TecharoHQ/yeet/compare/v0.5.0...v0.6.0) (2025-06-01)

### Bug Fixes

- use sh instead of bash ([#27](https://github.com/TecharoHQ/yeet/issues/27)) ([2e169ef](https://github.com/TecharoHQ/yeet/commit/2e169efafec110d71c8fb596c0a163f902c6f757))

### Features

- support SOURCE_DATE_EPOCH ([#26](https://github.com/TecharoHQ/yeet/issues/26)) ([c01c3db](https://github.com/TecharoHQ/yeet/commit/c01c3db54cddbed5faf1f32a0993620c7aaade9b))
- use mvdan.cc/sh/v3 instead of system sh ([#28](https://github.com/TecharoHQ/yeet/issues/28)) ([5459d92](https://github.com/TecharoHQ/yeet/commit/5459d922e1e3e0aaa3deef6cdf449c4cab3aeeea))

# [0.5.0](https://github.com/TecharoHQ/yeet/compare/v0.4.0...v0.5.0) (2025-05-30)

### Features

- **deb,rpm,tarball:** implement reproducible builds ([49686d8](https://github.com/TecharoHQ/yeet/commit/49686d84f20a6df92378139a6705504621f7c9d9))

# [0.4.0](https://github.com/TecharoHQ/yeet/compare/v0.3.0...v0.4.0) (2025-05-29)

### Features

- **yeetfile:** ppc64le builds ([bbc1e38](https://github.com/TecharoHQ/yeet/commit/bbc1e384f82724660365a4525262180241ec3f06))

# [0.3.0](https://github.com/TecharoHQ/yeet/compare/v0.2.3...v0.3.0) (2025-05-20)

### Features

- **confyg:** export package publicly ([7abba3a](https://github.com/TecharoHQ/yeet/commit/7abba3a1ddcdd9eca4776a80d98851dcfc5005fc))

## [0.2.3](https://github.com/TecharoHQ/yeet/compare/v0.2.2...v0.2.3) (2025-05-09)

### Bug Fixes

- **cmd/yeet:** show build method in --version ([#20](https://github.com/TecharoHQ/yeet/issues/20)) ([ca06ce7](https://github.com/TecharoHQ/yeet/commit/ca06ce7d9247e1d18b8be346e191404e652bd6f9))

## [0.2.2](https://github.com/TecharoHQ/yeet/compare/v0.2.1...v0.2.2) (2025-05-02)

### Bug Fixes

- **mkdeb|mkrpm:** append package name to ${doc} folder ([4976741](https://github.com/TecharoHQ/yeet/commit/4976741c7dba9196d23e25d2fd1ae07af10673e3))

## [0.2.1](https://github.com/TecharoHQ/yeet/compare/v0.2.0...v0.2.1) (2025-04-26)

### Bug Fixes

- make build errors fatal ([#18](https://github.com/TecharoHQ/yeet/issues/18)) ([7a467e7](https://github.com/TecharoHQ/yeet/commit/7a467e7d2b8dc4dd6eb704a9940adb1c9711859e))

# [0.2.0](https://github.com/TecharoHQ/yeet/compare/v0.1.1...v0.2.0) (2025-04-26)

### Bug Fixes

- **internal:** fix version string mangling logic ([#16](https://github.com/TecharoHQ/yeet/issues/16)) ([56e6fa9](https://github.com/TecharoHQ/yeet/commit/56e6fa973d89aa220b0a712c59a751fa8ccfa49c))

### Features

- enforce semver in package versions ([#17](https://github.com/TecharoHQ/yeet/issues/17)) ([178f179](https://github.com/TecharoHQ/yeet/commit/178f17969e17eaf26eb28b9c93a6c24600b5c98c))

# [0.2.0](https://github.com/TecharoHQ/yeet/compare/v0.1.1...v0.2.0) (2025-04-26)

### Bug Fixes

- **internal:** fix version string mangling logic ([#16](https://github.com/TecharoHQ/yeet/issues/16)) ([56e6fa9](https://github.com/TecharoHQ/yeet/commit/56e6fa973d89aa220b0a712c59a751fa8ccfa49c))

### Features

- enforce semver in package versions ([#17](https://github.com/TecharoHQ/yeet/issues/17)) ([178f179](https://github.com/TecharoHQ/yeet/commit/178f17969e17eaf26eb28b9c93a6c24600b5c98c))

## [0.1.1](https://github.com/TecharoHQ/yeet/compare/v0.1.0...v0.1.1) (2025-04-22)

### Bug Fixes

- **internal/mkdeb:** set CGO_ENABLED=0 ([#13](https://github.com/TecharoHQ/yeet/issues/13)) ([5a90b17](https://github.com/TecharoHQ/yeet/commit/5a90b1744ed47e09c6786419f5ecaf172a817606))

# [0.1.0](https://github.com/TecharoHQ/yeet/compare/v0.0.10...v0.1.0) (2025-04-21)

### Features

- **internal:** add --force-git-version flag to override git tag logic ([5f09e47](https://github.com/TecharoHQ/yeet/commit/5f09e4734b838bfcb3ffd99671f6aa280ea81e47))

## [0.0.10](https://github.com/TecharoHQ/yeet/compare/v0.0.9...v0.0.10) (2025-04-21)

### Bug Fixes

- automated release management ([d0efd92](https://github.com/TecharoHQ/yeet/commit/d0efd92f1bb77d2dc8f353dc793c8505e1ee7ddb))
- dispatch releases on main branch ([c1ce6db](https://github.com/TecharoHQ/yeet/commit/c1ce6db03f24e1a8288ae908bd276483933b4327))
- fix release flow? ([d4093e7](https://github.com/TecharoHQ/yeet/commit/d4093e77e7d122f27256b87bdc616884348d0752))
- hack a write token ([d57be0e](https://github.com/TecharoHQ/yeet/commit/d57be0e64ceb6a376578e27421881ae0d0f9e8ed))
- make package builds happen in the release running step ([360e99e](https://github.com/TecharoHQ/yeet/commit/360e99efa745639241806518805c89908e008c11))
- make stable package builds trigger on created ([c4c1955](https://github.com/TecharoHQ/yeet/commit/c4c1955db87004a5e4ab03e2452694439b17a203))

## [0.0.10](https://github.com/TecharoHQ/yeet/compare/v0.0.9...v0.0.10) (2025-04-21)

### Bug Fixes

- automated release management ([d0efd92](https://github.com/TecharoHQ/yeet/commit/d0efd92f1bb77d2dc8f353dc793c8505e1ee7ddb))
- dispatch releases on main branch ([c1ce6db](https://github.com/TecharoHQ/yeet/commit/c1ce6db03f24e1a8288ae908bd276483933b4327))
- fix release flow? ([d4093e7](https://github.com/TecharoHQ/yeet/commit/d4093e77e7d122f27256b87bdc616884348d0752))
- hack a write token ([d57be0e](https://github.com/TecharoHQ/yeet/commit/d57be0e64ceb6a376578e27421881ae0d0f9e8ed))
- make stable package builds trigger on created ([c4c1955](https://github.com/TecharoHQ/yeet/commit/c4c1955db87004a5e4ab03e2452694439b17a203))

## [0.0.10](https://github.com/TecharoHQ/yeet/compare/v0.0.9...v0.0.10) (2025-04-21)

### Bug Fixes

- automated release management ([d0efd92](https://github.com/TecharoHQ/yeet/commit/d0efd92f1bb77d2dc8f353dc793c8505e1ee7ddb))

## v0.0.9

- Enable Gitea package uploading

## v0.0.8

- Add configuration via confyg for package signing
- Added installation instructions to the `README.md`
- Set mtime for deb/rpm package files to unix time 0.

## v0.0.7

Make configuration files for OS packages have mode 0600 by default.

## v0.0.6

- Exit when `--version` is passed.
- Fix CI package autobuilds.

## v0.0.4

Fix go.mod name for project.

## v0.0.3

Fix CI for package builds.

## v0.0.2

- Document package build settings and introduce `yeet.getenv`.

## v0.0.1

- Import source code from [/x/](https://github.com/Xe/x).
