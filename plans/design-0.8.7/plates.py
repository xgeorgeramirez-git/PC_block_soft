from common import *
def plate(st, title, text, color, cap, x=True):
    return f'''<div>{caption(cap)}<div style="position: relative; width: 470px; box-sizing: border-box; {panel('#132C8A','#3A5DD6',24)}; padding: 16px 54px 16px 14px; display: flex; gap: 14px; align-items: center">
      {close() if x else ''}{sticker(st)}
      <div style="display: flex; flex-direction: column; gap: 6px; min-width: 0">
        <div style="{outl(22,color,3)}">{title}</div>
        <div style="font-weight: 600; font-size: 15px; line-height: 1.35; color: #DCE4FF">{text}</div>
      </div></div></div>'''
def one_min(title, text, buttons, cap, hint=''):
    btns=''.join(f'<button style="{btn(k,48,14,15,"flex: 1 1 auto; padding: 0 10px; white-space: nowrap")}">{t}</button>' for k,t in buttons)
    return f'''<div>{caption(cap)}<div style="width: 470px; box-sizing: border-box; {panel('#132C8A','#3A5DD6',24)}; padding: 16px; display: flex; flex-direction: column; gap: 14px">
      <div style="display: flex; gap: 14px; align-items: center">{sticker('031')}
        <div style="display: flex; flex-direction: column; gap: 6px">
          <div style="{outl(22,WAIT,3)}">{title}</div>
          <div style="{outl(44,'#FFFFFF',4)}; font-variant-numeric: tabular-nums">00:42</div>
          <div style="font-weight: 600; font-size: 15px; line-height: 1.35; color: #DCE4FF">{text}</div>
        </div></div>
      {f'<div style="display: flex; gap: 10px">{btns}</div>' if btns else ''}
      {f'<div style="font-weight: 600; font-size: 14px; color: #C7D4FF">{hint}</div>' if hint else ''}
    </div></div>'''
grid=''.join([
 plate('017','Добавлено 30 минут','Родитель дал ещё времени. Осталось 1 ч 25 мин.',GOOD,'«Добавлено N минут» (с телефона, из окна родителя, по просьбе)'),
 plate('023','Убрано 15 минут','Родитель убрал время. Осталось 40 мин.',BAD,'«Убрано N минут»'),
 plate('023','Доп. время убрано','Добавленное сегодня время убрано. Осталось 40 мин.',BAD,'«Доп. время убрано»'),
 plate('050','Пауза 1 ч','Ограничения не действуют до 16:30.',WAIT,'«Пауза …»'),
 plate('093','Пауза закончилась','Время снова считается. Осталось 1 ч 10 мин.','#FFFFFF','«Пауза закончилась»'),
 plate('033','Запретные часы сегодня не действуют','Родитель снял запрет на сегодня.',GOOD,'«Сегодня запретные часы не действуют»'),
 plate('084','Не получилось','Попробуй ещё раз.',BAD,'Сбой кнопки'),
 one_min('Осталась 1 минута','Сохрани игру.',[('green','Взять из копилки (45 мин)'),('gold','Попросить ещё')],'«Осталась 1 минута»: без крестика, отсчёт до нуля'),
 one_min('Осталась 1 минута на игры','Сохрани игру.',[('gold','Попросить ещё')],'То же для игр (копилка пуста)'),
 one_min('Через минуту запретные часы','Сохрани игру.',[('gold','Попросить ещё')],'Перед запретными часами','Из копилки можно взять с 07:00'),
])
body=f'''<div style="width: 1100px; box-sizing: border-box; padding: 28px 32px 36px; {BG}; font-family: Rubik, system-ui, sans-serif; color: #FFFFFF; display: flex; flex-direction: column; gap: 20px">
  <h1 style="margin: 0; {outl(34)}">Короткие плашки</h1>
  <p style="margin: 0; max-width: 980px; font-weight: 600; font-size: 16px; line-height: 1.45; color: #DCE4FF">Правый нижний угол, как плашки про программы и сайты. Стикер движется. Короткие плашки закрываются сами через 5 секунд или крестиком, без звука, как сейчас. «Осталась 1 минута» висит до нуля, со звуком, как сейчас. Строка «Осталось …» под заголовком новая: сразу видно, сколько теперь времени.</p>
  <div style="display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 26px 40px; align-items: start">{grid}</div>
</div>'''
write('Main.dc.html', page('Короткие плашки', 1100, 1500, body))
