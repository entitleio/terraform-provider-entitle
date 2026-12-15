Adds a set of tags to many Entitle resources at once using the asynchronous bulk API (`PATCH /public/v1/resources/bulk`). Use it to tag large groups of resources — for example every resource returned by an `entitle_resources` data source — without managing each one individually.

## Key Concepts

- **Additive**: Only the tags listed in `tags` are managed. Other tags on the resources are left untouched.
- **Bulk & asynchronous**: IDs are split into chunks of `bulk.chunk_size` (provider setting). Each chunk is submitted as a bulk job and the provider waits until the job reports `completed`.
- **All-or-nothing per chunk**: If any ID in a chunk does not exist, belongs to an internal Entitle integration, or cannot be edited, the API rejects the whole chunk, nothing in it is applied, and the error lists the offending IDs.
- **One bulk operation per tenant**: Entitle runs bulk operations one at a time per tenant (across roles, resources and integrations). While another one is queued or running, the provider waits and retries automatically. Because of this, `bulk.parallelism` above `1` does not make bulk jobs run concurrently; it does speed up the batched reads described below.
- **Incremental updates**: Changing `resource_ids` or `tags` only sends the difference.

## Tag Ownership

The provider only removes tags it added itself.

- **Pre-existing tags are never removed**: Before adding tags — on create, and when IDs or tags are added later — the provider reads the affected resources (in the same batches) and records which of the tags it already had. Those tags are never removed by this resource. The record is kept in the provider's private state, so it does not appear in plans.
- **Removing an ID**: Removing an ID from `resource_ids` removes the tags Terraform added to that resource only.
- **Removing a tag**: Removing a tag from `tags` removes it from the resources where Terraform added it, and keeps it where it was pre-existing.
- **Destroy**: Destroying this resource (or removing the block) removes the tags Terraform added from all resources. Resources that no longer exist are skipped.
- **Re-added tags become managed**: If a pre-existing tag is removed outside Terraform and Terraform re-adds it, Terraform manages it from then on.
- **Stop managing without removing**: To keep the tags in Entitle, use `terraform state rm` or a `removed` block with `lifecycle { destroy = false }` (Terraform 1.7+).

## Drift Detection

- **Every refresh reads every resource in batches**: Resources are read with the list endpoint, 100 IDs per request, with up to `bulk.parallelism` requests at a time — about 10 requests for 1,000 resources.
- **Tag matching**: A tag counts as present only if it is among the resource's custom (user-defined) tags, spelled exactly the same: `Prod` and `prod` are different tags, and a system tag synced from the integration does not count. Configure tags exactly as they should appear in Entitle.
- **Missing tags are re-added**: A resource missing any of the tags is shown as a change in the next plan, and apply re-adds the tags to that resource only.
- **Extra tags are ignored**: Tags added outside Terraform do not cause drift.
- **Deleted resources**: A resource that no longer exists is dropped from state. If its ID is still in `resource_ids`, the next apply fails with a 404 listing that ID; remove it from the configuration.

## Error Handling

- **Failed create**: The resource is marked as tainted. The next apply removes the tags it added and creates it again.
- **Failed update**: State keeps every resource and tag the update may have touched, so the next refresh detects what was applied and the next apply finishes the change.
- **Timeout**: Each bulk operation, including waiting for other bulk operations to finish, times out after 60 minutes. An apply that makes several distinct changes (for example removing maintainers and changing settings, or different settings for different IDs) runs one bulk operation per change, each with its own 60 minutes. The timeout cannot be configured.
- **Resources deleted before apply or not editable**: If one of the resources no longer exists (for example, a sync deleted it between `terraform plan` and `terraform apply`), or the API key is not allowed to edit it (for example, its integration is outside the key's scope), the apply fails and names it. Set `skip_missing_ids = true` to skip such resources with a warning and apply the change to all others. Deleted resources drop out of state on the next refresh. Resources that cannot be edited keep their previous values; where those differ from the configuration they show as drift and are retried on every apply until the key may edit them or they are removed from the configuration. When removing tags this resource added, such resources are always skipped; those that cannot be edited are listed in a warning, because they keep what could not be removed.
- **Recovering without `skip_missing_ids`**: Re-run `terraform plan` and `terraform apply`. Bulk updates are idempotent and a re-apply with no changes sends no writes, so the run converges once `resource_ids` no longer contains deleted resources.
- **Keep the read-to-apply window short**: Run `terraform apply` directly instead of applying a saved plan created long before. Syncs that run in between are what remove resources.
- **Repeated warnings**: With `skip_missing_ids`, while `resource_ids` still contains deleted resources (for example, an external list that has not refreshed yet), every plan shows an in-place update and every apply repeats the warning. Remove them from the input to converge.
- **Resources added by a sync after the read** are only picked up on the next run.
- **Transient errors**: `429`, `502`, `503`, `504` and network errors are retried automatically, within the provider's `retry` settings. If the API had already accepted a bulk update before the error, the same update runs once more after the first job, with the same result. If an apply still fails on one of these errors, or on another `5xx` such as `500`, re-run it: changes that were already applied are simply applied again.

```terraform
resource "entitle_resource_tags" "example" {
  resource_ids     = data.entitle_resources.example.resources[*].id
  tags             = ["pci"]
  skip_missing_ids = true
}
```

~> **Note:** Do not manage the same tag on the same resource from both `entitle_resource_tags` and the `user_defined_tags` attribute of `entitle_resource` / `entitle_resource_synced` — they will overwrite each other. Two `entitle_resource_tags` resources may share a tag: the one created later treats it as pre-existing. If the one that added it is removed, the tag is removed too, and the other one re-adds it on its next apply.

-> **Note:** If a resource loses a tag outside Terraform and is removed from `resource_ids` in the same change, Terraform plans no change for it. Its tags are cleaned up by the next apply that changes this resource, or on destroy.

## Example Usage

### Tag All Resources of an Integration

```terraform
data "entitle_resources" "aws_policies" {
  filter {
    integration_id = data.entitle_integration.aws.id
  }
}

resource "entitle_resource_tags" "pci" {
  resource_ids = data.entitle_resources.aws_policies.resources[*].id
  tags         = ["pci", "sox"]
}
```

### Tag Every Policy of an Integration

`entitle_resources` returns every matching resource (the provider reads all pages), so its IDs can be passed directly, however many there are:

```terraform
data "entitle_resources" "aws_policies" {
  filter {
    integration_id = data.entitle_integration.aws.id
    types          = ["Policy"]
  }
}

resource "entitle_resource_tags" "pci" {
  resource_ids = data.entitle_resources.aws_policies.resources[*].id
  tags         = ["pci", "sox"]
}
```

### Tag an Explicit List of Resources

```terraform
resource "entitle_resource_tags" "payments" {
  resource_ids = [
    "7d080bfa-9143-11ee-b9d1-0242ac120001",
    "7d080bfa-9143-11ee-b9d1-0242ac120002",
  ]
  tags = ["payments"]
}
```

### Combine Several Sources

```terraform
data "entitle_resources" "prod" {
  filter {
    integration_id = data.entitle_integration.aws.id
    search         = "prod"
  }
}

data "entitle_resources" "billing" {
  filter {
    integration_id = data.entitle_integration.gcp.id
    search         = "billing"
  }
}

resource "entitle_resource_tags" "critical" {
  resource_ids = concat(data.entitle_resources.prod.resources[*].id, data.entitle_resources.billing.resources[*].id)
  tags         = ["critical"]
}
```

### Stop Managing Tags Without Removing Them

```terraform
removed {
  from = entitle_resource_tags.pci

  lifecycle {
    destroy = false
  }
}
```

### Tune Bulk Limits

Chunk size and concurrency are configured once for the whole provider:

```terraform
provider "entitle" {
  bulk {
    chunk_size  = 500
    parallelism = 2
  }
}
```

## Notes

- Both `resource_ids` and `tags` must contain at least one element; every ID must be a UUID
- Import is not supported — declare the resource and apply; tags that already exist are recorded as pre-existing
- Changing `resource_ids` or `tags` never replaces the resource; changes are applied in place
