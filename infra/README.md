# Staring contest deployment

The [infra Dispat package](dispat.yaml) shares the fixed RC train. The site uses the existing `millsmess-dev` DNS zone in project `millsmess`. A global HTTPS load balancer serves the public Cloud Storage client, rewrites room URLs to the app shell and sends `/us/` and `/eu/` API requests to regional Cloud Run Socket services.

A single internal Cloud Run Inspector owns guest signing and live matchmaking. It starts a pre-provisioned VM for each region with authenticated demand. The Engine runs on Container-Optimized OS with a private control port and one public Pion ICE port, 42000 over TCP and UDP. The US and EU VMs have distinct public IPs. Each accepts up to 32 simultaneous sessions. The VPC and host firewalls restrict port 8080 to the game subnets. No TURN fallback is provided.

Inspector checks occupancy over the VPC. It waits one minute after the last regional connection closes before stopping the VM. The occupancy check protects sessions that outlive an Inspector restart. A stopped VM keeps its disk and IP. The always-on Inspector, load balancing, allocated addresses, disks, registry and storage can incur charges while no one plays.

Google Cloud Pub/Sub supplies an ordered topic and subscription per regional Engine. Each regional Engine VM runs one Redis container bound to loopback with a 128 MiB dataset limit, no replicas, snapshots or append-only log. Boot waits for a successful Redis ping. Stopping the VM discards the regional index, placement results and single-use admissions. Inspector uses the private Engine capacity and confirmation routes. Neither Cloud Run service connects to Redis. There is no separate managed Redis charge.

The sample runs both regional lobbies in one Inspector process and offers the US and EU choices in the client. The regional Inspector pools and configurable default described in the platform specification are a deployment target. The site bucket contains public assets only. Terraform state lives separately in the private versioned bucket `gs://millsmess-stare-tfstate` under `staring-contest`. Keep the Terraform plan, state and local credentials out of Git.

## GitHub releases

The [bootstrap configuration](bootstrap/main.tf) is an administrator operation with isolated Terraform state. It creates a deployment identity for manual runs of the release workflow on main in this repository. Store its provider name and service account email as GitHub Actions secrets `GCP_WIF_PROVIDER` and `GCP_RELEASER_SA`. Authentication uses GitHub OIDC. No private key is exported.

The game depends on the infra package. Infra saves the Terraform plan during the release build. The game's publish stage pushes images tagged with the release tag (for example `v1.0.0-rc.0`), applies the saved plan and publishes the static files. The release account can update the existing game services and VM metadata. An administrator provisions new cloud resources and manages deployment permissions separately.

## Manual deployment

Use Terraform 1.12.2, an authenticated gcloud account and a local Docker daemon. Validation needs provider downloads and no cloud credentials.

```sh
dispat run tf-check --package infra --since all
dispat compute --check
dispat status --strict --require-release
```

For the existing deployment, build the release, save and review the plan, then publish. Use a fresh RC image version for changes to a deployed container. The release build and publish stages read `DISPAT_NEW_VERSION`. Manual commands default to the deployed `1.0.0-rc.1`. For a new manual release export `TF_VAR_image_version` with the intended RC before planning and keep it through deployment.

```sh
dispat run build --package inspector,socket,staring-contest --since all
dispat run tf-plan --package infra --since all
MILLSMESS_DEPLOY=millsmess dispat run deploy --package infra --since all
```

The deploy stage builds linux/amd64 images, pushes the three images to the private Artifact Registry repository, applies the saved plan and uploads the HTML after its assets. A running VM loads updated metadata on its next boot. Deploy between matches because Inspector's guest key and lobby live in memory. To publish only a rebuilt static client use `MILLSMESS_DEPLOY=millsmess dispat run site --package infra --since all`.

Project bootstrap requires Compute Engine, Cloud Run, Artifact Registry, Pub/Sub, IAM, Cloud DNS and Cloud Storage APIs, the delegated DNS zone and the private state bucket. Provision the registry before the first image push. The service accounts and VM power permissions are managed in Terraform. Ordinary checks and builds do not publish or start cloud resources.
