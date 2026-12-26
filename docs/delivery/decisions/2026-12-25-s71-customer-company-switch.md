## 2026-12-25: S71 (company sign-in, TICK-1506): what switching a customer company off covers
- **Decided by:** the Solution Architect on TICK-1506, confirming the Technical Lead's proposal. It is what ADR-017 D13 means, so there is no erratum; S70's queries missed part of it.
- **Rule:** while a customer company is switched off, nobody whose email domain belongs to it can sign in or keep a session, whoever invited them. People stored under that company are refused too, whatever their address.
- **It also holds for a company sign-in through another connection:** an address at a switched-off company's domain is refused, with the log reason `domain`.
- **Removing the domain to let one person through lets others in too:** everyone there with a personal invitation and, if registration is open, any new person. The operator's page says to change registration first.
- **Dissent:** none.
