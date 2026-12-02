import subprocess, sys, time
cols1 = "qwertyuiop"; xs1=[104,211,314,417,520,623,726,830,933,1036]
cols2 = "asdfghjkl";  xs2=[104,211,314,417,520,623,726,830,933]
cols3 = "zxcvbnm";    xs3=[211,314,417,520,623,726,830]
pos={}
for ch,x in zip(cols1,xs1): pos[ch]=(x,1671)
for ch,x in zip(cols2,xs2): pos[ch]=(x,1864)
for ch,x in zip(cols3,xs3): pos[ch]=(x,2051)
pos[" "]=522,2237
pos["."]=713,2237

def taps(text):
    cmds=[]
    for ch in text:
        if ch not in pos:
            raise SystemExit("no key for %r" % ch)
        x,y=pos[ch]
        cmds.append("input tap %d %d" % (x,y))
    return "; ".join(cmds)

if __name__=="__main__":
    text=sys.argv[1]
    subprocess.run(["adb","shell",taps(text)],check=True)
