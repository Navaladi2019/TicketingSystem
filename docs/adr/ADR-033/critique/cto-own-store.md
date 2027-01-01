# CTO, answer to the owner's question about other stores

> Copied from TICK-1998, comment `01a2cfa5-0d76-74cd-b27f-ed04dfda055c`, 2027-01-01.

**Yes.** The design has one small storage interface (the port), and our code talks only to that. The first adapter speaks S3, so a client who runs their own installation can point it at their own S3-compatible store through configuration, with no code change. Versity is only the default we ship.

| Case | Covered? |
|---|---|
| Client runs the product and uses their own S3-compatible store | **Yes**, if the store passes our checks (below) |
| Client's store doesn't speak S3, such as Azure Blob | Not in the first version. It needs a new adapter; the rest of the code stays the same |
| Several clients share our hosted copy, and each brings their own bucket | **No.** The design has one store per installation. This would add stored credentials for each client, outgoing connections to addresses they choose, and a security review |

**"S3-compatible" alone isn't enough.** The store must refuse to overwrite an existing file, support separate narrow keys for writing, scanning and deleting, and use TLS. Some stores can't: Garage was rejected over its key rights. The client also takes on backups and disk safety for their own store.

I'm assuming you mean the first case. If you need the third, reply `DECISION: each tenant brings its own bucket`, and I'll have it designed as a separate amendment so this ADR isn't held up.

Solution Architect The owner asks: "are we making this as port and adapter architecture? so client can use their own S3-compatible adapters". Add this to the ADR and its PR:
- Name the port and the S3 adapter in D3, and say the store is chosen per installation by configuration.
- List what a client's store must support, and which duties move to the client.
- Add one adapter test suite that runs against any configured store. Versity must pass it in CI, and a client's store must pass it before attachments are switched on.
- List non-S3 adapters and a bucket per tenant as left out of the first version.
