# Changelog

## infra/v1.0.0-rc.10 (2026-12-30)

### Fixes

- import group dependencies before replacing active Engine templates
  Use an import-only plan to rebuild the local dependency graph. Verify that
  the group references are present and that the rollout still covers the
  same inventory before publishing the game images.


## infra/v1.0.0-rc.9 (2026-12-30)

### Features

- import live resources into fresh Terraform state for each rollout
  Resolve active Engine templates from the managed groups and verify the saved plan before pushing images and applying changes. Keep administrator imports separate and document the cutover from GCS state.

### Fixes

- preserve imported domain mappings and bound game rollout changes


## infra/v1.0.0-rc.8 (2026-12-30)

### Fixes

- enable black camera-off video in US and EU Classroom recordings


## infra/v1.0.0-rc.7 (2026-12-30)

### Features

- enable direct Classroom downloads in the US and EU


## infra/v1.0.0-rc.6 (2026-12-30)

### Fixes

- allow the releaser to read Classroom KMS key metadata


## infra/v1.0.0-rc.5 (2026-12-29)

### Features

- provision regional Classroom archives, KMS keys and publisher-only topics


## infra/v1.0.0-rc.4 (2026-12-29)

### Features

- deploy Classroom with regional on-demand Swarm groups


## infra/v1.0.0-rc.3 (2026-12-29)

### Fixes

- disable COS Docker live restore before Swarm init and join


## infra/v1.0.0-rc.2 (2026-12-29)

### Fixes

- run regional Swarms on demand with private worker enrollment
