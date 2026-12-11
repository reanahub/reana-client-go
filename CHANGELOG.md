<!-- markdownlint-disable MD013 -->
<!-- markdownlint-disable MD024 -->

# Changelog

## [0.95.0](https://github.com/reanahub/reana-client-go/compare/v0.95.0-alpha.0...v0.95.0) (2026-12-11)


### ⚠ BREAKING CHANGES

* **client:** `REANA_SERVER_URL` and `REANA_SERVER_TLS_VERIFY` environment variables are no longer client inputs. Unset them and run `login --server URL`, adding `--no-tls-verify` for a self-signed development server when needed.
* **auth:** Use this client with the OIDC-compatible REANA server and run reana-client-go login, or supply an issuer-issued JWT. Legacy opaque REANA tokens no longer authenticate. TLS certificate verification is enabled by default; configure REANA_SERVER_CA_CERTS for private certificates. Replace static-token automation with credentials whose refresh-token lifetime and rotation policy fit the job, and upgrade the client and cluster together for the OIDC cut-over.

### Build

* **deps:** upgrade Go dependencies ([#231](https://github.com/reanahub/reana-client-go/issues/231)) ([f59279c](https://github.com/reanahub/reana-client-go/commit/f59279cf2a1bf371cdf023c2363505605a601036))
* **go:** enable installation from the GitHub module path ([#212](https://github.com/reanahub/reana-client-go/issues/212)) ([d51a49f](https://github.com/reanahub/reana-client-go/commit/d51a49f8bdfb5b44b3b58401788ac68a8fc5daff))
* **go:** upgrade to Go 1.27.2 ([#226](https://github.com/reanahub/reana-client-go/issues/226)) ([92a2ab9](https://github.com/reanahub/reana-client-go/commit/92a2ab9f806ce65e8b199e70bb4be12c0397026a)), closes [#225](https://github.com/reanahub/reana-client-go/issues/225)
* **go:** upgrade to Go 1.27.3 ([#215](https://github.com/reanahub/reana-client-go/issues/215)) ([f136ed4](https://github.com/reanahub/reana-client-go/commit/f136ed4d1861d71063b60e54b612e27e039b4284))
* **go:** upgrade to Go 1.27.4 ([#228](https://github.com/reanahub/reana-client-go/issues/228)) ([ac6a9a7](https://github.com/reanahub/reana-client-go/commit/ac6a9a7279696f00b1f0902793303b45bd535bd2))
* **go:** upgrade to Go 1.27.5 ([#237](https://github.com/reanahub/reana-client-go/issues/237)) ([6c1719b](https://github.com/reanahub/reana-client-go/commit/6c1719b666e1589cf18e233e856f1d9f25bc9386))
* **make:** add configurable installation targets ([#202](https://github.com/reanahub/reana-client-go/issues/202)) ([5548270](https://github.com/reanahub/reana-client-go/commit/55482705451de9b2f00460537b4c051bac19be8b))


### Features

* **auth:** add OIDC login and credential management ([#201](https://github.com/reanahub/reana-client-go/issues/201)) ([fa5a5a9](https://github.com/reanahub/reana-client-go/commit/fa5a5a92d68406f6a1a1b1d2f5d75e381aceafd1))
* **auth:** use server-advertised login callback port ([#223](https://github.com/reanahub/reana-client-go/issues/223)) ([0654276](https://github.com/reanahub/reana-client-go/commit/0654276d8dfc085520423d411e1165fa98acda1b))
* **client:** manage saved REANA server connections ([#214](https://github.com/reanahub/reana-client-go/issues/214)) ([0618535](https://github.com/reanahub/reana-client-go/commit/06185358a9645cab2c05a9d7995a78a2a5c806a0))
* **client:** save server and TLS settings at login ([#213](https://github.com/reanahub/reana-client-go/issues/213)) ([726a34b](https://github.com/reanahub/reana-client-go/commit/726a34b20f70f666a68ce002100fa53d6b31c347))
* **cmd:** add create, validate, and run commands ([#185](https://github.com/reanahub/reana-client-go/issues/185)) ([cff473e](https://github.com/reanahub/reana-client-go/commit/cff473efee27f899b5d09d876146b34b385484c9))
* **delete:** support safe restart-series deletion ([#197](https://github.com/reanahub/reana-client-go/issues/197)) ([835c300](https://github.com/reanahub/reana-client-go/commit/835c300e06578f29d495c18bae2d5623dc5e1540)), closes [#192](https://github.com/reanahub/reana-client-go/issues/192)
* **diff:** accept -U as unified context alias ([#196](https://github.com/reanahub/reana-client-go/issues/196)) ([25bbd16](https://github.com/reanahub/reana-client-go/commit/25bbd168221c7def7370b15fe1f33498f7161d88))
* **restart:** validate overrides on server ([#230](https://github.com/reanahub/reana-client-go/issues/230)) ([db6e977](https://github.com/reanahub/reana-client-go/commit/db6e97708f4eb9f42481e5f0b6dd31f798497c56))
* **share:** add JSON output and sharing option checks ([#194](https://github.com/reanahub/reana-client-go/issues/194)) ([5f1bd06](https://github.com/reanahub/reana-client-go/commit/5f1bd06b34bde52b0623862bb851fd31d0fdd82f)), closes [#190](https://github.com/reanahub/reana-client-go/issues/190)
* **test:** add command to test completed workflow runs ([#189](https://github.com/reanahub/reana-client-go/issues/189)) ([783c6d6](https://github.com/reanahub/reana-client-go/commit/783c6d6e0e9297e473597ac83512f4edc634a4ad)), closes [#162](https://github.com/reanahub/reana-client-go/issues/162)


### Bug fixes

* **auth:** explain login failures against legacy servers ([#215](https://github.com/reanahub/reana-client-go/issues/215)) ([44c9575](https://github.com/reanahub/reana-client-go/commit/44c957582679183ffc4d0ca93a4d2d602b280cc9))
* **auth:** keep saved credentials after rejected login ([#221](https://github.com/reanahub/reana-client-go/issues/221)) ([569b9f7](https://github.com/reanahub/reana-client-go/commit/569b9f77556406208857ef36895fd5bed154de19)), closes [#208](https://github.com/reanahub/reana-client-go/issues/208)
* **auth:** reject symlinks in credential lock paths ([#222](https://github.com/reanahub/reana-client-go/issues/222)) ([262e02f](https://github.com/reanahub/reana-client-go/commit/262e02f4c08c9ffc01500bd9e51b579bb0c33a3c))
* **cmd:** handle optional workflow specification fields ([#188](https://github.com/reanahub/reana-client-go/issues/188)) ([ee9834f](https://github.com/reanahub/reana-client-go/commit/ee9834f71e9e1486b113e6dfb23b21ca055e919a)), closes [#187](https://github.com/reanahub/reana-client-go/issues/187)
* **download:** continue after individual failures ([#198](https://github.com/reanahub/reana-client-go/issues/198)) ([52d9eb5](https://github.com/reanahub/reana-client-go/commit/52d9eb5d45f098348905a2af0cf0a0f95aa38276))
* **help:** list create under workflow management ([#196](https://github.com/reanahub/reana-client-go/issues/196)) ([558ffff](https://github.com/reanahub/reana-client-go/commit/558ffffaa2bd36dc6214d82239add8e882426714)), closes [#191](https://github.com/reanahub/reana-client-go/issues/191)
* **quota-show:** accept report names case-insensitively ([#196](https://github.com/reanahub/reana-client-go/issues/196)) ([09bf85c](https://github.com/reanahub/reana-client-go/commit/09bf85cbbf199c0406372a9822e012b5bc0a4af7))
* **rm:** continue after individual API failures ([#198](https://github.com/reanahub/reana-client-go/issues/198)) ([41501c7](https://github.com/reanahub/reana-client-go/commit/41501c74e0927c3ae19d1ce27e8abefd68933cb6)), closes [#193](https://github.com/reanahub/reana-client-go/issues/193)
* **upload:** continue after individual failures ([#198](https://github.com/reanahub/reana-client-go/issues/198)) ([475d1ad](https://github.com/reanahub/reana-client-go/commit/475d1ad07076ca93dafa0f8e8bfcb510231d0abe))


### Test suite

* **validate:** stabilise image cleanup timeout test ([#195](https://github.com/reanahub/reana-client-go/issues/195)) ([9ea9962](https://github.com/reanahub/reana-client-go/commit/9ea99626fd348af2039cc265d54d1a0524cb4fee))


### Continuous integration

* **actions:** read Go version from go.mod ([#226](https://github.com/reanahub/reana-client-go/issues/226)) ([05d8f0a](https://github.com/reanahub/reana-client-go/commit/05d8f0aba9e9b14d83e02c8853c350953b99274c)), closes [#225](https://github.com/reanahub/reana-client-go/issues/225)
* **release-please:** prepare stable releases ([#200](https://github.com/reanahub/reana-client-go/issues/200)) ([e614c62](https://github.com/reanahub/reana-client-go/commit/e614c62fab13bcd20525017d0b706fd8df872e98)), closes [#199](https://github.com/reanahub/reana-client-go/issues/199)
* **release:** publish standalone binaries ([#200](https://github.com/reanahub/reana-client-go/issues/200)) ([cee3947](https://github.com/reanahub/reana-client-go/commit/cee39478a864bdecdac87f263736d6b5a9c2a602))


### Documentation

* **readme:** remove version clause from reana.yaml example ([#236](https://github.com/reanahub/reana-client-go/issues/236)) ([fedb0d4](https://github.com/reanahub/reana-client-go/commit/fedb0d4d520c9cf4e8bc3911dbf4da60c7084e07))

## 0.95.0-alpha.0 (unreleased baseline)
