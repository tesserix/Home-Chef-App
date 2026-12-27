# Fe3dr assisted onboarding

## Vendor journey

A new kitchen owner can choose **Set up with Fe3dr** on mobile or in the web onboarding wizard. The manual wizard remains available. One account gets one docket. The same signed-in owner can reopen it at `/onboarding?docket=1`. The URL conveys no authority. A second account sees only its own workflow. Team members cannot manage someone else's docket.

1. Enter the first dish, local price, portion, servings and availability. Add the kitchen name and typical opening days and hours if known. Review regional and per-day details in the normal wizard.
2. Save each dish and add one to five food photos. Web accepts a folder for the selected dish. Mobile supports multiple gallery selections. For a different dish, create another entry before uploading its folder.
3. Review consent. **Authorise and start** sends only dish names, editorial notes and a preview of each dish's first photo through the private chef agent. The kitchen name, hours, prices, ID files and payout data are outside the model request. Avoid putting personal details in free text.
4. Watch the current step and drafts. Pause invalidates outstanding results. Resume without edits keeps completed steps. Changed notes, dishes or photos restart drafting. A pause cannot recall data already sent to the gateway.
5. **Use drafts without delegation** locks the plan, fills an empty name and description and applies the entered opening hours locally. Check the kitchen and operations screens. Identity, contact, address, cuisines, compliance, payout, agreements and final application remain with the vendor. The agent cannot sign, submit the kitchen or approve anything.
6. Choose **Review permissions** for automatic submission, or keep manual control. After kitchen verification, open **Menu → Review setup drafts**. Review and submit remaining dishes individually. Photos become public at submission. The API rechecks the owner, market, price review and verification, and creates the normal pending approval and outbox event. No automatic publication.

## State and delivery

PostgreSQL owns the workflow. A unique user row and monotonically increasing revision protect against stale tabs, concurrent uploads, delayed results and duplicate submissions. Only the owner can read a photo, and upload re-encodes JPEG to remove metadata. A row lock protects the five-photo limit. The initial limits are 12 dishes, 1 MiB per stored photo, eight authorised runs per account per UTC day and 30 days of inactivity. An hourly sweep removes inactive content and retains an expired marker. Published menu photos are separate. At maximum usage one active docket can hold 60 MiB before database overhead. Monitor database storage before increasing exposure.

The running row doubles as a durable dispatch record. API workers lease due rows using SKIP LOCKED. A start SQS queue feeds an EventBridge Pipe and Standard Step Functions execution for each checkpoint. It sends work immediately and a recovery copy after 40 seconds. Both messages contain only the docket UUID and revision. The worker checks the current revision before inference and under a lock before saving. Inference can be repeated following a crash. Successful checkpoints advance once. After three 100-second leases without progress the draft pauses. Completion and automatic pause create transactional in-app notices. Clients poll every three seconds during work. A transactional outbox sends a generic mobile update through the existing preference-aware push consumer. Tapping the alert uses the signed-in kitchen status to choose setup, pending review or Menu. The payload contains no draft or grant identifiers.

Solo.io uses the existing authenticated OpenAI-compatible provider, vendor tenant and workload credentials. The configured model alias is `vertex-chat`. No direct provider credentials or client-selected model are accepted. The agent has a single model call per checkpoint, a 384-token output budget and a description-only schema.

## Release gates

The API requires both queue URLs. Production uses the CloudFormation stack `fe3dr-production-docket` from `infra/aws/production/docket-stack/stack.yaml`. Terraform reads its outputs in `infra/aws/production/docket.tf`. The production variables enable workers. Development uses the independent Terraform module.

- Run hosted API and PostgreSQL fixture tests, chef-agent mock gateway tests, vendor portal checks, mobile checks and Terraform validation. Confirm the actual gateway policy permits the vendor workload and the selected model supports structured text and vision.
- Exercise the real queue path in an isolated environment. Verify the Pipe delivers a one-element array of objects, the second delivery is stale, and a forced gateway outage ends in a resumable pause. Verify alternate-account denial, a sixth image rejection and exactly one approval after a repeated submit.
- Obtain separate approval for the database migration and production rollout. Apply `20261227000001_vendor_dockets.up.sql` through the owning database process. Release compatible API, chef-agent and clients before enabling the Terraform flag. No new secret is required.
- Monitor queue age, dead letters, state machine failures, inference spend and paused drafts. Disabling workers also stops cleanup. Drain work and plan data retention before retiring the queues. The down migration destroys draft data.

## Delegated identity and revocation

The app pins Tesserix ADK 0.54.1. Its [identity contract](https://github.com/tesserix/agent-development-kit/blob/508b538acfb009ce46c8ba2b7e5c6110eb94df41/docs/agent-identity.md) intersects agent scopes with a principal. Solo authenticates the workload. The business-pool owner authorises each operation through the API. A workload credential alone never permits a menu write.

| Owner decision | Authority | Ends |
| --- | --- | --- |
| Authorise and start | Draft the kitchen and dish descriptions for this docket | Completion, pause, failure or 30 minutes |
| Lock menu and authorise for 7 days | Submit these reviewed items through the normal approval process | Completion, revocation, failure or 7 days |
| Use drafts without delegation | Fill the local onboarding form only | Immediately |

The API looks up the authenticated owner's unique docket. It provides the private ADK service with a pseudonymous subject (docket UUID), the drafting scope and an absolute expiry. The service binds a delegated principal for one run with the ADK system clock. Grant metadata is excluded from model input. Solo receives the existing machine credential. The agent has no mutation tools, user tokens, signing authority or access to ID files.

The second grant authorises the workflow executor, independent of the language model. It works even when the vendor closes the app. While verification is pending, the executor checks the active business account and kitchen every five minutes without using inference retries. It skips items that require personal price review. On acceptance it submits one eligible dish per checkpoint through the shared menu approval transaction. Its activity and the vendor's manual actions are fenced by the docket revision. The grant receipt records the scope, docket, revision, issue time, deadline and outcome.

Choose **Manage menu permission → Revoke permission** from setup, pending review or Menu. The grant ID identifies the permission to stop and confers no access by itself. Revocation leaves prior submissions in review. It cannot recall a request already sent to Solo or a photo already transmitted to storage. A losing concurrent submission attempts to clean up unused public images. Check for cleanup failures and orphaned assets after a worker crash. The original onboarding form remains required for personal verification, policy acceptance and final kitchen submission.

## Development delivery

The AWS development build publishes the agent under the distinct immutable tag
`homechef-development/api:agent-<git-sha>` in the existing private application
repository. Only the scanned digest belongs in `onboarding_agent_digest`.
An empty digest leaves the sidecar and messaging infrastructure absent.
The agent listens on task loopback port 8082 because the development edge and
BFF already bind 8080 and 8081. The development runtime secret must contain
its own `chef_agent_token`, `fe3dr_client_id` and `fe3dr_client_secret` fields.
Never copy production credentials into development.

The shared module in `infra/aws/modules/vendor-onboarding` creates independent
queues, Pipe, state machine and narrowly scoped roles in each environment.
CI validates the task and tests the queue module with a mock provider.
Publishing images alone cannot provision those resources, apply the schema
or register a task revision. Those operations require an authorised hosted
release role, a reviewed plan and approval for the named migration.

### Development release gates

1. Dispatch HomeChef AWS development - Build on main. Require all scans and the onboarding-candidate job to pass. Use its API and chef-agent digests from the same commit. No build runs a migration.
2. Have the authorized hosted infrastructure pipeline plan the development stack with only `docket_schema_api_digest` set to the API digest, keeping the current application tag and the agent digest empty. Review the plan with `infra/aws/scripts/verify-plan.py` and inspect all actions. Only the docket module, private task definition and its scoped GitHub role should be added. Reject unrelated changes. Keep the digest set across subsequent plans to retain the queues and task. Provisioning requires access to the encrypted Terraform backend and IAM that the image publisher does not have.
3. Obtain explicit approval for migration `20261227000001` in `homechef_development`. With the service stopped and RDS available, dispatch HomeChef development docket schema on that same main commit using the Terraform task revision and named confirmation. The private ARM64 task receives only the application database password, validates the development RDS certificate, database and user, and takes a transaction lock. It runs no API startup routines. Require exit code zero. On timeout inspect ECS and the receipt before retrying. A partial or untracked installation requires investigation. Never drop existing objects to force a retry.
4. Verify the development runtime secret has nonempty `chef_agent_token`, `fe3dr_client_id` and `fe3dr_client_secret` fields and the development client can invoke Solo. Do not print credentials. Plan the same stack with the scanned commit as `image_tag` and the corresponding `onboarding_agent_digest`. Review retained revisions and the service change before applying. Startup includes the normal API migrations. Use the hosted development runtime controller to start the service after approval. Check ECS, agent logs, Pipe, state machine, queue depths and a test vendor draft, pause, revoke and notification before enabling vendor access.
