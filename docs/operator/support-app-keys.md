# When a customer sends us an app key

An **app key** is the password of a program that a customer has connected to its tickets. Whoever holds it can read what the app may read for up to 90 days, and change it if the app may write. Reading isn't logged, and changes appear under the app's name, so the customer couldn't tell that it was one of us ([ADR-007-A3](../adr/ADR-007-A3-operators-create-no-ticket-sign-in.md), R2).

## The rule

- **Never ask a customer for an app key,** not even for a test or "only the first characters".
- **Never accept one.** If a customer offers it, say no, and say why.

To help with an app, ask for its name, the time of the call, the error code and the `instance` value in the answer. The key is never needed.

## If one arrives anyway

It doesn't matter how: email, chat, ticket, screenshot, log file or phone.

1. **Don't use it.** Not even to see whether it works.
2. **Ask the customer at once** to revoke the key and make a new one. Only the customer can do that:

   > Your message contained the key of your app "\<app name\>". Anyone who has seen the message could use it. Please revoke that key now and make a new one, under Apps in your administration. We have not used the key and are deleting your message. Please never send a key to anyone, including our support staff.

3. **Delete it wherever it arrived:** the message, its attachments, forwarded copies, the trash, your downloads and your notes. If it is somewhere you can't delete it, such as a ticket's history, say where in step 4.
4. **Report it the same day,** as an issue for the Security & Multi-Tenancy Reviewer: which customer, which app, when and how the key arrived, who could see it, where it has been deleted, and whether the customer has revoked it. **Never put the key in the issue,** not even a part of it.
5. **Keep the issue open until the customer has confirmed** that the old key is revoked.
