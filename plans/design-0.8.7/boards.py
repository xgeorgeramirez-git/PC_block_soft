from common import *
def tiles(h, m, s, low):
    col = '#FFB199' if low else '#FFFFFF'
    def pair(v, lab):
        t=''.join(f'<div style="width: 52px; height: 66px; box-sizing: border-box; border-radius: 14px; background: #0A1A55; border: 3px solid {INK}; box-shadow: inset 0 3px 0 #2D4DC0; display: flex; align-items: center; justify-content: center; {outl(40,col,4)}">{d}</div>' for d in v)
        return f'<div style="display: flex; flex-direction: column; align-items: center; gap: 6px"><div style="display: flex; gap: 6px">{t}</div><div style="font-weight: 700; font-size: 13px; color: #C7D4FF">{lab}</div></div>'
    colon=f'<div style="{outl(36,"#C7D4FF",3)}; padding-bottom: 22px">:</div>'
    return f'<div style="display: flex; gap: 8px; align-items: center">{pair(h,"часы")}{colon}{pair(m,"минуты")}{colon}{pair(s,"секунды")}</div>'
def board(st, title, line, hms, low, cap, tag=''):
    return f'''<div>{caption(cap)}<div style="position: relative; width: 470px; box-sizing: border-box; {panel('#132C8A','#3A5DD6',24)}; padding: 16px 16px 18px; display: flex; flex-direction: column; gap: 12px">
      {close()}
      <div style="display: flex; gap: 12px; align-items: center; padding-right: 40px">{sticker(st,84)}
        <div style="display: flex; flex-direction: column; gap: 6px">{tag}<div style="{outl(22,WAIT if low else '#FFFFFF',3)}">{title}</div>
        <div style="font-weight: 600; font-size: 15px; line-height: 1.35; color: #DCE4FF">{line}</div></div></div>
      <div style="display: flex; justify-content: center">{tiles(*hms, low)}</div>
    </div></div>'''
def tag(name, bg, text):
    return f'<div style="display: flex; gap: 8px; align-items: center">{badge(name,bg,30,17)}<span style="font-weight: 800; font-size: 14px; color: #FFFFFF">{text}</span></div>'
grid=''.join([
 board('093','ОСТАЛОСЬ ВРЕМЕНИ','Через 30 минут время на сегодня закончится',('00','30','00'),False,'30 минут: спокойный стикер, белые цифры'),
 board('031','ОСТАЛОСЬ ВРЕМЕНИ','Через 15 минут время на сегодня закончится',('00','15','00'),True,'15 минут: задумчивый стикер, цифры светло-красные'),
 board('031','ОСТАЛОСЬ ВРЕМЕНИ','Через 5 минут время закончится. Сохрани игру',('00','05','00'),True,'5 минут'),
 board('031','ОСТАЛОСЬ НА ИГРЫ','Через 15 минут время на игры закончится',('00','15','00'),True,'Игры',tag('game','#FF6A4A','Игры')),
 board('093','ОСТАЛОСЬ НА ВИДЕО','Через 30 минут время на видео и соцсети закончится',('00','30','00'),False,'Видео и соцсети',tag('video','#3D86FF','Видео и соцсети')),
 board('104','ДО ЗАПРЕТНЫХ ЧАСОВ','Через 15 минут начнутся запретные часы',('00','15','00'),True,'Запретные часы: спящий стикер',tag('moon','#7B6CFF','Ночь')),
 board('093','ДО КОНЦА ПАУЗЫ','Через 5 минут закончится пауза',('00','05','00'),True,'Конец паузы'),
 board('112','ПОРА ОТДОХНУТЬ','Через 5 минут перерыв на 10 минут. Сохрани игру',('00','05','00'),False,'Перерыв на отдых: сонный стикер, звук как сейчас'),
])
body=f'''<div style="width: 1100px; box-sizing: border-box; padding: 28px 32px 36px; {BG}; font-family: Rubik, system-ui, sans-serif; color: #FFFFFF; display: flex; flex-direction: column; gap: 20px">
  <h1 style="margin: 0; {outl(34)}">Табло 30, 15, 5 минут и «Пора отдохнуть»</h1>
  <p style="margin: 0; max-width: 980px; font-weight: 600; font-size: 16px; line-height: 1.45; color: #DCE4FF">Правый нижний угол над часами, как сейчас. Секунды идут вживую. Закрывается само через 5 секунд или крестиком. Звук заказчика на каждом пороге, как сейчас. Стикер по остатку тем же правилом, что талисман окна: до часа спокойный, 15 минут и меньше задумчивый.</p>
  <div style="display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 26px 40px; align-items: start">{grid}</div>
</div>'''
write('Boards.dc.html', page('Табло 30, 15, 5 минут и «Пора отдохнуть»', 1100, 1450, body))
