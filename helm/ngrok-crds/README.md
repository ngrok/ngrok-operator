# ngrok Custom Resource Definitions

This Helm chart installs the ngrok Custom Resource Definitions (CRDs) for Kubernetes.

## Usage

### Prerequisites

[Helm](https://helm.sh) must be installed to use the charts.
Please refer to Helm's [documentation](https://helm.sh/docs) to get started.

### Installation

Once Helm has been set up correctly, add the repo as follows:

`helm repo add ngrok https://charts.ngrok.com`

If you had already added this repo earlier, run `helm repo update` to retrieve the latest versions of the packages.
You can then run `helm search repo ngrok` to see the charts.

To install the ngrok-crds chart:

`helm install ngrok-crds ngrok/ngrok-crds`

To uninstall the chart:

`helm delete ngrok-crds`

### Using with ngrok-operator

The `ngrok-operator` chart can install these CRDs automatically via the `installCRDs` value (enabled by default).
You only need to install this chart separately if you want to manage CRD lifecycle independently from the operator.

### Removing legacy CRDs

`legacy.install` defaults to `true`. Keep it enabled while upgrading the operator
from 0.25 to 1.0. Migrate manifests on 0.25 first, wait for every operator rollout
to finish on 1.0, and confirm that no legacy object retains an ngrok finalizer.
Then upgrade this chart with `legacy.install=false` (or
`ngrok-crds.legacy.install=false` in the operator chart).

Removal deletes all objects stored under the six legacy CRDs. A live Helm
upgrade refuses removal while any legacy object has an ngrok finalizer;
offline template rendering cannot enforce that check. Canonical and bindings
CRDs remain installed. See the [1.0 upgrade guide](../../docs/upgrading-to-1.0.md)
for sequencing, GitOps limitations, and manual CRD management.

## More Information

For more information about the ngrok Kubernetes Operator, see https://github.com/ngrok/ngrok-operator
