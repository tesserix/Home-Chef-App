# Vendor AI setup acceptance check

Use a test vendor on a configured environment with the same client changes on web and mobile. Confirm the target before signing in. The default vendor preview targets the [retired development stack](../infra/aws/DEVELOPMENT-RUNTIME.md). The Android `prod-sim` profile connects to live services. A build alone does not exercise the AI gateway.

## Hands-on check

Use two sample dishes, each with a food photo you can share with the AI service. Use generic notes such as “Keep descriptions short”. Leave out personal details. Stop at draft review to avoid submitting anything.

| Action | Expected result |
| --- | --- |
| Open **Set up with Fe3dr** in vendor onboarding. Save each dish and attach its photo. | The dishes, prices, portions and photos survive reopening. Drafting waits for authorisation. |
| Select **Authorise and start**. Close setup and return. | Background work continues. The progress bar counts saved steps. A kitchen story and two dishes give 0%, 33%, 67% and 100%. Fast runs may skip visible intermediate values. |
| While writing, select **Check status**, then **Pause and edit**. | The current checkpoint stays saved. A late result from the old run cannot advance it. |
| Close the app. Open the vendor portal at `/onboarding?docket=1` with the same account. | The paused state and saved text return. The prompt names the next step and waits for a decision. |
| Leave notes unchanged and choose **Authorise and resume**. | Saved steps remain. The final state shows **Review your drafts**. Check that each description matches its dish and has no invented dietary or safety claims. |
| In a separate paused run, change the notes. | The action changes to **Authorise and restart**. The change takes effect on confirmation. |
| Reopen using a different test account. | The previous vendor’s drafts and photos are absent. |

Only saved inputs and completed steps are durable. Save dish edits before leaving. Review consent before every run. Starting or resuming counts towards the daily limit. Draft generation does not approve a kitchen or publish a dish.

## Automated evidence

| Scope | Regression and verification |
| --- | --- |
| Vendor web | [Before](https://github.com/tesserix/Home-Chef-App/actions/runs/52304182313) showed 33% before the first save. [After](https://github.com/tesserix/Home-Chef-App/actions/runs/52304598204/job/161759643393) passed 67 tests including remount, pause, consent and review. |
| Vendor mobile | [Before](https://github.com/tesserix/Home-Chef-App/actions/runs/52304176385) showed 67% for one of two saved steps. [After](https://github.com/tesserix/Home-Chef-App/actions/runs/52304603390/job/161759663174) passed 219 tests including restoration and polling to completion. |
| AI service | [18 tests](https://github.com/tesserix/Home-Chef-App/actions/runs/52303821933) on the unchanged agent. Model responses are simulated. |
| Worker and storage | [PostgreSQL fixture](https://github.com/tesserix/Home-Chef-App/actions/runs/52304438565/job/161759113319) runs the worker directly with a simulated HTTP agent. It exercises a 503 response, pause, stale delivery, resume, duplicate completion and a single notification. |

The component tests use mocked network responses. The database fixture starts work through the domain logic, bypassing the Redis quota check. Live queue delivery, gateway inference, device push delivery and the hands-on checks above require separate verification. Record the app version, device, environment and observed results without sharing private photos or credentials.
