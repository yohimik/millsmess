# Arena, Classroom and Staring Contest deployments

The games use the same Terraform configuration with separate identities, sites and regional groups. Staring Contest uses the defaults. Arena sets `GAME_DIR=arena` and `TF_VAR_game=arena` for the whole deployment. Set `TF_VAR_image_version` to the game release tag. The Arena manager groups are `arena-us` and `arena-eu`. The corresponding worker groups are `arena-us-2` and `arena-eu-2`. Classroom sets `GAME_DIR=classroom` and `TF_VAR_game=classroom`, with groups `classroom-us`, `classroom-eu` and their `-2` workers. Only Arena exposes the additional TCP and UDP gameplay port 42001. Its WebRTC media and data channels share ICE port 42000.

Set `TF_VAR_notary_connections_per_principal` to an integer from 1 to 16 (default 2). Notary counts each user’s active connections across all regions together. A newer connection replaces the oldest at the limit. Each live socket holds one private HTTP stream to Notary. A restart, stream interruption or timeout requires reconnection. Keep one active admission authority and drain the old revision on rollout.

The [infra Dispat package](dispat.yaml) shares the millsmess major and minor release group. Cloud DNS maps the game hostname to Notary on Cloud Run. Notary serves the public Cloud Storage objects and routes room links to the app shell. The public directory at `/regions` selects the initial region and lists regional WebSocket endpoints. Change `default_region` and increment `directory_revision` to change which region is preselected without relocating Notary.

Socket is the token-required WebSocket gateway at `/`. Notary serves `/ping`, `/graphql` and `/regions` publicly. Its verification, account and admission endpoints require a Google identity token for the Notary audience and configured Socket service account. Only Notary reads the signing secret. Each regional Inspector accepts private placement calls through internal ingress and a Socket-only Cloud Run invoker grant. All Cloud Run services scale to zero. A restart can lose pending lobby reservations or disconnect active grants.

The first authenticated placement wakes the regional Swarm manager, an `e2-micro` with one GiB of RAM and 0.25 sustained vCPU. It runs rooms too. Overlapping requests share a readiness probe, and every wake uses an absolute target of one VM. Inspector counts waiting connections once across retries. When the last one leaves before readiness, Inspector immediately requests size zero for the group it started. Compute Engine tears down any pending instance asynchronously. A returning player waits for the canceled VM to disappear before starting its replacement. Engine checks the group target before opening adapters, and Inspector checks it before admitting the first player to an idle Engine. Once the Engine is ready, its idle timer takes over. Each Container-Optimized OS VM accepts up to 32 sessions. It discovers its ephemeral address from metadata and advertises one Pion ICE port, 42000 over TCP and UDP. The VPC and host firewalls restrict port 8080 to the game subnets. No TURN server is configured. Only Classroom enables recording.

### Classroom recording

Apply the administrator [bootstrap](bootstrap/recordings.tf) before the first Classroom rollout. It creates private regional buckets `millsmess-classroom-recordings-us` and `millsmess-classroom-recordings-eu`, Cloud KMS RSA wrapping keys and the topics `classroom.mme.us.recordings` and `classroom.mme.eu.recordings`. If a newly created role is still propagating, replan and apply the remaining grants. Engine can create and read objects for retry verification and publish outcomes. The releaser reads the public keys. Neither role receives KMS decrypt access from this configuration. Each topic retains messages for a day and has no subscriptions.

The [runtime configuration](recordings.tf) sets `classroom_recording_encryption=false` for both US and EU. Engine writes directly playable MP4 files and readable JSON history. Bucket access stays private. Grant read access only to principals allowed to play recordings. Set the variable to true to mount the regional public key and enable MME1 envelopes for new files. The setting applies to newly started Engines. Existing files stay in their original format. Engine accepts Opus and VP8 and uses one FFmpeg worker for 320×240 H.264/AAC MP4. Both regions use `blackFrameRate=15` to show black during camera-off intervals and microphone-only recordings. Lifecycle rules target media after seven days and remaining objects after 30 days. Soft delete is disabled. The version pinned in Terraform and the [archive reader](../examples/classroom/archive/main.go) must match. Keep old versions available until their recordings expire. See [operator playback](../examples/classroom/README.md#inspect-an-archive).

Each node samples host CPU and available RAM every five seconds. Three consecutive samples of at least 60% CPU or RAM with active players wake one more node. Each slot has a single predecessor. CPU usage is normalized to sustained capacity. An idle worker stays available while its predecessor is occupied at 50% or above. Parents stay alive until their dependent groups are empty. Each region defaults to two slots including the manager. Increasing `engine_nodes` requires provisioning the new groups and extending the release account’s worker allowlist.

Inspector reserves seats before starting a finite room. Open classrooms account for occupied seats as students join and leave. It directs new rooms to a cooler node at pressure and lets the existing room grow in place up to its declared maximum. Socket resolves the private Engine ID from a fixed regional list. A room cannot be divided across nodes.

Arena disconnects a player after two minutes without new gameplay input. Other seats in the room remain active. Staring Contest has no input timeout. Engine checks for occupied seats every five seconds. After a minute idle it fences new admissions and requests a group size of zero. Termination releases the public IP and deletes the boot disk. Terraform ignores runtime group size. The deployment has no external load balancer, reserved IP or always-on VM. Storage, registry, DNS, secrets and service usage can still incur charges. Check group size and startup logs if a container never starts, since the idle timer runs in Engine.

Google Cloud Pub/Sub supplies one ordered topic and subscription per Engine slot. Docker Swarm runs one Engine task per VM with host networking, and one authenticated Redis task pinned to the regional manager. Redis binds to loopback and the manager’s private address with a 128 MiB dataset limit and no replicas, snapshots or append-only log. The manager generates the Redis password as a Swarm secret. On every cold start the manager writes a new Docker worker join token to the private bucket `millsmess-<game>-swarm` under `us` or `eu`. Workers read that object to join their regional manager. The [boot script](runtime.tf) requires the write to succeed even when only the manager starts. The bucket contains neither Terraform state nor Redis credentials. Access to TCP 2377, 6379 and 7946 and UDP 7946 and 4789 is restricted to Engine VMs and the regional subnet. Boot waits for a successful Redis ping. Stopping the VM discards the regional index, placement results and single-use admissions. Inspector uses the private Engine capacity and confirmation routes. Neither Cloud Run service connects to Redis. There is no separate managed Redis charge.

## Stateless Terraform rollouts

Every game release starts with empty local state. The [game imports](imports.tf) map existing resources to Terraform addresses. Dispat uses a temporary [override](rebuild/override.tf) for an import-only plan. It rejects any proposed cloud change before applying those imports to local state. This records the dependency of each managed group on its template before a second plan can replace templates. Combining import and replacement in one apply can cause Terraform to delete a template while the previous group version still uses it. For each Engine slot Terraform reads the managed instance group’s single active template, including when the group has zero running VMs. A missing resource, ambiguous template or denied read fails the plan. Terraform keeps ignoring runtime group size.

Dispat saves the plan and provider data in a private `infra/.terraform/rollout-<game>` directory. It checks the project, game and image version before pushing images and again before applying that exact plan. Every managed resource must be imported. Only Cloud Run services and managed instance groups may change in place. Only Engine templates may be replaced, with creation first. The Google provider leaves existing attribution labels unmanaged so a fresh import cannot trigger a domain mapping replacement. Terraform writes local state during apply. Dispat removes the directory on failed planning and on exit from apply. If a manual plan is abandoned or an image push fails, discard only that inactive rollout directory before replanning. Never reuse a plan after another deployment.

GitHub serializes releases. There is no remote state lock. Keep manual operations and releases for the same resources separate. After an interrupted apply, inspect the active groups and any unreferenced templates before replanning. Removing a declaration from the inventory leaves its cloud resource in place. Retire such resources explicitly.

### Administrator inventory and cutover

The [administrator imports](bootstrap/imports.tf) cover deployment identities, runtime enrollment buckets and Classroom recording resources. Use administrator credentials in an isolated working directory. From the repository root, prepare a read-only plan with the following commands.

```sh
admin=$(mktemp -d)
cp infra/bootstrap/*.tf infra/bootstrap/.terraform.lock.hcl "$admin/"
terraform -chdir="$admin" init -input=false -lockfile=readonly
terraform -chdir="$admin" plan -input=false -out=tfplan
```

For an approved change, review the plan before running `terraform -chdir="$admin" apply -input=false tfplan`. Discard the temporary directory afterward. For a completely new stack, provision from a clean copy without its `imports.tf`. For a partial expansion, omit only the new addresses from imports during administrator provisioning, then include them in every subsequent plan.

Before retiring the legacy `gs://millsmess-stare-tfstate` bucket, pause old workflows and verify all three game plans and the administrator plan. Do not migrate old state into these directories or apply old saved plans. After cutover, revoke the releaser’s legacy conditional object grants named `game-state-only`, `arena-state-only` and `classroom-state-only` on that bucket. These grants are outside the new inventory. Retain the old state versions until rollback and retention requirements are satisfied. The new workflow never deletes them.

## GitHub releases

The [bootstrap configuration](bootstrap/main.tf) is an administrator operation independent of game releases. It creates a deployment identity for manual runs of the release workflow on main in this repository. Store its provider name and service account email as GitHub Actions secrets `GCP_WIF_PROVIDER` and `GCP_RELEASER_SA`. Authentication uses GitHub OIDC. No private key is exported.

The game depends on the infra package. Infra validates both Terraform configurations. The game's publish stage plans the rollout, pushes images tagged with the release tag (for example `v1.0.0-rc.0`), applies the saved plan and publishes the static files. The release account can update the existing game services and regional instance templates and groups. The `millsmessArenaBoot` role allows disk creation and VM metadata, label and network tag updates. Separate bindings limit the release account to `arena-us-*`, `classroom-us-*` and `stare-us-*` in `us-central1-a` and `arena-eu-*`, `classroom-eu-*` and `stare-eu-*` in `europe-west1-b`. An administrator provisions new cloud resources and manages deployment permissions separately.

The first four-service rollout needs an administrator to provision the Notary service account and Cloud Run service, move secret access and the domain mapping, and restrict Inspector invocation. Publish the compatible images first. Apply the runtime configuration before refreshing the bootstrap grants for `stare-notary`. The existing release identity has update-only access to the previously provisioned services.

## Manual deployment

Use Terraform 1.12.2, jq, an authenticated gcloud account and a local Docker daemon. Run the following from the repository root. Validation needs provider downloads and no cloud credentials.

```sh
dispat run tf-check --package infra --since all
dispat compute --check
dispat status --strict
```

For the existing deployment, build the release, save and review the plan, then publish. Use a fresh RC image version for changes to a deployed container. The release build and publish stages read `DISPAT_NEW_VERSION`. Manual commands use the same release tag by default. To override it, export `TF_VAR_image_version` before planning and keep it through deployment.

```sh
dispat run deps --since all
export GOFLAGS="-overlay=$PWD/.dispat/workspace/overlay.json"
export GAME_DIR=staring-contest TF_VAR_game=stare
dispat run build --package "notary,inspector,socket,$GAME_DIR" --since all
dispat run tf-plan --package infra --since all
MILLSMESS_DEPLOY=millsmess dispat run deploy --package infra --since all
```

When moving the hostname from Socket to Notary, Terraform replaces `google_cloud_run_domain_mapping.site`. Schedule this change between matches. HTTPS may be unavailable until Cloud Run restores the mapping and certificate. Afterward, check `/`, `/regions` and a room link for each region.

The deploy stage builds linux/amd64 images, pushes the four images to the private Artifact Registry repository, applies the saved plan and uploads the HTML after its assets. New instances use the latest template. Deploy between matches because the lobby lives in memory. To publish only a rebuilt static client use `MILLSMESS_DEPLOY=millsmess dispat run site --package infra --since all`.

Project bootstrap requires Cloud Resource Manager, Compute Engine, Cloud Run, Artifact Registry, Pub/Sub, IAM, Cloud DNS, Secret Manager and Cloud Storage APIs and the delegated DNS zone. Provision the registry before the first image push and store a random 32-byte hex key without a trailing newline in the configured version of `stare-guest` (currently version 2). The service accounts and VM power permissions are managed in Terraform. Ordinary checks and builds do not publish or start cloud resources.
