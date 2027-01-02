"""Steal and the host's CPU record for every counted round and every A B B A group.

    python steal_check.py STEAL.log HOST-CPU.json FOLDER...
"""
import json,glob,sys,os
from datetime import datetime as D
p=lambda s:D.fromisoformat(s.replace('Z','+00:00')).timestamp()
st=[(p(a),float(b),float(c)) for a,b,c in (l.split() for l in open(sys.argv[1]) if len(l.split())==3)]
mt=[(p(x['timestamp']),x['cpuUsedPct']) for x in json.load(open(sys.argv[2]))['metrics']]
def avg(rows,a,b,k):
    """Mean over a..b; each row covers the time since the row before it."""
    n=d=0
    for x,y in zip(rows,rows[1:]):
        o=min(y[0],b)-max(x[0],a)
        if o>0 and y[0]-x[0]<60: n+=o*y[k]; d+=o
    return n/d if d else None
f=lambda v:'-' if v is None else f'{v:.1f}'
for d in sys.argv[3:]:
    for n in sorted(glob.glob(d+'/rounds*.jsonl')):
        rs=[json.loads(l) for l in open(n)]; print(os.path.basename(n),rs[0]['at'])
        c=[(avg(st,p(r['at']),p(r['at'])+r['seconds'],2),avg(st,p(r['at']),p(r['at'])+r['seconds'],1)) for r in rs if r['round']>0]
        s=[x[0] for x in c if x[0] is not None]
        m=avg(mt,p(rs[0]['at']),p(rs[-1]['at'])+30,1)
        print('   counted',len(c),'with steal log',len(s),'max steal',f(max(s) if s else None),'min used',f(min([x[1] for x in c if x[1] is not None],default=None)),'host cpu avg',f(m), 'errors',sum(r['errors'] for r in rs),'flags',[r['flags'] for r in rs if r.get('flags')])
    for n in sorted(glob.glob(d+'/pair*.jsonl')):
        q=json.loads(open(n).readline()); b=q['blocks']; g=[avg(st,p(b[i]['at']),p(b[i+3]['at'])+5,2) for i in range(0,len(b),4)]; s=[x for x in g if x is not None]
        print(os.path.basename(n),b[0]['at'][:19],'groups',len(g),'with steal',len(s),'max',f(max(s) if s else None),'host cpu',f(avg(mt,p(b[0]['at']),p(b[-1]['at']),1)),'min host',f(min([x[1] for x in mt if p(b[0]['at'])<x[0]<p(b[-1]['at'])],default=None)),q['errors'],q.get('flags'))
