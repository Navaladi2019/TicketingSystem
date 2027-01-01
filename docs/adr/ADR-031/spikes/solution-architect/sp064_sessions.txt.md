# `sp064_sessions.txt`

````text
realm company 201
realm nava 201
five roles 204
brokered sign-in ok True
federated link [{"identityProvider":"t-a","userId":"2730650c-ba0e-4ed5-aa76-a51ef5224bd1","userName":"xena"}]
sessions after sign-in: 200 [{'start': -0.7, 'lastAccess': 0.3}] now 0.7
sessions right after a refresh, 20 s later: 200 [{'start': -0.7, 'lastAccess': 20.3}] now 20.9
sessions right after a refresh, 50 s later: 200 [{'start': -0.7, 'lastAccess': 70.3}] now 71.0
logout 204
sessions after sign-out: 200 [] now 71.2
offline sessions after an offline sign-in: 200 [{'start': 71.3, 'lastAccess': 71.3}] now 71.9
online sessions beside it: 200 [] now 71.9
offline sessions right after a refresh, 20 s later: 200 [{'start': 71.3, 'lastAccess': 91.3}] now 92.1
-- which role gives the read (sp064_roles.py), removing one at a time:
['query-organizations', 'manage-users', 'query-groups', 'query-users', 'view-users', 'view-organizations']
status 200
remove manage-users 204 -> 200
remove query-groups 204 -> 200
remove query-users 204 -> 200
remove view-users 204 -> 403
remove view-organizations 204 -> 403
````
