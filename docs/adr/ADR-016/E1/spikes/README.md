# Spikes behind ADR-016-E1

Run by the Solution Architect on 2026-12-27, in a throwaway container: Keycloak 26.8.1 with this repo's development realm files. Functional only; nothing was timed. All scripts import `kcspike.py` from `../../A1/spikes/technical-architect/`:

`python -I delete_client.py <folder of kcspike.py>`

| Files | Question | Answer |
|---|---|---|
| `delete_client.py`, `delete-client.txt` | What does the drift check see of a disabled `nava-platform`? | Five things: the client and its four admin rights. It looks at what the runbook's table names, and doesn't run the check itself, which isn't built |
| The same | Does deleting the client delete its service account? | Yes, with its rights, and its tokens get 401. A new client of the same name gets a new account without rights |
| The same | Does going back work while it is only disabled? | Yes. Enabled again, it has its four rights |
| `admin_calls.py`, `admin-calls.txt` | Can Keycloak's administrator create a live tenant's auditors group, and make the calls of ADR-018 steps 2a to 2g? | Yes, 32 of 32 calls, set-up included, with the token renewed 3 times |
| The same | What if the password is wrong, or the token runs out? | 400 `invalid_grant`. The token lasts 60 s, then every call gets 401 |
| `signin_cases.py`, `signin-cases.txt` | The Technical Architect's inferred points: an account without rights, a one-time code, ending the session | Without rights: sign-in 200, reading a user 403. With read rights only, the read is 200 and a change 403. A missing code gets the same answer as a wrong password, and a code works once. After `logout` both tokens are refused. The client search by name doesn't return `nava-platform-x` |
| `first-run-token-expired.txt` | The first attempt, kept because it failed | It didn't renew the token, so from the 60th second on every call got 401 (E1-6, point 5). It also shows that the client registration endpoint refuses the administrator's token; neither job uses that endpoint. Docker restarted while it ran, which ended it |
