# Zeichnet das Programmsymbol: ein Blatt Papier, davor das Adernpaar von Net Watch.
import math,sys
from PIL import Image,ImageDraw
def draw(n):
    k=4 if n>64 else 8;N=n*k;im=Image.new('RGBA',(N,N));d=ImageDraw.Draw(im)
    d.rounded_rectangle((0,0,N-1,N-1),N*.2,fill='#1b2a33')
    P=lambda *a:[(x*N,y*N) for x,y in a]
    d.polygon(P((.24,.12),(.6,.12),(.78,.3),(.78,.88),(.24,.88)),fill='#e4ebee')
    d.polygon(P((.6,.12),(.78,.3),(.6,.3)),fill='#a3b4bd')
    pts=lambda s:[(N*(.1+.8*i/200),N*(.58+s*.13*math.sin(i/200*math.pi*(2 if n>24 else 1.5)+(.0 if n>24 else .5)))) for i in range(201)]
    w=N*(.095 if n>24 else .13)
    def seg(p,c):
        for x,y in p:d.ellipse((x-w/2,y-w/2,x+w/2,y+w/2),fill=c)
    b,o=pts(-1),pts(1);seg(b,'#2f7fc4');seg(o,'#e07f22');seg(b[120:],'#2f7fc4') if n>24 else None
    return im.resize((n,n),Image.LANCZOS)
S=[256,128,64,48,32,24,20,16];im=[draw(n) for n in S];im[0].save(sys.argv[1],append_images=im[1:],sizes=[(n,n) for n in S]);im[0].save(sys.argv[2])
