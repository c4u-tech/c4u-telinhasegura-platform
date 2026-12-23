# Changelog

## [0.5.0](https://github.com/c4u-tech/c4u-telinhasegura-platform/compare/backend-v0.4.1...backend-v0.5.0) (2026-12-23)


### Features

* **backend:** accept PORT and TRUSTED_PROXY ([#165](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/165)) ([db6dc28](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/db6dc2893c56ed238b2a4ac99745f66794c51edd))
* **backend:** add /readyz and stop probing the database on /healthz ([#189](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/189)) ([611934f](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/611934fb8906c149dd76599f7c29b9b7df6cba94))
* **backend:** add GET /v1/version ([#191](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/191)) ([7583c93](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/7583c93970540c97bb0821e2f654f7d4b3a7fcd9))
* **backend:** add the telemetry provider and instrument the HTTP server ([#192](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/192)) ([9f0e86b](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/9f0e86bb60804990bc228cc116f8ca3ac7c29b17))
* **backend:** run migrations as a command ([#164](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/164)) ([492c48f](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/492c48f8c2727f7c4a3fc47f141f7edd44fa5aaa))
* **backend:** stamp trace ids on log lines and log one line per request ([#195](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/195)) ([3e84601](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/3e846014ca036138f28456e56f0d1f01c374b527))
* **backend:** trace database queries without their parameters ([#196](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/196)) ([86f098d](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/86f098d9151f880a4e45de7bf177a1621bdde15a))
* **backend:** turn readiness off, drain and flush in order on shutdown ([#197](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/197)) ([2036cd9](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/2036cd95365a2fa6c272e932f4cd437a2b85e188))


### Bug Fixes

* **backend:** log an error class where the error text can carry personal data ([#194](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/194)) ([e2ea2f1](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/e2ea2f11da2697962d8fc80801d2e44ebdc17012))
* **backend:** probe /healthz from the image healthcheck ([#190](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/190)) ([4225348](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/4225348f7b0ae9e48e06dc1495f9dfc50ec0d143))

## [0.4.1](https://github.com/c4u-tech/c4u-telinhasegura-platform/compare/backend-v0.4.0...backend-v0.4.1) (2026-11-26)


### Bug Fixes

* **legal:** date the terms and the privacy policy as they read now and ask curators to accept their term again ([#151](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/151)) ([c5bf22c](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/c5bf22c51a6721c642c287b9fb6463e3d2b763b2))

## [0.4.0](https://github.com/c4u-tech/c4u-telinhasegura-platform/compare/backend-v0.3.1...backend-v0.4.0) (2026-11-22)


### Features

* **curation:** compute the age band from the answers and keep a review's progress ([#137](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/137)) ([04024cc](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/04024cc5a9d10a2b926001bdec46a987bdaf5d15))
* **curation:** keep the video and the facts together through a review ([#139](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/139)) ([059953c](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/059953c4c83bbf2598979f828f5160afd6447bb1))
* **curation:** let an unsure answer bar the band and hold a moderator's publication to the video's end ([#138](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/138)) ([26dc0fa](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/26dc0fa21bd33edc946e7f71b3417ea25d7e6efd))

## [0.3.1](https://github.com/c4u-tech/c4u-telinhasegura-platform/compare/backend-v0.3.0...backend-v0.3.1) (2026-11-15)


### Bug Fixes

* **api:** publish what already meets a lowered approval threshold ([#122](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/122)) ([59ce57f](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/59ce57f7365a57be8c7eb1f88e30c4a171623408))

## [0.3.0](https://github.com/c4u-tech/c4u-telinhasegura-platform/compare/backend-v0.2.1...backend-v0.3.0) (2026-11-12)


### Features

* allow longer videos by age band and family sessions for films ([#102](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/102)) ([c515e27](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/c515e2760ac14a68c0238978f7296591f405a792))


### Bug Fixes

* **api:** keep the previous terms and consent valid for two weeks while the new app reaches the stores ([#104](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/104)) ([8996974](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/89969749d2adde45617cd69d8f89c73d81cb50b3))

## [0.2.1](https://github.com/c4u-tech/c4u-telinhasegura-platform/compare/backend-v0.2.0...backend-v0.2.1) (2026-11-08)


### Bug Fixes

* **backend:** update go-jose to v4.1.9 ([#95](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/95)) ([f1df460](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/f1df46091c1596adc7a3b3a2e42a2d85375ef439))

## [0.2.0](https://github.com/c4u-tech/c4u-telinhasegura-platform/compare/backend-v0.1.2...backend-v0.2.0) (2026-11-04)


### Features

* a clearer curation checklist, one step per group ([#30](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/30)) ([ec3de1c](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/ec3de1cf63f1377dac2386adf4b1293bd581febc))
* **api:** curation checklist, doubts, curator terms and approval audits ([#26](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/26)) ([9a24547](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/9a2454799816668da91143c7368bffaae5c1e4d7))
* **api:** keep the access record the law requires and expire stored records ([#19](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/19)) ([707f3bf](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/707f3bf44d7d791bb62e88107e927399b5ebc447))
* **api:** search YouTube for videos to suggest ([#79](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/79)) ([4cd4911](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/4cd49116d0d5accf02687a6f0ed334c4cbd2c4b6))
* authorize children's profiles again under the new consent terms ([#13](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/13)) ([3817b76](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/3817b76b8c282d0bb7879d8e6517660d85a9e201))
* publish the curation criteria and align the legal pages with the service ([#20](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/20)) ([de5dd81](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/de5dd8152c22d4ac0eccac8ce399e065e162a577))
* record the acceptance of the terms and privacy policy ([#14](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/14)) ([edec537](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/edec53759af8a7f751281cb2a9c18da98879ed23))


### Bug Fixes

* delete ended invitations, idle devices and expired email tokens ([#54](https://github.com/c4u-tech/c4u-telinhasegura-platform/issues/54)) ([937a660](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/937a660a6db499ffa1799ada24f267232b739a23))

## [0.1.2](https://github.com/c4u-tech/c4u-telinhasegura-platform/compare/backend-v0.1.1...backend-v0.1.2) (2026-10-17)


### Bug Fixes

* revoke a web-flow Apple authorization with its redirect URI ([52121b4](https://github.com/c4u-tech/c4u-telinhasegura-platform/commit/52121b49fc9c81168217159a3e753883b593fba0))

## 0.1.1 (2026-10-15)


### Bug Fixes

* **api:** keep Mailgun tracking off every message and send as noreply@coding4u.tech
