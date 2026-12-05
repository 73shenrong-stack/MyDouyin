import re,glob,collections
S='.1/'
BS=chr(92)
base=set()
for l in open(S+'known-chinese-data-baseline.txt',encoding='utf-8'):
    m=re.match(r'(.*?):(\d+): (.*)',l.rstrip('\n'))
    if m: base.add((m.group(1).replace(BS,'/'),m.group(3).strip()[:100]))
new=[]
for f in glob.glob('internal/**/*.go',recursive=True)+glob.glob('*.go'):
    if f.endswith('_test.go'):continue
    f2=f.replace(BS,'/')
    for i,l in enumerate(open(f,encoding='utf-8',errors='replace'),1):
        t=l.strip()
        if t.startswith('//'):continue
        if re.search(r'"[^"]*[\u4e00-\u9fff][^"]*"',t) or re.search(r'`[^`]*[\u4e00-\u9fff]',t):
            if (f2,t[:100]) not in base: new.append((f2,i,t))
open(S+'new_han.txt','w',encoding='utf-8').write('\n'.join(f'{f}:{i}: {t}' for f,i,t in new))
print(len(new),collections.Counter(f for f,_,_ in new).most_common())
