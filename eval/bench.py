import json,glob,re,sys,math,time,urllib.request,collections,concurrent.futures as cf
import os;N=os.environ['NOTES_DIR'].rstrip('/')+'/';fs=sorted(glob.glob(N+'*/2*.md'));I=range(len(fs));T=[];Q=[];A=[];FULL=[]
for f in fs:
    s=open(f).read();t=re.search(r'^title: (.*)',s,re.M);T.append(t[1] if t else re.search(r'^# (.*)',s,re.M)[1])
    b=re.split(r'\n## (?=[A-Z])',s);Q.append(b[1].split('\n',1)[1].strip() if len(b)>1 else '');A.append('\n'.join(x.split('\n',1)[1].strip() for x in b[2:]));FULL.append(Q[-1]+'\n'+A[-1])
def chunks(s,n=1000,o=100):
    s=s.strip();return [s[i:i+n] for i in range(0,max(1,len(s)-o),n-o)] or ['']
SETS={'A':(A,[None]*len(fs)),'B':(FULL,T)};NAME={f.rsplit('/',1)[-1]:i for i,f in enumerate(fs)};H={NAME[k]:v for k,v in json.load(open('queries_cross_language.json')).items()}
HC={NAME[k]:v for k,v in json.load(open('queries_same_language.json')).items()};SETS['C']=SETS['B']
QS={'A':{i:Q[i][:1500] for i in I if Q[i] and A[i]},'B':H,'C':HC}
def emb(port,L):
    r=urllib.request.Request(f'http://127.0.0.1:{port}/v1/embeddings',json.dumps({'input':L}).encode(),{'content-type':'application/json'});return [d['embedding'] for d in json.load(urllib.request.urlopen(r,timeout=250))['data']]
def run(m,port):
    t=time.time();o={}
    for k,(D,ti) in SETS.items():
        if k=='C':o[k]={'c':o['B']['c'],'v':o['B']['v']}
        C=[] if k=='C' else [(i,f'title: {ti[i] or "none"} | text: {c}') for i in I for c in chunks(D[i])];V=[]
        for j in range(0,len(C),8):V+=emb(port,[c for _,c in C[j:j+8]])
        o[k]={'c':[i for i,_ in C],'v':V} if C else o[k]
        for p,pp in(('search','task: search result | query: '),('code','task: code retrieval | query: '),('qa','task: question answering | query: '),('none','')):
            ks=list(QS[k]);R=[]
            for j in range(0,len(ks),8):R+=emb(port,[pp+QS[k][i] for i in ks[j:j+8]])
            o[k][p]=dict(zip(ks,R))
    print(m,'chunks',[len(o[k]['c']) for k in o],round(time.time()-t),'s',flush=True);return o
def tok(s):
    s=s.lower();w=re.findall(r'[a-z0-9_]+',s);w+=[y for x in w if '_' in x for y in x.split('_') if y]
    for z in re.findall(r'[\u4e00-\u9fff]+',s):w+=[z[i:i+2] for i in range(len(z)-1)] or [z]
    return w
def bm(D,q):
    t=[collections.Counter(tok(d)) for d in D];L=[sum(x.values()) for x in t];av=sum(L)/len(L);df=collections.Counter(w for x in t for w in x);n=len(D)
    return [sum(math.log(1+(n-df[w]+.5)/(df[w]+.5))*x[w]*2.2/(x[w]+1.2*(.25+.75*l/av)) for w in set(tok(q)) if w in x) for x,l in zip(t,L)]
def rk(s):return sorted(I,key=lambda i:-s[i])
def rrf(*r):
    s=collections.Counter()
    for x in r:
        for p,i in enumerate(x):s[i]+=1/(20+p)
    return rk(s)
def rep(n,R,g):
    x=[r.index(i)+1 for i,r in zip(g,R)];k=len(x);print(f'  {n:<22} top1={sum(a==1 for a in x)/k:4.0%} top3={sum(a<=3 for a in x)/k:4.0%} top5={sum(a<=5 for a in x)/k:4.0%} MRR={sum(1/a for a in x)/k:.3f}');return x
if __name__=='__main__':
    print('notes',len(fs))
    with cf.ThreadPoolExecutor(2) as ex:O=dict(zip(['v1','v2'],ex.map(lambda z:run(*z),[('v1',39191),('v2',39192)])))
    print('emb done',flush=True);json.dump(O,open('real_vec.json','w'))
    for k,(D,ti) in SETS.items():
        g=list(QS[k]);print(f'== {k} n={len(g)}');docs=[(ti[i] or '')+' '+D[i] for i in I];B=[rk(bm(docs,QS[k][i])) for i in g];rep('BM25 keyword',B,g);V={}
        for m in O:
            o=O[m][k]
            for p in('search','qa','code','none'):
                R=[]
                for i in g:
                    q=o[p][i];s=[-9]*len(fs)
                    for d,v in zip(o['c'],o['v']):s[d]=max(s[d],sum(a*b for a,b in zip(q,v)))
                    R.append(rk(s))
                V[m,p]=(R,rep(f'{m} {p}',R,g))
            rep(f'{m} search + BM25',[rrf(a,b) for a,b in zip(V[m,'search'][0],B)],g)
        a,b=V['v1','search'][1],V['v2','search'][1];print('  paired by rank: v1 better',sum(x<y for x,y in zip(a,b)),'v2 better',sum(x>y for x,y in zip(a,b)))
        if k=='B':
            print('  v1 misses>3',[(i,QS[k][i][:18],r) for i,r in zip(g,a) if r>3])
            for nm,f in(('zh→en',lambda i:re.search('[\u4e00-\u9fff]',H[i]) and not re.search('[\u4e00-\u9fff]{4}',T[i])),('en→zh',lambda i:not re.search('[\u4e00-\u9fff]',H[i]) and re.search('[\u4e00-\u9fff]{4}',T[i]))):
                ix=[j for j,i in enumerate(g) if f(i)];print('  ',nm,len(ix),*(f'{n} top3={sum(x[j]<=3 for j in ix)/len(ix):.0%}' for n,x in(('bm25',[r.index(i)+1 for i,r in zip(g,B)]),('v1',a),('v2',b))))
