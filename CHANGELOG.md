<!-- markdownlint-disable MD013 -->
<!-- markdownlint-disable MD024 -->

# Changelog

## [0.95.0](https://github.com/reanahub/reana-client-go/compare/v0.95.0-alpha.0...v0.95.0) (2026-12-30)


### ⚠ BREAKING CHANGES

* **client:** `REANA_SERVER_URL` and `REANA_SERVER_TLS_VERIFY` environment variables are no longer client inputs. Unset them and run `login --server URL`, adding `--no-tls-verify` for a self-signed development server when needed.
* **auth:** Use this client with the OIDC-compatible REANA server and run reana-client-go login, or supply an issuer-issued JWT. Legacy opaque REANA tokens no longer authenticate. TLS certificate verification is enabled by default; configure REANA_SERVER_CA_CERTS for private certificates. Replace static-token automation with credentials whose refresh-token lifetime and rotation policy fit the job, and upgrade the client and cluster together for the OIDC cut-over.

### Build

* **client:** regenerate API client for session conflicts ([#284](https://github.com/reanahub/reana-client-go/issues/284)) ([6106798](https://github.com/reanahub/reana-client-go/commit/6106798efa9a9ea59a44d60a653146875b6b866f))
* **client:** regenerate the API client ([#278](https://github.com/reanahub/reana-client-go/issues/278)) ([12b05ac](https://github.com/reanahub/reana-client-go/commit/12b05acb85cd7bdfc73c2b022cc90bc8155ebb58))
* **deps:** upgrade Go dependencies ([#231](https://github.com/reanahub/reana-client-go/issues/231)) ([f59279c](https://github.com/reanahub/reana-client-go/commit/f59279cf2a1bf371cdf023c2363505605a601036))
* **go:** enable installation from the GitHub module path ([#212](https://github.com/reanahub/reana-client-go/issues/212)) ([d51a49f](https://github.com/reanahub/reana-client-go/commit/d51a49f8bdfb5b44b3b58401788ac68a8fc5daff))
* **go:** upgrade to Go 1.27.2 ([#226](https://github.com/reanahub/reana-client-go/issues/226)) ([92a2ab9](https://github.com/reanahub/reana-client-go/commit/92a2ab9f806ce65e8b199e70bb4be12c0397026a)), refs [#225](https://github.com/reanahub/reana-client-go/issues/225)
* **go:** upgrade to Go 1.27.3 ([#215](https://github.com/reanahub/reana-client-go/issues/215)) ([f136ed4](https://github.com/reanahub/reana-client-go/commit/f136ed4d1861d71063b60e54b612e27e039b4284))
* **go:** upgrade to Go 1.27.4 ([#228](https://github.com/reanahub/reana-client-go/issues/228)) ([ac6a9a7](https://github.com/reanahub/reana-client-go/commit/ac6a9a7279696f00b1f0902793303b45bd535bd2))
* **go:** upgrade to Go 1.27.5 ([#237](https://github.com/reanahub/reana-client-go/issues/237)) ([6c1719b](https://github.com/reanahub/reana-client-go/commit/6c1719b666e1589cf18e233e856f1d9f25bc9386))
* **make:** add configurable installation targets ([#202](https://github.com/reanahub/reana-client-go/issues/202)) ([5548270](https://github.com/reanahub/reana-client-go/commit/55482705451de9b2f00460537b4c051bac19be8b))
* **make:** generate the API client on any platform ([#277](https://github.com/reanahub/reana-client-go/issues/277)) ([83ef30c](https://github.com/reanahub/reana-client-go/commit/83ef30c8f9064184749ca0fbf133baa50e6010ef))


### Features

* **auth:** add OIDC login and credential management ([#201](https://github.com/reanahub/reana-client-go/issues/201)) ([fa5a5a9](https://github.com/reanahub/reana-client-go/commit/fa5a5a92d68406f6a1a1b1d2f5d75e381aceafd1))
* **auth:** use server-advertised login callback port ([#223](https://github.com/reanahub/reana-client-go/issues/223)) ([0654276](https://github.com/reanahub/reana-client-go/commit/0654276d8dfc085520423d411e1165fa98acda1b))
* **client:** improve compatibility with newer REANA servers ([#259](https://github.com/reanahub/reana-client-go/issues/259)) ([5357a64](https://github.com/reanahub/reana-client-go/commit/5357a645c44ef6b705f5d1ef6143e1d1ceee9c68))
* **client:** manage saved REANA server connections ([#214](https://github.com/reanahub/reana-client-go/issues/214)) ([0618535](https://github.com/reanahub/reana-client-go/commit/06185358a9645cab2c05a9d7995a78a2a5c806a0))
* **client:** save server and TLS settings at login ([#213](https://github.com/reanahub/reana-client-go/issues/213)) ([726a34b](https://github.com/reanahub/reana-client-go/commit/726a34b20f70f666a68ce002100fa53d6b31c347))
* **client:** tell REANA servers the client name and version ([#258](https://github.com/reanahub/reana-client-go/issues/258)) ([42d8695](https://github.com/reanahub/reana-client-go/commit/42d8695b3105b03e6f523f69d78bf51622319138))
* **cmd:** add create, validate, and run commands ([#185](https://github.com/reanahub/reana-client-go/issues/185)) ([cff473e](https://github.com/reanahub/reana-client-go/commit/cff473efee27f899b5d09d876146b34b385484c9))
* **cmd:** style `diff` and `logs` headings like other headings ([#273](https://github.com/reanahub/reana-client-go/issues/273)) ([5fb5d01](https://github.com/reanahub/reana-client-go/commit/5fb5d010f80d1f5b4a3e8fbdce178c75631dcfc4))
* **cmd:** use clear headings and highlight errors ([#261](https://github.com/reanahub/reana-client-go/issues/261)) ([168f935](https://github.com/reanahub/reana-client-go/commit/168f9351246edc537524f2dee4a601969f334148))
* **delete:** support safe restart-series deletion ([#197](https://github.com/reanahub/reana-client-go/issues/197)) ([835c300](https://github.com/reanahub/reana-client-go/commit/835c300e06578f29d495c18bae2d5623dc5e1540)), refs [#192](https://github.com/reanahub/reana-client-go/issues/192)
* **diff:** accept -U as unified context alias ([#196](https://github.com/reanahub/reana-client-go/issues/196)) ([25bbd16](https://github.com/reanahub/reana-client-go/commit/25bbd168221c7def7370b15fe1f33498f7161d88))
* **diff:** exit with 1 when workflows differ ([#273](https://github.com/reanahub/reana-client-go/issues/273)) ([c37b760](https://github.com/reanahub/reana-client-go/commit/c37b7607ec7c9ea3fc1aea3b87f34cbdf22939dc))
* **restart:** validate overrides on server ([#230](https://github.com/reanahub/reana-client-go/issues/230)) ([db6e977](https://github.com/reanahub/reana-client-go/commit/db6e97708f4eb9f42481e5f0b6dd31f798497c56))
* **share:** add JSON output and sharing option checks ([#194](https://github.com/reanahub/reana-client-go/issues/194)) ([5f1bd06](https://github.com/reanahub/reana-client-go/commit/5f1bd06b34bde52b0623862bb851fd31d0fdd82f)), refs [#190](https://github.com/reanahub/reana-client-go/issues/190)
* **test:** add command to test completed workflow runs ([#189](https://github.com/reanahub/reana-client-go/issues/189)) ([783c6d6](https://github.com/reanahub/reana-client-go/commit/783c6d6e0e9297e473597ac83512f4edc634a4ad)), refs [#162](https://github.com/reanahub/reana-client-go/issues/162)
* **token:** print the access token for REST API calls ([#238](https://github.com/reanahub/reana-client-go/issues/238)) ([5c37e12](https://github.com/reanahub/reana-client-go/commit/5c37e12d157d0c4808083f605a216d3783c2813d))


### Bug fixes

* **auth:** accept only the home URL of a REANA server ([#254](https://github.com/reanahub/reana-client-go/issues/254)) ([489c7f4](https://github.com/reanahub/reana-client-go/commit/489c7f461a08902b11b61a81db10b559ffd45ac2)), refs [#234](https://github.com/reanahub/reana-client-go/issues/234)
* **auth:** explain login failures against legacy servers ([#215](https://github.com/reanahub/reana-client-go/issues/215)) ([44c9575](https://github.com/reanahub/reana-client-go/commit/44c957582679183ffc4d0ca93a4d2d602b280cc9))
* **auth:** keep running commands on the account they started with ([#240](https://github.com/reanahub/reana-client-go/issues/240)) ([851c0b5](https://github.com/reanahub/reana-client-go/commit/851c0b5c18acd2683f1a953870d3f098088b137c)), refs [#239](https://github.com/reanahub/reana-client-go/issues/239)
* **auth:** keep saved credentials after rejected login ([#221](https://github.com/reanahub/reana-client-go/issues/221)) ([569b9f7](https://github.com/reanahub/reana-client-go/commit/569b9f77556406208857ef36895fd5bed154de19)), refs [#208](https://github.com/reanahub/reana-client-go/issues/208)
* **auth:** reject symlinks in credential lock paths ([#222](https://github.com/reanahub/reana-client-go/issues/222)) ([262e02f](https://github.com/reanahub/reana-client-go/commit/262e02f4c08c9ffc01500bd9e51b579bb0c33a3c))
* **auth:** report rejected access tokens only once per command ([#264](https://github.com/reanahub/reana-client-go/issues/264)) ([64c450d](https://github.com/reanahub/reana-client-go/commit/64c450de827ace5b3f54c4e922da7c614d2991d5))
* **auth:** warn about disabled TLS verification only at login ([#250](https://github.com/reanahub/reana-client-go/issues/250)) ([46877af](https://github.com/reanahub/reana-client-go/commit/46877af1da7adbc734262a4872cc612731f6191c)), refs [#248](https://github.com/reanahub/reana-client-go/issues/248)
* **client:** avoid connection errors when transferring many files ([#242](https://github.com/reanahub/reana-client-go/issues/242)) ([3c92884](https://github.com/reanahub/reana-client-go/commit/3c92884f3b83439e85b7e35683ba82a7b0c53c36)), refs [#241](https://github.com/reanahub/reana-client-go/issues/241)
* **client:** let commands wait for slow server replies ([#247](https://github.com/reanahub/reana-client-go/issues/247)) ([5a5474e](https://github.com/reanahub/reana-client-go/commit/5a5474ec81b66ce07046d0887b9e84d357d19482)), refs [#246](https://github.com/reanahub/reana-client-go/issues/246)
* **client:** stop treating stalled responses as complete ([#257](https://github.com/reanahub/reana-client-go/issues/257)) ([ec931bf](https://github.com/reanahub/reana-client-go/commit/ec931bf2a9e6d05e1053581c8d4c4cc31d677fac)), refs [#255](https://github.com/reanahub/reana-client-go/issues/255)
* **cmd:** accept format columns and compute backends in any case ([#282](https://github.com/reanahub/reana-client-go/issues/282)) ([38850dc](https://github.com/reanahub/reana-client-go/commit/38850dceb5e697275142e141faf9d73fc1ca1712))
* **cmd:** exit with 2 when a command is called incorrectly ([#254](https://github.com/reanahub/reana-client-go/issues/254)) ([6225b45](https://github.com/reanahub/reana-client-go/commit/6225b45ae5fc7f5a72b940e5eb3da838b12688c1)), refs [#234](https://github.com/reanahub/reana-client-go/issues/234)
* **cmd:** handle optional workflow specification fields ([#188](https://github.com/reanahub/reana-client-go/issues/188)) ([ee9834f](https://github.com/reanahub/reana-client-go/commit/ee9834f71e9e1486b113e6dfb23b21ca055e919a)), refs [#187](https://github.com/reanahub/reana-client-go/issues/187)
* **cmd:** keep commas, quotes and equals signs in option values ([#252](https://github.com/reanahub/reana-client-go/issues/252)) ([284e847](https://github.com/reanahub/reana-client-go/commit/284e847a72f4afc3deaf2aea654e1b046dab5e03)), refs [#232](https://github.com/reanahub/reana-client-go/issues/232)
* **cmd:** keep new fields and falsy values in `--json` output ([#265](https://github.com/reanahub/reana-client-go/issues/265)) ([5c499a1](https://github.com/reanahub/reana-client-go/commit/5c499a15506b3fc1eacf98413df667c4446c1f6f)), refs [#233](https://github.com/reanahub/reana-client-go/issues/233)
* **cmd:** print errors, warnings and notes to standard error ([#249](https://github.com/reanahub/reana-client-go/issues/249)) ([a496ac3](https://github.com/reanahub/reana-client-go/commit/a496ac38b4950bafb21249ffdfb9d3b769b3ae86)), refs [#204](https://github.com/reanahub/reana-client-go/issues/204)
* **cmd:** print special characters literally in JSON output ([#268](https://github.com/reanahub/reana-client-go/issues/268)) ([c61c8cd](https://github.com/reanahub/reana-client-go/commit/c61c8cd9ddc679b748d313315db2089b6e06a487))
* **cmd:** read cluster info booleans and numbers as JSON types ([#269](https://github.com/reanahub/reana-client-go/issues/269)) ([6669e4f](https://github.com/reanahub/reana-client-go/commit/6669e4ffe242565844bba29900e2a029c6265b32))
* **cmd:** use JSON value types in `--json` output ([#260](https://github.com/reanahub/reana-client-go/issues/260)) ([bbf01f6](https://github.com/reanahub/reana-client-go/commit/bbf01f65e81e727ee75d3ac1844bf94b2c8f659e))
* **delete:** complete interrupted deletions when run again ([#284](https://github.com/reanahub/reana-client-go/issues/284)) ([e899979](https://github.com/reanahub/reana-client-go/commit/e8999792e978bad47f9cb727d0307cf41d9f7a33))
* **delete:** refuse to keep the workspace of a deleted workflow ([#251](https://github.com/reanahub/reana-client-go/issues/251)) ([dc02284](https://github.com/reanahub/reana-client-go/commit/dc02284ef632abbcaee7bd2e9c48ba391976d0ae)), refs [#235](https://github.com/reanahub/reana-client-go/issues/235)
* **diff:** clarify output for identical workflow runs ([#275](https://github.com/reanahub/reana-client-go/issues/275)) ([ec9353d](https://github.com/reanahub/reana-client-go/commit/ec9353da3d757afa5e575223b7a07ef787da82ac))
* **diff:** show empty lines of differences ([#273](https://github.com/reanahub/reana-client-go/issues/273)) ([ac00350](https://github.com/reanahub/reana-client-go/commit/ac00350a4294cf0d2a9d01a49ab7422dc7156d21))
* **diff:** show specification sections in a fixed order ([#272](https://github.com/reanahub/reana-client-go/issues/272)) ([8f8ca23](https://github.com/reanahub/reana-client-go/commit/8f8ca2354810e8c12db443f0d697cc4e151ba6d1))
* **diff:** warn when workspaces cannot be compared completely ([#274](https://github.com/reanahub/reana-client-go/issues/274)) ([c0e776c](https://github.com/reanahub/reana-client-go/commit/c0e776c46d594c2de7b449f8b388cbe6136a79d3))
* **download:** allow downloads that take longer than 30 seconds ([#245](https://github.com/reanahub/reana-client-go/issues/245)) ([6968d46](https://github.com/reanahub/reana-client-go/commit/6968d465fc29929279276e22e5512fd8dd66a28b)), refs [#243](https://github.com/reanahub/reana-client-go/issues/243)
* **download:** continue after individual failures ([#198](https://github.com/reanahub/reana-client-go/issues/198)) ([52d9eb5](https://github.com/reanahub/reana-client-go/commit/52d9eb5d45f098348905a2af0cf0a0f95aa38276))
* **download:** keep downloaded files inside the output directory ([#244](https://github.com/reanahub/reana-client-go/issues/244)) ([83d361b](https://github.com/reanahub/reana-client-go/commit/83d361bc6d3ce478b0ecdf9bd897428f5253e29c))
* **help:** list create under workflow management ([#196](https://github.com/reanahub/reana-client-go/issues/196)) ([558ffff](https://github.com/reanahub/reana-client-go/commit/558ffffaa2bd36dc6214d82239add8e882426714)), refs [#191](https://github.com/reanahub/reana-client-go/issues/191)
* **list:** reject unknown sort columns ([#283](https://github.com/reanahub/reana-client-go/issues/283)) ([ddaf348](https://github.com/reanahub/reana-client-go/commit/ddaf348400dca9a1e2d822272f4cab89f7ee1cf8))
* **list:** show `-` for unknown workspace sizes ([#267](https://github.com/reanahub/reana-client-go/issues/267)) ([d6026c9](https://github.com/reanahub/reana-client-go/commit/d6026c95d1d4e0f65916a36859c07768e87f1204))
* **logs:** explain why workflow logs cannot be followed ([#280](https://github.com/reanahub/reana-client-go/issues/280)) ([52f57eb](https://github.com/reanahub/reana-client-go/commit/52f57eb4dede1c5f1979a36a17548b2135ed21ea))
* **logs:** print the whole reply in JSON output ([#276](https://github.com/reanahub/reana-client-go/issues/276)) ([c99d2be](https://github.com/reanahub/reana-client-go/commit/c99d2be4b9e2df991d22019af3c7b88a34fdac8c))
* **logs:** stop following the logs of deleted workflows ([#281](https://github.com/reanahub/reana-client-go/issues/281)) ([f6f27d2](https://github.com/reanahub/reana-client-go/commit/f6f27d289ac76147d285f539c4e018fa4c401d78))
* **open:** suggest `list --sessions` for incomplete session URLs ([#263](https://github.com/reanahub/reana-client-go/issues/263)) ([67f1253](https://github.com/reanahub/reana-client-go/commit/67f12530f56463a4d5c4ee0b4df55bf3b17e5df1))
* **quota-show:** accept report names case-insensitively ([#196](https://github.com/reanahub/reana-client-go/issues/196)) ([09bf85c](https://github.com/reanahub/reana-client-go/commit/09bf85cbbf199c0406372a9822e012b5bc0a4af7))
* **rm:** continue after individual API failures ([#198](https://github.com/reanahub/reana-client-go/issues/198)) ([41501c7](https://github.com/reanahub/reana-client-go/commit/41501c74e0927c3ae19d1ce27e8abefd68933cb6)), refs [#193](https://github.com/reanahub/reana-client-go/issues/193)
* **status:** filter rows and accept optional format columns ([#282](https://github.com/reanahub/reana-client-go/issues/282)) ([834c19d](https://github.com/reanahub/reana-client-go/commit/834c19d4b930e73c033fb20dcd0a2f3780fb6a41))
* **test:** explain failed test steps with clear sentences ([#262](https://github.com/reanahub/reana-client-go/issues/262)) ([f4c395b](https://github.com/reanahub/reana-client-go/commit/f4c395b60971096354e5f7dad5aec66e615cceae))
* **test:** report unreadable test files instead of crashing ([#261](https://github.com/reanahub/reana-client-go/issues/261)) ([78e2f19](https://github.com/reanahub/reana-client-go/commit/78e2f19f525963e24ff5008b7e1a7077ead590ee))
* **upload:** continue after individual failures ([#198](https://github.com/reanahub/reana-client-go/issues/198)) ([475d1ad](https://github.com/reanahub/reana-client-go/commit/475d1ad07076ca93dafa0f8e8bfcb510231d0abe))
* **upload:** include test files and skip ignored input files ([#253](https://github.com/reanahub/reana-client-go/issues/253)) ([7c5846b](https://github.com/reanahub/reana-client-go/commit/7c5846b2c8454719cd1be0e610ca7c0fea4df52e)), refs [#134](https://github.com/reanahub/reana-client-go/issues/134)


### Code refactoring

* **client:** limit status updates to stopping and deleting ([#279](https://github.com/reanahub/reana-client-go/issues/279)) ([414e435](https://github.com/reanahub/reana-client-go/commit/414e435313f2875abb89407c434298b3179f6671))


### Test suite

* **validate:** stabilise image cleanup timeout test ([#195](https://github.com/reanahub/reana-client-go/issues/195)) ([9ea9962](https://github.com/reanahub/reana-client-go/commit/9ea99626fd348af2039cc265d54d1a0524cb4fee))


### Continuous integration

* **actions:** read Go version from go.mod ([#226](https://github.com/reanahub/reana-client-go/issues/226)) ([05d8f0a](https://github.com/reanahub/reana-client-go/commit/05d8f0aba9e9b14d83e02c8853c350953b99274c)), refs [#225](https://github.com/reanahub/reana-client-go/issues/225)
* **actions:** upgrade GitHub actions to latest versions ([#256](https://github.com/reanahub/reana-client-go/issues/256)) ([65bd8db](https://github.com/reanahub/reana-client-go/commit/65bd8db4fd54a6ed1234050f31a0b9a0c1826b37))
* **release-please:** prepare stable releases ([#200](https://github.com/reanahub/reana-client-go/issues/200)) ([e614c62](https://github.com/reanahub/reana-client-go/commit/e614c62fab13bcd20525017d0b706fd8df872e98)), refs [#199](https://github.com/reanahub/reana-client-go/issues/199)
* **release:** publish standalone binaries ([#200](https://github.com/reanahub/reana-client-go/issues/200)) ([cee3947](https://github.com/reanahub/reana-client-go/commit/cee39478a864bdecdac87f263736d6b5a9c2a602))
* **run-tests:** use clear headings and highlight errors ([#261](https://github.com/reanahub/reana-client-go/issues/261)) ([4452f74](https://github.com/reanahub/reana-client-go/commit/4452f74d1239ff77be762eab6ec53d3af598b81a))


### Documentation

* **readme:** remove version clause from reana.yaml example ([#236](https://github.com/reanahub/reana-client-go/issues/236)) ([fedb0d4](https://github.com/reanahub/reana-client-go/commit/fedb0d4d520c9cf4e8bc3911dbf4da60c7084e07))

## 0.95.0-alpha.0 (unreleased baseline)
