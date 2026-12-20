# usb-quic

Языки: [English](README.md) | Русский

`usb-quic` - экспериментальный Linux-прокси USB/IP поверх QUIC и частично
совместимая замена CLI для распространённых сценариев `usbip`.

Проект предоставляет:

- `usb-quic`: операторский CLI, совместимый с основными командами `usbip`;
- `usb-quicd`: foreground proxy service для клиентской и серверной машин;
- release-архивы для Linux `amd64` и `arm64`;
- опциональную drop-in ссылку `/usr/local/bin/usbip`;
- опциональные systemd-сервисы клиента и сервера.

## Статус

QUIC поддерживает TLS 1.3 и взаимную аутентификацию (mTLS). Примеры systemd
требуют mTLS. Проект остаётся экспериментальным.

Автоматическими тестами проверяются:

- обработка USB/IP `DEVLIST` и `IMPORT`;
- адаптеры `vhci_hcd`, `usbip-host` и sysfs на fixtures;
- TCP и QUIC stream forwarding;
- TLS и mTLS, включая отказ при неверном имени или недоверенном сертификате;
- CLI-команды `list`, `attach`, `detach`, `bind`, `unbind` и `port`.

Не гарантируются:

- production security и работа во враждебной сети;
- восстановление прерванной USB/IP-сессии;
- обнаружение gadgets через `usbip list -d`;
- совместимость с каждым ядром и USB-устройством;
- unattended end-to-end работа на реальном оборудовании.

Поэтому для первого публичного релиза рекомендуется версия `v0.1.0`, а не
`v1.0.0`.

## Установка

Скачайте архив для своей архитектуры из GitHub Releases, проверьте и распакуйте:

```bash
sha256sum -c SHA256SUMS --ignore-missing
tar -xzf usb-quic_v0.1.0_linux_amd64.tar.gz
cd usb-quic_v0.1.0_linux_amd64
sudo ./install.sh
```

Будут установлены:

- `/usr/local/bin/usb-quic`
- `/usr/local/bin/usb-quicd`
- выключенные `usb-quic-client.service` и `usb-quic-server.service`
- примеры конфигурации в `/etc/usb-quic`

Installer не запускает сервис автоматически: адрес сервера и security policy
невозможно безопасно выбрать без участия пользователя.

### Замена команды `usbip`

Чтобы создать `/usr/local/bin/usbip` как ссылку на `usb-quic`:

```bash
sudo ./install.sh --replace-usbip
```

Это надёжнее shell alias и работает с `sudo`. Штатный бинарник остаётся по
исходному пути, обычно `/usr/sbin/usbip`.

## Настройка Сервисов

### Сертификаты и доверие

Для приведённых ниже сервисов нужен systemd с поддержкой `LoadCredential=`
и `%d`. Используйте свою PKI или команды `usb-quic cert` ниже. Файлы `.pem` содержат сертификат
узла, затем промежуточные сертификаты. Ключи `.key` — соответствующие
незашифрованные приватные ключи PEM. Закрытые ключи CA на узлы не копируйте.

| Узел | Сертификат и ключ | Доверенные CA в PEM |
|---|---|---|
| Сервер | `server.pem` (`serverAuth`, DNS или IP в SAN), `server.key` | `client-ca.pem` для проверки клиентов |
| Клиент | `client.pem` (`clientAuth`), `client.key` | `server-ca.pem` для проверки сервера |

Выделите отдельный CA для клиентов: любой принятый клиент получает доступ
ко всем экспортированным устройствам. Доступ к локальному порту клиента
также даёт возможность использовать его сертификат. Оставьте порт на
loopback и закройте внешний доступ к TCP-порту `3240` штатного `usbipd`,
иначе к нему можно подключиться в обход mTLS.

systemd передаёт файлы сервису с `DynamicUser=yes` через каталог учётных
данных. При обновлении замените старые `.env` по образцам и установите
файлы до перезапуска: новые юниты требуют все три файла для своей роли.
Для ротации замените файлы и перезапустите соответствующий сервис.
Это прерывает USB/IP-сессии; устройства потребуется подключить заново.
При смене CA сначала разверните набор со старым и новым CA, затем смените
сертификаты узлов, после этого удалите старый CA. Перезапускайте затронутые
сервисы на каждом этапе. Проверка локального CRL включается отдельно (см. ниже).

### Управление сертификатами

На защищённой машине выпустите два независимых CA и по одному сертификату
для сервера и клиента. Замените `usb.example.org` на DNS-имя или IP сервера.
Для каждого следующего клиента указывайте своё имя и новый каталог.

```bash
usb-quic cert init-ca --name "USB servers" --out server-ca
usb-quic cert init-ca --name "USB clients" --out client-ca
usb-quic cert issue server --ca-dir server-ca --name usb.example.org --out gateway
usb-quic cert issue client --ca-dir client-ca --name laptop-01 --out laptop
usb-quic cert inspect gateway/server.pem
```

`init-ca` создаёт `ca.pem` и `ca.key`. По умолчанию CA действует 3650 дней,
сертификат узла — 90 дней (`--days` меняет срок). Каждый выпуск генерирует
новый ключ Ed25519. Каталог `--out` не должен существовать. `inspect`
показывает срок действия, SAN и отпечаток SHA-256 каждого сертификата в PEM,
но не проверяет доверие к цепочке.

По защищённому каналу передайте серверу только каталог `gateway` и
`client-ca/ca.pem`, клиенту — `laptop` и `server-ca/ca.pem`. Сверьте отпечатки
CA по независимому каналу. `ca.key` остаются на машине выпуска.

```bash
# На сервере
sudo usb-quic cert install server --cert gateway/server.pem \
  --key gateway/server.key --peer-ca client-ca/ca.pem

# На клиенте
sudo usb-quic cert install client --cert laptop/client.pem \
  --key laptop/client.key --peer-ca server-ca/ca.pem
```

`install` создаёт три файла из таблицы в `/etc/usb-quic` (или `--dir`) с
правами `0600`. Существующие файлы не перезаписываются. После этого пропустите
команды `sudo install` ниже и настройте `.env`. Для ротации выпустите новую
пару в новый каталог, передайте её на целевой узел и выполните, например:

```bash
sudo usb-quic cert rotate server --cert gateway-next/server.pem \
  --key gateway-next/server.key --peer-ca client-ca/ca.pem
sudo systemctl restart usb-quic-server.service
```

`rotate` требует существующий комплект из трёх файлов. Файлы заменяются
по отдельности: перезапускайте сервис только после успешного завершения.
Для клиента используйте `rotate client` и `usb-quic-client.service`.
Новый сертификат не отзывает старый.

### Отзыв сертификата

На машине выпуска отзовите сертификат по его публичному PEM. Приватный ключ
узла не нужен. Сохраняйте копии выпущенных сертификатов для этой операции.

```bash
usb-quic cert revoke --ca-dir client-ca --cert laptop/client.pem
```

Команда создаёт или обновляет подписанный `client-ca/ca.crl.pem`. Этот файл
хранит **всю историю отзывов**: сохраняйте его вместе с резервной копией CA,
не удаляйте и не заменяйте старой версией. Без файла список начинается с нуля.
Для первоначального пустого списка или продления существующего выполните
`usb-quic cert crl --ca-dir client-ca`. Обновляйте и доставляйте список
до `Next update` (не более 30 дней) и сразу после каждого отзыва.

Передайте на сервер только свежий `ca.crl.pem`. Для systemd установите файл:

```bash
sudo install -o root -g root -m 0600 ca.crl.pem /etc/usb-quic/client.crl.pem
sudo systemctl edit usb-quic-server.service
```

При первой настройке добавьте в переопределение сервиса:

```ini
[Service]
LoadCredential=client.crl.pem:/etc/usb-quic/client.crl.pem
```

Допишите `--tls-crl client.crl.pem` в `USB_QUIC_ARGS` в `/etc/usb-quic/server.env`.
При каждом обновлении после установки файла выполните
`sudo systemctl restart usb-quic-server.service`. Перезапуск загрузит CRL
и прервёт все активные сессии. До этого старые подключения сохраняют доступ.
Без systemd укажите абсолютный путь в `--tls-crl`.

Для отзыва сервера используйте `server-ca` и `gateway/server.pem`, доставьте
список каждому клиенту и настройте `usb-quic-client.service` и `client.env`.
Флаг `--tls-crl` требует `--tls-client-ca` на сервере или `--tls-ca` на клиенте.
Поддерживается один полный CRL непосредственного издателя сертификата узла.
Сертификаты других издателей отклоняются даже при наличии их CA в наборе
доверия. Неверный или просроченный список блокирует запуск, истечение срока
после запуска блокирует новые TLS-соединения. Без флага проверки отзыва нет.

### Настройка без systemd

```bash
# Сервер с обязательной проверкой клиента
usb-quicd --transport quic-server --quic-listen 0.0.0.0:4242 \
  --tls-cert server.pem --tls-key server.key --tls-client-ca client-ca.pem

# Клиент
usb-quicd --transport quic-client --quic-server usb.example.org:4242 \
  --tls-ca server-ca.pem --tls-cert client.pem --tls-key client.key
```

Клиент сверяет имя или IP из `--quic-server` с SAN. При подключении по IP
с DNS-сертификатом задайте `--tls-server-name usb.example.org`. Без `--tls-ca`
используются системные CA, с ним — только указанный файл. Проверка сервера
происходит при первом TCP-подключении к прокси.

Для одностороннего TLS замените `--tls-client-ca client-ca.pem` на
`--tls-server-only` на сервере и уберите `--tls-cert` и `--tls-key` на клиенте.
Тогда любой, кто может подключиться к серверу, получает доступ без
аутентификации. Режимы обеих сторон должны совпадать. `--insecure-dev-tls`
отключает проверку сервера и допустим только для локальных экспериментов
без параметров `--tls-*`. Режим `--transport tcp` не шифрует трафик.

### Настройка systemd

### Серверная машина

Штатный `usbipd` должен быть установлен, запущен и экспортировать нужные
устройства:

```bash
sudo install -o root -g root -m 0600 server.pem server.key client-ca.pem /etc/usb-quic/
sudo cp /etc/usb-quic/server.env.example /etc/usb-quic/server.env
sudo systemctl enable --now usb-quic-server.service
sudo systemctl status usb-quic-server.service
```

Пример слушает QUIC на UDP-порту `4242` и передаёт streams штатному `usbipd` на
`127.0.0.1:3240`. При необходимости разрешите UDP-порт `4242` в firewall.

### Клиентская машина

Перед включением сервиса замените `SERVER_ADDRESS` на имя или IP из SAN сервера:

```bash
sudo install -o root -g root -m 0600 client.pem client.key server-ca.pem /etc/usb-quic/
sudo cp /etc/usb-quic/client.env.example /etc/usb-quic/client.env
sudo editor /etc/usb-quic/client.env
sudo systemctl enable --now usb-quic-client.service
sudo systemctl status usb-quic-client.service
```

Клиентский пример открывает proxy только на `127.0.0.1:3240`:

```bash
usb-quic list -r 127.0.0.1
```

Kernel-операции `attach`, `detach`, `bind` и `unbind` могут требовать root-прав
и соответствующих kernel modules.

## Терминальные панели (TUI)

Запустите `usb-quic tui`, чтобы выбрать роль, или откройте нужную панель:

```bash
usb-quic tui server
usb-quic tui client
usb-quic tui client --remote 127.0.0.1 --tcp-port 13240
usb-quic tui --lang ru
```

Панели и справка `tui` используют язык системы (`LC_ALL`, `LC_MESSAGES`,
затем `LANG`). Для русской локали выбирается русский, для остальных —
английский. Укажите `--lang ru` или `--lang en` для явного выбора.
В русской раскладке работают `д`/`н` (да/нет), `к` (обновить), `й` (выход)
и `о`/`л` (вниз/вверх). Поиск поддерживает кириллицу.

- **Server** — локальные USB-устройства и экспортированные через `usbip-host`.
  Выберите устройство и нажмите Enter для экспорта или его отмены.
- **Client** — вкладка Remote для подключения и Ports для отключения устройств.
  По умолчанию используется локальный TCP-прокси `127.0.0.1:3240`.
  `--remote` указывает на USB/IP, а не на QUIC-порт. Прокси запускается отдельно.
- **Сертификаты / Certificates** — сертификат узла и CA другой стороны из
  `/etc/usb-quic` или `--cert-dir`. За 30 дней до окончания срока действия
  появляется предупреждение. Панель читает файлы с диска.

Стрелки ↑/↓ или `j`/`k` выбирают строку, Tab или ←/→ меняют вкладку,
`/` открывает поиск, `r` обновляет список. Enter открывает подтверждение:
`y` — выполнить, `n` — отменить. Esc сбрасывает поиск или возвращает к
выбору роли, `q` завершает работу. Для изменения состояния USB нужны права
на запись в sysfs, как и для CLI. Минимальный размер терминала — 56×14.

### Управление сертификатами в TUI

Откройте вкладку **Сертификаты** и нажмите Enter. Меню доступно и до
первой установки. Назначение выпускаемого сертификата определяется ролью:
`tui server` запрашивает DNS-имя или IP сервера, `tui client` — имя клиента.

- На машине выпуска создайте CA, затем выпустите сертификат. Укажите
  каталог CA с `ca.pem` и `ca.key` и новый каталог для результата.
- На целевом узле выберите установку или замену. Введите **пути к файлам**
  сертификата, ключа и доверенных CA другой стороны. Файлы устанавливаются
  в `--cert-dir`. Перезапустите соответствующий сервис вручную.
- Для отзыва на машине выпуска укажите каталог CA и путь к публичному
  сертификату узла. Обновлённый `ca.crl.pem` нужно доставить проверяющей
  стороне и перезапустить её прокси (см. «Отзыв сертификата»).

Tab и ↑/↓ переключают поля. Enter в последнем поле открывает проверку
параметров. `д`/`y` применяет изменения, `н`/`n` возвращает к редактированию.
Esc возвращает на предыдущий экран.

## CLI

Основные команды:

```bash
usb-quic list -l
usb-quic list -r HOST
sudo usb-quic attach -r HOST -b BUSID
sudo usb-quic detach -p PORT
usb-quic port
sudo usb-quic bind -b BUSID
sudo usb-quic unbind -b BUSID
```

Имена USB vendor/product загружаются из системной базы `usb.ids`, если она
доступна.

Параметры proxy service выводятся командой `usb-quicd --help`. Запуск
`usb-quicd` без явного `--transport` завершается ошибкой вместо выбора
потенциально небезопасной сетевой конфигурации.

## Разработка

```bash
make build
make test
```

Локальные бинарники создаются как `dist/usb-quic` и `dist/usb-quicd`.

Процесс релиза и требования к `v1.0.0` описаны в
[docs/RELEASING.md](docs/RELEASING.md).

## Удаление

Из распакованного release-архива:

```bash
sudo ./uninstall.sh
```

Конфигурация в `/etc/usb-quic` сохраняется.
