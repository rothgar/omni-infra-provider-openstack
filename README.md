# [Use pjsinka/omni-infra-provider-openstack instead](https://github.com/pjsinka/omni-infra-provider-openstack)

:warning: This is not an official Siderolabs provider. Only run this if you liking being woken up at 2:00 AM. :warning:

An [Omni](https://omni.siderolabs.com/) infrastructure provider that provisions [Talos Linux](https://www.talos.dev/) VMs on OpenStack. It automatically manages the full lifecycle: uploading Talos images to Glance, creating Nova instances, and cleaning up on deprovisioning.

## Prerequisites

- An Omni account
- `omnictl` CLI installed
- An OpenStack cloud with API access (Nova, Glance, Neutron)
- OpenStack application credentials
- Docker (to run the provider)

## Setup

### 1. Create the infrastructure provider in Omni

```bash
omnictl infraprovider create openstack
```

This outputs the service account key. Save it to a `.env` file.   

### 2. Get OpenStack application credentials

Create application credentials in your OpenStack dashboard (Identity > Application Credentials) or via CLI:

```bash
openstack application credential create omni-infra-provider --unrestricted
```
Save the OpenStack credentials to the `.env` file. You should have the following environment variables.

```bash
OS_AUTH_URL=https://your-openstack:5000
OS_APPLICATION_CREDENTIAL_ID=<credential-id>
OS_APPLICATION_CREDENTIAL_SECRET=<credential-secret>
OS_REGION_NAME=RegionOne
```

### 4. Run the provider

```bash
docker run -d --name omni-infra-provider-openstack \
  --env-file .env \
  ghcr.io/rothgar/omni-infra-provider-openstack:latest --os-insecure
```

> Remove `--os-insecure` if your OpenStack endpoint has a valid TLS certificate.

### 5. Create a machine class

Create a file `machineclass.yaml`:

```yaml
metadata:
  namespace: default
  type: MachineClasses.omni.sidero.dev
  id: openstack
spec:
  autoprovision:
    providerid: openstack
    providerdata: |
      flavor: gen2.medium
      network: External
```

Set `flavor` and `network` to match your OpenStack environment. Apply it:

```bash
omnictl apply -f machineclass.yaml
```

### 6. Create a cluster

Create a file `cluster-template.yaml`:

```yaml
kind: Cluster
name: my-cluster
kubernetes:
  version: v1.35.3
talos:
  version: v1.13.0
---
kind: ControlPlane
machineClass:
  name: openstack
  size: 1
---
kind: Workers
name: workers
machineClass:
  name: openstack
  size: 2
```

Apply it:

```bash
omnictl cluster template sync -f cluster-template.yaml
```

The provider will automatically:
1. Generate a Talos schematic
2. Upload the Talos OpenStack image to Glance (cached for reuse)
3. Create Nova instances with the correct flavor, network, and cloud-init config
4. Report machine status back to Omni

## Configuration

### Provider flags / environment variables

| Flag | Env Var | Description |
|------|---------|-------------|
| `--omni-api-endpoint` | `OMNI_ENDPOINT` | Omni API endpoint |
| `--omni-service-account-key` | `OMNI_SERVICE_ACCOUNT_KEY` | Omni service account key |
| `--os-auth-url` | `OS_AUTH_URL` | OpenStack Keystone auth URL |
| `--os-application-credential-id` | `OS_APPLICATION_CREDENTIAL_ID` | Application credential ID |
| `--os-application-credential-secret` | `OS_APPLICATION_CREDENTIAL_SECRET` | Application credential secret |
| `--os-region-name` | `OS_REGION_NAME` | OpenStack region |
| `--os-insecure` | | Skip TLS verification for OpenStack API |
| `--insecure-skip-verify` | | Skip TLS verification for Omni API |
| `--id` | | Provider ID (default: `openstack`) |
| `--provider-name` | | Display name in Omni UI (default: `OpenStack`) |

### Machine class schema

The `providerdata` in the machine class supports:

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `flavor` | string | yes | OpenStack flavor name (e.g., `m1.large`, `gen2.medium`) |
| `network` | string | yes | OpenStack network name or UUID |

## Cleanup

To delete a cluster and its VMs:

```bash
omnictl cluster template delete -f cluster-template.yaml
```

The provider will automatically delete the Nova instances. Glance images are left cached for future use.

## Building from source

```bash
# Build binary
make build

# Build container
make docker-build

# Run locally
make run
```
