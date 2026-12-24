# Fe3dr chef onboarding assistant

This is the implementation and activation plan for menu onboarding. The code and AWS templates are in this repository. No live agent, model entitlement, queue, schema change or search subscription is implied by their presence.

## Decisions

Run the photo coach as a loopback sidecar in the warm private API ECS Fargate service. Each review is a request to a running process. Launching a task for every upload would add placement and startup latency. Lambda would also need a different packaging and invocation path for the ADK, native image library and potentially multi-megabyte responses. The trade-off is that warm tasks cost money while idle. The agent shares API autoscaling. Measure idle time, concurrency and peak memory at maximum image size. Use more than one task across zones for availability where required.

Use a second ECS service for the slower market work. It long-polls SQS. A single EventBridge Scheduler rule sends an empty-of-business-data wake-up every minute. The worker can be shared by many kitchens. Postgres holds a separate durable comparison session for each kitchen and normalized request. Neither service requires Temporal or Lambda.

| Work | AWS execution model |
| --- | --- |
| Scheduled work | EventBridge Scheduler → SQS → worker, with a dead-letter queue |
| Reminders and support or FSSAI deadlines | A minute tick checks due state in Postgres |
| Notifications | Existing transactional outbox and NATS consumers |
| Payment and refund retries | Postgres state and provider idempotency keys |

Only the menu comparison path is implemented here. The other rows describe the platform direction. Existing workflows elsewhere in the repository are unchanged.

## Chef journey

1. Select one or more dish photos in the vendor portal or take/select a photo in the vendor app. The picker explains the AI check and asks for food only. Identity, FSSAI, bank, kitchen and profile uploads stay outside this flow.
2. For each selected photo, the client requests a review before the standard upload. The portal handles up to five in order. The agent classifies lighting and drafts a name and description in one call. It can recommend a retake for blur, cropping or private content. That advice is fallible. The image must be sent to the model before it can flag faces.
3. Compare the original and adjustment. Choose one or discard the photo. The separate draft control defaults off. Only blank fields can be filled. Review ingredients, dietary labels, allergens, serving size, category and price yourself. The model cannot publish, approve, set prices or edit stored images.
4. Enter a weight such as 250 g and choose **Compare prices**. Local matches return immediately. If a public lookup is pending, repeat the comparison after a minute. The same chef can retrieve the result from another device by entering the same query that UTC day. There is no need to wait before saving.
5. Saving uses the existing menu and moderation flow. In mobile edit mode, choosing a photo uploads it immediately. New items queue chosen photos until the API returns an item ID. Closing the editor loses unsubmitted photo choices. Existing text draft behavior remains in place. A failed or disabled model leaves the original available.

## Data flow and ownership

```mermaid
flowchart LR
  Chef[Vendor app or portal] --> BFF[Authenticated BFF]
  BFF --> API[Fe3dr Go API]
  API -->|temporary bytes| Coach[Private ECS photo coach]
  Coach -->|ADK AgentRunner| Gateway[Solo model gateway]
  Gateway --> Model[Gemini Flash Lite or compatible vision alias]
  API -->|approved choice only| Storage[Existing menu image storage]
  API -->|read public prices| DB[(Postgres)]
  API -->|chef scoped lookup| DB
  Timer[EventBridge Scheduler] --> Queue[SQS]
  Queue --> Worker[ECS market worker]
  Queue --> DLQ[Dead letter queue]
  Worker -->|claim and finish| DB
  Worker -->|allowlisted terms| Search[Brave Search and Wikipedia]
```

The agent definition, image processing and private HTTP boundary live in [chef_agent/main.py](../apps/chef-agent/src/chef_agent/main.py). The deployed product tenant is fixed to **fe3dr**. Every call creates a new ADK run with a single image, no persistent conversation, no tools and no cross-user memory. Only the pooled model provider is shared. Market lookup and governance are server capabilities, kept outside the model's authority. The gateway must authorize the Fe3dr workload and support OpenAI-compatible vision input and structured output. Configure a reviewed alias there. The workload exchanges its dedicated Cognito credentials for a short-lived token with agentgateway/invoke scope. The gateway maps vertex-chat to Gemini 3.5 Flash Lite in Mumbai. No direct Gemini API key is needed.

The API verifies the authenticated business identity, including during onboarding before the chef role is granted. Chef scope comes from the authenticated user's profile. A caller cannot supply the kitchen, market or job ID. This design assumes one kitchen per authenticated chef in Fe3dr. A second product sharing this database would require a product tenant column and scoped keys before onboarding.

### Contracts

All public paths below start with `/api/v1/chef/menu`. See [routes](../apps/api/routes/routes.go), [assist](../apps/api/handlers/chef_assist.go), [market](../apps/api/handlers/menu_market.go) and [item writes](../apps/api/handlers/menu.go).

| Method and path | Input and result |
| --- | --- |
| POST /photo-review | Multipart field `file`. Returns `fix`, `name`, `description` and optional base64 `jpeg`. Unavailable checks can be skipped. |
| GET /price-guide | Returns `priceGuide` in INR, or zero outside India. |
| POST /compare | JSON `{"name":"Chicken Curry","portion":"250 Gm"}`. Returns grams, optional low/high INR, online quotes with source domains, optional general dish detail and pending status. |
| POST /items and PUT /items/:itemId | Existing item payload plus optional `priceReview` with `reason` and boolean `acknowledged`. Invalid premium decisions return HTTP 422. |
| POST /items/:itemId/images | Existing ownership and file checks apply. AI review is client assistance, not server certification. |

The internal agent accepts authenticated raw image bytes at `POST /review` and exposes `GET /healthz`. The API allows JPEG, PNG or WebP up to 5 MiB. The agent rejects animation, over 16 megapixels or a side above 8192 px. It normalizes orientation and re-encodes a metadata-free preview of at most 640 px. The private service sees the original. The gateway sees only the preview. A single bounded call selects one of none, brighten, dim, contrast or retake. Pillow applies fixed brightness factors of 1.18 or 0.90, or contrast 1.14. Edited output is a JPEG up to 2560 px and 5 MiB. Edits do not synthesize ingredients or change the portion. The original upload retains its existing metadata behavior. Approved mobile edits use the app cache. Review responses are marked no-store.

Limit each agent process to two concurrent reviews, 4096 input tokens, 384 output tokens, one model call and a 12-second ADK budget. The API times out after 16 seconds. Check BFF and load balancer body limits for multipart uploads and roughly 7 MiB responses. Redact request and response bodies, authorization headers, prompts and image bytes in logs and traces. Verify the gateway and provider retention settings before enabling real photos.

### Pricing and privacy

At ₹300 for 250 g of Chicken Curry, a kitchen might see a local Fe3dr price of ₹250 for 250 g. This never changes the form value or requires a justification. Matching normalizes case, surrounding spaces and gram or kilogram units. It excludes the chef's own kitchen, other cities, test data, inactive, unverified or licence-locked kitchens, unapproved or unavailable dishes, off-schedule dishes and combos. It looks at up to 500 price-ordered rows and uses the lowest matching price per kitchen. A small sample can be unrepresentative. Only a range of public prices is returned, never names, IDs, addresses, sales, orders or customer information. A single public listing can still be recognizable. There is no fuzzy matching, volume conversion or guarantee of identical ingredients.

A separate **Fe3dr guide** uses the existing India thresholds of ₹500 for meals and ₹2,500 for bakery-enabled kitchens, including mixed kitchens. These are fixed guidance values, not live quotes. For a new or changed price at or above the applicable guide, the chef may keep any otherwise valid price by explaining it in 15–400 characters and acknowledging possible lost orders, lower retention and a commitment to revisit the price. The API checks basic substance, including at least four distinct letters. Human reviewers judge the explanation. The item and approval record are written in one transaction, with the reason, threshold, price and acknowledgement in approval submitted data. An unchanged high price can be edited without repeating the acknowledgement. There is no automated repricing, demand prediction or scheduled retention follow-up. Clients missing this field need an update before enforcing the rule.

### Durable online lookup

[Search](../apps/api/internal/market/search.go) allows only approved combinations of dish and city names and whole gram weights up to 10 kg. Brave receives the controlled dish, city and weight. Wikipedia receives only the dish. No private free text, photos, internal prices or identifiers leave Fe3dr for search. The worker inspects public search excerpts from Swiggy and Zomato, with no page crawling or redirects. A matching price must be adjacent to the dish and portion, with city evidence and only one rupee sign. A Wikipedia short description is general background only. Both are optional and potentially stale. Unmatched queries produce no invented price. Review provider terms and market coverage before expanding the lists.

[Job storage](../apps/api/internal/market/jobs.go) uses a unique kitchen, dish, city, grams and UTC day key. Duplicate comparisons join the same job. The API returns local data even if the optional online store fails. A daily boundary starts a fresh lookup. The worker purges rows older than 48 hours on ticks, so stopping the worker also pauses cleanup.

The [worker](../apps/api/cmd/menu-market/main.go) claims up to seven jobs per tick using `FOR UPDATE SKIP LOCKED`. A claim moves pending to running for 30 seconds. Search and reference requests have 8 and 4 second limits. A completion must match the current attempt. Expired leases can be reclaimed. Failure backs off for one then two minutes, with a terminal failed state after three attempts. A crash after external search may repeat a billable read. It cannot duplicate a menu change. A tick times out at 95 seconds with SQS visibility of 120 seconds. SQS acknowledges a successful tick. Delivery and tick failures go to the DLQ, while exhausted individual searches remain in Postgres. No image data is stored in the job table or queue.

## Production deployment

The production source of truth is [Fe3dr Terraform](../infra/aws/production/chef-assist.tf) with [runtime.tf](../infra/aws/production/runtime.tf). The API task runs the Python agent on loopback port 8080. It has a 512 MiB hard limit and can restart independently. The API task has 1 GiB total. The normal upload path remains usable during agent outages. The portal and app hide the review step when the API advertises no review capability. The older-client transition flag FE3DR_LEGACY_PRICE_CLIENTS permits missing reviews during rollout and records those as unacknowledged. This also allows direct callers to omit a review. Remove that flag once compatible apps are distributed. An explicitly invalid review still fails.

1. Use the approved Platform machine client stack in account 916521377677, region ap-south-1. The [gateway change](https://github.com/tesserix/aws-foundation/pull/50) accepts one inline JPEG for the Fe3dr machine actor only. Preserve all other clients. Validate missing auth, cross-client denial and structured inference.
2. In product account 838547582458 create the agent repository, empty credential secret and [queue stack](../infra/chef-assist/market.yaml) before referencing image digests. Run seed-chef-agent.py once with FE3DR_PLATFORM_PROFILE pointing to the authorized platform profile. The helper checks both accounts and refuses replacement. Do not put secret values in source, plans or logs.
3. Obtain migration approval before applying [the job table](../apps/api/migrations/20261224000001_menu_market.up.sql) in fe3dr_production. The worker uses the existing TLS database login with one connection. Its task IAM role can receive and acknowledge only the wake-up queue. A dedicated job-table-only database login would further restrict access.
4. Build the ARM64 API from the repository root with infra/aws/Dockerfile.api and the agent from apps/chef-agent. Scan and publish by digest. Review the Terraform plan including the role, queue schedule, worker and API task revision. Preserve scaling, routes, database and DNS. Verify both services reach steady state, the new agent starts and all target groups remain healthy.
5. The market worker uses Wikipedia for general dish context. FE3DR_BRAVE_KEY is intentionally absent until approved credentials are available. No paid external quotes are expected. Set FE3DR_MARKET_SEARCH=false to pause new jobs while preserving local comparisons.
6. Publish only the vendor portal prefix using the production publisher. Build the mobile vendor release through the repository workflow. A merged client change does not upgrade installed devices.
7. Monitor gateway failures, model spend, agent memory, API latency, queue age, due and failed jobs, DLQ depth, and repeat orders in aggregate. Check provider retention terms and restrict telemetry. A rollback, destructive migration or scale-to-zero needs separate approval.

## Reproducing checks

Run these in the corresponding directories. Use an isolated disposable Postgres database for `CHEF_TEST_DSN`. Without it, database-specific tests skip.

```sh
# apps/chef-agent
uv run --locked pytest -q
uv run --locked ruff check src tests
uv run --locked uvicorn chef_agent.main:create_app --factory --app-dir src --port 8080

# apps/api
go test ./...
go test -race ./internal/market ./handlers -run 'Market|ChefParity|MenuPhotoReview|PortionGrams'
go vet ./...
go build ./...

# apps/vendor-portal
pnpm exec vitest run
pnpm build

# apps/mobile-vendor
pnpm exec tsc --noEmit
pnpm exec jest --runInBand

# repository root
uvx cfn-lint infra/chef-assist/*.yaml
```

Before launch, test ordinary and premium saves, a pre-approval chef, two separate kitchens, an expired licence, a disabled gateway, mobile camera permissions, an interrupted upload, a repeated queue message, a killed worker and a stale session. Confirm no image or personal data appears in logs or search. Evaluate real model quality and cost against representative Indian dishes before changing the default route.

## Onboarding assistance across roles

The mobile release is [#1283](https://github.com/tesserix/Home-Chef-App/pull/1283). The [production API source](https://github.com/tesserix/Home-Chef-App/commit/b1ec91b7472a00687181eb1956c0d3249aa11edb) applies the onboarding changes to the previously deployed API baseline. This isolates the unrelated payments and scheduler transition on main. The [gateway change](https://github.com/tesserix/aws-foundation/pull/52) keeps the same Fe3dr machine identity. Coordinate edits to the exact instruction and input vocabulary in both repositories.

| Authenticated POST under /api/v1 | Input sent to the assistant | User control |
| --- | --- | --- |
| /chef/onboarding/assist | Cuisine labels plus kitchen, bakery or mixed | Preview, use, edit, undo, clear, save a local draft or continue. Add only specialties the chef confirms. The portal persists normal form edits. |
| /customer/onboarding/assist | Selected cuisine labels | Add a supported preference with a tap. Dietary restrictions and allergies remain manual. |
| /driver/onboarding/assist | Vehicle category | See a checklist while entering vehicle details. Never infer licence or registration data. |
| /admin/onboarding/assist | Supported staff role | Suggest an editable job title. Requires admin access and staff invitation permission. Does not send invitations or change roles. |

Admin onboarding is an invitation flow. There is no self-registration wizard. Mobile step 2 saves accepted specialty tags to the existing specialties field and shows them on the review step. The other vendor steps keep personal details, address, service commitments, identity and compliance evidence, payouts, policies and final submission under manual control. Drafts are in English. Hindi controls are available for the kitchen assistant. Generated content requires human review and does not verify claims.

The API accepts at most 1 KiB of JSON, rejects unexpected fields and checks each route against enumerated choices. No names, addresses, existing text, IDs, documents, financial details or dietary flags belong in this request. The private agent checks the same vocabulary and returns structured text and up to four candidate tags. One request uses at most one model call, 2048 input tokens and 384 output tokens. Each task reserves one concurrent text request per app and a separate photo slot. No open-ended chat, tools or model-controlled saves are available.

Redis counters span tasks, roles and devices. Each authenticated user gets three attempts per UTC minute and twelve per UTC day. Each role has fifteen calls per minute and five hundred per UTC day. Aggregate limits are sixty per minute and two thousand per day. Rejections return HTTP 429 with Retry-After. A missing counter service returns 503. Upstream failures still consume quota. An unauthenticated request must fail before generation. Manual entry works during outages. These limits cover text suggestions. Photo review retains its independent limiter.

### Privacy and verification

The request logger uses route templates, timestamps, status and latency. It drops raw paths, IPs, correlation IDs and error payloads. The BFF logs a timestamp, route template and status. Request spans are skipped on private onboarding paths and BFF authentication and proxy traffic. Authentication and onboarding diagnostics use static messages. The gateway records operational metadata including the service identity and a random per-request ID. Onboarding screens are excluded from screen analytics. Operational logs are distinct from account records, temporary keyed-hash quota counters, saved drafts and required approval records. This change is prospective and does not erase historical or third-party provider data.

Run Go tests in apps/api and apps/auth-bff, pytest in apps/chef-agent, the four mobile TypeScript and Jest suites and portal Vitest and build. Verify synthetic requests for all four tasks using a scoped gateway client. Inspect only HTTP status, timing and result sizes. Confirm a fourth request is rejected, a second user remains independent, unknown fields never reach the model, and a dismissed result leaves form values unchanged. For iOS use GitHub's production workflow with platform ios, app all and submit enabled. The ios_fallback option selects macos-26 until April 2027. Verify processing in TestFlight. Only vendor is intended for external beta review.

### One gateway client and separate application identities

AWS authenticates all four onboarding workloads with the existing Fe3dr machine client. This is a shared trust boundary. The gateway cannot distinguish end users or enforce per-app limits. Fe3dr selects a task from the authenticated route and verifies its input choices. The agent maps kitchen, bakery and mixed to vendor, vehicle to delivery, staff to admin, and customer to customer. The ADK names are fe3dr-{app}-onboarding with tenant fe3dr-{app}. Each invocation starts a new runner with no cross-user history. A caller-supplied app header cannot choose a quota or model identity. Redis account keys use a keyed digest of the authenticated UUID. The digest is pseudonymous and is never intended for telemetry.

The API and sidecar scale together from one to three tasks, targeting 50% CPU and 65% memory. This does not provide independent ECS autoscaling or a guaranteed share of gateway capacity. Per-app admission limits prevent one text flow consuming all local inference slots. Model calls can still be rejected by the shared gateway. The client keeps manual entry available in that case. This revision requires no credential or gateway configuration changes.

## Vendor review and reminders

Only the final confirmation submits an application. Document uploads create a placeholder as needed. The web portal and vendor tab root render a signed-in review home for pending_review and submitted. The home refreshes every 30 seconds. Only verified kitchens have access to menu tools. Bank or Stripe setup and optional bank statements are available in More → Payout after approval. The API checks verification in addition to role membership, since a role can be assigned at submission.

The vendor can ask for a draft after selecting a cuisine. An empty tap directs the vendor to cuisine choices. If generation fails, the UI labels the editable local template. No automatic acceptance or retry is performed. Back saves partial kitchen entries independently of validation.

Reviews usually take 24–48 hours. While a kitchen onboarding approval is pending, the minute sweep notifies the admin team at 8, 12, 18 and 28 hours after creation. At 18 hours it escalates, and at 28 hours the priority becomes urgent. After a downtime gap it sends only the latest due checkpoint. The vendor may also send one follow-up per unlocked checkpoint via POST /chef/onboarding/remind. The API derives ownership from the signed-in account. It checks the pending row under a database lock, records the automatic stage in reminder_count and manual follow-up time in last_reminded_at, and commits notifications and the outbox event together. Closed requests are ineligible. Other approval types retain their existing cadence.

The protected main workflow fe3dr-vendor-release.yml is scoped to the revision 17 upgrade. It validates the deployment against the existing production API source before applying the reviewed onboarding changes. The production baseline uses a minute ticker with database state until the shared SQS reminder sweep ships. The main implementation uses that shared sweep. The release role trust and permissions are in infra/aws/production/vendor-release. No workstation builds, artifact downloads or deployment credentials are required. Record the resulting API digest in runtime.tf after rollout. The versioned vendor prefix publishes the index last. The deployment checks service stability, public assets and unauthenticated endpoint rejection.
