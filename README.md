<!--
Copyright 2021-present Open Networking Foundation
SPDX-License-Identifier: Apache-2.0
-->
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/omec-project/simapp/badge)](https://scorecard.dev/viewer/?uri=github.com/omec-project/simapp)
[![GitHub latest release (SemVer)](https://img.shields.io/github/v/release/omec-project/simapp?sort=semver)](https://github.com/omec-project/simapp/releases)
[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](https://spdx.org/licenses/Apache-2.0.html)

# Simapp
## Sim subscription app for Aether
### Subscriber Configuration
- SIMApp can configure devices in 5G as well as in 4G.
- look for config/simapp.yaml file for all override options
- Update subscriber range for your usecase
- Make sure sub-provison-endpt points to webui (5g configpod service) or
config4g (4G configpod service)

### Optionaly simapp can be used to configure network slices in the 4G/5G network functions as well
- Update device-groups, network-slices as per your need

### Changing the configuration at run time
- SIMApp watches the file given with `-cfg` and sends the webui what changed: new, changed and
removed device groups and network slices, and new and removed subscribers. A changed key of an
existing subscriber is not sent
- Subscribers are sent first, then device groups and then network slices, also for a request to
`/synchronize`, which sends all the device groups and network slices again. A request the webui does
not answer, or answers with a server error, is retried, and what comes after it waits. A change of
the file interrupts the retries, so it can remove or correct what fails
- What the webui refuses does not hold up the rest. It is sent again with the next change of the file
or `/synchronize`, followed by the device groups and network slices that depend on it
- On Kubernetes, pass the file in the ConfigMap's volume and not a copy of it, which does not
change when the ConfigMap does

## Reach out to us through
1. #sdcore-dev channel in [ONF Community Slack](https://aether5g-project.slack.com/)
2. Extensive SD-Core documentation can be found at [SD-Core Documentation](https://docs.sd-core.aetherproject.org/index.html)
3. Raise Github issues
