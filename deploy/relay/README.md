# Сервер связи PC Block на вашем VPS

Сервер связи передаёт сообщения между программой PC Block на компьютере и приложением на вашем
телефоне. Он ставится на ваш VPS рядом с n8n отдельной папкой `/opt/pcblock-relay` и работает по адресу
`https://pcblock.atlas404.ru`.

Что важно знать:

- n8n и Traefik эти команды **не трогают**: их папки `/opt/n8n` и `/opt/traefik` не меняются.
- Сертификат HTTPS сервер получает через ваш Traefik, как n8n. Новых портов наружу не открывается.
- Сервер занимает не больше 64 МБ памяти.
- Команды вводятся в окне SSH, как вы делали при проверке сервера. Каждую команду копируйте
  целиком, вставляйте и нажимайте Enter. Если система спросит пароль, введите пароль от VPS
  (символы при вводе не видны, это нормально).

## Установка (один раз, около 5 минут)

**Шаг 1.** Создаёт папку для сервера связи.

```bash
sudo mkdir -p /opt/pcblock-relay
```

**Шаг 2.** Скачивает программу сервера с GitHub в папку `/opt/pcblock-relay/src`.

```bash
sudo git clone --depth 1 --branch feature/m7-remote https://github.com/xgeorgeramirez-git/PC_block_soft.git /opt/pcblock-relay/src
```

Если ответ `git: command not found`, сначала выполните эту команду (ставит программу git), потом снова шаг 2:

```bash
sudo apt-get install -y git
```

**Шаг 3.** Кладёт файл настроек сервера в его папку.

```bash
sudo cp /opt/pcblock-relay/src/deploy/relay/compose.yaml /opt/pcblock-relay/compose.yaml
```

**Шаг 4.** Собирает и запускает сервер связи (первый раз 1 или 2 минуты).

```bash
cd /opt/pcblock-relay && sudo docker compose up -d --build
```

В конце должны быть строки со словами `Started` или `Running`.

## Проверка

**Проверка 1.** Показывает, работает ли сервер связи.

```bash
cd /opt/pcblock-relay && sudo docker compose ps
```

Ожидание: строка `relay` и в столбце `STATUS` слова `Up` и `(healthy)`. Сразу после запуска может
быть `(health: starting)`: подождите полминуты и повторите.

**Проверка 2.** Открывает адрес сервера через интернет, как это будет делать телефон.

```bash
curl -sS https://pcblock.atlas404.ru/healthz
```

Ожидание: строка, которая начинается с `{"ok":true`. В первую минуту после установки Traefik
получает сертификат, поэтому возможна ошибка про сертификат: подождите минуту и повторите.

**Проверка 3.** Показывает все контейнеры на сервере: n8n должен работать, как раньше.

```bash
sudo docker ps --format 'table {{.Names}}\t{{.Status}}'
```

Ожидание: у строк с `n8n` (и у `traefik`) в столбце `STATUS` слово `Up`.

## Если что-то не так: журнал

Показывает последние 100 строк журнала сервера связи.

```bash
cd /opt/pcblock-relay && sudo docker compose logs --tail 100 relay
```

Показывает последние 50 строк журнала Traefik (там видно, получен ли сертификат). Это только чтение, ничего не меняет.

```bash
cd /opt/traefik && sudo docker compose logs --tail 50
```

## Обновление (когда я попрошу)

**Шаг 1.** Скачивает новую версию программы сервера (основная ветка `main`; так надёжнее, чем `git pull` в облегчённой копии).

```bash
sudo git -C /opt/pcblock-relay/src fetch --depth 1 origin main && sudo git -C /opt/pcblock-relay/src reset --hard FETCH_HEAD
```

**Шаг 2.** Обновляет файл настроек сервера (если он менялся).

```bash
sudo cp /opt/pcblock-relay/src/deploy/relay/compose.yaml /opt/pcblock-relay/compose.yaml
```

**Шаг 3.** Пересобирает и перезапускает сервер связи. Привязка телефона сохраняется.

```bash
cd /opt/pcblock-relay && sudo docker compose up -d --build
```

После обновления выполните проверки 1 и 2.

## Обновление до 1.8 (0.8.9, выполнено 29.12.2026)

После переезда на новый VPS (19.12.2026) папка `/opt/pcblock-relay/src` восстановлена из резервной копии без
служебной папки `.git`, поэтому прежние команды `git fetch` и `git reset` в ней не работают
(`not a git repository`). Обновление — одной командой: она скачивает свежую копию рядом, переносит старую
в `/root/pcblock-src-old-<дата>` (ничего не удаляет) и собирает образ. Не скачалось или не собралось —
работает старая версия. Для следующего обновления заменить `1.8` на новый номер (`relayVersion` в
`cmd/pcblock-relay/server.go`). После вставки нажать Enter ещё раз: последняя скобка ждёт подтверждения.

```bash
(
clear
cd /opt/pcblock-relay || exit 1
T=$(mktemp -d); OLD=/root/pcblock-src-old-$(date +%F-%H%M)
echo "===== 1. Скачивание ====="
git clone -q --depth 1 --filter=blob:none --sparse https://github.com/xgeorgeramirez-git/PC_block_soft.git $T/repo && git -C $T/repo sparse-checkout set cmd/pcblock-relay deploy/relay && grep -q 'relayVersion = "1.8"' $T/repo/cmd/pcblock-relay/server.go || { echo "НЕ СКАЧАНО, ничего не изменено"; exit 1; }
echo "скачана версия 1.8"
echo "===== 2. Сборка ====="
docker tag pcblock-relay:local pcblock-relay:old
mv src $OLD && mkdir src && cp -r $T/repo/cmd $T/repo/deploy src/ || { echo "ОШИБКА КОПИРОВАНИЯ, сервер работает на старой версии"; exit 1; }
if docker compose build -q 2>$T/log; then echo "собрано"; else tail -n 15 $T/log; mv src $T/bad; mv $OLD src; docker tag pcblock-relay:old pcblock-relay:local; echo "НЕ СОБРАНО, работает старая версия"; exit 1; fi
echo "===== 3. Запуск ====="
docker compose up -d 2>&1 | tail -n 2; sleep 15
docker compose ps --format '{{.Name}} {{.Status}}'
echo "===== 4. Ответ сервера ====="
curl -sS -m 10 https://pcblock.atlas404.ru/healthz; echo
echo "===== 5. n8n ====="
docker ps --format '{{.Names}} {{.Status}}' | grep -i n8n
)
```

Ожидание: в пункте 4 `"version":"1.8"`, в пункте 5 контейнеры n8n со словом `Up`.

## Обновление до 1.7 (0.8.7, когда я попрошу)

С этой версией сервер связи держит до конца дня не только сообщения ребёнку, но и действия с
телефона, если компьютер выключен: «+15 минут», «Снять запрет на сегодня», копилку, промокоды,
решения о программах и лимиты. Телефон пишет «Ждёт: компьютер не в сети», а компьютер выполняет
действие, когда его включат. Пока действие ждёт, его можно отменить кнопкой «Отменить» на телефоне.
Ждущие действия хранятся в том же файле `held.json`, что и сообщения, поэтому переживают обновление
и перезапуск. Файл настроек `compose.yaml` не менялся. n8n и Traefik не трогаем.

Выполняйте команды по одной. После каждой пришлите мне весь текст, который она вывела.

**Шаг 1.** Скачивает новую версию программы сервера из основной ветки `main`.

```bash
sudo git -C /opt/pcblock-relay/src fetch --depth 1 origin main && sudo git -C /opt/pcblock-relay/src reset --hard FETCH_HEAD
```

Ожидание: последняя строка начинается с `HEAD is now at`.

**Шаг 2.** Пересобирает и перезапускает сервер связи (1 или 2 минуты). Привязка телефона и ждущие
сообщения сохраняются.

```bash
cd /opt/pcblock-relay && sudo docker compose up -d --build
```

Ожидание: в конце строки со словами `Started` или `Running`.

**Шаг 3.** Показывает, работает ли сервер связи.

```bash
cd /opt/pcblock-relay && sudo docker compose ps
```

Ожидание: строка `relay`, в столбце `STATUS` слова `Up` и `(healthy)`. Если там `(health: starting)`,
подождите полминуты и повторите.

**Шаг 4.** Открывает адрес сервера через интернет, как телефон.

```bash
curl -sS https://pcblock.atlas404.ru/healthz
```

Ожидание: строка, которая начинается с `{"ok":true`.

**Шаг 5.** Проверяет, что работает новая версия: спрашивает у сервера отмену ждущего действия без
телефона. Сервер должен отказать, потому что запрос пришёл не от вашего телефона. Ничего не меняет.

```bash
curl -sS -X POST https://pcblock.atlas404.ru/v1/phone/cancel -d '{}'
```

Ожидание: строка, которая начинается с `{"error":"unauthorized"`. Если там `{"error":"not_found"`,
осталась старая версия: пришлите мне вывод шагов 1 и 2.

**Шаг 6.** Показывает последние 20 строк журнала сервера связи.

```bash
cd /opt/pcblock-relay && sudo docker compose logs --tail 20 relay
```

Ожидание: строка со словами `pcblock-relay слушает :8080, данные /data` и нет строки со словом
`запуск:`. Если есть `запуск:` и `испорчен`, ничего не удаляйте сами: пришлите мне этот вывод.

**Шаг 7.** Показывает все контейнеры: n8n должен работать, как раньше.

```bash
sudo docker ps --format 'table {{.Names}}\t{{.Status}}'
```

Ожидание: у строк с `n8n` и `traefik` в столбце `STATUS` слово `Up`.

## Обновление до 1.6 (0.8.5, когда я попрошу)

С этой версией сервер связи держит сообщение ребёнку до конца дня, если компьютер выключен:
телефон пишет «Ждёт: компьютер не в сети», а компьютер получает сообщение, когда его включат.
Такие сообщения сервер хранит в файле `held.json` рядом с привязкой телефона (`relay.json`),
в той же папке данных. Эта папка уже сохраняется отдельно от программы, поэтому привязка телефона
и ждущие сообщения переживают обновление и перезапуск. n8n и Traefik не трогаем.

Выполняйте команды по одной. После каждой пришлите мне весь текст, который она вывела.

**Шаг 1.** Скачивает новую версию программы сервера из основной ветки `main`.

```bash
sudo git -C /opt/pcblock-relay/src fetch --depth 1 origin main && sudo git -C /opt/pcblock-relay/src reset --hard FETCH_HEAD
```

Ожидание: последняя строка начинается с `HEAD is now at`.

**Шаг 2.** Пересобирает и перезапускает сервер связи (1 или 2 минуты). Файл настроек `compose.yaml`
в этой версии не менялся, копировать его не нужно.

```bash
cd /opt/pcblock-relay && sudo docker compose up -d --build
```

Ожидание: в конце строки со словами `Started` или `Running`.

**Шаг 3.** Показывает, работает ли сервер связи.

```bash
cd /opt/pcblock-relay && sudo docker compose ps
```

Ожидание: строка `relay`, в столбце `STATUS` слова `Up` и `(healthy)`. Если там `(health: starting)`,
подождите полминуты и повторите.

**Шаг 4.** Открывает адрес сервера через интернет, как телефон.

```bash
curl -sS https://pcblock.atlas404.ru/healthz
```

Ожидание: строка, которая начинается с `{"ok":true`.

**Шаг 5.** Показывает последние 20 строк журнала сервера связи.

```bash
cd /opt/pcblock-relay && sudo docker compose logs --tail 20 relay
```

Ожидание: строка со словами `pcblock-relay слушает :8080, данные /data` и нет строки со словом
`запуск:`. Если есть `запуск:` и `испорчен`, ничего не удаляйте сами: пришлите мне этот вывод.

**Шаг 6.** Показывает все контейнеры: n8n должен работать, как раньше.

```bash
sudo docker ps --format 'table {{.Names}}\t{{.Status}}'
```

Ожидание: у строк с `n8n` и `traefik` в столбце `STATUS` слово `Up`.

**Проверка файла сообщений (позже, по моей просьбе).** Когда вы отправите с телефона сообщение
на выключенный компьютер и телефон напишет «Ждёт: компьютер не в сети», выполните эту команду. Она
только показывает список файлов в папке данных сервера и ничего не меняет.

```bash
sudo ls -l "$(sudo docker volume inspect -f '{{ .Mountpoint }}' pcblock-relay_pcblock-relay-data)"
```

Ожидание: две строки, `relay.json` и `held.json`, обе начинаются с `-rw-------`. До первого такого
сообщения файла `held.json` нет, это нормально.

## Переход на основную версию (после выпуска 0.8.0, когда я попрошу)

Сейчас сервер установлен из предварительной версии. После выпуска его нужно один раз переключить
на основную. Привязка телефона сохраняется: она хранится отдельно от папки с программой.

**Шаг 1.** Удаляет скачанную предварительную версию программы (только папку `src`).

```bash
sudo rm -rf /opt/pcblock-relay/src
```

**Шаг 2.** Скачивает основную версию программы.

```bash
sudo git clone --depth 1 --branch main https://github.com/xgeorgeramirez-git/PC_block_soft.git /opt/pcblock-relay/src
```

**Шаг 3.** Обновляет файл настроек сервера.

```bash
sudo cp /opt/pcblock-relay/src/deploy/relay/compose.yaml /opt/pcblock-relay/compose.yaml
```

**Шаг 4.** Пересобирает и перезапускает сервер связи.

```bash
cd /opt/pcblock-relay && sudo docker compose up -d --build
```

Дальше обновление делается так же, как в разделе «Обновление».

## Удаление

Останавливает и убирает сервер связи. Привязка телефона остаётся на диске, если захотите вернуть сервер.

```bash
cd /opt/pcblock-relay && sudo docker compose down
```

Полное удаление вместе с данными (телефон потом придётся подключать заново). Сначала эта команда:

```bash
cd /opt/pcblock-relay && sudo docker compose down -v --rmi local
```

Потом эта (удаляет папку сервера связи):

```bash
sudo rm -rf /opt/pcblock-relay
```

## Что прислать мне

После установки скопируйте и пришлите мне то, что вывели эти три команды (весь текст из окна SSH):

```bash
cd /opt/pcblock-relay && sudo docker compose ps
```

```bash
curl -sS https://pcblock.atlas404.ru/healthz
```

```bash
sudo docker ps --format 'table {{.Names}}\t{{.Status}}'
```

Если на каком-то шаге была ошибка, пришлите её текст и вывод этой команды:

```bash
cd /opt/pcblock-relay && sudo docker compose logs --tail 100 relay
```
