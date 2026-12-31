# `adr031_rules.txt`

````text
PostgreSQL 16.10, one connection per role
P1 a colleague exists, nobody clicks: placing after 8 days refused, and after the notice lapses closed as lapsed
UPDATE 1
   notice 7 days, agreement needed true, listed 0
UPDATE 1
UPDATE 1
ERROR:  no colleague agreed
UPDATE 1
UPDATE 1
P2 who may agree: candidate, a person without an address, the operators own account: refused three times; the listed administrator: refused
UPDATE 1
   notice 14 days, agreement needed true, listed 1
UPDATE 1
ERROR:  may not agree
ERROR:  may not agree
ERROR:  may not agree
ERROR:  may not agree
P3 the colleague agrees: UPDATE; placing after 13 days refused, after 14 days UPDATE
UPDATE 1
UPDATE 1
ERROR:  not signed in, too early or lapsed
UPDATE 1
UPDATE 1
P4 the colleague agreed, then was disabled: placing refused
UPDATE 1
   notice 7 days, agreement needed true, listed 0
UPDATE 1
UPDATE 1
UPDATE 1
UPDATE 1
ERROR:  no colleague agreed
P5 the colleague agreed, then another person stops it: UPDATE, addresses erased
UPDATE 1
   notice 7 days, agreement needed true, listed 0
UPDATE 1
UPDATE 1
UPDATE 1
   stopped, 0 addresses left
P6 nobody else, a gone administrator listed: 30 days; placing after 29 refused, after 30 UPDATE
UPDATE 1
   notice 30 days, agreement needed false, listed 1
UPDATE 1
UPDATE 1
ERROR:  not signed in, too early or lapsed
UPDATE 1
UPDATE 1
P7 nobody else at all: 7 days, UPDATE. The only other account is the operators own: also 7 days
UPDATE 1
   notice 7 days, agreement needed false, listed 0
UPDATE 1
UPDATE 1
UPDATE 1
UPDATE 1
   notice 7 days, agreement needed false, listed 0
UPDATE 1
P8 a colleague appears during a notice that needed no agreement: placing refused until they agree
UPDATE 1
   notice 7 days, agreement needed false, listed 0
UPDATE 1
UPDATE 1
ERROR:  no colleague agreed
UPDATE 1
UPDATE 1
P9 the candidate hasnt signed in: placing refused. Another Keycloak account with that address: refused
UPDATE 1
UPDATE 1
ERROR:  not signed in, too early or lapsed
ERROR:  another account
P10 the Keycloak step fails for 8 days: administrator since refused; approval refused; a second restore refused (23505)
UPDATE 1
   notice 7 days, agreement needed false, listed 0
UPDATE 1
UPDATE 1
UPDATE 1
UPDATE 1
ERROR:  not an administrator yet
ERROR:  admin_restore_wait
ERROR:  duplicate key value violates unique constraint "admin_restore_one"
P11 now a member: since UPDATE; approval refused 6 d 23 h 59 min later, UPDATE after 7 days and a minute
UPDATE 1
UPDATE 1
ERROR:  admin_restore_wait
UPDATE 1
UPDATE 3
P12 never added: closing as not_added after 6 days refused, after 7 UPDATE; if they join after all, approval still refused
UPDATE 1
   notice 7 days, agreement needed false, listed 0
UPDATE 1
UPDATE 1
UPDATE 1
UPDATE 1
ERROR:  may not stop
UPDATE 1
UPDATE 1
UPDATE 1
ERROR:  admin_restore_wait
P13 not_added while they are a member: refused
UPDATE 1
   notice 7 days, agreement needed false, listed 0
UPDATE 1
UPDATE 1
UPDATE 1
UPDATE 1
ERROR:  may not stop
P14 an administrator appears who wasnt listed: placing refused; group sync stops it: UPDATE
UPDATE 1
   notice 7 days, agreement needed false, listed 0
UPDATE 1
UPDATE 1
UPDATE 1
ERROR:  an administrator is there
UPDATE 1
P15 admin_present with no enabled administrator: refused
UPDATE 1
   notice 7 days, agreement needed false, listed 0
UPDATE 1
ERROR:  may not stop
P16 suspended and reactivated: placing refused; closing as tenant_suspended UPDATE
UPDATE 1
   notice 7 days, agreement needed false, listed 0
UPDATE 1
UPDATE 1
UPDATE 1
ERROR:  tenant was suspended
UPDATE 1
P17 a listed administrator approves during the notice: UPDATE. A colleague made administrator during it: refused
UPDATE 1
   notice 14 days, agreement needed true, listed 1
UPDATE 1
UPDATE 1
ERROR:  admin_restore_wait
P18 two-person rule switched off before filing: stored false, in effect during the notice true
UPDATE 1
UPDATE 1
   stored false, in effect true
P19 operators: own address, same operator twice, confirming operators address is the candidates, after 72 hours: refused four times; then lapsed UPDATE
ERROR:  own address
ERROR:  new row for relation "admin_restore" violates check constraint "admin_restore_check"
ERROR:  cannot confirm
UPDATE 1
ERROR:  cannot confirm
UPDATE 1
P20 nava_onboard files, agrees, stops: denied three times. Owner changes a row: refused
ERROR:  permission denied for table admin_restore
ERROR:  permission denied for table admin_restore
ERROR:  permission denied for table admin_restore
ERROR:  postgres may not move filed to open
P21 a stop in the name of a person of tenant 1: refused. nava_app writes agreed_at: denied
UPDATE 1
   notice 7 days, agreement needed true, listed 0
UPDATE 1
ERROR:  may not stop
ERROR:  permission denied for table admin_restore
P22 the tenants row isnt visible to group sync: placing refused, not passed
UPDATE 1
   notice 7 days, agreement needed false, listed 0
UPDATE 1
UPDATE 1
ERROR:  tenant not visible
P23 a colleague without a Keycloak id, candidate unknown to us: agreement needed true. nava_app reads an operators address: denied
UPDATE 1
   agreement needed true
ERROR:  permission denied for table admin_restore
P24 empty administrators group, a colleague exists, nava_directory cannot see principals: the confirmation passes, placing refused
NOTICE:  policy "pr" for relation "principals" does not exist, skipping
DROP POLICY
UPDATE 1
   agreement needed false, state open
UPDATE 1
UPDATE 1
ERROR:  no colleague agreed
P25 the same, and group sync cannot see principals either: placing refused
DROP POLICY
UPDATE 1
   agreement needed false, state open
UPDATE 1
UPDATE 1
ERROR:  the candidate is not visible or not enabled
P26 the candidate is disabled before placing: refused
UPDATE 1
UPDATE 1
UPDATE 1
UPDATE 1
ERROR:  the candidate is not visible or not enabled
P27 filing for a suspended tenant: refused
UPDATE 1
ERROR:  tenant not active or not visible
P28 stuck: in the group, then disabled. admin_since and not_added refused. Staff remove them from the group: not_added UPDATE
UPDATE 1
UPDATE 1
UPDATE 1
UPDATE 1
UPDATE 1
UPDATE 1
ERROR:  not an administrator yet
ERROR:  may not stop
UPDATE 1
````
