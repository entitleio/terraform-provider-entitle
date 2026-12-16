The Entitle provider allows you to manage your [Entitle](https://www.entitle.io) access, workflows, integrations, and policies within your Entitle environment using Infrastructure as Code.

## Use Cases
- **Just-in-Time Access**: Grant temporary elevated permissions for specific tasks
- **Break-Glass Access**: Provide emergency access with proper approval and audit trails
- **Onboarding/Offboarding**: Automate permission grants and revocations based on group membership
- **Compliance**: Maintain audit trails and enforce approval workflows
- **Cross-Application Access**: Bundle permissions across AWS, GCP, Azure, and SaaS applications

## Authentication

The provider requires an API key to authenticate with the Entitle API.

### Getting Your API Key

To obtain an API key:

1. Log in to your Entitle account
2. Navigate to **Org Settings** → **Tokens**
3. Click **Add**
4. Provide a name for the token
5. Copy the token immediately (it will only be shown once)
6. Store it securely in your secret management system

→ [View detailed instructions](https://docs.beyondtrust.com/entitle/docs/org-settings#tokens)

**Important**: API tokens are organization-level credentials. Treat them as sensitive secrets and never commit them to version control.

### Configuring the API Key

The API key can be provided in two ways:

**Option 1: Provider configuration block**
```terraform
provider "entitle" {
  api_key = var.entitle_api_key
}
```

**Option 2: Environment variable**
```bash
export ENTITLE_API_KEY="your-api-key-here"
```

### Regional Endpoints

Entitle provides different API endpoints based on your organization's region:

| Region           | Endpoint URL                | Usage                     |
|------------------|-----------------------------|---------------------------|
| **EU (Default)** | `https://api.entitle.io`    | European region (default) |
| **US**           | `https://api.us.entitle.io` | United States region      |
| **CA**           | `https://api.ca.entitle.io` | Canada region             |

**How to determine your region:**
- Check your Entitle login URL or contact your Entitle administrator
- Your organization's region is determined during initial setup
- If unsure, the default EU endpoint is `https://api.entitle.io`

The following environment variables can be used as an alternative to provider configuration:

| Environment Variable | Description |
|---------------------|-------------|
| `ENTITLE_API_KEY` | API key for authentication |
| `ENTITLE_API_ENDPOINT` | API endpoint URL |
| `ENTITLE_BULK_CHUNK_SIZE` | Maximum number of items per bulk API request, `1` to `1000` (default `1000`) |
| `ENTITLE_BULK_PARALLELISM` | Maximum number of concurrent requests per bulk operation, at least `1` (default `4`) |
| `ENTITLE_RETRY_MAX_ATTEMPTS` | Maximum attempts per API request on 429, 502/503/504 or network errors, `1` to `50` (default `10`) |
| `ENTITLE_RETRY_BUDGET` | Maximum total time per API request including retries, at least `1s`, e.g. `10m` (default `2m`) |

An invalid value in one of these variables (for example `ENTITLE_RETRY_BUDGET=10 minutes`) fails the provider configuration with an error naming the variable.

### Retries and Rate Limits

When the Entitle API rate-limits a request (`429`), is temporarily unavailable (`502`, `503`, `504`), or a network error occurs, the provider retries the request. Rate-limited requests are always retried. The other errors are retried for every request except creates, which the API may already have applied: reads, updates of a single object, deletes, and bulk updates (`entitle_*_settings`, `entitle_resource_tags`). When the API sends a `Retry-After` header, the provider waits at least as long as it asks (plus up to 25%), with no limit other than `budget`. Without it, the wait doubles after each attempt, from up to 2s to up to 64s, and each wait is picked at random between half and the full value. The randomness keeps the parallel requests of a large plan from all retrying at the same moment and getting rate-limited again together. Each attempt also has its own 30-second timeout. The optional `retry` block tunes how persistent this is:

```terraform
provider "entitle" {
  retry {
    max_attempts = 10    # attempts per request, including the first
    budget       = "2m"  # total time per request, including waits
  }
}
```

- When the next wait would not fit in `budget` (for example a `Retry-After` of 5 minutes with the default `2m` budget), the provider stops and reports the last response (for example the `429`) instead of a timeout.
- Raise `max_attempts` and `budget` for very large plans that are rate-limited; lower them to fail fast in interactive use.
- `max_attempts` must be between `1` and `50`, and `budget` a duration of at least `1s`.
- Values set in the block take precedence over the environment variables.

~> **Changed defaults:** Provider versions v3.0.3 to v3.3.0 tried a request at most 5 times within 3 minutes. The defaults are now 10 attempts within 2 minutes: more, faster retries for short rate-limit bursts, and a single request still blocks for at most about 2 minutes during a sustained `429` or an outage before the provider reports the error. A data source that reads several pages applies that limit to each page request. For very large, rate-limited plans, raise `budget` (for example to `"10m"`) so they finish instead of failing. To get the previous limits back, set the block below. Retries still differ slightly from those versions: a `Retry-After` longer than 64s is now honoured instead of being cut to 64s, `503` is now retried, and waits are randomized.

```terraform
provider "entitle" {
  retry {
    max_attempts = 5
    budget       = "3m"
  }
}
```

### Bulk Operations

Bulk resources such as `entitle_resource_tags`, `entitle_resource_settings`, `entitle_integration_settings` and `entitle_role_settings` change many entities with asynchronous bulk API jobs. The optional `bulk` block sets limits for all of them:

```terraform
provider "entitle" {
  bulk {
    chunk_size  = 1000 # items per bulk request
    parallelism = 4    # concurrent requests
  }
}
```

- `chunk_size` splits large ID lists into several bulk requests. It can be from `1` to `1000`, the most IDs the bulk API accepts in one request; larger values are rejected at plan time.
- `parallelism` limits the concurrent requests of each bulk operation, including the batched reads (100 IDs per request) bulk resources perform on refresh. It applies per resource: several bulk resources applied at once each use their own `parallelism`. List data sources (`entitle_roles`, `entitle_resources`, `entitle_integrations`) read their pages one after another and do not use it.
- Entitle runs one bulk operation per tenant at a time. While another one is running, the provider waits and retries with no attempt limit (every 2s, growing to 30s), until the operation's 60-minute timeout. So bulk jobs themselves run one after another.
- Each distinct change (for example "remove these maintainers", or one combination of settings) is a separate bulk operation, split into chunks of `chunk_size`. Operations run one after another, removals first.
- A bulk update that fails with a temporary error (`502`, `503`, `504` or a network error) is submitted again, within the `retry` settings. If the API had already accepted it, the same update runs a second time after the first job, which leaves the same result.
- Values set in the block take precedence over the environment variables; both default to the values shown above.
