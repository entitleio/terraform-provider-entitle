Applies the same settings to many Entitle resources at once using the asynchronous bulk API (`PATCH /public/v1/resources/bulk`). Use it to set the workflow, owner, maintainers or requestability of large groups of resources — for example every resource returned by an `entitle_resources` data source — without managing each one individually.

## Key Concepts

- **Only configured attributes are managed**: Only the attributes set in the configuration are sent. Everything else on the resources is left untouched. At least one of `requestable`, `workflow_id`, `owner`, `maintainers`, `additional_maintainers`, `inherit_workflow` or `inherit_owner` must be set.
- **Inherit from the integration**: `inherit_workflow = true` and `inherit_owner = true` clear the resources' own workflow or owner, so they use their integration's ("Integration default" in the Entitle UI). A resource that gets its own workflow or owner again shows as drift and is cleared on the next apply. Each conflicts with `workflow_id` / `owner`; `false` is the same as leaving it out.
- **Incremental updates**: Resources added to `resource_ids` receive every configured setting. Resources that stay only receive the settings that changed.
- **Removing an attribute stops managing it**: If an attribute is removed from the configuration, nothing is sent and its current value stays as it is.
- **Bulk & asynchronous**: IDs are split into chunks of `bulk.chunk_size` (provider setting). Each chunk is submitted as a bulk job and the provider waits until the job reports `completed`.
- **All-or-nothing per chunk**: If any ID in a chunk does not exist, belongs to an internal Entitle integration or cannot be edited — or if the workflow, owner or a maintainer cannot be found — the API rejects the whole chunk, nothing in it is applied, and the error lists the offending IDs.
- **One bulk operation per tenant**: Entitle runs bulk operations one at a time per tenant (across roles, resources and integrations). While another one is queued or running, the provider waits and retries automatically. Because of this, `bulk.parallelism` above `1` does not make bulk jobs run concurrently; it does speed up the batched reads described below.

## Maintainers

There are two mutually exclusive ways to manage maintainers:

- **`maintainers` (replace)**: The configured list becomes the exact maintainer list of every resource; existing maintainers not in the list are removed. An empty list (`maintainers = []`) removes all maintainers.
- **`additional_maintainers` (add)**: The configured maintainers are added and existing maintainers are kept. It works like `entitle_resource_tags`: before adding, the provider reads the affected resources (in the same batches) and records which maintainers it already had. Taking a maintainer out of the list, or a resource out of `resource_ids`, removes only the maintainers this resource added. The record is kept in the provider's private state, so it does not appear in plans.

Maintainers, like the owner, are given as a UUID or an email address. Other identifiers the API accepts, such as an EUID, are rejected at plan time: they cannot be matched against what the API returns, so every plan would show a change.

Switching from `additional_maintainers` to `maintainers` replaces the whole list, so the maintainers added earlier are removed unless they are in the new list. Switching from `maintainers` to `additional_maintainers` keeps the current list and adds to it; the maintainers set by the earlier replace count as pre-existing and are never removed.

## Removing Resources and Destroy

- **Removing an ID**: Removing an ID from `resource_ids` leaves that resource's settings as they are. Only additional maintainers this resource added are removed from it.
- **Destroy**: Destroying this resource (or removing the block) removes the `additional_maintainers` it added, from every resource it manages, the same way `entitle_resource_tags` removes its tags. Maintainers that were already there, or were added outside Terraform, stay. All settings (`requestable`, `workflow_id`, `owner`, and `maintainers` in replace mode) stay as they are in Entitle, the same as `entitle_role_synced`. Resources that no longer exist are skipped; those the API key may not edit are skipped with a warning and keep the maintainers. To stop managing the resource without removing anything, use a `removed` block with `lifecycle { destroy = false }` (Terraform 1.7+) or `terraform state rm`.

## Drift Detection

- **Every refresh reads every resource in batches**: Resources are read with the list endpoint, 100 IDs per request, with up to `bulk.parallelism` requests at a time — about 10 requests for 1,000 resources.
- **Changed settings are re-applied**: A resource whose configured settings differ — or that is missing one of the `additional_maintainers` — is shown as a change in the next plan, and apply sends every configured setting to that resource only.
- **Matching**: The owner and maintainers match by UUID or email, ignoring case. A maintainer must also match its `type` (`user` or `group`): a maintainer configured with the wrong type never matches and shows as drift on every plan. With `maintainers`, any extra maintainer is drift; with `additional_maintainers`, extra maintainers are ignored.
- **Unmanaged attributes are ignored**: Changes to attributes not set in the configuration are not drift.
- **Deleted resources**: A resource that no longer exists is dropped from state. If its ID is still in `resource_ids`, the next apply fails with a 404 listing that ID; remove it from the configuration.

## Error Handling

- **Failed create**: Nothing is saved to state, so the next apply creates the resource again. Additional maintainers added before the failure are removed first. Settings that were already applied are simply applied again. If that clean-up fails, a warning is shown and those maintainers are treated as pre-existing on the next apply.
- **Failed update**: State keeps every resource and additional maintainer the update may have touched, so the next refresh detects what was applied and the next apply finishes the change.
- **Timeout**: Each bulk operation, including waiting for other bulk operations to finish, times out after 60 minutes. An apply that makes several distinct changes (for example removing maintainers and changing settings, or different settings for different IDs) runs one bulk operation per change, each with its own 60 minutes. The timeout cannot be configured.
- **Resources deleted before apply or not editable**: If one of the resources no longer exists (for example, a sync deleted it between `terraform plan` and `terraform apply`), or the API key is not allowed to edit it (for example, its integration is outside the key's scope), the apply fails and names it. Set `skip_missing_ids = true` to skip such resources with a warning and apply the change to all others. Deleted resources drop out of state on the next refresh. Resources that cannot be edited keep their previous values; where those differ from the configuration they show as drift and are retried on every apply until the key may edit them or they are removed from the configuration. When removing additional maintainers this resource added, such resources are always skipped; those that cannot be edited are listed in a warning, because they keep what could not be removed.
- **Recovering without `skip_missing_ids`**: Re-run `terraform plan` and `terraform apply`. Bulk updates are idempotent and a re-apply with no changes sends no writes, so the run converges once `resource_ids` no longer contains deleted resources.
- **Keep the read-to-apply window short**: Run `terraform apply` directly instead of applying a saved plan created long before. Syncs that run in between are what remove resources.
- **Repeated warnings**: With `skip_missing_ids`, while `resource_ids` still contains deleted resources (for example, an external list that has not refreshed yet), every plan shows an in-place update and every apply repeats the warning. Remove them from the input to converge.
- **Resources added by a sync after the read** are only picked up on the next run.
- **Transient errors**: `429`, `502`, `503`, `504` and network errors are retried automatically, within the provider's `retry` settings. If the API had already accepted a bulk update before the error, the same update runs once more after the first job, with the same result. If an apply still fails on one of these errors, or on another `5xx` such as `500`, re-run it: changes that were already applied are simply applied again.

```terraform
resource "entitle_resource_settings" "example" {
  resource_ids     = data.entitle_resources.example.resources[*].id
  requestable      = false
  skip_missing_ids = true
}
```

~> **Note:** Do not manage the same setting on the same resource from both `entitle_resource_settings` and `entitle_resource` / `entitle_resource_synced`, or from two `entitle_resource_settings` resources — they will overwrite each other.

-> **Note:** If a resource drifts and is removed from `resource_ids` in the same change, Terraform plans no change for it. Additional maintainers added to it are removed by the next apply that changes this resource.

## Example Usage

### Set Workflow and Owner for All Resources of an Integration

```terraform
data "entitle_resources" "aws" {
  filter {
    integration_id = data.entitle_integration.aws.id
  }
}

resource "entitle_resource_settings" "aws" {
  resource_ids = data.entitle_resources.aws.resources[*].id
  workflow_id  = data.entitle_workflow.manager_approval.id
  owner        = "platform-owner@example.com"
  requestable  = true
}
```

### Replace Maintainers

```terraform
resource "entitle_resource_settings" "maintainers" {
  resource_ids = data.entitle_resources.aws.resources[*].id

  maintainers = [
    { type = "user", id = "alice@example.com" },
    { type = "group", id = "7d080bfa-9143-11ee-b9d1-0242ac120003" },
  ]
}
```

### Add Maintainers Without Removing Existing Ones

```terraform
resource "entitle_resource_settings" "on_call" {
  resource_ids = data.entitle_resources.aws.resources[*].id

  additional_maintainers = [
    { type = "group", id = "on-call@example.com" },
  ]
}
```

### Reset Workflow and Owner to the Integration Default

```terraform
resource "entitle_resource_settings" "aws_inherit" {
  resource_ids     = data.entitle_resources.aws.resources[*].id
  inherit_workflow = true
  inherit_owner    = true
}
```

### Make Resources Non-Requestable

```terraform
resource "entitle_resource_settings" "frozen" {
  resource_ids = [
    "7d080bfa-9143-11ee-b9d1-0242ac120001",
    "7d080bfa-9143-11ee-b9d1-0242ac120002",
  ]
  requestable = false
}
```

### Apply Settings to Every Resource of an Integration

`entitle_resources` returns every matching resource (the provider reads all pages), so its IDs can be passed directly, however many there are:

```terraform
data "entitle_resources" "aws" {
  filter {
    integration_id = data.entitle_integration.aws.id
  }
}

resource "entitle_resource_settings" "aws" {
  resource_ids = data.entitle_resources.aws.resources[*].id
  workflow_id  = data.entitle_workflow.manager_approval.id
}
```

## Notes

- `allowed_durations` is not supported yet, because the bulk API does not accept it
- `resource_ids` must contain at least one UUID; `additional_maintainers`, when set, at least one maintainer
- Import is not supported — declare the resource and apply
- Changing any attribute never replaces the resource; changes are applied in place
- To apply settings to integrations instead, use [`entitle_integration_settings`](integration_settings.md)
