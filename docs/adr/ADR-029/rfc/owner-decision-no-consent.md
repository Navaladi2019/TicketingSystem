# Decision for the owner: what if no customer administrator can approve support access?

**Context.** Our support staff will be able to see a customer's tickets only after one of that customer's administrators approves (RFC-054). Sometimes nobody can: the only administrator has left, or doesn't answer during an outage. Should our team ever be able to look without approval?

**Recommendation: A.** Offer C later, to a customer who asks for it in writing.

| | A. No approval, no access | B. Emergency access by us | C. Approval given in advance |
|---|---|---|---|
| **How it works** | We restore an administrator (two of our staff, using an address in the customer's own email domain). That person then decides | Two of our staff open one hour of read-only access. The customer is told at once | An administrator switches it on beforehand, for chosen ticket types. Off by default |
| **What we can tell customers** | "We can't use support access to your data unless you say so" | "We can, in an emergency, and you will know" | "Only if you chose it" |
| **Worst case** | A customer with nobody reachable waits, even in an outage | Two of our staff, or two stolen accounts, read a customer who never agreed | Someone agrees, forgets, and is surprised later |
| **Extra to build** | A small "restore an administrator" feature | A new rule for what we may see, since no administrator's view sets the limit, plus alerts and contract wording | The same new rule, plus a setting and a yearly reminder |
| **Can we change later?** | Yes, B or C can be added | Hard to take back once it is in contracts | Yes |

**Why A:**
- It is the only option where the promise to customers has no exception.
- Faults on our side can usually be investigated from system logs, which hold no ticket content.
- B is needed most when a customer can't answer, which is also when nobody would notice misuse.

**What A costs:** slower help for a customer who has lost their only administrator. I have no data on how often that happens. Advising each customer to have two administrators reduces it.

**Would change the recommendation:** a contract that commits us to fix data problems within hours without the customer's involvement.

**Limits of the promise:** it covers support staff using the product. The few people who run the servers and backups can technically reach stored data under every option.

**Please answer:** A, B or C. The rest of the design doesn't wait for this.
