# `cases.py`

````python
print("\n-- Stop, and filing for a suspended tenant")
t=T(); t.opened(); p('Q1','nava_app on its own connection ->',t.stop(),t.st())
a=T(); a.file(); b=T(); b.opened(); shift('80 hours'); one=con(None,a.t); one.execute("SET ROLE nava_groupsync"); r1=run(one,"UPDATE admin_restore SET state='stopped',stop_reason='lapsed' WHERE state='filed'"); one.execute("RESET ROLE"); one.execute("SELECT set_config('app.tenant_id',%s,false)",(str(b.t),)); one.execute("SET ROLE nava_app"); p('Q2','one session, group sync closes a row first ->',r1,'then nava_app stops ->',b.stop(one),b.st())
t=T(); t.opened(); p('Q3','the same again ->',t.stop(),t.st())
t=T(); c=t.r('nava_onboard'); c.execute("BEGIN"); c.execute("UPDATE tenants SET state='suspended' WHERE id=%s",(t.t,)); c.execute("INSERT INTO platform_audit_log(id,action,subject_type,subject_key,actor_system,source) VALUES(gen_random_uuid(),'state_change','tenant',%s,'op','onboarding')",(str(t.t),)); c.execute("COMMIT"); p('Q4','suspended tenant: file ->',t.file(),'| confirm ->',t.confirm())
print("\n-- B1: rights and policies ")
t=T(); p('R1','file, confirm, seen, agree ->',*t.opened(),t.agree()); shift('8 days'); p('R1','place ->',t.place())
t=T(); t.opened(); p('R2','staff press Stop ->',t.stop(),t.st())
for n in POL:
    # each policy taken away in turn, for every move that role makes
    out=[]; a=n!='g_ten'
    t=T(adm=True); 
    if a:
        drop(n); out.append(('file',t.file())); pols(); 
        if t.st()==[]: t.file()
        drop(n); out.append(('confirm',t.confirm())); pols()
    else:
        t.file(); t.confirm(); drop(n); out.append(('seen',t.seen())); pols(); t.seen(); t.agree(); shift('15 days'); drop(n); out+= [('place',t.place())]; pols(); t.place(); t.join(); drop(n); out+=[('admin_since',t.since())]; pols()
    p('R3',f"without {n} on {POL[n][0]}:",out)
drop('d_pr'); t=T(members=False); a=t.file(),t.confirm(); p('R4','no policy on principals, EMPTY administrators group, a colleague exists: confirm ->',a,'needs_agreement',S.execute("select needs_agreement from admin_restore where tenant_id=%s",(t.t,)).fetchone()[0]); pols(); t.seen(); shift('8 days'); p('R4','... placing without an agreement ->',t.place())
GP=S.execute("select polname, pg_get_expr(polqual,polrelid) from pg_policy where polrelid='principals'::regclass and 'nava_groupsync'::regrole=any(polroles)").fetchall(); p('R4b','policies of group sync on principals ->',[g[0] for g in GP])
drop('d_pr'); t=T(members=False); t.opened(); shift('8 days'); c1=t.r('nava_groupsync'); S.execute("CREATE POLICY zz_hide ON principals AS RESTRICTIVE FOR SELECT TO nava_groupsync USING (false)"); p('R4b','neither role sees principals, empty group, a colleague exists: placing ->',t.place(c1)); S.execute("DROP POLICY zz_hide ON principals"); pols()
S.execute("CREATE POLICY zz_hide ON group_members AS RESTRICTIVE FOR SELECT TO nava_groupsync USING (false)"); t=T(colleague=False,adm=False); t.opened(); S.execute("UPDATE principals SET enabled=true WHERE id=%s",(t.adm,)); shift('8 days'); p('R4c','group sync cannot see group_members (its policy of today), an unlisted administrator exists: placing ->',t.place(),'| the sync writes a membership ->',t.join()); S.execute("DROP POLICY zz_hide ON group_members")
drop('d_gm'); t=T(adm=True,colleague=False); a=t.file(),t.confirm(); p('R5','no policy on group_members, a listed administrator: confirm ->',a,S.execute("select cardinality(listed_admins),(not_before-notice_at)::text from admin_restore where tenant_id=%s",(t.t,)).fetchone()); pols(); t.seen(); shift('8 days'); p('R5','... placing after 8 days ->',t.place())

print("\n-- B2: admin_since and not_added")
t=placed(); shift('16 days'); p('W1','Keycloak 8 days late: X approves ->',t.approve(t.x),'| admin_since before the membership ->',t.since())
s=t.r('nava_groupsync'); s.execute("BEGIN"); a=t.join(s),t.since(s); s.execute("COMMIT"); p('W2','membership and admin_since in one transaction ->',a,t.st())
shift('22 days 23 hours'); p('W2','6 d 23 h later X approves ->',t.approve(t.x)); shift('23 days 1 hour'); p('W2','7 d 1 h later ->',t.approve(t.x))
t=placed(); t.join(); p('W3','membership committed, admin_since not yet: X approves ->',t.approve(t.x),'; next cycle, nothing changed: admin_since ->',t.since())
t=placed(); shift('14 days'); a=t.close('not_added'); shift('15 days 1 hour'); p('W4','not_added after 6 days ->',a,'| after 7 ->',t.close('not_added'),t.st()); t.join(); p('W4','joins an hour later: approves ->',t.approve(t.x),'| new restore can be filed ->',t.file()); shift('22 days 2 hours'); p('W4','7 days after the close: approves ->',t.approve(t.x))
t=placed(); shift('16 days'); t.join(); p('W5','not_added while a member ->',t.close('not_added'))
t=placed(); t.join(); S.execute("UPDATE principals SET enabled=false WHERE id=%s",(t.x,)); shift('30 days'); p('W6','member, but disabled before admin_since; 22 days later: admin_since ->',t.since(),'| not_added ->',t.close('not_added'),'| operator stops ->',run(t.r('nava_directory'),"UPDATE admin_restore SET state='stopped',stopped_by_operator='op1' WHERE state='placed'"),'| new restore ->',t.file())
S.execute("UPDATE principals SET deleted_at=now() WHERE id=%s",(t.x,)); t.r('nava_groupsync').execute("DELETE FROM group_members WHERE principal_id=%s",(t.x,)); p('W6','account deleted, sync removed the membership: not_added ->',t.close('not_added'))

t=placed(); t.join(); S.execute("UPDATE principals SET enabled=false WHERE id=%s",(t.x,)); shift('16 days'); a=t.close('not_added'); t.r('nava_groupsync').execute("DELETE FROM group_members WHERE principal_id=%s",(t.x,)); p('W7','stuck, then staff remove them from the group and the sync copies it: not_added before ->',a,'| after ->',t.close('not_added'),t.st(),'| new restore ->',t.file())
print("\n-- Same moment")
t=T(); t.opened(); shift('8 days'); p('M1','agree, then place:',race(t,'nava_app',lambda c:t.agree(c),'nava_groupsync',lambda c:t.place(c)))
t=T(); t.opened(); shift('8 days'); p('M2','agree rolled back, place:',race(t,'nava_app',lambda c:t.agree(c),'nava_groupsync',lambda c:t.place(c),end='ROLLBACK'))
t=T(); t.opened(); shift('8 days'); p('M3','stop, then agree:',race(t,'nava_app',lambda c:t.stop(c),'nava_app',lambda c:t.agree(c)))
t=T(); t.opened(); t.agree(); shift('8 days'); p('M4','stop, then place:',race(t,'nava_app',lambda c:t.stop(c),'nava_groupsync',lambda c:t.place(c)))
t=T(); t.opened(); t.agree(); shift('8 days'); p('M5','place, then stop:',race(t,'nava_groupsync',lambda c:t.place(c),'nava_app',lambda c:t.stop(c)))
t=placed(); i=t.req(); p('M6','join and admin_since held open, X approves:',race(t,'nava_groupsync',lambda c:(t.join(c),t.since(c)),'nava_app',lambda c:t.approve(t.x,i,c)))
t=placed(); shift('16 days'); i=t.req(); p('M7','not_added held open, X approves:',race(t,'nava_groupsync',lambda c:t.close('not_added',c),'nava_app',lambda c:t.approve(t.x,i,c)))
t=placed(); shift('16 days'); p('M8','WITHOUT the sync lock: join and admin_since, then not_added:',race(t,'nava_groupsync',lambda c:(t.join(c),t.since(c)),'nava_groupsync',lambda c:t.close('not_added',c)))
t=placed(); shift('16 days'); p('M9','WITHOUT the sync lock: not_added, then join and admin_since:',race(t,'nava_groupsync',lambda c:t.close('not_added',c),'nava_groupsync',lambda c:(t.join(c),t.since(c)))); p('M9','X approves ->',t.approve(t.x))
t=placed(); shift('16 days'); p('M10','not_added, then a new filing:',race(t,'nava_groupsync',lambda c:t.close('not_added',c),'nava_directory',lambda c:t.file(c)))

print("\n-- B3 and wider access, on the real access_change_request")
EFF="SELECT access_two_person, access_two_person OR EXISTS(SELECT 1 FROM admin_restore r WHERE r.tenant_id=tenants.id AND waiting(r.state,r.lapses_at,r.admin_since,r.stop_reason,r.stopped_at)) FROM tenants WHERE id=%s"
def off(t): 
    c=t.r('nava_onboard'); c.execute("BEGIN"); r=run(c,"UPDATE tenants SET access_two_person=false WHERE id=%s",(t.t,)); c.execute("INSERT INTO platform_audit_log(id,action,subject_type,subject_key,actor_system,source) VALUES(gen_random_uuid(),'update','tenant',%s,'op','onboarding')",(str(t.t),)); c.execute("COMMIT"); return r
def eff(t): return t.r('nava_app').execute(EFF,(t.t,)).fetchone()
t=T(colleague=False); p('T1','switched off before filing ->',off(t),'(stored, in effect)',eff(t)); t.opened(); p('T1','notice',eff(t)); shift('8 days'); t.place(); p('T1','placed',eff(t)); t.join(); t.since(); shift('14 days 23 hours'); p('T1','6 d 23 h after admin_since',eff(t)); shift('15 days 1 hour'); p('T1','7 d 1 h after',eff(t))
t=T(adm=True); t.opened(); p('T2','switched off during the notice ->',off(t),eff(t))
def acr(t,who):
    i=uuid.uuid4(); c=t.r('nava_app')
    with con() as r: r.execute("SET session_replication_role=replica"); r.execute("INSERT INTO access_change_request(tenant_id,id,kind,setting_value,requested_by,expires_at) VALUES(%s,%s,'setting',false,%s,now()+interval '1 day')",(t.t,i,t.c))
    c.execute("BEGIN"); r=run(c,"UPDATE access_change_request SET state='approved',decided_by=%s,decided_at=now() WHERE id=%s",(who,i)); c.execute("ROLLBACK"); return r
t.join(who=t.x); p('T3','change request during the notice: new administrator approves ->',acr(t,t.x),'| listed one ->',acr(t,t.adm))

print("\n-- B1: both logs with the real commit checks, policies for the subject admin_restore only")
S.execute("ALTER TABLE audit_log DROP CONSTRAINT IF EXISTS audit_log_subject_type_check; ALTER TABLE platform_audit_log DROP CONSTRAINT IF EXISTS platform_audit_log_subject_type_check")
cols=S.execute("select string_agg(column_name,',') from information_schema.column_privileges where table_name='audit_log' and grantee='nava_onboard' and privilege_type='INSERT'").fetchone()[0]
for ro in('nava_directory','nava_groupsync'):
    S.execute(f"GRANT INSERT({cols}), SELECT(tenant_id,occurred_at,txid,subject_type,subject_id,version_after) ON audit_log TO {ro}")
    for k,cl in(('i','FOR INSERT TO {} WITH CHECK'),('s','FOR SELECT TO {} USING')):
        S.execute(f"DROP POLICY IF EXISTS ar_{k}_{ro} ON audit_log; CREATE POLICY ar_{k}_{ro} ON audit_log {cl.format(ro)} (tenant_id{OWN} AND subject_type='admin_restore')")
S.execute("GRANT INSERT(id,action,subject_type,subject_key,actor_system,source), SELECT(txid,subject_type,subject_key) ON platform_audit_log TO nava_directory; DROP POLICY IF EXISTS ar_i ON platform_audit_log; DROP POLICY IF EXISTS ar_s ON platform_audit_log; CREATE POLICY ar_i ON platform_audit_log FOR INSERT TO nava_directory WITH CHECK (subject_type='admin_restore'); CREATE POLICY ar_s ON platform_audit_log FOR SELECT TO nava_directory USING (subject_type='admin_restore')")
S.execute("CREATE CONSTRAINT TRIGGER ar_aud AFTER INSERT OR UPDATE ON admin_restore DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION audit_commit_check('admin_restore','id'); CREATE CONSTRAINT TRIGGER ar_plat AFTER INSERT OR UPDATE ON admin_restore DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (current_user='nava_directory') EXECUTE FUNCTION platform_audit_commit_check('admin_restore','id')")
def logged(t,role,f,tenant=True,platform=False,subject='admin_restore'):
    c=t.r(role); c.execute("BEGIN"); r=[f(c)]; i=c.execute("SELECT id FROM admin_restore ORDER BY filed_at DESC LIMIT 1").fetchone(); i=i[0] if i else uuid.uuid4()
    if tenant: r.append(run(c,"INSERT INTO audit_log(tenant_id,id,domain,action,subject_type,subject_id,actor_system,source) VALUES(t(),gen_random_uuid(),'audit','state_change',%s,%s,'op','system')",(subject,i)))
    if platform: r.append(run(c,"INSERT INTO platform_audit_log(id,action,subject_type,subject_key,actor_system,source) VALUES(gen_random_uuid(),'create',%s,%s,'op','system')",(subject,str(i))))
    r.append(run(c,"COMMIT")); return r
t=T(); p('G1','file, tenant log only ->',logged(t,'nava_directory',t.file)); p('G1','file, both logs ->',logged(t,'nava_directory',t.file,platform=True)); p('G2','confirm, both ->',logged(t,'nava_directory',t.confirm,platform=True))
p('G3','directory writes a "record" entry ->',logged(t,'nava_directory',lambda c:'-',subject='record')[1]); p('G3','group sync writes a "record" entry ->',logged(t,'nava_groupsync',lambda c:'-',subject='record')[1])
p('G4','candidate seen, no entry ->',logged(t,'nava_groupsync',t.seen,tenant=False)); p('G4','with an entry ->',logged(t,'nava_groupsync',t.seen)); p('G5','agree ->',logged(t,'nava_app',t.agree)); shift('8 days'); p('G6','place ->',logged(t,'nava_groupsync',t.place)); t.join(); p('G7','admin_since ->',logged(t,'nava_groupsync',t.since))
t=T(); logged(t,'nava_directory',t.file,platform=True); logged(t,'nava_directory',t.confirm,platform=True); p('G8','staff press Stop ->',logged(t,'nava_app',t.stop),t.st())
S.execute("DROP TRIGGER w ON access_change_request")
````
