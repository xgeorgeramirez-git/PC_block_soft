from common import *
# Состояния значка: (id, подпись, основа, блик, надпись, цвет надписи, доля полосы, значок вместо цифр)
ST=[
 ('g','Больше 1 ч','#138A4F','#2FB46E','2ч','#FFFFFF',0.75,None),
 ('b','От 15 мин до 1 ч','#2552D9','#5B86FF','45','#FFFFFF',0.45,None),
 ('r','15 мин и меньше','#C81E1E','#F05A5A','12','#FFFFFF',0.15,None),
 ('o','Время вышло','#C81E1E','#F05A5A','0','#FFFFFF',0,None),
 ('u','Без лимита','#138A4F','#2FB46E','∞','#FFFFFF',1,None),
 ('p','Пауза','#FFB800','#FFE066',None,INK,None,'<path d="M11 9h4v14h-4zm6 0h4v14h-4z" fill="#0B1D5C"/>'),
 ('f','Запретные часы','#5B4BDB','#8A7DFF',None,'#FFFFFF',None,'<path d="M22.5 18.6A7.5 7.5 0 1 1 13.4 9.5a6 6 0 0 0 9.1 9.1z" fill="#FFFFFF"/>'),
 ('n','Родитель (не ребёнок)','#13287A','#3A5DD6',None,'#FFFFFF',None,'<path d="M16 7.5 9.5 10v5c0 4.2 2.8 7.8 6.5 9 3.7-1.2 6.5-4.8 6.5-9v-5z" fill="#FFFFFF"/><path d="m13 16 2.2 2.2 4-4.4" fill="none" stroke="#13287A" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/>'),
 ('w','Нет данных','#59616A','#7D868F',None,'#FFFFFF',None,'<circle cx="11" cy="16" r="2" fill="#FFFFFF"/><circle cx="16" cy="16" r="2" fill="#FFFFFF"/><circle cx="21" cy="16" r="2" fill="#FFFFFF"/>'),
]
def sym(v, s):
    i,_,base,hi,lab,col,frac,g = s
    bar = v=='b' and frac is not None
    ty = 19.5 if bar else 22
    fs = 17 if lab and len(lab)<=2 else 13
    if lab: mark=f'<text x="16" y="{ty}" text-anchor="middle" font-family="Rubik, sans-serif" font-weight="900" font-size="{fs}" fill="{col}" stroke="#0B1D5C" stroke-width="2.4" paint-order="stroke" letter-spacing="-0.5">{lab}</text>'
    else: mark=g if not bar else f'<g transform="translate(0 -2)">{g}</g>'
    barsvg = f'<rect x="6" y="23.5" width="20" height="4" rx="2" fill="#0B1D5C"/><rect x="6.8" y="24.3" width="{max(0,18.4*frac):.1f}" height="2.4" rx="1.2" fill="#FFFFFF"/>' if bar else ''
    return f'''<symbol id="{v}{i}" viewBox="0 0 32 32"><linearGradient id="gr{v}{i}" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="{hi}"/><stop offset="0.6" stop-color="{base}"/></linearGradient>
<rect x="1" y="1" width="30" height="30" rx="8" fill="url(#gr{v}{i})" stroke="#0B1D5C" stroke-width="2"/><path d="M5 5.5h22" stroke="#FFFFFF" stroke-opacity="0.45" stroke-width="2" stroke-linecap="round"/>{mark}{barsvg}</symbol>'''
defs='<svg width="0" height="0" style="position: absolute" aria-hidden="true">'+''.join(sym(v,s) for v in 'ab' for s in ST)+'</svg>'
def ic(v,i,px,label=None):
    a = f'role="img" aria-label="{label}"' if label else 'aria-hidden="true"'
    return f'<svg width="{px}" height="{px}" {a}><use href="#{v}{i}"/></svg>'
def row(v, title, note):
    cells=''.join(f'''<div style="display: flex; flex-direction: column; align-items: center; gap: 10px; width: 104px">
      {ic(v,s[0],88,s[1])}
      <div style="display: flex; align-items: flex-end; gap: 4px; height: 34px">{ic(v,s[0],32)}{ic(v,s[0],24)}{ic(v,s[0],20)}{ic(v,s[0],16)}</div>
      <div style="font-weight: 700; font-size: 12px; line-height: 1.25; color: #DCE4FF; text-align: center">{s[1]}</div></div>''' for s in ST)
    return f'''<section style="{panel('#132C8A','#3A5DD6',22)}; padding: 18px 20px 20px; display: flex; flex-direction: column; gap: 14px">
      <div style="display: flex; align-items: baseline; gap: 14px"><h2 style="margin: 0; {outl(24,WAIT,3)}">{title}</h2><span style="font-weight: 600; font-size: 15px; color: #DCE4FF">{note}</span></div>
      <div style="display: flex; gap: 4px; flex-wrap: wrap">{cells}</div></section>'''
def bar(v, dark, scale):
    bg, fg = ('#1F1F1F','#FFFFFF') if dark else ('#EEF0F3','#1B1F23')
    px = 16*scale
    icons=''.join(f'<span style="display: inline-flex">{ic(v,i,px)}</span>' for i in 'gbr')
    return f'''<div style="display: flex; align-items: center; justify-content: flex-end; gap: {10*scale}px; height: {40*scale}px; padding: 0 {14*scale}px; border-radius: 10px; background: {bg}; color: {fg}; font-family: 'Segoe UI', system-ui, sans-serif; font-size: {12*scale}px; line-height: 1.2">
      <svg width="{14*scale}" height="{14*scale}" viewBox="0 0 24 24" aria-hidden="true"><path d="M3 9h4l5-4v14l-5-4H3z" fill="{fg}"/></svg>{icons}<div style="text-align: right">16:27<br>11.12.2026</div></div>'''
def strips(v):
    return f'''<div style="display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px">
      <div>{caption('Тёмная панель задач, масштаб 100 % (16 px)')}{bar(v,True,1)}</div>
      <div>{caption('Светлая панель задач, масштаб 100 % (16 px)')}{bar(v,False,1)}</div>
      <div>{caption('Тёмная панель задач, масштаб 200 % (32 px)')}{bar(v,True,2)}</div>
      <div>{caption('Светлая панель задач, масштаб 200 % (32 px)')}{bar(v,False,2)}</div></div>'''
body=f'''<div style="width: 1100px; box-sizing: border-box; padding: 28px 32px 36px; {BG}; font-family: Rubik, system-ui, sans-serif; color: #FFFFFF; display: flex; flex-direction: column; gap: 20px">
  {defs}
  <h1 style="margin: 0; {outl(34)}">Значок у часов</h1>
  <p style="margin: 0; max-width: 1000px; font-weight: 600; font-size: 16px; line-height: 1.45; color: #DCE4FF">Объёмная «игровая» кнопка с тёмной обводкой и бликом. Цвет по остатку тем же правилом, что в окне родителя и на телефоне: больше 1 ч зелёный, до 1 ч синий, 15 мин и меньше красный. Цифры остатка, как сейчас: минуты до 99, дальше часы («2ч»). Крупно, затем настоящие размеры 32, 24, 20 и 16 px. На 16 px цифры рисуются по пикселям вручную, чтобы были чёткими. Карточка по щелчку и панель родителя не меняются.</p>
  {row('a','Вариант А','только цифры')}
  {row('b','Вариант Б','цифры и полоска-«энергия» снизу, как шкала в окне ребёнка')}
  <h2 style="margin: 6px 0 0; {outl(24)}">Как выглядит у часов</h2>
  {caption('Три значка рядом: зелёный, синий, красный. Сначала вариант А.')}
  {strips('a')}
  {caption('Вариант Б у часов')}
  {strips('b')}
</div>'''
write('TrayIcon.dc.html', page('Значок у часов', 1100, 1500, body))
