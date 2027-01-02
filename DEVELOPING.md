# Разработчикам

## Сборка и выпуск

GitHub собирает пакеты и APK на каждый push, кроме правок одних `.md` ([build.yml](.github/workflows/build.yml)). Пробная сборка для iPhone там запускается только вручную: Actions > build > Run workflow. Тег `vX.Y` выпускает релиз: пакеты, APK, обе программы для Windows, а следом, когда у GitHub найдётся Mac, и домашний сервер для Mac. Описание выпуска — верхний раздел [CHANGES.md](CHANGES.md). Перед тегом увеличьте `versionCode` и `versionName` в [android/app/build.gradle.kts](android/app/build.gradle.kts).

APK подписывается ключом из секрета `ANDROID_KEYSTORE_B64`. Ключ должен оставаться одним и тем же, иначе обновления не встанут поверх установленных приложений.

## Обновление из оригиналов

Ядро клиента, оставленное на своих местах, берётся из [anton48/vk-turn-proxy-ios](https://github.com/anton48/vk-turn-proxy-ios), сервер — из [anton48/vk-turn-proxy](https://github.com/anton48/vk-turn-proxy). Из текста ядра убраны эмодзи (`tools/declutter.py`), поэтому после слияния скрипт запускают снова:

```bash
git fetch https://github.com/anton48/vk-turn-proxy-ios main && git merge --no-commit -X theirs FETCH_HEAD; python3 tools/declutter.py .
```
```bash
git subtree pull --prefix=server/core --squash https://github.com/anton48/vk-turn-proxy ТЕГ
```

`-X theirs` в спорных местах берёт версию оригинала. Перед коммитом сверьте наши правки в пяти файлах: `VKTurnProxy/PacketTunnel/PacketTunnelProvider.swift`, `VKTurnProxy/VKTurnProxy/SharedLogger.swift`, `WireGuardBridge/go.mod`, `go.sum` и `include/wireguard_turn.h`.

## Лицензии библиотек

После смены зависимостей обновите [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt): `tools/licenses.sh`.

## Набор исключений

Готовые службы и их адреса: `pkg/outside/services.go`, общий для Android и iPhone. Новая служба у всех появится включённой, выключенные пользователем останутся выключенными. Что напрямую не отвечает, приложение само пускает через VPN.

## Windows

Клиент для Windows 10 и 11, x86-64 ([windows/](windows)). Логика подключения общая с Android (`android/bridge`), своё только окно, сетевой адаптер Wintun, маршруты и защита от утечек. Собирается на любой системе в `windows/build/privetandrei.exe`:

```bash
./windows/build.sh 0.3
```

Сетевая часть проверяется на настоящей Windows, без сервера ([windows.yml](.github/workflows/windows.yml)). Программа выходит в общем выпуске по тегу `vX.Y`. Отдельный тег для неё не годится: по номеру последнего выпуска обновляются приложения для Android.

## Домашний сервер

Программа «privet@ndrei дома» ([home/](home)): принимающий сервер, WireGuard и выход в сеть обычными сокетами (`pkg/outside`) в одном процессе, без прав администратора и без сетевого адаптера. Телефон и компьютер встречаются в звонке VK ([home.go](pkg/proxy/home.go)): компьютер сообщает свой внешний адрес и первым пишет на адреса телефона у VK, поэтому порт в роутере не нужен. Поле ссылки: `homeCall`. Окно для Windows: `home/main_windows.go`, для Mac: `home/mac/Home.swift`.

```bash
./home/build.sh 1.0
```
```bash
./home/mac/build.sh 1.0
```

Вторая команда только на Mac с Xcode. Без подписи Developer ID macOS просит разрешить запуск в системных настройках.

## Сервер

Пакет для Debian 12, 13 и Ubuntu 22.04, 24.04, 26.04, amd64 и arm64 (на ARM не проверялся). Ставит WireGuard на отдельном интерфейсе `privet0`, принимающий сервер (DTLS-SRTP) перед ним, NAT и команду `privet`. Уже настроенный на машине WireGuard не затрагивается. Только режим SRTP и только IPv4.

Сборка, нужны Go 1.25.5 или новее и `dpkg-deb`:

```bash
./server/build-deb.sh 1.0 amd64
```
```bash
cd server && python3 -m unittest test_privet
```
```bash
sudo sh server/test_net.sh
```

- Установка без вопросов: `privet setup --addr 203.0.113.5 --port 56000 --name Дом`. Если сеть 10.66.66.0/24 занята: `--subnet 10.77.77`. `ufw` настраивается сам.
- Бот через http-прокси: `privet bot-setup --proxy http://127.0.0.1:2081`.
- `/etc/wireguard/privet0.conf`, `/etc/wireguard/privet0/`: ключи и список клиентов. `/etc/privetandrei/`: адрес, порт, имя, токен бота.
- Журналы: `journalctl -u privetandrei-server`, `journalctl -u privetandrei-bot`.
- При обновлении пакета принимающий сервер перезапускается, только если изменился сам. `apt purge` удаляет и настройки, ключи в `/etc/wireguard` остаются в любом случае.

## Android

Тот же транспорт, что у [консольного клиента](docs/console.md): WireGuard поверх DTLS-SRTP поверх TURN-релеев VK, с `VpnService` вместо root. Идентификатор пакета `app.privetandrei`. Цвета: [themes.xml](android/app/src/main/res/values/themes.xml), значок: [icon.svg](android/icon.svg).

Сборка, нужны Go 1.26+, JDK 17+, Android SDK (platform 36) и NDK:

```bash
export ANDROID_HOME=~/Android/Sdk ANDROID_NDK_HOME=~/Android/Sdk/ndk/29.0.14206865
go install golang.org/x/mobile/cmd/gomobile@dcd2a32588649cd7942673804a494b4076d60ee0
go install golang.org/x/mobile/cmd/gobind@dcd2a32588649cd7942673804a494b4076d60ee0
```
```bash
cd android/bridge && export GOROOT=$(../goroot.sh) && PATH=$GOROOT/bin:$PATH gomobile bind -target=android/arm64,android/arm,android/amd64 -androidapi 24 -javapkg app.privetandrei -trimpath -ldflags "-s -w -checklinkname=0" -o ../app/libs/bridge.aar .
```
```bash
cd android && ./gradlew assembleRelease
```

APK: `android/app/build/outputs/apk/release/app-release.apk`, код сжат R8, ядро только для arm64 и armv7. `assembleDebug` ставится поверх, подпись та же, данные читаются через `run-as`. `-checklinkname=0` нужен из-за `github.com/wlynxg/anet` (зависимость pion), который обращается к внутренностям пакета `net`.

- **Режимы:** SRTP и SRTP-WRAP-A. WRAP-S, csqtt и Legacy отклоняются с понятной ошибкой. Вручную добавляется только WRAP-A (`shortcut:` в `ServerEditActivity.kt`), SRTP-сервер из ссылки редактируется со своими ключами.
- **WRAP-A:** ключи WireGuard, адрес, DNS и MTU выдаёт сервер (GETCONF). Идентификатор устройства создаётся один раз на установку, к нему сервер привязывает пароль: чужой пароль своим телефоном не проверять.
- **Хранение:** `backup.json` в приватном каталоге приложения (формат бэкапа iOS-приложения оригинала), внутри пароли и закрытые ключи.
- **Звонки** ([calls.go](android/bridge/calls.go)): VK WorkSpace, создаются и открываются гостем. Хранятся 3 ссылки: рабочая и две запасные. Рабочая проверяется при каждом подключении, отказавшая заменяется. Если при живой сети 90 с нет ни одного соединения, проверка повторяется. Нет ответа или капча: звонки не трогаются, причина в логе.
- **Сеть:** смена сети передаётся ядру. Пока сети нет, приложение каждые 2 с продлевает паузу ядра, чтобы не тратить запасные релеи. Если сеть меняется чаще раза в минуту, ядро нарочно ждёт до 30 с.
- **Приложения мимо VPN:** `addDisallowedApplication`. Android принимает список только при подъёме VPN, поэтому подключённый туннель переподключается.
- **Ссылки** `privetandrei://import?data=…`: тип `connection` добавляет сервер, `calls` отклоняется. `vkturnproxy://` принимается, содержимое то же. `wdtt://`, `freeturn://`, `csqtt://` отклоняются.
- **Обновления** ([Updater.kt](android/app/src/main/java/app/privetandrei/Updater.kt)): номер версии берётся из тега последнего релиза, APK из него же. Поэтому тег только вида `v0.5`, файл всегда `privetandrei.apk`, ключ подписи прежний, `versionCode` растёт.
- **Сон телефона** ([goroot.sh](android/goroot.sh)): ядро собирается копией Go, у которой часы идут и во сне. С обычным Go таймеры на время сна останавливаются, ядро опаздывает с продлением аренды у VK и теряет соединения. Собранное обычным Go ядро работает, но ночью переподключается.
- **Не проверено:** сотовая сеть, многочасовая работа в фоне, Always-on VPN.

## iPhone

| Часть | Откуда |
|---|---|
| Экраны и управление туннелем, `ios/App/` | свои |
| Серверы, ссылки, подготовка звонков | общий с Android код: [call.go](android/bridge/call.go), вызывается через `appCall` |
| Туннель (расширение) | оригинал, `VKTurnProxy/PacketTunnel`, собирается из тех же файлов |

Цвета в `ios/App/Look.swift` те же, что в `themes.xml` у Android, сборка на GitHub их сравнивает. Логика проверяется на Linux: `./ios/check/run.sh` (настоящий код против имитации VPN).

Сборка, нужен Mac с Xcode 26 или новее и [Homebrew](https://brew.sh):

```bash
brew install go@1.26 xcodegen
```
```bash
export PATH="$(brew --prefix go@1.26)/bin:$PATH" && make -C WireGuardBridge
```
```bash
cd ios && xcodegen generate && open PrivetAndrei.xcodeproj
```

- **Симулятор:** аккаунт Apple не нужен, видны все экраны, VPN не работает.
- **iPhone:** нужен платный аккаунт Apple Developer (Network Extension). Свой Team ID выбрать в Xcode: Signing & Capabilities, у обеих целей; в `project.yml` не записывать. Остальное Xcode заведёт сам. Если идентификатор занят, поменять его в `project.yml`, в обоих `.entitlements` и `providerBundleIdentifier` в `App/Tunnel.swift`.
- **TestFlight:** перед каждой отправкой увеличить `CURRENT_PROJECT_VERSION` в `project.yml`, затем Product > Archive > Distribute App > App Store Connect.
- **Ad-hoc, до 100 iPhone в год:** добавить UDID на developer.apple.com (Devices), затем Distribute App > Release Testing.
- Если звонок умер посреди сеанса, Android готовит новый сам, здесь нужно переподключиться: экран скажет об этом через 90 с. При включении из настроек iOS звонок не проверяется, берётся последний.
- Схему `vkturnproxy://` приложение не перехватывает, чтобы не мешать оригиналу; такие ссылки принимаются через вставку из буфера.
- **Не проверено:** смена сети и ночь с включённым туннелем (память расширения ограничена ~50 МБ).
