# Kitchen teams

Open **Team & Access** in the vendor app or portal during setup, during review, or from a verified kitchen. Before you submit an application, **Start a kitchen to invite your team** saves a draft. You can finish setup without inviting anyone.

## Invite a teammate

1. Check the kitchen name. Choose **Chef** for orders, menu and stock. Choose **Co-owner** only for someone who should also control payouts, team membership and business settings.
2. Send the invitation to the email address they will use to sign in. Ask them to open **Team & Access** with that account and paste the emailed code into **Join kitchen**.
3. Codes work once and expire after 48 hours. **Resend** replaces the old code. **Revoke** cancels it. If delivery fails, refresh the team and resend the saved invitation.

A person can join before approval. The original applicant completes verification. A shared kitchen opens for operations once verified.

## Switch or leave

Choose a name under **My kitchens** to switch. When signed in with another kitchen selected, **Create my own kitchen** returns to personal onboarding. Each user can have one primary kitchen and additional memberships. A person who already has a primary kitchen can switch back to it.

**Leave kitchen** ends only this membership. A primary owner leaving, being removed or becoming a chef requires another active co-owner without a primary kitchen. The oldest eligible co-owner becomes the primary contact. Pending invitations issued by a departing or demoted owner are cancelled. Personal accounts and credentials stay separate.

## Release checks

Apply the API schema through the existing migration process before enabling clients. Verify the transactional email provider is configured. Use synthetic business accounts and a controlled mailbox in an authorized test environment.

- Invite a chef from an unfinished kitchen. Confirm the wrong email and a replaced code cannot join. Accept the current code and verify the chef cannot operate before approval.
- In an approved kitchen, edit a menu item and update order preparation as the chef. Confirm the kitchen market is correct and payout and profile edits are unavailable.
- Promote the chef and verify business settings, team controls and payouts are available. Switch to another kitchen and check that its orders and pending count replace the first kitchen's data.
- Remove a member with an open session. Confirm the next scoped request fails and returning to personal setup still works. Verify that the final owner cannot leave.
- Verify primary-contact changes separately from any billing arrangements tied to an individual account. No payment mandate or personal identity is transferred by the team endpoint.
