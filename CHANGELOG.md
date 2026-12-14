# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.0.0](https://github.com/syntasso/kratix-go/compare/v0.3.0...v1.0.0) (2026-12-14)


### ⚠ BREAKING CHANGES

* ResourceInterface now needs Get and UpdateStatus instead of Patch, and PublishStatus errors on the fields above.

### Bug Fixes

* build the system test pipeline with Go 1.25 ([7a22726](https://github.com/syntasso/kratix-go/commit/7a227263d6ebc82786c45ddf65e3039f62b955ac))
* keep Kratix's conditions in PublishStatus and refuse fields Kratix owns ([#27](https://github.com/syntasso/kratix-go/issues/27)) ([9069cfb](https://github.com/syntasso/kratix-go/commit/9069cfb212daa45025d67f4ce9e1bf31223ef7fb))

## [0.3.0](https://github.com/syntasso/kratix-go/compare/v0.2.0...v0.3.0) (2026-04-01)


### Features

* helpers for workflow control file ([#22](https://github.com/syntasso/kratix-go/issues/22)) ([93a7d4d](https://github.com/syntasso/kratix-go/commit/93a7d4d0be855e1eff966657aceb8bae849bff4b))

## [0.2.0](https://github.com/syntasso/kratix-go/compare/v0.1.0...v0.2.0) (2025-10-29)


### Features

* add new workflow helper functions ([c0febe8](https://github.com/syntasso/kratix-go/commit/c0febe8cfab44db2fb060a9a106143ad08cc8ec8))
* use merge patch to update status ([9bb8f62](https://github.com/syntasso/kratix-go/commit/9bb8f6283a9ca06fa40aef62f4e0ebc4cc508e79))


### Bug Fixes

* use correct destination selectors file name ([96bd778](https://github.com/syntasso/kratix-go/commit/96bd778f6a6e8da39684bc24f58d2197dc9c225e))
* use the correct destination selectors path ([1ab8909](https://github.com/syntasso/kratix-go/commit/1ab89094cf3c131dd72063eea59b8cb04242cb3f))

## [0.1.0](https://github.com/syntasso/kratix-go/compare/v0.1.0...v0.1.0) (2025-08-12)


### Features

* golang sdk initial implementation ([#3](https://github.com/syntasso/kratix-go/issues/3)) ([56da054](https://github.com/syntasso/kratix-go/commit/56da05477fadfec57198c2064abbe1c0c1567a09))
* initial SDK implementation ([72d606f](https://github.com/syntasso/kratix-go/commit/72d606f6b8ff7926a35da7a659895153ffe1ad27))


### Bug Fixes

* correct returned type in GetStatus and update packages ([7667c60](https://github.com/syntasso/kratix-go/commit/7667c6021e6f64fae2266627af912620cc39bd9b))
* release please config [skip ci] ([a3aa65b](https://github.com/syntasso/kratix-go/commit/a3aa65b8505ac4d9eaed85c3e5a1748eb9913b79))

## [Unreleased]

### Added
- Initial release of kratix-go SDK

### Changed

### Deprecated

### Removed

### Fixed

### Security
