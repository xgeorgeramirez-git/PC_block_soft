# Макет 0.8.8 (FB-53, D-133): экран блокировки с панелями и экран перерыва в стиле «Игровое лобби».
# Токены и стикеры — из генераторов 0.8.7 (common.py) и 0.8.4 (kit.py).
import sys, os
sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', 'design-0.8.7'))
from common import *
S['048'] = '/_blob/8ad0513d474d72234d4fae48407f696d'
S.update({'019': '/_blob/93843a04430e18eb7c34645775bf544d', '041': '/_blob/46e4b8b2f88307327acd244a7c829fb9',
          '046': '/_blob/f02573e8620f47b1b66ed9e27bf16b39', '054': '/_blob/eac61aff752b2c1c078efebd7412279e',
          '078': '/_blob/8626665cf4ef18c8f3e986d3c6616b05', '080': '/_blob/a7d9585a0f845bc0eb4d209d0f1ddfb8'})
REST = ['112', '041', '054', '046', '078', '019', '080']  # стикеры перерыва по очереди
BAL = 'text-wrap: balance'
def caption(t):  # подпись карточки: ровные строки
    return f'<div style="font-weight: 700; font-size: 13px; line-height: 1.35; color: #C7D4FF; margin-bottom: 8px; {BAL}">{t}</div>'
W, H = 1366, 768
TXT = '#DCE4FF'
SOFT = '#C7D4FF'

def b(kind, text, h=56, fs=19, extra=''):
    return f'<button style="{btn(kind, h, 18, fs, 'white-space: nowrap; ' + extra)}">{text}</button>'

def exits():
    # выходы — мелким рядом внизу экрана: не главное, но всегда на месте
    items = ['Выключить компьютер', 'Выйти из учётной записи', 'Смена пользователя']
    return ('<div style="position: absolute; left: 0; right: 0; bottom: 26px; display: flex; justify-content: center; gap: 14px">'
            + ''.join(b('navy', t, 44, 15) for t in items) + '</div>')

def chip(icon, bg, text):
    return (f'<div style="display: flex; align-items: center; gap: 10px; {panel("#132C8A", "#3A5DD6", 16)}; padding: 8px 16px 8px 8px">'
            f'{badge(icon, bg, 36, 20)}<span style="font-weight: 800; font-size: 18px; color: #FFFFFF; white-space: nowrap">{text}</span></div>')

def screen(title, body_html):
    return f'''<div style="position: relative; width: {W}px; height: {H}px; overflow: hidden; {BG}; font-family: Rubik, system-ui, sans-serif; color: #FFFFFF">
{body_html}
</div>'''

def column(st, reason, color, chips, hint, buttons, extra=''):
    return f'''<div style="position: absolute; left: 0; right: 0; top: 40px; display: flex; flex-direction: column; align-items: center; gap: 16px">
  {sticker(st, 150)}
  <h1 style="margin: 0; max-width: 1100px; text-align: center; {BAL}; {outl(44, color, 4)}">{reason}</h1>
  <div style="display: flex; gap: 12px; flex-wrap: wrap; justify-content: center">{chips}</div>
  {f'<p style="margin: 0; max-width: 700px; text-align: center; font-weight: 600; font-size: 17px; color: {TXT}; {BAL}">{hint}</p>' if hint else ''}
  <div style="display: flex; flex-direction: column; align-items: center; gap: 12px; margin-top: 6px">{buttons}</div>
  {extra}
</div>'''

# 1. Время вышло
time_btns = (b('gold', 'Попросить ещё', 60, 21, 'width: 380px')
  + f'<button style="{btn("green", 56, 18, 19, "width: 380px; white-space: nowrap; display: flex; align-items: center; justify-content: center; gap: 10px")}">{coin(28)}Взять из копилки (45 мин)</button>'
  + '<div style="display: flex; gap: 12px">' + b('blue', 'Ввести промокод', 52, 17) + b('navy', 'Пароль родителя', 52, 17) + '</div>')
lock_time = screen('Время вышло', column('048', 'Время на сегодня закончилось', '#FFFFFF',
    chip('chart', '#FF6A4A', 'Сегодня: 2 ч из 2 ч') + chip('home', '#2FCB5C', 'Можно снова: завтра в 07:00'),
    'Попроси родителя, если нужно больше времени', time_btns) + exits())
write('LockTime.dc.html', page('Экран блокировки: время вышло', W, H, lock_time))

# 2. Запретные часы: копилка недоступна, подсказка под кнопкой
forb_btns = (b('gold', 'Попросить ещё', 60, 21, 'width: 380px')
  + f'<button disabled style="{btn("green", 56, 18, 19, "width: 380px; white-space: nowrap; display: flex; align-items: center; justify-content: center; gap: 10px; opacity: 0.55; cursor: default")}">{coin(28)}Взять из копилки (45 мин)</button>'
  + f'<div style="margin-top: -4px; font-weight: 600; font-size: 15px; color: {SOFT}; white-space: nowrap">Из копилки можно взять, когда закончатся запретные часы</div>'
  + '<div style="display: flex; gap: 12px">' + b('blue', 'Ввести промокод', 52, 17) + b('navy', 'Пароль родителя', 52, 17) + '</div>')
lock_forb = screen('Запретные часы', column('104', 'Запретные часы', '#C9C2FF',
    chip('chart', '#3D86FF', 'Использовано сегодня: 57 мин из 10 ч') + chip('moon', '#7B6CFF', 'Можно снова: завтра в 07:00'),
    'Попроси родителя, если нужно больше времени', forb_btns) + exits())
write('LockForbidden.dc.html', page('Экран блокировки: запретные часы', W, H, lock_forb))

# 3. Панели экрана блокировки — встают в столбец на место кнопок; выходы внизу остаются
def field(label, value, plain, err=''):
    shown = value if plain else '•' * len(value)
    return f'''<label style="display: flex; flex-direction: column; gap: 6px; width: 100%">
  <span style="font-weight: 800; font-size: 16px; color: #FFFFFF">{label}</span>
  <input value="{shown}" style="height: 54px; box-sizing: border-box; border-radius: 14px; border: 3px solid {INK}; background: #FFFFFF; box-shadow: inset 0 3px 0 #C9D6FF; padding: 0 16px; font-family: Rubik, sans-serif; font-weight: 700; font-size: 22px; letter-spacing: {'2px' if plain else '6px'}; color: {INK}">
  {f'<span style="font-weight: 700; font-size: 15px; color: {BAD}">{err}</span>' if err else ''}
</label>'''

def pcard(cap, inner, st=None, w=440):
    top = f'<div style="display: flex; justify-content: center; margin-bottom: -6px">{sticker(st, 110)}</div>' if st else ''
    return f'''<div>{caption(cap)}{top}<div style="width: {w}px; box-sizing: border-box; {panel('#132C8A', '#3A5DD6', 24)}; padding: 20px; display: flex; flex-direction: column; gap: 14px; align-items: stretch">{inner}</div></div>'''

def row(*bs):
    return '<div style="display: flex; gap: 10px">' + ''.join(bs) + '</div>'

def fb(kind, text, h=52, fs=17):
    return b(kind, text, h, fs, 'flex: 1 1 0; padding: 0 8px; white-space: nowrap')

panels = ''.join([
  pcard('Пароль родителя (кнопка «Пароль родителя» или «Попросить ещё»)',
        field('Пароль родителя', 'secret12', False) + row(fb('gold', 'Продолжить'), fb('navy', 'Отмена'))),
  pcard('Неверный пароль; после пяти попыток поле ждёт',
        field('Пароль родителя', 'secr', False, 'Неверный пароль. Осталось попыток: 2') + row(fb('gold', 'Продолжить'), fb('navy', 'Отмена'))),
  pcard('После пароля: выбор родителя',
        f'<div style="{outl(22, "#FFFFFF", 3)}; text-align: center">Что сделать?</div>'
        + row(fb('green', '+15'), fb('green', '+30'), fb('green', '+60'))
        + b('blue', 'Открыть настройки', 52, 17) + b('navy', 'Отмена', 52, 17)),
  pcard('Промокод (кнопка «Ввести промокод»)',
        field('Промокод', 'LETO25', True) + row(fb('gold', 'Применить'), fb('navy', 'Отмена'))),
  pcard('Код не подходит: стикер неудачи по кругу, как сейчас', 
        field('Промокод', 'LETO2', True, 'Код не подходит') + row(fb('gold', 'Применить'), fb('navy', 'Отмена')), '084'),
  pcard('Код подошёл: стикер удачи, экран закроется сам',
        f'<div style="{outl(28, GOOD, 3)}; text-align: center">Добавлено 30 минут</div><div style="text-align: center; font-weight: 600; font-size: 16px; color: {TXT}">Экран сейчас закроется</div>', '017'),
  pcard('Подтверждение выхода (и так же «Выключить компьютер»)',
        f'<div style="font-weight: 700; font-size: 18px; line-height: 1.4; text-align: center; {BAL}">Несохранённые документы закроются. Выйти?</div>'
        + row(fb('coral', 'Выйти'), fb('navy', 'Отмена'))),
  pcard('Блокировка за обход: только «Пароль родителя» и выходы',
        f'<div style="display: flex; justify-content: center">{sticker("084", 96)}</div><div style="{outl(26, BAD, 3)}; text-align: center">Попытка обойти защиту</div>'
        f'<div style="text-align: center; font-weight: 600; font-size: 16px; color: {TXT}; {BAL}">Можно снова: когда родитель снимет блокировку</div>'
        + b('navy', 'Пароль родителя', 54, 18)
        + f'<div style="font-weight: 600; font-size: 14px; color: {SOFT}; text-align: center; {BAL}">После пароля: «Снять блокировку», «Открыть настройки», «Отмена»</div>'),
])
rest_strip = ''.join(f'<div style="display: flex; flex-direction: column; align-items: center; gap: 6px">{sticker(n, 112)}<span style="font-weight: 800; font-size: 14px; color: #C7D4FF">{i}</span></div>' for i, n in enumerate(REST, 1))
sheet = f'''<div style="width: 1100px; min-height: 1860px; box-sizing: border-box; padding: 28px 32px 36px; {BG}; font-family: Rubik, system-ui, sans-serif; color: #FFFFFF; display: flex; flex-direction: column; gap: 20px">
  <h1 style="margin: 0; {outl(34)}">Панели экрана блокировки</h1>
  <p style="margin: 0; max-width: 1000px; font-weight: 600; font-size: 16px; line-height: 1.45; color: {TXT}; text-wrap: pretty">Панель встаёт на место кнопок в середине экрана, заголовок и талисман остаются сверху, выходы внизу. Поле ввода белое и крупное, пароль точками, промокод как набран. Тексты, попытки, пауза после ошибок и аварийный выход паролем родителя — как сейчас.</p>
  <div style="display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 26px 40px; align-items: start">{panels}</div>
  <h2 style="margin: 12px 0 0; {outl(28)}">Стикеры экрана перерыва по очереди</h2>
  <p style="margin: 0; max-width: 1000px; font-weight: 600; font-size: 16px; line-height: 1.45; color: {TXT}; text-wrap: pretty">Каждый новый перерыв показывает следующий стикер из набора, по кругу. Все спокойные: спит, дремлет, зевает, пьёт чай, отдыхает на пляже, мечтает.</p>
  <div style="{panel('#132C8A', '#3A5DD6', 24)}; padding: 16px 20px; display: flex; justify-content: space-between">{rest_strip}</div>
</div>'''
write('LockPanels.dc.html', page('Панели экрана блокировки', 1100, 1860, sheet))

# 4. Экран перерыва
def big_tiles(h, m, s):
    def pair(v, lab):
        t = ''.join(f'<div style="width: 74px; height: 94px; box-sizing: border-box; border-radius: 18px; background: #0A1A55; border: 3px solid {INK}; box-shadow: inset 0 4px 0 #2D4DC0, 0 5px 0 {INK}; display: flex; align-items: center; justify-content: center; {outl(58, "#FFFFFF", 5)}">{d}</div>' for d in v)
        return f'<div style="display: flex; flex-direction: column; align-items: center; gap: 8px"><div style="display: flex; gap: 8px">{t}</div><div style="font-weight: 700; font-size: 15px; color: {SOFT}">{lab}</div></div>'
    colon = f'<div style="{outl(50, SOFT, 4)}; padding-bottom: 28px">:</div>'
    return f'<div style="display: flex; gap: 12px; align-items: center">{pair(h, "часы")}{colon}{pair(m, "минуты")}{colon}{pair(s, "секунды")}</div>'

rest = screen('Перерыв на отдых', f'''<div style="position: absolute; left: 0; right: 0; top: 36px; display: flex; flex-direction: column; align-items: center; gap: 16px">
  {sticker('112', 150)}
  <h1 style="margin: 0; {outl(46, '#FFFFFF', 4)}">ПОРА ОТДОХНУТЬ</h1>
  {big_tiles('00', '09', '42')}
  <div style="{outl(22, GOOD, 3)}">Можно снова в 16:20</div>
  <div style="max-width: 560px; {panel('#132C8A', '#3A5DD6', 20)}; padding: 12px 18px; display: flex; gap: 12px; align-items: center">{badge('msg', '#FF6A4A', 38, 21)}<span style="font-weight: 700; font-size: 17px; line-height: 1.35; {BAL}">Встань, попей воды и посмотри в окно</span></div>
  {b('navy', 'Пароль родителя', 54, 18, 'width: 300px; margin-top: 4px')}
</div>''' + exits())
write('RestScreen.dc.html', page('Экран перерыва', W, H, rest))
