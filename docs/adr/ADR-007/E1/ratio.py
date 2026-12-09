import json,sys
d=json.load(open(sys.argv[1]))
def find(o,path=()):
    if isinstance(o,dict):
        if '$value' in o: yield path,o['$value']
        for k,v in o.items():
            if not k.startswith('$'): yield from find(v,path+(k,))
cols={}
for p,v in find(d):
    if isinstance(v,str) and v.startswith('#'): cols['/'.join(p)]=v
def lum(h):
    h=h[1:7]; c=[int(h[i:i+2],16)/255 for i in (0,2,4)]
    c=[x/12.92 if x<=0.04045 else ((x+0.055)/1.055)**2.4 for x in c]
    return .2126*c[0]+.7152*c[1]+.0722*c[2]
def r(a,b):
    la,lb=sorted([lum(a),lum(b)],reverse=True); return (la+.05)/(lb+.05)
for mode in ('light','dark'):
    m={k.split('/')[-1].split('.')[-1] if False else k:v for k,v in cols.items() if mode in k}
    get=lambda n: next(v for k,v in m.items() if k.endswith(n) and not k.endswith('-'+n) and not k.endswith(n+'-strong'))
    for a,b in [('border','surface'),('border','bg'),('border-strong','surface'),('border-strong','bg'),('border-strong','surface-sunken')]:
        print(mode,a,b,get(a),get(b),round(r(get(a),get(b)),2))
