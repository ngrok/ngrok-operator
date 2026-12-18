# Changelog

All notable changes to the ngrok-crds helm chart will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).


## 1.0.0-rc.1
**Full Changelog**: https://github.com/ngrok/ngrok-operator/compare/helm-chart-ngrok-crds-0.5.0...helm-chart-ngrok-crds-1.0.0-rc.1

Before upgrading, review the
[Helm chart 0.25 to 1.0 upgrade guide](../../docs/upgrading-to-1.0.md).
If you install this chart separately, upgrade it before the operator chart.

- Update CRDs Helm chart version to `1.0.0-rc.1`

### Breaking Changes
- Removed `spec.binding`, `status.bindingsIngressEndpoint` and the `bindings` feature from the `ngrok.com/v1` KubernetesOperator by @alex-bezek in [#973](https://github.com/ngrok/ngrok-operator/pull/973)
- The `ngrok.com/v1` CRDs no longer carry `helm.sh/resource-policy: keep`, so uninstalling this chart deletes them and their objects by @jackmcclary-ngrok and @alex-bezek in [#968](https://github.com/ngrok/ngrok-operator/pull/968), [#969](https://github.com/ngrok/ngrok-operator/pull/969), [#970](https://github.com/ngrok/ngrok-operator/pull/970), [#971](https://github.com/ngrok/ngrok-operator/pull/971), [#972](https://github.com/ngrok/ngrok-operator/pull/972), [#974](https://github.com/ngrok/ngrok-operator/pull/974)

### Changed
- The legacy `v1alpha1` CRDs are still served but no longer reconciled, and their deprecation warnings say so. They are removed in 1.1 by @jackmcclary-ngrok and @alex-bezek in [#968](https://github.com/ngrok/ngrok-operator/pull/968), [#971](https://github.com/ngrok/ngrok-operator/pull/971), [#972](https://github.com/ngrok/ngrok-operator/pull/972), [#974](https://github.com/ngrok/ngrok-operator/pull/974)

## 0.5.0
**Full Changelog**: https://github.com/ngrok/ngrok-operator/compare/helm-chart-ngrok-crds-0.4.0...helm-chart-ngrok-crds-0.5.0

Before upgrading, review the
[Helm chart 0.24 to 0.25 upgrade guide](../../docs/upgrading-to-0.25.md).
If you install this chart separately, upgrade it before the operator chart.

- Update CRDs Helm chart version to `0.5.0`

### Breaking Changes
- Removed the legacy `Domain.spec.resolves_to` field by @alex-bezek in [#873](https://github.com/ngrok/ngrok-operator/pull/873)
- Removed the deprecated CloudEndpoint `spec.trafficPolicyName` and `spec.trafficPolicy.policy` fields. `spec.trafficPolicy`, when set, must set exactly one of `inline` or `targetRef` by @alex-bezek in [#920](https://github.com/ngrok/ngrok-operator/pull/920)
- `Domain.spec.domain` is immutable by @jonstacks in [#889](https://github.com/ngrok/ngrok-operator/pull/889)

### Added
- `trafficpolicies.ngrok.com` CRD. `NgrokTrafficPolicy` is marked deprecated by @jackmcclary-ngrok in [#875](https://github.com/ngrok/ngrok-operator/pull/875)
- `ippolicies.ngrok.com` CRD by @jackmcclary-ngrok in [#892](https://github.com/ngrok/ngrok-operator/pull/892), [#913](https://github.com/ngrok/ngrok-operator/pull/913)
- `kubernetesoperators.ngrok.com` CRD by @alex-bezek in [#921](https://github.com/ngrok/ngrok-operator/pull/921)
- `domains.ngrok.com` CRD by @jackmcclary-ngrok in [#923](https://github.com/ngrok/ngrok-operator/pull/923)
- `agentendpoints.ngrok.com` CRD by @alex-bezek in [#929](https://github.com/ngrok/ngrok-operator/pull/929)
- `cloudendpoints.ngrok.com` CRD by @alex-bezek in [#930](https://github.com/ngrok/ngrok-operator/pull/930)
- `privateendpoints.ngrok.com` CRD for the private endpoints preview by @alex-bezek in [#912](https://github.com/ngrok/ngrok-operator/pull/912)
- `Domain.status.coveredByWildcardDomain` by @jonstacks in [#887](https://github.com/ngrok/ngrok-operator/pull/887)

### Changed
- The legacy `Domain` and `IPPolicy` (`ingress.k8s.ngrok.com/v1alpha1`) and `KubernetesOperator`, `AgentEndpoint`, and `CloudEndpoint` (`ngrok.k8s.ngrok.com/v1alpha1`) versions are marked deprecated, so `kubectl` warns when you use them. Use the `ngrok.com/v1` kinds by @jackmcclary-ngrok and @alex-bezek in [#913](https://github.com/ngrok/ngrok-operator/pull/913), [#921](https://github.com/ngrok/ngrok-operator/pull/921), [#923](https://github.com/ngrok/ngrok-operator/pull/923), [#929](https://github.com/ngrok/ngrok-operator/pull/929), [#930](https://github.com/ngrok/ngrok-operator/pull/930)
- The six `ngrok.com/v1` CRDs carry `helm.sh/resource-policy: keep`, so a rollback cannot delete them or the objects stored under them. `helm uninstall` leaves them behind; delete them by hand after uninstalling by @jackmcclary-ngrok and @alex-bezek in [#913](https://github.com/ngrok/ngrok-operator/pull/913), [#921](https://github.com/ngrok/ngrok-operator/pull/921), [#923](https://github.com/ngrok/ngrok-operator/pull/923), [#929](https://github.com/ngrok/ngrok-operator/pull/929), [#930](https://github.com/ngrok/ngrok-operator/pull/930)
- Bare plural names such as `kubectl get domains` or `kubectl get kubernetesoperators` can now match either the legacy or the `ngrok.com/v1` kind. Name the group in scripts, for example `domains.ngrok.com` by @jackmcclary-ngrok and @alex-bezek in [#913](https://github.com/ngrok/ngrok-operator/pull/913), [#921](https://github.com/ngrok/ngrok-operator/pull/921), [#923](https://github.com/ngrok/ngrok-operator/pull/923), [#929](https://github.com/ngrok/ngrok-operator/pull/929), [#930](https://github.com/ngrok/ngrok-operator/pull/930)
- Regenerated the `BoundEndpoint` CRD for `ngrok-api-go` v9 by @jonstacks in [#886](https://github.com/ngrok/ngrok-operator/pull/886)

## 0.4.0
**Full Changelog**: https://github.com/ngrok/ngrok-operator/compare/helm-chart-ngrok-crds-0.3.0...helm-chart-ngrok-crds-0.4.0

Before upgrading, review the
[Helm chart 0.23 to 0.24 upgrade guide](../../docs/upgrading-to-0.24.md).

- Update CRDs Helm chart version to `0.4.0`

Moving `0.4.0-rc.2` to `0.4.0`. See the `0.4.0-rc.1` and `0.4.0-rc.2` notes below for changes.

## 0.4.0-rc.2
**Full Changelog**: https://github.com/ngrok/ngrok-operator/compare/helm-chart-ngrok-crds-0.4.0-rc.1...helm-chart-ngrok-crds-0.4.0-rc.2

- Update CRDs Helm chart version to `0.4.0-rc.2`

### Fixed
- Regenerated `KubernetesOperator` CRD to include the legacy `enabledFeatures` string field used by the rollback-safe dual-write shim by @alex-bezek in [#865](https://github.com/ngrok/ngrok-operator/pull/865)

## 0.4.0-rc.1
**Full Changelog**: https://github.com/ngrok/ngrok-operator/compare/helm-chart-ngrok-crds-0.3.0...helm-chart-ngrok-crds-0.4.0-rc.1

For upgrade steps and required manifest migrations, see the
[Helm chart 0.23 to 0.24 upgrade guide](../../docs/upgrading-to-0.24.md).

- Update CRDs Helm chart version to `0.4.0-rc.1`

### Breaking Changes
- Set up passive migrations to let CloudEndpoints reference NgrokTrafficPolicy resources under the new API group by @alex-bezek in [#823](https://github.com/ngrok/ngrok-operator/pull/823)
- Migrated default metadata handling from the legacy kubernetes-ingress-controller by @alex-bezek in [#838](https://github.com/ngrok/ngrok-operator/pull/838)
- Overhauled KubernetesOperator status: replaced phase enums with structured Conditions and added structured drain reporting by @alex-bezek in [#846](https://github.com/ngrok/ngrok-operator/pull/846)
- Cleaned up Domain and IPPolicy status: dropped spec-duplicated fields and the dead `Progressing` condition by @alex-bezek in [#851](https://github.com/ngrok/ngrok-operator/pull/851)
- Tightened CRD field validation, added `omitempty` on optional fields, and fixed Domain schema issues by @alex-bezek in [#843](https://github.com/ngrok/ngrok-operator/pull/843)
- Restricted `clientCertificateRefs` on AgentEndpoint to same-namespace secrets by @jonstacks in [#826](https://github.com/ngrok/ngrok-operator/pull/826). Reported by [@thesecguy45](https://github.com/thesecguy45).
- Support `map[string]string` for CRD metadata fields (K8SOP-295) by @alex-bezek in [#858](https://github.com/ngrok/ngrok-operator/pull/858)

### Added
- Support agent TLS termination on AgentEndpoint by @jonstacks in [#814](https://github.com/ngrok/ngrok-operator/pull/814)
- Added top-level `status.observedGeneration` to all CRDs by @alex-bezek in [#845](https://github.com/ngrok/ngrok-operator/pull/845)
- Added additional CRD status fields and validation by @alex-bezek in [#850](https://github.com/ngrok/ngrok-operator/pull/850)

### Changed
- Replaced `NgrokTrafficPolicy.status.policy` with `Ready`/`Valid` conditions and added printer columns by @alex-bezek in [#852](https://github.com/ngrok/ngrok-operator/pull/852)

## 0.3.0
**Full Changelog**: https://github.com/ngrok/ngrok-operator/compare/helm-chart-ngrok-crds-0.2.1...helm-chart-ngrok-crds-0.3.0

Moving `0.3.0-rc.1` to `0.3.0`. See the `0.3.0-rc.1` notes below for changes.

## 0.3.0-rc.1
**Full Changelog**: https://github.com/ngrok/ngrok-operator/compare/helm-chart-ngrok-crds-0.2.1...helm-chart-ngrok-crds-0.3.0-rc.1

- Update CRDs Helm chart version to `0.3.0-rc.1`

### Breaking Changes
- Renamed `URI` field to `URL` across CRDs for consistency by @sabrina-ngrok in [#779](https://github.com/ngrok/ngrok-operator/pull/779)

### Added
- Show Ready Condition's reason and message in `-o wide` output for CRDs by @alex-bezek in [#772](https://github.com/ngrok/ngrok-operator/pull/772)

### Fixed
- Fix ProxyProtocolVersion kubebuilder enum validation to use string values instead of integers by @copilot-swe-agent in [#792](https://github.com/ngrok/ngrok-operator/pull/792)
- Fix misc CRD annotation and validation issues by @alex-bezek in [#803](https://github.com/ngrok/ngrok-operator/pull/803)

## 0.2.1
**Full Changelog**: https://github.com/ngrok/ngrok-operator/compare/helm-chart-ngrok-crds-0.2.0...helm-chart-ngrok-crds-0.2.1

- Update CRDs Helm chart version to `0.2.1`


### Added
- Updated `controller-gen` version and regenerated `CRDs` by @jonstacks in [#767](https://github.com/ngrok/ngrok-operator/pull/767)


## 0.2.0
**Full Changelog**: https://github.com/ngrok/ngrok-operator/compare/helm-chart-ngrok-crds-0.1.0...helm-chart-ngrok-crds-0.2.0

- Update CRDs Helm chart version to `0.2.0`

### Breaking Changes
- Remove the deprecated cloud endpoint domain status by @alex-bezek in [#727](https://github.com/ngrok/ngrok-operator/pull/727)


### Added

- feat: support Domain `resolves_to` field by @andrew-harris-at-ngrok in [#746](https://github.com/ngrok/ngrok-operator/pull/746)
- Allow helm uninstall to be configured to handle cleaning up api resources by @alex-bezek in [#750](https://github.com/ngrok/ngrok-operator/pull/750)

### Fixed

- Fix invalid kubebuilder code gen markers by @alex-bezek in [#734](https://github.com/ngrok/ngrok-operator/pull/734)
- Add better kubebuilder type annotations to some status condition fields by @alex-bezek in [#728](https://github.com/ngrok/ngrok-operator/pull/728)

## 0.1.0

Initial release of the ngrok-crds Helm chart.

- feat: Split ngrok-operators CRDs into their own chart by @jonstacks in [#732](https://github.com/ngrok/ngrok-operator/pull/732)
