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
| `ENTITLE_BULK_CHUNK_SIZE` | Maximum number of items per bulk API request (default `1000`) |
| `ENTITLE_BULK_PARALLELISM` | Maximum number of concurrent bulk API requests (default `4`) |
| `ENTITLE_RETRY_MAX_ATTEMPTS` | Maximum attempts per API request on 429, 502/503/504 or network errors (default `10`) |
| `ENTITLE_RETRY_BUDGET` | Maximum total time per API request including retries, e.g. `10m` (default `10m`) |

### Retries and Rate Limits

When the Entitle API rate-limits a request (`429`), is temporarily unavailable (`502`, `503`, `504`), or a network error occurs, the provider retries the request. Rate-limited requests are always retried. The other errors are retried only for requests that are safe to repeat: reads, deletes and bulk updates (`entitle_*_settings`, `entitle_resource_tags`), but not creates or single-object updates, which the API may already have applied. When the API sends a `Retry-After` header, the provider waits at least as long as it asks, with no limit other than `budget`. Without it, waits grow exponentially (2s, 4s, … up to 64s). Every wait is jittered, so the parallel requests of a large plan do not all retry at the same moment and get rate-limited again together. The optional `retry` block tunes how persistent this is:

```terraform
provider "entitle" {
  retry {
    max_attempts = 10    # attempts per request, including the first
    budget       = "10m" # total time per request, including waits
  }
}
```

- When the next wait would not fit in `budget` (for example a `Retry-After` of 15 minutes with the default `10m` budget), the provider stops and reports the last response (for example the `429`) instead of a timeout.
- Raise `max_attempts` and `budget` for very large plans that are rate-limited; lower them to fail fast in interactive use.
- Values set in the block take precedence over the environment variables.

~> **Changed defaults:** Provider versions v3.0.3 to v3.3.0 tried a request at most 5 times within 3 minutes. The defaults are now 10 attempts within 10 minutes, so a large, rate-limited plan finishes instead of failing. The flip side: during a sustained `429` or an outage, a single request can now block for up to 10 minutes before the provider reports the error, and a data source that reads several pages applies that limit to each page request. To get the previous behaviour back, set:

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

- `chunk_size` splits large ID lists into several bulk requests.
- `parallelism` limits concurrent API requests, including the batched reads (100 IDs per request) bulk resources perform on refresh.
- Entitle runs one bulk operation per tenant at a time. The provider waits and retries while another one is running, so bulk jobs themselves run one after another.
- A bulk update that fails with a temporary error (`502`, `503`, `504` or a network error) is submitted again, within the `retry` settings. If the API had already accepted it, the same update runs a second time after the first job, which leaves the same result.
- Values set in the block take precedence over the environment variables; both default to the values shown above.
