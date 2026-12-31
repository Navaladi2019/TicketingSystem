# `sp064_roles.py`

````python
import re
s=open('sp064_sessions.py').read()
exec(s[:s.index('A=B+"/admin/realms"')])
A=B+"/admin/realms"; m=master(); J=lambda p:json.loads(h("GET",A+"/nava"+p,m)[1])
cid=J("/clients?clientId=nava-groupsync")[0]["id"]; sa=J(f"/clients/{cid}/service-account-user")["id"]; rm=J("/clients?clientId=realm-management")[0]["id"]
uid=J("/users?username=xena")[0]["id"]
print([x["name"] for x in J(f"/users/{sa}/role-mappings/clients/{rm}/composite")])
def st(): g=tok("nava",grant_type="client_credentials",client_id="nava-groupsync",client_secret="s")["access_token"]; return h("GET",f"{A}/nava/users/{uid}/sessions",g)[0]
print("status",st())
for x in J(f"/users/{sa}/role-mappings/clients/{rm}"): print("remove",x["name"],h("DELETE",f"{A}/nava/users/{sa}/role-mappings/clients/{rm}",m,[x])[0],"->",st())
````
