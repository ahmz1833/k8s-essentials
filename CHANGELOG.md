# Changelog

## [0.5.0](https://github.com/ahmz1833/k8s-essentials/compare/v0.4.1...v0.5.0) (2027-01-01)


### Features

* **tenant:** opt into default deny for all tenant traffic ([3aa4c69](https://github.com/ahmz1833/k8s-essentials/commit/3aa4c6995f99877802711383e674cc47a07360de))
* **tenant:** opt into default deny for all tenant traffic ([e14441e](https://github.com/ahmz1833/k8s-essentials/commit/e14441e54e08e0f06b867579bf3ccbc2238c74cd))


### Bug Fixes

* **web:** update minimatch to clear the audit check ([98aa0f7](https://github.com/ahmz1833/k8s-essentials/commit/98aa0f79481b88922f3c26b1e52f512a1107899f))

## [0.4.1](https://github.com/ahmz1833/k8s-essentials/compare/v0.4.0...v0.4.1) (2026-12-26)


### Bug Fixes

* preview a feature together with its new operator ([#10](https://github.com/ahmz1833/k8s-essentials/issues/10)) ([6515a0b](https://github.com/ahmz1833/k8s-essentials/commit/6515a0b21fa47f12707502ead1cc38b31ba7a3c0))

## [0.4.0](https://github.com/ahmz1833/k8s-essentials/compare/v0.3.0...v0.4.0) (2026-12-25)


### Features

* back up PostgreSQL to S3 and keep a distant copy ([#7](https://github.com/ahmz1833/k8s-essentials/issues/7)) ([cfdf951](https://github.com/ahmz1833/k8s-essentials/commit/cfdf951fb3c475f0f0251e3076a7a662aca4fc33))

## [0.3.0](https://github.com/ahmz1833/k8s-essentials/compare/v0.2.0...v0.3.0) (2026-12-25)


### Features

* choose the nodes for log collection and databases ([#5](https://github.com/ahmz1833/k8s-essentials/issues/5)) ([4c3a0ef](https://github.com/ahmz1833/k8s-essentials/commit/4c3a0ef5eb5b6b989aa5e8e69b99b260fcebc3c9))

## [0.2.0](https://github.com/ahmz1833/k8s-essentials/compare/v0.1.0...v0.2.0) (2026-12-25)


### Features

* pull images and Grafana's plugin from mirrors ([#3](https://github.com/ahmz1833/k8s-essentials/issues/3)) ([38e2b54](https://github.com/ahmz1833/k8s-essentials/commit/38e2b54015a1ade76e4a22adcd7550541be8d640))

## 0.1.0 (2026-12-25)


### Features

* add ArvanCloud and CDN.ir DNS webhooks to the catalog ([2314565](https://github.com/ahmz1833/k8s-essentials/commit/2314565b631838f8369e98a0fa90ac5d6089aca8))
* add storage and database operators to the catalog ([166e1d1](https://github.com/ahmz1833/k8s-essentials/commit/166e1d1395a59bbd8a301300ebbc32297cba3714))
* add tenants and check dependencies before installing ([5ae6532](https://github.com/ahmz1833/k8s-essentials/commit/5ae6532362714ca3e4428f2de14923ae4b73a0d7))
* add the local web server behind the UI ([3197657](https://github.com/ahmz1833/k8s-essentials/commit/3197657861ccd6b5886acffcece1104c5bd63c33))
* add the platform chart ([eb4d4ba](https://github.com/ahmz1833/k8s-essentials/commit/eb4d4ba81090b861aad951e5613cafedf42c910a))
* complete the operator catalog ([0c37f53](https://github.com/ahmz1833/k8s-essentials/commit/0c37f5331ff54e7020d3882b9a899c272d034df7))
* defragment etcd with etcd-defrag ([96cd55e](https://github.com/ahmz1833/k8s-essentials/commit/96cd55eb4136d55f01da10a934f0586f4847f10c))
* install the platform and export plain Helm scripts ([122e5b2](https://github.com/ahmz1833/k8s-essentials/commit/122e5b29dc9ed700acf3566577669173581b60e4))
* issue, rotate and revoke access for people and pipelines ([63eeb82](https://github.com/ahmz1833/k8s-essentials/commit/63eeb8260d57c517747b3f82d164b09fc261fe8f))
* manage clusters from your own repository ([3648bed](https://github.com/ahmz1833/k8s-essentials/commit/3648bedb12a7ba50567045a14baa0124f8b9eaee))
* manage clusters in a local web UI ([339e41e](https://github.com/ahmz1833/k8s-essentials/commit/339e41e7427a1602610a0b75069306408e970c1d))
* preview and install operators with diff and apply ([a9e8c78](https://github.com/ahmz1833/k8s-essentials/commit/a9e8c78998cd367d68f54ff22133d5240ed27bd9))
* update kube-netcheck to 0.2.0 ([fc95833](https://github.com/ahmz1833/k8s-essentials/commit/fc95833cc4c4e54d0b30425dc3c83cbeb27f348e))
* validate the operator catalog against a schema ([0ae3abe](https://github.com/ahmz1833/k8s-essentials/commit/0ae3abe08e130aaf407a2f5c37b54eb641cc19b4))


### Bug Fixes

* keep data and writes safe through node loss, resizes and uninstalls ([e33f0df](https://github.com/ahmz1833/k8s-essentials/commit/e33f0df77e6699b240d9a60e710f73ce753c5932))
* keep JuiceFS metadata backups running above one million files ([72c0280](https://github.com/ahmz1833/k8s-essentials/commit/72c0280ca4037100cf310e63d1ced8a29303a0f7))
* keep the UI's token, edits and questions safe ([d49a354](https://github.com/ahmz1833/k8s-essentials/commit/d49a354d39c7595e980062dbe780c67971c5473b))
* never overwrite edits made during an access change ([91f8fe2](https://github.com/ahmz1833/k8s-essentials/commit/91f8fe2ec4146c292a0e913eff1b54b80669b92c))
* repair a damaged chart cache ([149da1f](https://github.com/ahmz1833/k8s-essentials/commit/149da1f7e471547e9f331fad6eb5f8997b9277ba))
