# Lists lines of the ORIGINAL (base commit) code where a Chinese string literal is used to match/compare/split
# data, and that no longer exist in the current tree. Each hit must be reviewed: translating them breaks logic.
import re,subprocess,sys,glob
base=sys.argv[1] if len(sys.argv)>1 else 'd6f21f5'
han=re.compile('[一-鿿]')
pat=re.compile(r'strings\.(Contains|HasPrefix|HasSuffix|TrimPrefix|TrimSuffix|TrimLeft|TrimRight|Trim|Index|LastIndex|Split|SplitN|Count|ReplaceAll|Replace|Cut|EqualFold)|==|!=|\bcase\b|\[\]string\{|map\[string\]|regexp\.|MustCompile|\.Match|HasText')
files=subprocess.run(['git','ls-tree','-r','--name-only',base],capture_output=True,text=True).stdout.split()
for f in files:
    if not f.endswith('.go') or f.endswith('_test.go') or not f.startswith('internal'): continue
    try: cur=set(l.strip() for l in open(f,encoding='utf-8',errors='replace'))
    except FileNotFoundError: continue
    old=subprocess.run(['git','show',base+':'+f],capture_output=True,text=True,encoding='utf-8',errors='replace').stdout
    for i,l in enumerate(old.split('\n'),1):
        t=l.strip().rstrip('\r')
        if t.startswith('//') or not han.search(t) or not pat.search(t): continue
        if t not in cur and t.rstrip('\r') not in cur:
            print(f'{f}:{i}: {t[:170]}')
