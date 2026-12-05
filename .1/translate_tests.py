# Applies the dictionary in translate_new_strings.py to string literals inside *_test.go files.
import re,glob,sys
ns={}
exec(open('.1/translate_new_strings.py',encoding='utf-8').read().split('KEEP=')[0],ns)
M=ns['M']
M.update({' 上移':' move up',' 下移':' move down','外部播放':'External player','分屏':'Split screen','设置 → 播放':'Settings → Play','设置 → 红果短剧':'Settings → Hongguo Short Dramas','设置 → 模式':'Settings → Modes'})
han=re.compile('[一-鿿]')
skip={'真人剧','漫剧','（','）','抖音','红果','人人','B站','恢复','取消','地址','密码','备份','连接','上传','下载','导入','导出','广告','直播','窗口','播放器','用户名','重试','选季','倒序','正序','启动参数','上传中…','全屏','网页全屏','登录','操作失败：'}
keys=sorted([k for k in M if han.search(k) and k not in skip and (len(han.findall(k))>=3 or k in ('外部播放','分屏','设置 → 播放','设置 → 模式',' 上移',' 下移'))],key=lambda k:-len(k))
n=0
for f in glob.glob('internal/**/*_test.go',recursive=True):
    s=open(f,encoding='utf-8',newline='').read();s0=s
    def sub(m):
        b=m.group(1)
        if not han.search(b): return m.group(0)
        for k in keys:
            if k in b: b=b.replace(k,M[k].replace('"',chr(92)+'"'))
        return '"'+b+'"'
    s=re.sub('"((?:[^"'+chr(92)+chr(92)+chr(92)+'n]|'+chr(92)+chr(92)+'.)*)"',sub,s)
    if s!=s0: open(f,'w',encoding='utf-8',newline='').write(s);n+=1
print(n)
