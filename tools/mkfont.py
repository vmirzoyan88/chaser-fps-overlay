# Converts the two open-licensed fonts to compact outlines (assets/*.json).
import json,os
from fontTools.ttLib import TTFont
from fontTools.varLib import instancer
from fontTools.pens.recordingPen import DecomposingRecordingPen
from fontTools.pens.basePen import decomposeQuadraticSegment
R="/usr/share/fonts/truetype/google-fonts/ofl/"
chars=[chr(c) for c in range(32,127)]+list("×·–—°%…")
def conv(f):
    gs=f.getGlyphSet();cm=f.getBestCmap();out={}
    for c in chars:
        if ord(c) not in cm: continue
        n=cm[ord(c)];p=DecomposingRecordingPen(gs);gs[n].draw(p)
        o=[]
        for op,a in p.value:
            if op=="moveTo":o+=[0,*a[0]]
            elif op=="lineTo":o+=[1,*a[0]]
            elif op=="qCurveTo":
                assert a[-1] is not None
                for q,e in decomposeQuadraticSegment(a):o+=[2,*q,*e]
            elif op=="closePath":o+=[3]
        out[c]={"a":gs[n].width,"p":[round(v) for v in o]}
    return {"upm":f["head"].unitsPerEm,"g":out}
body=instancer.instantiateVariableFont(TTFont(R+"roboto/Roboto[wdth,wght].ttf"),{"wght":600,"wdth":100})
bold=instancer.instantiateVariableFont(TTFont(R+"roboto/Roboto[wdth,wght].ttf"),{"wght":750,"wdth":100})
d={"body":conv(body),"bold":conv(bold),"black":conv(TTFont(R+"archivoblack/ArchivoBlack-Regular.ttf"))}
os.makedirs("assets",exist_ok=True);
for k,v in d.items(): json.dump(v,open(f"assets/{k}.json","w"),separators=(",",":"),ensure_ascii=False)
